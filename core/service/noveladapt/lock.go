package noveladapt

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

// SelectionEntry picks one candidate version for one episode slot.
type SelectionEntry struct {
	EpisodeNumber int    `json:"episode_number"`
	CandidateID   string `json:"candidate_id"`
}

// WriteMode controls how locked scripts land in the target season.
const (
	WriteAppend  = "append"  // default: new episodes appended to the season
	WriteReplace = "replace" // requires explicit confirmation; only unproduced episodes
)

// LockResult reports one locked script.
type LockResult struct {
	LockedScriptID string        `json:"locked_script_id"`
	LockRef        artifacts.Ref `json:"lock_ref"`
	ScriptMD       string        `json:"script_md"`
}

// SelectAndLock validates the human selection, then locks each chosen candidate
// version into an immutable locked_script with a dependency manifest. Locking
// never starts media generation.
func (s *Service) SelectAndLock(seriesID, planID string, entries []SelectionEntry, lockedBy string) ([]LockResult, error) {
	if len(entries) == 0 {
		return nil, fmt.Errorf("selection requires at least one episode")
	}
	planAgg, err := s.Records.GetAggregate(port.AggAdaptationPlan, planID)
	if err != nil || planAgg == nil {
		return nil, fmt.Errorf("plan %s not found", planID)
	}
	if planAgg.Status != "approved" {
		return nil, fmt.Errorf("plan must be approved before locking")
	}
	seen := map[int]bool{}
	var results []LockResult
	for _, entry := range entries {
		if entry.EpisodeNumber < 1 || seen[entry.EpisodeNumber] {
			return nil, fmt.Errorf("invalid or duplicate episode number %d", entry.EpisodeNumber)
		}
		seen[entry.EpisodeNumber] = true
		agg, body, ref, err := s.candidateBody(entry.CandidateID)
		if err != nil {
			return nil, err
		}
		if asInt(agg.State["blockers"]) > 0 {
			return nil, fmt.Errorf("candidate %s has unresolved audit blockers", entry.CandidateID)
		}
		if agg.Status != "reviewed" && agg.Status != "candidate" && agg.Status != "selected" {
			return nil, fmt.Errorf("candidate %s must pass audit before locking (status=%s)", entry.CandidateID, agg.Status)
		}
		outlineRefMap, _ := body["outline_ref"].(map[string]any)
		outlineRef, err := refFromMap(outlineRefMap)
		if err != nil {
			return nil, err
		}
		outlineBody, err := s.loadBody(outlineRef)
		if err != nil {
			return nil, err
		}
		scenes, err := s.candidateScenes(body)
		if err != nil {
			return nil, err
		}
		var rendered []map[string]any
		for _, sc := range scenes {
			rendered = append(rendered, map[string]any{"heading": sc["heading"], "dialogue": sc["dialogue"], "actions": sc["actions"], "synopsis": sc["synopsis"]})
		}
		scriptMD := RenderScriptMD(asString(outlineBody["title"]), rendered)
		if hashText(scriptMD) != asString(body["script_hash"]) {
			return nil, fmt.Errorf("candidate %s script hash mismatch: content was tampered", entry.CandidateID)
		}
		// Dependency manifest: exact refs of everything the lock depends on.
		deps := []any{refMap(ref), refMap(outlineRef)}
		for _, sm := range asMaps(body["scene_refs"]) {
			deps = append(deps, sm)
		}
		depHash := hashText(mustJSON(deps))
		lockID := stableID(fmt.Sprintf("nlock_ep%02d_", entry.EpisodeNumber), ref.ArtifactID)
		// Human script-lock approval binds the exact candidate version+hash.
		approval, err := s.Records.AppendApproval(port.Approval{
			Kind: port.ApprovalScriptLock, SeriesID: seriesID,
			AggregateKind: port.AggScriptCandidate, AggregateID: entry.CandidateID,
			Decision: "approved", ApprovedBy: orDefault(lockedBy, "user"),
		})
		if err != nil {
			return nil, err
		}
		lockBody := map[string]any{
			"candidate_ref": refMap(ref), "script_hash": hashText(scriptMD),
			"dependency_manifest_hash": depHash,
			"source_lineage":           map[string]any{"plan_id": planID, "outline_ref": refMap(outlineRef), "dependencies": deps},
			"review_approval_ref":      approval.ID,
			"locked_by":                orDefault(lockedBy, "user"), "locked_at": nowUTC(),
			"episode_title": asString(outlineBody["title"]),
			"scene_refs":    body["scene_refs"],
		}
		e, err := artifacts.NewEnvelope("novel.locked_script", lockID, lockBody, []artifacts.Ref{ref}, nil, artifacts.Producer{})
		if err != nil {
			return nil, err
		}
		lockRef, err := s.publishArtifact(seriesID, e)
		if err != nil {
			return nil, err
		}
		if _, err := s.Files.WriteSeriesFile(seriesID,
			fmt.Sprintf("adaptations/%s/locks/%s/script.md", planID, lockID), []byte(scriptMD)); err != nil {
			return nil, err
		}
		if err := s.Records.AppendLineage([]port.LineageEdge{{
			SeriesID: seriesID, FromKind: ref.Kind, FromID: ref.ArtifactID,
			ToKind: lockRef.Kind, ToID: lockRef.ArtifactID, Relation: "locked",
		}}); err != nil {
			return nil, err
		}
		if existingLock, _ := s.Records.GetAggregate(port.AggLockedScript, lockID); existingLock != nil {
			return nil, fmt.Errorf("candidate %s is already locked as %s", entry.CandidateID, lockID)
		}
		if _, err := s.Records.CreateAggregate(port.ProductionRecord{
			Kind: port.AggLockedScript, ID: lockID, SeriesID: seriesID, Status: "locked",
			State: map[string]any{"lock_ref": refMap(lockRef), "plan_id": planID, "episode_number": entry.EpisodeNumber,
				"candidate_id": entry.CandidateID, "script_hash": hashText(scriptMD), "title": asString(outlineBody["title"])},
		}); err != nil {
			return nil, err
		}
		if _, err := s.Records.UpdateAggregate(port.AggScriptCandidate, entry.CandidateID, "locked", map[string]any{"candidate_ref": agg.State["candidate_ref"], "plan_id": agg.State["plan_id"], "episode_number": agg.State["episode_number"], "locked_script_id": lockID}); err != nil {
			return nil, err
		}
		results = append(results, LockResult{LockedScriptID: lockID, LockRef: lockRef, ScriptMD: scriptMD})
	}
	// Selection document (immutable).
	selID := stableID("nsel_", hashText(mustJSON(entries)+planID))
	entryMaps := make([]any, 0, len(entries))
	for _, e := range entries {
		entryMaps = append(entryMaps, map[string]any{"episode_number": e.EpisodeNumber, "candidate_id": e.CandidateID})
	}
	planRefMap, _ := planAgg.State["plan_ref"].(map[string]any)
	planRef, err := refFromMap(planRefMap)
	if err != nil {
		return nil, err
	}
	se, err := artifacts.NewEnvelope("novel.selection", selID, map[string]any{
		"plan_ref": refMap(planRef), "entries": entryMaps,
		"target_series_id": seriesID, "target_season_number": 1, "write_mode": WriteAppend, "confirmed": true,
	}, nil, nil, artifacts.Producer{})
	if err != nil {
		return nil, err
	}
	if _, err := s.publishArtifact(seriesID, se); err != nil {
		return nil, err
	}
	return results, nil
}

