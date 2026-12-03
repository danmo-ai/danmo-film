package scriptparse

// Workbench adoption bridge: the manual-script workbench runs the same engine
// pipeline and the same Gate decisions as the novel path. This file binds that
// authority into the v4 production aggregates so the media phase (ShotGroup
// compile → omni submit → ingest → EDL → render) consumes exactly the Gate 2
// direction lock — there is no second media path.
//
// Authority rules:
//   - The pipeline always comes from the hash-verified engine snapshot; callers
//     never pass client JSON.
//   - A script revision after a production started is rejected loudly: produced
//     episodes must go through locked_vnext, never a silent rebind.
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
	seriesID, project, err := s.episodeContext(episodeID)
	if err != nil {
		return err
	}
	scriptMD := pipe.SourceDocument.Text
	scriptHash := hashTextV4(scriptMD)
	lockID := stableID("mlock_"+episodeID, scriptHash)

	if existing, err := s.V4.GetAggregate(port.AggLockedScript, lockID); err != nil {
		return err
	} else if existing != nil {
		lockRef, err := refFromMap(asMapV4(existing.State["lock_ref"]))
		if err != nil {
			return err
		}
		if asStringV4(existing.State["script_hash"]) != scriptHash {
			return fmt.Errorf("manual lock %s hash mismatch", lockID)
		}
		if err := s.bindWorkbenchLock(seriesID, episodeID, project, existing, lockRef, scriptMD); err != nil {
			return err
		}
		return s.syncAdoptedWorkflow(episodeID, pipe)
	}

	// A different manual lock already bound to this episode means the script
	// text changed. Unproduced episodes rebind freely; produced episodes must
	// go through locked_vnext so takes/EDL stay traceable.
	if prevRef, err := refFromMap(asMapV4(project.State["locked_script_ref"])); err == nil && prevRef.ArtifactID != lockID {
		if prod, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID); err != nil {
			return err
		} else if prod != nil && asStringV4(prod.State["script_id"]) != "" {
			return fmt.Errorf("episode %s script changed after production started; produced episodes must go through locked_vnext", episodeID)
		}
		if prevAgg, err := s.V4.GetAggregate(port.AggLockedScript, prevRef.ArtifactID); err != nil {
			return err
		} else if prevAgg != nil && prevAgg.Status == "locked" {
			if _, err := s.V4.UpdateAggregate(port.AggLockedScript, prevAgg.ID, prevAgg.Revision, "superseded", nil, "", ""); err != nil {
				return err
			}
		}
	}

	version, err := s.nextVersion(seriesID, "novel.locked_script", lockID)
	if err != nil {
		return err
	}
	approval, err := s.V4.AppendApproval(port.V4Approval{
		Kind: port.ApprovalScriptLock, SeriesID: seriesID, EpisodeID: episodeID,
		AggregateKind: port.AggLockedScript, AggregateID: lockID,
		Version: version, Hash: scriptHash, Decision: "approved", ApprovedBy: "workbench",
		Note: "manual workbench script lock",
	})
	if err != nil {
		return err
	}
	title := firstNonEmpty(strings.TrimSpace(pipe.Title), project.Title)
	// The immutable episode script copy is the human-reviewed source document;
	// its exact hash is the lock's dependency manifest (no upstream candidate).
	scriptPath, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("episodes/%s/scripts/%s_%s/script.md", episodeID, lockID, version), []byte(scriptMD))
	if err != nil {
		return err
	}
	body := map[string]any{
		"script_hash": scriptHash, "dependency_manifest_hash": scriptHash,
		"source_lineage": map[string]any{
			"origin": "manual_workbench", "episode_project_id": episodeID,
			"script_path": scriptPath, "script_hash": scriptHash,
		},
		"review_approval_ref": approval.ID,
		"locked_by":           "workbench", "locked_at": time.Now().UTC().Format(time.RFC3339Nano),
		"episode_title": title,
	}
	e, err := artifacts.NewEnvelope("novel.locked_script", lockID, version, body, nil, nil, artifacts.Producer{Model: "manual_workbench"})
	if err != nil {
		return err
	}
	lockRef, err := s.publishArtifact(seriesID, e)
	if err != nil {
		return err
	}
	lockAgg, err := s.V4.CreateAggregate(port.V4Aggregate{
		Kind: port.AggLockedScript, ID: lockID, SeriesID: seriesID, EpisodeID: episodeID, Status: "locked",
		ActiveVersion: lockRef.Version, ActiveHash: lockRef.Hash,
		State: map[string]any{
			"lock_ref": refMap(lockRef), "script_hash": scriptHash, "title": title,
			"origin": "manual_workbench", "episode_project_id": episodeID,
		},
	})
	if err != nil {
		return err
	}
	if err := s.bindWorkbenchLock(seriesID, episodeID, project, lockAgg, lockRef, scriptMD); err != nil {
		return err
	}
	return s.syncAdoptedWorkflow(episodeID, pipe)
}

