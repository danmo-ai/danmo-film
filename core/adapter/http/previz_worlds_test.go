package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/library"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func TestPrevizWorldRegistryHTTP(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("DANMO_FILM_WORKSPACE", workspace)
	db, err := sqlite.Open(filepath.Join(workspace, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seriesStore := library.NewSeriesStore(workspace)
	app := &App{
		Series:     seriesStore,
		Episodes:   library.NewEpisodeStore(workspace),
		Records:    library.NewProductionStore(workspace),
		Activity:   jsonl.NewActivityStore(workspace),
		ModelCalls: jsonl.NewModelCallStore(workspace),
	}
	router := NewRouter(app)
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	created := request(http.MethodPost, "/api/long-video/worlds", map[string]any{"world_id": "registry_world"})
	if created.Code != http.StatusOK {
		t.Fatalf("create world: %d %s", created.Code, created.Body.String())
	}
	var row map[string]any
	if err := json.Unmarshal(created.Body.Bytes(), &row); err != nil {
		t.Fatal(err)
	}
	if row["status"] != "ready" {
		t.Fatalf("blank-template world must be ready: %+v", row)
	}
	list := request(http.MethodGet, "/api/long-video/worlds", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list worlds: %d %s", list.Code, list.Body.String())
	}
	series, err := seriesStore.Create("绑定测试剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	bindPath := "/api/long-video/series/" + series.ID + "/previz-world"
	if early := request(http.MethodPut, bindPath, map[string]any{"world_id": "registry_world"}); early.Code != http.StatusOK {
		t.Fatalf("empty world must be bindable before Agent builds world.blend: %d %s", early.Code, early.Body.String())
	}
	if bound := request(http.MethodPut, bindPath, map[string]any{"world_id": "registry_world"}); bound.Code != http.StatusOK {
		t.Fatalf("bind ready world: %d %s", bound.Code, bound.Body.String())
	}
	list = request(http.MethodGet, "/api/long-video/worlds", nil)
	var payload struct {
		Items []struct {
			WorldID     string `json:"world_id"`
			Status      string `json:"status"`
			BoundSeries []struct {
				SeriesID string `json:"series_id"`
			} `json:"bound_series"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 1 || payload.Items[0].Status != "ready" || len(payload.Items[0].BoundSeries) != 1 || payload.Items[0].BoundSeries[0].SeriesID != series.ID {
		t.Fatalf("registry binding not reflected: %+v", payload.Items)
	}
}
