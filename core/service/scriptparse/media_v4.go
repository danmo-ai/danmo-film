package scriptparse

// v4 media phase: Gate 2 direction lock → deterministic ShotGroup compile →
// typed omni submit → take ingest → six-track EDL → immutable ffmpeg render →
// episode final review. This file owns the media state machine; provider calls
// stay behind port.GenerationProvider.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
)

// MediaCompileOptions selects the verified video model for the whole episode.
// Capabilities come only from the settings-owned verified snapshot.
type MediaCompileOptions struct {
	ModelProfile string                          `json:"model_profile"` // profile_id/model_id
	Semantic     string                          `json:"generation_semantic,omitempty"`
	Capability   port.OmniCapability             `json:"-"`
	AudioTracks  map[string]*port.OmniAudioTrack `json:"-"` // group_id → deterministic TTS track
	// RepairNotes injects one semantic repair round's findings per group into
	// the compiled scene prompt (bound into the request hash).
	RepairNotes map[string]string `json:"-"`
	// StageRef stages one Film fas_* asset on the owning provider for the job
	// only (ephemeral input, never ownership transfer). Supplied by the HTTP
	// adapter; nil means refs are already provider-native.
	StageRef func(ctx context.Context, assetRef string) (string, error) `json:"-"`
}

// MediaGroupView projects one compiled group for the workbench.
type MediaGroupView struct {
	GroupID     string         `json:"group_id"`
	SceneID     string         `json:"scene_id"`
	ShotIDs     []string       `json:"shot_ids"`
	DurationSec float64        `json:"duration_sec"`
	Semantic    string         `json:"generation_semantic"`
	RequestHash string         `json:"request_hash"`
	GroupRef    map[string]any `json:"group_ref"`
	PackageRef  map[string]any `json:"package_ref"`
	Status      string         `json:"status"`
	Warnings    []string       `json:"warnings,omitempty"`
}

// MediaGroupPreview is the read-only compiled group request the workbench
// shows before any spend: exactly the prompt/dialogue/refs that a submit would
// send, with no aggregate writes and no provider calls.
type MediaGroupPreview struct {
	GroupID         string               `json:"group_id"`
	SceneID         string               `json:"scene_id"`
	ShotIDs         []string             `json:"shot_ids"`
	DurationSec     float64              `json:"duration_sec"`
	Semantic        string               `json:"generation_semantic"`
	ScenePrompt     string               `json:"scene_prompt"`
	GenerateAudio   bool                 `json:"generate_audio"`
	NeedsAudioTrack bool                 `json:"needs_audio_track"`
	ShotSpecs       []port.OmniShotSpec  `json:"shot_specs"`
	References      []port.OmniReference `json:"references,omitempty"`
	Warnings        []string             `json:"warnings,omitempty"`
}

// CompileEpisodeGroups deterministically compiles and publishes every ShotGroup
// package for the locked direction layer. Idempotent by request hash: identical
// inputs reuse the existing immutable group version (no duplicate media cost).
func (s *ProductionService) CompileEpisodeGroups(episodeID string, opts MediaCompileOptions) ([]MediaGroupView, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	dirRef, err := refFromMap(asMapV4(agg.State["direction_lock_ref"]))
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
	result, err := CompileShotGroups(pipe, opts.ModelProfile, opts.Capability, opts.Semantic, opts.AudioTracks, opts.RepairNotes)
	if err != nil {
		return nil, err
	}
	views := make([]MediaGroupView, 0, len(result.Compiled))
	for i, compiled := range result.Compiled {
		g := result.Groups[i]
		view, err := s.publishShotGroup(agg, pipe, dirRef, g, compiled, opts)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["media_model_profile"] = opts.ModelProfile
	state["media_capability_hash"] = opts.Capability.SnapshotHash()
	groupRefs := []any{}
	for _, v := range views {
		groupRefs = append(groupRefs, v.GroupRef)
	}
	state["group_refs"] = groupRefs
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "", state, "", ""); err != nil {
		return nil, err
	}
	return views, nil
}

