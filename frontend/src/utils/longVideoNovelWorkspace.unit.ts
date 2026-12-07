/** Run: npx tsx frontend/src/utils/longVideoNovelWorkspace.unit.ts */
import type { ProductionRecord } from '@/types';
import {
  artifactRef,
  deriveNovelWorkspace,
  latestNovelAggregate,
  novelArtifactBody,
  novelLockForCandidate,
  novelLocksFromAggregates,
  novelPlanConfigPatch,
  novelStatusLabel,
} from './longVideoNovelWorkspace';

function assert(condition: unknown, message: string): asserts condition {
  if (!condition) throw new Error(message);
}

function row(id: string, kind: string, state: Record<string, unknown> = {}, status = 'draft'): ProductionRecord {
  return {
    id, kind, status, state,
    created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
  };
}

const ref = (kind: string, id: string) => ({
  kind, series_id: 'series', artifact_id: id, version: 'v001', hash: `sha256:${'b'.repeat(64)}`,
});
const source = row('source-1', 'novel_source', { title: '原著', chapter_count: 4, source_ref: ref('novel.source', 'source-1') }, 'chaptered');
const bible = row('bible-1', 'source_bible', { source_id: 'source-1', blockers: 0, bible_ref: ref('novel.bible', 'bible-1') }, 'reviewed');
const plan = row('plan-1', 'adaptation_plan', { bible_id: 'bible-1', plan_ref: ref('novel.plan', 'plan-1'), episode_count: 2 }, 'approved');
const candidate = row('candidate-1', 'script_candidate', { plan_id: 'plan-1', episode_number: 1, candidate_ref: ref('novel.candidate', 'candidate-1'), audit_run_id: 'run-1' }, 'reviewed');
const lock = row('lock-1', 'locked_script', { plan_id: 'plan-1', candidate_id: 'candidate-1', episode_number: 1, lock_ref: ref('novel.locked_script', 'lock-1') }, 'locked');
const lists = { sources: [source], bibles: [bible], plans: [plan], candidates: [candidate], lockedScripts: [lock] };

assert(deriveNovelWorkspace({ sources: [], bibles: [], plans: [], candidates: [], lockedScripts: [] }).resumeStage === 'source', 'empty workspace resumes at source');
assert(deriveNovelWorkspace({ ...lists, plans: [] }).resumeStage === 'plan', 'bible resumes at plan');
assert(deriveNovelWorkspace({ ...lists, plans: [{ ...plan, status: 'draft' }] }).resumeStage === 'plan', 'draft plan needs approval');
assert(deriveNovelWorkspace({ ...lists, candidates: [], lockedScripts: [] }).resumeStage === 'candidates', 'approved plan resumes at candidates');
assert(deriveNovelWorkspace(lists).resumeStage === 'write', 'locks resume at season writing');
assert(deriveNovelWorkspace(lists, { candidateId: 'unrelated' }).candidateId === 'candidate-1', 'invalid query selection falls back safely');
assert(deriveNovelWorkspace({ ...lists, plans: [plan, row('plan-2', 'adaptation_plan', {}, 'approved')] }, { planId: 'plan-2' }).candidates.length === 0, 'candidate scope follows selected plan');
const manualLock = row('manual-lock', 'locked_script', { origin: 'manual_workbench', episode_id: 'episode-1', lock_ref: ref('novel.locked_script', 'manual-lock') }, 'in_production');
const withoutAdaptation = deriveNovelWorkspace({ sources: [], bibles: [], plans: [], candidates: [], lockedScripts: [manualLock] });
assert(withoutAdaptation.locks.length === 0 && withoutAdaptation.stages[4]?.status === 'pending' && withoutAdaptation.resumeStage === 'source', 'manual episode locks cannot mark novel writing ready');

const blocked = row('bible-blocked', 'source_bible', { source_id: 'source-1', blockers: 2 }, 'needs_revision');
assert(deriveNovelWorkspace({ ...lists, bibles: [blocked] }).stages[1]?.status === 'blocked', 'bible blockers remain visible');

const newest = latestNovelAggregate([
  { ...source, id: 'old', updated_at: '2025-01-01T00:00:00Z' },
  { ...source, id: 'new', updated_at: '2026-02-01T00:00:00Z' },
]);
assert(newest?.id === 'new', 'latest restoration uses newest updated row');
assert(artifactRef(source, 'source_ref')?.artifact_id === 'source-1', 'valid artifact refs restore');
assert(artifactRef(row('bad', 'novel_source', { source_ref: { kind: 'novel.source' } }), 'source_ref') === null, 'incomplete refs cannot load');
assert(novelArtifactBody({ body: { title: 'real body' } })?.title === 'real body', 'artifact body is unwrapped');
assert(novelArtifactBody({ title: 'metadata only' }) === null, 'metadata is not fabricated into body');
assert(novelArtifactBody({ body: ['wrong type'] }) === null, 'non-object artifact body is unsupported');

const restoredLocks = novelLocksFromAggregates([lock, row('missing', 'locked_script')]);
assert(restoredLocks.length === 1 && restoredLocks[0]?.script_md === '', 'restored lock does not invent markdown');
assert(novelLockForCandidate([lock], 'candidate-1')?.locked_script_id === 'lock-1', 'candidate lock state restores write access');
assert(novelLockForCandidate([lock], 'other') === null, 'unlocked candidate has no lock');

const config = novelPlanConfigPatch({ config: { episode_count: 8, duration_target_sec: 120, fidelity: 'faithful', scene_budget: 5, must_keep: ['核心冲突', 42] } });
assert(config.episode_count === 8 && config.fidelity === 'faithful', 'plan config restores');
assert(config.must_keep?.length === 1, 'plan config keeps only supported strings');
assert(Object.keys(novelPlanConfigPatch({ config: { episode_count: 'unknown' } })).length === 0, 'unsupported config remains unset');
assert(novelStatusLabel('future_state', 'en') === 'future_state', 'unknown status remains visible verbatim');

console.log('longVideoNovelWorkspace unit checks passed');
