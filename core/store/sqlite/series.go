package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

type SeriesStore struct{ db *DB }

func NewSeriesStore(db *DB) *SeriesStore { return &SeriesStore{db: db} }

func parseSeriesState(raw string) map[string]any {
	var data map[string]any
	if json.Unmarshal([]byte(raw), &data) != nil || data == nil {
		return map[string]any{"version": port.V4SchemaVersion, "seasons": defaultSeasons()}
	}
	return data
}

func defaultSeasons() []any {
	return []any{
		map[string]any{"id": "seas_1", "season_number": 1, "title": "第 1 季"},
	}
}

func normalizeSeasons(raw any) []any {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return defaultSeasons()
	}
	out := make([]any, 0, len(list))
	seen := map[int]bool{}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		num := intFromAny(m["season_number"])
		if num < 1 || seen[num] {
			continue
		}
		seen[num] = true
		id := strings.TrimSpace(str(m["id"]))
		if id == "" {
			id = fmt.Sprintf("seas_%d", num)
		}
		title := strings.TrimSpace(str(m["title"]))
		if title == "" {
			title = fmt.Sprintf("第 %d 季", num)
		}
		out = append(out, map[string]any{
			"id": id, "season_number": num, "title": title,
		})
	}
	if len(out) == 0 {
		return defaultSeasons()
	}
	return out
}

func intFromAny(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	case string:
		var i int
		_, _ = fmt.Sscanf(strings.TrimSpace(n), "%d", &i)
		return i
	default:
		return 0
	}
}

