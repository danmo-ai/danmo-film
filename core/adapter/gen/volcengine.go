package gen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
)

// Volcengine Ark Seedance — POST /api/v3/contents/generations/tasks.
// Typed contract: first_frame/last_frame roles (exclusive with reference_*
// media on Seedance 1.0), reference_image/reference_video, top-level
// duration/resolution/ratio parameters. True source-video extension is not a
// verified Seedance 1.0 capability and fails loud.
type VolcengineProvider struct {
	base   string
	apiKey string
	model  string
	client *http.Client
	mu     sync.Mutex
	staged map[string]stagedFile
	urls   map[string]string // taskID -> result URL
}

const defaultVolcengineAudioModel = "doubao-seed-audio-1-5-261128"

func NewVolcengine(base, apiKey, model string) *VolcengineProvider {
	if base == "" {
		base = "https://ark.cn-beijing.volces.com"
	}
	if model == "" {
		model = "doubao-seedance-1-0-pro-250528"
	}
	return &VolcengineProvider{
		base:   strings.TrimRight(base, "/"),
		apiKey: apiKey,
		model:  model,
		client: &http.Client{Timeout: 120 * time.Second},
		staged: map[string]stagedFile{},
		urls:   map[string]string{},
	}
}

func (p *VolcengineProvider) ID() string { return "volcengine" }

func (p *VolcengineProvider) Health(ctx context.Context) (map[string]any, error) {
	if p.apiKey == "" {
		return map[string]any{"ok": false, "configured": false, "error": "missing Ark API key"}, nil
	}
	return map[string]any{"ok": true, "configured": true, "vendor": "volcengine-seedance"}, nil
}

func (p *VolcengineProvider) ListModels(ctx context.Context, media string) ([]map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("volcengine API key not configured")
	}
	m, err := p.getJSON(ctx, "/api/v3/models")
	if err != nil {
		return nil, fmt.Errorf("volcengine list models: %w", err)
	}
	items, err := parseOpenAIStyleModels(m, media)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("volcengine /api/v3/models returned no models")
	}
	return ensureConfiguredModel(items, p.model, media, p.model), nil
}

func (p *VolcengineProvider) GetRegistry(ctx context.Context) (map[string]any, error) {
	items, _ := p.ListModels(ctx, "")
	return map[string]any{"models": items}, nil
}

func (p *VolcengineProvider) ListAdapters(_ context.Context, _ string) (any, error) {
	return map[string]any{"items": []any{}}, nil
}

func (p *VolcengineProvider) StageInput(_ context.Context, path, mime string) (map[string]any, error) {
	uri, err := fileDataURI(path, mime)
	if err != nil {
		return nil, err
	}
	id := "stg_" + filepathBase(path)
	p.mu.Lock()
	p.staged[id] = stagedFile{Path: path, MIME: mime, URI: uri}
	p.mu.Unlock()
	return map[string]any{"id": id}, nil
}

func (p *VolcengineProvider) resolveStage(id string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.staged[id]; ok {
		return s.URI
	}
	return id
}

func (p *VolcengineProvider) CreateImage(ctx context.Context, body map[string]any) (map[string]any, error) {
	req, err := ParseImageRequest(body)
	if err != nil {
		return nil, err
	}
	if req.Mode != port.ImageModeT2I {
		return nil, fmt.Errorf("volcengine image only supports mode t2i (got %s)", req.Mode)
	}
	model := first(req.Model, "doubao-seedream-3-0-t2i-250415")
	payload := map[string]any{
		"model":           model,
		"prompt":          req.Prompt,
		"size":            first(req.Size, "1024x1024"),
		"n":               1,
		"response_format": "url",
	}
	m, err := p.postJSON(ctx, "/api/v3/images/generations", payload)
	if err != nil {
		return nil, err
	}
	url := firstImageURL(m)
	if url == "" {
		return nil, fmt.Errorf("volcengine image response missing url: %v", m)
	}
	tid := "img_" + nestedOrFlatID(m)
	if tid == "img_" {
		tid = "img_" + fmt.Sprintf("%d", time.Now().UnixNano())
	}
	p.mu.Lock()
	p.urls[tid] = url
	p.mu.Unlock()
	return taskEnvelope(tid, "completed", "image", map[string]any{"asset_ids": []string{url}}), nil
}

