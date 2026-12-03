package artifacts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testSeries = "ser_test"

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(t.TempDir())
}

func characterBody(lookRefs ...Ref) map[string]any {
	body := map[string]any{"scope": "series", "name": "林晚", "look_refs": []Ref{}}
	if len(lookRefs) > 0 {
		body["look_refs"] = lookRefs
		body["default_look_ref"] = lookRefs[0]
	}
	return body
}

func lookBody(characterRef Ref) map[string]any {
	return map[string]any{"character_ref": characterRef, "label": "日常装", "wardrobe": "米色风衣"}
}

func mustEnvelope(t *testing.T, kind, id, version string, body any, sources []Ref) *Envelope {
	t.Helper()
	e, err := NewEnvelope(kind, id, version, body, nil, sources, Producer{RunID: "run_test"})
	if err != nil {
		t.Fatalf("NewEnvelope(%s): %v", kind, err)
	}
	return e
}

func mustWrite(t *testing.T, s *Store, e *Envelope) Ref {
	t.Helper()
	if _, err := s.Write(testSeries, e); err != nil {
		t.Fatalf("Write(%s): %v", e.ArtifactID, err)
	}
	return e.Ref(testSeries)
}

func TestWriteLoadRoundTrip(t *testing.T) {
	s := newTestStore(t)
	e := mustEnvelope(t, "production.character", "chr_linwan", "v001", characterBody(), nil)
	ref := mustWrite(t, s, e)

	loaded, err := s.Load(ref)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Kind != e.Kind || loaded.ArtifactID != e.ArtifactID || loaded.Version != e.Version {
		t.Fatalf("identity mismatch: %+v", loaded)
	}
	if loaded.ContentHash != ref.Hash {
		t.Fatalf("hash mismatch after round trip")
	}
	var body map[string]any
	if err := json.Unmarshal(loaded.Body, &body); err != nil {
		t.Fatalf("body decode: %v", err)
	}
	if body["name"] != "林晚" {
		t.Fatalf("unexpected body: %v", body)
	}
	// Physical layout: one entity directory, one file per version.
	path := filepath.Join(s.Root, "series", testSeries, "entities", "characters", "chr_linwan", "versions", "v001.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected per-version file: %v", err)
	}
	manifest := filepath.Join(s.Root, "manifests", testSeries, "production.character", "chr_linwan", "v001", "manifest.json")
	if _, err := os.Stat(manifest); err != nil {
		t.Fatalf("expected manifest file: %v", err)
	}
}

func TestManifestPathSeparatesKindsSharingArtifactID(t *testing.T) {
	s := newTestStore(t)
	mustWrite(t, s, mustEnvelope(t, "production.character", "shared_id", "v001", characterBody(), nil))
	mustWrite(t, s, mustEnvelope(t, "production.prop", "shared_id", "v001", map[string]any{"name": "折扇"}, nil))
}

func TestImmutableVersionRejectsRewrite(t *testing.T) {
	s := newTestStore(t)
	e := mustEnvelope(t, "production.character", "chr_a", "v001", characterBody(), nil)
	mustWrite(t, s, e)

	// Even identical content must not overwrite an existing version file.
	if _, err := s.Write(testSeries, e); err == nil || !strings.Contains(err.Error(), "immutable artifact exists") {
		t.Fatalf("expected immutable rejection, got %v", err)
	}
	// Different content under the same version is also rejected.
	e2 := mustEnvelope(t, "production.character", "chr_a", "v001", characterBody(), nil)
	e2.Body = json.RawMessage(`{"scope":"series","name":"改名","look_refs":[]}`)
	hash, err := HashEnvelope(*e2)
	if err != nil {
		t.Fatal(err)
	}
	e2.ContentHash = hash
	if _, err := s.Write(testSeries, e2); err == nil {
		t.Fatalf("expected rewrite rejection")
	}
}

