package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/runtimepaths"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// v4 production authority endpoints. The engine pipeline is never accepted
// from the client: every mutation loads the hash-verified file snapshot.
func (a *App) productionService() *scriptparse.ProductionService {
	svc := scriptparse.NewProductionService(runtimepaths.WorkspaceDir(), a.V4, a.Projects, a.Series, a.llm(), a.ModelCalls)
	// The HTTP application owns the Film asset store. Keep this wiring local to
	// the factory so every production route, including media candidates, uses it.
	svc.Assets = a.Assets
	return svc
}

func (a *App) registerProductions(r *gin.Engine) {
	g := r.Group("/api/productions")
	g.POST("/start", a.productionStart)
	g.GET("/episode/:episode_id", a.productionGet)
	g.POST("/episode/:episode_id/blueprint/run", a.productionRunBlueprint)
	g.GET("/episode/:episode_id/blueprint/review", a.productionBlueprintReview)
	g.POST("/episode/:episode_id/blueprint/approve", a.productionApproveBlueprint)
	g.POST("/episode/:episode_id/shots/:shot_id/edit", a.productionEditShot)
	g.POST("/episode/:episode_id/references", a.productionBindReference)
	g.GET("/voices", a.productionVoices)
	g.POST("/episode/:episode_id/voices/bind", a.productionBindVoice)
	g.POST("/episode/:episode_id/dialogue-audio/generate", a.productionGenerateDialogueAudio)
	g.POST("/episode/:episode_id/music-bed", a.productionBindMusicBed)
	g.POST("/episode/:episode_id/locked-vnext", a.productionLockedVNext)
	g.GET("/episode/:episode_id/impact-report", a.productionImpactReport)
	g.GET("/episode/:episode_id/artifact-inventory", a.productionArtifactInventory)
	g.POST("/episode/:episode_id/repair/run", a.productionIncrementalRepair)
	// GET /edl is the timeline read model, not a legacy bare-EDL endpoint.
	g.GET("/episode/:episode_id/edl", a.episodeEDLGet)
	g.GET("/episode/:episode_id/edl/status", a.episodeEDLStatus)
	g.POST("/episode/:episode_id/edl/compile", a.episodeEDLCompile)
	g.POST("/episode/:episode_id/edl/save", a.episodeEDLSave)
	g.POST("/episode/:episode_id/edl/render", a.episodeEDLRender)
	g.POST("/episode/:episode_id/edl/review", a.episodeEDLReview)
	// Preserve the original delivery API while the EDL endpoints use their
	// explicit names. Both aliases delegate to the same service handlers.
	g.POST("/episode/:episode_id/render", a.episodeEDLRender)
	g.POST("/episode/:episode_id/final-review", a.episodeEDLReview)
	g.GET("/artifacts", a.productionLoadArtifact)
}

func (a *App) requireEpisodeEDL(c *gin.Context) bool {
	if a.V4 == nil || a.Projects == nil || a.Series == nil || a.Assets == nil {
		fail(c, http.StatusNotImplemented, fmt.Errorf("EDL stores unavailable"))
		return false
	}
	return true
}

