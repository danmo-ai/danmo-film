package gen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
)

type MakeProvider struct {
	base   string
	apiKey string
	client *http.Client
}

func NewMake(base, apiKey string) *MakeProvider {
	if base == "" {
		base = "http://127.0.0.1:7800"
	}
	return &MakeProvider{
		base:   strings.TrimRight(base, "/"),
		apiKey: strings.TrimSpace(apiKey),
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

func (p *MakeProvider) ID() string { return "danmo-make" }

func (p *MakeProvider) headers() http.Header {
	h := http.Header{"Accept": []string{"application/json"}}
	if p.apiKey != "" {
		h.Set("Authorization", "Bearer "+p.apiKey)
		h.Set("X-API-Key", p.apiKey)
	}
	return h
}

func (p *MakeProvider) BaseURL() string { return p.base }

func (p *MakeProvider) Forward(ctx context.Context, method, path string, body io.Reader) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header = p.headers()
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, nil
}

func (p *MakeProvider) doJSON(ctx context.Context, method, path string, body any) (map[string]any, []byte, int, error) {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, nil, 0, err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, rdr)
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header = p.headers()
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, b, resp.StatusCode, fmt.Errorf("Make %s %s failed (%d): %s", method, path, resp.StatusCode, truncate(string(b), 300))
	}
	if len(b) == 0 {
		return map[string]any{}, b, resp.StatusCode, nil
	}
	var obj any
	if err := json.Unmarshal(b, &obj); err != nil {
		return nil, b, resp.StatusCode, err
	}
	if m, ok := obj.(map[string]any); ok {
		return m, b, resp.StatusCode, nil
	}
	return map[string]any{"value": obj}, b, resp.StatusCode, nil
}

func (p *MakeProvider) Health(ctx context.Context) (map[string]any, error) {
	m, _, _, err := p.doJSON(ctx, http.MethodGet, "/api/system/health", nil)
	return m, err
}

func (p *MakeProvider) ListModels(ctx context.Context, media string) ([]map[string]any, error) {
	// Danmo Make (DanQing-Studio): GET /api/models?installed=true[&media=]
	// installed=true → only models with at least one ready (downloaded) version.
	q := []string{"installed=true"}
	if media != "" {
		q = append(q, "media="+media)
	}
	path := "/api/models?" + strings.Join(q, "&")
	m, raw, _, err := p.doJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	items, err := parseMakeModelsPayload(m, raw, media)
	if err != nil {
		return nil, err
	}
	return items, nil
}

func parseMakeModelsPayload(m map[string]any, raw []byte, media string) ([]map[string]any, error) {
	if items, ok := m["items"].([]any); ok {
		return asMaps(items), nil
	}
	if items, ok := m["models"].([]any); ok {
		return asMaps(items), nil
	}
	// Current Make returns {"models": { "<id>": { media, family, actions, installed, … } }}
	if models, ok := m["models"].(map[string]any); ok {
		out := make([]map[string]any, 0, len(models))
		for id, rawRow := range models {
			row := map[string]any{"id": id, "label": id}
			if mm, ok := rawRow.(map[string]any); ok {
				for k, v := range mm {
					row[k] = v
				}
				if lbl := makeModelLabel(mm, id); lbl != "" {
					row["label"] = lbl
				}
				if media == "" {
					if med := strVal(mm["media"]); med != "" {
						row["media"] = med
					}
				} else {
					row["media"] = media
				}
			}
			out = append(out, row)
		}
		return out, nil
	}
	var arr []any
	if json.Unmarshal(raw, &arr) == nil {
		return asMaps(arr), nil
	}
	return nil, fmt.Errorf("unexpected /api/models payload from Make")
}

func makeModelLabel(m map[string]any, fallback string) string {
	if s := strVal(m["label"]); s != "" {
		return s
	}
	switch n := m["name"].(type) {
	case string:
		if strings.TrimSpace(n) != "" {
			return strings.TrimSpace(n)
		}
	case map[string]any:
		if zh := strVal(n["zh"]); zh != "" {
			return zh
		}
		if en := strVal(n["en"]); en != "" {
			return en
		}
	}
	if fam := strVal(m["family"]); fam != "" {
		return fam
	}
	return fallback
}

func (p *MakeProvider) GetRegistry(ctx context.Context) (map[string]any, error) {
	m, _, _, err := p.doJSON(ctx, http.MethodGet, "/api/registry", nil)
	return m, err
}

func (p *MakeProvider) ListAdapters(ctx context.Context, forModel string) (any, error) {
	path := "/api/adapters"
	if forModel != "" {
		path += "?for_model=" + forModel
	}
	m, raw, _, err := p.doJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var v any
	_ = json.Unmarshal(raw, &v)
	if v != nil {
		return v, nil
	}
	return m, nil
}

