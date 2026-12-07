package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// scriptParseNormalize is the entry point for EXISTING scripts: prose gets a
// scene index by line reference (no rewriting), or an explicit instruction
// drives a rewrite with dialogue-drift reporting.
func (a *App) scriptParseNormalize(c *gin.Context) {
	var body struct {
		ScriptText  string `json:"script_text"`
		Title       string `json:"title"`
		Instruction string `json:"instruction"`
		Locale      string `json:"locale"`
		Model       string `json:"model"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, err)
		return
	}
	if !a.requireLLM(c) {
		return
	}
	result, err := scriptparse.NormalizeScript(c.Request.Context(), a.llm(), body.Model,
		body.ScriptText, body.Title, body.Instruction, localeFrom(c, body.Locale))
	if err != nil {
		fail(c, httpStatus(err), err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// scriptParseDirectorProfiles exposes the fixed directing presets so the
// workbench can offer them as a per-run choice.
func (a *App) scriptParseDirectorProfiles(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"profiles":      scriptparse.DirectorProfiles(),
		"visual_styles": scriptparse.VisualStyles(),
	})
}
