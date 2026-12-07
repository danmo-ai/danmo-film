package scriptparse

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/danmo-ai/danmo-film/core/port"
)

func hasOpenReviewBlockers(pipe *ScriptPipeline) bool {
	for _, target := range CollectRepairTargets(pipe) {
		if blocksApproval(target) {
			return true
		}
	}
	return false
}

// blocksApproval reports whether an open finding must stop the single human
// approval. Story canon that only that approval may change is listed in the
// review record but is exactly what the human is signing off on, so a major
// finding there cannot be a machine gate; blocker severity still stops the run.
// entitySemanticField reports whether a finding addresses an entity fact whose
// ownership is defined by the semantic contract (identity vs appearance vs
// wardrobe vs environment). Draft models routinely leak episode actions into
// these fields, so a finding here is a generation defect, not story canon.
func entitySemanticField(path string) bool {
	if strings.Contains(path, "entity_registry.characters[") {
		switch pathLeaf(path) {
		case "identity_baseline", "visual_identity":
			return true
		}
	}
	if strings.Contains(path, "entity_registry.locations[") && pathLeaf(path) == "body" {
		return true
	}
	return false
}

// entitySemanticRepairable allows the semantic repair pass to rewrite entity
// ownership fields while the blueprint is still an unapproved draft. Once a
// human approved the story baseline, those fields are canon again.
func entitySemanticRepairable(pipe *ScriptPipeline, path string) bool {
	return pipe != nil && !pipe.Workflow.FactsApproved && entitySemanticField(path)
}

func blocksApproval(target RepairTarget) bool {
	switch target.Severity {
	case "blocker":
		return true
	case "major":
		// Entity semantic ownership errors are generated facts, not an approved
		// story decision. They must be repaired (or explicitly fixed by a human)
		// before the blueprint can be confirmed.
		return entitySemanticField(target.FieldPath) || !protectedByStoryInvariant(target.FieldPath)
	case "minor":
		return entitySemanticField(target.FieldPath)
	}
	return false
}

func bundleReviewBlockers(pipe *ScriptPipeline, bundle string) []RepairTarget {
	var targets []RepairTarget
	for _, target := range CollectRepairTargets(pipe) {
		if bundle == "story" && (strings.HasPrefix(target.ArtifactID, "SHOT_") || strings.HasPrefix(target.ArtifactID, "GP_")) {
			continue
		}
		if bundle == "direction" && (strings.HasPrefix(target.ArtifactID, "CHARACTER_") || strings.HasPrefix(target.ArtifactID, "LOCATION_") || strings.HasPrefix(target.ArtifactID, "SCENE_")) {
			continue
		}
		if target.Source == "direction_review" && bundle != "direction" {
			continue
		}
		if (target.Source == "story_review" || target.Source == "continuity") && bundle != "story" {
			continue
		}
		if target.Severity == "blocker" || target.Severity == "major" ||
			(target.Severity == "minor" && entitySemanticField(target.FieldPath)) {
			targets = append(targets, target)
		}
	}
	return targets
}

// normalizeInvalidShotLooks deterministically repairs look references that do not
// belong to the bound character/location. A model repair cannot invent a valid
// look id, so use the owner's default look, or clear the reference when the
// owner has no looks. Blockers from RULE_008+ disappear on the next lint pass.
func repairShotManifestHashes(pipe *ScriptPipeline) bool {
	if pipe == nil {
		return false
	}
	changed := false
	for i := range pipe.ShotList {
		shot := &pipe.ShotList[i]
		if shot.InputManifestHash == "" {
			continue
		}
		hash, err := ShotArtifactManifestHash(*shot)
		if err != nil || hash == shot.InputManifestHash {
			continue
		}
		shot.InputManifestHash = hash
		pipe.RuleFindings = append(pipe.RuleFindings, RuleFinding{
			FindingID: "AUTO_MANIFEST_" + shot.ShotID, Source: "rule", Severity: "blocker",
			Action: ActionFixValue, ArtifactID: "SHOT_" + shot.ShotID, SceneID: shot.SceneID,
			FieldPath:         fmt.Sprintf("shot_list[%d].input_manifest_hash", i),
			Problem:           "shot manifest hash did not match its current production facts",
			RepairInstruction: "recompute the deterministic shot manifest hash", Category: "shot_manifest_normalized",
			RepairMode: "local", Status: "resolved",
		})
		changed = true
	}
	return changed
}

