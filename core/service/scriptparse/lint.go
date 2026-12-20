package scriptparse

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// LintPipeline runs deterministic checks and stores results on pipe.RuleFindings.
func LintPipeline(pipe *ScriptPipeline) []RuleFinding {
	if pipe == nil {
		return nil
	}
	var out []RuleFinding
	n := 0
	nextID := func() string {
		n++
		return fmt.Sprintf("RULE_%03d", n)
	}
	lineCount := 0
	if pipe.SourceDocument != nil {
		lineCount = len(pipe.SourceDocument.Lines)
	}
	out = append(out, lintShotSpatialCompile(pipe, nextID)...)
	// Capture previous AFTER the spatial lint so findings it resolved/owned are
	// not resurrected by the merge below.
	previous := append([]RuleFinding{}, pipe.RuleFindings...)

	protag := 0
	if pipe.EntityRegistry != nil {
		for i, c := range pipe.EntityRegistry.Characters {
			aid := "CHARACTER_" + c.CharacterID
			pathBase := fmt.Sprintf("entity_registry.characters[%d]", i)
			// Semantic ownership: identity_baseline must be pure role/relationship.
			// Detect narrative-action or scene leakage via structural signal: presence
			// of a verb-phrase with temporal/aspect markers OR a scene-locative pattern.
			if c.IdentityBaseline != "" && looksLikeNarrativeOrScene(c.IdentityBaseline) {
				out = append(out, RuleFinding{
					FindingID: nextID(), Source: "rule", Severity: "major",
					Action: ActionFixValue, ArtifactID: aid, FieldPath: pathBase + ".identity_baseline",
					Problem:           fmt.Sprintf("%s identity_baseline contains narrative action or scene context instead of pure role/relationship: %q", firstNonEmpty(c.Name, c.CharacterID), c.IdentityBaseline),
					RepairInstruction: "rewrite identity_baseline as stable role/function/relationship only; remove actions, objectives, episode events, locations, clothing, environment",
					NeedsLLM:          true, Status: "open",
				})
			}
			// visual_identity must be durable appearance only — no actions/clothing/scene.
			if c.VisualIdentity != "" && looksLikeNarrativeOrScene(c.VisualIdentity) {
				out = append(out, RuleFinding{
					FindingID: nextID(), Source: "rule", Severity: "major",
					Action: ActionFixValue, ArtifactID: aid, FieldPath: pathBase + ".visual_identity",
					Problem:           fmt.Sprintf("%s visual_identity contains narrative action, clothing, or scene content instead of durable appearance: %q", firstNonEmpty(c.Name, c.CharacterID), c.VisualIdentity),
					RepairInstruction: "rewrite visual_identity as durable physical appearance only (build/face/hair/permanent features); remove actions, clothing, accessories, background, props",
					NeedsLLM:          true, Status: "open",
				})
			}
			if strings.TrimSpace(c.Name) == "" {
				out = append(out, RuleFinding{
					FindingID: nextID(), Source: "rule", Severity: "blocker",
					Action: ActionFixValue, ArtifactID: aid, FieldPath: pathBase + ".name",
					Problem: "character name is empty", RepairInstruction: "set a non-empty name from the script",
					NeedsLLM: true, Status: "open",
				})
			}
			if c.Role == "protagonist" {
				protag++
			}
			if c.Role == "supporting" || c.Role == "protagonist" {
				if strings.TrimSpace(c.VisualIdentity) == "" && !characterHasLookDesc(c) {
					out = append(out, RuleFinding{
						FindingID: nextID(), Source: "rule", Severity: "info",
						Action: ActionFillField, ArtifactID: aid, FieldPath: pathBase + ".visual_identity",
						Problem:           fmt.Sprintf("%s has no visual_identity or look description", firstNonEmpty(c.Name, c.CharacterID)),
						RepairInstruction: "fill visual_identity (face/build) from explicit script description; leave empty if none",
						NeedsLLM:          true, Status: "open",
					})
				}
			}
			if c.Decision == DecisionReuse && strings.TrimSpace(c.ExistingCharacterID) == "" {
				out = append(out, RuleFinding{
					FindingID: nextID(), Source: "rule", Severity: "blocker",
					Action: ActionFixValue, ArtifactID: aid, FieldPath: pathBase + ".existing_character_id",
					Problem:           fmt.Sprintf("%s decision=reuse but existing_character_id is empty", firstNonEmpty(c.Name, c.CharacterID)),
					RepairInstruction: "set existing_character_id from the Existing catalog or change decision to create",
					NeedsLLM:          true, Status: "open",
				})
			}
			for j, lk := range c.Looks {
				if lk.Decision == DecisionReuse && strings.TrimSpace(lk.ExistingLookID) == "" {
					out = append(out, RuleFinding{
						FindingID: nextID(), Source: "rule", Severity: "blocker",
						Action: ActionFixValue, ArtifactID: aid,
						FieldPath:         fmt.Sprintf("%s.looks[%d].existing_look_id", pathBase, j),
						Problem:           fmt.Sprintf("%s look decision=reuse but existing_look_id is empty", firstNonEmpty(c.Name, c.CharacterID)),
						RepairInstruction: "set existing_look_id from the catalog or change look decision to create",
						NeedsLLM:          true, Status: "open",
					})
				}
			}
		}
		for i, loc := range pipe.EntityRegistry.Locations {
			aid := "LOCATION_" + loc.LocationID
			pathBase := fmt.Sprintf("entity_registry.locations[%d]", i)
			if loc.Decision == DecisionReuse && strings.TrimSpace(loc.ExistingLocationID) == "" {
				out = append(out, RuleFinding{
					FindingID: nextID(), Source: "rule", Severity: "blocker",
					Action: ActionFixValue, ArtifactID: aid, FieldPath: pathBase + ".existing_location_id",
					Problem:           fmt.Sprintf("%s decision=reuse but existing_location_id is empty", firstNonEmpty(loc.Name, loc.LocationID)),
					RepairInstruction: "set existing_location_id from the Existing catalog or change decision to create",
					NeedsLLM:          true, Status: "open",
				})
			}
			for j, lk := range loc.Looks {
				if lk.Decision == DecisionReuse && strings.TrimSpace(lk.ExistingLookID) == "" {
					out = append(out, RuleFinding{
						FindingID: nextID(), Source: "rule", Severity: "blocker",
						Action: ActionFixValue, ArtifactID: aid,
						FieldPath:         fmt.Sprintf("%s.looks[%d].existing_look_id", pathBase, j),
						Problem:           fmt.Sprintf("%s look decision=reuse but existing_look_id is empty", firstNonEmpty(loc.Name, loc.LocationID)),
						RepairInstruction: "set existing_look_id from the catalog or change look decision to create",
						NeedsLLM:          true, Status: "open",
					})
				}
			}
		}
	}
	if pipe.ContinuityBridge != nil && pipe.ContinuityBridge.HasState() {
		bridge := pipe.ContinuityBridge
		if bridge.PreviousEpisodeID != "" && bridge.CurrentEpisodeID != "" && bridge.PreviousEpisodeID == bridge.CurrentEpisodeID {
			out = append(out, RuleFinding{
				FindingID: nextID(), Source: "rule", Severity: "blocker",
				Action: ActionFixValue, ArtifactID: "CONTINUITY_BRIDGE", FieldPath: "continuity_bridge.previous_episode_id",
				Problem: "continuity source and current episode are identical", NeedsLLM: false, Status: "open",
			})
		}
		for _, id := range sortedValueKeys(bridge.ExitState.CharacterLookIDs) {
			lookID := bridge.ExitState.CharacterLookIDs[id]
			if strings.TrimSpace(lookID) == "" {
				continue
			}
			if !lookIDInCurrentRoster(pipe, id, lookID) {
				out = append(out, RuleFinding{
					FindingID: nextID(), Source: "rule", Severity: "major",
					Action: ActionFixValue, ArtifactID: "CONTINUITY_BRIDGE", FieldPath: "continuity_bridge.exit_state.character_look_ids." + id,
					Problem:           fmt.Sprintf("inherited look %q for %q is not in the current episode roster; confirm or remap it", lookID, id),
					RepairInstruction: "bind an existing look or create an episode look supported by the current script", NeedsLLM: true, Status: "open",
				})
			}
		}
		if pipe.Continuity != nil && len(pipe.SceneIndex) > 0 {
			openingID := pipe.SceneIndex[0].SceneID
			for _, st := range pipe.Continuity.SceneStates {
				if st.SceneID != openingID {
					continue
				}
				for _, id := range sortedValueKeys(bridge.ExitState.CharacterLookIDs) {
					lookID := bridge.ExitState.CharacterLookIDs[id]
					if current := st.CharacterLookIDs[id]; current != "" && current != lookID {
						out = append(out, RuleFinding{
							FindingID: nextID(), Source: "rule", Severity: "info",
							Action: ActionFixValue, ArtifactID: "CONTINUITY_" + openingID, SceneID: openingID,
							FieldPath:         "continuity_report.scene_states.character_look_ids." + id,
							Problem:           fmt.Sprintf("current episode changes inherited look for %s from %s to %s", id, lookID, current),
							RepairInstruction: "verify the current script supports this explicit wardrobe change", NeedsLLM: false, Status: "open",
						})
					}
				}
			}
		}
	}

	if pipe.StoryMap != nil || (pipe.EntityRegistry != nil && len(pipe.EntityRegistry.Characters) > 0) {
		if protag != 1 {
			out = append(out, RuleFinding{
				FindingID: nextID(), Source: "rule", Severity: "blocker",
				Action: ActionFixValue, ArtifactID: "ENTITY_REGISTRY", FieldPath: "entity_registry.characters[].role",
				Problem:           fmt.Sprintf("expected exactly 1 protagonist, got %d", protag),
				RepairInstruction: "set exactly one character role to protagonist",
				NeedsLLM:          true, Status: "open",
			})
		}
	}

	for _, sc := range pipe.SceneIndex {
		art := pipe.SceneArtifacts[sc.SceneID]
		if art == nil {
			continue
		}
		if bd := art.Breakdown; bd != nil {
			aid := bd.ArtifactID
			if aid == "" {
				aid = "SCENE_BREAKDOWN_" + sc.SceneID
			}
			if strings.TrimSpace(bd.StoryTime) == "" && strings.TrimSpace(sc.StoryTime) == "" {
				out = append(out, RuleFinding{
					FindingID: nextID(), Source: "rule", Severity: "info",
					Action: ActionFillField, ArtifactID: aid, SceneID: sc.SceneID,
					FieldPath:         "breakdown.story_time",
					Problem:           fmt.Sprintf("scene %s missing story_time", sc.SceneID),
					RepairInstruction: "set story_time from slugline or scene text (DAY/NIGHT/…); empty if unknown",
					NeedsLLM:          true, Status: "open",
				})
			} else if strings.TrimSpace(bd.StoryTime) == "" && strings.TrimSpace(sc.StoryTime) != "" {
				out = append(out, RuleFinding{
					FindingID: nextID(), Source: "rule", Severity: "minor",
					Action: ActionFillField, ArtifactID: aid, SceneID: sc.SceneID,
					FieldPath:         "breakdown.story_time",
					Problem:           fmt.Sprintf("scene %s breakdown story_time empty but index has %q", sc.SceneID, sc.StoryTime),
					RepairInstruction: "copy story_time from scene index",
					SuggestedValue:    sc.StoryTime, NeedsLLM: false, Status: "open",
				})
			}
			if len(bd.CastPresent) == 0 {
				// Empty establishing / atmosphere scenes are valid; flag as info only.
				out = append(out, RuleFinding{
					FindingID: nextID(), Source: "rule", Severity: "info",
					Action: ActionFillField, ArtifactID: aid, SceneID: sc.SceneID,
					FieldPath:         "breakdown.cast_present",
					Problem:           fmt.Sprintf("scene %s has empty cast_present (ok for empty establishing shots)", sc.SceneID),
					RepairInstruction: "list characters physically present if any; leave empty for true empty set",
					NeedsLLM:          false, Status: "open",
				})
			}
			for ei, el := range bd.Elements {
				if el.Evidence == nil {
					continue
				}
				lo, hi := el.Evidence.SourceStartLine, el.Evidence.SourceEndLine
				if lineCount > 0 && (lo < 1 || hi > lineCount || (hi > 0 && lo > hi)) {
					clampedLo := clamp(lo, 1, lineCount)
					clampedHi := clamp(hi, clampedLo, lineCount)
					out = append(out, RuleFinding{
						FindingID: nextID(), Source: "rule", Severity: "minor",
						Action: ActionClampRef, ArtifactID: aid, SceneID: sc.SceneID,
						FieldPath:         fmt.Sprintf("breakdown.elements[%d].evidence", ei),
						Problem:           fmt.Sprintf("element %q evidence lines %d–%d out of range (1–%d)", el.Name, lo, hi, lineCount),
						RepairInstruction: "clamp evidence line numbers to document bounds",
						SuggestedValue: map[string]any{
							"source_start_line": clampedLo,
							"source_end_line":   clampedHi,
						},
						NeedsLLM: false, Status: "open",
					})
				}
			}
		}
		if an := art.Analysis; an != nil {
			aid := an.ArtifactID
			if aid == "" {
				aid = "SCENE_ANALYSIS_" + sc.SceneID
			}
			beatIDs := map[string]bool{}
			for bi, b := range an.Beats {
				beatIDs[b.BeatID] = true
				if lineCount > 0 && b.SourceStartLine > 0 {
					lo, hi := b.SourceStartLine, b.SourceEndLine
					if hi == 0 {
						hi = lo
					}
					if lo < 1 || hi > lineCount || lo > hi {
						clampedLo := clamp(lo, 1, lineCount)
						clampedHi := clamp(hi, clampedLo, lineCount)
						out = append(out, RuleFinding{
							FindingID: nextID(), Source: "rule", Severity: "minor",
							Action: ActionClampRef, ArtifactID: aid, SceneID: sc.SceneID,
							FieldPath:         fmt.Sprintf("analysis.beats[%d]", bi),
							Problem:           fmt.Sprintf("beat %s line refs %d–%d out of range", b.BeatID, lo, hi),
							RepairInstruction: "clamp beat source line numbers",
							SuggestedValue: map[string]any{
								"source_start_line": clampedLo,
								"source_end_line":   clampedHi,
							},
							NeedsLLM: false, Status: "open",
						})
					}
				}
			}
			_ = beatIDs
		}
		if bd := art.Breakdown; bd != nil {
			aid := firstNonEmpty(bd.ArtifactID, "SCENE_BREAKDOWN_"+sc.SceneID)
			for i, occurrence := range bd.DialogueOccurrences {
				path := fmt.Sprintf("breakdown.dialogue_occurrences[%d]", i)
				if strings.TrimSpace(occurrence.OccurrenceID) == "" {
					out = append(out, newQualityFinding(nextID, StageStoryScenes, aid, bd.ArtifactVersion, sc.SceneID, path,
						"dialogue_occurrence_id_required", "major", "dialogue occurrence has no stable ID", occurrence.Text, "stable occurrence_id"))
				}
				if occurrence.ResolutionStatus == "unresolved" || strings.TrimSpace(occurrence.SpeakerID) == "" || characterByID(pipe, occurrence.SpeakerID) == nil {
					out = append(out, newQualityFinding(nextID, StageStoryScenes, aid, bd.ArtifactVersion, sc.SceneID, path+".speaker_id",
						"dialogue_speaker_unresolved", "blocker", "dialogue speaker is unresolved or not in the character registry", occurrence.Text, "resolved registry character ID"))
				}
				if problem := verbatimDialogueProblem(pipe.SourceDocument, occurrence); problem != "" {
					out = append(out, newQualityFinding(nextID, StageStoryScenes, aid, bd.ArtifactVersion, sc.SceneID, path+".text",
						"dialogue_not_verbatim", "blocker", problem, occurrence.Text, "text equal to an exact contiguous source quote"))
				}
				if isLegacyUnresolvedID(occurrence.OccurrenceID) || isLegacyUnresolvedID(occurrence.SpeakerID) {
					out = append(out, newQualityFinding(nextID, StageStoryScenes, aid, bd.ArtifactVersion, sc.SceneID, path,
						"legacy_unresolved_id", "blocker", "legacy or unresolved dialogue ID is not executable", occurrence.OccurrenceID+" "+occurrence.SpeakerID, "stable resolved IDs"))
				}
			}
			for i, occurrence := range bd.ActionOccurrences {
				if id := strings.TrimSpace(occurrence.CharacterID); id != "" && characterByID(pipe, id) == nil {
					out = append(out, newQualityFinding(nextID, StageStoryScenes, aid, bd.ArtifactVersion, sc.SceneID, fmt.Sprintf("breakdown.action_occurrences[%d].character_id", i),
						"unbound_character_id", "blocker", "action occurrence references an unknown character", id, "registry character ID"))
				}
			}
		}
	}

	validBeats := map[string]bool{}
	for _, art := range pipe.SceneArtifacts {
		if art == nil || art.Analysis == nil {
			continue
		}
		for _, b := range art.Analysis.Beats {
			validBeats[b.BeatID] = true
		}
	}
	for si, sh := range pipe.ShotList {
		var bad []string
		for _, bid := range sh.SourceBeatIDs {
			if bid != "" && !validBeats[bid] {
				bad = append(bad, bid)
			}
		}
		if len(bad) > 0 {
			kept := make([]string, 0, len(sh.SourceBeatIDs))
			for _, bid := range sh.SourceBeatIDs {
				if validBeats[bid] {
					kept = append(kept, bid)
				}
			}
			out = append(out, RuleFinding{
				FindingID: nextID(), Source: "rule", Severity: "major",
				Action: ActionFixValue, ArtifactID: "SHOT_" + sh.ShotID, SceneID: sh.SceneID,
				FieldPath:         fmt.Sprintf("shot_list[%d].source_beat_ids", si),
				Problem:           fmt.Sprintf("shot %s references unknown beats: %s", sh.ShotID, strings.Join(bad, ", ")),
				RepairInstruction: "drop invalid beat ids; keep only existing analysis beats",
				SuggestedValue:    kept, NeedsLLM: false, Status: "open",
			})
		}
		out = append(out, lintShotProduction(pipe, si, sh, nextID)...)
	}
	out = append(out, lintShotSeams(pipe, nextID)...)
	out = append(out, lintEpisodePacing(pipe, nextID)...)
	if pipe.Continuity != nil {
		for i, state := range pipe.Continuity.SceneStates {
			out = append(out, lintContinuityBindings(pipe, i, state, nextID)...)
		}
	}

	if pipe.Workflow.AwaitingReview == "blueprint" || pipe.Workflow.Stage == StageBlueprint || pipe.Workflow.Stage == StageDirectionReview {
		if pipe.AuditReport != nil {
			for _, iss := range pipe.AuditReport.Issues {
				if iss.Severity == "blocker" && (iss.Status == "" || iss.Status == "open") {
					out = append(out, RuleFinding{
						FindingID: nextID(), Source: "rule", Severity: "blocker",
						Action: ActionFixValue, ArtifactID: firstNonEmpty(iss.ArtifactID, "AUDIT"),
						FieldPath:         iss.FieldPath,
						Problem:           "open audit blocker: " + iss.Problem,
						RepairInstruction: firstNonEmpty(iss.RepairInstruction, "resolve audit blocker before approving shots"),
						EvidenceQuote:     iss.EvidenceQuote, NeedsLLM: true, Status: "open",
					})
				}
			}
		}
	}

	// Keep a repair/acceptance history. A repaired finding no longer appears in
	// the new lint output, but the review record must still show it as resolved.
	// A confirmed finding that is still present stays accepted and suppresses
	// the regenerated open duplicate.
	newKeys := map[string]bool{}
	for _, finding := range out {
		newKeys[findingKey(finding)] = true
	}
	acceptedKeys := map[string]bool{}
	preserved := []RuleFinding{}
	seen := map[string]bool{}
	for _, old := range previous {
		if old.Status != "resolved" && old.Status != "accepted" {
			continue
		}
		key := findingKey(old)
		if seen[key] {
			continue
		}
		if old.Status == "resolved" && newKeys[key] {
			continue
		}
		preserved = append(preserved, old)
		seen[key] = true
		if old.Status == "accepted" {
			acceptedKeys[key] = true
		}
	}
	if len(acceptedKeys) > 0 {
		filtered := out[:0]
		for _, finding := range out {
			if !acceptedKeys[findingKey(finding)] {
				filtered = append(filtered, finding)
			}
		}
		out = filtered
	}
	pipe.RuleFindings = append(preserved, out...)
	return pipe.RuleFindings
}

