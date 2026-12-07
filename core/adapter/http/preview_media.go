package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	genadapt "github.com/danmo-ai/danmo-film/core/adapter/gen"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// Preview frames are preview artifacts, not implicit video first frames. The
// returned asset must be explicitly bound in ShotExecutionIR before compilation.
func (a *App) productionGeneratePreviewFrame(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body struct {
		ShotID       string   `json:"shot_id"`
		ModelProfile string   `json:"model_profile"`
		Size         string   `json:"size"`
		Count        int      `json:"count"`
		References   []string `json:"reference_asset_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.ShotID) == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("shot_id required"))
		return
	}
	plan, err := a.productionService().PreviewFramePlan(c.Param("episode_id"), body.ShotID)
	if err != nil {
		productionFail(c, err)
		return
	}
	if body.Count > 0 {
		plan.Count = body.Count
	}
	refs := body.References
	if len(refs) == 0 {
		refs = plan.References
	}
	gen := a.generation()
	req := map[string]any{"model": body.ModelProfile, "prompt": plan.Prompt, "size": body.Size, "n": plan.Count,
		"mode": "t2i", "metadata": map[string]any{"long_video_episode_id": c.Param("episode_id"), "long_video_shot_id": body.ShotID, "artifact_kind": "preview_frame"}}
	client := gen
	if router, ok := gen.(*genadapt.Router); ok {
		resolved, _, _, resolveErr := router.ResolveImageModel(body.ModelProfile)
		if resolveErr != nil {
			fail(c, http.StatusBadRequest, resolveErr)
			return
		}
		client = resolved
	}
	staged := make([]string, 0, len(refs))
	for _, ref := range refs {
		value, stageErr := ingest.StageFilmAsset(c.Request.Context(), client, a.Assets, ref)
		if stageErr != nil {
			fail(c, http.StatusBadGateway, stageErr)
			return
		}
		staged = append(staged, value)
	}
	if len(staged) > 0 {
		req["mode"] = "i2i"
		req["reference_images"] = staged
		// Keep Film ids for model-log previews; staged provider ids are not
		// resolvable by /api/assets.
		req["film_reference_asset_ids"] = refs
	}
	job := a.newGenerationJob(port.JobKindImage, "preview_frame", req)
	started := time.Now()
	out, err := gen.CreateImage(c.Request.Context(), req)
	a.recordMediaCall(job, "image", req, out, gen, time.Since(started), err)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, withJobID(out, job))
}

func (a *App) productionRenderAnimatic(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	result, err := a.productionService().GenerateAnimatic(c.Param("episode_id"), a.Assets)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *App) productionBindPreviewFrame(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body scriptparse.PreviewFrameBinding
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	snap, err := a.productionService().BindPreviewFrame(c.Param("episode_id"), body)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, snap)
}
