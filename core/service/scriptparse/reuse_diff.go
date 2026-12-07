package scriptparse

// Scene-level diff reuse. Reparsing the same story must not rewrite it: a scene
// whose source text is byte-identical keeps its breakdown, beats, shots and
// generation packages, and only the changed scenes are sent to the model. This
// is where the output tokens actually go — not in the number of calls.

import "strings"

// reuseUnchangedScenes carries the unchanged scenes' content into the current
// pipeline and narrows OnlySceneIDs to the scenes that really changed.
func reuseUnchangedScenes(previous, current *ScriptPipeline, opts *ProductionRunOptions) {
	if previous == nil || current == nil || len(current.SceneIndex) == 0 {
		return
	}
	if previous.ContractVersion != current.ContractVersion {
		// A new spatial/prompt contract makes old shots non-reusable even when the
		// source bytes are unchanged. Only changed scenes are sent to the model.
		opts.OnlySceneIDs = nil
		return
	}
	// An identical source also carries the story-level content and its
	// independent review: re-reviewing unchanged canon would be pure waste.
	// Spaces are library-level geometry, not per-scene prose. Carry them through
	// reorder, scene edits and reparse so an unchanged location never loses its
	// camera stations or anchors.
	current.SceneSpaces = append([]SceneSpace(nil), previous.SceneSpaces...)
	if previous.SourceHash != "" && previous.SourceHash == current.SourceHash {
		current.StoryMap, current.GlobalBeats = previous.StoryMap, previous.GlobalBeats
		current.StoryReview, current.StoryLockHash = previous.StoryReview, previous.StoryLockHash
		current.Continuity, current.ContinuityBridge = previous.Continuity, previous.ContinuityBridge
		current.EntityRegistry, current.VisualDesigns = previous.EntityRegistry, previous.VisualDesigns
	}
	byHash := map[string]SceneIndexEntry{}
	for _, sc := range previous.SceneIndex {
		byHash[sc.SourceHash] = sc
	}
	changed := []string{}
	var reusedShots []ShotListItem
	var reusedPacks []GenerationPackage
	for _, scene := range current.SceneIndex {
		old, ok := byHash[scene.SourceHash]
		if !ok {
			changed = append(changed, scene.SceneID)
			continue
		}
		hasShots := false
		for _, sh := range previous.ShotList {
			if sh.SceneID == old.SceneID {
				hasShots = true
				break
			}
		}
		if !hasShots {
			// Story facts may be carried, but direction failed or never completed
			// for this scene. A non-nil OnlySceneIDs list tells the runner to
			// generate only these missing direction scenes.
			changed = append(changed, scene.SceneID)
		}
		if art := previous.SceneArtifacts[old.SceneID]; art != nil {
			// The scene may have moved: re-home the artifact to the new scene id.
			copied := *art
			copied.SceneID = scene.SceneID
			if copied.Breakdown != nil {
				bd := *copied.Breakdown
				bd.SceneID = scene.SceneID
				copied.Breakdown = &bd
			}
			if copied.Analysis != nil {
				an := *copied.Analysis
				an.SceneID = scene.SceneID
				copied.Analysis = &an
			}
			current.SceneArtifacts[scene.SceneID] = &copied
		}
		if !hasShots {
			continue
		}
		for _, sh := range previous.ShotList {
			if sh.SceneID != old.SceneID {
				continue
			}
			sh.SceneID = scene.SceneID
			sh.ShotID = strings.Replace(sh.ShotID, old.SceneID, scene.SceneID, 1)
			// Re-stamp the carried shots onto the current version; the content hash
			// is recomputed so the direction gate can validate them.
			sh.ArtifactVersion, sh.PlanVersion = current.VersionID, current.VersionID
			sh.ReviewStatus = ReviewPending
			if hash, err := ShotArtifactManifestHash(sh); err == nil {
				sh.InputManifestHash = hash
			}
			reusedShots = append(reusedShots, sh)
		}
		for _, gp := range previous.GenPackages {
			if gp.SceneID != old.SceneID {
				continue
			}
			gp.SceneID = scene.SceneID
			gp.ShotID = strings.Replace(gp.ShotID, old.SceneID, scene.SceneID, 1)
			gp.ArtifactVersion = current.VersionID
			gp.ReviewStatus = ReviewPending
			reusedPacks = append(reusedPacks, gp)
		}
	}
	opts.OnlySceneIDs = changed
	current.ShotList = mergeShotListsBySceneOrder(current.SceneIndex, reusedShots, current.ShotList)
	current.GenPackages = mergeGenPackagesByShotOrder(current.ShotList, reusedPacks, current.GenPackages)
}
