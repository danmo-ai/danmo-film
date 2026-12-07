package httpapi

import "testing"

// Gate 2 approval must persist the projected storyboard without dropping media
// fields the client already attached to a shot with the same stable ID.
func TestMergeEpisodeShotsKeepsMediaAndLocksFacts(t *testing.T) {
	existing := []any{
		map[string]any{
			"id": "S001_SH01", "duration_sec": float64(4), "status": "generated",
			"keyframe_url": "/assets/fas_key.png", "clip_url": "/assets/fas_clip.mp4",
		},
		map[string]any{"id": "extra_shot", "duration_sec": float64(2), "status": "draft"},
	}
	projected := []map[string]any{
		{"id": "S001_SH01", "duration_sec": float64(8), "visual_prompt": "locked prompt"},
		{"id": "S001_SH02", "duration_sec": float64(6), "visual_prompt": "second"},
	}
	merged := mergeEpisodeShots(existing, projected)
	if len(merged) != 2 {
		t.Fatalf("expected the locked 2-shot cut, got %d: %#v", len(merged), merged)
	}
	first := merged[0].(map[string]any)
	if first["duration_sec"] != float64(8) || first["visual_prompt"] != "locked prompt" {
		t.Fatalf("locked Gate 2 facts must win: %#v", first)
	}
	if first["keyframe_url"] != "/assets/fas_key.png" || first["clip_url"] != "/assets/fas_clip.mp4" || first["status"] != "generated" {
		t.Fatalf("media fields must survive projection: %#v", first)
	}
	for _, row := range merged {
		if row.(map[string]any)["id"] == "extra_shot" {
			t.Fatalf("draft shots from an older cut must not survive Gate 2: %#v", merged)
		}
	}
}
