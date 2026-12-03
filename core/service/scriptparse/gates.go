package scriptparse

import (
	"fmt"
	"strings"
)

func ApproveFacts(pipe *ScriptPipeline) error {
	if err := requireCurrentPipeline(pipe); err != nil {
		return err
	}
	if pipe.Workflow.FactsApproved || pipe.Workflow.AwaitingReview != "facts" {
		return fmt.Errorf("facts gate is not awaiting review")
	}
	if pipe.StoryMap == nil || len(pipe.SceneArtifacts) == 0 {
		return fmt.Errorf("pipeline incomplete for facts approval")
	}
	if pipe.StoryReview == nil || !pipe.StoryReview.Reviewed {
		return fmt.Errorf("independent story review required")
	}
	LintPipeline(pipe)
	if err := gate1Blockers(pipe); err != nil {
		return err
	}
	lock, err := storyLockHash(pipe)
	if err != nil {
		return err
	}
	pipe.StoryLockHash = lock
	pipe.Workflow.FactsApproved, pipe.Workflow.AwaitingReview = true, ""
	pipe.Workflow.Status, pipe.Workflow.Stage, pipe.Workflow.Error = "completed", StageGate1, ""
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
	recordLocalStage(pipe, StageGate1, "completed")
	return nil
}

func RejectFacts(pipe *ScriptPipeline) error {
	if pipe == nil || pipe.StoryMap == nil {
		return fmt.Errorf("pipeline incomplete for facts rejection")
	}
	if pipe.Workflow.AwaitingReview != "facts" {
		return fmt.Errorf("facts gate is not awaiting review")
	}
	pipe.Workflow.FactsApproved, pipe.Workflow.AwaitingReview = false, "facts"
	pipe.Workflow.Stage, pipe.Workflow.Status = StageGate1, "rejected"
	pipe.StoryMap.ReviewStatus = ReviewRejected
	if pipe.Continuity != nil {
		pipe.Continuity.ReviewStatus = ReviewRejected
	}
	for _, art := range pipe.SceneArtifacts {
		art.ReviewStatus = ReviewRejected
	}
	recordLocalStage(pipe, StageGate1, "rejected")
	return nil
}

func RejectShots(pipe *ScriptPipeline) error {
	if pipe == nil || len(pipe.ShotList) == 0 {
		return fmt.Errorf("shots not ready for rejection")
	}
	if pipe.Workflow.AwaitingReview != "shots" {
		return fmt.Errorf("shots gate is not awaiting review")
	}
	pipe.Workflow.ShotsApproved, pipe.Workflow.AwaitingReview = false, "shots"
	pipe.Workflow.Stage, pipe.Workflow.Status = StageGate2, "rejected"
	for i := range pipe.ShotList {
		pipe.ShotList[i].ReviewStatus = ReviewRejected
	}
	for i := range pipe.GenPackages {
		pipe.GenPackages[i].ReviewStatus = ReviewRejected
	}
	if pipe.AuditReport != nil {
		pipe.AuditReport.ReviewStatus = ReviewRejected
	}
	recordLocalStage(pipe, StageGate2, "rejected")
	return nil
}

func ApproveShots(pipe *ScriptPipeline) error {
	if err := requireCurrentPipeline(pipe); err != nil {
		return err
	}
	if pipe.Workflow.ShotsApproved || pipe.Workflow.AwaitingReview != "shots" {
		return fmt.Errorf("shots gate is not awaiting review")
	}
	if !pipe.Workflow.FactsApproved || pipe.StoryLockHash == "" || len(pipe.ShotList) == 0 {
		return fmt.Errorf("shots not ready for approval")
	}
	LintPipeline(pipe)
	if err := gate2Blockers(pipe); err != nil {
		return err
	}
	exit, err := FinalizeEpisodeExit(pipe)
	if err != nil {
		return err
	}
	pipe.EpisodeExit = exit
	pipe.Workflow.ShotsApproved, pipe.Workflow.AwaitingReview = true, ""
	pipe.Workflow.Status, pipe.Workflow.Stage = "completed", StageDone
	for i := range pipe.ShotList {
		pipe.ShotList[i].ReviewStatus = ReviewApproved
	}
	for i := range pipe.GenPackages {
		pipe.GenPackages[i].ReviewStatus = ReviewApproved
	}
	if pipe.AuditReport != nil {
		pipe.AuditReport.ReviewStatus = ReviewApproved
	}
	// Gate 2 approves model-independent production facts only. ShotGroup
	// compilation (typed OmniVideoRequest) belongs to the media phase and
	// consumes exactly this lock; legacy per-shot render plans are removed.
	recordLocalStage(pipe, StageGate2, "completed")
	return nil
}

func gate1Blockers(pipe *ScriptPipeline) error {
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

func gate2Blockers(pipe *ScriptPipeline) error {
	var issues []string
	if directionNeedsReview(pipe, ProcessOpts{}) && (pipe.AuditReport == nil || pipe.AuditReport.SourceVersionID != pipe.VersionID) {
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
