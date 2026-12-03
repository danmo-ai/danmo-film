package httpapi

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

type logTestLLM struct{ err error }

func (p *logTestLLM) ID() string      { return "test-provider" }
func (p *logTestLLM) Available() bool { return true }
func (p *logTestLLM) Chat(context.Context, port.LLMChatRequest) (port.LLMChatResponse, error) {
	return port.LLMChatResponse{Usage: &port.LLMUsage{PromptTokens: 20, CompletionTokens: 5}}, p.err
}

func TestLoggedLLMRecordsUsageAndErrors(t *testing.T) {
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{ModelCalls: sqlite.NewModelCallStore(db)}
	provider := &loggedLLMProvider{inner: &logTestLLM{}, app: app, projectID: "lvp_test", operation: "script_pipeline"}
	_, err = provider.Chat(context.Background(), port.LLMChatRequest{Model: "test/model"})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := app.ModelCalls.List(port.ModelCallFilter{})
	if err != nil || len(rows) != 1 || rows[0].InputTokens != 20 || rows[0].OutputTokens != 5 {
		t.Fatalf("rows %#v, err %v", rows, err)
	}
	provider.inner = &logTestLLM{err: errors.New("provider failed")}
	_, _ = provider.Chat(context.Background(), port.LLMChatRequest{Model: "test/model"})
	rows, _ = app.ModelCalls.List(port.ModelCallFilter{Status: "failed"})
	if len(rows) != 1 || rows[0].Error != "provider failed" {
		t.Fatalf("failed rows %#v", rows)
	}
}

func TestLoggedLLMResolvesDefaultModelForPipelines(t *testing.T) {
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{ModelCalls: sqlite.NewModelCallStore(db), Settings: config.Defaults()}
	want := config.DefaultLLMModelID(app.Settings)
	provider := &loggedLLMProvider{inner: &logTestLLM{}, app: app, projectID: "lvp_test", operation: "script_pipeline"}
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
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{ModelCalls: sqlite.NewModelCallStore(db)}
	app.recordMediaCall("image", map[string]any{"model": "p/m", "prompt": "private prompt", "api_key": "secret", "size": "1920x1080"}, map[string]any{"id": "task-1"}, nil, 0, nil)
	rows, err := app.ModelCalls.List(port.ModelCallFilter{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %#v, err %v", rows, err)
	}
	if rows[0].Request["size"] != "1920x1080" || rows[0].Request["api_key"] != nil || rows[0].Request["prompt"] != nil {
		t.Fatalf("unsafe request metadata %#v", rows[0].Request)
	}
}
