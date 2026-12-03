package scriptparse

// locked_vnext: the only re-entry path for a produced episode whose locked
// script changed. The old production is never replaced or deleted; a new lock
// version enters through an impact report, and the incremental repair reruns
// only affected scenes while reusing media whose input manifest hash matches.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

// ImpactReport is the immutable, human-reviewable diff between two locked
// script versions of one production. It drives incremental repair: only
// rerun_scene_ids incur LLM cost; reusable groups/takes keep their bytes.
type ImpactReport struct {
	ProductionID        string        `json:"production_id"`
	EpisodeID           string        `json:"episode_id"`
	FromLockRef         artifacts.Ref `json:"from_lock_ref"`
	ToLockRef           artifacts.Ref `json:"to_lock_ref"`
	StoryImpact         string        `json:"story_impact"` // none|scenes|global
	SceneChanges        []SceneChange `json:"scene_changes"`
	RerunSceneIDs       []string      `json:"rerun_scene_ids"`
	ReusedSceneIDs      []string      `json:"reused_scene_ids"`
	AffectedShotIDs     []string      `json:"affected_shot_ids"`
	InvalidatedGroupIDs []string      `json:"invalidated_group_ids"`
	ReusableGroupIDs    []string      `json:"reusable_group_ids"`
	InvalidatedTakeIDs  []string      `json:"invalidated_take_ids"`
	ReusableTakeIDs     []string      `json:"reusable_take_ids"`
	StaleDownstream     []string      `json:"stale_downstream"`
	CreatedAt           string        `json:"created_at"`
}

// LockedVNextResult returns the impact report plus the rebound production.
type LockedVNextResult struct {
	ImpactRef  map[string]any      `json:"impact_ref"`
	Impact     *ImpactReport       `json:"impact"`
	Production *ProductionSnapshot `json:"production"`
}

