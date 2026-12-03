package edl

// The ffmpeg renderer turns a validated six-track EDL into one delivery file.
// Every render is bound to an immutable manifest: the exact timeline snapshot,
// take lineage and sanitized ffmpeg arguments. Re-rendering the same manifest
// is deterministic; changing any input creates a new manifest version.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// RenderInput binds resolved local media paths to the EDL asset refs.
type RenderInput struct {
	Timeline   *Timeline
	AssetPaths map[string]string // asset_ref → local file path (Film-owned bytes)
	OutputPath string
}

// RenderManifest is the immutable render contract persisted before execution.
type RenderManifest struct {
	ManifestID     string   `json:"manifest_id"`
	TimelineID     string   `json:"timeline_id"`
	TimelineHash   string   `json:"timeline_hash"`
	DurationSec    float64  `json:"duration_sec"`
	FPS            float64  `json:"fps"`
	Width          int      `json:"width"`
	Height         int      `json:"height"`
	SampleRate     int      `json:"sample_rate"`
	LoudnessTarget float64  `json:"loudness_target"`
	FFmpegArgs     []string `json:"ffmpeg_args"` // sanitized: no credentials, local paths only
	AssetRefs      []string `json:"asset_refs"`
	TakeLineage    []string `json:"take_lineage,omitempty"`
	OutputPath     string   `json:"output_path"`
}