// CreateOmniVideo submits a typed ShotGroup job to Seedance.
func (p *VolcengineProvider) CreateOmniVideo(ctx context.Context, req port.OmniVideoRequest) (*port.OmniTask, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("volcengine API key not configured")
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	payload, err := p.buildSeedancePayload(first(bareOmniModel(req.ModelProfile), p.model), req)
	if err != nil {
		return nil, err
	}
	m, err := p.postJSON(ctx, "/api/v3/contents/generations/tasks", payload)
	if err != nil {
		return nil, err
	}
	id := nestedOrFlatID(m)
	if id == "" {
		return nil, fmt.Errorf("volcengine task id missing: %v", m)
	}
	return &port.OmniTask{ID: id, Status: "queued", Kind: "video", Raw: m}, nil
}

func (p *VolcengineProvider) buildSeedancePayload(model string, req port.OmniVideoRequest) (map[string]any, error) {
	prompt := strings.TrimSpace(req.ScenePrompt)
	if prompt == "" {
		return nil, fmt.Errorf("seedance requires scene_prompt")
	}
	if np := strings.TrimSpace(req.NegativePrompt); np != "" {
		prompt += "\nAvoid: " + np
	}
	content := []map[string]any{{"type": "text", "text": prompt}}
	nImage, nVideo, nFirst, nLast := 0, 0, 0, 0
	for _, ref := range req.References {
		if ref.Role == "source_video" {
			return nil, fmt.Errorf("seedance 1.0 has no verified source_video extension; source_video cannot be sent as reference_video")
		}
		url := p.resolveStage(ref.AssetRef)
		if url == "" {
			return nil, fmt.Errorf("seedance reference %q not staged", ref.AssetRef)
		}
		switch ref.Role {
		case "start_frame":
			if ref.Kind != "image" {
				return nil, fmt.Errorf("seedance start_frame must be an image, got %q", ref.Kind)
			}
			nFirst++
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}, "role": "first_frame"})
			continue
		case "end_frame":
			if ref.Kind != "image" {
				return nil, fmt.Errorf("seedance end_frame must be an image, got %q", ref.Kind)
			}
			nLast++
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}, "role": "last_frame"})
			continue
		}
		switch ref.Kind {
		case "image":
			nImage++
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}, "role": "reference_image"})
		case "video":
			nVideo++
			content = append(content, map[string]any{"type": "video_url", "video_url": map[string]any{"url": url}, "role": "reference_video"})
		default:
			return nil, fmt.Errorf("seedance 1.0 does not accept reference kind %q (no reference audio)", ref.Kind)
		}
	}
	if nFirst > 1 || nLast > 1 {
		return nil, fmt.Errorf("seedance accepts at most one first_frame and one last_frame (got %d/%d)", nFirst, nLast)
	}
	if nLast > 0 && nFirst == 0 {
		return nil, fmt.Errorf("seedance last_frame requires a first_frame")
	}
	if (nFirst > 0 || nLast > 0) && (nImage > 0 || nVideo > 0) {
		return nil, fmt.Errorf("seedance 1.0 first_frame/last_frame are exclusive with reference media; split the group or drop the frames explicitly")
	}
	payload := map[string]any{"model": model, "content": content}
	if req.DurationSec > 0 {
		payload["duration"] = int(math.Round(req.DurationSec))
	}
	if res := strings.ToLower(strings.TrimSpace(req.Resolution)); res != "" {
		payload["resolution"] = res
	}
	if nImage+nVideo+nFirst+nLast > 0 {
		payload["ratio"] = "adaptive"
	} else if aspect := port.NormalizeAspectRatio(req.AspectRatio); aspect != "" {
		payload["ratio"] = aspect
	}
	return payload, nil
}

