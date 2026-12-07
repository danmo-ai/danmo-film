package scriptparse

// EDL phase: accepted group takes → authoritative six-track episode EDL →
// immutable render manifest → ffmpeg delivery file → episode final review.
// Film owns the timeline and the bytes; providers never see the EDL.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/assemble"
	"github.com/danmo-ai/danmo-film/core/service/edl"
)

// EDLCompileOptions carries only human edit decisions on top of the locked
// direction layer: post-dubbed dialogue assets and ambience/music beds.
type EDLCompileOptions struct {
	FPS            float64           `json:"fps,omitempty"`
	Width          int               `json:"width,omitempty"`
	Height         int               `json:"height,omitempty"`
	DialogueAssets map[string]string `json:"dialogue_assets,omitempty"` // occurrence_id → accepted TTS fas_* asset
	AudioBeds      []edl.AudioAsset  `json:"audio_beds,omitempty"`
}

// CompileEpisodeEDL builds the six-track timeline from the locked shot order
// and the accepted group takes. Fail loud on any uncovered shot.
func (s *ProductionService) CompileEpisodeEDL(episodeID string, opts EDLCompileOptions) (*edl.Timeline, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := s.verifyBlueprintApproval(agg); err != nil {
		return nil, err
	}
	if !pipe.Workflow.ShotsApproved {
		return nil, fmt.Errorf("blueprint direction lock required before EDL compilation")
	}
	groups, err := s.Records.ListAggregates(port.AggShotGroup, agg.SeriesID, agg.EpisodeID, 1000)
	if err != nil {
		return nil, err
	}
	byShot := map[string]*port.ProductionRecord{}
	for i := range groups {
		g := &groups[i]
		if stateText(g.State["production_id"]) != agg.ID {
			continue
		}
		for _, shotID := range stateStrings(g.State["shot_ids"]) {
			// A shot may appear in several compiled group versions (a model switch or
			// a repack). Prefer the group that actually produced media; a locked
			// duplicate must not block the EDL while a usable take exists.
			if existing := byShot[shotID]; existing == nil || groupMediaPriority(g) > groupMediaPriority(existing) {
				byShot[shotID] = g
			}
		}
	}
	// One accepted take per group, in group order along the narrative clock.
	if err := validateAcceptedSpatialSequence(pipe); err != nil {
		return nil, err
	}
	var takes []edl.GroupTake
	seenGroup := map[string]bool{}
	for _, sh := range pipe.ShotList {
		g := byShot[sh.ShotID]
		if g == nil {
			return nil, fmt.Errorf("shot %s has no compiled group; compile the media phase first", sh.ShotID)
		}
		groupID := stateText(g.State["compiled_group_id"])
		if groupID == "" {
			groupID = strings.TrimPrefix(g.ID, agg.ID+"_group_")
		}
		if seenGroup[groupID] {
			continue
		}
		seenGroup[groupID] = true
		// Single-operator workbench: a group whose media was ingested is usable
		// without a separate approval click. Only competing takes need a choice.
		if g.Status != "accepted" && g.Status != "media_ready" {
			return nil, fmt.Errorf("group %s is %s; generate its media before compiling the EDL", groupID, g.Status)
		}
		take, err := s.acceptedGroupTake(agg, g, groupID)
		if err != nil {
			return nil, err
		}
		takes = append(takes, *take)
	}
	var shots []edl.ShotPlacement
	beds := append([]edl.AudioAsset(nil), opts.AudioBeds...)
	for _, sh := range pipe.ShotList {
		pl := edl.ShotPlacement{ShotID: sh.ShotID, SceneID: sh.SceneID, DurationSec: sh.DurationSec}
		if sh.AudioPlan != nil {
			pl.Ambience = sh.AudioPlan.Ambience
			// The compiler places this bed on the measured clock of the shot.
			pl.AmbienceAssetRef = strings.TrimSpace(sh.AudioPlan.AmbienceAssetRef)
		}
		for _, line := range sh.DialogueLines {
			dp := edl.DialoguePlacement{
				OccurrenceID: line.OccurrenceID, SpeakerRef: line.SpeakerID, Text: line.Text,
				StartSec: line.StartSec, EndSec: line.EndSec, EstimatedSec: line.EstimatedSec,
				Delivery: line.Delivery,
			}
			if assetID := strings.TrimSpace(opts.DialogueAssets[line.OccurrenceID]); assetID != "" {
				dp.AssetRef = assetID
			} else if strings.TrimSpace(line.AudioAssetID) != "" {
				// Deterministic TTS compile already bound the occurrence audio.
				dp.AssetRef = line.AudioAssetID
			}
			pl.Dialogue = append(pl.Dialogue, dp)
		}
		shots = append(shots, pl)
	}
	// The episode music bed binding fills the music track automatically unless
	// the caller already supplied an explicit music bed edit.
	if assetID, gain := episodeMusicBed(agg); assetID != "" {
		hasMusic := false
		for _, bed := range beds {
			if bed.Kind == edl.TrackMusic {
				hasMusic = true
			}
		}
		if !hasMusic {
			beds = append(beds, edl.AudioAsset{AssetRef: assetID, Kind: edl.TrackMusic, Gain: gain, LoopToEnd: true})
		}
	}
	timeline, err := edl.Compile(edl.CompileInput{
		ProductionRef: agg.ID, FPS: opts.FPS, Width: opts.Width, Height: opts.Height,
		Shots: shots, Takes: takes, Audio: beds,
	})
	if err != nil {
		return nil, err
	}
	// Publish the immutable timeline snapshot + pointer aggregate.
	parents := []artifacts.Ref{}
	if dirRef, err := refFromMap(stateMap(agg.State["direction_lock_ref"])); err == nil {
		parents = append(parents, dirRef)
	}
	tlID := agg.ID + "_timeline"
	tlRef, err := s.publishTyped(agg.SeriesID, "production.episode_timeline", tlID, timeline, parents, artifacts.Producer{Model: "edl_compiler"})
	if err != nil {
		return nil, err
	}
	if err := s.upsertAggregate(port.AggEpisodeTimeline, tlID, agg.SeriesID, agg.EpisodeID, "compiled",
		map[string]any{"timeline_ref": refMap(tlRef), "production_id": agg.ID, "duration_sec": timeline.DurationSec}, tlRef); err != nil {
		return nil, err
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["timeline_ref"] = refMap(tlRef)
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "", state); err != nil {
		return nil, err
	}
	return timeline, nil
}

