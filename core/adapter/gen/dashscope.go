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

// DashScope 通义万相 Wan 3.0 video-synthesis + entity image creation — official async API.
type DashScopeProvider struct {
	base   string // native AIGC root (no /compatible-mode, no /api/v1)
	apiKey string
	model  string
	client *http.Client
	mu     sync.Mutex
	staged map[string]stagedFile
	urls   map[string]string
}

func NewDashScope(base, apiKey, model string) *DashScopeProvider {
	if model == "" {
		model = "wan3.0-video"
	}
	return &DashScopeProvider{
		base:   normalizeDashScopeBase(base),
		apiKey: apiKey,
		model:  model,
		client: &http.Client{Timeout: 120 * time.Second},
		staged: map[string]stagedFile{},
		urls:   map[string]string{},
	}
}

// normalizeDashScopeBase maps LLM-style OpenAI-compatible URLs onto the
// native DashScope host used by /api/v1/services/aigc/* and /api/v1/tasks/*.
func normalizeDashScopeBase(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return "https://dashscope.aliyuncs.com"
	}
	low := strings.ToLower(base)
	for _, suf := range []string{
		"/compatible-mode/v1",
		"/compatible-mode",
		"/api/v1",
	} {
		if strings.HasSuffix(low, suf) {
			base = base[:len(base)-len(suf)]
			base = strings.TrimRight(base, "/")
			low = strings.ToLower(base)
		}
	}
	if base == "" {
		return "https://dashscope.aliyuncs.com"
	}
	return base
}

func (p *DashScopeProvider) ID() string { return "dashscope" }

func (p *DashScopeProvider) Health(_ context.Context) (map[string]any, error) {
	if p.apiKey == "" {
		return map[string]any{"ok": false, "configured": false, "error": "missing DashScope API key"}, nil
	}
	return map[string]any{"ok": true, "configured": true, "vendor": "dashscope-wan"}, nil
}

func (p *DashScopeProvider) ListModels(ctx context.Context, media string) ([]map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("dashscope API key not configured")
	}
	var errs []string
	// 1) OpenAI-compat list — Token Plan returns the full subscription set here
	// (qwen-image-*, wan2.7-image*, wan3.0-video, chat models, …). No local catalog.
	if items, err := p.listCompatModels(ctx, media); err == nil && len(items) > 0 {
		return ensureConfiguredModel(items, p.model, media, p.model), nil
	} else if err != nil {
		errs = append(errs, err.Error())
	}
	// 2) Native Model Studio list (workspace / intl open-platform hosts).
	if items, err := p.listNativeModels(ctx, media); err == nil && len(items) > 0 {
		return ensureConfiguredModel(items, p.model, media, p.model), nil
	} else if err != nil {
		errs = append(errs, err.Error())
	}
	if len(errs) == 0 {
		errs = append(errs, "empty model list")
	}
	return nil, fmt.Errorf("dashscope list models failed: %s", strings.Join(errs, "; "))
}

func (p *DashScopeProvider) listCompatModels(ctx context.Context, media string) ([]map[string]any, error) {
	m, err := p.getURL(ctx, p.base+"/compatible-mode/v1/models")
	if err != nil {
		return nil, err
	}
	return parseOpenAIStyleModels(m, media)
}

func (p *DashScopeProvider) listNativeModels(ctx context.Context, media string) ([]map[string]any, error) {
	var out []map[string]any
	seen := map[string]bool{}
	pageSize := 100
	for page := 1; page <= 50; page++ {
		path := "/api/v1/models?" + dashscopeModelsQuery(media, page, pageSize)
		m, err := p.getURL(ctx, p.base+path)
		if err != nil {
			return nil, err
		}
		items, total, err := parseDashScopeModelsPage(m, media)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			id := strVal(it["id"])
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, it)
		}
		if total > 0 && len(seen) >= total {
			break
		}
		if len(items) < pageSize {
			break
		}
	}
	return out, nil
}

func (p *DashScopeProvider) getURL(ctx context.Context, url string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Accept", "application/json")
	return p.do(req)
}

func (p *DashScopeProvider) GetRegistry(ctx context.Context) (map[string]any, error) {
	items, _ := p.ListModels(ctx, "")
	return map[string]any{"models": items}, nil
}

func (p *DashScopeProvider) ListAdapters(_ context.Context, _ string) (any, error) {
	return map[string]any{"items": []any{}}, nil
}

