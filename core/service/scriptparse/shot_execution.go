package scriptparse

import "strings"

// ShotExecutionIR is model-neutral direction. Preview text and real versioned
// media conditions are separate: prose never impersonates a frame condition.
type ShotExecutionIR struct {
	ShotID              string            `json:"shot_id"`
	Composition         string            `json:"composition,omitempty"`
	CameraMove          *CameraMove       `json:"camera_move,omitempty"`
	PerformancePlans    []PerformancePlan `json:"performance_plans,omitempty"`
	Lighting            *LightingPlan     `json:"lighting,omitempty"`
	StartState          string            `json:"start_state,omitempty"`
	EndState            string            `json:"end_state,omitempty"`
	ContinuityNotes     string            `json:"continuity_notes,omitempty"`
	PropIDs             []string          `json:"prop_ids,omitempty"`
	PreviewFramePrompt  string            `json:"preview_frame_prompt,omitempty"`
	StartVisual         string            `json:"start_visual,omitempty"`
	EndVisual           string            `json:"end_visual,omitempty"`
	PreviewFrameAssetID string            `json:"preview_frame_asset_id,omitempty"`
	StartFrameAssetRef  string            `json:"start_frame_asset_ref,omitempty"`
	EndFrameAssetRef    string            `json:"end_frame_asset_ref,omitempty"`
	SourceVideoAssetRef string            `json:"source_video_asset_ref,omitempty"`
	AudioTrackAssetID   string            `json:"audio_track_asset_id,omitempty"`
	QualityTier         string            `json:"quality_tier,omitempty"`
	Acceptance          []string          `json:"acceptance,omitempty"`
}

func normalizeShotExecutionIR(sh *ShotListItem, pack GenerationPackage) {
	if sh == nil {
		return
	}
	var existing ShotExecutionIR
	if sh.ExecutionIR != nil {
		existing = *sh.ExecutionIR
	}
	ir := &ShotExecutionIR{
		ShotID: sh.ShotID, Composition: sh.Composition, CameraMove: sh.CameraMove,
		PerformancePlans: sh.PerformancePlans, Lighting: sh.Lighting,
		StartState: sh.StartState, EndState: sh.EndState, ContinuityNotes: sh.ContinuityNotes,
		PropIDs:            firstNonEmptySlice(sh.PropIDs, pack.PropIDs),
		PreviewFramePrompt: pack.KeyframePrompt, StartVisual: pack.StartVisual, EndVisual: pack.EndVisual,
		QualityTier: firstNonEmpty(sh.QualityTier, existing.QualityTier), Acceptance: firstNonEmptySlice(pack.ReviewItems, existing.Acceptance),
	}
	ir.PreviewFrameAssetID = firstNonEmpty(existing.PreviewFrameAssetID, sh.PreviewFrameAssetID)
	ir.StartFrameAssetRef = firstNonEmpty(existing.StartFrameAssetRef, sh.StartFrameAssetRef)
	ir.EndFrameAssetRef = firstNonEmpty(existing.EndFrameAssetRef, sh.EndFrameAssetRef)
	ir.SourceVideoAssetRef = firstNonEmpty(existing.SourceVideoAssetRef, sh.SourceVideoAssetRef)
	sh.ExecutionIR = ir
}

// ExecutionIRPrompt preserves structured direction without asking an LLM for
// provider syntax. Timing remains available in ShotSpecs and PerformancePlans.
func ExecutionIRPrompt(ir *ShotExecutionIR) string {
	if ir == nil {
		return ""
	}
	parts := []string{}
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, label+": "+value)
		}
	}
	add("Composition", ir.Composition)
	if ir.CameraMove != nil {
		add("Camera", strings.TrimSpace(ir.CameraMove.Type+" "+ir.CameraMove.Subject+" "+ir.CameraMove.StartFraming+" → "+ir.CameraMove.EndFraming))
	}
	if ir.Lighting != nil {
		add("Lighting", strings.TrimSpace(ir.Lighting.MotivatedSource+"; "+ir.Lighting.Direction+"; "+ir.Lighting.Quality+"; "+ir.Lighting.Color+"; "+ir.Lighting.Change))
	}
	for _, performance := range ir.PerformancePlans {
		var actions []string
		for _, beat := range performance.ActionBeats {
			actions = append(actions, strings.TrimSpace(beat.Action+" "+beat.MicroAction+" "+beat.Expression))
		}
		add("Performance "+performance.CharacterID, strings.TrimSpace(performance.StartPose+" → "+performance.EndPose+"; gaze "+performance.GazeTarget+"; "+performance.StartExpression+" → "+performance.EndExpression+"; "+performance.HandPropAction+"; "+strings.Join(actions, " / ")))
	}
	add("Entry state", ir.StartState)
	add("Exit state", ir.EndState)
	add("Continuity", ir.ContinuityNotes)
	add("Props", strings.Join(ir.PropIDs, ", "))
	return strings.Join(parts, "\n")
}
