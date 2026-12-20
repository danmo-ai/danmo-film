package scriptparse

// Workbench adoption bridge: the manual-script workbench runs the same engine
// pipeline and the same blueprint decision as the novel path. This file binds
// that authority into the production aggregates so the media phase (ShotGroup
// compile → omni submit → ingest → EDL → render) consumes exactly the blueprint
// direction lock — there is no second media path.
//
// Authority rules:
//   - The pipeline always comes from the hash-verified engine snapshot; callers
//     never pass client JSON.
//   - A script revision after a production started is rejected loudly: produced
//     episodes must go through locked_revision, never a silent rebind.
//   - Adopting an unchanged snapshot is idempotent (content-addressed files).

import (
	"fmt"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

// AdoptWorkbenchPipeline binds a season episode's manual script to the same
// immutable locked_script contract the novel path produces, then starts (or
// re-verifies) its production aggregate. Called after every workbench pipeline
// persistence; cheap and idempotent when nothing changed.
func (s *ProductionService) AdoptWorkbenchPipeline(episodeID string, pipe *ScriptPipeline) error {
	if pipe == nil || pipe.SourceDocument == nil || strings.TrimSpace(pipe.SourceDocument.Text) == "" {
		return fmt.Errorf("workbench pipeline has no source document")
	}
	if pipe.SchemaVersion != PipelineSchemaVersion {
		return fmt.Errorf("unsupported script pipeline schema; old data is not compatible")
	}
	seriesID, episode, err := s.episodeContext(episodeID)
	if err != nil {
		return err
	}
	scriptMD := pipe.SourceDocument.Text
	scriptHash := sha256Text(scriptMD)
	lockID := stableID("mlock_"+episodeID, scriptHash)

	if existing, err := s.Records.GetAggregate(port.AggLockedScript, lockID); err != nil {
		return err
	} else if existing != nil {
		lockRef, err := refFromMap(stateMap(existing.State["lock_ref"]))
		if err != nil {
			return err
		}
		if stateText(existing.State["script_hash"]) != scriptHash {
			return fmt.Errorf("manual lock %s hash mismatch", lockID)
		}
		if err := s.bindWorkbenchLock(seriesID, episodeID, episode, existing, lockRef, scriptMD); err != nil {
			return err
		}
		return s.syncAdoptedWorkflow(episodeID, pipe)
	}

	// A different manual lock already bound to this episode means the script
	// text changed. Unproduced episodes rebind freely; produced episodes must
	// go through locked_revision so takes/EDL stay traceable.
	if prevRef, err := refFromMap(stateMap(episode.State["locked_script_ref"])); err == nil && prevRef.ArtifactID != lockID {
		if prod, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID); err != nil {
			return err
		} else if prod != nil && stateText(prod.State["script_id"]) != "" {
			return fmt.Errorf("episode %s script changed after production started; produced episodes must go through locked_revision", episodeID)
		}
		if prevAgg, err := s.Records.GetAggregate(port.AggLockedScript, prevRef.ArtifactID); err != nil {
			return err
		} else if prevAgg != nil && prevAgg.Status == "locked" {
			if _, err := s.Records.UpdateAggregate(port.AggLockedScript, prevAgg.ID, "superseded", nil); err != nil {
				return err
			}
		}
	}

	approval, err := s.Records.AppendApproval(port.Approval{
		Kind: port.ApprovalScriptLock, SeriesID: seriesID, EpisodeID: episodeID,
		AggregateKind: port.AggLockedScript, AggregateID: lockID,
		Decision: "approved", ApprovedBy: "workbench",
		Note: "manual workbench script lock",
	})
	if err != nil {
		return err
	}
	title := firstNonEmpty(strings.TrimSpace(pipe.Title), episode.Title)
	// The immutable episode script copy is the human-reviewed source document;
	// its exact hash is the lock's dependency manifest (no upstream candidate).
	scriptPath, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("episodes/%s/scripts/%s/script.md", episodeID, lockID), []byte(scriptMD))
	if err != nil {
		return err
	}
	body := map[string]any{
		"script_hash": scriptHash, "dependency_manifest_hash": scriptHash,
		"source_lineage": map[string]any{
			"origin": "manual_workbench", "episode_id": episodeID,
			"script_path": scriptPath, "script_hash": scriptHash,
		},
		"review_approval_ref": approval.ID,
		"locked_by":           "workbench", "locked_at": time.Now().UTC().Format(time.RFC3339Nano),
		"episode_title": title,
	}
	e, err := artifacts.NewEnvelope("novel.locked_script", lockID, body, nil, nil, artifacts.Producer{Model: "manual_workbench"})
	if err != nil {
		return err
	}
	lockRef, err := s.publishArtifact(seriesID, e)
	if err != nil {
		return err
	}
	lockAgg, err := s.Records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggLockedScript, ID: lockID, SeriesID: seriesID, EpisodeID: episodeID, Status: "locked",
		State: map[string]any{
			"lock_ref": refMap(lockRef), "script_hash": scriptHash, "title": title,
			"origin": "manual_workbench", "episode_id": episodeID,
		},
	})
	if err != nil {
		return err
	}
	if err := s.bindWorkbenchLock(seriesID, episodeID, episode, lockAgg, lockRef, scriptMD); err != nil {
		return err
	}
	return s.syncAdoptedWorkflow(episodeID, pipe)
}

