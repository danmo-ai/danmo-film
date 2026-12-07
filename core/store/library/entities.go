package library

import (
	"path/filepath"
	"strings"
)

// loadSeriesEntities projects the series-scope entity files into the legacy
// roster shape the existing UI consumes. Entity files remain the source of truth.
func loadSeriesEntities(seriesID, libraryRoot string) ([]any, []any, []any) {
	base := filepath.Join(libraryRoot, "series", seriesID, "entities")
	characters := []any{}
	scenes := []any{}
	props := []any{}
	charPaths, _ := filepath.Glob(filepath.Join(base, "characters", "*.json"))
	for _, path := range charPaths {
		body, id, ok := readEntityBody(path)
		if !ok || entityScope(body) != "series" {
			continue
		}
		looks := []any{}
		for _, lm := range mapsOf(body["look_refs"]) {
			lookID := text(lm["artifact_id"])
			if lookID == "" {
				continue
			}
			lookBody, _, ok := readEntityBody(filepath.Join(base, "character-looks", lookID+".json"))
			if !ok || !seriesLookVisible(lookBody, "series") {
				continue
			}
			look := map[string]any{"id": lookID, "label": text(lookBody["label"]), "body": firstText(lookBody["visual_prompt"], lookBody["body"])}
			copyKeys(look, lookBody, "vision_description", "wardrobe_ref_asset_id", "lora_id", "reference_asset_id")
			looks = append(looks, look)
		}
		char := map[string]any{"id": id, "name": text(body["name"]), "looks": looks}
		copyKeys(char, body, "role", "aliases", "age_range", "gender_presentation", "identity_baseline", "visual_identity", "voice_manner", "voice_id", "voice_model_ref", "voice_vendor_id", "voice_timbre", "voice_label", "voice_preset_id", "voice_description", "voice_sample_asset_id", "voice_sample_text", "voice_sample_duration_sec", "performance_notes", "identity_sheet", "asset_status")
		char["default_look_id"] = refID(body["default_look_ref"])
		characters = append(characters, char)
	}
	locPaths, _ := filepath.Glob(filepath.Join(base, "locations", "*.json"))
	for _, path := range locPaths {
		body, id, ok := readEntityBody(path)
		if !ok || entityScope(body) != "series" {
			continue
		}
		looks := []any{}
		for _, lm := range mapsOf(body["look_refs"]) {
			lookID := text(lm["artifact_id"])
			if lookID == "" {
				continue
			}
			lookBody, _, ok := readEntityBody(filepath.Join(base, "location-looks", lookID+".json"))
			if !ok || !seriesLookVisible(lookBody, "series") {
				continue
			}
			look := map[string]any{"id": lookID, "label": text(lookBody["label"]), "body": sceneLookBody(lookBody)}
			copyKeys(look, lookBody, "vision_description", "reference_asset_id", "atmosphere", "base_lighting", "spatial_anchors")
			if fixed := lookBody["fixed_prop_refs"]; fixed != nil {
				look["fixed_props"] = fixed
			}
			looks = append(looks, look)
		}
		scene := map[string]any{"id": id, "name": text(body["name"]), "looks": looks}
		copyKeys(scene, body, "spatial_layout_json", "grounding_panorama_asset_id", "grounding_depth_asset_id", "time_of_day", "weather")
		scene["default_look_id"] = refID(body["default_look_ref"])
		scenes = append(scenes, scene)
	}
	propPaths, _ := filepath.Glob(filepath.Join(base, "props", "*.json"))
	for _, path := range propPaths {
		body, id, ok := readEntityBody(path)
		if !ok || entityScope(body) != "series" {
			continue
		}
		prop := map[string]any{"id": id, "name": text(body["name"])}
		copyKeys(prop, body, "description", "category", "scope", "reference_asset_id", "holder_character_id", "scene_ids")
		props = append(props, prop)
	}
	return characters, scenes, props
}