// syncAdoptedWorkflow registers the engine snapshot pointers on the production
// aggregate and mirrors whichever gates the workbench already approved. Every
// publish is content-addressed, so re-syncing an unchanged snapshot is cheap
// and creates no duplicate versions.
func (s *ProductionService) syncAdoptedWorkflow(episodeID string, pipe *ScriptPipeline) error {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return fmt.Errorf("production aggregate lost")
	}
	if asStringV4(agg.State["script_id"]) != pipe.ScriptID || asStringV4(agg.State["version_id"]) != pipe.VersionID {
		state := cloneState(agg.State)
		state["script_id"], state["version_id"] = pipe.ScriptID, pipe.VersionID
		state["workflow"] = pipe.Workflow
		fresh, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, agg.Revision, "", state, "", "")
		if err != nil {
			return err
		}
		agg = fresh
	}
	if pipe.Workflow.FactsApproved && pipe.StoryLockHash != "" &&
		refKey(asMapV4(agg.State["story_lock_ref"])) == "" {
		if _, err := s.SyncGateApproval(episodeID, "facts", "approved", "workbench", "adopted from workbench gate 1"); err != nil {
			return err
		}
	}
	if pipe.Workflow.ShotsApproved {
		fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
		if err != nil || fresh == nil {
			return fmt.Errorf("production aggregate lost")
		}
		if refKey(asMapV4(fresh.State["direction_lock_ref"])) == "" {
			if _, err := s.SyncGateApproval(episodeID, "shots", "approved", "workbench", "adopted from workbench gate 2"); err != nil {
				return err
			}
		}
	}
	return nil
}

// bindWorkbenchLock points the episode at the exact lock version, keeps the
// episode script copy present, and starts/verifies the production aggregate.
func (s *ProductionService) bindWorkbenchLock(seriesID, episodeID string, project *port.ProjectDetail, lockAgg *port.V4Aggregate, lockRef artifacts.Ref, scriptMD string) error {
	copyRel := fmt.Sprintf("series/%s/episodes/%s/scripts/%s_%s/script.md", seriesID, episodeID, lockRef.ArtifactID, lockRef.Version)
	if _, err := s.Files.ReadSeriesFile(copyRel); err != nil {
		if _, err := s.Files.WriteSeriesFile(seriesID,
			fmt.Sprintf("episodes/%s/scripts/%s_%s/script.md", episodeID, lockRef.ArtifactID, lockRef.Version), []byte(scriptMD)); err != nil {
			return err
		}
	}
	if refKey(asMapV4(project.State["locked_script_ref"])) != refKey(refMap(lockRef)) {
		state := cloneState(project.State)
		state["locked_script_ref"] = refMap(lockRef)
		if _, err := s.Projects.Update(episodeID, nil, state); err != nil {
			return err
		}
	}
	if lockAgg.Status == "locked" {
		if _, err := s.V4.UpdateAggregate(port.AggLockedScript, lockAgg.ID, lockAgg.Revision, "in_production", nil, "", ""); err != nil {
			return err
		}
	}
	_, err := s.StartProduction(episodeID)
	return err
}

