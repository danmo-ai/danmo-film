package edl

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPureEditsPreserveLineageAndInput(t *testing.T) {
	timeline, err := Compile(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	original := timeline.Clone()
	if err := timeline.SplitClip(TrackVideo, "vc_SG_sc1_01", 3, "vc_second"); err != nil {
		t.Fatal(err)
	}
	video := timeline.Track(TrackVideo)
	if len(video.Clips) != 3 || video.Clips[0].SourceOutSec != 3 || video.Clips[1].SourceInSec != 3 {
		t.Fatalf("split ranges wrong: %+v", video.Clips)
	}
	for _, cl := range video.Clips[:2] {
		if cl.TakeRef != "take1" || len(cl.LineageRefs) != 3 {
			t.Fatalf("split lost lineage: %+v", cl)
		}
	}
	if len(original.Track(TrackVideo).Clips) != 2 {
		t.Fatal("pure edit mutated its input")
	}
	if err := timeline.DeleteClip(TrackVideo, "vc_second"); err != nil {
		t.Fatal(err)
	}
	if got := timeline.Track(TrackVideo).Clips[1].TimelineStartSec; got != 7 {
		t.Fatalf("video delete must preserve the gap, got %.3f", got)
	}
	timeline.Track(TrackVoiceover).Clips = nil
	timeline.Track(TrackSubtitle).Cues = nil
	timeline.Track(TrackMusic).Clips = nil
	if err := timeline.ReorderClip(TrackVideo, "vc_SG_sc2_01", 0, false); err != nil {
		t.Fatal(err)
	}
	if got := timeline.Track(TrackVideo).Clips[0].TakeRef; got != "take2" {
		t.Fatalf("reorder got take %q", got)
	}
}

func TestLinkedDialogueAndSubtitlesFollowEdits(t *testing.T) {
	timeline, err := Compile(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	if got := timeline.Track(TrackVoiceover).Clips[0].TimelineStartSec; got != 7 {
		t.Fatalf("initial voiceover %.2f", got)
	}
	if err := timeline.ReorderClip(TrackVideo, "vc_SG_sc2_01", 0, false); err != nil {
		t.Fatal(err)
	}
	if got := timeline.Track(TrackVoiceover).Clips[0].TimelineStartSec; got != 0 {
		t.Fatalf("voiceover did not follow reordered take: %.2f", got)
	}
	if got := timeline.Track(TrackSubtitle).Cues[0].StartSec; got != 0 {
		t.Fatalf("subtitle did not follow reordered take: %.2f", got)
	}
	if err := timeline.DeleteClip(TrackVideo, "vc_SG_sc2_01"); err != nil {
		t.Fatal(err)
	}
	if len(timeline.Track(TrackVoiceover).Clips) != 0 {
		t.Fatal("excluded take retained voiceover")
	}
	for _, cue := range timeline.Track(TrackSubtitle).Cues {
		if cue.TakeRef == "take2" {
			t.Fatal("excluded take retained subtitle")
		}
	}
}

func TestSplitRemovesUncoveredLinkedRange(t *testing.T) {
	timeline, err := Compile(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := timeline.SplitClip(TrackVideo, "vc_SG_sc1_01", 1, "vc_second"); err != nil {
		t.Fatal(err)
	}
	for _, cue := range timeline.Track(TrackSubtitle).Cues {
		if cue.TakeRef == "take1" && cue.StartSec >= 1 && cue.StartSec < 3 {
			t.Fatalf("cut source interval retained subtitle: %+v", cue)
		}
	}
}

func TestAudioSubtitleAndSourceValidation(t *testing.T) {
	timeline, err := Compile(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	gain, fadeIn, fadeOut, native := 0.4, 0.5, 0.75, false
	if err := timeline.SetClipAudio(TrackVideo, "vc_SG_sc1_01", &gain, &fadeIn, &fadeOut, &native); err != nil {
		t.Fatal(err)
	}
	if err := timeline.SetClipMuted(TrackVoiceover, "ac_sh3_1", true); err != nil {
		t.Fatal(err)
	}
	if err := timeline.MoveClip(TrackVoiceover, "ac_sh3_1", 8); err != nil {
		t.Fatal(err)
	}
	if err := timeline.UpsertSubtitle(Cue{CueID: "new", StartSec: 3, EndSec: 4, Text: "new"}); err != nil {
		t.Fatal(err)
	}
	if err := timeline.DeleteSubtitle("new"); err != nil {
		t.Fatal(err)
	}
	if err := timeline.ValidateSources([]SourceDuration{{AssetRef: "fas_v1", Sec: 4}}); err == nil || !strings.Contains(err.Error(), "exceeds known source") {
		t.Fatalf("expected source bound error, got %v", err)
	}
	bad := timeline.Clone()
	bad.Track(TrackVideo).Clips[0].AssetRef = "https://example.com/video.mp4"
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "fas_") {
		t.Fatalf("expected local asset error, got %v", err)
	}
	overlap := timeline.Clone()
	overlap.Track(TrackVideo).Clips[1].TimelineStartSec = 0
	if err := overlap.Validate(); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected order/overlap error, got %v", err)
	}
}

func TestRenderHonorsGapsFadesGainAndMute(t *testing.T) {
	timeline, err := Compile(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	gain, fadeIn, fadeOut := 0.4, 0.5, 0.75
	// Move the whole second take two seconds later, including linked audio.
	if err := timeline.SetVideoClipPosition("vc_SG_sc2_01", 9); err != nil {
		t.Fatal(err)
	}
	if err := timeline.SetClipAudio(TrackVideo, "vc_SG_sc1_01", &gain, &fadeIn, &fadeOut, nil); err != nil {
		t.Fatal(err)
	}
	if err := timeline.SetClipMuted(TrackVoiceover, "ac_sh3_1", true); err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{"fas_v1": "/tmp/v1.mp4", "fas_v2": "/tmp/v2.mp4", "fas_tts2": "/tmp/tts.wav", "fas_mus": "/tmp/music.wav"}
	manifest, err := BuildRenderPlan(RenderInput{Timeline: timeline, AssetPaths: paths, OutputPath: filepath.Join(t.TempDir(), "out.mp4")})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(manifest.FFmpegArgs, " ")
	for _, want := range []string{"volume=0.400000", "afade=t=in", "afade=t=out:st=6.250:d=0.750", "trim=duration=14.000"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("render args missing %q: %s", want, joined)
		}
	}
	// Gaps are cached black segments, not inline color sources.
	gapFound := false
	for _, seg := range manifest.Segments {
		if seg.Gap {
			gapFound = true
			segArgs := strings.Join(seg.FFmpegArgs, " ")
			if !strings.Contains(segArgs, "color=c=black") || !strings.Contains(segArgs, "d=2.000") {
				t.Fatalf("gap segment args = %s", segArgs)
			}
		}
	}
	if !gapFound {
		t.Fatal("timeline gap must produce a black cache segment")
	}
	if !strings.Contains(joined, "tts.wav") {
		t.Fatal("muted clips still resolve local assets; only their audio leaves the mix")
	}
	if regexp.MustCompile(`\[\d+:a\][^;]*adelay=9000\|9000`).MatchString(joined) {
		t.Fatal("muted voiceover must not enter the mix")
	}
	if manifest.DurationSec != 14 {
		t.Fatalf("gap must extend episode to 14, got %.3f", manifest.DurationSec)
	}
	if err := timeline.SetClipMuted(TrackVoiceover, "ac_sh3_1", false); err != nil {
		t.Fatal(err)
	}
	unmuted, err := BuildRenderPlan(RenderInput{Timeline: timeline, AssetPaths: paths, OutputPath: filepath.Join(t.TempDir(), "with-voice.mp4")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(unmuted.FFmpegArgs, " "), "adelay=9000|9000") {
		t.Fatal("unmuted voiceover must retain its timeline position")
	}
}

func TestRenderManifestChangesWithEdit(t *testing.T) {
	timeline, err := Compile(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{"fas_v1": "/tmp/v1.mp4", "fas_v2": "/tmp/v2.mp4", "fas_tts2": "/tmp/tts.wav", "fas_mus": "/tmp/music.wav"}
	first, err := BuildRenderPlan(RenderInput{Timeline: timeline, AssetPaths: paths, OutputPath: "/tmp/first.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	if err := timeline.SetClipMuted(TrackMusic, "bed_music_01", true); err != nil {
		t.Fatal(err)
	}
	second, err := BuildRenderPlan(RenderInput{Timeline: timeline, AssetPaths: paths, OutputPath: "/tmp/" + first.ManifestID + ".mp4"})
	if err != nil {
		t.Fatal(err)
	}
	if first.TimelineHash == second.TimelineHash || first.ManifestID == second.ManifestID {
		t.Fatal("edit must produce a distinct timeline and manifest identity")
	}
}

func TestLineageRegistryRejectsForeignTake(t *testing.T) {
	timeline, err := Compile(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	registry := SourceRegistry{
		Takes:       map[string]SourceTake{"take1": {AssetRef: "fas_v1", ShotIDs: []string{"sh1", "sh2"}}},
		Shots:       map[string]bool{"sh1": true, "sh2": true, "sh3": true},
		AssetRefs:   map[string]bool{"fas_v1": true, "fas_v2": true, "fas_tts2": true, "fas_mus": true},
		Occurrences: map[string]bool{"d1": true, "d2": true},
	}
	if err := timeline.ValidateLineage(registry); err == nil || !strings.Contains(err.Error(), "take2") {
		t.Fatalf("expected rejected take2, got %v", err)
	}
	registry.Takes["take2"] = SourceTake{AssetRef: "fas_v2", ShotIDs: []string{"sh3"}}
	if err := timeline.ValidateLineage(registry); err != nil {
		t.Fatal(err)
	}
}
