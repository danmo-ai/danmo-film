package edl

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func sampleInput() CompileInput {
	return CompileInput{
		ProductionRef: "prod_ep1",
		FPS:           24, Width: 1080, Height: 1920,
		Shots: []ShotPlacement{
			{ShotID: "sh1", SceneID: "sc1", DurationSec: 4, Dialogue: []DialoguePlacement{
				{OccurrenceID: "d1", SpeakerRef: "c1", Text: "你终于来了。", StartSec: 0.5, EndSec: 2.5, Delivery: "on_camera"},
			}},
			{ShotID: "sh2", SceneID: "sc1", DurationSec: 3},
			{ShotID: "sh3", SceneID: "sc2", DurationSec: 5, Dialogue: []DialoguePlacement{
				{OccurrenceID: "d2", SpeakerRef: "c2", Text: "旁白覆盖整场。", Delivery: "offscreen", AssetRef: "fas_tts2", EstimatedSec: 2},
			}},
		},
		Takes: []GroupTake{
			{GroupID: "SG_sc1_01", ShotIDs: []string{"sh1", "sh2"}, AssetRef: "fas_v1", TakeRef: "take1", HasAudio: true, DurationSec: 7},
			{GroupID: "SG_sc2_01", ShotIDs: []string{"sh3"}, AssetRef: "fas_v2", TakeRef: "take2", DurationSec: 5},
		},
		Audio: []AudioAsset{{AssetRef: "fas_mus", Kind: TrackMusic, LoopToEnd: true, Gain: 0.3}},
	}
}

func TestCompileSixTracks(t *testing.T) {
	tl, err := Compile(sampleInput())
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(tl.Tracks) != 6 {
		t.Fatalf("want six tracks, got %d", len(tl.Tracks))
	}
	if tl.DurationSec != 12 {
		t.Fatalf("duration = %v, want 12", tl.DurationSec)
	}
	video := tl.Track(TrackVideo)
	if len(video.Clips) != 2 || video.Clips[1].TimelineStartSec != 7 {
		t.Fatalf("video placement wrong: %+v", video.Clips)
	}
	if !video.Clips[0].NativeAudio {
		t.Fatal("omni take must carry native audio")
	}
	if d := tl.Track(TrackDialogue); len(d.Clips) != 0 {
		t.Fatal("native-audio dialogue must not double a TTS clip")
	}
	vo := tl.Track(TrackVoiceover)
	if len(vo.Clips) != 1 || vo.Clips[0].TimelineStartSec != 7 || vo.Clips[0].AssetRef != "fas_tts2" {
		t.Fatalf("voiceover placement wrong: %+v", vo.Clips)
	}
	if m := tl.Track(TrackMusic); len(m.Clips) != 1 || m.Clips[0].DurationSec != 12 {
		t.Fatalf("music bed must span the episode: %+v", m.Clips)
	}
	if s := tl.Track(TrackSubtitle); len(s.Cues) != 2 || s.Cues[1].StartSec != 7 {
		t.Fatalf("subtitle cues wrong: %+v", s.Cues)
	}
}

func TestCompileFailsOnUncoveredShot(t *testing.T) {
	in := sampleInput()
	in.Takes = in.Takes[:1]
	if _, err := Compile(in); err == nil || !strings.Contains(err.Error(), "no accepted take") {
		t.Fatalf("want uncovered-shot error, got %v", err)
	}
}

func TestCompileFailsOnDoubleCoverage(t *testing.T) {
	in := sampleInput()
	in.Takes = append(in.Takes, GroupTake{GroupID: "SG_dup", ShotIDs: []string{"sh2"}, AssetRef: "fas_v3"})
	if _, err := Compile(in); err == nil || !strings.Contains(err.Error(), "covered by both") {
		t.Fatalf("want double-coverage error, got %v", err)
	}
}

func TestCompileFailsOnDialogueOverflow(t *testing.T) {
	in := sampleInput()
	in.Shots[0].Dialogue[0].EndSec = 9
	if _, err := Compile(in); err == nil || !strings.Contains(err.Error(), "exceeds shot") {
		t.Fatalf("want dialogue overflow error, got %v", err)
	}
}

