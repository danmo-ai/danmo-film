package scriptparse

import (
	"context"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/domain/jsonout"
	"github.com/danmo-ai/danmo-film/core/port"
)

type ProgressEvent struct {
	Stage      string          `json:"stage"`
	SceneID    string          `json:"scene_id,omitempty"`
	Message    string          `json:"message"`
	Pct        int             `json:"pct,omitempty"`
	Checkpoint bool            `json:"checkpoint,omitempty"`
	Pipeline   *ScriptPipeline `json:"script_pipeline,omitempty"`
}
type StageProgressFn func(ProgressEvent)
type ProcessOpts struct {
	ScriptText         string
	Title              string
	Locale             string
	Model              string
	Existing           *ScriptPipeline
	ExistingRoster     *ExistingRoster
	ContinuityBridge   *ContinuityBridge
	ReviewOnly         bool
	TargetDurationSec  float64
	SegmentDurationSec float64
	MaxClipSec         float64
	OnlySceneIDs       []string
	OnlyShotIDs        []string
	Artifacts          ArtifactStore
	StageRunID         string
	// RunID is the operator-visible parse run (prun_...). Every provider call
	// made for this run is stamped with it, so the model log can show one
	// aggregated row per parse and expand its internal rounds.
	RunID              string
	RerunStage         string
	Instruction        string
	// DirectorProfileID optionally overrides the story layer's directing preset
	// for this run (hook_fast, emotional_close, action_clean, ...).
	DirectorProfileID string
	// SceneHints carries a validated scene split produced by the script
	// normalization entry, so prose keeps its line-referenced scene index
	// instead of falling back to one giant scene.
	SceneHints []SceneHint
}