// syncAdoptedWorkflow registers the engine snapshot pointers on the production
// aggregate and mirrors a completed blueprint approval. Every publish is
// content-addressed, so re-syncing an unchanged snapshot is cheap and creates
// no duplicate versions.
func (s *ProductionService) syncAdoptedWorkflow(episodeID string, pipe *ScriptPipeline) error {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return fmt.Errorf("production aggregate lost")
	}
	// Register the engine pointers only when the pipeline snapshot actually
	// exists on disk. Before the first run (manual script adopted without a
	// parse) prepareRun initializes them from the locked script itself.
	if _, loadErr := s.engine.LoadLatestPipeline(pipe.ScriptID, pipe.VersionID); loadErr == nil {
		state := cloneState(agg.State)
		state["script_id"], state["version_id"] = pipe.ScriptID, pipe.VersionID
		state["workflow"] = pipe.Workflow
		fresh, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "", state)
		if err != nil {
			return err
		}
		agg = fresh
	}
	if pipe.Workflow.ShotsApproved && refKey(stateMap(agg.State["direction_lock_ref"])) == "" {
		// Completed pipelines may predate the production aggregate refs. Only
		// mirror approval when the review packet is actually ready; never turn a
		// read/adopt path into a 500 because an old packet is still draft.
		if packet, packetErr := BuildReviewPacket(pipe, "production_blueprint", agg.ID+"_blueprint"); packetErr == nil && packet.Status == ArtifactReadyForReview && packet.Reviewed {
			if _, err := s.ApproveProductionBlueprint(episodeID, "", "", "workbench", "adopted blueprint approval"); err != nil {
				return err
			}
		}
	}
	// A workbench blueprint candidate must own the same per-entity story/direction
	// files the novel path publishes, otherwise the single blueprint approval has
	// no story_global_ref/shot_refs to lock. Content-addressed and idempotent.
	if pipe.Workflow.AwaitingReview == "blueprint" && !pipe.Workflow.ShotsApproved &&
		stateMap(agg.State["story_global_ref"]) == nil && len(pipe.ShotList) > 0 {
		fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
		if err != nil || fresh == nil {
			return fmt.Errorf("production aggregate lost")
		}
		if err := s.publishStoryLayer(fresh, pipe, "workbench"); err != nil {
			return err
		}
		if _, err := s.publishStoryBaseline(fresh, pipe); err != nil {
			return err
		}
		if err := s.publishDirectionLayer(fresh, pipe, "workbench"); err != nil {
			return err
		}
	}
	return nil
}

// bindWorkbenchLock points the episode at the exact lock version, keeps the
// episode script copy present, and starts/verifies the production aggregate.
func (s *ProductionService) bindWorkbenchLock(seriesID, episodeID string, episode *port.EpisodeDetail, lockAgg *port.ProductionRecord, lockRef artifacts.Ref, scriptMD string) error {
	copyRel := fmt.Sprintf("series/%s/episodes/%s/scripts/%s/script.md", seriesID, episodeID, lockRef.ArtifactID)
	if _, err := s.Files.ReadSeriesFile(copyRel); err != nil {
		if _, err := s.Files.WriteSeriesFile(seriesID,
			fmt.Sprintf("episodes/%s/scripts/%s/script.md", episodeID, lockRef.ArtifactID), []byte(scriptMD)); err != nil {
			return err
		}
	}
	if refKey(stateMap(episode.State["locked_script_ref"])) != refKey(refMap(lockRef)) {
		state := cloneState(episode.State)
		state["locked_script_ref"] = refMap(lockRef)
		if _, err := s.Episodes.Update(episodeID, nil, state); err != nil {
			return err
		}
	}
	if lockAgg.Status == "locked" {
		if _, err := s.Records.UpdateAggregate(port.AggLockedScript, lockAgg.ID, "in_production", nil); err != nil {
			return err
		}
	}
	_, err := s.StartProduction(episodeID)
	return err
}

// SyncShotEdit mirrors one validated workbench production edit into the shot
// artifacts and re-opens the blueprint exactly like ProductionService.EditShot.
func (s *ProductionService) SyncShotEdit(episodeID, shotID string) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	sh := shotByID(pipe, shotID)
	if sh == nil {
		return nil, fmt.Errorf("shot %s not found", shotID)
	}
	// Mirror EditShot: a workbench edit re-opens Gate 2. Keeping an approved
	// workflow here while the record said awaiting_blueprint produced the
	// contradictory "completed but awaiting approval" snapshot.
	pipe.Workflow.ShotsApproved, pipe.Workflow.AwaitingReview = false, "blueprint"
	pipe.Workflow.Stage, pipe.Workflow.Status = StageBlueprint, "awaiting_review"
	if err := persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{"decision": "workbench_shot_edit", "shot_id": shotID}); err != nil {
		return nil, err
	}
	lockRef, err := s.storyLockRef(agg)
	if err != nil {
		return nil, err
	}
	if _, err := s.publishShot(agg, pipe, *sh, lockRef, artifacts.Producer{Model: "human_edit"}); err != nil {
		return nil, err
	}
	if err := s.syncProductionState(agg.ID, "awaiting_blueprint", map[string]any{
		"workflow": pipe.Workflow,
	}, []string{"direction_lock_ref", "group_refs", "timeline_ref", "render_manifest_ref", "render_asset_id", "final_review_ref", "episode_exit"}); err != nil {
		return nil, err
	}
	if err := s.markAggregates(agg, port.AggShotArtifact, "needs_revision"); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// syncProductionState merges pointer/workflow fields into the fresh aggregate
// state under optimistic revision. Content bodies never enter SQLite. Removed
// keys invalidate downstream pointers when a gate re-opens.
func (s *ProductionService) syncProductionState(productionID, status string, fields map[string]any, remove []string) error {
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, productionID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	for _, k := range remove {
		delete(state, k)
	}
	for k, v := range fields {
		state[k] = v
	}
	_, err = s.Records.UpdateAggregate(port.AggProductionPipeline, productionID, status, state)
	return err
}
