package scriptparse

// Media phase: Gate 2 direction lock → deterministic ShotGroup compile →
// typed omni submit → take ingest → six-track EDL → immutable ffmpeg render →
// episode final review. This file owns the media state machine; provider calls
// stay behind port.GenerationProvider.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
)

// MediaCompileOptions selects the verified video model for the whole episode.
// Capabilities come only from the settings-owned verified snapshot.
type MediaCompileOptions struct {
	ModelProfile string `json:"model_profile"` // profile_id/model_id
	Semantic     string `json:"generation_semantic,omitempty"`
	// StyleAnchor is the active visual style (preset prompt). It is stored on
	// the production aggregate so retries and repairs compile the same prompt.
	StyleAnchor string `json:"style_anchor,omitempty"`
	// Resolution is the vendor price tier (480P / 720P / 768P / 1080P / 2K) and
	// AspectRatio is the orientation intent (16:9 / 9:16). Together they are
	// resolved against the verified capability before any provider call.
	Resolution  string `json:"resolution,omitempty"`
	AspectRatio string `json:"aspect_ratio,omitempty"`
	// OutputSize is the stored WxH snapshot used by image frames/EDL. The HTTP
	// adapter resolves it to Resolution + AspectRatio before compile.
	OutputSize  string                          `json:"output_size,omitempty"`
	Capability  port.OmniCapability             `json:"-"`
	AudioTracks map[string]*port.OmniAudioTrack `json:"-"` // group_id → deterministic TTS track
	// RepairNotes injects one semantic repair round's findings per group into
	// the compiled scene prompt (bound into the request hash).
	RepairNotes map[string]string `json:"-"`
	// StageRef stages one Film fas_* asset on the owning provider for the job
	// only (ephemeral input, never ownership transfer). Supplied by the HTTP
	// adapter; nil means refs are already provider-native.
	StageRef func(ctx context.Context, assetRef string) (string, error) `json:"-"`
}

// MediaGroupView episodes one compiled group for the workbench.
type MediaGroupView struct {
	GroupID     string   `json:"group_id"`
	SceneID     string   `json:"scene_id"`
	ShotIDs     []string `json:"shot_ids"`
	DurationSec float64  `json:"duration_sec"`
	Semantic    string   `json:"generation_semantic"`
	ControlMode string   `json:"control_mode,omitempty"`
	// DependsOnGroupID is the pixel-continuity upstream group, if any.
	DependsOnGroupID   string         `json:"depends_on_group_id,omitempty"`
	GuideVideoAssetRef string         `json:"guide_video_asset_ref,omitempty"`
	RequestHash        string         `json:"request_hash"`
	GroupRef           map[string]any `json:"group_ref"`
	PackageRef         map[string]any `json:"package_ref"`
	Status             string         `json:"status"`
	// PendingReason means the group's control input does not exist yet.
	PendingReason             string   `json:"pending_reason,omitempty"`
	ContinuationFrameAssetRef string   `json:"continuation_frame_asset_ref,omitempty"`
	ContinuationVideoAssetRef string   `json:"continuation_video_asset_ref,omitempty"`
	Warnings                  []string `json:"warnings,omitempty"`
}

// MediaGroupPreview is the read-only compiled group request the workbench
// shows before any spend: exactly the prompt/dialogue/refs that a submit would
// send, with no aggregate writes and no provider calls.
type MediaGroupPreview struct {
	GroupID                   string               `json:"group_id"`
	SceneID                   string               `json:"scene_id"`
	ShotIDs                   []string             `json:"shot_ids"`
	DurationSec               float64              `json:"duration_sec"`
	Semantic                  string               `json:"generation_semantic"`
	ControlMode               string               `json:"control_mode,omitempty"`
	DependsOnGroupID          string               `json:"depends_on_group_id,omitempty"`
	GuideVideoAssetRef        string               `json:"guide_video_asset_ref,omitempty"`
	SpatialControlLevel       string               `json:"spatial_control_level"`
	Status                    string               `json:"status,omitempty"`
	ScenePrompt               string               `json:"scene_prompt"`
	PrevizPrompt              string               `json:"previz_prompt"`
	GenerateAudio             bool                 `json:"generate_audio"`
	NeedsAudioTrack           bool                 `json:"needs_audio_track"`
	ShotSpecs                 []port.OmniShotSpec  `json:"shot_specs"`
	References                []port.OmniReference `json:"references,omitempty"`
	PendingReason             string               `json:"pending_reason,omitempty"`
	ContinuationFrameAssetRef string               `json:"continuation_frame_asset_ref,omitempty"`
	ContinuationVideoAssetRef string               `json:"continuation_video_asset_ref,omitempty"`
	Warnings                  []string             `json:"warnings,omitempty"`
}

