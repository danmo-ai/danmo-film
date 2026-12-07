package scriptparse

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// ShotArtifactManifestHash hashes model-independent production facts. Compiled
// IDs, request hashes, resolved media and execution phases are request outputs;
// they never recursively affect the approved artifact manifest.
func ShotArtifactManifestHash(shot any) (string, error) {
	return shotManifestHash(shot, false)
}

// ShotReuseManifestHash hashes the same production facts but ignores scene
// ordinals. A pure script reorder renumbers every scene-scoped id (shots,
// beats, dialogue occurrences) without changing content, and media reuse must
// survive that renumbering.
func ShotReuseManifestHash(shot any) (string, error) {
	return shotManifestHash(shot, true)
}

func shotManifestHash(shot any, sceneOrdinalFree bool) (string, error) {
	raw, err := json.Marshal(shot)
	if err != nil {
		return "", err
	}
	var source map[string]any
	if err := json.Unmarshal(raw, &source); err != nil {
		return "", err
	}
	// Approval/review labels and request provenance are metadata, not production
	// facts. They must not invalidate a plan merely because a gate was clicked.
	delete(source, "review_status")
	delete(source, "render_plan")
	delete(source, "input_manifest_hash")
	delete(source, "plan_version")
	delete(source, "compiled_plan_id")
	delete(source, "request_hash")
	// artifact_version is a version label: identical production facts carried
	// into a new locked_revision version must keep the same manifest hash so media
	// takes stay reusable.
	delete(source, "artifact_version")
	if sceneOrdinalFree {
		source = stripSceneOrdinals(source).(map[string]any)
	}
	canonical, err := json.Marshal(source)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:16]), nil
}

// stripSceneOrdinals removes S001-style scene ordinals from every string in a
// canonical shot document, leaving only the within-scene identity and content.
func stripSceneOrdinals(value any) any {
	switch v := value.(type) {
	case string:
		return sceneOrdinalLabel.ReplaceAllString(v, "")
	case []any:
		for i := range v {
			v[i] = stripSceneOrdinals(v[i])
		}
		return v
	case map[string]any:
		for k := range v {
			v[k] = stripSceneOrdinals(v[k])
		}
		return v
	default:
		return value
	}
}
