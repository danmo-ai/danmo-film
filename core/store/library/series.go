package library

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/danmo-ai/danmo-film/core/port"
)

// SeriesStore owns library/series/<seriesID>/. Seasons live in real
// seasons/<NN>/season.json directories; episodes live under their season.
type SeriesStore struct {
	root string
	mu   sync.Mutex
}

func NewSeriesStore(workspace string) *SeriesStore {
	return &SeriesStore{root: filepath.Join(workspace, "library")}
}

type seriesFile struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	State     map[string]any `json:"state"`
	CreatedAt string         `json:"created_at"`
	UpdatedAt string         `json:"updated_at"`
}

type seasonFile struct {
	ID           string `json:"id"`
	SeasonNumber int    `json:"season_number"`
	Title        string `json:"title"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

func (s *SeriesStore) dir() string { return filepath.Join(s.root, "series") }

func (s *SeriesStore) seriesDir(id string) string { return filepath.Join(s.dir(), id) }

func (s *SeriesStore) path(id string) string {
	return filepath.Join(s.seriesDir(id), "series.json")
}

func normalizeSeasons(raw any) []map[string]any {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return []map[string]any{{"id": "seas_1", "season_number": 1, "title": "第 1 季"}}
	}
	out := make([]map[string]any, 0, len(list))
	seen := map[int]bool{}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		num := intValue(m["season_number"], 0)
		if num < 1 || seen[num] {
			continue
		}
		seen[num] = true
		id := strings.TrimSpace(text(m["id"]))
		if id == "" {
			id = fmt.Sprintf("seas_%d", num)
		}
		title := strings.TrimSpace(text(m["title"]))
		if title == "" {
			title = fmt.Sprintf("第 %d 季", num)
		}
		out = append(out, map[string]any{"id": id, "season_number": num, "title": title})
	}
	if len(out) == 0 {
		return []map[string]any{{"id": "seas_1", "season_number": 1, "title": "第 1 季"}}
	}
	return out
}

func (s *SeriesStore) load(id string) (*seriesFile, error) {
	var row seriesFile
	if err := readJSON(s.path(id), &row); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if row.State == nil {
		row.State = map[string]any{}
	}
	return &row, nil
}

func (s *SeriesStore) seasons(id string) []map[string]any {
	paths, _ := filepath.Glob(filepath.Join(s.seriesDir(id), "seasons", "*", "season.json"))
	out := []map[string]any{}
	for _, path := range paths {
		var row seasonFile
		if readJSON(path, &row) != nil || row.SeasonNumber < 1 {
			continue
		}
		out = append(out, map[string]any{
			"id": row.ID, "season_number": row.SeasonNumber, "title": row.Title,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return intValue(out[i]["season_number"], 0) < intValue(out[j]["season_number"], 0)
	})
	if len(out) == 0 {
		return []map[string]any{{"id": "seas_1", "season_number": 1, "title": "第 1 季"}}
	}
	return out
}

func (s *SeriesStore) detail(row *seriesFile) *port.SeriesDetail {
	state := map[string]any{}
	for k, v := range row.State {
		state[k] = v
	}
	state["seasons"] = toAnySlice(s.seasons(row.ID))
	characters, scenes, props := loadSeriesEntities(row.ID, s.root)
	state["characters"], state["scenes"], state["props"] = characters, scenes, props
	return &port.SeriesDetail{
		ID: row.ID, Title: row.Title, State: state,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func (s *SeriesStore) List(limit int) ([]port.SeriesSummary, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 200 {
		limit = 200
	}
	entries, err := os.ReadDir(s.dir())
	if os.IsNotExist(err) {
		return []port.SeriesSummary{}, nil
	}
	if err != nil {
		return nil, err
	}
	rows := []seriesFile{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		row, err := s.load(entry.Name())
		if err == nil && row != nil && row.ID != "" {
			rows = append(rows, *row)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].UpdatedAt > rows[j].UpdatedAt })
	if len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]port.SeriesSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, port.SeriesSummary{
			ID: row.ID, Title: row.Title, EpisodeCount: s.episodeCount(row.ID),
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return out, nil
}

func (s *SeriesStore) episodeCount(seriesID string) int {
	paths, _ := filepath.Glob(filepath.Join(s.seriesDir(seriesID), "seasons", "*", "episodes", "*", "episode.json"))
	return len(paths)
}

func (s *SeriesStore) Get(id string) (*port.SeriesDetail, error) {
	row, err := s.load(id)
	if err != nil || row == nil {
		return nil, err
	}
	return s.detail(row), nil
}

func (s *SeriesStore) Create(title string, state map[string]any) (*port.SeriesDetail, error) {
	if title == "" {
		title = "Untitled series"
	}
	if state == nil {
		state = map[string]any{}
	}
	seasons := normalizeSeasons(state["seasons"])
	id := newID("lvs_", 10)
	now := nowLocal()
	stored := map[string]any{}
	for k, v := range state {
		switch k {
		case "seasons", "characters", "scenes", "props":
			continue
		}
		stored[k] = v
	}
	row := seriesFile{ID: id, Title: title, State: stored, CreatedAt: now, UpdatedAt: now}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := saveSeriesEntities(id, s.root, state); err != nil {
		return nil, err
	}
	if err := writeJSON(s.path(id), row); err != nil {
		return nil, err
	}
	for _, season := range seasons {
		if err := s.writeSeason(id, season); err != nil {
			_ = os.RemoveAll(s.seriesDir(id))
			return nil, err
		}
	}
	return s.detail(&row), nil
}

func (s *SeriesStore) writeSeason(seriesID string, season map[string]any) error {
	num := intValue(season["season_number"], 1)
	if num < 1 {
		num = 1
	}
	dir := filepath.Join(s.seriesDir(seriesID), "seasons", seasonName(num))
	path := filepath.Join(dir, "season.json")
	now := nowLocal()
	row := seasonFile{
		ID: text(season["id"]), SeasonNumber: num, Title: text(season["title"]),
		CreatedAt: now, UpdatedAt: now,
	}
	if row.ID == "" {
		row.ID = fmt.Sprintf("seas_%d", num)
	}
	if row.Title == "" {
		row.Title = fmt.Sprintf("第 %d 季", num)
	}
	var existing seasonFile
	if readJSON(path, &existing) == nil {
		row.CreatedAt = existing.CreatedAt
	}
	return writeJSON(path, row)
}

func (s *SeriesStore) Update(id string, title *string, state map[string]any) (*port.SeriesDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, err := s.load(id)
	if err != nil || row == nil {
		return nil, err
	}
	if title != nil {
		row.Title = *title
	}
	if state != nil {
		if err := saveSeriesEntities(id, s.root, state); err != nil {
			return nil, err
		}
		stored := map[string]any{}
		for k, v := range state {
			switch k {
			case "seasons", "characters", "scenes", "props":
				continue
			}
			stored[k] = v
		}
		row.State = stored
		for _, season := range normalizeSeasons(state["seasons"]) {
			if err := s.writeSeason(id, season); err != nil {
				return nil, err
			}
		}
	}
	row.UpdatedAt = nowLocal()
	if err := writeJSON(s.path(id), *row); err != nil {
		return nil, err
	}
	return s.detail(row), nil
}

func (s *SeriesStore) Delete(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, err := s.load(id)
	if err != nil || row == nil {
		return false, err
	}
	if n := s.episodeCount(id); n > 0 {
		return false, fmt.Errorf("series still has %d episode(s); remove episodes first", n)
	}
	if err := os.RemoveAll(s.seriesDir(id)); err != nil {
		return false, err
	}
	return true, nil
}

func (s *SeriesStore) ListEpisodes(seriesID string) ([]port.SeriesEpisodeSummary, error) {
	if row, err := s.load(seriesID); err != nil || row == nil {
		return []port.SeriesEpisodeSummary{}, err
	}
	paths, _ := filepath.Glob(filepath.Join(s.seriesDir(seriesID), "seasons", "*", "episodes", "*", "episode.json"))
	out := make([]port.SeriesEpisodeSummary, 0, len(paths))
	for _, path := range paths {
		var ep episodeFile
		if readJSON(path, &ep) != nil || ep.ID == "" {
			continue
		}
		shots, segments, hasFinal := summaryStats(ep.State)
		title := strings.TrimSpace(ep.Title)
		if title == "" {
			title = fmt.Sprintf("Episode %d", ep.EpisodeNumber)
		}
		out = append(out, port.SeriesEpisodeSummary{
			SeriesID: seriesID, EpisodeID: ep.ID, SeasonNumber: ep.SeasonNumber,
			EpisodeNumber: ep.EpisodeNumber, Title: title,
			ChapterTitle: strings.TrimSpace(text(ep.State["chapter_title"])), ShotCount: shots,
			SegmentCount: segments, HasFinal: hasFinal,
			ProductionStatus: productionStatus(path),
			CreatedAt:        ep.CreatedAt, UpdatedAt: ep.UpdatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SeasonNumber != out[j].SeasonNumber {
			return out[i].SeasonNumber < out[j].SeasonNumber
		}
		return out[i].EpisodeNumber < out[j].EpisodeNumber
	})
	return out, nil
}

func productionStatus(episodeJSON string) string {
	dir := filepath.Join(filepath.Dir(episodeJSON), "records")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var row struct {
			Kind   string `json:"kind"`
			Status string `json:"status"`
		}
		if readJSON(filepath.Join(dir, entry.Name()), &row) == nil && row.Kind == port.AggProductionPipeline {
			return row.Status
		}
	}
	return ""
}

func (s *SeriesStore) NextEpisodeNumber(seriesID string, seasonNumber int) (int, error) {
	if seasonNumber < 1 {
		seasonNumber = 1
	}
	paths, _ := filepath.Glob(filepath.Join(s.seriesDir(seriesID), "seasons", seasonName(seasonNumber), "episodes", "*", "episode.json"))
	max := 0
	for _, path := range paths {
		var ep episodeFile
		if readJSON(path, &ep) == nil && ep.EpisodeNumber > max {
			max = ep.EpisodeNumber
		}
	}
	return max + 1, nil
}

func (s *SeriesStore) FindSeriesByEpisode(episodeID string) (*port.SeriesDetail, *port.SeriesEpisodeSummary, error) {
	paths, _ := filepath.Glob(filepath.Join(s.dir(), "*", "seasons", "*", "episodes", episodeID, "episode.json"))
	if len(paths) == 0 {
		return nil, nil, nil
	}
	parts := strings.Split(filepath.ToSlash(paths[0]), "/")
	seriesID := ""
	for i, part := range parts {
		if part == "series" && i+1 < len(parts) {
			seriesID = parts[i+1]
			break
		}
	}
	if seriesID == "" {
		return nil, nil, nil
	}
	row, err := s.load(seriesID)
	if err != nil || row == nil {
		return nil, nil, err
	}
	var ep episodeFile
	if err := readJSON(paths[0], &ep); err != nil {
		return nil, nil, err
	}
	shots, segments, hasFinal := summaryStats(ep.State)
	return s.detail(row), &port.SeriesEpisodeSummary{
		SeriesID: seriesID, EpisodeID: ep.ID, SeasonNumber: ep.SeasonNumber,
		EpisodeNumber: ep.EpisodeNumber, Title: ep.Title,
		ChapterTitle: strings.TrimSpace(text(ep.State["chapter_title"])), ShotCount: shots,
		SegmentCount: segments, HasFinal: hasFinal,
		ProductionStatus: productionStatus(paths[0]),
		CreatedAt:        ep.CreatedAt, UpdatedAt: ep.UpdatedAt,
	}, nil
}

// AssetReferenced reports any series/episode/record document that still mentions
// the asset id. Artifacts are ordinary files, so a text scan is authoritative.
func (s *SeriesStore) AssetReferenced(assetID string) (bool, string, error) {
	if assetID == "" {
		return false, "", nil
	}
	var found string
	err := filepath.Walk(s.root, func(path string, info os.FileInfo, err error) error {
		if err != nil || found != "" {
			return nil
		}
		if info == nil || info.IsDir() || filepath.Ext(path) != ".json" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if strings.Contains(string(raw), assetID) {
			found = path
		}
		return nil
	})
	if err != nil {
		return false, "", err
	}
	if found == "" {
		return false, "", nil
	}
	return true, strings.TrimPrefix(found, s.root+string(filepath.Separator)), nil
}

func toAnySlice(rows []map[string]any) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, row)
	}
	return out
}

func seasonNumberFromPath(path string) int {
	parts := strings.Split(filepath.ToSlash(path), "/")
	for i, part := range parts {
		if part == "seasons" && i+1 < len(parts) {
			n, _ := strconv.Atoi(parts[i+1])
			return n
		}
	}
	return 0
}
