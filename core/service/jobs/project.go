package jobs

import (
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// Projector writes a finished generation back into the episode/series state so
// a completed asset is never stranded in the provider. It is idempotent: the
// same asset id written twice yields the same state, and a keyframe take is
// only appended when the job phase is a storyboard keyframe.
type Projector struct {
	Episodes port.EpisodeStore
	Series   port.SeriesStore
	// Now is the take timestamp source; tests inject a fixed value.
	Now func() string
}

func (p *Projector) now() string {
	if p != nil && p.Now != nil {
		return p.Now()
	}
	return ""
}

// Apply projects the first result asset onto the job target. Unknown targets
// are a no-op so preview frames and ad-hoc generations stay purely asset-level.
func (p *Projector) Apply(job *port.Job, assetIDs []string) error {
	if p == nil || job == nil || len(assetIDs) == 0 {
		return nil
	}
	target := job.Target
	if len(target) == 0 {
		return nil
	}
	assetID := strings.TrimSpace(assetIDs[0])
	if assetID == "" {
		return nil
	}
	phase := strings.TrimSpace(job.Phase)
	if phase == "" {
		phase = targetText(target, "long_video_phase")
	}
	projection := projectionOf(target, phase)
	if projection == nil {
		return nil
	}
	projection.model = job.ModelProfile
	projection.takeID = "take_" + job.ID
	projection.createdAt = p.now()
	var firstErr error
	if p.Episodes != nil && job.EpisodeID != "" {
		if err := p.mutateEpisode(job.EpisodeID, projection, assetID); err != nil {
			firstErr = err
		}
	}
	if p.Series != nil && job.SeriesID != "" {
		if err := p.mutateSeries(job.SeriesID, projection, assetID); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

type projection struct {
	characterID   string
	identity      string
	characterLook string
	sceneID       string
	sceneLookID   string
	propID        string
	shotID        string
	keyframe      bool
	model         string
	takeID        string
	createdAt     string
}

func projectionOf(target map[string]any, phase string) *projection {
	row := &projection{
		characterID:   targetText(target, "cast_character_id"),
		identity:      targetText(target, "cast_identity_angle"),
		characterLook: targetText(target, "cast_look_id"),
		sceneID:       targetText(target, "scene_id"),
		sceneLookID:   targetText(target, "scene_look_id"),
		propID:        targetText(target, "prop_id"),
		shotID:        targetText(target, "long_video_shot_id"),
	}
	if phase == "keyframe" && row.shotID != "" {
		row.keyframe = true
	}
	if row.characterID == "" && row.sceneID == "" && row.propID == "" && !row.keyframe {
		return nil
	}
	return row
}

func (p *Projector) mutateEpisode(episodeID string, row *projection, assetID string) error {
	detail, err := p.Episodes.Get(episodeID)
	if err != nil || detail == nil || detail.State == nil {
		return err
	}
	if !applyProjection(detail.State, row, assetID) {
		return nil
	}
	_, err = p.Episodes.Update(episodeID, nil, detail.State)
	return err
}

func (p *Projector) mutateSeries(seriesID string, row *projection, assetID string) error {
	detail, err := p.Series.Get(seriesID)
	if err != nil || detail == nil || detail.State == nil {
		return err
	}
	if !applyProjection(detail.State, row, assetID) {
		return nil
	}
	_, err = p.Series.Update(seriesID, nil, detail.State)
	return err
}

// applyProjection mutates state in place and reports whether anything changed.
func applyProjection(state map[string]any, row *projection, assetID string) bool {
	if state == nil {
		return false
	}
	changed := false
	if row.characterID != "" {
		if ch := findRowByID(state["characters"], row.characterID); ch != nil {
			if row.identity != "" && applyIdentityView(ch, row.identity, assetID) {
				changed = true
			}
			if row.characterLook != "" && applyCharacterLook(ch, row.characterLook, assetID) {
				changed = true
			}
		}
	}
	if row.sceneID != "" {
		if sc := findRowByID(state["scenes"], row.sceneID); sc != nil {
			lookID := row.sceneLookID
			if lookID == "" {
				lookID = textOf(sc["default_look_id"])
			}
			if lookID != "" && applySceneLook(sc, lookID, assetID) {
				changed = true
			}
		}
	}
	if row.propID != "" {
		if prop := findRowByID(state["props"], row.propID); prop != nil {
			if textOf(prop["reference_asset_id"]) != assetID {
				prop["reference_asset_id"] = assetID
				changed = true
			}
		}
	}
	if row.keyframe {
		if shot := findRowByID(state["shots"], row.shotID); shot != nil {
			if applyShotKeyframe(shot, row, assetID) {
				changed = true
			}
		}
	}
	return changed
}

func applyIdentityView(character map[string]any, angle, assetID string) bool {
	sheet, _ := character["identity_sheet"].(map[string]any)
	if sheet == nil {
		sheet = map[string]any{"master_angle": "front", "views": []any{}}
		character["identity_sheet"] = sheet
	}
	views, _ := sheet["views"].([]any)
	for _, raw := range views {
		view, _ := raw.(map[string]any)
		if view == nil || textOf(view["angle"]) != angle {
			continue
		}
		if textOf(view["asset_id"]) == assetID {
			return false
		}
		view["asset_id"] = assetID
		return true
	}
	sheet["views"] = append(views, map[string]any{"angle": angle, "asset_id": assetID})
	return true
}

func applyCharacterLook(character map[string]any, lookID, assetID string) bool {
	look := findRowByID(character["looks"], lookID)
	if look == nil {
		return false
	}
	return setStringField(look, "wardrobe_ref_asset_id", assetID)
}

func applySceneLook(scene map[string]any, lookID, assetID string) bool {
	look := findRowByID(scene["looks"], lookID)
	if look == nil {
		return false
	}
	return setStringField(look, "reference_asset_id", assetID)
}

func applyShotKeyframe(shot map[string]any, row *projection, assetID string) bool {
	takes, _ := shot["keyframe_takes"].([]any)
	takeID := row.takeID
	if takeID == "" {
		takeID = "take_" + assetID
	}
	changed := false
	for _, raw := range takes {
		take, _ := raw.(map[string]any)
		if take == nil {
			continue
		}
		if take["selected"] != false {
			take["selected"] = false
			changed = true
		}
	}
	take := map[string]any{
		"take_id": takeID, "kind": "keyframe", "asset_id": assetID,
		"selected": true, "created_at": row.createdAt, "model": row.model,
	}
	if len(takes) == 0 || !takeExists(takes, takeID) {
		takes = append(takes, take)
		changed = true
	}
	if len(takes) > 12 {
		takes = takes[len(takes)-12:]
	}
	shot["keyframe_takes"] = takes
	if textOf(shot["selected_keyframe_take_id"]) != takeID {
		shot["selected_keyframe_take_id"] = takeID
		changed = true
	}
	if setStringField(shot, "keyframe_asset_id", assetID) {
		changed = true
	}
	if textOf(shot["segment_asset_id"]) != "" {
		shot["status"] = "segment_ready"
	} else {
		shot["status"] = "keyframe_ready"
	}
	delete(shot, "error")
	shot["stale"] = false
	return changed
}

func takeExists(takes []any, takeID string) bool {
	for _, raw := range takes {
		if take, _ := raw.(map[string]any); take != nil && textOf(take["take_id"]) == takeID {
			return true
		}
	}
	return false
}

func setStringField(row map[string]any, key, value string) bool {
	if textOf(row[key]) == value {
		return false
	}
	row[key] = value
	return true
}

func findRowByID(list any, id string) map[string]any {
	if id == "" {
		return nil
	}
	rows, _ := list.([]any)
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if row != nil && textOf(row["id"]) == id {
			return row
		}
	}
	return nil
}

func targetText(target map[string]any, key string) string {
	if target == nil {
		return ""
	}
	return textOf(target[key])
}

func textOf(value any) string {
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return strings.TrimSpace(s)
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
