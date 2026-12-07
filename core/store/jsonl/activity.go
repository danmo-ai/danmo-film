package jsonl

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
)

// ActivityStore is an append-only JSONL event log.
type ActivityStore struct {
	Path string
	mu   sync.Mutex
}

func NewActivityStore(workspace string) *ActivityStore {
	return &ActivityStore{Path: filepath.Join(workspace, "logs", "activity.jsonl")}
}

func (s *ActivityStore) Append(ev port.ActivityEvent) (*port.ActivityEvent, error) {
	ev.ID = newID("lva_", 12)
	ev.CreatedAt = nowLocal()
	if ev.Detail == nil {
		ev.Detail = map[string]any{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(s.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Write(append(raw, '\n')); err != nil {
		return nil, err
	}
	if err := f.Sync(); err != nil {
		return nil, err
	}
	return &ev, nil
}

func (s *ActivityStore) List(episodeID string, f port.ActivityFilter) ([]port.ActivityEvent, error) {
	events, err := s.readAll()
	if err != nil {
		return nil, err
	}
	out := []port.ActivityEvent{}
	for _, ev := range events {
		if ev.EpisodeID != episodeID {
			continue
		}
		if f.Category != "" && ev.Category != f.Category {
			continue
		}
		if f.Phase != "" && ev.Phase != f.Phase {
			continue
		}
		if f.EventType != "" && ev.EventType != f.EventType {
			continue
		}
		if f.ParseRunID != "" && stringValue(ev.ParseRunID) != f.ParseRunID {
			continue
		}
		if f.TaskID != "" && stringValue(ev.TaskID) != f.TaskID {
			continue
		}
		if f.ShotID != "" && ev.ShotID != f.ShotID {
			continue
		}
		out = append(out, ev)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID > out[j].ID
	})
	limit, offset := f.Limit, f.Offset
	if limit < 1 {
		limit = 1
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(out) {
		return []port.ActivityEvent{}, nil
	}
	out = out[offset:]
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *ActivityStore) Count(episodeID string, f port.ActivityFilter) (int, error) {
	events, err := s.readAll()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, ev := range events {
		if ev.EpisodeID != episodeID {
			continue
		}
		if f.Category != "" && ev.Category != f.Category {
			continue
		}
		if f.EventType != "" && ev.EventType != f.EventType {
			continue
		}
		if f.ParseRunID != "" && stringValue(ev.ParseRunID) != f.ParseRunID {
			continue
		}
		n++
	}
	return n, nil
}

func (s *ActivityStore) GetParseRun(episodeID, parseRunID string) (map[string]any, error) {
	events, err := s.List(episodeID, port.ActivityFilter{ParseRunID: parseRunID, Limit: 500})
	if err != nil || len(events) == 0 {
		return nil, err
	}
	sort.Slice(events, func(i, j int) bool { return events[i].CreatedAt < events[j].CreatedAt })
	var started, completed, failed *port.ActivityEvent
	phases := []map[string]any{}
	for i := range events {
		ev := events[i]
		switch ev.EventType {
		case "parse_started":
			started = &events[i]
		case "parse_completed":
			completed = &events[i]
		case "parse_failed":
			failed = &events[i]
		case "parse_phase":
			message := ""
			if ev.Detail != nil {
				message, _ = ev.Detail["message"].(string)
			}
			phases = append(phases, map[string]any{"phase": ev.Phase, "message": message, "at": ev.CreatedAt})
		}
	}
	status := "running"
	if completed != nil {
		status = "completed"
	} else if failed != nil {
		status = "failed"
	} else if staleRun(events) {
		status = "interrupted"
	}
	pick := started
	if completed != nil {
		pick = completed
	} else if failed != nil {
		pick = failed
	}
	startedAt := events[0].CreatedAt
	if started != nil {
		startedAt = started.CreatedAt
	}
	var completedAt any
	summary := ""
	detail := map[string]any{}
	if pick != nil {
		summary = pick.Summary
		detail = pick.Detail
	}
	if completed != nil {
		completedAt = completed.CreatedAt
	} else if failed != nil {
		completedAt = failed.CreatedAt
	}
	return map[string]any{
		"parse_run_id": parseRunID, "episode_id": episodeID, "status": status,
		"started_at": startedAt, "completed_at": completedAt, "summary": summary,
		"detail": detail, "phases": phases, "events": events,
	}, nil
}

func staleRun(events []port.ActivityEvent) bool {
	if len(events) == 0 {
		return false
	}
	last := events[len(events)-1].CreatedAt
	at, err := time.Parse(time.RFC3339Nano, last)
	if err != nil {
		return false
	}
	return time.Since(at) > 15*time.Minute
}

func (s *ActivityStore) readAll() ([]port.ActivityEvent, error) {
	f, err := os.Open(s.Path)
	if os.IsNotExist(err) {
		return []port.ActivityEvent{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := []port.ActivityEvent{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev port.ActivityEvent
		if json.Unmarshal([]byte(line), &ev) == nil && ev.ID != "" {
			out = append(out, ev)
		}
	}
	return out, scanner.Err()
}

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
