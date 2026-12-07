package gen

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func TestVolcengineCreateAudioUsesSeedAudioContract(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"cg-test","model":"doubao-seed-audio-1-5-261128","content":{"audios":[{"url":"https://example.invalid/a.wav"}]}}`))
	}))
	defer srv.Close()

	p := NewVolcengine(srv.URL, "ark-key", "")
	task, err := p.CreateAudio(context.Background(), port.AudioRequest{
		Model: "doubao-seed-audio-1-5-261128", Text: "你好，世界",
		Voice: "zh_female_tianmeitaozi_uranus_bigtts", Format: "mp3", Speed: 1.2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v3/contents/generations" {
		t.Fatalf("path=%q", gotPath)
	}
	if got := gotBody["output_format"]; got != "mp3" {
		t.Fatalf("output_format=%v", got)
	}
	content, _ := gotBody["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("content=%v", gotBody["content"])
	}
	text, _ := content[0].(map[string]any)
	if text["type"] != "text" || text["text"] != "你好，世界" {
		t.Fatalf("text content=%v", content[0])
	}
	audio, _ := content[1].(map[string]any)
	audioURL, _ := audio["audio_url"].(map[string]any)
	if audio["role"] != "reference_audio" || audioURL["url"] != "speaker://zh_female_tianmeitaozi_uranus_bigtts" {
		t.Fatalf("audio content=%v", content[1])
	}
	cfg, _ := gotBody["audio_config"].(map[string]any)
	if cfg["speech_rate"] != float64(20) {
		t.Fatalf("audio_config=%v", gotBody["audio_config"])
	}
	if task.Status != "completed" || task.Kind != "audio" {
		t.Fatalf("task=%+v", task)
	}
	env, err := p.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids, _ := env["asset_ids"].([]string)
	if len(ids) != 1 || ids[0] != "https://example.invalid/a.wav" {
		t.Fatalf("task envelope=%v", env)
	}
}

func TestVolcengineListVoicesReturnsDocumentedCatalog(t *testing.T) {
	p := NewVolcengine("https://example.invalid", "ark-key", "")
	voices, err := p.ListVoices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(voices) == 0 {
		t.Fatal("voice catalog is empty")
	}
	found := false
	for _, v := range voices {
		if v["voice_id"] == "zh_female_tianmeitaozi_uranus_bigtts" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("documented voice missing from catalog")
	}
}
