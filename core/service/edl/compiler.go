package edl

// The EDL compiler turns locked shots + accepted group takes + audio assets
// into the authoritative six-track episode timeline. It is pure: no provider
// calls, no store access. Inputs are immutable snapshots supplied by the
// production service; the output timeline is content-addressed by its hash.

import (
	"fmt"
	"strings"
)

// ShotPlacement is one locked shot's narrative clock slot.
type ShotPlacement struct {
	ShotID      string
	SceneID     string
	DurationSec float64
	Dialogue    []DialoguePlacement
	Ambience    string
}

// DialoguePlacement is one locked dialogue line inside a shot (shot-relative).
type DialoguePlacement struct {
	OccurrenceID string
	SpeakerRef   string
	Text         string
	StartSec     float64 // shot-relative; 0 = estimate from ordering
	EndSec       float64
	EstimatedSec float64
	Delivery     string // on_camera|offscreen|reaction
	AssetRef     string // accepted TTS asset when post-dubbed; empty = native take audio
	TakeRef      string
	Gain         float64
}

// GroupTake is one accepted media take covering an ordered run of shots.
type GroupTake struct {
	GroupID     string
	ShotIDs     []string // ordered narrative shots covered by this take
	AssetRef    string   // Film fas_* video asset
	TakeRef     string   // immutable media.take artifact id
	DurationSec float64  // actual take duration (defaults to shot sum)
	HasAudio    bool     // native audiovisual take (omni_multishot / audio_driven)
}

// AudioAsset is one accepted ambience/music bed spanning the episode or a range.
type AudioAsset struct {
	AssetRef  string
	Kind      TrackKind // ambience|music
	StartSec  float64
	EndSec    float64
	Gain      float64
	LoopToEnd bool
}

// CompileInput is the full immutable snapshot for one episode EDL compile.
type CompileInput struct {
	ProductionRef string
	FPS           float64
	Width         int
	Height        int
	Shots         []ShotPlacement // locked narrative order
	Takes         []GroupTake     // accepted takes; must cover every shot exactly once
	Audio         []AudioAsset
}

