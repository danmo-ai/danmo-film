package llm

import "testing"

func TestUsageFromMapReadsCacheAliases(t *testing.T) {
	cases := []struct {
		name     string
		usage    map[string]any
		wantRead int
		wantNew  int
	}{
		{
			name:     "openai nested cached tokens",
			usage:    map[string]any{"prompt_tokens": 100, "completion_tokens": 10, "prompt_tokens_details": map[string]any{"cached_tokens": 60}},
			wantRead: 60,
		},
		{
			name:     "responses input details",
			usage:    map[string]any{"input_tokens": 80, "output_tokens": 5, "input_tokens_details": map[string]any{"cached_tokens": 40}},
			wantRead: 40,
		},
		{
			name:     "deepseek prompt cache hit",
			usage:    map[string]any{"prompt_tokens": 50, "completion_tokens": 8, "prompt_cache_hit_tokens": 30},
			wantRead: 30,
		},
		{
			name:     "anthropic compatible cache read and creation",
			usage:    map[string]any{"prompt_tokens": 120, "completion_tokens": 9, "cache_read_input_tokens": 90, "cache_creation_input_tokens": 20},
			wantRead: 90,
			wantNew:  20,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			usage := usageFromMap(tc.usage)
			if usage == nil {
				t.Fatal("usage is nil")
			}
			if usage.CacheReadTokens != tc.wantRead || usage.CacheCreationTokens != tc.wantNew {
				t.Fatalf("cache read/creation = %d/%d, want %d/%d", usage.CacheReadTokens, usage.CacheCreationTokens, tc.wantRead, tc.wantNew)
			}
		})
	}
}