// CreateLockedVNext rebinds a produced episode to a new immutable lock version.
// Replacement is rejected upstream (noveladapt.assertUnproduced); this is the
// incremental path. It computes the impact report, invalidates only affected
// downstream aggregates, and re-prepares the engine pipeline carrying unchanged
// scene facts/shots forward. Idempotent: the same lock pair returns the same
// immutable impact report without re-invalidating anything.
func (s *ProductionService) CreateLockedVNext(episodeID string, nextLockRef artifacts.Ref, approvedBy, note string) (*LockedVNextResult, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production; start it instead of locked_vnext", episodeID)
	}
	if agg.Status == "created" {
		return nil, fmt.Errorf("production %s has not run yet; restart it against the new lock instead of locked_vnext", agg.ID)
	}
	seriesID, project, err := s.episodeContext(episodeID)
	if err != nil {
		return nil, err
	}
	// The new lock must be the episode's active, hash-verified lock.
	activeRef, lockAgg, err := s.verifiedLock(project)
	if err != nil {
		return nil, err
	}
	if nextLockRef.ArtifactID != "" || nextLockRef.Version != "" {
		if refKey(refMap(nextLockRef)) != refKey(refMap(activeRef)) {
			return nil, fmt.Errorf("locked_vnext ref conflict: episode active lock is %s/%s", activeRef.ArtifactID, activeRef.Version)
		}
	}
	nextLockRef = activeRef
	prevRef, err := refFromMap(asMapV4(agg.State["locked_script_ref"]))
	if err != nil {
		return nil, fmt.Errorf("production %s has no previous lock ref", agg.ID)
	}
	if refKey(refMap(prevRef)) == refKey(refMap(nextLockRef)) {
		// Idempotent re-entry: the production is already bound to this exact
		// lock version; return the existing immutable impact report unchanged.
		if impactMap := asMapV4(agg.State["impact_ref"]); impactMap != nil {
			if impactRef, err := refFromMap(impactMap); err == nil {
				body, err := s.loadBody(impactRef)
				if err != nil {
					return nil, err
				}
				report, err := impactReportFromMap(body)
				if err != nil {
					return nil, err
				}
				snap, err := s.GetProduction(episodeID)
				if err != nil {
					return nil, err
				}
				return &LockedVNextResult{ImpactRef: refMap(impactRef), Impact: report, Production: snap}, nil
			}
		}
		return nil, fmt.Errorf("locked_vnext requires a different lock version; episode %s is already bound to %s", episodeID, nextLockRef.Version)
	}

	// Idempotency: the impact report is content-addressed by the lock pair.
	reportID := agg.ID + "_impact_" + stableID("", prevRef.Hash+"/"+nextLockRef.Hash)
	if existingRef, err := s.Files.Current(seriesID, "production.impact_report", reportID); err == nil {
		body, err := s.loadBody(existingRef)
		if err != nil {
			return nil, err
		}
		report, err := impactReportFromMap(body)
		if err != nil {
			return nil, err
		}
		snap, err := s.GetProduction(episodeID)
		if err != nil {
			return nil, err
		}
		return &LockedVNextResult{ImpactRef: refMap(existingRef), Impact: report, Production: snap}, nil
	}

	scriptMD, err := s.Files.ReadSeriesFile(fmt.Sprintf("series/%s/episodes/%s/scripts/%s_%s/script.md",
		seriesID, episodeID, nextLockRef.ArtifactID, nextLockRef.Version))
	if err != nil {
		return nil, fmt.Errorf("episode script copy missing for new lock: %w", err)
	}
	if got := hashTextV4(string(scriptMD)); got != asStringV4(lockAgg.State["script_hash"]) {
		return nil, fmt.Errorf("episode script hash mismatch: the new locked script was tampered")
	}
	newPipe, err := Preprocess(string(scriptMD), project.Title)
	if err != nil {
		return nil, err
	}
	oldAgg, oldPipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}

	report, merged, err := s.planVNextImpact(oldAgg, oldPipe, newPipe, prevRef, nextLockRef)
	if err != nil {
		return nil, err
	}

	// Human decision binds the exact lock pair before any invalidation.
	approval, err := s.V4.AppendApproval(port.V4Approval{
		Kind: port.ApprovalScriptLock, SeriesID: seriesID, EpisodeID: episodeID,
		AggregateKind: port.AggProductionPipeline, AggregateID: agg.ID,
		Version: nextLockRef.Version, Hash: nextLockRef.Hash,
		Decision: "approved", ApprovedBy: firstNonEmpty(approvedBy, "user"), Note: note,
	})
	if err != nil {
		return nil, err
	}
	report.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	reportBody, err := impactReportBody(report, approval.ID)
	if err != nil {
		return nil, err
	}
	reportRef, err := s.publishTyped(seriesID, "production.impact_report", reportID, reportBody,
		[]artifacts.Ref{prevRef, nextLockRef}, artifacts.Producer{Model: "locked_vnext"})
	if err != nil {
		return nil, err
	}

	// Invalidate only affected downstream aggregates (never delete bytes).
	if err := s.applyVNextInvalidation(oldAgg, report); err != nil {
		return nil, err
	}

	// Persist the merged pipeline as the new authoritative engine snapshot.
	merged.Locale = NormalizeLocale(oldPipe.Locale)
	if err := persistNewSource(merged, s.engine); err != nil {
		return nil, err
	}
	if err := persistLocalStage(merged, s.engine, StageSource, map[string]any{
		"locked_vnext": true, "from_lock_ref": refMap(prevRef), "to_lock_ref": refMap(nextLockRef),
		"impact_ref": refMap(reportRef),
	}); err != nil {
		return nil, err
	}

	// Rebind the production aggregate to the new lock + merged pipeline.
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["locked_script_ref"] = refMap(nextLockRef)
	state["locked_script_id"] = lockAgg.ID
	state["script_hash"] = lockAgg.State["script_hash"]
	state["script_id"], state["version_id"] = merged.ScriptID, merged.VersionID
	state["workflow"] = merged.Workflow
	state["story_lock_hash"] = merged.StoryLockHash
	state["impact_ref"] = refMap(reportRef)
	state["previous_lock_ref"] = refMap(prevRef)
	delete(state, "story_lock_ref")
	delete(state, "direction_lock_ref")
	delete(state, "group_refs")
	delete(state, "timeline_ref")
	delete(state, "render_manifest_ref")
	delete(state, "render_asset_id")
	delete(state, "final_review_ref")
	delete(state, "episode_exit")
	delete(state, "error")
	status := "awaiting_story_lock"
	if merged.Workflow.FactsApproved && merged.StoryLockHash != "" {
		status = "awaiting_direction_lock"
	}
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, status, state, "", ""); err != nil {
		return nil, err
	}
	if merged.Workflow.FactsApproved && merged.StoryLockHash != "" && merged.Workflow.AwaitingReview == "shots" {
		// Pure reorder: shots are carried forward. Republish the story layer +
		// carried shot files under the new lock so media compilation and take
		// reuse bind immediately after Gate 2 re-approval.
		if err := s.publishCarriedDirection(agg, merged); err != nil {
			return nil, err
		}
	}
	if err := s.lineage(seriesID, nextLockRef, reportRef, "locked_vnext_impact"); err != nil {
		return nil, err
	}
	if lockAgg.Status == "locked" {
		if _, err := s.V4.UpdateAggregate(port.AggLockedScript, lockAgg.ID, lockAgg.Revision, "in_production", nil, "", ""); err != nil {
			return nil, err
		}
	}
	snap, err := s.GetProduction(episodeID)
	if err != nil {
		return nil, err
	}
	return &LockedVNextResult{ImpactRef: refMap(reportRef), Impact: report, Production: snap}, nil
}

