package scriptparse

// Voice and music production path. voice_manner is story-layer LLM output;
// voice_id is a production decision bound before (or after) blueprint approval
// and never re-opens the story lock. TTS is compiled deterministically from
// bound voices; BGM is a bound Film audio asset, never synthesized prose.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/edl"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
)

// BindCharacterVoice publishes one versioned production.voice entity and binds
// it to the registry character. The vendor voice id + model ref come from the
// audio profile's live voice list (or an explicit human entry).
func (s *ProductionService) BindCharacterVoice(episodeID, characterID, modelRef, vendorVoiceID, timbre string) (artifacts.Ref, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return artifacts.Ref{}, err
	}
	character := characterByID(pipe, characterID)
	if character == nil {
		return artifacts.Ref{}, fmt.Errorf("character %s not found in the episode registry", characterID)
	}
	if strings.TrimSpace(modelRef) == "" || strings.TrimSpace(vendorVoiceID) == "" {
		return artifacts.Ref{}, fmt.Errorf("voice binding requires model_ref and vendor_voice_id")
	}
	voiceID := "voice_" + stableID(characterID, modelRef+"/"+vendorVoiceID)
	ref, err := s.publishTyped(agg.SeriesID, "production.voice", voiceID, map[string]any{
		"model_id": modelRef, "vendor_voice_id": vendorVoiceID,
		"timbre": timbre, "locale": NormalizeLocale(pipe.Locale),
		"consent_or_source_note": "bound for " + characterID,
	}, nil, artifacts.Producer{Model: "human_bind"})
	if err != nil {
		return artifacts.Ref{}, err
	}
	character.VoiceID = voiceID
	if err := persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{"decision": "voice_bound", "character_id": characterID}); err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

// hydrateRegistryVoices copies series character voice attributes into the
// episode registry before group compilation. The parse registry does not carry
// user-bound samples; video references and prompt fallbacks do.
func (s *ProductionService) hydrateRegistryVoices(pipe *ScriptPipeline, seriesID string) {
	if pipe == nil || pipe.EntityRegistry == nil || s.Files == nil {
		return
	}
	for i := range pipe.EntityRegistry.Characters {
		character := &pipe.EntityRegistry.Characters[i]
		ids := []string{character.CharacterID, character.ExistingCharacterID}
		seen := map[string]bool{}
		for _, id := range ids {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			env, err := s.Files.Load(artifacts.Ref{Kind: "production.character", SeriesID: seriesID, ArtifactID: id})
			if err != nil {
				continue
			}
			var body struct {
				VoiceDescription   string `json:"voice_description"`
				VoiceManner        string `json:"voice_manner"`
				VoiceSampleAssetID string `json:"voice_sample_asset_id"`
			}
			if json.Unmarshal(env.Body, &body) != nil {
				continue
			}
			if strings.TrimSpace(body.VoiceDescription) != "" {
				character.VoiceDescription = strings.TrimSpace(body.VoiceDescription)
			} else if strings.TrimSpace(body.VoiceManner) != "" {
				character.VoiceDescription = strings.TrimSpace(body.VoiceManner)
			}
			if strings.TrimSpace(body.VoiceSampleAssetID) != "" {
				character.VoiceSampleAssetID = strings.TrimSpace(body.VoiceSampleAssetID)
			}
			break
		}
	}
}

type characterVoiceBinding struct {
	modelID       string
	vendorVoiceID string
	voiceID       string
}

