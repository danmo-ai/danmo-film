package httpapi

import (
	"fmt"
	"net/http"
	"runtime"
	"strings"

	"github.com/gin-gonic/gin"

	genadapt "github.com/danmo-ai/danmo-film/core/adapter/gen"
	llmadapt "github.com/danmo-ai/danmo-film/core/adapter/llm"
	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/runtimepaths"
)

func (a *App) registerSettings(r *gin.Engine) {
	g := r.Group("/api/settings")
	g.GET("", a.getSettings)
	g.PUT("", a.putSettings)
	g.GET("/system", a.getSettingsSystem)
	g.GET("/workspace-paths", a.getWorkspacePaths)
	g.GET("/llm/models", a.listLLMModels)
	g.GET("/llm/presets", a.listLLMPresets)
	g.POST("/llm/fetch-models", a.fetchLLMModels)
}

func (a *App) getSettings(c *gin.Context) {
	a.mu.RLock()
	s := config.PublicView(a.Settings)
	profiles := config.LLMProfiles(a.Settings)
	genProfiles := config.GenerationProfiles(a.Settings)
	imgProfiles := config.ImageProfiles(a.Settings)
	defaultModel := config.DefaultLLMModelID(a.Settings)
	genDefault := config.DefaultGenerationModelID(a.Settings)
	imgDefault := config.DefaultImageModelID(a.Settings)
	defCtx := config.DefaultLLMContextWindow(a.Settings)
	defMax := config.DefaultLLMMaxOutputTokens(a.Settings)
	defTemp := config.DefaultLLMTemperature(a.Settings)
	defTopP := config.DefaultLLMTopP(a.Settings)
	defThink := config.DefaultLLMThinkingMode(a.Settings)
	modelParams := config.ModelParamsToAny(config.LLMModelParamsMap(a.Settings))
	videoModelParams := config.OmniCapabilityToAny(config.OmniCapabilityMap(a.Settings))
	imageModelParams := config.ImageModelParamsToAny(config.ImageModelParamsMap(a.Settings))
	audioProfiles := config.AudioProfiles(a.Settings)
	audioDefault := config.DefaultAudioModelID(a.Settings)
	a.mu.RUnlock()
	providers := s.Map("providers")
	providers["llm_profiles"] = config.ProfilesToAny(maskProfiles(profiles))
	providers["llm_default_model"] = defaultModel
	providers["llm_default_context_window"] = defCtx
	providers["llm_default_max_output_tokens"] = defMax
	providers["llm_default_temperature"] = defTemp
	providers["llm_default_top_p"] = defTopP
	providers["llm_default_thinking_mode"] = defThink
	providers["llm_model_params"] = modelParams
	providers["video_model_params"] = videoModelParams
	providers["image_model_params"] = imageModelParams
	providers["generation_profiles"] = config.GenProfilesToAny(maskGenProfiles(genProfiles))
	providers["generation_default_model"] = genDefault
	providers["image_profiles"] = config.ImageProfilesToAny(maskGenProfiles(imgProfiles))
	providers["image_default_model"] = imgDefault
	providers["audio_profiles"] = config.AudioProfilesToAny(maskGenProfiles(audioProfiles))
	providers["audio_default_model"] = audioDefault
	c.JSON(http.StatusOK, gin.H{
		"providers": providers,
		"paths": gin.H{
			"settings_file": runtimepaths.SettingsPath(),
			"user_data_dir": runtimepaths.UserDataDir(),
			"workspace_dir": runtimepaths.WorkspaceDir(),
			"assets_root":   runtimepaths.FilmAssetsRoot(),
			"film_db":       runtimepaths.FilmDBPath(),
		},
		"catalog": providerCatalog(),
	})
}

func (a *App) listLLMPresets(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"items":              config.LLMProviderPresets(),
		"reasoning_dialects": config.ReasoningDialectOptions(),
		"protocols": []gin.H{
			{"value": "openai", "label": "OpenAI Chat"},
			{"value": "openai_responses", "label": "OpenAI Responses"},
			{"value": "anthropic", "label": "Anthropic Messages"},
		},
	})
}

func (a *App) listLLMModels(c *gin.Context) {
	a.mu.RLock()
	s := a.Settings
	a.mu.RUnlock()
	items := config.ListEnabledLLMModels(s)
	c.JSON(http.StatusOK, gin.H{
		"items":         items,
		"default_model": config.DefaultLLMModelID(s),
	})
}

type fetchLLMModelsReq struct {
	ProfileID string `json:"profile_id"`
	Protocol  string `json:"protocol"`
	BaseURL   string `json:"base_url"`
	APIKey    string `json:"api_key"`
}

