package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
)

func (a *App) registerProviders(r *gin.Engine) {
	g := r.Group("/api/providers")
	g.GET("/status", a.providersStatus)
	g.GET("/models", a.listModels)
	g.POST("/proxy/images/generations", a.proxy("image"))
	g.POST("/proxy/videos/generations", a.proxy("video"))
	g.POST("/proxy/videos/edits", a.proxy("video"))
	g.POST("/proxy/audios/generations", a.proxy("audio"))
	g.GET("/proxy/tasks/:task_id", a.getProviderTask)
}

func (a *App) providersStatus(c *gin.Context) {
	gen := a.generation()
	llm := a.llm()
	genHealth, err := gen.Health(c.Request.Context())
	if err != nil {
		genHealth = map[string]any{"ok": false, "error": err.Error()}
	}
	c.JSON(http.StatusOK, gin.H{
		"generation": gin.H{"provider_id": gen.ID(), "health": genHealth},
		"llm":        gin.H{"provider_id": llm.ID(), "available": llm.Available()},
	})
}

func (a *App) proxy(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Body json.RawMessage `json:"body"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, 400, err)
			return
		}
		switch action {
		case "image":
			var body map[string]any
			if err := json.Unmarshal(req.Body, &body); err != nil {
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
			out, err := gen.CreateImage(c.Request.Context(), staged)
			if err != nil {
				fail(c, 502, err)
				return
			}
			c.JSON(http.StatusOK, out)
		case "video":
			var omni port.OmniVideoRequest
			if err := json.Unmarshal(req.Body, &omni); err != nil {
				fail(c, 400, fmt.Errorf("typed omni video request required: %w", err))
				return
			}
			gen, client, bare, profileID, err := a.omniVideoClient(omni.ModelProfile)
			if err != nil {
				fail(c, 400, err)
				return
			}
			omni.ModelProfile = profileID + "/" + bare
			staged, err := a.stageOmniRequest(c.Request.Context(), omni, client)
			if err != nil {
				fail(c, 502, err)
				return
			}
			task, err := gen.CreateOmniVideo(c.Request.Context(), staged)
			if err != nil {
				fail(c, 502, err)
				return
			}
			c.JSON(http.StatusOK, omniTaskEnvelope(task))
		case "audio":
			var audio port.AudioRequest
			if err := json.Unmarshal(req.Body, &audio); err != nil {
				fail(c, 400, fmt.Errorf("typed audio request required: %w", err))
				return
			}
			task, err := a.generation().CreateAudio(c.Request.Context(), audio)
			if err != nil {
				fail(c, 502, err)
				return
			}
			c.JSON(http.StatusOK, omniTaskEnvelope(task))
		default:
			fail(c, 400, fmt.Errorf("unknown proxy action %q", action))
		}
	}
}