// WriteEpisode is one season write instruction.
type WriteEpisode struct {
	LockedScriptID string `json:"locked_script_id"`
	Title          string `json:"title"`
	// ReplaceEpisodeID: when set (with confirmReplace), replaces this
	// unproduced episode instead of appending.
	ReplaceEpisodeID string `json:"replace_episode_id,omitempty"`
}

// WriteToSeason writes locked scripts into the target season. Default is
// appending new episodes. Replacement requires explicit confirmation and is
// only allowed for episodes without story locks, shots or media.
func (s *Service) WriteToSeason(seriesID string, seasonNumber int, writes []WriteEpisode, confirmReplace bool) ([]port.SeriesEpisodeSummary, error) {
	if err := s.requireSeries(seriesID); err != nil {
		return nil, err
	}
	if seasonNumber < 1 {
		seasonNumber = 1
	}
	if len(writes) == 0 {
		return nil, fmt.Errorf("no episodes to write")
	}
	var out []port.SeriesEpisodeSummary
	for _, w := range writes {
		lockAgg, err := s.Records.GetAggregate(port.AggLockedScript, w.LockedScriptID)
		if err != nil || lockAgg == nil {
			return nil, fmt.Errorf("locked script %s not found", w.LockedScriptID)
		}
		if lockAgg.Status != "locked" && lockAgg.Status != "in_production" {
			return nil, fmt.Errorf("locked script %s is %s; only active locks can be written", w.LockedScriptID, lockAgg.Status)
		}
		lockRefMap, _ := lockAgg.State["lock_ref"].(map[string]any)
		lockRef, err := refFromMap(lockRefMap)
		if err != nil {
			return nil, err
		}
		// Verify the immutable lock file still matches its hash.
		if _, err := s.Files.Load(lockRef); err != nil {
			return nil, fmt.Errorf("lock verification failed: %w", err)
		}
		title := orDefault(w.Title, asString(lockAgg.State["title"]))
		if w.ReplaceEpisodeID != "" {
			if !confirmReplace {
				return nil, fmt.Errorf("replacing episode %s requires explicit confirmation", w.ReplaceEpisodeID)
			}
			if err := s.assertUnproduced(seriesID, w.ReplaceEpisodeID); err != nil {
				return nil, err
			}
			// Rebind the existing episode shell to the new lock.
			episode, err := s.Episodes.Get(w.ReplaceEpisodeID)
			if err != nil || episode == nil {
				return nil, fmt.Errorf("episode %s not found", w.ReplaceEpisodeID)
			}
			newState := map[string]any{
				"series_id":     seriesID,
				"season_number": episode.State["season_number"], "episode_number": episode.State["episode_number"],
				"title": title, "locked_script_ref": refMap(lockRef),
			}
			updated, err := s.Episodes.Update(w.ReplaceEpisodeID, &title, newState)
			if err != nil {
				return nil, err
			}
			if err := s.bindLockToEpisode(seriesID, w.ReplaceEpisodeID, lockAgg, lockRef); err != nil {
				return nil, err
			}
			out = append(out, port.SeriesEpisodeSummary{
				SeriesID: seriesID, EpisodeID: updated.ID, SeasonNumber: updated.SeasonNumber,
				EpisodeNumber: updated.EpisodeNumber, Title: updated.Title, ChapterTitle: title,
				CreatedAt: updated.CreatedAt, UpdatedAt: updated.UpdatedAt,
			})
			continue
		}
		num, err := s.Series.NextEpisodeNumber(seriesID, seasonNumber)
		if err != nil {
			return nil, err
		}
		state := map[string]any{
			"series_id":     seriesID,
			"season_number": seasonNumber, "episode_number": num, "title": title,
			"locked_script_ref": refMap(lockRef),
		}
		episode, err := s.Episodes.Create(title, state)
		if err != nil {
			return nil, err
		}
		if err := s.bindLockToEpisode(seriesID, episode.ID, lockAgg, lockRef); err != nil {
			return nil, err
		}
		out = append(out, port.SeriesEpisodeSummary{
			SeriesID: seriesID, EpisodeID: episode.ID, SeasonNumber: seasonNumber,
			EpisodeNumber: num, Title: title, ChapterTitle: title,
			CreatedAt: episode.CreatedAt, UpdatedAt: episode.UpdatedAt,
		})
	}
	return out, nil
}

