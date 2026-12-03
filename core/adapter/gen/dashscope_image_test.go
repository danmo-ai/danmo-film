package gen

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashScopeImageNegativePromptIsNotDropped(t *testing.T) {
	for _, tc := range []struct {
		name       string
		model      string
		multimodal bool
	}{
		{name: "native text2image negative parameter", model: "wanx2.1-t2i-plus"},
		{name: "multimodal positive exclusion", model: "qwen-image-3.0-pro", multimodal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var payload map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.multimodal {
					_, _ = w.Write([]byte(`{"output":{"choices":[{"message":{"content":[{"image":"https://example.com/ref.png"}]}}]}}`))
					return
				}
				_, _ = w.Write([]byte(`{"output":{"task_id":"task_image"}}`))
			}))
			defer server.Close()

			provider := NewDashScope(server.URL, "test-key", tc.model)
			_, err := provider.CreateImage(context.Background(), map[string]any{
				"model": tc.model, "mode": "t2i", "prompt": "single character, plain gray studio background",
				"negative_prompt": "monitor, desk, text, badge",
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.multimodal {
				raw, _ := json.Marshal(payload)
				text := string(raw)
				if !strings.Contains(text, "Exclude from the generated image: monitor, desk, text, badge") {
					t.Fatalf("multimodal prompt lost exclusions: %s", text)
				}
				return
			}
			params, _ := payload["parameters"].(map[string]any)
			if got := params["negative_prompt"]; got != "monitor, desk, text, badge" {
				t.Fatalf("native negative_prompt = %v", got)
			}
		})
	}
}
