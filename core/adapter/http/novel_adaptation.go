package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/runtimepaths"
	"github.com/danmo-ai/danmo-film/core/service/noveladapt"
)

func (a *App) novelService() *noveladapt.Service {
	return noveladapt.New(runtimepaths.WorkspaceDir(), a.V4, a.Projects, a.Series, a.llm(), a.ModelCalls)
}

func (a *App) registerNovelAdaptations(r *gin.Engine) {
	g := r.Group("/api/novel-adaptations")
	g.POST("/import", a.novelImport)
	g.GET("/series/:series_id/sources", a.novelListSources)
	g.POST("/bible", a.novelExtractBible)
	g.POST("/plan", a.novelBuildPlan)
	g.POST("/plan/approve", a.novelApprovePlan)
	g.POST("/candidate", a.novelGenerateCandidate)
	g.GET("/candidates/:candidate_id/script", a.novelCandidateScript)
	g.POST("/candidate/audit", a.novelAuditCandidate)
	g.POST("/cross-audit", a.novelCrossAudit)
	g.POST("/candidate/repair", a.novelRepairCandidate)
	g.POST("/lock", a.novelSelectAndLock)
	g.POST("/lock/revise", a.novelReviseLock)
	g.POST("/write-season", a.novelWriteSeason)
	g.GET("/series/:series_id/aggregates/:kind", a.novelListAggregates)
}

func (a *App) requireNovelDeps(c *gin.Context) bool {
	if a.V4 == nil || a.Projects == nil || a.Series == nil {
		fail(c, http.StatusNotImplemented, fmt.Errorf("v4 stores unavailable"))
		return false
	}
	return true
}

func (a *App) novelImport(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID   string                       `json:"series_id"`
		Title      string                       `json:"title"`
		Text       string                       `json:"text"`
		ImportKind string                       `json:"import_kind"`
		Locale     string                       `json:"locale"`
		Chapters   []noveladapt.ChapterBoundary `json:"chapters"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	result, err := a.novelService().ImportSource(body.SeriesID, body.Title, body.Text, body.ImportKind, localeFrom(c, body.Locale), body.Chapters)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusCreated, result)
}

func (a *App) novelListSources(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	rows, err := a.V4.ListAggregates(port.AggNovelSource, c.Param("series_id"), "", 100)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": rows})
}

func (a *App) novelExtractBible(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID string `json:"series_id"`
		SourceID string `json:"source_id"`
		Model    string `json:"model"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	result, err := a.novelService().ExtractBible(c.Request.Context(), body.SeriesID, body.SourceID, body.Model)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *App) novelBuildPlan(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID string                `json:"series_id"`
		BibleID  string                `json:"bible_id"`
		Model    string                `json:"model"`
		Config   noveladapt.PlanConfig `json:"config"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	result, err := a.novelService().BuildPlan(c.Request.Context(), body.SeriesID, body.BibleID, body.Model, body.Config)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *App) novelApprovePlan(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID   string `json:"series_id"`
		PlanID     string `json:"plan_id"`
		Version    string `json:"version"`
		Hash       string `json:"hash"`
		ApprovedBy string `json:"approved_by"`
		Note       string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	approval, err := a.novelService().ApprovePlan(body.SeriesID, body.PlanID, body.Version, body.Hash, body.ApprovedBy, body.Note)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, approval)
}

func (a *App) novelGenerateCandidate(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID      string `json:"series_id"`
		PlanID        string `json:"plan_id"`
		EpisodeNumber int    `json:"episode_number"`
		Model         string `json:"model"`
		Route         string `json:"route"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	result, err := a.novelService().GenerateCandidate(c.Request.Context(), body.SeriesID, body.PlanID, body.EpisodeNumber, body.Model, body.Route)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *App) novelCandidateScript(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	md, err := a.novelService().CandidateScriptMD(c.Param("candidate_id"))
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"script_md": md})
}

func (a *App) novelAuditCandidate(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID    string `json:"series_id"`
		CandidateID string `json:"candidate_id"`
		Model       string `json:"model"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	result, err := a.novelService().AuditCandidate(c.Request.Context(), body.SeriesID, body.CandidateID, body.Model)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *App) novelCrossAudit(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID string `json:"series_id"`
		PlanID   string `json:"plan_id"`
		Model    string `json:"model"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	result, err := a.novelService().AuditCrossEpisode(c.Request.Context(), body.SeriesID, body.PlanID, body.Model)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *App) novelRepairCandidate(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID     string   `json:"series_id"`
		CandidateID  string   `json:"candidate_id"`
		Model        string   `json:"model"`
		BaseRevision int      `json:"base_revision"`
		AuditRunID   string   `json:"audit_run_id"`
		FindingIDs   []string `json:"finding_ids"`
		UserNote     string   `json:"user_note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	result, err := a.novelService().RepairCandidate(c.Request.Context(), body.SeriesID, body.CandidateID, body.Model, body.BaseRevision, body.AuditRunID, body.FindingIDs, body.UserNote)
	if err != nil {
		if strings.Contains(err.Error(), "revision conflict") {
			fail(c, http.StatusConflict, err)
			return
		}
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *App) novelSelectAndLock(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID string                      `json:"series_id"`
		PlanID   string                      `json:"plan_id"`
		Entries  []noveladapt.SelectionEntry `json:"entries"`
		LockedBy string                      `json:"locked_by"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	results, err := a.novelService().SelectAndLock(body.SeriesID, body.PlanID, body.Entries, body.LockedBy)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"locks": results})
}

func (a *App) novelWriteSeason(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID       string                    `json:"series_id"`
		SeasonNumber   int                       `json:"season_number"`
		Writes         []noveladapt.WriteEpisode `json:"writes"`
		ConfirmReplace bool                      `json:"confirm_replace"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	eps, err := a.novelService().WriteToSeason(body.SeriesID, body.SeasonNumber, body.Writes, body.ConfirmReplace)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"episodes": eps})
}

// novelReviseLock publishes a new immutable locked_script version for a
// produced episode (pure reorder or scene edit). Production re-entry stays on
// the locked_vnext impact path; this route never touches production state.
func (a *App) novelReviseLock(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	var body struct {
		SeriesID  string `json:"series_id"`
		EpisodeID string `json:"episode_id"`
		ScriptMD  string `json:"script_md"`
		RevisedBy string `json:"revised_by"`
		Note      string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	ref, err := a.novelService().ReviseLockedScript(body.SeriesID, body.EpisodeID, body.ScriptMD, body.RevisedBy, body.Note)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"lock_ref": ref})
}

func (a *App) novelListAggregates(c *gin.Context) {
	if !a.requireNovelDeps(c) {
		return
	}
	kind := c.Param("kind")
	if !port.KnownV4Kind(kind) {
		fail(c, 400, fmt.Errorf("unknown aggregate kind %q", kind))
		return
	}
	rows, err := a.V4.ListAggregates(kind, c.Param("series_id"), c.Query("episode_id"), 200)
	if err != nil {
		failStore(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": rows})
}
