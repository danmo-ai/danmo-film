package scriptparse

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/danmo-ai/danmo-film/core/domain/jsonout"
	"github.com/danmo-ai/danmo-film/core/port"
)

type ProgressFn func(phase, message string)

func adaptProgress(on StageProgressFn, stage string) ProgressFn {
	return func(phase, message string) { emit(on, stage, "", phase+": "+message, 0) }
}

func invokeChatRaw(ctx context.Context, llm port.LLMProvider, model, system, user string, maxTokens int) (port.LLMChatResponse, error) {
	resp, err := llm.Chat(ctx, port.LLMChatRequest{
		Model: model,
		Messages: []port.ChatMessage{
			{Role: "system", Content: strings.TrimSpace(system)},
			{Role: "user", Content: strings.TrimSpace(user)},
		},
		// Sampling filled by Router from llm_model_params / llm_default_*.
		GenParams: &port.ModelGenParams{MaxTokens: maxTokens},
	})
	if err != nil {
		return port.LLMChatResponse{}, err
	}
	// Do not extract or normalize here: artifact packets need exact provider content.
	return resp, nil
}

func fillStageArtifactUsage(resp port.LLMChatResponse, call *StageArtifactCall) {
	if resp.Usage == nil {
		return
	}
	call.InputTokens = resp.Usage.PromptTokens
	call.OutputTokens = resp.Usage.CompletionTokens
	call.TotalTokens = resp.Usage.TotalTokens
}

func invokeChat(ctx context.Context, llm port.LLMProvider, model, system, user string, maxTokens int, passName ...string) (string, error) {
	pass := "repair"
	if len(passName) > 0 && strings.TrimSpace(passName[0]) != "" {
		pass = strings.TrimSpace(passName[0])
	}
	call := StageArtifactCall{
		SchemaVersion: "film-stage-artifact-call-v1", CallID: pass + "#1", PassName: pass, Attempt: 1,
		Model: model, SystemPrompt: strings.TrimSpace(system), UserPrompt: strings.TrimSpace(user), MaxTokens: maxTokens,
		StartedAt: stageArtifactNow(),
	}
	resp, err := invokeChatRaw(port.WithLLMAttempt(port.WithLLMStep(ctx, pass), 1), llm, model, system, user, maxTokens)
	call.FinishedAt = stageArtifactNow()
	fillStageArtifactUsage(resp, &call)
	if err != nil {
		call.Error = err.Error()
		recordStageArtifactCall(ctx, call)
		return "", err
	}
	call.RawResponse = resp.Content
	call.Output = jsonout.ExtractFinal(resp.Content)
	recordStageArtifactCall(ctx, call)
	return call.Output, nil
}

