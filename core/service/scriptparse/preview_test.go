package scriptparse

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

// previewInstructionLLM answers the single-blueprint contracts deterministically:
// one episode story bundle, one story review, one episode direction bundle and
// one direction review. It records every request so tests can prove instruction
// scoping and prompt parity with BuildProcessPreview.
type previewInstructionLLM struct {
	requests []port.LLMChatRequest
}

func (m *previewInstructionLLM) ID() string      { return "preview-test" }
func (m *previewInstructionLLM) Available() bool { return true }
func (m *previewInstructionLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.requests = append(m.requests, req)
	system := req.Messages[0].Content
	var content string
	switch {
	case strings.Contains(system, "episode story editor"):
		content = `{"global":{"logline":"行者雨夜穿林回望","genre":"悬疑短剧","core_conflict":"去留","mood":"冷峻","style_anchor":"雨夜青灰","character_arc":"行者从犹豫到决意","characters":[{"character_id":"char_xing","name":"行者","role":"protagonist","decision":"create","scope":"episode","visual_identity":"清瘦长脸","looks":[{"label":"青衫","wardrobe":"青色长衫"}]}],"locations":[{"location_id":"loc_bamboo","name":"竹林","decision":"create","scope":"episode","looks":[{"label":"夜竹林","body":"雨中的幽暗竹林"}]}],"global_beats":[{"beat_id":"GB01","scene_id":"S001","event":"雨中回望"}]},"scenes":{"S001":{"dramatic_function":"夜行","entry_state":"入林","exit_state":"回望来路","confidence":"high","heading":"内景 竹林 夜","int_ext":"INT","story_time":"夜","story_day":"D1","weather":"雨","location_id":"loc_bamboo","location_look_id":"loc_bamboo_default","scene_space":{"space_id":"sp_loc_bamboo","location_id":"loc_bamboo","name":"竹林","units":"m","up_axis":"z","anchors":[{"anchor_id":"ground_origin","name":"地面原点","position":{"x":0,"y":0,"z":0}},{"anchor_id":"cam_main","name":"林外机位","position":{"x":0,"y":-2,"z":1.6}},{"anchor_id":"target_walker","name":"行者目标","position":{"x":0,"y":0,"z":1.2}},{"anchor_id":"mark_walker","name":"行走路径点","position":{"x":0,"y":0,"z":0}}]},"cast_present":["行者"],"action_occurrences":[{"occurrence_id":"S001_A01","character_id":"char_xing","text":"行者走过雨中，回望来路。"}],"beats":[{"source_event":"行者走过雨中回望","occurrence_ids":["S001_A01"],"source_start_line":2,"source_end_line":2}]}}}`
	case strings.Contains(system, "episode director"):
		content = `{"scenes":{"S001":{"shot_designs":[{"shot_size":"全景","camera_angle":"平视","camera_movement":"static","composition":"林中纵深","visual_action":"行者走过雨中，回望来路","duration_sec":6,"spatial_intent":{"space_id":"sp_loc_bamboo","camera_station_id":"cam_main","camera_target_id":"target_walker","lens_mm":35,"aspect_ratio":0.5625,"entry_marks":[{"character_id":"char_xing","anchor_id":"mark_walker","gaze_ref":"target_walker"}]},"source_beat_ids":["S001_B01"],"cast_bindings":[{"character_id":"char_xing","look_id":"char_xing_default"}],"location_id":"loc_bamboo","location_look_id":"loc_bamboo_default","start_state":"入林","end_state":"回望"}],"shot_execution":[{"shot_id":"S001_SH01","lighting":{"motivated_source":"月光","direction":"侧光"},"performance_plans":[{"character_id":"char_xing","start_pose":"行走","action_beats":[{"start_sec":0,"end_sec":3,"action":"回望来路"}]}],"audio":{"mode":"native_audio","ambience":"雨声"}}],"generation_packages":[{"shot_id":"S001_SH01","start_visual":"雨中竹林","end_visual":"行者回望来路","video_prompt":"行者雨中穿林回望","negative_prompt":"现代物件"}]}}}`
	case strings.Contains(system, "independent whole-story editor"), strings.Contains(system, "independent director reviewer"):
		content = `{"issues":[]}`
	default:
		return port.LLMChatResponse{}, fmt.Errorf("unexpected preview prompt: %s", system)
	}
	return port.LLMChatResponse{Content: content, Done: true}, nil
}

