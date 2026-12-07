package llm

import (
	"encoding/json"

	"github.com/danmo-ai/danmo-film/core/port"
)

// openAICompatibleUsage captures token usage from Chat Completions, Responses
// and vendor-compatible gateways. Cache-hit field names differ:
//
//   - OpenAI / Qwen / GLM: prompt_tokens_details.cached_tokens
//   - OpenAI Responses:    input_tokens_details.cached_tokens
//   - DeepSeek:            prompt_cache_hit_tokens
//   - Anthropic-compat:    cache_read_input_tokens / cache_creation_input_tokens
//   - Kimi / Moonshot:     top-level cached_tokens
type openAICompatibleUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	InputTokens      int `json:"input_tokens"`
	OutputTokens     int `json:"output_tokens"`

	CachedTokens             int `json:"cached_tokens"`
	PromptCacheHitTokens     int `json:"prompt_cache_hit_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`

	PromptTokensDetails struct {
		CachedTokens        int `json:"cached_tokens"`
		CacheCreationTokens int `json:"cache_creation_tokens"`
	} `json:"prompt_tokens_details"`
	InputTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}

func (u openAICompatibleUsage) toLLMUsage() *port.LLMUsage {
	prompt := u.PromptTokens
	if prompt == 0 {
		prompt = u.InputTokens
	}
	completion := u.CompletionTokens
	if completion == 0 {
		completion = u.OutputTokens
	}
	if prompt == 0 && completion == 0 && u.TotalTokens == 0 && u.CacheReadInputTokens == 0 {
		return nil
	}
	return &port.LLMUsage{
		PromptTokens:        prompt,
		CompletionTokens:    completion,
		TotalTokens:         u.TotalTokens,
		CacheReadTokens:     u.cacheRead(),
		CacheCreationTokens: u.cacheCreation(),
	}
}

func (u openAICompatibleUsage) cacheRead() int {
	// Prefer the nested OpenAI shape when present so a vendor that also copies
	// a different number onto a top-level alias cannot override it.
	return firstPositive(
		u.PromptTokensDetails.CachedTokens,
		u.InputTokensDetails.CachedTokens,
		u.PromptCacheHitTokens,
		u.CacheReadInputTokens,
		u.CachedTokens,
	)
}

func (u openAICompatibleUsage) cacheCreation() int {
	return firstPositive(
		u.PromptTokensDetails.CacheCreationTokens,
		u.CacheCreationInputTokens,
	)
}

func firstPositive(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

// usageFromMap decodes a provider usage object into the shared shape.
func usageFromMap(raw any) *port.LLMUsage {
	usage, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	encoded, err := json.Marshal(usage)
	if err != nil {
		return nil
	}
	var parsed openAICompatibleUsage
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return nil
	}
	return parsed.toLLMUsage()
}
