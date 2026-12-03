/**
 * Impact report projection for the blueprint review dialog. The report is the
 * immutable diff between two locked script versions; nil Go slices arrive as
 * null and must never render as "undefined". Only rerun scenes incur LLM cost.
 */
import type { ImpactReport } from '../types';

export interface ImpactOverview {
  storyImpact: string;
  affectedShotIds: string[];
  invalidatedGroupIds: string[];
  invalidatedTakeIds: string[];
  reusableGroupIds: string[];
  reusableTakeIds: string[];
  staleDownstream: string[];
  rerunSceneIds: string[];
  reusedSceneIds: string[];
  /** True when any affected/reusable/stale id exists (section worth showing). */
  hasContent: boolean;
}

function idList(value: string[] | null | undefined): string[] {
  return (value ?? []).filter((id) => typeof id === 'string' && id.trim() !== '');
}

/** Normalize one impact report for display; null when there is nothing to show. */
export function impactOverview(report: ImpactReport | null | undefined): ImpactOverview | null {
  if (!report) return null;
  const overview: ImpactOverview = {
    storyImpact: report.story_impact || 'none',
    affectedShotIds: idList(report.affected_shot_ids),
    invalidatedGroupIds: idList(report.invalidated_group_ids),
    invalidatedTakeIds: idList(report.invalidated_take_ids),
    reusableGroupIds: idList(report.reusable_group_ids),
    reusableTakeIds: idList(report.reusable_take_ids),
    staleDownstream: idList(report.stale_downstream),
    rerunSceneIds: idList(report.rerun_scene_ids),
    reusedSceneIds: idList(report.reused_scene_ids),
    hasContent: false,
  };
  overview.hasContent = [
    overview.affectedShotIds,
    overview.invalidatedGroupIds,
    overview.invalidatedTakeIds,
    overview.reusableGroupIds,
    overview.reusableTakeIds,
    overview.staleDownstream,
    overview.rerunSceneIds,
  ].some((list) => list.length > 0);
  return overview;
}