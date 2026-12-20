package scriptparse

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// ContinuitySeed applies a previous episode's approved exit state to this
// episode's opening. It never modifies source text or adds story events.
func ContinuitySeed(pipe *ScriptPipeline) {
	if pipe == nil || pipe.ContinuityBridge == nil || !pipe.ContinuityBridge.HasState() {
		return
	}
	seed := pipe.ContinuityBridge
	for i := range pipe.SceneIndex {
		st := continuityStateForScene(pipe, i)
		if st == nil {
			continue
		}
		if i == 0 {
			seedOpeningState(st, seed, pipe)
			continue
		}
		carryUnspecifiedSceneState(pipe.SceneIndex[i-1].SceneID, st, pipe)
	}
	if pipe.Continuity != nil {
		pipe.Continuity.SceneStates = continuityStatesInSceneOrder(pipe)
	}
}

// ApplyStructuredBindingsToShots transfers only IDs/states to production IR.
// No summary text is appended to keyframe, video, audio, or negative prompts.
func ApplyStructuredBindingsToShots(pipe *ScriptPipeline) {
	if pipe == nil || pipe.Continuity == nil {
		return
	}
	states := map[string]ContinuityState{}
	for _, st := range pipe.Continuity.SceneStates {
		states[st.SceneID] = st
	}
	for i := range pipe.ShotList {
		sh := &pipe.ShotList[i]
		st, ok := states[sh.SceneID]
		if !ok {
			continue
		}
		if sh.LocationID == "" {
			sh.LocationID = st.LocationID
		}
		if sh.LocationLookID == "" {
			sh.LocationLookID = st.LocationLookID
		}
		for j := range sh.CastBindings {
			bind := &sh.CastBindings[j]
			if bind.LookID == "" {
				bind.LookID = st.CharacterLookIDs[bind.CharacterID]
			}
		}
		// Structured state notes are for continuity review, not generation text.
		if sh.ContinuityNotes == "" && len(st.CharacterStates) > 0 {
			sh.ContinuityNotes = compactStateNotes(st.CharacterStates)
		}
	}
}

// FinalizeEpisodeExit derives an immutable-in-spirit handoff from the latest
// approved episode facts/shots. It contains no generation prompt text.
func FinalizeEpisodeExit(pipe *ScriptPipeline) (*EpisodeExitState, error) {
	if pipe == nil || !pipe.Workflow.FactsApproved || len(pipe.ShotList) == 0 {
		return nil, fmt.Errorf("approved facts and shots are required before finalizing episode continuity")
	}
	if len(pipe.SceneIndex) == 0 {
		return nil, fmt.Errorf("episode has no scenes")
	}
	sourceEpisodeID := ""
	if pipe.ContinuityBridge != nil {
		sourceEpisodeID = strings.TrimSpace(pipe.ContinuityBridge.CurrentEpisodeID)
	}
	exit := &EpisodeExitState{
		SourceEpisodeID:  sourceEpisodeID,
		SourceVersionID:  pipe.VersionID,
		CharacterLookIDs: map[string]string{},
		CharacterStates:  map[string]string{},
		PropHolderIDs:    map[string]string{},
		PropStates:       map[string]string{},
		EndingSummary:    approvedExitSummary(pipe),
	}
	var states []ContinuityState
	if pipe.Continuity != nil {
		states = pipe.Continuity.SceneStates
	}
	if len(states) > 0 {
		last := states[len(states)-1]
		exit.LocationID = last.LocationID
		exit.LocationLookID = last.LocationLookID
		exit.EndingSummary = last.ExitNotes
		for k, v := range last.CharacterLookIDs {
			exit.CharacterLookIDs[k] = v
		}
		for k, v := range last.CharacterStates {
			exit.CharacterStates[k] = v
		}
		for k, v := range last.PropHolderIDs {
			exit.PropHolderIDs[k] = v
		}
		for k, v := range last.PropStates {
			exit.PropStates[k] = v
		}
	}
	if exit.EndingSummary == "" {
		var parts []string
		for _, sh := range pipe.ShotList {
			if sh.EndState != "" {
				parts = append(parts, sh.EndState)
			}
		}
		exit.EndingSummary = strings.Join(parts, " / ")
	}
	if exit.EndingSummary == "" {
		return nil, fmt.Errorf("episode ending summary is empty; review the final scene exit state")
	}
	return exit, nil
}

