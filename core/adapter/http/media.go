package httpapi

// media-phase endpoints: deterministic ShotGroup compile → typed omni
// submit → take ingest → human media acceptance → six-track EDL → immutable
// ffmpeg render → episode final review. Capability snapshots come only from
// the settings-owned verified catalog; clients never supply provider payloads.

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	genadapt "github.com/danmo-ai/danmo-film/core/adapter/gen"
	blenderpreviz "github.com/danmo-ai/danmo-film/core/adapter/previz/blender"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
	"github.com/danmo-ai/danmo-film/core/service/previz"
	"github.com/danmo-ai/danmo-film/core/service/productionpreviz"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func (a *App) registerMedia(r *gin.Engine) {
	g := r.Group("/api/productions/episode/:episode_id")
	g.POST("/media/compile", a.mediaCompileGroups)
	g.POST("/media/preview", a.mediaPreviewGroups)
	g.POST("/media/groups/:group_id/submit", a.mediaSubmitGroup)
	g.POST("/media/groups/:group_id/ingest", a.mediaIngestGroup)
	g.GET("/media/candidates", a.mediaCandidates)
	g.POST("/media/groups/:group_id/accept", a.mediaAcceptGroup)
	g.POST("/media/groups/:group_id/guide-video", a.mediaBindGuideVideo)
	g.POST("/media/groups/:group_id/review", a.mediaReviewGroup)
	g.POST("/preview-frames/generate", a.productionGeneratePreviewFrame)
	g.POST("/preview-frames/bind", a.productionBindPreviewFrame)
	g.POST("/animatic/render", a.productionRenderAnimatic)
	g.POST("/previz/manifest", a.productionPrevizManifest)
	g.POST("/previz/render", a.productionRenderPreviz)
	g.GET("/spaces", a.productionListSceneSpaces)
	g.PUT("/spaces/:location_id", a.productionUpsertSceneSpace)
}

// mediaCandidates is read-only: no compile, provider call or artifact writes.
func (a *App) mediaCandidates(c *gin.Context) {
	if !a.requireEpisodeEDL(c) {
		return
	}
	boards, err := a.productionService().GetGroupMediaBoard(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"groups": boards, "candidates": boards})
}

type mediaCompileBody struct {
	ModelProfile string `json:"model_profile"`
	Semantic     string `json:"generation_semantic"`
	StyleAnchor  string `json:"style_anchor"`
	Resolution   string `json:"resolution"`
	AspectRatio  string `json:"aspect_ratio"`
	OutputSize   string `json:"output_size"`
	AudioTracks  map[string]struct {
		AssetRef    string  `json:"asset_ref"`
		DurationSec float64 `json:"duration_sec"`
	} `json:"audio_tracks"`
}

// mediaOptions resolves the verified capability for the requested model from
// settings (never from the client) and wires ephemeral per-profile staging.
func (a *App) mediaOptions(body mediaCompileBody) (scriptparse.MediaCompileOptions, error) {
	opts := scriptparse.MediaCompileOptions{
		ModelProfile: strings.TrimSpace(body.ModelProfile),
		Semantic:     body.Semantic,
		StyleAnchor:  strings.TrimSpace(body.StyleAnchor),
		Resolution:   strings.TrimSpace(body.Resolution),
		AspectRatio:  strings.TrimSpace(body.AspectRatio),
		OutputSize:   strings.TrimSpace(body.OutputSize),
	}
	if opts.ModelProfile == "" || !strings.Contains(opts.ModelProfile, "/") {
		return opts, fmt.Errorf("model_profile must be profile_id/model_id")
	}
	a.mu.RLock()
	settings := a.Settings
	a.mu.RUnlock()
	capability, err := genadapt.OmniCapabilityFromSettings(settings, opts.ModelProfile)
	if err != nil {
		return opts, err
	}
	opts.Capability = capability
	if opts.OutputSize != "" && (opts.Resolution == "" || opts.AspectRatio == "") {
		resolution, aspect, err := capability.ResolutionForPixels(opts.OutputSize)
		if err != nil {
			return opts, err
		}
		if opts.Resolution == "" {
			opts.Resolution = resolution
		}
		if opts.AspectRatio == "" {
			opts.AspectRatio = aspect
		}
	}
	opts.AudioTracks = map[string]*port.OmniAudioTrack{}
	for gid, tr := range body.AudioTracks {
		opts.AudioTracks[gid] = &port.OmniAudioTrack{AssetRef: tr.AssetRef, DurationSec: tr.DurationSec}
	}
	root := a.generation()
	opts.StageRef = func(ctx context.Context, assetRef string) (string, error) {
		if !sqlite.IsFilmAssetID(assetRef) {
			return assetRef, nil
		}
		client := root
		if r, ok := root.(*genadapt.Router); ok {
			c, _, _, err := r.ResolveVideoModel(opts.ModelProfile)
			if err != nil {
				return "", err
			}
			client = c
		}
		return ingest.StageFilmAsset(ctx, client, a.Assets, assetRef)
	}
	return opts, nil
}