func normalizeInvalidShotLooks(pipe *ScriptPipeline) bool {
	if pipe == nil {
		return false
	}
	changed := false
	for i := range pipe.ShotList {
		shot := &pipe.ShotList[i]
		shotChanged := false
		for j := range shot.CastBindings {
			binding := &shot.CastBindings[j]
			if binding.LookID == "" {
				continue
			}
			character := characterByID(pipe, binding.CharacterID)
			if character == nil || characterHasLook(*character, binding.LookID) {
				continue
			}
			before := binding.LookID
			if len(character.Looks) > 0 {
				binding.LookID = defaultLookID(character.CharacterID, character.Looks)
			} else {
				binding.LookID = ""
			}
			shotChanged = true
			pipe.RuleFindings = append(pipe.RuleFindings, RuleFinding{
				FindingID: fmt.Sprintf("AUTO_LOOK_%s_%d", shot.ShotID, j), Source: "rule",
				Severity: "blocker", Action: ActionFixValue, ArtifactID: "SHOT_" + shot.ShotID, SceneID: shot.SceneID,
				FieldPath:         fmt.Sprintf("shot_list[%d].cast_bindings[%d].look_id", i, j),
				Problem:           fmt.Sprintf("shot look %q does not belong to %s", before, binding.CharacterID),
				RepairInstruction: "rebind to the character's default look, or clear when the character has no look",
				Category:          "look_binding_normalized", RepairMode: "local", Status: "resolved",
			})
			changed = true
		}
		if shot.LocationID != "" && shot.LocationLookID != "" && !locationHasLook(pipe, shot.LocationID, shot.LocationLookID) {
			location := locationByID(pipe, shot.LocationID)
			before := shot.LocationLookID
			if location != nil && len(location.Looks) > 0 {
				shot.LocationLookID = defaultLookID(location.LocationID, location.Looks)
			} else {
				shot.LocationLookID = ""
			}
			shotChanged = true
			pipe.RuleFindings = append(pipe.RuleFindings, RuleFinding{
				FindingID: fmt.Sprintf("AUTO_LOCLOOK_%s", shot.ShotID), Source: "rule",
				Severity: "blocker", Action: ActionFixValue, ArtifactID: "SHOT_" + shot.ShotID, SceneID: shot.SceneID,
				FieldPath:         fmt.Sprintf("shot_list[%d].location_look_id", i),
				Problem:           fmt.Sprintf("shot location look %q does not belong to %s", before, shot.LocationID),
				RepairInstruction: "rebind to the location's default look, or clear when the location has no look",
				Category:          "look_binding_normalized", RepairMode: "local", Status: "resolved",
			})
			changed = true
		}
		if shotChanged {
			if hash, err := ShotArtifactManifestHash(*shot); err == nil {
				shot.InputManifestHash = hash
			}
		}
	}
	if pipe.Continuity != nil {
		for i := range pipe.Continuity.SceneStates {
			state := &pipe.Continuity.SceneStates[i]
			for characterID, lookID := range state.CharacterLookIDs {
				if lookID == "" {
					continue
				}
				character := characterByID(pipe, characterID)
				if character == nil || characterHasLook(*character, lookID) {
					continue
				}
				before := lookID
				if len(character.Looks) > 0 {
					state.CharacterLookIDs[characterID] = defaultLookID(character.CharacterID, character.Looks)
				} else {
					delete(state.CharacterLookIDs, characterID)
				}
				pipe.RuleFindings = append(pipe.RuleFindings, RuleFinding{
					FindingID: fmt.Sprintf("AUTO_CONTLOOK_%s_%s", state.SceneID, characterID), Source: "rule",
					Severity: "blocker", Action: ActionFixValue, ArtifactID: "CONTINUITY", SceneID: state.SceneID,
					FieldPath:         fmt.Sprintf("continuity_report.scene_states[%d].character_look_ids.%s", i, characterID),
					Problem:           fmt.Sprintf("continuity look %q does not belong to %s", before, characterID),
					RepairInstruction: "rebind to the character's default look, or clear when the character has no look",
					Category:          "look_binding_normalized", RepairMode: "local", Status: "resolved",
				})
				changed = true
			}
			if state.LocationID != "" && state.LocationLookID != "" && !locationHasLook(pipe, state.LocationID, state.LocationLookID) {
				location := locationByID(pipe, state.LocationID)
				if location != nil && len(location.Looks) > 0 {
					state.LocationLookID = defaultLookID(location.LocationID, location.Looks)
				} else {
					state.LocationLookID = ""
				}
				changed = true
			}
		}
	}
	return changed
}

// protectedByStoryInvariant reports whether a repair target addresses story canon
// that only a human approval may change. Automatic repair stays inside
// production detail: rewriting these fields would silently move the story.
func protectedByStoryInvariant(path string) bool {
	switch {
	case strings.Contains(path, "entity_registry.characters["):
		_, ok := castIdentityFieldSet()[pathLeaf(path)]
		return ok
	case strings.HasPrefix(path, "analysis."),
		strings.HasPrefix(path, "breakdown."),
		strings.Contains(path, "dialogue"),
		strings.HasPrefix(path, "continuity"),
		strings.HasPrefix(path, "episode_exit"):
		return true
	}
	return false
}

