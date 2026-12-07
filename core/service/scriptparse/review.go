package scriptparse

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// ReviewFinding describes a machine-checkable repair review failure.
type ReviewFinding struct {
	FindingID       string `json:"finding_id"`
	Stage           string `json:"stage"`
	ArtifactID      string `json:"artifact_id,omitempty"`
	ArtifactVersion string `json:"artifact_version,omitempty"`
	FieldPath       string `json:"field_path,omitempty"`
	Severity        string `json:"severity"`
	Category        string `json:"category"`
	Evidence        string `json:"evidence,omitempty"`
	Expected        any    `json:"expected,omitempty"`
	Actual          any    `json:"actual,omitempty"`
	RepairMode      string `json:"repair_mode"`
	Status          string `json:"status"`
}

// ArtifactFieldChange is one proposed, path-scoped artifact mutation.
type ArtifactFieldChange struct {
	Path   string `json:"path"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// ArtifactPatch is a reviewable set of changes against one artifact version.
type ArtifactPatch struct {
	PatchID     string                `json:"patch_id"`
	BaseVersion string                `json:"base_version"`
	ArtifactID  string                `json:"artifact_id"`
	Changes     []ArtifactFieldChange `json:"changes"`
	GeneratedBy string                `json:"generated_by,omitempty"`
}

// StoryEventSnapshot retains the source event and its source location.
type StoryEventSnapshot struct {
	SourceEvent     string `json:"source_event"`
	SourceStartLine int    `json:"source_start_line,omitempty"`
	SourceEndLine   int    `json:"source_end_line,omitempty"`
}

// StoryDialogueSnapshot retains dialogue canon independently of performance expansion.
type StoryDialogueSnapshot struct {
	Text        string `json:"text"`
	SpeakerID   string `json:"speaker_id,omitempty"`
	SpeakerName string `json:"speaker_name,omitempty"`
}

// CastIdentitySnapshot retains identity and relationship-relevant registry canon.
type CastIdentitySnapshot struct {
	Name                string   `json:"name"`
	Aliases             []string `json:"aliases,omitempty"`
	Role                string   `json:"role,omitempty"`
	Basis               string   `json:"basis,omitempty"`
	ExistingCharacterID string   `json:"existing_character_id,omitempty"`
	AgeRange            string   `json:"age_range,omitempty"`
	GenderPresentation  string   `json:"gender_presentation,omitempty"`
	IdentityBaseline    string   `json:"identity_baseline,omitempty"`
	VisualIdentity      string   `json:"visual_identity,omitempty"`
	VoiceManner         string   `json:"voice_manner,omitempty"`
	VoiceID             string   `json:"voice_id,omitempty"`
	VoicePresetID       string   `json:"voice_preset_id,omitempty"`
	VoiceDescription    string   `json:"voice_description,omitempty"`
}

type breakdownStoryCanon struct {
	StoryTime           string               `json:"story_time,omitempty"`
	StoryDay            string               `json:"story_day,omitempty"`
	LocationID          string               `json:"location_id,omitempty"`
	LocationLookID      string               `json:"location_look_id,omitempty"`
	CastPresent         []string             `json:"cast_present,omitempty"`
	CastPresentIDs      []string             `json:"cast_present_ids,omitempty"`
	MentionedNotPresent []string             `json:"mentioned_not_present,omitempty"`
	DialogueOccurrences []DialogueOccurrence `json:"dialogue_occurrences,omitempty"`
	ActionOccurrences   []ActionOccurrence   `json:"action_occurrences,omitempty"`
	StateDeltas         []SceneStateDelta    `json:"state_deltas,omitempty"`
}

// StoryInvariantSnapshot captures facts that production-field expansion must not alter.
// Production details such as camera, lighting, performance, sound, and micro actions
// intentionally live outside this snapshot.
type StoryInvariantSnapshot struct {
	SourceEvents       map[string]StoryEventSnapshot    `json:"source_events,omitempty"`
	Dialogue           map[string]StoryDialogueSnapshot `json:"dialogue,omitempty"`
	CastIdentity       map[string]CastIdentitySnapshot  `json:"cast_identity,omitempty"`
	ContinuityState    map[string]ContinuityState       `json:"continuity_state,omitempty"`
	EpisodeExit        *EpisodeExitState                `json:"episode_exit,omitempty"`
	ContinuityBridge   *EpisodeExitState                `json:"continuity_bridge,omitempty"`
	StoryFacts         map[string]any                   `json:"story_facts,omitempty"`
	LockedValues       map[string]any                   `json:"locked_values,omitempty"`
	UserAuthoredValues map[string]any                   `json:"user_authored_values,omitempty"`
}

// CaptureStoryInvariantSnapshot takes a detached snapshot of story canon.
func CaptureStoryInvariantSnapshot(pipe *ScriptPipeline) StoryInvariantSnapshot {
	snap := StoryInvariantSnapshot{
		SourceEvents:       map[string]StoryEventSnapshot{},
		Dialogue:           map[string]StoryDialogueSnapshot{},
		CastIdentity:       map[string]CastIdentitySnapshot{},
		ContinuityState:    map[string]ContinuityState{},
		StoryFacts:         map[string]any{},
		LockedValues:       map[string]any{},
		UserAuthoredValues: map[string]any{},
	}
	if pipe == nil {
		return snap
	}
	for sceneID, artifact := range pipe.SceneArtifacts {
		if artifact == nil {
			continue
		}
		if artifact.Analysis != nil {
			for _, beat := range artifact.Analysis.Beats {
				key := sceneID + "/" + beat.BeatID
				snap.SourceEvents[key] = StoryEventSnapshot{
					SourceEvent: beat.SourceEvent, SourceStartLine: beat.SourceStartLine, SourceEndLine: beat.SourceEndLine,
				}
			}
		}
		if artifact.Breakdown != nil {
			snap.StoryFacts["breakdown_canon/"+sceneID] = breakdownStoryCanon{
				StoryTime: artifact.Breakdown.StoryTime, StoryDay: artifact.Breakdown.StoryDay,
				LocationID: artifact.Breakdown.LocationID, LocationLookID: artifact.Breakdown.LocationLookID,
				CastPresentIDs: artifact.Breakdown.CastPresentIDs, CastPresent: artifact.Breakdown.CastPresent,
				MentionedNotPresent: artifact.Breakdown.MentionedNotPresent,
				DialogueOccurrences: artifact.Breakdown.DialogueOccurrences, ActionOccurrences: artifact.Breakdown.ActionOccurrences,
				StateDeltas: artifact.Breakdown.StateDeltas,
			}
		}
	}
	for _, shot := range pipe.ShotList {
		if strings.TrimSpace(shot.Dialogue) != "" {
			snap.Dialogue[shot.ShotID+"/text"] = StoryDialogueSnapshot{Text: shot.Dialogue}
		}
		for i, line := range shot.DialogueLines {
			key := fmt.Sprintf("%s/lines[%d]", shot.ShotID, i)
			snap.Dialogue[key] = StoryDialogueSnapshot{Text: line.Text, SpeakerID: line.SpeakerID, SpeakerName: line.SpeakerName}
		}
	}
	if pipe.EntityRegistry != nil {
		for _, character := range pipe.EntityRegistry.Characters {
			snap.CastIdentity[character.CharacterID] = CastIdentitySnapshot{
				Name: character.Name, Aliases: append([]string(nil), character.Aliases...), Role: character.Role,
				Basis: character.Basis, ExistingCharacterID: character.ExistingCharacterID, AgeRange: character.AgeRange,
				GenderPresentation: character.GenderPresentation, IdentityBaseline: character.IdentityBaseline,
				VisualIdentity: character.VisualIdentity, VoiceManner: character.VoiceManner, VoiceID: character.VoiceID,
				VoicePresetID: character.VoicePresetID, VoiceDescription: character.VoiceDescription,
			}
		}
	}
	if pipe.Continuity != nil {
		for _, state := range pipe.Continuity.SceneStates {
			snap.ContinuityState[state.SceneID] = *cloneJSONValue(state, &ContinuityState{})
		}
	}
	if pipe.EpisodeExit != nil {
		snap.EpisodeExit = cloneJSONValue(*pipe.EpisodeExit, &EpisodeExitState{})
	}
	if pipe.ContinuityBridge != nil {
		snap.ContinuityBridge = cloneJSONValue(pipe.ContinuityBridge.ExitState, &EpisodeExitState{})
	}
	captureExplicitValues(pipe, "locked", snap.LockedValues)
	captureExplicitValues(pipe, "user_authored", snap.UserAuthoredValues)
	captureApprovedValues(pipe, snap.LockedValues)
	return snap
}

// ValidateArtifactPatch validates requested-path scope and immutable identity fields.
// It deliberately does not judge whether proposed production content has unique evidence.
func ValidateArtifactPatch(patch ArtifactPatch, requestedPaths []string) []ReviewFinding {
	allowed := make(map[string]bool, len(requestedPaths))
	for _, path := range requestedPaths {
		if path = strings.TrimSpace(path); path != "" {
			allowed[path] = true
		}
	}
	var findings []ReviewFinding
	seen := map[string]bool{}
	for _, change := range patch.Changes {
		path := strings.TrimSpace(change.Path)
		if path == "" || !allowed[path] || seen[path] {
			category := "field_path_not_allowed"
			expected := any(strings.Join(requestedPaths, ", "))
			if path == "" {
				category = "field_path_required"
				expected = "non-empty requested field path"
			} else if seen[path] {
				category = "duplicate_field_path"
				expected = "one change per requested field path"
			}
			findings = append(findings, newReviewFinding(patch, path, category, "only requested field paths may change", expected, change.After))
		}
		seen[path] = true
		findings = append(findings, immutableIDFindings(patch, path, change.Before, change.After)...)
	}
	for i := range findings {
		findings[i].FindingID = fmt.Sprintf("REVIEW_PATCH_%03d", i+1)
	}
	return findings
}

// DetectStoryInvariantDrift compares canon before a proposed repair is applied.
func DetectStoryInvariantDrift(before, after *ScriptPipeline) []ReviewFinding {
	return CompareStoryInvariantSnapshots(CaptureStoryInvariantSnapshot(before), CaptureStoryInvariantSnapshot(after))
}

// CompareStoryInvariantSnapshots reports additions, removals, and edits of captured canon.
func CompareStoryInvariantSnapshots(before, after StoryInvariantSnapshot) []ReviewFinding {
	var findings []ReviewFinding
	compareInvariantMap(&findings, "source_event", "SCENE_ANALYSIS", before.SourceEvents, after.SourceEvents)
	compareInvariantMap(&findings, "dialogue", "SHOT", before.Dialogue, after.Dialogue)
	compareInvariantMap(&findings, "cast_identity", "ENTITY_REGISTRY", before.CastIdentity, after.CastIdentity)
	compareInvariantMap(&findings, "continuity_state", "CONTINUITY", before.ContinuityState, after.ContinuityState)
	compareInvariantMap(&findings, "story_fact", "", before.StoryFacts, after.StoryFacts)
	compareInvariantMap(&findings, "locked_value", "", before.LockedValues, after.LockedValues)
	compareInvariantMap(&findings, "user_authored_value", "", before.UserAuthoredValues, after.UserAuthoredValues)
	if !reflect.DeepEqual(before.EpisodeExit, after.EpisodeExit) {
		findings = append(findings, invariantFinding("episode_exit", "EPISODE_EXIT", before.EpisodeExit, after.EpisodeExit))
	}
	if !reflect.DeepEqual(before.ContinuityBridge, after.ContinuityBridge) {
		findings = append(findings, invariantFinding("continuity_bridge", "CONTINUITY_BRIDGE", before.ContinuityBridge, after.ContinuityBridge))
	}
	for i := range findings {
		findings[i].FindingID = fmt.Sprintf("REVIEW_INVARIANT_%03d", i+1)
	}
	return findings
}

func compareInvariantMap[T any](findings *[]ReviewFinding, category, artifactID string, before, after map[string]T) {
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		oldValue, oldOK := before[key]
		newValue, newOK := after[key]
		if oldOK == newOK && reflect.DeepEqual(oldValue, newValue) {
			continue
		}
		var expected, actual any
		if oldOK {
			expected = oldValue
		}
		if newOK {
			actual = newValue
		}
		*findings = append(*findings, invariantFinding(category+"/"+key, artifactID, expected, actual))
	}
}

func invariantFinding(path, artifactID string, expected, actual any) ReviewFinding {
	return ReviewFinding{
		Stage: "repair", ArtifactID: artifactID, FieldPath: path, Severity: "blocker",
		Category: "story_invariant_drift", Evidence: "story canon, dialogue, continuity, or protected values changed",
		Expected: expected, Actual: actual, RepairMode: "story_review", Status: "open",
	}
}

func newReviewFinding(patch ArtifactPatch, path, category, evidence string, expected, actual any) ReviewFinding {
	return ReviewFinding{
		Stage: "repair", ArtifactID: patch.ArtifactID, ArtifactVersion: patch.BaseVersion,
		FieldPath: path, Severity: "blocker", Category: category, Evidence: evidence,
		Expected: expected, Actual: actual, RepairMode: "manual_review", Status: "open",
	}
}

var immutableIDFields = map[string]bool{
	"artifact_id": true, "scene_id": true, "character_id": true, "location_id": true,
	"element_id": true, "beat_id": true, "shot_id": true, "package_id": true,
	"look_id": true, "voice_id": true, "occurrence_id": true, "artifact_version": true,
	"reference_asset_id": true,
}

// A shot's cast binding look_id is a selectable reference, not the identity of
// the look artifact. Repairs may reassign a shot to another valid look.
func isImmutableIDField(path, key string) bool {
	if !immutableIDFields[key] {
		return false
	}
	// References are rebindable; identity is not. A repair may point a shot at
	// the correct location, look, prop, cast member or voice without changing
	// what that entity IS. Registry identity fields stay immutable.
	switch key {
	case "look_id", "character_id":
		return !(strings.Contains(path, "cast_bindings") || strings.Contains(path, "performance_plans") || strings.Contains(path, "subjects"))
	case "location_id", "location_look_id", "voice_id", "reference_asset_id":
		return !strings.Contains(path, "shot_list[")
	default:
		return true
	}
}

func immutableIDFindings(patch ArtifactPatch, path string, before, after any) []ReviewFinding {
	var findings []ReviewFinding
	var walk func(string, any, any)
	walk = func(currentPath string, oldValue, newValue any) {
		oldMap, oldIsMap := oldValue.(map[string]any)
		newMap, newIsMap := newValue.(map[string]any)
		if oldIsMap && newIsMap {
			keys := map[string]bool{}
			for key := range oldMap {
				keys[key] = true
			}
			for key := range newMap {
				keys[key] = true
			}
			ordered := make([]string, 0, len(keys))
			for key := range keys {
				ordered = append(ordered, key)
			}
			sort.Strings(ordered)
			for _, key := range ordered {
				oldChild, oldOK := oldMap[key]
				newChild, newOK := newMap[key]
				if isImmutableIDField(currentPath, key) && oldOK && newOK && !reflect.DeepEqual(oldChild, newChild) {
					identityPath := key
					if currentPath != "" {
						identityPath = currentPath + "." + key
					}
					findings = append(findings, newReviewFinding(patch, identityPath, "immutable_id_changed", "artifact identity fields cannot be changed by a repair", oldChild, newChild))
					continue
				}
				nextPath := key
				if currentPath != "" {
					nextPath = currentPath + "." + key
				}
				walk(nextPath, oldChild, newChild)
			}
			return
		}
		oldArray, oldIsArray := oldValue.([]any)
		newArray, newIsArray := newValue.([]any)
		if oldIsArray && newIsArray {
			for i := 0; i < len(oldArray) && i < len(newArray); i++ {
				walk(fmt.Sprintf("%s[%d]", currentPath, i), oldArray[i], newArray[i])
			}
		}
	}
	walk(path, normalizeJSONValue(before), normalizeJSONValue(after))
	if leaf := pathLeaf(path); isImmutableIDField(path, leaf) && !reflect.DeepEqual(before, after) {
		findings = append(findings, newReviewFinding(patch, path, "immutable_id_changed", "artifact identity fields cannot be changed by a repair", before, after))
	}
	return findings
}

func pathLeaf(path string) string {
	path = strings.TrimSpace(path)
	if index := strings.LastIndex(path, "."); index >= 0 {
		path = path[index+1:]
	}
	if index := strings.LastIndex(path, "["); index >= 0 && strings.HasSuffix(path, "]") {
		path = path[:index]
	}
	return path
}

func normalizeJSONValue(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var normalized any
	if json.Unmarshal(raw, &normalized) != nil {
		return value
	}
	return normalized
}

func cloneJSONValue[T any](value T, target *T) *T {
	raw, err := json.Marshal(value)
	if err != nil || json.Unmarshal(raw, target) != nil {
		copy := value
		return &copy
	}
	return target
}

func captureExplicitValues(value any, kind string, destination map[string]any) {
	normalized, ok := normalizeJSONValue(value).(map[string]any)
	if !ok {
		return
	}
	var walk func(string, map[string]any)
	walk = func(prefix string, object map[string]any) {
		for key, child := range object {
			path := key
			if prefix != "" {
				path = prefix + "." + key
			}
			if key == kind || key == kind+"_values" {
				destination[path] = normalizeJSONValue(child)
			}
			if childMap, ok := child.(map[string]any); ok {
				walk(path, childMap)
			}
		}
	}
	walk("", normalized)
}

func captureApprovedValues(pipe *ScriptPipeline, destination map[string]any) {
	if pipe.StoryMap != nil && pipe.StoryMap.ReviewStatus == ReviewApproved {
		destination["STORY_MAP"] = normalizeJSONValue(pipe.StoryMap)
	}
	for sceneID, artifact := range pipe.SceneArtifacts {
		if artifact == nil {
			continue
		}
		if artifact.Breakdown != nil && artifact.Breakdown.ReviewStatus == ReviewApproved {
			destination["SCENE_BREAKDOWN_"+sceneID] = normalizeJSONValue(artifact.Breakdown)
		}
		if artifact.Analysis != nil && artifact.Analysis.ReviewStatus == ReviewApproved {
			destination["SCENE_ANALYSIS_"+sceneID] = normalizeJSONValue(artifact.Analysis)
		}
	}
	for _, shot := range pipe.ShotList {
		if shot.ReviewStatus == ReviewApproved {
			destination["SHOT_"+shot.ShotID] = normalizeJSONValue(shot)
		}
	}
	for _, generationPackage := range pipe.GenPackages {
		if generationPackage.ReviewStatus == ReviewApproved {
			destination["GENERATION_PACKAGE_"+generationPackage.PackageID] = normalizeJSONValue(generationPackage)
		}
	}
}