func TestBuildProcessPreviewIncludesFieldContextAndLastError(t *testing.T) {
	existing, err := Preprocess("内景 竹林 夜\n行者走过雨中，回望来路。", "夜行")
	if err != nil {
		t.Fatal(err)
	}
	existing.StoryMap = &StoryMap{Logline: "行者回望来路"}
	existing.Workflow.Stage = StageStoryScenes
	existing.Workflow.Status = "failed"
	existing.Workflow.Error = "provider timeout"
	packet, err := BuildProcessPreview(ProcessPreviewOpts{
		Existing: existing,
		ExistingRoster: &ExistingRoster{
			Characters: []ExistingCharacter{{ID: "char_1", Name: "行者", VisualIdentity: "青衫"}},
		},
		RerunStage: StageStoryScenes,
	})
	if err != nil {
		t.Fatal(err)
	}
	if packet.LastError != "provider timeout" || packet.ResumeStage != StageStoryScenes {
		t.Fatalf("missing retry context: %+v", packet)
	}
	if len(packet.Blocks) != 2 || !strings.Contains(packet.Blocks[1].Content, "青衫") {
		t.Fatalf("entity fields missing: %+v", packet.Blocks)
	}
	for _, block := range packet.Blocks {
		if block.ID == "instructions" || block.ID == "progress" || block.ID == "checkpoint" {
			t.Fatalf("unexpected preview block %s", block.ID)
		}
	}
	// A story rerun converges on the full blueprint: story bundle + review, then
	// the direction shot list and the direction execution pass, then the review.
	if packet.Kind != "parse_to_blueprint" {
		t.Fatalf("kind=%s", packet.Kind)
	}
	wantStages := []string{StageStoryScenes, StageStoryReview, StageDirectionScenes, StageDirectionScenes, StageDirectionReview}
	if len(packet.Calls) != len(wantStages) {
		t.Fatalf("expected the five blueprint stage calls: %+v", packet.Calls)
	}
	for i, call := range packet.Calls {
		if call.Stage != wantStages[i] || call.ID != wantStages[i] || call.MaxCalls != 2 {
			t.Fatalf("call %d mismatch: %+v", i, call)
		}
	}
	if !strings.Contains(packet.Calls[0].User, "scene_id") || !strings.Contains(packet.Calls[0].User, "numbered_text") {
		t.Fatalf("execution prompt not shared: %+v", packet.Calls[0])
	}
	if packet.Policy.MinCalls != 5 || packet.Policy.MaxCalls != 10 || !packet.Policy.NoAutoCommit {
		t.Fatalf("unexpected run contract: %+v", packet)
	}
}

