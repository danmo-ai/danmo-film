package scriptparse

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// compileStartVisual builds a t=0 still from shot grammar when GenPack is missing/thin.
// Prefer framing + subject state; do not invent camera motion for the still.
func compileStartVisual(sh ShotListItem) string {
	var parts []string
	if s := strings.TrimSpace(sh.ShotSize); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(sh.CameraAngle); s != "" {
		parts = append(parts, s)
	}
	if len(sh.CharactersOnScreen) > 0 {
		parts = append(parts, strings.Join(sh.CharactersOnScreen, "、"))
	}
	if s := staticPoseHint(sh.VisualAction); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(sh.ContinuityNotes); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, "，")
}

// staticPoseHint keeps subject/blocking cues and drops timed motion verbs when possible.
func staticPoseHint(action string) string {
	action = strings.TrimSpace(action)
	if action == "" {
		return ""
	}
	// Prefer the clause before the first motion connective as a pose/blocking hint.
	for _, sep := range []string{"，然后", "，接着", "，随即", "，之后", ", then", "; then"} {
		if i := strings.Index(action, sep); i > 0 {
			action = strings.TrimSpace(action[:i])
			break
		}
	}
	return "起始态势：" + action
}

// compileVideoPrompt builds timed motion + camera from shot grammar when GenPack is missing/thin.
// Static camera_movement must not invent pan/dolly/zoom wording.
func compileVideoPrompt(sh ShotListItem) string {
	var parts []string
	if s := strings.TrimSpace(sh.VisualAction); s != "" {
		parts = append(parts, s)
	}
	move := strings.TrimSpace(strings.ToLower(sh.CameraMovement))
	if move != "" && move != "static" {
		parts = append(parts, cameraMovementPhrase(sh.CameraMovement))
	}
	if sh.DurationSec > 0 {
		parts = append(parts, fmt.Sprintf("%.0fs", sh.DurationSec))
	}
	if s := strings.TrimSpace(sh.Dialogue); s != "" {
		parts = append(parts, "对白："+s)
	}
	if s := strings.TrimSpace(sh.ContinuityNotes); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, "，")
}

func cameraMovementPhrase(move string) string {
	m := strings.TrimSpace(strings.ToLower(move))
	switch m {
	case "dolly_in":
		return "镜头缓缓推进"
	case "dolly_out":
		return "镜头缓缓拉远"
	case "pan_left":
		return "镜头左摇"
	case "pan_right":
		return "镜头右摇"
	case "tilt_up":
		return "镜头上仰"
	case "tilt_down":
		return "镜头下俯"
	default:
		if move == "" {
			return ""
		}
		return "运镜：" + move
	}
}

// promptTooThin reports GenPack text that is empty, identical to visual_action, or too short to carry camera grammar.
func promptTooThin(gen, visualAction string) bool {
	g := strings.TrimSpace(gen)
	if g == "" {
		return true
	}
	va := strings.TrimSpace(visualAction)
	if va != "" && g == va {
		return true
	}
	return utf8.RuneCountInString(g) < 16
}

func resolveShotPrompts(gp GenerationPackage, sh ShotListItem) (startVisual, videoPrompt, keyframe, scenePrompt string) {
	startVisual = firstNonEmpty(gp.StartVisual, gp.KeyframePrompt)
	videoPrompt = gp.VideoPrompt
	keyframe = gp.KeyframePrompt
	if promptTooThin(startVisual, sh.VisualAction) {
		startVisual = compileStartVisual(sh)
		if strings.TrimSpace(keyframe) == "" || promptTooThin(keyframe, sh.VisualAction) {
			keyframe = startVisual
		}
	}
	if promptTooThin(videoPrompt, sh.VisualAction) {
		videoPrompt = compileVideoPrompt(sh)
	}
	if strings.TrimSpace(keyframe) == "" {
		keyframe = startVisual
	}
	scenePrompt = firstNonEmpty(gp.KeyframePrompt, startVisual)
	return startVisual, videoPrompt, keyframe, scenePrompt
}