// publishCarriedDirection republishes the carried-forward shot files for a
// pure-reorder locked_vnext (impact=none). The story lock is re-published under
// the new script lock ref; shots keep identical content so their immutable
// versions are content-addressed and media takes stay reusable.
func (s *ProductionService) publishCarriedDirection(agg *port.V4Aggregate, merged *ScriptPipeline) error {
	// Re-publish the story layer files bound to the NEW script lock so the
	// reference closure stays within one lock lineage.
	if err := s.publishStoryLayer(agg, merged, "locked_vnext"); err != nil {
		return err
	}
	storyRef, err := s.publishStoryLock(agg, merged, "locked_vnext", "carried story canon", "approved")
	if err != nil {
		return err
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["story_lock_ref"] = refMap(storyRef)
	state["story_lock_hash"] = merged.StoryLockHash
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "", state, storyRef.Version, storyRef.Hash); err != nil {
		return err
	}
	if err := s.markStoryAggregates(agg, "locked"); err != nil {
		return err
	}
	shotRefs := []artifacts.Ref{}
	for _, sh := range merged.ShotList {
		ref, err := s.publishShot(agg, merged, sh, storyRef, artifacts.Producer{Model: "locked_vnext"})
		if err != nil {
			return err
		}
		shotRefs = append(shotRefs, ref)
	}
	fresh, err = s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	state = cloneState(fresh.State)
	state["shot_refs"] = refMaps(shotRefs)
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "", state, "", ""); err != nil {
		return err
	}
	return nil
}

// GetImpactReport loads the latest immutable impact report for one episode.
func (s *ProductionService) GetImpactReport(episodeID string) (*ImpactReport, artifacts.Ref, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, artifacts.Ref{}, fmt.Errorf("episode %s has no production", episodeID)
	}
	ref, err := refFromMap(asMapV4(agg.State["impact_ref"]))
	if err != nil {
		return nil, artifacts.Ref{}, fmt.Errorf("episode %s has no locked_vnext impact report", episodeID)
	}
	body, err := s.loadBody(ref)
	if err != nil {
		return nil, artifacts.Ref{}, err
	}
	report, err := impactReportFromMap(body)
	if err != nil {
		return nil, artifacts.Ref{}, err
	}
	return report, ref, nil
}

