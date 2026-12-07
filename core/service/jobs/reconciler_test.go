package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/library"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

type fakeGen struct {
	id    string
	tasks map[string]map[string]any
	calls int
}

func newFakeGen() *fakeGen { return &fakeGen{id: "fake-vendor", tasks: map[string]map[string]any{}} }

func (f *fakeGen) ID() string { return f.id }
func (f *fakeGen) Health(context.Context) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}
func (f *fakeGen) ListModels(context.Context, string) ([]map[string]any, error) {
	return nil, nil
}
func (f *fakeGen) GetRegistry(context.Context) (map[string]any, error) { return map[string]any{}, nil }
func (f *fakeGen) ListAdapters(context.Context, string) (any, error)   { return nil, nil }
func (f *fakeGen) CreateImage(context.Context, map[string]any) (map[string]any, error) {
	return nil, fmt.Errorf("not used")
}
func (f *fakeGen) CreateOmniVideo(context.Context, port.OmniVideoRequest) (*port.OmniTask, error) {
	return nil, fmt.Errorf("not used")
}
func (f *fakeGen) CreateAudio(context.Context, port.AudioRequest) (*port.OmniTask, error) {
	return nil, fmt.Errorf("not used")
}
func (f *fakeGen) GetTask(_ context.Context, taskID string) (map[string]any, error) {
	f.calls++
	task, ok := f.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("unknown task %s", taskID)
	}
	return task, nil
}
func (f *fakeGen) DownloadResult(_ context.Context, _ string, dest string) error {
	return os.WriteFile(dest, []byte("fake-media-bytes"), 0o644)
}
func (f *fakeGen) StageInput(context.Context, string, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (f *fakeGen) IterTaskSSE(context.Context, string) (<-chan port.SSEEvent, error) {
	return nil, fmt.Errorf("not used")
}

type harness struct {
	db       *sqlite.DB
	jobs     *jsonl.JobStore
	calls    *jsonl.ModelCallStore
	episodes *library.EpisodeStore
	series   *library.SeriesStore
	records  *library.ProductionStore
	assets   *sqlite.AssetStore
	gen      *fakeGen
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &harness{
		db:       db,
		jobs:     jsonl.NewJobStore(dir),
		calls:    jsonl.NewModelCallStore(dir),
		episodes: library.NewEpisodeStore(dir),
		series:   library.NewSeriesStore(dir),
		records:  library.NewProductionStore(dir),
		assets:   sqlite.NewAssetStore(db, filepath.Join(dir, "assets")),
		gen:      newFakeGen(),
	}
}

func (h *harness) episode(t *testing.T, title string, state map[string]any) *port.EpisodeDetail {
	t.Helper()
	series, err := h.series.Create("测试剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	if state == nil {
		state = map[string]any{}
	}
	state["series_id"] = series.ID
	state["season_number"] = 1
	state["episode_number"] = 1
	ep, err := h.episodes.Create(title, state)
	if err != nil {
		t.Fatal(err)
	}
	return ep
}

func (h *harness) reconciler() *Reconciler {
	return &Reconciler{
		Jobs:    h.jobs,
		Calls:   h.calls,
		Records: h.records,
		Assets:  h.assets,
		Gen:     func() port.GenerationProvider { return h.gen },
		Project: &Projector{Episodes: h.episodes, Series: h.series, Now: func() string { return "2026-01-01T00:00:00Z" }},
		Logf:    func(string, ...any) {},
	}
}

func TestReconcilerProjectsFinishedIdentityImage(t *testing.T) {
	h := newHarness(t)
	episode := h.episode(t, "第一集", map[string]any{
		"characters": []any{
			map[string]any{
				"id": "chr_hero", "looks": []any{},
				"identity_sheet": map[string]any{"master_angle": "front", "views": []any{
					map[string]any{"angle": "front"},
				}},
			},
		},
	})
	job, err := h.jobs.Create(port.Job{
		Kind: port.JobKindImage, Phase: "cast_identity", EpisodeID: episode.ID,
		Target: map[string]any{"cast_character_id": "chr_hero", "cast_identity_angle": "front"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.jobs.SetProviderTask(job.ID, "prov:img_1"); err != nil {
		t.Fatal(err)
	}
	h.gen.tasks["prov:img_1"] = map[string]any{"status": "completed", "asset_ids": []any{"provider-img-1"}}

	h.reconciler().ReconcileOnce(context.Background())

	stored, _ := h.jobs.Get(job.ID)
	if stored == nil || stored.Status != port.JobCompleted {
		t.Fatalf("job %#v", stored)
	}
	assetIDs, _ := stored.Result["asset_ids"].([]any)
	if len(assetIDs) != 1 {
		t.Fatalf("result %#v", stored.Result)
	}
	assetID := fmt.Sprint(assetIDs[0])
	if !sqlite.IsFilmAssetID(assetID) {
		t.Fatalf("asset id %q is not a Film asset", assetID)
	}

	reloaded, err := h.episodes.Get(episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	characters, _ := reloaded.State["characters"].([]any)
	character, _ := characters[0].(map[string]any)
	sheet, _ := character["identity_sheet"].(map[string]any)
	views, _ := sheet["views"].([]any)
	view, _ := views[0].(map[string]any)
	if view["asset_id"] != assetID {
		t.Fatalf("identity view not projected: %#v", view)
	}
}

func TestReconcilerProjectsKeyframeTake(t *testing.T) {
	h := newHarness(t)
	episode := h.episode(t, "第一集", map[string]any{
		"shots": []any{map[string]any{"id": "sh1", "status": "draft", "error": "old"}},
	})
	job, _ := h.jobs.Create(port.Job{
		Kind: port.JobKindImage, Phase: "keyframe", EpisodeID: episode.ID, ShotID: "sh1",
		Target: map[string]any{"long_video_shot_id": "sh1", "long_video_phase": "keyframe"},
	})
	_ = h.jobs.SetProviderTask(job.ID, "prov:img_2")
	h.gen.tasks["prov:img_2"] = map[string]any{"status": "completed", "asset_ids": []any{"provider-img-2"}}

	h.reconciler().ReconcileOnce(context.Background())

	reloaded, _ := h.episodes.Get(episode.ID)
	shots, _ := reloaded.State["shots"].([]any)
	shot, _ := shots[0].(map[string]any)
	if shot["keyframe_asset_id"] == nil || shot["keyframe_asset_id"] == "" {
		t.Fatalf("keyframe not projected: %#v", shot)
	}
	if shot["status"] != "keyframe_ready" || shot["stale"] != false {
		t.Fatalf("shot status %#v", shot)
	}
	if _, exists := shot["error"]; exists {
		t.Fatalf("stale error kept: %#v", shot)
	}
	takes, _ := shot["keyframe_takes"].([]any)
	if len(takes) != 1 {
		t.Fatalf("takes %#v", takes)
	}
	take, _ := takes[0].(map[string]any)
	if take["take_id"] != "take_"+job.ID || take["selected"] != true {
		t.Fatalf("take row %#v", take)
	}
	// Re-running the same job is idempotent (no duplicate take).
	h.reconciler().ReconcileJob(context.Background(), *job)
	reloaded, _ = h.episodes.Get(episode.ID)
	shots, _ = reloaded.State["shots"].([]any)
	shot, _ = shots[0].(map[string]any)
	if takes, _ := shot["keyframe_takes"].([]any); len(takes) != 1 {
		t.Fatalf("duplicate take after replay: %#v", takes)
	}
}

func TestReconcilerPublishesImageAssetsToModelCall(t *testing.T) {
	h := newHarness(t)
	call, err := h.calls.Append(port.ModelCall{Kind: "image", Provider: "fake-vendor", Model: "p/m", Status: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	job, _ := h.jobs.Create(port.Job{Kind: port.JobKindImage, EpisodeID: "lep_1", Phase: "scene_ref"})
	_ = h.jobs.LinkModelCall(job.ID, call.ID)
	_ = h.jobs.SetProviderTask(job.ID, "prov:img_preview")
	h.gen.tasks["prov:img_preview"] = map[string]any{"status": "completed", "asset_ids": []any{"provider-img-preview"}}

	h.reconciler().ReconcileOnce(context.Background())

	saved, err := h.calls.Get(call.ID)
	if err != nil || saved == nil || saved.Status != "completed" {
		t.Fatalf("call %#v, err %v", saved, err)
	}
	assetIDs, _ := saved.Response["asset_ids"].([]any)
	if len(assetIDs) != 1 || !sqlite.IsFilmAssetID(fmt.Sprint(assetIDs[0])) {
		t.Fatalf("call response assets %#v", saved.Response)
	}
	if saved.Response["status"] != "completed" {
		t.Fatalf("call response status %#v", saved.Response)
	}
}

func TestReconcilerFailsJobAndModelCall(t *testing.T) {
	h := newHarness(t)
	call, err := h.calls.Append(port.ModelCall{Kind: "image", Provider: "fake-vendor", Model: "p/m", Status: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	job, _ := h.jobs.Create(port.Job{Kind: port.JobKindImage, EpisodeID: "lep_1", Phase: "scene_ref"})
	_ = h.jobs.LinkModelCall(job.ID, call.ID)
	_ = h.jobs.SetProviderTask(job.ID, "prov:fail")
	h.gen.tasks["prov:fail"] = map[string]any{"status": "failed", "error": "vendor exploded"}

	h.reconciler().ReconcileOnce(context.Background())

	stored, _ := h.jobs.Get(job.ID)
	if stored == nil || stored.Status != port.JobFailed || stored.Error != "vendor exploded" {
		t.Fatalf("job %#v", stored)
	}
	savedCall, _ := h.calls.Get(call.ID)
	if savedCall == nil || savedCall.Status != "failed" || savedCall.Error != "vendor exploded" {
		t.Fatalf("call %#v", savedCall)
	}
}

func TestReconcilerFailsStaleQueuedJob(t *testing.T) {
	h := newHarness(t)
	job, _ := h.jobs.Create(port.Job{Kind: port.JobKindImage, EpisodeID: "lep_1"})
	old := time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	job.CreatedAt, job.UpdatedAt = old, old
	raw, _ := json.Marshal(map[string]any{"event": "job", "job": job})
	if err := os.WriteFile(h.jobs.Path, append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	h.reconciler().ReconcileOnce(context.Background())
	stored, _ := h.jobs.Get(job.ID)
	if stored == nil || stored.Status != port.JobFailed {
		t.Fatalf("stale queued job %#v", stored)
	}
}

func TestReconcilerGroupCompletedAndAdopted(t *testing.T) {
	h := newHarness(t)
	groupID := "g1"
	episode := h.episode(t, "第一集", nil)
	episodeID, seriesID := episode.ID, episode.SeriesID
	if _, err := h.records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggShotGroup, ID: "prod_" + episodeID + "_group_" + groupID,
		EpisodeID: episodeID, SeriesID: seriesID, Status: "locked",
		State: map[string]any{"group_id": groupID, "request_hash": "hash-1"},
	}); err != nil {
		t.Fatal(err)
	}
	job, _ := h.jobs.Create(port.Job{
		Kind: port.JobKindVideoGroup, EpisodeID: episodeID, SeriesID: seriesID, GroupID: groupID,
		RequestHash: "hash-1",
	})
	_ = h.jobs.SetProviderTask(job.ID, "prov:grp")

	ingested := 0
	rec := h.reconciler()
	rec.IngestGroup = func(context.Context, string, string, port.GenerationProvider, port.AssetStore) (*port.OmniTask, error) {
		ingested++
		return &port.OmniTask{ID: "prov:grp", Status: "completed", AssetIDs: []string{"fas_take_1"}}, nil
	}
	h.gen.tasks["prov:grp"] = map[string]any{"status": "completed"}
	rec.ReconcileOnce(context.Background())

	stored, _ := h.jobs.Get(job.ID)
	if stored == nil || stored.Status != port.JobCompleted || ingested != 1 {
		t.Fatalf("group job %#v ingested %d", stored, ingested)
	}

	// A group already published is adopted without a duplicate ingest.
	second, _ := h.jobs.Create(port.Job{
		Kind: port.JobKindVideoGroup, EpisodeID: episodeID, SeriesID: seriesID, GroupID: groupID,
		RequestHash: "hash-2",
	})
	_ = h.jobs.SetProviderTask(second.ID, "prov:grp2")
	row, _ := h.records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+groupID)
	if row != nil {
		_, _ = h.records.UpdateAggregate(port.AggShotGroup, row.ID, "media_ready", row.State)
	}
	rec.ReconcileOnce(context.Background())
	adopted, _ := h.jobs.Get(second.ID)
	if adopted == nil || adopted.Status != port.JobCompleted || ingested != 1 {
		t.Fatalf("adopted job %#v ingested %d", adopted, ingested)
	}
}

func TestAdoptInflightGroups(t *testing.T) {
	h := newHarness(t)
	episode := h.episode(t, "第一集", nil)
	groupID := "g9"
	recordID := "prod_" + episode.ID + "_group_" + groupID
	if _, err := h.records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggShotGroup, ID: recordID, EpisodeID: episode.ID, SeriesID: episode.SeriesID,
		Status: "locked", State: map[string]any{"group_id": groupID, "request_hash": "hash-9"},
	}); err != nil {
		t.Fatal(err)
	}
	row, _ := h.records.GetAggregate(port.AggShotGroup, recordID)
	state := map[string]any{"group_id": groupID, "request_hash": "hash-9", "task_id": "prov:grp9"}
	if _, err := h.records.UpdateAggregate(port.AggShotGroup, row.ID, "generating", state); err != nil {
		t.Fatal(err)
	}
	adopted, err := AdoptInflight(h.records, h.jobs)
	if err != nil || adopted != 1 {
		t.Fatalf("adopted %d err %v", adopted, err)
	}
	active, _ := h.jobs.ListActive(10)
	if len(active) != 1 || active[0].ProviderTaskID != "prov:grp9" || active[0].GroupID != groupID {
		t.Fatalf("active %#v", active)
	}
	// Second start is a no-op.
	again, err := AdoptInflight(h.records, h.jobs)
	if err != nil || len(mustActive(t, h.jobs)) != 1 {
		t.Fatalf("second adopt %d err %v", again, err)
	}
}

func mustActive(t *testing.T, store port.JobStore) []port.Job {
	t.Helper()
	rows, err := store.ListActive(10)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestReconcilerResumesParseOwnedByPreviousProcess(t *testing.T) {
	h := newHarness(t)
	job, err := h.jobs.Create(port.Job{Kind: port.JobKindParse, Status: port.JobRunning, OwnerID: "old-process", EpisodeID: "ep1", Request: map[string]any{"reparse": true}})
	if err != nil {
		t.Fatal(err)
	}
	resumed := make(chan string, 1)
	r := h.reconciler()
	r.OwnerID = "new-process"
	r.ResumeParse = func(_ context.Context, job port.Job) error {
		if err := h.jobs.Finish(job.ID, port.JobCompleted, "", map[string]any{"recovered": true}); err != nil {
			return err
		}
		resumed <- job.ID
		return nil
	}
	r.ReconcileOnce(context.Background())
	select {
	case id := <-resumed:
		if id != job.ID {
			t.Fatalf("resumed %s, want %s", id, job.ID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("previous-process parse was not resumed")
	}
	stored, err := h.jobs.Get(job.ID)
	if err != nil || stored.Status != port.JobCompleted {
		t.Fatalf("recovered job = %+v, %v", stored, err)
	}
}

func TestReconcilerDoesNotDuplicateCurrentProcessParse(t *testing.T) {
	h := newHarness(t)
	_, err := h.jobs.Create(port.Job{Kind: port.JobKindParse, Status: port.JobRunning, OwnerID: "current"})
	if err != nil {
		t.Fatal(err)
	}
	r := h.reconciler()
	r.OwnerID = "current"
	r.ResumeParse = func(context.Context, port.Job) error { t.Fatal("current process job must not be resumed"); return nil }
	r.ReconcileOnce(context.Background())
}
