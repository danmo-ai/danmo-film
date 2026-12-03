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

// Only operational metadata is persisted, never provider keys or media bytes.
var logRequestFields = []string{"model", "mode", "size", "resolution", "ratio", "duration", "duration_sec", "num_frames", "seed", "long_video_phase", "long_video_shot_id"}

type loggedLLMProvider struct {
	inner     port.LLMProvider
	app       *App
	projectID string
	operation string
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
	resp, err := p.inner.Chat(ctx, req)
	if p.app.ModelCalls == nil {
		return resp, err
	}
	call := port.ModelCall{Kind: "llm", Operation: p.operation, Provider: p.inner.ID(), Model: loggedLLMModel(p.app, req.Model),
		ProjectID: p.projectID, Status: "completed", DurationMS: time.Since(started).Milliseconds()}
	if resp.Usage != nil {
		call.InputTokens = resp.Usage.PromptTokens
		call.OutputTokens = resp.Usage.CompletionTokens
	}
	if err != nil {
		call.Status = "failed"
		call.Error = err.Error()
	}
	_, _ = p.app.ModelCalls.Append(call)
	return resp, err
}

func (a *App) recordMediaCall(action string, body, out map[string]any, provider port.GenerationProvider, duration time.Duration, callErr error) {
	if a.ModelCalls == nil {
		return
	}
	kind := "video"
	if action == "image" {
		kind = "image"
	}
	request := map[string]any{}
	for _, key := range logRequestFields {
		if value, ok := body[key]; ok {
			request[key] = value
		}
	}
	metadata := generationMetadata(body)
	if owner := generationOwnerID(body); owner != "" {
		request["project_id"] = owner
	}
	call := port.ModelCall{Kind: kind, Operation: action, Model: strings.TrimSpace(stringValue(body["model"])),
		ProjectID: generationOwnerID(body), TaskID: generationTaskID(out), Status: "queued",
		DurationMS: duration.Milliseconds(), Request: request}
	if provider != nil {
		call.Provider = provider.ID()
	}
	if phase := strings.TrimSpace(stringValue(metadata["long_video_phase"])); phase != "" {
		call.Operation = phase
	}
	if callErr != nil {
		call.Status = "failed"
		call.Error = callErr.Error()
	}
	_, _ = a.ModelCalls.Append(call)
}

func (a *App) modelCalls(c *gin.Context) ([]port.ModelCall, error) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	items, err := a.ModelCalls.List(port.ModelCallFilter{Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	for i := range items {
		a.syncModelCall(c.Request.Context(), &items[i])
	}
	titles := map[string]string{}
	if a.Projects != nil {
		if projects, projectErr := a.Projects.List(200); projectErr == nil {
			for _, project := range projects {
				titles[project.ID] = project.Title
			}
		}
	}
	for i := range items {
		items[i].ProjectTitle = titles[items[i].ProjectID]
	}
	filtered := make([]port.ModelCall, 0, len(items))
	for _, item := range items {
		if c.Query("kind") != "" && item.Kind != c.Query("kind") {
			continue
		}
		if c.Query("status") != "" && item.Status != c.Query("status") {
			continue
		}
		if c.Query("model") != "" && item.Model != c.Query("model") {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered, nil
}

func (a *App) syncModelCall(ctx context.Context, call *port.ModelCall) {
	if call == nil || call.Kind == "llm" || call.TaskID == "" || a.generation() == nil {
		return
	}
	if call.Status != "queued" && call.Status != "running" {
		return
	}
	remote, err := a.generation().GetTask(ctx, call.TaskID)
	if err == nil {
		call.Status = stringValue(remote["status"])
		call.Error = firstNonempty(stringValue(remote["error"]), stringValue(remote["error_message"]))
		call.Response = remote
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
	a.syncModelCall(c.Request.Context(), call)
	c.JSON(http.StatusOK, call)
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
