package scriptparse

import (
	"context"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

type autoRepairLLM struct {
	reply  string
	calls  int
	prompt string
}

func (m *autoRepairLLM) ID() string      { return "auto-repair-mock" }
func (m *autoRepairLLM) Available() bool { return true }
func (m *autoRepairLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.calls++
	m.prompt = req.Messages[len(req.Messages)-1].Content
	return port.LLMChatResponse{Content: m.reply, Done: true}, nil
}

func TestAutoRepairBlueprintFindingsFixesActionableMajor(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion, VersionID: "v1",
		StoryMap:       &StoryMap{},
		EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{{CharacterID: "char_a", Name: "林婉", Role: "protagonist"}}},
		SceneArtifacts: map[string]*SceneArtifact{
			"S001": {SceneID: "S001", Breakdown: &SceneBreakdown{SceneID: "S001", DialogueOccurrences: []DialogueOccurrence{{
				OccurrenceID: "S001_D01", SpeakerID: "char_a", Text: "你来了",
			}}}},
		},
		ShotList: []ShotListItem{{
			ShotID: "S001_SH01", SceneID: "S001", DurationSec: 4, CameraMovement: "static", CameraAngle: "平视",
			DialogueLines: []DialogueLine{{OccurrenceID: "S001_D01", SpeakerID: "char_a", Text: "你来了", StartSec: 0, EndSec: 9}},
		}},
	}
	LintPipeline(pipe)
	if len(openActionableRepairTargets(pipe)) == 0 {
		t.Fatal("the fixture must produce an actionable finding")
	}
	llm := &autoRepairLLM{reply: `{"dialogue_lines":[{"occurrence_id":"S001_D01","speaker_id":"char_a","text":"你来了","start_sec":0,"end_sec":3}]}`}
	repaired, calls, err := AutoRepairBlueprintFindings(context.Background(), llm, pipe, "test/model", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls == 0 {
		t.Fatal("the loop must spend a repair call on an actionable finding")
	}
	if !strings.Contains(llm.prompt, "禁止改动剧情") {
		t.Fatal("the repair prompt must forbid story changes")
	}
	if got := len(openActionableRepairTargets(repaired)); got != 0 {
		t.Fatalf("the repaired candidate must have no actionable findings left, got %d", got)
	}
	if repaired.ShotList[0].DialogueLines[0].EndSec != 3 {
		t.Fatalf("the repair must land on the field, got %+v", repaired.ShotList[0].DialogueLines[0])
	}
}

// A candidate with nothing actionable never spends a call.
func TestAutoRepairSkipsCleanCandidate(t *testing.T) {
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, VersionID: "v1"}
	llm := &autoRepairLLM{}
	if _, calls, err := AutoRepairBlueprintFindings(context.Background(), llm, pipe, "m", nil, nil); err != nil || calls != 0 || llm.calls != 0 {
		t.Fatalf("a clean candidate must not call the model: %v %d", err, calls)
	}
}