// CompileEpisodeGroups deterministically compiles and publishes every ShotGroup
// package for the locked direction layer. Idempotent by request hash: identical
// inputs reuse the existing immutable group version (no duplicate media cost).
func (s *ProductionService) CompileEpisodeGroups(episodeID string, opts MediaCompileOptions) ([]MediaGroupView, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := s.verifyBlueprintApproval(agg); err != nil {
		return nil, err
	}
	dirRef, err := refFromMap(stateMap(agg.State["direction_lock_ref"]))
	if err != nil {
		return nil, fmt.Errorf("blueprint direction lock required before media compilation")
	}
	if _, err := s.Files.Load(dirRef); err != nil {
		return nil, fmt.Errorf("direction lock verification failed: %w", err)
	}
	if strings.TrimSpace(opts.ModelProfile) == "" || !strings.Contains(opts.ModelProfile, "/") {
		return nil, fmt.Errorf("model_profile must be profile_id/model_id")
	}
	if err := opts.Capability.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(opts.StyleAnchor) == "" {
		opts.StyleAnchor = stateText(agg.State["media_style_anchor"])
	}
	s.hydrateRegistryVoices(pipe, agg.SeriesID)
	groups, err := BuildShotGroups(pipe, opts.Capability)
	if err != nil {
		return nil, err
	}
	groups, err = s.prepareGroupControls(agg, pipe, groups, true)
	if err != nil {
		return nil, err
	}
	result, err := CompileShotGroupPlans(pipe, groups, opts.ModelProfile, opts.Capability, opts.Semantic, opts.AudioTracks, opts.RepairNotes, opts.StyleAnchor, opts.Resolution, opts.AspectRatio)
	if err != nil {
		return nil, err
	}
	compiledByID := map[string]port.CompiledOmniGroup{}
	for i, compiled := range result.Compiled {
		compiledByID[result.CompiledGroupIDs[i]] = compiled
	}
	views := make([]MediaGroupView, 0, len(groups))
	for _, g := range groups {
		if g.PendingReason != "" {
			views = append(views, MediaGroupView{
				GroupID: g.GroupID, SceneID: g.SceneID, ShotIDs: g.ShotIDs, DurationSec: g.DurationSec,
				Semantic: g.ControlSemantic, ControlMode: g.ControlMode, Status: "pending_control_input",
				DependsOnGroupID: g.DependsOnGroupID, GuideVideoAssetRef: g.GuideVideoAssetRef,
				PendingReason: g.PendingReason, ContinuationFrameAssetRef: g.ContinuationFrameAssetRef,
				ContinuationVideoAssetRef: g.ContinuationVideoAssetRef,
				Warnings:                  []string{g.PendingReason},
			})
			continue
		}
		compiled, ok := compiledByID[g.GroupID]
		if !ok {
			return nil, fmt.Errorf("group %s was not compiled", g.GroupID)
		}
		view, err := s.publishShotGroup(agg, pipe, dirRef, g, compiled, opts)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["media_model_profile"] = opts.ModelProfile
	state["media_capability_hash"] = opts.Capability.SnapshotHash()
	state["media_style_anchor"] = opts.StyleAnchor
	groupRefs := []any{}
	for _, v := range views {
		if len(v.GroupRef) > 0 {
			groupRefs = append(groupRefs, v.GroupRef)
		}
	}
	state["group_refs"] = groupRefs
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "", state); err != nil {
		return nil, err
	}
	// Groups left over from an earlier cut must not stay submittable. Reparse
	// resets records, but a version switch never did, so the board filled with
	// locked groups that no longer exist in the approved blueprint.
	s.reconcileOrphanShotGroups(agg, groups)
	s.reconcileAssetBindings(agg, pipe)
	return views, nil
}

// reconcileOrphanShotGroups marks shot_group records that are not part of the
// current deterministic grouping as orphaned. Submit only accepts locked or
// needs_revision, so an orphaned group can no longer be submitted by accident.
func (s *ProductionService) reconcileOrphanShotGroups(agg *port.ProductionRecord, groups []ShotGroupPlan) {
	live := map[string]bool{}
	for _, g := range groups {
		live[g.GroupID] = true
	}
	rows, err := s.Records.ListAggregates(port.AggShotGroup, agg.SeriesID, agg.EpisodeID, 10000)
	if err != nil {
		return
	}
	for _, row := range rows {
		if stateText(row.State["production_id"]) != agg.ID {
			continue
		}
		if stateText(row.State["superseded_reason"]) != "" {
			continue
		}
		groupID := strings.TrimPrefix(row.ID, agg.ID+"_group_")
		if live[groupID] {
			continue
		}
		state := cloneState(row.State)
		state["status"] = "superseded"
		state["superseded_reason"] = "not part of the current approved shot grouping"
		if _, err := s.Records.UpdateAggregate(port.AggShotGroup, row.ID, "superseded", state); err != nil {
			log.Printf("reconcile orphan shot group %s: %v", row.ID, err)
		}
	}
}

