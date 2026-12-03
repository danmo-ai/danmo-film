package gen

import (
	"os"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/port"
)

// Resolve returns a GenerationProvider that routes by provider_id/model_id
// (same shape as LLM). Env FILM_GENERATION_PROVIDER forces a single vendor
// (CI / quick smoke). Fail loud on unknown provider — no silent cross-vendor fallback.
//
// Each vendor adapter speaks that cloud's official async video API (pay-as-you-go
// open platform). Subscription / Token Plan keys often use a different Base URL
// and protocol face — do not treat them as a drop-in base_url swap unless the
// native task API is identical.
func Resolve(settings config.Settings) (port.GenerationProvider, error) {
	kind := config.NormalizeGenVendorID(os.Getenv("FILM_GENERATION_PROVIDER"))
	if kind == "" {
		return NewRouter(settings)
	}
	return clientForVendor(config.GenVendor{
		ID:      "environment",
		Vendor:  kind,
		Enabled: true,
		BaseURL: environmentBaseURL(kind),
		APIKey:  environmentAPIKey(kind),
	})
}

func environmentBaseURL(vendor string) string {
	switch vendor {
	case "danmo-make":
		return config.FirstNonEmpty(os.Getenv("FILM_MAKE_BASE_URL"), "http://127.0.0.1:7800")
	case "dashscope":
		return os.Getenv("FILM_DASHSCOPE_BASE_URL")
	case "minimax":
		return os.Getenv("FILM_MINIMAX_BASE_URL")
	case "ltx":
		return os.Getenv("FILM_LTX_BASE_URL")
	case "volcengine":
		return os.Getenv("FILM_VOLCENGINE_BASE_URL")
	default:
		return ""
	}
}

func environmentAPIKey(vendor string) string {
	switch vendor {
	case "danmo-make":
		return os.Getenv("FILM_MAKE_API_KEY")
	case "dashscope":
		return os.Getenv("FILM_DASHSCOPE_API_KEY")
	case "minimax":
		return os.Getenv("FILM_MINIMAX_API_KEY")
	case "ltx":
		return os.Getenv("FILM_LTX_API_KEY")
	case "volcengine":
		return os.Getenv("FILM_VOLCENGINE_API_KEY")
	default:
		return ""
	}
}
