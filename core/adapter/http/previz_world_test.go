package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/library"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func TestPrevizWorldBinding(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("DANMO_FILM_WORKSPACE", workspace)
	db, err := sqlite.Open(filepath.Join(workspace, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seriesStore := library.NewSeriesStore(workspace)
	episodeStore := library.NewEpisodeStore(workspace)
	records := library.NewProductionStore(workspace)
	app := &App{
		Episodes: episodeStore, Series: seriesStore, Records: records,
		Activity:   jsonl.NewActivityStore(workspace),
		ModelCalls: jsonl.NewModelCallStore(workspace),
		Settings: config.Settings{"providers": map[string]any{
			"video_model_params": config.OmniCapabilityToAny(config.SeedOmniCapabilities()),
		}},
	}
	router := NewRouter(app)
	series, err := seriesStore.Create("复用世界的测试剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	worldDir := filepath.Join(workspace, "worlds", "city_01")
	if err := os.MkdirAll(worldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worldDir, "world.blend"), []byte("BLENDER fixture world"), 0o644); err != nil {
		t.Fatal(err)
	}

	request := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var reader *bytes.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			reader = bytes.NewReader(raw)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}

	bound := request(http.MethodPut, "/api/long-video/series/"+series.ID+"/previz-world", map[string]any{"world_id": "city_01"})
	if bound.Code != http.StatusOK {
		t.Fatalf("bind world: %d %s", bound.Code, bound.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(bound.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["root"] != worldDir || payload["read_only"] != true {
		t.Fatalf("unexpected world binding: %+v", payload)
	}
	got := request(http.MethodGet, "/api/long-video/series/"+series.ID+"/previz-world", nil)
	if got.Code != http.StatusOK {
		t.Fatalf("get world: %d %s", got.Code, got.Body.String())
	}

	absent := request(http.MethodPut, "/api/long-video/series/"+series.ID+"/previz-world", map[string]any{"world_id": "missing_world"})
	if absent.Code != http.StatusOK {
		t.Fatalf("binding an unregistered world should initialize a blank template: %d %s", absent.Code, absent.Body.String())
	}
	missing := request(http.MethodPut, "/api/long-video/series/"+series.ID+"/previz-world", map[string]any{"world_id": "../bad"})
	if missing.Code == http.StatusOK {
		t.Fatalf("traversal world id must be rejected: %s", missing.Body.String())
	}
}