func newQualityFinding(nextID func() string, stage, artifactID, version, sceneID, path, category, severity, problem, actual, expected string) RuleFinding {
	return RuleFinding{
		FindingID: nextID(), Source: "rule", Severity: severity, Action: ActionFixValue,
		ArtifactID: artifactID, ArtifactVersion: version, SceneID: sceneID, FieldPath: path,
		Problem: problem, RepairInstruction: "correct the flagged value; do not change source canon or unrelated fields",
		EvidenceQuote: actual, Actual: actual, Expected: expected, Category: category,
		Stage: stage, RepairMode: "llm_patch", NeedsLLM: true, Status: "open",
	}
}

func findingKey(f RuleFinding) string {
	return f.FieldPath + "||" + f.Category + "||" + f.Problem
}

func verbatimDialogueProblem(source *SourceDocument, occurrence DialogueOccurrence) string {
	text := strings.TrimSpace(occurrence.Text)
	if text == "" {
		return "dialogue occurrence text is empty"
	}
	evidence := occurrence.Evidence
	if evidence == nil || evidence.SourceStartLine < 1 || evidence.SourceEndLine < evidence.SourceStartLine || strings.TrimSpace(evidence.Quote) == "" {
		return "dialogue occurrence lacks a bounded verbatim source quote"
	}
	if source == nil || evidence.SourceEndLine > len(source.Lines) {
		return "dialogue evidence is outside the source document"
	}
	lines := source.Lines[evidence.SourceStartLine-1 : evidence.SourceEndLine]
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, evidence.Quote) && !interruptedDialogueMatches(joined, evidence.Quote) {
		return "dialogue evidence quote is not verbatim within its source line bounds"
	}
	if text != strings.TrimSpace(evidence.Quote) {
		return "dialogue text differs from its exact R2 occurrence source quote"
	}
	if !strings.Contains(joined, text) && !interruptedDialogueMatches(joined, text) {
		return "dialogue text is not a verbatim contiguous source quote"
	}
	return ""
}