// castIdentityFieldSet lists the registry fields the story invariant compares.
func castIdentityFieldSet() map[string]struct{} {
	castIdentityFieldsOnce.Do(func() {
		// Compare a fully populated snapshot so omitempty fields still report keys.
		probe := CastIdentitySnapshot{
			Name: "n", Aliases: []string{"a"}, Role: "r", Basis: "b", ExistingCharacterID: "e",
			AgeRange: "a", GenderPresentation: "g", IdentityBaseline: "i", VisualIdentity: "v",
			VoiceManner: "m", VoiceID: "id",
		}
		raw, err := json.Marshal(probe)
		if err != nil {
			return
		}
		var keys map[string]json.RawMessage
		if json.Unmarshal(raw, &keys) != nil {
			return
		}
		castIdentityFields = make(map[string]struct{}, len(keys))
		for key := range keys {
			castIdentityFields[key] = struct{}{}
		}
	})
	return castIdentityFields
}

var (
	castIdentityFieldsOnce sync.Once
	castIdentityFields     map[string]struct{}
)

// repairAndRevalidate performs at most one semantic repair round for a bundle.
// Applying a preview is internal: the candidate is re-audited before any human
// action becomes available. Technical retries stay inside invokeJSON/invokeChat.
func repairAndRevalidate(ctx context.Context, llm port.LLMProvider, pipe *ScriptPipeline, opts *ProcessOpts, bundle string, on StageProgressFn) error {
	LintPipeline(pipe)
	if normalizeInvalidShotLooks(pipe) || repairShotManifestHashes(pipe) {
		LintPipeline(pipe)
	}
	record := bundleForPipe(pipe, bundle)
	targets := bundleReviewBlockers(pipe, bundle)
	if len(targets) == 0 {
		finalizeBundle(pipe, bundle, true)
		return nil
	}
	autoTargets := make([]RepairTarget, 0, len(targets))
	for _, target := range targets {
		if protectedByStoryInvariant(target.FieldPath) && !entitySemanticRepairable(pipe, target.FieldPath) {
			continue
		}
		autoTargets = append(autoTargets, target)
	}
	if len(autoTargets) == 0 {
		// Every remaining finding is protected story canon. If any of them must
		// block approval (entity semantic ownership), stop here and hand the
		// candidate to the human instead of finalizing a corrupt draft.
		blocking := false
		for _, target := range targets {
			if blocksApproval(target) {
				blocking = true
				break
			}
		}
		if blocking {
			for i := range record.Batches {
				record.Batches[i].Status = ArtifactNeedsHuman
			}
			return nil
		}
		// Non-blocking findings remain visible in the review record.
		finalizeBundle(pipe, bundle, true)
		return nil
	}
	for i := range record.Batches {
		record.Batches[i].Status, record.Batches[i].RepairRound = ArtifactRepairing, 1
	}
	ids := make([]string, 0, len(autoTargets))
	for _, target := range autoTargets {
		ids = append(ids, target.FindingID)
	}
	result, err := RepairPreview(port.WithLLMStep(ctx, bundle+"_repair"), llm, RepairPreviewOpts{Pipeline: pipe, FindingIDs: ids, Model: opts.Model, Artifacts: opts.Artifacts, UserNote: opts.Instruction})
	if err != nil {
		// An automatic repair that cannot be applied must not fail the run: the
		// candidate is still valid content and a human can review it. Discarding
		// the whole pipeline because one patch did not fit was pure waste.
		log.Printf("%s automatic repair could not be applied; leaving the findings for review: %v", bundle, err)
		for i := range record.Batches {
			record.Batches[i].Status, record.Batches[i].Reviewed = ArtifactNeedsHuman, false
		}
		LintPipeline(pipe)
		return nil
	}
	if result != nil && result.ScriptPipeline != nil {
		result.ScriptPipeline.PendingRepairImpact = ""
		// RepairPreview already re-linted the patched candidate and persisted its
		// own immutable repair stage; adopt its complete run history unchanged.
		*pipe = *result.ScriptPipeline
		for i := range pipe.BundleRecords {
			if pipe.BundleRecords[i].Kind != bundle {
				continue
			}
			for j := range pipe.BundleRecords[i].Batches {
				pipe.BundleRecords[i].Batches[j].Status = ArtifactRepairing
				pipe.BundleRecords[i].Batches[j].RepairRound = 1
				pipe.BundleRecords[i].Batches[j].Patches = append(pipe.BundleRecords[i].Batches[j].Patches, result.Patches...)
			}
		}
	}
	if bundle == "story" {
		_, err = RunStoryAudit(ctx, llm, opts.Model, pipe, on)
	} else {
		_, err = RunDirectionAudit(ctx, llm, opts.Model, pipe, on)
	}
	if err != nil {
		return fmt.Errorf("%s revalidation: %w", bundle, err)
	}
	LintPipeline(pipe)
	// RepairPreview replaced the pipeline, so re-resolve the bundle record
	// before writing any status back to it.
	record = bundleForPipe(pipe, bundle)
	blocking := hasOpenReviewBlockers(pipe)
	for _, target := range bundleReviewBlockers(pipe, bundle) {
		if blocksApproval(target) {
			blocking = true
			break
		}
	}
	if blocking {
		for i := range record.Batches {
			record.Batches[i].Status, record.Batches[i].Reviewed = ArtifactNeedsHuman, false
		}
	} else {
		finalizeBundle(pipe, bundle, true)
	}
	return nil
}
