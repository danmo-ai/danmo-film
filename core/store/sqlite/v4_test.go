package sqlite

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func newV4TestStore(t *testing.T) *V4Store {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewV4Store(db)
}

func TestV4AggregateLifecycle(t *testing.T) {
	s := newV4TestStore(t)
	agg, err := s.CreateAggregate(port.V4Aggregate{
		Kind: port.AggScriptCandidate, ID: "cand_1", SeriesID: "ser_a", EpisodeID: "ep_1",
		State: map[string]any{"candidate_ref": map[string]any{"artifact_id": "cand_1", "version": "v001"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if agg.Status != "draft" || agg.Revision != 1 {
		t.Fatalf("initial aggregate: %+v", agg)
	}
	// Unknown kind rejected.
	if _, err := s.CreateAggregate(port.V4Aggregate{Kind: "not_a_kind", ID: "x"}); err == nil {
		t.Fatal("unknown kind must fail")
	}
	// Invalid status rejected.
	if _, err := s.UpdateAggregate(agg.Kind, agg.ID, 1, "bogus", nil, "", ""); err == nil {
		t.Fatal("invalid status must fail")
	}
	// Content bodies rejected in state_json.
	if _, err := s.UpdateAggregate(agg.Kind, agg.ID, 1, "reviewed", map[string]any{"shots": []any{}}, "", ""); err == nil {
		t.Fatal("embedded content must fail")
	}
	if _, err := s.CreateAggregate(port.V4Aggregate{Kind: port.AggLockedScript, ID: "lock_bad", State: map[string]any{"script_text": "..."}}); err == nil {
		t.Fatal("embedded script text must fail")
	}
	// Valid transition bumps revision and sets active version.
	updated, err := s.UpdateAggregate(agg.Kind, agg.ID, 1, "reviewed", nil, "v001", "sha256:abc")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 || updated.Status != "reviewed" || updated.ActiveVersion != "v001" {
		t.Fatalf("updated: %+v", updated)
	}
	// Stale revision conflicts.
	if _, err := s.UpdateAggregate(agg.Kind, agg.ID, 1, "candidate", nil, "", ""); err == nil {
		t.Fatal("expected revision conflict")
	} else {
		var rev *RevisionConflictError
		if !errors.As(err, &rev) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	// Full candidate lifecycle from the plan is accepted.
	rev := updated.Revision
	for _, status := range []string{"candidate", "selected", "locked", "in_production", "completed"} {
		row, err := s.UpdateAggregate(agg.Kind, agg.ID, rev, status, nil, "", "")
		if err != nil {
			t.Fatalf("status %s: %v", status, err)
		}
		rev = row.Revision
	}
	list, err := s.ListAggregates(port.AggScriptCandidate, "ser_a", "ep_1", 10)
	if err != nil || len(list) != 1 || list[0].Status != "completed" {
		t.Fatalf("list: %v %#v", err, list)
	}
}

func TestV4ApprovalsOnlyFiveKinds(t *testing.T) {
	s := newV4TestStore(t)
	if _, err := s.AppendApproval(port.V4Approval{Kind: "animatic_lock", AggregateKind: port.AggShotGroup, AggregateID: "g1", Version: "v001", Hash: "sha256:a", Decision: "approved"}); err == nil {
		t.Fatal("non-v4 approval kind must fail")
	}
	for _, kind := range []string{port.ApprovalScriptLock, port.ApprovalStoryLock, port.ApprovalDirectionLock, port.ApprovalMediaAcceptance, port.ApprovalFinalApproval, port.ApprovalOutlineAcceptance} {
		if _, err := s.AppendApproval(port.V4Approval{Kind: kind, AggregateKind: port.AggLockedScript, AggregateID: "lock_1", Version: "v001", Hash: "sha256:a", Decision: "approved", ApprovedBy: "user"}); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	// Approval must bind version+hash.
	if _, err := s.AppendApproval(port.V4Approval{Kind: port.ApprovalStoryLock, AggregateKind: port.AggStoryArtifact, AggregateID: "story_1", Decision: "approved"}); err == nil {
		t.Fatal("approval without version/hash must fail")
	}
	rows, err := s.ListApprovals(port.AggLockedScript, "lock_1")
	if err != nil || len(rows) != 6 {
		t.Fatalf("approvals: %v %d", err, len(rows))
	}
}

func TestV4LineageAndDeleteProtection(t *testing.T) {
	s := newV4TestStore(t)
	if _, err := s.CreateAggregate(port.V4Aggregate{Kind: port.AggShotGroup, ID: "grp_1", SeriesID: "ser_a"}); err != nil {
		t.Fatal(err)
	}
	edges := []port.V4LineageEdge{
		{SeriesID: "ser_a", FromKind: "production.shot", FromID: "shot_1", FromVer: "v001", FromHash: "sha256:1", ToKind: port.AggShotGroup, ToID: "grp_1", ToVer: "v001", ToHash: "sha256:2", Relation: "member"},
		{SeriesID: "ser_a", FromKind: port.AggShotGroup, FromID: "grp_1", FromVer: "v001", FromHash: "sha256:2", ToKind: "media.take", ToID: "take_1", ToVer: "v001", ToHash: "sha256:3", Relation: "produced"},
	}
	if err := s.AppendLineage(edges); err != nil {
		t.Fatal(err)
	}
	// Idempotent re-append does not duplicate.
	if err := s.AppendLineage(edges); err != nil {
		t.Fatal(err)
	}
	from, err := s.ListLineageFrom("ser_a", port.AggShotGroup, "grp_1", "v001")
	if err != nil || len(from) != 2 {
		t.Fatalf("from: %v %d", err, len(from))
	}
	to, err := s.ListLineageTo("ser_a", port.AggShotGroup, "grp_1", "v001")
	if err != nil || len(to) != 2 {
		t.Fatalf("to: %v %d", err, len(to))
	}
	// Referenced aggregate cannot be deleted.
	if _, err := s.DeleteAggregate(port.AggShotGroup, "grp_1"); err == nil {
		t.Fatal("referenced aggregate delete must fail")
	}
	// Incomplete edge rejected.
	if err := s.AppendLineage([]port.V4LineageEdge{{SeriesID: "ser_a", FromKind: "x", FromID: "y"}}); err == nil {
		t.Fatal("incomplete lineage edge must fail")
	}
}

func TestV4ArtifactIndexCurrentAndRecovery(t *testing.T) {
	s := newV4TestStore(t)
	entry := port.V4ArtifactIndex{
		SeriesID: "ser_a", Kind: "production.character", ArtifactID: "chr_1", Version: "v001",
		Hash: "sha256:aaa", RelativePath: "series/ser_a/entities/characters/chr_1/versions/v001.json",
	}
	if err := s.IndexArtifact(entry); err != nil {
		t.Fatal(err)
	}
	// Same version, different hash: immutable conflict.
	bad := entry
	bad.Hash = "sha256:bbb"
	if err := s.IndexArtifact(bad); err == nil {
		t.Fatal("immutable index conflict expected")
	}
	// Orphan (uncommitted) version cannot become current.
	if err := s.SetArtifactCurrent("ser_a", entry.Kind, entry.ArtifactID, "v999", "sha256:ccc", ""); err == nil {
		t.Fatal("orphan current must fail")
	}
	if err := s.SetArtifactCurrent("ser_a", entry.Kind, entry.ArtifactID, "v001", entry.Hash, ""); err != nil {
		t.Fatal(err)
	}
	cur, err := s.ArtifactCurrent("ser_a", entry.Kind, entry.ArtifactID)
	if err != nil || cur == nil || cur.Version != "v001" {
		t.Fatalf("current: %v %+v", err, cur)
	}
	// Wrong expected previous hash conflicts.
	entry2 := entry
	entry2.Version, entry2.Hash = "v002", "sha256:ddd"
	if err := s.IndexArtifact(entry2); err != nil {
		t.Fatal(err)
	}
	if err := s.SetArtifactCurrent("ser_a", entry.Kind, entry.ArtifactID, "v002", entry2.Hash, ""); err == nil {
		t.Fatal("stale current publish must conflict")
	}
	if err := s.SetArtifactCurrent("ser_a", entry.Kind, entry.ArtifactID, "v002", entry2.Hash, entry.Hash); err != nil {
		t.Fatal(err)
	}
	// Recovery verifies committed manifests.
	n, err := s.RecoverCurrent()
	if err != nil || n != 1 {
		t.Fatalf("recover: %d %v", n, err)
	}
	// Simulate a lost manifest row: recovery must fail loud.
	if _, err := s.db.SQL.Exec(`DELETE FROM film_v4_artifact_index WHERE version = 'v002'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecoverCurrent(); err == nil {
		t.Fatal("recovery must fail when current loses its manifest")
	}
	// Referenced versions are protected.
	ref, err := s.ArtifactReferenced("ser_a", entry.Kind, entry.ArtifactID, "v001")
	if err != nil || ref {
		t.Fatalf("v001 no longer current: %v %v", ref, err)
	}
}

func TestV4StatusMachines(t *testing.T) {
	// Every registered kind has a non-empty machine and its first status works.
	for _, kind := range port.V4AggregateKinds {
		statuses := port.V4Statuses(kind)
		if len(statuses) == 0 {
			t.Fatalf("kind %s has no statuses", kind)
		}
		if !port.ValidV4Status(kind, statuses[0]) {
			t.Fatalf("kind %s first status invalid", kind)
		}
	}
	if port.ValidV4Status(port.AggMediaTake, "locked") {
		t.Fatal("media take must not accept script statuses")
	}
	if !port.ValidV4Status(port.AggScriptCandidate, "needs_revision") || !port.ValidV4Status(port.AggScriptCandidate, "stale") {
		t.Fatal("candidate lifecycle incomplete")
	}
}