// SyncGateApproval mirrors one human Gate decision from the workbench into the
// production authority: it re-validates the decision against the hash-verified
// engine snapshot, publishes the same per-entity artifacts the novel path
// publishes, and records the same approvals. gate is "facts" or "shots";
// decision is "approved" or "rejected". The engine snapshot must already carry
// the decision (the workbench persists it before calling this).
func (s *ProductionService) SyncGateApproval(episodeID, gate, decision, approvedBy, note string) (*ProductionSnapshot, error) {
	if decision != "approved" && decision != "rejected" {
		return nil, fmt.Errorf("gate decision must be approved or rejected")
	}
	if gate != "facts" && gate != "shots" {
		return nil, fmt.Errorf("unknown gate %q", gate)
	}
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	model := "workbench"
	switch gate {
	case "facts":
		if decision == "approved" {
			if !pipe.Workflow.FactsApproved || pipe.StoryLockHash == "" {
				return nil, fmt.Errorf("workbench facts gate is not approved; approve Gate 1 first")
			}
			if err := s.publishStoryLayer(agg, pipe, model); err != nil {
				return nil, err
			}
			lockRef, err := s.publishStoryLock(agg, pipe, firstNonEmpty(approvedBy, "workbench"), note, "approved")
			if err != nil {
				return nil, err
			}
			if err := s.syncProductionState(agg.ID, "story_locked", map[string]any{
				"story_lock_ref": refMap(lockRef), "story_lock_hash": pipe.StoryLockHash,
				"workflow": pipe.Workflow, "llm_calls": pipe.LLMCalls,
			}, nil); err != nil {
				return nil, err
			}
			if err := s.markStoryAggregates(agg, "locked"); err != nil {
				return nil, err
			}
		} else {
			if _, err := s.publishStoryLock(agg, pipe, firstNonEmpty(approvedBy, "workbench"), note, "rejected"); err != nil {
				// A rejection before any story layer publish has no artifacts to
				// lock; the workflow state below still records the decision.
				if !strings.Contains(err.Error(), "story layer artifacts missing") {
					return nil, err
				}
			}
			if err := s.syncProductionState(agg.ID, "awaiting_story_lock", map[string]any{
				"workflow": pipe.Workflow,
			}, []string{"story_lock_ref", "direction_lock_ref", "shot_refs", "group_refs", "timeline_ref", "render_manifest_ref", "render_asset_id", "final_review_ref", "episode_exit"}); err != nil {
				return nil, err
			}
		}
	case "shots":
		if decision == "approved" {
			if !pipe.Workflow.ShotsApproved {
				return nil, fmt.Errorf("workbench shots gate is not approved; approve Gate 2 first")
			}
			if err := s.publishDirectionLayer(agg, pipe, model); err != nil {
				return nil, err
			}
			lockRef, err := s.publishDirectionLock(agg, pipe, firstNonEmpty(approvedBy, "workbench"), note)
			if err != nil {
				return nil, err
			}
			if err := s.syncProductionState(agg.ID, "direction_locked", map[string]any{
				"direction_lock_ref": refMap(lockRef), "episode_exit": pipe.EpisodeExit,
				"workflow": pipe.Workflow, "llm_calls": pipe.LLMCalls,
			}, nil); err != nil {
				return nil, err
			}
			if err := s.markAggregates(agg, port.AggShotArtifact, "locked"); err != nil {
				return nil, err
			}
		} else {
			if err := s.syncProductionState(agg.ID, "awaiting_direction_lock", map[string]any{
				"workflow": pipe.Workflow,
			}, []string{"direction_lock_ref", "group_refs", "timeline_ref", "render_manifest_ref", "render_asset_id", "final_review_ref", "episode_exit"}); err != nil {
				return nil, err
			}
			if err := s.markAggregates(agg, port.AggShotArtifact, "needs_revision"); err != nil {
				return nil, err
			}
		}
	}
	return s.GetProduction(episodeID)
}

// SyncShotEdit mirrors one validated workbench production edit into the shot
// artifacts and re-opens Gate 2 exactly like ProductionService.EditShot.
func (s *ProductionService) SyncShotEdit(episodeID, shotID string) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	sh := shotByID(pipe, shotID)
	if sh == nil {
		return nil, fmt.Errorf("shot %s not found", shotID)
	}
	lockRef, err := s.storyLockRef(agg)
	if err != nil {
		return nil, err
	}
	if _, err := s.publishShot(agg, pipe, *sh, lockRef, artifacts.Producer{Model: "human_edit"}); err != nil {
		return nil, err
	}
	if err := s.syncProductionState(agg.ID, "awaiting_direction_lock", map[string]any{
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
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, productionID)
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
	_, err = s.V4.UpdateAggregate(port.AggProductionPipeline, productionID, fresh.Revision, status, state, "", "")
	return err
}