// The measured take duration, not the planned shot sum, drives the timeline:
// a provider that returns a longer first group must push every later clip, cue
// and dialogue window instead of silently truncating or desyncing.
func TestCompileUsesMeasuredTakeDuration(t *testing.T) {
	in := sampleInput()
	in.Takes[0].DurationSec = 8.2 // planned 4+3=7
	in.Takes[1].DurationSec = 4   // planned 5
	tl, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if tl.DurationSec != 12.2 {
		t.Fatalf("duration = %v, want the measured 12.2", tl.DurationSec)
	}
	video := tl.Track(TrackVideo)
	if video.Clips[0].DurationSec != 8.2 || video.Clips[0].SourceOutSec != 8.2 {
		t.Fatalf("first clip must play the full measured take: %+v", video.Clips[0])
	}
	if video.Clips[1].TimelineStartSec != 8.2 {
		t.Fatalf("second clip starts at %v, want 8.2", video.Clips[1].TimelineStartSec)
	}
	if s := tl.Track(TrackSubtitle); s.Cues[1].StartSec != 8.2 {
		t.Fatalf("subtitle must follow the measured clock, got %+v", s.Cues[1])
	}
	if vo := tl.Track(TrackVoiceover); vo.Clips[0].TimelineStartSec != 8.2 {
		t.Fatalf("voiceover must follow the measured clock, got %+v", vo.Clips[0])
	}
	// Inside a multi-shot group the planned durations become relative shares.
	if got := tl.Track(TrackSubtitle).Cues[0].StartSec; math.Abs(got-0.5*(8.2/7)) > 1e-9 {
		t.Fatalf("shot-internal dialogue offset = %v, want the scaled %v", got, 0.5*(8.2/7))
	}
}

func TestCompileFailsOnUnmeasuredTake(t *testing.T) {
	in := sampleInput()
	in.Takes[0].DurationSec = 0
	if _, err := Compile(in); err == nil || !strings.Contains(err.Error(), "no measured media duration") {
		t.Fatalf("want measured-duration error, got %v", err)
	}
}

func TestCompilePlacesShotAmbienceOnMeasuredClock(t *testing.T) {
	in := sampleInput()
	in.Takes[0].DurationSec = 10
	in.Shots[2].AmbienceAssetRef = "fas_rain"
	tl, err := Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	beds := tl.Track(TrackAmbience).Clips
	if len(beds) != 1 || beds[0].TimelineStartSec != 10 || beds[0].DurationSec != 5 {
		t.Fatalf("ambience must follow the measured shot window: %+v", beds)
	}
}

func TestBuildRenderPlanDeterministic(t *testing.T) {
	tl, err := Compile(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{
		"fas_v1": "/tmp/v1.mp4", "fas_v2": "/tmp/v2.mp4",
		"fas_tts2": "/tmp/tts2.wav", "fas_mus": "/tmp/mus.wav",
	}
	out := filepath.Join(t.TempDir(), "ep1.mp4")
	m1, err := BuildRenderPlan(RenderInput{Timeline: tl, AssetPaths: paths, OutputPath: out})
	if err != nil {
		t.Fatalf("render plan: %v", err)
	}
	m2, err := BuildRenderPlan(RenderInput{Timeline: tl, AssetPaths: paths, OutputPath: out})
	if err != nil {
		t.Fatal(err)
	}
	if m1.ManifestID != m2.ManifestID {
		t.Fatal("identical inputs must produce the same manifest id")
	}
	joined := strings.Join(m1.FFmpegArgs, " ")
	for _, want := range []string{"-f concat", "amix=inputs=3", "loudnorm=I=-14.0", "adelay=7000|7000"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("ffmpeg args missing %q: %s", want, joined)
		}
	}
	if len(m1.Segments) != 2 {
		t.Fatalf("two contiguous takes must produce two cache segments, got %d", len(m1.Segments))
	}
	// Subtitles: burned ASS on libass builds, soft mov_text track otherwise.
	if !strings.Contains(joined, "subtitles-") && !strings.Contains(joined, "mov_text") {
		t.Fatalf("ffmpeg args missing subtitle delivery: %s", joined)
	}
	if len(m1.TakeLineage) != 2 {
		t.Fatalf("take lineage = %v", m1.TakeLineage)
	}
}

func TestBuildRenderPlanFailsOnMissingAsset(t *testing.T) {
	tl, err := Compile(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	_, err = BuildRenderPlan(RenderInput{Timeline: tl, AssetPaths: map[string]string{}, OutputPath: "/tmp/x.mp4"})
	if err == nil || !strings.Contains(err.Error(), "no resolved local path") {
		t.Fatalf("want missing-asset error, got %v", err)
	}
}
