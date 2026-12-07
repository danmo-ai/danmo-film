package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	genadapt "github.com/danmo-ai/danmo-film/core/adapter/gen"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

// Job kinds beyond the canonical image/audio/video_group/parse. The typed
// single-clip omni endpoints (/api/videos/generations) still exist for
// non-group callers and share the image/audio reconciler path.
const jobKindVideo = "video"

// jobTargetKeys is the projection contract: these metadata fields describe
// which episode/series slot a finished asset belongs to. The reconciler writes
// results here so closing the browser never strands a completed generation.
var jobTargetKeys = []string{
	"cast_character_id", "cast_identity_angle", "cast_look_id",
	"scene_id", "scene_look_id", "scene_ref_role",
	"prop_id", "prop_ref_role",
	"long_video_shot_id", "long_video_phase",
}

// jobRequestFields is the retry contract: the exact whitelisted submit body.
// Secrets and prompts never enter model-call logs, but a retry needs the prompt
// and the composition parameters, so the job keeps that subset.
var jobRequestFields = []string{
	"model", "prompt", "negative_prompt", "mode", "size", "n", "steps", "guidance",
	"seed", "reference_asset_ids", "reference_images", "metadata", "priority",
	"duration_sec", "resolution", "generation_semantic", "scheduler",
}

func (a *App) registerJobs(r *gin.Engine) {
	r.GET("/api/jobs", a.listJobs)
	r.GET("/api/jobs/:job_id", a.getJob)
	r.GET("/api/jobs/:job_id/stream", a.streamJob)
	r.DELETE("/api/jobs/:job_id", a.cancelJob)
	r.POST("/api/jobs/:job_id/retry", a.retryJob)
	// Provider-proxy compatibility: raw upstream task passthrough for Make.
	r.GET("/proxy/tasks/:task_id", a.getProviderTask)
}

func generationTaskID(out map[string]any) string {
	if out == nil {
		return ""
	}
	if id := strings.TrimSpace(fmt.Sprint(out["id"])); id != "" && id != "<nil>" {
		return id
	}
	if task, ok := out["task"].(map[string]any); ok {
		return strings.TrimSpace(fmt.Sprint(task["id"]))
	}
	return ""
}

func generationMetadata(body map[string]any) map[string]any {
	metadata, _ := body["metadata"].(map[string]any)
	return metadata
}

func metadataText(metadata map[string]any, key string) string {
	if metadata == nil {
		return ""
	}
	value := strings.TrimSpace(fmt.Sprint(metadata[key]))
	if value == "<nil>" {
		return ""
	}
	return value
}

// jobScope resolves the owning episode/series. owner_id is the only scope key
// some clients send (series-page identity work), so it is disambiguated here
// against the authoritative stores.
func (a *App) jobScope(metadata map[string]any) (seriesID, episodeID string) {
	episodeID = metadataText(metadata, "long_video_episode_id")
	seriesID = metadataText(metadata, "long_video_series_id")
	owner := metadataText(metadata, "owner_id")
	if episodeID == "" && owner != "" && a.Episodes != nil {
		if detail, err := a.Episodes.Get(owner); err == nil && detail != nil {
			episodeID = owner
		} else if seriesID == "" {
			seriesID = owner
		}
	}
	if seriesID == "" && episodeID != "" && a.Series != nil {
		if series, _, err := a.Series.FindSeriesByEpisode(episodeID); err == nil && series != nil {
			seriesID = series.ID
		}
	}
	return seriesID, episodeID
}

func jobTargetFromMetadata(metadata map[string]any) map[string]any {
	target := map[string]any{}
	for _, key := range jobTargetKeys {
		if value := metadataText(metadata, key); value != "" {
			target[key] = value
		}
	}
	return target
}

func jobRequestFromBody(body map[string]any) map[string]any {
	request := map[string]any{}
	for _, key := range jobRequestFields {
		if value, ok := body[key]; ok && value != nil {
			request[key] = value
		}
	}
	return request
}

// newGenerationJob creates the single job row for one provider submit. The row
// is written before the provider call so a crash cannot lose the intent; a
// failed submit finishes the same row.
func (a *App) newGenerationJob(kind, phase string, body map[string]any) *port.Job {
	if a.Jobs == nil {
		return nil
	}
	metadata := generationMetadata(body)
	seriesID, episodeID := a.jobScope(metadata)
	if strings.TrimSpace(phase) == "" {
		phase = metadataText(metadata, "long_video_phase")
	}
	job, err := a.Jobs.Create(port.Job{
		Kind: kind, Phase: phase, SeriesID: seriesID, EpisodeID: episodeID,
		ShotID:       metadataText(metadata, "long_video_shot_id"),
		Status:       port.JobQueued,
		ModelProfile: strings.TrimSpace(stringValue(body["model"])),
		Target:       jobTargetFromMetadata(metadata),
		Request:      jobRequestFromBody(body),
	})
	if err != nil {
		return nil
	}
	return job
}

