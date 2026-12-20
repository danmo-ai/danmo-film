package scriptparse

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// PrevizHandoff is the read-only package consumed by an external white-model
// agent. prepare=true additionally creates the on-disk previz work directories
// and writes handoff/shot_config files; it never writes production aggregates.
type PrevizHandoff struct {
	ContractVersion string               `json:"contract_version"`
	EpisodeID       string               `json:"episode_id"`
	OutputSize      string               `json:"output_size,omitempty"`
	FPS             int                  `json:"fps"`
	PrevizDir       string               `json:"previz_dir"`
	World           *PrevizWorld         `json:"world,omitempty"`
	Prepared        bool                 `json:"prepared"`
	Groups          []PrevizHandoffGroup `json:"groups"`
	SceneSpaces     []SceneSpace         `json:"scene_spaces"`
	SpaceHints      []PrevizSpaceHint    `json:"space_hints,omitempty"`
}

type PrevizHandoffGroup struct {
	GroupID               string             `json:"group_id"`
	SceneID               string             `json:"scene_id"`
	ShotIDs               []string           `json:"shot_ids"`
	SpaceID               string             `json:"space_id"`
	Spatial               *ShotSpatialPlan   `json:"spatial,omitempty"`
	SpatialIntent         *ShotSpatialIntent `json:"spatial_intent,omitempty"`
	SourceHash            string             `json:"source_hash"`
	SpatialControlLevel   string             `json:"spatial_control_level"`
	EditorialCutCount     int                `json:"editorial_cut_count"`
	DurationSec           float64            `json:"duration_sec"`
	DurationFrames        int                `json:"duration_frames"`
	PrevizPrompt          string             `json:"previz_prompt"`
	Status                string             `json:"status,omitempty"`
	PendingReason         string             `json:"pending_reason,omitempty"`
	GuideVideoAssetRef    string             `json:"guide_video_asset_ref,omitempty"`
	GuideVideoDurationSec float64            `json:"guide_video_duration_sec,omitempty"`
	GuideVideoStale       bool               `json:"guide_video_stale,omitempty"`
	Workdir               string             `json:"workdir"`
	ShotConfig            string             `json:"shot_config"`
	OutputVideo           string             `json:"output_video"`
	StartFrame            string             `json:"start_frame"`
	EndFrame              string             `json:"end_frame"`
	Validation            string             `json:"validation"`
	Warnings              []string           `json:"warnings,omitempty"`
}

// previzRenderConventions is the projection contract an external renderer must
// follow. Film derives screen sides from sensor width on the HORIZONTAL axis;
// a DCC that auto-fits the sensor vertically in portrait would crop the cast.
func previzRenderConventions() map[string]any {
	return map[string]any{
		"units":            "m",
		"up_axis":          "z",
		"sensor_fit":       "HORIZONTAL",
		"sensor_width_mm":  36,
		"fov_rule":         "half_width = depth * sensor_width_mm / (2 * lens_mm); half_height = half_width / frame_aspect",
		"wall_treatment":   "kind=wall / room_shell renders as floor + corner posts + low cut-away curbs, never a solid wall facing the camera",
		"character_height": 1.75,
	}
}

// previzGuideStale reports a bound guide clip that was rendered from another
// cut. A clip without a declared source hash is legacy: unknown, not a mismatch.
func (s *ProductionService) previzGuideStale(assetRef, expectedSourceHash string) (bool, string) {
	if s.Assets == nil || strings.TrimSpace(assetRef) == "" {
		return false, ""
	}
	asset, err := s.Assets.Get(assetRef)
	if err != nil || asset == nil {
		return true, fmt.Sprintf("guide video asset %s cannot be loaded", assetRef)
	}
	declared := stateText(asset.Metadata["previz_source_hash"])
	if declared == "" || expectedSourceHash == "" {
		return false, ""
	}
	if declared != expectedSourceHash {
		return true, fmt.Sprintf("guide video %s was rendered from an outdated previz source hash; rebind it before using it", assetRef)
	}
	return false, ""
}