func emit(on StageProgressFn, stage, sceneID, msg string, pct int) {
	if on != nil {
		on(ProgressEvent{Stage: stage, SceneID: sceneID, Message: msg, Pct: pct})
	}
}
func emitCheckpoint(on StageProgressFn, pipe *ScriptPipeline, stage string, pct int) {
	if on != nil && pipe != nil {
		on(ProgressEvent{Stage: stage, Message: "checkpoint", Pct: pct, Checkpoint: true, Pipeline: pipe})
	}
}
func storyMapPrompt(pipe *ScriptPipeline, existing *ExistingRoster) string {
	idx := make([]string, 0, len(pipe.SceneIndex))
	for _, sc := range pipe.SceneIndex {
		idx = append(idx, fmt.Sprintf("%s %s (L%d-L%d)", sc.SceneID, sc.Heading, sc.SourceStartLine, sc.SourceEndLine))
	}
	return fmt.Sprintf("Title: %s\nScene index:\n%s\nPrevious episode:\n%s\nNumbered script:\n%s\nCatalog:\n%s\n%s", pipe.Title, strings.Join(idx, "\n"), formatContinuityContext(pipe.ContinuityBridge), pipe.SourceDocument.NumberedText, formatExistingRosterBlock(existing), localeBlock(pipe.Locale))
}
func mergeShotListsBySceneOrder(index []SceneIndexEntry, kept, neu []ShotListItem) []ShotListItem {
	byScene := map[string][]ShotListItem{}
	for _, sh := range append(append([]ShotListItem{}, kept...), neu...) {
		byScene[sh.SceneID] = append(byScene[sh.SceneID], sh)
	}
	var out []ShotListItem
	for _, sc := range index {
		out = append(out, byScene[sc.SceneID]...)
	}
	return out
}
func mergeGenPackagesByShotOrder(shots []ShotListItem, kept, generated []GenerationPackage) []GenerationPackage {
	byShot := map[string]GenerationPackage{}
	for _, p := range append(append([]GenerationPackage{}, kept...), generated...) {
		byShot[p.ShotID] = p
	}
	out := make([]GenerationPackage, 0, len(byShot))
	for _, sh := range shots {
		if p, ok := byShot[sh.ShotID]; ok {
			out = append(out, p)
			delete(byShot, sh.ShotID)
		}
	}
	return out
}
func numberedSlice(lines []string, start, end int) string {
	if start < 1 {
		start = 1
	}
	if end > len(lines) {
		end = len(lines)
	}
	if start > end {
		return ""
	}
	var out []string
	for i := start; i <= end; i++ {
		out = append(out, fmt.Sprintf("L%d %s", i, lines[i-1]))
	}
	return strings.Join(out, "\n")
}
func mergePropsFromBreakdown(pipe *ScriptPipeline, bd *SceneBreakdown) {
	if pipe.EntityRegistry == nil || bd == nil {
		return
	}
	for _, el := range bd.Elements {
		if el.Category != "prop" && el.Category != "wardrobe" {
			continue
		}
		found := false
		for _, p := range pipe.EntityRegistry.Props {
			if p.ElementID == el.ElementID || p.Name == el.Name {
				found = true
				break
			}
		}
		if !found {
			pipe.EntityRegistry.Props = append(pipe.EntityRegistry.Props, RegistryProp{ElementID: el.ElementID, Decision: DecisionCreate, Scope: ScopeEpisode, Name: el.Name, Description: el.Description, Category: el.Category, SceneIDs: []string{bd.SceneID}, Basis: firstNonEmpty(el.Basis, "explicit"), ReviewStatus: ReviewPending})
		}
	}
}
func firstNonEmptySlice(a, b []string) []string {
	if len(a) > 0 {
		return a
	}
	return b
}
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Remaining pure response parsers are shared by the v3 scene contract and
// focused unit tests; none of them schedule an LLM call.
func parsePerformancePlans(sh ShotListItem, rows []map[string]any) []PerformancePlan {
	allowed := map[string]bool{}
	for _, b := range sh.CastBindings {
		allowed[b.CharacterID] = true
	}
	var out []PerformancePlan
	for _, row := range rows {
		id := asString(row["character_id"])
		if !allowed[id] {
			continue
		}
		p := PerformancePlan{CharacterID: id, StartPose: asString(row["start_pose"]), EndPose: asString(row["end_pose"]), GazeTarget: asString(row["gaze_target"]), StartExpression: asString(row["start_expression"]), EndExpression: asString(row["end_expression"]), HandPropAction: asString(row["hand_prop_action"]), Provenance: Provenance{Basis: "proposed", GeneratedBy: "scene_direction", AnchorRefs: []string{sh.ShotID}}}
		last := 0.0
		for _, raw := range asMaps(row["action_beats"]) {
			start, end := asFloat(raw["start_sec"], 0), asFloat(raw["end_sec"], 0)
			if start < last || end <= start || end > sh.DurationSec {
				continue
			}
			p.ActionBeats = append(p.ActionBeats, ActionBeat{StartSec: start, EndSec: end, Action: asString(raw["action"]), MicroAction: asString(raw["micro_action"]), Expression: asString(raw["expression"])})
			last = end
		}
		out = append(out, p)
	}
	return out
}
func dialogueLinesFromResponse(pipe *ScriptPipeline, bd *SceneBreakdown, rows []map[string]any, fallback string) []DialogueLine {
	var out []DialogueLine
	used := map[string]bool{}
	for _, row := range rows {
		id, speaker, text := asString(row["occurrence_id"]), asString(row["speaker_id"]), asString(row["text"])
		if id != "" && bd != nil {
			for _, source := range bd.DialogueOccurrences {
				if source.OccurrenceID == id && !used[id] {
					used[id] = true
					speaker, text = source.SpeakerID, source.Text
					break
				}
			}
		}
		if text == "" || characterByID(pipe, speaker) == nil {
			continue
		}
		out = append(out, DialogueLine{OccurrenceID: id, Text: text, SpeakerID: speaker, SpeakerName: characterName(pipe, speaker), StartSec: asFloat(row["start_sec"], 0), EndSec: asFloat(row["end_sec"], 0), Delivery: firstNonEmpty(asString(row["delivery"]), "on_camera"), Performance: asString(row["performance"]), VoiceID: asString(row["voice_id"]), EstimatedSec: firstPositive(asFloat(row["estimated_sec"], 0), port.EstimateOmniDialogueSec(text))})
	}
	if len(out) == 0 && fallback != "" && bd != nil {
		for _, source := range bd.DialogueOccurrences {
			if source.SpeakerID != "" && !used[source.OccurrenceID] && strings.Contains(fallback, source.Text) {
				used[source.OccurrenceID] = true
				out = append(out, DialogueLine{OccurrenceID: source.OccurrenceID, Text: source.Text, SpeakerID: source.SpeakerID, SpeakerName: source.SpeakerName, Delivery: source.Visibility, EstimatedSec: port.EstimateOmniDialogueSec(source.Text)})
			}
		}
	}
	return out
}
func dialogueTexts(lines []DialogueLine) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.Text)
	}
	return out
}
func firstPositive(a, b float64) float64 {
	if a > 0 {
		return a
	}
	return b
}
func applyShotContinuityBindings(pipe *ScriptPipeline, sh *ShotListItem) {
	if pipe.Continuity == nil {
		return
	}
	for _, state := range pipe.Continuity.SceneStates {
		if state.SceneID != sh.SceneID {
			continue
		}
		for i := range sh.CastBindings {
			if look := state.CharacterLookIDs[sh.CastBindings[i].CharacterID]; look != "" {
				sh.CastBindings[i].LookID = look
			}
		}
		if sh.LocationID == "" {
			sh.LocationID = state.LocationID
		}
		if sh.LocationLookID == "" {
			sh.LocationLookID = state.LocationLookID
		}
	}
}
func characterByID(pipe *ScriptPipeline, id string) *RegistryCharacter {
	if pipe.EntityRegistry == nil {
		return nil
	}
	for i := range pipe.EntityRegistry.Characters {
		if pipe.EntityRegistry.Characters[i].CharacterID == id {
			return &pipe.EntityRegistry.Characters[i]
		}
	}
	return nil
}
func characterName(pipe *ScriptPipeline, id string) string {
	if c := characterByID(pipe, id); c != nil {
		return c.Name
	}
	return ""
}
func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

