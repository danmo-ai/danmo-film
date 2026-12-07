// Package previz builds the vendor-neutral Blender hand-off from Film's locked
// spatial shots. It never calls an image/video provider.
package previz

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

type Manifest struct {
	SchemaVersion string `json:"schema_version"`
	Contract      string `json:"contract_version"`
	// SeriesID/EpisodeID scope the shared Blender asset library. A series
	// library is reused by every episode; an episode file only links it.
	SeriesID     string                   `json:"series_id,omitempty"`
	EpisodeID    string                   `json:"episode_id,omitempty"`
	AssetLibrary string                   `json:"asset_library,omitempty"`
	FPS          int                      `json:"fps"`
	Width        int                      `json:"width"`
	Height       int                      `json:"height"`
	Spaces       []scriptparse.SceneSpace `json:"spaces"`
	Shots        []Shot                   `json:"shots"`
}

// AttachAssetLibrary scopes a manifest to the series-level Blender library.
// The path is derived from the workspace so every episode of one series links
// the same .blend instead of copying its sets.
func (m *Manifest) AttachAssetLibrary(workspace, seriesID, episodeID string) {
	if m == nil || strings.TrimSpace(workspace) == "" || strings.TrimSpace(seriesID) == "" {
		return
	}
	m.SeriesID, m.EpisodeID = seriesID, episodeID
	m.AssetLibrary = filepath.Join(workspace, "spatial", "series_"+seriesID, "library.blend")
}

type Shot struct {
	ID          string                              `json:"id"`
	GroupID     string                              `json:"group_id"`
	SceneID     string                              `json:"scene_id"`
	SpaceID     string                              `json:"space_id"`
	FrameStart  int                                 `json:"frame_start"`
	FrameEnd    int                                 `json:"frame_end"`
	DurationSec float64                             `json:"duration_sec"`
	ShotSize    string                              `json:"shot_size,omitempty"`
	Action      string                              `json:"action,omitempty"`
	Camera      scriptparse.CameraSetup             `json:"camera"`
	Axis        *scriptparse.AxisDefinition         `json:"axis,omitempty"`
	Entry       []scriptparse.CharacterSpatialState `json:"entry,omitempty"`
	Exit        []scriptparse.CharacterSpatialState `json:"exit,omitempty"`
	Enters      []string                            `json:"enters,omitempty"`
	Exits       []string                            `json:"exits,omitempty"`
	Transition  *scriptparse.ShotTransition         `json:"transition_in,omitempty"`
	Dialogue    []scriptparse.DialogueLine          `json:"dialogue,omitempty"`
}

func Build(pipe *scriptparse.ScriptPipeline, groups []scriptparse.ShotGroupPlan, fps, width, height int) (*Manifest, error) {
	if pipe == nil || !pipe.Workflow.ShotsApproved {
		return nil, fmt.Errorf("an approved spatial blueprint is required before previz export")
	}
	if fps <= 0 || width <= 0 || height <= 0 {
		return nil, fmt.Errorf("fps, width and height must be positive")
	}
	m := &Manifest{SchemaVersion: "1.0", Contract: scriptparse.CurrentPipelineContract(), FPS: fps, Width: width, Height: height, Spaces: append([]scriptparse.SceneSpace(nil), pipe.SceneSpaces...)}
	cursor := 1
	byShot := map[string]scriptparse.ShotListItem{}
	for _, sh := range pipe.ShotList {
		byShot[sh.ShotID] = sh
	}
	for _, group := range groups {
		if len(group.ShotIDs) != 1 {
			return nil, fmt.Errorf("group %s contains %d editorial shots; a guide clip must be one continuous shot", group.GroupID, len(group.ShotIDs))
		}
		sh, ok := byShot[group.ShotIDs[0]]
		if !ok {
			return nil, fmt.Errorf("group %s references unknown shot", group.GroupID)
		}
		if sh.Spatial == nil {
			return nil, fmt.Errorf("shot %s has no compiled SceneSpace/CameraSetup", sh.ShotID)
		}
		framesFloat := sh.DurationSec * float64(fps)
		frames := int(math.Round(framesFloat))
		if frames <= 0 || math.Abs(framesFloat-float64(frames)) > 1e-6 {
			return nil, fmt.Errorf("shot %s duration %.6fs does not land on an integer frame at %dfps", sh.ShotID, sh.DurationSec, fps)
		}
		m.Shots = append(m.Shots, Shot{
			ID: sh.ShotID, GroupID: group.GroupID, SceneID: sh.SceneID, SpaceID: sh.Spatial.SpaceID,
			FrameStart: cursor, FrameEnd: cursor + frames - 1, DurationSec: sh.DurationSec,
			ShotSize: sh.ShotSize, Action: sh.VisualAction, Camera: sh.Spatial.Camera, Axis: sh.Spatial.Axis,
			Entry: sh.Spatial.Entry, Exit: sh.Spatial.Exit, Transition: sh.TransitionIn, Dialogue: sh.DialogueLines,
		})
		if sh.Blocking != nil {
			m.Shots[len(m.Shots)-1].Enters = sh.Blocking.Enters
			m.Shots[len(m.Shots)-1].Exits = sh.Blocking.Exits
		}
		cursor += frames
	}
	if len(m.Shots) == 0 {
		return nil, fmt.Errorf("no spatial shots to export")
	}
	return m, nil
}

func Validate(m *Manifest) error {
	if m == nil || m.FPS <= 0 || m.Width <= 0 || m.Height <= 0 {
		return fmt.Errorf("invalid previz manifest format")
	}
	seenGroups, seenShots := map[string]bool{}, map[string]bool{}
	cursor := 1
	for _, shot := range m.Shots {
		if seenGroups[shot.GroupID] || seenShots[shot.ID] {
			return fmt.Errorf("duplicate shot or group export")
		}
		seenGroups[shot.GroupID], seenShots[shot.ID] = true, true
		if shot.FrameStart != cursor || shot.FrameEnd < shot.FrameStart {
			return fmt.Errorf("shot %s frame range is not contiguous", shot.ID)
		}
		frames := shot.FrameEnd - shot.FrameStart + 1
		if math.Abs(float64(frames)/float64(m.FPS)-shot.DurationSec) > 1e-6 {
			return fmt.Errorf("shot %s frame/duration mismatch", shot.ID)
		}
		if shot.Camera.Start.LensMM <= 0 || shot.Camera.Start.Target.Sub(shot.Camera.Start.Position).Length() < 1e-6 {
			return fmt.Errorf("shot %s has invalid camera geometry", shot.ID)
		}
		cursor = shot.FrameEnd + 1
	}
	return nil
}
