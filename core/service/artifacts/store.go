package artifacts

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Store owns artifact paths and publication. Domain state and DB commits are
// coordinated by Repository; files alone are not treated as published content.
type Store struct {
	Root string
	mu   sync.Mutex
	now  func() time.Time
}

func NewStore(workspace string) *Store {
	return &Store{Root: filepath.Join(workspace, "artifacts", "v4"), now: time.Now}
}

type Current struct {
	SchemaVersion string `json:"schema_version"`
	Ref           Ref    `json:"ref"`
	PublishedAt   string `json:"published_at"`
}
type Manifest struct {
	SchemaVersion string `json:"schema_version"`
	Ref           Ref    `json:"ref"`
	RelativePath  string `json:"relative_path"`
	CreatedAt     string `json:"created_at"`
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
	path := filepath.Join(s.Root, "series", seriesID, "entities", k.Collection, artifactID)
	if err := s.checkContained(path); err != nil {
		return "", err
	}
	return path, nil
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
	// Reject symlink traversal, including an existing artifact directory that
	// points outside the workspace. The final file need not exist yet.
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

func NewEnvelope(kind, artifactID, version string, body any, parents, sources []Ref, producer Producer) (*Envelope, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return NewRawEnvelope(kind, artifactID, version, raw, parents, sources, producer)
}

func NewRawEnvelope(kind, artifactID, version string, body json.RawMessage, parents, sources []Ref, producer Producer) (*Envelope, error) {
	if err := validID(kind); err != nil {
		return nil, err
	}
	if err := validID(artifactID); err != nil {
		return nil, err
	}
	if !versionPattern.MatchString(version) {
		return nil, fmt.Errorf("invalid artifact version %q", version)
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
	e := &Envelope{SchemaVersion: SchemaVersion, Kind: kind, ArtifactID: artifactID, Version: version, Parents: parents, SourceRefs: sources, Producer: producer, Body: body}
	hash, err := HashEnvelope(*e)
	if err != nil {
		return nil, err
	}
	e.ContentHash = hash
	return e, nil
}

func HashEnvelope(e Envelope) (string, error) {
	e.ContentHash = ""
	e.CreatedAt = ""
	raw, err := canonical(e)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(digest[:]), nil
}

func (s *Store) Write(seriesID string, envelope *Envelope) (*Manifest, error) {
	if envelope == nil {
		return nil, fmt.Errorf("artifact envelope required")
	}
	root, err := s.entityRoot(seriesID, envelope.Kind, envelope.ArtifactID)
	if err != nil {
		return nil, err
	}
	if envelope.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("unsupported artifact schema %q", envelope.SchemaVersion)
	}
	canonical, err := canonicalBody(envelope.Body)
	if err != nil {
		return nil, err
	}
	envelope.Body = canonical
	if err := validateBody(envelope.Kind, canonical); err != nil {
		return nil, err
	}
	hash, err := HashEnvelope(*envelope)
	if err != nil {
		return nil, err
	}
	if envelope.ContentHash != hash {
		return nil, fmt.Errorf("artifact content hash mismatch")
	}
	if envelope.CreatedAt == "" {
		envelope.CreatedAt = s.now().UTC().Format(time.RFC3339Nano)
	}
	if _, err := time.Parse(time.RFC3339Nano, envelope.CreatedAt); err != nil {
		return nil, fmt.Errorf("invalid artifact timestamp")
	}
	path := filepath.Join(root, "versions", envelope.Version+".json")
	raw, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeExclusive(path, append(raw, '\n')); err != nil {
		return nil, err
	}
	rel, _ := filepath.Rel(s.Root, path)
	manifest := &Manifest{SchemaVersion: SchemaVersion, Ref: envelope.Ref(seriesID), RelativePath: filepath.ToSlash(rel), CreatedAt: envelope.CreatedAt}
	manifestPath := filepath.Join(s.Root, "manifests", seriesID, envelope.Kind, envelope.ArtifactID, envelope.Version, "manifest.json")
	manifestRaw, _ := json.MarshalIndent(manifest, "", "  ")
	if err := writeExclusive(manifestPath, append(manifestRaw, '\n')); err != nil {
		return nil, err
	}
	return manifest, nil
}

func writeExclusive(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	random := make([]byte, 12)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	tmp := path + ".tmp-" + hex.EncodeToString(random)
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	cleanup := func() { _ = file.Close(); _ = os.Remove(tmp) }
	if _, err := file.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := file.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Link(tmp, path); err != nil {
		_ = os.Remove(tmp)
		if os.IsExist(err) {
			return fmt.Errorf("immutable artifact exists: %s", path)
		}
		return err
	}
	if err := os.Remove(tmp); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync artifact directory: %w", err)
	}
	return nil
}

