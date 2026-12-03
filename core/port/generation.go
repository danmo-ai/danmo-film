package port

import "context"

type Health struct {
	OK         bool           `json:"ok"`
	Configured bool           `json:"configured,omitempty"`
	Error      string         `json:"error,omitempty"`
	Extra      map[string]any `json:"-"`
}

type Model struct {
	ID    string   `json:"id"`
	Media string   `json:"media,omitempty"`
	Label string   `json:"label,omitempty"`
	Sizes []string `json:"sizes,omitempty"`
	// OmniCapability is the verified v4 video capability row (settings-owned).
	// Legacy per-shot mode catalogs (t2v/i2v/flf/r2v/v2v) are removed.
	Capability *OmniCapability `json:"capability,omitempty"`
	Extra      map[string]any  `json:"extra,omitempty"`
}

// ImageMode is Film's canonical image-generation task kind. Images only create
// versioned entity reference assets (character/look/location); they never enter
// a per-shot video chain.
type ImageMode string

const (
	ImageModeT2I     ImageMode = "t2i"     // text-to-image
	ImageModeI2I     ImageMode = "i2i"     // reference / img2img
	ImageModeEdit    ImageMode = "edit"    // instruction edit on a source image
	ImageModeInpaint ImageMode = "inpaint" // masked local redraw
)

type ImageRequest struct {
	Model           string
	Prompt          string
	NegativePrompt  string
	Mode            ImageMode
	Size            string
	Seed            int
	SourceID        string   // primary image for edit / inpaint / single-ref i2i
	MaskID          string   // inpaint
	ReferenceImages []string // i2i multi-ref
	Raw             map[string]any
}

type Task struct {
	ID               string         `json:"id"`
	Status           string         `json:"status"`
	Kind             string         `json:"kind,omitempty"`
	Progress         float64        `json:"progress,omitempty"`
	AssetIDs         []string       `json:"asset_ids,omitempty"`
	ProviderAssetIDs []string       `json:"provider_asset_ids,omitempty"`
	Error            string         `json:"error,omitempty"`
	Raw              map[string]any `json:"-"`
}

type ProviderAsset struct {
	ID  string
	URL string
	Raw map[string]any
}

type SSEEvent struct {
	Event string
	Data  string
}

// GenerationTaskCanceler is implemented by providers that support cancellation.
type GenerationTaskCanceler interface {
	CancelTask(ctx context.Context, taskID string) error
}

// GenerationProvider is Film's canonical generation API.
// Video jobs are typed ShotGroup requests (OmniVideoRequest) — see omni.go.
// Image jobs create entity reference assets only. Audio jobs are typed TTS.
type GenerationProvider interface {
	ID() string
	Health(ctx context.Context) (map[string]any, error)
	ListModels(ctx context.Context, media string) ([]map[string]any, error)
	GetRegistry(ctx context.Context) (map[string]any, error)
	ListAdapters(ctx context.Context, forModel string) (any, error)

	CreateImage(ctx context.Context, body map[string]any) (map[string]any, error)
	CreateOmniVideo(ctx context.Context, req OmniVideoRequest) (*OmniTask, error)
	CreateAudio(ctx context.Context, req AudioRequest) (*OmniTask, error)

	GetTask(ctx context.Context, taskID string) (map[string]any, error)
	DownloadResult(ctx context.Context, providerRef, dest string) error
	StageInput(ctx context.Context, path, mime string) (map[string]any, error)
	IterTaskSSE(ctx context.Context, taskID string) (<-chan SSEEvent, error)
}
