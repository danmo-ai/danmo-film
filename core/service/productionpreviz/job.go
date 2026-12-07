package productionpreviz

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/assemble"
	"github.com/danmo-ai/danmo-film/core/service/previz"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

type Service struct{ *scriptparse.ProductionService }

type PrevizJobOptions struct {
	ModelProfile string
	Capability   port.OmniCapability
	FPS          int
	Width        int
	Height       int
	GroupID      string
}

func (s *Service) StartPrevizJob(ctx context.Context, episodeID string, opts PrevizJobOptions, runner port.PrevizRunner) (*port.Job, error) {
	if s.Jobs == nil {
		return nil, fmt.Errorf("job store required")
	}
	if s.Assets == nil {
		return nil, fmt.Errorf("Film asset store required")
	}
	if runner == nil {
		return nil, fmt.Errorf("Blender previz runner required")
	}
	if opts.FPS == 0 {
		opts.FPS = 24
	}
	if opts.Width == 0 {
		opts.Width = 1280
	}
	if opts.Height == 0 {
		opts.Height = 720
	}
	if active, err := s.Jobs.ListActive(200); err == nil {
		for _, existing := range active {
			if existing.Kind == port.JobKindPreviz && existing.Phase == "previz" && existing.EpisodeID == episodeID && fmt.Sprint(existing.Target["group_id"]) == opts.GroupID {
				return &existing, nil
			}
		}
	}
	mediaOpts := scriptparse.MediaCompileOptions{ModelProfile: opts.ModelProfile, Capability: opts.Capability}
	if _, err := s.CompileEpisodeGroups(episodeID, mediaOpts); err != nil {
		return nil, err
	}
	pipe, groups, err := s.PrevizInput(episodeID, opts.Capability)
	if err != nil {
		return nil, err
	}
	if opts.GroupID != "" {
		groups = filterPrevizGroups(groups, opts.GroupID)
	}
	manifest, err := previz.Build(pipe, groups, opts.FPS, opts.Width, opts.Height)
	if err != nil {
		return nil, err
	}
	if err := previz.Validate(manifest); err != nil {
		return nil, err
	}
	productionSnapshot, err := s.GetProduction(episodeID)
	if err != nil {
		return nil, err
	}
	manifest.AttachAssetLibrary(s.Workspace, productionSnapshot.SeriesID, episodeID)
	job, err := s.Jobs.Create(port.Job{Kind: port.JobKindPreviz, Phase: "previz", Status: port.JobQueued, OwnerID: s.InstanceID, SeriesID: productionSnapshot.SeriesID, EpisodeID: episodeID,
		Request: previzRequest(opts), Target: map[string]any{"episode_id": episodeID, "group_id": opts.GroupID}})
	if err != nil {
		return nil, err
	}
	outDir := filepath.Join(s.Workspace, "previz", job.ID)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		_ = s.Jobs.Finish(job.ID, port.JobFailed, err.Error(), nil)
		return nil, err
	}
	manifestPath := filepath.Join(outDir, "previz_manifest.json")
	raw, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
		_ = s.Jobs.Finish(job.ID, port.JobFailed, err.Error(), nil)
		return nil, err
	}
	go func() {
		runCtx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		s.runPrevizJob(runCtx, job.ID, episodeID, manifestPath, outDir, runner)
	}()
	return job, nil
}

func filterPrevizGroups(groups []scriptparse.ShotGroupPlan, id string) []scriptparse.ShotGroupPlan {
	for _, group := range groups {
		if group.GroupID == id {
			return []scriptparse.ShotGroupPlan{group}
		}
	}
	return nil
}

func previzRequest(opts PrevizJobOptions) map[string]any {
	raw, _ := json.Marshal(opts.Capability)
	var capability map[string]any
	_ = json.Unmarshal(raw, &capability)
	return map[string]any{"model_profile": opts.ModelProfile, "capability": capability, "fps": opts.FPS, "width": opts.Width, "height": opts.Height, "group_id": opts.GroupID}
}

func previzOptions(request map[string]any) PrevizJobOptions {
	var opts PrevizJobOptions
	opts.ModelProfile, _ = request["model_profile"].(string)
	opts.GroupID, _ = request["group_id"].(string)
	opts.FPS = int(asFloat(request["fps"], 24))
	opts.Width = int(asFloat(request["width"], 1280))
	opts.Height = int(asFloat(request["height"], 720))
	raw, _ := json.Marshal(request["capability"])
	_ = json.Unmarshal(raw, &opts.Capability)
	return opts
}

