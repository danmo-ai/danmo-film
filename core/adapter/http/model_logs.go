package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/gin-gonic/gin"
)

// loggedLLMModel records the actual requested model; pipeline calls pass no
// model and inherit the settings default, so resolve that ref for cost audits.
func loggedLLMModel(app *App, requested string) string {
	if model := strings.TrimSpace(requested); model != "" {
		return model
	}
	if app == nil {
		return ""
	}
	app.mu.RLock()
	settings := app.Settings
	app.mu.RUnlock()
	return config.DefaultLLMModelID(settings)
}

// Requests keep the generation inputs a reviewer needs (prompt, references)
// but never provider keys or media bytes.
var logRequestFields = []string{"model", "mode", "size", "resolution", "ratio", "duration", "duration_sec", "num_frames", "fps", "seed", "n", "generation_semantic", "long_video_phase", "long_video_shot_id",
	"prompt", "reference_images", "reference_asset_ids", "film_reference_asset_ids"}

const loggedPromptLimit = 4000

// loggedPromptValue keeps audit rows bounded without dropping the prompt.
func loggedPromptValue(value any) any {
	text, ok := value.(string)
	if !ok {
		return value
	}
	runes := []rune(text)
	if len(runes) <= loggedPromptLimit {
		return text
	}
	return string(runes[:loggedPromptLimit]) + "…"
}

// loggedLLMRequest keeps only counts and sampling knobs: prompts and model
// output stay out of the audit log.
func loggedLLMRequest(req port.LLMChatRequest) map[string]any {
	out := map[string]any{"messages": len(req.Messages)}
	if len(req.Tools) > 0 {
		out["tools"] = len(req.Tools)
	}
	if req.ToolChoice != "" {
		out["tool_choice"] = req.ToolChoice
	}
	if params := req.GenParams; params != nil {
		if params.MaxTokens > 0 {
			out["max_tokens"] = params.MaxTokens
		}
		if params.HasTemperature {
			out["temperature"] = params.Temperature
		}
		if params.HasTopP {
			out["top_p"] = params.TopP
		}
		if params.ThinkingMode != "" {
			out["thinking_mode"] = params.ThinkingMode
		}
	}
	return out
}

func loggedLLMResponse(resp port.LLMChatResponse) map[string]any {
	out := map[string]any{"content_chars": len([]rune(resp.Content))}
	if resp.ReasoningContent != "" {
		out["reasoning_chars"] = len([]rune(resp.ReasoningContent))
	}
	if len(resp.ToolCalls) > 0 {
		out["tool_calls"] = len(resp.ToolCalls)
	}
	return out
}

type loggedLLMProvider struct {
	inner     port.LLMProvider
	app       *App
	episodeID string
	operation string
}

// withLLMEpisode carries the route's episode into shared production services.
// The service is constructed once, so the scope cannot live on the provider.
func withLLMEpisode(ctx context.Context, episodeID string) context.Context {
	return port.WithLLMEpisode(ctx, episodeID)
}

func llmEpisodeFromContext(ctx context.Context) string {
	return port.LLMEpisodeFrom(ctx)
}

func (p *loggedLLMProvider) ID() string {
	if p.inner == nil {
		return ""
	}
	return p.inner.ID()
}

func (p *loggedLLMProvider) Available() bool { return p.inner != nil && p.inner.Available() }

func (p *loggedLLMProvider) Chat(ctx context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	if p.inner == nil {
		return port.LLMChatResponse{}, nil
	}
	started := time.Now()
	episodeID := p.episodeID
	if episodeID == "" {
		episodeID = llmEpisodeFromContext(ctx)
	}
	// The pipeline stamps its run/stage on the context so one parse stays one
	// aggregation unit instead of dozens of unrelated-looking rows.
	scope := port.LLMRunScopeFrom(ctx)
	call := port.ModelCall{Kind: "llm", Operation: p.operation, Provider: p.inner.ID(), Model: loggedLLMModel(p.app, req.Model),
		EpisodeID: episodeID, RunID: scope.RunID, Step: scope.Step, Attempt: port.LLMAttemptFrom(ctx),
		Status: "running", Request: loggedLLMRequest(req)}
	if p.app.ModelCalls != nil {
		if saved, appendErr := p.app.ModelCalls.Append(call); appendErr == nil && saved != nil {
			call = *saved
		}
	}
	resp, err := p.inner.Chat(ctx, req)
	if p.app.ModelCalls == nil {
		return resp, err
	}
	call.DurationMS = time.Since(started).Milliseconds()
	if resp.Usage != nil {
		call.InputTokens = resp.Usage.PromptTokens
		call.OutputTokens = resp.Usage.CompletionTokens
		call.CacheReadTokens = resp.Usage.CacheReadTokens
		call.CacheCreationTokens = resp.Usage.CacheCreationTokens
	}
	if err != nil {
		call.Status = "failed"
		call.Error = err.Error()
	} else {
		call.Status = "completed"
		call.Response = loggedLLMResponse(resp)
	}
	// Re-append the same call id with the terminal facts. JSONL folding keeps
	// one row while the first event makes the in-flight call visible.
	_, _ = p.app.ModelCalls.Append(call)
	return resp, err
}

