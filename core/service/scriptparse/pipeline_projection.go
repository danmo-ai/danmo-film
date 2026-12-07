package scriptparse

import (
	"fmt"
	"strings"
)

// ShotsFromPipeline maps v3 production artifacts to the storyboard DTO.
func ShotsFromPipeline(pipe *ScriptPipeline) []map[string]any {
	if pipe == nil {
		return nil
	}
	packs := map[string]GenerationPackage{}
	for _, gp := range pipe.GenPackages {
		packs[gp.ShotID] = gp
	}
	chars := map[string]RegistryCharacter{}
	if pipe.EntityRegistry != nil {
		for _, c := range pipe.EntityRegistry.Characters {
			chars[c.CharacterID] = c
		}
	}
	out := make([]map[string]any, 0, len(pipe.ShotList))
	for i, sh := range pipe.ShotList {
		gp := packs[sh.ShotID]
		var cast []any
		seen := map[string]bool{}
		for _, b := range sh.CastBindings {
			if b.CharacterID == "" || seen[b.CharacterID] {
				continue
			}
			seen[b.CharacterID] = true
			lookID := b.LookID
			if lookID == "" {
				if c, ok := chars[b.CharacterID]; ok {
					lookID = defaultLookID(c.CharacterID, c.Looks)
				}
			}
			cast = append(cast, map[string]any{"character_id": b.CharacterID, "look_id": lookID})
		}
		start, video, keyframe, scenePrompt := resolveShotPrompts(gp, sh)
		sceneLook := resolveShotSceneLook(pipe, gp, sh)
		// Reference bindings are deterministic look/location asset pointers;
		// the media phase compiles them into typed group references.
		refs := []map[string]any{}
		for _, b := range sh.CastBindings {
			if id := lookReferenceAsset(pipe, b.CharacterID, b.LookID); id != "" {
				refs = append(refs, map[string]any{"asset_id": id, "role": "look", "entity_id": b.CharacterID, "look_id": b.LookID, "version": sh.ArtifactVersion})
			}
		}
		if id := lookReferenceAsset(pipe, sh.LocationID, sh.LocationLookID); id != "" {
			refs = append(refs, map[string]any{"asset_id": id, "role": "location", "entity_id": sh.LocationID, "look_id": sh.LocationLookID, "version": sh.ArtifactVersion})
		}
		out = append(out, map[string]any{
			"id": sh.ShotID, "order": i, "scene_id": sh.SceneID, "source_beat_ids": sh.SourceBeatIDs,
			// Canonical UI shot state fields so a server-projected storyboard is
			// directly renderable without client-side patching.
			// hard cutover: no per-shot keyframe/tail-chain slot state is
			// projected. Shots carry narrative + cut timing; media is compiled
			// into ShotGroups at the group layer.
			"status":       "draft",
			"duration_sec": sh.DurationSec, "shot_size": sh.ShotSize, "shot_function": firstNonEmpty(sh.ShotFunction, ShotFunctionNarrative), "camera_angle": sh.CameraAngle, "camera_movement": sh.CameraMovement,
			"composition": sh.Composition, "camera_move": sh.CameraMove, "performance_plans": sh.PerformancePlans, "lighting": sh.Lighting, "audio_plan": sh.AudioPlan,
			"reference_assets": refs, "artifact_version": sh.ArtifactVersion, "plan_version": sh.PlanVersion, "input_manifest_hash": sh.InputManifestHash, "visual_action": sh.VisualAction,
			"visual_prompt": firstNonEmpty(keyframe, start, sh.VisualAction), "start_visual_prompt": start, "end_visual_prompt": firstNonEmpty(gp.EndVisual, sh.EndState),
			"keyframe_prompt": keyframe, "video_prompt": video, "motion_prompt": video, "scene_prompt": scenePrompt,
			"dialogue": sh.Dialogue, "dialogue_lines": sh.DialogueLines, "narrative_purpose": sh.NarrativePurpose,
			"narrative_beat_index": narrativeBeatIndex(pipe, sh), "cast_looks": cast, "scene_look": sceneLook,
			"characters_on_screen": toStrAny(sh.CharactersOnScreen), "continuity_notes": sh.ContinuityNotes,
			"negative_prompt": gp.NegativePrompt, "audio_prompt": gp.AudioPrompt, "prop_ids": firstNonEmptySlice(gp.PropIDs, sh.PropIDs),
			"clip_start_state": firstNonEmpty(sh.StartState, start), "clip_end_state": firstNonEmpty(sh.EndState, gp.EndVisual),
			"preview_frame_asset_id": sh.PreviewFrameAssetID, "start_frame_asset_ref": sh.StartFrameAssetRef, "end_frame_asset_ref": sh.EndFrameAssetRef, "source_video_asset_ref": sh.SourceVideoAssetRef,
			"control_mode": firstNonEmpty(sh.ControlMode, ControlModeReference),
			"blocking":     sh.Blocking, "transition_in": sh.TransitionIn, "proposals": sh.Proposals,
			"execution_ir": sh.ExecutionIR, "quality_tier": firstNonEmpty(sh.QualityTier, "B"),
		})
	}
	return out
}

