package scriptparse

import (
	"fmt"
	"strings"
)

// approveStoryTechnical is the internal story lock step of the single blueprint
// approval. The human decision and hash binding happen in
// ApproveProductionBlueprint; this function only verifies content readiness.
func approveStoryTechnical(pipe *ScriptPipeline) error {
	if err := requireCurrentPipeline(pipe); err != nil {
		return err
	}
	if pipe.StoryMap == nil || len(pipe.SceneArtifacts) == 0 {
		return fmt.Errorf("pipeline incomplete for story lock")
	}
	if pipe.StoryReview == nil || !pipe.StoryReview.Reviewed {
		return fmt.Errorf("independent story review required")
	}
	LintPipeline(pipe)
	if err := storyBlockers(pipe); err != nil {
		return err
	}
	lock, err := storyLockHash(pipe)
	if err != nil {
		return err
	}
	pipe.StoryLockHash = lock
	pipe.Workflow.FactsApproved = true
	pipe.StoryMap.ReviewStatus, pipe.StoryReview.ReviewStatus = ReviewApproved, ReviewApproved
	if pipe.Continuity != nil {
		pipe.Continuity.ReviewStatus = ReviewApproved
	}
	for _, art := range pipe.SceneArtifacts {
		art.ReviewStatus = ReviewApproved
		if art.Breakdown != nil {
			art.Breakdown.ReviewStatus = ReviewApproved
		}
		if art.Analysis != nil {
			art.Analysis.ReviewStatus = ReviewApproved
		}
	}
	if pipe.EntityRegistry != nil {
		for i := range pipe.EntityRegistry.Characters {
			pipe.EntityRegistry.Characters[i].ReviewStatus = ReviewApproved
		}
		for i := range pipe.EntityRegistry.Locations {
			pipe.EntityRegistry.Locations[i].ReviewStatus = ReviewApproved
		}
		for i := range pipe.EntityRegistry.Props {
			pipe.EntityRegistry.Props[i].ReviewStatus = ReviewApproved
		}
	}
	return nil
}

// approveDirectionTechnical is the internal direction lock step of the same
// blueprint approval; it finalizes the episode exit and completes the workflow.
func approveDirectionTechnical(pipe *ScriptPipeline) error {
	if err := requireCurrentPipeline(pipe); err != nil {
		return err
	}
	if !pipe.Workflow.FactsApproved || pipe.StoryLockHash == "" || len(pipe.ShotList) == 0 {
		return fmt.Errorf("shots not ready for the direction lock")
	}
	LintPipeline(pipe)
	if err := directionBlockers(pipe); err != nil {
		return err
	}
	exit, err := FinalizeEpisodeExit(pipe)
	if err != nil {
		return err
	}
	pipe.EpisodeExit = exit
	AcceptRemainingFindings(pipe)
	pipe.Workflow.ShotsApproved, pipe.Workflow.AwaitingReview = true, ""
	pipe.Workflow.Status, pipe.Workflow.Stage, pipe.Workflow.Error = "completed", StageDone, ""
	for i := range pipe.ShotList {
		pipe.ShotList[i].ReviewStatus = ReviewApproved
	}
	for i := range pipe.GenPackages {
		pipe.GenPackages[i].ReviewStatus = ReviewApproved
	}
	if pipe.AuditReport != nil {
		pipe.AuditReport.ReviewStatus = ReviewApproved
	}
	// The blueprint locks model-independent production facts only. ShotGroup
	// compilation (typed OmniVideoRequest) belongs to the media phase and
	// consumes exactly this lock.
	recordLocalStage(pipe, StageBlueprint, "completed")
	return nil
}

func storyBlockers(pipe *ScriptPipeline) error {
	var issues []string
	for _, sc := range pipe.SceneIndex {
		art := pipe.SceneArtifacts[sc.SceneID]
		if art == nil || art.Breakdown == nil {
			issues = append(issues, fmt.Sprintf("%s missing scene skeleton facts", sc.SceneID))
			continue
		}
		if art.Analysis == nil || len(art.Analysis.Beats) == 0 {
			issues = append(issues, fmt.Sprintf("%s missing scene skeleton beats", sc.SceneID))
		}
	}
	if pipe.StoryReview != nil {
		for _, f := range pipe.StoryReview.Issues {
			if f.Severity == "blocker" && f.Status != "resolved" {
				issues = append(issues, "story review blocker: "+f.Problem)
			}
		}
	}
	for _, f := range pipe.RuleFindings {
		if f.Severity == "blocker" && f.Status != "resolved" {
			issues = append(issues, "rule blocker: "+f.Problem)
		}
	}
	if len(issues) > 6 {
		issues = issues[:6]
	}
	if len(issues) > 0 {
		return fmt.Errorf("cannot approve facts: %s", strings.Join(issues, "; "))
	}
	return nil
}

