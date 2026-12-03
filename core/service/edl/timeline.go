// Package edl implements Film's server-authoritative six-track episode EDL and
// the immutable ffmpeg render manifest. Tracks: video, dialogue, voiceover,
// ambience, music, subtitle. Film owns the timeline; providers only supply clips.
package edl

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// TrackKind is one of the six authoritative episode tracks.
type TrackKind string

const (
	TrackVideo     TrackKind = "video"
	TrackDialogue  TrackKind = "dialogue"
	TrackVoiceover TrackKind = "voiceover"
	TrackAmbience  TrackKind = "ambience"
	TrackMusic     TrackKind = "music"
	TrackSubtitle  TrackKind = "subtitle"
)

// TrackOrder is the fixed mix/render order of the six tracks.
var TrackOrder = []TrackKind{TrackVideo, TrackDialogue, TrackVoiceover, TrackAmbience, TrackMusic, TrackSubtitle}

func ValidTrack(kind TrackKind) bool {
	for _, k := range TrackOrder {
		if k == kind {
			return true
		}
	}
	return false
}

// Clip is one positioned media segment on a track. Source in/out select the
// take range; timeline start positions it on the episode clock. Lineage refs
// keep take/shot provenance exact and versioned.
type Clip struct {
	ClipID           string   `json:"clip_id"`
	AssetRef         string   `json:"asset_ref"` // Film fas_* asset
	TakeRef          string   `json:"take_ref,omitempty"`
	SourceInSec      float64  `json:"source_in_sec"`
	SourceOutSec     float64  `json:"source_out_sec"`
	TimelineStartSec float64  `json:"timeline_start_sec"`
	DurationSec      float64  `json:"duration_sec"`
	Gain             float64  `json:"gain,omitempty"` // zero means the legacy default (1.0); use Muted for silence
	Muted            bool     `json:"muted,omitempty"`
	NativeAudio      bool     `json:"native_audio,omitempty"` // video clip carries its own audiovisual take audio
	PreviewOnly      bool     `json:"preview_only,omitempty"` // animatic still frame: no take exists yet
	FadeInSec        float64  `json:"fade_in_sec,omitempty"`
	FadeOutSec       float64  `json:"fade_out_sec,omitempty"`
	LineageRefs      []string `json:"lineage_refs,omitempty"`
}

// Cue is one subtitle entry on the subtitle track. LineageRefs are optional
// shot/dialogue IDs used to keep subtitle edits attached to accepted takes.
type Cue struct {
	CueID       string   `json:"cue_id"`
	StartSec    float64  `json:"start_sec"`
	EndSec      float64  `json:"end_sec"`
	Text        string   `json:"text"`
	SpeakerRef  string   `json:"speaker_ref,omitempty"`
	TakeRef     string   `json:"take_ref,omitempty"`
	LineageRefs []string `json:"lineage_refs,omitempty"`
}

// Track is one ordered track of the episode EDL.
type Track struct {
	Kind   TrackKind `json:"kind"`
	Order  int       `json:"order"`
	Clips  []Clip    `json:"clips,omitempty"`
	Cues   []Cue     `json:"cues,omitempty"`
	Muted  bool      `json:"muted,omitempty"`
	Locked bool      `json:"locked,omitempty"`
}

