package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	genadapt "github.com/danmo-ai/danmo-film/core/adapter/gen"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func (a *App) registerGeneration(r *gin.Engine) {
	r.POST("/api/images/generations", a.submitImage)
	r.POST("/api/videos/generations", a.submitOmniVideo)
	r.POST("/api/videos/edits", a.submitOmniVideo) // edit_intent refine|extend inside the typed group
	r.POST("/api/audios/generations", a.submitAudio)
	r.GET("/api/models", a.listModels)
	r.GET("/api/registry", a.getRegistry)
	r.GET("/api/adapters", a.listAdapters)
}

// submitImage keeps the map-based entity-asset image contract. Images only
// create versioned reference assets; they never enter a per-shot video chain.
func (a *App) submitImage(c *gin.Context) {
	var body map[string]any
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, fmt.Errorf("JSON object required"))
		return
	}
	gen, stagedBody, err := a.generationForBody(body, "image")
	if err != nil {
		fail(c, 400, err)
		return
	}
	staged, err := ingest.RewriteBodyAssetRefs(c.Request.Context(), stagedBody, gen, a.Assets)
	if err != nil {
		fail(c, 502, err)
		return
	}
	job := a.newGenerationJob(port.JobKindImage, "", body)
	started := time.Now()
	out, err := gen.CreateImage(c.Request.Context(), staged)
	a.recordMediaCall(job, "image", body, out, gen, time.Since(started), err)
	if err != nil {
		fail(c, 502, err)
		return
	}
	c.JSON(http.StatusOK, withJobID(out, job))
}

// submitOmniVideo accepts only the typed ShotGroup contract. Legacy map
// bodies (mode/slot/first-last-frame chains) fail loud — no compatibility path.
func (a *App) submitOmniVideo(c *gin.Context) {
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		fail(c, 400, fmt.Errorf("read request body: %w", err))
		return
	}
	var probe map[string]any
	if err := json.Unmarshal(raw, &probe); err != nil {
		fail(c, 400, fmt.Errorf("JSON object required"))
		return
	}
	if legacy := legacyVideoBodyKeys(probe); len(legacy) > 0 {
		fail(c, 400, fmt.Errorf("legacy per-shot video fields are removed in (%s); submit a ShotGroup omni request", strings.Join(legacy, ", ")))
		return
	}
	var req port.OmniVideoRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		fail(c, 400, fmt.Errorf("typed omni video request required: %w", err))
		return
	}
	gen, client, bare, profileID, err := a.omniVideoClient(req.ModelProfile)
	if err != nil {
		fail(c, 400, err)
		return
	}
	req.ModelProfile = profileID + "/" + bare
	staged, err := a.stageOmniRequest(c.Request.Context(), req, client)
	if err != nil {
		fail(c, 502, err)
		return
	}
	job := a.newGenerationJob(jobKindVideo, "", omniRequestBody(staged))
	started := time.Now()
	task, err := gen.CreateOmniVideo(c.Request.Context(), staged)
	out := omniTaskEnvelope(task)
	a.recordMediaCall(job, "video", omniRequestBody(staged), out, gen, time.Since(started), err)
	if err != nil {
		fail(c, 502, err)
		return
	}
	c.JSON(http.StatusOK, withJobID(out, job))
}

// submitAudio accepts only the typed TTS contract; voice must come from the
// versioned voice registry (validated by port.AudioRequest / the router).
func (a *App) submitAudio(c *gin.Context) {
	var req port.AudioRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, 400, fmt.Errorf("typed audio request required: %w", err))
		return
	}
	gen := a.generation()
	body := map[string]any{"model": req.Model, "text": req.Text, "voice": req.Voice, "voice_id": req.VoiceID, "speaker_ref": req.SpeakerRef}
	job := a.newGenerationJob(port.JobKindAudio, "", body)
	started := time.Now()
	task, err := gen.CreateAudio(c.Request.Context(), req)
	out := omniTaskEnvelope(task)
	a.recordMediaCall(job, "audio", body, out, gen, time.Since(started), err)
	if err != nil {
		fail(c, 502, err)
		return
	}
	c.JSON(http.StatusOK, withJobID(out, job))
}