func TestLoadDetectsTampering(t *testing.T) {
	s := newTestStore(t)
	e := mustEnvelope(t, "production.character", "chr_tamper", "v001", characterBody(), nil)
	ref := mustWrite(t, s, e)

	path := filepath.Join(s.Root, "series", testSeries, "entities", "characters", "chr_tamper", "versions", "v001.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw), "林晚", "篡改", 1)
	if err := os.WriteFile(path, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(ref); err == nil || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("expected tamper detection, got %v", err)
	}
}

func TestLoadRejectsWrongRefHash(t *testing.T) {
	s := newTestStore(t)
	e := mustEnvelope(t, "production.character", "chr_wrong", "v001", characterBody(), nil)
	ref := mustWrite(t, s, e)
	ref.Hash = "sha256:" + strings.Repeat("0", 64)
	if _, err := s.Load(ref); err == nil {
		t.Fatalf("expected wrong-hash rejection")
	}
}

func TestSchemaEnforcement(t *testing.T) {
	// Unknown kind.
	if _, err := NewEnvelope("production.unknown", "x", "v001", map[string]any{"a": 1}, nil, nil, Producer{}); err == nil {
		t.Fatalf("expected unknown kind rejection")
	}
	// Forbidden field (embedding a look object inside a character is illegal).
	body := characterBody()
	body["looks"] = []map[string]any{{"label": "embedded"}}
	if _, err := NewEnvelope("production.character", "chr_embed", "v001", body, nil, nil, Producer{}); err == nil || !strings.Contains(err.Error(), "forbidden field") {
		t.Fatalf("expected forbidden field rejection, got %v", err)
	}
	// Missing required field.
	if _, err := NewEnvelope("production.character", "chr_missing", "v001", map[string]any{"name": "x"}, nil, nil, Producer{}); err == nil || !strings.Contains(err.Error(), "requires") {
		t.Fatalf("expected required field rejection, got %v", err)
	}
	// Null required value.
	if _, err := NewEnvelope("production.character_look", "look_null", "v001", map[string]any{"character_ref": nil, "label": "x"}, nil, nil, Producer{}); err == nil {
		t.Fatalf("expected null required rejection")
	}
}

func TestInvalidIdentifiersAndVersions(t *testing.T) {
	s := newTestStore(t)
	for _, id := range []string{"../evil", "a/b", "..", ".hidden", ""} {
		if _, err := s.entityRoot(testSeries, "production.character", id); err == nil {
			t.Fatalf("expected invalid artifact id rejection: %q", id)
		}
		if _, err := s.entityRoot(id, "production.character", "chr_ok"); err == nil {
			t.Fatalf("expected invalid series id rejection: %q", id)
		}
	}
	for _, version := range []string{"v1", "v01", "1", "v001/../v002", "latest"} {
		if _, err := NewEnvelope("production.character", "chr_v", version, characterBody(), nil, nil, Producer{}); err == nil {
			t.Fatalf("expected invalid version rejection: %q", version)
		}
	}
}

func TestSymlinkEscapeRejected(t *testing.T) {
	s := newTestStore(t)
	outside := t.TempDir()
	seriesDir := filepath.Join(s.Root, "series")
	if err := os.MkdirAll(seriesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(seriesDir, testSeries)); err != nil {
		t.Fatal(err)
	}
	e := mustEnvelope(t, "production.character", "chr_symlink", "v001", characterBody(), nil)
	if _, err := s.Write(testSeries, e); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "entities")); !os.IsNotExist(err) {
		t.Fatalf("nothing may be written outside the store")
	}
}

func TestPublishCurrentAndConflict(t *testing.T) {
	s := newTestStore(t)
	v1 := mustWrite(t, s, mustEnvelope(t, "production.character", "chr_pub", "v001", characterBody(), nil))
	v2 := mustWrite(t, s, mustEnvelope(t, "production.character", "chr_pub", "v002", characterBody(), nil))

	// Publishing without a written file must fail.
	fake := v1
	fake.Version = "v999"
	if err := s.Publish(fake, ""); err == nil {
		t.Fatalf("expected unpublished version rejection")
	}
	// First publish requires empty expected hash.
	if err := s.Publish(v1, v2.Hash); err == nil {
		t.Fatalf("expected first-publish conflict")
	}
	if err := s.Publish(v1, ""); err != nil {
		t.Fatalf("first publish: %v", err)
	}
	current, err := s.Current(testSeries, "production.character", "chr_pub")
	if err != nil || current != v1 {
		t.Fatalf("Current after v1: %v %+v", err, current)
	}
	// Stale expected hash conflicts.
	if err := s.Publish(v2, ""); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected publish conflict, got %v", err)
	}
	if err := s.Publish(v2, v1.Hash); err != nil {
		t.Fatalf("publish v2: %v", err)
	}
	current, err = s.Current(testSeries, "production.character", "chr_pub")
	if err != nil || current != v2 {
		t.Fatalf("Current after v2: %v %+v", err, current)
	}
	// v001 remains loadable: publication never mutates history.
	if _, err := s.Load(v1); err != nil {
		t.Fatalf("v001 must stay immutable and readable: %v", err)
	}
	// Journal records both publications.
	journal, err := os.ReadFile(filepath.Join(s.Root, "index", "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(journal), `"action":"publish"`) != 2 {
		t.Fatalf("expected 2 journal entries: %s", journal)
	}
}

