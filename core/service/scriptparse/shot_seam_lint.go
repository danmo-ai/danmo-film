package scriptparse

// Seam, axis and pacing checks. These are the deterministic half of "the shots
// must cut together": the direction layer proposes blocking and transitions,
// and this layer refuses to let an unmotivated jump reach media generation.

import (
	"fmt"
	"sort"
	"strings"
)

func lintShotSeams(pipe *ScriptPipeline, nextID func() string) []RuleFinding {
	var out []RuleFinding
	for i := range pipe.ShotList {
		sh := pipe.ShotList[i]
		artifactID := "SHOT_" + sh.ShotID
		path := fmt.Sprintf("shot_list[%d]", i)
		add := func(field, category, severity, problem, actual, expected string) {
			out = append(out, newQualityFinding(nextID, StageDirectionScenes, artifactID, sh.ArtifactVersion, sh.SceneID, path+field, category, severity, problem, actual, expected))
		}
		transition := sh.TransitionIn
		if transition != nil && transition.IsPixel() {
			if i == 0 {
				add(".transition_in", "pixel_seam_without_previous", "blocker",
					"the episode's first shot cannot continue a previous tail", transition.Continuity, "narrative continuity or an authored first frame")
			}
			// Pixel continuity serialises generation and cascades on every
			// upstream re-take, so it must justify itself in writing.
			if strings.TrimSpace(transition.Motivation) == "" {
				add(".transition_in.motivation", "pixel_seam_motivation_missing", "major",
					"pixel continuity needs a stated motivation (continuous action, oner split or match cut)",
					transition.Continuity, "motivation, or continuity=narrative")
			}
		}
		lintShotBlocking(pipe, sh, add)
		lintShotAtomicity(pipe, i, sh, add)
		lintShotSpatial(pipe, sh, add)
		if i == 0 {
			continue
		}
		prev := pipe.ShotList[i-1]
		if axisCrossed(prev, sh) {
			add(".blocking.axis_side", "axis_crossing_without_motivation", "major",
				"adjacent shots sit on opposite sides of the scene axis",
				fmt.Sprintf("%s -> %s", prev.Blocking.AxisSide, sh.Blocking.AxisSide),
				"same axis side, an on_axis bridge shot, or a stated motivation")
		}
		lintSeamHandoff(prev, sh, add)
		lintPresenceHandoff(prev, sh, add)
		lintSpatialHandoff(prev, sh, add)
	}
	return out
}

// lintPresenceHandoff catches the classic AI-video continuity bug: a character
// walks out of frame in one shot and is simply back in the next one. An exit is
// a fact the next shot must respect unless a re-entry is declared.
func lintPresenceHandoff(prev, cur ShotListItem, add func(field, category, severity, problem, actual, expected string)) {
	if prev.Blocking == nil || len(prev.Blocking.Exits) == 0 {
		return
	}
	declaredReturn := map[string]bool{}
	if cur.Blocking != nil {
		for _, id := range cur.Blocking.Enters {
			declaredReturn[id] = true
		}
	}
	for _, id := range prev.Blocking.Exits {
		if declaredReturn[id] {
			continue
		}
		for _, binding := range cur.CastBindings {
			if binding.CharacterID == id {
				add(".blocking", "presence_exit_reentry", "major",
					"a character exits in the previous shot but is back in this one with no re-entry",
					id, "declare the re-entry in blocking.enters, or keep them out of cast_bindings")
			}
		}
	}
}

func lintShotBlocking(pipe *ScriptPipeline, sh ShotListItem, add func(field, category, severity, problem, actual, expected string)) {
	if sh.Blocking == nil {
		return
	}
	side := strings.TrimSpace(sh.Blocking.AxisSide)
	if (side == "A" || side == "B") && strings.TrimSpace(sh.Blocking.AxisDescription) == "" {
		add(".blocking.axis_description", "axis_camera_undefined", "major",
			"the axis side is only an abstract label; the physical camera position is undefined",
			side, "define the relationship line, camera side and viewing direction")
	}
	for j, subject := range sh.Blocking.Subjects {
		field := fmt.Sprintf(".blocking.subjects[%d]", j)
		if !shotHasCast(sh, subject.CharacterID) {
			add(field+".character_id", "blocking_subject_unbound", "blocker",
				"blocking subject is not bound in cast_bindings", subject.CharacterID, "a character from cast_bindings")
		}
		for _, hand := range append(append([]string{}, subject.HandProps...), subject.ExitHandProps...) {
			propID := strings.TrimSpace(strings.SplitN(hand, ":", 2)[0])
			if propID == "" {
				continue
			}
			if len(sh.PropIDs) > 0 && !containsString(sh.PropIDs, propID) {
				add(field+".hand_props", "blocking_prop_unbound", "major",
					"a hand-held prop must also be bound to the shot", propID, "add the prop to prop_ids or drop the hand reference")
			}
		}
	}
}

