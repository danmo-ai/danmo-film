// Package noveladapt implements the v4 novel-to-script adaptation pipeline:
// 0A source bible, 0B human-approved outline, 0C candidates with audit/repair,
// selection, locking and per-season episode writes. It only produces text
// artifacts and LLM costs; media generation belongs to scriptparse/production.
package noveladapt

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

var jsonMarshal = json.Marshal
var jsonUnmarshal = json.Unmarshal

// Service wires the immutable file authority, the SQLite index authority and
// the LLM port. All content bodies live in artifacts/v4 files.
type Service struct {
	Workspace string
	Files     *artifacts.Store
	Runs      *artifacts.RunRecorder
	V4        port.V4Store
	Projects  port.ProjectStore
	Series    port.SeriesStore
	LLM       port.LLMProvider
	Calls     port.ModelCallStore
}

func New(workspace string, v4 port.V4Store, projects port.ProjectStore, series port.SeriesStore, llm port.LLMProvider, calls port.ModelCallStore) *Service {
	return &Service{
		Workspace: workspace,
		Files:     artifacts.NewStore(workspace),
		Runs:      artifacts.NewRunRecorder(workspace),
		V4:        v4, Projects: projects, Series: series, LLM: llm, Calls: calls,
	}
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// publishArtifact implements the required order: immutable file → committed
// SQLite manifest → atomic current pointer.
func (s *Service) publishArtifact(seriesID string, e *artifacts.Envelope) (artifacts.Ref, error) {
	manifest, err := s.Files.Write(seriesID, e)
	if err != nil {
		return artifacts.Ref{}, err
	}
	ref := e.Ref(seriesID)
	if err := s.V4.IndexArtifact(port.V4ArtifactIndex{
		SeriesID: seriesID, Kind: ref.Kind, ArtifactID: ref.ArtifactID, Version: ref.Version,
		Hash: ref.Hash, RelativePath: manifest.RelativePath, CreatedAt: manifest.CreatedAt,
	}); err != nil {
		return artifacts.Ref{}, err
	}
	previous := ""
	if cur, err := s.V4.ArtifactCurrent(seriesID, ref.Kind, ref.ArtifactID); err != nil {
		return artifacts.Ref{}, err
	} else if cur != nil {
		previous = cur.Hash
	}
	if err := s.V4.SetArtifactCurrent(seriesID, ref.Kind, ref.ArtifactID, ref.Version, ref.Hash, previous); err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.Files.PublishVerified(ref, previous); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

// nextVersion computes vNNN from the committed index (never from files alone).
func (s *Service) nextVersion(seriesID, kind, artifactID string) (string, error) {
	versions, err := s.V4.ListArtifactVersions(seriesID, kind, artifactID)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("v%03d", len(versions)+1), nil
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
		"version": ref.Version, "hash": ref.Hash,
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