// assertUnproduced rejects replacement of episodes that already have story
// locks, shots or media — those must go through locked_revision instead.
func (s *Service) assertUnproduced(seriesID, episodeID string) error {
	for _, kind := range []string{port.AggProductionPipeline, port.AggStoryArtifact, port.AggShotArtifact, port.AggShotGroup, port.AggMediaTake} {
		rows, err := s.Records.ListAggregates(kind, seriesID, episodeID, 1)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			return fmt.Errorf("episode %s already has %s records; use locked_revision for produced episodes", episodeID, kind)
		}
	}
	return nil
}

// ReviseLockedScript publishes a new immutable version of an episode's locked
// script (pure cut reorder or scene edit) and binds it as the episode's active
// lock. It never touches the production aggregate: produced episodes enter the
// new lock through locked_revision, which computes the impact report and reuses
// media whose input manifest hash is unchanged.
func (s *Service) ReviseLockedScript(seriesID, episodeID, scriptMD, revisedBy, note string) (artifacts.Ref, error) {
	if err := s.requireSeries(seriesID); err != nil {
		return artifacts.Ref{}, err
	}
	if strings.TrimSpace(scriptMD) == "" {
		return artifacts.Ref{}, fmt.Errorf("script_md required")
	}
	episode, err := s.Episodes.Get(episodeID)
	if err != nil || episode == nil {
		return artifacts.Ref{}, fmt.Errorf("episode %s not found", episodeID)
	}
	if asString(episode.State["series_id"]) != seriesID {
		return artifacts.Ref{}, fmt.Errorf("episode %s does not belong to series %s", episodeID, seriesID)
	}
	prevRef, err := refFromMap(asMap(episode.State["locked_script_ref"]))
	if err != nil {
		return artifacts.Ref{}, fmt.Errorf("episode %s has no locked script to revise", episodeID)
	}
	lockAgg, err := s.Records.GetAggregate(port.AggLockedScript, prevRef.ArtifactID)
	if err != nil || lockAgg == nil {
		return artifacts.Ref{}, fmt.Errorf("locked script aggregate %s not found", prevRef.ArtifactID)
	}
	if _, err := s.Files.Load(prevRef); err != nil {
		return artifacts.Ref{}, fmt.Errorf("locked script verification failed: %w", err)
	}
	scriptHash := hashText(scriptMD)
	if scriptHash == asString(lockAgg.State["script_hash"]) {
		return artifacts.Ref{}, fmt.Errorf("revised script is identical to the active lock; nothing to revise")
	}
	// Carry the dependency chain forward: prefer the aggregate state, fall back
	// to the previous immutable lock body (both are server-owned authorities).
	prevEnv, err := s.Files.Load(prevRef)
	if err != nil {
		return artifacts.Ref{}, err
	}
	var prevBody map[string]any
	if err := json.Unmarshal(prevEnv.Body, &prevBody); err != nil {
		return artifacts.Ref{}, err
	}
	carry := func(key string) any {
		if v := lockAgg.State[key]; v != nil {
			return v
		}
		return prevBody[key]
	}
	body := map[string]any{
		"previous_lock_ref":        refMap(prevRef),
		"candidate_ref":            carry("candidate_ref"),
		"script_hash":              scriptHash,
		"dependency_manifest_hash": carry("dependency_manifest_hash"),
		"source_lineage":           carry("source_lineage"),
		"locked_by":                orDefault(revisedBy, "user"), "locked_at": nowUTC(),
		"episode_title": asString(carry("title")),
		"revision_note": note,
	}
	if body["episode_title"] == "" {
		body["episode_title"] = asString(carry("episode_title"))
	}
	// The human revision approval binds the exact final content hash.
	revisedLockID := stableID("nlock_rev_", prevRef.ArtifactID+scriptHash)
	e, err := artifacts.NewEnvelope("novel.locked_script", revisedLockID, body, []artifacts.Ref{prevRef}, nil, artifacts.Producer{})
	if err != nil {
		return artifacts.Ref{}, err
	}
	approval, err := s.Records.AppendApproval(port.Approval{
		Kind: port.ApprovalScriptLock, SeriesID: seriesID, EpisodeID: episodeID,
		AggregateKind: port.AggLockedScript, AggregateID: prevRef.ArtifactID,
		Decision: "approved", ApprovedBy: orDefault(revisedBy, "user"), Note: note,
	})
	if err != nil {
		return artifacts.Ref{}, err
	}
	body["review_approval_ref"] = approval.ID
	e, err = artifacts.NewEnvelope("novel.locked_script", revisedLockID, body, []artifacts.Ref{prevRef}, nil, artifacts.Producer{})
	if err != nil {
		return artifacts.Ref{}, err
	}
	ref, err := s.publishArtifact(seriesID, e)
	if err != nil {
		return artifacts.Ref{}, err
	}
	// The adaptation-side copy is best-effort lineage (a revised lock may have
	// no plan); the episode-scoped copy below is the production authority.
	if planID := asString(carry("plan_id")); planID != "" {
		if _, err := s.Files.WriteSeriesFile(seriesID,
			fmt.Sprintf("adaptations/%s/locks/%s/script.md", planID, ref.ArtifactID), []byte(scriptMD)); err != nil {
			return artifacts.Ref{}, err
		}
	}
	if _, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("episodes/%s/scripts/%s/script.md", episodeID, ref.ArtifactID), []byte(scriptMD)); err != nil {
		return artifacts.Ref{}, err
	}
	newState := map[string]any{}
	for k, v := range episode.State {
		newState[k] = v
	}
	newState["locked_script_ref"] = refMap(ref)
	if _, err := s.Episodes.Update(episodeID, nil, newState); err != nil {
		return artifacts.Ref{}, err
	}
	lockState := map[string]any{}
	for k, v := range lockAgg.State {
		lockState[k] = v
	}
	lockState["lock_ref"], lockState["script_hash"] = refMap(ref), scriptHash
	if _, err := s.Records.UpdateAggregate(port.AggLockedScript, lockAgg.ID, "", lockState); err != nil {
		return artifacts.Ref{}, err
	}
	revisedState := map[string]any{}
	for k, v := range lockState {
		revisedState[k] = v
	}
	revisedState["episode_id"] = episodeID
	if _, err := s.Records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggLockedScript, ID: revisedLockID, SeriesID: seriesID, EpisodeID: episodeID,
		Status: "locked", State: revisedState,
	}); err != nil {
		return artifacts.Ref{}, err
	}
	if _, err := s.Records.UpdateAggregate(port.AggLockedScript, lockAgg.ID, "superseded", nil); err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.Records.AppendLineage([]port.LineageEdge{{
		SeriesID: seriesID, FromKind: prevRef.Kind, FromID: prevRef.ArtifactID,
		ToKind: ref.Kind, ToID: ref.ArtifactID, Relation: "revised",
	}}); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

