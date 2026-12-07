package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
)

func TestLoggedLLMStampsPipelineRunScope(t *testing.T) {
	app := &App{ModelCalls: jsonl.NewModelCallStore(t.TempDir())}
	provider := &loggedLLMProvider{inner: &logTestLLM{}, app: app, episodeID: "lep_test", operation: "script_pipeline"}
	ctx := port.WithLLMRunScope(context.Background(), "prun_abc", "story_scenes")
	ctx = port.WithLLMAttempt(port.WithLLMStep(ctx, "story_scenes"), 2)
	if _, err := provider.Chat(ctx, port.LLMChatRequest{Model: "test/model"}); err != nil {
		t.Fatal(err)
	}
	rows, err := app.ModelCalls.List(port.ModelCallFilter{RunID: "prun_abc"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %#v, err %v", rows, err)
	}
	if rows[0].Step != "story_scenes" {
		t.Fatalf("step %q", rows[0].Step)
	}
	if rows[0].Attempt != 2 {
		t.Fatalf("attempt %d", rows[0].Attempt)
	}
}

// Async production jobs own a background context; the episode scope must still
// reach the log, or the row reads as an unscoped "standalone" call.
func TestLoggedLLMInheritsEpisodeAndRunFromContext(t *testing.T) {
	app := &App{ModelCalls: jsonl.NewModelCallStore(t.TempDir())}
	provider := &loggedLLMProvider{inner: &logTestLLM{}, app: app, operation: "production"}
	ctx := port.WithLLMEpisode(port.WithLLMRunScope(context.Background(), "fjob_1", "production"), "lep_1")
	if _, err := provider.Chat(ctx, port.LLMChatRequest{Model: "test/model"}); err != nil {
		t.Fatal(err)
	}
	rows, err := app.ModelCalls.List(port.ModelCallFilter{RunID: "fjob_1"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %#v, err %v", rows, err)
	}
	if rows[0].EpisodeID != "lep_1" || rows[0].Step != "production" {
		t.Fatalf("scope %#v", rows[0])
	}
}

func TestGroupModelCallRunsKeepsStampedRunTogether(t *testing.T) {
	at := func(min int) string {
		return time.Date(2026, 12, 6, 10, min, 0, 0, time.UTC).Format(time.RFC3339Nano)
	}
	calls := []port.ModelCall{
		{ID: "c1", Kind: "llm", Operation: "script_pipeline", RunID: "prun_1", Step: "story_scenes", Status: "completed", InputTokens: 100, OutputTokens: 20, DurationMS: 1000, CreatedAt: at(0), Model: "m/a", EpisodeID: "lep_1"},
		{ID: "c2", Kind: "llm", Operation: "script_pipeline", RunID: "prun_1", Step: "direction_review", Status: "failed", Error: "429", InputTokens: 200, OutputTokens: 30, DurationMS: 2000, CreatedAt: at(90), Model: "m/a", EpisodeID: "lep_1"},
		{ID: "c3", Kind: "image", Operation: "segment", Status: "completed", CreatedAt: at(95)},
	}
	runs := groupModelCallRuns(calls, inferredRunGap)
	if len(runs) != 1 {
		t.Fatalf("runs %#v", runs)
	}
	run := runs[0]
	if run.ID != "prun_1" || run.Inferred {
		t.Fatalf("run identity %#v", run)
	}
	if run.CallCount != 2 || run.InputTokens != 300 || run.DurationMS != 3000 {
		t.Fatalf("run totals %#v", run)
	}
	if run.Status != "failed" || run.Error != "429" {
		t.Fatalf("run status %#v", run)
	}
	if len(run.Steps) != 2 || run.Steps[0].Name != "story_scenes" || run.Steps[1].Name != "direction_review" {
		t.Fatalf("steps %#v", run.Steps)
	}
	if run.Steps[1].Calls != 1 || run.Steps[1].Status != "failed" || run.Steps[1].InputTokens != 200 {
		t.Fatalf("step detail %#v", run.Steps[1])
	}
}

func TestGroupModelCallRunsSplitsUnstampedCallsByGap(t *testing.T) {
	at := func(min int) string {
		return time.Date(2026, 12, 6, 10, min, 0, 0, time.UTC).Format(time.RFC3339Nano)
	}
	calls := []port.ModelCall{
		{ID: "c1", Kind: "llm", Operation: "script_pipeline", Step: "story_scenes", Status: "completed", CreatedAt: at(0), EpisodeID: "lep_1"},
		{ID: "c2", Kind: "llm", Operation: "script_pipeline", Step: "story_review", Status: "completed", CreatedAt: at(1), EpisodeID: "lep_1"},
		{ID: "c3", Kind: "llm", Operation: "script_pipeline", Step: "story_scenes", Status: "completed", CreatedAt: at(30), EpisodeID: "lep_1"},
		{ID: "c4", Kind: "llm", Operation: "production", Step: "", Status: "completed", CreatedAt: at(31), EpisodeID: "lep_1"},
	}
	runs := groupModelCallRuns(calls, inferredRunGap)
	if len(runs) != 3 {
		t.Fatalf("runs %#v", runs)
	}
	// Newest first: c4's own run, then the second parse, then the first.
	if !runs[0].Inferred || runs[0].Operation != "production" || runs[0].CallCount != 1 {
		t.Fatalf("run 0 %#v", runs[0])
	}
	if runs[1].CallCount != 1 || runs[1].ID != "inferred:c3" {
		t.Fatalf("run 1 %#v", runs[1])
	}
	if runs[2].CallCount != 2 || runs[2].ID != "inferred:c1" || len(runs[2].Steps) != 2 {
		t.Fatalf("run 2 %#v", runs[2])
	}
}
