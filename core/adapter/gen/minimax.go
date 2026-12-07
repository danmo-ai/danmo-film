package gen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
)

// MiniMaxProvider — Hailuo / H3 video + image.
// Video: only MiniMax-H3 and later via POST /v2/video_generation (content[]).
type MiniMaxProvider struct {
	base   string
	apiKey string
	model  string
	client *http.Client
	mu     sync.Mutex
	files  map[string]string // task/file id -> download url
	staged map[string]stagedFile
	h3Task map[string]bool // task ids created on v2/H3 API
}

func NewMiniMax(base, apiKey, model string) *MiniMaxProvider {
	if base == "" {
		base = "https://api.minimax.chat"
	}
	if model == "" {
		model = "MiniMax-H3"
	}
	return &MiniMaxProvider{
		base:   strings.TrimRight(base, "/"),
		apiKey: apiKey,
		model:  model,
		client: &http.Client{Timeout: 120 * time.Second},
		files:  map[string]string{},
		staged: map[string]stagedFile{},
		h3Task: map[string]bool{},
	}
}

func (p *MiniMaxProvider) ID() string { return "minimax" }

func (p *MiniMaxProvider) Health(_ context.Context) (map[string]any, error) {
	if p.apiKey == "" {
		return map[string]any{"ok": false, "configured": false, "error": "missing MiniMax API key"}, nil
	}
	return map[string]any{"ok": true, "configured": true, "vendor": "minimax-h3"}, nil
}

func (p *MiniMaxProvider) ListModels(ctx context.Context, media string) ([]map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("minimax API key not configured")
	}
	m, err := p.getJSON(ctx, "/v1/models")
	if err != nil {
		return nil, fmt.Errorf("minimax list models: %w", err)
	}
	items, err := parseMiniMaxModels(m, media)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("minimax /v1/models returned no models")
	}
	// Capabilities come from providers.video_model_params / image_model_params via Router registry merge.
	return ensureConfiguredModel(items, p.model, media, p.model), nil
}

func (p *MiniMaxProvider) GetRegistry(ctx context.Context) (map[string]any, error) {
	items, _ := p.ListModels(ctx, "")
	return map[string]any{"models": items}, nil
}

func (p *MiniMaxProvider) ListAdapters(_ context.Context, _ string) (any, error) {
	return map[string]any{"items": []any{}}, nil
}

func (p *MiniMaxProvider) StageInput(ctx context.Context, path, mime string) (map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("minimax API key not configured")
	}
	// Keep a local stage entry so H3 content[] can use data URIs (preferred over file_id).
	uri, err := fileDataURI(path, mime)
	if err != nil {
		return nil, err
	}
	id := "stg_" + filepathBase(path)
	p.mu.Lock()
	p.staged[id] = stagedFile{Path: path, MIME: mime, URI: uri}
	p.mu.Unlock()

	// Also try vendor upload for callers that still expect a file_id.
	f, err := os.Open(path)
	if err != nil {
		return map[string]any{"id": id}, nil
	}
	defer f.Close()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("purpose", "prompt")
	fw, err := w.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		return map[string]any{"id": id}, nil
	}
	if _, err := io.Copy(fw, f); err != nil {
		return map[string]any{"id": id}, nil
	}
	_ = w.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/v1/files/upload", &buf)
	if err != nil {
		return map[string]any{"id": id}, nil
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", w.FormDataContentType())
	m, err := p.do(req)
	if err != nil {
		return map[string]any{"id": id}, nil
	}
	fid := first(strVal(m["file_id"]), nestedOrFlatID(m))
	if file, ok := m["file"].(map[string]any); ok && fid == "" {
		fid = strVal(file["file_id"])
	}
	if fid != "" {
		p.mu.Lock()
		p.staged[fid] = stagedFile{Path: path, MIME: mime, URI: uri}
		p.mu.Unlock()
		return map[string]any{"id": fid}, nil
	}
	return map[string]any{"id": id}, nil
}

func (p *MiniMaxProvider) resolveMediaURL(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if strings.HasPrefix(id, "http://") || strings.HasPrefix(id, "https://") || strings.HasPrefix(id, "data:") {
		return id
	}
	p.mu.Lock()
	s, ok := p.staged[id]
	p.mu.Unlock()
	if ok {
		if s.URI != "" {
			return s.URI
		}
		if s.Path != "" {
			if uri, err := fileDataURI(s.Path, s.MIME); err == nil {
				return uri
			}
		}
	}
	return id
}