func (a *App) mediaCompileGroups(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body mediaCompileBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	opts, err := a.mediaOptions(body)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	views, err := a.productionService().CompileEpisodeGroups(c.Param("episode_id"), opts)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"groups": views})
}

func (a *App) mediaPreviewGroups(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body mediaCompileBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	opts, err := a.mediaOptions(body)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	previews, err := a.productionService().PreviewEpisodeGroups(c.Param("episode_id"), opts)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"groups": previews})
}

func (a *App) mediaSubmitGroup(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body mediaCompileBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	opts, err := a.mediaOptions(body)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	gen := a.generation()
	if gen == nil {
		fail(c, http.StatusNotImplemented, fmt.Errorf("generation provider not configured"))
		return
	}
	task, err := a.productionService().SubmitGroupJob(c.Request.Context(), c.Param("episode_id"), c.Param("group_id"), gen, opts)
	if err != nil {
		productionFail(c, err)
		return
	}
	job := a.recordGroupJob(c.Param("episode_id"), c.Param("group_id"), opts, task)
	c.JSON(http.StatusOK, withJobID(omniTaskEnvelope(task), job))
}

// recordGroupJob mirrors the submitted shot group into film_jobs so every
// async execution has one reconciler-owned state row. Group status/takes stay
// in production records; the job carries progress, retry and audit linkage.
func (a *App) recordGroupJob(episodeID, groupID string, opts scriptparse.MediaCompileOptions, task *port.OmniTask) *port.Job {
	if a.Records == nil || a.Jobs == nil || task == nil {
		return nil
	}
	row, err := a.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+groupID)
	if err != nil || row == nil {
		return nil
	}
	requestHash := fmt.Sprint(row.State["request_hash"])
	seriesID := row.SeriesID
	target := map[string]any{
		"group_id": groupID,
		"scene_id": fmt.Sprint(row.State["scene_id"]),
	}
	if opts.Resolution != "" {
		target["resolution"] = opts.Resolution
	}
	if opts.AspectRatio != "" {
		target["aspect_ratio"] = opts.AspectRatio
	}
	if shots := row.State["shot_ids"]; shots != nil {
		target["shot_ids"] = shots
	}
	job := a.newGroupJob(seriesID, episodeID, groupID, requestHash, opts.ModelProfile, target)
	if job != nil {
		_ = a.Jobs.SetProviderTask(job.ID, task.ID)
		if a.ModelCalls != nil {
			_ = a.ModelCalls.LinkJobByTaskID(task.ID, job.ID)
		}
	}
	return job
}

func (a *App) mediaIngestGroup(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	gen := a.generation()
	if gen == nil {
		fail(c, http.StatusNotImplemented, fmt.Errorf("generation provider not configured"))
		return
	}
	task, err := a.productionService().IngestGroupTake(c.Request.Context(), c.Param("episode_id"), c.Param("group_id"), gen, a.Assets)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, omniTaskEnvelope(task))
}

