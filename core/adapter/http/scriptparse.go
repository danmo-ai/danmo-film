package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/domain/activity"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/runtimepaths"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

func (a *App) registerScriptParse(r *gin.Engine) {
	// Multi-stage two-phase pipeline; R0-R7 is intentionally unsupported.
	r.POST("/api/script-parse/versions", a.scriptParseVersion)
	r.POST("/api/script-parse/preview", a.scriptParsePreview)
	r.POST("/api/script-parse/process", a.scriptParseProcess)
	r.POST("/api/script-parse/process/stream", a.scriptParseProcessStream)
	r.GET("/api/script-parse/pipeline", a.scriptParseGetPipeline)
	r.POST("/api/script-parse/rerun/:stage", a.scriptParseRerun)
	r.POST("/api/script-parse/repair-request-preview", a.scriptParseRepairRequestPreview)
	r.POST("/api/script-parse/repair-preview", a.scriptParseRepairPreview)
	r.POST("/api/script-parse/apply-patches", a.scriptParseApplyPatches)
	r.POST("/api/script-parse/shots/:shot_id/edit", a.scriptParseEditShot)
}

func (a *App) requireLLM(c *gin.Context) bool {
	llm := a.llm()
	if llm == nil || !llm.Available() {
		c.JSON(503, gin.H{"detail": "LLM provider not configured. Set FILM_LLM_BASE_URL / FILM_LLM_MODEL (or ~/.danmo-film/config/settings.json)."})
		return false
	}
	return true
}

func httpStatus(err error) int {
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "not configured") || strings.Contains(msg, "not installed") {
		return 503
	}
	if strings.Contains(msg, "too short") || strings.Contains(msg, "invalid") || strings.Contains(msg, "required") || strings.Contains(msg, "validation") || strings.Contains(msg, "not approved") || strings.Contains(msg, "gate") {
		return 400
	}
	return 500
}

type processBody struct {
	ScriptText         string                        `json:"script_text"`
	Title              string                        `json:"title"`
	Locale             string                        `json:"locale"`
	Model              string                        `json:"model"`
	LongVideoProjectID string                        `json:"long_video_project_id"`
	Existing           *scriptparse.ScriptPipeline   `json:"existing_pipeline"`
	ExistingRoster     *scriptparse.ExistingRoster   `json:"existing_roster"`
	ContinuityBridge   *scriptparse.ContinuityBridge `json:"continuity_bridge"`
	TargetDurationSec  float64                       `json:"target_duration_sec"`
	SegmentDurationSec float64                       `json:"segment_duration_sec"`
	MaxClipSec         float64                       `json:"max_clip_sec"`
	OnlySceneIDs       []string                      `json:"only_scene_ids"`
	OnlyShotIDs        []string                      `json:"only_shot_ids"`
	RerunStage         string                        `json:"rerun_stage"`
	Instruction        string                        `json:"instruction"`
}

type approveBody struct {
	ProjectID   string `json:"project_id"`
	RepairRunID string `json:"repair_run_id,omitempty"`
}

func pipelineArtifacts() *scriptparse.FileArtifactStore {
	return scriptparse.NewFileArtifactStore(runtimepaths.WorkspaceDir())
}

func persistPipelineReview(pipe *scriptparse.ScriptPipeline, stage string) error {
	return scriptparse.PersistReviewDecision(pipe, pipelineArtifacts(), stage, map[string]any{"action": "review", "stage": stage})
}

// loadProjectPipeline binds project selection to the newest hash-verified file
// snapshot. Client JSON is intentionally never a pipeline authority here.
func (a *App) loadProjectPipeline(projectID string) (*scriptparse.ScriptPipeline, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("project_id required")
	}
	if a.Projects == nil {
		return nil, fmt.Errorf("project store required")
	}
	project, err := a.Projects.Get(projectID)
	if err != nil || project == nil {
		return nil, fmt.Errorf("long video project not found")
	}
	raw, _ := json.Marshal(project.State["script_pipeline"])
	var identity scriptparse.ScriptPipeline
	if err := json.Unmarshal(raw, &identity); err != nil {
		return nil, fmt.Errorf("invalid saved script pipeline identity")
	}
	return pipelineArtifacts().LoadLatestPipeline(identity.ScriptID, identity.VersionID)
}

