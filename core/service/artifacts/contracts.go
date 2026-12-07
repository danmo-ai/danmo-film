package artifacts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
)

// Kind describes both the body contract and its physical per-entity directory.
type Kind struct {
	Name       string
	Collection string
	Fields     []string
	Required   []string
	References []string
}

var kinds = map[string]Kind{
	"production.character":          {Name: "production.character", Collection: "characters", Fields: []string{"scope", "owner_episode_id", "name", "aliases", "role", "age_range", "gender_presentation", "identity_baseline", "visual_identity", "performance_notes", "voice_manner", "voice_id", "voice_model_ref", "voice_vendor_id", "voice_timbre", "voice_label", "voice_preset_id", "voice_description", "voice_sample_asset_id", "voice_sample_text", "voice_sample_duration_sec", "identity_sheet", "asset_status", "voice_ref", "look_refs", "default_look_ref", "source_basis", "evidence_refs", "decision", "existing_entity_ref"}, Required: []string{"scope", "name", "look_refs"}, References: []string{"voice_ref", "look_refs", "default_look_ref"}},
	"production.character_look":     {Name: "production.character_look", Collection: "character-looks", Fields: []string{"character_ref", "label", "scope", "owner_episode_id", "valid_scene_range", "hair", "wardrobe", "accessories", "makeup", "state_modifiers", "visual_prompt", "negative_prompt", "reference_bindings", "master_asset_ref", "identity_sheet_ref", "reference_asset_id", "vision_description", "wardrobe_ref_asset_id", "lora_id", "source_basis", "evidence_refs"}, Required: []string{"character_ref", "label"}, References: []string{"character_ref"}},
	"production.location":           {Name: "production.location", Collection: "locations", Fields: []string{"name", "aliases", "scope", "owner_episode_id", "look_refs", "default_look_ref", "source_basis", "spatial_layout_json", "grounding_panorama_asset_id", "grounding_depth_asset_id", "time_of_day", "weather"}, Required: []string{"name", "scope", "look_refs"}, References: []string{"look_refs", "default_look_ref"}},
	"production.location_look":      {Name: "production.location_look", Collection: "location-looks", Fields: []string{"location_ref", "label", "scope", "owner_episode_id", "layout", "atmosphere", "base_lighting", "fixed_prop_refs", "spatial_anchors", "body", "negative_prompt", "master_asset_ref", "reference_asset_id", "vision_description"}, Required: []string{"location_ref", "label"}, References: []string{"location_ref", "fixed_prop_refs"}},
	"production.prop":               {Name: "production.prop", Collection: "props", Fields: []string{"name", "category", "description", "scope", "owner_episode_id", "holder_history_ref", "state_schema", "source_basis", "reference_asset_ref", "scene_ids", "reference_asset_id", "holder_character_id"}, Required: []string{"name"}},
	"production.voice":              {Name: "production.voice", Collection: "voices", Fields: []string{"provider_profile_ref", "model_id", "vendor_voice_id", "locale", "timbre", "performance_defaults", "consent_or_source_note"}, Required: []string{"model_id"}},
	"production.audio_segment":      {Name: "production.audio_segment", Collection: "audio-segments", Fields: []string{"kind", "speaker_ref", "text", "start_sec", "end_sec", "performance", "voice_ref", "generation_prompt", "take_refs", "selected_take_ref"}, Required: []string{"kind", "start_sec", "end_sec"}},
	"novel.event":                   {Name: "novel.event", Collection: "events", Fields: []string{"chapter_ref", "evidence", "event", "conflict", "information_gain", "turn", "hook_value", "character_refs", "location_text", "timeline_position", "adaptation_recommendation", "visual_potential", "estimated_drama_cost"}, Required: []string{"chapter_ref", "event"}, References: []string{"chapter_ref"}},
	"novel.source":                  {Name: "novel.source", Collection: "sources", Fields: []string{"title", "author_note", "text_hash", "chapter_order", "chapter_refs", "import_kind", "locale"}, Required: []string{"title", "text_hash", "chapter_refs"}, References: []string{"chapter_refs"}},
	"novel.chapter":                 {Name: "novel.chapter", Collection: "chapters", Fields: []string{"source_ref", "order", "title", "text_hash", "char_count", "paragraph_refs", "boundary_note"}, Required: []string{"order", "title", "text_hash"}, References: []string{"source_ref", "paragraph_refs"}},
	"novel.paragraph":               {Name: "novel.paragraph", Collection: "paragraphs", Fields: []string{"chapter_ref", "index", "text", "start_line", "end_line"}, Required: []string{"index", "text"}},
	"novel.bible":                   {Name: "novel.bible", Collection: "bibles", Fields: []string{"source_ref", "facts", "characters", "relationships", "timeline", "hooks", "ambiguities", "adaptation_notes", "event_refs", "coverage"}, Required: []string{"source_ref", "facts"}, References: []string{"event_refs"}},
	"novel.plan":                    {Name: "novel.plan", Collection: "plans", Fields: []string{"source_ref", "bible_ref", "config", "episode_count", "allocations", "outline_refs", "budget", "review_notes"}, Required: []string{"bible_ref", "config", "allocations"}, References: []string{"bible_ref", "outline_refs"}},
	"novel.outline_episode":         {Name: "novel.outline_episode", Collection: "outline-episodes", Fields: []string{"plan_ref", "episode_number", "title", "logline", "conflict", "hook", "entry_state", "exit_state", "event_allocations", "must_keep", "excluded", "duration_target_sec", "scene_budget"}, Required: []string{"episode_number", "title", "logline", "event_allocations"}},
	"novel.candidate":               {Name: "novel.candidate", Collection: "candidates", Fields: []string{"outline_ref", "route", "scene_refs", "script_hash", "coverage", "review_refs", "open_blockers", "audit_run_ref"}, Required: []string{"outline_ref", "scene_refs", "script_hash"}, References: []string{"outline_ref", "scene_refs"}},
	"novel.scene":                   {Name: "novel.scene", Collection: "candidate-scenes", Fields: []string{"candidate_ref", "order", "heading", "location_text", "time_of_day", "characters", "synopsis", "dialogue", "actions", "evidence_refs", "source_event_refs"}, Required: []string{"order", "heading", "dialogue", "actions"}, References: []string{"source_event_refs"}},
	"novel.selection":               {Name: "novel.selection", Collection: "selections", Fields: []string{"plan_ref", "entries", "target_series_id", "target_season_number", "write_mode", "confirmed"}, Required: []string{"entries", "target_series_id", "target_season_number", "write_mode"}, References: []string{"plan_ref"}},
	"novel.locked_script":           {Name: "novel.locked_script", Collection: "locked-scripts", Fields: []string{"candidate_ref", "script_hash", "dependency_manifest_hash", "source_lineage", "review_approval_ref", "locked_by", "locked_at", "episode_title", "scene_refs", "previous_lock_ref", "revision_note"}, Required: []string{"script_hash", "dependency_manifest_hash", "locked_by", "locked_at"}, References: []string{"candidate_ref", "scene_refs", "previous_lock_ref"}},
	"production.shot":               {Name: "production.shot", Collection: "shots", Fields: []string{"scene_ref", "order", "source_beat_refs", "narrative_purpose", "duration_sec", "shot_size", "shot_function", "camera_angle", "camera_move", "composition", "visual_action", "start_state", "end_state", "cast_bindings", "location_ref", "location_look_ref", "prop_refs", "performance_plans", "lighting", "audio_plan_ref", "review_ref"}, Required: []string{"scene_ref", "order", "duration_sec"}, References: []string{"scene_ref", "audio_plan_ref"}},
	"production.shot_group":         {Name: "production.shot_group", Collection: "shot-groups", Fields: []string{"scene_ref", "ordered_shot_refs", "total_duration_sec", "generation_semantic", "control_mode", "continuation_frame_asset_ref", "continuation_video_asset_ref", "model_profile_ref", "capability_snapshot_hash", "shared_entity_refs", "shared_location_ref", "audio_strategy", "reference_policy", "approval_ref", "generation_package_ref"}, Required: []string{"scene_ref", "ordered_shot_refs", "total_duration_sec", "generation_semantic"}, References: []string{"scene_ref", "ordered_shot_refs", "generation_package_ref"}},
	"production.generation_package": {Name: "production.generation_package", Collection: "generation-packages", Fields: []string{"shot_group_ref", "scene_prompt", "shot_specs", "global_style", "performance_direction", "audio_direction", "reference_bindings", "provider_constraints", "input_manifest_hash"}, Required: []string{"shot_group_ref", "shot_specs", "input_manifest_hash"}, References: []string{"shot_group_ref"}},
	"media.take":                    {Name: "media.take", Collection: "takes", Fields: []string{"kind", "shot_group_ref", "attempt_ref", "asset_ref", "technical_probe", "provider_task_ref", "input_manifest_hash", "duration_sec", "width", "height", "fps", "has_audio", "has_video", "codec", "sample_rate", "lip_sync_status", "cost"}, Required: []string{"kind", "shot_group_ref", "asset_ref", "input_manifest_hash"}},
	"media.segment":                 {Name: "media.segment", Collection: "segments", Fields: []string{"shot_ref", "source_in_sec", "source_out_sec", "intended_duration", "confidence", "alignment_method", "approved_time_range"}, Required: []string{"shot_ref", "source_in_sec", "source_out_sec"}},
	"production.audio_plan":         {Name: "production.audio_plan", Collection: "audio-plans", Fields: []string{"shot_ref", "mode", "dialogue", "ambience", "ambience_asset_ref", "music_note", "voice_refs", "audio_segment_refs"}, Required: []string{"shot_ref", "mode"}},
	"production.story_global":       {Name: "production.story_global", Collection: "story-global", Fields: []string{"locked_script_ref", "story", "global_beats", "registry_ref", "source_hash", "continuity_bridge"}, Required: []string{"locked_script_ref", "story", "registry_ref"}, References: []string{"locked_script_ref", "registry_ref"}},
	"production.entity_registry":    {Name: "production.entity_registry", Collection: "entity-registry", Fields: []string{"locked_script_ref", "character_refs", "location_refs", "prop_refs", "voice_refs", "reuse_decisions"}, Required: []string{"locked_script_ref", "character_refs", "location_refs"}, References: []string{"locked_script_ref", "character_refs", "location_refs", "prop_refs", "voice_refs"}},
	"production.scene_breakdown":    {Name: "production.scene_breakdown", Collection: "scene-breakdowns", Fields: []string{"locked_script_ref", "scene_id", "heading", "breakdown", "source_start_line", "source_end_line"}, Required: []string{"locked_script_ref", "scene_id", "breakdown"}, References: []string{"locked_script_ref"}},
	"production.scene_beat":         {Name: "production.scene_beat", Collection: "scene-beats", Fields: []string{"scene_id", "order", "beat"}, Required: []string{"scene_id", "order", "beat"}},
	"production.scene_continuity":   {Name: "production.scene_continuity", Collection: "scene-continuity", Fields: []string{"scene_id", "state"}, Required: []string{"scene_id", "state"}},
	"production.story_lock":         {Name: "production.story_lock", Collection: "story-locks", Fields: []string{"locked_script_ref", "story_lock_hash", "story_global_ref", "registry_ref", "breakdown_refs", "beat_refs", "continuity_refs", "review_path", "approval_ref", "approved_by", "approved_at"}, Required: []string{"locked_script_ref", "story_lock_hash", "story_global_ref", "registry_ref", "approval_ref"}, References: []string{"locked_script_ref", "story_global_ref", "registry_ref", "breakdown_refs", "beat_refs", "continuity_refs"}},
	"production.story_baseline":     {Name: "production.story_baseline", Collection: "story-baselines", Fields: []string{"locked_script_ref", "story_lock_hash", "story_global_ref", "registry_ref", "review_path"}, Required: []string{"locked_script_ref", "story_lock_hash", "story_global_ref", "registry_ref", "review_path"}, References: []string{"locked_script_ref", "story_global_ref", "registry_ref"}},
	"production.direction_lock":     {Name: "production.direction_lock", Collection: "direction-locks", Fields: []string{"story_lock_ref", "shot_refs", "audio_plan_refs", "review_path", "episode_exit", "approval_ref", "approved_by", "approved_at"}, Required: []string{"story_lock_ref", "shot_refs", "approval_ref"}, References: []string{"story_lock_ref", "shot_refs", "audio_plan_refs"}},
	"production.reference":          {Name: "production.reference", Collection: "references", Fields: []string{"entity_ref", "role", "asset_id", "asset_kind", "decision", "note", "look_id", "source_basis"}, Required: []string{"role", "asset_kind", "decision"}},
	"production.binding":            {Name: "production.binding", Collection: "bindings", Fields: []string{"entity_ref", "reference_ref", "decision", "scene_ids", "note", "name", "description", "asset_id", "asset_kind", "role", "look_id"}, Required: []string{"decision"}, References: []string{"reference_ref"}},
	"edl.timeline":                  {Name: "edl.timeline", Collection: "timelines", Fields: []string{"production_ref", "fps", "resolution", "sample_rate", "loudness_target", "track_refs", "duration_sec", "base_render_manifest_hash"}, Required: []string{"production_ref", "track_refs"}},
	"edl.track":                     {Name: "edl.track", Collection: "tracks", Fields: []string{"kind", "order", "clip_refs", "muted", "locked"}, Required: []string{"kind", "order", "clip_refs"}},
	"edl.clip":                      {Name: "edl.clip", Collection: "clips", Fields: []string{"asset_ref", "take_ref", "source_in_sec", "source_out_sec", "timeline_start_sec", "duration_sec", "transition_in", "transition_out", "gain", "fades", "lineage_refs"}, Required: []string{"asset_ref", "duration_sec"}},
	"edl.cue":                       {Name: "edl.cue", Collection: "subtitles", Fields: []string{"dialogue_ref", "start_sec", "end_sec", "text", "speaker_ref", "style_ref"}, Required: []string{"start_sec", "end_sec", "text"}},
	// media phase publications (typed structs from core/service/edl).
	"production.episode_timeline":  {Name: "production.episode_timeline", Collection: "timelines", Fields: []string{"timeline_id", "production_ref", "fps", "width", "height", "sample_rate", "loudness_target", "duration_sec", "tracks"}, Required: []string{"timeline_id", "production_ref", "tracks"}},
	"production.render_manifest":   {Name: "production.render_manifest", Collection: "render-manifests", Fields: []string{"manifest_id", "timeline_id", "timeline_hash", "duration_sec", "fps", "width", "height", "sample_rate", "loudness_target", "ffmpeg_args", "asset_refs", "take_lineage", "segments", "output_path"}, Required: []string{"manifest_id", "timeline_id", "timeline_hash", "output_path"}},
	"production.final_review":      {Name: "production.final_review", Collection: "final-reviews", Fields: []string{"decision", "approved_by", "note", "timeline_ref", "timeline_hash", "render_manifest_ref", "render_asset_id"}, Required: []string{"decision", "timeline_ref", "render_manifest_ref"}, References: []string{"timeline_ref", "render_manifest_ref"}},
	"production.animatic_manifest": {Name: "production.animatic_manifest", Collection: "animatic-manifests", Fields: []string{"render_manifest", "timeline", "artifact_role"}, Required: []string{"render_manifest", "timeline", "artifact_role"}},
	// locked_revision incremental repair: immutable impact report per lock pair.
	"production.impact_report": {Name: "production.impact_report", Collection: "impact-reports", Fields: []string{"production_id", "episode_id", "from_lock_ref", "to_lock_ref", "story_impact", "scene_changes", "rerun_scene_ids", "reused_scene_ids", "affected_shot_ids", "invalidated_group_ids", "reusable_group_ids", "invalidated_take_ids", "reusable_take_ids", "stale_downstream", "approval_ref", "created_at"}, Required: []string{"production_id", "from_lock_ref", "to_lock_ref", "story_impact", "created_at"}, References: []string{"from_lock_ref", "to_lock_ref"}},
}