// acceptedGroupTake selects the human-accepted take for one group. Exactly one
// take is authoritative per group version; ambiguity fails loud.
func (s *ProductionService) acceptedGroupTake(agg *port.ProductionRecord, g *port.ProductionRecord, groupID string) (*edl.GroupTake, error) {
	var accepted []map[string]any
	var all []map[string]any
	for _, tm := range stateMaps(g.State["take_refs"]) {
		tr, err := refFromMap(tm)
		if err != nil {
			continue
		}
		takeAgg, err := s.Records.GetAggregate(port.AggMediaTake, tr.ArtifactID)
		if err != nil || takeAgg == nil {
			continue
		}
		env, err := s.Files.Load(tr)
		if err != nil {
			return nil, fmt.Errorf("group %s accepted take verification failed: %w", groupID, err)
		}
		var body map[string]any
		if err := json.Unmarshal(env.Body, &body); err != nil {
			return nil, err
		}
		body["take_artifact_id"] = tr.ArtifactID
		all = append(all, body)
		if takeAgg.Status == "accepted" {
			accepted = append(accepted, body)
		}
	}
	if len(accepted) == 0 && len(all) == 1 {
		// Single-operator workbench: one ingested take is authoritative. Asking
		// for an approval click here would only be ceremony.
		accepted = all
	}
	if len(accepted) == 0 {
		return nil, fmt.Errorf("group %s has %d takes; pick one before compiling the EDL", groupID, len(all))
	}
	if len(accepted) > 1 {
		return nil, fmt.Errorf("group %s has %d accepted takes; exactly one take must be authoritative per group", groupID, len(accepted))
	}
	body := accepted[0]
	semantic := stateText(g.State["semantic"])
	assetRef := stateText(body["asset_ref"])
	// The authoritative clip length is the measured media, never the planned
	// shot sum: a shorter take would otherwise push the picture ahead of its
	// dialogue and subtitles, a longer one would silently lose its ending.
	duration, err := s.measuredAssetDuration(assetRef)
	if err != nil {
		return nil, fmt.Errorf("group %s accepted take: %w", groupID, err)
	}
	return &edl.GroupTake{
		GroupID:     groupID,
		ShotIDs:     stateStrings(g.State["shot_ids"]),
		AssetRef:    assetRef,
		TakeRef:     stateText(body["take_artifact_id"]),
		DurationSec: duration,
		HasAudio:    semantic == string(port.SemanticOmniMultishot) || semantic == string(port.SemanticAudioDriven),
	}, nil
}

