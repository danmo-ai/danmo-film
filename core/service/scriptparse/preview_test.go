package scriptparse

import (
	"context"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

type previewInstructionLLM struct {
	requests  []port.LLMChatRequest
	responses []string
}

func (m *previewInstructionLLM) ID() string      { return "preview-test" }
func (m *previewInstructionLLM) Available() bool { return true }
func (m *previewInstructionLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.requests = append(m.requests, req)
	if len(m.responses) > 0 {
		i := len(m.requests) - 1
		if i >= len(m.responses) {
			i = len(m.responses) - 1
		}
		return port.LLMChatResponse{Content: m.responses[i], Done: true}, nil
	}
	return port.LLMChatResponse{Content: `{"logline":"行者穿过雨中的竹林","characters":[{"name":"行者","role":"protagonist"}],"locations":[{"name":"竹林"}]}`, Done: true}, nil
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
	if packet.LastError != "provider timeout" {
		t.Fatalf("last error should remain on packet: %+v", packet)
	}
	if len(packet.Calls) != 1 || packet.Calls[0].Stage != StageStoryScenes || packet.Calls[0].MaxCalls != 2 {
		t.Fatalf("expected exact single-stage call plan: %+v", packet.Calls)
	}
	if !strings.Contains(packet.Calls[0].User, "scene_id") || !strings.Contains(packet.Calls[0].User, "numbered_text") {
		t.Fatalf("execution prompt not shared: %+v", packet.Calls[0])
	}
	if packet.Policy.MinCalls != 1 || packet.Policy.MaxCalls != 2 || !packet.Policy.NoAutoCommit {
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
		StopAt:     StageStoryGlobal,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(llm.requests) != 1 || len(llm.requests[0].Messages) != 2 {
		t.Fatalf("expected bounded story-map call: %+v", llm.requests)
	}
	if !strings.Contains(llm.requests[0].Messages[1].Content, "保留原文，不新增人物") {
		t.Fatalf("instruction not forwarded: %+v", llm.requests[0].Messages[1])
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
	packet, err := BuildProcessPreview(ProcessPreviewOpts{Existing: pipe, RerunStage: StageStoryGlobal, Instruction: "不要新增人物"})
	if err != nil {
		t.Fatal(err)
	}
	if len(packet.Calls) != 1 || !strings.Contains(packet.Calls[0].User, "不要新增人物") {
		t.Fatalf("preview missing instruction: %+v", packet)
	}
	want := appendRunInstruction(WithRunInstruction(context.Background(), "不要新增人物"), storyMapPrompt(pipe, nil))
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

func TestBuildProcessPreviewGate1IgnoresExistingAndPlansFullFacts(t *testing.T) {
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
		StopAt:     StageGate1,
		Existing:   existing,
		ExistingRoster: &ExistingRoster{
			Characters: []ExistingCharacter{{ID: "char_1", Name: "行者"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if packet.Kind != "parse_to_facts" {
		t.Fatalf("kind=%s", packet.Kind)
	}
	if !strings.Contains(packet.Blocks[1].Content, "行者") {
		t.Fatalf("roster should still be injected: %+v", packet.Blocks[1])
	}
	stages := map[string]int{}
	for _, call := range packet.Calls {
		stages[call.Stage]++
	}
	if stages[StageStoryGlobal] == 0 || stages[StageStoryScenes] == 0 || stages[StageStoryReview] == 0 {
		t.Fatalf("fresh gate1 must plan full facts stages, got %+v", stages)
	}
}

func TestBuildProcessPreviewGate1PlansFactsStagesOnly(t *testing.T) {
	packet, err := BuildProcessPreview(ProcessPreviewOpts{
		ScriptText: "内景 竹林 夜\n行者走过雨中，回望来路。\n\n外景 山路 日\n行者继续前行。",
		Title:      "夜行",
		StopAt:     StageGate1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if packet.Kind != "parse_to_facts" {
		t.Fatalf("kind=%s", packet.Kind)
	}
	stages := map[string]int{}
	for _, call := range packet.Calls {
		stages[call.Stage]++
		if call.Stage == StageDirectionScenes || call.Stage == StageDirectionReview {
			t.Fatalf("gate1 preview leaked shot stage: %+v", call)
		}
	}
	if stages[StageStoryGlobal] != 1 || stages[StageStoryReview] != 1 {
		t.Fatalf("expected global+review, got %+v from %+v", stages, packet.Calls)
	}
	if stages[StageStoryScenes] != 2 {
		t.Fatalf("expected one scene skeleton per scene after preprocess, got %+v", stages)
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
	packet, err := BuildProcessPreview(ProcessPreviewOpts{
		Existing: pipe, RerunStage: StageDirectionScenes, OnlySceneIDs: []string{"S001"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(packet.Calls) != 1 || packet.Calls[0].Stage != StageDirectionScenes {
		t.Fatalf("expected one scene direction call, got %+v", packet.Calls)
	}
	if packet.Policy.MinCalls != 1 || packet.Policy.MaxCalls != 2 {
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
	if len(packet.Calls) != 1 || packet.Policy.MinCalls != 1 || packet.Policy.MaxCalls != 2 {
		t.Fatalf("explicit full rerun must include completed scenes: %+v", packet.Calls)
	}
}