// previzSourceHashResolver resolves the bound world once per request so a stale
// guide check does not re-read world files for every group.
type previzSourceHashResolver struct {
	s      *ProductionService
	agg    *port.ProductionRecord
	pipe   *ScriptPipeline
	loaded bool
	world  *PrevizWorld
	err    error
}

func (r *previzSourceHashResolver) hash(shotIDs []string, durationSec float64) (string, error) {
	if !r.loaded {
		r.loaded = true
		detail, err := r.s.Series.Get(r.agg.SeriesID)
		if err != nil {
			r.err = err
		} else {
			r.world, r.err = PrevizWorldFromSeries(r.s.Workspace, detail, r.pipe.SceneSpaces)
		}
	}
	if r.err != nil {
		return "", r.err
	}
	return previzGroupSourceHash(r.pipe, shotIDs, durationSec, r.world)
}

// unregisteredPropRefs lists prop ids a shot references that the entity
// registry does not contain, so a stale binding cannot stand in for a missing
// prop unnoticed.
func unregisteredPropRefs(pipe *ScriptPipeline, shot *ShotListItem) []string {
	if pipe == nil || shot == nil || pipe.EntityRegistry == nil {
		return nil
	}
	registered := map[string]bool{}
	for _, prop := range pipe.EntityRegistry.Props {
		registered[prop.ElementID] = true
	}
	var out []string
	for _, id := range shot.PropIDs {
		if !registered[id] {
			out = append(out, id)
		}
	}
	return out
}

// previzFramingWarnings flags a wide shot whose cast ends up tiny under the
// locked projection. It is a warning, never a gate: the camera is authoritative.
func previzFramingWarnings(shot *ShotListItem) []string {
	if shot == nil || shot.Spatial == nil || !wideShotSize(shot.ShotSize) {
		return nil
	}
	cam := shot.Spatial.Camera.Start
	if cam.LensMM <= 0 || cam.SensorWidthMM <= 0 {
		return nil
	}
	aspect := shot.Spatial.Camera.FrameAspect
	if aspect <= 0 {
		aspect = 9.0 / 16.0
	}
	forward := cam.Target.Sub(cam.Position).Normalize()
	minFrac := 1.0
	seen := false
	for _, mark := range shot.Spatial.Entry {
		depth := mark.Position.Add(Vec3{Z: 1.55}).Sub(cam.Position).Dot(forward)
		if depth <= 0.01 {
			continue
		}
		halfHeight := depth * cam.SensorWidthMM / (2 * cam.LensMM) / aspect
		if halfHeight <= 0 {
			continue
		}
		seen = true
		if frac := 1.75 / (2 * halfHeight); frac < minFrac {
			minFrac = frac
		}
	}
	if seen && minFrac < 0.08 {
		return []string{fmt.Sprintf("构图提示：锁定机位下人物仅占画高 %.1f%%，导演文案里的占画比例可能无法实现；机位与焦距未改动，请确认是否接受这个全景", minFrac*100)}
	}
	return nil
}

// PrevizSpaceHint is an inferred floor volume for a SceneSpace. SceneSpace has
// no explicit floor bounds, so the blockout renderer would otherwise invent a
// different room depth per agent.
type PrevizSpaceHint struct {
	SpaceID string  `json:"space_id"`
	Inferred bool   `json:"inferred"`
	Method  string  `json:"method"`
	XMin    float64 `json:"x_min"`
	XMax    float64 `json:"x_max"`
	YMin    float64 `json:"y_min"`
	YMax    float64 `json:"y_max"`
	ZMax    float64 `json:"z_max"`
}

