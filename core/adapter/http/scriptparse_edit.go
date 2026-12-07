package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/gin-gonic/gin"
)

func (a *App) scriptParseEditShot(c *gin.Context) {
	var body struct {
		EpisodeID string          `json:"episode_id"`
		Edit      json.RawMessage `json:"edit"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.Edit) == 0 {
		fail(c, http.StatusBadRequest, fmt.Errorf("episode_id and edit required"))
		return
	}
	pipe, err := a.loadEpisodePipeline(body.EpisodeID)
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	var edit scriptparse.ShotProductionEdit
	if err := json.Unmarshal(body.Edit, &edit); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := scriptparse.EditShotProduction(pipe, c.Param("shot_id"), edit); err != nil {
		fail(c, http.StatusConflict, err)
		return
	}
	if err := persistPipelineReview(pipe, scriptparse.StageBlueprint); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if _, err := a.saveEpisodePipeline(body.EpisodeID, pipe); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	// Mirror the production edit into the shot artifacts and re-open Gate 2.
	if a.Records != nil && a.Series != nil {
		if episode, err := a.Episodes.Get(body.EpisodeID); err == nil && episode != nil &&
			strings.TrimSpace(asStringState(episode.State["series_id"])) != "" {
			if _, err := a.productionService().SyncShotEdit(body.EpisodeID, c.Param("shot_id")); err != nil {
				fail(c, http.StatusInternalServerError, err)
				return
			}
		}
	}
	c.JSON(http.StatusOK, a.pipelineResponse(pipe, body.EpisodeID))
}
