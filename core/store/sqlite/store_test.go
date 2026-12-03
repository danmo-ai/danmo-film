package sqlite

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func TestAssetAndProjectRoundTrip(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	src := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(src, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	assets := NewAssetStore(db, filepath.Join(dir, "assets"))
	row, err := assets.CreateFromFile(src, port.CreateAssetOpts{Kind: "image", MimeType: "text/plain", SourceProvider: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if !IsFilmAssetID(row.ID) {
		t.Fatal(row.ID)
	}
	got, err := assets.Get(row.ID)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	ps := NewProjectStore(db)
	p, err := ps.Create("T", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if !port.IsV4State(p.State) || p.Incompatible {
		t.Fatalf("new projects must be v4: %+v", p)
	}
	list, err := ps.List(10)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %#v", err, list)
	}
	if list[0].Incompatible {
		t.Fatal("new project flagged incompatible")
	}
	if p.Title != "T" {
		t.Fatal(p.Title)
	}
}

func TestSeriesEpisodeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ps := NewProjectStore(db)
	ss := NewSeriesStore(db)

	series, err := ss.Create("短剧A", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !port.IsV4State(series.State) {
		t.Fatalf("new series must be v4: %+v", series.State)
	}
	ep1, err := ps.Create("第 1 集", map[string]any{"series_id": series.ID, "episode_number": 1})
	if err != nil {
		t.Fatal(err)
	}
	link, err := ss.AddEpisode(series.ID, ep1.ID, "第 1 集", 1, 1)
	if err != nil || link.EpisodeNumber != 1 || link.SeasonNumber != 1 {
		t.Fatalf("%v %#v", err, link)
	}
	n, err := ss.NextEpisodeNumber(series.ID, 1)
	if err != nil || n != 2 {
		t.Fatalf("next=%d err=%v", n, err)
	}
	ep2, err := ps.Create("第 2 集", map[string]any{"series_id": series.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ss.AddEpisode(series.ID, ep2.ID, "第 2 集", 1, 2); err != nil {
		t.Fatal(err)
	}
	epS2, err := ps.Create("S2E1", map[string]any{"series_id": series.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ss.AddEpisode(series.ID, epS2.ID, "S2E1", 2, 1); err != nil {
		t.Fatal(err)
	}
	eps, err := ss.ListEpisodes(series.ID)
	if err != nil || len(eps) != 3 {
		t.Fatalf("%v %#v", err, eps)
	}
	if eps[0].SeasonNumber != 1 || eps[0].EpisodeNumber != 1 || eps[1].EpisodeNumber != 2 || eps[2].SeasonNumber != 2 {
		t.Fatalf("order %#v", eps)
	}
	for _, ep := range eps {
		if ep.Incompatible {
			t.Fatalf("v4 episode flagged incompatible: %+v", ep)
		}
	}
	found, epMeta, err := ss.FindSeriesByEpisode(ep2.ID)
	if err != nil || found == nil || epMeta.EpisodeNumber != 2 {
		t.Fatalf("%v %#v %#v", err, found, epMeta)
	}
	if _, err := ss.Delete(series.ID); err == nil {
		t.Fatal("expected delete blocked while episodes exist")
	}
	for _, ep := range []string{ep1.ID, ep2.ID, epS2.ID} {
		if _, err := ss.RemoveEpisode(series.ID, ep); err != nil {
			t.Fatal(err)
		}
	}
	ok, err := ss.Delete(series.ID)
	if err != nil || !ok {
		t.Fatalf("delete empty series: %v %v", ok, err)
	}
}

// insertLegacyProject simulates a pre-v4 record written by an old binary.
func insertLegacyProject(t *testing.T, db *DB, id string, version int) {
	t.Helper()
	state := map[string]any{"version": version, "shots": []any{map[string]any{"id": "s1", "keyframe_asset_id": "fas_old"}}}
	raw, _ := json.Marshal(state)
	if _, err := db.SQL.Exec(`INSERT INTO long_video_projects (id, title, state_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, "legacy", string(raw), nowLocal(), nowLocal()); err != nil {
		t.Fatal(err)
	}
}

func insertLegacySeries(t *testing.T, db *DB, id string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"version": 1, "characters": []any{map[string]any{"id": "c1", "name": "旧角色"}}, "scenes": []any{}})
	if _, err := db.SQL.Exec(`INSERT INTO film_series (id, title, state_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, "legacy series", string(raw), nowLocal(), nowLocal()); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyProjectHardCutover(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	insertLegacyProject(t, db, "lvp_legacy1", 1)
	insertLegacyProject(t, db, "lvp_legacy2", 2)
	ps := NewProjectStore(db)

	for _, id := range []string{"lvp_legacy1", "lvp_legacy2"} {
		detail, err := ps.Get(id)
		if err != nil || detail == nil {
			t.Fatalf("legacy read: %v %v", detail, err)
		}
		if !detail.Incompatible {
			t.Fatalf("legacy project %s must be incompatible", id)
		}
		// Writes fail loud with the cutover error.
		_, err = ps.Update(id, nil, map[string]any{"version": 3})
		if !errors.Is(err, port.ErrIncompatibleLegacy) {
			t.Fatalf("expected incompatible error, got %v", err)
		}
		title := "renamed"
		if _, err := ps.Update(id, &title, nil); !errors.Is(err, port.ErrIncompatibleLegacy) {
			t.Fatalf("title-only update must also fail: %v", err)
		}
	}
	// Listing surfaces incompatibility without failing.
	list, err := ps.List(10)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %#v", err, list)
	}
	for _, item := range list {
		if !item.Incompatible {
			t.Fatalf("summary must flag incompatible: %+v", item)
		}
	}
	// Creating with an explicit legacy version is rejected, not upgraded.
	if _, err := ps.Create("bad", map[string]any{"version": 1}); !errors.Is(err, port.ErrIncompatibleLegacy) {
		t.Fatalf("legacy create must fail: %v", err)
	}
	// Updating a v4 project with legacy state is rejected.
	p, _ := ps.Create("ok", nil)
	if _, err := ps.Update(p.ID, nil, map[string]any{"version": 2, "shots": []any{}}); !errors.Is(err, port.ErrIncompatibleLegacy) {
		t.Fatalf("downgrade must fail: %v", err)
	}
	// Explicit user-confirmed deletion of legacy records remains possible.
	if ok, err := ps.Delete("lvp_legacy1"); err != nil || !ok {
		t.Fatalf("explicit legacy delete: %v %v", ok, err)
	}
}

func TestLegacySeriesHardCutover(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	insertLegacySeries(t, db, "lvs_legacy")
	ss := NewSeriesStore(db)
	ps := NewProjectStore(db)

	detail, err := ss.Get("lvs_legacy")
	if err != nil || detail == nil || !detail.Incompatible {
		t.Fatalf("legacy series must be readable+incompatible: %+v %v", detail, err)
	}
	if _, err := ss.Update("lvs_legacy", nil, map[string]any{"version": 3}); !errors.Is(err, port.ErrIncompatibleLegacy) {
		t.Fatalf("legacy series update must fail: %v", err)
	}
	// Episode writes into legacy series are blocked.
	ep, _ := ps.Create("ep", nil)
	if _, err := ss.AddEpisode("lvs_legacy", ep.ID, "ep", 1, 1); !errors.Is(err, port.ErrIncompatibleLegacy) {
		t.Fatalf("AddEpisode into legacy series must fail: %v", err)
	}
	list, err := ss.List(10)
	if err != nil || len(list) != 1 || !list[0].Incompatible {
		t.Fatalf("legacy series list: %v %#v", err, list)
	}
}

func TestProjectRevisionConflict(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ps := NewProjectStore(db)
	p, err := ps.Create("T", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Schema `version` alone must not trigger optimistic locking.
	if _, err := ps.Update(p.ID, nil, map[string]any{"version": 3}); err != nil {
		t.Fatal(err)
	}
	got, _ := ps.Get(p.ID)
	if intNumber(got.State["version"], 0) != port.V4SchemaVersion {
		t.Fatalf("schema version must stay 3, got %v", got.State["version"])
	}
	if stateRevision(got.State) != 1 {
		t.Fatalf("expected revision 1 after first save, got %v", got.State["revision"])
	}
	// Matching revision succeeds and bumps.
	if _, err := ps.Update(p.ID, nil, map[string]any{"version": 3, "revision": 1}); err != nil {
		t.Fatal(err)
	}
	got, _ = ps.Get(p.ID)
	if stateRevision(got.State) != 2 {
		t.Fatalf("revision %v", got.State["revision"])
	}
	// Stale revision conflicts.
	if _, err := ps.Update(p.ID, nil, map[string]any{"version": 3, "revision": 1}); err == nil {
		t.Fatal("expected revision conflict")
	} else {
		var rev *RevisionConflictError
		if !errorsAsRevision(err, &rev) {
			t.Fatalf("unexpected err: %v", err)
		}
	}
}

func TestProjectSaveIgnoresSchemaVersionAsLock(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ps := NewProjectStore(db)
	p, err := ps.Create("T", map[string]any{"title": "a"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := ps.Update(p.ID, nil, map[string]any{
			"version": port.V4SchemaVersion,
			"title":   fmt.Sprintf("ep-%d", i),
		}); err != nil {
			t.Fatalf("save %d without revision must succeed: %v", i, err)
		}
	}
}

func errorsAsRevision(err error, target **RevisionConflictError) bool {
	if err == nil {
		return false
	}
	if rev, ok := err.(*RevisionConflictError); ok {
		*target = rev
		return true
	}
	return false
}

func TestAssetReferenced(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ss := NewSeriesStore(db)
	// v4 series may keep lightweight pointer metadata in state.
	_, err = ss.Create("S", map[string]any{
		"reference_asset_ids": []any{"fas_abc123"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ref, where, err := ss.AssetReferenced("fas_abc123")
	if err != nil || !ref || where == "" {
		t.Fatalf("ref=%v where=%q err=%v", ref, where, err)
	}
	ref, _, err = ss.AssetReferenced("fas_missing")
	if err != nil || ref {
		t.Fatalf("unexpected ref=%v err=%v", ref, err)
	}
	// v4 lineage protects referenced assets too.
	v4 := NewV4Store(db)
	if err := v4.AppendLineage([]port.V4LineageEdge{{
		SeriesID: "ser_x", FromKind: "media.take", FromID: "take_1", FromVer: "v001", FromHash: "sha256:a",
		ToKind: "asset", ToID: "fas_lineage", ToVer: "v001", ToHash: "sha256:b", Relation: "source",
	}}); err != nil {
		t.Fatal(err)
	}
	ref, where, err = ss.AssetReferenced("fas_lineage")
	if err != nil || !ref || where == "" {
		t.Fatalf("lineage ref=%v where=%q err=%v", ref, where, err)
	}
}

func TestModelCallRoundTripAndFilter(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	projects := NewProjectStore(db)
	project, err := projects.Create("Test episode", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	calls := NewModelCallStore(db)
	row, err := calls.Append(port.ModelCall{Kind: "llm", Model: "test/model", ProjectID: project.ID,
		Status: "completed", InputTokens: 12, OutputTokens: 8, DurationMS: 23,
		Request: map[string]any{"model": "test/model"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := calls.Append(port.ModelCall{Kind: "image", Model: "image/model", Status: "queued", TaskID: "task-1"}); err != nil {
		t.Fatal(err)
	}
	got, err := calls.Get(row.ID)
	if err != nil || got.ProjectTitle != "Test episode" || got.InputTokens != 12 {
		t.Fatalf("got %#v, err %v", got, err)
	}
	filtered, err := calls.List(port.ModelCallFilter{Kind: "image"})
	if err != nil || len(filtered) != 1 || filtered[0].Kind != "image" {
		t.Fatalf("filtered %#v, err %v", filtered, err)
	}
}

func TestActivityListGenerationAcrossProjects(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	activities := NewActivityStore(db)
	for _, row := range []struct {
		project string
		task    string
	}{
		{project: "lvp_one", task: "task_one"},
		{project: "lvp_two", task: "task_two"},
		{project: "lvs_shared", task: "task_three"},
	} {
		if _, err := activities.Append(port.ActivityEvent{
			ProjectID: row.project, Category: "generation", EventType: "task_submitted",
			Status: "queued", TaskID: row.task,
			Detail: map[string]any{"kind": "image.generation", "params": map[string]any{"model": "test"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := activities.ListGeneration(port.ActivityFilter{Limit: 10})
	if err != nil || len(rows) != 3 {
		t.Fatalf("expected cross-project generation rows, got %d: %v", len(rows), err)
	}
}
