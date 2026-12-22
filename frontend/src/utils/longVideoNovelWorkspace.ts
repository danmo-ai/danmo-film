import type {
  ArtifactRef,
  NovelLockResult,
  NovelPlanConfig,
  ProductionRecord,
} from '@/types';
import { serverDate } from './serverDate';

export type NovelWorkspaceStage = 'source' | 'bible' | 'plan' | 'candidates' | 'write';
export type NovelWorkspaceStageStatus = 'pending' | 'review' | 'blocked' | 'ready';
export type NovelAggregateKind =
  | 'novel_source'
  | 'source_bible'
  | 'adaptation_plan'
  | 'script_candidate'
  | 'locked_script';

export interface NovelWorkspaceSelection {
  sourceId: string;
  bibleId: string;
  planId: string;
  candidateId: string;
}

export interface NovelWorkspaceStageState {
  id: NovelWorkspaceStage;
  status: NovelWorkspaceStageStatus;
  count: number;
  blockers: number;
}

export interface NovelWorkspaceSnapshot extends NovelWorkspaceSelection {
  stages: NovelWorkspaceStageState[];
  resumeStage: NovelWorkspaceStage;
  planApproved: boolean;
  candidates: ProductionRecord[];
  locks: ProductionRecord[];
}

export interface NovelWorkspaceAggregates {
  sources: ProductionRecord[];
  bibles: ProductionRecord[];
  plans: ProductionRecord[];
  candidates: ProductionRecord[];
  lockedScripts: ProductionRecord[];
}

export interface ArtifactEnvelope {
  body?: unknown;
  [key: string]: unknown;
}

export function stateText(aggregate: ProductionRecord | null | undefined, key: string): string {
  const value = aggregate?.state?.[key];
  return typeof value === 'string' ? value.trim() : '';
}

export function stateNumber(aggregate: ProductionRecord | null | undefined, key: string): number {
  const value = aggregate?.state?.[key];
  const number = typeof value === 'number' ? value : Number(value);
  return Number.isFinite(number) && number >= 0 ? number : 0;
}

/** Server lists are newest-first; timestamps also make synthetic/legacy rows deterministic. */
export function latestNovelAggregate(rows: ProductionRecord[]): ProductionRecord | null {
  return [...rows].sort((a, b) => {
    const time = serverDate(b.updated_at).getTime() - serverDate(a.updated_at).getTime();
    if (Number.isFinite(time) && time !== 0) return time;
    return b.id.localeCompare(a.id);
  })[0] ?? null;
}

export function artifactRef(
  aggregate: ProductionRecord | null | undefined,
  key: 'source_ref' | 'bible_ref' | 'plan_ref' | 'candidate_ref' | 'lock_ref',
): ArtifactRef | null {
  const raw = aggregate?.state?.[key];
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
  const value = raw as Record<string, unknown>;
  const ref = {
    kind: typeof value.kind === 'string' ? value.kind.trim() : '',
    series_id: typeof value.series_id === 'string' ? value.series_id.trim() : '',
    artifact_id: typeof value.artifact_id === 'string' ? value.artifact_id.trim() : '',
  };
  return Object.values(ref).every(Boolean) ? ref : null;
}

/** Content is only readable from the hash-verified envelope body, never from metadata. */
export function novelArtifactBody(artifact: Record<string, unknown> | null | undefined): Record<string, unknown> | null {
  const body = artifact?.body;
  return body && typeof body === 'object' && !Array.isArray(body)
    ? body as Record<string, unknown>
    : null;
}

/** Reconstruct only what the aggregate API returned. script_md is intentionally not inferred. */
export function novelLocksFromAggregates(rows: ProductionRecord[]): NovelLockResult[] {
  return rows.flatMap((row) => {
    const ref = artifactRef(row, 'lock_ref');
    if (!ref || !row.id) return [];
    return [{ locked_script_id: row.id, lock_ref: ref, script_md: '' }];
  });
}

export function novelLockForCandidate(rows: ProductionRecord[], candidateId: string): NovelLockResult | null {
  const row = rows.find((item) => stateText(item, 'candidate_id') === candidateId);
  if (!row) return null;
  const ref = artifactRef(row, 'lock_ref');
  return ref ? { locked_script_id: row.id, lock_ref: ref, script_md: '' } : null;
}

/** Only copy settings actually present in the active plan; missing fields stay untouched. */
export function novelPlanConfigPatch(body: Record<string, unknown> | null | undefined): Partial<NovelPlanConfig> {
  const config = body?.config;
  if (!config || typeof config !== 'object' || Array.isArray(config)) return {};
  const value = config as Record<string, unknown>;
  const patch: Partial<NovelPlanConfig> = {};
  const numeric = (key: 'episode_count' | 'duration_target_sec' | 'scene_budget') => {
    const n = value[key];
    if (typeof n === 'number' && Number.isFinite(n)) patch[key] = n;
  };
  numeric('episode_count');
  numeric('duration_target_sec');
  numeric('scene_budget');
  if (value.fidelity === 'faithful' || value.fidelity === 'balanced' || value.fidelity === 'strong') {
    patch.fidelity = value.fidelity;
  }
  if (Array.isArray(value.must_keep)) {
    patch.must_keep = value.must_keep.filter((item): item is string => typeof item === 'string');
  }
  return patch;
}