// measuredAssetDuration returns the real container duration of a take asset,
// probing with ffprobe only when the ingest metadata is absent.
func (s *ProductionService) measuredAssetDuration(assetID string) (float64, error) {
	if s.Assets == nil {
		return 0, fmt.Errorf("Film asset store required to measure take duration")
	}
	row, err := s.Assets.Get(assetID)
	if err != nil {
		return 0, err
	}
	if row == nil {
		return 0, fmt.Errorf("asset %s not found", assetID)
	}
	if d := stateFloat(row.Metadata["duration_sec"]); d > 0 {
		return d, nil
	}
	if d := stateFloat(row.Metadata["video_duration_sec"]); d > 0 {
		return d, nil
	}
	path, err := s.Assets.ResolvePath(assetID)
	if err != nil {
		return 0, err
	}
	duration, err := assemble.ProbeMediaDuration(path)
	if err != nil {
		return 0, fmt.Errorf("asset %s has no duration metadata and ffprobe failed: %w", assetID, err)
	}
	if duration <= 0 {
		return 0, fmt.Errorf("asset %s has a non-positive measured duration", assetID)
	}
	return duration, nil
}

// EpisodeTimelineStatus is the HTTP-safe current edit/render projection.
// Previous render/final-review references remain available for history, but
// their hashes no longer match after an edit and cannot authorize approval.
type EpisodeTimelineStatus struct {
	Timeline           *edl.Timeline  `json:"timeline"`
	TimelineRef        map[string]any `json:"timeline_ref"`
	TimelineRefHash    string         `json:"timeline_ref_hash"`
	TimelineHash       string         `json:"timeline_hash"`
	RenderStatus       string         `json:"render_status"`
	RenderDirty        bool           `json:"render_dirty"`
	FinalReviewInvalid bool           `json:"final_review_invalid"`
	RenderManifestRef  map[string]any `json:"render_manifest_ref,omitempty"`
	RenderManifestHash string         `json:"render_manifest_hash,omitempty"`
	RenderAssetID      string         `json:"render_asset_id,omitempty"`
	FinalReviewRef     map[string]any `json:"final_review_ref,omitempty"`
}

// EpisodeTimelineEdit is a full replacement edit against an immutable base.
// BaseHash is required; BaseRef is an optional fully-qualified identity check.
type EpisodeTimelineEdit struct {
	Timeline edl.Timeline   `json:"timeline"`
	BaseHash string         `json:"base_hash"`
	BaseRef  map[string]any `json:"base_ref,omitempty"`
	Note     string         `json:"note,omitempty"`
}

// EpisodeTimelineEditInput is the wire-friendly name for EpisodeTimelineEdit.
type EpisodeTimelineEditInput = EpisodeTimelineEdit

func firstMap(values ...map[string]any) map[string]any {
	for _, value := range values {
		if len(value) > 0 {
			return value
		}
	}
	return nil
}

