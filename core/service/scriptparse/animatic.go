package scriptparse

import (
	"fmt"
	"path/filepath"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/edl"
)

// CompileAnimatic turns selected preview frames into a deterministic preview
// EDL and reuses the production ffmpeg renderer. It never submits video jobs
// or calls an LLM. Dialogue audio is included only when a real Film asset is
// bound to the occurrence; there is no synthetic placeholder speech.
func (s *ProductionService) GenerateAnimatic(episodeID string, assets port.AssetStore) (map[string]any, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if assets == nil {
		return nil, fmt.Errorf("Film asset store required")
	}
	timeline := &edl.Timeline{TimelineID: "animatic_" + agg.ID, ProductionRef: agg.ID, FPS: 24, Width: 1280, Height: 720, SampleRate: 48000, LoudnessTarget: -16, Tracks: []edl.Track{}}
	video := edl.Track{Kind: edl.TrackVideo, Order: 0}
	subtitles := edl.Track{Kind: edl.TrackSubtitle, Order: 5}
	dialogue := edl.Track{Kind: edl.TrackDialogue, Order: 1}
	ambience := edl.Track{Kind: edl.TrackAmbience, Order: 3}
	paths := map[string]string{}
	parents := []artifacts.Ref{}
	var cursor float64
	for _, sh := range pipe.ShotList {
		if sh.PreviewFrameAssetID == "" {
			continue
		}
		asset, err := assets.Get(sh.PreviewFrameAssetID)
		if err != nil || asset == nil || asset.Kind != "image" {
			return nil, fmt.Errorf("shot %s preview asset is missing or not an image", sh.ShotID)
		}
		path, err := assets.ResolvePath(asset.ID)
		if err != nil {
			return nil, err
		}
		paths[asset.ID] = path
		duration := sh.DurationSec
		if duration <= 0 {
			return nil, fmt.Errorf("shot %s has no positive duration", sh.ShotID)
		}
		video.Clips = append(video.Clips, edl.Clip{ClipID: "preview_" + sh.ShotID, AssetRef: asset.ID, SourceOutSec: duration, TimelineStartSec: cursor, DurationSec: duration, PreviewOnly: true, LineageRefs: []string{sh.ShotID}})
		if sh.AudioPlan != nil && sh.AudioPlan.AmbienceAssetRef != "" {
			ambRef := sh.AudioPlan.AmbienceAssetRef
			if _, ok := paths[ambRef]; !ok {
				path, resolveErr := assets.ResolvePath(ambRef)
				if resolveErr != nil {
					return nil, fmt.Errorf("shot %s ambience audio: %w", sh.ShotID, resolveErr)
				}
				paths[ambRef] = path
			}
			ambience.Clips = append(ambience.Clips, edl.Clip{ClipID: "preview_ambience_" + sh.ShotID, AssetRef: ambRef, SourceInSec: 0, SourceOutSec: duration, TimelineStartSec: cursor, DurationSec: duration, LineageRefs: []string{sh.ShotID}})
		}
		var dialogueCursor float64
		for _, line := range sh.DialogueLines {
			// Deterministic packing: keep authored timing when it fits, other-
			// wise sequence lines so cues never overlap inside the shot slot.
			start := line.StartSec
			if start < dialogueCursor {
				start = dialogueCursor
			}
			end := line.EndSec
			if end <= start {
				end = start + maxFloat(line.EstimatedSec, 0.5)
			}
			if end > duration {
				end = duration
			}
			if end <= start {
				continue
			}
			dialogueCursor = end
			subtitles.Cues = append(subtitles.Cues, edl.Cue{CueID: "animatic_" + line.OccurrenceID, StartSec: cursor + start, EndSec: cursor + end, Text: line.Text, SpeakerRef: line.SpeakerID, LineageRefs: []string{sh.ShotID, line.OccurrenceID}})
			if audioRef := firstNonEmpty(line.AudioAssetID, sh.ExecutionIR.AudioTrackAssetID); audioRef != "" {
				if _, ok := paths[audioRef]; !ok {
					path, resolveErr := assets.ResolvePath(audioRef)
					if resolveErr != nil {
						return nil, fmt.Errorf("dialogue %s audio: %w", line.OccurrenceID, resolveErr)
					}
					paths[audioRef] = path
				}
				dialogue.Clips = append(dialogue.Clips, edl.Clip{ClipID: "preview_dialogue_" + line.OccurrenceID, AssetRef: audioRef, SourceInSec: 0, SourceOutSec: end - start, TimelineStartSec: cursor + start, DurationSec: end - start, LineageRefs: []string{sh.ShotID, line.OccurrenceID}})
			}
		}
		cursor += duration
	}
	if len(video.Clips) == 0 {
		return nil, fmt.Errorf("select at least one preview frame before compiling an Animatic")
	}
	timeline.DurationSec = cursor
	music, err := musicBedTrack(agg, cursor, paths, assets)
	if err != nil {
		return nil, err
	}
	timeline.Tracks = []edl.Track{video, dialogue, {Kind: edl.TrackVoiceover, Order: 2}, ambience, music, subtitles}
	hash, err := edl.HashTimeline(timeline)
	if err != nil {
		return nil, err
	}
	output := filepath.Join(s.Workspace, "renders", episodeID, "animatic_"+hash[len(hash)-16:]+".mp4")
	manifest, err := edl.BuildRenderPlan(edl.RenderInput{Timeline: timeline, AssetPaths: paths, OutputPath: output})
	if err != nil {
		return nil, err
	}
	if dirRef, refErr := refFromMap(asMapV4(agg.State["direction_lock_ref"])); refErr == nil {
		parents = append(parents, dirRef)
	}
	ref, err := s.publishTyped(agg.SeriesID, "production.animatic_manifest", agg.ID+"_animatic", map[string]any{"render_manifest": manifest, "timeline": timeline, "artifact_role": "preview_only"}, parents, artifacts.Producer{Model: "ffmpeg"})
	if err != nil {
		return nil, err
	}
	if err := edl.ExecuteRender(manifest); err != nil {
		return nil, err
	}
	asset, err := assets.CreateFromFile(output, port.CreateAssetOpts{Kind: "video", MimeType: "video/mp4", SourceProvider: "film-animatic", SourceTaskID: manifest.ManifestID, Metadata: map[string]any{"episode_id": episodeID, "artifact_role": "preview_only", "timeline_hash": hash, "duration_sec": timeline.DurationSec}})
	if err != nil {
		return nil, err
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["animatic_asset_id"], state["animatic_manifest_ref"] = asset.ID, refMap(ref)
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "", state, "", ""); err != nil {
		return nil, err
	}
	return map[string]any{"asset_id": asset.ID, "file_url": asset.FileURL, "timeline_hash": hash, "manifest_ref": refMap(ref), "status": "rendered", "artifact_role": "preview_only"}, nil
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