func (a *App) modelCalls(c *gin.Context) ([]port.ModelCall, error) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	items, err := a.ModelCalls.List(port.ModelCallFilter{
		Kind: c.Query("kind"), Status: c.Query("status"), Model: c.Query("model"),
		JobID: c.Query("job_id"), Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	a.decorateModelCalls(items)
	return items, nil
}

// decorateModelCalls joins the stored scope ids to their display titles. It
// also repairs legacy rows where a series/group owner was written into
// episode_id: one id column cannot describe two different scopes.
func (a *App) decorateModelCalls(items []port.ModelCall) {
	if len(items) == 0 {
		return
	}
	episodes := map[string]port.EpisodeSummary{}
	if a.Episodes != nil {
		if rows, err := a.Episodes.List(200); err == nil {
			for _, episode := range rows {
				episodes[episode.ID] = episode
			}
		}
	}
	seriesTitles := map[string]string{}
	if a.Series != nil {
		if rows, err := a.Series.List(200); err == nil {
			for _, series := range rows {
				seriesTitles[series.ID] = series.Title
			}
		}
	}
	jobs := map[string]*port.Job{}
	getJob := func(id string) *port.Job {
		if id == "" || a.Jobs == nil {
			return nil
		}
		if job, ok := jobs[id]; ok {
			return job
		}
		job, err := a.Jobs.Get(id)
		if err != nil {
			job = nil
		}
		jobs[id] = job
		return job
	}
	for i := range items {
		item := &items[i]
		if item.EpisodeID != "" {
			if episode, ok := episodes[item.EpisodeID]; ok {
				item.EpisodeTitle = episode.Title
				if item.SeriesID == "" {
					item.SeriesID = episode.SeriesID
				}
			} else if title, ok := seriesTitles[item.EpisodeID]; ok {
				// Legacy series-owned call: owner_id was logged as episode_id.
				item.SeriesID, item.SeriesTitle = item.EpisodeID, title
				item.EpisodeID, item.EpisodeTitle = "", ""
			}
		}
		if job := getJob(item.JobID); job != nil {
			// The job is the terminal authority for a provider task. Older rows
			// stayed "queued" because the model call was never patched after the
			// reconciler finished the job.
			if item.Status == "queued" || item.Status == "running" {
				item.Status = job.Status
				if job.Error != "" {
					item.Error = job.Error
				}
			}
			if item.EpisodeID == "" && item.SeriesID == "" {
				item.SeriesID, item.EpisodeID = job.SeriesID, job.EpisodeID
			}
			if item.Request == nil {
				item.Request = map[string]any{}
			}
			if job.GroupID != "" {
				if _, exists := item.Request["group_id"]; !exists {
					item.Request["group_id"] = job.GroupID
				}
			}
			// Older rows did not copy the job target into the call request.
			for key, value := range job.Target {
				if _, exists := item.Request[key]; !exists {
					item.Request[key] = value
				}
			}
		}
		if item.EpisodeID != "" {
			if episode, ok := episodes[item.EpisodeID]; ok {
				item.EpisodeTitle = episode.Title
				if item.SeriesID == "" {
					item.SeriesID = episode.SeriesID
				}
			}
		}
		if item.SeriesID != "" && item.SeriesTitle == "" {
			item.SeriesTitle = seriesTitles[item.SeriesID]
		}
	}
}

func (a *App) listModelCalls(c *gin.Context) {
	if a.ModelCalls == nil {
		c.JSON(http.StatusOK, gin.H{"items": []port.ModelCall{}})
		return
	}
	items, err := a.modelCalls(c)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (a *App) getModelCall(c *gin.Context) {
	if a.ModelCalls == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "model call not found"})
		return
	}
	id := c.Param("call_id")
	call, err := a.ModelCalls.Get(id)
	if err != nil || call == nil {
		c.JSON(http.StatusNotFound, gin.H{"detail": "model call not found"})
		return
	}
	items := []port.ModelCall{*call}
	a.decorateModelCalls(items)
	c.JSON(http.StatusOK, items[0])
}

func stringValue(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}
