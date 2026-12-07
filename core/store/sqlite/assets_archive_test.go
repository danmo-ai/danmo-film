package sqlite

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func TestArchiveMovesAssetFilesAndRemovesIndexRow(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := NewAssetStore(db, filepath.Join(dir, "assets"))
	src := filepath.Join(dir, "frame.png")
	if err := os.WriteFile(src, []byte("reference-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err := store.CreateFromFile(src, port.CreateAssetOpts{Kind: "image", MimeType: "image/png", SourceProvider: "test"})
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "history", "assets")
	archived, err := store.Archive(asset.ID, dest)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(archived)
	if err != nil {
		t.Fatalf("archived file missing: %v", err)
	}
	if string(raw) != "reference-bytes" {
		t.Fatalf("archived bytes = %q", raw)
	}
	if _, err := os.Stat(asset.FilePath); !os.IsNotExist(err) {
		t.Fatalf("live asset file must be moved, stat err = %v", err)
	}
	row, err := store.Get(asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row != nil {
		t.Fatalf("index row must be removed, got %#v", row)
	}
}