func (p *MiniMaxProvider) CreateImage(ctx context.Context, body map[string]any) (map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("minimax API key not configured")
	}
	req, err := ParseImageRequest(body)
	if err != nil {
		return nil, err
	}
	model := first(req.Model, "image-01")
	// MiniMax image-01 family: t2i only for now.
	if req.Mode != port.ImageModeT2I {
		return nil, fmt.Errorf("minimax image model %s does not support mode %s (only t2i)", model, req.Mode)
	}
	payload := map[string]any{
		"model":  model,
		"prompt": req.Prompt,
	}
	if req.Size != "" {
		payload["size"] = req.Size
	}
	m, err := p.postJSON(ctx, "/v1/image_generation", payload)
	if err != nil {
		return nil, err
	}
	tid := nestedOrFlatID(m)
	if tid == "" {
		tid = fmt.Sprintf("img_%d", time.Now().UnixNano())
	}
	url := minimaxImageURL(m)
	if url != "" {
		p.mu.Lock()
		p.files[tid] = url
		p.mu.Unlock()
		return taskEnvelope(tid, "completed", "image", map[string]any{"asset_ids": []string{url}}), nil
	}
	return taskEnvelope(tid, "queued", "image", nil), nil
}

// CreateOmniVideo submits a typed ShotGroup job to MiniMax H3 via the official
// V2 multimodal content[] endpoint. H3 does not promise native multishot, so
// only reference_group groups (single-shot or short reference-constrained) are
// accepted — enforced by OmniVideoRequest.Validate before reaching here.
func (p *MiniMaxProvider) CreateOmniVideo(ctx context.Context, req port.OmniVideoRequest) (*port.OmniTask, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("minimax API key not configured")
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	model := bareOmniModel(req.ModelProfile)
	if !strings.HasPrefix(strings.ToLower(model), "minimax-h3") {
		return nil, fmt.Errorf("minimax adapter only implements H3 (got %q); 该模型不符合原生多镜头生产契约", model)
	}
	payload, err := buildMiniMaxH3OmniPayload(model, req, p.resolveMediaURL)
	if err != nil {
		return nil, err
	}
	m, err := p.postJSON(ctx, "/v2/video_generation", payload)
	if err != nil {
		return nil, err
	}
	id := first(strVal(m["task_id"]), nestedOrFlatID(m))
	if id == "" {
		return nil, fmt.Errorf("minimax video task_id missing")
	}
	p.mu.Lock()
	p.h3Task[id] = true
	p.mu.Unlock()
	return &port.OmniTask{ID: id, Status: "queued", Kind: "video", Raw: m}, nil
}

// GetOmniTask polls the V2 task in typed form.
func (p *MiniMaxProvider) GetOmniTask(ctx context.Context, taskID string) (*port.OmniTask, error) {
	m, err := p.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return omniTaskFromEnvelope(m), nil
}

// CreateAudio submits a typed TTS job (voice comes from the versioned registry).
func (p *MiniMaxProvider) CreateAudio(ctx context.Context, req port.AudioRequest) (*port.OmniTask, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("minimax API key not configured")
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	payload := map[string]any{
		"model": req.Model,
		"text":  req.Text,
		"voice_setting": map[string]any{
			"voice_id": req.Voice,
			"speed":    firstFloat(req.Speed, 1),
		},
		"audio_setting": map[string]any{
			"format":      first(req.Format, "mp3"),
			"sample_rate": 32000,
		},
	}
	if req.Emotion != "" {
		payload["voice_setting"].(map[string]any)["emotion"] = req.Emotion
	}
	m, err := p.postJSON(ctx, "/v1/t2a_v2", payload)
	if err != nil {
		return nil, err
	}
	// t2a_v2 returns audio inline (hex) — cache it as a completed local task.
	tid := fmt.Sprintf("tts_%d", time.Now().UnixNano())
	if data, ok := m["data"].(map[string]any); ok {
		if audioHex := strVal(data["audio"]); audioHex != "" {
			uri := "data:audio/mpeg;base64," + hexToBase64(audioHex)
			p.mu.Lock()
			p.files[tid] = uri
			p.mu.Unlock()
			return &port.OmniTask{
				ID: tid, Status: "completed", Kind: "audio",
				ProviderAssetIDs: []string{uri}, Raw: m,
			}, nil
		}
	}
	if id := first(strVal(m["task_id"]), nestedOrFlatID(m)); id != "" {
		return &port.OmniTask{ID: id, Status: "queued", Kind: "audio", Raw: m}, nil
	}
	return nil, fmt.Errorf("minimax TTS response missing audio data: %v", m)
}