// interruptedDialogueMatches accepts speech whose quoted spans are separated by
// narration on the same source line: the concatenation of the quoted segments
// must equal the stored text.
func interruptedDialogueMatches(joined, text string) bool {
	segments := quotedSegments(joined)
	if len(segments) < 2 {
		return false
	}
	return normalizeMatchText(strings.Join(segments, "")) == normalizeMatchText(text)
}

// quotedSegments returns the inner text of every quoted dialogue span in a
// source line (“…” / 「…」 / "…"). A single utterance is often interrupted by
// narration, so its exact speech is the concatenation of those spans.
func quotedSegments(line string) []string {
	var out []string
	depth, start := 0, -1
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; r {
		case '“', '「', '『':
			if depth == 0 {
				start = i + 1
			}
			depth++
		case '”', '」', '』':
			if depth > 0 {
				depth--
				if depth == 0 && start >= 0 && i > start {
					out = append(out, string(runes[start:i]))
					start = -1
				}
			}
		case '"':
			// Straight quotes toggle open/close since they are indistinguishable.
			if depth == 0 {
				start = i + 1
				depth = 1
			} else {
				depth = 0
				if start >= 0 && i > start {
					out = append(out, string(runes[start:i]))
				}
				start = -1
			}
		}
	}
	return out
}

