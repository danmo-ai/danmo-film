package sqlite

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

type ModelCallStore struct{ db *DB }

func NewModelCallStore(db *DB) *ModelCallStore { return &ModelCallStore{db: db} }

func (s *ModelCallStore) Append(call port.ModelCall) (*port.ModelCall, error) {
	call.ID = newID("fmc_", 12)
	call.CreatedAt = nowLocal()
	call.UpdatedAt = call.CreatedAt
	request, _ := json.Marshal(call.Request)
	response, _ := json.Marshal(call.Response)
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	_, err := s.db.SQL.Exec(`INSERT INTO film_model_calls (
  id, kind, operation, provider, model, project_id, task_id, status,
  duration_ms, input_tokens, output_tokens, error, request_json, response_json,
  created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		call.ID, call.Kind, call.Operation, call.Provider, call.Model, call.ProjectID, call.TaskID,
		call.Status, call.DurationMS, call.InputTokens, call.OutputTokens, call.Error,
		string(request), string(response), call.CreatedAt, call.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("record model call: %w", err)
	}
	return &call, nil
}

func (s *ModelCallStore) List(f port.ModelCallFilter) ([]port.ModelCall, error) {
	limit := f.Limit
	if limit < 1 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	where := []string{"1 = 1"}
	args := []any{}
	if f.Kind != "" {
		where = append(where, "c.kind = ?")
		args = append(args, f.Kind)
	}
	if f.Status != "" {
		where = append(where, "c.status = ?")
		args = append(args, f.Status)
	}
	if f.Model != "" {
		where = append(where, "c.model = ?")
		args = append(args, f.Model)
	}
	args = append(args, limit, f.Offset)
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	rows, err := s.db.SQL.Query(`SELECT c.*, COALESCE(p.title, '') FROM film_model_calls c
LEFT JOIN long_video_projects p ON p.id = c.project_id
WHERE `+strings.Join(where, " AND ")+` ORDER BY c.created_at DESC, c.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []port.ModelCall{}
	for rows.Next() {
		var call port.ModelCall
		var request, response string
		err := rows.Scan(&call.ID, &call.Kind, &call.Operation, &call.Provider, &call.Model,
			&call.ProjectID, &call.TaskID, &call.Status, &call.DurationMS, &call.InputTokens,
			&call.OutputTokens, &call.Error, &request, &response, &call.CreatedAt, &call.UpdatedAt,
			&call.ProjectTitle)
		if err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(request), &call.Request)
		_ = json.Unmarshal([]byte(response), &call.Response)
		out = append(out, call)
	}
	return out, rows.Err()
}

func (s *ModelCallStore) Get(id string) (*port.ModelCall, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	var call port.ModelCall
	var request, response string
	err := s.db.SQL.QueryRow(`SELECT c.*, COALESCE(p.title, '') FROM film_model_calls c
LEFT JOIN long_video_projects p ON p.id = c.project_id WHERE c.id = ?`, id).Scan(
		&call.ID, &call.Kind, &call.Operation, &call.Provider, &call.Model, &call.ProjectID,
		&call.TaskID, &call.Status, &call.DurationMS, &call.InputTokens, &call.OutputTokens,
		&call.Error, &request, &response, &call.CreatedAt, &call.UpdatedAt, &call.ProjectTitle)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(request), &call.Request)
	_ = json.Unmarshal([]byte(response), &call.Response)
	return &call, nil
}
