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
	// into a new locked_vnext version must keep the same manifest hash so media
	// takes stay reusable.
	delete(source, "artifact_version")
	canonical, err := json.Marshal(source)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:16]), nil
}