// lintSeamHandoff is CON-01 made mechanical: whatever the previous shot leaves
// on screen is what this shot must start from, unless the jump is motivated.
func lintSeamHandoff(prev, cur ShotListItem, add func(field, category, severity, problem, actual, expected string)) {
	if prev.Blocking == nil || cur.Blocking == nil {
		return
	}
	motivated := cur.TransitionIn != nil && strings.TrimSpace(cur.TransitionIn.Motivation) != ""
	severity := "major"
	if motivated {
		severity = "info"
	}
	prevSubjects := map[string]SubjectBlocking{}
	for _, s := range prev.Blocking.Subjects {
		prevSubjects[s.CharacterID] = s
	}
	for j, subject := range cur.Blocking.Subjects {
		before, ok := prevSubjects[subject.CharacterID]
		if !ok {
			continue
		}
		field := fmt.Sprintf(".blocking.subjects[%d]", j)
		// Only an EXPLICITLY declared exit state can contradict the next entry.
		// An undeclared exit is unknown, not a defect: models legitimately leave
		// exit_* empty on shots that do not change the arrangement, and treating
		// that as a contradiction made every blueprint unapprovable.
		if a, b := before.ExitScreenSide, subject.ScreenSide; a != "" && b != "" && a != b {
			add(field+".screen_side", "seam_screen_side_jump", severity,
				"the character changes screen side across the cut", a+" -> "+b,
				"keep the screen side, show the move inside a shot, or state the motivation")
		}
		if a, b := before.ExitFacing, subject.Facing; a != "" && b != "" && a != b {
			add(field+".facing", "seam_facing_jump", severity,
				"the character's facing flips across the cut", a+" -> "+b,
				"keep the facing or state the motivation")
		}
		if before.ExitHandProps != nil && !sameStringSet(before.ExitHandProps, subject.HandProps) {
			a, b := before.ExitHandProps, subject.HandProps
			add(field+".hand_props", "seam_hand_prop_mismatch", severity,
				"hand-held props do not carry across the cut",
				strings.Join(a, ",")+" -> "+strings.Join(b, ","),
				"the previous shot's exit hand props, or an in-shot pickup/put-down")
		}
	}
}

func sameStringSet(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	if len(a) != len(b) {
		return false
	}
	as, bs := append([]string{}, a...), append([]string{}, b...)
	sort.Strings(as)
	sort.Strings(bs)
	for i := range as {
		if as[i] != bs[i] {
			return false
		}
	}
	return true
}

// Short-drama pacing is a contract, not a taste: an opening hook inside the
// first seconds and a turn at least every 30 seconds. Beats opt in by declaring
// beat_type hook/turn (see the story bundle contract); episodes without typed
// beats are left alone rather than guessed at.
const (
	pacingHookWindowSec = 3.0
	pacingMaxTurnGapSec = 30.0
)

func lintEpisodePacing(pipe *ScriptPipeline, nextID func() string) []RuleFinding {
	var out []RuleFinding
	// Per-shot duration budgets say nothing about the whole episode: a 90s target
	// can silently become 150s once every shot is individually reasonable.
	var totalSec float64
	for _, sh := range pipe.ShotList {
		totalSec += sh.DurationSec
	}
	if pipe.TargetDurationSec > 0 && totalSec > 0 {
		target := pipe.TargetDurationSec
		ratio := totalSec / target
		if ratio > 1.25 || ratio < 0.6 {
			out = append(out, newQualityFinding(nextID, StageDirectionScenes, "EPISODE_PACING", pipe.VersionID, "",
				"shot_list", "pacing_total_duration", "minor",
				"the planned shot clock does not match the episode's duration target",
				fmt.Sprintf("total %.0fs vs target %.0fs", totalSec, target),
				"within 60%-125% of the target; shorten shots or change the target"))
		}
	}
	beatType := map[string]string{}
	for _, art := range pipe.SceneArtifacts {
		if art == nil || art.Analysis == nil {
			continue
		}
		for _, b := range art.Analysis.Beats {
			beatType[b.BeatID] = normalizeToken(b.BeatType)
		}
	}
	if len(beatType) == 0 {
		return out
	}
	typed := false
	for _, kind := range beatType {
		if isHookBeat(kind) || isTurnBeat(kind) {
			typed = true
			break
		}
	}
	if !typed {
		return out
	}
	hookAt := -1.0
	var turnTimes []float64
	var cursor float64
	for _, sh := range pipe.ShotList {
		for _, beatID := range sh.SourceBeatIDs {
			kind := beatType[beatID]
			if isHookBeat(kind) && hookAt < 0 {
				hookAt = cursor
			}
			if isTurnBeat(kind) {
				turnTimes = append(turnTimes, cursor)
			}
		}
		cursor += sh.DurationSec
	}
	add := func(artifactID, path, category, problem, actual, expected string) {
		out = append(out, newQualityFinding(nextID, StageDirectionScenes, artifactID, pipe.VersionID, "", path, category, "minor", problem, actual, expected))
	}
	if hookAt < 0 || hookAt > pacingHookWindowSec {
		actual := "no hook beat in the opening"
		if hookAt >= 0 {
			actual = fmt.Sprintf("first hook at %.1fs", hookAt)
		}
		add("EPISODE_PACING", "shot_list[0].source_beat_ids", "opening_hook_missing",
			"short drama needs a hook in the opening seconds", actual, fmt.Sprintf("a hook-typed beat within %.0fs", pacingHookWindowSec))
	}
	previous := 0.0
	checkGap := func(next float64) {
		if next-previous > pacingMaxTurnGapSec {
			add("EPISODE_PACING", "shot_list", "pacing_turn_gap",
				"more than 30s pass without a turn or reveal",
				fmt.Sprintf("%.1fs gap", next-previous), fmt.Sprintf("a turn-typed beat at least every %.0fs", pacingMaxTurnGapSec))
		}
		previous = next
	}
	for _, at := range turnTimes {
		checkGap(at)
	}
	if cursor > 0 {
		checkGap(cursor)
	}
	return out
}

func isHookBeat(kind string) bool {
	return strings.Contains(kind, "hook") || strings.Contains(kind, "钩子") || strings.Contains(kind, "悬念")
}

func isTurnBeat(kind string) bool {
	return isHookBeat(kind) || strings.Contains(kind, "turn") || strings.Contains(kind, "reveal") ||
		strings.Contains(kind, "twist") || strings.Contains(kind, "转折") || strings.Contains(kind, "反转") || strings.Contains(kind, "揭示")
}