func (s *Service) runPrevizJob(ctx context.Context, jobID, episodeID, manifestPath, outDir string, runner port.PrevizRunner) {
	now := func() string { return time.Now().UTC().Format(time.RFC3339Nano) }
	_ = s.Jobs.UpdateProgress(jobID, 0.1, port.JobRunning)
	_ = s.Jobs.RecordStep(jobID, port.JobStep{Name: "blender_render", Status: "running", StartedAt: now()})
	if err := runner.RenderPreviz(ctx, manifestPath, outDir); err != nil {
		_ = s.Jobs.RecordStep(jobID, port.JobStep{Name: "blender_render", Status: "failed", FinishedAt: now(), Error: err.Error()})
		_ = s.Jobs.Finish(jobID, port.JobFailed, err.Error(), nil)
		return
	}
	_ = s.Jobs.RecordStep(jobID, port.JobStep{Name: "blender_render", Status: "completed", FinishedAt: now()})
	_ = s.Jobs.UpdateProgress(jobID, 0.75, port.JobRunning)
	_ = s.Jobs.RecordStep(jobID, port.JobStep{Name: "ingest_and_bind", Status: "running", StartedAt: now()})
	guideAssets, floorPlans, err := s.ingestPrevizOutputs(jobID, episodeID, manifestPath, outDir)
	if err != nil {
		_ = s.Jobs.RecordStep(jobID, port.JobStep{Name: "ingest_and_bind", Status: "failed", FinishedAt: now(), Error: err.Error()})
		_ = s.Jobs.Finish(jobID, port.JobFailed, err.Error(), nil)
		return
	}
	_ = s.Jobs.RecordStep(jobID, port.JobStep{Name: "ingest_and_bind", Status: "completed", FinishedAt: now(), Data: map[string]any{"guide_assets": len(guideAssets), "floor_plans": len(floorPlans)}})
	_ = s.Jobs.Finish(jobID, port.JobCompleted, "", map[string]any{"guide_assets": guideAssets, "floor_plans": floorPlans, "output_dir": outDir})
}

func (s *Service) ResumePrevizJob(ctx context.Context, job port.Job, runner port.PrevizRunner) error {
	if runner == nil {
		return fmt.Errorf("Blender previz runner required")
	}
	opts := previzOptions(job.Request)
	outDir := filepath.Join(s.Workspace, "previz", job.ID)
	manifestPath := filepath.Join(outDir, "previz_manifest.json")
	if _, err := os.Stat(manifestPath); err != nil {
		// A crash before the manifest was written has no safe render checkpoint;
		// rebuild it from the approved spatial data under the same job id.
		if _, err := s.CompileEpisodeGroups(job.EpisodeID, scriptparse.MediaCompileOptions{ModelProfile: opts.ModelProfile, Capability: opts.Capability}); err != nil {
			return err
		}
		pipe, groups, err := s.PrevizInput(job.EpisodeID, opts.Capability)
		if err != nil {
			return err
		}
		if opts.GroupID != "" {
			groups = filterPrevizGroups(groups, opts.GroupID)
		}
		manifest, err := previz.Build(pipe, groups, opts.FPS, opts.Width, opts.Height)
		if err != nil {
			return err
		}
		manifest.AttachAssetLibrary(s.Workspace, job.SeriesID, job.EpisodeID)
		raw, _ := json.MarshalIndent(manifest, "", "  ")
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
			return err
		}
	}
	if previzOutputsComplete(manifestPath, outDir) {
		_ = s.Jobs.UpdateProgress(job.ID, 0.75, port.JobRunning)
		guideAssets, floorPlans, err := s.ingestPrevizOutputs(job.ID, job.EpisodeID, manifestPath, outDir)
		if err != nil {
			_ = s.Jobs.Finish(job.ID, port.JobFailed, err.Error(), nil)
			return err
		}
		return s.Jobs.Finish(job.ID, port.JobCompleted, "", map[string]any{"guide_assets": guideAssets, "floor_plans": floorPlans, "output_dir": outDir, "recovered": true})
	}
	s.runPrevizJob(ctx, job.ID, job.EpisodeID, manifestPath, outDir, runner)
	return nil
}

