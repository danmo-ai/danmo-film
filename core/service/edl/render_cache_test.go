package edl

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func cacheTestClip(t *testing.T, dir string) string {
	t.Helper()
	out := filepath.Join(dir, "source.mp4")
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24:duration=4",
		"-an", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", out)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cache test clip: %v: %s", err, raw)
	}
	return out
}

func cacheTestTimeline(assetRef string) *Timeline {
	return &Timeline{
		TimelineID: "tl_cache", ProductionRef: "prod_cache", FPS: 24, Width: 320, Height: 240,
		SampleRate: 48000, LoudnessTarget: -16, DurationSec: 4,
		Tracks: []Track{
			{Kind: TrackVideo, Order: 0, Clips: []Clip{
				{ClipID: "vc1", AssetRef: assetRef, TakeRef: "take_1", SourceInSec: 0, SourceOutSec: 2, TimelineStartSec: 0, DurationSec: 2, LineageRefs: []string{"shot_1"}},
				{ClipID: "vc2", AssetRef: assetRef, TakeRef: "take_1", SourceInSec: 2, SourceOutSec: 4, TimelineStartSec: 2, DurationSec: 2, LineageRefs: []string{"shot_2"}},
			}},
			{Kind: TrackDialogue, Order: 1}, {Kind: TrackVoiceover, Order: 2},
			{Kind: TrackAmbience, Order: 3}, {Kind: TrackMusic, Order: 4}, {Kind: TrackSubtitle, Order: 5},
		},
	}
}

// Unchanged clips reuse their encoded segment bytes across renders; only a
// changed source range produces a new cache key and a fresh encode.
func TestSegmentCacheReusesUnchangedClips(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	dir := t.TempDir()
	clip := cacheTestClip(t, dir)
	paths := map[string]string{"fas_cache": clip}
	tl := cacheTestTimeline("fas_cache")

	m1, err := BuildRenderPlan(RenderInput{Timeline: tl, AssetPaths: paths, OutputPath: filepath.Join(dir, "ep", "out1.mp4")})
	if err != nil {
		t.Fatal(err)
	}
	if err := ExecuteRender(m1); err != nil {
		t.Fatal(err)
	}
	mtimes := map[string]time.Time{}
	for _, seg := range m1.Segments {
		info, err := os.Stat(seg.Path)
		if err != nil {
			t.Fatal(err)
		}
		mtimes[seg.Key] = info.ModTime()
	}

	// Second render of the identical timeline: every segment is a cache hit.
	m2, err := BuildRenderPlan(RenderInput{Timeline: tl, AssetPaths: paths, OutputPath: filepath.Join(dir, "ep", "out2.mp4")})
	if err != nil {
		t.Fatal(err)
	}
	if err := ExecuteRender(m2); err != nil {
		t.Fatal(err)
	}
	for _, seg := range m2.Segments {
		info, err := os.Stat(seg.Path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(mtimes[seg.Key]) {
			t.Fatalf("segment %s was re-encoded on an unchanged timeline", seg.Key[:8])
		}
	}

	// Change only the second clip's source range: clip1 keeps its key, clip2
	// gets a new one (partial re-render).
	tl.Tracks[0].Clips[1].SourceInSec = 1
	tl.Tracks[0].Clips[1].SourceOutSec = 3
	m3, err := BuildRenderPlan(RenderInput{Timeline: tl, AssetPaths: paths, OutputPath: filepath.Join(dir, "ep", "out3.mp4")})
	if err != nil {
		t.Fatal(err)
	}
	if m3.Segments[0].Key != m1.Segments[0].Key {
		t.Fatal("unchanged clip must keep its cache key")
	}
	if m3.Segments[1].Key == m1.Segments[1].Key {
		t.Fatal("changed source range must produce a new cache key")
	}
	if err := ExecuteRender(m3); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(m3.Segments[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(mtimes[m1.Segments[0].Key]) {
		t.Fatal("unchanged clip was re-encoded during partial re-render")
	}
}