// planVNextImpact diffs scene indexes, carries unchanged facts/shots forward,
// and classifies groups/takes by input manifest hash. No provider calls.
func (s *ProductionService) planVNextImpact(agg *port.V4Aggregate, oldPipe, newPipe *ScriptPipeline, prevRef, nextRef artifacts.Ref) (*ImpactReport, *ScriptPipeline, error) {
	changes := DiffSceneIndex(oldPipe.SceneIndex, newPipe.SceneIndex)
	prevIDByCurrent := map[string]string{}
	rerun := map[string]bool{}
	reused := []string{}
	for _, ch := range changes {
		switch ch.Status {
		case "unchanged":
			prevIDByCurrent[ch.SceneID] = ch.SceneID
			reused = append(reused, ch.SceneID)
		case "moved":
			prevIDByCurrent[ch.SceneID] = ch.PreviousSceneID
			reused = append(reused, ch.SceneID)
		default: // added|modified|removed
			rerun[ch.SceneID] = true
		}
	}
	// Ordinal scene-id shifts: adding/removing a scene renumbers later scenes.
	// Recover reuse by exact source hash so unchanged content never pays LLM.
	usedPrev := map[string]bool{}
	for _, prev := range prevIDByCurrent {
		usedPrev[prev] = true
	}
	prevByHash := map[string]SceneIndexEntry{}
	for _, p := range oldPipe.SceneIndex {
		if !usedPrev[p.SceneID] {
			prevByHash[p.SourceHash] = p
		}
	}
	for _, cur := range newPipe.SceneIndex {
		if !rerun[cur.SceneID] {
			continue
		}
		if p, ok := prevByHash[cur.SourceHash]; ok {
			prevIDByCurrent[cur.SceneID] = p.SceneID
			delete(rerun, cur.SceneID)
			delete(prevByHash, cur.SourceHash)
			reused = append(reused, cur.SceneID)
			for i := range changes {
				if changes[i].SceneID == cur.SceneID && changes[i].Status == "modified" {
					changes[i].Status = "moved"
					changes[i].PreviousSceneID = p.SceneID
				}
			}
		}
	}

	merged := newPipe
	merged.ContinuityBridge = oldPipe.ContinuityBridge
	report := &ImpactReport{
		ProductionID: agg.ID, EpisodeID: agg.EpisodeID,
		FromLockRef: prevRef, ToLockRef: nextRef,
		SceneChanges: changes, ReusedSceneIDs: reused,
	}

	// Global impact when scenes are added/removed (canon/registry may change)
	// or the old production never reached a story lock.
	global := oldPipe.StoryMap == nil || oldPipe.StoryLockHash == ""
	for _, ch := range changes {
		if ch.Status == "removed" || ch.Status == "added" {
			global = true
		}
	}
	if global {
		report.StoryImpact = "global"
		report.RerunSceneIDs = sceneIDsOf(newPipe.SceneIndex)
		for _, sh := range oldPipe.ShotList {
			report.AffectedShotIDs = append(report.AffectedShotIDs, sh.ShotID)
		}
		merged.Workflow.AwaitingReview = "facts"
		merged.Workflow.Stage, merged.Workflow.Status = StageGate1, "awaiting_review"
		if err := s.classifyMediaReuse(agg, merged, report); err != nil {
			return nil, nil, err
		}
		LintPipeline(merged)
		return report, merged, nil
	}

	// Carry the locked global story + registry forward verbatim.
	merged.StoryMap = oldPipe.StoryMap
	merged.EntityRegistry = oldPipe.EntityRegistry
	merged.GlobalBeats = remapGlobalBeats(oldPipe.GlobalBeats, prevIDByCurrent)
	merged.Continuity = remapContinuityStates(oldPipe.Continuity, prevIDByCurrent)
	merged.VisualDesigns = oldPipe.VisualDesigns
	for curID, prevID := range prevIDByCurrent {
		if art := oldPipe.SceneArtifacts[prevID]; art != nil && art.Breakdown != nil && art.Analysis != nil {
			merged.SceneArtifacts[curID] = remapSceneArtifact(art, prevID, curID)
		}
	}
	keptShots, keptPacks, affected := carryForwardShots(oldPipe, merged, prevIDByCurrent)
	merged.ShotList = keptShots
	merged.GenPackages = keptPacks
	report.AffectedShotIDs = affected
	report.RerunSceneIDs = sortedKeys(rerun)
	// Evidence line bounds point into one document cut: a pure reorder shifts
	// every later scene's lines. Re-anchor carried evidence by verbatim quote
	// search so the lint stays truthful without touching the quoted text.
	reanchorCarriedEvidence(merged)

	if len(rerun) == 0 {
		// Pure reorder/move with identical canon: keep Gate 1 when the story
		// lock hash is unchanged; Gate 2 always re-opens because cut order is
		// direction. Media reuse is decided by input manifest hash.
		if hash, err := storyLockHash(merged); err == nil && hash == oldPipe.StoryLockHash {
			merged.StoryLockHash = oldPipe.StoryLockHash
			merged.Workflow = oldPipe.Workflow
			merged.StoryReview = oldPipe.StoryReview
			// Cut order is direction: the old audit reviewed a different order,
			// so Gate 2 must run a fresh risk review before re-approval.
			merged.AuditReport = nil
			merged.Workflow.ShotsApproved = false
			merged.Workflow.AwaitingReview = "shots"
			merged.Workflow.Stage, merged.Workflow.Status = StageGate2, "awaiting_review"
			merged.EpisodeExit = nil
			report.StoryImpact = "none"
			if err := restampCarriedShots(merged); err != nil {
				return nil, nil, err
			}
		} else {
			report.StoryImpact = "scenes"
			invalidateStoryGate(merged)
		}
	} else {
		report.StoryImpact = "scenes"
		invalidateStoryGate(merged)
		// Kept shots stay as reuse candidates; re-stamp version + manifest.
		if err := restampCarriedShots(merged); err != nil {
			return nil, nil, err
		}
	}
	// The carried audit reviewed a different document cut; a fresh risk review
	// bound to the merged version is always required before Gate 2 re-approval.
	merged.AuditReport = nil
	if err := s.classifyMediaReuse(agg, merged, report); err != nil {
		return nil, nil, err
	}
	LintPipeline(merged)
	return report, merged, nil
}

