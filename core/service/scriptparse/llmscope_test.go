package scriptparse

import (
	"context"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

type scopeCapturingLLM struct {
	scopes []port.LLMRunScope
	reply  string
}

func (l *scopeCapturingLLM) ID() string      { return "scope-test" }
func (l *scopeCapturingLLM) Available() bool { return true }

func (l *scopeCapturingLLM) Chat(ctx context.Context, _ port.LLMChatRequest) (port.LLMChatResponse, error) {
	l.scopes = append(l.scopes, port.LLMRunScopeFrom(ctx))
	return port.LLMChatResponse{Content: l.reply, Usage: &port.LLMUsage{PromptTokens: 1, CompletionTokens: 1}}, nil
}

// The story runner owns the run/stage scope, so every pass below it lands in
// the same aggregation row instead of looking like an unrelated call.
func TestStoryRunnerScopesCallsToRunAndStage(t *testing.T) {
	pipe := &ScriptPipeline{}
	calls := 0
	opts := &ProcessOpts{RunID: "prun_test"}
	run := newStoryRunner(context.Background(), pipe, opts, &calls, nil)
	var scope port.LLMRunScope
	err := run(StageStoryScenes, "", func(runCtx context.Context) (int, error) {
		scope = port.LLMRunScopeFrom(runCtx)
		return 0, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scope.RunID != "prun_test" || scope.Step != StageStoryScenes {
		t.Fatalf("scope %#v", scope)
	}
}

// A pass appends its own name on top of the stage, and a validation retry is a
// separate round on the same step.
func TestInvokeChatLabelsPassAndAttempt(t *testing.T) {
	llm := &scopeCapturingLLM{reply: "{\"ok\":true}"}
	ctx := port.WithLLMRunScope(context.Background(), "prun_1", StageStoryScenes)
	if _, err := invokeChat(ctx, llm, "m", "s", "u", 200, "story_scenes"); err != nil {
		t.Fatal(err)
	}
	if len(llm.scopes) != 1 {
		t.Fatalf("scopes %#v", llm.scopes)
	}
	if got := llm.scopes[0]; got.RunID != "prun_1" || got.Step != "story_scenes" || got.Attempt != 1 {
		t.Fatalf("scope %#v", got)
	}

	llm.scopes = nil
	ctx = port.WithLLMRunScope(context.Background(), "prun_2", StageDirectionScenes)
	_, calls, err := invokeWithReview(ctx, llm, "m", "s", "u", 200, func(string) (bool, string) { return false, "bad" }, nil, "direction_shots")
	if err == nil || calls != 3 {
		t.Fatalf("calls %d err %v", calls, err)
	}
	if len(llm.scopes) != 3 {
		t.Fatalf("scopes %#v", llm.scopes)
	}
	for i, got := range llm.scopes {
		if got.Step != "direction_scenes/direction_shots" || got.Attempt != i+1 {
			t.Fatalf("attempt scopes %#v", llm.scopes)
		}
	}
}
