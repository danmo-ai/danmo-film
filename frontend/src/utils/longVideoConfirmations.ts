import type { LongVideoEpisodeState } from '@/types';
import type { FilmTaskItem } from './longVideoTaskCenter';

/**
 * Human decision checkpoints.
 *
 * These are deliberately NOT jobs: a job is a machine execution with a server
 * reconciler. Approving a blueprint, accepting a take, or confirming spend is a
 * person's decision and lives next to the series/episode content it governs.
 */
export type ConfirmationKind = 'blueprint' | 'parse_failed';

export interface ConfirmationLabels {
  blueprintReview: string;
  needBlueprint: string;
  reviewFailed: string;
}

/** Episodes that are waiting for a human: blueprint review, rejection, or a failed parse. */
export function buildConfirmationItems(input: {
  episodeStates: Record<string, LongVideoEpisodeState>;
  episodeTitle: (episodeId: string) => string;
  labels: ConfirmationLabels;
}): FilmTaskItem[] {
  const out: FilmTaskItem[] = [];
  for (const [episodeId, state] of Object.entries(input.episodeStates)) {
    const pipe = state.script_pipeline;
    if (!pipe) continue;
    const workflow = pipe.workflow.status;
    const failed = workflow === 'failed';
    const pending = workflow === 'awaiting_review' || workflow === 'rejected';
    if (!failed && !pending) continue;
    const lastStage = pipe.stage_runs?.slice(-1)[0];
    out.push({
      id: `confirmation:${episodeId}:blueprint`,
      kind: 'review',
      section: 'needsAction',
      status: failed ? 'failed' : workflow,
      title: input.labels.blueprintReview,
      subtitle: input.episodeTitle(episodeId),
      summary: failed ? input.labels.reviewFailed : input.labels.needBlueprint,
      episodeId,
      episodeTitle: input.episodeTitle(episodeId),
      time: lastStage?.finished_at || lastStage?.started_at || '',
      pipeline: pipe,
      episodeState: state,
      error: pipe.workflow.error || '',
    });
  }
  return out;
}

export function confirmationKind(item: FilmTaskItem): ConfirmationKind {
  return item.status === 'failed' ? 'parse_failed' : 'blueprint';
}
