package scriptparse

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// ShotGroup is the only v4 video generation unit. Shots keep narrative, cut
// points, lineage and EDL positioning; groups carry the provider job. Legacy
// per-shot slot execution (t2v/i2v/flf/r2v/v2v, first/last-frame chains,
// animatics, draft double-run models) is removed.

// ShotGroupPlan is one deterministic group of contiguous locked shots.
type ShotGroupPlan struct {
	GroupID           string   `json:"group_id"`
	SceneID           string   `json:"scene_id"`
	ShotIDs           []string `json:"shot_ids"`
	DurationSec       float64  `json:"duration_sec"`
	ContinuityKey     string   `json:"continuity_key"`
	ReferenceAssets   []string `json:"reference_assets,omitempty"`
	NeedsAudioTrack   bool     `json:"needs_audio_track,omitempty"`
	ControlSemantic   string   `json:"control_semantic,omitempty"`
	InputManifestHash string   `json:"input_manifest_hash"`
}

// ShotGroupCompileResult is the deterministic media-phase compile output.
type ShotGroupCompileResult struct {
	Groups   []ShotGroupPlan          `json:"groups"`
	Compiled []port.CompiledOmniGroup `json:"compiled"`
	Warnings []string                 `json:"warnings,omitempty"`
}

// groupLimits are the verified model bounds the deterministic grouping obeys.
type groupLimits struct {
	maxDuration   float64
	maxReferences int
	multishot     bool
	audioDriven   bool
}

func limitsFromCapability(c port.OmniCapability) groupLimits {
	return groupLimits{
		maxDuration:   c.MaxGroupDuration,
		maxReferences: c.MaxReferences,
		multishot:     c.OmniMultishot,
		audioDriven:   c.AudioDriven,
	}
}

// continuityKey binds what a multishot group must keep consistent: the scene
// and its location look. Cast is intentionally NOT part of the key — a group
// carries the union of the cast looks it needs (bounded by max_references), so
// shot/reverse-shot dialogue scenes stay inside one multishot group instead of
// collapsing into one group per shot. Groups never cross scenes.
func continuityKey(sh ShotListItem) string {
	return sh.SceneID + "|" + sh.LocationID + ":" + sh.LocationLookID
}

// groupReferenceAssets collects the deterministic look/location reference
// bindings for a shot (existing fas_* assets only — never invented media).
func groupReferenceAssets(pipe *ScriptPipeline, sh ShotListItem) []port.OmniReference {
	var refs []port.OmniReference
	seen := map[string]bool{}
	add := func(assetID, role string) {
		if assetID == "" || seen[assetID] {
			return
		}
		seen[assetID] = true
		refs = append(refs, port.OmniReference{AssetRef: assetID, Kind: "image", Role: role})
	}
	for _, b := range sh.CastBindings {
		add(lookReferenceAsset(pipe, b.CharacterID, b.LookID), "look")
	}
	add(lookReferenceAsset(pipe, sh.LocationID, sh.LocationLookID), "location")
	return refs
}

