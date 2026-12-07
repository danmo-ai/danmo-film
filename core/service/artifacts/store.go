package artifacts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Ref is a stable local reference: series + kind + artifact id. A ref points at
// the current contents of one plain JSON file; it carries no version or hash.
type Ref struct {
	Kind       string `json:"kind"`
	SeriesID   string `json:"series_id"`
	ArtifactID string `json:"artifact_id"`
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
	return nil
}

// Producer links an artifact to the run/call packet that generated it.
type Producer struct {
	RunID         string `json:"run_id,omitempty"`
	CallID        string `json:"call_id,omitempty"`
	Model         string `json:"model,omitempty"`
	PromptVersion string `json:"prompt_version,omitempty"`
}

// Envelope is the on-disk form of one artifact. It is overwritten in place on
// every save; parents and source refs record plain provenance without versions.
type Envelope struct {
	Kind       string          `json:"kind"`
	ArtifactID string          `json:"artifact_id"`
	Parents    []Ref           `json:"parents,omitempty"`
	SourceRefs []Ref           `json:"source_refs,omitempty"`
	Producer   Producer        `json:"producer"`
	CreatedAt  string          `json:"created_at"`
	Body       json.RawMessage `json:"body"`
}

func (e Envelope) Ref(seriesID string) Ref {
	return Ref{Kind: e.Kind, SeriesID: seriesID, ArtifactID: e.ArtifactID}
}

// Store owns the local artifact tree. Files are plain, overwrite-in-place JSON.
type Store struct {
	Root string
	mu   sync.Mutex
	now  func() time.Time
}

func NewStore(workspace string) *Store {
	return &Store{Root: filepath.Join(workspace, "library"), now: time.Now}
}

func (s *Store) entityRoot(seriesID, kind, artifactID string) (string, error) {
	if s == nil || strings.TrimSpace(s.Root) == "" {
		return "", fmt.Errorf("artifact store required")
	}
	if err := validID(seriesID); err != nil {
		return "", err
	}
	k, ok := KindFor(kind)
	if !ok {
		return "", fmt.Errorf("unsupported artifact kind %q", kind)
	}
	if err := validID(artifactID); err != nil {
		return "", err
	}
	path := filepath.Join(s.Root, "series", seriesID, artifactGroup(kind), k.Collection)
	if err := s.checkContained(path); err != nil {
		return "", err
	}
	return path, nil
}

func artifactGroup(kind string) string {
	switch kind {
	case "production.character", "production.character_look", "production.location",
		"production.location_look", "production.prop":
		return "entities"
	}
	if strings.HasPrefix(kind, "novel.") {
		return "adaptation"
	}
	return "artifacts"
}

func (s *Store) checkContained(path string) error {
	root, err := filepath.Abs(s.Root)
	if err != nil {
		return err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, absolute)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("artifact path escapes store")
	}
	current := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("artifact path contains symlink: %s", current)
		}
	}
	return nil
}

func NewEnvelope(kind, artifactID string, body any, parents, sources []Ref, producer Producer) (*Envelope, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return NewRawEnvelope(kind, artifactID, raw, parents, sources, producer)
}

// BodyHash identifies identical bodies for dedupe checks. It is not stored as
// identity and never appears in the artifact file.
func BodyHash(body any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	canonical, err := canonicalBody(raw)
	if err != nil {
		return "", err
	}
	return sha256Hex(canonical), nil
}

func NewRawEnvelope(kind, artifactID string, body json.RawMessage, parents, sources []Ref, producer Producer) (*Envelope, error) {
	if err := validID(kind); err != nil {
		return nil, err
	}
	if err := validID(artifactID); err != nil {
		return nil, err
	}
	body, err := canonicalBody(body)
	if err != nil {
		return nil, err
	}
	if err := validateBody(kind, body); err != nil {
		return nil, err
	}
	for _, ref := range append(append([]Ref{}, parents...), sources...) {
		if err := ref.Validate(); err != nil {
			return nil, err
		}
	}
	return &Envelope{
		Kind: kind, ArtifactID: artifactID, Parents: parents, SourceRefs: sources,
		Producer: producer, Body: body,
	}, nil
}

// Write replaces the current artifact file atomically and returns its ref.
func (s *Store) Write(seriesID string, envelope *Envelope) (Ref, error) {
	if envelope == nil {
		return Ref{}, fmt.Errorf("artifact envelope required")
	}
	root, err := s.entityRoot(seriesID, envelope.Kind, envelope.ArtifactID)
	if err != nil {
		return Ref{}, err
	}
	canonical, err := canonicalBody(envelope.Body)
	if err != nil {
		return Ref{}, err
	}
	envelope.Body = canonical
	if err := validateBody(envelope.Kind, canonical); err != nil {
		return Ref{}, err
	}
	if envelope.CreatedAt == "" {
		envelope.CreatedAt = s.now().UTC().Format(time.RFC3339Nano)
	}
	raw, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return Ref{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := writeAtomic(filepath.Join(root, envelope.ArtifactID+".json"), append(raw, '\n')); err != nil {
		return Ref{}, err
	}
	return envelope.Ref(seriesID), nil
}

func (s *Store) Load(ref Ref) (*Envelope, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	root, err := s.entityRoot(ref.SeriesID, ref.Kind, ref.ArtifactID)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(root, ref.ArtifactID+".json"))
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var envelope Envelope
	if err := decoder.Decode(&envelope); err != nil {
		return nil, fmt.Errorf("decode artifact: %w", err)
	}
	if envelope.Kind != ref.Kind || envelope.ArtifactID != ref.ArtifactID {
		return nil, fmt.Errorf("artifact identity mismatch")
	}
	body, err := canonicalBody(envelope.Body)
	if err != nil {
		return nil, err
	}
	envelope.Body = body
	if err := validateBody(envelope.Kind, body); err != nil {
		return nil, err
	}
	return &envelope, nil
}

// Current returns the ref for an existing artifact file.
func (s *Store) Current(seriesID, kind, artifactID string) (Ref, error) {
	root, err := s.entityRoot(seriesID, kind, artifactID)
	if err != nil {
		return Ref{}, err
	}
	if _, err := os.Stat(filepath.Join(root, artifactID+".json")); err != nil {
		return Ref{}, err
	}
	return Ref{Kind: kind, SeriesID: seriesID, ArtifactID: artifactID}, nil
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	file, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func WriteText(path string, content []byte) error {
	if len(content) == 0 {
		return fmt.Errorf("empty text artifact")
	}
	return writeAtomic(path, content)
}