func (a *App) mediaAcceptGroup(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body struct {
		TakeID     string `json:"take_id"`
		ApprovedBy string `json:"approved_by"`
		Note       string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.TakeID) == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("take_id required; each group has exactly one accepted take"))
		return
	}
	if err := a.productionService().AcceptGroupMedia(c.Param("episode_id"), c.Param("group_id"), body.TakeID, body.ApprovedBy, body.Note); err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "accepted"})
}

// mediaReviewGroup runs the batch semantic review, at most one repair round,
// and B/C auto-adoption for one group. The review LLM must support images.
func (a *App) mediaReviewGroup(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body struct {
		mediaCompileBody
		ReviewModel string `json:"review_model"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	opts, err := a.mediaOptions(body.mediaCompileBody)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	result, err := a.productionService().ReviewAndSelectGroupMedia(c.Request.Context(), c.Param("episode_id"), c.Param("group_id"), a.llm(), a.generation(), opts, body.ReviewModel)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// mediaBindGuideVideo binds an uploaded Film video asset as the group's motion
// reference (e.g. a Blender blockout guiding blocking and pacing).
func (a *App) mediaBindGuideVideo(c *gin.Context) {
	var body struct {
		AssetID string `json:"asset_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(body.AssetID) == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("asset_id is required"))
		return
	}
	if err := a.productionService().BindGroupGuideVideo(c.Param("episode_id"), c.Param("group_id"), body.AssetID); err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"bound": true, "group_id": c.Param("group_id"), "asset_id": body.AssetID})
}

type previzManifestBody struct {
	mediaCompileBody
	GroupID string `json:"group_id,omitempty"`
	FPS     int    `json:"fps"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

// productionPrevizManifest exports the exact approved spatial shots for Blender.
// No image/video provider is called; the client may save the JSON directly.
func (a *App) productionPrevizManifest(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body previzManifestBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	opts, err := a.mediaOptions(body.mediaCompileBody)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if body.FPS == 0 {
		body.FPS = 24
	}
	if body.Width == 0 {
		body.Width = 1280
	}
	if body.Height == 0 {
		body.Height = 720
	}
	pipe, groups, err := a.productionService().PrevizInput(c.Param("episode_id"), opts.Capability)
	if err != nil {
		productionFail(c, err)
		return
	}
	if body.GroupID != "" {
		filtered := make([]scriptparse.ShotGroupPlan, 0, 1)
		for _, group := range groups {
			if group.GroupID == body.GroupID {
				filtered = append(filtered, group)
			}
		}
		if len(filtered) == 0 {
			productionFail(c, fmt.Errorf("shot group %s is not in the approved previz scope", body.GroupID))
			return
		}
		groups = filtered
	}
	manifest, err := previz.Build(pipe, groups, body.FPS, body.Width, body.Height)
	if err != nil {
		productionFail(c, err)
		return
	}
	if err := previz.Validate(manifest); err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, manifest)
}

func (a *App) productionListSceneSpaces(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	spaces, err := a.productionService().SceneSpaces(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"spaces": spaces, "schema_version": scriptparse.SpatialSchemaVersion})
}

func (a *App) productionUpsertSceneSpace(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var space scriptparse.SceneSpace
	if err := c.ShouldBindJSON(&space); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := a.productionService().UpsertSceneSpace(c.Param("episode_id"), c.Param("location_id"), space); err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"saved": true, "space_id": space.SpaceID, "location_id": space.LocationID})
}

// productionRenderPreviz starts a local Blender job: render → ffprobe → Film
// assets → guide binding. It never invokes an AI image/video provider.
func (a *App) productionRenderPreviz(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body previzManifestBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	opts, err := a.mediaOptions(body.mediaCompileBody)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	service := &productionpreviz.Service{ProductionService: a.productionService()}
	runner := blenderpreviz.Runner{ScriptPath: "scripts/spatial_previz.py"}
	job, err := service.StartPrevizJob(c.Request.Context(), c.Param("episode_id"), productionpreviz.PrevizJobOptions{
		ModelProfile: opts.ModelProfile, Capability: opts.Capability, FPS: body.FPS, Width: body.Width, Height: body.Height, GroupID: body.GroupID,
	}, runner)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"job_id": job.ID, "status": job.Status})
}