// BuildShotGroups deterministically groups contiguous locked shots from the
// same scene sharing cast/looks/location look, respecting the verified model
// duration and reference limits. Models without a native multishot promise
// get single-shot groups — never a silent multi-shot submit.
func BuildShotGroups(pipe *ScriptPipeline, capability port.OmniCapability) ([]ShotGroupPlan, error) {
	if err := requireCurrentPipeline(pipe); err != nil {
		return nil, err
	}
	if !pipe.Workflow.ShotsApproved {
		return nil, fmt.Errorf("Gate 2 direction lock required before ShotGroup compilation")
	}
	if err := capability.Validate(); err != nil {
		return nil, err
	}
	limits := limitsFromCapability(capability)
	maxShots := len(pipe.ShotList)
	if !limits.multishot && !limits.audioDriven {
		maxShots = 1
	}
	var groups []ShotGroupPlan
	ordinalByScene := map[string]int{}
	var current *ShotGroupPlan
	var currentRefs []port.OmniReference
	var currentKeys string
	flush := func() {
		if current == nil {
			return
		}
		hash, err := shotGroupManifestHash(*current)
		if err == nil {
			current.InputManifestHash = hash
		}
		groups = append(groups, *current)
		current, currentRefs, currentKeys = nil, nil, ""
	}
	for _, sh := range pipe.ShotList {
		if sh.DurationSec <= 0 {
			return nil, fmt.Errorf("shot %s has no positive duration; fix Gate 2 first", sh.ShotID)
		}
		if sh.DurationSec > limits.maxDuration {
			return nil, fmt.Errorf("shot %s duration %gs exceeds model %s max group duration %gs; shorten the shot at Gate 2", sh.ShotID, sh.DurationSec, capability.ModelID, limits.maxDuration)
		}
		key := continuityKey(sh)
		refs := groupReferenceAssets(pipe, sh)
		needsAudio := sh.AudioPlan != nil && sh.AudioPlan.Mode == "post_tts_lipsync_pending"
		control := requestedShotSemantic(sh)
		if control != "" && !capability.Supports(port.GenerationSemantic(control)) {
			return nil, fmt.Errorf("shot %s requires %s but model %s does not support it; choose another model or remove the controlled binding", sh.ShotID, control, capability.ModelID)
		}
		if control != "" {
			maxShots = 1
		} else if current == nil || current.ControlSemantic != "" {
			maxShots = len(pipe.ShotList)
			if !limits.multishot && !limits.audioDriven {
				maxShots = 1
			}
		}
		startNew := current == nil ||
			control != "" && len(current.ShotIDs) > 0 ||
			current.ControlSemantic != control || current.SceneID != sh.SceneID ||
			currentKeys != key ||
			len(current.ShotIDs) >= maxShots ||
			current.DurationSec+sh.DurationSec > limits.maxDuration ||
			len(mergeGroupRefs(currentRefs, refs)) > limits.maxReferences ||
			(current.NeedsAudioTrack != needsAudio)
		if startNew {
			flush()
			ordinalByScene[sh.SceneID]++
			current = &ShotGroupPlan{
				GroupID:         fmt.Sprintf("SG_%s_%02d", sh.SceneID, ordinalByScene[sh.SceneID]),
				SceneID:         sh.SceneID,
				ContinuityKey:   key,
				NeedsAudioTrack: needsAudio,
				ControlSemantic: control,
			}
			currentRefs = nil
			currentKeys = key
		}
		current.ShotIDs = append(current.ShotIDs, sh.ShotID)
		current.DurationSec += sh.DurationSec
		current.NeedsAudioTrack = current.NeedsAudioTrack || needsAudio
		currentRefs = mergeGroupRefs(currentRefs, refs)
		for _, r := range currentRefs {
			if !containsString(current.ReferenceAssets, r.AssetRef) {
				current.ReferenceAssets = append(current.ReferenceAssets, r.AssetRef)
			}
		}
	}
	flush()
	if len(groups) == 0 {
		return nil, fmt.Errorf("no shots to group")
	}
	return groups, nil
}

func requestedShotSemantic(sh ShotListItem) string {
	if sh.ExecutionIR == nil {
		return ""
	}
	if sh.ExecutionIR.SourceVideoAssetRef != "" {
		return string(port.SemanticVideoExtend)
	}
	if sh.ExecutionIR.StartFrameAssetRef != "" || sh.ExecutionIR.EndFrameAssetRef != "" {
		return string(port.SemanticKeyframedShot)
	}
	return ""
}