func TestProcessInstructionIsScopedToRun(t *testing.T) {
	llm := &previewInstructionLLM{}
	pipe, err := Preprocess("内景 竹林 夜\n行者走过雨中，回望来路。", "夜行")
	if err != nil {
		t.Fatal(err)
	}
	_, err = RunProcess(WithRunInstruction(context.Background(), "保留原文，不新增人物"), llm, ProcessOpts{
		ScriptText: pipe.SourceDocument.Text,
		Existing:   pipe,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// One episode story bundle call leads the blueprint; every stage prompt
	// carries the run instruction, never the source canon.
	if len(llm.requests) != 5 || len(llm.requests[0].Messages) != 2 {
		t.Fatalf("expected the five blueprint calls: %+v", llm.requests)
	}
	if !strings.Contains(llm.requests[0].Messages[0].Content, "episode story editor") {
		t.Fatalf("first call must be the episode story bundle: %+v", llm.requests[0].Messages[0])
	}
	for i, req := range llm.requests {
		if !strings.Contains(req.Messages[1].Content, "保留原文，不新增人物") {
			t.Fatalf("instruction not forwarded to call %d: %+v", i, req.Messages[1])
		}
	}
	if strings.Contains(pipe.SourceDocument.Text, "保留原文") {
		t.Fatal("instruction leaked into source canon")
	}
	if got := appendRunInstruction(context.Background(), "source"); got != "source" {
		t.Fatalf("instruction leaked across runs: %q", got)
	}
	breakdownPrompt := "SceneID: S001\nNumbered scene text: 1|行者"
	if got := appendRunInstruction(WithRunInstruction(context.Background(), "不要新增道具"), breakdownPrompt); !strings.Contains(got, "不要新增道具") || !strings.HasPrefix(got, breakdownPrompt) {
		t.Fatalf("stage instruction missing: %q", got)
	}
}

func TestPreviewInstructionMatchesExecutionPrompt(t *testing.T) {
	pipe, err := Preprocess("内景 竹林 夜\n行者走过雨中，回望来路。", "夜行")
	if err != nil {
		t.Fatal(err)
	}
	packet, err := BuildProcessPreview(ProcessPreviewOpts{Existing: pipe, RerunStage: StageStoryScenes, Instruction: "不要新增人物"})
	if err != nil {
		t.Fatal(err)
	}
	if len(packet.Calls) == 0 || packet.Calls[0].Stage != StageStoryScenes || !strings.Contains(packet.Calls[0].User, "不要新增人物") {
		t.Fatalf("preview missing instruction: %+v", packet)
	}
	want := appendRunInstruction(WithRunInstruction(context.Background(), "不要新增人物"), episodeStoryPrompt(pipe, pipe.SceneIndex, nil, true))
	if packet.Calls[0].User != want {
		t.Fatalf("preview and execution prompt diverged")
	}
}

func TestRepairRequestPreviewMatchesBuilder(t *testing.T) {
	pipe, err := Preprocess("内景 竹林 夜\n行者走过雨中，回望来路。", "夜行")
	if err != nil {
		t.Fatal(err)
	}
	pipe.RuleFindings = []RuleFinding{{
		FindingID: "f1", ArtifactID: "SCENE_BREAKDOWN_S001", FieldPath: "heading",
		NeedsLLM: true, Problem: "场次标题缺失",
	}}
	packet, err := BuildRepairRequestPreview(pipe, []string{"f1"}, "使用原文场景标题")
	if err != nil {
		t.Fatal(err)
	}
	if len(packet.Calls) != 1 || !strings.Contains(packet.Calls[0].User, "使用原文场景标题") || packet.Policy.MaxCalls != 1 {
		t.Fatalf("repair preview not exact: %+v", packet)
	}
	prompt, err := buildRepairArtifactPrompt(pipe, CollectRepairTargets(pipe), "使用原文场景标题")
	if err != nil || packet.Calls[0].User != prompt {
		t.Fatalf("repair preview and execution diverged: %v", err)
	}
}

func TestBuildProcessPreviewRejectsEmptyScript(t *testing.T) {
	if _, err := BuildProcessPreview(ProcessPreviewOpts{}); err == nil {
		t.Fatal("expected short source validation")
	}
}

func TestBuildProcessPreviewBlueprintIgnoresExistingApproval(t *testing.T) {
	existing, err := Preprocess("内景 竹林 夜\n行者走过雨中，回望来路。\n\n外景 山路 日\n行者继续前行。", "夜行")
	if err != nil {
		t.Fatal(err)
	}
	existing.StoryMap = &StoryMap{Logline: "旧"}
	existing.EntityRegistry = &EntityRegistry{Characters: []RegistryCharacter{{Name: "旧角色"}}}
	existing.Workflow.FactsApproved = true
	existing.Continuity = &ContinuityReport{}
	packet, err := BuildProcessPreview(ProcessPreviewOpts{
		ScriptText: existing.SourceDocument.Text,
		Title:      "夜行",
		Existing:   existing,
		ExistingRoster: &ExistingRoster{
			Characters: []ExistingCharacter{{ID: "char_1", Name: "行者"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if packet.Kind != "parse_to_blueprint" {
		t.Fatalf("kind=%s", packet.Kind)
	}
	if !strings.Contains(packet.Blocks[1].Content, "行者") {
		t.Fatalf("roster should still be injected: %+v", packet.Blocks[1])
	}
	stages := map[string]int{}
	for _, call := range packet.Calls {
		stages[call.Stage]++
	}
	if stages[StageStoryScenes] != 1 || stages[StageStoryReview] != 1 || stages[StageDirectionScenes] != 2 || stages[StageDirectionReview] != 1 {
		t.Fatalf("a fresh blueprint must plan story once, direction twice (shot list + execution) and review once, got %+v", stages)
	}
	// The carried global skeleton is locked: the story bundle must omit it.
	if !strings.Contains(packet.Calls[0].User, `omit "global"`) {
		t.Fatalf("existing global must be omitted from regeneration: %+v", packet.Calls[0])
	}
}

func TestBuildProcessPreviewBlueprintPlansOneEpisodeBundle(t *testing.T) {
	packet, err := BuildProcessPreview(ProcessPreviewOpts{
		ScriptText: "内景 竹林 夜\n行者走过雨中，回望来路。\n\n外景 山路 日\n行者继续前行。",
		Title:      "夜行",
	})
	if err != nil {
		t.Fatal(err)
	}
	if packet.Kind != "parse_to_blueprint" {
		t.Fatalf("kind=%s", packet.Kind)
	}
	stages := map[string]int{}
	for _, call := range packet.Calls {
		stages[call.Stage]++
	}
	// One episode-wide call per generation pass — never one call per scene.
	if stages[StageStoryScenes] != 1 || stages[StageStoryReview] != 1 || stages[StageDirectionScenes] != 2 || stages[StageDirectionReview] != 1 || len(packet.Calls) != 5 {
		t.Fatalf("expected one bundle call per pass, got %+v from %+v", stages, packet.Calls)
	}
	if !strings.Contains(packet.Calls[0].User, `"scene_id":"S001"`) || !strings.Contains(packet.Calls[0].User, `"scene_id":"S002"`) {
		t.Fatalf("story bundle must cover every scene: %+v", packet.Calls[0])
	}
	if !strings.Contains(packet.Calls[0].System, `"global": GlobalSkeletonDTO`) {
		t.Fatalf("fresh run must request the global skeleton: %+v", packet.Calls[0])
	}
	for _, block := range packet.Blocks {
		if block.ID == "instructions" || block.ID == "checkpoint" || block.ID == "progress" {
			t.Fatalf("unexpected block %s", block.ID)
		}
	}
}

func TestBuildProcessPreviewDirectionUsesSceneScope(t *testing.T) {
	pipe, err := Preprocess("内景 竹林 夜\n行者走过雨中，回望来路。", "夜行")
	if err != nil {
		t.Fatal(err)
	}
	pipe.SceneArtifacts["S001"].Analysis = &SceneAnalysis{SceneID: "S001", Beats: []SceneBeat{{BeatID: "S001_B01"}}}
	pipe.SceneArtifacts["S001"].Breakdown = &SceneBreakdown{SceneID: "S001"}
	pipe.AuditReport = &AuditReport{ArtifactID: "DIRECTION_REVIEW_" + pipe.VersionID, SourceVersionID: pipe.VersionID}
	packet, err := BuildProcessPreview(ProcessPreviewOpts{
		Existing: pipe, RerunStage: StageDirectionScenes, OnlySceneIDs: []string{"S001"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// A scoped direction rerun plans both passes, each limited to that scene.
	if len(packet.Calls) != 2 || packet.Calls[0].Stage != StageDirectionScenes || packet.Calls[1].Stage != StageDirectionScenes {
		t.Fatalf("expected the two scoped direction passes, got %+v", packet.Calls)
	}
	if packet.Policy.MinCalls != 2 || packet.Policy.MaxCalls != 4 {
		t.Fatalf("unexpected scoped budget: %+v", packet.Policy)
	}
}

func TestBuildProcessPreviewExplicitFullRerunIncludesCompletedScenes(t *testing.T) {
	pipe, err := Preprocess("内景 竹林 夜\n行者走过雨中，回望来路。", "夜行")
	if err != nil {
		t.Fatal(err)
	}
	pipe.SceneArtifacts["S001"].Breakdown = &SceneBreakdown{SceneID: "S001"}
	pipe.SceneChangeSet = []SceneChange{{SceneID: "S001", Status: "unchanged"}}
	packet, err := BuildProcessPreview(ProcessPreviewOpts{Existing: pipe, RerunStage: StageStoryScenes})
	if err != nil {
		t.Fatal(err)
	}
	if len(packet.Calls) == 0 || packet.Calls[0].Stage != StageStoryScenes || !strings.Contains(packet.Calls[0].User, `"scene_id":"S001"`) {
		t.Fatalf("explicit full rerun must include completed scenes: %+v", packet.Calls)
	}
	if packet.Policy.MinCalls != len(packet.Calls) || packet.Policy.MaxCalls != 2*len(packet.Calls) {
		t.Fatalf("unexpected rerun budget: %+v", packet.Policy)
	}
}