// PreviewEpisodeGroups compiles the same deterministic ShotGroups but only
// renders the typed request for inspection. Nothing is published, so simply
// opening the storyboard never creates group versions or media spend.
func (s *ProductionService) PreviewEpisodeGroups(episodeID string, opts MediaCompileOptions) ([]MediaGroupPreview, error) {
	_, pipe, err := s.loadRun(episodeID)
	if err != nil {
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
	groups, err := BuildShotGroups(pipe, opts.Capability)
	if err != nil {
		return nil, err
	}
	out := make([]MediaGroupPreview, 0, len(groups))
	for _, g := range groups {
		input, err := groupInput(pipe, g)
		if err != nil {
			return nil, err
		}
		input.RepairNote = opts.RepairNotes[g.GroupID]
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
		if sem == port.SemanticAudioDriven && opts.AudioTracks[g.GroupID] == nil {
			warnings = append(warnings, "audio_driven group requires a deterministic TTS track before submit; duration follows the track")
		}
		out = append(out, MediaGroupPreview{
			GroupID:         g.GroupID,
			SceneID:         g.SceneID,
			ShotIDs:         g.ShotIDs,
			DurationSec:     compiled.Request.DurationSec,
			Semantic:        string(compiled.Request.GenerationSemantic),
			ScenePrompt:     compiled.Request.ScenePrompt,
			GenerateAudio:   compiled.Request.GenerateAudio,
			NeedsAudioTrack: g.NeedsAudioTrack,
			ShotSpecs:       compiled.Request.ShotSpecs,
			References:      compiled.Request.References,
			Warnings:        warnings,
		})
	}
	return out, nil
}

func (s *ProductionService) publishShotGroup(agg *port.V4Aggregate, pipe *ScriptPipeline, dirRef artifacts.Ref, g ShotGroupPlan, compiled port.CompiledOmniGroup, opts MediaCompileOptions) (MediaGroupView, error) {
	seriesID := agg.SeriesID
	groupID := agg.ID + "_group_" + g.GroupID
	// Idempotency: an identical request hash reuses the locked group version.
	if existing, err := s.V4.GetAggregate(port.AggShotGroup, groupID); err != nil {
		return MediaGroupView{}, err
	} else if existing != nil && asStringV4(existing.State["request_hash"]) == compiled.RequestHash {
		status := existing.Status
		// A stale group whose exact inputs came back reuses its media lineage.
		state := cloneState(existing.State)
		state["input_manifest_hash"] = g.InputManifestHash
		state["duration_sec"] = g.DurationSec
		state["shot_ids"] = g.ShotIDs
		state["production_id"] = agg.ID
		if status != existing.Status || state["input_manifest_hash"] != existing.State["input_manifest_hash"] {
			if fresh, err := s.V4.UpdateAggregate(port.AggShotGroup, existing.ID, existing.Revision, status, state, "", ""); err == nil && fresh != nil {
				status = fresh.Status
			}
		}
		view := MediaGroupView{
			GroupID: g.GroupID, SceneID: g.SceneID, ShotIDs: g.ShotIDs, DurationSec: g.DurationSec,
			Semantic: string(compiled.Request.GenerationSemantic), RequestHash: compiled.RequestHash,
			GroupRef: asMapV4(existing.State["group_ref"]), PackageRef: asMapV4(existing.State["package_ref"]),
			Status: status, Warnings: compiled.Warnings,
		}
		return view, nil
	}
	shotRefs := []artifacts.Ref{}
	for _, shotID := range g.ShotIDs {
		if r, err := s.Files.Current(seriesID, "production.shot", agg.ID+"_shot_"+shotID); err == nil {
			shotRefs = append(shotRefs, r)
		}
	}
	input, err := groupInput(pipe, g)
	if err != nil {
		return MediaGroupView{}, err
	}
	// The group file is published first so the generation package can bind its
	// exact shot_group_ref (the artifact contract requires the back-reference).
	pkgID := groupID + "_pkg"
	groupRef, err := s.publishTyped(seriesID, "production.shot_group", groupID, map[string]any{
		"scene_ref":                map[string]any{"scene_id": g.SceneID},
		"ordered_shot_refs":        refMaps(shotRefs),
		"total_duration_sec":       g.DurationSec,
		"generation_semantic":      string(compiled.Request.GenerationSemantic),
		"model_profile_ref":        opts.ModelProfile,
		"capability_snapshot_hash": opts.Capability.SnapshotHash(),
		"audio_strategy":           groupAudioStrategy(compiled.Request),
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
		"scene_ref":                map[string]any{"scene_id": g.SceneID},
		"ordered_shot_refs":        refMaps(shotRefs),
		"total_duration_sec":       g.DurationSec,
		"generation_semantic":      string(compiled.Request.GenerationSemantic),
		"model_profile_ref":        opts.ModelProfile,
		"capability_snapshot_hash": opts.Capability.SnapshotHash(),
		"audio_strategy":           groupAudioStrategy(compiled.Request),
		"generation_package_ref":   refMap(pkgRef),
	}, append([]artifacts.Ref{dirRef, pkgRef}, shotRefs...), artifacts.Producer{Model: opts.ModelProfile})
	if err != nil {
		return MediaGroupView{}, err
	}
	state := map[string]any{
		"group_ref": refMap(groupRef), "package_ref": refMap(pkgRef),
		"request_hash": compiled.RequestHash, "compiled_group_id": compiled.CompiledGroupID,
		"scene_id": g.SceneID, "shot_ids": g.ShotIDs, "production_id": agg.ID,
		"semantic": string(compiled.Request.GenerationSemantic), "duration_sec": g.DurationSec,
		"input_manifest_hash": g.InputManifestHash,
	}
	if err := s.upsertAggregate(port.AggShotGroup, groupID, seriesID, agg.EpisodeID, "locked", state, groupRef); err != nil {
		return MediaGroupView{}, err
	}
	// Traceable media reuse: after locked_vnext invalidation, a group whose
	// input manifest hash is unchanged keeps its already-ingested takes instead
	// of paying for a duplicate generation. A semantic repair round deliberately
	// regenerates the same plan, so reuse is skipped for noted groups.
	if opts.RepairNotes[g.GroupID] == "" {
		if err := s.reuseMatchingGroupTakes(agg, groupID, groupRef, g.InputManifestHash); err != nil {
			return MediaGroupView{}, err
		}
	}
	groupStatus := "locked"
	if row, err := s.V4.GetAggregate(port.AggShotGroup, groupID); err == nil && row != nil {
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
		Semantic: string(compiled.Request.GenerationSemantic), RequestHash: compiled.RequestHash,
		GroupRef: refMap(groupRef), PackageRef: refMap(pkgRef), Status: groupStatus, Warnings: compiled.Warnings,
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
	row, err := s.V4.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return nil, fmt.Errorf("shot group %s not compiled for episode %s", groupID, episodeID)
	}
	if row.Status != "locked" && row.Status != "needs_revision" {
		return nil, fmt.Errorf("shot group %s is %s; only locked groups submit", groupID, row.Status)
	}
	// Idempotency: an in-flight task for the same request hash is returned.
	if taskID := asStringV4(row.State["task_id"]); taskID != "" && asStringV4(row.State["request_hash"]) == asStringV4(row.State["submitted_request_hash"]) {
		if row.Status == "generating" {
			return nil, fmt.Errorf("shot group %s already has task %s in flight; poll it instead of resubmitting", groupID, taskID)
		}
	}
	result, err := CompileShotGroups(pipe, opts.ModelProfile, opts.Capability, opts.Semantic, opts.AudioTracks, opts.RepairNotes)
	if err != nil {
		return nil, err
	}
	var compiled *port.CompiledOmniGroup
	for i := range result.Compiled {
		if result.Groups[i].GroupID == groupID {
			compiled = &result.Compiled[i]
			break
		}
	}
	if compiled == nil {
		return nil, fmt.Errorf("group %s is not part of the current deterministic grouping; recompile after Gate 2 changes", groupID)
	}
	if compiled.RequestHash != asStringV4(row.State["request_hash"]) {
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
	task, err := gen.CreateOmniVideo(ctx, req)
	if err != nil {
		return nil, err
	}
	fresh, err := s.V4.GetAggregate(port.AggShotGroup, row.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("shot group aggregate lost")
	}
	state := cloneState(fresh.State)
	state["task_id"] = task.ID
	state["submitted_request_hash"] = compiled.RequestHash
	state["submitted_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.V4.UpdateAggregate(port.AggShotGroup, fresh.ID, fresh.Revision, "generating", state, "", ""); err != nil {
		return nil, err
	}
	return task, nil
}

// IngestGroupTake polls the provider task and, on completion, downloads the
// result bytes into Film assets and publishes an immutable media.take. Film
// owns the bytes; nothing is uploaded back to the provider.
func (s *ProductionService) IngestGroupTake(ctx context.Context, episodeID, groupID string, gen port.GenerationProvider, assets port.AssetStore) (*port.OmniTask, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	row, err := s.V4.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return nil, fmt.Errorf("shot group %s not found", groupID)
	}
	taskID := asStringV4(row.State["task_id"])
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
		if _, updateErr := s.V4.UpdateAggregate(port.AggShotGroup, row.ID, row.Revision, "needs_revision", state, "", ""); updateErr != nil {
			return nil, updateErr
		}
		return task, nil
	}
	if task.Status != "completed" {
		return task, nil
	}
	groupRef, err := refFromMap(asMapV4(row.State["group_ref"]))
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
			"shot_group_id": groupID, "input_manifest_hash": asStringV4(row.State["input_manifest_hash"]),
		})
		if err != nil {
			return nil, err
		}
		filmAssetIDs = append(filmAssetIDs, asset.ID)
		takeID := fmt.Sprintf("%s_take_%s_%02d", agg.ID, groupID, i+1)
		takeIDs = append(takeIDs, takeID)
		takeRef, err := s.publishTyped(agg.SeriesID, "media.take", takeID, map[string]any{
			"kind": "video", "shot_group_ref": refMap(groupRef), "asset_ref": asset.ID,
			"provider_task_ref": taskID, "input_manifest_hash": asStringV4(row.State["input_manifest_hash"]),
		}, []artifacts.Ref{groupRef}, artifacts.Producer{Model: asStringV4(row.State["semantic"])})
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
	fresh, err := s.V4.GetAggregate(port.AggShotGroup, row.ID)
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
			for _, shotID := range asStringsV4(row.State["shot_ids"]) {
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
		card := EvaluateMediaQA(asset, asFloatV4(row.State["duration_sec"]), tier)
		AttachAcceptance(&card, acceptance)
		card.TakeID, card.RequestHash = takeID, asStringV4(row.State["request_hash"])
		raw, _ := json.Marshal(card)
		var value map[string]any
		_ = json.Unmarshal(raw, &value)
		qaCards = append(qaCards, value)
		if takeAgg, getErr := s.V4.GetAggregate(port.AggMediaTake, takeID); getErr == nil && takeAgg != nil {
			takeState := cloneState(takeAgg.State)
			takeState["qa_card"] = value
			_, _ = s.V4.UpdateAggregate(port.AggMediaTake, takeAgg.ID, takeAgg.Revision, "", takeState, "", "")
		}
	}
	state["qa_cards"] = qaCards
	if _, err := s.V4.UpdateAggregate(port.AggShotGroup, fresh.ID, fresh.Revision, "media_ready", state, "", ""); err != nil {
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

func asFloatV4(v any) float64 {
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
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	if s.Assets == nil {
		return nil, fmt.Errorf("Film asset store required for media board")
	}
	groups, err := s.V4.ListAggregates(port.AggShotGroup, agg.SeriesID, episodeID, 1000)
	if err != nil {
		return nil, err
	}
	boards := make([]GroupMediaBoard, 0, len(groups))
	for _, group := range groups {
		if asStringV4(group.State["production_id"]) != agg.ID {
			continue
		}
		board := GroupMediaBoard{GroupID: asStringV4(group.State["shot_group_id"]), Status: group.Status,
			CurrentInputHash: asStringV4(group.State["input_manifest_hash"]), DurationSec: asFloatV4(group.State["duration_sec"]),
			Approved: group.Status == "accepted", Takes: []GroupMediaTake{}}
		board.GroupID = strings.TrimPrefix(group.ID, agg.ID+"_group_")
		for _, rawID := range asStringsV4(group.State["shot_ids"]) {
			if id := strings.TrimSpace(fmt.Sprint(rawID)); id != "" && id != "<nil>" {
				board.ShotIDs = append(board.ShotIDs, id)
			}
		}
		for _, raw := range asMapsV4(group.State["take_refs"]) {
			ref, refErr := refFromMap(raw)
			if refErr != nil {
				continue
			}
			take, takeErr := s.V4.GetAggregate(port.AggMediaTake, ref.ArtifactID)
			if takeErr != nil || take == nil {
				continue
			}
			assetID := asStringV4(take.State["asset_id"])
			duration := board.DurationSec
			if asset, assetErr := s.Assets.Get(assetID); assetErr == nil && asset != nil {
				for _, key := range []string{"duration_sec", "duration", "video_duration_sec"} {
					if value := asFloatV4(asset.Metadata[key]); value > 0 {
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
				DurationSec: duration, Status: take.Status, Selected: selected, Accepted: selected, TakeRef: raw, QACard: asMapV4(take.State["qa_card"])})
		}
		boards = append(boards, board)
	}
	return boards, nil
}

// AcceptGroupMedia accepts exactly one candidate take. Other takes remain in
// the immutable archive but cannot be compiled into the current episode EDL.
func (s *ProductionService) AcceptGroupMedia(episodeID, groupID, takeID, approvedBy, note string) error {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return fmt.Errorf("episode %s has no production", episodeID)
	}
	row, err := s.V4.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return fmt.Errorf("shot group %s not found", groupID)
	}
	if row.Status != "media_ready" && row.Status != "accepted" {
		return fmt.Errorf("shot group %s is %s; media must be ready before acceptance", groupID, row.Status)
	}
	groupRef, err := refFromMap(asMapV4(row.State["group_ref"]))
	if err != nil {
		return err
	}
	if _, err := s.V4.AppendApproval(port.V4Approval{
		Kind: port.ApprovalMediaAcceptance, SeriesID: agg.SeriesID, EpisodeID: agg.EpisodeID,
		AggregateKind: port.AggShotGroup, AggregateID: row.ID,
		Version: groupRef.Version, Hash: groupRef.Hash,
		Decision: "approved", ApprovedBy: firstNonEmpty(approvedBy, "user"), Note: note,
	}); err != nil {
		return err
	}
	matched := false
	for _, tm := range asMapsV4(row.State["take_refs"]) {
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
		if asStringV4(body["input_manifest_hash"]) != asStringV4(row.State["input_manifest_hash"]) {
			return fmt.Errorf("take %s belongs to a superseded group input; generate a new take", takeID)
		}
	}
	if !matched {
		return fmt.Errorf("take %s does not belong to shot group %s", takeID, groupID)
	}
	for _, tm := range asMapsV4(row.State["take_refs"]) {
		tr, err := refFromMap(tm)
		if err != nil {
			continue
		}
		candidateID := tr.ArtifactID
		if takeAgg, err := s.V4.GetAggregate(port.AggMediaTake, candidateID); err == nil && takeAgg != nil {
			status := "candidate"
			if candidateID == takeID {
				status = "accepted"
			}
			if _, err := s.V4.UpdateAggregate(port.AggMediaTake, candidateID, takeAgg.Revision, status, nil, "", ""); err != nil {
				return err
			}
		}
	}
	fresh, err := s.V4.GetAggregate(port.AggShotGroup, row.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("shot group aggregate lost")
	}
	if _, err := s.V4.UpdateAggregate(port.AggShotGroup, fresh.ID, fresh.Revision, "accepted", nil, "", ""); err != nil {
		return err
	}
	return nil
}