func hexToBase64(hexStr string) string {
	raw, err := hex.DecodeString(strings.TrimSpace(hexStr))
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func firstFloat(v, fallback float64) float64 {
	if v > 0 {
		return v
	}
	return fallback
}

// buildMiniMaxH3OmniPayload maps the typed group onto H3 content[].
// Verified roles: first_frame/last_frame (temporal frames, exclusive with
// reference_* media) and ordinary reference_image/video/audio. Source-video
// extension stays rejected until its protocol is verified.
func buildMiniMaxH3OmniPayload(model string, req port.OmniVideoRequest, resolve func(string) string) (map[string]any, error) {
	prompt := strings.TrimSpace(req.ScenePrompt)
	if prompt == "" {
		return nil, fmt.Errorf("minimax H3 requires scene_prompt")
	}
	if np := strings.TrimSpace(req.NegativePrompt); np != "" {
		prompt += "\nAvoid: " + np
	}
	content := []map[string]any{{"type": "text", "text": prompt}}
	nImage, nVideo, nAudio, nFirst, nLast := 0, 0, 0, 0, 0
	for _, ref := range req.References {
		if ref.Role == "source_video" {
			return nil, fmt.Errorf("minimax H3 source_video extension mapping is not verified in this adapter; source_video cannot be sent as reference_video")
		}
		url := resolve(ref.AssetRef)
		if url == "" {
			return nil, fmt.Errorf("minimax H3 reference %q not staged", ref.AssetRef)
		}
		switch ref.Role {
		case "start_frame":
			if ref.Kind != "image" {
				return nil, fmt.Errorf("minimax H3 start_frame must be an image, got %q", ref.Kind)
			}
			nFirst++
			content = append(content, map[string]any{
				"type": "image_url", "image_url": map[string]any{"url": url}, "role": "first_frame",
			})
			continue
		case "end_frame":
			if ref.Kind != "image" {
				return nil, fmt.Errorf("minimax H3 end_frame must be an image, got %q", ref.Kind)
			}
			nLast++
			content = append(content, map[string]any{
				"type": "image_url", "image_url": map[string]any{"url": url}, "role": "last_frame",
			})
			continue
		}
		switch ref.Kind {
		case "image":
			nImage++
			content = append(content, map[string]any{
				"type": "image_url", "image_url": map[string]any{"url": url}, "role": "reference_image",
			})
		case "video":
			nVideo++
			content = append(content, map[string]any{
				"type": "video_url", "video_url": map[string]any{"url": url}, "role": "reference_video",
			})
		case "audio":
			nAudio++
			content = append(content, map[string]any{
				"type": "audio_url", "audio_url": map[string]any{"url": url}, "role": "reference_audio",
			})
		default:
			return nil, fmt.Errorf("minimax H3 unsupported reference kind %q", ref.Kind)
		}
	}
	if nFirst > 1 || nLast > 1 {
		return nil, fmt.Errorf("minimax H3 accepts at most one first_frame and one last_frame (got %d/%d)", nFirst, nLast)
	}
	if nLast > 0 && nFirst == 0 {
		return nil, fmt.Errorf("minimax H3 last_frame requires a first_frame; end-only keyframing is not verified")
	}
	if (nFirst > 0 || nLast > 0) && (nImage > 0 || nVideo > 0 || nAudio > 0) {
		return nil, fmt.Errorf("minimax H3 first_frame/last_frame are exclusive with reference media; split the group or drop the frames explicitly")
	}
	if nImage > 9 || nVideo > 3 || nAudio > 3 {
		return nil, fmt.Errorf("minimax H3 reference limits exceeded (images %d/9, videos %d/3, audios %d/3); split the group explicitly", nImage, nVideo, nAudio)
	}
	duration := int(math.Round(req.DurationSec))
	if duration < 4 || duration > 15 {
		return nil, fmt.Errorf("minimax H3 duration %ds out of range 4–15; adjust the ShotGroup split", duration)
	}
	payload := map[string]any{
		"model":          model,
		"content":        content,
		"duration":       duration,
		"generate_audio": req.GenerateAudio,
	}
	res := strings.ToUpper(strings.TrimSpace(req.Resolution))
	if res == "" {
		res = "768P"
	}
	switch res {
	case "480P", "768P", "2K":
		payload["resolution"] = res
	default:
		return nil, fmt.Errorf("minimax H3 unsupported resolution %q (480P/768P/2K)", req.Resolution)
	}
	if len(req.References) > 0 {
		payload["ratio"] = "adaptive"
	} else if aspect := port.NormalizeAspectRatio(req.AspectRatio); aspect != "" && aspect != "adaptive" {
		payload["ratio"] = aspect
	} else {
		payload["ratio"] = "16:9" // t2v requires a concrete ratio
	}
	return payload, nil
}

func (p *MiniMaxProvider) GetTask(ctx context.Context, taskID string) (map[string]any, error) {
	p.mu.Lock()
	if u, ok := p.files[taskID]; ok {
		p.mu.Unlock()
		kind := "image"
		if strings.HasPrefix(u, "data:audio") {
			kind = "audio"
		}
		return taskEnvelope(taskID, "completed", kind, map[string]any{"asset_ids": []string{u}}), nil
	}
	p.mu.Unlock()
	// video tasks are H3 V2 only; legacy v1 Hailuo query is removed.
	return p.getH3Task(ctx, taskID)
}

func (p *MiniMaxProvider) getH3Task(ctx context.Context, taskID string) (map[string]any, error) {
	m, err := p.getJSON(ctx, "/v2/query/video_generation/"+taskID)
	if err != nil {
		return nil, err
	}
	task, _ := m["task"].(map[string]any)
	if task == nil {
		task = m
	}
	status := mapMiniMaxH3Status(strVal(task["status"]))
	out := taskEnvelope(taskID, status, "video", nil)
	if status == "completed" {
		url := ""
		if content, ok := task["content"].(map[string]any); ok {
			url = strVal(content["url"])
		}
		if url == "" {
			url = strVal(task["download_url"])
		}
		if url == "" {
			return nil, fmt.Errorf("minimax H3 completed task missing content.url")
		}
		p.mu.Lock()
		p.files[taskID] = url
		p.h3Task[taskID] = true
		p.mu.Unlock()
		out["asset_ids"] = []string{url}
	}
	if status == "failed" {
		if errObj, ok := task["error"].(map[string]any); ok {
			out["error"] = first(strVal(errObj["message"]), strVal(errObj["code"]), fmt.Sprint(errObj))
		} else if e := strVal(task["error"]); e != "" {
			out["error"] = e
		}
	}
	return out, nil
}

func mapMiniMaxH3Status(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "succeeded", "success", "completed":
		return "completed"
	case "failed", "error":
		return "failed"
	case "cancelled", "canceled":
		return "cancelled"
	case "queueing", "queued", "pending":
		return "queued"
	case "preparing", "processing", "running":
		return "running"
	default:
		return mapVendorTaskStatus(s)
	}
}