func (s *Service) ingestPrevizOutputs(jobID, episodeID, manifestPath, outDir string) (map[string]string, map[string]string, error) {
	var manifest previz.Manifest
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, nil, err
	}
	guideAssets := map[string]string{}
	for _, shot := range manifest.Shots {
		clip := filepath.Join(outDir, shot.ID, shot.ID+".mp4")
		duration, err := assemble.ProbeMediaDuration(clip)
		if err != nil {
			return nil, nil, fmt.Errorf("previz clip %s: %w", shot.ID, err)
		}
		if diff := duration - shot.DurationSec; diff < -1.0/24.0-0.01 || diff > 1.0/24.0+0.01 {
			return nil, nil, fmt.Errorf("previz clip %s duration %.4fs differs from shot %.4fs", shot.ID, duration, shot.DurationSec)
		}
		providerRef := "previz:" + jobID + ":" + shot.GroupID
		asset, err := s.Assets.FindByProviderRef("film-previz", providerRef)
		if err != nil {
			return nil, nil, err
		}
		if asset == nil {
			asset, err = s.Assets.CreateFromFile(clip, port.CreateAssetOpts{Kind: "video", MimeType: "video/mp4", SourceProvider: "film-previz", SourceTaskID: jobID, ProviderRef: providerRef, Metadata: map[string]any{"episode_id": episodeID, "group_id": shot.GroupID, "duration_sec": duration}})
			if err != nil {
				return nil, nil, err
			}
		}
		if err := s.BindGroupGuideVideo(episodeID, shot.GroupID, asset.ID); err != nil {
			return nil, nil, err
		}
		guideAssets[shot.GroupID] = asset.ID
	}
	floorPlans := map[string]string{}
	for _, space := range manifest.Spaces {
		path := filepath.Join(outDir, "floor_plans", space.SpaceID+".png")
		if _, err := os.Stat(path); err != nil {
			continue
		}
		providerRef := "previz:" + jobID + ":space:" + space.SpaceID
		asset, err := s.Assets.FindByProviderRef("film-previz", providerRef)
		if err != nil {
			return nil, nil, err
		}
		if asset == nil {
			asset, err = s.Assets.CreateFromFile(path, port.CreateAssetOpts{Kind: "image", MimeType: "image/png", SourceProvider: "film-previz", SourceTaskID: jobID, ProviderRef: providerRef, Metadata: map[string]any{"episode_id": episodeID, "space_id": space.SpaceID}})
			if err != nil {
				return nil, nil, err
			}
		}
		floorPlans[space.SpaceID] = asset.ID
	}
	for _, shot := range manifest.Shots {
		planID := floorPlans[shot.SpaceID]
		frameAssets, err := s.ingestPrevizFrames(jobID, episodeID, shot.ID, shot.GroupID, filepath.Join(outDir, shot.ID, "frames"))
		if err != nil {
			return nil, nil, err
		}
		if planID == "" && len(frameAssets) == 0 {
			continue
		}
		row, err := s.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+shot.GroupID)
		if err != nil || row == nil {
			return nil, nil, fmt.Errorf("group %s lost while binding spatial references", shot.GroupID)
		}
		state := map[string]any{}
		for key, value := range row.State {
			state[key] = value
		}
		state["spatial_floor_plan_asset_ref"] = planID
		state["spatial_reference_asset_refs"] = frameAssets
		if _, err := s.Records.UpdateAggregate(port.AggShotGroup, row.ID, row.Status, state); err != nil {
			return nil, nil, err
		}
	}
	return guideAssets, floorPlans, nil
}

func asFloat(value any, fallback float64) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	default:
		return fallback
	}
}

func previzOutputsComplete(manifestPath, outputDir string) bool {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return false
	}
	var manifest previz.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return false
	}
	for _, shot := range manifest.Shots {
		if _, err := os.Stat(filepath.Join(outputDir, shot.ID, shot.ID+".mp4")); err != nil {
			return false
		}
	}
	for _, space := range manifest.Spaces {
		if _, err := os.Stat(filepath.Join(outputDir, "floor_plans", space.SpaceID+".png")); err != nil {
			return false
		}
	}
	return true
}

func (s *Service) ingestPrevizFrames(jobID, episodeID, shotID, groupID, dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".png") {
			files = append(files, entry.Name())
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	sort.Strings(files)
	picks := []string{files[0]}
	if len(files) > 2 {
		picks = append(picks, files[len(files)/2], files[len(files)-1])
	} else if len(files) == 2 {
		picks = append(picks, files[1])
	}
	out := make([]string, 0, len(picks))
	for _, name := range picks {
		path := filepath.Join(dir, name)
		providerRef := "previz:" + jobID + ":" + groupID + ":frame:" + name
		asset, err := s.Assets.FindByProviderRef("film-previz", providerRef)
		if err != nil {
			return nil, err
		}
		if asset == nil {
			asset, err = s.Assets.CreateFromFile(path, port.CreateAssetOpts{Kind: "image", MimeType: "image/png", SourceProvider: "film-previz", SourceTaskID: jobID, ProviderRef: providerRef, Metadata: map[string]any{"episode_id": episodeID, "group_id": groupID, "shot_id": shotID, "artifact_role": "spatial_reference"}})
			if err != nil {
				return nil, err
			}
		}
		out = append(out, asset.ID)
	}
	return out, nil
}
