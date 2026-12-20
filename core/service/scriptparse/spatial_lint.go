package scriptparse

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// lintShotAtomicity enforces one continuous camera interval per editorial shot.
func lintShotAtomicity(pipe *ScriptPipeline, index int, sh ShotListItem, add func(field, category, severity, problem, actual, expected string)) {
	text := strings.Join([]string{sh.VisualAction, sh.Composition, sh.CameraMovement}, " ")
	for _, token := range []string{"随后切至", "随后切到", "切换至", "切到", "切至", "交替近景", "近景交替", "正反打交替", "镜头交替", "交替切换"} {
		if strings.Contains(text, token) {
			add(".composition", "shot_contains_internal_cut", "blocker",
				"one editorial shot contains another cut or alternating camera setups",
				token, "split at the cut into separate shots, each with one continuous camera path")
			break
		}
	}
	if art := pipe.SceneArtifacts[sh.SceneID]; art != nil && art.Breakdown != nil {
		if location := strings.TrimSpace(art.Breakdown.LocationID); location != "" && sh.LocationID != "" && sh.LocationID != location {
			add(".location_id", "shot_location_outside_scene", "blocker",
				"a shot changes location without a scene boundary",
				sh.LocationID, "scene location "+location+"; split the source scene first")
		}
	}
}

func lintShotSpatial(pipe *ScriptPipeline, sh ShotListItem, add func(field, category, severity, problem, actual, expected string)) {
	if shotRequiresSpatial(sh) && sh.SpatialIntent == nil {
		add(".spatial_intent", "spatial_intent_required", "blocker",
			"a multi-character, moving or action shot has no executable spatial intent",
			"missing", "select SceneSpace anchors for camera, targets and character entry/exit marks")
		return
	}
	if sh.SpatialIntent == nil {
		return
	}
	if sh.Spatial == nil {
		add(".spatial_intent", "spatial_plan_not_compiled", "blocker",
			"spatial intent has no compiled geometric plan", "missing", "compile and validate the selected SceneSpace before review")
		return
	}
	space := spaceByID(pipe, sh.Spatial.SpaceID)
	if space == nil {
		add(".spatial_intent.space_id", "space_unbound", "blocker", "shot references an unknown SceneSpace", sh.Spatial.SpaceID, "an existing space_id")
		return
	}
	if space.LocationID != sh.LocationID {
		add(".spatial_intent.space_id", "space_location_mismatch", "blocker", "the selected space belongs to another location", space.LocationID, sh.LocationID)
	}
	if sh.Spatial.Camera.Start.LensMM <= 0 || sh.Spatial.Camera.Start.Target.Sub(sh.Spatial.Camera.Start.Position).Length() < 1e-6 {
		add(".spatial.camera", "camera_pose_invalid", "blocker", "camera needs a positive lens and a distinct target", sh.ShotID, "valid station and target anchors")
	}
}

func lintSpatialHandoff(prev, cur ShotListItem, add func(field, category, severity, problem, actual, expected string)) {
	if prev.Spatial == nil || cur.Spatial == nil || prev.Spatial.SpaceID != cur.Spatial.SpaceID {
		return
	}
	motivated := cur.TransitionIn != nil && strings.TrimSpace(cur.TransitionIn.Motivation) != ""
	severity := "major"
	if motivated {
		severity = "info"
	}
	for _, before := range prev.Spatial.Exit {
		after := markByCharacter(cur.Spatial.Entry, before.CharacterID)
		if after == nil {
			continue
		}
		distance := after.Position.Sub(before.Position).Length()
		if distance > 0.05 {
			add(".spatial_intent.entry_marks", "spatial_position_jump", severity,
				"the character teleports between adjacent shots in the same SceneSpace",
				fmt.Sprintf("%s moves %.3fm", before.CharacterID, distance), "same position, an in-shot path, or a stated editorial motivation")
		}
		if before.GazeRef != "" && after.GazeRef != "" && before.GazeRef != after.GazeRef {
			add(".spatial_intent.entry_marks", "spatial_gaze_jump", severity,
				"the character's gaze target changes at the cut", before.GazeRef+" -> "+after.GazeRef, "keep the target or state the motivation")
		}
	}
}

func sceneNeedsSpace(art *SceneArtifact) bool {
	if art == nil || art.Breakdown == nil {
		return false
	}
	bd := art.Breakdown
	if len(bd.CastPresentIDs) > 1 || len(bd.CastPresent) > 1 {
		return true
	}
	for _, action := range bd.ActionOccurrences {
		for _, token := range []string{"走", "跑", "穿过", "跟随", "驾驶", "行驶", "停车", "下车", "上车", "逼近"} {
			if strings.Contains(action.Text, token) {
				return true
			}
		}
	}
	return false
}

