package scriptparse

import (
	"fmt"
	"strings"
)

// ShotProductionEdit is the only server-accepted production mutation surface.
// Story facts and dialogue text/speakers are deliberately absent: those are
// story-layer changes that re-open the whole blueprint.
type ShotProductionEdit struct {
	NarrativePurpose    *string             `json:"narrative_purpose,omitempty"`
	ShotSize            *string             `json:"shot_size,omitempty"`
	ShotFunction        *string             `json:"shot_function,omitempty"`
	CameraAngle         *string             `json:"camera_angle,omitempty"`
	CameraMovement      *string             `json:"camera_movement,omitempty"`
	Composition         *string             `json:"composition,omitempty"`
	VisualAction        *string             `json:"visual_action,omitempty"`
	DurationSec         *float64            `json:"duration_sec,omitempty"`
	PerformancePlans    *[]PerformancePlan  `json:"performance_plans,omitempty"`
	Lighting            **LightingPlan      `json:"lighting,omitempty"`
	AudioMode           *string             `json:"audio_mode,omitempty"`
	DialogueLines       *[]DialogueLine     `json:"dialogue_lines,omitempty"`
	KeyframePrompt      *string             `json:"keyframe_prompt,omitempty"`
	VideoPrompt         *string             `json:"video_prompt,omitempty"`
	StartVisual         *string             `json:"start_visual,omitempty"`
	EndVisual           *string             `json:"end_visual,omitempty"`
	NegativePrompt      *string             `json:"negative_prompt,omitempty"`
	AudioPrompt         *string             `json:"audio_prompt,omitempty"`
	CameraMove          **CameraMove        `json:"camera_move,omitempty"`
	StartState          *string             `json:"start_state,omitempty"`
	EndState            *string             `json:"end_state,omitempty"`
	ContinuityNotes     *string             `json:"continuity_notes,omitempty"`
	PropIDs             *[]string           `json:"prop_ids,omitempty"`
	PreviewFrameAssetID *string             `json:"preview_frame_asset_id,omitempty"`
	StartFrameAssetRef  *string             `json:"start_frame_asset_ref,omitempty"`
	EndFrameAssetRef    *string             `json:"end_frame_asset_ref,omitempty"`
	SourceVideoAssetRef *string             `json:"source_video_asset_ref,omitempty"`
	ControlMode         *string             `json:"control_mode,omitempty"`
	Blocking            **ShotBlocking      `json:"blocking,omitempty"`
	SpatialIntent       **ShotSpatialIntent `json:"spatial_intent,omitempty"`
	TransitionIn        **ShotTransition    `json:"transition_in,omitempty"`
	Proposals           *[]ShotProposal     `json:"proposals,omitempty"`
	AmbienceAssetRef    *string             `json:"ambience_asset_ref,omitempty"`
	QualityTier         *string             `json:"quality_tier,omitempty"`
}

