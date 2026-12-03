import type {
  LongVideoCharacter,
  LongVideoProjectState,
  LongVideoScene,
  LongVideoShotState,
  ScriptPipeline,
  ProductionReferenceBinding,
  Task,
} from '@/types';
import type { LongVideoProjectActivityItem, ScriptParsePipelineResult } from './api';
import { api } from './api';
import { mergeParsedShotsWithPrevious } from './longVideoProject';

export type FilmTaskKind = 'generation' | 'parse' | 'review';
export type FilmTaskSection = 'needsAction' | 'running' | 'closed';

export interface FilmTaskReviewFinding {
  id: string;
  problem: string;
  hint?: string;
  severity: string;
}

export interface FilmTaskReviewCounts {
  characters: number;
  locations: number;
  scenes: number;
  shots: number;
  packages: number;
  issues: number;
  blockers: number;
  shotIssues: number;
}

export interface FilmTaskShotReviewRow {
  shotId: string;
  purpose: string;
  cast: string;
  dialogue: string;
  duration: string;
  missingPack: boolean;
  missingCast: boolean;
  prompt: string;
}

export function filmTaskReviewFindings(pipe: ScriptPipeline | null | undefined): FilmTaskReviewFinding[] {
  if (!pipe) return [];
  const rows: FilmTaskReviewFinding[] = [];
  const reports = [
    pipe.rule_findings ?? [],
    pipe.continuity_report?.issues ?? [],
    pipe.audit_report?.issues ?? [],
    pipe.story_review?.issues ?? [],
  ];
  for (const findings of reports) {
    for (const finding of findings) {
      if (finding.status === 'resolved') continue;
      const id = 'finding_id' in finding
        ? finding.finding_id
        : ('issue_id' in finding ? finding.issue_id : '') || finding.problem;
      rows.push({
        id,
        problem: finding.problem,
        hint: finding.repair_instruction,
        severity: finding.severity || 'warning',
      });
    }
  }
  return rows;
}

export function filmTaskShotReviewRows(pipe: ScriptPipeline | null | undefined): FilmTaskShotReviewRow[] {
  const packs = new Map((pipe?.generation_packages ?? []).map((pack) => [pack.shot_id, pack]));
  return (pipe?.shot_list ?? []).map((shot) => {
    const pack = packs.get(shot.shot_id);
    const emptyOk = /empty|establishing|空镜/i.test(
      `${shot.narrative_purpose || ''} ${shot.visual_action || ''} ${shot.basis || ''}`,
    );
    return {
      shotId: shot.shot_id,
      purpose: shot.narrative_purpose || shot.visual_action || shot.basis || '—',
      cast: (shot.cast_bindings ?? []).map((binding) => binding.name || binding.character_id).filter(Boolean).join('、')
        || (shot.characters_on_screen ?? []).join('、') || '—',
      dialogue: shot.dialogue
        || (shot.dialogue_lines ?? []).map((line) => line.text).filter(Boolean).join(' / ') || '—',
      duration: shot.duration_sec != null ? `${shot.duration_sec}s` : '—',
      missingPack: !pack || !(pack.start_visual || pack.keyframe_prompt || pack.video_prompt),
      missingCast: !(shot.cast_bindings?.length || shot.characters_on_screen?.length) && !emptyOk,
      prompt: pack?.keyframe_prompt || pack?.video_prompt || pack?.start_visual || '—',
    };
  });
}

export function filmTaskReviewCounts(pipe: ScriptPipeline | null | undefined): FilmTaskReviewCounts {
  const findings = filmTaskReviewFindings(pipe);
  const shots = filmTaskShotReviewRows(pipe);
  return {
    characters: pipe?.entity_registry?.characters?.length ?? 0,
    locations: pipe?.entity_registry?.locations?.length ?? 0,
    scenes: pipe?.scene_index?.length ?? Object.keys(pipe?.scene_artifacts ?? {}).length,
    shots: shots.length,
    packages: pipe?.generation_packages?.length ?? 0,
    issues: findings.length,
    blockers: findings.filter((finding) => finding.severity === 'blocker').length,
    shotIssues: shots.filter((shot) => shot.missingPack || shot.missingCast).length,
  };
}

export interface ProductionReviewPacket {
  packet_id: string;
  artifact_kind: string;
  artifact_id: string;
  version: string;
  content_hash: string;
  status: string;
  reviewed: boolean;
  repair_round: number;
  findings?: Array<{ problem: string; severity?: string }>;
  patches?: Array<{ finding_id?: string; field_path?: string; before?: unknown; after?: unknown; note?: string }>;
  reviewed_hash?: string;
  allowed_actions?: string[];
}

