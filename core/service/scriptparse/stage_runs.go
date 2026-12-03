package scriptparse

import (
	"fmt"
	"strings"
	"time"
)

const maxStageRuns = 120

func trackStageRun(pipe *ScriptPipeline, stage string, opts ProcessOpts, fn func() (int, error)) (int, error) {
	run := StageRun{
		ID:        safeArtifactName(firstNonEmpty(opts.StageRunID, fmt.Sprintf("%s_%d", stage, time.Now().UnixNano()))),
		Stage:     stage,
		Status:    "running",
		SceneIDs:  append([]string(nil), opts.OnlySceneIDs...),
		ShotIDs:   append([]string(nil), opts.OnlyShotIDs...),
		StartedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	pipe.StageRuns = append(pipe.StageRuns, run)
	if len(pipe.StageRuns) > maxStageRuns {
		pipe.StageRuns = pipe.StageRuns[len(pipe.StageRuns)-maxStageRuns:]
	}
	pipe.Workflow.Stage = stage
	pipe.Workflow.Status = "running"
	pipe.Workflow.AwaitingReview = ""
	pipe.Workflow.Error = ""
	expected := expectedStageCalls(pipe, stage, opts)
	calls, err := fn()
	record := &pipe.StageRuns[len(pipe.StageRuns)-1]
	record.LLMCalls = calls
	if calls > expected {
		record.AutoRetries = calls - expected
	}
	record.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		record.Status = "failed"
		record.Error = err.Error()
		pipe.Workflow.Stage = stage
		pipe.Workflow.Status = "failed"
		pipe.Workflow.Error = err.Error()
		return calls, err
	}
	record.Status = "completed"
	pipe.Workflow.Error = ""
	return calls, nil
}

func recordLocalStage(pipe *ScriptPipeline, stage, status string) {
	if pipe == nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	pipe.StageRuns = append(pipe.StageRuns, StageRun{
		ID: fmt.Sprintf("%s_%d", stage, time.Now().UnixNano()), Stage: stage,
		Status: status, StartedAt: time.Now().UTC().Format(time.RFC3339Nano), FinishedAt: now,
	})
	if len(pipe.StageRuns) > maxStageRuns {
		pipe.StageRuns = pipe.StageRuns[len(pipe.StageRuns)-maxStageRuns:]
	}
}

// persistLocalStage gives deterministic preprocessing and human decisions the
// same complete immutable packet as LLM stages.
func persistLocalStage(pipe *ScriptPipeline, store ArtifactStore, stage string, input map[string]any) error {
	if store == nil {
		return nil
	}
	return persistStagePacket(pipe, store, stage, input, map[string]any{"pipeline": pipe})
}

// PersistReviewDecision persists a human Gate 1 / Gate 2 decision (approve,
// reject, production edit) as an immutable review packet. It shares the
// run-identity rules of persistLocalStage: an already persisted stage run is
// never overwritten — a fresh immutable root is recorded instead.
func PersistReviewDecision(pipe *ScriptPipeline, store ArtifactStore, stage string, input map[string]any) error {
	if store == nil {
		return nil
	}
	return persistStagePacket(pipe, store, stage, input, PipelineReviewSnapshot(pipe))
}

func persistStagePacket(pipe *ScriptPipeline, store ArtifactStore, stage string, input, output any) error {
	// Reuse the tracked stage run only when it has never been persisted; any
	// repeated gate decision or production edit owns a fresh immutable root.
	persisted := map[string]bool{}
	for i := range pipe.ArtifactRuns {
		persisted[pipe.ArtifactRuns[i].RunID] = true
	}
	reuse := len(pipe.StageRuns) > 0 && pipe.StageRuns[len(pipe.StageRuns)-1].Stage == stage && !persisted[pipe.StageRuns[len(pipe.StageRuns)-1].ID]
	if !reuse {
		recordLocalStage(pipe, stage, "persisted")
	}
	// Register the run identity inside the snapshot BEFORE persisting, so the
	// saved pipeline.json already knows this root exists. Without this every
	// later gate decision or production edit would reuse the same run ID and
	// collide with the immutable packet written here.
	runID := pipe.StageRuns[len(pipe.StageRuns)-1].ID
	pipe.ArtifactRuns = append(pipe.ArtifactRuns, ArtifactRunManifest{
		Stage: stage, RunID: runID, StartedAt: latestStageStartedAt(pipe, runID),
	})
	manifest, err := store.PersistRun(pipe, stage, input, output)
	if err != nil {
		pipe.ArtifactRuns = pipe.ArtifactRuns[:len(pipe.ArtifactRuns)-1]
		// Legacy snapshots were written before the run identity was recorded, so
		// a reload can still point at a root that already exists on disk. Never
		// overwrite it: mint a fresh run and retry once.
		if reuse && strings.Contains(err.Error(), "immutable artifact exists") {
			recordLocalStage(pipe, stage, "persisted")
			runID = pipe.StageRuns[len(pipe.StageRuns)-1].ID
			pipe.ArtifactRuns = append(pipe.ArtifactRuns, ArtifactRunManifest{
				Stage: stage, RunID: runID, StartedAt: latestStageStartedAt(pipe, runID),
			})
			if manifest, err = store.PersistRun(pipe, stage, input, output); err != nil {
				pipe.ArtifactRuns = pipe.ArtifactRuns[:len(pipe.ArtifactRuns)-1]
				return err
			}
			pipe.ArtifactRuns[len(pipe.ArtifactRuns)-1] = *manifest
			return nil
		}
		return err
	}
	pipe.ArtifactRuns[len(pipe.ArtifactRuns)-1] = *manifest
	return nil
}

func expectedStageCalls(pipe *ScriptPipeline, stage string, opts ProcessOpts) int {
	switch stage {
	case StageStoryGlobal, StageStoryReview, StageDirectionReview:
		return 1
	case StageStoryScenes, StageDirectionScenes:
		return len(opts.OnlySceneIDs)
	default:
		return 0
	}
}
