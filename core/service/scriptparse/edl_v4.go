package scriptparse

// v4 EDL phase: accepted group takes → authoritative six-track episode EDL →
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
	if !pipe.Workflow.ShotsApproved {
		return nil, fmt.Errorf("blueprint direction lock required before EDL compilation")
	}
	groups, err := s.V4.ListAggregates(port.AggShotGroup, agg.SeriesID, agg.EpisodeID, 1000)
	if err != nil {
		return nil, err
	}
	byShot := map[string]*port.V4Aggregate{}
	for i := range groups {
		g := &groups[i]
		if asStringV4(g.State["production_id"]) != agg.ID {
			continue
		}
		for _, shotID := range asStringsV4(g.State["shot_ids"]) {
			byShot[shotID] = g
		}
	}
	// One accepted take per group, in group order along the narrative clock.
	var takes []edl.GroupTake
	seenGroup := map[string]bool{}
	for _, sh := range pipe.ShotList {
		g := byShot[sh.ShotID]
		if g == nil {
			return nil, fmt.Errorf("shot %s has no compiled group; compile the media phase first", sh.ShotID)
		}
		groupID := asStringV4(g.State["compiled_group_id"])
		if groupID == "" {
			groupID = strings.TrimPrefix(g.ID, agg.ID+"_group_")
		}
		if seenGroup[groupID] {
			continue
		}
		seenGroup[groupID] = true
		if g.Status != "accepted" {
			return nil, fmt.Errorf("group %s is %s; accept its media before compiling the EDL", groupID, g.Status)
		}
		take, err := s.acceptedGroupTake(agg, g, groupID)
		if err != nil {
			return nil, err
		}
		takes = append(takes, *take)
	}
	var shots []edl.ShotPlacement
	for _, sh := range pipe.ShotList {
		pl := edl.ShotPlacement{ShotID: sh.ShotID, SceneID: sh.SceneID, DurationSec: sh.DurationSec}
		if sh.AudioPlan != nil {
			pl.Ambience = sh.AudioPlan.Ambience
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
	beds := opts.AudioBeds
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
	if dirRef, err := refFromMap(asMapV4(agg.State["direction_lock_ref"])); err == nil {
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
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["timeline_ref"] = refMap(tlRef)
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "", state, "", ""); err != nil {
		return nil, err
	}
	return timeline, nil
}

// acceptedGroupTake selects the human-accepted take for one group. Exactly one
// take is authoritative per group version; ambiguity fails loud.
func (s *ProductionService) acceptedGroupTake(agg *port.V4Aggregate, g *port.V4Aggregate, groupID string) (*edl.GroupTake, error) {
	var accepted []map[string]any
	for _, tm := range asMapsV4(g.State["take_refs"]) {
		tr, err := refFromMap(tm)
		if err != nil {
			continue
		}
		takeAgg, err := s.V4.GetAggregate(port.AggMediaTake, tr.ArtifactID)
		if err != nil || takeAgg == nil {
			continue
		}
		if takeAgg.Status != "accepted" {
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
		accepted = append(accepted, body)
	}
	if len(accepted) == 0 {
		return nil, fmt.Errorf("group %s has no accepted take", groupID)
	}
	if len(accepted) > 1 {
		return nil, fmt.Errorf("group %s has %d accepted takes; exactly one take must be authoritative per group", groupID, len(accepted))
	}
	body := accepted[0]
	semantic := asStringV4(g.State["semantic"])
	return &edl.GroupTake{
		GroupID:  groupID,
		ShotIDs:  asStringsV4(g.State["shot_ids"]),
		AssetRef: asStringV4(body["asset_ref"]),
		TakeRef:  asStringV4(body["take_artifact_id"]),
		HasAudio: semantic == string(port.SemanticOmniMultishot) || semantic == string(port.SemanticAudioDriven),
	}, nil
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
	Revision           int            `json:"revision"`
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

func firstMapV4(values ...map[string]any) map[string]any {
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
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	ref, err := refFromMap(asMapV4(agg.State["timeline_ref"]))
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
		Timeline: timeline, TimelineRef: refMap(ref), TimelineRefHash: ref.Hash, TimelineHash: timelineHash,
		RenderStatus: "pending", RenderDirty: true, Revision: agg.Revision,
		RenderManifestRef: firstMapV4(asMapV4(agg.State["render_manifest_ref"]), asMapV4(agg.State["previous_render_manifest_ref"])),
		RenderAssetID:     firstNonEmpty(asStringV4(agg.State["render_asset_id"]), asStringV4(agg.State["previous_render_asset_id"])),
		FinalReviewRef:    firstMapV4(asMapV4(agg.State["final_review_ref"]), asMapV4(agg.State["previous_final_review_ref"])),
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
				out.RenderManifestHash = rmRef.Hash
				if manifest.TimelineHash == timelineHash {
					if renderRow, rowErr := s.V4.GetAggregate(port.AggRenderManifest, agg.ID+"_render"); rowErr == nil && renderRow != nil {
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
					approvedTimeline, _ := refFromMap(asMapV4(body["timeline_ref"]))
					approvedRender, _ := refFromMap(asMapV4(body["render_manifest_ref"]))
					out.FinalReviewInvalid = approvedTimeline.Hash != ref.Hash || approvedRender.Hash != rmRef.Hash || out.RenderDirty
				}
			}
		}
	}
	return out, nil
}

// EditEpisodeTimeline validates and publishes an independent immutable EDL
// version. The artifact-current CAS and aggregate revision prevent lost edits.
func (s *ProductionService) EditEpisodeTimeline(episodeID string, edit EpisodeTimelineEdit, assets port.AssetStore) (*EpisodeTimelineStatus, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	baseRef, err := refFromMap(asMapV4(agg.State["timeline_ref"]))
	if err != nil {
		return nil, fmt.Errorf("episode %s has no compiled EDL", episodeID)
	}
	if strings.TrimSpace(edit.BaseHash) == "" || edit.BaseHash != baseRef.Hash {
		return nil, fmt.Errorf("timeline edit conflict: base_hash %q does not match current %q", edit.BaseHash, baseRef.Hash)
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
	if dirRef, err := refFromMap(asMapV4(agg.State["direction_lock_ref"])); err == nil {
		parents = append(parents, dirRef)
	}
	newRef, err := s.publishTimelineVersion(agg, next, baseRef, parents, edit.Note)
	if err != nil {
		return nil, err
	}
	tlID := agg.ID + "_timeline"
	timelineRow, err := s.V4.GetAggregate(port.AggEpisodeTimeline, tlID)
	if err != nil || timelineRow == nil {
		return nil, fmt.Errorf("episode timeline aggregate lost")
	}
	timelineState := cloneState(timelineRow.State)
	timelineState["timeline_ref"] = refMap(newRef)
	timelineState["base_timeline_ref"] = refMap(baseRef)
	timelineState["edit_note"] = edit.Note
	timelineState["render_status"] = "pending"
	if _, err := s.V4.UpdateAggregate(port.AggEpisodeTimeline, tlID, timelineRow.Revision, "draft", timelineState, newRef.Version, newRef.Hash); err != nil {
		return nil, err
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["timeline_ref"] = refMap(newRef)
	state["previous_render_manifest_ref"] = asMapV4(state["render_manifest_ref"])
	state["previous_render_asset_id"] = asStringV4(state["render_asset_id"])
	state["previous_final_review_ref"] = asMapV4(state["final_review_ref"])
	state["render_status"] = "pending"
	state["render_dirty"] = true
	delete(state, "render_manifest_ref")
	delete(state, "render_asset_id")
	delete(state, "final_review_ref")
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "editing", state, "", ""); err != nil {
		return nil, err
	}
	return s.GetEpisodeTimelineStatus(episodeID)
}

// publishTimelineVersion writes an immutable version, then advances the
// artifact current pointer with the caller-supplied base hash as its CAS token.
func (s *ProductionService) publishTimelineVersion(agg *port.V4Aggregate, timeline *edl.Timeline, base artifacts.Ref, parents []artifacts.Ref, note string) (artifacts.Ref, error) {
	kind := "production.episode_timeline"
	artifactID := agg.ID + "_timeline"
	versions, err := s.V4.ListArtifactVersions(agg.SeriesID, kind, artifactID)
	if err != nil {
		return artifacts.Ref{}, err
	}
	version := "v" + fmt.Sprintf("%03d", len(versions)+1)
	envelope, err := artifacts.NewEnvelope(kind, artifactID, version, timeline, parents, nil, artifacts.Producer{Model: "edl_editor", PromptVersion: note})
	if err != nil {
		return artifacts.Ref{}, err
	}
	manifest, err := s.Files.Write(agg.SeriesID, envelope)
	if err != nil {
		return artifacts.Ref{}, err
	}
	ref := envelope.Ref(agg.SeriesID)
	if err := s.V4.IndexArtifact(port.V4ArtifactIndex{
		SeriesID: agg.SeriesID, Kind: kind, ArtifactID: artifactID, Version: version,
		Hash: ref.Hash, RelativePath: manifest.RelativePath, CreatedAt: manifest.CreatedAt,
	}); err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.V4.SetArtifactCurrent(agg.SeriesID, kind, artifactID, version, ref.Hash, base.Hash); err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.Files.PublishVerified(ref, base.Hash); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

// GetEpisodeTimeline loads the current hash-verified timeline snapshot.
func (s *ProductionService) GetEpisodeTimeline(episodeID string) (*edl.Timeline, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	ref, err := refFromMap(asMapV4(agg.State["timeline_ref"]))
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
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	tlRef, err := refFromMap(asMapV4(agg.State["timeline_ref"]))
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
	// Idempotency: an already-rendered identical immutable timeline returns its
	// manifest. A same-body ref change is still a distinct approval version.
	rmID := agg.ID + "_render"
	existing, existingErr := s.V4.GetAggregate(port.AggRenderManifest, rmID)
	if existingErr == nil && existing != nil && existing.Status == "rendered" && asStringV4(existing.State["timeline_hash"]) == currentHash {
		matchesRef := asStringV4(existing.State["timeline_ref_hash"]) == tlRef.Hash
		if asStringV4(existing.State["timeline_ref_hash"]) == "" {
			matchesRef = asStringV4(asMapV4(existing.State["timeline_ref"])["hash"]) == tlRef.Hash
		}
		if matchesRef {
			return map[string]any{
				"render_manifest_ref": existing.State["render_manifest_ref"],
				"asset_id":            existing.State["asset_id"],
				"output_path":         existing.State["output_path"],
				"timeline_hash":       currentHash,
				"status":              "rendered", "reused": true,
			}, nil
		}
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
			"timeline_ref_hash": tlRef.Hash, "timeline_hash": manifest.TimelineHash,
			"production_id": agg.ID, "output_path": manifest.OutputPath,
		}, manifestRef); err != nil {
		return nil, err
	}
	if err := edl.ExecuteRender(manifest); err != nil {
		if row, gerr := s.V4.GetAggregate(port.AggRenderManifest, rmID); gerr == nil && row != nil {
			failedState := cloneState(row.State)
			failedState["error"] = err.Error()
			failedState["render_manifest_ref"] = refMap(manifestRef)
			failedState["timeline_ref"] = refMap(tlRef)
			failedState["timeline_ref_hash"] = tlRef.Hash
			failedState["timeline_hash"] = manifest.TimelineHash
			failedState["output_path"] = manifest.OutputPath
			_, _ = s.V4.UpdateAggregate(port.AggRenderManifest, rmID, row.Revision, "failed", failedState, manifestRef.Version, manifestRef.Hash)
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
	fresh, err := s.V4.GetAggregate(port.AggRenderManifest, rmID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("render manifest aggregate lost")
	}
	state := cloneState(fresh.State)
	state["asset_id"] = asset.ID
	if _, err := s.V4.UpdateAggregate(port.AggRenderManifest, rmID, fresh.Revision, "rendered", state, "", ""); err != nil {
		return nil, err
	}
	pFresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || pFresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	pState := cloneState(pFresh.State)
	pState["render_manifest_ref"] = refMap(manifestRef)
	pState["render_asset_id"] = asset.ID
	pState["render_status"] = "rendered"
	pState["render_dirty"] = false
	if previousReview := asMapV4(pState["final_review_ref"]); len(previousReview) > 0 {
		pState["previous_final_review_ref"] = previousReview
		delete(pState, "final_review_ref")
	}
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, pFresh.Revision, "rendered", pState, "", ""); err != nil {
		return nil, err
	}
	return map[string]any{
		"render_manifest_ref": refMap(manifestRef), "asset_id": asset.ID,
		"file_url": asset.FileURL, "output_path": manifest.OutputPath,
		"timeline_hash": manifest.TimelineHash, "status": "rendered",
	}, nil
}

func (s *ProductionService) episodeEditRegistry(agg *port.V4Aggregate, assets port.AssetStore) (edl.SourceRegistry, error) {
	registry := edl.SourceRegistry{Takes: map[string]edl.SourceTake{}, Shots: map[string]bool{}, AssetRefs: map[string]bool{}, Occurrences: map[string]bool{}}
	// The immutable base determines which already-associated audio assets and
	// dialogue occurrence IDs may be reused. No arbitrary global assets enter.
	if current, err := s.GetEpisodeTimeline(agg.EpisodeID); err == nil {
		for _, tr := range current.Tracks {
			for _, cl := range tr.Clips {
				if cl.TakeRef == "" {
					registry.AssetRefs[cl.AssetRef] = true
					if assets != nil {
						registry.Durations = append(registry.Durations, edl.SourceDuration{AssetRef: cl.AssetRef, Sec: assetDurationV4(assets, cl.AssetRef)})
					}
				}
			}
		}
	}
	groups, err := s.V4.ListAggregates(port.AggShotGroup, agg.SeriesID, agg.EpisodeID, 1000)
	if err != nil {
		return registry, err
	}
	for i := range groups {
		g := &groups[i]
		if asStringV4(g.State["production_id"]) != agg.ID {
			continue
		}
		groupID := asStringV4(g.State["compiled_group_id"])
		if groupID == "" {
			groupID = strings.TrimPrefix(g.ID, agg.ID+"_group_")
		}
		for _, shot := range asStringsV4(g.State["shot_ids"]) {
			registry.Shots[shot] = true
		}
		// Accepted audio/dialogue lineage may have been supplied at compile time.
		for _, ref := range asStringsV4(g.State["shot_ids"]) {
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
		duration := asFloatV4(g.State["duration_sec"])
		if assets != nil {
			if actual := assetDurationV4(assets, take.AssetRef); actual > 0 {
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
			registry.Durations = append(registry.Durations, edl.SourceDuration{AssetRef: asset.ID, Sec: assetDurationV4(assets, asset.ID)})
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

func assetDurationV4(assets port.AssetStore, assetID string) float64 {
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
		if value := numberV4(metadata[key]); value > 0 {
			return value
		}
	}
	if value := numberV4(metadata["duration_ms"]); value > 0 {
		return value / 1000
	}
	return 0
}

func numberV4(value any) float64 {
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
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	if agg.Status != "rendered" && agg.Status != "final_approved" {
		return nil, fmt.Errorf("episode %s is %s; render the episode before final review", episodeID, agg.Status)
	}
	rmRef, err := refFromMap(asMapV4(agg.State["render_manifest_ref"]))
	if err != nil {
		return nil, fmt.Errorf("episode %s has no render manifest", episodeID)
	}
	tlRef, err := refFromMap(asMapV4(agg.State["timeline_ref"]))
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
	renderRow, err := s.V4.GetAggregate(port.AggRenderManifest, agg.ID+"_render")
	if err != nil || renderRow == nil || renderRow.Status != "rendered" {
		return nil, fmt.Errorf("episode %s has no current rendered manifest", episodeID)
	}
	renderTimelineRefHash := asStringV4(renderRow.State["timeline_ref_hash"])
	if renderTimelineRefHash == "" {
		renderTimelineRefHash = asStringV4(asMapV4(renderRow.State["timeline_ref"])["hash"])
	}
	if asStringV4(renderRow.State["timeline_hash"]) != currentHash || renderTimelineRefHash != tlRef.Hash ||
		asStringV4(asMapV4(renderRow.State["render_manifest_ref"])["hash"]) != rmRef.Hash ||
		asStringV4(renderRow.State["asset_id"]) != asStringV4(agg.State["render_asset_id"]) {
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
	if manifest.TimelineHash != currentHash || asStringV4(renderRow.State["output_path"]) != manifest.OutputPath {
		return nil, fmt.Errorf("episode %s render does not match current timeline", episodeID)
	}
	reviewID := agg.ID + "_final_review"
	reviewRef, err := s.publishTyped(agg.SeriesID, "production.final_review", reviewID, map[string]any{
		"decision": "approved", "approved_by": firstNonEmpty(approvedBy, "user"), "note": note,
		"timeline_ref": refMap(tlRef), "render_manifest_ref": refMap(rmRef),
		"render_asset_id": asStringV4(agg.State["render_asset_id"]),
	}, []artifacts.Ref{tlRef, rmRef}, artifacts.Producer{Model: "human_review"})
	if err != nil {
		return nil, err
	}
	if err := s.upsertAggregate(port.AggFinalReview, reviewID, agg.SeriesID, agg.EpisodeID, "approved",
		map[string]any{"review_ref": refMap(reviewRef), "production_id": agg.ID}, reviewRef); err != nil {
		return nil, err
	}
	if _, err := s.V4.AppendApproval(port.V4Approval{
		Kind: port.ApprovalFinalApproval, SeriesID: agg.SeriesID, EpisodeID: agg.EpisodeID,
		AggregateKind: port.AggFinalReview, AggregateID: reviewID,
		Version: reviewRef.Version, Hash: reviewRef.Hash,
		Decision: "approved", ApprovedBy: firstNonEmpty(approvedBy, "user"), Note: note,
	}); err != nil {
		return nil, err
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["final_review_ref"] = refMap(reviewRef)
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "final_approved", state, "", ""); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}