func (a *App) saveProjectPipeline(projectID string, pipe *scriptparse.ScriptPipeline) (*port.ProjectDetail, error) {
	if strings.TrimSpace(projectID) == "" || a.Projects == nil {
		return nil, fmt.Errorf("project_id required")
	}
	project, err := a.Projects.Get(projectID)
	if err != nil || project == nil {
		return nil, fmt.Errorf("long video project not found")
	}
	project.State["script_pipeline"] = pipe
	// The blueprint hands shots to the storyboard timeline. Persist the
	// projection so the workbench, API clients and other tabs see the same
	// episodes without requiring a client round-trip; existing media refs are
	// preserved.
	if pipe != nil && pipe.Workflow.FactsApproved && len(pipe.ShotList) > 0 {
		project.State["shots"] = mergeProjectShots(project.State["shots"], scriptparse.ShotsFromPipeline(pipe))
	}
	// The engine file is the authoritative roster projection. Link series masters
	// or create episode-owned entities on the server, never via a racing client.
	if pipe != nil && pipe.EntityRegistry != nil {
		var seriesState map[string]any
		if a.Series != nil {
			if series, getErr := a.Series.Get(asStringState(project.State["series_id"])); getErr != nil {
				return nil, getErr
			} else if series != nil {
				seriesState = series.State
			}
		}
		attach := scriptparse.AttachRosterToEpisode(pipe, project.State, seriesState)
		project.State["characters"] = attach.Characters
		project.State["scenes"] = attach.Scenes
		project.State["cast"] = attach.Cast
		project.State["scene_cast"] = attach.SceneCast
		project.State["character_links"] = attach.CharacterLinks
		project.State["scene_links"] = attach.SceneLinks
	}
	title := project.Title
	updated, err := a.Projects.Update(projectID, &title, project.State)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, fmt.Errorf("long video project not found")
	}
	// Bind the workbench authority into the v4 production aggregates so the
	// media phase consumes exactly this pipeline's blueprint lock. The service
	// rejects a changed script cut on produced episodes (locked_vnext only).
	if a.V4 != nil && a.Series != nil && strings.TrimSpace(asStringState(project.State["series_id"])) != "" {
		if err := a.productionService().AdoptWorkbenchPipeline(projectID, pipe); err != nil {
			return nil, err
		}
	}
	return updated, nil
}

// syncProjectProjection mirrors the authoritative pipeline into the project
// state without re-adopting the script lock. Used after blueprint run/approve,
// where the lock (novel or manual) already exists and must not be rebound.
func (a *App) syncProjectProjection(projectID string, pipe *scriptparse.ScriptPipeline) error {
	if strings.TrimSpace(projectID) == "" || a.Projects == nil {
		return fmt.Errorf("project_id required")
	}
	project, err := a.Projects.Get(projectID)
	if err != nil || project == nil {
		return fmt.Errorf("long video project not found")
	}
	project.State["script_pipeline"] = pipe
	if pipe != nil && pipe.Workflow.FactsApproved && len(pipe.ShotList) > 0 {
		project.State["shots"] = mergeProjectShots(project.State["shots"], scriptparse.ShotsFromPipeline(pipe))
	}
	if pipe != nil && pipe.EntityRegistry != nil {
		var seriesState map[string]any
		if a.Series != nil {
			if series, getErr := a.Series.Get(asStringState(project.State["series_id"])); getErr != nil {
				return getErr
			} else if series != nil {
				seriesState = series.State
			}
		}
		attach := scriptparse.AttachRosterToEpisode(pipe, project.State, seriesState)
		project.State["characters"] = attach.Characters
		project.State["scenes"] = attach.Scenes
		project.State["cast"] = attach.Cast
		project.State["scene_cast"] = attach.SceneCast
		project.State["character_links"] = attach.CharacterLinks
		project.State["scene_links"] = attach.SceneLinks
	}
	title := project.Title
	updated, err := a.Projects.Update(projectID, &title, project.State)
	if err != nil {
		return err
	}
	if updated == nil {
		return fmt.Errorf("long video project not found")
	}
	return nil
}

func asStringState(v any) string { s, _ := v.(string); return s }

