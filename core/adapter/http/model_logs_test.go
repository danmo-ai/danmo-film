package httpapi

import (
	"context"
	"errors"
	"testing"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/library"
)

type logTestLLM struct{ err error }

func (p *logTestLLM) ID() string      { return "test-provider" }
func (p *logTestLLM) Available() bool { return true }
func (p *logTestLLM) Chat(context.Context, port.LLMChatRequest) (port.LLMChatResponse, error) {
	return port.LLMChatResponse{Content: "ok", Usage: &port.LLMUsage{PromptTokens: 20, CompletionTokens: 5}}, p.err
}

func TestLoggedLLMRecordsUsageAndErrors(t *testing.T) {
	app := &App{ModelCalls: jsonl.NewModelCallStore(t.TempDir())}
	provider := &loggedLLMProvider{inner: &logTestLLM{}, app: app, episodeID: "lep_test", operation: "script_pipeline"}
	_, err := provider.Chat(context.Background(), port.LLMChatRequest{Model: "test/model"})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := app.ModelCalls.List(port.ModelCallFilter{})
	if err != nil || len(rows) != 1 || rows[0].InputTokens != 20 || rows[0].OutputTokens != 5 {
		t.Fatalf("rows %#v, err %v", rows, err)
	}
	if messages, ok := rows[0].Request["messages"].(float64); !ok || messages != 0 {
		t.Fatalf("llm request metadata %#v", rows[0].Request)
	}
	if chars, ok := rows[0].Response["content_chars"].(float64); !ok || chars != 2 {
		t.Fatalf("llm response metadata %#v", rows[0].Response)
	}
	provider.inner = &logTestLLM{err: errors.New("provider failed")}
	_, _ = provider.Chat(context.Background(), port.LLMChatRequest{Model: "test/model"})
	rows, _ = app.ModelCalls.List(port.ModelCallFilter{Status: "failed"})
	if len(rows) != 1 || rows[0].Error != "provider failed" {
		t.Fatalf("failed rows %#v", rows)
	}
}

