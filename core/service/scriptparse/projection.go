package scriptparse

import (
	"fmt"

	"github.com/danmo-ai/danmo-film/core/port"
)

// SyncEpisodeProjection mirrors the authoritative engine pipeline into the
// episode workbench state (script_pipeline, shots, roster attachments). It never
// rebinds the script lock: the blueprint run already owns that lock. The
// blueprint job calls it on success so the UI has output even if the client
// disconnects, and the explicit /project endpoint uses it for repair.
func (s *ProductionService) SyncEpisodeProjection(episodeID string) error {
	if s == nil || s.Episodes == nil {
		return fmt.Errorf("episode store required")
	}
	_, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return err
	}
	episode, err := s.Episodes.Get(episodeID)
	if err != nil || episode == nil {
		return fmt.Errorf("long video episode not found")
	}
	if episode.State == nil {
		episode.State = map[string]any{}
	}
	episode.State["script_pipeline"] = pipe
	if pipe != nil && len(pipe.ShotList) > 0 &&
		(pipe.Workflow.FactsApproved || pipe.Workflow.AwaitingReview == "blueprint") {
		episode.State["shots"] = mergeShotsOntoStoryboard(episode.State["shots"], ShotsFromPipeline(pipe))
	}
	if pipe != nil && pipe.EntityRegistry != nil {
		var seriesState map[string]any
		if s.Series != nil && stateText(episode.State["series_id"]) != "" {
			if series, getErr := s.Series.Get(stateText(episode.State["series_id"])); getErr != nil {
				return getErr
			} else if series != nil {
				seriesState = series.State
			}
		}
		attach := AttachRosterToEpisode(pipe, episode.State, seriesState)
		episode.State["characters"] = attach.Characters
		episode.State["scenes"] = attach.Scenes
		episode.State["cast"] = attach.Cast
		episode.State["scene_cast"] = attach.SceneCast
		episode.State["character_links"] = attach.CharacterLinks
		episode.State["scene_links"] = attach.SceneLinks
	}
	title := episode.Title
	updated, err := s.Episodes.Update(episodeID, &title, episode.State)
	if err != nil {
		return err
	}
	if updated == nil {
		return fmt.Errorf("long video episode not found")
	}
	return nil
}

// RevalidateProduction re-runs deterministic checks without an LLM call:
// continuity roster sanitization, lint, a new immutable snapshot and rebinding
// of the review hashes. Used when derived data changed (for example a bridge
// from an older episode) and another repair round would be wasteful.
func (s *ProductionService) RevalidateProduction(episodeID string) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRunForReview(episodeID)
	if err != nil {
		return nil, err
	}
	SanitizeContinuityRoster(pipe)
	// Content is authoritative; a stale deterministic manifest hash is normalized
	// here so approval is not blocked by bookkeeping that the run path already
	// repairs. The normalization is recorded as a resolved AUTO_MANIFEST finding.
	repairShotManifestHashes(pipe)
	LintPipeline(pipe)
	if err := persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{"decision": "deterministic_revalidate"}); err != nil {
		return nil, err
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return nil, err
	}
	if err := s.bindReviewHashesToPersistedContent(agg, pipe); err != nil {
		return nil, err
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	return s.snapshot(fresh)
}

// mergeShotsOntoStoryboard overlays the pipeline projection onto stored
// storyboard shots, matched by id so client-owned media fields survive.
func mergeShotsOntoStoryboard(existing any, projected []map[string]any) []any {
	rows, _ := existing.([]any)
	byID := map[string]map[string]any{}
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok {
			if id := stateText(m["id"]); id != "" {
				byID[id] = m
			}
		}
	}
	out := make([]any, 0, len(projected))
	for _, p := range projected {
		id := stateText(p["id"])
		merged := map[string]any{}
		if prev := byID[id]; prev != nil {
			for k, v := range prev {
				merged[k] = v
			}
		}
		for k, v := range p {
			merged[k] = v
		}
		out = append(out, merged)
	}
	return out
}