// mergeProjectShots overlays the pipeline projection onto the stored storyboard
// shots. Shots are matched by id, so client-owned media fields (keyframes,
// generated clips, status) survive, while locked Gate 2 facts stay authoritative.
func mergeProjectShots(existing any, projected []map[string]any) []any {
	rows, _ := existing.([]any)
	byID := map[string]map[string]any{}
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok {
			if id := asStringState(m["id"]); id != "" {
				byID[id] = m
			}
		}
	}
	out := make([]any, 0, len(projected))
	for _, p := range projected {
		id := asStringState(p["id"])
		merged := map[string]any{}
		if prev := byID[id]; prev != nil {
			for k, v := range prev {
				merged[k] = v
			}
		}
		for k, v := range p {
			merged[k] = v
		}
		out = append(out, merged)
	}
	// A locked Gate 2 shot list is authoritative: drafts from an older cut must
	// not survive beside the approved shots. Media fields on matching IDs are
	// preserved above, while obsolete storyboard rows are intentionally removed.
	return out
}

type repairPreviewBody struct {
	ProjectID  string   `json:"project_id"`
	FindingIDs []string `json:"finding_ids"`
	UserNote   string   `json:"user_note"`
	Model      string   `json:"model"`
}

func (a *App) scriptParseVersion(c *gin.Context) {
	var body processBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	pipe, err := scriptparse.Preprocess(body.ScriptText, body.Title)
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	pipe.Locale = scriptparse.NormalizeLocale(localeFrom(c, body.Locale))
	if body.Existing != nil {
		pipe.SceneChangeSet = scriptparse.DiffSceneIndex(body.Existing.SceneIndex, pipe.SceneIndex)
	}
	c.JSON(http.StatusOK, gin.H{"script_pipeline": pipe})
}

// scriptParsePreview builds deterministic context and call contracts without an LLM call.
func (a *App) scriptParsePreview(c *gin.Context) {
	var body processBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	packet, err := scriptparse.BuildProcessPreview(scriptparse.ProcessPreviewOpts{
		ScriptText: body.ScriptText, Title: body.Title, Locale: localeFrom(c, body.Locale),
		Existing: body.Existing, ExistingRoster: body.ExistingRoster,
		ContinuityBridge: body.ContinuityBridge,
		TargetDurationSec: body.TargetDurationSec, SegmentDurationSec: body.SegmentDurationSec,
		MaxClipSec: body.MaxClipSec, OnlySceneIDs: body.OnlySceneIDs, OnlyShotIDs: body.OnlyShotIDs, RerunStage: body.RerunStage,
		Instruction: body.Instruction,
	})
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	c.JSON(http.StatusOK, packet)
}

func (a *App) authoritativeExisting(body *processBody) error {
	if body.Existing == nil {
		return nil
	}
	pipe, err := a.loadProjectPipeline(body.LongVideoProjectID)
	if err != nil {
		return err
	}
	body.Existing = pipe
	return nil
}

func (a *App) scriptParseProcess(c *gin.Context) {
	if !a.requireLLM(c) {
		return
	}
	var body processBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	if err := a.authoritativeExisting(&body); err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	pipe, err := a.runProcess(c, body, nil)
	var saved *port.ProjectDetail
	if pipe != nil {
		saved, err = a.saveProjectPipeline(body.LongVideoProjectID, pipe)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	response := a.pipelineResponse(pipe, body.LongVideoProjectID)
	if saved != nil {
		response["project_state"] = saved.State
	}
	c.JSON(http.StatusOK, response)
}

func (a *App) scriptParseProcessStream(c *gin.Context) {
	if !a.requireLLM(c) {
		return
	}
	var body processBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	if err := a.authoritativeExisting(&body); err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Status(http.StatusOK)
	write := func(event string, v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, b)
		c.Writer.Flush()
	}
	on := func(ev scriptparse.ProgressEvent) {
		if ev.Checkpoint && ev.Pipeline != nil {
			write("checkpoint", a.pipelineResponse(ev.Pipeline, body.LongVideoProjectID))
			return
		}
		write("progress", map[string]any{
			"stage": ev.Stage, "scene_id": ev.SceneID, "message": ev.Message, "pct": ev.Pct,
		})
	}
	pipe, err := a.runProcess(c, body, on)
	if err != nil {
		payload := map[string]any{"error": err.Error(), "stage": pipeStage(pipe), "repairable": pipe != nil && pipe.Workflow.Error != ""}
		if pipe != nil {
			if _, saveErr := a.saveProjectPipeline(body.LongVideoProjectID, pipe); saveErr != nil {
				payload["error"] = err.Error() + "; save failed pipeline: " + saveErr.Error()
			}
			for k, v := range a.pipelineResponse(pipe, body.LongVideoProjectID) {
				payload[k] = v
			}
		}
		write("error", payload)
		return
	}
	var saved *port.ProjectDetail
	if pipe != nil {
		saved, err = a.saveProjectPipeline(body.LongVideoProjectID, pipe)
		if err != nil {
			write("error", map[string]any{"error": err.Error(), "stage": pipeStage(pipe)})
			return
		}
	}
	response := a.pipelineResponse(pipe, body.LongVideoProjectID)
	if saved != nil {
		response["project_state"] = saved.State
	}
	write("result", response)
}

