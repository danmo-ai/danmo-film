package noveladapt

import (
	"context"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/domain/jsonout"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

// llmCall performs one recorded LLM request. The full prompt, raw response,
// parsed output and usage are persisted as an immutable run packet; the
// returned Producer is embedded into artifact envelopes.
func (s *Service) llmCall(ctx context.Context, seriesID, runID, callID, model, system, user string, maxTokens int) (map[string]any, artifacts.Producer, error) {
	if s.LLM == nil || !s.LLM.Available() {
		return nil, artifacts.Producer{}, fmt.Errorf("no LLM provider available")
	}
	started := nowUTC()
	resp, err := s.LLM.Chat(ctx, port.LLMChatRequest{
		Model: model,
		Messages: []port.ChatMessage{
			{Role: "system", Content: strings.TrimSpace(system)},
			{Role: "user", Content: strings.TrimSpace(user)},
		},
		GenParams: &port.ModelGenParams{MaxTokens: maxTokens},
	})
	finished := nowUTC()
	usage := map[string]any{}
	if resp.Usage != nil {
		usage = map[string]any{"prompt_tokens": resp.Usage.PromptTokens, "completion_tokens": resp.Usage.CompletionTokens, "total_tokens": resp.Usage.TotalTokens}
	}
	packet := artifacts.CallPacket{
		CallID: callID, Model: model, SystemPrompt: system, UserPrompt: user,
		RawResponse: resp.Content, Usage: usage, StartedAt: started, FinishedAt: finished,
	}
	errText := ""
	if err != nil {
		errText = err.Error()
	}
	packet.Error = errText
	output := jsonout.ExtractFinal(resp.Content)
	packet.Output = output
	producer, recErr := s.Runs.RecordCall(seriesID, runID, packet)
	if recErr != nil {
		return nil, artifacts.Producer{}, recErr
	}
	// Cost audit: every actual call is also visible in the model log.
	if s.Calls != nil {
		status := "completed"
		if err != nil {
			status = "failed"
		}
		call := port.ModelCall{
			Kind: "llm", Operation: "noveladapt." + callID, Provider: s.LLM.ID(), Model: model,
			ProjectID: seriesID, Status: status, Error: errText,
			Request: map[string]any{"run_id": runID, "call_id": callID},
		}
		if resp.Usage != nil {
			call.InputTokens = resp.Usage.PromptTokens
			call.OutputTokens = resp.Usage.CompletionTokens
		}
		_, _ = s.Calls.Append(call)
	}
	if err != nil {
		return nil, producer, err
	}
	parsed, parseErr := jsonout.ExtractObject(output)
	if parseErr != nil {
		return nil, producer, fmt.Errorf("invalid JSON from model (%s): %w", callID, parseErr)
	}
	return parsed, producer, nil
}