export interface FilmTaskItem {
  id: string;
  kind: FilmTaskKind;
  section: FilmTaskSection;
  status: string;
  title: string;
  subtitle: string;
  summary: string;
  projectId: string;
  projectTitle: string;
  time: string;
  progress?: number;
  error?: string;
  task?: Task & { created_at?: string; completed_at?: string; error_message?: string; error?: string };
  parseRunId?: string;
  reviewPacket?: ProductionReviewPacket;
  pipeline?: ScriptPipeline;
  projectState?: LongVideoProjectState;
}

function isLiveStatus(status: string): boolean {
  return status === 'running' || status === 'queued';
}

/** Waiting for author: the single blueprint review, rejected results, or failures. */
function reviewSectionOf(pipe: ScriptPipeline): FilmTaskSection {
  const status = pipe.workflow.status;
  if (status === 'awaiting_review' || status === 'rejected') return 'needsAction';
  if (status === 'running' || status === 'queued' || status === 'repairing') return 'running';
  if (status === 'failed') return 'needsAction';
  return 'closed';
}

/** Build Film task timeline items (Novel-style needsAction / running / closed). */
export function buildFilmTaskItems(input: {
  generationTasks: Array<Task & { created_at?: string; completed_at?: string; error_message?: string; error?: string }>;
  activities: Record<string, LongVideoProjectActivityItem[]>;
  projectStates: Record<string, LongVideoProjectState>;
  projectTitle: (projectId: string) => string;
  labels: {
    parseKind: string;
    blueprintReview: string;
    needBlueprint: string;
    reviewDone: string;
  };
  liveProgress?: Record<string, { progress?: number }>;
}): FilmTaskItem[] {
  const out: FilmTaskItem[] = [];

  for (const task of input.generationTasks) {
    const projectId = projectTaskOwnerId(task);
    const live = input.liveProgress?.[task.id];
    const status = task.status;
    out.push({
      id: `generation:${task.id}`,
      kind: 'generation',
      section: isLiveStatus(status) ? 'running' : 'closed',
      status,
      title: String(task.params?.title || task.params?.prompt || task.params?.model || task.kind),
      subtitle: String(task.params?.model || task.kind),
      summary: String(task.params?.prompt || task.params?.title || task.kind),
      projectId,
      projectTitle: input.projectTitle(projectId),
      time: task.completed_at || task.created_at || '',
      progress: live?.progress ?? task.progress,
      error: task.error_message || task.error,
      task,
    });
  }

  for (const [projectId, items] of Object.entries(input.activities)) {
    const groups = new Map<string, LongVideoProjectActivityItem[]>();
    for (const item of items) {
      if (!item.parse_run_id) continue;
      const rows = groups.get(item.parse_run_id) ?? [];
      rows.push(item);
      groups.set(item.parse_run_id, rows);
    }
    for (const [parseRunId, rows] of groups) {
      rows.sort((a, b) => String(b.created_at).localeCompare(String(a.created_at)));
      const latest = rows[0];
      const failed = rows.find((row) => row.event_type === 'parse_failed');
      const completed = rows.find((row) => row.event_type === 'parse_completed');
      const latestAt = Date.parse(String(latest.created_at || '')) || 0;
      const staleIncomplete = !failed && !completed && latestAt > 0 && (Date.now() - latestAt) > 3 * 60 * 1000;
      const status = failed ? 'failed' : completed ? 'completed' : staleIncomplete ? 'failed' : 'running';
      out.push({
        id: `parse:${projectId}:${parseRunId}`,
        kind: 'parse',
        section: status === 'running' ? 'running' : 'closed',
        status,
        title: `${input.labels.parseKind} · ${input.projectTitle(projectId)}`,
        subtitle: latest.summary || parseRunId,
        summary: latest.summary || parseRunId,
        projectId,
        projectTitle: input.projectTitle(projectId),
        time: latest.created_at,
        error: String(failed?.detail?.error ?? ''),
        parseRunId,
      });
    }
  }

  for (const [projectId, state] of Object.entries(input.projectStates)) {
    const pipe = state.script_pipeline;
    if (!pipe) continue;
    const section = reviewSectionOf(pipe);
    const pending = section === 'needsAction';
    out.push({
      id: `review:${projectId}:blueprint`,
      kind: 'review',
      section,
      status: pending
        ? (pipe.workflow.status === 'awaiting_review' || pipe.workflow.status === 'rejected'
          ? pipe.workflow.status
          : 'awaiting_review')
        : (pipe.workflow.status === 'completed' ? 'completed' : pipe.workflow.status || 'completed'),
      title: input.labels.blueprintReview,
      subtitle: input.projectTitle(projectId),
      summary: pending ? input.labels.needBlueprint : input.labels.reviewDone,
      projectId,
      projectTitle: input.projectTitle(projectId),
      time: pipe.stage_runs?.slice(-1)[0]?.finished_at
        || pipe.stage_runs?.slice(-1)[0]?.started_at
        || '',
      pipeline: pipe,
      projectState: state,
      error: pipe.workflow.error || '',
    });
  }

  return out.sort((a, b) => {
    if (a.section !== b.section) {
      const order = { needsAction: 0, running: 1, closed: 2 };
      return order[a.section] - order[b.section];
    }
    if (a.section === 'needsAction') return String(a.time).localeCompare(String(b.time));
    return String(b.time).localeCompare(String(a.time));
  });
}

