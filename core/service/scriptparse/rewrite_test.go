package scriptparse

import (
	"context"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

type normalizeTestLLM struct {
	reply      string
	calls      int
	lastSystem string
	lastUser   string
}

func (m *normalizeTestLLM) ID() string      { return "normalize-mock" }
func (m *normalizeTestLLM) Available() bool { return true }
func (m *normalizeTestLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.calls++
	m.lastSystem = req.Messages[0].Content
	m.lastUser = req.Messages[len(req.Messages)-1].Content
	return port.LLMChatResponse{Content: m.reply, Done: true}, nil
}

const normalizeProseScript = `林婉坐在窗边。
青衫客推门而入。
林婉：「你到底是谁？」
青衫客没有回答。

多年后，巷口。
林婉捡起玉佩。`

// Prose gets a scene index by line reference: the source text is never rewritten.
func TestNormalizeScriptSplitsProseByReference(t *testing.T) {
	llm := &normalizeTestLLM{reply: `{"scenes":[
	 {"heading":"内景 茶室 夜","int_ext":"INT","location_text":"茶室","story_time":"夜","source_start_line":1,"source_end_line":4},
	 {"heading":"外景 巷口 日","int_ext":"EXT","location_text":"巷口","story_time":"日","source_start_line":5,"source_end_line":7,"boundary_evidence":"多年后"}],"open_questions":[]}`}
	result, err := NormalizeScript(context.Background(), llm, "test/model", normalizeProseScript, "测试", "", "zh")
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != "split" || !result.UsedLLM {
		t.Fatalf("prose must be split by reference: %+v", result)
	}
	if result.ScriptText != normalizeProseScript {
		t.Fatal("splitting must not rewrite a single character")
	}
	if len(result.Pipeline.SceneIndex) != 2 {
		t.Fatalf("scene index = %+v", result.Pipeline.SceneIndex)
	}
	first := result.Pipeline.SceneIndex[0]
	if first.SceneID != "S001" || first.LocationText != "茶室" || !strings.Contains(first.Text, "林婉坐在窗边") {
		t.Fatalf("first scene = %+v", first)
	}
	if !strings.Contains(result.Pipeline.SceneIndex[1].Text, "多年后") {
		t.Fatal("every source line must stay covered")
	}
	if len(result.Pipeline.SceneArtifacts) != 2 {
		t.Fatal("scene artifacts must be rebuilt for the new scene ids")
	}
}

// An already-structured script with no rewrite instruction costs no model call.
func TestNormalizeScriptStructuredInputIsFree(t *testing.T) {
	llm := &normalizeTestLLM{}
	result, err := NormalizeScript(context.Background(), llm, "test/model",
		"内景 茶室 夜\n林婉坐在窗边。\n青衫客推门而入，目光落在玉佩上。", "测试", "", "zh")
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != "none" || result.UsedLLM || llm.calls != 0 {
		t.Fatalf("structured input must not spend an LLM call: %+v", result)
	}
	if len(result.Pipeline.SceneIndex) != 1 {
		t.Fatalf("existing headings must be kept: %+v", result.Pipeline.SceneIndex)
	}
}

func TestNormalizeScriptRewriteReportsDialogueDrift(t *testing.T) {
	llm := &normalizeTestLLM{reply: `{"script":"内景 茶室 夜\n林婉：「你是谁？」\n青衫客：「一个来还债的人。」","changes":["压缩动作描写"],"open_questions":[]}`}
	result, err := NormalizeScript(context.Background(), llm, "test/model",
		"内景 茶室 夜\n林婉坐在窗边，手中把玩玉佩。\n林婉：「你到底是谁？」\n青衫客：「一个来还债的人。」", "测试", "压缩动作描写", "zh")
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != "rewrite" || !result.UsedLLM {
		t.Fatalf("an instruction must run the rewrite pass: %+v", result)
	}
	if len(result.DialogueWarnings) != 1 || !strings.Contains(result.DialogueWarnings[0], "你到底是谁？") {
		t.Fatalf("dialogue drift must be measured and reported: %+v", result.DialogueWarnings)
	}
	if result.Pipeline == nil || len(result.Pipeline.SceneIndex) != 1 {
		t.Fatal("the rewritten script must be re-preprocessed")
	}
}

func TestValidateSceneHintsRejectsGaps(t *testing.T) {
	pipe, err := Preprocess(normalizeProseScript, "测试")
	if err != nil {
		t.Fatal(err)
	}
	_, err = validateSceneHints(pipe, []SceneHint{{SourceStartLine: 1, SourceEndLine: 3}, {SourceStartLine: 5, SourceEndLine: 7, BoundaryEvidence: "多年后"}})
	if err == nil || !strings.Contains(err.Error(), "contiguous") {
		t.Fatalf("a dropped line must fail loud, got %v", err)
	}
	if _, err := validateSceneHints(pipe, []SceneHint{{SourceStartLine: 1, SourceEndLine: 7}}); err != nil {
		t.Fatalf("full coverage must validate: %v", err)
	}
}

func TestDirectorProfileSelection(t *testing.T) {
	pipe := &ScriptPipeline{StoryMap: &StoryMap{DirectorProfileID: "hook_fast"}}
	guidance := directorProfileGuidance(pipe)
	if !strings.Contains(guidance, "开场 3 秒") {
		t.Fatalf("the active profile must reach the direction prompt: %s", guidance)
	}
	if _, err := NormalizeDirectorProfile("nolan"); err == nil {
		t.Fatal("unknown or named-director profiles are not allowed")
	}
	if err := applyDirectorProfileOverride(pipe, ProcessOpts{DirectorProfileID: "action_clean"}); err != nil {
		t.Fatal(err)
	}
	if pipe.StoryMap.DirectorProfileID != "action_clean" {
		t.Fatal("an explicit user override must win")
	}
	if err := applyDirectorProfileOverride(pipe, ProcessOpts{DirectorProfileID: "nobody"}); err == nil {
		t.Fatal("an invalid override must fail loud")
	}
}

func TestNormalizeScriptRejectsBoundaryWithoutEvidence(t *testing.T) {
	llm := &normalizeTestLLM{reply: `{"scenes":[
	 {"heading":"内景 茶室 夜","int_ext":"INT","location_text":"茶室","source_start_line":1,"source_end_line":4},
	 {"heading":"内景 茶室 夜","int_ext":"INT","location_text":"茶室","source_start_line":5,"source_end_line":7}],"open_questions":[]}`}
	if _, err := NormalizeScript(context.Background(), llm, "test/model", normalizeProseScript, "测试", "", "zh"); err == nil {
		t.Fatal("a boundary with no verbatim transition evidence must be rejected")
	}
}

// An independent editor can merge an unjustified cut without changing source
// coverage: the review pass is part of heading-less prose splitting.
func TestNormalizeScriptIndependentReviewCanMerge(t *testing.T) {
	llm := &normalizeReviewLLM{}
	llm.replies = []string{
		`{"scenes":[
		 {"heading":"内景 茶室 夜","int_ext":"INT","location_text":"茶室","source_start_line":1,"source_end_line":4},
		 {"heading":"内景 茶室 夜","int_ext":"INT","location_text":"茶室","source_start_line":5,"source_end_line":7,"boundary_evidence":"多年后"}],"open_questions":[]}`,
		`{"scenes":[
		 {"heading":"内景 茶室 夜","int_ext":"INT","location_text":"茶室","source_start_line":1,"source_end_line":7,"boundary_evidence":""}],"open_questions":["切点无真实转场"]}`,
	}
	result, err := NormalizeScript(context.Background(), llm, "test/model", normalizeProseScript, "测试", "", "zh")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Pipeline.SceneIndex) != 1 {
		t.Fatalf("independent review must merge the unjustified split: %+v", result.Pipeline.SceneIndex)
	}
	if llm.calls < 2 {
		t.Fatal("heading-less prose split must include independent review")
	}
}

type normalizeReviewLLM struct {
	normalizeTestLLM
	replies []string
}

func (m *normalizeReviewLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.calls++
	m.lastSystem = req.Messages[0].Content
	m.lastUser = req.Messages[len(req.Messages)-1].Content
	if len(m.replies) == 0 {
		return port.LLMChatResponse{}, context.Canceled
	}
	reply := m.replies[0]
	m.replies = m.replies[1:]
	return port.LLMChatResponse{Content: reply, Done: true}, nil
}