func EditShotProduction(pipe *ScriptPipeline, shotID string, edit ShotProductionEdit) error {
	if err := requireCurrentPipeline(pipe); err != nil {
		return err
	}
	if !pipe.Workflow.FactsApproved || pipe.StoryLockHash == "" {
		return fmt.Errorf("story lock required for production edit")
	}
	if !pipe.Workflow.ShotsApproved && pipe.Workflow.AwaitingReview != "blueprint" {
		return fmt.Errorf("shots are not in blueprint review")
	}
	before, err := storyLockHash(pipe)
	if err != nil || before != pipe.StoryLockHash {
		return fmt.Errorf("story lock mismatch; the blueprint must be re-confirmed")
	}
	var sh *ShotListItem
	for i := range pipe.ShotList {
		if pipe.ShotList[i].ShotID == shotID {
			sh = &pipe.ShotList[i]
			break
		}
	}
	if sh == nil {
		return fmt.Errorf("shot %s not found", shotID)
	}
	setString(&sh.NarrativePurpose, edit.NarrativePurpose)
	setString(&sh.ShotSize, edit.ShotSize)
	setString(&sh.CameraAngle, edit.CameraAngle)
	setString(&sh.CameraMovement, edit.CameraMovement)
	setString(&sh.Composition, edit.Composition)
	setString(&sh.VisualAction, edit.VisualAction)
	setString(&sh.StartState, edit.StartState)
	setString(&sh.EndState, edit.EndState)
	setString(&sh.ContinuityNotes, edit.ContinuityNotes)
	setString(&sh.PreviewFrameAssetID, edit.PreviewFrameAssetID)
	if edit.ShotFunction != nil {
		fn, err := NormalizeShotFunction(*edit.ShotFunction)
		if err != nil {
			return err
		}
		sh.ShotFunction = fn
	}
	setString(&sh.StartFrameAssetRef, edit.StartFrameAssetRef)
	setString(&sh.EndFrameAssetRef, edit.EndFrameAssetRef)
	setString(&sh.SourceVideoAssetRef, edit.SourceVideoAssetRef)
	if edit.ControlMode != nil {
		mode, err := NormalizeShotControlMode(*edit.ControlMode)
		if err != nil {
			return err
		}
		sh.ControlMode = mode
	}
	if edit.CameraMove != nil {
		sh.CameraMove = *edit.CameraMove
	}
	if edit.PropIDs != nil {
		sh.PropIDs = append([]string{}, (*edit.PropIDs)...)
	}
	if edit.DurationSec != nil {
		if *edit.DurationSec <= 0 {
			return fmt.Errorf("duration_sec must be positive")
		}
		sh.DurationSec = *edit.DurationSec
	}
	if edit.PerformancePlans != nil {
		sh.PerformancePlans = parsePerformancePlans(*sh, performancePlanMaps(*edit.PerformancePlans))
	}
	if edit.Lighting != nil {
		sh.Lighting = *edit.Lighting
	}
	if edit.DialogueLines != nil {
		canonical := dialogueLinesFromResponse(pipe, pipe.SceneArtifacts[sh.SceneID].Breakdown, dialogueLineMaps(*edit.DialogueLines), sh.Dialogue)
		if len(canonical) != len(*edit.DialogueLines) {
			return fmt.Errorf("dialogue must reference locked occurrences")
		}
		sh.DialogueLines = canonical
		sh.Dialogue = strings.Join(dialogueTexts(canonical), "\n")
	}
	if sh.AudioPlan == nil {
		sh.AudioPlan = &AudioPlan{Dialogue: sh.DialogueLines}
	}
	if edit.AudioMode != nil {
		if !validAudioMode(*edit.AudioMode) {
			return fmt.Errorf("invalid audio_mode")
		}
		sh.AudioPlan.Mode = *edit.AudioMode
	}
	sh.AudioPlan.Dialogue = sh.DialogueLines
	if edit.AmbienceAssetRef != nil {
		sh.AudioPlan.AmbienceAssetRef = strings.TrimSpace(*edit.AmbienceAssetRef)
	}
	if edit.QualityTier != nil {
		tier := strings.ToUpper(strings.TrimSpace(*edit.QualityTier))
		if tier != "A" && tier != "B" && tier != "C" {
			return fmt.Errorf("quality_tier must be A, B or C")
		}
		sh.QualityTier = tier
	}
	if edit.Blocking != nil {
		return fmt.Errorf("blocking is derived; edit spatial_intent and SceneSpace instead")
	}
	if edit.SpatialIntent != nil {
		sh.SpatialIntent = *edit.SpatialIntent
		if sh.SpatialIntent == nil {
			sh.Spatial = nil
			sh.Blocking = nil
		}
	}
	if edit.TransitionIn != nil {
		sh.TransitionIn = *edit.TransitionIn
	}
	if edit.Proposals != nil {
		sh.Proposals = *edit.Proposals
	}
	if err := CompileShotSpatial(pipe, sh); err != nil {
		return err
	}
	if err := normalizeShotBlocking(pipe, sh); err != nil {
		return err
	}
	shotIndex := 0
	for i := range pipe.ShotList {
		if pipe.ShotList[i].ShotID == shotID {
			shotIndex = i
			break
		}
	}
	if err := applyShotSeam(sh, shotIndex > 0); err != nil {
		return err
	}
	if err := normalizeShotProposals(sh); err != nil {
		return err
	}
	var pack *GenerationPackage
	for i := range pipe.GenPackages {
		if pipe.GenPackages[i].ShotID == shotID {
			pack = &pipe.GenPackages[i]
			break
		}
	}
	if pack == nil {
		return fmt.Errorf("generation package missing for %s", shotID)
	}
	setString(&pack.KeyframePrompt, edit.KeyframePrompt)
	setString(&pack.VideoPrompt, edit.VideoPrompt)
	setString(&pack.StartVisual, edit.StartVisual)
	setString(&pack.EndVisual, edit.EndVisual)
	setString(&pack.NegativePrompt, edit.NegativePrompt)
	setString(&pack.AudioPrompt, edit.AudioPrompt)
	if edit.KeyframePrompt != nil {
		pack.StartVisual = pack.KeyframePrompt
	}
	pipe.Workflow.ShotsApproved, pipe.Workflow.AwaitingReview = false, "blueprint"
	pipe.Workflow.Stage, pipe.Workflow.Status = StageBlueprint, "awaiting_review"
	pipe.AuditReport = nil
	for i := range pipe.ShotList {
		// Unchanged shots retain their exact plan version and deterministic hash.
		// Editing one shot must not invalidate unrelated shots or their media.
		if pipe.ShotList[i].ShotID == shotID {
			pipe.ShotList[i].PlanVersion = pipe.VersionID
			pipe.ShotList[i].ReviewStatus = ReviewNeedsRevision
		}
		hash, err := ShotArtifactManifestHash(pipe.ShotList[i])
		if err != nil {
			return err
		}
		pipe.ShotList[i].InputManifestHash = hash
	}
	sh.PlanVersion = pipe.VersionID
	normalizeShotExecutionIR(sh, *pack)
	hash, err := ShotArtifactManifestHash(sh)
	if err != nil {
		return err
	}
	sh.InputManifestHash = hash
	LintPipeline(pipe)
	// A production edit cannot alter the story lock. Keep this explicit check
	// near the persistence boundary as well as in repair application.
	after, _ := storyLockHash(pipe)
	if after != pipe.StoryLockHash {
		return fmt.Errorf("story lock changed by production edit")
	}
	return nil
}
func setString(target *string, value *string) {
	if value != nil {
		*target = *value
	}
}