// HashManifest canonicalizes the manifest body for content addressing.
func HashManifest(m RenderManifest) (string, error) {
	cp := m
	cp.ManifestID = ""
	raw, err := json.Marshal(cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// BuildRenderPlan compiles the deterministic ffmpeg argument list for the EDL.
// Video clips are trimmed, gap-preserving and concatenated in timeline order;
// audio tracks are delayed, faded, gain-adjusted and mixed; subtitles burn in.
func BuildRenderPlan(in RenderInput) (*RenderManifest, error) {
	t := in.Timeline
	if t == nil {
		return nil, fmt.Errorf("render requires a timeline")
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.OutputPath) == "" {
		return nil, fmt.Errorf("render requires output_path")
	}
	video := t.Track(TrackVideo)
	args := []string{"-y", "-hide_banner", "-loglevel", "error"}
	var filters []string
	var mixLabels []string
	assetRefs := []string{}
	takeLineage := []string{}

	// Keep original timeline gaps. Fill each uncovered interval with black and
	// silence rather than concatenating it away, then trim to the EDL duration.
	segments := make([]renderSegment, 0, len(video.Clips)*2)
	var cursor float64
	for _, cl := range video.Clips {
		if cl.TimelineStartSec > cursor+1e-6 {
			segments = append(segments, renderSegment{duration: cl.TimelineStartSec - cursor, gap: true})
		}
		segments = append(segments, renderSegment{clip: cl})
		cursor = cl.TimelineStartSec + cl.DurationSec
	}
	for i, segment := range segments {
		if segment.gap {
			filters = append(filters, fmt.Sprintf("color=c=black:s=%dx%d:r=%.3f:d=%.3f,format=yuv420p[v%d]", t.Width, t.Height, t.FPS, segment.duration, i))
			filters = append(filters, fmt.Sprintf("anullsrc=r=%d:cl=stereo,atrim=duration=%.3f[va%d]", t.SampleRate, segment.duration, i))
			mixLabels = append(mixLabels, fmt.Sprintf("[va%d]", i))
			continue
		}
		cl := segment.clip
		path, ok := in.AssetPaths[cl.AssetRef]
		if !ok || path == "" {
			return nil, fmt.Errorf("video clip %s asset %s has no resolved local path", cl.ClipID, cl.AssetRef)
		}
		inputIndex := countInputs(args)
		if cl.PreviewOnly {
			// A still preview frame must be looped to fill its timeline slot.
			args = append(args, "-loop", "1", "-t", fmt.Sprintf("%.3f", cl.DurationSec), "-i", path)
		} else {
			args = append(args, "-i", path)
		}
		filters = append(filters, fmt.Sprintf("[%d:v]trim=start=%.3f:end=%.3f,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,fps=%.3f,setsar=1,trim=duration=%.3f,setpts=PTS-STARTPTS[v%d]",
			inputIndex, cl.SourceInSec, cl.SourceOutSec, t.Width, t.Height, t.Width, t.Height, t.FPS, cl.DurationSec, i))
		assetRefs = append(assetRefs, cl.AssetRef)
		if cl.TakeRef != "" {
			takeLineage = append(takeLineage, cl.TakeRef)
		}
		if cl.NativeAudio && !video.Muted && !cl.Muted {
			label := fmt.Sprintf("va%d", i)
			filters = append(filters, audioFilter(inputIndex, cl, t.SampleRate, label))
			mixLabels = append(mixLabels, "["+label+"]")
		}
	}
	var concatInputs string
	for i := range segments {
		concatInputs += fmt.Sprintf("[v%d]", i)
	}
	filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=0,trim=duration=%.3f,setpts=PTS-STARTPTS[vcat]", concatInputs, len(segments), t.DurationSec))
	videoLabel := "[vcat]"

	// Subtitle burn-in from the subtitle track cues (ASS). Some ffmpeg builds
	// ship without libass; the delivery file then carries a soft mov_text track.
	var srtPath string
	if sub := t.Track(TrackSubtitle); sub != nil && !sub.Muted && len(sub.Cues) > 0 {
		dir := filepath.Dir(in.OutputPath)
		sidecarID := renderSidecarID(t)
		if ffmpegHasFilter("ass") {
			assPath := filepath.Join(dir, sidecarID+".ass")
			if err := writeASS(assPath, sub.Cues, t.Width, t.Height); err != nil {
				return nil, err
			}
			filters = append(filters, fmt.Sprintf("%sass=%s[vsub]", videoLabel, escapeFilterPath(assPath)))
			videoLabel = "[vsub]"
		} else {
			srtPath = filepath.Join(dir, sidecarID+".srt")
			if err := writeSRT(srtPath, sub.Cues); err != nil {
				return nil, err
			}
		}
	}

	// Audio tracks: dialogue, voiceover, ambience, music. Each clip is trimmed,
	// delayed to its timeline position, faded, gain-adjusted, then amixed.
	inputIndex := countInputs(args)
	for _, kind := range []TrackKind{TrackDialogue, TrackVoiceover, TrackAmbience, TrackMusic} {
		tr := t.Track(kind)
		if tr == nil || tr.Muted {
			continue
		}
		for _, cl := range tr.Clips {
			path, ok := in.AssetPaths[cl.AssetRef]
			if !ok || path == "" {
				return nil, fmt.Errorf("%s clip %s asset %s has no resolved local path", kind, cl.ClipID, cl.AssetRef)
			}
			args = append(args, "-i", path)
			assetRefs = append(assetRefs, cl.AssetRef)
			if cl.TakeRef != "" {
				takeLineage = append(takeLineage, cl.TakeRef)
			}
			// An explicitly muted clip is silent and need not be decoded.
			if cl.Muted {
				inputIndex++
				continue
			}
			label := fmt.Sprintf("a%d_%d", inputIndex, len(mixLabels))
			filters = append(filters, audioFilter(inputIndex, cl, t.SampleRate, label))
			mixLabels = append(mixLabels, "["+label+"]")
			inputIndex++
		}
	}
	// Soft subtitle track when the build cannot burn ASS: one extra input.
	subInput := -1
	if srtPath != "" {
		subInput = inputIndex
		args = append(args, "-i", srtPath)
	}
	if len(mixLabels) > 0 {
		filters = append(filters, fmt.Sprintf("%samix=inputs=%d:duration=longest:normalize=0,atrim=duration=%.3f,loudnorm=I=%.1f:TP=-1.5:LRA=11[aout]",
			strings.Join(mixLabels, ""), len(mixLabels), t.DurationSec, t.LoudnessTarget))
		args = append(args, "-filter_complex", strings.Join(filters, ";"),
			"-map", videoLabel, "-map", "[aout]")
		if subInput >= 0 {
			args = append(args, "-map", fmt.Sprint(subInput), "-c:s", "mov_text")
		}
		args = append(args,
			"-c:v", "libx264", "-preset", "medium", "-pix_fmt", "yuv420p",
			"-c:a", "aac", "-b:a", "192k", "-ar", fmt.Sprint(t.SampleRate),
			"-t", fmt.Sprintf("%.3f", t.DurationSec), in.OutputPath)
	} else {
		args = append(args, "-filter_complex", strings.Join(filters, ";"),
			"-map", videoLabel)
		if subInput >= 0 {
			args = append(args, "-map", fmt.Sprint(subInput), "-c:s", "mov_text")
		} else {
			args = append(args, "-an")
		}
		args = append(args,
			"-c:v", "libx264", "-preset", "medium", "-pix_fmt", "yuv420p",
			"-t", fmt.Sprintf("%.3f", t.DurationSec), in.OutputPath)
	}

	hash, err := timelineHash(t)
	if err != nil {
		return nil, err
	}
	m := &RenderManifest{
		TimelineID: t.TimelineID, TimelineHash: hash, DurationSec: t.DurationSec,
		FPS: t.FPS, Width: t.Width, Height: t.Height, SampleRate: t.SampleRate,
		LoudnessTarget: t.LoudnessTarget, FFmpegArgs: args, AssetRefs: dedupe(assetRefs),
		TakeLineage: dedupe(takeLineage), OutputPath: in.OutputPath,
	}
	mh, err := HashManifest(*m)
	if err != nil {
		return nil, err
	}
	m.ManifestID = "rm_" + strings.TrimPrefix(mh, "sha256:")[:16]
	return m, nil
}

func renderSidecarID(t *Timeline) string {
	hash, err := timelineHash(t)
	if err != nil {
		return "subtitles"
	}
	return "subtitles-" + strings.TrimPrefix(hash, "sha256:")[:16]
}

type renderSegment struct {
	clip     Clip
	duration float64
	gap      bool
}

func audioFilter(inputIndex int, cl Clip, sampleRate int, label string) string {
	gain := cl.Gain
	if gain == 0 {
		gain = 1
	}
	chain := fmt.Sprintf("[%d:a]atrim=start=%.3f:end=%.3f,asetpts=PTS-STARTPTS,atrim=duration=%.3f,asetpts=PTS-STARTPTS,aresample=%d",
		inputIndex, cl.SourceInSec, cl.SourceOutSec, cl.DurationSec, sampleRate)
	if cl.FadeInSec > 0 {
		chain += fmt.Sprintf(",afade=t=in:st=0:d=%.3f", cl.FadeInSec)
	}
	if cl.FadeOutSec > 0 {
		chain += fmt.Sprintf(",afade=t=out:st=%.3f:d=%.3f", math.Max(0, cl.DurationSec-cl.FadeOutSec), cl.FadeOutSec)
	}
	delayMS := int(math.Round(cl.TimelineStartSec * 1000))
	return fmt.Sprintf("%s,volume=%.6f,adelay=%d|%d[%s]", chain, gain, delayMS, delayMS, label)
}

func countInputs(args []string) int {
	n := 0
	for _, arg := range args {
		if arg == "-i" {
			n++
		}
	}
	return n
}

// ExecuteRender runs the manifest's ffmpeg arguments. The manifest is the only
// authority; no ad-hoc arguments are accepted at execution time.
func ExecuteRender(m *RenderManifest) error {
	if m == nil || len(m.FFmpegArgs) == 0 {
		return fmt.Errorf("render manifest required")
	}
	exe, err := exec.LookPath("ffmpeg")
	if err != nil {
		return fmt.Errorf("ffmpeg not found on PATH (required for episode render)")
	}
	if err := os.MkdirAll(filepath.Dir(m.OutputPath), 0o755); err != nil {
		return err
	}
	cmd := exec.Command(exe, m.FFmpegArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg render failed: %s", truncate(string(out), 800))
	}
	if _, err := os.Stat(m.OutputPath); err != nil {
		return fmt.Errorf("render output missing after ffmpeg: %s", m.OutputPath)
	}
	return nil
}

// HashTimeline is the exact content hash used by render/final-review binding.
func HashTimeline(t *Timeline) (string, error) { return timelineHash(t) }

func timelineHash(t *Timeline) (string, error) {
	raw, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func writeASS(path string, cues []Cue, width, height int) error {
	var b strings.Builder
	b.WriteString("[Script Info]\nScriptType: v4.00+\nPlayResX: " + fmt.Sprint(width) + "\nPlayResY: " + fmt.Sprint(height) + "\n\n")
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, OutlineColour, BackColour, Bold, Italic, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	b.WriteString("Style: Default,Arial," + fmt.Sprint(height/18) + ",&H00FFFFFF,&H00000000,&H80000000,0,0,1,2,1,2,40,40," + fmt.Sprint(height/12) + ",1\n\n")
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	for _, cue := range cues {
		text := strings.ReplaceAll(cue.Text, "\n", "\\N")
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Default,,0,0,0,,%s\n", assTime(cue.StartSec), assTime(cue.EndSec), text)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func assTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	h := int(sec) / 3600
	m := (int(sec) % 3600) / 60
	s := int(sec) % 60
	cs := int((sec - float64(int(sec))) * 100)
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

func escapeFilterPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "\\\\")
	p = strings.ReplaceAll(p, ":", "\\:")
	p = strings.ReplaceAll(p, "'", "\\'")
	return p
}

// ffmpegHasFilter probes the installed build once. Minimal builds (no
// libass/freetype) still deliver the episode; subtitles ride a soft track.
var ffmpegFilterCache = struct {
	sync.Once
	names map[string]bool
}{}

func ffmpegHasFilter(name string) bool {
	ffmpegFilterCache.Do(func() {
		ffmpegFilterCache.names = map[string]bool{}
		exe, err := exec.LookPath("ffmpeg")
		if err != nil {
			return
		}
		out, err := exec.Command(exe, "-hide_banner", "-filters").Output()
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				ffmpegFilterCache.names[fields[1]] = true
			}
		}
	})
	return ffmpegFilterCache.names[name]
}

func writeSRT(path string, cues []Cue) error {
	var b strings.Builder
	for i, cue := range cues {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, srtTime(cue.StartSec), srtTime(cue.EndSec), cue.Text)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func srtTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	h := int(sec) / 3600
	m := (int(sec) % 3600) / 60
	s := int(sec) % 60
	ms := int((sec - float64(int(sec))) * 1000)
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
