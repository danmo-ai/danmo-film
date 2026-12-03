package scriptparse_test

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func makeTestImage(t *testing.T, dir, name string) string {
	t.Helper()
	out := filepath.Join(dir, name)
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=steelblue:size=320x240:rate=1:duration=1",
		"-frames:v", "1", out)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("test image ffmpeg: %v: %s", err, raw)
	}
	return out
}

func makeTestWav(t *testing.T, dir, name string, seconds int) string {
	t.Helper()
	out := filepath.Join(dir, name)
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=300:duration="+strconv.Itoa(seconds),
		"-c:a", "pcm_s16le", out)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("test wav ffmpeg: %v: %s", err, raw)
	}
	return out
}

func animaticAmbienceClips(t *testing.T, svc *scriptparse.ProductionService, result map[string]any) int {
	t.Helper()
	ref, err := refFromMapV4(asMapExt(result["manifest_ref"]))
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
	n := 0
	for _, tr := range body.Timeline.Tracks {
		if tr.Kind == "ambience" {
			n += len(tr.Clips)
		}
	}
	return n
}

// The animatic fills the ambience track only from a real bound Film audio
// asset; the prose ambience description never synthesizes sound.
func TestAnimaticAmbienceRequiresBoundAsset(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	svc, _, episodeID, _ := v4EpisodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	db, err := sqlite.Open(filepath.Join(svc.Workspace, "animatic-assets.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assets := sqlite.NewAssetStore(db, filepath.Join(svc.Workspace, "assets"))
	svc.Assets = assets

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

	result, err := svc.GenerateAnimatic(episodeID, assets)
	if err != nil {
		t.Fatal(err)
	}
	if n := animaticAmbienceClips(t, svc, result); n != 0 {
		t.Fatalf("unbound ambience must stay empty, got %d clips", n)
	}

	wav := makeTestWav(t, svc.Workspace, "ambience.wav", 2)
	amb, err := assets.CreateFromFile(wav, port.CreateAssetOpts{Kind: "audio", MimeType: "audio/wav", SourceProvider: "test", Metadata: map[string]any{"duration_sec": 2.0}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EditShot(episodeID, "S001_SH01", scriptparse.ShotProductionEdit{AmbienceAssetRef: &amb.ID}); err != nil {
		t.Fatal(err)
	}
	result, err = svc.GenerateAnimatic(episodeID, assets)
	if err != nil {
		t.Fatal(err)
	}
	if n := animaticAmbienceClips(t, svc, result); n != 1 {
		t.Fatalf("bound ambience must fill exactly one clip, got %d", n)
	}
}