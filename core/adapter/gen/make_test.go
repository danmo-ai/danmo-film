package gen

import (
	"encoding/json"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func TestMakeEditBodyTranslatesSingleReferenceI2I(t *testing.T) {
	body := map[string]any{
		"model":               "z-image-turbo",
		"prompt":              "three quarter view",
		"reference_asset_ids": []any{"ast_front"},
		"negative_prompt":     "blurry",
		"size":                "768x1280",
	}
	normalized, req, err := NormalizeImageBody(body)
	if err != nil {
		t.Fatal(err)
	}
	if req.Mode != port.ImageModeI2I {
		t.Fatalf("mode=%q want i2i", req.Mode)
	}
	out := makeEditBody(normalized, req)
	if strVal(out["operation"]) != "rewrite" {
		t.Fatalf("operation=%q", out["operation"])
	}
	if strVal(out["source_asset_id"]) != "ast_front" {
		t.Fatalf("source_asset_id=%q", out["source_asset_id"])
	}
	if _, has := out["reference_asset_ids"]; has {
		t.Fatal("single reference must move to source_asset_id")
	}
}

func TestMakeEditBodyKeepsMultiReferenceForLoudFailure(t *testing.T) {
	body := map[string]any{
		"model":               "z-image-turbo",
		"prompt":              "portrait",
		"reference_asset_ids": []any{"ast_front", "ast_side"},
	}
	normalized, req, err := NormalizeImageBody(body)
	if err != nil {
		t.Fatal(err)
	}
	out := makeEditBody(normalized, req)
	if _, has := out["reference_asset_ids"]; !has {
		t.Fatal("multi reference must stay for Make to reject it")
	}
	if strVal(out["source_asset_id"]) != "" {
		t.Fatal("multi reference must not invent a source")
	}
}

func TestParseMakeModelsPayloadMap(t *testing.T) {
	// Make GET /api/models?installed=true&media=video returns only matching installed models.
	raw := []byte(`{
		"models": {
			"wan2.2-t2v": {
				"media": "video",
				"family": "wan",
				"installed": true,
				"name": {"zh": "万相 2.2", "en": "Wan 2.2"}
			}
		}
	}`)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	items, err := parseMakeModelsPayload(m, raw, "video")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	if strVal(items[0]["id"]) != "wan2.2-t2v" {
		t.Fatalf("id=%q", items[0]["id"])
	}
	if strVal(items[0]["label"]) != "万相 2.2" {
		t.Fatalf("label=%q", items[0]["label"])
	}
	if strVal(items[0]["media"]) != "video" {
		t.Fatalf("media=%q", items[0]["media"])
	}
}