// CreateAudio submits a synchronous Ark SeedAudio job. The typed TTS text is
// sent as the text prompt and the versioned vendor voice as a speaker:// (or
// file://) reference_audio. Ark returns a time-limited URL, cached as a
// completed local task so the generic ingest path downloads it into Film assets.
func (p *VolcengineProvider) CreateAudio(ctx context.Context, req port.AudioRequest) (*port.OmniTask, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("volcengine API key not configured")
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = defaultVolcengineAudioModel
	}
	prompt := strings.TrimSpace(req.Text)
	if v, ok := req.Extra["prompt"].(string); ok && strings.TrimSpace(v) != "" {
		prompt = strings.TrimSpace(v)
	}
	content := []map[string]any{{"type": "text", "text": prompt}}
	if voice := volcengineVoiceRef(req.Voice); voice != "" {
		content = append(content, map[string]any{
			"type":      "audio_url",
			"audio_url": map[string]any{"url": voice},
			"role":      "reference_audio",
		})
	}
	payload := map[string]any{
		"model":         model,
		"content":       content,
		"output_format": volcengineAudioFormat(req.Format),
		"watermark":     false,
	}
	if rate := volcengineSpeechRate(req.Speed); rate != 0 {
		payload["audio_config"] = map[string]any{
			"speech_rate": rate,
			"sample_rate": 24000,
		}
	}
	m, err := p.postJSON(ctx, "/api/v3/contents/generations", payload)
	if err != nil {
		return nil, err
	}
	if errObj, ok := m["error"].(map[string]any); ok {
		if msg := first(strVal(errObj["message"]), strVal(errObj["code"])); msg != "" {
			return nil, fmt.Errorf("volcengine audio generation failed: %s", msg)
		}
	}
	url := arkAudioURL(m)
	if url == "" {
		return nil, fmt.Errorf("volcengine audio response missing content.audios[0].url: %v", m)
	}
	tid := fmt.Sprintf("tts_%d", time.Now().UnixNano())
	p.mu.Lock()
	p.urls[tid] = url
	p.mu.Unlock()
	return &port.OmniTask{
		ID: tid, Status: "completed", Kind: "audio",
		ProviderAssetIDs: []string{url}, Raw: m,
	}, nil
}

// ListVoices returns the documented 豆包语音合成模型 2.0 speaker catalog. Ark does
// not expose a live list endpoint; cloned file voices are entered by file id.
func (p *VolcengineProvider) ListVoices(_ context.Context) ([]map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("volcengine API key not configured")
	}
	out := make([]map[string]any, len(volcengineTTSVoices))
	copy(out, volcengineTTSVoices)
	return out, nil
}

func volcengineVoiceRef(voice string) string {
	voice = strings.TrimSpace(voice)
	if voice == "" {
		return ""
	}
	if strings.Contains(voice, "://") {
		return voice
	}
	if strings.HasPrefix(voice, "file-") {
		return "file://" + voice
	}
	return "speaker://" + voice
}

func volcengineAudioFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "mp3", "pcm", "ogg_opus":
		return strings.ToLower(strings.TrimSpace(format))
	default:
		return "wav"
	}
}

func volcengineSpeechRate(speed float64) int {
	if speed <= 0 {
		return 0
	}
	rate := int(math.Round((speed - 1) * 100))
	if rate < -50 {
		rate = -50
	}
	if rate > 100 {
		rate = 100
	}
	return rate
}

func arkAudioURL(m map[string]any) string {
	content, _ := m["content"].(map[string]any)
	audios, _ := content["audios"].([]any)
	if len(audios) == 0 {
		return ""
	}
	row, _ := audios[0].(map[string]any)
	return strVal(row["url"])
}

