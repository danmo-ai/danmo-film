package llm

import (
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func TestMultimodalPartsSerialization(t *testing.T) {
	m := port.ChatMessage{Role: "user", Parts: []port.ChatContentPart{
		{Type: "text", Text: "judge this frame"},
		{Type: "image", MimeType: "image/png", Data: "aGVsbG8="},
	}}
	openai := openAIChatContent(m).([]map[string]any)
	if openai[0]["type"] != "text" || openai[1]["type"] != "image_url" {
		t.Fatalf("openai parts = %+v", openai)
	}
	url := openai[1]["image_url"].(map[string]any)["url"].(string)
	if url != "data:image/png;base64,aGVsbG8=" {
		t.Fatalf("openai data uri = %s", url)
	}

	anthropic := anthropicContent(m).([]map[string]any)
	src := anthropic[1]["source"].(map[string]any)
	if anthropic[1]["type"] != "image" || src["media_type"] != "image/png" || src["data"] != "aGVsbG8=" {
		t.Fatalf("anthropic parts = %+v", anthropic)
	}

	responses := responsesContent(m).([]map[string]any)
	if responses[1]["type"] != "input_image" || !strings.HasPrefix(responses[1]["image_url"].(string), "data:image/png;base64,") {
		t.Fatalf("responses parts = %+v", responses)
	}

	// Plain text messages keep their string content (no parts array).
	plain := port.ChatMessage{Role: "user", Content: "hello"}
	if s, ok := openAIChatContent(plain).(string); !ok || s != "hello" {
		t.Fatalf("plain content changed: %+v", openAIChatContent(plain))
	}

	// An already-formed data URI passes through unchanged.
	m.Parts[1].Data = "data:image/jpeg;base64,xyz"
	url = openAIChatContent(m).([]map[string]any)[1]["image_url"].(map[string]any)["url"].(string)
	if url != "data:image/jpeg;base64,xyz" {
		t.Fatalf("data uri passthrough = %s", url)
	}
}
