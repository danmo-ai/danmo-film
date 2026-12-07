package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

// The Anthropic request must carry explicit cache breakpoints on the static
// system brief and the base user payload, without changing a single character
// of the prompt text.
func TestAnthropicRequestCarriesCacheBreakpoints(t *testing.T) {
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &captured)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"{}"}],"usage":{"input_tokens":10,"output_tokens":2}}`))
	}))
	defer server.Close()

	client := NewAnthropicClient(server.URL, "key", "anthropic", "claude-test")
	_, err := client.Chat(context.Background(), port.LLMChatRequest{
		Model: "claude-test",
		Messages: []port.ChatMessage{
			{Role: "system", Content: "你是导演"},
			{Role: "user", Content: "剧本正文与锁定事实"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	system, ok := captured["system"].([]any)
	if !ok || len(system) != 1 {
		t.Fatalf("system must become a text block with a breakpoint: %+v", captured["system"])
	}
	block := system[0].(map[string]any)
	if block["text"] != "你是导演" {
		t.Fatal("the system text must be unchanged")
	}
	if block["cache_control"] == nil {
		t.Fatal("the system block must carry cache_control")
	}
	messages := captured["messages"].([]any)
	user := messages[0].(map[string]any)
	parts, ok := user["content"].([]any)
	if !ok || len(parts) != 1 {
		t.Fatalf("the user content must become a single text part: %+v", user["content"])
	}
	part := parts[0].(map[string]any)
	if part["text"] != "剧本正文与锁定事实" || part["cache_control"] == nil {
		t.Fatalf("the user payload must be unchanged and cached: %+v", part)
	}
}
