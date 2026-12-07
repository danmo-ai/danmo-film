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

// LTXProvider — LTX 2.5 (ltx-2-5-fast / ltx-2-5-pro) official V2 async API.
// Three semantics map to three endpoints:
//   - omni_multishot  → POST /v2/text-to-video  (native multi-shot + audio)
//   - audio_driven    → POST /v2/audio-to-video (audio length bounds the group)
//   - image-conditioned group → POST /v2/image-to-video (one identity reference)
//
// Legacy LTX 2.3 models and per-shot FLF chains are not part of .
type LTXProvider struct {
	base   string
	apiKey string
	model  string
	client *http.Client
	mu     sync.Mutex
	staged map[string]stagedFile
	jobs   map[string]string // job id → submit endpoint (for status polling)
	urls   map[string]string // job id → result video url
}

func NewLTX(base, apiKey, model string) *LTXProvider {
	if base == "" {
		base = "https://api.ltx.io"
	}
	if model == "" {
		model = "ltx-2-5-fast"
	}
	return &LTXProvider{
		base:   strings.TrimRight(base, "/"),
		apiKey: strings.TrimSpace(apiKey),
		model:  model,
		client: &http.Client{Timeout: 120 * time.Second},
		staged: map[string]stagedFile{},
		jobs:   map[string]string{},
		urls:   map[string]string{},
	}
}

func (p *LTXProvider) ID() string { return "ltx" }

func (p *LTXProvider) Health(_ context.Context) (map[string]any, error) {
	if p.apiKey == "" {
		return map[string]any{"ok": false, "configured": false, "error": "missing LTX API key"}, nil
	}
	return map[string]any{"ok": true, "configured": true, "vendor": "ltx-2.5"}, nil
}

// ListModels refreshes from GET /v1/models (OpenAI-style). The configured model
// is always present so Settings can enable it even before the vendor lists it.
func (p *LTXProvider) ListModels(ctx context.Context, media string) ([]map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("ltx API key not configured")
	}
	m, err := p.getJSON(ctx, "/v1/models")
	if err != nil {
		// No public catalog on some plans — surface the verified models.
		return ensureConfiguredModel(ltxKnownModelRows(), p.model, media, p.model), nil
	}
	items, perr := parseOpenAIStyleModels(m, media)
	if perr != nil || len(items) == 0 {
		items = ltxKnownModelRows()
	}
	return ensureConfiguredModel(items, p.model, media, p.model), nil
}

func ltxKnownModelRows() []map[string]any {
	return []map[string]any{
		{"id": "ltx-2-5-fast", "label": "LTX 2.5 Fast", "media": "video"},
		{"id": "ltx-2-5-pro", "label": "LTX 2.5 Pro", "media": "video"},
	}
}

func (p *LTXProvider) GetRegistry(ctx context.Context) (map[string]any, error) {
	items, _ := p.ListModels(ctx, "")
	return map[string]any{"models": items}, nil
}

func (p *LTXProvider) ListAdapters(_ context.Context, _ string) (any, error) {
	return map[string]any{"items": []any{}}, nil
}

func (p *LTXProvider) CreateImage(_ context.Context, _ map[string]any) (map[string]any, error) {
	return nil, fmt.Errorf("ltx is a video provider; use an image profile for entity reference assets")
}

func (p *LTXProvider) CreateAudio(_ context.Context, _ port.AudioRequest) (*port.OmniTask, error) {
	return nil, fmt.Errorf("ltx video adapter does not implement TTS; configure an audio profile")
}