// PreviewEpisodeGroups compiles the same deterministic ShotGroups but only
// renders the typed request for inspection. Nothing is published, so simply
// opening the storyboard never creates group versions or media spend.
func (s *ProductionService) PreviewEpisodeGroups(episodeID string, opts MediaCompileOptions) ([]MediaGroupPreview, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := s.verifyBlueprintApproval(agg); err != nil {
		return nil, err
	}
	if err := requireCurrentPipeline(pipe); err != nil {
		return nil, err
	}
	if !pipe.Workflow.ShotsApproved {
		return nil, fmt.Errorf("Gate 2 direction lock required before ShotGroup preview")
	}
	if strings.TrimSpace(opts.ModelProfile) == "" || !strings.Contains(opts.ModelProfile, "/") {
		return nil, fmt.Errorf("model_profile must be profile_id/model_id")
	}
	if err := opts.Capability.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(opts.StyleAnchor) == "" {
		opts.StyleAnchor = stateText(agg.State["media_style_anchor"])
	}
	s.hydrateRegistryVoices(pipe, agg.SeriesID)
	groups, err := BuildShotGroups(pipe, opts.Capability)
	if err != nil {
		return nil, err
	}
	groups, err = s.prepareGroupControls(agg, pipe, groups, false)
	if err != nil {
		return nil, err
	}
	// Surface guide clips rendered from another cut. Preview stays read-only:
	// the operator sees the warning here, submit refuses to spend on it.
	guideWarnings := map[string]string{}
	resolver := &previzSourceHashResolver{s: s, agg: agg, pipe: pipe}
	for _, g := range groups {
		if g.GuideVideoAssetRef == "" {
			continue
		}
		expected, hashErr := resolver.hash(g.ShotIDs, g.DurationSec)
		if hashErr != nil {
			continue
		}
		if _, why := s.previzGuideStale(g.GuideVideoAssetRef, expected); why != "" {
			guideWarnings[g.GroupID] = why
		}
	}
	out := make([]MediaGroupPreview, 0, len(groups))
	for _, g := range groups {
		input, err := groupInput(pipe, g, opts.StyleAnchor, opts.Resolution, opts.AspectRatio)
		if err != nil {
			return nil, err
		}
		input.RepairNote = opts.RepairNotes[g.GroupID]
		needsExtraction := (g.ControlMode == ControlModeContinueTail && g.ContinuationFrameAssetRef == "") ||
			(g.ControlMode == ControlModeExtendTail && g.ContinuationVideoAssetRef == "")
		if g.PendingReason != "" || needsExtraction {
			generateAudio := false
			for _, shot := range input.Shots {
				if shot.AudioIntent == "native_audio" || len(shot.Dialogue) > 0 {
					generateAudio = true
				}
			}
			warnings := []string{}
			if why := guideWarnings[g.GroupID]; why != "" {
				warnings = append(warnings, why)
			}
			if g.PendingReason != "" {
				warnings = append(warnings, g.PendingReason)
			} else {
				if g.ControlMode == ControlModeExtendTail {
					warnings = append(warnings, "生成时将自动截取上一镜头组结尾 2 秒作为源视频")
				} else {
					warnings = append(warnings, "生成时将自动提取上一镜头组结尾帧作为首帧（避开末帧并做黑帧/过曝检查）")
				}
			}
			if opts.Capability.FramesExcludeReferences && len(input.References) > 0 {
				warnings = append(warnings, "当前模型声明首帧/尾帧与参考图互斥；生成会失败，请选择支持组合输入的模型")
			}
			out = append(out, MediaGroupPreview{
				GroupID: g.GroupID, SceneID: g.SceneID, ShotIDs: g.ShotIDs,
				DurationSec: g.DurationSec, Semantic: g.ControlSemantic, ControlMode: g.ControlMode,
				Status:              "pending_control_input",
				SpatialControlLevel: opts.Capability.SpatialControlLevel(),
				DependsOnGroupID:    g.DependsOnGroupID, GuideVideoAssetRef: g.GuideVideoAssetRef,
				ScenePrompt: input.ScenePrompt, PrevizPrompt: BuildPrevizPrompt(pipe, g, opts.OutputSize), GenerateAudio: generateAudio,
				NeedsAudioTrack: g.NeedsAudioTrack, References: input.References,
				PendingReason: g.PendingReason, ContinuationFrameAssetRef: g.ContinuationFrameAssetRef,
				ContinuationVideoAssetRef: g.ContinuationVideoAssetRef,
				Warnings:                  warnings,
			})
			continue
		}
		sem, err := selectGroupSemantic(g, opts.Capability, opts.Semantic, len(input.References) > 0)
		if err != nil {
			return nil, err
		}
		// Preview never requires a paid TTS track: audio_driven groups show the
		// shot-derived duration and a warning that the track sets the final one.
		compiled, err := port.CompileOmniGroup(input, sem, opts.ModelProfile, opts.Capability)
		if err != nil {
			return nil, fmt.Errorf("group %s: %w", g.GroupID, err)
		}
		warnings := append([]string(nil), compiled.Warnings...)
		for _, propID := range unregisteredPropRefs(pipe, shotByID(pipe, g.ShotIDs[0])) {
			warnings = append(warnings, fmt.Sprintf("镜头 %s 引用了未登记的道具 %s（registry 中不存在），请检查解析产物或重新解析", g.ShotIDs[0], propID))
		}
		warnings = append(warnings, previzFramingWarnings(shotByID(pipe, g.ShotIDs[0]))...)
		if why := guideWarnings[g.GroupID]; why != "" {
			warnings = append(warnings, why)
		}
		if sem == port.SemanticAudioDriven && opts.AudioTracks[g.GroupID] == nil {
			warnings = append(warnings, "audio_driven group requires a deterministic TTS track before submit; duration follows the track")
		}
		out = append(out, MediaGroupPreview{
			GroupID: g.GroupID, SceneID: g.SceneID, ShotIDs: g.ShotIDs,
			DurationSec: compiled.Request.DurationSec,
			Semantic:    string(compiled.Request.GenerationSemantic), ControlMode: g.ControlMode,
			Status: s.shotGroupStatus(agg, g.GroupID), SpatialControlLevel: opts.Capability.SpatialControlLevel(),
			DependsOnGroupID: g.DependsOnGroupID, GuideVideoAssetRef: g.GuideVideoAssetRef,
			ScenePrompt: compiled.Request.ScenePrompt, PrevizPrompt: BuildPrevizPrompt(pipe, g, opts.OutputSize), GenerateAudio: compiled.Request.GenerateAudio,
			NeedsAudioTrack: g.NeedsAudioTrack, ShotSpecs: compiled.Request.ShotSpecs,
			References: compiled.Request.References, ContinuationFrameAssetRef: g.ContinuationFrameAssetRef,
			ContinuationVideoAssetRef: g.ContinuationVideoAssetRef,
			Warnings:                  warnings,
		})
	}
	return out, nil
}

