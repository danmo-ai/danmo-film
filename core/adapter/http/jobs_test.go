package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/library"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

type jobsTestGen struct {
	createImageCalls int
	cancelled        []string
}

func (f *jobsTestGen) ID() string { return "test-vendor" }
func (f *jobsTestGen) Health(context.Context) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}
func (f *jobsTestGen) ListModels(context.Context, string) ([]map[string]any, error) {
	return nil, nil
}
func (f *jobsTestGen) GetRegistry(context.Context) (map[string]any, error) {
	return map[string]any{}, nil
}
func (f *jobsTestGen) ListAdapters(context.Context, string) (any, error) { return nil, nil }
func (f *jobsTestGen) CreateImage(_ context.Context, body map[string]any) (map[string]any, error) {
	f.createImageCalls++
	return map[string]any{"id": fmt.Sprintf("test-vendor:native_%d", f.createImageCalls), "status": "queued"}, nil
}
func (f *jobsTestGen) CreateOmniVideo(context.Context, port.OmniVideoRequest) (*port.OmniTask, error) {
	return nil, fmt.Errorf("not used")
}
func (f *jobsTestGen) CreateAudio(context.Context, port.AudioRequest) (*port.OmniTask, error) {
	return nil, fmt.Errorf("not used")
}
func (f *jobsTestGen) GetTask(context.Context, string) (map[string]any, error) {
	return map[string]any{"status": "running"}, nil
}
func (f *jobsTestGen) DownloadResult(context.Context, string, string) error { return nil }
func (f *jobsTestGen) StageInput(context.Context, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (f *jobsTestGen) IterTaskSSE(context.Context, string) (<-chan port.SSEEvent, error) {
	return nil, fmt.Errorf("not used")
}
func (f *jobsTestGen) CancelTask(_ context.Context, taskID string) error {
	f.cancelled = append(f.cancelled, taskID)
	return nil
}

func newJobsTestRouter(t *testing.T) (*gin.Engine, *jsonl.JobStore, *library.EpisodeStore, *library.SeriesStore) {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	jobsStore := jsonl.NewJobStore(dir)
	episodeStore := library.NewEpisodeStore(dir)
	app := &App{
		Jobs: jobsStore, Episodes: episodeStore, ModelCalls: jsonl.NewModelCallStore(dir),
		Assets: sqlite.NewAssetStore(db, filepath.Join(dir, "assets")),
		Gen:    &jobsTestGen{},
	}
	return NewRouter(app), jobsStore, episodeStore, library.NewSeriesStore(dir)
}

func jobsCall(t *testing.T, router *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func TestJobsListAndFilter(t *testing.T) {
	router, store, episodes, series := newJobsTestRouter(t)
	show, err := series.Create("测试剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	episode, err := episodes.Create("第一集", map[string]any{"series_id": show.ID, "season_number": 1, "episode_number": 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(port.Job{Kind: port.JobKindImage, EpisodeID: episode.ID, Phase: "keyframe"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(port.Job{Kind: port.JobKindParse, EpisodeID: episode.ID}); err != nil {
		t.Fatal(err)
	}
	resp := jobsCall(t, router, http.MethodGet, "/api/jobs?episode_id="+episode.ID, nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("list jobs: %d %s", resp.Code, resp.Body.String())
	}
	var list struct {
		Jobs []map[string]any `json:"jobs"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Jobs) != 2 {
		t.Fatalf("jobs %#v", list.Jobs)
	}
	if list.Jobs[0]["episode_title"] != "第一集" {
		t.Fatalf("episode title %#v", list.Jobs[0])
	}
	filtered := jobsCall(t, router, http.MethodGet, "/api/jobs?episode_id="+episode.ID+"&kind=parse", nil)
	var only struct {
		Jobs []map[string]any `json:"jobs"`
	}
	_ = json.Unmarshal(filtered.Body.Bytes(), &only)
	if len(only.Jobs) != 1 || only.Jobs[0]["kind"] != port.JobKindParse {
		t.Fatalf("kind filter %#v", only.Jobs)
	}
	missing := jobsCall(t, router, http.MethodGet, "/api/jobs/fjob_missing", nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing job status %d", missing.Code)
	}
}

func TestJobsCancelUsesProviderTask(t *testing.T) {
	router, store, _, _ := newJobsTestRouter(t)
	job, _ := store.Create(port.Job{Kind: port.JobKindImage, EpisodeID: "lep_1"})
	_ = store.SetProviderTask(job.ID, "test-vendor:native_9")

	resp := jobsCall(t, router, http.MethodDelete, "/api/jobs/"+job.ID, nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", resp.Code, resp.Body.String())
	}
	stored, _ := store.Get(job.ID)
	if stored == nil || stored.Status != port.JobCancelled {
		t.Fatalf("job %#v", stored)
	}
}

func TestJobsRetryImageResubmitsStoredRequest(t *testing.T) {
	router, store, _, _ := newJobsTestRouter(t)
	job, _ := store.Create(port.Job{
		Kind: port.JobKindImage, EpisodeID: "lep_1", Phase: "scene_ref",
		Target:  map[string]any{"scene_id": "scn_1", "scene_look_id": "look_1"},
		Request: map[string]any{"model": "test-vendor/model", "prompt": "竹林"},
	})
	resp := jobsCall(t, router, http.MethodPost, "/api/jobs/"+job.ID+"/retry", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("retry: %d %s", resp.Code, resp.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(resp.Body.Bytes(), &out)
	nextID, _ := out["job_id"].(string)
	if nextID == "" || nextID == job.ID {
		t.Fatalf("retry job id %#v", out)
	}
	next, _ := store.Get(nextID)
	if next == nil || next.Phase != "scene_ref" || next.Target["scene_id"] != "scn_1" || next.Kind != port.JobKindImage {
		t.Fatalf("retry job %#v", next)
	}
	if next.ProviderTaskID == "" {
		t.Fatalf("retry job not linked to provider task: %#v", next)
	}
}

func TestJobsStreamEmitsTerminalState(t *testing.T) {
	router, store, _, _ := newJobsTestRouter(t)
	completed, _ := store.Create(port.Job{Kind: port.JobKindImage, EpisodeID: "lep_1"})
	if err := store.Finish(completed.ID, port.JobCompleted, "", map[string]any{"asset_ids": []string{"fas_done"}}); err != nil {
		t.Fatal(err)
	}
	resp := jobsCall(t, router, http.MethodGet, "/api/jobs/"+completed.ID+"/stream", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("stream: %d %s", resp.Code, resp.Body.String())
	}
	body := resp.Body.String()
	if !strings.Contains(body, "event: done") || !strings.Contains(body, "fas_done") {
		t.Fatalf("stream body %q", body)
	}
	missing := jobsCall(t, router, http.MethodGet, "/api/jobs/fjob_missing/stream", nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing job stream %d", missing.Code)
	}
}
