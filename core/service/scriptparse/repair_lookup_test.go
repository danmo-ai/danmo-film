package scriptparse

import "testing"

// A repair patch rooted at the whole shot_list must still resolve an indexed
// nested target field, so the auto-repair loop can apply spatial fixes instead
// of rejecting the patch for "no field_paths".
func TestLookupPatchValueDescendsFromCollectionRoot(t *testing.T) {
	patch := map[string]any{
		"shot_list": []any{
			map[string]any{"spatial_intent": map[string]any{"lens_mm": 24}},
			map[string]any{"spatial_intent": map[string]any{"lens_mm": 35}},
		},
	}
	v, ok := lookupPatchValue(patch, "shot_list[0].spatial_intent", "shot", "")
	if !ok {
		t.Fatal("patch rooted at shot_list must resolve shot_list[0].spatial_intent")
	}
	m, _ := v.(map[string]any)
	if m["lens_mm"] != 24 {
		t.Fatalf("wrong descended value: %+v", v)
	}
	if _, ok := lookupPatchValue(patch, "shot_list[1].spatial_intent.lens_mm", "shot", ""); !ok {
		t.Fatal("deeper leaf under indexed collection must resolve")
	}
}

func TestLookupPatchValueAcceptsFlatDottedKey(t *testing.T) {
	patch := map[string]any{
		"shot_list[6].spatial_intent": map[string]any{"lens_mm": 24},
	}
	v, ok := lookupPatchValue(patch, "shot_list[6].spatial_intent", "shot", "")
	if !ok {
		t.Fatal("flat dotted key must resolve")
	}
	if m, _ := v.(map[string]any); m["lens_mm"] != 24 {
		t.Fatalf("wrong value: %+v", v)
	}
}
