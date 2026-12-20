package httpapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func TestUploadAssetAcceptsPrevizMetadata(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("DANMO_FILM_WORKSPACE", workspace)
	db, err := sqlite.Open(filepath.Join(workspace, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assets := sqlite.NewAssetStore(db, filepath.Join(workspace, "assets"))
	router := NewRouter(&App{Assets: assets})
	metadata := map[string]any{
		"previz_source_hash": "sha256:source",
		"previz_world_hash":  "sha256:world",
		"previz_cut_count":   1,
	}
	rawMetadata, _ := json.Marshal(metadata)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("file", "SG_S001_01.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("fixture mp4")); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("kind", "video"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("metadata", string(rawMetadata)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/assets", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", response.Code, response.Body.String())
	}
	var uploaded map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}
	asset, err := assets.Get(uploaded["id"].(string))
	if err != nil || asset == nil {
		t.Fatal(err)
	}
	if asset.Metadata["previz_source_hash"] != "sha256:source" || asset.Metadata["previz_world_hash"] != "sha256:world" || asset.Metadata["previz_cut_count"] != float64(1) {
		t.Fatalf("previz metadata was not preserved: %+v", asset.Metadata)
	}
	if asset.Metadata["filename"] != "SG_S001_01.mp4" {
		t.Fatalf("filename must still be recorded: %+v", asset.Metadata)
	}
}
