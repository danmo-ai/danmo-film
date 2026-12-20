package scriptparse

// Persistent multi-step execution for production runs. A blueprint/reparse is a
// Job like any other async work in Film: the HTTP call returns the task id at
// once, every pipeline stage is recorded as a JobStep with its LLM spend and
// artifact refs, and the result is written back by the same id. A browser tab is
// never the owner of progress, and a dropped request no longer aborts the run.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
)

// ProductionJobTimeout bounds one background blueprint/reparse run. It replaces
// the old per-HTTP-request deadline, which used to kill real runs mid-pipeline.
const ProductionJobTimeout = 20 * time.Minute

// StartBlueprintJob creates the persisted job and starts the run in the
// background, returning the task id immediately.
func (s *ProductionService) StartBlueprintJob(ctx context.Context, episodeID string, opts ProductionRunOptions) (*port.Job, error) {
	if s.Jobs == nil {
		return nil, fmt.Errorf("job store required for a persistent production run")
	}
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil {
		return nil, err
	}
	if agg == nil {
		// A first-time blueprint run creates the production before the job starts.
		if _, err := s.StartProduction(episodeID); err != nil {
			return nil, err
		}
		if agg, err = s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID); err != nil || agg == nil {
			return nil, fmt.Errorf("episode %s has no production", episodeID)
		}
	}
	job, err := s.Jobs.Create(port.Job{
		Kind: port.JobKindParse, Phase: "script_parse", Status: port.JobQueued,
		OwnerID:  s.InstanceID,
		SeriesID: agg.SeriesID, EpisodeID: episodeID,
		Request: map[string]any{
			"reparse": opts.Reparse, "review_only": opts.ReviewOnly, "target_duration_sec": opts.TargetDurationSec,
			"model": opts.Model, "locale": opts.Locale, "preferred_shot_sec": opts.PreferredShotSec, "max_shot_sec": opts.MaxShotSec,
			"preserve_script": opts.PreserveScript, "preserve_characters": opts.PreserveCharacters, "preserve_scenes": opts.PreserveScenes, "preserve_props": opts.PreserveProps,
			"director_profile_id": opts.DirectorProfileID,
		},
		Target: map[string]any{"episode_id": episodeID},
	})
	if err != nil {
		return nil, err
	}
	go s.runBlueprintJob(job.ID, episodeID, opts)
	return job, nil
}

// runBlueprintJob executes the pipeline and records every stage as a step.
func (s *ProductionService) runBlueprintJob(jobID, episodeID string, opts ProductionRunOptions) {
	// The job owns its own background context, so it must re-apply the scopes
	// the HTTP request carried: the episode for 剧/集 attribution in the model
	// log, and the job id as the run so one blueprint run is one log row.
	ctx, cancel := context.WithTimeout(context.Background(), ProductionJobTimeout)
	defer cancel()
	ctx = port.WithLLMEpisode(ctx, episodeID)
	ctx = port.WithLLMRunScope(ctx, jobID, "production")
	_ = s.Jobs.UpdateProgress(jobID, 0.05, port.JobRunning)
	current := ""
	steps := 0
	on := func(ev ProgressEvent) {
		if ev.Stage == "" {
			return
		}
		if ev.Stage != current {
			if current != "" {
				s.recordJobStep(jobID, port.JobStep{Name: current, Status: "completed", FinishedAt: time.Now().Format(time.RFC3339)})
			}
			current = ev.Stage
			steps++
			s.recordJobStep(jobID, port.JobStep{Name: current, Status: "running", StartedAt: time.Now().Format(time.RFC3339), Data: map[string]any{"message": ev.Message}})
			_ = s.Jobs.UpdateProgress(jobID, float64(ev.Pct)/100.0, port.JobRunning)
		}
	}
	var snap *ProductionSnapshot
	var err error
	if opts.Reparse {
		// The reparse shares the same persisted job: the steps and the result are
		// recorded under the same task id as a fresh blueprint run.
		snap, err = s.reparseProduction(ctx, episodeID, ReparseOptions{
			PreserveScript: opts.PreserveScript, PreserveCharacters: opts.PreserveCharacters,
			PreserveScenes: opts.PreserveScenes, PreserveProps: opts.PreserveProps,
			ScriptText: opts.ScriptText, Model: opts.Model, Locale: opts.Locale,
			TargetDurationSec: opts.TargetDurationSec, PreferredShotSec: opts.PreferredShotSec, MaxShotSec: opts.MaxShotSec,
			DirectorProfileID: opts.DirectorProfileID, SceneHints: opts.SceneHints,
		}, on)
	} else {
		snap, err = s.runProductionBlueprint(ctx, episodeID, opts, on)
	}
	if errors.Is(err, ErrProductionRunInProgress) {
		// The live run owns this job id; a duplicate/resumed entry must not mark
		// the shared job failed while the real run is still producing output.
		log.Printf("parse job %s: episode %s is already running in this process; leaving the job to its owner", jobID, episodeID)
		return
	}
	if err == nil {
		// Persist the workbench projection server-side: the UI must show the new
		// plan even when the client that started the job disconnected.
		if syncErr := s.SyncEpisodeProjection(episodeID); syncErr != nil {
			log.Printf("parse job %s: workbench projection sync failed: %v", jobID, syncErr)
		}
	}
	if current != "" {
		status := "completed"
		if err != nil {
			status = "failed"
		}
		s.recordJobStep(jobID, port.JobStep{Name: current, Status: status, FinishedAt: time.Now().Format(time.RFC3339), Error: errorText(err)})
	}
	status := port.JobCompleted
	message := ""
	if err != nil {
		status, message = port.JobFailed, err.Error()
	}
	result := map[string]any{"steps": steps}
	if snap != nil {
		result["status"] = snap.Status
		result["production_id"] = snap.ProductionID
		if refs, ok := snap.State["shot_refs"].([]any); ok {
			result["shot_count"] = len(refs)
		}
	}
	_ = s.Jobs.Finish(jobID, status, message, result)
}

func (s *ProductionService) recordJobStep(jobID string, step port.JobStep) {
	if s.Jobs == nil {
		return
	}
	_ = s.Jobs.RecordStep(jobID, step)
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ResumeBlueprintJob restarts the persisted pipeline under the same job ID.
// Completed stages are skipped by the existing authoritative snapshot checks.
func (s *ProductionService) ResumeBlueprintJob(ctx context.Context, job port.Job) error {
	if job.ID == "" || job.EpisodeID == "" {
		return fmt.Errorf("parse job id and episode_id are required")
	}
	request := job.Request
	opts := ProductionRunOptions{
		Reparse: asBool(request["reparse"]), ReviewOnly: asBool(request["review_only"]),
		TargetDurationSec: asFloat(request["target_duration_sec"], 0),
		Model:             asString(request["model"]), Locale: asString(request["locale"]),
		PreferredShotSec: asFloat(request["preferred_shot_sec"], 0), MaxShotSec: asFloat(request["max_shot_sec"], 0),
		PreserveScript: asBool(request["preserve_script"]), PreserveCharacters: asBool(request["preserve_characters"]),
		PreserveScenes: asBool(request["preserve_scenes"]), PreserveProps: asBool(request["preserve_props"]),
		DirectorProfileID: asString(request["director_profile_id"]),
	}
	s.runBlueprintJob(job.ID, job.EpisodeID, opts)
	return nil
}

func asBool(v any) bool { b, _ := v.(bool); return b }