func (p *MiniMaxProvider) DownloadResult(ctx context.Context, providerRef, dest string) error {
	if strings.HasPrefix(providerRef, "http") {
		return downloadURL(p.client, providerRef, dest, map[string]string{"Authorization": "Bearer " + p.apiKey})
	}
	p.mu.Lock()
	if u := p.files[providerRef]; strings.HasPrefix(u, "http") {
		p.mu.Unlock()
		return downloadURL(p.client, u, dest, nil)
	}
	p.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/v1/files/retrieve?file_id="+providerRef, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	m, err := p.do(req)
	if err != nil {
		return err
	}
	url := strVal(m["download_url"])
	if file, ok := m["file"].(map[string]any); ok && url == "" {
		url = strVal(file["download_url"])
	}
	if url == "" {
		return fmt.Errorf("minimax retrieve missing download_url")
	}
	return downloadURL(p.client, url, dest, nil)
}

func (p *MiniMaxProvider) IterTaskSSE(ctx context.Context, taskID string) (<-chan port.SSEEvent, error) {
	return pollToSSE(ctx, func() (map[string]any, error) { return p.GetTask(ctx, taskID) })
}

func (p *MiniMaxProvider) postJSON(ctx context.Context, path string, body any) (map[string]any, error) {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	return p.do(req)
}

func (p *MiniMaxProvider) getJSON(ctx context.Context, path string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	return p.do(req)
}

func (p *MiniMaxProvider) do(req *http.Request) (map[string]any, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("minimax %s failed (%d): %s", req.URL.Path, resp.StatusCode, truncate(string(b), 400))
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if bc, ok := m["base_resp"].(map[string]any); ok {
		if asFloat(bc["status_code"]) != 0 {
			return nil, fmt.Errorf("minimax error: %s", strVal(bc["status_msg"]))
		}
	}
	return m, nil
}

func minimaxImageURL(m map[string]any) string {
	if data, ok := m["data"].(map[string]any); ok {
		if img, ok := data["image_urls"].([]any); ok && len(img) > 0 {
			return strVal(img[0])
		}
	}
	return ""
}

// ListVoices queries the vendor's live TTS voice catalog (system + cloning).
func (p *MiniMaxProvider) ListVoices(ctx context.Context) ([]map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("minimax API key not configured")
	}
	var out []map[string]any
	for _, voiceType := range []string{"system", "voice_cloning"} {
		m, err := p.postJSON(ctx, "/v1/get_voice", map[string]any{"voice_type": voiceType})
		if err != nil {
			return nil, fmt.Errorf("minimax get_voice (%s): %w", voiceType, err)
		}
		for _, key := range []string{"system_voice", "voice_cloning"} {
			arr, _ := m[key].([]any)
			for _, it := range arr {
				row, ok := it.(map[string]any)
				if !ok {
					continue
				}
				id := strVal(row["voice_id"])
				if id == "" {
					continue
				}
				out = append(out, map[string]any{
					"voice_id": id, "name": first(strVal(row["voice_name"]), strVal(row["name"])), "type": key,
				})
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("minimax get_voice returned no voices")
	}
	return out, nil
}
