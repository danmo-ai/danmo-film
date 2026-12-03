package llm

import (
	"fmt"
	"os"
	"strings"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/port"
)

func Resolve(settings config.Settings) (port.LLMProvider, error) {
	// Environment endpoint mode is used for local development and smoke tests.
	if os.Getenv("FILM_LLM_PROTOCOL") != "" || os.Getenv("FILM_LLM_BASE_URL") != "" {
		return resolveEnvironmentEndpoint()
	}
	return NewRouter(settings)
}

func resolveEnvironmentEndpoint() (port.LLMProvider, error) {
	protocol := strings.ToLower(strings.TrimSpace(os.Getenv("FILM_LLM_PROTOCOL")))
	if protocol == "" {
		protocol = "openai"
	}
	base := config.FirstNonEmpty(os.Getenv("FILM_LLM_BASE_URL"), "https://api.openai.com/v1")
	key := os.Getenv("FILM_LLM_API_KEY")
	model := os.Getenv("FILM_LLM_MODEL")

	switch protocol {
	case "openai":
		return NewOpenAIChatClient(base, key, protocol, model), nil
	case "openai_responses":
		return NewOpenAIResponsesClient(base, key, protocol, model), nil
	case "anthropic":
		return NewAnthropicClient(base, key, protocol, model), nil
	case "mock":
		return &MockClient{}, nil
	default:
		return nil, fmt.Errorf("unknown LLM protocol %q (fail loud; set FILM_LLM_PROTOCOL)", protocol)
	}
}