// reanchorCarriedEvidence re-points carried evidence line bounds into the new
// document cut. The quote text is locked canon and never changes; only the
// positional line numbers are re-derived by exact verbatim search inside the
// scene's new source bounds. Unfindable quotes are left untouched so the lint
// fails loud instead of silently accepting drifted evidence.
func reanchorCarriedEvidence(pipe *ScriptPipeline) {
	if pipe.SourceDocument == nil {
		return
	}
	lines := pipe.SourceDocument.Lines
	sceneBySource := map[string]SceneIndexEntry{}
	for _, sc := range pipe.SceneIndex {
		sceneBySource[sc.SceneID] = sc
	}
	reanchor := func(ev *Evidence, sceneID string) {
		if ev == nil || strings.TrimSpace(ev.Quote) == "" {
			return
		}
		sc, ok := sceneBySource[sceneID]
		if !ok || sc.SourceStartLine < 1 || sc.SourceEndLine > len(lines) {
			return
		}
		if ev.SourceStartLine >= sc.SourceStartLine && ev.SourceEndLine <= sc.SourceEndLine &&
			ev.SourceStartLine >= 1 && ev.SourceEndLine <= len(lines) &&
			strings.Contains(strings.Join(lines[ev.SourceStartLine-1:ev.SourceEndLine], "\n"), ev.Quote) {
			return // already truthful in the new cut
		}
		for i := sc.SourceStartLine - 1; i < sc.SourceEndLine; i++ {
			if strings.Contains(lines[i], ev.Quote) {
				ev.SourceStartLine, ev.SourceEndLine = i+1, i+1
				ev.SceneID = sceneID
				return
			}
		}
	}
	for sceneID, art := range pipe.SceneArtifacts {
		if art == nil || art.Breakdown == nil {
			continue
		}
		for i := range art.Breakdown.DialogueOccurrences {
			reanchor(art.Breakdown.DialogueOccurrences[i].Evidence, sceneID)
		}
		for i := range art.Breakdown.ActionOccurrences {
			reanchor(art.Breakdown.ActionOccurrences[i].Evidence, sceneID)
		}
		for i := range art.Breakdown.Elements {
			reanchor(art.Breakdown.Elements[i].Evidence, sceneID)
		}
		for i := range art.Breakdown.StateDeltas {
			reanchor(art.Breakdown.StateDeltas[i].Evidence, sceneID)
		}
	}
}

func invalidateStoryGate(pipe *ScriptPipeline) {
	pipe.Workflow.FactsApproved = false
	pipe.Workflow.ShotsApproved = false
	pipe.StoryLockHash = ""
	pipe.StoryReview = nil
	pipe.EpisodeExit = nil
	pipe.Workflow.AwaitingReview = "facts"
	pipe.Workflow.Stage, pipe.Workflow.Status = StageGate1, "awaiting_review"
}

// restampCarriedShots re-binds carried-forward shots to the merged pipeline
// version. Gate 2 requires shot/plan versions to equal the current version;
// the manifest hash deliberately excludes version labels so identical facts
// keep the same hash and media takes stay reusable across lock versions.
func restampCarriedShots(pipe *ScriptPipeline) error {
	for i := range pipe.ShotList {
		pipe.ShotList[i].ArtifactVersion = pipe.VersionID
		pipe.ShotList[i].PlanVersion = pipe.VersionID
		hash, err := ShotArtifactManifestHash(pipe.ShotList[i])
		if err != nil {
			return err
		}
		pipe.ShotList[i].InputManifestHash = hash
	}
	for i := range pipe.GenPackages {
		pipe.GenPackages[i].ArtifactVersion = pipe.VersionID
	}
	return nil
}

// carryForwardShots remaps unchanged scenes' shots onto the new scene IDs and
// returns the affected (removed/changed) shot IDs from the old pipeline.
func carryForwardShots(oldPipe, merged *ScriptPipeline, prevIDByCurrent map[string]string) ([]ShotListItem, []GenerationPackage, []string) {
	curByPrev := map[string]string{}
	for cur, prev := range prevIDByCurrent {
		curByPrev[prev] = cur
	}
	var shots []ShotListItem
	var packs []GenerationPackage
	var affected []string
	packByShot := map[string]GenerationPackage{}
	for _, p := range oldPipe.GenPackages {
		packByShot[p.ShotID] = p
	}
	for _, sh := range oldPipe.ShotList {
		cur, ok := curByPrev[sh.SceneID]
		if !ok {
			affected = append(affected, sh.ShotID)
			continue
		}
		cp := sh
		if cur != sh.SceneID {
			raw, _ := json.Marshal(sh)
			var generic any
			if err := json.Unmarshal(raw, &generic); err == nil {
				generic = remapSceneScopedDeep(generic, sh.SceneID, cur)
				if out, err := json.Marshal(generic); err == nil {
					_ = json.Unmarshal(out, &cp)
				}
			}
			cp.ShotID = remapSceneScopedID(sh.ShotID, sh.SceneID, cur)
			cp.SceneID = cur
		}
		shots = append(shots, cp)
		if p, ok := packByShot[sh.ShotID]; ok {
			if cur != sh.SceneID {
				raw, _ := json.Marshal(p)
				var generic any
				if err := json.Unmarshal(raw, &generic); err == nil {
					generic = remapSceneScopedDeep(generic, sh.SceneID, cur)
					if out, err := json.Marshal(generic); err == nil {
						_ = json.Unmarshal(out, &p)
					}
				}
			}
			p.ShotID, p.SceneID = cp.ShotID, cur
			p.PackageID = "GP_" + cp.ShotID
			packs = append(packs, p)
		}
	}
	shots = mergeShotListsBySceneOrder(merged.SceneIndex, shots, nil)
	packs = mergeGenPackagesByShotOrder(shots, packs, nil)
	return shots, packs, affected
}