func TestLoggedLLMResolvesDefaultModelForPipelines(t *testing.T) {
	app := &App{ModelCalls: jsonl.NewModelCallStore(t.TempDir()), Settings: config.Defaults()}
	want := config.DefaultLLMModelID(app.Settings)
	provider := &loggedLLMProvider{inner: &logTestLLM{}, app: app, episodeID: "lep_test", operation: "script_pipeline"}
	if _, err := provider.Chat(context.Background(), port.LLMChatRequest{}); err != nil {
		t.Fatal(err)
	}
	rows, err := app.ModelCalls.List(port.ModelCallFilter{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %#v, err %v", rows, err)
	}
	if want == "" || rows[0].Model != want {
		t.Fatalf("model %q, want resolved default %q", rows[0].Model, want)
	}
}

func TestRecordMediaCallKeepsOnlyOperationalParams(t *testing.T) {
	dir := t.TempDir()
	app := &App{ModelCalls: jsonl.NewModelCallStore(dir), Jobs: jsonl.NewJobStore(dir)}
	body := map[string]any{"model": "p/m", "prompt": "private prompt", "api_key": "secret", "size": "1920x1080",
		"n": 2, "fps": 24, "generation_semantic": "text_to_video",
		"reference_images": []any{"fas_ref_1"}, "film_reference_asset_ids": []any{"fas_ref_2"}}
	job := app.newGenerationJob(port.JobKindImage, "", body)
	if job == nil {
		t.Fatal("job not created")
	}
	app.recordMediaCall(job, "image", body, map[string]any{"id": "task-1"}, nil, 0, nil)
	rows, err := app.ModelCalls.List(port.ModelCallFilter{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %#v, err %v", rows, err)
	}
	if rows[0].Request["size"] != "1920x1080" || rows[0].Request["api_key"] != nil {
		t.Fatalf("unsafe request metadata %#v", rows[0].Request)
	}
	if rows[0].Request["prompt"] != "private prompt" {
		t.Fatalf("prompt not persisted for image logs %#v", rows[0].Request)
	}
	if refs, ok := rows[0].Request["film_reference_asset_ids"].([]any); !ok || len(refs) != 1 {
		t.Fatalf("reference ids not persisted %#v", rows[0].Request)
	}
	if count, ok := rows[0].Request["n"].(float64); !ok || count != 2 {
		t.Fatalf("image count not persisted %#v", rows[0].Request)
	}
	if fps, ok := rows[0].Request["fps"].(float64); !ok || fps != 24 {
		t.Fatalf("fps not persisted %#v", rows[0].Request)
	}
	if rows[0].Request["generation_semantic"] != "text_to_video" {
		t.Fatalf("generation semantic not persisted %#v", rows[0].Request)
	}
	if rows[0].JobID != job.ID {
		t.Fatalf("job linkage %q, want %q", rows[0].JobID, job.ID)
	}
	// The asynchronous task id moves the job to running and links the call.
	stored, err := app.Jobs.Get(job.ID)
	if err != nil || stored == nil {
		t.Fatalf("job %#v, err %v", stored, err)
	}
	if stored.Status != port.JobRunning || stored.ProviderTaskID != "task-1" || stored.ModelCallID != rows[0].ID {
		t.Fatalf("job state %#v", stored)
	}
}

func TestMediaCallScopeKeepsSeriesOutOfEpisodeColumn(t *testing.T) {
	dir := t.TempDir()
	app := &App{
		ModelCalls: jsonl.NewModelCallStore(dir), Jobs: jsonl.NewJobStore(dir),
		Episodes: library.NewEpisodeStore(dir), Series: library.NewSeriesStore(dir),
	}
	show, err := app.Series.Create("测试剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"model": "p/m", "prompt": "cast portrait", "metadata": map[string]any{
		"owner_id": show.ID, "long_video_phase": "cast_identity", "cast_character_id": "char_1",
	}}
	job := app.newGenerationJob(port.JobKindImage, "", body)
	if job == nil {
		t.Fatal("job not created")
	}
	if job.SeriesID != show.ID || job.EpisodeID != "" {
		t.Fatalf("job scope series=%q episode=%q", job.SeriesID, job.EpisodeID)
	}
	app.recordMediaCall(job, "image", body, map[string]any{"id": "task-1"}, nil, 0, nil)
	rows, err := app.ModelCalls.List(port.ModelCallFilter{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %#v, err %v", rows, err)
	}
	if rows[0].SeriesID != show.ID || rows[0].EpisodeID != "" {
		t.Fatalf("call scope series=%q episode=%q", rows[0].SeriesID, rows[0].EpisodeID)
	}
	if rows[0].Request["cast_character_id"] != "char_1" {
		t.Fatalf("target metadata missing %#v", rows[0].Request)
	}
	items := []port.ModelCall{rows[0]}
	app.decorateModelCalls(items)
	if items[0].SeriesTitle != "测试剧" || items[0].EpisodeTitle != "" {
		t.Fatalf("titles series=%q episode=%q", items[0].SeriesTitle, items[0].EpisodeTitle)
	}
	// Legacy rows wrote a series owner into episode_id; display must repair it.
	legacy := []port.ModelCall{{EpisodeID: show.ID}}
	app.decorateModelCalls(legacy)
	if legacy[0].EpisodeID != "" || legacy[0].SeriesID != show.ID || legacy[0].SeriesTitle != "测试剧" {
		t.Fatalf("legacy scope %#v", legacy[0])
	}
}

func TestLoggedLLMUsesRouteEpisodeScope(t *testing.T) {
	app := &App{ModelCalls: jsonl.NewModelCallStore(t.TempDir())}
	provider := &loggedLLMProvider{inner: &logTestLLM{}, app: app, operation: "production"}
	if _, err := provider.Chat(withLLMEpisode(context.Background(), "lvp_scope"), port.LLMChatRequest{}); err != nil {
		t.Fatal(err)
	}
	rows, err := app.ModelCalls.List(port.ModelCallFilter{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %#v, err %v", rows, err)
	}
	if rows[0].EpisodeID != "lvp_scope" {
		t.Fatalf("episode scope = %q", rows[0].EpisodeID)
	}
}