func approvedExitSummary(pipe *ScriptPipeline) string {
	if pipe == nil || pipe.EpisodeExit == nil {
		return ""
	}
	return strings.TrimSpace(pipe.EpisodeExit.EndingSummary)
}

func continuityStateForScene(pipe *ScriptPipeline, index int) *ContinuityState {
	if index < 0 || index >= len(pipe.SceneIndex) {
		return nil
	}
	sid := pipe.SceneIndex[index].SceneID
	if pipe.Continuity == nil {
		pipe.Continuity = &ContinuityReport{ArtifactID: "CONTINUITY_" + pipe.VersionID}
	}
	for i := range pipe.Continuity.SceneStates {
		if pipe.Continuity.SceneStates[i].SceneID == sid {
			return &pipe.Continuity.SceneStates[i]
		}
	}
	pipe.Continuity.SceneStates = append(pipe.Continuity.SceneStates, ContinuityState{SceneID: sid})
	return &pipe.Continuity.SceneStates[len(pipe.Continuity.SceneStates)-1]
}

func seedOpeningState(st *ContinuityState, seed *ContinuityBridge, pipe *ScriptPipeline) {
	if st.EntryNotes == "" {
		st.EntryNotes = seed.PreviousEndingSummary
	}
	// Only carry entities this episode knows. A previous episode's cast must not
	// become an "unknown character" blocker here.
	chars, props := continuityRoster(pipe)
	copyMissing(&st.CharacterLookIDs, filteredCopy(seed.ExitState.CharacterLookIDs, chars))
	copyMissing(&st.CharacterStates, filteredCopy(seed.ExitState.CharacterStates, chars))
	copyMissing(&st.PropHolderIDs, filteredCopy(seed.ExitState.PropHolderIDs, props))
	copyMissing(&st.PropStates, filteredCopy(seed.ExitState.PropStates, props))
}

func carryUnspecifiedSceneState(previousSceneID string, st *ContinuityState, pipe *ScriptPipeline) {
	var prev *ContinuityState
	if pipe.Continuity != nil {
		for i := range pipe.Continuity.SceneStates {
			if pipe.Continuity.SceneStates[i].SceneID == previousSceneID {
				prev = &pipe.Continuity.SceneStates[i]
				break
			}
		}
	}
	if prev == nil {
		return
	}
	copyMissing(&st.CharacterLookIDs, prev.CharacterLookIDs)
	copyMissing(&st.CharacterStates, prev.CharacterStates)
	copyMissing(&st.PropHolderIDs, prev.PropHolderIDs)
	copyMissing(&st.PropStates, prev.PropStates)
}

func copyMissing(dst *map[string]string, src map[string]string) {
	if len(src) == 0 {
		return
	}
	if *dst == nil {
		*dst = map[string]string{}
	}
	for k, v := range src {
		if strings.TrimSpace((*dst)[k]) == "" && strings.TrimSpace(v) != "" {
			(*dst)[k] = v
		}
	}
}

func continuityStatesInSceneOrder(pipe *ScriptPipeline) []ContinuityState {
	if pipe == nil || pipe.Continuity == nil {
		return nil
	}
	byID := map[string]ContinuityState{}
	for _, st := range pipe.Continuity.SceneStates {
		byID[st.SceneID] = st
	}
	out := make([]ContinuityState, 0, len(pipe.SceneIndex))
	for _, sc := range pipe.SceneIndex {
		if st, ok := byID[sc.SceneID]; ok {
			out = append(out, st)
		}
	}
	return out
}

func compactStateNotes(states map[string]string) string {
	keys := make([]string, 0, len(states))
	for k := range states {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+":"+states[k])
	}
	return strings.Join(parts, "; ")
}

func formatCurrentSceneState(pipe *ScriptPipeline, sceneID string) string {
	if pipe == nil || pipe.Continuity == nil {
		return "(unknown)"
	}
	for _, st := range pipe.Continuity.SceneStates {
		if st.SceneID == sceneID {
			b, _ := json.Marshal(st)
			return string(b)
		}
	}
	return "(unknown)"
}