// resolveCharacterVoice prefers the episode production.voice artifact but falls
// back to the series character entity. Series voice is a character attribute,
// so a voice bound on the series page must work in every episode.
func (s *ProductionService) resolveCharacterVoice(agg *port.ProductionRecord, character *RegistryCharacter) (*characterVoiceBinding, error) {
	if character == nil || s.Files == nil {
		return nil, nil
	}
	if strings.TrimSpace(character.VoiceID) != "" {
		cur, err := s.Files.Current(agg.SeriesID, "production.voice", character.VoiceID)
		if err != nil {
			return nil, fmt.Errorf("voice %s unreadable: %w", character.VoiceID, err)
		}
		env, err := s.Files.Load(cur)
		if err != nil {
			return nil, err
		}
		var voice struct {
			ModelID       string `json:"model_id"`
			VendorVoiceID string `json:"vendor_voice_id"`
		}
		if err := json.Unmarshal(env.Body, &voice); err != nil {
			return nil, err
		}
		if voice.ModelID == "" || voice.VendorVoiceID == "" {
			return nil, fmt.Errorf("voice %s lacks model_id/vendor_voice_id", character.VoiceID)
		}
		return &characterVoiceBinding{modelID: voice.ModelID, vendorVoiceID: voice.VendorVoiceID, voiceID: character.VoiceID}, nil
	}
	ids := []string{character.CharacterID, character.ExistingCharacterID}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		env, err := s.Files.Load(artifacts.Ref{Kind: "production.character", SeriesID: agg.SeriesID, ArtifactID: id})
		if err != nil {
			continue
		}
		var body struct {
			VoiceID       string `json:"voice_id"`
			VoiceModelRef string `json:"voice_model_ref"`
			VendorVoiceID string `json:"voice_vendor_id"`
		}
		if json.Unmarshal(env.Body, &body) != nil {
			continue
		}
		if strings.TrimSpace(body.VoiceModelRef) == "" || strings.TrimSpace(body.VendorVoiceID) == "" {
			continue
		}
		voiceID := strings.TrimSpace(body.VoiceID)
		if voiceID == "" {
			voiceID = "voice_" + id + "_" + strings.TrimSpace(body.VendorVoiceID)
		}
		return &characterVoiceBinding{modelID: body.VoiceModelRef, vendorVoiceID: body.VendorVoiceID, voiceID: voiceID}, nil
	}
	return nil, nil
}

// GenerateDialogueAudio compiles one deterministic TTS job per unbound dialogue
// occurrence from the speaker's bound voice, ingests the bytes into Film assets
// and binds line.AudioAssetID. Characters without a bound voice fail loud.
func (s *ProductionService) GenerateDialogueAudio(ctx context.Context, episodeID string, gen port.GenerationProvider, assets port.AssetStore) (map[string]any, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if gen == nil || assets == nil {
		return nil, fmt.Errorf("generation provider and Film asset store required")
	}
	type pendingLine struct {
		shotID  string
		line    *DialogueLine
		binding *characterVoiceBinding
	}
	voiceByCharacter := map[string]*characterVoiceBinding{}
	if pipe.EntityRegistry != nil {
		for i := range pipe.EntityRegistry.Characters {
			character := &pipe.EntityRegistry.Characters[i]
			binding, err := s.resolveCharacterVoice(agg, character)
			if err != nil {
				return nil, err
			}
			if binding != nil {
				voiceByCharacter[character.CharacterID] = binding
			}
		}
	}
	var pending []pendingLine
	var missing []string
	for i := range pipe.ShotList {
		sh := &pipe.ShotList[i]
		for j := range sh.DialogueLines {
			line := &sh.DialogueLines[j]
			if strings.TrimSpace(line.AudioAssetID) != "" || strings.TrimSpace(line.Text) == "" {
				continue
			}
			character := characterByID(pipe, line.SpeakerID)
			binding := (*characterVoiceBinding)(nil)
			if character != nil {
				binding = voiceByCharacter[character.CharacterID]
			}
			if binding == nil {
				missing = append(missing, fmt.Sprintf("%s (%s)", line.OccurrenceID, line.SpeakerID))
				continue
			}
			pending = append(pending, pendingLine{shotID: sh.ShotID, line: line, binding: binding})
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("dialogue occurrences have no bound voice; bind character voices first: %s", strings.Join(missing, ", "))
	}
	generated := 0
	for _, item := range pending {
		binding := item.binding
		task, err := gen.CreateAudio(ctx, port.AudioRequest{
			Model: binding.modelID, Text: item.line.Text, Voice: binding.vendorVoiceID,
			VoiceID: binding.voiceID, SpeakerRef: item.line.SpeakerID, Format: "wav",
		})
		if err != nil {
			return nil, fmt.Errorf("dialogue %s TTS submit: %w", item.line.OccurrenceID, err)
		}
		providerRef, err := s.awaitAudioResult(ctx, gen, task.ID)
		if err != nil {
			return nil, fmt.Errorf("dialogue %s TTS: %w", item.line.OccurrenceID, err)
		}
		asset, err := ingest.IngestProviderAsset(ctx, gen, assets, providerRef, "audio", "", task.ID, map[string]any{
			"episode_id": episodeID, "occurrence_id": item.line.OccurrenceID,
			"shot_id": item.shotID, "voice_id": binding.voiceID, "artifact_role": "dialogue_tts",
		})
		if err != nil {
			return nil, err
		}
		item.line.AudioAssetID = asset.ID
		generated++
	}
	if generated > 0 {
		if err := persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{"decision": "dialogue_audio_generated", "generated": generated}); err != nil {
			return nil, err
		}
		if err := s.persistAfterRun(agg, pipe, nil); err != nil {
			return nil, err
		}
	}
	return map[string]any{"generated": generated, "pending": len(pending)}, nil
}