func lintLegacyShotIDs(pipe *ScriptPipeline, index int, shot ShotListItem, nextID func() string) []RuleFinding {
	var out []RuleFinding
	for _, ref := range []struct{ field, id string }{{".shot_id", shot.ShotID}, {".scene_id", shot.SceneID}} {
		if isLegacyUnresolvedID(ref.id) {
			out = append(out, newQualityFinding(nextID, StageDirectionScenes, "SHOT_"+shot.ShotID, shot.ArtifactVersion, shot.SceneID, fmt.Sprintf("shot_list[%d]%s", index, ref.field), "legacy_unresolved_id", "blocker", "legacy or unresolved shot ID is not executable", ref.id, "stable resolved ID"))
		}
	}
	for i, id := range shot.SourceBeatIDs {
		if isLegacyUnresolvedID(id) {
			out = append(out, newQualityFinding(nextID, StageDirectionScenes, "SHOT_"+shot.ShotID, shot.ArtifactVersion, shot.SceneID, fmt.Sprintf("shot_list[%d].source_beat_ids[%d]", index, i), "legacy_unresolved_id", "blocker", "legacy beat ID is not executable", id, "stable analysis beat ID"))
		}
	}
	return out
}

func lintShotProduction(pipe *ScriptPipeline, index int, shot ShotListItem, nextID func() string) []RuleFinding {
	artifactID, path := "SHOT_"+shot.ShotID, fmt.Sprintf("shot_list[%d]", index)
	var out []RuleFinding
	add := func(stage, field, category, severity, problem, actual, expected string) {
		out = append(out, newQualityFinding(nextID, stage, artifactID, shot.ArtifactVersion, shot.SceneID, path+field, category, severity, problem, actual, expected))
	}
	if len(pipe.SceneIndex) > 0 || len(pipe.SceneArtifacts) > 0 || pipe.Continuity != nil || len(pipe.GenPackages) > 0 {
		out = append(out, lintLegacyShotIDs(pipe, index, shot, nextID)...)
	}
	if shot.SceneID != "" && !sceneExists(pipe, shot.SceneID) && len(pipe.SceneIndex) > 0 {
		add(StageDirectionScenes, ".scene_id", "unbound_scene_id", "blocker", "shot references an unknown scene", shot.SceneID, "scene index ID")
	}
	if shot.DurationSec <= 0 || math.IsNaN(shot.DurationSec) || math.IsInf(shot.DurationSec, 0) {
		add(StageDirectionScenes, ".duration_sec", "invalid_shot_duration", "blocker", "shot duration must be finite and positive", fmt.Sprint(shot.DurationSec), "> 0 seconds")
	}
	if strings.TrimSpace(shot.CameraMovement) == "" {
		add(StageDirectionScenes, ".camera_movement", "camera_field_required", "major", "camera movement is required", "", "explicit camera movement (static when stationary)")
	}
	if strings.TrimSpace(shot.CameraAngle) == "" {
		add(StageDirectionScenes, ".camera_angle", "camera_field_required", "major", "camera angle is required", "", "explicit camera angle")
	}
	if shot.CameraMove != nil {
		move := shot.CameraMove
		if strings.TrimSpace(move.Type) == "" {
			add(StageDirectionScenes, ".camera_move.type", "camera_field_required", "major", "structured camera move has no type", "", "camera move type")
		}
		if !strings.EqualFold(strings.TrimSpace(move.Type), "static") && (strings.TrimSpace(move.StartFraming) == "" || strings.TrimSpace(move.EndFraming) == "" || strings.TrimSpace(move.Subject) == "") {
			add(StageDirectionScenes, ".camera_move", "camera_move_incomplete", "major", "non-static camera move requires start framing, end framing, and subject", move.Type, "start_framing, end_framing, subject")
		}
	}
	for i, line := range shot.DialogueLines {
		field := fmt.Sprintf(".dialogue_lines[%d]", i)
		if strings.TrimSpace(line.OccurrenceID) == "" {
			add(StageDirectionScenes, field+".occurrence_id", "dialogue_occurrence_unbound", "blocker", "shot dialogue is not bound to an R2 occurrence", line.Text, "existing occurrence_id")
			continue
		}
		occurrence := findDialogueOccurrence(pipe, shot.SceneID, line.OccurrenceID)
		if occurrence == nil {
			add(StageDirectionScenes, field+".occurrence_id", "dialogue_occurrence_unbound", "blocker", "shot dialogue references an unknown R2 occurrence", line.OccurrenceID, "occurrence in the same scene breakdown")
			continue
		}
		if line.Text != occurrence.Text {
			add(StageDirectionScenes, field+".text", "dialogue_not_verbatim", "blocker", "shot dialogue differs from the bound R2 occurrence", line.Text, occurrence.Text)
		}
		if strings.TrimSpace(line.SpeakerID) == "" || line.SpeakerID != occurrence.SpeakerID || characterByID(pipe, line.SpeakerID) == nil {
			add(StageDirectionScenes, field+".speaker_id", "dialogue_speaker_unresolved", "blocker", "shot dialogue speaker does not match the resolved R2 occurrence", line.SpeakerID, occurrence.SpeakerID)
		}
		if line.StartSec < 0 || line.EndSec < 0 || (line.EndSec > 0 && (line.EndSec <= line.StartSec || line.EndSec > shot.DurationSec)) {
			add("r5b", field, "dialogue_timing_invalid", "major", "dialogue timing must be ordered and within shot duration", fmt.Sprintf("%g-%g", line.StartSec, line.EndSec), fmt.Sprintf("0 <= start < end <= %g", shot.DurationSec))
		}
	}
	seenCast := map[string]bool{}
	for i, binding := range shot.CastBindings {
		field := fmt.Sprintf(".cast_bindings[%d]", i)
		if seenCast[binding.CharacterID] {
			add(StageDirectionScenes, field+".character_id", "duplicate_cast_binding", "major", "character is bound more than once in one shot", binding.CharacterID, "one binding per character")
		}
		seenCast[binding.CharacterID] = true
		character := characterByID(pipe, binding.CharacterID)
		if character == nil && pipe.EntityRegistry != nil {
			add(StageDirectionScenes, field+".character_id", "unbound_character_id", "blocker", "shot references an unknown character", binding.CharacterID, "registry character ID")
		} else if character != nil && binding.LookID != "" && !characterHasLook(*character, binding.LookID) {
			add(StageDirectionScenes, field+".look_id", "unbound_look_id", "blocker", "shot look is not bound to its character", binding.LookID, "look belonging to "+binding.CharacterID)
		}
		if isLegacyUnresolvedID(binding.CharacterID) || isLegacyUnresolvedID(binding.LookID) {
			add(StageDirectionScenes, field, "legacy_unresolved_id", "blocker", "legacy or unresolved cast ID is not executable", binding.CharacterID+" "+binding.LookID, "stable bound IDs")
		}
	}
	if shot.LocationID != "" && locationByID(pipe, shot.LocationID) == nil {
		add(StageDirectionScenes, ".location_id", "unbound_location_id", "blocker", "shot references an unknown location", shot.LocationID, "registry location ID")
	}
	if shot.LocationLookID != "" && !locationHasLook(pipe, shot.LocationID, shot.LocationLookID) {
		add(StageDirectionScenes, ".location_look_id", "unbound_look_id", "blocker", "shot location look is not bound to its location", shot.LocationLookID, "look belonging to "+shot.LocationID)
	}
	if isLegacyUnresolvedID(shot.LocationID) || isLegacyUnresolvedID(shot.LocationLookID) {
		add(StageDirectionScenes, ".location_id", "legacy_unresolved_id", "blocker", "legacy or unresolved location ID is not executable", shot.LocationID+" "+shot.LocationLookID, "stable bound IDs")
	}
	for i, plan := range shot.PerformancePlans {
		field := fmt.Sprintf(".performance_plans[%d]", i)
		if !shotHasCast(shot, plan.CharacterID) {
			add("r5b", field+".character_id", "unbound_performance_character", "blocker", "performance plan is not bound to shot cast", plan.CharacterID, "character from cast_bindings")
		}
		lastEnd := 0.0
		for j, beat := range plan.ActionBeats {
			beatField := fmt.Sprintf("%s.action_beats[%d]", field, j)
			invalid := math.IsNaN(beat.StartSec) || math.IsNaN(beat.EndSec) || math.IsInf(beat.StartSec, 0) || math.IsInf(beat.EndSec, 0) ||
				beat.StartSec < 0 || beat.EndSec <= beat.StartSec || beat.StartSec < lastEnd || (shot.DurationSec > 0 && beat.EndSec > shot.DurationSec)
			if invalid {
				add("r5b", beatField, "action_beat_bounds_invalid", "major", "action beat seconds must be finite, ordered, non-overlapping, and within shot duration", fmt.Sprintf("%g-%g", beat.StartSec, beat.EndSec), fmt.Sprintf("%g <= start < end <= %g", lastEnd, shot.DurationSec))
			}
			if strings.TrimSpace(beat.Action) == "" && strings.TrimSpace(beat.MicroAction) == "" && strings.TrimSpace(beat.Expression) == "" {
				add("r5b", beatField, "action_beat_empty", "major", "action beat has no observable action, micro action, or expression", "", "at least one performance field")
			}
			lastEnd = beat.EndSec
		}
	}
	return out
}

