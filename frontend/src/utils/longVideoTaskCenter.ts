import type {
  LongVideoCharacter,
  LongVideoEpisodeState,
  LongVideoProp,
  LongVideoScene,
  LongVideoShotState,
  Job,
  ScriptPipeline,
  ProductionEntityInput,
  ProductionReferenceBinding,
  ProductionReviewPacket,
} from '@/types';
import type { LongVideoEpisodeActivityItem, ScriptParsePipelineResult } from './api';
import { api } from './api';
import { identityFrontAssetId, mergeParsedShotsWithPrevious } from './longVideoEpisode';

export type FilmTaskKind = 'generation' | 'parse' | 'previz' | 'review';
/** `needsAction` only ever appears on confirmations rendered outside the task center. */
export type FilmTaskSection = 'running' | 'closed' | 'needsAction';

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
      if (finding.status === 'resolved' || finding.status === 'accepted') continue;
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
  const castNames = new Map(
    (pipe?.entity_registry?.characters ?? [])
      .filter((character) => character.character_id)
      .map((character) => [character.character_id, character.name]),
  );
  return (pipe?.shot_list ?? []).map((shot) => {
    const pack = packs.get(shot.shot_id);
    const emptyOk = /empty|establishing|空镜/i.test(
      `${shot.narrative_purpose || ''} ${shot.visual_action || ''} ${shot.basis || ''}`,
    );
    return {
      shotId: shot.shot_id,
      purpose: shot.narrative_purpose || shot.visual_action || shot.basis || '—',
      cast: (shot.cast_bindings ?? []).map((binding) => binding.name || castNames.get(binding.character_id) || binding.character_id).filter(Boolean).join('、')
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

export interface FilmTaskItem {
  id: string;
  kind: FilmTaskKind;
  section: FilmTaskSection;
  status: string;
  title: string;
  subtitle: string;
  summary: string;
  episodeId: string;
  episodeTitle: string;
  time: string;
  progress?: number;
  error?: string;
  job?: Job;
  parseRunId?: string;
  reviewPacket?: ProductionReviewPacket;
  pipeline?: ScriptPipeline;
  episodeState?: LongVideoEpisodeState;
}

function isLiveStatus(status: string): boolean {
  return status === 'running' || status === 'queued';
}

/**
 * Build the Task Center list from `film_jobs` only.
 *
 * Human decisions (blueprint review, take acceptance) intentionally live on the
 * series/episode pages, not here — see `longVideoConfirmations.ts`.
 */
export function buildFilmTaskItems(input: {
  jobs: Job[];
  episodeTitle: (episodeId: string) => string;
  liveProgress?: Record<string, number>;
}): FilmTaskItem[] {
  const out: FilmTaskItem[] = [];
  for (const job of input.jobs) {
    const episodeId = job.episode_id ?? '';
    const target = job.target ?? {};
    const request = job.request ?? {};
    const label = jobTitle(job, target, request);
    const live = input.liveProgress?.[job.id];
    out.push({
      id: `job:${job.id}`,
      kind: job.kind === 'parse' ? 'parse' : job.kind === 'previz' ? 'previz' : 'generation',
      section: isLiveStatus(job.status) ? 'running' : 'closed',
      status: job.status,
      title: label,
      subtitle: job.model_profile || job.kind,
      summary: job.error || label,
      episodeId,
      episodeTitle: job.episode_title || input.episodeTitle(episodeId),
      time: job.finished_at || job.started_at || job.created_at,
      progress: typeof live === 'number' ? live : job.progress,
      error: job.error || '',
      job,
      parseRunId: typeof job.result?.parse_run_id === 'string'
        ? job.result.parse_run_id
        : (typeof target.parse_run_id === 'string' ? target.parse_run_id : undefined),
    });
  }
  return out.sort((a, b) => {
    if (a.section !== b.section) {
      return a.section === 'running' ? -1 : 1;
    }
    if (a.section === 'running') return String(a.time).localeCompare(String(b.time));
    return String(b.time).localeCompare(String(a.time));
  });
}

function jobTitle(job: Job, target: Record<string, unknown>, request: Record<string, unknown>): string {
  const prompt = typeof request.prompt === 'string' ? request.prompt.trim() : '';
  if (prompt) return prompt.slice(0, 80);
  const entity = firstText(
    target.cast_character_id, target.scene_id, target.prop_id,
    target.long_video_shot_id, target.group_id,
  );
  const phase = job.phase || (typeof target.long_video_phase === 'string' ? target.long_video_phase : '');
  const parts = [job.kind, phase, entity].filter(Boolean);
  return parts.join(' · ') || job.id;
}

function firstText(...values: unknown[]): string {
  for (const value of values) {
    const text = String(value ?? '').trim();
    if (text && text !== '<nil>') return text;
  }
  return '';
}

export function filmTaskSections(items: FilmTaskItem[]) {
  return {
    running: items.filter((item) => item.section === 'running'),
    closed: items.filter((item) => item.section === 'closed'),
  };
}

export function episodeReferenceBinding(
  character?: LongVideoCharacter,
  lookId?: string,
): ProductionReferenceBinding | null {
  if (!character?.id || !lookId) return null;
  const look = character.looks.find((item) => item.id === lookId);
  // Prefer the bound wardrobe ref; otherwise use the identity front as the
  // character reference. An empty asset id is sent explicitly so a removed
  // wardrobe ref clears the previous production binding instead of keeping a
  // stale image from another look.
  const assetId = look?.wardrobe_ref_asset_id?.trim() || identityFrontAssetId(character) || '';
  return { entity_kind: 'character', entity_id: character.id, asset_id: assetId, asset_kind: 'image', role: 'look', note: lookId };
}

export function sceneReferenceBinding(
  scene?: LongVideoScene,
  lookId?: string,
): ProductionReferenceBinding | null {
  const look = scene?.looks.find((item) => item.id === lookId);
  if (!scene?.id || !lookId || !look) return null;
  return {
    entity_kind: 'location', entity_id: scene.id,
    asset_id: look.reference_asset_id?.trim() || undefined,
    asset_kind: 'image', role: 'location', note: lookId,
    name: scene.name.trim(), description: look.body.trim(),
  };
}

export function propReferenceBinding(
  prop?: LongVideoProp,
): ProductionReferenceBinding | null {
  if (!prop?.id) return null;
  return {
    entity_kind: 'prop', entity_id: prop.id,
    asset_id: prop.reference_asset_id?.trim() || undefined,
    asset_kind: 'image', role: 'entity',
    name: prop.name.trim(), description: prop.description?.trim() ?? '',
  };
}

export async function bindEpisodeLookReferences(
  episodeId: string,
  characters: LongVideoCharacter[],
  scenes: LongVideoScene[],
  pipe?: ScriptPipeline | null,
  props: LongVideoProp[] = [],
): Promise<void> {
  const castLooks = (pipe?.shot_list ?? []).flatMap((shot) => shot.cast_bindings ?? []);
  const locationLooks = [...new Set(
    (pipe?.shot_list ?? []).map((shot) => `${shot.location_id ?? ''}|${shot.location_look_id ?? ''}`),
  )].filter((key) => key !== '|');
  const propIds = new Set((pipe?.shot_list ?? []).flatMap((shot) => shot.prop_ids ?? []));
  // Character image bindings stay on the existing reference endpoint; only
  // scene/prop inputs use the optional-image contract.
  const bindings = [
    ...castLooks.map((row) => episodeReferenceBinding(
      characters.find((ch) => ch.id === row.character_id), row.look_id,
    )),
  ].filter((binding): binding is ProductionReferenceBinding => Boolean(binding));
  // Scene/prop descriptions and optional images are production inputs. They are
  // pushed in shot order, so the same entity is synced at most once per call.
  const syncedInputs = new Set<string>();
  const entityInputs: ProductionEntityInput[] = [];
  const pushInput = (input: ProductionEntityInput) => {
    const key = `${input.entity_kind}/${input.entity_id}/${input.look_id ?? ''}`;
    if (syncedInputs.has(key)) return;
    syncedInputs.add(key);
    entityInputs.push(input);
  };
  for (const key of locationLooks) {
    const [id, lookId] = key.split('|');
    const scene = scenes.find((item) => item.id === id);
    const look = scene?.looks.find((item) => item.id === lookId);
    if (!scene || !look) continue;
    pushInput({
      entity_kind: 'location', entity_id: id, look_id: lookId,
      name: scene.name.trim(), description: look.body.trim(),
      asset_id: look.reference_asset_id?.trim() || undefined,
    });
  }
  for (const prop of props) {
    if (!propIds.has(prop.id)) continue;
    pushInput({
      entity_kind: 'prop', entity_id: prop.id,
      name: prop.name.trim(), description: prop.description?.trim() ?? '',
      asset_id: prop.reference_asset_id?.trim() || undefined,
    });
  }
  // Empty asset_id intentionally switches a scene/prop back to text-only mode.
  // Artifact publication is file-backed; serialize bindings so concurrent
  // temp-file writes cannot race on the same collection directory.
  for (const binding of bindings) {
    await api.production.bindReference(episodeId, binding);
  }
  for (const input of entityInputs) {
    await api.production.bindEntityInput(episodeId, input);
  }
}

export function applyShotsApprovalToEpisode(
  episode: LongVideoEpisodeState,
  result: ScriptParsePipelineResult,
): LongVideoEpisodeState {
  return {
    ...episode,
    script_pipeline: result.script_pipeline,
    episode_exit: result.script_pipeline.episode_exit ?? episode.episode_exit,
    shots: Array.isArray(result.shots)
      ? mergeParsedShotsWithPrevious(episode.shots ?? [], result.shots as LongVideoShotState[])
      : episode.shots,
  };
}
