import type { LongVideoChapterAnalysis, ScriptPipeline } from '@/types';

/** Sole runtime SoR for multi-stage parse. */
export function resolveScriptPipeline(
  episode: { script_pipeline?: ScriptPipeline },
): ScriptPipeline | null {
  return episode.script_pipeline ?? null;
}

/** Single human approval: the backend completes the workflow only when the
 * production blueprint is approved (aggregate status `blueprint_approved`).
 * Never synthesize approval from the internal facts/shots lock fields. */
export function pipelineBlueprintApproved(pipe: ScriptPipeline | null | undefined): boolean {
  return pipe?.workflow?.status === 'completed';
}

/** The one human checkpoint: a full blueprint run parked for review. */
export function pipelineAwaitingBlueprint(pipe: ScriptPipeline | null | undefined): boolean {
  return pipe?.workflow?.awaiting_review === 'blueprint';
}

export function pipelineHasBlockers(pipe: ScriptPipeline | null | undefined): boolean {
  const issues = [
    ...(pipe?.rule_findings ?? []),
    ...(pipe?.continuity_report?.issues ?? []),
    ...(pipe?.audit_report?.issues ?? []),
    ...(pipe?.story_review?.issues ?? []),
  ];
  return issues.some((i) => i.severity === 'blocker' && i.status !== 'resolved' && i.status !== 'accepted');
}

/** Summary-only chapter_analysis fields derived from pipeline (no nested pipeline copy). */
export function chapterAnalysisFromPipeline(
  pipe: ScriptPipeline,
): LongVideoChapterAnalysis {
  const scene_beats = (pipe.scene_index ?? []).flatMap((sc, order) => {
    const art = pipe.scene_artifacts?.[sc.scene_id];
    const beats = art?.analysis?.beats;
    if (!beats?.length) {
      return [{
        order: order + 1,
        title: sc.heading,
        beat: sc.synopsis || sc.heading,
      }];
    }
    return beats.map((b, i) => ({
      order: order * 10 + i + 1,
      title: b.beat_type || sc.heading,
      beat: `${sc.location_text || sc.heading} — ${b.source_event}`,
    }));
  });
  return {
    synopsis: pipe.story_map?.logline || '',
    mood: pipe.story_map?.mood,
    style_anchor: pipe.story_map?.style_anchor,
    scene_beats,
    parse_run_id: pipe.parse_run_id,
    last_parse_at: new Date().toISOString(),
    parse_blocked: false,
  };
}

/** Next stage to resume after a failed/partial run. */
export function resumeStageFromPipeline(pipe: ScriptPipeline | null | undefined): string | null {
  if (!pipe?.workflow) return null;
  if (pipe.workflow.status !== 'failed' && !pipe.workflow.error) return null;
  const stage = pipe.workflow.stage || 'story_scenes';
  return stage;
}

const STAGE_ORDER: Record<string, number> = {
  source: 0, story_scenes: 1, story_review: 2, story_repair: 3,
  direction_scenes: 4, direction_review: 5, direction_repair: 6, blueprint: 7, completed: 8,
};

export function pipelineStageRank(id: string): number {
  return STAGE_ORDER[id] ?? -1;
}

/** Stages that can be re-run via /rerun/:stage. */
export function isRerunnableStage(stage: string): boolean {
  return ['story_scenes', 'story_review', 'story_repair', 'direction_scenes', 'direction_review', 'direction_repair'].includes(stage);
}

/** Any blueprint stage rerun revokes the single blueprint approval
 * (backend invalidateDownstreamFrom re-opens awaiting_review=blueprint). */
export function rerunClearsBlueprintApproval(stage: string): boolean {
  return isRerunnableStage(stage);
}

export function pipelineAuditFresh(pipe: ScriptPipeline | null | undefined): boolean {
  return Boolean(
    pipe?.audit_report?.source_version_id
    && pipe.audit_report.source_version_id === pipe.version_id,
  );
}

export function findingAutoRepairable(fieldPath?: string | null): boolean {
  return Boolean(fieldPath?.trim());
}

const PIPE_STAGE_LABEL_KEYS: Record<string, string> = {
  source: 'video.longVideoPipeStageR0',
  story_scenes: 'video.longVideoPipeStageR2',
  story_review: 'video.longVideoPipeStageR4',
  story_repair: 'video.longVideoPipeStageRepair',
  direction_scenes: 'video.longVideoPipeStageR5',
  direction_review: 'video.longVideoPipeStageR6',
  direction_repair: 'video.longVideoPipeStageRepair',
  blueprint: 'video.longVideoPipeStageBlueprint',
  completed: 'video.longVideoPipeStageDone',
};

/** i18n key for a current pipeline stage id. */
export function pipelineStageLabelKey(stage: string): string {
  const id = stage.trim().toLowerCase();
  return PIPE_STAGE_LABEL_KEYS[id] ?? '';
}

/** Short human label for a finding field_path — keep technical path as title/tooltip. */
export function findingFieldPathLabel(path: string | undefined | null): string {
  const p = path?.trim() || '';
  if (!p) return '';
  if (/visual_identity/i.test(p)) return 'visual_identity';
  if (/continuity_states/i.test(p)) return 'continuity_states';
  if (/breakdown\.elements/i.test(p) || /\/elements/i.test(p)) return 'breakdown.elements';
  if (/entity_registry\.characters/i.test(p)) return 'entity_registry.characters';
  if (/entity_registry\.scenes/i.test(p)) return 'entity_registry.scenes';
  const last = p.split('.').pop() || p;
  return last.length > 28 ? `${last.slice(0, 26)}…` : last;
}