// Compile builds and validates the six-track timeline. Fail loud on gaps,
// double coverage, missing takes or dialogue that exceeds its shot.
func Compile(in CompileInput) (*Timeline, error) {
	if strings.TrimSpace(in.ProductionRef) == "" {
		return nil, fmt.Errorf("edl compile requires production_ref")
	}
	if len(in.Shots) == 0 {
		return nil, fmt.Errorf("edl compile requires locked shots")
	}
	if in.FPS <= 0 {
		in.FPS = 24
	}
	if in.Width <= 0 || in.Height <= 0 {
		in.Width, in.Height = 1080, 1920
	}

	// Shot clock: sequential narrative order.
	shotStart := map[string]float64{}
	shotDur := map[string]float64{}
	var cursor float64
	for _, sh := range in.Shots {
		if strings.TrimSpace(sh.ShotID) == "" || sh.DurationSec <= 0 {
			return nil, fmt.Errorf("edl shot %q needs an id and positive duration", sh.ShotID)
		}
		if _, dup := shotStart[sh.ShotID]; dup {
			return nil, fmt.Errorf("edl shot %s appears twice in the locked order", sh.ShotID)
		}
		shotStart[sh.ShotID] = cursor
		shotDur[sh.ShotID] = sh.DurationSec
		cursor += sh.DurationSec
	}
	total := cursor

	// Video track: each accepted take covers a contiguous run of shots exactly
	// once; take timeline start = first covered shot start.
	covered := map[string]string{}
	var videoClips []Clip
	for _, take := range in.Takes {
		if strings.TrimSpace(take.AssetRef) == "" {
			return nil, fmt.Errorf("take for group %s has no asset_ref", take.GroupID)
		}
		if len(take.ShotIDs) == 0 {
			return nil, fmt.Errorf("take for group %s covers no shots", take.GroupID)
		}
		start, ok := shotStart[take.ShotIDs[0]]
		if !ok {
			return nil, fmt.Errorf("take for group %s references unknown shot %s", take.GroupID, take.ShotIDs[0])
		}
		var span float64
		prev := -1.0
		for _, id := range take.ShotIDs {
			s, ok := shotStart[id]
			if !ok {
				return nil, fmt.Errorf("take for group %s references unknown shot %s", take.GroupID, id)
			}
			if owner, dup := covered[id]; dup {
				return nil, fmt.Errorf("shot %s is covered by both group %s and group %s", id, owner, take.GroupID)
			}
			if prev >= 0 && s+1e-6 < prev {
				return nil, fmt.Errorf("take for group %s covers shots out of narrative order", take.GroupID)
			}
			covered[id] = take.GroupID
			prev = s + shotDur[id]
			span += shotDur[id]
		}
		dur := take.DurationSec
		if dur <= 0 {
			dur = span
		}
		videoClips = append(videoClips, Clip{
			ClipID:           "vc_" + take.GroupID,
			AssetRef:         take.AssetRef,
			TakeRef:          take.TakeRef,
			SourceInSec:      0,
			SourceOutSec:     dur,
			TimelineStartSec: start,
			DurationSec:      span,
			NativeAudio:      take.HasAudio,
			LineageRefs:      append([]string{take.TakeRef}, take.ShotIDs...),
		})
	}
	for _, sh := range in.Shots {
		if covered[sh.ShotID] == "" {
			return nil, fmt.Errorf("shot %s has no accepted take; accept group media before compiling the EDL", sh.ShotID)
		}
	}
	sortClips(videoClips)
	shotTake := map[string]string{}
	for _, clip := range videoClips {
		for _, ref := range clip.LineageRefs {
			shotTake[ref] = clip.TakeRef
		}
	}

	// Dialogue / voiceover tracks: post-dubbed lines with accepted TTS assets.
	var dialogueClips, voiceoverClips []Clip
	var cues []Cue
	for _, sh := range in.Shots {
		base := shotStart[sh.ShotID]
		dur := shotDur[sh.ShotID]
		lineCursor := 0.0
		for i, line := range sh.Dialogue {
			if strings.TrimSpace(line.Text) == "" {
				continue
			}
			start := line.StartSec
			if start <= 0 && i > 0 {
				start = lineCursor
			}
			span := line.EndSec - start
			if span <= 0 {
				span = line.EstimatedSec
			}
			if span <= 0 {
				span = estimateSpeechSec(line.Text)
			}
			if start < 0 {
				start = 0
			}
			if start+span > dur+0.5 {
				return nil, fmt.Errorf("dialogue %s exceeds shot %s (%.2fs > %.2fs); fix Gate 2 timing", line.OccurrenceID, sh.ShotID, start+span, dur)
			}
			lineCursor = start + span
			cueStart := base + start
			cueEnd := base + start + span
			cueTakeRef := shotTake[sh.ShotID]
			cues = append(cues, Cue{
				CueID:      "cue_" + sh.ShotID + "_" + fmt.Sprint(i+1),
				StartSec:   cueStart,
				EndSec:     cueEnd,
				Text:       line.Text,
				SpeakerRef: line.SpeakerRef, TakeRef: cueTakeRef, LineageRefs: []string{sh.ShotID, line.OccurrenceID},
			})
			if strings.TrimSpace(line.AssetRef) == "" {
				continue // native take audio carries this line
			}
			clip := Clip{
				ClipID:           "ac_" + sh.ShotID + "_" + fmt.Sprint(i+1),
				AssetRef:         line.AssetRef,
				SourceInSec:      0,
				SourceOutSec:     span,
				TimelineStartSec: base + start,
				DurationSec:      span,
				Gain:             line.Gain,
				LineageRefs:      []string{sh.ShotID, line.OccurrenceID},
			}
			if line.Delivery == "offscreen" {
				voiceoverClips = append(voiceoverClips, clip)
			} else {
				dialogueClips = append(dialogueClips, clip)
			}
		}
	}
	sortClips(dialogueClips)
	sortClips(voiceoverClips)

	// Ambience / music beds.
	var ambienceClips, musicClips []Clip
	for i, bed := range in.Audio {
		if strings.TrimSpace(bed.AssetRef) == "" {
			return nil, fmt.Errorf("%s bed %d has no asset_ref", bed.Kind, i+1)
		}
		end := bed.EndSec
		if bed.LoopToEnd || end <= 0 {
			end = total
		}
		if bed.StartSec < 0 || end <= bed.StartSec || end > total+0.5 {
			return nil, fmt.Errorf("%s bed %d has an invalid range", bed.Kind, i+1)
		}
		clip := Clip{
			ClipID:           fmt.Sprintf("bed_%s_%02d", bed.Kind, i+1),
			AssetRef:         bed.AssetRef,
			SourceInSec:      0,
			SourceOutSec:     end - bed.StartSec,
			TimelineStartSec: bed.StartSec,
			DurationSec:      end - bed.StartSec,
			Gain:             bed.Gain,
		}
		switch bed.Kind {
		case TrackAmbience:
			ambienceClips = append(ambienceClips, clip)
		case TrackMusic:
			musicClips = append(musicClips, clip)
		default:
			return nil, fmt.Errorf("audio bed %d must be ambience or music, got %q", i+1, bed.Kind)
		}
	}
	sortClips(ambienceClips)
	sortClips(musicClips)

	t := &Timeline{
		TimelineID:    "tl_" + in.ProductionRef,
		ProductionRef: in.ProductionRef,
		FPS:           in.FPS,
		Width:         in.Width,
		Height:        in.Height,
		Tracks: EnsureSixTracks([]Track{
			{Kind: TrackVideo, Clips: videoClips},
			{Kind: TrackDialogue, Clips: dialogueClips},
			{Kind: TrackVoiceover, Clips: voiceoverClips},
			{Kind: TrackAmbience, Clips: ambienceClips},
			{Kind: TrackMusic, Clips: musicClips},
			{Kind: TrackSubtitle, Cues: cues},
		}),
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return t, nil
}

// estimateSpeechSec is a deterministic Mandarin-leaning speech estimate used
// only when the locked line carries no timing at all (≈4.2 chars/sec).
func estimateSpeechSec(text string) float64 {
	n := len([]rune(strings.TrimSpace(text)))
	if n == 0 {
		return 0
	}
	sec := float64(n) / 4.2
	if sec < 0.6 {
		sec = 0.6
	}
	return sec
}

func sortClips(clips []Clip) {
	for i := 1; i < len(clips); i++ {
		for j := i; j > 0 && clips[j].TimelineStartSec < clips[j-1].TimelineStartSec; j-- {
			clips[j], clips[j-1] = clips[j-1], clips[j]
		}
	}
}