func (p *MakeProvider) CreateImage(ctx context.Context, body map[string]any) (map[string]any, error) {
	normalized, req, err := NormalizeImageBody(body)
	if err != nil {
		return nil, err
	}
	path := "/api/images/generations"
	if req.Mode == port.ImageModeEdit || req.Mode == port.ImageModeInpaint || req.Mode == port.ImageModeI2I {
		// Make uses edits for conditioned image jobs when available.
		path = "/api/images/edits"
		normalized = makeEditBody(normalized, req)
	}
	m, _, status, err := p.doJSON(ctx, http.MethodPost, path, normalized)
	if err != nil && path == "/api/images/edits" && status == 404 {
		// Older Make builds may lack /edits — fall back to generations with mode set.
		_, genReq, _ := NormalizeImageBody(body)
		m, _, _, err = p.doJSON(ctx, http.MethodPost, "/api/images/generations", makeGenerationBody(normalized, genReq))
	}
	return m, err
}

// makeEditBody translates Film's generic image contract into Make's edits
// contract. Make names the img2img family "rewrite" and takes the init image as
// `source_asset_id`; a single reference image is that init image. Multiple
// references stay untouched so Make fails loud instead of silently dropping
// conditioning.
func makeEditBody(body map[string]any, req port.ImageRequest) map[string]any {
	out := cloneMap(body)
	if strVal(out["operation"]) == "" {
		out["operation"] = "rewrite"
	}
	if strVal(out["source_asset_id"]) == "" {
		if refs := filterNonEmptyURLs(req.ReferenceImages); len(refs) == 1 {
			out["source_asset_id"] = refs[0]
			delete(out, "reference_asset_ids")
			delete(out, "reference_images")
		}
	}
	return out
}

// makeGenerationBody restores the mode a generation endpoint expects when the
// edits endpoint is unavailable.
func makeGenerationBody(body map[string]any, req port.ImageRequest) map[string]any {
	out := cloneMap(body)
	delete(out, "operation")
	out["mode"] = string(req.Mode)
	return out
}

// CreateOmniVideo submits a typed ShotGroup job to Make's LTX 2.5 family.
// Reference groups use /api/videos/generations with media_references; a
// keyframed shot uses /api/videos/edits with the versioned first frame as the
// source image. End frames and source-video extension are not supported by
// the local LTX 2.5 family and fail loud.
func (p *MakeProvider) CreateOmniVideo(ctx context.Context, req port.OmniVideoRequest) (*port.OmniTask, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	model := bareOmniModel(req.ModelProfile)
	if model == "" {
		return nil, fmt.Errorf("make video model id is required")
	}
	startFrame := ""
	var refs []map[string]any
	for _, ref := range req.References {
		switch ref.Role {
		case "start_frame":
			if ref.Kind != "image" {
				return nil, fmt.Errorf("make ltx start_frame must be an image, got %q", ref.Kind)
			}
			startFrame = ref.AssetRef
			continue
		case "end_frame":
			return nil, fmt.Errorf("make ltx 2.5 does not support end_frame; the tail frame cannot be dropped silently")
		case "source_video":
			return nil, fmt.Errorf("make ltx 2.5 does not support source_video extension")
		}
		if ref.Kind != "image" && ref.Kind != "audio" {
			return nil, fmt.Errorf("make ltx 2.5 accepts image/audio references only (got %q)", ref.Kind)
		}
		refs = append(refs, map[string]any{"kind": ref.Kind, "asset_id": ref.AssetRef})
	}
	prompt := strings.TrimSpace(req.ScenePrompt)
	if prompt == "" {
		return nil, fmt.Errorf("make video requires scene_prompt")
	}
	// LTX 2.5 distilled rejects vendor negative_prompt fields; carry the intent
	// in the prompt instead of dropping it.
	if np := strings.TrimSpace(req.NegativePrompt); np != "" {
		prompt += "\nAvoid: " + np
	}
	body := map[string]any{"model": model, "prompt": prompt}
	size := ""
	if req.Resolution != "" || req.AspectRatio != "" {
		res := strings.TrimSpace(req.Resolution)
		if res == "" {
			res = "720P"
		}
		if resolved, err := req.CapabilitySnapshot.ResolveResolutionPixels(res, req.AspectRatio); err == nil {
			size = resolved
		}
	}
	if size == "" {
		size = makeVideoSize(req.Resolution)
	}
	if size != "" {
		body["size"] = size
	}
	fps := int(math.Round(req.FPS))
	if fps <= 0 {
		fps = 24
	}
	body["fps"] = fps
	if req.DurationSec > 0 {
		// LTX uses 8n+1 frame counts; keep whole seconds within the 20s cap.
		frames := int(math.Round(req.DurationSec)) * fps
		if frames < 9 {
			frames = 9
		}
		frames = ((frames-1)/8)*8 + 1
		body["num_frames"] = frames
	}
	path := "/api/videos/generations"
	if req.GenerationSemantic == port.SemanticKeyframedShot {
		if startFrame == "" {
			return nil, fmt.Errorf("keyframed_shot requires a start_frame asset")
		}
		path = "/api/videos/edits"
		body["source_asset_id"] = startFrame
	} else if len(refs) > 0 {
		body["media_references"] = refs
		// Ref2VA requires the multi-subject reference LoRA installed in Make.
		body["adapters"] = []map[string]any{{"id": "ltx25-msr-lora", "weight": 1.0}}
	}
	m, _, _, err := p.doJSON(ctx, http.MethodPost, path, body)
	if err != nil {
		return nil, err
	}
	id := first(strVal(m["id"]), strVal(m["task_id"]))
	if id == "" {
		return nil, fmt.Errorf("make video task id missing: %v", m)
	}
	return &port.OmniTask{ID: id, Status: first(strVal(m["status"]), "queued"), Kind: "video", Raw: m}, nil
}

