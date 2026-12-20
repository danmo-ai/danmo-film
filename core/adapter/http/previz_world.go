package httpapi

import (
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/runtimepaths"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

func (a *App) getPrevizWorld(c *gin.Context) {
	detail, err := a.Series.Get(c.Param("series_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	world, err := scriptparse.PrevizWorldFromSeries(runtimepaths.WorkspaceDir(), detail, nil)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"world": world})
}

func (a *App) putPrevizWorld(c *gin.Context) {
	var body struct {
		WorldID string `json:"world_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	body.WorldID = strings.TrimSpace(body.WorldID)
	if err := scriptparse.ValidatePrevizID(body.WorldID); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	detail, err := a.Series.Get(c.Param("series_id"))
	if err != nil {
		productionFail(c, err)
		return
	}
	workspace := runtimepaths.WorkspaceDir()
	root, err := scriptparse.PrevizWorldDir(workspace, body.WorldID)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if _, err := os.Stat(root); os.IsNotExist(err) {
		if _, createErr := scriptparse.CreatePrevizWorld(workspace, body.WorldID); createErr != nil {
			fail(c, http.StatusBadRequest, createErr)
			return
		}
	} else if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	state := map[string]any{}
	for k, v := range detail.State {
		state[k] = v
	}
	state["world_id"] = body.WorldID
	candidate := *detail
	candidate.State = state
	world, err := scriptparse.PrevizWorldFromSeries(workspace, &candidate, nil)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	updated, err := a.Series.Update(detail.ID, nil, state)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"world_id":     updated.State["world_id"],
		"root":         world.Root,
		"blend":        world.Blend,
		"read_only":    world.ReadOnly,
		"status":       world.Compatibility,
		"version":      world.Version,
		"content_hash": world.ContentHash,
	})
}

type previzWorldSeriesBinding struct {
	SeriesID string `json:"series_id"`
	Title    string `json:"title"`
}

type previzWorldListItem struct {
	scriptparse.PrevizWorldSummary
	BoundSeries []previzWorldSeriesBinding `json:"bound_series"`
}

func (a *App) listPrevizWorlds(c *gin.Context) {
	worlds, err := scriptparse.ListPrevizWorlds(runtimepaths.WorkspaceDir())
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	bindings := map[string][]previzWorldSeriesBinding{}
	if a.Series != nil {
		if summaries, listErr := a.Series.List(200); listErr == nil {
			for _, summary := range summaries {
				detail, getErr := a.Series.Get(summary.ID)
				if getErr != nil || detail == nil {
					continue
				}
				worldID, _ := detail.State["world_id"].(string)
				if worldID == "" {
					continue
				}
				bindings[worldID] = append(bindings[worldID], previzWorldSeriesBinding{SeriesID: detail.ID, Title: detail.Title})
			}
		}
	}
	items := make([]previzWorldListItem, 0, len(worlds))
	for _, world := range worlds {
		items = append(items, previzWorldListItem{PrevizWorldSummary: world, BoundSeries: bindings[world.WorldID]})
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (a *App) createPrevizWorld(c *gin.Context) {
	var body struct {
		WorldID string `json:"world_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	body.WorldID = strings.TrimSpace(body.WorldID)
	world, err := scriptparse.CreatePrevizWorld(runtimepaths.WorkspaceDir(), body.WorldID)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, previzWorldListItem{PrevizWorldSummary: *world, BoundSeries: []previzWorldSeriesBinding{}})
}