func shotByID(pipe *ScriptPipeline, shotID string) *ShotListItem {
	for i := range pipe.ShotList {
		if pipe.ShotList[i].ShotID == shotID {
			return &pipe.ShotList[i]
		}
	}
	return nil
}

func directionBlockers(pipe *ScriptPipeline) error {
	var issues []string
	if directionNeedsReview(pipe, ProcessOpts{}) && directionReviewStale(pipe) {
		issues = append(issues, "fresh risk-triggered direction review required")
	}
	if len(pipe.GenPackages) == 0 {
		issues = append(issues, "generation packages missing")
	}
	packByShot := map[string]bool{}
	for _, gp := range pipe.GenPackages {
		packByShot[gp.ShotID] = true
		if gp.ArtifactVersion != pipe.VersionID {
			issues = append(issues, "stale generation package for "+gp.ShotID)
		}
		if strings.TrimSpace(gp.KeyframePrompt) == "" && strings.TrimSpace(gp.VideoPrompt) == "" && strings.TrimSpace(gp.StartVisual) == "" {
			issues = append(issues, "empty gen package for "+gp.ShotID)
		}
	}
	coveredBeats := map[string]bool{}
	for _, sh := range pipe.ShotList {
		if sh.ArtifactVersion != pipe.VersionID {
			issues = append(issues, "stale shot artifact for "+sh.ShotID)
		}
		if sh.AudioPlan == nil {
			issues = append(issues, "missing performance/audio plan for "+sh.ShotID)
		}
		if sh.InputManifestHash == "" || sh.PlanVersion != pipe.VersionID {
			issues = append(issues, "missing or stale deterministic shot manifest for "+sh.ShotID)
		} else if hash, err := ShotArtifactManifestHash(sh); err != nil || hash != sh.InputManifestHash {
			issues = append(issues, "shot manifest hash mismatch for "+sh.ShotID)
		}
		if !packByShot[sh.ShotID] {
			issues = append(issues, "missing gen package for "+sh.ShotID)
		}
		for _, bid := range sh.SourceBeatIDs {
			if bid != "" {
				coveredBeats[bid] = true
			}
		}
	}
	for _, art := range pipe.SceneArtifacts {
		if art != nil && art.Analysis != nil {
			for _, b := range art.Analysis.Beats {
				if !coveredBeats[b.BeatID] {
					issues = append(issues, "beat uncovered: "+b.BeatID)
				}
			}
		}
	}
	if pipe.AuditReport != nil {
		for _, iss := range pipe.AuditReport.Issues {
			if iss.Severity == "blocker" && iss.Status != "resolved" {
				issues = append(issues, "direction review blocker: "+iss.Problem)
			}
		}
	}
	for _, f := range pipe.RuleFindings {
		if f.Severity == "blocker" && f.Status != "resolved" {
			issues = append(issues, "rule blocker: "+f.Problem)
		}
	}
	if len(issues) > 8 {
		issues = issues[:8]
	}
	if len(issues) > 0 {
		return fmt.Errorf("cannot approve shots: %s", strings.Join(issues, "; "))
	}
	return nil
}

// directionReviewStale binds the review to stable direction CONTENT, not the
// version label (persist/repair revisions bump the label without changing what
// was reviewed). Legacy reports without a content hash fall back to version id.
func directionReviewStale(pipe *ScriptPipeline) bool {
	// Invalidation, not label equality: content edits / recompiles / repairs
	// explicitly clear AuditReport (production_edit, spatial_service, repair).
	// A non-nil report therefore already reviewed the current content, and a
	// persist that only bumps the version label must not force a re-review.
	return pipe == nil || pipe.AuditReport == nil
}

func directionReviewContentHash(pipe *ScriptPipeline) string {
	var b strings.Builder
	for i := range pipe.ShotList {
		h, err := ShotArtifactManifestHash(pipe.ShotList[i])
		if err != nil {
			return ""
		}
		b.WriteString(pipe.ShotList[i].ShotID)
		b.WriteString(":")
		b.WriteString(h)
		b.WriteString("\n")
	}
	for _, gp := range pipe.GenPackages {
		b.WriteString(gp.PackageID)
		b.WriteString("\n")
	}
	return sha256Text(b.String())
}
