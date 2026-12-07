package port

import (
	"strings"
	"testing"
)

func controlledVideoCompileInput() OmniGroupInput {
	return OmniGroupInput{
		GroupID: "group-1", GroupVersion: "direction-v7", SceneRef: "scene-1",
		InputManifest: "sha256:locked-input", ScenePrompt: "locked scene prompt",
		Shots: []OmniShotInput{{ShotRef: "shot-1", SceneRef: "scene-1", DurationSec: 6}},
	}
}

func TestCompileControlledVideoInputsAndManifest(t *testing.T) {
	capability := controlledVideoTestCapability()
	input := controlledVideoCompileInput()
	input.StartFrameAssetRef = "fas_start_v1"
	input.Shots[0].EndFrameAssetRef = "fas_end_v2"
	capability.LastFrame = true
	compiled, err := CompileOmniGroup(input, SemanticKeyframedShot, "test/controlled-video-test", capability)
	if err != nil {
		t.Fatal(err)
	}
	if len(compiled.Request.References) != 2 {
		t.Fatalf("compiled references = %+v, want start and end frame", compiled.Request.References)
	}
	roles := map[string]string{}
	for _, ref := range compiled.Request.References {
		roles[ref.Role] = ref.AssetRef
	}
	if roles["start_frame"] != "fas_start_v1" || roles["end_frame"] != "fas_end_v2" {
		t.Fatalf("compiled controlled refs = %+v", compiled.Request.References)
	}

	input.Shots[0].EndFrameAssetRef = "fas_end_v3"
	changed, err := CompileOmniGroup(input, SemanticKeyframedShot, "test/controlled-video-test", capability)
	if err != nil {
		t.Fatal(err)
	}
	if changed.RequestHash == compiled.RequestHash || changed.Request.GroupManifest == compiled.Request.GroupManifest {
		t.Fatal("changing a controlled-video asset ref must change manifest and request hash")
	}

	input.Shots[0].EndFrameAssetRef = "fas_end_v2"
	capability.LastFrame = false
	if _, err := CompileOmniGroup(input, SemanticKeyframedShot, "test/controlled-video-test", capability); err == nil || !strings.Contains(err.Error(), "last_frame") {
		t.Fatalf("compile without last_frame capability error = %v", err)
	}
}

func TestCompileVideoExtendAndInputConflicts(t *testing.T) {
	capability := controlledVideoTestCapability()
	input := controlledVideoCompileInput()
	if _, err := CompileOmniGroup(input, SemanticVideoExtend, "test/controlled-video-test", capability); err == nil || !strings.Contains(err.Error(), "source_video") {
		t.Fatalf("compile without source_video error = %v", err)
	}
	input.SourceVideoAssetRef = "fas_source_v5"
	compiled, err := CompileOmniGroup(input, SemanticVideoExtend, "test/controlled-video-test", capability)
	if err != nil {
		t.Fatal(err)
	}
	if got := compiled.Request.References[0]; got.Role != "source_video" || got.Kind != "video" || got.AssetRef != "fas_source_v5" {
		t.Fatalf("compiled source ref = %+v", got)
	}

	input.Shots[0].SourceVideoAssetRef = "fas_source_other"
	if _, err := CompileOmniGroup(input, SemanticVideoExtend, "test/controlled-video-test", capability); err == nil || !strings.Contains(err.Error(), "conflicting source_video") {
		t.Fatalf("conflicting source bindings error = %v", err)
	}

	input = controlledVideoCompileInput()
	input.Shots[0].StartFrameAssetRef = "fas_start_v1"
	input.References = []OmniReference{{AssetRef: "fas_start_v1", Kind: "image", Role: "start_frame", PromptAlias: "start"}}
	compiled, err = CompileOmniGroup(input, SemanticKeyframedShot, "test/controlled-video-test", capability)
	if err != nil {
		t.Fatal(err)
	}
	if len(compiled.Request.References) != 1 {
		t.Fatalf("duplicate explicit binding was not collapsed: %+v", compiled.Request.References)
	}
}

func TestCompileControlledVideoRejectsEditorialMultishot(t *testing.T) {
	input := controlledVideoCompileInput()
	input.Shots = append(input.Shots, OmniShotInput{ShotRef: "shot-2", SceneRef: "scene-1", DurationSec: 4})
	if _, err := CompileOmniGroup(input, SemanticKeyframedShot, "test/controlled-video-test", controlledVideoTestCapability()); err == nil || !strings.Contains(err.Error(), "exactly one continuous editorial shot") {
		t.Fatalf("editorial cuts must not be hidden inside a provider group: %v", err)
	}
}

func TestCompileOmniGroupRendersAndHashesBlocking(t *testing.T) {
	input := controlledVideoCompileInput()
	input.ScenePrompt = "茶室双人戏"
	input.Shots[0].Action = "两人隔桌对视"
	input.Shots[0].Blocking = "开始：林夏，画面左；青山，画面右"
	compiled, err := CompileOmniGroup(input, SemanticOmniMultishot, "test/controlled-video-test", controlledVideoTestCapability())
	if err != nil {
		t.Fatal(err)
	}
	if compiled.Request.ShotSpecs[0].Blocking != input.Shots[0].Blocking {
		t.Fatalf("compiled shot spec lost blocking: %+v", compiled.Request.ShotSpecs[0])
	}
	for _, want := range []string{"站位约束（画面左右以观众视角为准）", "林夏，画面左；青山，画面右"} {
		if !strings.Contains(compiled.Request.ScenePrompt, want) {
			t.Fatalf("scene prompt missing %q:\n%s", want, compiled.Request.ScenePrompt)
		}
	}

	changedInput := input
	changedInput.Shots = append([]OmniShotInput(nil), input.Shots...)
	changedInput.Shots[0].Blocking = "开始：林夏，画面右；青山，画面左"
	changed, err := CompileOmniGroup(changedInput, SemanticOmniMultishot, "test/controlled-video-test", controlledVideoTestCapability())
	if err != nil {
		t.Fatal(err)
	}
	if changed.RequestHash == compiled.RequestHash || changed.Request.GroupManifest == compiled.Request.GroupManifest {
		t.Fatal("changing blocking must invalidate both the request hash and group manifest")
	}
}
