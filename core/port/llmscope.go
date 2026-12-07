package port

import (
	"context"
	"strings"
)

// LLMRunScope identifies the pipeline run and stage one provider call belongs
// to. The recording adapter sits below the pipeline, and the pipeline must not
// import the HTTP layer, so the scope rides on the request context: the
// pipeline sets it, the logging provider copies it onto the ModelCall row.
type LLMRunScope struct {
	RunID   string
	Step    string
	Attempt int
}

type llmScopeKey struct{}

type llmEpisodeKey struct{}

// WithLLMEpisode attaches the episode a call belongs to. Async jobs start from
// a background context, so the pipeline must re-apply the scope it already
// knows; otherwise the log shows an episode-less "standalone" run.
func WithLLMEpisode(ctx context.Context, episodeID string) context.Context {
	episodeID = strings.TrimSpace(episodeID)
	if episodeID == "" {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, llmEpisodeKey{}, episodeID)
}

// LLMEpisodeFrom reads the episode scope of the call being made.
func LLMEpisodeFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	episodeID, _ := ctx.Value(llmEpisodeKey{}).(string)
	return strings.TrimSpace(episodeID)
}

// WithLLMRunScope starts a new scope. An empty run id keeps the calls
// ungrouped; the log page then falls back to grouping them by time window.
func WithLLMRunScope(ctx context.Context, runID, step string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, llmScopeKey{}, LLMRunScope{
		RunID: strings.TrimSpace(runID),
		Step:  strings.TrimSpace(step),
	})
}

// WithLLMStep keeps the current run and extends its step label, so a stage can
// name a nested pass without losing the run identity.
func WithLLMStep(ctx context.Context, step string) context.Context {
	scope := LLMRunScopeFrom(ctx)
	if part := strings.TrimSpace(step); part != "" {
		scope.Step = joinLLMStep(scope.Step, part)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, llmScopeKey{}, scope)
}

// WithLLMAttempt marks the retry number of a reviewed pass, which is what
// makes a "round 2 because validation failed" call distinguishable in the log.
func WithLLMAttempt(ctx context.Context, attempt int) context.Context {
	scope := LLMRunScopeFrom(ctx)
	scope.Attempt = attempt
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, llmScopeKey{}, scope)
}

// LLMAttemptFrom reads the retry number of the call being made.
func LLMAttemptFrom(ctx context.Context) int {
	return LLMRunScopeFrom(ctx).Attempt
}

// LLMRunScopeFrom reads the scope of the call being made.
func LLMRunScopeFrom(ctx context.Context) LLMRunScope {
	if ctx == nil {
		return LLMRunScope{}
	}
	scope, _ := ctx.Value(llmScopeKey{}).(LLMRunScope)
	return scope
}

func joinLLMStep(base, part string) string {
	base = strings.TrimSpace(base)
	part = strings.TrimSpace(part)
	switch {
	case base == "":
		return part
	case part == "", part == base:
		return base
	default:
		return base + "/" + part
	}
}