func KindFor(name string) (Kind, bool) { k, ok := kinds[name]; return k, ok }

// RegisterKind allows domain services to add the same strict per-entity contract
// without changing the storage package. Names and collections remain immutable.
func RegisterKind(k Kind) error {
	if err := validID(k.Name); err != nil {
		return err
	}
	if err := validID(k.Collection); err != nil {
		return err
	}
	if len(k.Fields) == 0 {
		return fmt.Errorf("artifact kind fields required")
	}
	if _, exists := kinds[k.Name]; exists {
		return fmt.Errorf("artifact kind already registered: %s", k.Name)
	}
	kinds[k.Name] = k
	return nil
}

func validateBody(kind string, raw json.RawMessage) error {
	k, ok := kinds[kind]
	if !ok {
		return fmt.Errorf("unsupported artifact kind %q", kind)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var body map[string]json.RawMessage
	if err := decoder.Decode(&body); err != nil {
		return fmt.Errorf("invalid %s body: %w", kind, err)
	}
	allowed := map[string]bool{}
	for _, field := range k.Fields {
		allowed[field] = true
	}
	for field := range body {
		if !allowed[field] {
			return fmt.Errorf("%s has forbidden field %q", kind, field)
		}
	}
	for _, field := range k.Required {
		value, exists := body[field]
		if !exists || string(value) == "null" || string(value) == `""` {
			return fmt.Errorf("%s requires %s", kind, field)
		}
	}
	return nil
}

func refsFromBody(raw json.RawMessage) ([]Ref, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	var result []Ref
	var walk func(any) error
	walk = func(value any) error {
		switch value := value.(type) {
		case map[string]any:
			if _, kind := value["kind"]; kind {
				_, series := value["series_id"]
				_, artifact := value["artifact_id"]
				_, version := value["version"]
				_, hash := value["hash"]
				if series && artifact && version && hash {
					raw, _ := json.Marshal(value)
					var ref Ref
					if err := json.Unmarshal(raw, &ref); err != nil {
						return err
					}
					if err := ref.Validate(); err != nil {
						return err
					}
					result = append(result, ref)
					return nil
				}
			}
			for _, child := range value {
				if err := walk(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range value {
				if err := walk(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return result, walk(body)
}

func equalRef(a, b Ref) bool { return reflect.DeepEqual(a, b) }