// newGroupJob records a compiled shot-group submit. The unique index on
// (kind, episode_id, group_id, request_hash) makes resubmission idempotent.
func (a *App) newGroupJob(seriesID, episodeID, groupID, requestHash, modelProfile string, target map[string]any) *port.Job {
	if a.Jobs == nil {
		return nil
	}
	job, err := a.Jobs.Create(port.Job{
		Kind: port.JobKindVideoGroup, Status: port.JobQueued,
		SeriesID: seriesID, EpisodeID: episodeID, GroupID: groupID,
		RequestHash: requestHash, ModelProfile: modelProfile, Target: target,
	})
	if err != nil {
		return nil
	}
	return job
}

func withJobID(out map[string]any, job *port.Job) map[string]any {
	if job == nil {
		return out
	}
	if out == nil {
		out = map[string]any{}
	}
	out["job_id"] = job.ID
	return out
}

func (a *App) recordMediaCall(job *port.Job, action string, body, out map[string]any, provider port.GenerationProvider, duration time.Duration, callErr error) {
	if a.ModelCalls == nil {
		return
	}
	kind := "video"
	if action == "image" {
		kind = "image"
	} else if action == "audio" {
		kind = "audio"
	}
	metadata := generationMetadata(body)
	request := map[string]any{}
	for _, key := range logRequestFields {
		value, ok := body[key]
		if !ok {
			continue
		}
		if key == "prompt" {
			value = loggedPromptValue(value)
		}
		request[key] = value
	}
	// Record what the call was for, not only which model answered it. Series-page
	// identity/wardrobe calls carry these in metadata, not at the body top level.
	for key, value := range jobTargetFromMetadata(metadata) {
		if _, exists := request[key]; !exists {
			request[key] = value
		}
	}
	if job != nil && job.GroupID != "" {
		request["group_id"] = job.GroupID
	}
	if groupID := metadataText(metadata, "group_id"); groupID != "" {
		request["group_id"] = groupID
	}
	// owner_id can be an episode, a series, or a shot-group. Keep each in its
	// own scope field so an episode column never receives a series id.
	seriesID, episodeID := "", ""
	if job != nil {
		seriesID, episodeID = job.SeriesID, job.EpisodeID
	}
	if seriesID == "" && episodeID == "" {
		seriesID, episodeID = a.jobScope(metadata)
	}
	call := port.ModelCall{Kind: kind, Operation: action, Model: strings.TrimSpace(stringValue(body["model"])),
		SeriesID: seriesID, EpisodeID: episodeID, TaskID: generationTaskID(out), Status: "queued",
		DurationMS: duration.Milliseconds(), Request: request}
	if job != nil {
		call.JobID = job.ID
	}
	if provider != nil {
		call.Provider = provider.ID()
	}
	if metadata := generationMetadata(body); metadata != nil {
		if phase := strings.TrimSpace(stringValue(metadata["long_video_phase"])); phase != "" {
			call.Operation = phase
			if _, exists := request["long_video_phase"]; !exists {
				request["long_video_phase"] = phase
			}
		}
		if shotID := strings.TrimSpace(metadataText(metadata, "long_video_shot_id")); shotID != "" {
			if _, exists := request["long_video_shot_id"]; !exists {
				request["long_video_shot_id"] = shotID
			}
		}
	}
	if callErr != nil {
		call.Status = "failed"
		call.Error = callErr.Error()
	}
	saved, err := a.ModelCalls.Append(call)
	if err != nil || job == nil || saved == nil {
		return
	}
	_ = a.Jobs.LinkModelCall(job.ID, saved.ID)
	switch {
	case callErr != nil:
		_ = a.Jobs.Finish(job.ID, port.JobFailed, callErr.Error(), nil)
	case call.TaskID != "":
		_ = a.Jobs.SetProviderTask(job.ID, call.TaskID)
	}
}

type jobView struct {
	port.Job
	SeriesTitle  string `json:"series_title,omitempty"`
	EpisodeTitle string `json:"episode_title,omitempty"`
}

func (a *App) jobViews(items []port.Job) []jobView {
	titles := map[string]string{}
	if a.Episodes != nil {
		if episodes, err := a.Episodes.List(500); err == nil {
			for _, episode := range episodes {
				titles[episode.ID] = episode.Title
			}
		}
	}
	seriesTitles := map[string]string{}
	if a.Series != nil {
		if series, err := a.Series.List(500); err == nil {
			for _, row := range series {
				seriesTitles[row.ID] = row.Title
			}
		}
	}
	out := make([]jobView, 0, len(items))
	for _, item := range items {
		out = append(out, jobView{Job: item, SeriesTitle: seriesTitles[item.SeriesID], EpisodeTitle: titles[item.EpisodeID]})
	}
	return out
}