export function filmTaskSections(items: FilmTaskItem[]) {
  return {
    needsAction: items.filter((item) => item.section === 'needsAction'),
    running: items.filter((item) => item.section === 'running'),
    closed: items.filter((item) => item.section === 'closed'),
  };
}

export function projectReferenceBinding(
  character?: LongVideoCharacter,
  lookId?: string,
): ProductionReferenceBinding | null {
  const assetId = character?.looks.find((look) => look.id === lookId)?.wardrobe_ref_asset_id?.trim();
  if (!character?.id || !lookId || !assetId) return null;
  return { entity_kind: 'character', entity_id: character.id, asset_id: assetId, asset_kind: 'image', role: 'look', note: lookId };
}

export function sceneReferenceBinding(
  scene?: LongVideoScene,
  lookId?: string,
): ProductionReferenceBinding | null {
  const assetId = scene?.looks.find((look) => look.id === lookId)?.reference_asset_id?.trim();
  if (!scene?.id || !lookId || !assetId) return null;
  return { entity_kind: 'location', entity_id: scene.id, asset_id: assetId, asset_kind: 'image', role: 'location', note: lookId };
}

export async function bindEpisodeLookReferences(
  episodeId: string,
  characters: LongVideoCharacter[],
  scenes: LongVideoScene[],
  pipe?: ScriptPipeline | null,
): Promise<void> {
  const castLooks = (pipe?.shot_list ?? []).flatMap((shot) => shot.cast_bindings ?? []);
  const locationLooks = [...new Set(
    (pipe?.shot_list ?? []).map((shot) => `${shot.location_id ?? ''}|${shot.location_look_id ?? ''}`),
  )].filter((key) => key !== '|');
  const bindings = [
    ...castLooks.map((row) => projectReferenceBinding(
      characters.find((ch) => ch.id === row.character_id), row.look_id,
    )),
    ...locationLooks.map((key) => {
      const [id, lookId] = key.split('|');
      return sceneReferenceBinding(scenes.find((scene) => scene.id === id), lookId);
    }),
  ].filter((binding): binding is ProductionReferenceBinding => Boolean(binding));
  // Production reference aggregates are episode-scoped decisions, separate from
  // the editable cast cache. Persist them before compiling a paid video job.
  await Promise.all(bindings.map((binding) => api.production.bindReference(episodeId, binding)));
}

export function applyShotsApprovalToProject(
  project: LongVideoProjectState,
  result: ScriptParsePipelineResult,
): LongVideoProjectState {
  return {
    ...project,
    script_pipeline: result.script_pipeline,
    episode_exit: result.script_pipeline.episode_exit ?? project.episode_exit,
    shots: Array.isArray(result.shots)
      ? mergeParsedShotsWithPrevious(project.shots ?? [], result.shots as LongVideoShotState[])
      : project.shots,
  };
}

export function projectTaskOwnerId(task: { params?: Record<string, unknown> }): string {
  const params = task.params ?? {};
  const metadata = (params.metadata ?? {}) as Record<string, unknown>;
  return String(
    metadata.long_video_project_id
      ?? metadata.owner_id
      ?? metadata.group_id
      ?? metadata.long_video_series_id
      ?? '',
  );
}
