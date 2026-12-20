package httpapi

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/domain/activity"
	"github.com/danmo-ai/danmo-film/core/runtimepaths"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// production authority endpoints. The engine pipeline is never accepted
// from the client: every mutation loads the hash-verified file snapshot.
func (a *App) productionService() *scriptparse.ProductionService {
	svc := scriptparse.NewProductionService(runtimepaths.WorkspaceDir(), a.Records, a.Episodes, a.Series, a.loggedLLM("", "production"), a.ModelCalls)
	// The HTTP application owns the Film asset store. Keep this wiring local to
	// the factory so every production route, including media candidates, uses it.
	svc.Assets = a.Assets
	svc.Jobs = a.Jobs
	return svc
}

func (a *App) registerProductions(r *gin.Engine) {
	g := r.Group("/api/productions")
	g.POST("/start", a.productionStart)
	g.GET("/episode/:episode_id", a.productionGet)
	g.POST("/episode/:episode_id/blueprint/run", a.productionRunBlueprint)
	g.POST("/episode/:episode_id/reparse", a.productionReparse)
	g.POST("/episode/:episode_id/project", a.productionSyncProjection)
	g.POST("/episode/:episode_id/revalidate", a.productionRevalidate)
	g.GET("/episode/:episode_id/blueprint/review", a.productionBlueprintReview)
	g.POST("/episode/:episode_id/blueprint/approve", a.productionApproveBlueprint)
	g.POST("/episode/:episode_id/shots/:shot_id/edit", a.productionEditShot)
	g.POST("/episode/:episode_id/references", a.productionBindReference)
	g.POST("/episode/:episode_id/entity-inputs", a.productionBindEntityInput)
	g.GET("/voices", a.productionVoices)
	g.GET("/voice-presets", a.productionVoicePresets)
	g.GET("/visual-styles", a.productionVisualStyles)
	g.POST("/episode/:episode_id/voices/bind", a.productionBindVoice)
	g.POST("/episode/:episode_id/dialogue-audio/generate", a.productionGenerateDialogueAudio)
	g.POST("/episode/:episode_id/music-bed", a.productionBindMusicBed)
	g.POST("/episode/:episode_id/locked-revision", a.productionLockedRevision)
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
	if a.Records == nil || a.Episodes == nil || a.Series == nil || a.Assets == nil {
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
	if a.Records == nil || a.Episodes == nil || a.Series == nil {
		fail(c, http.StatusNotImplemented, fmt.Errorf("stores unavailable"))
		return false
	}
	return true
}

func productionFail(c *gin.Context, err error) {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "conflict"), strings.Contains(msg, "tampered"), strings.Contains(msg, "mismatch"),
		strings.Contains(msg, "different lock"), strings.Contains(msg, "locked_revision"):
		fail(c, http.StatusConflict, err)
	case strings.Contains(msg, "not found"), strings.Contains(msg, "no production"), strings.Contains(msg, "no compiled edl"):
		fail(c, http.StatusNotFound, err)
	default:
		fail(c, httpStatus(err), err)
	}
}

type productionRunBody struct {
	Model             string                  `json:"model"`
	Locale            string                  `json:"locale"`
	OnlySceneIDs      []string                `json:"only_scene_ids"`
	TargetDurationSec float64                 `json:"target_duration_sec"`
	PreferredShotSec  float64                 `json:"preferred_shot_sec"`
	DirectorProfileID string                  `json:"director_profile_id"`
	SceneHints        []scriptparse.SceneHint `json:"scene_hints"`
	MaxShotSec        float64                 `json:"max_shot_sec"`
	Instruction       string                  `json:"instruction"`
	ReviewOnly        bool                    `json:"review_only"`
}

func (b productionRunBody) options(c *gin.Context) scriptparse.ProductionRunOptions {
	return scriptparse.ProductionRunOptions{
		Model: b.Model, Locale: localeFrom(c, b.Locale), OnlySceneIDs: b.OnlySceneIDs,
		TargetDurationSec: b.TargetDurationSec, PreferredShotSec: b.PreferredShotSec, MaxShotSec: b.MaxShotSec,
		DirectorProfileID: b.DirectorProfileID, SceneHints: b.SceneHints,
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

// productionSyncProjection repairs the workbench projection from the
// authoritative engine pipeline (e.g. after a job finished while the client was
// gone). Idempotent and read-only with respect to story content.
func (a *App) productionSyncProjection(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	if err := a.productionService().SyncEpisodeProjection(c.Param("episode_id")); err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"synced": true, "episode_id": c.Param("episode_id")})
}