func TestResolveClosure(t *testing.T) {
	s := newTestStore(t)
	// Look references its character; character references the look. Hashes make
	// this a DAG across versions: look v001 -> character v001 (no look refs),
	// character v002 -> look v001.
	charV1 := mustWrite(t, s, mustEnvelope(t, "production.character", "chr_closure", "v001", characterBody(), nil))
	lookV1 := mustWrite(t, s, mustEnvelope(t, "production.character_look", "look_daily", "v001", lookBody(charV1), nil))
	charV2 := mustWrite(t, s, mustEnvelope(t, "production.character", "chr_closure", "v002", characterBody(lookV1), nil))

	closure, err := s.ResolveClosure([]Ref{charV2})
	if err != nil {
		t.Fatalf("ResolveClosure: %v", err)
	}
	if len(closure) != 3 {
		t.Fatalf("expected 3 envelopes in closure, got %d", len(closure))
	}
	// Missing child fails loud.
	broken := mustWrite(t, s, mustEnvelope(t, "production.character", "chr_broken", "v001", characterBody(Ref{Kind: "production.character_look", SeriesID: testSeries, ArtifactID: "look_missing", Version: "v001", Hash: lookV1.Hash}), nil))
	if _, err := s.ResolveClosure([]Ref{broken}); err == nil {
		t.Fatalf("expected missing closure member rejection")
	}
}

func TestResolveClosureRejectsCrossSeries(t *testing.T) {
	s := newTestStore(t)
	foreign := mustEnvelope(t, "production.character", "chr_foreign", "v001", characterBody(), nil)
	if _, err := s.Write("ser_other", foreign); err != nil {
		t.Fatal(err)
	}
	foreignRef := foreign.Ref("ser_other")
	local := mustWrite(t, s, mustEnvelope(t, "production.character_look", "look_cross", "v001", lookBody(foreignRef), nil))
	if _, err := s.ResolveClosure([]Ref{local}); err == nil || !strings.Contains(err.Error(), "cross-series") {
		t.Fatalf("expected cross-series rejection, got %v", err)
	}
}

func TestCanonicalHashStableAcrossKeyOrder(t *testing.T) {
	a, err := NewRawEnvelope("production.character", "chr_canon", "v001", json.RawMessage(`{"name":"甲","scope":"series","look_refs":[]}`), nil, nil, Producer{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewRawEnvelope("production.character", "chr_canon", "v001", json.RawMessage(`{"look_refs":[],"scope":"series","name":"甲"}`), nil, nil, Producer{})
	if err != nil {
		t.Fatal(err)
	}
	if a.ContentHash != b.ContentHash {
		t.Fatalf("canonical hash must ignore key order: %s vs %s", a.ContentHash, b.ContentHash)
	}
}

func TestHashExcludesMutableMetadata(t *testing.T) {
	e := mustEnvelope(t, "production.character", "chr_meta", "v001", characterBody(), nil)
	mutated := *e
	mutated.CreatedAt = "2030-01-01T00:00:00Z"
	hash, err := HashEnvelope(mutated)
	if err != nil {
		t.Fatal(err)
	}
	if hash != e.ContentHash {
		t.Fatalf("created_at must not affect content hash")
	}
}

func TestRegisterKind(t *testing.T) {
	k := Kind{Name: "test.custom_kind", Collection: "custom-things", Fields: []string{"value"}, Required: []string{"value"}}
	if err := RegisterKind(k); err != nil {
		t.Fatalf("RegisterKind: %v", err)
	}
	if err := RegisterKind(k); err == nil {
		t.Fatalf("duplicate registration must fail")
	}
	s := newTestStore(t)
	e := mustEnvelope(t, "test.custom_kind", "cus_1", "v001", map[string]any{"value": "ok"}, nil)
	ref := mustWrite(t, s, e)
	if _, err := s.Load(ref); err != nil {
		t.Fatalf("custom kind round trip: %v", err)
	}
}

func TestWriteTextImmutable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packet.txt")
	if err := WriteText(path, []byte("prompt v1")); err != nil {
		t.Fatal(err)
	}
	if err := WriteText(path, []byte("prompt v2")); err == nil {
		t.Fatalf("text artifacts must be immutable")
	}
	if err := WriteText(filepath.Join(dir, "empty.txt"), nil); err == nil {
		t.Fatalf("empty text must be rejected")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "prompt v1" {
		t.Fatalf("original content must survive: %q %v", raw, err)
	}
}