func (s *Store) Load(ref Ref) (*Envelope, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	root, err := s.entityRoot(ref.SeriesID, ref.Kind, ref.ArtifactID)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, "versions", ref.Version+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var envelope Envelope
	if err := decoder.Decode(&envelope); err != nil {
		return nil, fmt.Errorf("decode artifact: %w", err)
	}
	if envelope.SchemaVersion != SchemaVersion || envelope.Kind != ref.Kind || envelope.ArtifactID != ref.ArtifactID || envelope.Version != ref.Version {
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
	hash, err := HashEnvelope(envelope)
	if err != nil {
		return nil, err
	}
	if hash != ref.Hash || envelope.ContentHash != ref.Hash {
		return nil, fmt.Errorf("artifact content hash mismatch: %s", ref.ArtifactID)
	}
	return &envelope, nil
}

func (s *Store) Current(seriesID, kind, artifactID string) (Ref, error) {
	root, err := s.entityRoot(seriesID, kind, artifactID)
	if err != nil {
		return Ref{}, err
	}
	raw, err := os.ReadFile(filepath.Join(root, "current.json"))
	if err != nil {
		return Ref{}, err
	}
	var current Current
	if err := json.Unmarshal(raw, &current); err != nil {
		return Ref{}, err
	}
	if current.SchemaVersion != SchemaVersion {
		return Ref{}, fmt.Errorf("invalid artifact current schema")
	}
	if _, err := s.Load(current.Ref); err != nil {
		return Ref{}, err
	}
	return current.Ref, nil
}

// Publish enforces an expected previous hash, including the empty first version.
// Only an immutable Load-validated version can become current.
func (s *Store) Publish(ref Ref, expectedPreviousHash string) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	if _, err := s.Load(ref); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.entityRoot(ref.SeriesID, ref.Kind, ref.ArtifactID)
	if err != nil {
		return err
	}
	previous := ""
	if raw, err := os.ReadFile(filepath.Join(root, "current.json")); err == nil {
		var current Current
		if err := json.Unmarshal(raw, &current); err != nil {
			return err
		}
		if _, err := s.Load(current.Ref); err != nil {
			return fmt.Errorf("current artifact is invalid: %w", err)
		}
		previous = current.Ref.Hash
	} else if !os.IsNotExist(err) {
		return err
	}
	if previous != expectedPreviousHash {
		return fmt.Errorf("artifact current conflict: expected %q, actual %q", expectedPreviousHash, previous)
	}
	return s.publishLocked(root, ref)
}

// PublishVerified atomically publishes a ref whose content and committed DB
// manifest were already verified by the caller (Repository). It still enforces
// the expected previous hash so concurrent publishers conflict.
func (s *Store) PublishVerified(ref Ref, expectedPreviousHash string) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.entityRoot(ref.SeriesID, ref.Kind, ref.ArtifactID)
	if err != nil {
		return err
	}
	previous := ""
	if raw, err := os.ReadFile(filepath.Join(root, "current.json")); err == nil {
		var current Current
		if err := json.Unmarshal(raw, &current); err != nil {
			return err
		}
		previous = current.Ref.Hash
	} else if !os.IsNotExist(err) {
		return err
	}
	if previous != expectedPreviousHash {
		return fmt.Errorf("artifact current conflict: expected %q, actual %q", expectedPreviousHash, previous)
	}
	return s.publishLocked(root, ref)
}

func (s *Store) publishLocked(root string, ref Ref) error {
	current := Current{SchemaVersion: SchemaVersion, Ref: ref, PublishedAt: s.now().UTC().Format(time.RFC3339Nano)}
	raw, _ := json.MarshalIndent(current, "", "  ")
	tmp := filepath.Join(root, "current.next.json")
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(root, "current.json")); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := syncDirectory(root); err != nil {
		return err
	}
	return s.appendJournal("publish", ref)
}

func (s *Store) appendJournal(action string, ref Ref) error {
	path := filepath.Join(s.Root, "index", "journal.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	raw, _ := json.Marshal(map[string]any{"action": action, "ref": ref, "at": s.now().UTC().Format(time.RFC3339Nano)})
	if _, err := file.Write(append(raw, '\n')); err != nil {
		return err
	}
	return file.Sync()
}

func (s *Store) ResolveClosure(refs []Ref) (map[string]*Envelope, error) {
	result := map[string]*Envelope{}
	visiting := map[string]bool{}
	var visit func(Ref) error
	visit = func(ref Ref) error {
		if err := ref.Validate(); err != nil {
			return err
		}
		key := ref.Kind + "/" + ref.SeriesID + "/" + ref.ArtifactID + "/" + ref.Version + "/" + ref.Hash
		if _, ok := result[key]; ok {
			return nil
		}
		if visiting[key] {
			return fmt.Errorf("cyclic artifact reference: %s", key)
		}
		visiting[key] = true
		envelope, err := s.Load(ref)
		if err != nil {
			return err
		}
		children, err := refsFromBody(envelope.Body)
		if err != nil {
			return err
		}
		children = append(children, envelope.SourceRefs...)
		for _, child := range children {
			if child.SeriesID != ref.SeriesID {
				return fmt.Errorf("cross-series artifact reference: %s -> %s", ref.SeriesID, child.SeriesID)
			}
			if err := visit(child); err != nil {
				return err
			}
		}
		visiting[key] = false
		result[key] = envelope
		return nil
	}
	for _, ref := range refs {
		if err := visit(ref); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// WriteText stores an immutable text artifact (prompt packets, manifests).
func WriteText(path string, content []byte) error {
	if len(content) == 0 {
		return fmt.Errorf("empty text artifact")
	}
	return writeExclusive(path, content)
}
