package scriptparse

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
)

type ReparseOptions struct {
	PreserveScript     bool
	PreserveCharacters bool
	PreserveScenes     bool
	PreserveProps      bool
	ScriptText         string
	Model              string
	Locale             string
	TargetDurationSec  float64
	PreferredShotSec   float64
	MaxShotSec         float64
	DirectorProfileID  string
	SceneHints         []SceneHint
}

// ReparseProduction clears the episode production plan and regenerates it from
// the script. It keeps only the entity libraries the caller selected; series
// library files are never deleted, they are only excluded from parser reuse.
func (s *ProductionService) ReparseProduction(ctx context.Context, episodeID string, opts ReparseOptions) (*ProductionSnapshot, error) {
	return s.reparseProduction(ctx, episodeID, opts, nil)
}

// reparseProduction carries the optional progress callback so a job-based run
// records the same steps as a fresh blueprint run.
func (s *ProductionService) reparseProduction(ctx context.Context, episodeID string, opts ReparseOptions, on StageProgressFn) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		if !errors.Is(err, ErrPipelineSchemaUnsupported) {
			return nil, err
		}
		// Legacy schema: there is nothing trustworthy to preserve. Rebuild from
		// the locked script instead of refusing the reparse that would upgrade it.
		agg, err = s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
		if err != nil || agg == nil {
			return nil, fmt.Errorf("episode %s has no production", episodeID)
		}
		pipe = nil
	}
	var roster ExistingRoster
	if opts.PreserveCharacters && pipe != nil && pipe.EntityRegistry != nil {
		for _, c := range pipe.EntityRegistry.Characters {
			row := ExistingCharacter{ID: c.CharacterID, Scope: firstNonEmpty(c.Scope, ScopeEpisode), Name: c.Name, Aliases: c.Aliases, VisualIdentity: c.VisualIdentity, IdentityBaseline: c.IdentityBaseline}
			for _, l := range c.Looks {
				row.Looks = append(row.Looks, ExistingLook{ID: firstNonEmpty(l.LookID, l.ExistingLookID), Scope: firstNonEmpty(l.Scope, ScopeEpisode), Label: l.Label, Body: l.Body})
			}
			roster.Characters = append(roster.Characters, row)
		}
	}
	if opts.PreserveScenes && pipe != nil && pipe.EntityRegistry != nil {
		for _, l := range pipe.EntityRegistry.Locations {
			row := ExistingScene{ID: l.LocationID, Scope: firstNonEmpty(l.Scope, ScopeEpisode), Name: l.Name}
			for _, lk := range l.Looks {
				row.Looks = append(row.Looks, ExistingLook{ID: firstNonEmpty(lk.LookID, lk.ExistingLookID), Scope: firstNonEmpty(lk.Scope, ScopeEpisode), Label: lk.Label, Body: lk.Body})
			}
			roster.Scenes = append(roster.Scenes, row)
		}
	}
	if opts.PreserveProps && pipe != nil && pipe.EntityRegistry != nil {
		for _, p := range pipe.EntityRegistry.Props {
			roster.Props = append(roster.Props, ExistingProp{ID: p.ElementID, Scope: firstNonEmpty(p.Scope, ScopeEpisode), Name: p.Name, Description: p.Description, Category: p.Category})
		}
	}
	if err := s.clearProductionPlan(agg); err != nil {
		return nil, err
	}
	if !opts.PreserveScript && opts.ScriptText != "" && (pipe == nil || pipe.SourceDocument == nil || opts.ScriptText != pipe.SourceDocument.Text) {
		title := ""
		if pipe != nil {
			title = pipe.Title
		}
		fresh, err := Preprocess(opts.ScriptText, title)
		if err != nil {
			return nil, err
		}
		locale := opts.Locale
		if locale == "" && pipe != nil {
			locale = pipe.Locale
		}
		fresh.Locale = NormalizeLocale(locale)
		if _, err := s.StartProduction(episodeID); err != nil {
			return nil, err
		}
		if err := s.AdoptWorkbenchPipeline(episodeID, fresh); err != nil {
			return nil, err
		}
	}
	runOpts := ProductionRunOptions{
		Model: opts.Model, Locale: opts.Locale,
		TargetDurationSec: opts.TargetDurationSec, PreferredShotSec: opts.PreferredShotSec, MaxShotSec: opts.MaxShotSec,
		DirectorProfileID: opts.DirectorProfileID, SceneHints: opts.SceneHints,
		Reparse: true, PreserveScript: opts.PreserveScript,
		PreserveCharacters: opts.PreserveCharacters, PreserveScenes: opts.PreserveScenes, PreserveProps: opts.PreserveProps,
		PreservedRoster:  &roster,
		PreviousPipeline: pipe,
	}
	return s.runProductionBlueprint(ctx, episodeID, runOpts, on)
}

func (s *ProductionService) clearProductionPlan(agg *port.ProductionRecord) error {
	// Production records carry lineage; deleting them is blocked by design.
	// Reset them instead so the next full run overwrites the same identities.
	state := cloneState(agg.State)
	for _, key := range []string{
		"script_id", "version_id", "story_lock_ref", "story_lock_hash",
		"direction_lock_ref", "blueprint_approval_hash", "group_refs",
		"timeline_ref", "render_manifest_ref", "render_asset_id",
		"final_review_ref", "impact_ref", "episode_exit",
	} {
		delete(state, key)
	}
	state["reparse_reset_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "created", state); err != nil {
		return err
	}
	for _, kind := range []string{port.AggShotGroup, port.AggMediaTake, port.AggEpisodeTimeline, port.AggRenderManifest, port.AggFinalReview} {
		rows, err := s.Records.ListAggregates(kind, agg.SeriesID, agg.EpisodeID, 10000)
		if err != nil {
			return err
		}
		for _, row := range rows {
			next := cloneState(row.State)
			switch kind {
			case port.AggShotGroup:
				delete(next, "task_id")
				delete(next, "submitted_request_hash")
				delete(next, "take_refs")
				next["status"] = "needs_revision"
			case port.AggMediaTake:
				// media_take has no "stale" state; superseded is the invalidation
				// state used everywhere else.
				next["status"] = "superseded"
			}
			status := "needs_revision"
			if kind == port.AggMediaTake {
				status = "superseded"
			}
			if _, err := s.Records.UpdateAggregate(kind, row.ID, status, next); err != nil {
				return fmt.Errorf("reset %s %s: %w", kind, row.ID, err)
			}
		}
	}
	return nil
}
