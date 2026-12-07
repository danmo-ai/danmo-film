package scriptparse

import (
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

type PreviewFramePlan struct {
	ShotID     string   `json:"shot_id"`
	Prompt     string   `json:"prompt"`
	References []string `json:"reference_asset_ids,omitempty"`
	Count      int      `json:"count"`
}

type PreviewFrameBinding struct {
	ShotID       string `json:"shot_id"`
	AssetID      string `json:"asset_id"`
	AsFirstFrame bool   `json:"as_first_frame,omitempty"`
}

func (s *ProductionService) PreviewFramePlan(episodeID, shotID string) (*PreviewFramePlan, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	s.hydrateRegistryVoices(pipe, agg.SeriesID)
	sh := shotByID(pipe, shotID)
	if sh == nil {
		return nil, fmt.Errorf("shot %s not found", shotID)
	}
	plan := &PreviewFramePlan{ShotID: shotID, Count: 1}
	for _, pack := range pipe.GenPackages {
		if pack.ShotID == shotID {
			plan.Prompt = firstNonEmpty(pack.KeyframePrompt, pack.StartVisual)
			break
		}
	}
	plan.Prompt = firstNonEmpty(plan.Prompt, sh.VisualAction)
	if ir := ExecutionIRPrompt(sh.ExecutionIR); ir != "" {
		plan.Prompt = strings.TrimSpace(plan.Prompt + "\n" + ir)
	}
	refs := groupReferenceAssets(pipe, *sh, 0, false)
	for _, ref := range refs {
		plan.References = append(plan.References, ref.AssetRef)
	}
	scene, props := groupEntityPromptContext(pipe, *sh)
	characters := groupCharacterPromptContext(pipe, *sh)
	port.SortOmniReferences(refs)
	plan.Prompt = appendEntityPromptContext(plan.Prompt, scene, props, refs, characters)
	if strings.EqualFold(sh.QualityTier, "A") || sh.StartFrameAssetRef != "" || sh.EndFrameAssetRef != "" {
		plan.Count = 2
	}
	return plan, nil
}

// BindPreviewFrame creates a new shot artifact version. A selected preview
// remains preview-only unless AsFirstFrame explicitly opts into keyframed_shot.
func (s *ProductionService) BindPreviewFrame(episodeID string, binding PreviewFrameBinding) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if binding.ShotID == "" || binding.AssetID == "" {
		return nil, fmt.Errorf("shot_id and asset_id required")
	}
	if s.Assets == nil {
		return nil, fmt.Errorf("Film asset store required")
	}
	asset, err := s.Assets.Get(binding.AssetID)
	if err != nil || asset == nil || asset.Kind != "image" {
		return nil, fmt.Errorf("preview frame must reference an existing Film image asset")
	}
	sh := shotByID(pipe, binding.ShotID)
	if sh == nil {
		return nil, fmt.Errorf("shot %s not found", binding.ShotID)
	}
	if err := EditShotProduction(pipe, binding.ShotID, ShotProductionEdit{PreviewFrameAssetID: &binding.AssetID}); err != nil {
		return nil, err
	}
	if binding.AsFirstFrame {
		if err := EditShotProduction(pipe, binding.ShotID, ShotProductionEdit{StartFrameAssetRef: &binding.AssetID}); err != nil {
			return nil, err
		}
	}
	normalizeShotExecutionIR(sh, GenerationPackage{})
	sh.ExecutionIR.PreviewFrameAssetID = binding.AssetID
	if binding.AsFirstFrame {
		sh.ExecutionIR.StartFrameAssetRef = binding.AssetID
	}
	if err := persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{"decision": "preview_frame_bound", "shot_id": binding.ShotID}); err != nil {
		return nil, err
	}
	lockRef, err := s.storyLockRef(agg)
	if err != nil {
		return nil, err
	}
	if _, err := s.publishShot(agg, pipe, *shotByID(pipe, binding.ShotID), lockRef, artifacts.Producer{Model: "preview_frame_selection"}); err != nil {
		return nil, err
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return nil, err
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, err
	}
	state := cloneState(fresh.State)
	if binding.AsFirstFrame {
		delete(state, "direction_lock_ref")
		state["blueprint_status"] = "ready_for_review"
		state["stale_shot_ids"] = []string{binding.ShotID}
		state["invalidated_by"] = "preview_promoted_to_first_frame"
	} else {
		// Selecting a storyboard preview does not rewrite locked narrative or
		// direction facts. Animatic lineage is updated; media requests keep
		// using the existing approved ShotGroup until a controlled binding changes.
		state["preview_revision"] = binding.AssetID
	}
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, agg.Status, state); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