// jobTargetFilter reads target.<key>=value query params so callers can ask for
// the jobs that used a specific entity slot (e.g. target.cast_character_id).
func jobTargetFilter(c *gin.Context) map[string]string {
	out := map[string]string{}
	for key, values := range c.Request.URL.Query() {
		if !strings.HasPrefix(key, "target.") || len(values) == 0 {
			continue
		}
		name := strings.TrimSpace(strings.TrimPrefix(key, "target."))
		value := strings.TrimSpace(values[0])
		if name == "" || value == "" {
			continue
		}
		out[name] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (a *App) listJobs(c *gin.Context) {
	if a.Jobs == nil {
		c.JSON(http.StatusOK, gin.H{"jobs": []jobView{}})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	items, err := a.Jobs.List(port.JobFilter{
		SeriesID:  c.Query("series_id"),
		EpisodeID: c.Query("episode_id"),
		Kind:      c.Query("kind"),
		Status:    c.Query("status"),
		Phase:     c.Query("phase"),
		ShotID:    c.Query("shot_id"),
		Target:    jobTargetFilter(c),
		Limit:     limit, Offset: offset,
	})
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"jobs": a.jobViews(items)})
}

func (a *App) getJob(c *gin.Context) {
	if a.Jobs == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "job not found"})
		return
	}
	job, err := a.Jobs.Get(c.Param("job_id"))
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if job == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "job not found"})
		return
	}
	view := a.jobViews([]port.Job{*job})[0]
	c.JSON(http.StatusOK, view)
}

// streamJob is the frontend's single wait primitive. It multiplexes live
// provider log/progress events (best effort) with authoritative Job state, and
// only emits `done` once the reconciler has written a terminal status — so a
// closed browser can never be the source of a completion.
func (a *App) streamJob(c *gin.Context) {
	if a.Jobs == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "job not found"})
		return
	}
	job, err := a.Jobs.Get(c.Param("job_id"))
	if err != nil || job == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "job not found"})
		return
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	writeEvent := func(event, data string) {
		fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, data)
		c.Writer.Flush()
	}
	b, _ := json.Marshal(job)
	writeEvent("status", string(b))
	if port.IsTerminalJobStatus(job.Status) {
		writeEvent("done", string(jobDonePayload(*job)))
		return
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-ticker.C:
			current, err := a.Jobs.Get(job.ID)
			if err != nil || current == nil {
				return
			}
			if current.Status != job.Status || current.Progress != job.Progress {
				payload, _ := json.Marshal(current)
				writeEvent("progress", string(payload))
				job = current
			}
			if port.IsTerminalJobStatus(current.Status) {
				writeEvent("done", string(jobDonePayload(*current)))
				return
			}
		}
	}
}

func jobDonePayload(job port.Job) []byte {
	assetIDs := []string{}
	if raw, ok := job.Result["asset_ids"]; ok {
		switch rows := raw.(type) {
		case []any:
			for _, row := range rows {
				if text := strings.TrimSpace(fmt.Sprint(row)); text != "" {
					assetIDs = append(assetIDs, text)
				}
			}
		case []string:
			assetIDs = rows
		}
	}
	payload := map[string]any{
		"job_id": job.ID, "status": job.Status, "error": job.Error,
		"asset_ids": assetIDs, "result": job.Result,
	}
	raw, _ := json.Marshal(payload)
	return raw
}

func (a *App) cancelJob(c *gin.Context) {
	if a.Jobs == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "job not found"})
		return
	}
	job, err := a.Jobs.Get(c.Param("job_id"))
	if err != nil || job == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "job not found"})
		return
	}
	if port.IsTerminalJobStatus(job.Status) {
		c.JSON(http.StatusOK, gin.H{"ok": true, "status": job.Status})
		return
	}
	if job.ProviderTaskID != "" {
		canceler, ok := a.generation().(port.GenerationTaskCanceler)
		if !ok {
			fail(c, http.StatusNotImplemented, fmt.Errorf("task cancellation is not supported by this provider"))
			return
		}
		if err := canceler.CancelTask(c.Request.Context(), job.ProviderTaskID); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
	}
	_ = a.Jobs.Finish(job.ID, port.JobCancelled, "", nil)
	if a.ModelCalls != nil && job.ModelCallID != "" {
		_ = a.ModelCalls.UpdateStatus(job.ModelCallID, port.JobCancelled, "cancelled by user", nil, 0)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "status": port.JobCancelled})
}