func lookReferenceAsset(pipe *ScriptPipeline, entityID, lookID string) string {
	if pipe.EntityRegistry == nil {
		return ""
	}
	for _, c := range pipe.EntityRegistry.Characters {
		if c.CharacterID == entityID {
			for _, l := range c.Looks {
				if l.LookID == lookID || l.ExistingLookID == lookID {
					return l.ReferenceAssetID
				}
			}
		}
	}
	for _, loc := range pipe.EntityRegistry.Locations {
		if loc.LocationID == entityID {
			for _, l := range loc.Looks {
				if l.LookID == lookID || l.ExistingLookID == lookID {
					return l.ReferenceAssetID
				}
			}
		}
	}
	return ""
}

func RosterFromPipeline(pipe *ScriptPipeline) (characters, scenes []map[string]any) {
	if pipe == nil || pipe.EntityRegistry == nil {
		return nil, nil
	}
	label := defaultLookLabel(pipe.Locale)
	for _, c := range pipe.EntityRegistry.Characters {
		looks := make([]any, 0, max(len(c.Looks), 1))
		for _, l := range c.Looks {
			looks = append(looks, map[string]any{"id": firstNonEmpty(l.LookID, c.CharacterID+"_default"), "label": firstNonEmpty(l.Label, label), "body": composeCharacterLookBody(l), "decision": firstNonEmpty(l.Decision, c.Decision), "scope": firstNonEmpty(l.Scope, c.Scope)})
		}
		if len(looks) == 0 {
			looks = append(looks, map[string]any{"id": c.CharacterID + "_default", "label": label, "body": ""})
		}
		characters = append(characters, map[string]any{"id": c.CharacterID, "name": c.Name, "role": firstNonEmpty(c.Role, "supporting"), "aliases": c.Aliases,
			"age_range": c.AgeRange, "gender_presentation": c.GenderPresentation, "identity_baseline": c.IdentityBaseline,
			"visual_identity": c.VisualIdentity, "voice_id": c.VoiceID, "voice_manner": c.VoiceManner,
			"voice_preset_id":   c.VoicePresetID,
			"voice_description": c.VoiceDescription, "performance_notes": c.PerformanceNotes,
			"default_look_id": defaultLookID(c.CharacterID, c.Looks), "looks": looks, "decision": c.Decision, "scope": c.Scope, "episode_only": c.Scope == "episode"})
	}
	for _, loc := range pipe.EntityRegistry.Locations {
		looks := make([]any, 0, max(len(loc.Looks), 1))
		for _, l := range loc.Looks {
			looks = append(looks, map[string]any{"id": firstNonEmpty(l.LookID, loc.LocationID+"_default"), "label": firstNonEmpty(l.Label, label), "body": firstNonEmpty(l.Body, loc.Body), "decision": firstNonEmpty(l.Decision, loc.Decision), "scope": firstNonEmpty(l.Scope, loc.Scope)})
		}
		if len(looks) == 0 {
			looks = append(looks, map[string]any{"id": loc.LocationID + "_default", "label": label, "body": loc.Body})
		}
		scenes = append(scenes, map[string]any{"id": loc.LocationID, "name": loc.Name, "default_look_id": defaultLookID(loc.LocationID, loc.Looks), "looks": looks, "decision": loc.Decision, "scope": loc.Scope, "episode_only": loc.Scope == "episode"})
	}
	return characters, scenes
}