// awaitAudioResult polls a TTS task to completion and returns its first result
// reference. MiniMax-class adapters complete inline; async vendors are polled.
func (s *ProductionService) awaitAudioResult(ctx context.Context, gen port.GenerationProvider, taskID string) (string, error) {
	deadline := time.Now().Add(120 * time.Second)
	for {
		envelope, err := gen.GetTask(ctx, taskID)
		if err != nil {
			return "", err
		}
		status := stateText(envelope["status"])
		switch status {
		case "completed":
			ids := rawAssetIDStrings(envelope["asset_ids"])
			if len(ids) == 0 {
				return "", fmt.Errorf("completed audio task %s returned no result", taskID)
			}
			return ids[0], nil
		case "failed":
			return "", fmt.Errorf("audio task %s failed: %s", taskID, stateText(envelope["error"]))
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("audio task %s timed out in status %q", taskID, status)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

// BindEpisodeMusicBed binds one accepted Film audio asset as the episode BGM
// bed. The EDL compiler and animatic fill the music track from this binding.
func (s *ProductionService) BindEpisodeMusicBed(episodeID, assetID string, gain float64, assets port.AssetStore) error {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return fmt.Errorf("episode %s has no production", episodeID)
	}
	if assets == nil {
		return fmt.Errorf("Film asset store required")
	}
	asset, err := assets.Get(assetID)
	if err != nil || asset == nil {
		return fmt.Errorf("music asset %s not found", assetID)
	}
	if asset.Kind != "audio" {
		return fmt.Errorf("music bed must be an audio asset, got %q", asset.Kind)
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["music_bed"] = map[string]any{"asset_id": assetID, "gain": gain}
	_, err = s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "", state)
	return err
}

func episodeMusicBed(agg *port.ProductionRecord) (string, float64) {
	bed := stateMap(agg.State["music_bed"])
	if bed == nil {
		return "", 0
	}
	return stateText(bed["asset_id"]), stateFloat(bed["gain"])
}

// musicBedTrack builds the animatic music track from the episode binding.
func musicBedTrack(agg *port.ProductionRecord, duration float64, paths map[string]string, assets port.AssetStore) (edl.Track, error) {
	track := edl.Track{Kind: edl.TrackMusic, Order: 4}
	assetID, gain := episodeMusicBed(agg)
	if assetID == "" || duration <= 0 {
		return track, nil
	}
	if _, ok := paths[assetID]; !ok {
		path, err := assets.ResolvePath(assetID)
		if err != nil {
			return track, fmt.Errorf("music bed audio: %w", err)
		}
		paths[assetID] = path
	}
	track.Clips = append(track.Clips, edl.Clip{
		ClipID: "animatic_music_bed", AssetRef: assetID, SourceInSec: 0, SourceOutSec: duration,
		TimelineStartSec: 0, DurationSec: duration, Gain: gain, LineageRefs: []string{agg.ID},
	})
	return track, nil
}