// retryJob resubmits the exact stored request as a new attempt. Clients never
// rebuild provider payloads.
func (a *App) retryJob(c *gin.Context) {
	if a.Jobs == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "job not found"})
		return
	}
	job, err := a.Jobs.Get(c.Param("job_id"))
	if err != nil || job == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "job not found"})
		return
	}
	switch job.Kind {
	case port.JobKindImage:
		out, next, retryErr := a.resubmitImage(c.Request.Context(), job)
		if retryErr != nil {
			fail(c, http.StatusBadGateway, retryErr)
			return
		}
		c.JSON(http.StatusOK, withJobID(out, next))
	case port.JobKindVideoGroup:
		out, next, retryErr := a.resubmitGroup(c.Request.Context(), job)
		if retryErr != nil {
			fail(c, http.StatusBadGateway, retryErr)
			return
		}
		c.JSON(http.StatusOK, withJobID(out, next))
	default:
		fail(c, http.StatusBadRequest, fmt.Errorf("job kind %s has no automatic retry; rerun it from its workflow", job.Kind))
	}
}

// cloneGenerationJob replays a stored job with the same scope, target and
// request as a new attempt. Idempotency only exists for compiled groups, so an
// image/audio retry always creates a fresh row.
func (a *App) cloneGenerationJob(src *port.Job) *port.Job {
	if a.Jobs == nil || src == nil {
		return nil
	}
	job, err := a.Jobs.Create(port.Job{
		Kind: src.Kind, Phase: src.Phase, SeriesID: src.SeriesID, EpisodeID: src.EpisodeID,
		ShotID: src.ShotID, Status: port.JobQueued, ModelProfile: src.ModelProfile,
		Target: src.Target, Request: src.Request, Attempt: src.Attempt + 1,
	})
	if err != nil {
		return nil
	}
	return job
}

func (a *App) resubmitImage(ctx context.Context, job *port.Job) (map[string]any, *port.Job, error) {
	body := map[string]any{}
	for k, v := range job.Request {
		body[k] = v
	}
	if len(body) == 0 {
		return nil, nil, fmt.Errorf("job %s has no stored request", job.ID)
	}
	gen, stagedBody, err := a.generationForBody(body, "image")
	if err != nil {
		return nil, nil, err
	}
	staged, err := ingest.RewriteBodyAssetRefs(ctx, stagedBody, gen, a.Assets)
	if err != nil {
		return nil, nil, err
	}
	next := a.cloneGenerationJob(job)
	started := time.Now()
	out, err := gen.CreateImage(ctx, staged)
	a.recordMediaCall(next, "image", body, out, gen, time.Since(started), err)
	if err != nil {
		return nil, next, err
	}
	return out, next, nil
}

// resubmitGroup replays the compiled group. SubmitGroupJob owns the compile
// hash check and stages references; the new job row is only created after the
// provider accepted the attempt (a failed retry leaves no dangling row).
func (a *App) resubmitGroup(ctx context.Context, job *port.Job) (map[string]any, *port.Job, error) {
	if job.EpisodeID == "" || job.GroupID == "" {
		return nil, nil, fmt.Errorf("job %s is missing episode/group scope", job.ID)
	}
	opts := scriptparse.MediaCompileOptions{
		ModelProfile: job.ModelProfile,
		Resolution:   firstNonempty(stringValue(job.Target["resolution"])),
		AspectRatio:  firstNonempty(stringValue(job.Target["aspect_ratio"])),
	}
	a.mu.RLock()
	settings := a.Settings
	a.mu.RUnlock()
	capability, err := genadapt.OmniCapabilityFromSettings(settings, job.ModelProfile)
	if err != nil {
		return nil, nil, err
	}
	opts.Capability = capability
	root := a.generation()
	opts.StageRef = func(c context.Context, assetRef string) (string, error) {
		if !sqlite.IsFilmAssetID(assetRef) {
			return assetRef, nil
		}
		client := root
		if r, ok := root.(*genadapt.Router); ok {
			resolved, _, _, err := r.ResolveVideoModel(job.ModelProfile)
			if err != nil {
				return "", err
			}
			client = resolved
		}
		return ingest.StageFilmAsset(c, client, a.Assets, assetRef)
	}
	task, err := a.productionService().SubmitGroupJob(ctx, job.EpisodeID, job.GroupID, root, opts)
	if err != nil {
		return nil, nil, err
	}
	next := a.newGroupJob(job.SeriesID, job.EpisodeID, job.GroupID, job.RequestHash, job.ModelProfile, job.Target)
	if next != nil {
		_ = a.Jobs.SetProviderTask(next.ID, task.ID)
		if a.ModelCalls != nil {
			_ = a.ModelCalls.LinkJobByTaskID(task.ID, next.ID)
		}
	}
	return omniTaskEnvelope(task), next, nil
}

func (a *App) getProviderTask(c *gin.Context) {
	gen := a.generation()
	taskID := c.Param("task_id")
	task, err := gen.GetTask(c.Request.Context(), taskID)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, task)
}