func previzSpaceBounds(space SceneSpace) PrevizSpaceHint {
	halfWidth, yBack, zMax := 0.0, 0.0, 0.0
	yFront := 0.0
	for _, e := range space.Entities {
		halfWidth = math.Max(halfWidth, math.Abs(e.Position.X)+e.Dimensions.X/2)
		yBack = math.Max(yBack, e.Position.Y+e.Dimensions.Y/2)
		yFront = math.Min(yFront, e.Position.Y-e.Dimensions.Y/2)
		zMax = math.Max(zMax, e.Position.Z+e.Dimensions.Z)
	}
	for _, a := range space.Anchors {
		// Camera stations sit inside the room: leave a metre behind the widest.
		yFront = math.Min(yFront, a.Position.Y-1.0)
	}
	if halfWidth <= 0 {
		halfWidth = 7
	}
	if zMax <= 0 {
		zMax = 3
	}
	return PrevizSpaceHint{
		SpaceID: space.SpaceID, Inferred: true,
		Method:  "inferred from entity extents and camera station anchors; SceneSpace has no explicit floor bounds",
		XMin:    -halfWidth, XMax: halfWidth,
		YMin: math.Floor(yFront*2) / 2, YMax: math.Ceil(yBack*2) / 2, ZMax: zMax,
	}
}

// MediaModelProfile returns the model selected for this episode's compiled groups.
func (s *ProductionService) MediaModelProfile(episodeID string) string {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return ""
	}
	return stateText(agg.State["media_model_profile"])
}

