package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/runtimepaths"
)

type App struct {
	mu         sync.RWMutex
	Settings   config.Settings
	Assets     port.AssetStore
	Episodes   port.EpisodeStore
	Series     port.SeriesStore
	Activity   port.ActivityStore
	ModelCalls port.ModelCallStore
	Jobs       port.JobStore
	Records    port.ProductionStore
	Gen        port.GenerationProvider
	LLM        port.LLMProvider
}

func (a *App) generation() port.GenerationProvider {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.Gen
}

// Generation exposes the live provider for the background job reconciler:
// Settings changes swap Gen, so callers must resolve it per tick.
func (a *App) Generation() port.GenerationProvider { return a.generation() }

func (a *App) llm() port.LLMProvider {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.LLM
}

func (a *App) loggedLLM(episodeID, operation string) port.LLMProvider {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return &loggedLLMProvider{inner: a.LLM, app: a, episodeID: episodeID, operation: operation}
}

func NewRouter(app *App) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	// Routes that resolve an :episode_id share the production LLM service; give
	// its log rows the same episode scope as the route.
	r.Use(func(c *gin.Context) {
		if episodeID := c.Param("episode_id"); episodeID != "" {
			c.Request = c.Request.WithContext(withLLMEpisode(c.Request.Context(), episodeID))
		}
		c.Next()
	})
	r.Use(cors())

	r.GET("/api/system/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"ok": true, "product": "danmo-film",
			"user_data_dir": runtimepaths.UserDataDir(),
			"workspace_dir": runtimepaths.WorkspaceDir(),
			"go_version":    runtime.Version(),
		})
	})
	app.registerAssets(r)
	app.registerGeneration(r)
	app.registerJobs(r)
	app.registerProviders(r)
	app.registerEpisodes(r)
	app.registerSeries(r)
	app.registerNovelAdaptations(r)
	app.registerProductions(r)
	app.registerMedia(r)
	app.registerScriptParse(r)
	r.GET("/api/model-logs", app.listModelCalls)
	r.GET("/api/model-logs/runs", app.listModelCallRuns)
	r.GET("/api/model-logs/:call_id", app.getModelCall)
	app.registerSettings(r)
	app.registerMakeSettingsProxy(r)

	dist := filepath.Join("out", "frontend", "dist")
	if st, err := os.Stat(dist); err == nil && st.IsDir() {
		r.Static("/assets", filepath.Join(dist, "assets"))
		r.NoRoute(func(c *gin.Context) {
			if strings.HasPrefix(c.Request.URL.Path, "/api/") {
				c.JSON(http.StatusNotFound, gin.H{"detail": "not found"})
				return
			}
			c.File(filepath.Join(dist, "index.html"))
		})
	}
	return r
}

func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "*")
		c.Header("Access-Control-Allow-Headers", "*")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}
}

func fail(c *gin.Context, status int, err error) {
	c.JSON(status, gin.H{"detail": err.Error()})
}

func failStore(c *gin.Context, err error) {
	fail(c, http.StatusInternalServerError, err)
}

func localeFrom(c *gin.Context, explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return strings.TrimSpace(explicit)
	}
	al := strings.ToLower(c.GetHeader("Accept-Language"))
	if strings.HasPrefix(al, "zh") {
		return "zh"
	}
	return "en"
}
