// Package noveladapt implements the novel-to-script adaptation pipeline:
// 0A source bible, 0B human-approved outline, 0C candidates with audit/repair,
// selection, locking and per-season episode writes. It only produces text
// artifacts and LLM costs; media generation belongs to scriptparse/production.
package noveladapt

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

var jsonMarshal = json.Marshal
var jsonUnmarshal = json.Unmarshal

// Service wires the immutable file authority, the SQLite index authority and
// the LLM port. All content bodies live in artifacts/production files.
type Service struct {
	Workspace string
	Files     *artifacts.Store
	Runs      *artifacts.RunRecorder
	Records   port.ProductionStore
	Episodes  port.EpisodeStore
	Series    port.SeriesStore
	LLM       port.LLMProvider
	Calls     port.ModelCallStore
}

func New(workspace string, records port.ProductionStore, episodes port.EpisodeStore, series port.SeriesStore, llm port.LLMProvider, calls port.ModelCallStore) *Service {
	return &Service{
		Workspace: workspace,
		Files:     artifacts.NewStore(workspace),
		Runs:      artifacts.NewRunRecorder(workspace),
		Records:   records, Episodes: episodes, Series: series, LLM: llm, Calls: calls,
	}
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// publishArtifact overwrites the current artifact file.
func (s *Service) publishArtifact(seriesID string, e *artifacts.Envelope) (artifacts.Ref, error) {
	return s.Files.Write(seriesID, e)
}

// loadBody reads a hash-verified artifact body as a generic map.
func (s *Service) loadBody(ref artifacts.Ref) (map[string]any, error) {
	e, err := s.Files.Load(ref)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if err := jsonUnmarshal(e.Body, &body); err != nil {
		return nil, err
	}
	return body, nil
}

func refFromMap(m map[string]any) (artifacts.Ref, error) {
	raw, err := jsonMarshal(m)
	if err != nil {
		return artifacts.Ref{}, err
	}
	var ref artifacts.Ref
	if err := jsonUnmarshal(raw, &ref); err != nil {
		return artifacts.Ref{}, err
	}
	if err := ref.Validate(); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

func refMap(ref artifacts.Ref) map[string]any {
	return map[string]any{
		"kind": ref.Kind, "series_id": ref.SeriesID, "artifact_id": ref.ArtifactID,
	}
}

func asString(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }

func asInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}

func asMaps(v any) []map[string]any {
	arr, _ := v.([]any)
	var out []map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func asStrings(v any) []string {
	arr, _ := v.([]any)
	var out []string
	for _, it := range arr {
		if s := asString(it); s != "" {
			out = append(out, s)
		}
	}
	return out
}
