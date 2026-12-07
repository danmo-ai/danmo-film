package library

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/danmo-ai/danmo-film/core/port"
)

// ProductionStore persists workflow records next to their owner:
// series/<sid>/records/ for series-level records and
// series/<sid>/seasons/<NN>/episodes/<epid>/records/ for episode records.
type ProductionStore struct {
	root string
	mu   sync.Mutex
}

func NewProductionStore(workspace string) *ProductionStore {
	return &ProductionStore{root: filepath.Join(workspace, "library")}
}

type recordFile struct {
	Kind      string         `json:"kind"`
	ID        string         `json:"id"`
	SeriesID  string         `json:"series_id,omitempty"`
	EpisodeID string         `json:"episode_id,omitempty"`
	Status    string         `json:"status"`
	State     map[string]any `json:"state"`
	CreatedAt string         `json:"created_at"`
	UpdatedAt string         `json:"updated_at"`
}

func recordName(kind, id string) string { return kind + "__" + id + ".json" }

func (s *ProductionStore) seriesRoot(seriesID string) string {
	if strings.TrimSpace(seriesID) == "" {
		return filepath.Join(s.root, shared)
	}
	return filepath.Join(s.root, "series", seriesID)
}

func (s *ProductionStore) episodeDir(seriesID, episodeID string) string {
	paths, _ := filepath.Glob(filepath.Join(s.seriesRoot(seriesID), "seasons", "*", "episodes", episodeID))
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func (s *ProductionStore) recordPath(seriesID, episodeID, kind, id string) (string, error) {
	if episodeID != "" {
		dir := s.episodeDir(seriesID, episodeID)
		if dir == "" {
			return "", fmt.Errorf("episode %s not found in series %s", episodeID, seriesID)
		}
		return filepath.Join(dir, "records", recordName(kind, id)), nil
	}
	return filepath.Join(s.seriesRoot(seriesID), "records", recordName(kind, id)), nil
}

func (s *ProductionStore) find(kind, id string) (*recordFile, string, error) {
	path := filepath.Join("/", "nonexistent")
	patterns := []string{
		filepath.Join(s.root, "series", "*", "records", recordName(kind, id)),
		filepath.Join(s.root, "series", "*", "seasons", "*", "episodes", "*", "records", recordName(kind, id)),
		filepath.Join(s.root, shared, "records", recordName(kind, id)),
	}
	for _, pattern := range patterns {
		paths, _ := filepath.Glob(pattern)
		if len(paths) > 0 {
			path = paths[0]
			break
		}
	}
	var row recordFile
	if err := readJSON(path, &row); err != nil {
		if os.IsNotExist(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	return &row, path, nil
}

func (s *ProductionStore) CreateAggregate(agg port.ProductionRecord) (*port.ProductionRecord, error) {
	if !port.KnownRecordKind(agg.Kind) {
		return nil, fmt.Errorf("unknown aggregate kind %q", agg.Kind)
	}
	if strings.TrimSpace(agg.ID) == "" {
		agg.ID = newID("rec_", 10)
	}
	if agg.Status == "" {
		agg.Status = port.RecordStatuses(agg.Kind)[0]
	}
	if !port.ValidRecordStatus(agg.Kind, agg.Status) {
		return nil, fmt.Errorf("invalid status %q for %s", agg.Status, agg.Kind)
	}
	if agg.State == nil {
		agg.State = map[string]any{}
	}
	now := nowLocal()
	agg.CreatedAt, agg.UpdatedAt = now, now
	path, err := s.recordPath(agg.SeriesID, agg.EpisodeID, agg.Kind, agg.ID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := writeJSON(path, recordFile{
		Kind: agg.Kind, ID: agg.ID, SeriesID: agg.SeriesID, EpisodeID: agg.EpisodeID,
		Status: agg.Status, State: agg.State, CreatedAt: agg.CreatedAt, UpdatedAt: agg.UpdatedAt,
	}); err != nil {
		return nil, err
	}
	return &agg, nil
}

func (s *ProductionStore) GetAggregate(kind, id string) (*port.ProductionRecord, error) {
	row, _, err := s.find(kind, id)
	if err != nil || row == nil {
		return nil, err
	}
	return recordToPort(row), nil
}

func recordToPort(row *recordFile) *port.ProductionRecord {
	return &port.ProductionRecord{
		Kind: row.Kind, ID: row.ID, SeriesID: row.SeriesID, EpisodeID: row.EpisodeID,
		Status: row.Status, State: row.State, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func (s *ProductionStore) ListAggregates(kind, seriesID, episodeID string, limit int) ([]port.ProductionRecord, error) {
	if !port.KnownRecordKind(kind) {
		return nil, fmt.Errorf("unknown aggregate kind %q", kind)
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 500 {
		limit = 500
	}
	dirs := []string{}
	if seriesID != "" {
		if episodeID != "" {
			if dir := s.episodeDir(seriesID, episodeID); dir != "" {
				dirs = append(dirs, filepath.Join(dir, "records"))
			}
		} else {
			dirs = append(dirs, filepath.Join(s.seriesRoot(seriesID), "records"))
			matches, _ := filepath.Glob(filepath.Join(s.seriesRoot(seriesID), "seasons", "*", "episodes", "*", "records"))
			dirs = append(dirs, matches...)
		}
	} else {
		matches, _ := filepath.Glob(filepath.Join(s.root, "series", "*", "records"))
		dirs = append(dirs, matches...)
		episodeMatches, _ := filepath.Glob(filepath.Join(s.root, "series", "*", "seasons", "*", "episodes", "*", "records"))
		dirs = append(dirs, episodeMatches...)
		dirs = append(dirs, filepath.Join(s.root, shared, "records"))
	}
	rows := []recordFile{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			var row recordFile
			if readJSON(filepath.Join(dir, entry.Name()), &row) != nil {
				continue
			}
			if row.Kind != kind {
				continue
			}
			if episodeID != "" && row.EpisodeID != episodeID {
				continue
			}
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].UpdatedAt > rows[j].UpdatedAt })
	if len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]port.ProductionRecord, 0, len(rows))
	for i := range rows {
		out = append(out, *recordToPort(&rows[i]))
	}
	return out, nil
}

func (s *ProductionStore) UpdateAggregate(kind, id, status string, state map[string]any) (*port.ProductionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, path, err := s.find(kind, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, fmt.Errorf("aggregate %s/%s not found", kind, id)
	}
	if status == "" {
		status = row.Status
	}
	if !port.ValidRecordStatus(kind, status) {
		return nil, fmt.Errorf("invalid status %q for %s", status, kind)
	}
	row.Status = status
	if state != nil {
		row.State = state
	}
	row.UpdatedAt = nowLocal()
	if err := writeJSON(path, *row); err != nil {
		return nil, err
	}
	return recordToPort(row), nil
}

func (s *ProductionStore) DeleteAggregate(kind, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	from, err := s.listLineage("", "from", kind, id)
	if err != nil {
		return false, err
	}
	to, err := s.listLineage("", "to", kind, id)
	if err != nil {
		return false, err
	}
	if len(from)+len(to) > 0 {
		return false, fmt.Errorf("aggregate %s/%s is referenced by %d lineage edge(s); it cannot be deleted", kind, id, len(from)+len(to))
	}
	row, path, err := s.find(kind, id)
	if err != nil || row == nil {
		return false, err
	}
	if err := os.Remove(path); err != nil {
		return false, err
	}
	return true, nil
}

func (s *ProductionStore) AppendApproval(a port.Approval) (*port.Approval, error) {
	if !port.ValidApprovalKind(a.Kind) {
		return nil, fmt.Errorf("unknown approval kind %q", a.Kind)
	}
	if a.Decision != "approved" && a.Decision != "rejected" {
		return nil, fmt.Errorf("approval decision must be approved or rejected")
	}
	if a.AggregateKind == "" || a.AggregateID == "" {
		return nil, fmt.Errorf("approval must bind an aggregate kind and id")
	}
	if a.ID == "" {
		a.ID = newID("vap_", 10)
	}
	a.CreatedAt = nowLocal()
	s.mu.Lock()
	defer s.mu.Unlock()
	return &a, appendLine(filepath.Join(s.seriesRoot(a.SeriesID), "approvals.jsonl"), a)
}

func (s *ProductionStore) ListApprovals(aggregateKind, aggregateID string) ([]port.Approval, error) {
	out := []port.Approval{}
	for _, dir := range s.allSeriesRoots() {
		var rows []port.Approval
		if err := readLines(filepath.Join(dir, "approvals.jsonl"), &rows); err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.AggregateKind == aggregateKind && row.AggregateID == aggregateID {
				out = append(out, row)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out, nil
}

func (s *ProductionStore) AppendLineage(edges []port.LineageEdge) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, edge := range edges {
		if edge.ID == "" {
			edge.ID = newID("vln_", 10)
		}
		if edge.CreatedAt == "" {
			edge.CreatedAt = nowLocal()
		}
		if edge.SeriesID == "" {
			return fmt.Errorf("lineage edge requires series_id")
		}
		if err := appendLine(filepath.Join(s.seriesRoot(edge.SeriesID), "lineage.jsonl"), edge); err != nil {
			return err
		}
	}
	return nil
}

func (s *ProductionStore) listLineage(seriesID, side, kind, id string) ([]port.LineageEdge, error) {
	dirs := s.allSeriesRoots()
	if seriesID != "" {
		dirs = []string{s.seriesRoot(seriesID)}
	}
	out := []port.LineageEdge{}
	for _, dir := range dirs {
		var rows []port.LineageEdge
		if err := readLines(filepath.Join(dir, "lineage.jsonl"), &rows); err != nil {
			return nil, err
		}
		for _, row := range rows {
			if side == "from" && row.FromKind == kind && row.FromID == id {
				out = append(out, row)
			}
			if side == "to" && row.ToKind == kind && row.ToID == id {
				out = append(out, row)
			}
		}
	}
	return out, nil
}

func (s *ProductionStore) ListLineageFrom(seriesID, fromKind, fromID string) ([]port.LineageEdge, error) {
	return s.listLineage(seriesID, "from", fromKind, fromID)
}

func (s *ProductionStore) ListLineageTo(seriesID, toKind, toID string) ([]port.LineageEdge, error) {
	return s.listLineage(seriesID, "to", toKind, toID)
}

func (s *ProductionStore) allSeriesRoots() []string {
	out := []string{}
	entries, err := os.ReadDir(filepath.Join(s.root, "series"))
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				out = append(out, filepath.Join(s.root, "series", entry.Name()))
			}
		}
	}
	sharedRoot := filepath.Join(s.root, shared)
	if info, err := os.Stat(sharedRoot); err == nil && info.IsDir() {
		out = append(out, sharedRoot)
	}
	return out
}

func appendLine(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(raw, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

func readLines(path string, value any) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	targets, ok := value.(*[]port.Approval)
	if ok {
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var row port.Approval
			if json.Unmarshal([]byte(line), &row) == nil {
				*targets = append(*targets, row)
			}
		}
		return scanner.Err()
	}
	lineTargets, ok := value.(*[]port.LineageEdge)
	if ok {
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var row port.LineageEdge
			if json.Unmarshal([]byte(line), &row) == nil {
				*lineTargets = append(*lineTargets, row)
			}
		}
		return scanner.Err()
	}
	return fmt.Errorf("unsupported JSONL target")
}
