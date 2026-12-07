package scriptparse

// Shot grouping is deliberately atomic: one generation group is one continuous
// editorial camera take. Cuts, shot/reverse-shot and alternating close-ups never
// hide inside a provider prompt. Pixel continuation remains an explicit DAG.

import (
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

const groupDurationEpsilon = 1e-6

// groupLimits are the verified model bounds the deterministic packing obeys.
type groupLimits struct {
	maxDuration   float64
	minDuration   float64
	maxReferences int
}

func limitsFromCapability(c port.OmniCapability) groupLimits {
	return groupLimits{
		maxDuration:   c.MaxGroupDuration,
		minDuration:   c.MinGroupDuration,
		maxReferences: c.MaxReferences,
	}
}

// groupShot is one locked shot plus its resolved grouping facts.
type groupShot struct {
	shot       ShotListItem
	reuseHash  string
	key        string
	refs       []port.OmniReference
	needsAudio bool
	mode       string
	control    string
}

// BuildShotGroups turns every locked editorial shot into one continuous take.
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

	shots := make([]groupShot, 0, len(pipe.ShotList))
	for i := range pipe.ShotList {
		sh := pipe.ShotList[i]
		if shotRequiresSpatial(sh) && sh.Spatial == nil {
			return nil, fmt.Errorf("shot %s has no compiled SceneSpace/CameraSetup; spatial approval is required before generation", sh.ShotID)
		}
		if sh.DurationSec <= 0 {
			return nil, fmt.Errorf("shot %s has no positive duration; fix Gate 2 first", sh.ShotID)
		}
		if sh.DurationSec > limits.maxDuration+groupDurationEpsilon {
			return nil, fmt.Errorf("shot %s duration %gs exceeds model %s max group duration %gs; shorten the shot at Gate 2", sh.ShotID, sh.DurationSec, capability.ModelID, limits.maxDuration)
		}
		// Re-derive the seam so a pipeline parsed before the continuity model
		// existed still groups by the same rules (no data migration needed).
		if err := applyShotSeam(&sh, i > 0); err != nil {
			return nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		mode, err := NormalizeShotControlMode(sh.ControlMode)
		if err != nil {
			return nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		control := requestedShotSemantic(sh, mode)
		if control != "" && !capability.Supports(port.GenerationSemantic(control)) {
			return nil, fmt.Errorf("shot %s requires %s but model %s does not support it; choose another model or remove the controlled binding", sh.ShotID, control, capability.ModelID)
		}
		reuseHash, err := ShotReuseManifestHash(sh)
		if err != nil {
			return nil, fmt.Errorf("shot %s content hash: %w", sh.ShotID, err)
		}
		shots = append(shots, groupShot{
			shot:       sh,
			reuseHash:  reuseHash,
			key:        continuityKey(sh),
			refs:       groupReferenceAssets(pipe, sh, limits.maxReferences, capability.ReferenceAudio),
			needsAudio: sh.AudioPlan != nil && sh.AudioPlan.Mode == "post_tts_lipsync_pending",
			mode:       mode,
			control:    control,
		})
	}
	if len(shots) == 0 {
		return nil, fmt.Errorf("no shots to group")
	}

	// One generation group is one continuous editorial camera take. Editorial
	// cuts are never hidden inside a provider prompt; scheduling and asset reuse
	// control cost instead of cross-camera prompt packing.
	groups := make([]ShotGroupPlan, 0, len(shots))
	for _, shot := range shots {
		groups = append(groups, buildGroupPlan([]groupShot{shot}, capability))
	}

	// Scene-local ordinals keep group ids stable and readable; pixel seams are
	// the only cross-group media dependency and point at the previous group.
	ordinalByScene := map[string]int{}
	for i := range groups {
		ordinalByScene[groups[i].SceneID]++
		groups[i].GroupID = fmt.Sprintf("SG_%s_%02d", groups[i].SceneID, ordinalByScene[groups[i].SceneID])
		if groups[i].ControlMode == ControlModeContinueTail || groups[i].ControlMode == ControlModeExtendTail {
			if i == 0 {
				return nil, fmt.Errorf("group %s needs a previous group for its pixel continuity", groups[i].GroupID)
			}
			groups[i].DependsOnGroupID = groups[i-1].GroupID
		}
		hash, err := shotGroupManifestHash(groups[i])
		if err != nil {
			return nil, err
		}
		groups[i].InputManifestHash = hash
	}
	return groups, nil
}

// axisCrossed reports an unmotivated 180-degree jump between adjacent shots.
// An explicit motivation makes it a deliberate choice, not a grouping barrier.
func axisCrossed(prev, cur ShotListItem) bool {
	if prev.Blocking == nil || cur.Blocking == nil {
		return false
	}
	a, b := prev.Blocking, cur.Blocking
	if a.AxisSide == "" || b.AxisSide == "" || a.AxisSide == b.AxisSide {
		return false
	}
	if a.AxisSide == "on_axis" || b.AxisSide == "on_axis" {
		return false
	}
	if a.AxisID != "" && b.AxisID != "" && a.AxisID != b.AxisID {
		return false
	}
	if cur.TransitionIn != nil && strings.TrimSpace(cur.TransitionIn.Motivation) != "" {
		return false
	}
	return true
}

func buildGroupPlan(run []groupShot, capability port.OmniCapability) ShotGroupPlan {
	first := run[0]
	plan := ShotGroupPlan{
		SceneID:       first.shot.SceneID,
		ContinuityKey: first.key,
		ControlMode:   first.mode,
		// A pixel seam is a start_frame / source_video condition on real media.
		ControlSemantic: first.control,
		AllowAudio:      capability.ReferenceAudio,
	}
	var refs []port.OmniReference
	for _, gs := range run {
		plan.ShotIDs = append(plan.ShotIDs, gs.shot.ShotID)
		plan.ShotReuseHashes = append(plan.ShotReuseHashes, gs.reuseHash)
		plan.DurationSec += gs.shot.DurationSec
		plan.NeedsAudioTrack = plan.NeedsAudioTrack || gs.needsAudio
		refs = mergeGroupRefs(refs, gs.refs)
	}
	for _, r := range refs {
		if !containsString(plan.ReferenceAssets, r.AssetRef) {
			plan.ReferenceAssets = append(plan.ReferenceAssets, r.AssetRef)
		}
	}
	return plan
}