// PrevizHandoff compiles the same locked groups used by the preview
// and packages the hand-off without adding a provider or renderer dependency.
func (s *ProductionService) PrevizHandoff(episodeID string, opts MediaCompileOptions, prepare bool) (*PrevizHandoff, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if opts.ModelProfile == "" {
		opts.ModelProfile = stateText(agg.State["media_model_profile"])
	}
	opts.OutputSize = strings.TrimSpace(opts.OutputSize)
	if opts.OutputSize == "" {
		opts.OutputSize = defaultPrevizOutputSize(pipe)
	}
	previews, err := s.PreviewEpisodeGroups(episodeID, opts)
	if err != nil {
		return nil, err
	}
	episode, err := s.Episodes.Get(episodeID)
	if err != nil {
		return nil, err
	}
	previzDir, err := previzEpisodeDir(s.Workspace, agg.SeriesID, episode.SeasonNumber, episodeID)
	if err != nil {
		return nil, err
	}
	seriesDetail, err := s.Series.Get(agg.SeriesID)
	if err != nil {
		return nil, err
	}
	world, err := PrevizWorldFromSeries(s.Workspace, seriesDetail, pipe.SceneSpaces)
	if err != nil {
		return nil, err
	}
	out := &PrevizHandoff{
		ContractVersion: "previz_handoff.v1",
		EpisodeID:       episodeID,
		OutputSize:      opts.OutputSize,
		FPS:             24,
		PrevizDir:       previzDir,
		World:           world,
		Prepared:        prepare,
		SceneSpaces:     append([]SceneSpace(nil), pipe.SceneSpaces...),
		Groups:          make([]PrevizHandoffGroup, 0, len(previews)),
	}
	for _, preview := range previews {
		workdir, err := previzShotDir(previzDir, preview.GroupID)
		if err != nil {
			return nil, err
		}
		group := PrevizHandoffGroup{
			GroupID: preview.GroupID, SceneID: preview.SceneID, ShotIDs: preview.ShotIDs,
			DurationSec: preview.DurationSec, DurationFrames: int(math.Round(preview.DurationSec * 24)),
			PrevizPrompt: preview.PrevizPrompt, Status: preview.Status,
			PendingReason: preview.PendingReason, GuideVideoAssetRef: preview.GuideVideoAssetRef,
			SpatialControlLevel: preview.SpatialControlLevel, EditorialCutCount: 1,
			Workdir:     workdir,
			ShotConfig:  filepath.Join(workdir, "shot_config.json"),
			OutputVideo: filepath.Join(workdir, preview.GroupID+".mp4"),
			StartFrame:  filepath.Join(workdir, "start.png"),
			EndFrame:    filepath.Join(workdir, "end.png"),
			Validation:  filepath.Join(workdir, "validation.json"),
			Warnings:    append([]string(nil), preview.Warnings...),
		}
		if len(preview.ShotIDs) == 0 {
			return nil, fmt.Errorf("group %s has no shots", preview.GroupID)
		}
		if shot := shotByID(pipe, preview.ShotIDs[0]); shot != nil {
			space := spaceForShot(pipe, *shot)
			if space == nil {
				return nil, fmt.Errorf("group %s shot %s has no SceneSpace", preview.GroupID, shot.ShotID)
			}
			group.SpaceID = space.SpaceID
			group.Spatial = shot.Spatial
			group.SpatialIntent = shot.SpatialIntent
		}
		if row, rowErr := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+preview.GroupID); rowErr == nil && row != nil {
			group.GuideVideoDurationSec = stateFloat(row.State["guide_video_duration_sec"])
		}
		if group.GuideVideoAssetRef != "" {
			// A reparse changes source_hash but the bound clip stays attached. Flag
			// it instead of presenting another cut's blockout as the current guide.
			if stale, why := s.previzGuideStale(group.GuideVideoAssetRef, group.SourceHash); stale {
				group.GuideVideoStale = true
				group.Warnings = append(group.Warnings, why)
			}
		}
		group.SourceHash, err = previzGroupSourceHash(pipe, preview.ShotIDs, preview.DurationSec, world)
		if err != nil {
			return nil, fmt.Errorf("group %s previz source hash: %w", preview.GroupID, err)
		}
		out.Groups = append(out.Groups, group)
	}
	for _, space := range pipe.SceneSpaces {
		out.SpaceHints = append(out.SpaceHints, previzSpaceBounds(space))
	}
	if prepare {
		if err := preparePrevizPackage(out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func defaultPrevizOutputSize(pipe *ScriptPipeline) string {
	for _, shot := range pipe.ShotList {
		if shot.Spatial != nil && shot.Spatial.Camera.FrameAspect > 0 && shot.Spatial.Camera.FrameAspect < 1 {
			return "720x1280"
		}
		if shot.Spatial != nil && shot.Spatial.Camera.FrameAspect > 0 {
			return "1280x720"
		}
	}
	return "1280x720"
}

// previzGroupSourceHash identifies the locked inputs used to render a white
// model. It deliberately excludes guide_video_asset_ref and provider request
// hashes: binding the rendered clip must not recursively change its provenance.
func previzGroupSourceHash(pipe *ScriptPipeline, shotIDs []string, durationSec float64, world *PrevizWorld) (string, error) {
	shotHashes := make([]string, 0, len(shotIDs))
	spaces := make([]SceneSpace, 0, len(shotIDs))
	seenSpaces := map[string]bool{}
	for _, shotID := range shotIDs {
		shot := shotByID(pipe, shotID)
		if shot == nil {
			return "", fmt.Errorf("unknown shot %s", shotID)
		}
		hash, err := ShotReuseManifestHash(*shot)
		if err != nil {
			return "", err
		}
		shotHashes = append(shotHashes, hash)
		space := spaceForShot(pipe, *shot)
		if space == nil {
			return "", fmt.Errorf("shot %s has no SceneSpace", shotID)
		}
		if !seenSpaces[space.SpaceID] {
			spaces = append(spaces, *space)
			seenSpaces[space.SpaceID] = true
		}
	}
	value := struct {
		Contract       string       `json:"contract"`
		ShotIDs        []string     `json:"shot_ids"`
		ShotHashes     []string     `json:"shot_hashes"`
		Spaces         []SceneSpace `json:"scene_spaces"`
		DurationSec    float64      `json:"duration_sec"`
		DurationFrames int          `json:"duration_frames"`
		FPS            int          `json:"fps"`
		WorldID        string       `json:"world_id,omitempty"`
		WorldHash      string       `json:"world_hash,omitempty"`
	}{
		Contract: "previz_source.v1", ShotIDs: sceneOrdinalFreeIDs(shotIDs), ShotHashes: shotHashes,
		Spaces: spaces, DurationSec: durationSec, DurationFrames: int(math.Round(durationSec * 24)), FPS: 24,
	}
	if world != nil {
		value.WorldID, value.WorldHash = world.WorldID, world.ContentHash
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return sha256Text(string(raw)), nil
}

// archiveStalePrevizOutputs moves clips/frames rendered from a different
// source hash into .stale-<hash>/ inside the shot workdir. The next agent then
// cannot mistake an older cut's blockout for the current deliverable.
func archiveStalePrevizOutputs(group PrevizHandoffGroup) {
	if group.ShotConfig == "" || group.Workdir == "" {
		return
	}
	raw, err := os.ReadFile(group.ShotConfig)
	if err != nil {
		return
	}
	var packet struct {
		Group struct {
			SourceHash string `json:"source_hash"`
		} `json:"group"`
	}
	if json.Unmarshal(raw, &packet) != nil {
		return
	}
	previous := strings.TrimSpace(packet.Group.SourceHash)
	if previous == "" || previous == group.SourceHash {
		return
	}
	short := strings.TrimPrefix(previous, "sha256:")
	if len(short) > 8 {
		short = short[:8]
	}
	archiveDir := filepath.Join(group.Workdir, ".stale-"+short)
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return
	}
	names := []string{filepath.Base(group.OutputVideo), "start.png", "end.png", "validation.json", "frames"}
	for _, name := range names {
		src := filepath.Join(group.Workdir, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		_ = os.Rename(src, filepath.Join(archiveDir, name))
	}
}

func preparePrevizPackage(out *PrevizHandoff) error {
	if out.World != nil && out.World.Compatibility != "verified" && out.World.Compatibility != "pending" {
		return fmt.Errorf("world %s is not verified; add world.json with entities/anchors and matching content_hash before prepare", out.World.WorldID)
	}
	if err := os.MkdirAll(out.PrevizDir, 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(out.PrevizDir, ".prepare-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if err := writePrevizJSON(filepath.Join(staging, "handoff.json"), out); err != nil {
		return err
	}
	for _, group := range out.Groups {
		if group.SourceHash == "" {
			return fmt.Errorf("group %s has no source hash", group.GroupID)
		}
		if group.SpaceID == "" {
			return fmt.Errorf("group %s has no space_id", group.GroupID)
		}
		packet := map[string]any{
			"contract_version":   out.ContractVersion,
			"episode_id":         out.EpisodeID,
			"fps":                out.FPS,
			"output_size":        out.OutputSize,
			"render_conventions": previzRenderConventions(),
			"space_hints":        out.SpaceHints,
			"previz_dir":         out.PrevizDir,
			"world":              out.World,
			"group":              group,
			"scene_spaces":       out.SceneSpaces,
		}
		if err := writePrevizJSON(filepath.Join(staging, "shots", group.GroupID, "shot_config.json"), packet); err != nil {
			return err
		}
	}
	backups := map[string]previzFileBackup{}
	for _, group := range out.Groups {
		backup := previzFileBackup{path: group.ShotConfig}
		if data, err := os.ReadFile(group.ShotConfig); err == nil {
			backup.data, backup.existed = data, true
		}
		backups[group.ShotConfig] = backup
		// Outputs from another cut must not sit next to the new shot_config as if
		// they were current. Archive them instead of deleting the operator's work.
		archiveStalePrevizOutputs(group)
	}
	for _, group := range out.Groups {
		src := filepath.Join(staging, "shots", group.GroupID, "shot_config.json")
		if err := os.MkdirAll(filepath.Dir(group.ShotConfig), 0o755); err != nil {
			restorePrevizBackups(backups)
			return err
		}
		if err := os.Rename(src, group.ShotConfig); err != nil {
			restorePrevizBackups(backups)
			return err
		}
	}
	// handoff.json is the commit marker and is published last. A failed prepare
	// leaves the previous handoff in place; shot/source hashes detect mixed reads.
	if err := os.Rename(filepath.Join(staging, "handoff.json"), filepath.Join(out.PrevizDir, "handoff.json")); err != nil {
		restorePrevizBackups(backups)
		return err
	}
	return nil
}

type previzFileBackup struct {
	path    string
	data    []byte
	existed bool
}

func restorePrevizBackups(backups map[string]previzFileBackup) {
	for _, backup := range backups {
		if backup.existed {
			_ = os.WriteFile(backup.path, backup.data, 0o644)
		} else {
			_ = os.Remove(backup.path)
		}
	}
}
