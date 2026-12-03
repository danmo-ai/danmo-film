package scriptparse

// PipelineReviewSnapshot is the human decision persisted at Gate 1 / Gate 2.
func PipelineReviewSnapshot(pipe *ScriptPipeline) map[string]any {
	if pipe == nil {
		return map[string]any{}
	}
	return map[string]any{
		"script_id": pipe.ScriptID, "version_id": pipe.VersionID,
		"workflow": pipe.Workflow, "story_review": pipe.StoryReview, "story_lock_hash": pipe.StoryLockHash, "visual_designs": pipe.VisualDesigns,
		"scene_artifacts": pipe.SceneArtifacts, "shot_list": pipe.ShotList,
		"generation_packages": pipe.GenPackages, "audit_report": pipe.AuditReport,
		"episode_exit": pipe.EpisodeExit,
	}
}

// These are prompt-bearing inputs only. Provider credentials never enter packets.