func (a *App) fetchLLMModels(c *gin.Context) {
	var req fetchLLMModelsReq
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, 400, err)
		return
	}
	baseURL := strings.TrimSpace(req.BaseURL)
	protocol := strings.TrimSpace(req.Protocol)
	apiKey := strings.TrimSpace(req.APIKey)
	needSavedKey := apiKey == "" || apiKey == config.SecretSentinel
	if needSavedKey || baseURL == "" || protocol == "" {
		a.mu.RLock()
		profiles := config.LLMProfiles(a.Settings)
		a.mu.RUnlock()
		pid := strings.TrimSpace(req.ProfileID)
		for _, p := range profiles {
			match := pid != "" && p.ID == pid
			if !match && pid == "" && baseURL != "" && strings.TrimSpace(p.BaseURL) == baseURL {
				match = true
			}
			if !match {
				continue
			}
			if baseURL == "" {
				baseURL = p.BaseURL
			}
			if protocol == "" {
				protocol = p.Protocol
			}
			if needSavedKey {
				apiKey = p.APIKey
			}
			break
		}
	}
	if baseURL == "" {
		fail(c, 400, fmt.Errorf("base_url is required"))
		return
	}
	items, err := llmadapt.FetchRemoteModels(c.Request.Context(), protocol, baseURL, apiKey)
	if err != nil {
		fail(c, 502, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func maskProfiles(profiles []config.LLMProfile) []config.LLMProfile {
	out := make([]config.LLMProfile, len(profiles))
	copy(out, profiles)
	for i := range out {
		if strings.TrimSpace(out[i].APIKey) != "" {
			out[i].APIKey = config.SecretSentinel
		}
		out[i].Models = append([]config.LLMModel(nil), out[i].Models...)
	}
	return out
}

func maskGenProfiles(profiles []config.GenProfile) []config.GenProfile {
	out := make([]config.GenProfile, len(profiles))
	copy(out, profiles)
	for i := range out {
		if strings.TrimSpace(out[i].APIKey) != "" {
			out[i].APIKey = config.SecretSentinel
		}
		out[i].Models = append([]config.GenModel(nil), out[i].Models...)
	}
	return out
}

func (a *App) putSettings(c *gin.Context) {
	var incoming config.Settings
	if err := c.ShouldBindJSON(&incoming); err != nil {
		fail(c, 400, err)
		return
	}
	a.mu.RLock()
	existing := config.Clone(a.Settings)
	a.mu.RUnlock()
	merged := config.MergeIncoming(existing, incoming)

	if err := config.ValidateLLMProfiles(config.LLMProfiles(merged)); err != nil {
		fail(c, 400, err)
		return
	}

	llm, err := llmadapt.Resolve(merged)
	if err != nil {
		fail(c, 400, err)
		return
	}
	gen, err := genadapt.Resolve(merged)
	if err != nil {
		fail(c, 400, err)
		return
	}
	if err := config.Save(merged); err != nil {
		fail(c, 500, err)
		return
	}
	a.mu.Lock()
	a.Settings = merged
	a.LLM = llm
	a.Gen = gen
	a.mu.Unlock()

	c.JSON(http.StatusOK, gin.H{
		"success":          true,
		"restart_required": false,
		"generation":       gin.H{"provider_id": gen.ID()},
		"llm":              gin.H{"provider_id": llm.ID(), "available": llm.Available()},
	})
}

func (a *App) getSettingsSystem(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"env_ready":     true,
		"platform":      runtime.GOOS,
		"architecture":  runtime.GOARCH,
		"go_version":    runtime.Version(),
		"user_data_dir": runtimepaths.UserDataDir(),
		"workspace_dir": runtimepaths.WorkspaceDir(),
	})
}

func (a *App) getWorkspacePaths(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"settings_file": runtimepaths.SettingsPath(),
		"user_data_dir": runtimepaths.UserDataDir(),
		"workspace_dir": runtimepaths.WorkspaceDir(),
		"assets_root":   runtimepaths.FilmAssetsRoot(),
		"film_db":       runtimepaths.FilmDBPath(),
	})
}

func providerCatalog() []map[string]any {
	out := []map[string]any{
		{"id": "dashscope", "kind": "generation", "label": "阿里云 · Wan 3.0", "needs_api_key": true},
		{"id": "minimax", "kind": "generation", "label": "MiniMax · H3", "needs_api_key": true},
		{"id": "ltx", "kind": "generation", "label": "LTX · 2.5", "needs_api_key": true},
		{"id": "volcengine", "kind": "generation", "label": "火山引擎 · Seedance", "needs_api_key": true},
		{"id": "danmo-make", "kind": "image", "label": "Danmo Make", "needs_api_key": false},
		{"id": "dashscope", "kind": "image", "label": "阿里云", "needs_api_key": true},
		{"id": "minimax", "kind": "image", "label": "MiniMax", "needs_api_key": true},
		{"id": "openai", "kind": "image", "label": "OpenAI", "needs_api_key": true},
		{"id": "volcengine", "kind": "image", "label": "火山引擎 · Seedream", "needs_api_key": true},
		{"id": "danmo-make", "kind": "audio", "label": "Danmo Make", "needs_api_key": false},
		{"id": "minimax", "kind": "audio", "label": "MiniMax", "needs_api_key": true},
		{"id": "dashscope", "kind": "audio", "label": "阿里云 · Qwen TTS", "needs_api_key": true},
		{"id": "dashscope-token-plan", "kind": "audio", "label": "千问 Token Plan", "needs_api_key": true},
		{"id": "volcengine", "kind": "audio", "label": "火山引擎 · SeedAudio", "needs_api_key": true},
	}
	for _, p := range config.LLMProviderPresets() {
		out = append(out, map[string]any{
			"id":              p.ID,
			"kind":            "llm",
			"protocol":        p.Protocol,
			"label":           p.Label,
			"base_url":        p.BaseURL,
			"auth_style":      p.AuthStyle,
			"default_dialect": p.DefaultDialect,
			"models":          p.Models,
			"protocol_locked": !config.PresetAllowsProtocolEdit(p.ID),
		})
	}
	return out
}