func (s *ProductionService) publishShotGroup(agg *port.ProductionRecord, pipe *ScriptPipeline, dirRef artifacts.Ref, g ShotGroupPlan, compiled port.CompiledOmniGroup, opts MediaCompileOptions) (MediaGroupView, error) {
	_ = dirRef
	seriesID := agg.SeriesID
	groupID := agg.ID + "_group_" + g.GroupID
	// Content-addressed, scene-ordinal-free hashes of every covered shot. Media
	// reuse compares these, so a pure reorder or a different packing never
	// invalidates unchanged shots.
	reuseHashes := map[string]string{}
	for _, shotID := range g.ShotIDs {
		if sh := shotByID(pipe, shotID); sh != nil {
			hash, err := ShotReuseManifestHash(*sh)
			if err != nil {
				return MediaGroupView{}, err
			}
			reuseHashes[shotID] = hash
		}
	}
	// Idempotency: an identical request hash reuses the locked group version.
	if existing, err := s.Records.GetAggregate(port.AggShotGroup, groupID); err != nil {
		return MediaGroupView{}, err
	} else if existing != nil && stateText(existing.State["request_hash"]) == compiled.RequestHash {
		status := existing.Status
		// A stale group whose exact inputs came back reuses its media lineage.
		state := cloneState(existing.State)
		state["input_manifest_hash"] = g.InputManifestHash
		state["duration_sec"] = g.DurationSec
		state["shot_ids"] = g.ShotIDs
		state["shot_reuse_hashes"] = reuseHashes
		state["depends_on_group_id"] = g.DependsOnGroupID
		state["guide_video_asset_ref"] = g.GuideVideoAssetRef
		state["continuation_source_take_id"] = g.ContinuationSourceTakeID
		state["production_id"] = agg.ID
		if status != existing.Status || state["input_manifest_hash"] != existing.State["input_manifest_hash"] ||
			stateText(state["guide_video_asset_ref"]) != stateText(existing.State["guide_video_asset_ref"]) {
			if fresh, err := s.Records.UpdateAggregate(port.AggShotGroup, existing.ID, status, state); err == nil && fresh != nil {
				status = fresh.Status
			}
		}
		view := MediaGroupView{
			GroupID: g.GroupID, SceneID: g.SceneID, ShotIDs: g.ShotIDs, DurationSec: g.DurationSec,
			Semantic: string(compiled.Request.GenerationSemantic), ControlMode: g.ControlMode,
			RequestHash: compiled.RequestHash, GroupRef: stateMap(existing.State["group_ref"]),
			DependsOnGroupID: g.DependsOnGroupID, GuideVideoAssetRef: g.GuideVideoAssetRef,
			PackageRef: stateMap(existing.State["package_ref"]), Status: status,
			ContinuationFrameAssetRef: g.ContinuationFrameAssetRef, ContinuationVideoAssetRef: g.ContinuationVideoAssetRef,
			Warnings: compiled.Warnings,
		}
		return view, nil
	}
	shotRefs := []artifacts.Ref{}
	for _, shotID := range g.ShotIDs {
		if r, err := s.Files.Current(seriesID, "production.shot", agg.ID+"_shot_"+shotID); err == nil {
			shotRefs = append(shotRefs, r)
		}
	}
	input, err := groupInput(pipe, g, opts.StyleAnchor, opts.Resolution, opts.AspectRatio)
	if err != nil {
		return MediaGroupView{}, err
	}
	// The group file is published first so the generation package can bind its
	// exact shot_group_ref (the artifact contract requires the back-reference).
	pkgID := groupID + "_pkg"
	groupRef, err := s.publishTyped(seriesID, "production.shot_group", groupID, map[string]any{
		"scene_ref":                    map[string]any{"scene_id": g.SceneID},
		"ordered_shot_refs":            refMaps(shotRefs),
		"total_duration_sec":           g.DurationSec,
		"generation_semantic":          string(compiled.Request.GenerationSemantic),
		"control_mode":                 g.ControlMode,
		"continuation_frame_asset_ref": g.ContinuationFrameAssetRef,
		"continuation_video_asset_ref": g.ContinuationVideoAssetRef,
		"model_profile_ref":            opts.ModelProfile,
		"capability_snapshot_hash":     opts.Capability.SnapshotHash(),
		"audio_strategy":               groupAudioStrategy(compiled.Request),
	}, append([]artifacts.Ref{dirRef}, shotRefs...), artifacts.Producer{Model: opts.ModelProfile})
	if err != nil {
		return MediaGroupView{}, err
	}
	pkgRef, err := s.publishTyped(seriesID, "production.generation_package", pkgID, map[string]any{
		"shot_group_ref":     refMap(groupRef),
		"scene_prompt":       compiled.Request.ScenePrompt,
		"shot_specs":         compiled.Request.ShotSpecs,
		"reference_bindings": input.References,
		"provider_constraints": map[string]any{
			"model_profile": opts.ModelProfile, "capability_snapshot": opts.Capability,
			"capability_hash": opts.Capability.SnapshotHash(), "negative_prompt": compiled.Request.NegativePrompt,
			"duration_sec": compiled.Request.DurationSec, "generate_audio": compiled.Request.GenerateAudio,
			"resolution": compiled.Request.Resolution, "fps": compiled.Request.FPS,
		},
		"input_manifest_hash": g.InputManifestHash,
	}, append([]artifacts.Ref{groupRef}, shotRefs...), artifacts.Producer{Model: opts.ModelProfile})
	if err != nil {
		return MediaGroupView{}, err
	}
	// Bind the package back-reference onto the group as a new immutable version.
	groupRef, err = s.publishTyped(seriesID, "production.shot_group", groupID, map[string]any{
		"scene_ref":                    map[string]any{"scene_id": g.SceneID},
		"ordered_shot_refs":            refMaps(shotRefs),
		"total_duration_sec":           g.DurationSec,
		"generation_semantic":          string(compiled.Request.GenerationSemantic),
		"control_mode":                 g.ControlMode,
		"continuation_frame_asset_ref": g.ContinuationFrameAssetRef,
		"continuation_video_asset_ref": g.ContinuationVideoAssetRef,
		"model_profile_ref":            opts.ModelProfile,
		"capability_snapshot_hash":     opts.Capability.SnapshotHash(),
		"audio_strategy":               groupAudioStrategy(compiled.Request),
		"generation_package_ref":       refMap(pkgRef),
	}, append([]artifacts.Ref{dirRef, pkgRef}, shotRefs...), artifacts.Producer{Model: opts.ModelProfile})
	if err != nil {
		return MediaGroupView{}, err
	}
	state := map[string]any{
		"group_ref": refMap(groupRef), "package_ref": refMap(pkgRef),
		"request_hash": compiled.RequestHash, "compiled_group_id": compiled.CompiledGroupID,
		"scene_id": g.SceneID, "shot_ids": g.ShotIDs, "production_id": agg.ID,
		"semantic": string(compiled.Request.GenerationSemantic), "duration_sec": g.DurationSec,
		"input_manifest_hash": g.InputManifestHash, "control_mode": g.ControlMode,
		"continuation_frame_asset_ref": g.ContinuationFrameAssetRef,
		"continuation_video_asset_ref": g.ContinuationVideoAssetRef,
		"guide_video_asset_ref":        g.GuideVideoAssetRef,
		"shot_reuse_hashes":            reuseHashes, "depends_on_group_id": g.DependsOnGroupID,
		"continuation_source_take_id": g.ContinuationSourceTakeID,
	}
	if existing, err := s.Records.GetAggregate(port.AggShotGroup, groupID); err == nil && existing != nil &&
		stateText(existing.State["guide_video_asset_ref"]) == g.GuideVideoAssetRef {
		state["guide_video_duration_sec"] = stateFloat(existing.State["guide_video_duration_sec"])
	}
	if err := s.upsertAggregate(port.AggShotGroup, groupID, seriesID, agg.EpisodeID, "locked", state, groupRef); err != nil {
		return MediaGroupView{}, err
	}
	// Traceable media reuse: after locked_revision invalidation, a group whose
	// input manifest hash is unchanged keeps its already-ingested takes instead
	// of paying for a duplicate generation. A semantic repair round deliberately
	// regenerates the same plan, so reuse is skipped for noted groups.
	if opts.RepairNotes[g.GroupID] == "" {
		if err := s.reuseMatchingGroupTakes(agg, groupID, groupRef, g.InputManifestHash); err != nil {
			return MediaGroupView{}, err
		}
	}
	groupStatus := "locked"
	if row, err := s.Records.GetAggregate(port.AggShotGroup, groupID); err == nil && row != nil {
		groupStatus = row.Status
	}
	for _, sr := range shotRefs {
		if err := s.lineage(seriesID, sr, groupRef, "group_member"); err != nil {
			return MediaGroupView{}, err
		}
	}
	if err := s.lineage(seriesID, dirRef, groupRef, "direction_lock_compiles_group"); err != nil {
		return MediaGroupView{}, err
	}
	return MediaGroupView{
		GroupID: g.GroupID, SceneID: g.SceneID, ShotIDs: g.ShotIDs, DurationSec: g.DurationSec,
		Semantic: string(compiled.Request.GenerationSemantic), ControlMode: g.ControlMode,
		RequestHash: compiled.RequestHash, GroupRef: refMap(groupRef), PackageRef: refMap(pkgRef),
		DependsOnGroupID: g.DependsOnGroupID, GuideVideoAssetRef: g.GuideVideoAssetRef,
		Status: groupStatus, ContinuationFrameAssetRef: g.ContinuationFrameAssetRef,
		ContinuationVideoAssetRef: g.ContinuationVideoAssetRef, Warnings: compiled.Warnings,
	}, nil
}