// GetEpisodeTimelineStatus exposes the current immutable ref/hash and whether
// the retained render and final approval still bind this exact EDL version.
func (s *ProductionService) GetEpisodeTimelineStatus(episodeID string) (*EpisodeTimelineStatus, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	ref, err := refFromMap(stateMap(agg.State["timeline_ref"]))
	if err != nil {
		return nil, fmt.Errorf("episode %s has no compiled EDL", episodeID)
	}
	timeline, err := s.GetEpisodeTimeline(episodeID)
	if err != nil {
		return nil, err
	}
	timelineHash, err := edl.HashTimeline(timeline)
	if err != nil {
		return nil, err
	}
	out := &EpisodeTimelineStatus{
		Timeline: timeline, TimelineRef: refMap(ref), TimelineRefHash: timelineHash, TimelineHash: timelineHash,
		RenderStatus: "pending", RenderDirty: true,
		RenderManifestRef: firstMap(stateMap(agg.State["render_manifest_ref"]), stateMap(agg.State["previous_render_manifest_ref"])),
		RenderAssetID:     firstNonEmpty(stateText(agg.State["render_asset_id"]), stateText(agg.State["previous_render_asset_id"])),
		FinalReviewRef:    firstMap(stateMap(agg.State["final_review_ref"]), stateMap(agg.State["previous_final_review_ref"])),
	}
	if agg.Status == "rendering" {
		out.RenderStatus = "rendering"
		out.RenderDirty = true
	}
	rmRef, rmErr := refFromMap(out.RenderManifestRef)
	if rmErr == nil {
		if env, loadErr := s.Files.Load(rmRef); loadErr == nil {
			var manifest edl.RenderManifest
			if json.Unmarshal(env.Body, &manifest) == nil {
				out.RenderManifestHash = manifest.TimelineHash
				if manifest.TimelineHash == timelineHash {
					if renderRow, rowErr := s.Records.GetAggregate(port.AggRenderManifest, agg.ID+"_render"); rowErr == nil && renderRow != nil {
						out.RenderStatus = renderRow.Status
					} else {
						out.RenderStatus = agg.Status
					}
					out.RenderDirty = out.RenderStatus != "rendered"
				}
			}
		}
	}
	if len(out.FinalReviewRef) > 0 {
		out.FinalReviewInvalid = true
		if reviewRef, reviewErr := refFromMap(out.FinalReviewRef); reviewErr == nil {
			if env, loadErr := s.Files.Load(reviewRef); loadErr == nil {
				var body map[string]any
				if json.Unmarshal(env.Body, &body) == nil {
					out.FinalReviewInvalid = stateText(body["timeline_hash"]) != timelineHash || out.RenderDirty
				}
			}
		}
	}
	return out, nil
}

// EditEpisodeTimeline validates and overwrites the current EDL. base_hash guards
// against editing a timeline the user has not seen.
func (s *ProductionService) EditEpisodeTimeline(episodeID string, edit EpisodeTimelineEdit, assets port.AssetStore) (*EpisodeTimelineStatus, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	baseRef, err := refFromMap(stateMap(agg.State["timeline_ref"]))
	if err != nil {
		return nil, fmt.Errorf("episode %s has no compiled EDL", episodeID)
	}
	currentTimeline, err := s.GetEpisodeTimeline(episodeID)
	if err != nil {
		return nil, err
	}
	currentHash, err := edl.HashTimeline(currentTimeline)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(edit.BaseHash) == "" || edit.BaseHash != currentHash {
		return nil, fmt.Errorf("timeline edit conflict: base_hash %q does not match current %q", edit.BaseHash, currentHash)
	}
	if len(edit.BaseRef) > 0 {
		provided, err := refFromMap(edit.BaseRef)
		if err != nil || provided != baseRef {
			return nil, fmt.Errorf("timeline edit conflict: base_ref is not the current timeline")
		}
	}
	registry, err := s.episodeEditRegistry(agg, assets)
	if err != nil {
		return nil, err
	}
	next := edit.Timeline.Clone()
	if next == nil {
		return nil, fmt.Errorf("timeline is required")
	}
	if next.TimelineID != "tl_"+agg.ID || next.ProductionRef != agg.ID {
		return nil, fmt.Errorf("timeline identity must remain %s / %s", "tl_"+agg.ID, agg.ID)
	}
	if err := next.ValidateSources(registry.Durations); err != nil {
		return nil, err
	}
	if err := next.ValidateLineage(registry); err != nil {
		return nil, err
	}
	// Parents carry both the previous EDL and the unchanged direction lock.
	parents := []artifacts.Ref{baseRef}
	if dirRef, err := refFromMap(stateMap(agg.State["direction_lock_ref"])); err == nil {
		parents = append(parents, dirRef)
	}
	newRef, err := s.publishTimeline(agg, next, parents, edit.Note)
	if err != nil {
		return nil, err
	}
	tlID := agg.ID + "_timeline"
	timelineRow, err := s.Records.GetAggregate(port.AggEpisodeTimeline, tlID)
	if err != nil || timelineRow == nil {
		return nil, fmt.Errorf("episode timeline aggregate lost")
	}
	timelineState := cloneState(timelineRow.State)
	timelineState["timeline_ref"] = refMap(newRef)
	timelineState["base_timeline_ref"] = refMap(baseRef)
	timelineState["edit_note"] = edit.Note
	timelineState["render_status"] = "pending"
	if _, err := s.Records.UpdateAggregate(port.AggEpisodeTimeline, tlID, "draft", timelineState); err != nil {
		return nil, err
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["timeline_ref"] = refMap(newRef)
	state["previous_render_manifest_ref"] = stateMap(state["render_manifest_ref"])
	state["previous_render_asset_id"] = stateText(state["render_asset_id"])
	state["previous_final_review_ref"] = stateMap(state["final_review_ref"])
	state["render_status"] = "pending"
	state["render_dirty"] = true
	delete(state, "render_manifest_ref")
	delete(state, "render_asset_id")
	delete(state, "final_review_ref")
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "editing", state); err != nil {
		return nil, err
	}
	return s.GetEpisodeTimelineStatus(episodeID)
}

