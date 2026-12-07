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

// JobStore is an append-only JSONL job log. The latest event for a job wins.
type JobStore struct {
	Path string
	mu   sync.Mutex
}

func NewJobStore(workspace string) *JobStore {
	return &JobStore{Path: filepath.Join(workspace, "logs", "jobs.jsonl")}
}

type jobEvent struct {
	Event string         `json:"event"`
	Job   *port.Job      `json:"job,omitempty"`
	ID    string         `json:"id,omitempty"`
	Patch map[string]any `json:"patch,omitempty"`
}

func (s *JobStore) Create(job port.Job) (*port.Job, error) {
	if strings.TrimSpace(job.Kind) == "" {
		return nil, fmt.Errorf("job kind is required")
	}
	if job.ID == "" {
		job.ID = newID("fjob_", 12)
	}
	if job.Status == "" {
		job.Status = port.JobQueued
	}
	if job.Attempt < 1 {
		job.Attempt = 1
	}
	now := nowLocal()
	job.CreatedAt, job.UpdatedAt = now, now
	s.mu.Lock()
	defer s.mu.Unlock()
	if job.GroupID != "" && job.RequestHash != "" {
		jobs, err := s.foldLocked()
		if err != nil {
			return nil, err
		}
		for i := range jobs {
			row := jobs[i]
			if row.Kind == job.Kind && row.EpisodeID == job.EpisodeID && row.GroupID == job.GroupID &&
				row.RequestHash == job.RequestHash && (row.Status == port.JobQueued || row.Status == port.JobRunning) {
				return &row, nil
			}
		}
	}
	if err := s.appendLocked(jobEvent{Event: "job", Job: &job}); err != nil {
		return nil, err
	}
	return &job, nil
}

func (s *JobStore) Get(id string) (*port.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	jobs, err := s.foldLocked()
	if err != nil {
		return nil, err
	}
	for i := range jobs {
		if jobs[i].ID == id {
			return &jobs[i], nil
		}
	}
	return nil, nil
}

func (s *JobStore) List(f port.JobFilter) ([]port.Job, error) {
	s.mu.Lock()
	jobs, err := s.foldLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := []port.Job{}
	for _, job := range jobs {
		if f.SeriesID != "" && job.SeriesID != f.SeriesID {
			continue
		}
		if f.EpisodeID != "" && job.EpisodeID != f.EpisodeID {
			continue
		}
		if f.Kind != "" && job.Kind != f.Kind {
			continue
		}
		if f.Status != "" && job.Status != f.Status {
			continue
		}
		if f.Phase != "" && job.Phase != f.Phase {
			continue
		}
		if f.ShotID != "" && job.ShotID != f.ShotID {
			continue
		}
		if !targetMatches(job.Target, f.Target) {
			continue
		}
		out = append(out, job)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID > out[j].ID
	})
	limit, offset := f.Limit, f.Offset
	if limit < 1 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(out) {
		return []port.Job{}, nil
	}
	out = out[offset:]
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// targetMatches requires every filter entry to equal the job target value.
func targetMatches(target map[string]any, match map[string]string) bool {
	if len(match) == 0 {
		return true
	}
	for key, want := range match {
		got, _ := target[key]
		if strings.TrimSpace(fmt.Sprint(got)) != want {
			return false
		}
	}
	return true
}

