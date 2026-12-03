package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// V4Store implements port.V4Store: indexes, workflow state, approvals, lineage
// and current pointers. Content bodies are never stored here.
type V4Store struct{ db *DB }

func NewV4Store(db *DB) *V4Store { return &V4Store{db: db} }

var _ port.V4Store = (*V4Store)(nil)

// forbiddenAggregateStateKeys are content-body fields that must live in
// artifacts/v4 files, never in SQLite state_json.
var forbiddenAggregateStateKeys = []string{
	"shots", "shot_groups", "characters", "looks", "scenes", "scene_artifacts",
	"takes", "clips", "tracks", "cues", "subtitles", "script_text", "script_md",
	"chapter_text", "story_map", "entity_registry", "script_pipeline",
	"generation_packages", "timeline", "edl", "bible", "candidates",
}

func validateAggregateState(state map[string]any) error {
	for _, key := range forbiddenAggregateStateKeys {
		if _, exists := state[key]; exists {
			return fmt.Errorf("v4 aggregate state must not embed content field %q; store it as an artifacts/v4 file", key)
		}
	}
	return nil
}

func (s *V4Store) CreateAggregate(agg port.V4Aggregate) (*port.V4Aggregate, error) {
	if !port.KnownV4Kind(agg.Kind) {
		return nil, fmt.Errorf("unknown v4 aggregate kind %q", agg.Kind)
	}
	if strings.TrimSpace(agg.ID) == "" {
		agg.ID = newID("v4_", 10)
	}
	if agg.Status == "" {
		agg.Status = port.V4Statuses(agg.Kind)[0]
	}
	if !port.ValidV4Status(agg.Kind, agg.Status) {
		return nil, fmt.Errorf("invalid status %q for %s", agg.Status, agg.Kind)
	}
	if agg.State == nil {
		agg.State = map[string]any{}
	}
	if err := validateAggregateState(agg.State); err != nil {
		return nil, err
	}
	agg.Revision = 1
	now := nowLocal()
	agg.CreatedAt, agg.UpdatedAt = now, now
	raw, _ := json.Marshal(agg.State)
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	_, err := s.db.SQL.Exec(`
INSERT INTO film_v4_aggregates (kind, id, series_id, episode_id, status, revision, active_version, active_hash, state_json, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		agg.Kind, agg.ID, agg.SeriesID, agg.EpisodeID, agg.Status, agg.Revision, agg.ActiveVersion, agg.ActiveHash, string(raw), now, now)
	if err != nil {
		return nil, err
	}
	return &agg, nil
}

func scanAggregate(row interface{ Scan(...any) error }) (*port.V4Aggregate, error) {
	var a port.V4Aggregate
	var stateJSON string
	err := row.Scan(&a.Kind, &a.ID, &a.SeriesID, &a.EpisodeID, &a.Status, &a.Revision, &a.ActiveVersion, &a.ActiveHash, &stateJSON, &a.CreatedAt, &a.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.State = map[string]any{}
	_ = json.Unmarshal([]byte(stateJSON), &a.State)
	return &a, nil
}

const v4AggregateCols = `kind, id, series_id, episode_id, status, revision, active_version, active_hash, state_json, created_at, updated_at`

func (s *V4Store) GetAggregate(kind, id string) (*port.V4Aggregate, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	return scanAggregate(s.db.SQL.QueryRow(`SELECT `+v4AggregateCols+` FROM film_v4_aggregates WHERE kind = ? AND id = ?`, kind, id))
}

func (s *V4Store) ListAggregates(kind, seriesID, episodeID string, limit int) ([]port.V4Aggregate, error) {
	if !port.KnownV4Kind(kind) {
		return nil, fmt.Errorf("unknown v4 aggregate kind %q", kind)
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 500 {
		limit = 500
	}
	query := `SELECT ` + v4AggregateCols + ` FROM film_v4_aggregates WHERE kind = ?`
	args := []any{kind}
	if seriesID != "" {
		query += ` AND series_id = ?`
		args = append(args, seriesID)
	}
	if episodeID != "" {
		query += ` AND episode_id = ?`
		args = append(args, episodeID)
	}
	query += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, limit)
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	rows, err := s.db.SQL.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []port.V4Aggregate{}
	for rows.Next() {
		a, err := scanAggregate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *V4Store) UpdateAggregate(kind, id string, expectedRevision int, status string, state map[string]any, activeVersion, activeHash string) (*port.V4Aggregate, error) {
	// Read inside the same lock as the write: db.mu is not reentrant.
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	existing, err := scanAggregate(s.db.SQL.QueryRow(`SELECT ` + v4AggregateCols + ` FROM film_v4_aggregates WHERE kind = ? AND id = ?`, kind, id))
	if err != nil || existing == nil {
		if err == nil {
			err = fmt.Errorf("v4 aggregate %s/%s not found", kind, id)
		}
		return nil, err
	}
	if expectedRevision != existing.Revision {
		return nil, &RevisionConflictError{
			ResourceKind: kind, ResourceID: id,
			ServerRevision: existing.Revision, ClientRevision: expectedRevision,
		}
	}
	if status == "" {
		status = existing.Status
	}
	if !port.ValidV4Status(kind, status) {
		return nil, fmt.Errorf("invalid status %q for %s", status, kind)
	}
	newState := existing.State
	if state != nil {
		if err := validateAggregateState(state); err != nil {
			return nil, err
		}
		newState = state
	}
	if activeVersion == "" {
		activeVersion, activeHash = existing.ActiveVersion, existing.ActiveHash
	}
	now := nowLocal()
	raw, _ := json.Marshal(newState)
	res, err := s.db.SQL.Exec(`
UPDATE film_v4_aggregates SET status = ?, revision = revision + 1, active_version = ?, active_hash = ?, state_json = ?, updated_at = ?
WHERE kind = ? AND id = ? AND revision = ?`,
		status, activeVersion, activeHash, string(raw), now, kind, id, expectedRevision)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, &RevisionConflictError{ResourceKind: kind, ResourceID: id, ServerRevision: existing.Revision + 1, ClientRevision: expectedRevision}
	}
	return scanAggregate(s.db.SQL.QueryRow(`SELECT `+v4AggregateCols+` FROM film_v4_aggregates WHERE kind = ? AND id = ?`, kind, id))
}

func (s *V4Store) DeleteAggregate(kind, id string) (bool, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	// Locked scripts, accepted takes and rendered manifests are referenced by
	// lineage; deletion requires explicit unlinking, never cascade.
	var refs int
	if err := s.db.SQL.QueryRow(`
SELECT (SELECT COUNT(*) FROM film_v4_lineage WHERE from_kind = ? AND from_id = ?)
     + (SELECT COUNT(*) FROM film_v4_lineage WHERE to_kind = ? AND to_id = ?)`,
		kind, id, kind, id).Scan(&refs); err != nil {
		return false, err
	}
	if refs > 0 {
		return false, fmt.Errorf("v4 aggregate %s/%s is referenced by %d lineage edge(s); it cannot be deleted", kind, id, refs)
	}
	res, err := s.db.SQL.Exec(`DELETE FROM film_v4_aggregates WHERE kind = ? AND id = ?`, kind, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *V4Store) AppendApproval(a port.V4Approval) (*port.V4Approval, error) {
	if !port.ValidV4ApprovalKind(a.Kind) {
		return nil, fmt.Errorf("unknown v4 approval kind %q (only script_lock/story_lock/direction_lock/media_acceptance/final_approval)", a.Kind)
	}
	if a.Decision != "approved" && a.Decision != "rejected" {
		return nil, fmt.Errorf("approval decision must be approved or rejected")
	}
	if a.AggregateKind == "" || a.AggregateID == "" || a.Version == "" || a.Hash == "" {
		return nil, fmt.Errorf("approval must bind aggregate kind/id/version/hash")
	}
	if a.ID == "" {
		a.ID = newID("vap_", 10)
	}
	a.CreatedAt = nowLocal()
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	_, err := s.db.SQL.Exec(`
INSERT INTO film_v4_approvals (id, kind, series_id, episode_id, aggregate_kind, aggregate_id, version, hash, decision, approved_by, note, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Kind, a.SeriesID, a.EpisodeID, a.AggregateKind, a.AggregateID, a.Version, a.Hash, a.Decision, a.ApprovedBy, a.Note, a.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *V4Store) ListApprovals(aggregateKind, aggregateID string) ([]port.V4Approval, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	rows, err := s.db.SQL.Query(`
SELECT id, kind, series_id, episode_id, aggregate_kind, aggregate_id, version, hash, decision, approved_by, note, created_at
FROM film_v4_approvals WHERE aggregate_kind = ? AND aggregate_id = ? ORDER BY created_at DESC`, aggregateKind, aggregateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []port.V4Approval{}
	for rows.Next() {
		var a port.V4Approval
		if err := rows.Scan(&a.ID, &a.Kind, &a.SeriesID, &a.EpisodeID, &a.AggregateKind, &a.AggregateID, &a.Version, &a.Hash, &a.Decision, &a.ApprovedBy, &a.Note, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *V4Store) AppendLineage(edges []port.V4LineageEdge) error {
	if len(edges) == 0 {
		return nil
	}
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	tx, err := s.db.SQL.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range edges {
		if e.SeriesID == "" || e.FromKind == "" || e.FromID == "" || e.FromVer == "" || e.FromHash == "" ||
			e.ToKind == "" || e.ToID == "" || e.ToVer == "" || e.ToHash == "" {
			return fmt.Errorf("lineage edge requires series and versioned from/to identity")
		}
		if e.ID == "" {
			e.ID = newID("vln_", 10)
		}
		if e.CreatedAt == "" {
			e.CreatedAt = nowLocal()
		}
		if _, err := tx.Exec(`
INSERT OR IGNORE INTO film_v4_lineage (id, series_id, from_kind, from_id, from_version, from_hash, to_kind, to_id, to_version, to_hash, relation, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.ID, e.SeriesID, e.FromKind, e.FromID, e.FromVer, e.FromHash, e.ToKind, e.ToID, e.ToVer, e.ToHash, e.Relation, e.CreatedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *V4Store) listLineage(query string, args ...any) ([]port.V4LineageEdge, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	rows, err := s.db.SQL.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []port.V4LineageEdge{}
	for rows.Next() {
		var e port.V4LineageEdge
		if err := rows.Scan(&e.ID, &e.SeriesID, &e.FromKind, &e.FromID, &e.FromVer, &e.FromHash, &e.ToKind, &e.ToID, &e.ToVer, &e.ToHash, &e.Relation, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

const v4LineageCols = `id, series_id, from_kind, from_id, from_version, from_hash, to_kind, to_id, to_version, to_hash, relation, created_at`

func (s *V4Store) ListLineageFrom(seriesID, fromKind, fromID, fromVersion string) ([]port.V4LineageEdge, error) {
	return s.listLineage(`SELECT `+v4LineageCols+` FROM film_v4_lineage WHERE series_id = ? AND from_kind = ? AND from_id = ? AND from_version = ? ORDER BY created_at`,
		seriesID, fromKind, fromID, fromVersion)
}

func (s *V4Store) ListLineageTo(seriesID, toKind, toID, toVersion string) ([]port.V4LineageEdge, error) {
	return s.listLineage(`SELECT `+v4LineageCols+` FROM film_v4_lineage WHERE series_id = ? AND to_kind = ? AND to_id = ? AND to_version = ? ORDER BY created_at`,
		seriesID, toKind, toID, toVersion)
}

func (s *V4Store) IndexArtifact(entry port.V4ArtifactIndex) error {
	if entry.SeriesID == "" || entry.Kind == "" || entry.ArtifactID == "" || entry.Version == "" || entry.Hash == "" || entry.RelativePath == "" {
		return fmt.Errorf("artifact index entry requires series/kind/id/version/hash/path")
	}
	if entry.CreatedAt == "" {
		entry.CreatedAt = nowLocal()
	}
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	_, err := s.db.SQL.Exec(`
INSERT INTO film_v4_artifact_index (series_id, kind, artifact_id, version, hash, relative_path, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (series_id, kind, artifact_id, version) DO NOTHING`,
		entry.SeriesID, entry.Kind, entry.ArtifactID, entry.Version, entry.Hash, entry.RelativePath, entry.CreatedAt)
	if err != nil {
		return err
	}
	// Same version must never map to different content.
	var hash string
	if err := s.db.SQL.QueryRow(`SELECT hash FROM film_v4_artifact_index WHERE series_id = ? AND kind = ? AND artifact_id = ? AND version = ?`,
		entry.SeriesID, entry.Kind, entry.ArtifactID, entry.Version).Scan(&hash); err != nil {
		return err
	}
	if hash != entry.Hash {
		return fmt.Errorf("immutable artifact index conflict for %s/%s %s", entry.Kind, entry.ArtifactID, entry.Version)
	}
	return nil
}

func (s *V4Store) SetArtifactCurrent(seriesID, kind, artifactID, version, hash string, expectedPreviousHash string) error {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	// The target must be a committed manifest row.
	var indexedHash string
	err := s.db.SQL.QueryRow(`SELECT hash FROM film_v4_artifact_index WHERE series_id = ? AND kind = ? AND artifact_id = ? AND version = ?`,
		seriesID, kind, artifactID, version).Scan(&indexedHash)
	if err == sql.ErrNoRows {
		return fmt.Errorf("artifact %s/%s %s is not a committed manifest; orphans cannot become current", kind, artifactID, version)
	}
	if err != nil {
		return err
	}
	if indexedHash != hash {
		return fmt.Errorf("artifact current hash mismatch")
	}
	previous := ""
	var prevHash string
	err = s.db.SQL.QueryRow(`SELECT hash FROM film_v4_artifact_current WHERE series_id = ? AND kind = ? AND artifact_id = ?`,
		seriesID, kind, artifactID).Scan(&prevHash)
	if err == nil {
		previous = prevHash
	} else if err != sql.ErrNoRows {
		return err
	}
	if previous != expectedPreviousHash {
		return &RevisionConflictError{ResourceKind: "artifact_current", ResourceID: kind + "/" + artifactID}
	}
	_, err = s.db.SQL.Exec(`
INSERT INTO film_v4_artifact_current (series_id, kind, artifact_id, version, hash, published_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (series_id, kind, artifact_id) DO UPDATE SET version = excluded.version, hash = excluded.hash, published_at = excluded.published_at`,
		seriesID, kind, artifactID, version, hash, nowLocal())
	return err
}

func (s *V4Store) ArtifactCurrent(seriesID, kind, artifactID string) (*port.V4ArtifactIndex, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	var version, hash string
	err := s.db.SQL.QueryRow(`SELECT version, hash FROM film_v4_artifact_current WHERE series_id = ? AND kind = ? AND artifact_id = ?`,
		seriesID, kind, artifactID).Scan(&version, &hash)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entry port.V4ArtifactIndex
	err = s.db.SQL.QueryRow(`SELECT series_id, kind, artifact_id, version, hash, relative_path, created_at FROM film_v4_artifact_index WHERE series_id = ? AND kind = ? AND artifact_id = ? AND version = ?`,
		seriesID, kind, artifactID, version).Scan(&entry.SeriesID, &entry.Kind, &entry.ArtifactID, &entry.Version, &entry.Hash, &entry.RelativePath, &entry.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("current artifact missing committed manifest: %w", err)
	}
	return &entry, nil
}

func (s *V4Store) ListArtifactVersions(seriesID, kind, artifactID string) ([]port.V4ArtifactIndex, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	rows, err := s.db.SQL.Query(`SELECT series_id, kind, artifact_id, version, hash, relative_path, created_at FROM film_v4_artifact_index WHERE series_id = ? AND kind = ? AND artifact_id = ? ORDER BY version`,
		seriesID, kind, artifactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []port.V4ArtifactIndex{}
	for rows.Next() {
		var e port.V4ArtifactIndex
		if err := rows.Scan(&e.SeriesID, &e.Kind, &e.ArtifactID, &e.Version, &e.Hash, &e.RelativePath, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *V4Store) ArtifactReferenced(seriesID, kind, artifactID, version string) (bool, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	var n int
	err := s.db.SQL.QueryRow(`
SELECT (SELECT COUNT(*) FROM film_v4_lineage WHERE series_id = ? AND ((from_kind = ? AND from_id = ? AND from_version = ?) OR (to_kind = ? AND to_id = ? AND to_version = ?)))
     + (SELECT COUNT(*) FROM film_v4_artifact_current WHERE series_id = ? AND kind = ? AND artifact_id = ? AND version = ?)`,
		seriesID, kind, artifactID, version, kind, artifactID, version,
		seriesID, kind, artifactID, version).Scan(&n)
	return n > 0, err
}

// RecoverCurrent verifies every current pointer still has its committed
// manifest row with a matching hash. It returns the number of verified rows;
// any inconsistency fails loud so downstream tasks are blocked.
func (s *V4Store) RecoverCurrent() (int, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	rows, err := s.db.SQL.Query(`
SELECT c.series_id, c.kind, c.artifact_id, c.version, c.hash, i.hash
FROM film_v4_artifact_current c
LEFT JOIN film_v4_artifact_index i
  ON i.series_id = c.series_id AND i.kind = c.kind AND i.artifact_id = c.artifact_id AND i.version = c.version`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	verified := 0
	for rows.Next() {
		var seriesID, kind, artifactID, version, hash string
		var indexed sql.NullString
		if err := rows.Scan(&seriesID, &kind, &artifactID, &version, &hash, &indexed); err != nil {
			return verified, err
		}
		if !indexed.Valid || indexed.String != hash {
			return verified, fmt.Errorf("current artifact %s/%s/%s %s lost its committed manifest; publication is blocked", seriesID, kind, artifactID, version)
		}
		verified++
	}
	return verified, rows.Err()
}