// publishTimeline overwrites the current EDL artifact.
func (s *ProductionService) publishTimeline(agg *port.ProductionRecord, timeline *edl.Timeline, parents []artifacts.Ref, note string) (artifacts.Ref, error) {
	kind := "production.episode_timeline"
	artifactID := agg.ID + "_timeline"
	envelope, err := artifacts.NewEnvelope(kind, artifactID, timeline, parents, nil, artifacts.Producer{Model: "edl_editor", PromptVersion: note})
	if err != nil {
		return artifacts.Ref{}, err
	}
	return s.Files.Write(agg.SeriesID, envelope)
}

// GetEpisodeTimeline loads the current hash-verified timeline snapshot.
func (s *ProductionService) GetEpisodeTimeline(episodeID string) (*edl.Timeline, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	ref, err := refFromMap(stateMap(agg.State["timeline_ref"]))
	if err != nil {
		return nil, fmt.Errorf("episode %s has no compiled EDL", episodeID)
	}
	env, err := s.Files.Load(ref)
	if err != nil {
		return nil, err
	}
	var t edl.Timeline
	if err := json.Unmarshal(env.Body, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// RenderEpisode builds the immutable render manifest from the current EDL,
// executes ffmpeg and ingests the delivery file as a Film-owned asset. The
// manifest is published before execution; re-rendering the same timeline is
// idempotent by manifest hash.
func (s *ProductionService) RenderEpisode(episodeID string, assets port.AssetStore) (map[string]any, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	tlRef, err := refFromMap(stateMap(agg.State["timeline_ref"]))
	if err != nil {
		return nil, fmt.Errorf("episode %s has no compiled EDL; compile it first", episodeID)
	}
	timeline, err := s.GetEpisodeTimeline(episodeID)
	if err != nil {
		return nil, err
	}
	currentHash, err := edl.HashTimeline(timeline)
	if err != nil {
		return nil, err
	}
	// Idempotency: an already-rendered identical timeline returns its manifest.
	rmID := agg.ID + "_render"
	existing, existingErr := s.Records.GetAggregate(port.AggRenderManifest, rmID)
	if existingErr == nil && existing != nil && existing.Status == "rendered" && stateText(existing.State["timeline_hash"]) == currentHash {
		return map[string]any{
			"render_manifest_ref": existing.State["render_manifest_ref"],
			"asset_id":            existing.State["asset_id"],
			"output_path":         existing.State["output_path"],
			"timeline_hash":       currentHash,
			"status":              "rendered", "reused": true,
		}, nil
	}
	paths := map[string]string{}
	for _, tr := range timeline.Tracks {
		for _, cl := range tr.Clips {
			if _, ok := paths[cl.AssetRef]; ok {
				continue
			}
			p, err := assets.ResolvePath(cl.AssetRef)
			if err != nil {
				return nil, fmt.Errorf("resolve asset %s: %w", cl.AssetRef, err)
			}
			paths[cl.AssetRef] = p
		}
	}
	// Output identity follows the manifest content, never a mutable episode
	// pointer. This retains old renders and prevents concurrent overwrites.
	basePath := filepath.Join(s.Workspace, "renders", agg.EpisodeID, rmID+".mp4")
	manifest, err := edl.BuildRenderPlan(edl.RenderInput{Timeline: timeline, AssetPaths: paths, OutputPath: basePath})
	if err != nil {
		return nil, err
	}
	manifest.OutputPath = filepath.Join(s.Workspace, "renders", agg.EpisodeID, manifest.ManifestID+".mp4")
	manifest, err = edl.BuildRenderPlan(edl.RenderInput{Timeline: timeline, AssetPaths: paths, OutputPath: manifest.OutputPath})
	if err != nil {
		return nil, err
	}
	manifestRef, err := s.publishTyped(agg.SeriesID, "production.render_manifest", rmID, manifest,
		[]artifacts.Ref{tlRef}, artifacts.Producer{Model: "ffmpeg"})
	if err != nil {
		return nil, err
	}
	if err := s.upsertAggregate(port.AggRenderManifest, rmID, agg.SeriesID, agg.EpisodeID, "rendering",
		map[string]any{
			"render_manifest_ref": refMap(manifestRef), "timeline_ref": refMap(tlRef),
			"timeline_hash": manifest.TimelineHash,
			"production_id": agg.ID, "output_path": manifest.OutputPath,
		}, manifestRef); err != nil {
		return nil, err
	}
	if err := edl.ExecuteRender(manifest); err != nil {
		if row, gerr := s.Records.GetAggregate(port.AggRenderManifest, rmID); gerr == nil && row != nil {
			failedState := cloneState(row.State)
			failedState["error"] = err.Error()
			failedState["render_manifest_ref"] = refMap(manifestRef)
			failedState["timeline_ref"] = refMap(tlRef)
			failedState["timeline_hash"] = manifest.TimelineHash
			failedState["output_path"] = manifest.OutputPath
			_, _ = s.Records.UpdateAggregate(port.AggRenderManifest, rmID, "failed", failedState)
		}
		return nil, err
	}
	asset, err := assets.CreateFromFile(manifest.OutputPath, port.CreateAssetOpts{
		Kind: "video", MimeType: "video/mp4", SourceProvider: "film-render",
		SourceTaskID: manifest.ManifestID,
		Metadata: map[string]any{
			"episode_id": agg.EpisodeID, "production_id": agg.ID,
			"render_manifest_id": manifest.ManifestID, "timeline_hash": manifest.TimelineHash,
		},
	})
	if err != nil {
		return nil, err
	}
	fresh, err := s.Records.GetAggregate(port.AggRenderManifest, rmID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("render manifest aggregate lost")
	}
	state := cloneState(fresh.State)
	state["asset_id"] = asset.ID
	if _, err := s.Records.UpdateAggregate(port.AggRenderManifest, rmID, "rendered", state); err != nil {
		return nil, err
	}
	pFresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || pFresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	pState := cloneState(pFresh.State)
	pState["render_manifest_ref"] = refMap(manifestRef)
	pState["render_asset_id"] = asset.ID
	pState["render_status"] = "rendered"
	pState["render_dirty"] = false
	if previousReview := stateMap(pState["final_review_ref"]); len(previousReview) > 0 {
		pState["previous_final_review_ref"] = previousReview
		delete(pState, "final_review_ref")
	}
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "rendered", pState); err != nil {
		return nil, err
	}
	return map[string]any{
		"render_manifest_ref": refMap(manifestRef), "asset_id": asset.ID,
		"file_url": asset.FileURL, "output_path": manifest.OutputPath,
		"timeline_hash": manifest.TimelineHash, "status": "rendered",
	}, nil
}

func (s *ProductionService) episodeEditRegistry(agg *port.ProductionRecord, assets port.AssetStore) (edl.SourceRegistry, error) {
	registry := edl.SourceRegistry{Takes: map[string]edl.SourceTake{}, Shots: map[string]bool{}, AssetRefs: map[string]bool{}, Occurrences: map[string]bool{}}
	// The immutable base determines which already-associated audio assets and
	// dialogue occurrence IDs may be reused. No arbitrary global assets enter.
	if current, err := s.GetEpisodeTimeline(agg.EpisodeID); err == nil {
		for _, tr := range current.Tracks {
			for _, cl := range tr.Clips {
				if cl.TakeRef == "" {
					registry.AssetRefs[cl.AssetRef] = true
					if assets != nil {
						registry.Durations = append(registry.Durations, edl.SourceDuration{AssetRef: cl.AssetRef, Sec: assetDuration(assets, cl.AssetRef)})
					}
				}
			}
		}
	}
	groups, err := s.Records.ListAggregates(port.AggShotGroup, agg.SeriesID, agg.EpisodeID, 1000)
	if err != nil {
		return registry, err
	}
	for i := range groups {
		g := &groups[i]
		if stateText(g.State["production_id"]) != agg.ID {
			continue
		}
		groupID := stateText(g.State["compiled_group_id"])
		if groupID == "" {
			groupID = strings.TrimPrefix(g.ID, agg.ID+"_group_")
		}
		for _, shot := range stateStrings(g.State["shot_ids"]) {
			registry.Shots[shot] = true
		}
		// Accepted audio/dialogue lineage may have been supplied at compile time.
		for _, ref := range stateStrings(g.State["shot_ids"]) {
			registry.Shots[ref] = true
		}
		if g.Status != "accepted" {
			continue
		}
		take, err := s.acceptedGroupTake(agg, g, groupID)
		if err != nil {
			return registry, err
		}
		registry.Takes[take.TakeRef] = edl.SourceTake{AssetRef: take.AssetRef, ShotIDs: take.ShotIDs}
		registry.AssetRefs[take.AssetRef] = true
		duration := stateFloat(g.State["duration_sec"])
		if assets != nil {
			if actual := assetDuration(assets, take.AssetRef); actual > 0 {
				duration = actual
			}
		}
		if duration > 0 {
			registry.Durations = append(registry.Durations, edl.SourceDuration{TakeRef: take.TakeRef, Sec: duration})
		}
	}
	// Existing EDL audio assets and locked dialogue occurrences are reusable
	// local inputs; take and shot lineage still checks current accepted groups.
	if current, err := s.GetEpisodeTimeline(agg.EpisodeID); err == nil {
		for _, tr := range current.Tracks {
			for _, cl := range tr.Clips {
				if cl.TakeRef == "" {
					registry.AssetRefs[cl.AssetRef] = true
				}
				for _, ref := range cl.LineageRefs {
					if !registry.Shots[ref] {
						registry.Occurrences[ref] = true
					}
				}
			}
			for _, cue := range tr.Cues {
				for _, ref := range cue.LineageRefs {
					if !registry.Shots[ref] {
						registry.Occurrences[ref] = true
					}
				}
			}
		}
	}
	// New dialogue/voiceover/bed clips may use local Film audio selected in the
	// editor. ResolvePath verifies both the asset and its local bytes; videos
	// still require an accepted take above and can never enter through this path.
	if assets != nil {
		beds, err := assets.List("audio", 500, 0)
		if err != nil {
			return registry, fmt.Errorf("list local audio assets for EDL: %w", err)
		}
		for _, asset := range beds {
			if asset == nil || !strings.HasPrefix(asset.ID, "fas_") {
				continue
			}
			if _, err := assets.ResolvePath(asset.ID); err != nil {
				continue // do not advertise a missing file as an editable input
			}
			registry.AssetRefs[asset.ID] = true
			registry.Durations = append(registry.Durations, edl.SourceDuration{AssetRef: asset.ID, Sec: assetDuration(assets, asset.ID)})
		}
	}
	return registry, nil
}

func knownMediaDuration(path string) float64 {
	// Optional local ffprobe only; provider APIs are never involved. Older
	// environments without ffprobe retain metadata/group-duration validation.
	exe, err := exec.LookPath("ffprobe")
	if err != nil {
		return 0
	}
	raw, err := exec.Command(exe, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", path).Output()
	if err != nil {
		return 0
	}
	duration, _ := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return 0
	}
	return duration
}

func assetDuration(assets port.AssetStore, assetID string) float64 {
	asset, err := assets.Get(assetID)
	if err != nil || asset == nil {
		return 0
	}
	if d := metadataDuration(asset.Metadata); d > 0 {
		return d
	}
	if _, err := os.Stat(asset.FilePath); err != nil {
		return 0
	}
	return knownMediaDuration(asset.FilePath)
}

func metadataDuration(metadata map[string]any) float64 {
	for _, key := range []string{"duration_sec", "duration_seconds", "duration"} {
		if value := asNumber(metadata[key]); value > 0 {
			return value
		}
	}
	if value := asNumber(metadata["duration_ms"]); value > 0 {
		return value / 1000
	}
	return 0
}

func asNumber(value any) float64 {
	switch n := value.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		v, _ := n.Float64()
		return v
	case string:
		v, _ := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return v
	default:
		return 0
	}
}