// makeVideoSize maps Film resolution labels onto Make "WxH" sizes.
func makeVideoSize(res string) string {
	r := strings.ToLower(strings.TrimSpace(res))
	if r == "" {
		return ""
	}
	if strings.Contains(r, "x") {
		return r
	}
	switch {
	case strings.Contains(r, "1080"):
		return "1920x1080"
	case strings.Contains(r, "720"):
		return "1280x720"
	case strings.Contains(r, "480"):
		return "832x480"
	default:
		return ""
	}
}

// ListVoices queries Make's live local voice catalog.
func (p *MakeProvider) ListVoices(ctx context.Context) ([]map[string]any, error) {
	m, _, _, err := p.doJSON(ctx, http.MethodGet, "/api/voices", nil)
	if err != nil {
		return nil, fmt.Errorf("danmo-make voice list unavailable: %w", err)
	}
	rows, _ := m["items"].([]any)
	if rows == nil {
		rows, _ = m["voices"].([]any)
	}
	var out []map[string]any
	for _, it := range rows {
		row, ok := it.(map[string]any)
		if !ok {
			continue
		}
		id := first(strVal(row["voice_id"]), strVal(row["id"]))
		if id == "" {
			continue
		}
		out = append(out, map[string]any{"voice_id": id, "name": first(strVal(row["name"]), strVal(row["label"])), "type": "local"})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("danmo-make /api/voices returned no voices")
	}
	return out, nil
}

// CreateAudio posts a typed TTS job to Make's audio generations API.
func (p *MakeProvider) CreateAudio(ctx context.Context, req port.AudioRequest) (*port.OmniTask, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	body := map[string]any{
		"model": req.Model, "input": req.Text, "format": req.Format,
	}
	if req.Voice != "" {
		body["voice"] = req.Voice
	}
	if req.Speed > 0 {
		body["speed"] = req.Speed
	}
	if len(req.Extra) > 0 {
		body["extra"] = req.Extra
	}
	m, _, _, err := p.doJSON(ctx, http.MethodPost, "/api/audios/generations", body)
	if err != nil {
		return nil, err
	}
	return &port.OmniTask{ID: strVal(m["task_id"]), Status: strVal(m["status"]), Raw: m}, nil
}

func (p *MakeProvider) GetTask(ctx context.Context, taskID string) (map[string]any, error) {
	m, _, _, err := p.doJSON(ctx, http.MethodGet, "/api/tasks/"+taskID, nil)
	if err != nil {
		return nil, err
	}
	// Make nests produced assets under result.asset_ids; the ingest path reads
	// the flat envelope shape shared by the cloud adapters.
	if _, ok := m["asset_ids"]; !ok {
		if res, ok := m["result"].(map[string]any); ok {
			if ids := rawAssetIDList(res["asset_ids"]); len(ids) > 0 {
				m["asset_ids"] = ids
			}
			if errText := strVal(res["error"]); errText != "" && strVal(m["error"]) == "" {
				m["error"] = errText
			}
		}
	}
	if strVal(m["error"]) == "" {
		m["error"] = strVal(m["error_message"])
	}
	return m, nil
}

func rawAssetIDList(v any) []string {
	var out []string
	switch raw := v.(type) {
	case []any:
		for _, item := range raw {
			if id := strVal(item); id != "" {
				out = append(out, id)
			}
		}
	case []string:
		out = append(out, raw...)
	}
	return out
}

func (p *MakeProvider) CancelTask(ctx context.Context, taskID string) error {
	_, _, _, err := p.doJSON(ctx, http.MethodDelete, "/api/tasks/"+taskID, nil)
	return err
}

func (p *MakeProvider) DownloadResult(ctx context.Context, providerRef, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/assets/"+providerRef+"/file", nil)
	if err != nil {
		return err
	}
	req.Header = p.headers()
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("Make result download failed (%d): %s", resp.StatusCode, truncate(string(b), 300))
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func (p *MakeProvider) StageInput(ctx context.Context, path, mime string) (map[string]any, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("stage path missing: %s", path)
	}
	defer f.Close()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return nil, err
	}
	_ = w.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/api/assets", &buf)
	if err != nil {
		return nil, err
	}
	req.Header = p.headers()
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Make stage_input_file failed (%d): %s", resp.StatusCode, truncate(string(b), 300))
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func (p *MakeProvider) IterTaskSSE(ctx context.Context, taskID string) (<-chan port.SSEEvent, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/tasks/"+taskID+"/stream", nil)
	if err != nil {
		return nil, err
	}
	req.Header = p.headers()
	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("Make task stream failed (%d)", resp.StatusCode)
	}
	ch := make(chan port.SSEEvent)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		readSSE(resp.Body, ch)
	}()
	return ch, nil
}

func asMaps(items []any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
