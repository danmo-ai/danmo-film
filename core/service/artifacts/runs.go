package artifacts

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// RunRecorder persists complete run/call packets under
// series/{series_id}/runs/{run_id}/. Artifacts reference runs via Producer;
// prompts and raw responses are never copied into artifact bodies.
type RunRecorder struct {
	Root string
	now  func() time.Time
}

func NewRunRecorder(workspace string) *RunRecorder {
	return &RunRecorder{Root: filepath.Join(workspace, "artifacts", "v4"), now: time.Now}
}

func runID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "run_" + hex.EncodeToString(b)
}

// RunManifest is written once at run start (immutable).
type RunManifest struct {
	SchemaVersion string         `json:"schema_version"`
	RunID         string         `json:"run_id"`
	SeriesID      string         `json:"series_id"`
	Stage         string         `json:"stage"`
	Input         map[string]any `json:"input"`
	StartedAt     string         `json:"started_at"`
}

func (r *RunRecorder) StartRun(seriesID, stage string, input map[string]any) (*RunManifest, error) {
	if seriesID == "" || stage == "" {
		return nil, fmt.Errorf("run requires series and stage")
	}
	m := &RunManifest{SchemaVersion: SchemaVersion, RunID: runID(), SeriesID: seriesID, Stage: stage, Input: input, StartedAt: r.now().UTC().Format(time.RFC3339Nano)}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := WriteText(r.runPath(seriesID, m.RunID, "manifest.json"), append(raw, '\n')); err != nil {
		return nil, err
	}
	return m, nil
}

func (r *RunRecorder) runPath(seriesID, runID, rel string) string {
	return filepath.Join(r.Root, "series", seriesID, "runs", runID, filepath.FromSlash(rel))
}

// CallPacket captures one actual LLM/provider request end to end.
type CallPacket struct {
	CallID       string
	Model        string
	SystemPrompt string
	UserPrompt   string
	RawResponse  string
	Output       string
	Usage        map[string]any
	Error        string
	StartedAt    string
	FinishedAt   string
}

// RecordCall writes immutable input/raw-response/output/usage files.
func (r *RunRecorder) RecordCall(seriesID, runID string, p CallPacket) (Producer, error) {
	if seriesID == "" || runID == "" {
		return Producer{}, fmt.Errorf("call requires series and run")
	}
	if p.CallID == "" {
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		p.CallID = "call_" + hex.EncodeToString(b)
	}
	if err := validID(p.CallID); err != nil {
		return Producer{}, err
	}
	base := "calls/" + p.CallID + "/"
	input, _ := json.MarshalIndent(map[string]any{
		"model": p.Model, "system": p.SystemPrompt, "user": p.UserPrompt, "started_at": p.StartedAt,
	}, "", "  ")
	if err := WriteText(r.runPath(seriesID, runID, base+"input.json"), append(input, '\n')); err != nil {
		return Producer{}, err
	}
	if err := WriteText(r.runPath(seriesID, runID, base+"raw-response.txt"), []byte(p.RawResponse)); err != nil {
		return Producer{}, err
	}
	output, _ := json.MarshalIndent(map[string]any{"output": p.Output, "error": p.Error, "finished_at": p.FinishedAt}, "", "  ")
	if err := WriteText(r.runPath(seriesID, runID, base+"output.json"), append(output, '\n')); err != nil {
		return Producer{}, err
	}
	usage := p.Usage
	if usage == nil {
		usage = map[string]any{}
	}
	usageRaw, _ := json.MarshalIndent(usage, "", "  ")
	if err := WriteText(r.runPath(seriesID, runID, base+"usage.json"), append(usageRaw, '\n')); err != nil {
		return Producer{}, err
	}
	return Producer{RunID: runID, CallID: p.CallID, Model: p.Model}, nil
}

// FinishRun writes the immutable run output summary.
func (r *RunRecorder) FinishRun(seriesID, runID string, output map[string]any, findings []map[string]any) error {
	raw, _ := json.MarshalIndent(map[string]any{"finished_at": r.now().UTC().Format(time.RFC3339Nano), "output": output}, "", "  ")
	if err := WriteText(r.runPath(seriesID, runID, "output.json"), append(raw, '\n')); err != nil {
		return err
	}
	if findings == nil {
		findings = []map[string]any{}
	}
	fraw, _ := json.MarshalIndent(findings, "", "  ")
	return WriteText(r.runPath(seriesID, runID, "findings.json"), append(fraw, '\n'))
}

// WriteSeriesFile stores an immutable versioned JSON document at a
// server-generated relative path inside series/{series_id}/ (reviews, locks,
// approvals, markdown renders). Path components are validated; no traversal.
func (s *Store) WriteSeriesFile(seriesID, relPath string, content []byte) (string, error) {
	if err := validID(seriesID); err != nil {
		return "", err
	}
	if len(content) == 0 {
		return "", fmt.Errorf("empty series file")
	}
	clean := filepath.ToSlash(relPath)
	if clean == "" || filepath.IsAbs(clean) {
		return "", fmt.Errorf("invalid series file path %q", relPath)
	}
	for _, part := range splitPath(clean) {
		if part == ".." || part == "." || part == "" {
			return "", fmt.Errorf("invalid series file path %q", relPath)
		}
	}
	path := filepath.Join(s.Root, "series", seriesID, filepath.FromSlash(clean))
	if err := s.checkContained(path); err != nil {
		return "", err
	}
	if err := writeExclusive(path, content); err != nil {
		return "", err
	}
	rel, _ := filepath.Rel(s.Root, path)
	return filepath.ToSlash(rel), nil
}

func splitPath(p string) []string {
	var out []string
	start := 0
	for i := 0; i < len(p); i++ {
		if p[i] == '/' {
			out = append(out, p[start:i])
			start = i + 1
		}
	}
	out = append(out, p[start:])
	return out
}

// ReadSeriesFile reads a stored series document by its relative path.
func (s *Store) ReadSeriesFile(relPath string) ([]byte, error) {
	clean := filepath.ToSlash(relPath)
	for _, part := range splitPath(clean) {
		if part == ".." || part == "" {
			return nil, fmt.Errorf("invalid series file path %q", relPath)
		}
	}
	path := filepath.Join(s.Root, filepath.FromSlash(clean))
	if err := s.checkContained(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