// narrativeBeatIndex maps the shot's first source_beat_id onto the flattened beat list
// used by SceneBeatsFromPipeline (0-based). Falls back to the scene's first beat slot.
func narrativeBeatIndex(pipe *ScriptPipeline, sh ShotListItem) int {
	want := map[string]bool{}
	for _, id := range sh.SourceBeatIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			want[id] = true
		}
	}
	flat := 0
	sceneStart := -1
	for _, sc := range pipe.SceneIndex {
		art := pipe.SceneArtifacts[sc.SceneID]
		if art == nil || art.Analysis == nil || len(art.Analysis.Beats) == 0 {
			if sc.SceneID == sh.SceneID && sceneStart < 0 {
				sceneStart = flat
			}
			if len(want) == 0 && sc.SceneID == sh.SceneID {
				return flat
			}
			flat++
			continue
		}
		for _, b := range art.Analysis.Beats {
			if sc.SceneID == sh.SceneID && sceneStart < 0 {
				sceneStart = flat
			}
			if want[b.BeatID] {
				return flat
			}
			flat++
		}
	}
	if sceneStart >= 0 {
		return sceneStart
	}
	return 0
}

func beatSourceEvent(pipe *ScriptPipeline, beatID string) string {
	if pipe == nil || beatID == "" {
		return ""
	}
	for _, art := range pipe.SceneArtifacts {
		if art == nil || art.Analysis == nil {
			continue
		}
		for _, b := range art.Analysis.Beats {
			if b.BeatID == beatID {
				return b.SourceEvent
			}
		}
	}
	return ""
}

func locationBodyText(loc RegistryLocation) string {
	if len(loc.Looks) > 0 {
		if b := strings.TrimSpace(loc.Looks[0].Body); b != "" {
			return b
		}
	}
	return strings.TrimSpace(loc.Body)
}

// resolveShotSceneLook binds a location by GenPack id, then by exact name mention in
// shot/beat/visual text — never dialogue-only weather keywords, never the first registry location.
func resolveShotSceneLook(pipe *ScriptPipeline, gp GenerationPackage, sh ShotListItem) map[string]any {
	if pipe == nil || pipe.EntityRegistry == nil || len(pipe.EntityRegistry.Locations) == 0 {
		return map[string]any{}
	}
	locs := pipe.EntityRegistry.Locations
	locID := firstNonEmpty(gp.LocationID, sh.LocationID)
	lookID := firstNonEmpty(gp.LocationLookID, sh.LocationLookID)
	if locID != "" {
		for _, loc := range locs {
			if loc.LocationID == locID {
				return map[string]any{
					"scene_id": loc.LocationID,
					"look_id":  firstNonEmpty(lookID, defaultLookID(loc.LocationID, loc.Looks)),
				}
			}
		}
	}
	var hayParts []string
	hayParts = append(hayParts, sh.VisualAction, sh.ContinuityNotes, gp.KeyframePrompt, gp.StartVisual, gp.VideoPrompt)
	for _, bid := range sh.SourceBeatIDs {
		hayParts = append(hayParts, beatSourceEvent(pipe, bid))
	}
	hay := strings.Join(hayParts, "\n")
	hayLower := strings.ToLower(hay)
	var best *RegistryLocation
	bestScore := 0
	for i := range locs {
		loc := &locs[i]
		name := strings.TrimSpace(loc.Name)
		if name == "" {
			continue
		}
		score := 0
		if strings.Contains(hay, name) || strings.Contains(hayLower, strings.ToLower(name)) {
			score = utf8.RuneCountInString(name) + 10
		}
		if score > bestScore {
			bestScore = score
			best = loc
		}
	}
	if best == nil || bestScore <= 0 {
		return map[string]any{}
	}
	return map[string]any{
		"scene_id": best.LocationID,
		"look_id":  defaultLookID(best.LocationID, best.Looks),
	}
}