// Legacy visual helper retained only as a deterministic registry lookup.
func visualFieldAllowed(kind, path string) bool {
	allowed := map[string]map[string]bool{
		"character": {"visual_identity": true, "hair": true, "wardrobe": true, "accessories": true, "body": true, "image_prompt": true},
		"location":  {"space_layout": true, "material_palette": true, "atmosphere": true, "base_lighting": true, "fixed_props": true, "anchors": true, "body": true, "image_prompt": true},
	}
	return allowed[kind][path]
}
func setDesignProposal(d *VisualDesign, path, value, reason, anchor string) {
	if d == nil {
		return
	}
	field := ProposedField{Path: path, Value: value, Provenance: Provenance{Basis: "proposed", GeneratedBy: "scene_direction", Reason: reason, AnchorRefs: []string{anchor}}}
	d.ProposedFields = append(d.ProposedFields, field)
	switch path {
	case "visual_identity":
		d.VisualIdentity = value
	case "hair":
		d.Hair = value
	case "wardrobe":
		d.Wardrobe = value
	case "accessories":
		d.Accessories = value
	case "space_layout":
		d.Layout = value
	case "material_palette":
		d.Layout = value
	case "atmosphere":
		d.Atmosphere = value
	case "base_lighting":
		d.BaseLighting = value
	case "fixed_props":
		d.FixedProps = strings.Split(value, ",")
	case "body":
		d.VisualIdentity = value
	}
}

// Suppress accidental use of a removed legacy provider runner in internal tests.
var _ = context.Background
var _ port.LLMProvider
var _ = jsonout.ExtractObject