func groupAudioStrategy(req port.OmniVideoRequest) string {
	if req.AudioTrack != nil {
		return "audio_driven"
	}
	if req.GenerateAudio {
		return "native_audio"
	}
	return "silent"
}

// SubmitGroupJob submits one compiled group through the typed omni port and
// records the provider task on the group aggregate. The exact request is
// recompiled from the locked package — clients never supply provider payloads.
func (s *ProductionService) SubmitGroupJob(ctx context.Context, episodeID, groupID string, gen port.GenerationProvider, opts MediaCompileOptions) (*port.OmniTask, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := s.verifyBlueprintApproval(agg); err != nil {
		return nil, err
	}
	row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return nil, fmt.Errorf("shot group %s not compiled for episode %s", groupID, episodeID)
	}
	if row.Status != "locked" && row.Status != "needs_revision" {
		return nil, fmt.Errorf("shot group %s is %s; only locked groups submit", groupID, row.Status)
	}
	if ref := stateText(row.State["guide_video_asset_ref"]); ref != "" {
		// Never spend on a blockout rendered from another cut.
		resolver := &previzSourceHashResolver{s: s, agg: agg, pipe: pipe}
		expected, hashErr := resolver.hash(stateStrings(row.State["shot_ids"]), stateFloat(row.State["duration_sec"]))
		if hashErr != nil {
			return nil, fmt.Errorf("guide video source hash: %w", hashErr)
		}
		if _, why := s.previzGuideStale(ref, expected); why != "" {
			return nil, fmt.Errorf("shot group %s: %s", groupID, why)
		}
	}
	if strings.TrimSpace(opts.StyleAnchor) == "" {
		opts.StyleAnchor = stateText(agg.State["media_style_anchor"])
	}
	// Compile and submit must hydrate the same voice registry; otherwise the
	// recompiled manifest differs from the locked group only by voice bindings.
	s.hydrateRegistryVoices(pipe, agg.SeriesID)
	// Idempotency: an in-flight task for the same request hash is returned.
	if taskID := stateText(row.State["task_id"]); taskID != "" && stateText(row.State["request_hash"]) == stateText(row.State["submitted_request_hash"]) {
		if row.Status == "generating" {
			return nil, fmt.Errorf("shot group %s already has task %s in flight; poll it instead of resubmitting", groupID, taskID)
		}
	}
	groups, err := BuildShotGroups(pipe, opts.Capability)
	if err != nil {
		return nil, err
	}
	groups, err = s.prepareGroupControls(agg, pipe, groups, true)
	if err != nil {
		return nil, err
	}
	result, err := CompileShotGroupPlans(pipe, groups, opts.ModelProfile, opts.Capability, opts.Semantic, opts.AudioTracks, opts.RepairNotes, opts.StyleAnchor, opts.Resolution, opts.AspectRatio)
	if err != nil {
		return nil, err
	}
	var compiled *port.CompiledOmniGroup
	var plan *ShotGroupPlan
	for i := range result.Compiled {
		if result.CompiledGroupIDs[i] == groupID {
			compiled = &result.Compiled[i]
			plan = &result.Groups[i]
			break
		}
	}
	if compiled == nil {
		for i := range groups {
			if groups[i].GroupID == groupID && groups[i].PendingReason != "" {
				return nil, fmt.Errorf("shot group %s is waiting for its control input: %s", groupID, groups[i].PendingReason)
			}
		}
		return nil, fmt.Errorf("group %s is not part of the current deterministic grouping; recompile after Gate 2 changes", groupID)
	}
	if compiled.RequestHash != stateText(row.State["request_hash"]) {
		return nil, fmt.Errorf("group %s request hash changed since compile; recompile before submitting", groupID)
	}
	req := compiled.Request
	if opts.StageRef != nil {
		for i := range req.References {
			pid, err := opts.StageRef(ctx, req.References[i].AssetRef)
			if err != nil {
				return nil, err
			}
			req.References[i].AssetRef = pid
		}
		if req.AudioTrack != nil {
			pid, err := opts.StageRef(ctx, req.AudioTrack.AssetRef)
			if err != nil {
				return nil, err
			}
			cp := *req.AudioTrack
			cp.AssetRef = pid
			req.AudioTrack = &cp
		}
	}
	// Keep Film-side reference ids before staging replaces them with provider
	// ids, so the model log can render reference thumbnails.
	filmRefs := append([]string(nil), plan.ReferenceAssets...)
	if len(filmRefs) == 0 {
		for _, ref := range req.References {
			if strings.HasPrefix(ref.AssetRef, "fas_") {
				filmRefs = append(filmRefs, ref.AssetRef)
			}
		}
	}
	started := time.Now()
	task, callErr := gen.CreateOmniVideo(ctx, req)
	s.recordGroupCall(episodeID, groupID, gen.ID(), opts.ModelProfile, *compiled, plan, filmRefs, task, time.Since(started), callErr)
	if callErr != nil {
		return nil, callErr
	}
	fresh, err := s.Records.GetAggregate(port.AggShotGroup, row.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("shot group aggregate lost")
	}
	state := cloneState(fresh.State)
	state["task_id"] = task.ID
	state["submitted_request_hash"] = compiled.RequestHash
	state["submitted_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.Records.UpdateAggregate(port.AggShotGroup, fresh.ID, "generating", state); err != nil {
		return nil, err
	}
	return task, nil
}