// EpisodeRosterAttachment is the server-owned series/episode membership. It
// preserves media-bearing local looks while replacing the narrative projection.
type EpisodeRosterAttachment struct {
	Characters     []map[string]any
	Scenes         []map[string]any
	Cast           []map[string]any
	SceneCast      []map[string]any
	CharacterLinks map[string]string
	SceneLinks     map[string]string
}

func rosterRows(raw any) []map[string]any {
	list, _ := raw.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if row, ok := item.(map[string]any); ok {
			out = append(out, row)
		}
	}
	return out
}

func rosterRowByID(rows []map[string]any, field string) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, row := range rows {
		if id := asStringStateProjection(row[field]); id != "" {
			out[id] = row
		}
	}
	return out
}

func asStringStateProjection(value any) string {
	valueString, _ := value.(string)
	return valueString
}

func attachNames(row map[string]any) []string {
	out := []string{strings.ToLower(strings.TrimSpace(asStringStateProjection(row["name"])))}
	if aliases, ok := row["aliases"].([]string); ok {
		for _, alias := range aliases {
			out = append(out, strings.ToLower(strings.TrimSpace(alias)))
		}
	} else if aliases, ok := row["aliases"].([]any); ok {
		for _, alias := range aliases {
			out = append(out, strings.ToLower(strings.TrimSpace(asStringStateProjection(alias))))
		}
	}
	return out
}

func attachMatch(incoming map[string]any, masters []map[string]any, idField string, links map[string]string) (string, map[string]any) {
	if asStringStateProjection(incoming["episode_only"]) == "true" || incoming["episode_only"] == true {
		return "", nil
	}
	id := asStringStateProjection(incoming["id"])
	name := strings.ToLower(strings.TrimSpace(asStringStateProjection(incoming["name"])))
	for _, key := range []string{name, id} {
		if linked := links[key]; linked != "" {
			for _, master := range masters {
				if asStringStateProjection(master[idField]) == linked {
					return linked, master
				}
			}
		}
	}
	keys := map[string]bool{}
	for _, key := range attachNames(incoming) {
		if key != "" {
			keys[key] = true
		}
	}
	var hit map[string]any
	for _, master := range masters {
		matched := asStringStateProjection(master[idField]) == id && id != ""
		for _, key := range attachNames(master) {
			matched = matched || (key != "" && keys[key])
		}
		if !matched {
			continue
		}
		if hit != nil {
			return "", nil // ambiguous names stay episode-owned for human review
		}
		hit = master
	}
	if hit == nil {
		return "", nil
	}
	return asStringStateProjection(hit[idField]), hit
}

// AttachRosterToEpisode applies explicit episode scope and exact IDs/names;
// fuzzy matching never substitutes an unrelated series identity.
// PropsFromPipeline episodes the optional prop asset registry without inventing
// Media. Descriptions alone are sufficient for generation.
func PropsFromPipeline(pipe *ScriptPipeline) []map[string]any {
	if pipe == nil || pipe.EntityRegistry == nil {
		return nil
	}
	out := make([]map[string]any, 0, len(pipe.EntityRegistry.Props))
	for _, prop := range pipe.EntityRegistry.Props {
		out = append(out, map[string]any{
			"id": prop.ElementID, "name": prop.Name, "description": prop.Description,
			"category": prop.Category, "scope": ScopeEpisode, "scene_ids": jsonStrings(prop.SceneIDs),
			"reference_asset_id": prop.ReferenceAssetID, "holder_character_id": prop.HolderCharacterID,
		})
	}
	return out
}

