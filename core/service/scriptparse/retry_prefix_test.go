package scriptparse

import (
	"context"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

type retryProbeLLM struct{ users []string }

func (m *retryProbeLLM) ID() string      { return "retry-probe" }
func (m *retryProbeLLM) Available() bool { return true }
func (m *retryProbeLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.users = append(m.users, req.Messages[len(req.Messages)-1].Content)
	if len(m.users) == 1 {
		return port.LLMChatResponse{Content: "not json", Done: true}, nil
	}
	return port.LLMChatResponse{Content: `{"ok":true}`, Done: true}, nil
}

// A validation retry must APPEND feedback: the base payload stays a
// byte-identical prefix, which is what provider-side KV/prefix caches reuse.
func TestValidationRetryKeepsPromptPrefix(t *testing.T) {
	llm := &retryProbeLLM{}
	_, calls, err := invokeJSON(context.Background(), llm, "m", "system", "基础剧本载荷", "test_stage", 2000, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(llm.users) != 2 {
		t.Fatalf("expected one validation retry, got %d", calls)
	}
	if !strings.HasPrefix(llm.users[1], llm.users[0]) {
		t.Fatalf("the retry must keep the base payload as a prefix:\nfirst=%q\nsecond=%q", llm.users[0], llm.users[1])
	}
	if !strings.Contains(llm.users[1], "Previous output failed validation") {
		t.Fatal("the retry must append the validation feedback")
	}
}
