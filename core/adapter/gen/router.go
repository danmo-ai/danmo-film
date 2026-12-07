package gen

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/port"
)

const taskIDSep = ":"

// Router dispatches image/video/audio jobs to the profile that owns the model.
// Video refs use generation_profiles, image refs image_profiles, audio refs
// audio_profiles. Model refs are profile_id/model_id (same shape as LLM).
// Task ids are rewritten as profile_id:native_task_id so GetTask / SSE route.
// video jobs are typed port.OmniVideoRequest — capability validation happens
// here against the verified settings catalog; no map-based video bypass.
type Router struct {
	mu           sync.RWMutex
	settings     config.Settings
	videoClients map[string]port.GenerationProvider
	imageClients map[string]port.GenerationProvider
	audioClients map[string]port.GenerationProvider
}

func NewRouter(settings config.Settings) (*Router, error) {
	r := &Router{
		settings:     config.Clone(settings),
		videoClients: map[string]port.GenerationProvider{},
		imageClients: map[string]port.GenerationProvider{},
		audioClients: map[string]port.GenerationProvider{},
	}
	if err := r.rebuildLocked(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Router) ID() string { return "gen-router" }

func (r *Router) Update(settings config.Settings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settings = config.Clone(settings)
	r.videoClients = map[string]port.GenerationProvider{}
	r.imageClients = map[string]port.GenerationProvider{}
	r.audioClients = map[string]port.GenerationProvider{}
	return r.rebuildLocked()
}

func (r *Router) rebuildLocked() error {
	var firstErr error
	load := func(profiles []config.GenProfile, dest map[string]port.GenerationProvider) {
		for _, p := range profiles {
			if !p.Enabled {
				continue
			}
			c, err := clientForProfile(p)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			dest[p.ID] = c
		}
	}
	load(config.GenerationProfiles(r.settings), r.videoClients)
	load(config.ImageProfiles(r.settings), r.imageClients)
	load(config.AudioProfiles(r.settings), r.audioClients)
	if firstErr != nil && len(r.videoClients) == 0 && len(r.imageClients) == 0 && len(r.audioClients) == 0 {
		return firstErr
	}
	return nil
}

func clientForProfile(p config.GenProfile) (port.GenerationProvider, error) {
	return clientForVendor(config.GenVendor{
		ID:      p.ID,
		Vendor:  config.NormalizeGenVendorID(p.Vendor),
		Enabled: p.Enabled,
		BaseURL: p.BaseURL,
		APIKey:  p.APIKey,
		Models:  p.Models,
	})
}

func clientForVendor(v config.GenVendor) (port.GenerationProvider, error) {
	defaultModel := ""
	for _, m := range v.Models {
		if m.Enabled && m.ID != "" {
			defaultModel = m.ID
			break
		}
	}
	kind := config.NormalizeImageVendorID(v.Vendor)
	if kind == "" {
		kind = config.NormalizeGenVendorID(v.Vendor)
	}
	if kind == "" {
		kind = config.NormalizeAudioVendorID(v.Vendor)
	}
	switch kind {
	case "danmo-make":
		return NewMake(
			config.FirstNonEmpty(os.Getenv("FILM_MAKE_BASE_URL"), v.BaseURL, "http://127.0.0.1:7800"),
			config.FirstNonEmpty(os.Getenv("FILM_MAKE_API_KEY"), v.APIKey),
		), nil
	case "dashscope", "dashscope-token-plan":
		return NewDashScope(
			config.FirstNonEmpty(os.Getenv("FILM_DASHSCOPE_BASE_URL"), v.BaseURL),
			config.FirstNonEmpty(os.Getenv("FILM_DASHSCOPE_API_KEY"), v.APIKey),
			config.FirstNonEmpty(os.Getenv("FILM_DASHSCOPE_MODEL"), defaultModel),
		), nil
	case "minimax":
		return NewMiniMax(
			config.FirstNonEmpty(os.Getenv("FILM_MINIMAX_BASE_URL"), v.BaseURL),
			config.FirstNonEmpty(os.Getenv("FILM_MINIMAX_API_KEY"), v.APIKey),
			config.FirstNonEmpty(os.Getenv("FILM_MINIMAX_MODEL"), defaultModel),
		), nil
	case "ltx":
		return NewLTX(
			config.FirstNonEmpty(os.Getenv("FILM_LTX_BASE_URL"), v.BaseURL),
			config.FirstNonEmpty(os.Getenv("FILM_LTX_API_KEY"), v.APIKey),
			config.FirstNonEmpty(os.Getenv("FILM_LTX_MODEL"), defaultModel),
		), nil
	case "volcengine":
		return NewVolcengine(
			config.FirstNonEmpty(os.Getenv("FILM_VOLCENGINE_BASE_URL"), v.BaseURL),
			config.FirstNonEmpty(os.Getenv("FILM_VOLCENGINE_API_KEY"), v.APIKey),
			config.FirstNonEmpty(os.Getenv("FILM_VOLCENGINE_MODEL"), defaultModel),
		), nil
	case "openai":
		return NewOpenAIImage(
			config.FirstNonEmpty(os.Getenv("FILM_OPENAI_IMAGE_BASE_URL"), v.BaseURL, "https://api.openai.com/v1"),
			config.FirstNonEmpty(os.Getenv("FILM_OPENAI_IMAGE_API_KEY"), v.APIKey),
			config.FirstNonEmpty(os.Getenv("FILM_OPENAI_IMAGE_MODEL"), defaultModel),
		), nil
	default:
		return nil, fmt.Errorf("unknown generation provider %q (video vendors: dashscope/minimax/ltx/volcengine)", kind)
	}
}

// ResolveModel picks the video profile client for a profile_id/model_id (or default).
func (r *Router) ResolveModel(ref string) (port.GenerationProvider, string, error) {
	c, bare, _, err := r.ResolveVideoModel(ref)
	return c, bare, err
}

// ResolveVideoModel returns the video-profile client, bare model id, and profile id.
func (r *Router) ResolveVideoModel(ref string) (port.GenerationProvider, string, string, error) {
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	vendor, bare, err := config.FindGenVendorForModel(settings, ref)
	if err != nil {
		return nil, "", "", err
	}
	r.mu.RLock()
	c := r.videoClients[vendor.ID]
	r.mu.RUnlock()
	if c == nil {
		return nil, "", "", fmt.Errorf("generation provider %q is not loaded", vendor.ID)
	}
	return c, bare, vendor.ID, nil
}

// ResolveImageModel returns the image-profile client, bare model id, and profile id.
func (r *Router) ResolveImageModel(ref string) (port.GenerationProvider, string, string, error) {
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	vendor, bare, err := config.FindImageVendorForModel(settings, ref)
	if err != nil {
		return nil, "", "", err
	}
	r.mu.RLock()
	c := r.imageClients[vendor.ID]
	r.mu.RUnlock()
	if c == nil {
		return nil, "", "", fmt.Errorf("image provider %q is not loaded", vendor.ID)
	}
	return c, bare, vendor.ID, nil
}

// ResolveAudioModel returns the audio-profile client, bare model id, and profile id.
func (r *Router) ResolveAudioModel(ref string) (port.GenerationProvider, string, string, error) {
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	vendor, bare, err := config.FindAudioVendorForModel(settings, ref)
	if err != nil {
		return nil, "", "", err
	}
	r.mu.RLock()
	c := r.audioClients[vendor.ID]
	r.mu.RUnlock()
	if c == nil {
		return nil, "", "", fmt.Errorf("audio provider %q is not loaded", vendor.ID)
	}
	return c, bare, vendor.ID, nil
}

func (r *Router) clientForTask(id string) (port.GenerationProvider, error) {
	if strings.HasPrefix(id, "audio-") {
		r.mu.RLock()
		c := r.audioClients[strings.TrimPrefix(id, "audio-")]
		r.mu.RUnlock()
		if c == nil {
			return nil, fmt.Errorf("audio provider %q is not loaded", id)
		}
		return c, nil
	}
	return r.clientByID(id)
}

func (r *Router) clientByID(id string) (port.GenerationProvider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if c := r.videoClients[id]; c != nil {
		return c, nil
	}
	if c := r.imageClients[id]; c != nil {
		return c, nil
	}
	if c := r.audioClients[id]; c != nil {
		return c, nil
	}
	return nil, fmt.Errorf("generation provider %q is not loaded", id)
}

func (r *Router) Health(ctx context.Context) (map[string]any, error) {
	r.mu.RLock()
	clients := make(map[string]port.GenerationProvider)
	for k, v := range r.videoClients {
		clients["video:"+k] = v
	}
	for k, v := range r.imageClients {
		clients["image:"+k] = v
	}
	for k, v := range r.audioClients {
		clients["audio:"+k] = v
	}
	r.mu.RUnlock()
	out := map[string]any{"ok": true, "providers": map[string]any{}}
	providers := out["providers"].(map[string]any)
	allOK := true
	for id, c := range clients {
		h, err := c.Health(ctx)
		if err != nil {
			allOK = false
			providers[id] = map[string]any{"ok": false, "error": err.Error()}
			continue
		}
		providers[id] = h
		if ok, _ := h["ok"].(bool); !ok {
			allOK = false
		}
	}
	out["ok"] = allOK
	return out, nil
}

func (r *Router) listEnabledRows(ctx context.Context, enabled []config.EnabledGenModel, media string) ([]map[string]any, error) {
	var out []map[string]any
	for _, m := range enabled {
		c, err := r.clientByID(m.ProviderID)
		if err != nil {
			continue
		}
		items, err := c.ListModels(ctx, media)
		if err != nil {
			continue
		}
		for _, row := range items {
			bare := strings.TrimSpace(fmt.Sprint(row["id"]))
			if bare != "" && bare != m.ID {
				continue
			}
			cp := map[string]any{}
			for k, v := range row {
				cp[k] = v
			}
			cp["id"] = m.Ref
			cp["provider_id"] = m.ProviderID
			cp["provider_label"] = m.ProviderLabel
			if m.Vendor != "" {
				cp["vendor"] = m.Vendor
			}
			if media != "" {
				cp["media"] = media
			}
			if strings.TrimSpace(fmt.Sprint(cp["label"])) == "" || fmt.Sprint(cp["label"]) == bare {
				cp["label"] = m.Label
			}
			out = append(out, cp)
		}
		found := false
		for _, row := range out {
			if fmt.Sprint(row["id"]) == m.Ref {
				found = true
				break
			}
		}
		if !found && (media == "" || media == "video" || media == "image" || media == "audio") {
			med := media
			if med == "" {
				med = "video"
			}
			row := map[string]any{
				"id":             m.Ref,
				"media":          med,
				"label":          m.Label,
				"provider_id":    m.ProviderID,
				"provider_label": m.ProviderLabel,
			}
			if m.Vendor != "" {
				row["vendor"] = m.Vendor
			}
			out = append(out, row)
		}
	}
	return out, nil
}

func (r *Router) ListModels(ctx context.Context, media string) ([]map[string]any, error) {
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	switch media {
	case "image":
		return r.listEnabledRows(ctx, config.ListEnabledImageModels(settings), "image")
	case "video":
		return r.listEnabledRows(ctx, config.ListEnabledGenModels(settings), "video")
	case "audio":
		return r.listEnabledRows(ctx, config.ListEnabledAudioModels(settings), "audio")
	default:
		vid, _ := r.listEnabledRows(ctx, config.ListEnabledGenModels(settings), "video")
		img, _ := r.listEnabledRows(ctx, config.ListEnabledImageModels(settings), "image")
		aud, _ := r.listEnabledRows(ctx, config.ListEnabledAudioModels(settings), "audio")
		return append(append(vid, img...), aud...), nil
	}
}

// ListModelsFor lists models for one profile (settings refresh). Ids are bare.
// media may be empty — then the provider returns its full list (no type filter).
func (r *Router) ListModelsFor(ctx context.Context, profileID, media string) ([]map[string]any, error) {
	profileID = strings.TrimSpace(profileID)
	c, err := r.clientByID(profileID)
	if err != nil {
		r.mu.RLock()
		settings := r.settings
		r.mu.RUnlock()
		var p config.GenProfile
		var ok bool
		switch media {
		case "image":
			p, ok = config.FindImageProfile(settings, profileID)
		case "audio":
			p, ok = config.FindAudioProfile(settings, profileID)
		default:
			p, ok = config.FindGenProfile(settings, profileID)
			if !ok {
				p, ok = config.FindImageProfile(settings, profileID)
			}
			if !ok {
				p, ok = config.FindAudioProfile(settings, profileID)
			}
		}
		if !ok {
			vendor := config.NormalizeImageVendorID(profileID)
			if vendor == "" {
				vendor = config.NormalizeGenVendorID(profileID)
			}
			if vendor == "" {
				vendor = config.NormalizeAudioVendorID(profileID)
			}
			if config.IsKnownImageVendor(vendor) || config.IsKnownGenVendor(vendor) || config.IsKnownAudioVendor(vendor) {
				p = config.GenProfile{
					ID: profileID, Vendor: vendor,
					BaseURL: config.FirstNonEmpty(
						config.ImageVendorDefaultBaseURL(vendor),
						config.GenVendorDefaultBaseURL(vendor),
						config.AudioVendorDefaultBaseURL(vendor),
					),
					Enabled: true,
				}
				ok = true
			}
		}
		if !ok {
			return nil, err
		}
		c2, err2 := clientForProfile(p)
		if err2 != nil {
			return nil, err
		}
		c = c2
	}
	return c.ListModels(ctx, media)
}

func (r *Router) GetRegistry(ctx context.Context) (map[string]any, error) {
	items, err := r.ListModels(ctx, "")
	if err != nil {
		return map[string]any{"models": map[string]any{}}, nil
	}
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	caps := config.OmniCapabilityMap(settings)
	imgParams := config.ImageModelParamsMap(settings)
	models := map[string]any{}
	for _, row := range items {
		id := strings.TrimSpace(fmt.Sprint(row["id"]))
		if id == "" {
			continue
		}
		bare := id
		if i := strings.LastIndex(id, "/"); i >= 0 && i+1 < len(id) {
			bare = id[i+1:]
		}
		media := strings.ToLower(strings.TrimSpace(fmt.Sprint(row["media"])))
		out := row
		if c, ok := caps[bare]; ok && (media == "" || media == "video") {
			out = config.ApplyOmniCapabilityToModelRow(out, c)
		}
		if ip, ok := imgParams[bare]; ok && (media == "" || media == "image") {
			out = config.ApplyImageParamsToModelRow(out, ip)
		}
		models[id] = out
	}
	// Also expose verified capability rows for configured-but-unlisted models.
	for id, c := range caps {
		if _, exists := models[id]; exists {
			continue
		}
		models[id] = config.ApplyOmniCapabilityToModelRow(map[string]any{
			"id": id, "label": id, "media": "video",
		}, c)
	}
	for id, ip := range imgParams {
		if _, exists := models[id]; exists {
			continue
		}
		models[id] = config.ApplyImageParamsToModelRow(map[string]any{
			"id": id, "label": id, "media": "image",
		}, ip)
	}
	return map[string]any{"models": models}, nil
}

func (r *Router) ListAdapters(ctx context.Context, forModel string) (any, error) {
	c, bare, err := r.ResolveModel(forModel)
	if err != nil {
		return map[string]any{"items": []any{}}, nil
	}
	return c.ListAdapters(ctx, bare)
}

func (r *Router) CreateImage(ctx context.Context, body map[string]any) (map[string]any, error) {
	ref := strings.TrimSpace(fmt.Sprint(body["model"]))
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	vendor, bare, err := config.FindImageVendorForModel(settings, ref)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	c := r.imageClients[vendor.ID]
	r.mu.RUnlock()
	if c == nil {
		return nil, fmt.Errorf("image provider %q is not loaded", vendor.ID)
	}
	cp := cloneMap(body)
	cp["model"] = bare
	imgParams := config.ResolveImageModelParams(settings, bare)
	req, perr := ParseImageRequest(cp)
	if perr == nil {
		if err := imgParams.AssertSupportsImageMode(string(req.Mode)); err != nil {
			return nil, err
		}
	}
	if imgParams.Protocol != "" {
		cp["film_protocol"] = imgParams.Protocol
	}
	if len(imgParams.Modes) > 0 {
		cp["film_modes"] = imgParams.Modes
	}
	out, err := c.CreateImage(ctx, cp)
	if err != nil {
		return nil, err
	}
	return prefixTaskID(out, vendor.ID), nil
}

// InjectImageCapabilities stamps film_protocol / film_modes for image submits.
func (r *Router) InjectImageCapabilities(body map[string]any, bareModel string) map[string]any {
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	cp := cloneMap(body)
	if cp == nil {
		cp = map[string]any{}
	}
	bare := strings.TrimSpace(bareModel)
	if bare == "" {
		bare = strings.TrimSpace(fmt.Sprint(cp["model"]))
	}
	cp["model"] = bare
	imgParams := config.ResolveImageModelParams(settings, bare)
	if imgParams.Protocol != "" {
		cp["film_protocol"] = imgParams.Protocol
	}
	if len(imgParams.Modes) > 0 {
		cp["film_modes"] = imgParams.Modes
	}
	return cp
}

// OmniCapabilityFor returns the verified capability for a video model ref.
func (r *Router) OmniCapabilityFor(modelRef string) (port.OmniCapability, error) {
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	return OmniCapabilityFromSettings(settings, modelRef)
}

// OmniCapabilityFromSettings converts a verified settings row into the typed port capability.
func OmniCapabilityFromSettings(settings config.Settings, modelRef string) (port.OmniCapability, error) {
	row, err := config.ResolveOmniCapability(settings, modelRef)
	if err != nil {
		return port.OmniCapability{}, err
	}
	presets := make([]port.OmniResolutionPreset, 0, len(row.ResolutionPresets))
	for _, preset := range row.ResolutionPresets {
		presets = append(presets, port.OmniResolutionPreset{
			Tier: preset.Tier, Landscape: preset.Landscape, Portrait: preset.Portrait,
		})
	}
	return port.OmniCapability{
		ModelID:                 bareModelRefID(modelRef),
		OmniMultishot:           row.OmniMultishot,
		ReferenceGroup:          row.ReferenceGroup,
		AudioDriven:             row.AudioDriven,
		NativeAudio:             row.NativeAudio,
		ReferenceImage:          row.ReferenceImage,
		ReferenceVideo:          row.ReferenceVideo,
		ReferenceAudio:          row.ReferenceAudio,
		KeyframedShot:           row.KeyframedShot,
		FirstFrame:              row.FirstFrame,
		LastFrame:               row.LastFrame,
		VideoExtend:             row.VideoExtend,
		Native3D:                row.Native3D,
		CameraTrajectory:        row.CameraTrajectory,
		FramesExcludeReferences: row.FramesExcludeReferences,
		MaxGroupDuration:        row.MaxGroupDuration,
		MinGroupDuration:        row.MinGroupDuration,
		MaxReferences:           row.MaxReferences,
		SupportedResolutions:    row.SupportedResolutions,
		ResolutionPresets:       presets,
		FPS:                     row.FPS,
	}, nil
}

func bareModelRefID(ref string) string {
	ref = strings.TrimSpace(ref)
	if i := strings.LastIndex(ref, "/"); i >= 0 && i+1 < len(ref) {
		return strings.TrimSpace(ref[i+1:])
	}
	return ref
}

// CreateOmniVideo validates the typed group against the verified capability
// snapshot and dispatches to the owning video profile. Fail loud — no fallback.
func (r *Router) CreateOmniVideo(ctx context.Context, req port.OmniVideoRequest) (*port.OmniTask, error) {
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	vendor, bare, err := config.FindGenVendorForModel(settings, req.ModelProfile)
	if err != nil {
		return nil, err
	}
	capability, err := OmniCapabilityFromSettings(settings, bare)
	if err != nil {
		return nil, err
	}
	req.CapabilitySnapshot = capability
	req.ModelProfile = vendor.ID + "/" + bare
	if err := req.Validate(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	c := r.videoClients[vendor.ID]
	r.mu.RUnlock()
	if c == nil {
		return nil, fmt.Errorf("generation provider %q is not loaded", vendor.ID)
	}
	task, err := c.CreateOmniVideo(ctx, req)
	if err != nil {
		return nil, err
	}
	if task != nil && task.ID != "" && !strings.Contains(task.ID, taskIDSep) {
		task.ID = vendor.ID + taskIDSep + task.ID
	}
	if task != nil && task.Kind == "" {
		task.Kind = "video"
	}
	return task, nil
}

// ListVoices queries one audio profile's live vendor voice catalog. Vendors
// without a verified voice-list endpoint fail loud instead of guessing.
func (r *Router) ListVoices(ctx context.Context, profileID string) ([]map[string]any, error) {
	r.mu.RLock()
	c := r.audioClients[profileID]
	r.mu.RUnlock()
	if c == nil {
		return nil, fmt.Errorf("audio profile %q is not loaded", profileID)
	}
	lister, ok := c.(interface {
		ListVoices(context.Context) ([]map[string]any, error)
	})
	if !ok {
		return nil, fmt.Errorf("audio profile %q vendor does not expose a voice list", profileID)
	}
	return lister.ListVoices(ctx)
}

// CreateAudio routes a typed TTS job through audio profiles.
func (r *Router) CreateAudio(ctx context.Context, req port.AudioRequest) (*port.OmniTask, error) {
	ref := strings.TrimSpace(req.Model)
	r.mu.RLock()
	settings := r.settings
	r.mu.RUnlock()
	vendor, bare, err := config.FindAudioVendorForModel(settings, ref)
	if err != nil {
		return nil, err
	}
	req.Model = bare
	if err := req.Validate(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	c := r.audioClients[vendor.ID]
	r.mu.RUnlock()
	if c == nil {
		return nil, fmt.Errorf("audio provider %q is not loaded", vendor.ID)
	}
	task, err := c.CreateAudio(ctx, req)
	if err != nil {
		return nil, err
	}
	if task != nil && task.ID != "" && !strings.Contains(task.ID, taskIDSep) {
		// Audio task ids carry an "audio-" namespace so GetTask never resolves
		// to a video/image client that happens to share the vendor id.
		task.ID = "audio-" + vendor.ID + taskIDSep + task.ID
	}
	if task != nil && task.Kind == "" {
		task.Kind = "audio"
	}
	return task, nil
}

// GetOmniTask returns the typed task envelope for video/audio jobs.
func (r *Router) GetOmniTask(ctx context.Context, taskID string) (*port.OmniTask, error) {
	m, err := r.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return omniTaskFromEnvelope(m), nil
}

func (r *Router) GetTask(ctx context.Context, taskID string) (map[string]any, error) {
	providerID, native, err := splitTaskID(taskID)
	if err != nil {
		return nil, err
	}
	c, err := r.clientForTask(providerID)
	if err != nil {
		return nil, err
	}
	out, err := c.GetTask(ctx, native)
	if err != nil {
		return nil, err
	}
	return prefixTaskID(out, providerID), nil
}

func (r *Router) CancelTask(ctx context.Context, taskID string) error {
	providerID, native, err := splitTaskID(taskID)
	if err != nil {
		return err
	}
	client, err := r.clientByID(providerID)
	if err != nil {
		return err
	}
	canceler, ok := client.(port.GenerationTaskCanceler)
	if !ok {
		return fmt.Errorf("task cancellation is not supported by profile %q", providerID)
	}
	return canceler.CancelTask(ctx, native)
}

func (r *Router) DownloadResult(ctx context.Context, providerRef, dest string) error {
	r.mu.RLock()
	clients := make([]port.GenerationProvider, 0, len(r.videoClients)+len(r.imageClients)+len(r.audioClients))
	for _, c := range r.videoClients {
		clients = append(clients, c)
	}
	for _, c := range r.imageClients {
		clients = append(clients, c)
	}
	for _, c := range r.audioClients {
		clients = append(clients, c)
	}
	r.mu.RUnlock()
	var last error
	for _, c := range clients {
		if err := c.DownloadResult(ctx, providerRef, dest); err == nil {
			return nil
		} else {
			last = err
		}
	}
	if last != nil {
		return last
	}
	return fmt.Errorf("download failed for %q", providerRef)
}

// StageInputFor stages a job input on a specific profile (preferred path).
func (r *Router) StageInputFor(ctx context.Context, profileID, path, mime string) (map[string]any, error) {
	c, err := r.clientByID(strings.TrimSpace(profileID))
	if err != nil {
		return nil, err
	}
	return c.StageInput(ctx, path, mime)
}

func (r *Router) StageInput(ctx context.Context, path, mime string) (map[string]any, error) {
	// Prefer video default, then image default — staging before create uses the same vendor.
	r.mu.RLock()
	videoRef := config.DefaultGenerationModelID(r.settings)
	imageRef := config.DefaultImageModelID(r.settings)
	r.mu.RUnlock()
	if c, _, _, err := r.ResolveVideoModel(videoRef); err == nil {
		return c.StageInput(ctx, path, mime)
	}
	if c, _, _, err := r.ResolveImageModel(imageRef); err == nil {
		return c.StageInput(ctx, path, mime)
	}
	return nil, fmt.Errorf("stage input: no generation/image provider loaded (pass provider_id/model_id on create)")
}

func (r *Router) IterTaskSSE(ctx context.Context, taskID string) (<-chan port.SSEEvent, error) {
	providerID, native, err := splitTaskID(taskID)
	if err != nil {
		return nil, err
	}
	c, err := r.clientByID(providerID)
	if err != nil {
		return nil, err
	}
	ch, err := c.IterTaskSSE(ctx, native)
	if err != nil {
		return nil, err
	}
	out := make(chan port.SSEEvent)
	go func() {
		defer close(out)
		for ev := range ch {
			out <- ev
		}
	}()
	return out, nil
}

func prefixTaskID(out map[string]any, providerID string) map[string]any {
	if out == nil || strings.TrimSpace(providerID) == "" {
		return out
	}
	native := extractTaskNativeID(out)
	if native == "" || strings.Contains(native, taskIDSep) {
		return out
	}
	prefixed := providerID + taskIDSep + native
	cp := cloneMap(out)
	cp["id"] = prefixed
	if task, ok := cp["task"].(map[string]any); ok {
		t2 := cloneMap(task)
		t2["id"] = prefixed
		cp["task"] = t2
	}
	return cp
}

func extractTaskNativeID(out map[string]any) string {
	if id := strings.TrimSpace(fmt.Sprint(out["id"])); id != "" && id != "<nil>" {
		return id
	}
	if task, ok := out["task"].(map[string]any); ok {
		if id := strings.TrimSpace(fmt.Sprint(task["id"])); id != "" && id != "<nil>" {
			return id
		}
	}
	if id := strings.TrimSpace(fmt.Sprint(out["task_id"])); id != "" && id != "<nil>" {
		return id
	}
	return ""
}

func splitTaskID(taskID string) (providerID, native string, err error) {
	taskID = strings.TrimSpace(taskID)
	i := strings.Index(taskID, taskIDSep)
	if i <= 0 || i >= len(taskID)-1 {
		return "", "", fmt.Errorf("task id must be provider_id:native_id, got %q", taskID)
	}
	// Left side is opaque profile id — do not normalize to vendor kind.
	providerID = strings.TrimSpace(taskID[:i])
	native = taskID[i+1:]
	if providerID == "" || native == "" {
		return "", "", fmt.Errorf("task id must be provider_id:native_id, got %q", taskID)
	}
	return providerID, native, nil
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	cp := make(map[string]any, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

var (
	_ port.GenerationProvider = (*Router)(nil)
	_ port.OmniVideoProvider  = (*Router)(nil)
)