// saveSeriesEntities writes the legacy roster arrays back to entity files.
func saveSeriesEntities(seriesID, libraryRoot string, state map[string]any) error {
	base := filepath.Join(libraryRoot, "series", seriesID, "entities")
	if raw, ok := state["characters"].([]any); ok {
		for _, item := range raw {
			char, _ := item.(map[string]any)
			if char == nil {
				continue
			}
			if err := saveCharacter(base, char); err != nil {
				return err
			}
		}
	}
	if raw, ok := state["scenes"].([]any); ok {
		for _, item := range raw {
			scene, _ := item.(map[string]any)
			if scene == nil {
				continue
			}
			if err := saveLocation(base, scene); err != nil {
				return err
			}
		}
	}
	if raw, ok := state["props"].([]any); ok {
		for _, item := range raw {
			prop, _ := item.(map[string]any)
			if prop == nil {
				continue
			}
			id := text(prop["id"])
			if id == "" {
				id = newID("prp_", 6)
			}
			body := existingBody(filepath.Join(base, "props", id+".json"))
			body["scope"], body["owner_episode_id"] = "series", ""
			copyKeys(body, prop, "name", "description", "category", "reference_asset_id", "holder_character_id", "scene_ids")
			if text(body["name"]) == "" {
				continue
			}
			if err := writeEntity(filepath.Join(base, "props", id+".json"), "production.prop", id, body); err != nil {
				return err
			}
		}
	}
	return nil
}

func saveCharacter(base string, char map[string]any) error {
	id := text(char["id"])
	if id == "" {
		id = newID("chr_", 6)
	}
	body := existingBody(filepath.Join(base, "characters", id+".json"))
	body["scope"], body["owner_episode_id"] = "series", ""
	copyKeys(body, char, "name", "aliases", "role", "age_range", "gender_presentation", "identity_baseline", "visual_identity", "voice_manner", "voice_id", "voice_model_ref", "voice_vendor_id", "voice_timbre", "voice_label", "voice_preset_id", "voice_description", "voice_sample_asset_id", "voice_sample_text", "voice_sample_duration_sec", "performance_notes", "identity_sheet", "asset_status")
	if text(body["name"]) == "" {
		return nil
	}
	lookRefs := []any{}
	if looks, ok := char["looks"].([]any); ok {
		for _, item := range looks {
			look, _ := item.(map[string]any)
			if look == nil {
				continue
			}
			lookID := text(look["id"])
			if lookID == "" {
				lookID = newID("clk_", 6)
			}
			lookBody := existingBody(filepath.Join(base, "character-looks", lookID+".json"))
			lookBody["character_ref"] = map[string]any{"kind": "production.character", "series_id": seriesIDFromBase(base), "artifact_id": id}
			lookBody["scope"], lookBody["owner_episode_id"] = "series", ""
			copyKeys(lookBody, look, "label", "body", "vision_description", "wardrobe_ref_asset_id", "lora_id", "reference_asset_id")
			if b := text(look["body"]); b != "" && text(lookBody["visual_prompt"]) == "" {
				lookBody["visual_prompt"] = b
			}
			if err := writeEntity(filepath.Join(base, "character-looks", lookID+".json"), "production.character_look", lookID, lookBody); err != nil {
				return err
			}
			lookRefs = append(lookRefs, map[string]any{"kind": "production.character_look", "series_id": seriesIDFromBase(base), "artifact_id": lookID})
		}
	}
	body["look_refs"] = lookRefs
	defaultID := text(char["default_look_id"])
	if defaultID == "" && len(lookRefs) > 0 {
		defaultID = refID(lookRefs[0])
	}
	if defaultID != "" {
		body["default_look_ref"] = map[string]any{"kind": "production.character_look", "series_id": seriesIDFromBase(base), "artifact_id": defaultID}
	}
	return writeEntity(filepath.Join(base, "characters", id+".json"), "production.character", id, body)
}

