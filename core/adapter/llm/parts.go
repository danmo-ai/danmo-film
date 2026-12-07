package llm

import (
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// imageDataURI normalizes an image part into a data URI. Data carries raw
// base64 bytes; an already-formed data URI passes through unchanged.
func imageDataURI(p port.ChatContentPart) string {
	if strings.HasPrefix(p.Data, "data:") {
		return p.Data
	}
	mime := p.MimeType
	if mime == "" {
		mime = "image/png"
	}
	return "data:" + mime + ";base64," + p.Data
}

// openAIChatContent serializes multimodal parts for Chat Completions.
func openAIChatContent(m port.ChatMessage) any {
	if len(m.Parts) == 0 {
		return m.Content
	}
	parts := make([]map[string]any, 0, len(m.Parts))
	for _, p := range m.Parts {
		if p.Type == "image" {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": imageDataURI(p)}})
		} else {
			parts = append(parts, map[string]any{"type": "text", "text": p.Text})
		}
	}
	return parts
}

// anthropicContent serializes multimodal parts for the Messages API.
func anthropicContent(m port.ChatMessage) any {
	if len(m.Parts) == 0 {
		return m.Content
	}
	parts := make([]map[string]any, 0, len(m.Parts))
	for _, p := range m.Parts {
		if p.Type == "image" {
			mime := p.MimeType
			if mime == "" {
				mime = "image/png"
			}
			data := p.Data
			if strings.HasPrefix(data, "data:") {
				if i := strings.Index(data, ","); i >= 0 {
					data = data[i+1:]
				}
			}
			parts = append(parts, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": mime, "data": data}})
		} else {
			parts = append(parts, map[string]any{"type": "text", "text": p.Text})
		}
	}
	return parts
}

// responsesContent serializes multimodal parts for the Responses API.
func responsesContent(m port.ChatMessage) any {
	if len(m.Parts) == 0 {
		return m.Content
	}
	parts := make([]map[string]any, 0, len(m.Parts))
	for _, p := range m.Parts {
		if p.Type == "image" {
			parts = append(parts, map[string]any{"type": "input_image", "image_url": imageDataURI(p)})
		} else {
			parts = append(parts, map[string]any{"type": "input_text", "text": p.Text})
		}
	}
	return parts
}