func (a *App) scriptParseRerun(c *gin.Context) {
	if !a.requireLLM(c) {
		return
	}
	var body processBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	body.RerunStage = c.Param("stage")
	pipeline, err := a.loadProjectPipeline(body.LongVideoProjectID)
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	body.Existing = pipeline
	pipe, err := a.runProcess(c, body, nil)
	var saved *port.ProjectDetail
	if pipe != nil {
		saved, err = a.saveProjectPipeline(body.LongVideoProjectID, pipe)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	response := a.pipelineResponse(pipe, body.LongVideoProjectID)
	if saved != nil {
		response["project_state"] = saved.State
	}
	c.JSON(http.StatusOK, response)
}

// scriptParseGetPipeline restores the latest hash-verified engine snapshot
// together with its display projections. Project state is a client-owned cache;
// the file snapshot is authoritative for roster and locked-shot reconciliation.
func (a *App) scriptParseGetPipeline(c *gin.Context) {
	projectID := c.Query("project_id")
	pipe, err := a.loadProjectPipeline(projectID)
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	saved, err := a.saveProjectPipeline(projectID, pipe)
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	response := a.pipelineResponse(pipe, projectID)
	response["project_state"] = saved.State
	c.JSON(http.StatusOK, response)
}

// Applying a repair never creates an approvable intermediate snapshot.
// Run a fresh production blueprint candidate with independent revalidation.
func (a *App) scriptParseRepairRequestPreview(c *gin.Context) {
	var body repairPreviewBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	pipe, err := a.loadProjectPipeline(body.ProjectID)
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	packet, err := scriptparse.BuildRepairRequestPreview(pipe, body.FindingIDs, body.UserNote)
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	c.JSON(http.StatusOK, packet)
}

func (a *App) scriptParseRepairPreview(c *gin.Context) {
	if !a.requireLLM(c) {
		return
	}
	var body repairPreviewBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	pipe, err := a.loadProjectPipeline(body.ProjectID)
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	res, err := scriptparse.RepairPreview(c.Request.Context(), a.loggedLLM("", "script_repair"), scriptparse.RepairPreviewOpts{
		Pipeline:   pipe,
		FindingIDs: body.FindingIDs,
		UserNote:   body.UserNote,
		Model:      body.Model,
		Artifacts:  pipelineArtifacts(),
	})
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	chars, scenes := scriptparse.RosterFromPipeline(res.ScriptPipeline)
	c.JSON(http.StatusOK, gin.H{
		"patches":         res.Patches,
		"script_pipeline": res.ScriptPipeline,
		"llm_calls":       res.LLMCalls,
		"characters":      chars,
		"scenes":          scenes,
		"scene_beats":     scriptparse.SceneBeatsFromPipeline(res.ScriptPipeline),
	})
}

func (a *App) scriptParseApplyPatches(c *gin.Context) {
	var body approveBody
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	current, err := a.loadProjectPipeline(body.ProjectID)
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	repairStage := scriptparse.StageDirectionRepair
	if !current.Workflow.FactsApproved {
		repairStage = scriptparse.StageStoryRepair
	}
	preview, err := pipelineArtifacts().LoadPipelineRun(current.ScriptID, current.VersionID, repairStage, body.RepairRunID)
	if err != nil {
		fail(c, http.StatusConflict, fmt.Errorf("load repair preview: %w", err))
		return
	}
	if len(preview.StageRuns) == 0 || preview.StageRuns[len(preview.StageRuns)-1].Status != "completed" {
		fail(c, http.StatusConflict, fmt.Errorf("repair preview is not completed"))
		return
	}
	pipe, err := scriptparse.ApplyRepairPreview(preview)
	if err != nil {
		fail(c, 400, err)
		return
	}
	pipe.RepairRunID = ""
	if err := persistPipelineReview(pipe, "apply-patches"); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	saved, err := a.saveProjectPipeline(body.ProjectID, pipe)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	response := a.pipelineResponse(pipe, body.ProjectID)
	response["project_state"] = saved.State
	c.JSON(http.StatusOK, response)
}

func (a *App) runProcess(c *gin.Context, body processBody, on scriptparse.StageProgressFn) (*scriptparse.ScriptPipeline, error) {
	rec := activity.NewRecorder(a.Activity, body.LongVideoProjectID)
	if rec.Active() {
		rec.Started(body.Title, body.TargetDurationSec)
	}
	// A panic must not leave a run stuck at "生成中" forever.
	defer func() {
		if recovered := recover(); recovered != nil {
			if rec.Active() {
				rec.Failed(fmt.Sprintf("panic: %v", recovered))
			}
			panic(recovered)
		}
	}()
	wrapped := on
	if rec.Active() {
		wrapped = func(ev scriptparse.ProgressEvent) {
			rec.Phase(ev.Stage, ev.Message)
			if on != nil {
				on(ev)
			}
		}
	}
	opts := scriptparse.ProcessOpts{
		ScriptText:         body.ScriptText,
		Title:              body.Title,
		Locale:             localeFrom(c, body.Locale),
		Model:              body.Model,
		Artifacts:          scriptparse.NewFileArtifactStore(runtimepaths.WorkspaceDir()),
		Existing:           body.Existing,
		ExistingRoster:     body.ExistingRoster,
		ContinuityBridge:   body.ContinuityBridge,
		TargetDurationSec:  body.TargetDurationSec,
		SegmentDurationSec: body.SegmentDurationSec,
		MaxClipSec:         body.MaxClipSec,
		OnlySceneIDs:       body.OnlySceneIDs,
		OnlyShotIDs:        body.OnlyShotIDs,
		RerunStage:         body.RerunStage,
		Instruction:        body.Instruction,
	}
	pipe, err := scriptparse.RunProcess(c.Request.Context(), a.loggedLLM(body.LongVideoProjectID, "script_pipeline"), opts, wrapped)
	if err != nil {
		if rec.Active() {
			rec.Failed(err.Error())
		}
		return pipe, err
	}
	if pipe != nil {
		pipe.ParseRunID = rec.ParseRunID
	}
	if rec.Active() {
		rec.Completed(a.pipelineResponse(pipe, body.LongVideoProjectID))
	}
	return pipe, nil
}

func (a *App) pipelineResponse(pipe *scriptparse.ScriptPipeline, projectID string) map[string]any {
	chars, scenes := scriptparse.RosterFromPipeline(pipe)
	resp := map[string]any{
		"script_pipeline": pipe,
		"characters":      chars,
		"scenes":          scenes,
		"scene_beats":     scriptparse.SceneBeatsFromPipeline(pipe),
		"llm_calls":       pipe.LLMCalls,
		"parse_run_id":    pipe.ParseRunID,
		"project_id":      projectID,
		"synopsis":        "",
		"mood":            "",
		"style_anchor":    "",
	}
	if pipe.StoryMap != nil {
		resp["synopsis"] = pipe.StoryMap.Logline
		resp["mood"] = pipe.StoryMap.Mood
		resp["style_anchor"] = pipe.StoryMap.StyleAnchor
	}
	// Always expose shots whenever the pipeline has a shot list (Gate2 review),
	// not only after approval / gen-pack presence — otherwise activity + clients
	// see "0 shots" and skip persisting storyboard rows.
	if pipe.Workflow.ShotsApproved || len(pipe.ShotList) > 0 || len(pipe.GenPackages) > 0 {
		resp["shots"] = scriptparse.ShotsFromPipeline(pipe)
	}
	return resp
}

func pipeStage(pipe *scriptparse.ScriptPipeline) string {
	if pipe == nil {
		return ""
	}
	return pipe.Workflow.Stage
}