func (p *LTXProvider) StageInput(_ context.Context, path, mime string) (map[string]any, error) {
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

func (p *LTXProvider) resolveStage(id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(id, "http://") || strings.HasPrefix(id, "https://") || strings.HasPrefix(id, "data:") {
		return id
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.staged[id]; ok {
		if s.URI != "" {
			return s.URI
		}
	}
	return id
}

// CreateOmniVideo validates then submits to the semantic-matched V2 endpoint.
// Idempotency-Key binds retries to the locked group manifest hash.
func (p *LTXProvider) CreateOmniVideo(ctx context.Context, req port.OmniVideoRequest) (*port.OmniTask, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("ltx API key not configured")
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	model := bareOmniModel(req.ModelProfile)
	if model != "ltx-2-5-fast" && model != "ltx-2-5-pro" {
		return nil, fmt.Errorf("ltx adapter only implements LTX 2.5 (got %q); 该模型不符合原生多镜头生产契约", model)
	}
	endpoint, payload, err := p.buildLTXOmniPayload(model, req)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{}
	if req.GroupManifest != "" {
		headers["Idempotency-Key"] = "film-" + strings.TrimPrefix(req.GroupManifest, "sha256:")
	}
	m, err := p.postJSONHeaders(ctx, "/v2/"+endpoint, payload, headers)
	if err != nil {
		return nil, err
	}
	id := strVal(m["id"])
	if id == "" {
		return nil, fmt.Errorf("ltx job id missing: %v", m)
	}
	p.mu.Lock()
	p.jobs[id] = endpoint
	p.mu.Unlock()
	return &port.OmniTask{ID: id, Status: "queued", Kind: "video", Raw: m}, nil
}

// buildLTXOmniPayload picks the endpoint by semantic and reference shape.
func (p *LTXProvider) buildLTXOmniPayload(model string, req port.OmniVideoRequest) (string, map[string]any, error) {
	prompt := strings.TrimSpace(req.ScenePrompt)
	if prompt == "" {
		return "", nil, fmt.Errorf("ltx requires scene_prompt")
	}
	if np := strings.TrimSpace(req.NegativePrompt); np != "" {
		prompt += "\nAvoid: " + np
	}
	res := strings.TrimSpace(req.Resolution)
	if res == "" {
		res = "1080P"
	}
	resolved, err := req.CapabilitySnapshot.ResolveResolutionPixels(res, req.AspectRatio)
	if err != nil {
		// Capability rows configured before resolution presets existed still
		// declare 720P/1080P labels. Keep them working; unknown labels fail loud.
		resolved = makeVideoSize(res)
		if resolved == "" {
			return "", nil, err
		}
	}
	res = resolved
	fps := 24
	if req.FPS > 0 {
		fps = int(math.Round(req.FPS))
	}

	if req.GenerationSemantic == port.SemanticAudioDriven {
		if req.AudioTrack == nil {
			return "", nil, fmt.Errorf("ltx audio_driven requires audio_track")
		}
		payload := map[string]any{
			"model":      model,
			"audio_uri":  p.resolveStage(req.AudioTrack.AssetRef),
			"prompt":     prompt,
			"resolution": res,
			"fps":        fps,
		}
		for _, ref := range req.References {
			switch ref.Role {
			case "start_frame":
				payload["image_uri"] = p.resolveStage(ref.AssetRef)
			case "end_frame":
				return "", nil, fmt.Errorf("ltx 2.5 audio-to-video does not declare end-frame support; end_frame cannot be dropped")
			case "source_video":
				return "", nil, fmt.Errorf("ltx 2.5 audio-to-video does not declare source-video extension support")
			default:
				return "", nil, fmt.Errorf("ltx 2.5 audio-to-video only maps role=start_frame to image_uri; ordinary %s references are not first frames", ref.Role)
			}
		}
		return "audio-to-video", payload, nil
	}

	var startFrame string
	for _, ref := range req.References {
		switch ref.Role {
		case "start_frame":
			if ref.Kind != "image" {
				return "", nil, fmt.Errorf("ltx 2.5 start_frame requires an image reference")
			}
			startFrame = p.resolveStage(ref.AssetRef)
		case "end_frame":
			return "", nil, fmt.Errorf("ltx 2.5 image-to-video accepts exactly one start image (verified); end-frame control is unsupported and end_frame cannot be dropped")
		case "source_video":
			return "", nil, fmt.Errorf("ltx 2.5 has no source-video extension endpoint (Extend/Retake remain on 2.3); use video_extend only on a verified model")
		default:
			// Look/location/entity references have no verified image_uri meaning.
			// Never silently turn an ordinary reference into a temporal first frame.
			return "", nil, fmt.Errorf("ltx 2.5 image-to-video accepts only role=start_frame; ordinary %s reference cannot be used as a first frame", ref.Role)
		}
	}
	if startFrame != "" {
		return "image-to-video", map[string]any{
			"model": model, "image_uri": startFrame, "prompt": prompt,
			"duration": int(math.Round(req.DurationSec)), "resolution": res,
			"fps": fps, "generate_audio": req.GenerateAudio,
		}, nil
	}
	if req.GenerationSemantic == port.SemanticKeyframedShot {
		return "", nil, fmt.Errorf("ltx keyframed_shot requires role=start_frame")
	}
	if req.GenerationSemantic != port.SemanticOmniMultishot {
		return "", nil, fmt.Errorf("ltx 2.5 does not implement semantic %s without a verified controlled-video endpoint", req.GenerationSemantic)
	}
	return "text-to-video", map[string]any{
		"model": model, "prompt": prompt,
		"duration": int(math.Round(req.DurationSec)), "resolution": res,
		"fps": fps, "generate_audio": req.GenerateAudio,
	}, nil
}

func (p *LTXProvider) GetTask(ctx context.Context, taskID string) (map[string]any, error) {
	p.mu.Lock()
	endpoint := p.jobs[taskID]
	p.mu.Unlock()
	if endpoint == "" {
		// Process restarted — try the three submit endpoints.
		for _, ep := range []string{"text-to-video", "image-to-video", "audio-to-video"} {
			if _, err := p.getJSON(ctx, "/v2/"+ep+"/"+taskID); err == nil {
				endpoint = ep
				p.mu.Lock()
				p.jobs[taskID] = ep
				p.mu.Unlock()
				break
			}
		}
		if endpoint == "" {
			return nil, fmt.Errorf("ltx job %q not found on any v2 endpoint", taskID)
		}
	}
	m, err := p.getJSON(ctx, "/v2/"+endpoint+"/"+taskID)
	if err != nil {
		return nil, err
	}
	status := mapVendorTaskStatus(strVal(m["status"]))
	out := taskEnvelope(taskID, status, "video", nil)
	if status == "completed" {
		url := ""
		if result, ok := m["result"].(map[string]any); ok {
			url = strVal(result["video_url"])
		}
		if url == "" {
			return nil, fmt.Errorf("ltx completed job missing result.video_url")
		}
		p.mu.Lock()
		p.urls[taskID] = url
		p.mu.Unlock()
		out["asset_ids"] = []string{url}
	}
	if status == "failed" {
		if errObj, ok := m["error"].(map[string]any); ok {
			out["error"] = first(strVal(errObj["message"]), strVal(errObj["type"]))
		}
	}
	return out, nil
}

func (p *LTXProvider) GetOmniTask(ctx context.Context, taskID string) (*port.OmniTask, error) {
	m, err := p.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return omniTaskFromEnvelope(m), nil
}

func (p *LTXProvider) DownloadResult(ctx context.Context, providerRef, dest string) error {
	p.mu.Lock()
	u := p.urls[providerRef]
	p.mu.Unlock()
	if u == "" {
		u = providerRef
	}
	if strings.HasPrefix(u, "data:") {
		return writeDataURIFile(u, dest)
	}
	return downloadURL(p.client, u, dest, nil)
}

func (p *LTXProvider) IterTaskSSE(ctx context.Context, taskID string) (<-chan port.SSEEvent, error) {
	return pollToSSE(ctx, func() (map[string]any, error) { return p.GetTask(ctx, taskID) })
}

func (p *LTXProvider) postJSONHeaders(ctx context.Context, path string, body any, headers map[string]string) (map[string]any, error) {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return p.do(req)
}

func (p *LTXProvider) getJSON(ctx context.Context, path string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	return p.do(req)
}

func (p *LTXProvider) do(req *http.Request) (map[string]any, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("ltx %s failed (%d): %s", req.URL.Path, resp.StatusCode, truncate(string(b), 400))
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

var (
	_ port.GenerationProvider = (*LTXProvider)(nil)
	_ port.OmniVideoProvider  = (*LTXProvider)(nil)
)
