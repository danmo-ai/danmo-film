package library

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/danmo-ai/danmo-film/core/port"
)

// EpisodeStore keeps each episode inside its series/season tree:
// library/series/<seriesID>/seasons/<NN>/episodes/<episodeID>/episode.json
type EpisodeStore struct {
	root string
	mu   sync.Mutex
}

func NewEpisodeStore(workspace string) *EpisodeStore {
	return &EpisodeStore{root: filepath.Join(workspace, "library")}
}

type episodeFile struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	SeriesID      string         `json:"series_id"`
	SeasonNumber  int            `json:"season_number"`
	EpisodeNumber int            `json:"episode_number"`
	State         map[string]any `json:"state"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
}

func seasonName(number int) string {
	if number < 1 {
		number = 1
	}
	return fmt.Sprintf("%02d", number)
}

func (s *EpisodeStore) seriesDir(seriesID string) string {
	return filepath.Join(s.root, "series", seriesID)
}

func (s *EpisodeStore) seasonDir(seriesID string, seasonNumber int) string {
	return filepath.Join(s.seriesDir(seriesID), "seasons", seasonName(seasonNumber))
}

func (s *EpisodeStore) episodeDir(seriesID string, seasonNumber int, episodeID string) string {
	return filepath.Join(s.seasonDir(seriesID, seasonNumber), "episodes", episodeID)
}

func (s *EpisodeStore) episodePath(seriesID string, seasonNumber int, episodeID string) string {
	return filepath.Join(s.episodeDir(seriesID, seasonNumber, episodeID), "episode.json")
}

func (s *EpisodeStore) globEpisodes() []string {
	paths, _ := filepath.Glob(filepath.Join(s.root, "series", "*", "seasons", "*", "episodes", "*", "episode.json"))
	return paths
}

func (s *EpisodeStore) find(id string) (*episodeFile, string, error) {
	for _, path := range s.globEpisodes() {
		if filepath.Base(filepath.Dir(path)) != id {
			continue
		}
		var row episodeFile
		if err := readJSON(path, &row); err != nil {
			return nil, "", err
		}
		return &row, path, nil
	}
	return nil, "", nil
}

func (s *EpisodeStore) List(limit int) ([]port.EpisodeSummary, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 200 {
		limit = 200
	}
	rows := []episodeFile{}
	for _, path := range s.globEpisodes() {
		var row episodeFile
		if err := readJSON(path, &row); err == nil && row.ID != "" {
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].UpdatedAt > rows[j].UpdatedAt })
	if len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]port.EpisodeSummary, 0, len(rows))
	for _, row := range rows {
		shots, segments, hasFinal := summaryStats(row.State)
		out = append(out, port.EpisodeSummary{
			ID: row.ID, Title: row.Title, SeriesID: row.SeriesID,
			SeasonNumber: row.SeasonNumber, EpisodeNumber: row.EpisodeNumber,
			ShotCount: shots, SegmentCount: segments, HasFinal: hasFinal,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return out, nil
}

func (s *EpisodeStore) Get(id string) (*port.EpisodeDetail, error) {
	row, _, err := s.find(id)
	if err != nil || row == nil {
		return nil, err
	}
	return episodeDetail(row), nil
}

func episodeDetail(row *episodeFile) *port.EpisodeDetail {
	if row.State == nil {
		row.State = map[string]any{}
	}
	row.State["series_id"] = row.SeriesID
	row.State["season_number"] = row.SeasonNumber
	row.State["episode_number"] = row.EpisodeNumber
	row.State["title"] = row.Title
	return &port.EpisodeDetail{
		ID: row.ID, Title: row.Title, SeriesID: row.SeriesID,
		SeasonNumber: row.SeasonNumber, EpisodeNumber: row.EpisodeNumber,
		State: row.State, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func (s *EpisodeStore) Create(title string, state map[string]any) (*port.EpisodeDetail, error) {
	if title == "" {
		title = "Long video"
	}
	if state == nil {
		state = map[string]any{}
	}
	seriesID := text(state["series_id"])
	if strings.TrimSpace(seriesID) == "" {
		return nil, fmt.Errorf("episode requires series_id; create it inside a series season")
	}
	if !exists(filepath.Join(s.seriesDir(seriesID), "series.json")) {
		return nil, fmt.Errorf("series %s not found", seriesID)
	}
	seasonNumber := intValue(state["season_number"], 1)
	if seasonNumber < 1 {
		seasonNumber = 1
	}
	episodeNumber := intValue(state["episode_number"], 0)
	if episodeNumber < 1 {
		episodeNumber = s.nextEpisodeNumber(seriesID, seasonNumber)
	}
	id := newID("lep_", 10)
	now := nowLocal()
	state["series_id"] = seriesID
	state["season_number"] = seasonNumber
	state["episode_number"] = episodeNumber
	state["title"] = title
	row := episodeFile{
		ID: id, Title: title, SeriesID: seriesID, SeasonNumber: seasonNumber,
		EpisodeNumber: episodeNumber, State: state, CreatedAt: now, UpdatedAt: now,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ensureSeason(s.root, seriesID, seasonNumber); err != nil {
		return nil, err
	}
	if err := writeJSON(s.episodePath(seriesID, seasonNumber, id), row); err != nil {
		return nil, err
	}
	_ = touchSeries(s.root, seriesID, now)
	return episodeDetail(&row), nil
}

func (s *EpisodeStore) Update(id string, title *string, state map[string]any) (*port.EpisodeDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, path, err := s.find(id)
	if err != nil || row == nil {
		return nil, err
	}
	oldSeries := row.SeriesID
	oldDir := filepath.Dir(path)
	if title != nil {
		row.Title = *title
	}
	if state != nil {
		row.State = state
		if v := text(state["series_id"]); v != "" {
			row.SeriesID = v
		}
		if v := intValue(state["season_number"], 0); v > 0 {
			row.SeasonNumber = v
		}
		if v := intValue(state["episode_number"], 0); v > 0 {
			row.EpisodeNumber = v
		}
		if v := text(state["title"]); v != "" && title == nil {
			row.Title = v
		}
	}
	row.UpdatedAt = nowLocal()
	newPath := s.episodePath(row.SeriesID, row.SeasonNumber, row.ID)
	if newPath != filepath.Join(oldDir, "episode.json") {
		if row.SeriesID != oldSeries {
			return nil, fmt.Errorf("episode series cannot change; move it through a series API")
		}
		if err := ensureSeason(s.root, row.SeriesID, row.SeasonNumber); err != nil {
			return nil, err
		}
		destDir := filepath.Dir(newPath)
		if err := os.MkdirAll(filepath.Dir(destDir), 0o755); err != nil {
			return nil, err
		}
		if destDir != oldDir {
			if err := os.RemoveAll(destDir); err != nil {
				return nil, err
			}
			if err := os.Rename(oldDir, destDir); err != nil {
				return nil, err
			}
		}
	}
	if err := writeJSON(newPath, *row); err != nil {
		return nil, err
	}
	_ = touchSeries(s.root, row.SeriesID, row.UpdatedAt)
	return episodeDetail(row), nil
}

// Renumber moves one episode to a new number within its season. Occupied
// numbers between the old and new position shift by one so the season stays
// unique and ordered (array-move semantics); gaps are preserved.
func (s *EpisodeStore) Renumber(id string, episodeNumber int) (*port.EpisodeDetail, error) {
	if episodeNumber < 1 {
		return nil, fmt.Errorf("episode number must be >= 1")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, path, err := s.find(id)
	if err != nil || row == nil {
		return nil, err
	}
	if row.EpisodeNumber == episodeNumber {
		return episodeDetail(row), nil
	}
	oldNumber := row.EpisodeNumber
	now := nowLocal()

	paths, _ := filepath.Glob(filepath.Join(s.seasonDir(row.SeriesID, row.SeasonNumber), "episodes", "*", "episode.json"))
	type sibling struct {
		row  episodeFile
		path string
	}
	siblings := make([]sibling, 0, len(paths))
	for _, siblingPath := range paths {
		var other episodeFile
		if siblingPath == path || readJSON(siblingPath, &other) != nil || other.ID == "" {
			continue
		}
		if other.SeriesID != row.SeriesID || other.SeasonNumber != row.SeasonNumber || other.ID == id {
			continue
		}
		siblings = append(siblings, sibling{row: other, path: siblingPath})
	}
	shift := func(min, max, delta int) error {
		for i := range siblings {
			n := siblings[i].row.EpisodeNumber
			if n < min || n > max {
				continue
			}
			siblings[i].row.EpisodeNumber = n + delta
			if siblings[i].row.State == nil {
				siblings[i].row.State = map[string]any{}
			}
			siblings[i].row.State["episode_number"] = siblings[i].row.EpisodeNumber
			siblings[i].row.UpdatedAt = now
			if err := writeJSON(siblings[i].path, siblings[i].row); err != nil {
				return err
			}
		}
		return nil
	}
	if episodeNumber > oldNumber {
		if err := shift(oldNumber+1, episodeNumber, -1); err != nil {
			return nil, err
		}
	} else {
		if err := shift(episodeNumber, oldNumber-1, 1); err != nil {
			return nil, err
		}
	}
	row.EpisodeNumber = episodeNumber
	if row.State == nil {
		row.State = map[string]any{}
	}
	row.State["episode_number"] = episodeNumber
	row.UpdatedAt = now
	if err := writeJSON(path, *row); err != nil {
		return nil, err
	}
	_ = touchSeries(s.root, row.SeriesID, now)
	return episodeDetail(row), nil
}

func (s *EpisodeStore) Delete(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, path, err := s.find(id)
	if err != nil || row == nil {
		return false, err
	}
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		return false, err
	}
	_ = touchSeries(s.root, row.SeriesID, nowLocal())
	return true, nil
}

func (s *EpisodeStore) nextEpisodeNumber(seriesID string, seasonNumber int) int {
	max := 0
	for _, path := range s.globEpisodes() {
		parts := strings.Split(filepath.ToSlash(path), "/")
		season := ""
		for i, part := range parts {
			if part == "seasons" && i+1 < len(parts) {
				season = parts[i+1]
				break
			}
		}
		if season != seasonName(seasonNumber) {
			continue
		}
		var row episodeFile
		if readJSON(path, &row) == nil && row.EpisodeNumber > max {
			max = row.EpisodeNumber
		}
	}
	return max + 1
}

func ensureSeason(library, seriesID string, seasonNumber int) error {
	dir := filepath.Join(library, "series", seriesID, "seasons", seasonName(seasonNumber))
	path := filepath.Join(dir, "season.json")
	if exists(path) {
		return nil
	}
	now := nowLocal()
	return writeJSON(path, map[string]any{
		"id": fmt.Sprintf("seas_%d", seasonNumber), "season_number": seasonNumber,
		"title": fmt.Sprintf("第 %d 季", seasonNumber), "created_at": now, "updated_at": now,
	})
}

func touchSeries(library, seriesID, at string) error {
	path := filepath.Join(library, "series", seriesID, "series.json")
	var row map[string]any
	if readJSON(path, &row) != nil || row == nil {
		return nil
	}
	row["updated_at"] = at
	return writeJSON(path, row)
}