func (p *VolcengineProvider) GetOmniTask(ctx context.Context, taskID string) (*port.OmniTask, error) {
	m, err := p.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return omniTaskFromEnvelope(m), nil
}

func (p *VolcengineProvider) GetTask(ctx context.Context, taskID string) (map[string]any, error) {
	p.mu.Lock()
	if u, ok := p.urls[taskID]; ok && strings.HasPrefix(taskID, "img_") {
		p.mu.Unlock()
		return taskEnvelope(taskID, "completed", "image", map[string]any{"asset_ids": []string{u}}), nil
	}
	if u, ok := p.urls[taskID]; ok && strings.HasPrefix(taskID, "tts_") {
		p.mu.Unlock()
		return taskEnvelope(taskID, "completed", "audio", map[string]any{"asset_ids": []string{u}}), nil
	}
	p.mu.Unlock()
	m, err := p.getJSON(ctx, "/api/v3/contents/generations/tasks/"+taskID)
	if err != nil {
		return nil, err
	}
	status := mapArkStatus(strVal(m["status"]))
	out := taskEnvelope(taskID, status, "video", nil)
	if status == "completed" {
		url := arkVideoURL(m)
		if url == "" {
			return nil, fmt.Errorf("volcengine completed task missing video url")
		}
		p.mu.Lock()
		p.urls[taskID] = url
		p.mu.Unlock()
		out["asset_ids"] = []string{url}
	}
	if status == "failed" {
		out["error"] = first(strVal(m["error"]), fmt.Sprintf("%v", m["error"]))
	}
	return out, nil
}

func (p *VolcengineProvider) DownloadResult(ctx context.Context, providerRef, dest string) error {
	p.mu.Lock()
	u := p.urls[providerRef]
	p.mu.Unlock()
	if u == "" && (strings.HasPrefix(providerRef, "http") || strings.HasPrefix(providerRef, "data:")) {
		u = providerRef
	}
	if u == "" {
		return fmt.Errorf("no result url for %s", providerRef)
	}
	return downloadURL(p.client, u, dest, map[string]string{"Authorization": "Bearer " + p.apiKey})
}

func (p *VolcengineProvider) IterTaskSSE(ctx context.Context, taskID string) (<-chan port.SSEEvent, error) {
	return pollToSSE(ctx, func() (map[string]any, error) { return p.GetTask(ctx, taskID) })
}

func (p *VolcengineProvider) postJSON(ctx context.Context, path string, body any) (map[string]any, error) {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	return p.do(req)
}

func (p *VolcengineProvider) getJSON(ctx context.Context, path string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	return p.do(req)
}

func (p *VolcengineProvider) do(req *http.Request) (map[string]any, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("volcengine %s failed (%d): %s", req.URL.Path, resp.StatusCode, truncate(string(b), 400))
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func mapArkStatus(s string) string {
	switch strings.ToLower(s) {
	case "succeeded", "success", "completed":
		return "completed"
	case "failed", "error":
		return "failed"
	case "running", "processing":
		return "running"
	default:
		if s == "" {
			return "queued"
		}
		return strings.ToLower(s)
	}
}

func arkVideoURL(m map[string]any) string {
	if c, ok := m["content"].(map[string]any); ok {
		if u := strVal(c["video_url"]); u != "" {
			return u
		}
	}
	if u := strVal(m["video_url"]); u != "" {
		return u
	}
	if arr, ok := m["content"].([]any); ok {
		for _, it := range arr {
			if cm, ok := it.(map[string]any); ok {
				if u := strVal(cm["video_url"]); u != "" {
					return u
				}
			}
		}
	}
	return ""
}

func firstImageURL(m map[string]any) string {
	if data, ok := m["data"].([]any); ok && len(data) > 0 {
		if d, ok := data[0].(map[string]any); ok {
			return strVal(d["url"])
		}
	}
	return strVal(m["url"])
}