func (s *JobStore) ListActive(limit int) ([]port.Job, error) {
	if limit < 1 {
		limit = 100
	}
	s.mu.Lock()
	jobs, err := s.foldLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := []port.Job{}
	for _, job := range jobs {
		if job.Status == port.JobQueued || job.Status == port.JobRunning {
			out = append(out, job)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *JobStore) UpdateProgress(id string, progress float64, status string) error {
	if id == "" {
		return nil
	}
	patch := map[string]any{"progress": progress, "updated_at": nowLocal()}
	if status != "" {
		patch["status"] = status
		if status == port.JobRunning {
			patch["started_at"] = nowLocal()
		}
	}
	return s.patch(id, patch, true)
}

func (s *JobStore) SetProviderTask(id, providerTaskID string) error {
	if id == "" || strings.TrimSpace(providerTaskID) == "" {
		return nil
	}
	now := nowLocal()
	return s.patch(id, map[string]any{
		"provider_task_id": providerTaskID, "status": port.JobRunning,
		"started_at": now, "updated_at": now,
	}, true)
}

func (s *JobStore) LinkModelCall(jobID, callID string) error {
	if jobID == "" || callID == "" {
		return nil
	}
	return s.patch(jobID, map[string]any{"model_call_id": callID, "updated_at": nowLocal()}, false)
}

func (s *JobStore) Finish(id, status, errorMessage string, result map[string]any) error {
	if id == "" {
		return nil
	}
	if status == "" {
		status = port.JobCompleted
	}
	progress := 1.0
	if status != port.JobCompleted {
		progress = 0
	}
	now := nowLocal()
	patch := map[string]any{
		"status": status, "progress": progress, "error": errorMessage,
		"finished_at": now, "updated_at": now,
	}
	if result != nil {
		patch["result"] = result
	}
	return s.patch(id, patch, false)
}

func (s *JobStore) patch(id string, patch map[string]any, startedOnlyIfEmpty bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if startedOnlyIfEmpty {
		jobs, err := s.foldLocked()
		if err != nil {
			return err
		}
		for i := range jobs {
			if jobs[i].ID == id && jobs[i].StartedAt != "" {
				delete(patch, "started_at")
				break
			}
		}
	}
	return s.appendLocked(jobEvent{Event: "patch", ID: id, Patch: patch})
}

// RecordStep upserts one named step, keeping the other steps' order and data.
func (s *JobStore) RecordStep(id string, step port.JobStep) error {
	if id == "" || strings.TrimSpace(step.Name) == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	jobs, err := s.foldLocked()
	if err != nil {
		return err
	}
	for i := range jobs {
		if jobs[i].ID != id {
			continue
		}
		steps := append([]port.JobStep(nil), jobs[i].Steps...)
		replaced := false
		for j := range steps {
			if steps[j].Name == step.Name {
				steps[j] = step
				replaced = true
				break
			}
		}
		if !replaced {
			steps = append(steps, step)
		}
		return s.appendLocked(jobEvent{Event: "patch", ID: id, Patch: map[string]any{"steps": steps, "updated_at": nowLocal()}})
	}
	return nil
}
func (s *JobStore) appendLocked(event jobEvent) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(raw, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

func (s *JobStore) foldLocked() ([]port.Job, error) {
	f, err := os.Open(s.Path)
	if os.IsNotExist(err) {
		return []port.Job{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	byID := map[string]*port.Job{}
	order := []string{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event jobEvent
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		switch event.Event {
		case "job":
			if event.Job == nil || event.Job.ID == "" {
				continue
			}
			if _, ok := byID[event.Job.ID]; !ok {
				order = append(order, event.Job.ID)
			}
			job := *event.Job
			byID[job.ID] = &job
		case "patch":
			job := byID[event.ID]
			if job == nil {
				continue
			}
			applyJobPatch(job, event.Patch)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	out := make([]port.Job, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out, nil
}

func applyJobPatch(job *port.Job, patch map[string]any) {
	for key, value := range patch {
		switch key {
		case "status":
			job.Status = fmt.Sprint(value)
		case "progress":
			switch n := value.(type) {
			case float64:
				job.Progress = n
			case int:
				job.Progress = float64(n)
			}
		case "provider_task_id":
			job.ProviderTaskID = fmt.Sprint(value)
		case "model_call_id":
			job.ModelCallID = fmt.Sprint(value)
		case "error":
			job.Error = fmt.Sprint(value)
		case "started_at":
			if job.StartedAt == "" {
				job.StartedAt = fmt.Sprint(value)
			}
		case "finished_at":
			job.FinishedAt = fmt.Sprint(value)
		case "updated_at":
			job.UpdatedAt = fmt.Sprint(value)
		case "result":
			if m, ok := value.(map[string]any); ok {
				job.Result = m
			}
		case "steps":
			raw, err := json.Marshal(value)
			if err == nil {
				var steps []port.JobStep
				if json.Unmarshal(raw, &steps) == nil {
					job.Steps = steps
				}
			}
		}
	}
}