func mergeGroupRefs(a, b []port.OmniReference) []port.OmniReference {
	out := append([]port.OmniReference(nil), a...)
	seen := map[string]bool{}
	for _, r := range out {
		seen[r.AssetRef] = true
	}
	for _, r := range b {
		if !seen[r.AssetRef] {
			seen[r.AssetRef] = true
			out = append(out, r)
		}
	}
	return out
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func shotGroupManifestHash(g ShotGroupPlan) (string, error) {
	// The manifest binds production inputs (scene content, cut order within the
	// scene, cast/look/location bindings, durations, reference assets, audio
	// strategy) — never the scene ordinal label. A pure cut reorder keeps the
	// same hash so locked_vnext reuses the already-ingested takes.
	value := struct {
		ShotIDs         []string `json:"shot_ids"`
		DurationSec     float64  `json:"duration_sec"`
		ContinuityKey   string   `json:"continuity_key"`
		ReferenceAssets []string `json:"reference_assets,omitempty"`
		NeedsAudioTrack bool     `json:"needs_audio_track,omitempty"`
		ControlSemantic string   `json:"control_semantic,omitempty"`
	}{
		ShotIDs:         sceneOrdinalFreeIDs(g.ShotIDs),
		DurationSec:     g.DurationSec,
		ContinuityKey:   sceneOrdinalFreeKey(g.ContinuityKey),
		ReferenceAssets: g.ReferenceAssets,
		NeedsAudioTrack: g.NeedsAudioTrack,
		ControlSemantic: g.ControlSemantic,
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return hashTextV4(string(raw)), nil
}

var sceneOrdinalLabel = regexp.MustCompile(`S\d{3}`)

// sceneOrdinalFreeIDs strips the scene-ordinal prefix from shot ids, keeping
// the within-scene cut ordinal (S001_SH01 → _SH01).
func sceneOrdinalFreeIDs(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = sceneOrdinalLabel.ReplaceAllString(id, "")
	}
	return out
}

// sceneOrdinalFreeKey strips the scene ordinal from the continuity key
// (S001|LOC:look|CHAR:look,… → |LOC:look|CHAR:look,…). Entity/look/location
// IDs are registry-scoped and never carry scene ordinals.
func sceneOrdinalFreeKey(key string) string {
	return sceneOrdinalLabel.ReplaceAllString(key, "")
}

// selectGroupSemantic picks the production intent from the verified capability
// and the group content. Fail loud when the model cannot carry the group.
func selectGroupSemantic(g ShotGroupPlan, capability port.OmniCapability, requested string, hasRefs bool) (port.GenerationSemantic, error) {
	if requested != "" {
		sem, err := port.ParseGenerationSemantic(requested)
		if err != nil {
			return "", err
		}
		if g.ControlSemantic != "" && sem != port.GenerationSemantic(g.ControlSemantic) {
			return "", fmt.Errorf("group %s requires %s from its execution IR; cannot override with %s", g.GroupID, g.ControlSemantic, sem)
		}
		if !capability.Supports(sem) {
			return "", fmt.Errorf("model %s does not declare capability %s", capability.ModelID, sem)
		}
		if len(g.ShotIDs) > 1 && sem == port.SemanticReferenceGroup {
			return "", fmt.Errorf("group %s has %d shots; reference_group does not promise native multishot", g.GroupID, len(g.ShotIDs))
		}
		return sem, nil
	}
	if g.ControlSemantic != "" {
		sem := port.GenerationSemantic(g.ControlSemantic)
		if !capability.Supports(sem) {
			return "", fmt.Errorf("group %s requires %s but model %s does not support it; no silent fallback", g.GroupID, sem, capability.ModelID)
		}
		return sem, nil
	}
	if g.NeedsAudioTrack {
		if !capability.AudioDriven {
			return "", fmt.Errorf("group %s needs a deterministic audio track (post_tts) but model %s has no audio_driven capability", g.GroupID, capability.ModelID)
		}
		return port.SemanticAudioDriven, nil
	}
	if len(g.ShotIDs) > 1 {
		if !capability.OmniMultishot {
			return "", fmt.Errorf("group %s has %d shots but model %s has no omni_multishot capability", g.GroupID, len(g.ShotIDs), capability.ModelID)
		}
		return port.SemanticOmniMultishot, nil
	}
	if capability.ReferenceGroup && hasRefs {
		return port.SemanticReferenceGroup, nil
	}
	if capability.OmniMultishot {
		return port.SemanticOmniMultishot, nil
	}
	return "", fmt.Errorf("model %s cannot execute group %s", capability.ModelID, g.GroupID)
}

// groupInput converts one locked group + its shots into the canonical compiler
// input. Dialogue text is locked script text; timing is shot-relative.
func groupInput(pipe *ScriptPipeline, g ShotGroupPlan) (port.OmniGroupInput, error) {
	input := port.OmniGroupInput{
		GroupID:       g.GroupID,
		GroupVersion:  pipe.VersionID,
		SceneRef:      g.SceneID,
		InputManifest: g.InputManifestHash,
	}
	var negative []string
	for _, shotID := range g.ShotIDs {
		sh := shotByID(pipe, shotID)
		if sh == nil {
			return input, fmt.Errorf("group %s references unknown shot %s", g.GroupID, shotID)
		}
		in := port.OmniShotInput{
			ShotRef:       sh.ShotID,
			SceneRef:      sh.SceneID,
			DurationSec:   sh.DurationSec,
			Framing:       strings.TrimSpace(sh.ShotSize + " " + sh.CameraAngle),
			Action:        sh.VisualAction,
			Camera:        sh.CameraMovement,
			ContinuityKey: g.ContinuityKey,
		}
		if sh.ExecutionIR != nil {
			in.StartFrameAssetRef = sh.ExecutionIR.StartFrameAssetRef
			in.EndFrameAssetRef = sh.ExecutionIR.EndFrameAssetRef
			in.SourceVideoAssetRef = sh.ExecutionIR.SourceVideoAssetRef
		}
		if action := ExecutionIRPrompt(sh.ExecutionIR); action != "" {
			in.Action = strings.TrimSpace(sh.VisualAction + "\n" + action)
		}
		if sh.AudioPlan != nil {
			in.AudioIntent = sh.AudioPlan.Mode
			in.Ambience = sh.AudioPlan.Ambience
			if in.AudioIntent == "post_tts_lipsync_pending" {
				in.AudioIntent = "native_audio" // deterministic track drives the group
			}
		}
		for _, line := range sh.DialogueLines {
			in.Dialogue = append(in.Dialogue, port.OmniDialogueInput{
				OccurrenceID: line.OccurrenceID, Text: line.Text, SpeakerRef: line.SpeakerID,
				StartSec: line.StartSec, EndSec: line.EndSec, Delivery: line.Delivery,
				EstimatedSec: line.EstimatedSec,
			})
		}
		for _, b := range sh.CastBindings {
			in.CastRefs = append(in.CastRefs, b.CharacterID+":"+b.LookID)
		}
		in.LocationRef = sh.LocationID + ":" + sh.LocationLookID
		input.Shots = append(input.Shots, in)
		for _, gp := range pipe.GenPackages {
			if gp.ShotID == sh.ShotID && strings.TrimSpace(gp.NegativePrompt) != "" {
				negative = append(negative, gp.NegativePrompt)
			}
		}
	}
	input.References = groupReferenceAssetsForPlan(pipe, g)
	input.NegativePrompt = strings.Join(dedupeStrings(negative), "\n")
	return input, nil
}

func groupReferenceAssetsForPlan(pipe *ScriptPipeline, g ShotGroupPlan) []port.OmniReference {
	var refs []port.OmniReference
	for _, shotID := range g.ShotIDs {
		if sh := shotByID(pipe, shotID); sh != nil {
			refs = mergeGroupRefs(refs, groupReferenceAssets(pipe, *sh))
		}
	}
	return refs
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// CompileShotGroups deterministically compiles every locked group into a typed
// OmniVideoRequest. audioTracks supplies the deterministic TTS tracks required
// by audio_driven groups (keyed by group id); missing tracks fail loud.
// repairNotes injects one semantic repair round's findings per group.
func CompileShotGroups(pipe *ScriptPipeline, modelProfile string, capability port.OmniCapability, semantic string, audioTracks map[string]*port.OmniAudioTrack, repairNotes map[string]string) (*ShotGroupCompileResult, error) {
	groups, err := BuildShotGroups(pipe, capability)
	if err != nil {
		return nil, err
	}
	result := &ShotGroupCompileResult{Groups: groups}
	for _, g := range groups {
		input, err := groupInput(pipe, g)
		if err != nil {
			return nil, err
		}
		input.RepairNote = repairNotes[g.GroupID]
		sem, err := selectGroupSemantic(g, capability, semantic, len(input.References) > 0)
		if err != nil {
			return nil, err
		}
		if capability.FramesExcludeReferences && sem == port.SemanticKeyframedShot {
			for _, ref := range input.References {
				if ref.Role != "start_frame" && ref.Role != "end_frame" {
					return nil, fmt.Errorf("group %s: model %s temporal frames are exclusive with reference media; split the group, unbind the frames, or choose a model that combines them", g.GroupID, capability.ModelID)
				}
			}
		}
		if sem == port.SemanticAudioDriven {
			track := audioTracks[g.GroupID]
			if track == nil {
				return nil, fmt.Errorf("group %s is audio_driven but no deterministic audio track was provided; generate the TTS track first (fake audio is not allowed)", g.GroupID)
			}
			input.AudioTrack = track
		}
		compiled, err := port.CompileOmniGroup(input, sem, modelProfile, capability)
		if err != nil {
			return nil, fmt.Errorf("group %s: %w", g.GroupID, err)
		}
		result.Compiled = append(result.Compiled, *compiled)
		result.Warnings = append(result.Warnings, compiled.Warnings...)
	}
	return result, nil
}