func AttachRosterToEpisode(pipe *ScriptPipeline, episodeState, seriesState map[string]any) EpisodeRosterAttachment {
	chars, locations := RosterFromPipeline(pipe)
	episodeState["props"] = mergePropsFromPipeline(episodeState["props"], PropsFromPipeline(pipe), pipe.EntityRegistry)
	if seriesProps := rosterRows(seriesState["props"]); len(seriesProps) > 0 {
		episodeState["props"] = append(stateMaps(episodeState["props"]), seriesProps...)
	}
	seriesCharacters := rosterRows(seriesState["characters"])
	seriesLocations := rosterRows(seriesState["scenes"])
	ownedCharacters := rosterRowByID(rosterRows(episodeState["characters"]), "id")
	ownedLocations := rosterRowByID(rosterRows(episodeState["scenes"]), "id")
	characterLinks := map[string]string{}
	locationLinks := map[string]string{}
	for key, value := range asStringMapProjection(episodeState["character_links"]) {
		characterLinks[key] = value
	}
	for key, value := range asStringMapProjection(episodeState["scene_links"]) {
		locationLinks[key] = value
	}
	out := EpisodeRosterAttachment{CharacterLinks: characterLinks, SceneLinks: locationLinks}
	for _, incoming := range chars {
		id, master := attachMatch(incoming, seriesCharacters, "id", characterLinks)
		incomingID := asStringStateProjection(incoming["id"])
		name := strings.ToLower(strings.TrimSpace(asStringStateProjection(incoming["name"])))
		if id != "" {
			characterLinks[incomingID], characterLinks[name] = id, id
			member := map[string]any{"character_id": id, "source": "series", "default_look_id": incoming["default_look_id"]}
			looks := []any{}
			for _, look := range rosterRows(incoming["looks"]) {
				lookID := asStringStateProjection(look["id"])
				reused := false
				for _, seriesLook := range rosterRows(master["looks"]) {
					if asStringStateProjection(seriesLook["id"]) == lookID {
						reused = true
					}
				}
				if !reused {
					if prior := ownedCharacters[incomingID]; prior != nil {
						for _, old := range rosterRows(prior["looks"]) {
							if asStringStateProjection(old["id"]) == lookID {
								look = old
							}
						}
					}
					looks = append(looks, look)
				}
			}
			if len(looks) > 0 {
				member["episode_looks"] = looks
			}
			out.Cast = append(out.Cast, member)
			continue
		}
		characterLinks[incomingID], characterLinks[name] = incomingID, incomingID
		if prior := ownedCharacters[incomingID]; prior != nil {
			incoming["identity_sheet"] = prior["identity_sheet"]
			incoming["looks"] = mergeRosterLooks(incoming["looks"], prior["looks"])
		}
		out.Characters = append(out.Characters, incoming)
		out.Cast = append(out.Cast, map[string]any{"character_id": incomingID, "source": "episode", "default_look_id": incoming["default_look_id"]})
	}
	for _, incoming := range locations {
		id, master := attachMatch(incoming, seriesLocations, "id", locationLinks)
		incomingID := asStringStateProjection(incoming["id"])
		name := strings.ToLower(strings.TrimSpace(asStringStateProjection(incoming["name"])))
		if id != "" {
			locationLinks[incomingID], locationLinks[name] = id, id
			member := map[string]any{"scene_id": id, "source": "series", "default_look_id": incoming["default_look_id"]}
			looks := []any{}
			for _, look := range rosterRows(incoming["looks"]) {
				lookID := asStringStateProjection(look["id"])
				reused := false
				for _, seriesLook := range rosterRows(master["looks"]) {
					if asStringStateProjection(seriesLook["id"]) == lookID {
						reused = true
					}
				}
				if !reused {
					if prior := ownedLocations[incomingID]; prior != nil {
						for _, old := range rosterRows(prior["looks"]) {
							if asStringStateProjection(old["id"]) == lookID {
								look = old
							}
						}
					}
					looks = append(looks, look)
				}
			}
			if len(looks) > 0 {
				member["episode_looks"] = looks
			}
			out.SceneCast = append(out.SceneCast, member)
			continue
		}
		locationLinks[incomingID], locationLinks[name] = incomingID, incomingID
		if prior := ownedLocations[incomingID]; prior != nil {
			incoming["looks"] = mergeRosterLooks(incoming["looks"], prior["looks"])
		}
		out.Scenes = append(out.Scenes, incoming)
		out.SceneCast = append(out.SceneCast, map[string]any{"scene_id": incomingID, "source": "episode", "default_look_id": incoming["default_look_id"]})
	}
	return out
}

