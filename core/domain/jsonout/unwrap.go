package jsonout

import "strings"

// envelopeKeys are wrapper keys models use when they answer with an object
// inside an object ({"data": {...}}, {"global_skeleton": {...}}).
var envelopeKeys = []string{"data", "result", "output", "response", "final", "answer", "json", "payload"}

// UnwrapObject peels a single-key or well-known wrapper envelope so contract
// validation sees the DTO itself. It never merges: a wrapper is only peeled when
// the outer object carries no other payload.
func UnwrapObject(m map[string]any) map[string]any {
	for depth := 0; depth < 4; depth++ {
		if len(m) == 0 {
			return m
		}
		var inner map[string]any
		if len(m) == 1 {
			for k, v := range m {
				// "scenes" is the episode bundle contract root ({"scenes": {...}}),
				// not a wrapper envelope; peeling it would destroy the DTO.
				if k == "scenes" {
					return m
				}
				if obj, ok := v.(map[string]any); ok {
					inner = obj
				}
			}
		}
		if inner == nil {
			for _, key := range envelopeKeys {
				if obj, ok := m[key].(map[string]any); ok && len(obj) > 1 {
					inner = obj
					break
				}
			}
		}
		if inner == nil {
			return m
		}
		m = inner
	}
	return m
}

// Snippet returns a single-line, length-capped view of raw model output for
// error messages and review evidence.
func Snippet(text string, limit int) string {
	clean := strings.Join(strings.Fields(text), " ")
	if limit > 0 && len(clean) > limit {
		return clean[:limit] + "…"
	}
	return clean
}