// recordGroupCall writes the ShotGroup submit into the model audit log.
// The HTTP layer links the row to its Job after creation, so reconciler
// status/asset updates reach the same row.
func (s *ProductionService) recordGroupCall(episodeID, groupID, provider, model string, compiled port.CompiledOmniGroup, plan *ShotGroupPlan, filmRefs []string, task *port.OmniTask, duration time.Duration, callErr error) {
	if s.Calls == nil {
		return
	}
	request := map[string]any{
		"model":               model,
		"generation_semantic": string(compiled.Request.GenerationSemantic),
		"duration_sec":        compiled.Request.DurationSec,
		"resolution":          compiled.Request.Resolution,
		"group_id":            groupID,
	}
	if prompt := strings.TrimSpace(compiled.Request.ScenePrompt); prompt != "" {
		request["prompt"] = boundedLogPrompt(prompt)
	}
	if compiled.Request.FPS > 0 {
		request["fps"] = compiled.Request.FPS
	}
	if plan != nil && len(plan.ShotIDs) > 0 {
		request["shot_ids"] = plan.ShotIDs
	}
	if len(filmRefs) > 0 {
		request["film_reference_asset_ids"] = filmRefs
	}
	call := port.ModelCall{Kind: "video", Operation: "segment", Provider: provider, Model: model,
		EpisodeID: episodeID, Status: "queued", DurationMS: duration.Milliseconds(), Request: request}
	if task != nil {
		call.TaskID = task.ID
		response := map[string]any{}
		if task.ID != "" {
			response["id"] = task.ID
		}
		if task.Status != "" {
			response["status"] = task.Status
		}
		if task.Kind != "" {
			response["kind"] = task.Kind
		}
		if len(response) > 0 {
			call.Response = response
		}
	}
	if callErr != nil {
		call.Status = "failed"
		call.Error = callErr.Error()
	}
	_, _ = s.Calls.Append(call)
}