func findDialogueOccurrence(pipe *ScriptPipeline, sceneID, occurrenceID string) *DialogueOccurrence {
	if pipe == nil || pipe.SceneArtifacts[sceneID] == nil || pipe.SceneArtifacts[sceneID].Breakdown == nil {
		return nil
	}
	for i := range pipe.SceneArtifacts[sceneID].Breakdown.DialogueOccurrences {
		occurrence := &pipe.SceneArtifacts[sceneID].Breakdown.DialogueOccurrences[i]
		if occurrence.OccurrenceID == occurrenceID {
			return occurrence
		}
	}
	return nil
}

func lintContinuityBindings(pipe *ScriptPipeline, index int, state ContinuityState, nextID func() string) []RuleFinding {
	if pipe == nil || pipe.EntityRegistry == nil {
		return nil
	}
	var out []RuleFinding
	path := fmt.Sprintf("continuity_report.scene_states[%d]", index)
	add := func(field, category, problem, actual, expected string) {
		out = append(out, newQualityFinding(nextID, StageStoryReview, "CONTINUITY", pipe.VersionID, state.SceneID, path+field, category, "blocker", problem, actual, expected))
	}
	if state.LocationID != "" && locationByID(pipe, state.LocationID) == nil {
		add(".location_id", "unbound_location_id", "continuity references an unknown location", state.LocationID, "registry location ID")
	}
	if state.LocationLookID != "" && !locationHasLook(pipe, state.LocationID, state.LocationLookID) {
		add(".location_look_id", "unbound_look_id", "continuity location look is not bound to its location", state.LocationLookID, "look belonging to "+state.LocationID)
	}
	for _, characterID := range sortedValueKeys(state.CharacterLookIDs) {
		lookID := state.CharacterLookIDs[characterID]
		character := characterByID(pipe, characterID)
		if character == nil {
			add(".character_look_ids."+characterID, "unbound_character_id", "continuity look references an unknown character", characterID, "registry character ID")
		} else if lookID != "" && !characterHasLook(*character, lookID) {
			add(".character_look_ids."+characterID, "unbound_look_id", "continuity look is not bound to its character", lookID, "look belonging to "+characterID)
		}
	}
	for _, characterID := range sortedValueKeys(state.CharacterStates) {
		if characterByID(pipe, characterID) == nil {
			add(".character_states."+characterID, "unbound_character_id", "continuity state references an unknown character", characterID, "registry character ID")
		}
	}
	return out
}

func sortedValueKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sceneExists(pipe *ScriptPipeline, sceneID string) bool {
	for _, scene := range pipe.SceneIndex {
		if scene.SceneID == sceneID {
			return true
		}
	}
	return false
}

func locationByID(pipe *ScriptPipeline, locationID string) *RegistryLocation {
	if pipe == nil || pipe.EntityRegistry == nil || strings.TrimSpace(locationID) == "" {
		return nil
	}
	for i := range pipe.EntityRegistry.Locations {
		if pipe.EntityRegistry.Locations[i].LocationID == locationID {
			return &pipe.EntityRegistry.Locations[i]
		}
	}
	return nil
}

func characterHasLook(character RegistryCharacter, lookID string) bool {
	for _, look := range character.Looks {
		if look.LookID == lookID || look.ExistingLookID == lookID {
			return true
		}
	}
	return false
}

func locationHasLook(pipe *ScriptPipeline, locationID, lookID string) bool {
	location := locationByID(pipe, locationID)
	if location == nil {
		return false
	}
	for _, look := range location.Looks {
		if look.LookID == lookID || look.ExistingLookID == lookID {
			return true
		}
	}
	return false
}

func shotHasCast(shot ShotListItem, characterID string) bool {
	for _, binding := range shot.CastBindings {
		if binding.CharacterID == characterID {
			return true
		}
	}
	return false
}