func (a *App) episodeEDLGet(c *gin.Context) {
	if !a.requireEpisodeEDL(c) {
		return
	}
	status, err := a.productionService().GetEpisodeTimelineStatus(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func (a *App) episodeEDLStatus(c *gin.Context) {
	if !a.requireEpisodeEDL(c) {
		return
	}
	status, err := a.productionService().GetEpisodeTimelineStatus(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func (a *App) episodeEDLCompile(c *gin.Context) {
	if !a.requireEpisodeEDL(c) {
		return
	}
	var body struct {
		scriptparse.EDLCompileOptions
		ReplaceConfirmed bool `json:"replace_confirmed"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	svc := a.productionService()
	existing, timelineErr := svc.GetEpisodeTimeline(c.Param("episode_id"))
	if timelineErr == nil && existing != nil && !body.ReplaceConfirmed {
		fail(c, http.StatusConflict, fmt.Errorf("timeline already exists: explicit reimport confirmation required"))
		return
	}
	if timelineErr != nil && !strings.Contains(strings.ToLower(timelineErr.Error()), "no compiled edl") &&
		!strings.Contains(strings.ToLower(timelineErr.Error()), "no production") {
		productionFail(c, timelineErr)
		return
	}
	_, err := svc.CompileEpisodeEDL(c.Param("episode_id"), body.EDLCompileOptions)
	if err != nil {
		productionFail(c, err)
		return
	}
	status, err := svc.GetEpisodeTimelineStatus(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func (a *App) episodeEDLSave(c *gin.Context) {
	if !a.requireEpisodeEDL(c) {
		return
	}
	var body scriptparse.EpisodeTimelineEdit
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	view, err := a.productionService().EditEpisodeTimeline(c.Param("episode_id"), body, a.Assets)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, view)
}

func (a *App) episodeEDLRender(c *gin.Context) {
	if !a.requireEpisodeEDL(c) {
		return
	}
	view, err := a.productionService().RenderEpisode(c.Param("episode_id"), a.Assets)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, view)
}

func (a *App) episodeEDLReview(c *gin.Context) {
	if !a.requireEpisodeEDL(c) {
		return
	}
	var body struct {
		ApprovedBy string `json:"approved_by"`
		Note       string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	snapshot, err := a.productionService().FinalReviewEpisode(c.Param("episode_id"), body.ApprovedBy, body.Note)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, snapshot)
}

func (a *App) requireProductionDeps(c *gin.Context) bool {
	if a.V4 == nil || a.Projects == nil || a.Series == nil {
		fail(c, http.StatusNotImplemented, fmt.Errorf("v4 stores unavailable"))
		return false
	}
	return true
}

func productionFail(c *gin.Context, err error) {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "conflict"), strings.Contains(msg, "tampered"), strings.Contains(msg, "mismatch"),
		strings.Contains(msg, "different lock"), strings.Contains(msg, "locked_vnext"):
		fail(c, http.StatusConflict, err)
	case strings.Contains(msg, "not found"), strings.Contains(msg, "no production"), strings.Contains(msg, "no compiled edl"):
		fail(c, http.StatusNotFound, err)
	default:
		fail(c, httpStatus(err), err)
	}
}

type productionRunBody struct {
	Model             string   `json:"model"`
	Locale            string   `json:"locale"`
	OnlySceneIDs      []string `json:"only_scene_ids"`
	TargetDurationSec float64  `json:"target_duration_sec"`
	PreferredShotSec  float64  `json:"preferred_shot_sec"`
	MaxShotSec        float64  `json:"max_shot_sec"`
	Instruction       string   `json:"instruction"`
	ReviewOnly        bool     `json:"review_only"`
}

func (b productionRunBody) options(c *gin.Context) scriptparse.ProductionRunOptions {
	return scriptparse.ProductionRunOptions{
		Model: b.Model, Locale: localeFrom(c, b.Locale), OnlySceneIDs: b.OnlySceneIDs,
		TargetDurationSec: b.TargetDurationSec, PreferredShotSec: b.PreferredShotSec, MaxShotSec: b.MaxShotSec,
		Instruction: b.Instruction, ReviewOnly: b.ReviewOnly,
	}
}

func (a *App) productionStart(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body struct {
		EpisodeID string `json:"episode_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.EpisodeID) == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("episode_id required"))
		return
	}
	snap, err := a.productionService().StartProduction(body.EpisodeID)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, snap)
}

func (a *App) productionGet(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	snap, err := a.productionService().GetProduction(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, snap)
}

func (a *App) productionRunBlueprint(c *gin.Context) {
	if !a.requireProductionDeps(c) || !a.requireLLM(c) {
		return
	}
	var body struct {
		productionRunBody
		ScriptText string `json:"script_text"`
		Title      string `json:"title"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	episodeID := c.Param("episode_id")
	// Manual workbench script: preprocess and lock it before the blueprint run.
	// AdoptWorkbenchPipeline is idempotent for unchanged text and rejects a
	// changed cut on produced episodes (locked_vnext only).
	if strings.TrimSpace(body.ScriptText) != "" {
		pipe, err := scriptparse.Preprocess(body.ScriptText, body.Title)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		pipe.Locale = scriptparse.NormalizeLocale(localeFrom(c, body.Locale))
		if err := a.productionService().AdoptWorkbenchPipeline(episodeID, pipe); err != nil {
			productionFail(c, err)
			return
		}
	}
	snap, err := a.productionService().RunProductionBlueprint(c.Request.Context(), episodeID, body.options(c))
	if err != nil {
		productionFail(c, err)
		return
	}
	a.syncWorkbenchProjection(c, episodeID)
	c.JSON(http.StatusOK, snap)
}

// syncWorkbenchProjection mirrors the authoritative engine pipeline into the
// project state so the workbench tabs and task center read the same projection
// the novel path produces. Failures fail loud; the blueprint itself is intact.
func (a *App) syncWorkbenchProjection(c *gin.Context, episodeID string) {
	pipe, err := a.productionService().LoadEnginePipeline(episodeID)
	if err != nil {
		productionFail(c, err)
		return
	}
	if _, err := a.saveProjectPipeline(episodeID, pipe); err != nil {
		productionFail(c, err)
	}
}

func (a *App) productionBlueprintReview(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	packet, err := a.productionService().ProductionReviewPacket(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, packet)
}

func (a *App) productionApproveBlueprint(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body struct {
		Version    string `json:"version"`
		Hash       string `json:"hash"`
		ApprovedBy string `json:"approved_by"`
		Note       string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	snap, err := a.productionService().ApproveProductionBlueprint(c.Param("episode_id"), body.Version, body.Hash, body.ApprovedBy, body.Note)
	if err != nil {
		productionFail(c, err)
		return
	}
	a.syncWorkbenchProjection(c, c.Param("episode_id"))
	c.JSON(http.StatusOK, snap)
}

// Media work starts only after the hash-bound blueprint confirmation above.
// Direction/scene revisions use the same endpoint with scoped options and
// finish with independent revalidation, never a separate manual story gate.
func (a *App) productionEditShot(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var edit scriptparse.ShotProductionEdit
	if err := c.ShouldBindJSON(&edit); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	snap, err := a.productionService().EditShot(c.Param("episode_id"), c.Param("shot_id"), edit)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, snap)
}

func (a *App) productionBindReference(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body struct {
		EntityKind string `json:"entity_kind"`
		EntityID   string `json:"entity_id"`
		AssetID    string `json:"asset_id"`
		AssetKind  string `json:"asset_kind"`
		Role       string `json:"role"`
		Note       string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ref, err := a.productionService().BindReferenceAsset(c.Param("episode_id"), body.EntityKind, body.EntityID, body.AssetID, body.AssetKind, body.Role, body.Note)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"reference": ref})
}

// productionLoadArtifact reads one hash-verified body by exact ref. Clients
// never guess paths; SQLite indexes provide the refs.
func (a *App) productionLoadArtifact(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	ref := artifacts.Ref{
		Kind: c.Query("kind"), SeriesID: c.Query("series_id"), ArtifactID: c.Query("artifact_id"),
		Version: c.Query("version"), Hash: c.Query("hash"),
	}
	env, err := a.productionService().LoadArtifact(ref)
	if err != nil {
		productionFail(c, err)
		return
	}
	raw, _ := json.Marshal(env)
	c.Data(http.StatusOK, "application/json", raw)
}

// productionLockedVNext rebinds a produced episode to its new active lock
// version and returns the immutable impact report. The old production bytes
// are never deleted; only affected aggregates are invalidated.
func (a *App) productionLockedVNext(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body struct {
		LockRef    map[string]any `json:"lock_ref"`
		ApprovedBy string         `json:"approved_by"`
		Note       string         `json:"note"`
	}
	_ = c.ShouldBindJSON(&body)
	ref := artifacts.Ref{}
	if body.LockRef != nil {
		raw, _ := json.Marshal(body.LockRef)
		if err := json.Unmarshal(raw, &ref); err != nil {
			fail(c, http.StatusBadRequest, fmt.Errorf("invalid lock_ref: %w", err))
			return
		}
	}
	result, err := a.productionService().CreateLockedVNext(c.Param("episode_id"), ref, body.ApprovedBy, body.Note)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// productionArtifactInventory lists every immutable stage artifact of one
// episode (story/scene/entity/shot/group/media/delivery) with version, hash,
// typed ref and approvals so the workbench can display the full archive.
func (a *App) productionArtifactInventory(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	inventory, err := a.productionService().ArtifactInventory(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, inventory)
}

func (a *App) productionImpactReport(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	report, ref, err := a.productionService().GetImpactReport(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"impact_ref": ref, "impact": report})
}

// productionIncrementalRepair reruns only the impact report's rerun scenes.
// Unchanged scenes keep carried-forward facts/shots; media reuse is hash-bound.
func (a *App) productionIncrementalRepair(c *gin.Context) {
	if !a.requireProductionDeps(c) || !a.requireLLM(c) {
		return
	}
	var body productionRunBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	snap, err := a.productionService().RunIncrementalRepair(c.Request.Context(), c.Param("episode_id"), body.options(c))
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, snap)
}