func boundedLogPrompt(text string) string {
	const limit = 4000
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// IngestGroupTake polls the provider task and, on completion, downloads the
// result bytes into Film assets and publishes an immutable media.take. Film
// owns the bytes; nothing is uploaded back to the provider.
func (s *ProductionService) IngestGroupTake(ctx context.Context, episodeID, groupID string, gen port.GenerationProvider, assets port.AssetStore) (*port.OmniTask, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return nil, fmt.Errorf("shot group %s not found", groupID)
	}
	taskID := stateText(row.State["task_id"])
	if taskID == "" {
		return nil, fmt.Errorf("shot group %s has no submitted task", groupID)
	}
	envelope, err := gen.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	task := omniTaskFromMap(envelope)
	if task.Status == "failed" || task.Status == "cancelled" {
		state := cloneState(row.State)
		state["last_error"] = task.Error
		if task.Error == "" {
			state["last_error"] = task.Status
		}
		if _, updateErr := s.Records.UpdateAggregate(port.AggShotGroup, row.ID, "needs_revision", state); updateErr != nil {
			return nil, updateErr
		}
		return task, nil
	}
	if task.Status != "completed" {
		return task, nil
	}
	groupRef, err := refFromMap(stateMap(row.State["group_ref"]))
	if err != nil {
		return nil, err
	}
	providerIDs := task.ProviderAssetIDs
	if len(providerIDs) == 0 {
		providerIDs = rawAssetIDStrings(envelope["asset_ids"])
	}
	if len(providerIDs) == 0 {
		return nil, fmt.Errorf("completed task %s returned no result assets", taskID)
	}
	takeRefs := []artifacts.Ref{}
	filmAssetIDs := []string{}
	takeIDs := []string{}
	for i, pid := range providerIDs {
		asset, err := ingest.IngestProviderAsset(ctx, gen, assets, pid, "video", "", taskID, map[string]any{
			"shot_group_id": groupID, "input_manifest_hash": stateText(row.State["input_manifest_hash"]),
		})
		if err != nil {
			return nil, err
		}
		filmAssetIDs = append(filmAssetIDs, asset.ID)
		takeID := fmt.Sprintf("%s_take_%s_%02d", agg.ID, groupID, i+1)
		takeIDs = append(takeIDs, takeID)
		takeRef, err := s.publishTyped(agg.SeriesID, "media.take", takeID, map[string]any{
			"kind": "video", "shot_group_ref": refMap(groupRef), "asset_ref": asset.ID,
			"provider_task_ref": taskID, "input_manifest_hash": stateText(row.State["input_manifest_hash"]),
		}, []artifacts.Ref{groupRef}, artifacts.Producer{Model: stateText(row.State["semantic"])})
		if err != nil {
			return nil, err
		}
		takeRefs = append(takeRefs, takeRef)
		if err := s.upsertAggregate(port.AggMediaTake, takeID, agg.SeriesID, agg.EpisodeID, "candidate",
			map[string]any{"take_ref": refMap(takeRef), "group_id": groupID, "asset_id": asset.ID, "production_id": agg.ID}, takeRef); err != nil {
			return nil, err
		}
		if err := s.lineage(agg.SeriesID, groupRef, takeRef, "group_produces_take"); err != nil {
			return nil, err
		}
	}
	fresh, err := s.Records.GetAggregate(port.AggShotGroup, row.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("shot group aggregate lost")
	}
	state := cloneState(fresh.State)
	state["take_refs"] = refMaps(takeRefs)
	qaCards := make([]map[string]any, 0, len(filmAssetIDs))
	for i, takeID := range takeIDs {
		asset, _ := assets.Get(filmAssetIDs[i])
		tier := "B"
		var acceptance []string
		if _, pipe, loadErr := s.loadRun(episodeID); loadErr == nil {
			for _, shotID := range stateStrings(row.State["shot_ids"]) {
				if sh := shotByID(pipe, fmt.Sprint(shotID)); sh != nil {
					if strings.EqualFold(sh.QualityTier, "A") {
						tier = "A"
					}
					if sh.ExecutionIR != nil {
						acceptance = append(acceptance, sh.ExecutionIR.Acceptance...)
					}
				}
			}
		}
		card := EvaluateMediaQA(asset, stateFloat(row.State["duration_sec"]), tier)
		AttachAcceptance(&card, acceptance)
		card.TakeID, card.RequestHash = takeID, stateText(row.State["request_hash"])
		raw, _ := json.Marshal(card)
		var value map[string]any
		_ = json.Unmarshal(raw, &value)
		qaCards = append(qaCards, value)
		if takeAgg, getErr := s.Records.GetAggregate(port.AggMediaTake, takeID); getErr == nil && takeAgg != nil {
			takeState := cloneState(takeAgg.State)
			takeState["qa_card"] = value
			_, _ = s.Records.UpdateAggregate(port.AggMediaTake, takeAgg.ID, "", takeState)
		}
	}
	state["qa_cards"] = qaCards
	// Keep the take as media_ready; accepting is an explicit operator action.
	// EDL compile can still use a single unreviewed take, and multiple takes
	// still require an explicit choice (see acceptedGroupTake).
	finalStatus := "media_ready"
	if _, err := s.Records.UpdateAggregate(port.AggShotGroup, fresh.ID, finalStatus, state); err != nil {
		return nil, err
	}
	task.AssetIDs = filmAssetIDs
	return task, nil
}

func rawAssetIDStrings(v any) []string {
	var out []string
	switch t := v.(type) {
	case []string:
		out = append(out, t...)
	case []any:
		for _, item := range t {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" && s != "<nil>" {
				out = append(out, s)
			}
		}
	}
	return out
}

func omniTaskFromMap(m map[string]any) *port.OmniTask {
	raw, _ := json.Marshal(m)
	var t port.OmniTask
	_ = json.Unmarshal(raw, &t)
	if t.Status == "" {
		t.Status = "queued"
	}
	return &t
}

func stateFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}

// shotGroupStatus projects the aggregate lifecycle for the workbench list.
// An uncompiled group is a draft, not an error.
func (s *ProductionService) shotGroupStatus(agg *port.ProductionRecord, groupID string) string {
	row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return "uncompiled"
	}
	return row.Status
}

// GroupMediaBoard is a read-only view of the locally ingested takes.
type GroupMediaBoard struct {
	GroupID          string           `json:"group_id"`
	ShotIDs          []string         `json:"shot_ids"`
	Status           string           `json:"status"`
	CurrentInputHash string           `json:"current_input_hash"`
	DurationSec      float64          `json:"duration_sec"`
	Approved         bool             `json:"approved"`
	AcceptedTakeID   string           `json:"accepted_take_id,omitempty"`
	Takes            []GroupMediaTake `json:"takes"`
}