// productionRevalidate re-runs deterministic checks (no LLM) and rebinds the
// review hashes, so a stale finding that a later fix already resolved does not
// demand another repair round before the human can confirm.
func (a *App) productionRevalidate(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	snap, err := a.productionService().RevalidateProduction(c.Param("episode_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	a.syncWorkbenchProjection(c, c.Param("episode_id"))
	c.JSON(http.StatusOK, snap)
}

func (a *App) productionReparse(c *gin.Context) {
	if !a.requireProductionDeps(c) || !a.requireLLM(c) {
		return
	}
	var body struct {
		PreserveScript     bool                    `json:"preserve_script"`
		PreserveCharacters bool                    `json:"preserve_characters"`
		PreserveScenes     bool                    `json:"preserve_scenes"`
		PreserveProps      bool                    `json:"preserve_props"`
		ScriptText         string                  `json:"script_text"`
		Model              string                  `json:"model"`
		Locale             string                  `json:"locale"`
		TargetDurationSec  float64                 `json:"target_duration_sec"`
		PreferredShotSec   float64                 `json:"preferred_shot_sec"`
		DirectorProfileID  string                  `json:"director_profile_id"`
		SceneHints         []scriptparse.SceneHint `json:"scene_hints"`
		MaxShotSec         float64                 `json:"max_shot_sec"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	episodeID := c.Param("episode_id")
	// The reparse is a persisted multi-step job, not a synchronous HTTP call:
	// the client gets the task id at once and follows the steps through it.
	job, err := a.productionService().StartBlueprintJob(c.Request.Context(), episodeID, scriptparse.ProductionRunOptions{
		Reparse:        true,
		PreserveScript: body.PreserveScript, PreserveCharacters: body.PreserveCharacters,
		PreserveScenes: body.PreserveScenes, PreserveProps: body.PreserveProps,
		ScriptText: body.ScriptText, Model: body.Model, Locale: localeFrom(c, body.Locale),
		TargetDurationSec: body.TargetDurationSec, PreferredShotSec: body.PreferredShotSec, MaxShotSec: body.MaxShotSec,
		DirectorProfileID: body.DirectorProfileID, SceneHints: body.SceneHints,
	})
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"job_id": job.ID, "status": job.Status, "episode_id": episodeID})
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
	recorder := activity.NewRecorder(a.Activity, episodeID)
	// The persistent job is created by the production service; attaching another
	// job here would produce a duplicate task row for the same run.
	recorder.Started(body.Title, body.TargetDurationSec)
	// Manual workbench script: preprocess and lock it before the blueprint run.
	// AdoptWorkbenchPipeline is idempotent for unchanged text and rejects a
	// changed cut on produced episodes (locked_revision only).
	if strings.TrimSpace(body.ScriptText) != "" {
		pipe, err := scriptparse.Preprocess(body.ScriptText, body.Title)
		if err != nil {
			recorder.Failed(err.Error())
			fail(c, http.StatusBadRequest, err)
			return
		}
		pipe.Locale = scriptparse.NormalizeLocale(localeFrom(c, body.Locale))
		if err := a.productionService().AdoptWorkbenchPipeline(episodeID, pipe); err != nil {
			recorder.Failed(err.Error())
			productionFail(c, err)
			return
		}
	}
	job, err := a.productionService().StartBlueprintJob(c.Request.Context(), episodeID, body.options(c))
	if err != nil {
		recorder.Failed(err.Error())
		productionFail(c, err)
		return
	}
	// The run continues after this response; the client follows the task id.
	c.JSON(http.StatusAccepted, gin.H{"job_id": job.ID, "status": job.Status, "episode_id": episodeID})
}

// syncWorkbenchProjection mirrors the authoritative engine pipeline into the
// episode state so the workbench tabs and task center read the same projection
// the novel path produces. Failures fail loud; the blueprint itself is intact.
func (a *App) syncWorkbenchProjection(c *gin.Context, episodeID string) {
	pipe, err := a.productionService().LoadEnginePipeline(episodeID)
	if err != nil {
		productionFail(c, err)
		return
	}
	if err := a.syncEpisodeProjection(episodeID, pipe); err != nil {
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
	// Auto-compile the newly approved cut so the storyboard never shows groups
	// from a previous cut. Deterministic and idempotent; a failure must not undo
	// the approval (the manual recompile action stays available).
	a.autoCompileApprovedGroups(c.Param("episode_id"))
	c.JSON(http.StatusOK, snap)
}

// autoCompileApprovedGroups resolves the same model profile/capability the
// media endpoints use and compiles the episode's groups. Errors are logged, not
// returned: approval is already committed.
func (a *App) autoCompileApprovedGroups(episodeID string) {
	profile := a.productionService().MediaModelProfile(episodeID)
	if profile == "" {
		profile = config.DefaultGenerationModelID(a.Settings)
	}
	if profile == "" {
		log.Printf("auto-compile %s: no media model profile configured; skipped", episodeID)
		return
	}
	opts, err := a.mediaOptions(mediaCompileBody{ModelProfile: profile})
	if err != nil {
		log.Printf("auto-compile %s: %v", episodeID, err)
		return
	}
	if _, err := a.productionService().CompileEpisodeGroups(episodeID, opts); err != nil {
		log.Printf("auto-compile %s: %v", episodeID, err)
	}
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

func (a *App) productionBindEntityInput(c *gin.Context) {
	if !a.requireProductionDeps(c) {
		return
	}
	var body struct {
		EntityKind  string `json:"entity_kind"`
		EntityID    string `json:"entity_id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		LookID      string `json:"look_id"`
		AssetID     string `json:"asset_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ref, err := a.productionService().BindEntityInput(c.Param("episode_id"), body.EntityKind, body.EntityID, body.Name, body.Description, body.LookID, body.AssetID, "image", map[string]string{"prop": "entity", "location": "location"}[body.EntityKind])
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"binding": ref})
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
	}
	env, err := a.productionService().LoadArtifact(ref)
	if err != nil {
		productionFail(c, err)
		return
	}
	raw, _ := json.Marshal(env)
	c.Data(http.StatusOK, "application/json", raw)
}

// productionLockedRevision rebinds a produced episode to its new active lock
// version and returns the immutable impact report. The old production bytes
// are never deleted; only affected aggregates are invalidated.
func (a *App) productionLockedRevision(c *gin.Context) {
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
	result, err := a.productionService().CreateLockedRevision(c.Param("episode_id"), ref, body.ApprovedBy, body.Note)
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

// productionRunTimeout covers a full blueprint run: the story bundle, two
// direction passes, independent reviews and the auto-repair loop. The previous
// 6-minute ceiling aborted real runs mid-pipeline and discarded all of it.
const productionRunTimeout = 20 * time.Minute
