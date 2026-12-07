package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

func (a *App) productionVoicePresets(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": scriptparse.VoicePresets()})
}

func (a *App) productionVisualStyles(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": scriptparse.VisualStyles()})
}

// productionVoices lists one audio profile's live vendor voices for the cast
// voice selector. No local curated catalog.
func (a *App) productionVoices(c *gin.Context) {
	profileID := c.Query("profile_id")
	if profileID == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("profile_id required"))
		return
	}
	router, ok := a.generation().(interface {
		ListVoices(ctx context.Context, profileID string) ([]map[string]any, error)
	})
	if !ok {
		fail(c, http.StatusNotImplemented, fmt.Errorf("generation router does not expose voice lists"))
		return
	}
	voices, err := router.ListVoices(c.Request.Context(), profileID)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": voices})
}

func (a *App) productionBindVoice(c *gin.Context) {
	var body struct {
		CharacterID   string `json:"character_id"`
		ModelRef      string `json:"model_ref"`
		VendorVoiceID string `json:"vendor_voice_id"`
		Timbre        string `json:"timbre"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ref, err := a.productionService().BindCharacterVoice(c.Param("episode_id"), body.CharacterID, body.ModelRef, body.VendorVoiceID, body.Timbre)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"voice_ref": ref})
}

func (a *App) productionGenerateDialogueAudio(c *gin.Context) {
	if a.Assets == nil {
		fail(c, http.StatusNotImplemented, fmt.Errorf("asset store unavailable"))
		return
	}
	result, err := a.productionService().GenerateDialogueAudio(c.Request.Context(), c.Param("episode_id"), a.generation(), a.Assets)
	if err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *App) productionBindMusicBed(c *gin.Context) {
	var body struct {
		AssetID string  `json:"asset_id"`
		Gain    float64 `json:"gain"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := a.productionService().BindEpisodeMusicBed(c.Param("episode_id"), body.AssetID, body.Gain, a.Assets); err != nil {
		productionFail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "bound"})
}
