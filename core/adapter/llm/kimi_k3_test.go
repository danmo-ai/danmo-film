package llm

import (
	"testing"

	"github.com/danmo-ai/danmo-film/core/config"
)

// Kimi K3 fixes the sampling configuration; the client must omit those fields
// instead of letting the provider reject the request.
func TestKimiK3OmitsFixedSamplingParams(t *testing.T) {
	body := map[string]any{"temperature": 0.35, "top_p": 0.9, "presence_penalty": 0.1}
	dialect := resolveDialectForChat(nil, "moonshot-chat/k3-256k")
	if dialect != config.DialectKimiK3 {
		t.Fatalf("k3-256k must resolve to the K3 dialect, got %s", dialect)
	}
	applyReasoningDialectRequest(body, dialect, "high", nil)
	for _, key := range []string{"temperature", "top_p", "presence_penalty", "frequency_penalty"} {
		if _, present := body[key]; present {
			t.Fatalf("%s must be omitted for Kimi K3", key)
		}
	}
	if body["reasoning_effort"] != "high" {
		t.Fatalf("reasoning_effort = %v", body["reasoning_effort"])
	}
	// Thinking cannot be disabled on K3.1 Pro.
	body = map[string]any{"temperature": 1.0}
	applyReasoningDialectRequest(body, config.DialectKimiK3, "off", nil)
	if body["reasoning_effort"] != "low" {
		t.Fatalf("off must map to low, got %v", body["reasoning_effort"])
	}
}
