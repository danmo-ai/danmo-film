package scriptparse_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

// mockAudioProvider serves deterministic TTS results backed by real WAV bytes.
type mockAudioProvider struct {
	mockOmniProvider
	audioRequests []port.AudioRequest
}

func (m *mockAudioProvider) CreateAudio(_ context.Context, req port.AudioRequest) (*port.OmniTask, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	m.audioRequests = append(m.audioRequests, req)
	id := fmt.Sprintf("mock-tts:task_%02d", len(m.audioRequests))
	if m.tasks == nil {
		m.tasks = map[string][]string{}
	}
	m.tasks[id] = []string{"prov_audio_" + id[len("mock-tts:"):]}
	return &port.OmniTask{ID: id, Status: "completed", Kind: "audio"}, nil
}

func voiceMusicAssetStore(t *testing.T, svc *scriptparse.ProductionService) port.AssetStore {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(svc.Workspace, "voice-music.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	assets := sqlite.NewAssetStore(db, filepath.Join(svc.Workspace, "assets"))
	svc.Assets = assets
	return assets
}

func TestDialogueTTSRequiresBoundVoicesAndIngestsAssets(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	assets := voiceMusicAssetStore(t, svc)
	mock := &mockAudioProvider{}
	mock.clipPath = makeTestWav(t, svc.Workspace, "tts.wav", 1)

	// Unbound voices fail loud before any TTS spend.
	if _, err := svc.GenerateDialogueAudio(context.Background(), episodeID, mock, assets); err == nil || !strings.Contains(err.Error(), "no bound voice") {
		t.Fatalf("missing voice must fail loud, got %v", err)
	}
	if len(mock.audioRequests) != 0 {
		t.Fatalf("no TTS may be submitted before voices are bound: %d", len(mock.audioRequests))
	}

	if _, err := svc.BindCharacterVoice(episodeID, "char_linwan", "minimax/speech-2.6", "female-shaonv", "清亮少女音"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.BindCharacterVoice(episodeID, "char_qingshan", "minimax/speech-2.6", "male-qn-qingse", "青涩青年音"); err != nil {
		t.Fatal(err)
	}
	result, err := svc.GenerateDialogueAudio(context.Background(), episodeID, mock, assets)
	if err != nil {
		t.Fatal(err)
	}
	if result["generated"] != 2 {
		t.Fatalf("generated = %v (S001 has two dialogue occurrences)", result)
	}
	if len(mock.audioRequests) != 2 {
		t.Fatalf("audio requests = %d", len(mock.audioRequests))
	}
	for _, req := range mock.audioRequests {
		if req.Voice == "" || req.VoiceID == "" || req.SpeakerRef == "" {
			t.Fatalf("TTS request must carry registry voice + speaker: %+v", req)
		}
	}
	// Idempotent: bound occurrences are not re-generated.
	result, err = svc.GenerateDialogueAudio(context.Background(), episodeID, mock, assets)
	if err != nil {
		t.Fatal(err)
	}
	if result["generated"] != 0 || len(mock.audioRequests) != 2 {
		t.Fatalf("second run must skip bound audio: %v / %d requests", result, len(mock.audioRequests))
	}

	// The animatic dialogue track consumes the ingested TTS assets.
	for _, shotID := range []string{"S001_SH01", "S001_SH02", "S002_SH01"} {
		img := makeTestImage(t, svc.Workspace, shotID+".png")
		asset, err := assets.CreateFromFile(img, port.CreateAssetOpts{Kind: "image", MimeType: "image/png", SourceProvider: "test"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.EditShot(episodeID, shotID, scriptparse.ShotProductionEdit{PreviewFrameAssetID: &asset.ID}); err != nil {
			t.Fatal(err)
		}
	}
	animatic, err := svc.GenerateAnimatic(episodeID, assets)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := refFromMap(asMapExt(animatic["manifest_ref"]))
	if err != nil {
		t.Fatal(err)
	}
	env, err := svc.Files.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Timeline struct {
			Tracks []struct {
				Kind  string           `json:"kind"`
				Clips []map[string]any `json:"clips"`
			} `json:"tracks"`
		} `json:"timeline"`
	}
	if err := json.Unmarshal(env.Body, &body); err != nil {
		t.Fatal(err)
	}
	dialogueClips := 0
	for _, tr := range body.Timeline.Tracks {
		if tr.Kind == "dialogue" {
			dialogueClips = len(tr.Clips)
		}
	}
	if dialogueClips != 2 {
		t.Fatalf("animatic dialogue clips = %d, want the two TTS assets", dialogueClips)
	}
}

func TestEpisodeMusicBedFillsEDLAndAnimaticMusicTrack(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	svc, _, _, episodeID, _ := fullProduction(t)
	assets := voiceMusicAssetStore(t, svc)
	// The real store needs real, measured take bytes for the EDL clock.
	patchEDLFixtureAssets(t, svc, assets, episodeID)
	wav := makeTestWav(t, svc.Workspace, "bgm.wav", 2)
	bgm, err := assets.CreateFromFile(wav, port.CreateAssetOpts{Kind: "audio", MimeType: "audio/wav", SourceProvider: "test", Metadata: map[string]any{"duration_sec": 2.0}})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.BindEpisodeMusicBed(episodeID, bgm.ID, 0.8, assets); err != nil {
		t.Fatal(err)
	}
	timeline, err := svc.CompileEpisodeEDL(episodeID, scriptparse.EDLCompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	music := timeline.Track("music")
	if music == nil || len(music.Clips) != 1 || music.Clips[0].AssetRef != bgm.ID {
		t.Fatalf("EDL music track must carry the bound bed: %+v", music)
	}
	if music.Clips[0].Gain != 0.8 {
		t.Fatalf("music gain = %v", music.Clips[0].Gain)
	}
}
