import type { LongVideoChapterAnalysis, ScriptPipeline } from '@/types';

/** Sole runtime SoR for multi-stage parse. */
export function resolveScriptPipeline(
  project: { script_pipeline?: ScriptPipeline },
): ScriptPipeline | null {
  return project.script_pipeline ?? null;
}

export function pipelineFactsApproved(pipe: ScriptPipeline | null | undefined): boolean {
  return Boolean(pipe?.workflow?.facts_approved);
}

export function pipelineShotsApproved(pipe: ScriptPipeline | null | undefined): boolean {
  return Boolean(pipe?.workflow?.shots_approved);
}

export function pipelineHasBlockers(pipe: ScriptPipeline | null | undefined): boolean {
  const issues = [
    ...(pipe?.rule_findings ?? []),
    ...(pipe?.continuity_report?.issues ?? []),
    ...(pipe?.audit_report?.issues ?? []),
    ...(pipe?.story_review?.issues ?? []),
  ];
  return issues.some((i) => i.severity === 'blocker' && i.status !== 'resolved');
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
  const stage = pipe.workflow.stage || 'story_global';
  return stage;
}

const STAGE_ORDER: Record<string, number> = {
  source: 0, story_global: 1, story_scenes: 2, story_review: 3, story_repair: 4, gate1: 5,
  direction_scenes: 6, direction_review: 7, direction_repair: 8, gate2: 9, completed: 10,
};

export function pipelineStageRank(id: string): number {
  return STAGE_ORDER[id] ?? -1;
}

/** Stages that can be re-run via /rerun/:stage. */
export function isRerunnableStage(stage: string): boolean {
  return ['story_global', 'story_scenes', 'story_review', 'story_repair', 'direction_scenes', 'direction_review', 'direction_repair'].includes(stage);
}

/** Rerun of this stage clears facts_approved (backend invalidateDownstreamFrom). */
export function rerunClearsFactsApproval(stage: string): boolean {
  return ['story_global', 'story_scenes', 'story_review', 'story_repair', 'direction_scenes', 'direction_review', 'direction_repair'].includes(stage);
}

/** Rerun of this stage clears shots_approved. */
export function rerunClearsShotsApproval(stage: string): boolean {
  return ['direction_scenes', 'direction_review', 'direction_repair'].includes(stage);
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

/** Stages shown during parse progress (pre-gate1). */
export const PARSE_PROGRESS_STAGES = ['source', 'story_global', 'story_scenes', 'story_review'] as const;

const PIPE_STAGE_LABEL_KEYS: Record<string, string> = {
  source: 'video.longVideoPipeStageR0',
  story_global: 'video.longVideoPipeStageR1',
  story_scenes: 'video.longVideoPipeStageR2',
  story_review: 'video.longVideoPipeStageR4',
  story_repair: 'video.longVideoPipeStageRepair',
  gate1: 'video.longVideoPipeStageGate1',
  direction_scenes: 'video.longVideoPipeStageR5',
  direction_review: 'video.longVideoPipeStageR6',
  direction_repair: 'video.longVideoPipeStageRepair',
  gate2: 'video.longVideoPipeStageGate2',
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