func (s *SeriesStore) List(limit int) ([]port.SeriesSummary, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 200 {
		limit = 200
	}
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	rows, err := s.db.SQL.Query(`
SELECT s.id, s.title, s.state_json, s.created_at, s.updated_at,
       (SELECT COUNT(*) FROM film_series_episodes e WHERE e.series_id = s.id) AS episode_count
FROM film_series s
ORDER BY s.updated_at DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []port.SeriesSummary
	for rows.Next() {
		var id, title, stateJSON, created, updated string
		var count int
		if err := rows.Scan(&id, &title, &stateJSON, &created, &updated, &count); err != nil {
			return nil, err
		}
		st := parseSeriesState(stateJSON)
		out = append(out, port.SeriesSummary{
			ID: id, Title: title, SchemaVersion: intFromAny(st["version"]), Incompatible: !port.IsV4State(st),
			EpisodeCount: count, CreatedAt: created, UpdatedAt: updated,
		})
	}
	return out, rows.Err()
}

func (s *SeriesStore) Get(id string) (*port.SeriesDetail, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	row := s.db.SQL.QueryRow(`SELECT id, title, state_json, created_at, updated_at FROM film_series WHERE id = ?`, id)
	var sid, title, stateJSON, created, updated string
	err := row.Scan(&sid, &title, &stateJSON, &created, &updated)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st := parseSeriesState(stateJSON)
	return &port.SeriesDetail{
		ID: sid, Title: title, SchemaVersion: intFromAny(st["version"]), Incompatible: !port.IsV4State(st),
		State: st, CreatedAt: created, UpdatedAt: updated,
	}, nil
}

func (s *SeriesStore) Create(title string, state map[string]any) (*port.SeriesDetail, error) {
	if title == "" {
		title = "Untitled series"
	}
	if state == nil {
		state = map[string]any{}
	}
	if v, ok := state["version"]; ok && !port.IsV4State(state) {
		return nil, port.NewIncompatibleError("series", str(v))
	}
	state["version"] = port.V4SchemaVersion
	state["seasons"] = normalizeSeasons(state["seasons"])
	sid := newID("lvs_", 10)
	now := nowLocal()
	raw, _ := json.Marshal(state)
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	_, err := s.db.SQL.Exec(`INSERT INTO film_series (id, title, state_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		sid, title, string(raw), now, now)
	if err != nil {
		return nil, err
	}
	return &port.SeriesDetail{ID: sid, Title: title, SchemaVersion: port.V4SchemaVersion, State: state, CreatedAt: now, UpdatedAt: now}, nil
}

func (s *SeriesStore) Update(id string, title *string, state map[string]any) (*port.SeriesDetail, error) {
	existing, err := s.Get(id)
	if err != nil || existing == nil {
		return existing, err
	}
	if existing.Incompatible {
		return nil, port.NewIncompatibleError("series", id)
	}
	now := nowLocal()
	newTitle := existing.Title
	if title != nil {
		newTitle = *title
	}
	newState := existing.State
	if state != nil {
		if !port.IsV4State(state) {
			return nil, port.NewIncompatibleError("series", id)
		}
		if clientRev, ok := clientSentRevision(state); ok {
			serverRev := stateRevision(existing.State)
			if clientRev != serverRev {
				return nil, &RevisionConflictError{
					ResourceKind: "series", ResourceID: id,
					ServerRevision: serverRev, ClientRevision: clientRev,
				}
			}
		}
		newState = state
		newState["version"] = port.V4SchemaVersion
		newState["seasons"] = normalizeSeasons(newState["seasons"])
		bumpRevision(newState)
	}
	raw, _ := json.Marshal(newState)
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	_, err = s.db.SQL.Exec(`UPDATE film_series SET title = ?, state_json = ?, updated_at = ? WHERE id = ?`,
		newTitle, string(raw), now, id)
	if err != nil {
		return nil, err
	}
	return &port.SeriesDetail{ID: id, Title: newTitle, SchemaVersion: port.V4SchemaVersion, State: newState, CreatedAt: existing.CreatedAt, UpdatedAt: now}, nil
}

func (s *SeriesStore) Delete(id string) (bool, error) {
	eps, err := s.ListEpisodes(id)
	if err != nil {
		return false, err
	}
	if len(eps) > 0 {
		return false, fmt.Errorf("series still has %d episode(s); remove episodes first", len(eps))
	}
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	res, err := s.db.SQL.Exec(`DELETE FROM film_series WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *SeriesStore) ListEpisodes(seriesID string) ([]port.SeriesEpisodeSummary, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	rows, err := s.db.SQL.Query(`
SELECT e.series_id, e.episode_project_id, e.season_number, e.episode_number, e.title, e.created_at, e.updated_at,
       COALESCE(p.state_json, '{}'), COALESCE(p.updated_at, e.updated_at), COALESCE(p.title, '')
FROM film_series_episodes e
LEFT JOIN long_video_projects p ON p.id = e.episode_project_id
WHERE e.series_id = ?
ORDER BY e.season_number ASC, e.episode_number ASC`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []port.SeriesEpisodeSummary
	for rows.Next() {
		var seriesIDOut, projectID, epTitle, created, updated, stateJSON, projectUpdated, projectTitle string
		var seasonNum, num int
		if err := rows.Scan(&seriesIDOut, &projectID, &seasonNum, &num, &epTitle, &created, &updated, &stateJSON, &projectUpdated, &projectTitle); err != nil {
			return nil, err
		}
		if seasonNum < 1 {
			seasonNum = 1
		}
		st := parseState(stateJSON)
		shots, seg, fin := v4Stats(st)
		title := strings.TrimSpace(projectTitle)
		if title == "" {
			title = strings.TrimSpace(str(st["title"]))
		}
		if title == "" {
			title = strings.TrimSpace(epTitle)
		}
		if title == "" {
			title = fmt.Sprintf("Episode %d", num)
		}
		out = append(out, port.SeriesEpisodeSummary{
			SeriesID: seriesIDOut, EpisodeProjectID: projectID, SeasonNumber: seasonNum, EpisodeNumber: num, Title: title,
			Incompatible: !port.IsV4State(st), ShotCount: shots, SegmentCount: seg, HasFinal: fin,
			CreatedAt: created, UpdatedAt: projectUpdated,
		})
	}
	return out, rows.Err()
}

func (s *SeriesStore) NextEpisodeNumber(seriesID string, seasonNumber int) (int, error) {
	if seasonNumber < 1 {
		seasonNumber = 1
	}
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	var max sql.NullInt64
	err := s.db.SQL.QueryRow(
		`SELECT MAX(episode_number) FROM film_series_episodes WHERE series_id = ? AND season_number = ?`,
		seriesID, seasonNumber,
	).Scan(&max)
	if err != nil {
		return 0, err
	}
	if !max.Valid {
		return 1, nil
	}
	return int(max.Int64) + 1, nil
}

// requireV4Series blocks episode writes into legacy series (hard cutover).
func (s *SeriesStore) requireV4Series(seriesID string) error {
	row, err := s.Get(seriesID)
	if err != nil {
		return err
	}
	if row == nil {
		return fmt.Errorf("series %s not found", seriesID)
	}
	if row.Incompatible {
		return port.NewIncompatibleError("series", seriesID)
	}
	return nil
}

func (s *SeriesStore) AddEpisode(seriesID, projectID, title string, seasonNumber, episodeNumber int) (*port.SeriesEpisodeSummary, error) {
	if seriesID == "" || projectID == "" {
		return nil, fmt.Errorf("series_id and episode_project_id required")
	}
	if err := s.requireV4Series(seriesID); err != nil {
		return nil, err
	}
	if seasonNumber < 1 {
		seasonNumber = 1
	}
	if episodeNumber < 1 {
		n, err := s.NextEpisodeNumber(seriesID, seasonNumber)
		if err != nil {
			return nil, err
		}
		episodeNumber = n
	}
	now := nowLocal()
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	_, err := s.db.SQL.Exec(`
INSERT INTO film_series_episodes (series_id, episode_project_id, season_number, episode_number, title, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`, seriesID, projectID, seasonNumber, episodeNumber, title, now, now)
	if err != nil {
		return nil, err
	}
	_, _ = s.db.SQL.Exec(`UPDATE film_series SET updated_at = ? WHERE id = ?`, now, seriesID)
	return &port.SeriesEpisodeSummary{
		SeriesID: seriesID, EpisodeProjectID: projectID, SeasonNumber: seasonNumber, EpisodeNumber: episodeNumber, Title: title,
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

func (s *SeriesStore) UpdateEpisodeTitle(seriesID, projectID, title string) (*port.SeriesEpisodeSummary, error) {
	now := nowLocal()
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	res, err := s.db.SQL.Exec(`UPDATE film_series_episodes SET title = ?, updated_at = ? WHERE series_id = ? AND episode_project_id = ?`,
		title, now, seriesID, projectID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, nil
	}
	_, _ = s.db.SQL.Exec(`UPDATE film_series SET updated_at = ? WHERE id = ?`, now, seriesID)
	var seasonNum, num int
	var created string
	err = s.db.SQL.QueryRow(
		`SELECT season_number, episode_number, created_at FROM film_series_episodes WHERE series_id = ? AND episode_project_id = ?`,
		seriesID, projectID,
	).Scan(&seasonNum, &num, &created)
	if err != nil {
		return nil, err
	}
	if seasonNum < 1 {
		seasonNum = 1
	}
	return &port.SeriesEpisodeSummary{
		SeriesID: seriesID, EpisodeProjectID: projectID, SeasonNumber: seasonNum, EpisodeNumber: num, Title: title,
		CreatedAt: created, UpdatedAt: now,
	}, nil
}

func (s *SeriesStore) RemoveEpisode(seriesID, projectID string) (bool, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	res, err := s.db.SQL.Exec(`DELETE FROM film_series_episodes WHERE series_id = ? AND episode_project_id = ?`, seriesID, projectID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		_, _ = s.db.SQL.Exec(`UPDATE film_series SET updated_at = ? WHERE id = ?`, nowLocal(), seriesID)
	}
	return n > 0, nil
}

func (s *SeriesStore) FindSeriesByEpisode(projectID string) (*port.SeriesDetail, *port.SeriesEpisodeSummary, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	row := s.db.SQL.QueryRow(`
SELECT e.series_id, e.episode_project_id, e.season_number, e.episode_number, e.title, e.created_at, e.updated_at,
       s.title, s.state_json, s.created_at, s.updated_at
FROM film_series_episodes e
JOIN film_series s ON s.id = e.series_id
WHERE e.episode_project_id = ?`, projectID)
	var seriesID, epProjectID, epTitle, epCreated, epUpdated string
	var seriesTitle, stateJSON, seriesCreated, seriesUpdated string
	var seasonNum, num int
	err := row.Scan(&seriesID, &epProjectID, &seasonNum, &num, &epTitle, &epCreated, &epUpdated,
		&seriesTitle, &stateJSON, &seriesCreated, &seriesUpdated)
	if err == sql.ErrNoRows {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if seasonNum < 1 {
		seasonNum = 1
	}
	st := parseSeriesState(stateJSON)
	return &port.SeriesDetail{
			ID: seriesID, Title: seriesTitle, SchemaVersion: intFromAny(st["version"]), Incompatible: !port.IsV4State(st),
			State: st, CreatedAt: seriesCreated, UpdatedAt: seriesUpdated,
		}, &port.SeriesEpisodeSummary{
			SeriesID: seriesID, EpisodeProjectID: epProjectID, SeasonNumber: seasonNum, EpisodeNumber: num, Title: epTitle,
			CreatedAt: epCreated, UpdatedAt: epUpdated,
		}, nil
}

func jsonContainsAssetID(raw, assetID string) bool {
	if assetID == "" || raw == "" {
		return false
	}
	return strings.Contains(raw, assetID)
}

func (s *SeriesStore) AssetReferenced(assetID string) (bool, string, error) {
	if assetID == "" {
		return false, "", nil
	}
	s.db.mu.Lock()
	defer s.db.mu.Unlock()

	rows, err := s.db.SQL.Query(`SELECT id, title, state_json FROM film_series`)
	if err != nil {
		return false, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title, stateJSON string
		if err := rows.Scan(&id, &title, &stateJSON); err != nil {
			return false, "", err
		}
		if jsonContainsAssetID(stateJSON, assetID) {
			return true, fmt.Sprintf("series %s (%s)", title, id), nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, "", err
	}

	prows, err := s.db.SQL.Query(`SELECT id, title, state_json FROM long_video_projects`)
	if err != nil {
		return false, "", err
	}
	defer prows.Close()
	for prows.Next() {
		var id, title, stateJSON string
		if err := prows.Scan(&id, &title, &stateJSON); err != nil {
			return false, "", err
		}
		if jsonContainsAssetID(stateJSON, assetID) {
			return true, fmt.Sprintf("project %s (%s)", title, id), nil
		}
	}
	if err := prows.Err(); err != nil {
		return false, "", err
	}

	// v4 lineage: assets referenced by takes/bindings cannot be deleted.
	var n int
	if err := s.db.SQL.QueryRow(`SELECT COUNT(*) FROM film_v4_lineage WHERE from_id = ? OR to_id = ?`, assetID, assetID).Scan(&n); err != nil {
		return false, "", err
	}
	if n > 0 {
		return true, fmt.Sprintf("v4 lineage (%d edge(s))", n), nil
	}
	var idx int
	if err := s.db.SQL.QueryRow(`SELECT COUNT(*) FROM film_v4_artifact_index WHERE hash = ? OR artifact_id = ?`, assetID, assetID).Scan(&idx); err != nil {
		return false, "", err
	}
	if idx > 0 {
		return true, "v4 artifact index", nil
	}
	return false, "", nil
}