// Timeline is the authoritative episode EDL snapshot.
type Timeline struct {
	TimelineID     string  `json:"timeline_id"`
	ProductionRef  string  `json:"production_ref"`
	FPS            float64 `json:"fps"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	SampleRate     int     `json:"sample_rate"`
	LoudnessTarget float64 `json:"loudness_target"` // integrated LUFS
	DurationSec    float64 `json:"duration_sec"`
	Tracks         []Track `json:"tracks"`
}

// SourceDuration is an optional server-known media bound used by edit
// validation. Take and asset bounds are intersected by the production service.
type SourceDuration struct {
	TakeRef  string
	AssetRef string
	Sec      float64
}

// SourceRegistry is the server-built whitelist for an episode edit. Only
// accepted take/shot lineage and already-associated local assets are admitted.
type SourceRegistry struct {
	Takes       map[string]SourceTake
	Shots       map[string]bool
	AssetRefs   map[string]bool
	Occurrences map[string]bool
	Durations   []SourceDuration
}

// SourceTake binds an accepted immutable take to one asset and its shot group.
type SourceTake struct {
	AssetRef string
	ShotIDs  []string
}

// ValidateLineage rejects forged/cross-episode takes, assets and shot lineage.
func (t *Timeline) ValidateLineage(registry SourceRegistry) error {
	for _, tr := range t.Tracks {
		for _, cl := range tr.Clips {
			if !registry.AssetRefs[cl.AssetRef] {
				return fmt.Errorf("%s clip %s asset %s is not registered to this episode", tr.Kind, cl.ClipID, cl.AssetRef)
			}
			if cl.TakeRef != "" {
				take, ok := registry.Takes[cl.TakeRef]
				if !ok {
					return fmt.Errorf("%s clip %s take %s is not accepted in this episode", tr.Kind, cl.ClipID, cl.TakeRef)
				}
				if cl.AssetRef != take.AssetRef {
					return fmt.Errorf("%s clip %s asset does not match accepted take %s", tr.Kind, cl.ClipID, cl.TakeRef)
				}
				known := map[string]bool{}
				for _, shot := range take.ShotIDs {
					known[shot] = true
				}
				for _, shot := range cl.LineageRefs {
					if shot == cl.TakeRef {
						continue
					}
					if !known[shot] {
						return fmt.Errorf("%s clip %s shot %s is outside take %s", tr.Kind, cl.ClipID, shot, cl.TakeRef)
					}
				}
			} else {
				for _, ref := range cl.LineageRefs {
					_, isTake := registry.Takes[ref]
					if !registry.Shots[ref] && !isTake && !registry.Occurrences[ref] && ref != cl.AssetRef {
						return fmt.Errorf("%s clip %s has unknown lineage ref %s", tr.Kind, cl.ClipID, ref)
					}
				}
			}
		}
		for _, cue := range tr.Cues {
			if cue.TakeRef != "" {
				if _, ok := registry.Takes[cue.TakeRef]; !ok {
					return fmt.Errorf("subtitle cue %s has unaccepted take %s", cue.CueID, cue.TakeRef)
				}
			}
			for _, ref := range cue.LineageRefs {
				_, isTake := registry.Takes[ref]
				if !registry.Shots[ref] && !isTake && !registry.Occurrences[ref] {
					return fmt.Errorf("subtitle cue %s has unknown lineage ref %s", cue.CueID, ref)
				}
			}
		}
	}
	return nil
}

// Validate enforces the six-track contract before publication or render.
func (t *Timeline) Validate() error { return t.ValidateSources(nil) }

// ValidateSources additionally checks source ranges against known take/asset
// durations. Unknown durations remain valid for older Film assets.
func (t *Timeline) ValidateSources(sources []SourceDuration) error {
	if t == nil {
		return fmt.Errorf("edl timeline required")
	}
	if strings.TrimSpace(t.TimelineID) == "" || strings.TrimSpace(t.ProductionRef) == "" {
		return fmt.Errorf("edl requires timeline_id and production_ref")
	}
	if !finitePositive(t.FPS) || t.Width <= 0 || t.Height <= 0 {
		return fmt.Errorf("edl requires positive fps/width/height")
	}
	if t.SampleRate <= 0 {
		t.SampleRate = 48000
	}
	if t.LoudnessTarget == 0 {
		t.LoudnessTarget = -14
	}
	if t.SampleRate < 8000 || t.SampleRate > 192000 || !finiteNegative(t.LoudnessTarget) {
		return fmt.Errorf("edl has invalid sample rate or loudness target")
	}
	if len(t.Tracks) != len(TrackOrder) {
		return fmt.Errorf("edl requires exactly six tracks (video/dialogue/voiceover/ambience/music/subtitle), got %d", len(t.Tracks))
	}
	seen := map[TrackKind]bool{}
	ids := map[string]bool{}
	for i := range t.Tracks {
		tr := &t.Tracks[i]
		if !ValidTrack(tr.Kind) || seen[tr.Kind] {
			return fmt.Errorf("edl track %q is unknown or duplicated", tr.Kind)
		}
		seen[tr.Kind] = true
		tr.Order = i
		if tr.Kind == TrackSubtitle {
			if len(tr.Clips) != 0 {
				return fmt.Errorf("subtitle track must contain cues, not clips")
			}
			if err := validateCues(tr.Cues, ids); err != nil {
				return err
			}
			continue
		}
		if len(tr.Cues) != 0 {
			return fmt.Errorf("%s track must contain clips, not cues", tr.Kind)
		}
		if tr.Kind != TrackVideo && hasNativeAudio(tr.Clips) {
			return fmt.Errorf("%s clips cannot enable native_audio; use the video take", tr.Kind)
		}
		if tr.Kind == TrackVideo {
			for _, cl := range tr.Clips {
				if cl.PreviewOnly {
					if len(cl.LineageRefs) == 0 {
						return fmt.Errorf("preview clip %s requires shot lineage", cl.ClipID)
					}
					continue
				}
				if strings.TrimSpace(cl.TakeRef) == "" || len(cl.LineageRefs) == 0 {
					return fmt.Errorf("video clip %s requires take_ref and shot lineage", cl.ClipID)
				}
			}
		}
		for j := range tr.Clips {
			cl := &tr.Clips[j]
			if err := validateClip(tr.Kind, cl); err != nil {
				return err
			}
			if ids[cl.ClipID] {
				return fmt.Errorf("edl id %q is duplicated", cl.ClipID)
			}
			ids[cl.ClipID] = true
			if j > 0 && cl.TimelineStartSec+1e-6 < tr.Clips[j-1].TimelineStartSec {
				return fmt.Errorf("%s clips must be sorted by timeline_start_sec", tr.Kind)
			}
			if j > 0 && cl.TimelineStartSec+1e-6 < tr.Clips[j-1].TimelineStartSec+tr.Clips[j-1].DurationSec {
				return fmt.Errorf("%s clip %s overlaps the previous clip", tr.Kind, cl.ClipID)
			}
			if err := validateSourceDuration(*cl, sources); err != nil {
				return fmt.Errorf("%s clip %s: %w", tr.Kind, cl.ClipID, err)
			}
		}
	}
	// Track order is canonical regardless of input order.
	sort.SliceStable(t.Tracks, func(i, j int) bool {
		return trackIndex(t.Tracks[i].Kind) < trackIndex(t.Tracks[j].Kind)
	})
	for i := range t.Tracks {
		t.Tracks[i].Order = i
	}
	video := t.Track(TrackVideo)
	if video == nil || len(video.Clips) == 0 {
		return fmt.Errorf("edl video track has no clips")
	}
	var end float64
	for _, cl := range video.Clips {
		if e := cl.TimelineStartSec + cl.DurationSec; e > end {
			end = e
		}
	}
	t.DurationSec = end
	for _, tr := range t.Tracks {
		if tr.Kind == TrackSubtitle {
			for _, cue := range tr.Cues {
				if cue.EndSec > end+1e-6 {
					return fmt.Errorf("subtitle cue %s exceeds the video timeline", cue.CueID)
				}
			}
			continue
		}
		for _, cl := range tr.Clips {
			if cl.TimelineStartSec+cl.DurationSec > end+1e-6 {
				return fmt.Errorf("%s clip %s exceeds the video timeline", tr.Kind, cl.ClipID)
			}
		}
	}
	return nil
}

func validateClip(kind TrackKind, cl *Clip) error {
	if strings.TrimSpace(cl.ClipID) == "" || strings.TrimSpace(cl.AssetRef) == "" {
		return fmt.Errorf("%s clip requires clip_id and asset_ref", kind)
	}
	if !strings.HasPrefix(cl.AssetRef, "fas_") {
		return fmt.Errorf("%s clip %s must use a local Film fas_* asset", kind, cl.ClipID)
	}
	for name, value := range map[string]float64{
		"source_in_sec": cl.SourceInSec, "source_out_sec": cl.SourceOutSec,
		"timeline_start_sec": cl.TimelineStartSec, "duration_sec": cl.DurationSec,
		"gain": cl.Gain, "fade_in_sec": cl.FadeInSec, "fade_out_sec": cl.FadeOutSec,
	} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("%s clip %s has non-finite %s", kind, cl.ClipID, name)
		}
	}
	if cl.SourceInSec < 0 || cl.SourceOutSec <= cl.SourceInSec {
		return fmt.Errorf("%s clip %s has invalid source range", kind, cl.ClipID)
	}
	if cl.DurationSec <= 0 {
		cl.DurationSec = cl.SourceOutSec - cl.SourceInSec
	}
	if cl.TimelineStartSec < 0 {
		return fmt.Errorf("%s clip %s has negative timeline position", kind, cl.ClipID)
	}
	if cl.Gain < 0 || cl.FadeInSec < 0 || cl.FadeOutSec < 0 {
		return fmt.Errorf("%s clip %s has negative gain or fade", kind, cl.ClipID)
	}
	if cl.FadeInSec > cl.DurationSec+1e-6 || cl.FadeOutSec > cl.DurationSec+1e-6 || cl.FadeInSec+cl.FadeOutSec > cl.DurationSec+1e-6 {
		return fmt.Errorf("%s clip %s fades exceed its duration", kind, cl.ClipID)
	}
	return nil
}

func validateCues(cues []Cue, ids map[string]bool) error {
	var previous Cue
	for i, cue := range cues {
		if strings.TrimSpace(cue.CueID) == "" || ids[cue.CueID] {
			return fmt.Errorf("subtitle cue %q has missing or duplicate cue_id", cue.CueID)
		}
		ids[cue.CueID] = true
		if math.IsNaN(cue.StartSec) || math.IsInf(cue.StartSec, 0) || math.IsNaN(cue.EndSec) || math.IsInf(cue.EndSec, 0) ||
			cue.StartSec < 0 || cue.EndSec <= cue.StartSec || strings.TrimSpace(cue.Text) == "" {
			return fmt.Errorf("subtitle cue %s has invalid range or empty text", cue.CueID)
		}
		if i > 0 && (cue.StartSec+1e-6 < previous.StartSec || cue.StartSec+1e-6 < previous.EndSec) {
			return fmt.Errorf("subtitle cue %s is unsorted or overlaps the previous cue", cue.CueID)
		}
		previous = cue
	}
	return nil
}

func validateSourceDuration(cl Clip, sources []SourceDuration) error {
	var bound float64
	for _, source := range sources {
		if source.Sec <= 0 || (source.TakeRef != "" && source.TakeRef != cl.TakeRef) || (source.AssetRef != "" && source.AssetRef != cl.AssetRef) {
			continue
		}
		if bound == 0 || source.Sec < bound {
			bound = source.Sec
		}
	}
	if bound > 0 && cl.SourceOutSec > bound+1e-3 {
		return fmt.Errorf("source_out_sec %.3f exceeds known source duration %.3f", cl.SourceOutSec, bound)
	}
	return nil
}

func hasNativeAudio(clips []Clip) bool {
	for _, cl := range clips {
		if cl.NativeAudio {
			return true
		}
	}
	return false
}

func finitePositive(v float64) bool { return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }
func finiteNegative(v float64) bool { return v < 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }

func trackIndex(kind TrackKind) int {
	for i, k := range TrackOrder {
		if k == kind {
			return i
		}
	}
	return len(TrackOrder)
}

// Track returns one track by kind (nil when absent).
func (t *Timeline) Track(kind TrackKind) *Track {
	if t == nil {
		return nil
	}
	for i := range t.Tracks {
		if t.Tracks[i].Kind == kind {
			return &t.Tracks[i]
		}
	}
	return nil
}

// EnsureSixTracks normalizes a partial timeline into the canonical six tracks.
func EnsureSixTracks(tracks []Track) []Track {
	byKind := map[TrackKind]Track{}
	for _, tr := range tracks {
		byKind[tr.Kind] = tr
	}
	out := make([]Track, 0, len(TrackOrder))
	for i, kind := range TrackOrder {
		tr, ok := byKind[kind]
		if !ok {
			tr = Track{Kind: kind}
		}
		tr.Order = i
		out = append(out, tr)
	}
	return out
}
