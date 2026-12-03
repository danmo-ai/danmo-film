package scriptparse

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"
)

func stableID(prefix, key string) string {
	h := sha1.Sum([]byte(key))
	return prefix + "_" + hex.EncodeToString(h[:])[:10]
}

// sanitizeCastRole normalizes story-map character roles (not segment roles).
func sanitizeCastRole(raw string) string {
	t := strings.ToLower(strings.TrimSpace(raw))
	switch t {
	case "protagonist", "lead", "main", "hero", "主角":
		return "protagonist"
	case "supporting", "support", "secondary", "配角":
		return "supporting"
	case "extra", "bit", "background", "龙套", "群演":
		return "extra"
	case "antagonist", "villain", "反派":
		return "supporting"
	}
	if t == "" {
		return "supporting"
	}
	return "supporting"
}