// mergePropsFromPipeline keeps user-owned descriptions and asset decisions.
// Registries without a new prop still inherit a matching persisted prop; newly
// parsed props are additive, never destructive to the user's asset library.
func mergePropsFromPipeline(prior any, projected []map[string]any, reg *EntityRegistry) []any {
	byID := map[string]map[string]any{}
	for _, prop := range rosterRows(prior) {
		byID[asStringStateProjection(prop["id"])] = prop
	}
	if reg != nil {
		for _, prop := range reg.Props {
			if _, ok := byID[prop.ElementID]; !ok {
				byID[prop.ElementID] = map[string]any{
					"id": prop.ElementID, "name": prop.Name, "description": prop.Description,
					"category": prop.Category, "scope": ScopeEpisode, "scene_ids": jsonStrings(prop.SceneIDs),
				}
			}
		}
	}
	out := []any{}
	for _, prop := range projected {
		if old := byID[asStringStateProjection(prop["id"])]; old != nil {
			for _, key := range []string{"description", "reference_asset_id", "holder_character_id", "scope"} {
				if old[key] != nil {
					prop[key] = old[key]
				}
			}
		}
		out = append(out, prop)
	}
	return out
}

func mergeRosterLooks(incoming any, prior any) []any {
	rows := rosterRows(incoming)
	old := rosterRowByID(rosterRows(prior), "id")
	out := []any{}
	for _, row := range rows {
		if previous := old[asStringStateProjection(row["id"])]; previous != nil {
			for _, key := range []string{"wardrobe_ref_asset_id", "reference_asset_id", "vision_description"} {
				if previous[key] != nil {
					row[key] = previous[key]
				}
			}
		}
		out = append(out, row)
	}
	return out
}

func asStringMapProjection(raw any) map[string]string {
	out := map[string]string{}
	if rows, ok := raw.(map[string]string); ok {
		return rows
	}
	if rows, ok := raw.(map[string]any); ok {
		for key, value := range rows {
			if text, ok := value.(string); ok {
				out[key] = text
			}
		}
	}
	return out
}

func SceneBeatsFromPipeline(pipe *ScriptPipeline) []map[string]any {
	var out []map[string]any
	order := 0
	for _, sc := range pipe.SceneIndex {
		art := pipe.SceneArtifacts[sc.SceneID]
		if art == nil || art.Analysis == nil || len(art.Analysis.Beats) == 0 {
			order++
			out = append(out, map[string]any{"order": order, "title": sc.Heading, "beat": firstNonEmpty(sc.Synopsis, sc.Heading)})
			continue
		}
		for _, b := range art.Analysis.Beats {
			order++
			out = append(out, map[string]any{"order": order, "title": firstNonEmpty(b.BeatType, sc.Heading), "beat": fmt.Sprintf("%s — %s", sc.LocationText, b.SourceEvent)})
		}
	}
	return out
}

func validAudioMode(mode string) bool {
	return mode == "native_audio" || mode == "post_tts_lipsync_pending" || mode == "silent"
}
func isStoryArtifact(artifactID, fieldPath string) bool {
	return strings.HasPrefix(artifactID, "SCENE_") || strings.HasPrefix(artifactID, "CHARACTER_") || artifactID == "ENTITY_REGISTRY" || artifactID == "STORY_MAP" || strings.HasPrefix(fieldPath, "breakdown.") || strings.HasPrefix(fieldPath, "analysis.")
}