func (p *DashScopeProvider) StageInput(_ context.Context, path, mime string) (map[string]any, error) {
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

func (p *DashScopeProvider) resolveStage(id string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.staged[id]; ok {
		return s.URI
	}
	return id
}

func (p *DashScopeProvider) CreateImage(ctx context.Context, body map[string]any) (map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("dashscope API key not configured")
	}
	req, err := ParseImageRequest(body)
	if err != nil {
		return nil, err
	}
	model := first(req.Model, "qwen-image-3.0-pro")
	prompt := req.Prompt
	if np := strings.TrimSpace(req.NegativePrompt); np != "" {
		// Native text2image supports negative_prompt; the multimodal route does
		// not. Preserve the caller's exclusions instead of silently dropping them.
		if dashUsesMultimodalImage(model) {
			prompt += "\nExclude from the generated image: " + np
		}
	}
	size := dashImageSize(req.Size)
	refs := filterNonEmptyURLs(req.ReferenceImages)
	if req.SourceID != "" {
		// Ensure source participates as a reference for i2i/edit.
		found := false
		for _, r := range refs {
			if r == req.SourceID {
				found = true
				break
			}
		}
		if !found {
			refs = append([]string{req.SourceID}, refs...)
		}
	}
	switch req.Mode {
	case port.ImageModeT2I:
		if dashUsesMultimodalImage(model) {
			return p.createImageMultimodal(ctx, model, prompt, size, nil)
		}
	case port.ImageModeI2I, port.ImageModeEdit:
		if len(refs) == 0 {
			return nil, fmt.Errorf("dashscope %s requires reference/source image", req.Mode)
		}
		return p.createImageMultimodal(ctx, model, prompt, size, refs)
	case port.ImageModeInpaint:
		return nil, fmt.Errorf("dashscope image inpaint is not supported via this adapter yet")
	default:
		return nil, fmt.Errorf("dashscope unsupported image mode %q", req.Mode)
	}
	payload := map[string]any{
		"model":      model,
		"input":      map[string]any{"prompt": prompt},
		"parameters": map[string]any{"size": size, "n": 1},
	}
	if np := strings.TrimSpace(req.NegativePrompt); np != "" {
		payload["parameters"].(map[string]any)["negative_prompt"] = np
	}
	m, err := p.postJSON(ctx, "/api/v1/services/aigc/text2image/image-synthesis", payload, true)
	if err != nil {
		return nil, err
	}
	tid := nestedOrFlatID(m)
	if tid == "" {
		if out, ok := m["output"].(map[string]any); ok {
			tid = strVal(out["task_id"])
		}
	}
	if tid == "" {
		return nil, fmt.Errorf("dashscope image task id missing")
	}
	return taskEnvelope(tid, "queued", "image", nil), nil
}

// dashUsesMultimodalImage: Qwen-Image / Wan 2.6+ image / Wan 2.7-image / Z-Image
// use /aigc/multimodal-generation/generation (sync). Works on both open-platform
// (dashscope.aliyuncs.com) and Token Plan (token-plan.*.maas.aliyuncs.com) hosts.
// Older wanx* stay on text2image async (open-platform only).
func dashUsesMultimodalImage(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(m, "qwen-image"):
		return true
	case strings.HasPrefix(m, "wan2.6-image"), strings.HasPrefix(m, "wan2.7-image"),
		strings.HasPrefix(m, "wan2.6-t2i"), strings.HasPrefix(m, "wan2.5-t2i"):
		return true
	case strings.HasPrefix(m, "wan2.6"), strings.HasPrefix(m, "wan2.7"):
		// wan2.6-t2v / wan2.7-i2v are video — not multimodal image.
		if strings.Contains(m, "-t2v") || strings.Contains(m, "-i2v") || strings.Contains(m, "-kf2v") || strings.Contains(m, "video") {
			return false
		}
		return strings.Contains(m, "image") || strings.Contains(m, "t2i")
	case strings.HasPrefix(m, "z-image"):
		return true
	default:
		return false
	}
}

func dashImageSize(size string) string {
	size = strings.TrimSpace(size)
	if size == "" {
		return "1024*1024"
	}
	return strings.ReplaceAll(size, "x", "*")
}

