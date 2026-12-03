package ingest

import "testing"

func TestLineageMetadataFromTask(t *testing.T) {
	task := map[string]any{
		"id":    "task_1",
		"model": "seedance",
		"metadata": map[string]any{
			"long_video_shot_id": "s1",
		},
		"request": map[string]any{
			"model":          "seedance",
			"profile_id":     "volc",
			"prompt":         "walk",
			"duration":       5.0,
			"film_protocol":  "volcengine",
			"generate_audio": true,
			"secret":         "drop-me",
		},
	}
	meta := lineageMetadataFromTask(task)
	if meta == nil {
		t.Fatal("expected metadata")
	}
	if meta["long_video_shot_id"] != "s1" {
		t.Fatalf("shot id missing: %v", meta)
	}
	req, ok := meta["source_request"].(map[string]any)
	if !ok {
		t.Fatalf("source_request missing: %v", meta)
	}
	if req["prompt"] != "walk" || req["film_protocol"] != "volcengine" {
		t.Fatalf("lineage incomplete: %v", req)
	}
	if _, has := req["secret"]; has {
		t.Fatal("unexpected keys must not leak into lineage")
	}
}