func saveLocation(base string, scene map[string]any) error {
	id := text(scene["id"])
	if id == "" {
		id = newID("loc_", 6)
	}
	body := existingBody(filepath.Join(base, "locations", id+".json"))
	body["scope"], body["owner_episode_id"] = "series", ""
	copyKeys(body, scene, "name", "aliases", "spatial_layout_json", "grounding_panorama_asset_id", "grounding_depth_asset_id", "time_of_day", "weather")
	if text(body["name"]) == "" {
		return nil
	}
	lookRefs := []any{}
	if looks, ok := scene["looks"].([]any); ok {
		for _, item := range looks {
			look, _ := item.(map[string]any)
			if look == nil {
				continue
			}
			lookID := text(look["id"])
			if lookID == "" {
				lookID = newID("llk_", 6)
			}
			lookBody := existingBody(filepath.Join(base, "location-looks", lookID+".json"))
			lookBody["location_ref"] = map[string]any{"kind": "production.location", "series_id": seriesIDFromBase(base), "artifact_id": id}
			lookBody["scope"], lookBody["owner_episode_id"] = "series", ""
			copyKeys(lookBody, look, "label", "body", "vision_description", "reference_asset_id", "atmosphere", "base_lighting", "spatial_anchors")
			if fixed := look["fixed_props"]; fixed != nil {
				lookBody["fixed_prop_refs"] = fixed
			}
			if err := writeEntity(filepath.Join(base, "location-looks", lookID+".json"), "production.location_look", lookID, lookBody); err != nil {
				return err
			}
			lookRefs = append(lookRefs, map[string]any{"kind": "production.location_look", "series_id": seriesIDFromBase(base), "artifact_id": lookID})
		}
	}
	body["look_refs"] = lookRefs
	defaultID := text(scene["default_look_id"])
	if defaultID == "" && len(lookRefs) > 0 {
		defaultID = refID(lookRefs[0])
	}
	if defaultID != "" {
		body["default_look_ref"] = map[string]any{"kind": "production.location_look", "series_id": seriesIDFromBase(base), "artifact_id": defaultID}
	}
	return writeEntity(filepath.Join(base, "locations", id+".json"), "production.location", id, body)
}

func readEntityBody(path string) (map[string]any, string, bool) {
	var envelope struct {
		ArtifactID string         `json:"artifact_id"`
		Body       map[string]any `json:"body"`
	}
	if readJSON(path, &envelope) != nil || envelope.ArtifactID == "" || envelope.Body == nil {
		return nil, "", false
	}
	return envelope.Body, envelope.ArtifactID, true
}

func existingBody(path string) map[string]any {
	if body, _, ok := readEntityBody(path); ok {
		return body
	}
	return map[string]any{}
}

func writeEntity(path, kind, id string, body map[string]any) error {
	return writeJSON(path, map[string]any{
		"kind": kind, "artifact_id": id, "producer": map[string]any{},
		"created_at": nowLocal(), "body": body,
	})
}

func entityScope(body map[string]any) string {
	if scope := text(body["scope"]); scope != "" {
		return scope
	}
	if text(body["owner_episode_id"]) != "" {
		return "episode"
	}
	return ""
}

// seriesLookVisible keeps explicit series looks and legacy looks that predate
// the scope field; episode-scoped looks never appear in the series library.
func seriesLookVisible(body map[string]any, parentScope string) bool {
	scope := entityScope(body)
	if scope == "series" {
		return true
	}
	return scope == "" && parentScope == "series"
}

func seriesIDFromBase(base string) string {
	parts := strings.Split(filepath.ToSlash(base), "/")
	for i, part := range parts {
		if part == "series" && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return ""
}

func mapsOf(raw any) []map[string]any {
	rows, _ := raw.([]any)
	out := []map[string]any{}
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func copyKeys(dst, src map[string]any, keys ...string) {
	for _, key := range keys {
		if value, ok := src[key]; ok && value != nil {
			dst[key] = value
		}
	}
}

// sceneLookBody returns the human scene description. The rendering prompt is
// generated from structured fields on demand and is never stored here.
func sceneLookBody(lookBody map[string]any) string {
	return strings.TrimSpace(text(lookBody["body"]))
}

func firstText(values ...any) string {
	for _, value := range values {
		if s := text(value); s != "" {
			return s
		}
	}
	return ""
}

func refID(raw any) string {
	m, _ := raw.(map[string]any)
	return text(m["artifact_id"])
}