func bodyStringIDs(v any) []string {
	switch t := v.(type) {
	case []string:
		out := make([]string, 0, len(t))
		for _, s := range t {
			s = strings.TrimSpace(s)
			if s != "" {
				out = append(out, s)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(t))
		for _, raw := range t {
			s := strings.TrimSpace(fmt.Sprint(raw))
			if s != "" && s != "<nil>" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func (p *DashScopeProvider) createImageMultimodal(ctx context.Context, model, prompt, size string, refs []string) (map[string]any, error) {
	params := map[string]any{"n": 1}
	if size != "" {
		params["size"] = size
	}
	content := make([]any, 0, len(refs)+1)
	for _, id := range refs {
		uri := p.resolveStage(id)
		if uri == "" {
			return nil, fmt.Errorf("dashscope reference image %q not staged", id)
		}
		content = append(content, map[string]any{"image": uri})
	}
	content = append(content, map[string]any{"text": prompt})
	payload := map[string]any{
		"model": model,
		"input": map[string]any{
			"messages": []any{
				map[string]any{
					"role":    "user",
					"content": content,
				},
			},
		},
		"parameters": params,
	}
	m, err := p.postJSON(ctx, "/api/v1/services/aigc/multimodal-generation/generation", payload, false)
	if err != nil {
		return nil, err
	}
	url := dashMultimodalImageURL(m)
	if url == "" {
		// Some workspace/model combos still return async task ids.
		tid := ""
		if out, ok := m["output"].(map[string]any); ok {
			tid = strVal(out["task_id"])
		}
		if tid == "" {
			tid = nestedOrFlatID(m)
		}
		if tid != "" {
			return taskEnvelope(tid, "queued", "image", nil), nil
		}
		return nil, fmt.Errorf("dashscope multimodal image missing url: %v", m)
	}
	tid := "img_" + first(strVal(m["request_id"]), fmt.Sprintf("%d", time.Now().UnixNano()))
	p.mu.Lock()
	p.urls[tid] = url
	p.mu.Unlock()
	return taskEnvelope(tid, "completed", "image", map[string]any{"asset_ids": []string{url}}), nil
}

func dashMultimodalImageURL(m map[string]any) string {
	out, _ := m["output"].(map[string]any)
	if out == nil {
		return ""
	}
	if u := dashResultsURL(out); u != "" {
		return u
	}
	choices, _ := out["choices"].([]any)
	for _, c := range choices {
		cm, _ := c.(map[string]any)
		msg, _ := cm["message"].(map[string]any)
		content, _ := msg["content"].([]any)
		for _, part := range content {
			pm, _ := part.(map[string]any)
			if u := first(strVal(pm["image"]), strVal(pm["url"])); u != "" {
				return u
			}
		}
	}
	return ""
}

// CreateOmniVideo submits a typed ShotGroup job to Wan 3.0 (wan3.0-video /
// wan3.0-video-prime). One official async endpoint; the model routes on
// input.media types. Legacy wan2.x per-shot protocols are removed — models
// without a verified capability row fail loud in the Router before this.
func (p *DashScopeProvider) CreateOmniVideo(ctx context.Context, req port.OmniVideoRequest) (*port.OmniTask, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("dashscope API key not configured")
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	model := bareOmniModel(req.ModelProfile)
	if !strings.HasPrefix(strings.ToLower(model), "wan3.0-video") {
		return nil, fmt.Errorf("dashscope adapter only implements Wan 3.0 (got %q); 该模型不符合原生多镜头生产契约", model)
	}
	payload, err := p.buildWan3OmniPayload(model, req)
	if err != nil {
		return nil, err
	}
	m, err := p.postJSON(ctx, "/api/v1/services/aigc/video-generation/video-synthesis", payload, true)
	if err != nil {
		return nil, err
	}
	tid := ""
	if out, ok := m["output"].(map[string]any); ok {
		tid = strVal(out["task_id"])
	}
	if tid == "" {
		tid = nestedOrFlatID(m)
	}
	if tid == "" {
		return nil, fmt.Errorf("dashscope video task id missing")
	}
	return &port.OmniTask{ID: tid, Status: "queued", Kind: "video", Raw: m}, nil
}

// CreateAudio submits a Qwen-Audio-TTS job (Token Plan SpeechSynthesizer face).
// The response carries a time-limited audio URL; it is cached as a completed
// local task so the generic ingest path downloads the bytes into Film assets.
func (p *DashScopeProvider) CreateAudio(ctx context.Context, req port.AudioRequest) (*port.OmniTask, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("dashscope API key not configured")
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	format := first(req.Format, "wav")
	payload := map[string]any{
		"model": req.Model,
		"input": map[string]any{
			"text": req.Text, "voice": req.Voice, "format": format, "sample_rate": 24000,
		},
	}
	m, err := p.postJSON(ctx, "/api/v1/services/audio/tts/SpeechSynthesizer", payload, false)
	if err != nil {
		return nil, err
	}
	url := ""
	if out, ok := m["output"].(map[string]any); ok {
		if audio, ok := out["audio"].(map[string]any); ok {
			url = strVal(audio["url"])
		}
	}
	if url == "" {
		return nil, fmt.Errorf("dashscope TTS response missing output.audio.url: %v", m)
	}
	tid := fmt.Sprintf("tts_%d", time.Now().UnixNano())
	p.mu.Lock()
	p.urls[tid] = url
	p.mu.Unlock()
	return &port.OmniTask{ID: tid, Status: "completed", Kind: "audio", Raw: m}, nil
}

// qwenTTSVoices is the documented system voice catalog for
// qwen-audio-3.0-tts-plus (vendor voice list, not a model catalog).
var qwenTTSVoices = []map[string]any{
	{"voice_id": "longanlingxin", "name": "龙安灵心 · 知心温暖音", "type": "female", "models": []string{"qwen-audio-3.0-tts-plus"}},
	{"voice_id": "longanlufeng", "name": "龙安鲁风 · 明亮开朗音", "type": "male", "models": []string{"qwen-audio-3.0-tts-plus"}},
	{"voice_id": "longanfengyue", "name": "龙安风悦 · 自然亲切音", "type": "female", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "longanyuanfei", "name": "龙安元妃 · 高傲妃子音", "type": "female", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "longanlingxi", "name": "龙安灵希 · 可爱甜美音", "type": "female", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "longanxiaoxin", "name": "龙安小昕 · 亲切活泼音", "type": "female", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "longanhuan_v3.6", "name": "龙安欢 · 天真男童", "type": "female", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "longjielidou_v3.6", "name": "龙杰力豆 · 软糯可爱音", "type": "male", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "longpaopao_v3.6", "name": "龙泡泡 · 顽皮少年音", "type": "female", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "longhuohuo_v3.6", "name": "龙火火 · 川普大叔音", "type": "male", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "longchuanshu_v3.6", "name": "龙川叔 · 温暖英音", "type": "male", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "loongmary", "name": "Mary · 温暖英音", "type": "female", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "loongeva_v3.6", "name": "Eva · 高智美音", "type": "female", "models": []string{"qwen-audio-3.0-tts-flash"}},
	{"voice_id": "loongjohn", "name": "John · 沉稳亲切美音", "type": "male", "models": []string{"qwen-audio-3.0-tts-flash"}},
}

// ListVoices returns the documented Qwen-Audio-TTS system voices. Cloned
// voices are entered manually by their vendor voice id.
func (p *DashScopeProvider) ListVoices(_ context.Context) ([]map[string]any, error) {
	if p.apiKey == "" {
		return nil, fmt.Errorf("dashscope API key not configured")
	}
	out := make([]map[string]any, len(qwenTTSVoices))
	copy(out, qwenTTSVoices)
	return out, nil
}

func bareOmniModel(profileRef string) string {
	ref := strings.TrimSpace(profileRef)
	if i := strings.LastIndex(ref, "/"); i >= 0 && i+1 < len(ref) {
		return strings.TrimSpace(ref[i+1:])
	}
	return ref
}

// buildWan3OmniPayload maps the typed group onto Wan 3.0 input.media + parameters.
// Verified media types: first_frame/last_frame (temporal frames, exclusive with
// reference_*), reference_image/video/audio, source_video extension via
// reference_video. Unverified combinations fail loud.
func (p *DashScopeProvider) buildWan3OmniPayload(model string, req port.OmniVideoRequest) (map[string]any, error) {
	prompt := strings.TrimSpace(req.ScenePrompt)
	if prompt == "" {
		return nil, fmt.Errorf("wan3.0 requires scene_prompt")
	}
	if np := strings.TrimSpace(req.NegativePrompt); np != "" {
		prompt += "\nAvoid: " + np
	}
	switch {
	case req.GenerationSemantic == port.SemanticVideoExtend:
		prompt = "Extend the reference video: " + prompt
	case req.EditIntent == "refine":
		prompt = "Edit the reference video: " + prompt
	case req.EditIntent == "extend":
		prompt = "Extend the reference video: " + prompt
	}
	input := map[string]any{"prompt": prompt}
	media := make([]map[string]any, 0, len(req.References)+1)
	nImage, nVideo, nAudio, nFirst, nLast := 0, 0, 0, 0, 0
	for _, ref := range req.References {
		url := p.resolveStage(ref.AssetRef)
		if url == "" {
			return nil, fmt.Errorf("wan3.0 reference %q not staged", ref.AssetRef)
		}
		switch ref.Role {
		case "start_frame":
			if ref.Kind != "image" {
				return nil, fmt.Errorf("wan3.0 start_frame must be an image, got %q", ref.Kind)
			}
			nFirst++
			media = append(media, map[string]any{"type": "first_frame", "url": url})
			continue
		case "end_frame":
			if ref.Kind != "image" {
				return nil, fmt.Errorf("wan3.0 end_frame must be an image, got %q", ref.Kind)
			}
			nLast++
			media = append(media, map[string]any{"type": "last_frame", "url": url})
			continue
		}
		switch ref.Kind {
		case "image":
			nImage++
			media = append(media, map[string]any{"type": "reference_image", "url": url})
		case "video":
			nVideo++
			media = append(media, map[string]any{"type": "reference_video", "url": url})
		case "audio":
			nAudio++
			media = append(media, map[string]any{"type": "reference_audio", "url": url})
		default:
			return nil, fmt.Errorf("wan3.0 unsupported reference kind %q", ref.Kind)
		}
	}
	if nFirst > 1 || nLast > 1 {
		return nil, fmt.Errorf("wan3.0 accepts at most one first_frame and one last_frame (got %d/%d)", nFirst, nLast)
	}
	if nLast > 0 && nFirst == 0 {
		return nil, fmt.Errorf("wan3.0 last_frame requires a first_frame; end-only keyframing is not supported")
	}
	if (nFirst > 0 || nLast > 0) && (nImage > 0 || nVideo > 0 || nAudio > 0) {
		return nil, fmt.Errorf("wan3.0 first_frame/last_frame are exclusive with reference_image/video/audio; split the group or drop the frames explicitly")
	}
	if nImage > 10 || nVideo > 5 || nAudio > 5 {
		return nil, fmt.Errorf("wan3.0 reference limits exceeded (images %d/10, videos %d/5, audios %d/5); split the group explicitly", nImage, nVideo, nAudio)
	}
	if (req.EditIntent != "" || req.GenerationSemantic == port.SemanticVideoExtend) && nVideo == 0 {
		return nil, fmt.Errorf("wan3.0 %s requires a source reference_video binding", first(req.EditIntent, string(req.GenerationSemantic)))
	}
	if req.GenerationSemantic == port.SemanticVideoExtend {
		nSource := 0
		for _, ref := range req.References {
			if ref.Role == "source_video" {
				nSource++
			}
		}
		if nSource != 1 || nVideo != 1 {
			return nil, fmt.Errorf("wan3.0 video_extend requires exactly one role=source_video and no ordinary reference_video ambiguity")
		}
	}
	if len(media) > 0 {
		input["media"] = media
	}
	params := map[string]any{
		// Film's scene prompt is authoritative — no vendor prompt rewriting.
		"prompt_extend": false,
	}
	if req.EditIntent == "refine" {
		// Official recommendation: keep source aspect ratio and duration.
		params["ratio"] = "adaptive"
		params["duration"] = -1
	} else {
		if req.DurationSec > 0 {
			params["duration"] = int(math.Round(req.DurationSec))
		}
		if len(media) > 0 {
			params["ratio"] = "adaptive"
		} else if aspect := port.NormalizeAspectRatio(req.AspectRatio); aspect != "" {
			params["ratio"] = aspect
		}
	}
	if res := dashVideoResolution(req.Resolution); res != "" {
		params["resolution"] = res
	}
	return map[string]any{"model": model, "input": input, "parameters": params}, nil
}

// GetOmniTask polls the async task in typed form.
func (p *DashScopeProvider) GetOmniTask(ctx context.Context, taskID string) (*port.OmniTask, error) {
	m, err := p.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return omniTaskFromEnvelope(m), nil
}

func omniTaskFromEnvelope(m map[string]any) *port.OmniTask {
	t := &port.OmniTask{
		ID: strVal(m["id"]), Status: strVal(m["status"]), Kind: strVal(m["kind"]),
		Error: strVal(m["error"]), Raw: m,
	}
	if ids, ok := m["asset_ids"].([]string); ok {
		t.ProviderAssetIDs = ids
	} else if arr, ok := m["asset_ids"].([]any); ok {
		for _, v := range arr {
			if s := strVal(v); s != "" {
				t.ProviderAssetIDs = append(t.ProviderAssetIDs, s)
			}
		}
	}
	if cuts, ok := m["cut_points_sec"].([]float64); ok {
		t.CutPointsSec = cuts
	}
	return t
}

func dashVideoResolution(res string) string {
	r := strings.ToUpper(strings.TrimSpace(res))
	if r == "" {
		return ""
	}
	switch {
	case strings.Contains(r, "480"), r == "480P":
		return "480P"
	case strings.Contains(r, "720"), r == "720P":
		return "720P"
	case strings.Contains(r, "1080"), r == "1080P":
		return "1080P"
	default:
		return res
	}
}

func (p *DashScopeProvider) GetTask(ctx context.Context, taskID string) (map[string]any, error) {
	// Sync image/TTS results are cached locally (no /tasks poll).
	p.mu.Lock()
	if u := p.urls[taskID]; u != "" && strings.HasPrefix(taskID, "img_") {
		p.mu.Unlock()
		return taskEnvelope(taskID, "completed", "image", map[string]any{"asset_ids": []string{u}}), nil
	}
	if u := p.urls[taskID]; u != "" && strings.HasPrefix(taskID, "tts_") {
		p.mu.Unlock()
		return taskEnvelope(taskID, "completed", "audio", map[string]any{"asset_ids": []string{u}}), nil
	}
	p.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/v1/tasks/"+taskID, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	m, err := p.do(req)
	if err != nil {
		return nil, err
	}
	outp, _ := m["output"].(map[string]any)
	status := mapVendorTaskStatus(strVal(outp["task_status"]))
	if status == "queued" {
		status = mapVendorTaskStatus(strVal(m["task_status"]))
	}
	url := first(strVal(outp["video_url"]), dashResultsURL(outp))
	kind := "video"
	if url == "" {
		if img := first(strVal(outp["image_url"]), dashResultsURL(outp)); img != "" {
			url = img
			kind = "image"
		}
	} else if strings.Contains(strings.ToLower(url), ".png") || strings.Contains(strings.ToLower(url), ".jpg") {
		kind = "image"
	}
	out := taskEnvelope(taskID, status, kind, nil)
	if status == "failed" {
		code := first(strVal(outp["code"]), strVal(m["code"]))
		message := first(strVal(outp["message"]), strVal(m["message"]))
		out["error"] = strings.TrimSpace(strings.TrimSpace(code + " " + message))
		if out["error"] == "" {
			out["error"] = "dashscope video task failed without a provider error message"
		}
	}
	if status == "completed" {
		if url == "" {
			return nil, fmt.Errorf("dashscope completed task missing video/image url")
		}
		p.mu.Lock()
		p.urls[taskID] = url
		p.mu.Unlock()
		out["asset_ids"] = []string{url}
	}
	return out, nil
}

func (p *DashScopeProvider) DownloadResult(_ context.Context, providerRef, dest string) error {
	p.mu.Lock()
	u := p.urls[providerRef]
	p.mu.Unlock()
	if u == "" {
		u = providerRef
	}
	return downloadURL(p.client, u, dest, nil)
}

func (p *DashScopeProvider) IterTaskSSE(ctx context.Context, taskID string) (<-chan port.SSEEvent, error) {
	return pollToSSE(ctx, func() (map[string]any, error) { return p.GetTask(ctx, taskID) })
}

func (p *DashScopeProvider) postJSON(ctx context.Context, path string, body any, async bool) (map[string]any, error) {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	if async {
		req.Header.Set("X-DashScope-Async", "enable")
	}
	return p.do(req)
}

func (p *DashScopeProvider) do(req *http.Request) (map[string]any, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		msg := truncate(string(b), 400)
		if strings.Contains(string(b), "Unpurchased") || strings.Contains(string(b), "Model not exist") {
			return nil, fmt.Errorf("dashscope %s failed (%d): model not in this Key/plan — Token Plan 请选套餐列表中的 id（如 qwen-image-3.0-pro、wan2.7-image），并保持 Base URL 为 token-plan.*.maas…；开放平台用 sk- + dashscope.aliyuncs.com。raw: %s", req.URL.Path, resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("dashscope %s failed (%d): %s", req.URL.Path, resp.StatusCode, msg)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func dashResultsURL(out map[string]any) string {
	if res, ok := out["results"].([]any); ok && len(res) > 0 {
		if r, ok := res[0].(map[string]any); ok {
			return first(strVal(r["url"]), strVal(r["video_url"]))
		}
	}
	return strVal(out["output_video_url"])
}
