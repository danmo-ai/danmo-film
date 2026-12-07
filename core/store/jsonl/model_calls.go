package jsonl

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

// ModelCallStore is an append-only JSONL audit log. Provider calls are facts;
// terminal status updates are appended as patch events and folded on read.
type ModelCallStore struct {
	Path string
	mu   sync.Mutex
}

func NewModelCallStore(workspace string) *ModelCallStore {
	return &ModelCallStore{Path: filepath.Join(workspace, "logs", "model-calls.jsonl")}
}

type modelCallEvent struct {
	Event string          `json:"event"`
	Call  *port.ModelCall `json:"call,omitempty"`
	ID    string          `json:"id,omitempty"`
	Patch map[string]any  `json:"patch,omitempty"`
}

func (s *ModelCallStore) Append(call port.ModelCall) (*port.ModelCall, error) {
	if call.ID == "" {
		call.ID = newID("fmc_", 12)
	}
	if call.CreatedAt == "" {
		call.CreatedAt = nowLocal()
	}
	call.UpdatedAt = call.CreatedAt
	if err := s.appendEvent(modelCallEvent{Event: "call", Call: &call}); err != nil {
		return nil, err
	}
	return &call, nil
}

func (s *ModelCallStore) UpdateStatus(id, status, errorMessage string, response map[string]any, durationMS int64) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	patch := map[string]any{
		"status":     status,
		"error":      errorMessage,
		"updated_at": nowLocal(),
	}
	if response != nil {
		patch["response"] = response
	}
	if durationMS > 0 {
		patch["duration_ms"] = durationMS
	}
	return s.appendEvent(modelCallEvent{Event: "patch", ID: id, Patch: patch})
}

func (s *ModelCallStore) LinkJobByTaskID(taskID, jobID string) error {
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(jobID) == "" {
		return nil
	}
	s.mu.Lock()
	calls, err := s.foldLocked()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	var newest *port.ModelCall
	for i := range calls {
		call := calls[i]
		if call.TaskID == taskID && (newest == nil || call.CreatedAt >= newest.CreatedAt) {
			newest = &call
		}
	}
	if newest == nil {
		return nil
	}
	return s.appendEvent(modelCallEvent{Event: "patch", ID: newest.ID, Patch: map[string]any{
		"job_id":     jobID,
		"updated_at": nowLocal(),
	}})
}

func (s *ModelCallStore) List(f port.ModelCallFilter) ([]port.ModelCall, error) {
	s.mu.Lock()
	calls, err := s.foldLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := make([]port.ModelCall, 0, len(calls))
	for _, call := range calls {
		if f.Kind != "" && call.Kind != f.Kind {
			continue
		}
		if f.Status != "" && call.Status != f.Status {
			continue
		}
		if f.Model != "" && call.Model != f.Model {
			continue
		}
		if f.JobID != "" && call.JobID != f.JobID {
			continue
		}
		if f.RunID != "" && call.RunID != f.RunID {
			continue
		}
		out = append(out, call)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID > out[j].ID
	})
	limit := f.Limit
	if limit < 1 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(out) {
		return []port.ModelCall{}, nil
	}
	out = out[offset:]
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *ModelCallStore) Get(id string) (*port.ModelCall, error) {
	s.mu.Lock()
	calls, err := s.foldLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for i := range calls {
		if calls[i].ID == id {
			return &calls[i], nil
		}
	}
	return nil, nil
}

func (s *ModelCallStore) appendEvent(event modelCallEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(s.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(append(raw, '\n')); err != nil {
		return err
	}
	return file.Sync()
}

func (s *ModelCallStore) foldLocked() ([]port.ModelCall, error) {
	file, err := os.Open(s.Path)
	if os.IsNotExist(err) {
		return []port.ModelCall{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	byID := map[string]*port.ModelCall{}
	order := []string{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event modelCallEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		switch event.Event {
		case "call":
			if event.Call == nil || event.Call.ID == "" {
				continue
			}
			if _, exists := byID[event.Call.ID]; !exists {
				order = append(order, event.Call.ID)
			}
			call := *event.Call
			byID[call.ID] = &call
		case "patch":
			call := byID[event.ID]
			if call == nil {
				continue
			}
			applyModelCallPatch(call, event.Patch)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	out := make([]port.ModelCall, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out, nil
}

func applyModelCallPatch(call *port.ModelCall, patch map[string]any) {
	if value, ok := patch["status"]; ok {
		call.Status = fmt.Sprint(value)
	}
	if value, ok := patch["error"]; ok {
		call.Error = fmt.Sprint(value)
	}
	if value, ok := patch["updated_at"]; ok {
		call.UpdatedAt = fmt.Sprint(value)
	}
	if value, ok := patch["job_id"]; ok {
		call.JobID = fmt.Sprint(value)
	}
	// Scope repair: a background job lost its episode, and a one-time backfill
	// attributes the legacy rows through the job they ran inside.
	if value, ok := patch["episode_id"]; ok {
		call.EpisodeID = fmt.Sprint(value)
	}
	if value, ok := patch["series_id"]; ok {
		call.SeriesID = fmt.Sprint(value)
	}
	if value, ok := patch["run_id"]; ok {
		call.RunID = fmt.Sprint(value)
	}
	if value, ok := patch["step"]; ok {
		call.Step = fmt.Sprint(value)
	}
	if value, ok := patch["duration_ms"]; ok {
		switch n := value.(type) {
		case float64:
			call.DurationMS = int64(n)
		case int64:
			call.DurationMS = n
		}
	}
	if value, ok := patch["response"].(map[string]any); ok {
		call.Response = value
	}
}