// validateSpatialReadiness stops direction before an LLM can invent geometry.
func validateSpatialReadiness(pipe *ScriptPipeline) error {
	for _, scene := range pipe.SceneIndex {
		art := pipe.SceneArtifacts[scene.SceneID]
		if !sceneNeedsSpace(art) {
			continue
		}
		bd := art.Breakdown
		space := spaceByID(pipe, bd.SpaceID)
		if space == nil {
			for i := range pipe.SceneSpaces {
				if pipe.SceneSpaces[i].LocationID == bd.LocationID {
					space = &pipe.SceneSpaces[i]
					break
				}
			}
		}
		if space == nil {
			return fmt.Errorf("scene %s requires a SceneSpace for %s before direction; create/import the shared spatial layout first", scene.SceneID, bd.LocationID)
		}
		if err := ValidateSceneSpace(*space); err != nil {
			return fmt.Errorf("scene %s SceneSpace %s: %w", scene.SceneID, space.SpaceID, err)
		}
		bd.SpaceID = space.SpaceID
	}
	return nil
}

// estimateMinimumDialogueSeconds is deliberately conservative. It is a
// feasibility floor, not a TTS promise; direction may allocate more time.
func estimateMinimumDialogueSeconds(pipe *ScriptPipeline) float64 {
	var seconds float64
	for _, art := range pipe.SceneArtifacts {
		if art == nil || art.Breakdown == nil {
			continue
		}
		for _, line := range art.Breakdown.DialogueOccurrences {
			runes := utf8.RuneCountInString(strings.TrimSpace(line.Text))
			if runes > 0 {
				seconds += float64(runes)/5.0 + 0.25
			}
		}
	}
	return seconds
}

func validateEpisodeDurationFeasible(pipe *ScriptPipeline) error {
	if pipe.TargetDurationSec <= 0 {
		return nil
	}
	minimum := estimateMinimumDialogueSeconds(pipe)
	if minimum > 0 && pipe.TargetDurationSec < minimum {
		return fmt.Errorf("episode target %.1fs is below the dialogue-only feasibility floor %.1fs; change the target or edit the story before direction", pipe.TargetDurationSec, minimum)
	}
	return nil
}

// lintShotSpatialCompile re-compiles every shot's locked spatial intent. A
// compile violation (unknown gaze/axis reference, wide framing that drops a
// cast head, ...) is recorded as a repairable blocker bound to the shot's
// spatial_intent field path, so the draft→review→repair loop fixes it instead
// of aborting the whole blueprint run. When the intent compiles cleanly the
// derived geometry is written back so prompts and media see the same spatial.
func lintShotSpatialCompile(pipe *ScriptPipeline, nextID func() string) []RuleFinding {
	var out []RuleFinding
	compiledOK := map[string]bool{}
	indexOK := map[int]bool{}
	for i := range pipe.ShotList {
		sh := &pipe.ShotList[i]
		if sh.SpatialIntent == nil {
			continue
		}
		path := fmt.Sprintf("shot_list[%d].spatial_intent", i)
		probe := *sh
		err := CompileShotSpatial(pipe, &probe)
		// Take ownership of every open rule finding on this exact path so a
		// stale NeedsLLM=true duplicate cannot force the LLM patch path, and a
		// now-compiling shot does not keep a phantom "no geometric plan" blocker.
		for j := range pipe.RuleFindings {
			f := &pipe.RuleFindings[j]
			if f.Source == "rule" && f.FieldPath == path && f.Status != "resolved" && f.Status != "accepted" {
				f.Status = "resolved"
			}
		}
		if err == nil {
			compiledOK[sh.ShotID] = true
			indexOK[i] = true
		}
		if err != nil {
			out = append(out, RuleFinding{
				FindingID: nextID(), Source: "rule", Severity: "blocker", Action: "fix_value",
				SceneID:           sh.SceneID,
				FieldPath:         path,
				Problem:           fmt.Sprintf("shot %s spatial compile: %v", sh.ShotID, err),
				RepairInstruction: "只修改本镜 spatial_intent：gaze/axis 参照必须是 SceneSpace 锚点、实体或角色（character:<id>），不得引用道具元素 ID；wide 镜头必须让全部在镜角色头部入画（后退机位或加广角）。不得改动剧情、台词、说话人或叙事机位意图。",
				NeedsLLM:          false, Stage: StageDirectionScenes,
			})
			continue
		}
		sh.Spatial = probe.Spatial
		sh.CameraAngle = probe.CameraAngle
		sh.CameraMovement = probe.CameraMovement
		if probe.Blocking != nil {
			sh.Blocking = probe.Blocking
		}
	}
	// Resolve stale spatial findings whose index shifted across revisions or
	// whose named shot now compiles; otherwise old blockers gate approval forever.
	for j := range pipe.RuleFindings {
		f := &pipe.RuleFindings[j]
		if f.Source != "rule" || f.Status == "resolved" || f.Status == "accepted" {
			continue
		}
		if idx := indexInPath(f.FieldPath, "shot_list["); idx >= 0 && indexOK[idx] {
			f.Status = "resolved"
			continue
		}
		for id := range compiledOK {
			if strings.Contains(f.Problem, "shot "+id+" spatial compile") {
				f.Status = "resolved"
				break
			}
		}
	}
	return out
}