// remapSceneScopedID rewrites only scene-scoped ordinal identifiers
// (S001_SH01 shots, S001_B01 beats, S001_D01/S001_A01 occurrences). Verbatim
// text and registry IDs (characters/looks/locations/props) never carry these
// suffixes, so carried dialogue and evidence quotes stay byte-identical.
var sceneScopedIDPattern = regexp.MustCompile(`^(S\d{3})(_(?:SH|B|D|A)\d+)$`)

func remapSceneScopedID(id, fromScene, toScene string) string {
	if m := sceneScopedIDPattern.FindStringSubmatch(id); m != nil && m[1] == fromScene {
		return toScene + m[2]
	}
	return id
}

// remapSceneScopedDeep rewrites scene-scoped identifiers (S001_*) inside any
// nested structure when a carried scene keeps its content but changes ordinal.
func remapSceneScopedDeep(v any, fromScene, toScene string) any {
	switch t := v.(type) {
	case string:
		return remapSceneScopedID(t, fromScene, toScene)
	case []string:
		out := append([]string(nil), t...)
		for i := range out {
			out[i] = remapSceneScopedID(out[i], fromScene, toScene)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i := range t {
			out[i] = remapSceneScopedDeep(t[i], fromScene, toScene)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = remapSceneScopedDeep(val, fromScene, toScene)
		}
		return out
	default:
		return v
	}
}

// remapSceneArtifact rewrites a carried scene artifact onto its new ordinal ID.
func remapSceneArtifact(art *SceneArtifact, fromScene, toScene string) *SceneArtifact {
	if art == nil || fromScene == toScene {
		return art
	}
	raw, err := json.Marshal(art)
	if err != nil {
		return art
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return art
	}
	generic = remapSceneScopedDeep(generic, fromScene, toScene)
	out, err := json.Marshal(generic)
	if err != nil {
		return art
	}
	var cp SceneArtifact
	if err := json.Unmarshal(out, &cp); err != nil {
		return art
	}
	cp.SceneID = toScene
	return &cp
}

// remapGlobalBeats re-points carried global beats at their new scene ordinals.
func remapGlobalBeats(beats []GlobalBeat, prevIDByCurrent map[string]string) []GlobalBeat {
	if len(beats) == 0 {
		return beats
	}
	curByPrev := map[string]string{}
	for cur, prev := range prevIDByCurrent {
		curByPrev[prev] = cur
	}
	out := append([]GlobalBeat(nil), beats...)
	for i := range out {
		if cur, ok := curByPrev[out[i].SceneID]; ok {
			out[i].SceneID = cur
		}
	}
	return out
}

// remapContinuityStates re-points carried per-scene continuity snapshots,
// matrices and issues at their new scene ordinals. Entity IDs are untouched.
func remapContinuityStates(rep *ContinuityReport, prevIDByCurrent map[string]string) *ContinuityReport {
	if rep == nil {
		return nil
	}
	curByPrev := map[string]string{}
	for cur, prev := range prevIDByCurrent {
		curByPrev[prev] = cur
	}
	remap := func(id string) string {
		if cur, ok := curByPrev[id]; ok {
			return cur
		}
		return id
	}
	cp := *rep
	cp.SceneStates = append([]ContinuityState(nil), rep.SceneStates...)
	for i := range cp.SceneStates {
		cp.SceneStates[i].SceneID = remap(cp.SceneStates[i].SceneID)
	}
	cp.Issues = append([]ContinuityIssue(nil), rep.Issues...)
	for i := range cp.Issues {
		cp.Issues[i].SceneID = remap(cp.Issues[i].SceneID)
	}
	if rep.CastMatrix != nil {
		cp.CastMatrix = map[string][]string{}
		for k, scenes := range rep.CastMatrix {
			out := make([]string, len(scenes))
			for i, sc := range scenes {
				out[i] = remap(sc)
			}
			cp.CastMatrix[k] = out
		}
	}
	if rep.PropMatrix != nil {
		cp.PropMatrix = map[string][]string{}
		for k, scenes := range rep.PropMatrix {
			out := make([]string, len(scenes))
			for i, sc := range scenes {
				out[i] = remap(sc)
			}
			cp.PropMatrix[k] = out
		}
	}
	return &cp
}

// classifyMediaReuse marks groups/takes reusable when their input manifest
// hash equals a group derivable from the merged pipeline; everything else is
// invalidated. Only a still-valid story lock (impact=none) can reuse media.
func (s *ProductionService) classifyMediaReuse(agg *port.V4Aggregate, merged *ScriptPipeline, report *ImpactReport) error {
	newHashes := map[string]bool{}
	if report.StoryImpact == "none" && merged != nil && merged.Workflow.FactsApproved && len(merged.ShotList) > 0 {
		// Manifest hashes are model-independent grouping inputs; enumerate the
		// deterministic grouping with permissive limits to collect all hashes.
		// Gate 2 re-opens on every locked_vnext, so enumerate with the approval
		// flag temporarily set — grouping is a pure function of locked shots.
		capability := port.OmniCapability{
			ModelID: "impact-reuse", OmniMultishot: true, ReferenceGroup: true,
			MaxGroupDuration: 1 << 20, MaxReferences: 1 << 20,
		}
		approved := merged.Workflow.ShotsApproved
		merged.Workflow.ShotsApproved = true
		groups, err := BuildShotGroups(merged, capability)
		merged.Workflow.ShotsApproved = approved
		if err == nil {
			for _, g := range groups {
				newHashes[g.InputManifestHash] = true
			}
		}
	}
	groups, err := s.V4.ListAggregates(port.AggShotGroup, agg.SeriesID, agg.EpisodeID, 500)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if asStringV4(g.State["production_id"]) != agg.ID {
			continue
		}
		gid := strings.TrimPrefix(g.ID, agg.ID+"_group_")
		hash := asStringV4(g.State["input_manifest_hash"])
		reusable := hash != "" && newHashes[hash]
		if reusable {
			report.ReusableGroupIDs = append(report.ReusableGroupIDs, gid)
		} else {
			report.InvalidatedGroupIDs = append(report.InvalidatedGroupIDs, gid)
		}
		for _, tm := range asMapsV4(g.State["take_refs"]) {
			tr, err := refFromMap(tm)
			if err != nil {
				continue
			}
			if reusable {
				report.ReusableTakeIDs = append(report.ReusableTakeIDs, tr.ArtifactID)
			} else {
				report.InvalidatedTakeIDs = append(report.InvalidatedTakeIDs, tr.ArtifactID)
			}
		}
	}
	for _, kind := range []string{port.AggEpisodeTimeline, port.AggRenderManifest, port.AggFinalReview} {
		rows, err := s.V4.ListAggregates(kind, agg.SeriesID, agg.EpisodeID, 50)
		if err != nil {
			return err
		}
		for _, row := range rows {
			report.StaleDownstream = append(report.StaleDownstream, row.ID)
		}
	}
	sort.Strings(report.ReusableGroupIDs)
	sort.Strings(report.InvalidatedGroupIDs)
	sort.Strings(report.InvalidatedTakeIDs)
	sort.Strings(report.ReusableTakeIDs)
	sort.Strings(report.StaleDownstream)
	return nil
}