func (s *Service) bindLockToEpisode(seriesID, episodeID string, lockAgg *port.ProductionRecord, lockRef artifacts.Ref) error {
	// Episode-scoped script copy under episodes/{id}/scripts/{version}/.
	scriptMD, err := s.Files.ReadSeriesFile(fmt.Sprintf("series/%s/adaptations/%s/locks/%s/script.md",
		seriesID, asString(lockAgg.State["plan_id"]), lockRef.ArtifactID))
	if err != nil {
		return err
	}
	if _, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("episodes/%s/scripts/%s/script.md", episodeID, lockRef.ArtifactID), scriptMD); err != nil {
		return err
	}
	if err := s.Records.AppendLineage([]port.LineageEdge{{
		SeriesID: seriesID, FromKind: lockRef.Kind, FromID: lockRef.ArtifactID,
		ToKind: "episode", ToID: episodeID, Relation: "episode_script",
	}}); err != nil {
		return err
	}
	if lockAgg.Status == "locked" {
		if _, err := s.Records.UpdateAggregate(port.AggLockedScript, lockAgg.ID, "in_production", map[string]any{"lock_ref": lockAgg.State["lock_ref"], "plan_id": lockAgg.State["plan_id"], "episode_number": lockAgg.State["episode_number"],
			"candidate_id": lockAgg.State["candidate_id"], "script_hash": lockAgg.State["script_hash"], "title": lockAgg.State["title"],
			"episode_id": episodeID}); err != nil {
			return err
		}
	}
	return nil
}

// CandidateScriptMD returns the rendered markdown for review UIs.
func (s *Service) CandidateScriptMD(candidateID string) (string, error) {
	_, body, _, err := s.candidateBody(candidateID)
	if err != nil {
		return "", err
	}
	scenes, err := s.candidateScenes(body)
	if err != nil {
		return "", err
	}
	var rendered []map[string]any
	for _, sc := range scenes {
		rendered = append(rendered, map[string]any{"heading": sc["heading"], "dialogue": sc["dialogue"], "actions": sc["actions"], "synopsis": sc["synopsis"]})
	}
	outlineRefMap, _ := body["outline_ref"].(map[string]any)
	outlineRef, err := refFromMap(outlineRefMap)
	if err != nil {
		return "", err
	}
	outlineBody, err := s.loadBody(outlineRef)
	if err != nil {
		return "", err
	}
	scriptMD := RenderScriptMD(asString(outlineBody["title"]), rendered)
	if hashText(scriptMD) != asString(body["script_hash"]) {
		return "", fmt.Errorf("candidate script hash mismatch")
	}
	return scriptMD, nil
}
