package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/runtimepaths"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

func (a *App) registerSeries(r *gin.Engine) {
	g := r.Group("/api/long-video")
	g.GET("/series", a.listSeries)
	g.POST("/series", a.createSeries)
	g.GET("/series/:series_id", a.getSeries)
	g.PUT("/series/:series_id", a.updateSeries)
	g.DELETE("/series/:series_id", a.deleteSeries)
	g.GET("/worlds", a.listPrevizWorlds)
	g.POST("/worlds", a.createPrevizWorld)
	g.GET("/series/:series_id/previz-world", a.getPrevizWorld)
	g.PUT("/series/:series_id/previz-world", a.putPrevizWorld)
	g.GET("/series/:series_id/episodes", a.listSeriesEpisodes)
	g.POST("/series/:series_id/episodes", a.createSeriesEpisode)
	g.PUT("/series/:series_id/episodes/:episode_id", a.updateSeriesEpisode)
	g.DELETE("/series/:series_id/episodes/:episode_id", a.unlinkSeriesEpisode)
	g.POST("/series/from-episode/:episode_id", a.convertEpisodeToSeries)
	g.POST("/series/:series_id/entities/delete", a.deleteSeriesEntity)
}

func (a *App) deleteSeriesEntity(c *gin.Context) {
	var body struct {
		Kind        string `json:"kind"`
		ID          string `json:"id"`
		ConfirmName string `json:"confirm_name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	kinds := map[string]string{
		"character": "production.character",
		"scene":     "production.location",
		"location":  "production.location",
		"prop":      "production.prop",
	}
	kind := kinds[body.Kind]
	if kind == "" || body.ID == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("entity kind and id are required"))
		return
	}
	workspace := runtimepaths.WorkspaceDir()
	backup, err := artifacts.DeleteEntity(workspace, c.Param("series_id"), kind, body.ID, body.ConfirmName, func(id, dest string) error {
		if a.Assets == nil {
			return nil
		}
		_, err := a.Assets.Archive(id, dest)
		return err
	})
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "backup": backup})
}

func (a *App) listSeries(c *gin.Context) {
	if a.Series == nil {
		c.JSON(http.StatusOK, gin.H{"items": []any{}})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	items, err := a.Series.List(limit)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if items == nil {
		items = []port.SeriesSummary{}
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (a *App) createSeries(c *gin.Context) {
	if a.Series == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	var body struct {
		Title string         `json:"title"`
		State map[string]any `json:"state"`
	}
	_ = c.ShouldBindJSON(&body)
	row, err := a.Series.Create(body.Title, body.State)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusCreated, row)
}

func (a *App) getSeries(c *gin.Context) {
	if a.Series == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	row, err := a.Series.Get(c.Param("series_id"))
	if err != nil {
		fail(c, 500, err)
		return
	}
	if row == nil {
		c.JSON(404, gin.H{"detail": "series not found"})
		return
	}
	c.JSON(http.StatusOK, row)
}

func (a *App) updateSeries(c *gin.Context) {
	if a.Series == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	var body struct {
		Title *string        `json:"title"`
		State map[string]any `json:"state"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	row, err := a.Series.Update(c.Param("series_id"), body.Title, body.State)
	if err != nil {
		failStore(c, err)
		return
	}
	if row == nil {
		c.JSON(404, gin.H{"detail": "series not found"})
		return
	}
	c.JSON(http.StatusOK, row)
}

func (a *App) deleteSeries(c *gin.Context) {
	if a.Series == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	ok, err := a.Series.Delete(c.Param("series_id"))
	if err != nil {
		fail(c, 409, err)
		return
	}
	if !ok {
		c.JSON(404, gin.H{"detail": "series not found"})
		return
	}
	c.Status(http.StatusNoContent)
}

func (a *App) listSeriesEpisodes(c *gin.Context) {
	if a.Series == nil {
		c.JSON(http.StatusOK, gin.H{"items": []any{}})
		return
	}
	sid := c.Param("series_id")
	if row, _ := a.Series.Get(sid); row == nil {
		c.JSON(404, gin.H{"detail": "series not found"})
		return
	}
	items, err := a.Series.ListEpisodes(sid)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if items == nil {
		items = []port.SeriesEpisodeSummary{}
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (a *App) createSeriesEpisode(c *gin.Context) {
	if a.Series == nil || a.Episodes == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	sid := c.Param("series_id")
	series, err := a.Series.Get(sid)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if series == nil {
		c.JSON(404, gin.H{"detail": "series not found"})
		return
	}
	var body struct {
		Title         string         `json:"title"`
		SeasonNumber  int            `json:"season_number"`
		EpisodeNumber int            `json:"episode_number"`
		State         map[string]any `json:"state"`
	}
	_ = c.ShouldBindJSON(&body)
	seasonNum := body.SeasonNumber
	if seasonNum < 1 {
		if v, ok := body.State["season_number"]; ok {
			switch n := v.(type) {
			case float64:
				seasonNum = int(n)
			case int:
				seasonNum = n
			}
		}
	}
	if seasonNum < 1 {
		seasonNum = 1
	}
	num := body.EpisodeNumber
	if num < 1 {
		num, err = a.Series.NextEpisodeNumber(sid, seasonNum)
		if err != nil {
			fail(c, 500, err)
			return
		}
	}
	title := body.Title
	if title == "" {
		title = fmt.Sprintf("第 %d 集", num)
	}
	// episode shells carry index/pointer fields only. Content (script,
	// shots, entities, takes, EDL) lives in artifacts/production files keyed by refs.
	state := map[string]any{
		"series_id":      sid,
		"season_number":  seasonNum,
		"episode_number": num,
		"title":          title,
	}

	episode, err := a.Episodes.Create(title, state)
	if err != nil {
		failStore(c, err)
		return
	}
	ep := &port.SeriesEpisodeSummary{
		SeriesID: sid, EpisodeID: episode.ID, SeasonNumber: seasonNum,
		EpisodeNumber: num, Title: title, CreatedAt: episode.CreatedAt, UpdatedAt: episode.UpdatedAt,
	}
	c.JSON(http.StatusCreated, gin.H{
		"membership": ep,
		"episode":    episode,
	})
}

func (a *App) updateSeriesEpisode(c *gin.Context) {
	if a.Series == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	var body struct {
		Title         *string `json:"title"`
		EpisodeNumber *int    `json:"episode_number"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	if body.Title == nil && body.EpisodeNumber == nil {
		fail(c, 400, fmt.Errorf("title or episode_number required"))
		return
	}
	if a.Episodes == nil {
		fail(c, 501, fmt.Errorf("episode store unavailable"))
		return
	}
	episodeID := c.Param("episode_id")
	existing, err := a.Episodes.Get(episodeID)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if existing == nil || existing.SeriesID != c.Param("series_id") {
		c.JSON(404, gin.H{"detail": "episode not found"})
		return
	}
	if body.EpisodeNumber != nil {
		if *body.EpisodeNumber < 1 {
			fail(c, 400, fmt.Errorf("episode number must be >= 1"))
			return
		}
		if _, err := a.Episodes.Renumber(episodeID, *body.EpisodeNumber); err != nil {
			failStore(c, err)
			return
		}
	}
	if body.Title != nil {
		if _, err := a.Episodes.Update(episodeID, body.Title, nil); err != nil {
			failStore(c, err)
			return
		}
	}
	episode, err := a.Episodes.Get(episodeID)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if episode == nil || episode.SeriesID != c.Param("series_id") {
		c.JSON(404, gin.H{"detail": "episode not found"})
		return
	}
	chapterTitle := ""
	if v, ok := episode.State["chapter_title"].(string); ok {
		chapterTitle = strings.TrimSpace(v)
	}
	c.JSON(http.StatusOK, port.SeriesEpisodeSummary{
		SeriesID: episode.SeriesID, EpisodeID: episode.ID, SeasonNumber: episode.SeasonNumber,
		EpisodeNumber: episode.EpisodeNumber, Title: episode.Title,
		ChapterTitle: chapterTitle, CreatedAt: episode.CreatedAt, UpdatedAt: episode.UpdatedAt,
	})
}

func (a *App) unlinkSeriesEpisode(c *gin.Context) {
	if a.Episodes == nil {
		fail(c, 501, fmt.Errorf("episode store unavailable"))
		return
	}
	episode, err := a.Episodes.Get(c.Param("episode_id"))
	if err != nil {
		fail(c, 500, err)
		return
	}
	if episode == nil || episode.SeriesID != c.Param("series_id") {
		c.JSON(404, gin.H{"detail": "episode not found"})
		return
	}
	ok, err := a.Episodes.Delete(c.Param("episode_id"))
	if err != nil {
		fail(c, 500, err)
		return
	}
	if !ok {
		c.JSON(404, gin.H{"detail": "episode not found"})
		return
	}
	c.Status(http.StatusNoContent)
}

func (a *App) convertEpisodeToSeries(c *gin.Context) {
	if a.Series == nil || a.Episodes == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	pid := c.Param("episode_id")
	episode, err := a.Episodes.Get(pid)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if episode == nil {
		c.JSON(404, gin.H{"detail": "long video episode not found"})
		return
	}
	if existing, _, _ := a.Series.FindSeriesByEpisode(pid); existing != nil {
		c.JSON(409, gin.H{"detail": "episode already belongs to a series", "series_id": existing.ID})
		return
	}
	c.JSON(409, gin.H{"detail": "episodes must be created inside a series season"})
}