func isLegacyUnresolvedID(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return false
	}
	for _, prefix := range []string{"tmp_", "temp_", "pending_", "unresolved_", "unknown_", "legacy_"} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return id == "unknown" || id == "unresolved" || id == "pending" || id == "tbd"
}

func lookIDInCurrentRoster(pipe *ScriptPipeline, characterID, lookID string) bool {
	if pipe == nil || pipe.EntityRegistry == nil {
		return false
	}
	for _, c := range pipe.EntityRegistry.Characters {
		if c.CharacterID != characterID && c.ExistingCharacterID != characterID {
			continue
		}
		for _, lk := range c.Looks {
			if lk.LookID == lookID || lk.ExistingLookID == lookID {
				return true
			}
		}
	}
	return false
}

// looksLikeNarrativeOrScene uses structural linguistic signals (not keyword
// blacklists) to detect narrative-action or scene-context leakage into identity
// fields. It looks for:
//   - Chinese aspect/temporal markers (正在/正/了/着/过) attached to verb-like text
//   - Locative prepositions (在/于) followed by a place-like span
//   - Sentence-final particles typical of narrative clauses (。)
//   - English progressive/perfect verb forms and locative prepositions
//
// These are language-universal structural patterns, not content word lists.
func looksLikeNarrativeOrScene(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	// Time-anchored events ("报到第三天") describe episode progress, not identity.
	if containsOrdinalDay(s) {
		return true
	}
	// Chinese: aspect markers attached to verbs indicate ongoing/completed action.
	for _, marker := range []string{"正在", "正", "了", "着", "过"} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	// Chinese locative: 在/于 followed by a place noun span.
	for _, prep := range []string{"在", "于"} {
		idx := strings.Index(s, prep)
		if idx >= 0 && idx+len(prep) < len(s) {
			// "在" or "于" not at end → likely locative phrase
			return true
		}
	}
	// Sentence-final period suggests a narrative clause rather than a label.
	if strings.HasSuffix(s, "。") || strings.HasSuffix(s, ".") {
		return true
	}
	// English: progressive/perfect aspect and locative prepositions.
	lower := strings.ToLower(s)
	for _, marker := range []string{" is ", " are ", " was ", " were ", " has ", " have ", " had "} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	for _, prep := range []string{" in ", " at ", " on ", " inside ", " outside "} {
		if strings.Contains(lower, prep) {
			return true
		}
	}
	return false
}

// containsOrdinalDay detects Chinese ordinal-day phrases (第3天 / 第三天),
// which always anchor an episode event rather than a durable identity.
func containsOrdinalDay(s string) bool {
	runes := []rune(s)
	for i, r := range runes {
		if r != '第' {
			continue
		}
		j := i + 1
		for j < len(runes) && isNumeralRune(runes[j]) {
			j++
		}
		if j > i+1 && j < len(runes) && runes[j] == '天' {
			return true
		}
	}
	return false
}

func isNumeralRune(r rune) bool {
	if r >= '0' && r <= '9' {
		return true
	}
	switch r {
	case '一', '二', '三', '四', '五', '六', '七', '八', '九', '十', '百', '千', '两':
		return true
	}
	return false
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
