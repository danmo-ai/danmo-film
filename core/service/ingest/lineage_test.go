package ingest

import "testing"

func TestTaskMediaKindInfersFromNeutralTaskSignals(t *testing.T) {
	tests := []struct {
		name     string
		task     map[string]any
		fallback string
		want     string
	}{
		{
			name: "explicit media wins",
			task: map[string]any{"media": "image", "action": "video.create"},
			want: "image",
		},
		{
			name: "sse result action image create",
			task: map[string]any{"action": "image.create", "asset_ids": []any{"ast_1"}},
			want: "image",
		},
		{
			name: "task kind image generation",
			task: map[string]any{"kind": "image.generation"},
			want: "image",
		},
		{
			name: "audio task kind",
			task: map[string]any{"kind": "audio.generation"},
			want: "audio",
		},
		{
			name: "output extension evidence",
			task: map[string]any{"output_paths": []any{"/tmp/a.png"}},
			want: "image",
		},
		{
			name:     "unknown keeps caller fallback",
			task:     map[string]any{"status": "completed"},
			fallback: "video",
			want:     "video",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := TaskMediaKind(test.task, test.fallback); got != test.want {
				t.Fatalf("kind=%q want %q", got, test.want)
			}
		})
	}
}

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