// continuityRoster returns the character/prop ids this episode actually knows.
// A bridge from the previous episode can carry entities that are not in this
// episode at all; seeding them produces "unknown character" blockers that no
// LLM repair can legally fix. nil maps mean "registry not ready, do not filter".
// SanitizeContinuityRoster drops character ids this episode does not know from
// every scene state. Bridge leakage from another episode otherwise surfaces as
// "unknown character" blockers that no legal repair can fix. Props are left
// alone: a shot may legitimately reference a prop that is not registered yet.
func SanitizeContinuityRoster(pipe *ScriptPipeline) {
	if pipe == nil || pipe.Continuity == nil {
		return
	}
	chars, _ := continuityRoster(pipe)
	if chars == nil {
		return
	}
	for i := range pipe.Continuity.SceneStates {
		st := &pipe.Continuity.SceneStates[i]
		for id := range st.CharacterLookIDs {
			if !chars[id] {
				delete(st.CharacterLookIDs, id)
			}
		}
		for id := range st.CharacterStates {
			if !chars[id] {
				delete(st.CharacterStates, id)
			}
		}
	}
}

func continuityRoster(pipe *ScriptPipeline) (map[string]bool, map[string]bool) {
	if pipe == nil || pipe.EntityRegistry == nil {
		return nil, nil
	}
	chars := map[string]bool{}
	for _, c := range pipe.EntityRegistry.Characters {
		if id := strings.TrimSpace(c.CharacterID); id != "" {
			chars[id] = true
		}
	}
	if len(chars) == 0 {
		chars = nil
	}
	props := map[string]bool{}
	for _, p := range pipe.EntityRegistry.Props {
		if id := strings.TrimSpace(p.ElementID); id != "" {
			props[id] = true
		}
	}
	if len(props) == 0 {
		props = nil
	}
	return chars, props
}

func filteredCopy(src map[string]string, keep map[string]bool) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range src {
		if keep != nil && !keep[k] {
			continue
		}
		out[k] = v
	}
	return out
}

// formatContinuityContext renders the previous exit state for the story prompt,
// limited to entities this episode actually has, so the model cannot copy an
// absent character into the continuity report.
func formatContinuityContext(pipe *ScriptPipeline) string {
	if pipe == nil || pipe.ContinuityBridge == nil || !pipe.ContinuityBridge.HasState() {
		return "(none)"
	}
	bridge := pipe.ContinuityBridge
	chars, props := continuityRoster(pipe)
	value := struct {
		PreviousEpisodeID     string            `json:"previous_episode_id"`
		PreviousEndingSummary string            `json:"previous_ending_summary"`
		CharacterLookIDs      map[string]string `json:"character_look_ids,omitempty"`
		CharacterStates       map[string]string `json:"character_states,omitempty"`
		PropHolderIDs         map[string]string `json:"prop_holder_ids,omitempty"`
		PropStates            map[string]string `json:"prop_states,omitempty"`
		LocationID            string            `json:"location_id,omitempty"`
		LocationLookID        string            `json:"location_look_id,omitempty"`
	}{
		PreviousEpisodeID: bridge.PreviousEpisodeID, PreviousEndingSummary: bridge.PreviousEndingSummary,
		CharacterLookIDs: filteredCopy(bridge.ExitState.CharacterLookIDs, chars),
		CharacterStates:  filteredCopy(bridge.ExitState.CharacterStates, chars),
		PropHolderIDs:    filteredCopy(bridge.ExitState.PropHolderIDs, props),
		PropStates:       filteredCopy(bridge.ExitState.PropStates, props),
		LocationID:       bridge.ExitState.LocationID, LocationLookID: bridge.ExitState.LocationLookID,
	}
	state, _ := json.Marshal(value)
	return fmt.Sprintf("Previous episode ID: %s\nApproved ending summary: %s\nStructured exit state: %s\nRules: This is read-only opening context. The current numbered script is authoritative for events, dialogue, locations and explicit state changes. Never invent events from the summary, never copy prior script text, and surface conflicts for human review.",
		bridge.PreviousEpisodeID, bridge.PreviousEndingSummary, state)
}