// applyVNextInvalidation marks affected aggregates stale/superseded. Bytes and
// immutable versions are never deleted; lineage keeps the full audit trail.
func (s *ProductionService) applyVNextInvalidation(agg *port.V4Aggregate, report *ImpactReport) error {
	invalidGroups := map[string]bool{}
	for _, gid := range report.InvalidatedGroupIDs {
		invalidGroups[gid] = true
	}
	groups, err := s.V4.ListAggregates(port.AggShotGroup, agg.SeriesID, agg.EpisodeID, 500)
	if err != nil {
		return err
	}
	for _, g := range groups {
		gid := strings.TrimPrefix(g.ID, agg.ID+"_group_")
		if !invalidGroups[gid] || g.Status == "stale" || g.Status == "superseded" {
			continue
		}
		if _, err := s.V4.UpdateAggregate(port.AggShotGroup, g.ID, g.Revision, "stale", nil, "", ""); err != nil {
			return err
		}
	}
	for _, takeID := range report.InvalidatedTakeIDs {
		take, err := s.V4.GetAggregate(port.AggMediaTake, takeID)
		if err != nil || take == nil || take.Status == "superseded" {
			continue
		}
		if _, err := s.V4.UpdateAggregate(port.AggMediaTake, takeID, take.Revision, "superseded", nil, "", ""); err != nil {
			return err
		}
	}
	// Story/shot aggregates enter revision; the new run republishes them.
	for _, kind := range []string{port.AggStoryArtifact, port.AggSceneArtifact, port.AggShotArtifact} {
		rows, err := s.V4.ListAggregates(kind, agg.SeriesID, agg.EpisodeID, 500)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.Status == "superseded" || row.Status == "stale" {
				continue
			}
			if _, err := s.V4.UpdateAggregate(kind, row.ID, row.Revision, "stale", nil, "", ""); err != nil {
				return err
			}
		}
	}
	for _, id := range report.StaleDownstream {
		for _, kind := range []string{port.AggEpisodeTimeline, port.AggRenderManifest, port.AggFinalReview} {
			row, err := s.V4.GetAggregate(kind, id)
			if err != nil || row == nil || row.Status == "superseded" {
				continue
			}
			if _, err := s.V4.UpdateAggregate(kind, id, row.Revision, "superseded", nil, "", ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// reuseMatchingGroupTakes re-links previously ingested takes to a freshly
// compiled group version when the input manifest hash is identical. This is
// the traceable media-reuse path: same inputs → same bytes, zero provider cost.
func (s *ProductionService) reuseMatchingGroupTakes(agg *port.V4Aggregate, groupID string, groupRef artifacts.Ref, manifestHash string) error {
	if manifestHash == "" {
		return nil
	}
	row, err := s.V4.GetAggregate(port.AggShotGroup, groupID)
	if err != nil || row == nil {
		return nil
	}
	if len(asMapsV4(row.State["take_refs"])) > 0 {
		return nil // already carries takes (idempotent compile path)
	}
	takes, err := s.V4.ListAggregates(port.AggMediaTake, agg.SeriesID, agg.EpisodeID, 500)
	if err != nil {
		return err
	}
	var matched []artifacts.Ref
	for _, take := range takes {
		if asStringV4(take.State["production_id"]) != agg.ID {
			continue
		}
		tr, err := refFromMap(asMapV4(take.State["take_ref"]))
		if err != nil {
			continue
		}
		body, err := s.loadBody(tr)
		if err != nil {
			continue
		}
		// Match strictly by input manifest hash: group ids carry scene ordinals
		// that shift on a pure reorder, but identical production inputs must
		// reuse the identical bytes regardless of the group's new label.
		if asStringV4(body["input_manifest_hash"]) != manifestHash {
			continue
		}
		matched = append(matched, tr)
		if take.Status == "superseded" || take.Status == "rejected" {
			if _, err := s.V4.UpdateAggregate(port.AggMediaTake, take.ID, take.Revision, "candidate", nil, "", ""); err != nil {
				return err
			}
		}
		if err := s.lineage(agg.SeriesID, groupRef, tr, "group_reuses_take"); err != nil {
			return err
		}
	}
	if len(matched) == 0 {
		return nil
	}
	fresh, err := s.V4.GetAggregate(port.AggShotGroup, groupID)
	if err != nil || fresh == nil {
		return fmt.Errorf("shot group aggregate lost")
	}
	state := cloneState(fresh.State)
	state["take_refs"] = refMaps(matched)
	state["media_reused"] = true
	if _, err := s.V4.UpdateAggregate(port.AggShotGroup, fresh.ID, fresh.Revision, "media_ready", state, "", ""); err != nil {
		return err
	}
	return nil
}

// RunIncrementalRepair reruns only the affected scenes of a locked_vnext
// production. Unchanged scenes keep their carried-forward facts and shots;
// reusable groups are never resubmitted. Gate approval remains human.
func (s *ProductionService) RunIncrementalRepair(ctx context.Context, episodeID string, opts ProductionRunOptions) (*ProductionSnapshot, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	if asMapV4(agg.State["impact_ref"]) == nil {
		return nil, fmt.Errorf("episode %s has no locked_vnext impact; run the normal story layer", episodeID)
	}
	report, _, err := s.GetImpactReport(episodeID)
	if err != nil {
		return nil, err
	}
	if opts.ReviewOnly {
		// Pure-reorder re-entry: cut order changed but every shot is carried
		// forward. Only a fresh risk review runs before Gate 2 re-approval.
		if report.StoryImpact != "none" {
			return nil, fmt.Errorf("review-only direction requires story impact none; episode %s has %s impact", episodeID, report.StoryImpact)
		}
		return s.RunDirectionLayer(ctx, episodeID, opts)
	}
	if report.StoryImpact == "none" {
		return nil, fmt.Errorf("episode %s has no story impact; run direction with review_only and recompile media instead", episodeID)
	}
	if len(opts.OnlySceneIDs) == 0 {
		opts.OnlySceneIDs = report.RerunSceneIDs
	} else {
		allowed := map[string]bool{}
		for _, id := range report.RerunSceneIDs {
			allowed[id] = true
		}
		for _, id := range opts.OnlySceneIDs {
			if !allowed[id] {
				return nil, fmt.Errorf("scene %s is not in the impact rerun set; unchanged scenes must not incur LLM cost", id)
			}
		}
	}
	if report.StoryImpact == "global" {
		// Full story rerun: the global skeleton regenerates from the new lock.
		opts.OnlySceneIDs = nil
	}
	return s.RunStoryLayer(ctx, episodeID, opts)
}

// ---- impact report serialization ----

func impactReportBody(r *ImpactReport, approvalID string) (map[string]any, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	body["from_lock_ref"] = refMap(r.FromLockRef)
	body["to_lock_ref"] = refMap(r.ToLockRef)
	body["approval_ref"] = approvalID
	return body, nil
}

func impactReportFromMap(body map[string]any) (*ImpactReport, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var r ImpactReport
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sceneIDsOf(index []SceneIndexEntry) []string {
	out := make([]string, 0, len(index))
	for _, sc := range index {
		out = append(out, sc.SceneID)
	}
	return out
}