type GroupMediaTake struct {
	TakeID      string         `json:"take_id"`
	AssetID     string         `json:"asset_id"`
	AssetRef    string         `json:"asset_ref"`
	URL         string         `json:"url"`
	FileURL     string         `json:"file_url"`
	DurationSec float64        `json:"duration_sec"`
	Status      string         `json:"status"`
	Selected    bool           `json:"selected"`
	Accepted    bool           `json:"accepted"`
	TakeRef     map[string]any `json:"take_ref,omitempty"`
	QACard      map[string]any `json:"qa_card,omitempty"`
}

func (s *ProductionService) GetGroupMediaBoard(episodeID string) ([]GroupMediaBoard, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	if s.Assets == nil {
		return nil, fmt.Errorf("Film asset store required for media board")
	}
	groups, err := s.Records.ListAggregates(port.AggShotGroup, agg.SeriesID, episodeID, 1000)
	if err != nil {
		return nil, err
	}
	boards := make([]GroupMediaBoard, 0, len(groups))
	for _, group := range groups {
		if stateText(group.State["production_id"]) != agg.ID {
			continue
		}
		// Groups superseded by a newer cut are history, not candidates.
		if stateText(group.State["superseded_reason"]) != "" {
			continue
		}
		board := GroupMediaBoard{GroupID: stateText(group.State["shot_group_id"]), Status: group.Status,
			CurrentInputHash: stateText(group.State["input_manifest_hash"]), DurationSec: stateFloat(group.State["duration_sec"]),
			Approved: group.Status == "accepted", Takes: []GroupMediaTake{}}
		board.GroupID = strings.TrimPrefix(group.ID, agg.ID+"_group_")
		for _, rawID := range stateStrings(group.State["shot_ids"]) {
			if id := strings.TrimSpace(fmt.Sprint(rawID)); id != "" && id != "<nil>" {
				board.ShotIDs = append(board.ShotIDs, id)
			}
		}
		for _, raw := range stateMaps(group.State["take_refs"]) {
			ref, refErr := refFromMap(raw)
			if refErr != nil {
				continue
			}
			take, takeErr := s.Records.GetAggregate(port.AggMediaTake, ref.ArtifactID)
			if takeErr != nil || take == nil {
				continue
			}
			assetID := stateText(take.State["asset_id"])
			duration := board.DurationSec
			if asset, assetErr := s.Assets.Get(assetID); assetErr == nil && asset != nil {
				for _, key := range []string{"duration_sec", "duration", "video_duration_sec"} {
					if value := stateFloat(asset.Metadata[key]); value > 0 {
						duration = value
						break
					}
				}
			}
			selected := take.Status == "accepted"
			if selected {
				board.AcceptedTakeID = take.ID
			}
			board.Takes = append(board.Takes, GroupMediaTake{TakeID: take.ID, AssetID: assetID, AssetRef: assetID,
				URL: "/api/assets/" + assetID + "/file", FileURL: "/api/assets/" + assetID + "/file",
				DurationSec: duration, Status: take.Status, Selected: selected, Accepted: selected, TakeRef: raw, QACard: stateMap(take.State["qa_card"])})
		}
		boards = append(boards, board)
	}
	return boards, nil
}

// AcceptGroupMedia accepts exactly one candidate take. Other takes remain in
// the immutable archive but cannot be compiled into the current episode EDL.
func (s *ProductionService) AcceptGroupMedia(episodeID, groupID, takeID, approvedBy, note string) error {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return fmt.Errorf("episode %s has no production", episodeID)
	}
	row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return fmt.Errorf("shot group %s not found", groupID)
	}
	if row.Status != "media_ready" && row.Status != "accepted" {
		return fmt.Errorf("shot group %s is %s; media must be ready before acceptance", groupID, row.Status)
	}
	if _, err := refFromMap(stateMap(row.State["group_ref"])); err != nil {
		return err
	}
	if _, err := s.Records.AppendApproval(port.Approval{
		Kind: port.ApprovalMediaAcceptance, SeriesID: agg.SeriesID, EpisodeID: agg.EpisodeID,
		AggregateKind: port.AggShotGroup, AggregateID: row.ID,
		Decision: "approved", ApprovedBy: firstNonEmpty(approvedBy, "user"), Note: note,
	}); err != nil {
		return err
	}
	matched := false
	for _, tm := range stateMaps(row.State["take_refs"]) {
		tr, err := refFromMap(tm)
		if err != nil {
			continue
		}
		if tr.ArtifactID != takeID {
			continue
		}
		matched = true
		env, err := s.Files.Load(tr)
		if err != nil {
			return fmt.Errorf("take verification failed: %w", err)
		}
		body := map[string]any{}
		if err := json.Unmarshal(env.Body, &body); err != nil {
			return fmt.Errorf("invalid take body: %w", err)
		}
		if stateText(body["input_manifest_hash"]) != stateText(row.State["input_manifest_hash"]) {
			return fmt.Errorf("take %s belongs to a superseded group input; generate a new take", takeID)
		}
	}
	if !matched {
		return fmt.Errorf("take %s does not belong to shot group %s", takeID, groupID)
	}
	for _, tm := range stateMaps(row.State["take_refs"]) {
		tr, err := refFromMap(tm)
		if err != nil {
			continue
		}
		candidateID := tr.ArtifactID
		if takeAgg, err := s.Records.GetAggregate(port.AggMediaTake, candidateID); err == nil && takeAgg != nil {
			status := "candidate"
			if candidateID == takeID {
				status = "accepted"
			}
			if _, err := s.Records.UpdateAggregate(port.AggMediaTake, candidateID, status, nil); err != nil {
				return err
			}
		}
	}
	fresh, err := s.Records.GetAggregate(port.AggShotGroup, row.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("shot group aggregate lost")
	}
	if _, err := s.Records.UpdateAggregate(port.AggShotGroup, fresh.ID, "accepted", nil); err != nil {
		return err
	}
	// A new accepted take changes the picture this group hands downstream.
	return s.invalidatePixelDependents(agg, groupID, takeID)
}