func invokeWithReview(ctx context.Context, llm port.LLMProvider, model, system, user string, maxTokens int, validate func(string) (bool, string), onProgress ProgressFn, passName string) (string, int, error) {
	pending := user
	calls := 0
	lastFeedback := ""
	lastOutput := ""
	budget := maxTokens
	for attempt := 1; attempt <= 3; attempt++ {
		if attempt > 1 && onProgress != nil && passName != "" {
			onProgress("review_retry", passName)
		}
		call := StageArtifactCall{
			SchemaVersion: "film-stage-artifact-call-v1",
			CallID:        fmt.Sprintf("%s#%d", passName, attempt),
			PassName:      passName,
			Attempt:       attempt,
			Model:         model,
			SystemPrompt:  strings.TrimSpace(system),
			UserPrompt:    strings.TrimSpace(pending),
			MaxTokens:     maxTokens,
			StartedAt:     stageArtifactNow(),
		}
		if attempt > 1 {
			call.Repair = &StageArtifactRepair{
				PreviousCallID: fmt.Sprintf("%s#%d", passName, attempt-1),
				Feedback:       lastFeedback,
			}
		}
		resp, err := invokeChatRaw(port.WithLLMAttempt(port.WithLLMStep(ctx, passName), attempt), llm, model, system, pending, budget)
		call.FinishedAt = stageArtifactNow()
		fillStageArtifactUsage(resp, &call)
		call.MaxTokens = budget
		calls++
		if err != nil {
			call.Error = err.Error()
			recordStageArtifactCall(ctx, call)
			if attempt == 1 && transientTransportError(err) {
				// A dropped connection or read timeout says nothing about the
				// request; retry once before failing the whole stage.
				lastFeedback = "transient provider transport error: " + err.Error()
				lastOutput = ""
				pending = user
				continue
			}
			return "", calls, err
		}
		call.RawResponse = resp.Content
		output := jsonout.ExtractFinal(resp.Content)
		call.Output = output
		ok, feedback := true, ""
		if validate != nil {
			ok, feedback = validate(output)
		}
		call.AutoReview.Checked = true
		call.AutoReview.Accepted = ok
		if !ok {
			feedback = strings.TrimSpace(feedback)
			if feedback == "" {
				feedback = "validation failed"
			}
			if truncatedResponse(resp, budget) {
				// The provider stopped at the output cap: retry with a larger
				// budget and an explicit ask for a compact complete object
				// instead of surfacing "unexpected end of JSON input".
				budget *= 2
				feedback = "output hit the max token limit and is truncated: " + feedback
			}
			call.AutoReview.Findings = []ReviewFinding{{
				FindingID: "AUTO_REVIEW_001", Stage: passName, Severity: "blocker",
				Category: "response_validation_failed", Evidence: feedback,
				RepairMode: "retry", Status: "open",
			}}
		}
		recordStageArtifactCall(ctx, call)
		if ok {
			return output, calls, nil
		}
		lastFeedback = feedback
		lastOutput = output
		if attempt < 3 {
			compact := ""
			if budget > maxTokens {
				compact = "\nThe previous response was cut off at the output token limit. Return a COMPLETE but compact JSON: evidence.quote is exactly one short source line, omit empty optional fields, at most 3 open_questions, and no commentary outside JSON."
			}
			pending = strings.TrimSpace(user) + "\n\n---\nPrevious output failed validation. Fix ONLY the issues below; return full corrected JSON." + compact + "\n\nIssues:\n" + lastFeedback
		}
	}
	evidence := jsonout.Snippet(lastOutput, 400)
	if evidence != "" {
		return "", calls, fmt.Errorf("%s: %s (last output: %s)", passName, lastFeedback, evidence)
	}
	return "", calls, fmt.Errorf("%s: %s", passName, lastFeedback)
}

func localeBlock(locale string) string {
	if NormalizeLocale(locale) == "zh" {
		return "\n\n## Output language\nWrite every JSON string value in Simplified Chinese (简体中文). Keep character names in the script's Chinese form."
	}
	return "\n\n## Output language\nWrite every JSON string value in English."
}

func NormalizeLocale(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	if strings.HasPrefix(l, "zh") {
		return "zh"
	}
	if l == "" {
		return "zh"
	}
	return "en"
}

func tokenBudget(n int) int {
	if n < 256 {
		return 256
	}
	return n
}

// truncatedResponse reports whether the provider stopped generating at the
// requested output cap, which means the JSON body was cut mid-stream.
func truncatedResponse(resp port.LLMChatResponse, budget int) bool {
	if budget <= 0 || resp.Usage == nil {
		return false
	}
	// Providers often report a few tokens below the requested cap even when the
	// JSON is cut off. Treat a near-cap completion as truncated so the retry can
	// actually grow the budget instead of repeating the same failure.
	return resp.Usage.CompletionTokens >= budget-64
}

// transientTransportError detects network failures (timeouts, resets, EOF) that
// are safe to retry because the provider never received a usable answer.
func transientTransportError(err error) bool {
	if err == nil {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{"operation timed out", "connection reset", "broken pipe", "unexpected eof", "i/o timeout", "temporary failure in name resolution", "connection refused"} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func asMaps(v any) []map[string]any {
	arr, _ := v.([]any)
	var out []map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func asString(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func asFloat(v any, def float64) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	default:
		return def
	}
}

func asInt(v any) int { return int(asFloat(v, 0)) }

func asStrings(v any) []string {
	arr, _ := v.([]any)
	var out []string
	for _, it := range arr {
		s := strings.TrimSpace(fmt.Sprint(it))
		if s != "" && s != "<nil>" {
			out = append(out, s)
		}
	}
	return out
}