type MediaQACard struct {
	TakeID             string    `json:"take_id"`
	AssetID            string    `json:"asset_id"`
	RequestHash        string    `json:"request_hash"`
	TechnicalStatus    string    `json:"technical_status"` // passed|failed|pending
	ContentStatus      string    `json:"content_status"`   // pending|passed|failed
	QualityTier        string    `json:"quality_tier"`
	Checks             []QACheck `json:"checks"`
	AcceptanceCriteria []string  `json:"acceptance_criteria,omitempty"`
	NeedsHuman         bool      `json:"needs_human"`
	AutoAcceptEligible bool      `json:"auto_accept_eligible"`
}

type QACheck struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func EvaluateMediaQA(asset *port.FilmAsset, expectedDuration float64, tier string) MediaQACard {
	card := MediaQACard{QualityTier: firstNonEmpty(tier, "B"), ContentStatus: "pending", TechnicalStatus: "pending", Checks: []QACheck{}}
	if asset == nil {
		card.TechnicalStatus = "failed"
		card.NeedsHuman = true
		card.Checks = append(card.Checks, QACheck{Kind: "local_bytes", Status: "failed", Detail: "Film asset not found"})
		return card
	}
	card.AssetID = asset.ID
	card.TechnicalStatus = "passed"
	card.Checks = append(card.Checks, QACheck{Kind: "local_bytes", Status: "passed"})
	duration := stateFloat(asset.Metadata["duration_sec"])
	if duration <= 0 {
		duration = stateFloat(asset.Metadata["video_duration_sec"])
	}
	if expectedDuration > 0 && duration > 0 {
		status := "passed"
		if duration < expectedDuration-0.75 || duration > expectedDuration+0.75 {
			status, card.TechnicalStatus, card.NeedsHuman = "failed", "failed", true
		}
		card.Checks = append(card.Checks, QACheck{Kind: "duration", Status: status, Detail: fmt.Sprintf("actual %.3fs expected %.3fs", duration, expectedDuration)})
	} else if expectedDuration > 0 {
		card.Checks = append(card.Checks, QACheck{Kind: "duration", Status: "pending", Detail: "duration metadata unavailable; probe required"})
		card.NeedsHuman = true
	}
	card.Checks = append(card.Checks, QACheck{Kind: "semantic_acceptance", Status: "pending", Detail: "independent visual/audio review has not run"})
	card.Checks = append(card.Checks, QACheck{Kind: "spatial_continuity", Status: "pending", Detail: "camera, blocking, prop and cross-shot spatial review has not run"})
	card.AutoAcceptEligible = card.TechnicalStatus == "passed" && card.ContentStatus == "passed" && !strings.EqualFold(tier, "A")
	return card
}

// AttachAcceptance binds the shot IR's observable acceptance clauses to the QA
// card so the semantic review (and humans) judge against the direction contract,
// not a generic impression. Clauses stay pending until the review runs.
func AttachAcceptance(card *MediaQACard, criteria []string) {
	if card == nil {
		return
	}
	for _, clause := range criteria {
		clause = strings.TrimSpace(clause)
		if clause == "" {
			continue
		}
		card.AcceptanceCriteria = append(card.AcceptanceCriteria, clause)
		card.Checks = append(card.Checks, QACheck{Kind: "semantic_acceptance_clause", Status: "pending", Detail: clause})
	}
}
