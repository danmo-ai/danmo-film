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
			seedOpeningState(st, seed)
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

func seedOpeningState(st *ContinuityState, seed *ContinuityBridge) {
	if st.EntryNotes == "" {
		st.EntryNotes = seed.PreviousEndingSummary
	}
	copyMissing(&st.CharacterLookIDs, seed.ExitState.CharacterLookIDs)
	copyMissing(&st.CharacterStates, seed.ExitState.CharacterStates)
	copyMissing(&st.PropHolderIDs, seed.ExitState.PropHolderIDs)
	copyMissing(&st.PropStates, seed.ExitState.PropStates)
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

func formatContinuityContext(bridge *ContinuityBridge) string {
	if bridge == nil || !bridge.HasState() {
		return "(none)"
	}
	state, _ := json.Marshal(bridge.ExitState)
	return fmt.Sprintf("Previous episode ID: %s\nApproved ending summary: %s\nStructured exit state: %s\nRules: This is read-only opening context. The current numbered script is authoritative for events, dialogue, locations and explicit state changes. Never invent events from the summary, never copy prior script text, and surface conflicts for human review.",
		bridge.PreviousEpisodeID, bridge.PreviousEndingSummary, state)
}