function choose(rows: ProductionRecord[], requested?: string): ProductionRecord | null {
  return rows.find((row) => row.id === requested) ?? latestNovelAggregate(rows);
}

function stage(
  id: NovelWorkspaceStage,
  status: NovelWorkspaceStageStatus,
  rows: ProductionRecord[],
  selected?: ProductionRecord | null,
): NovelWorkspaceStageState {
  return { id, status, count: rows.length, blockers: stateNumber(selected, 'blockers') };
}

/**
 * Restore linked latest artifacts and choose the first incomplete stage.
 * A requested candidate only belongs to the requested plan; it cannot unlock another plan.
 */
export function deriveNovelWorkspace(
  lists: NovelWorkspaceAggregates,
  requested: Partial<NovelWorkspaceSelection> = {},
): NovelWorkspaceSnapshot {
  const requestedPlan = lists.plans.find((row) => row.id === requested.planId) ?? null;
  const requestedBible = lists.bibles.find((row) => row.id === requested.bibleId) ?? null;
  const requestedSource = lists.sources.find((row) => row.id === requested.sourceId) ?? null;
  const plan = requestedPlan ?? latestNovelAggregate(lists.plans);
  const bible = requestedBible
    ?? lists.bibles.find((row) => row.id === stateText(plan, 'bible_id'))
    ?? latestNovelAggregate(lists.bibles);
  const source = requestedSource
    ?? lists.sources.find((row) => row.id === stateText(bible, 'source_id'))
    ?? latestNovelAggregate(lists.sources);
  const candidates = lists.candidates
    .filter((row) => stateText(row, 'plan_id') === (plan?.id ?? ''))
    .sort((a, b) => stateNumber(a, 'episode_number') - stateNumber(b, 'episode_number'));
  // Only locks from this adaptation plan are writable here. Manual episode
  // locks also use the locked_script aggregate but have no candidate lineage.
  const locks = lists.lockedScripts.filter((row) => Boolean(plan)
    && stateText(row, 'plan_id') === plan?.id
    && candidates.some((candidateRow) => candidateRow.id === stateText(row, 'candidate_id')));
  const candidate = candidates.find((row) => row.id === requested.candidateId) ?? candidates[0] ?? null;
  const planApproved = plan?.status === 'approved';
  const stages = [
    stage('source', source ? 'ready' : 'pending', lists.sources, source),
    stage('bible', !source ? 'pending' : stateNumber(bible, 'blockers') > 0 ? 'blocked' : bible ? 'ready' : 'pending', lists.bibles, bible),
    stage('plan', !bible ? 'pending' : planApproved ? 'ready' : stateNumber(plan, 'blockers') > 0 ? 'blocked' : plan ? 'review' : 'pending', lists.plans, plan),
    stage('candidates', !planApproved ? 'pending' : locks.length ? 'ready' : candidates.some((row) => stateNumber(row, 'blockers') > 0) ? 'blocked' : candidates.length ? 'review' : 'pending', candidates, candidate),
    stage('write', locks.length ? 'ready' : 'pending', locks, locks[0]),
  ];
  return {
    sourceId: source?.id ?? '',
    bibleId: bible?.id ?? '',
    planId: plan?.id ?? '',
    candidateId: candidate?.id ?? '',
    candidates,
    locks,
    stages,
    planApproved,
    resumeStage: stages.find((item) => item.status !== 'ready')?.id ?? 'write',
  };
}

/** Unknown states stay visible verbatim. Never map missing data to success. */
export function novelStatusLabel(status: string | null | undefined, locale = 'zh'): string {
  const value = status?.trim().toLowerCase() || '';
  const zh = locale.toLowerCase().startsWith('zh');
  const labels: Record<string, [string, string]> = {
    chaptered: ['已拆章', 'Chaptered'], imported: ['已导入', 'Imported'], extracted: ['已提取', 'Extracted'],
    draft: ['草稿', 'Draft'], reviewed: ['已审校', 'Reviewed'], approved: ['已验收', 'Approved'],
    needs_revision: ['待修复', 'Needs revision'], candidate: ['候选', 'Candidate'],
    selected: ['已选中', 'Selected'], locked: ['已锁本', 'Locked'], in_production: ['制作中', 'In production'],
    completed: ['已完成', 'Completed'], rejected: ['已驳回', 'Rejected'],
    superseded: ['已被替代', 'Superseded'], stale: ['已过期', 'Stale'],
  };
  return labels[value]?.[zh ? 0 : 1] ?? status?.trim() ?? (zh ? '未记录' : 'Not recorded');
}

export function novelStatusTone(status: string | null | undefined): 'neutral' | 'success' | 'warning' | 'danger' | 'active' {
  switch (status?.trim().toLowerCase()) {
    case 'chaptered': case 'imported': case 'extracted': case 'reviewed': case 'approved':
    case 'candidate': case 'selected': case 'locked': case 'completed':
      return 'success';
    case 'needs_revision': case 'rejected': case 'stale': return 'danger';
    case 'in_production': return 'active';
    case 'superseded': return 'warning';
    default: return 'neutral';
  }
}
