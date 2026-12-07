/**
 * Run: npx tsx frontend/src/utils/longVideoImpact.unit.ts
 */
import { impactOverview } from './longVideoImpact';
import type { ImpactReport } from '../types';

function assert(cond: unknown, msg: string): asserts cond {
  if (!cond) throw new Error(msg);
}

const ref = { kind: 'story.lock', series_id: 'ser_1', artifact_id: 'lock_1', version: 'v1', hash: 'sha256:a' };

assert(impactOverview(null) === null, 'missing report → null');
assert(impactOverview(undefined) === null, 'undefined report → null');

const empty: ImpactReport = {
  production_id: 'prod_ep1', episode_id: 'ep1', from_lock_ref: ref, to_lock_ref: { ...ref, artifact_id: 'lock_2' },
  story_impact: 'none', scene_changes: null, rerun_scene_ids: null, reused_scene_ids: null,
  affected_shot_ids: null, invalidated_group_ids: null, reusable_group_ids: null,
  invalidated_take_ids: null, reusable_take_ids: null, stale_downstream: null, created_at: 't',
};
const emptyView = impactOverview(empty)!;
assert(emptyView.hasContent === false, 'nil slices must not create phantom content');
assert(emptyView.affectedShotIds.length === 0, 'null slice → empty list');
assert(emptyView.storyImpact === 'none', 'story impact preserved');

const report: ImpactReport = {
  ...empty,
  story_impact: 'scenes',
  scene_changes: [{ scene_id: 'S02', status: 'modified' }],
  rerun_scene_ids: ['S02', ''],
  reused_scene_ids: ['S01'],
  affected_shot_ids: ['sh_03', 'sh_04'],
  invalidated_group_ids: ['SG_S02_01'],
  reusable_group_ids: ['SG_S01_01'],
  invalidated_take_ids: ['take_9'],
  reusable_take_ids: ['take_1', 'take_2'],
  stale_downstream: ['episode_edl', 'render_manifest'],
};
const view = impactOverview(report)!;
assert(view.hasContent === true, 'affected ids create content');
assert(view.rerunSceneIds.join(',') === 'S02', 'blank ids dropped');
assert(view.affectedShotIds.length === 2, 'affected shots kept');
assert(view.invalidatedGroupIds[0] === 'SG_S02_01', 'invalidated group kept');
assert(view.reusableTakeIds.length === 2, 'reusable takes kept');
assert(view.staleDownstream.includes('episode_edl'), 'stale downstream kept');
assert(view.reusedSceneIds.join(',') === 'S01', 'reused scenes kept');

const reuseOnly = impactOverview({ ...empty, reusable_group_ids: ['SG_S01_01'] })!;
assert(reuseOnly.hasContent === true, 'reusable-only report still shows');

console.log('longVideoImpact.unit: ok');