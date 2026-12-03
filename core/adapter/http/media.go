package httpapi

// v4 media-phase endpoints: deterministic ShotGroup compile → typed omni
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
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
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
	g.POST("/media/groups/:group_id/review", a.mediaReviewGroup)
	g.POST("/preview-frames/generate", a.productionGeneratePreviewFrame)
	g.POST("/preview-frames/bind", a.productionBindPreviewFrame)
	g.POST("/animatic/render", a.productionRenderAnimatic)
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
	AudioTracks  map[string]struct {
		AssetRef    string  `json:"asset_ref"`
		DurationSec float64 `json:"duration_sec"`
	} `json:"audio_tracks"`
}

// mediaOptions resolves the verified capability for the requested model from
// settings (never from the client) and wires ephemeral per-profile staging.
func (a *App) mediaOptions(body mediaCompileBody) (scriptparse.MediaCompileOptions, error) {
	opts := scriptparse.MediaCompileOptions{ModelProfile: strings.TrimSpace(body.ModelProfile), Semantic: body.Semantic}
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
	c.JSON(http.StatusOK, omniTaskEnvelope(task))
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