// FinalReviewEpisode records the human episode final approval bound to the
// exact rendered manifest version. Only a rendered episode can be approved.
func (s *ProductionService) FinalReviewEpisode(episodeID, approvedBy, note string) (*ProductionSnapshot, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	if agg.Status != "rendered" && agg.Status != "final_approved" {
		return nil, fmt.Errorf("episode %s is %s; render the episode before final review", episodeID, agg.Status)
	}
	rmRef, err := refFromMap(stateMap(agg.State["render_manifest_ref"]))
	if err != nil {
		return nil, fmt.Errorf("episode %s has no render manifest", episodeID)
	}
	tlRef, err := refFromMap(stateMap(agg.State["timeline_ref"]))
	if err != nil {
		return nil, err
	}
	timeline, err := s.GetEpisodeTimeline(episodeID)
	if err != nil {
		return nil, err
	}
	currentHash, err := edl.HashTimeline(timeline)
	if err != nil {
		return nil, err
	}
	renderRow, err := s.Records.GetAggregate(port.AggRenderManifest, agg.ID+"_render")
	if err != nil || renderRow == nil || renderRow.Status != "rendered" {
		return nil, fmt.Errorf("episode %s has no current rendered manifest", episodeID)
	}
	if stateText(renderRow.State["timeline_hash"]) != currentHash ||
		stateText(renderRow.State["asset_id"]) != stateText(agg.State["render_asset_id"]) {
		return nil, fmt.Errorf("episode %s render is stale; render the current timeline before final review", episodeID)
	}
	manifestEnv, err := s.Files.Load(rmRef)
	if err != nil {
		return nil, err
	}
	var manifest edl.RenderManifest
	if err := json.Unmarshal(manifestEnv.Body, &manifest); err != nil {
		return nil, err
	}
	if manifest.TimelineHash != currentHash || stateText(renderRow.State["output_path"]) != manifest.OutputPath {
		return nil, fmt.Errorf("episode %s render does not match current timeline", episodeID)
	}
	reviewID := agg.ID + "_final_review"
	reviewRef, err := s.publishTyped(agg.SeriesID, "production.final_review", reviewID, map[string]any{
		"decision": "approved", "approved_by": firstNonEmpty(approvedBy, "user"), "note": note,
		"timeline_ref": refMap(tlRef), "timeline_hash": currentHash,
		"render_manifest_ref": refMap(rmRef),
		"render_asset_id":     stateText(agg.State["render_asset_id"]),
	}, []artifacts.Ref{tlRef, rmRef}, artifacts.Producer{Model: "human_review"})
	if err != nil {
		return nil, err
	}
	if err := s.upsertAggregate(port.AggFinalReview, reviewID, agg.SeriesID, agg.EpisodeID, "approved",
		map[string]any{"review_ref": refMap(reviewRef), "production_id": agg.ID}, reviewRef); err != nil {
		return nil, err
	}
	if _, err := s.Records.AppendApproval(port.Approval{
		Kind: port.ApprovalFinalApproval, SeriesID: agg.SeriesID, EpisodeID: agg.EpisodeID,
		AggregateKind: port.AggFinalReview, AggregateID: reviewID,
		Decision: "approved", ApprovedBy: firstNonEmpty(approvedBy, "user"), Note: note,
	}); err != nil {
		return nil, err
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["final_review_ref"] = refMap(reviewRef)
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "final_approved", state); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// groupMediaPriority ranks a shot group by whether it has usable media.
func groupMediaPriority(g *port.ProductionRecord) int {
	switch g.Status {
	case "accepted":
		return 3
	case "media_ready":
		return 2
	default:
		return 0 // locked / needs_revision / stale / superseded
	}
}

// validateAcceptedSpatialSequence runs the cross-shot geometry checks at the
// actual edit boundary, not only when each take was reviewed in isolation.
func validateAcceptedSpatialSequence(pipe *ScriptPipeline) error {
	for i, sh := range pipe.ShotList {
		if shotRequiresSpatial(sh) && sh.Spatial == nil {
			return fmt.Errorf("shot %s has no spatial plan; EDL cannot verify its camera continuity", sh.ShotID)
		}
		if i == 0 {
			continue
		}
		prev := pipe.ShotList[i-1]
		var failure string
		lintSpatialHandoff(prev, sh, func(field, category, severity, problem, actual, expected string) {
			if severity == "major" && failure == "" {
				failure = fmt.Sprintf("%s -> %s: %s (%s; expected %s)", prev.ShotID, sh.ShotID, problem, actual, expected)
			}
		})
		if failure != "" {
			return fmt.Errorf("accepted spatial sequence rejected: %s", failure)
		}
	}
	return nil
}