// omniVideoClient resolves the owning video profile for staging; the router
// re-validates capabilities against the verified settings catalog at submit.
func (a *App) omniVideoClient(modelProfile string) (port.GenerationProvider, port.GenerationProvider, string, string, error) {
	root := a.generation()
	if root == nil {
		return nil, nil, "", "", fmt.Errorf("generation provider not configured")
	}
	r, ok := root.(*genadapt.Router)
	if !ok {
		return root, root, "", "", nil
	}
	client, bare, profileID, err := r.ResolveVideoModel(modelProfile)
	if err != nil {
		return nil, nil, "", "", err
	}
	return root, client, bare, profileID, nil
}

// stageOmniRequest stages Film fas_* references and the audio track on the
// owning profile. Staging is ephemeral job input — never ownership transfer.
func (a *App) stageOmniRequest(ctx context.Context, req port.OmniVideoRequest, client port.GenerationProvider) (port.OmniVideoRequest, error) {
	for i := range req.References {
		ref := &req.References[i]
		if sqlite.IsFilmAssetID(ref.AssetRef) {
			pid, err := ingest.StageFilmAsset(ctx, client, a.Assets, ref.AssetRef)
			if err != nil {
				return req, err
			}
			ref.AssetRef = pid
		}
	}
	if req.AudioTrack != nil && sqlite.IsFilmAssetID(req.AudioTrack.AssetRef) {
		pid, err := ingest.StageFilmAsset(ctx, client, a.Assets, req.AudioTrack.AssetRef)
		if err != nil {
			return req, err
		}
		req.AudioTrack.AssetRef = pid
	}
	return req, nil
}

func omniTaskEnvelope(task *port.OmniTask) map[string]any {
	if task == nil {
		return map[string]any{}
	}
	out := map[string]any{"id": task.ID, "status": task.Status, "kind": task.Kind}
	if task.Error != "" {
		out["error"] = task.Error
	}
	if len(task.AssetIDs) > 0 {
		out["asset_ids"] = task.AssetIDs
	}
	if len(task.ProviderAssetIDs) > 0 {
		out["provider_asset_ids"] = task.ProviderAssetIDs
	}
	if len(task.CutPointsSec) > 0 {
		out["cut_points_sec"] = task.CutPointsSec
	}
	return out
}

func omniRequestBody(req port.OmniVideoRequest) map[string]any {
	return map[string]any{
		"model": req.ModelProfile, "generation_semantic": string(req.GenerationSemantic),
		"duration_sec": req.DurationSec, "resolution": req.Resolution,
		"group_manifest": req.GroupManifest, "edit_intent": req.EditIntent,
	}
}

// legacyVideoBodyKeys detects removed v3 slot fields on video submits so old
// clients get an explicit contract error instead of a silent misparse.
func legacyVideoBodyKeys(body map[string]any) []string {
	legacy := []string{
		"mode", "chain_mode", "film_protocol", "film_modes",
		"start_asset_id", "end_asset_id", "tail_asset_id", "last_frame_asset_id",
		"end_frame_asset_id", "keyframe_asset_id", "segment_asset_id",
		"first_frame_asset_id", "source_video_asset_id", "long_video_phase",
	}
	var found []string
	for _, key := range legacy {
		if _, ok := body[key]; ok {
			found = append(found, key)
		}
	}
	return found
}

func (a *App) listModels(c *gin.Context) {
	media := c.Query("media")
	if pid := strings.TrimSpace(c.Query("provider")); pid != "" {
		if r, ok := a.generation().(*genadapt.Router); ok {
			items, err := r.ListModelsFor(c.Request.Context(), pid, media)
			if err != nil {
				fail(c, 502, err)
				return
			}
			c.JSON(http.StatusOK, gin.H{"items": items})
			return
		}
	}
	items, err := a.generation().ListModels(c.Request.Context(), media)
	if err != nil {
		fail(c, 502, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (a *App) getRegistry(c *gin.Context) {
	reg, err := a.generation().GetRegistry(c.Request.Context())
	if err != nil {
		// UI treats missing registry as unsupported models; avoid hard 502 when Make is offline.
		c.JSON(http.StatusOK, gin.H{"models": gin.H{}})
		return
	}
	c.JSON(http.StatusOK, reg)
}

func (a *App) listAdapters(c *gin.Context) {
	v, err := a.generation().ListAdapters(c.Request.Context(), c.Query("for_model"))
	if err != nil {
		fail(c, 502, err)
		return
	}
	c.JSON(http.StatusOK, v)
}
