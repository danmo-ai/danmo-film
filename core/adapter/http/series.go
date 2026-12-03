package httpapi

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/port"
)

func (a *App) registerSeries(r *gin.Engine) {
	g := r.Group("/api/long-video")
	g.GET("/series", a.listSeries)
	g.POST("/series", a.createSeries)
	g.GET("/series/:series_id", a.getSeries)
	g.PUT("/series/:series_id", a.updateSeries)
	g.DELETE("/series/:series_id", a.deleteSeries)
	g.GET("/series/:series_id/episodes", a.listSeriesEpisodes)
	g.POST("/series/:series_id/episodes", a.createSeriesEpisode)
	g.PUT("/series/:series_id/episodes/:project_id", a.updateSeriesEpisode)
	g.DELETE("/series/:series_id/episodes/:project_id", a.unlinkSeriesEpisode)
	g.POST("/series/from-project/:project_id", a.convertProjectToSeries)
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
	if a.Series == nil || a.Projects == nil {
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
	if series.Incompatible {
		failStore(c, port.NewIncompatibleError("series", sid))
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
	// v4 episode shells carry index/pointer fields only. Content (script,
	// shots, entities, takes, EDL) lives in artifacts/v4 files keyed by refs.
	state := map[string]any{
		"version":        port.V4SchemaVersion,
		"series_id":      sid,
		"season_number":  seasonNum,
		"episode_number": num,
		"title":          title,
	}

	project, err := a.Projects.Create(title, state)
	if err != nil {
		failStore(c, err)
		return
	}
	ep, err := a.Series.AddEpisode(sid, project.ID, title, seasonNum, num)
	if err != nil {
		_, _ = a.Projects.Delete(project.ID)
		failStore(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"episode": ep,
		"project": project,
	})
}

func (a *App) updateSeriesEpisode(c *gin.Context) {
	if a.Series == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	ep, err := a.Series.UpdateEpisodeTitle(c.Param("series_id"), c.Param("project_id"), body.Title)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if ep == nil {
		c.JSON(404, gin.H{"detail": "episode not found"})
		return
	}
	c.JSON(http.StatusOK, ep)
}

func (a *App) unlinkSeriesEpisode(c *gin.Context) {
	if a.Series == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	ok, err := a.Series.RemoveEpisode(c.Param("series_id"), c.Param("project_id"))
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

func (a *App) convertProjectToSeries(c *gin.Context) {
	if a.Series == nil || a.Projects == nil {
		fail(c, 501, fmt.Errorf("series store unavailable"))
		return
	}
	pid := c.Param("project_id")
	project, err := a.Projects.Get(pid)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if project == nil {
		c.JSON(404, gin.H{"detail": "long video project not found"})
		return
	}
	if project.Incompatible {
		failStore(c, port.NewIncompatibleError("project", pid))
		return
	}
	if existing, _, _ := a.Series.FindSeriesByEpisode(pid); existing != nil {
		c.JSON(409, gin.H{"detail": "project already belongs to a series", "series_id": existing.ID})
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	_ = c.ShouldBindJSON(&body)
	title := body.Title
	if title == "" {
		title = project.Title
	}
	// v4 series shells carry seasons and pointers only; entities live in
	// artifacts/v4 files. Legacy roster/model fields are not migrated.
	series, err := a.Series.Create(title, map[string]any{"version": port.V4SchemaVersion})
	if err != nil {
		failStore(c, err)
		return
	}
	nextState := project.State
	if nextState == nil {
		nextState = map[string]any{}
	}
	nextState["version"] = port.V4SchemaVersion
	nextState["series_id"] = series.ID
	nextState["season_number"] = 1
	nextState["episode_number"] = 1
	updated, err := a.Projects.Update(pid, nil, nextState)
	if err != nil {
		_, _ = a.Series.Delete(series.ID)
		failStore(c, err)
		return
	}
	epTitle := project.Title
	if epTitle == "" {
		epTitle = "第 1 集"
	}
	ep, err := a.Series.AddEpisode(series.ID, pid, epTitle, 1, 1)
	if err != nil {
		fail(c, 500, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"series":  series,
		"episode": ep,
		"project": updated,
	})
}
