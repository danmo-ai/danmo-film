// Package artifacts implements Film's content-addressed, per-entity file authority.
package artifacts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const SchemaVersion = "film.artifact.v4"

var identifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
var versionPattern = regexp.MustCompile(`^v[0-9]{3,}$`)

// Ref is a globally qualified immutable reference, never a UI-owned bare ID.
type Ref struct {
	Kind       string `json:"kind"`
	SeriesID   string `json:"series_id"`
	ArtifactID string `json:"artifact_id"`
	Version    string `json:"version"`
	Hash       string `json:"hash"`
}

func (r Ref) Validate() error {
	if err := validID(r.Kind); err != nil {
		return fmt.Errorf("artifact kind: %w", err)
	}
	if err := validID(r.SeriesID); err != nil {
		return fmt.Errorf("series_id: %w", err)
	}
	if err := validID(r.ArtifactID); err != nil {
		return fmt.Errorf("artifact_id: %w", err)
	}
	if !versionPattern.MatchString(r.Version) {
		return fmt.Errorf("invalid artifact version %q", r.Version)
	}
	if !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(r.Hash) {
		return fmt.Errorf("invalid artifact content hash")
	}
	return nil
}

func validID(value string) error {
	if !identifierPattern.MatchString(value) || value == "." || value == ".." || strings.Contains(value, "..") {
		return fmt.Errorf("invalid identifier %q", value)
	}
	return nil
}

// Producer links an artifact to the complete run/call packet, avoiding prompt copies.
type Producer struct {
	RunID         string `json:"run_id,omitempty"`
	CallID        string `json:"call_id,omitempty"`
	Model         string `json:"model,omitempty"`
	PromptVersion string `json:"prompt_version,omitempty"`
}

// Envelope excludes mutable approval, selection, current and workflow state.
type Envelope struct {
	SchemaVersion string          `json:"schema_version"`
	Kind          string          `json:"kind"`
	ArtifactID    string          `json:"artifact_id"`
	Version       string          `json:"version"`
	Parents       []Ref           `json:"parents,omitempty"`
	SourceRefs    []Ref           `json:"source_refs,omitempty"`
	Producer      Producer        `json:"producer"`
	ContentHash   string          `json:"content_hash"`
	CreatedAt     string          `json:"created_at"`
	Body          json.RawMessage `json:"body"`
}

func (e Envelope) Ref(seriesID string) Ref {
	return Ref{Kind: e.Kind, SeriesID: seriesID, ArtifactID: e.ArtifactID, Version: e.Version, Hash: e.ContentHash}
}

func canonical(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var normalized any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&normalized); err != nil {
		return nil, err
	}
	// encoding/json sorts map keys. Re-marshaling normalized data ensures that
	// numeric formatting is shared with the decoded file on verification.
	return json.Marshal(normalized)
}

func canonicalBody(raw json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("artifact body required")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var body any
	if err := decoder.Decode(&body); err != nil {
		return nil, fmt.Errorf("invalid artifact body: %w", err)
	}
	if err := ensureEOF(decoder); err != nil {
		return nil, err
	}
	canonical, err := canonical(body)
	return json.RawMessage(canonical), err
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if err == io.EOF {
		return nil
	}
	if err == nil {
		return fmt.Errorf("unexpected second JSON value")
	}
	return fmt.Errorf("invalid trailing JSON: %w", err)
}
