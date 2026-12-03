/**
 * Run: npx tsx frontend/src/utils/longVideoTimeline.unit.ts
 */
import {
  buildRenderManifest,
  buildTimelineFromShots,
  continuityBridgeFromPreviousEpisode,
  recomputeNeighborFrameDeps,
  recordGenerationAttempt,
} from './longVideoTimeline';
import type { LongVideoProjectState, LongVideoShotState } from '@/types';

function assert(cond: unknown, msg: string): asserts cond {
  if (!cond) throw new Error(msg);
}

const shot = (id: string, extra: Partial<LongVideoShotState> = {}): LongVideoShotState => ({
  id,
  order: 0,
  visual_prompt: 'v',
  motion_prompt: 'm',
  segment_role: 'keyframe',
  start_frame_mode: 'keyframe',
  ...extra,
});

const project: LongVideoProjectState = {
  version: 2,
  strategy: 'segmented_i2v',
  target_duration_sec: 30,
  keyframe_model: 'm',
  segment_video_model: 'v',
  segment_duration_sec: 5,
  overlap_frames: 0,
  chain_mode: 'last_frame',
  shots: [
    shot('s1', {
      segment_asset_id: 'seg1',
      end_frame_asset_id: 'end1',
      segment_takes: [
        {
          take_id: 't1',
          kind: 'segment',
          asset_id: 'seg1',
          created_at: '2026-01-01',
          selected: true,
        },
      ],
      selected_segment_take_id: 't1',
    }),
    shot('s2', {
      segment_asset_id: 'seg2',
      start_frame_mode: 'prev_segment_tail',
      chain_mode: 'last_frame',
      segment_takes: [
        {
          take_id: 't2',
          kind: 'segment',
          asset_id: 'seg2',
          created_at: '2026-01-01',
          selected: true,
        },
      ],
      selected_segment_take_id: 't2',
    }),
  ],
};

const tl = buildTimelineFromShots(project);
assert(tl.tracks[0]!.clips.length === 2, 'video clips from takes');
const withDeps = recomputeNeighborFrameDeps(project, tl);
assert(withDeps.shots[1]!.start_frame_asset_id === 'end1', 'neighbor tail bound');

const rm = buildRenderManifest({ project: withDeps, kind: 'final', locked: true });
assert(rm.locked === true, 'final locked');
assert(rm.shot_take_ids?.s1 === 't1', 'manifest records take');

const withAttempt = recordGenerationAttempt(withDeps, {
  kind: 'segment',
  shot_id: 's1',
  model_id: 'seedance',
  output_asset_id: 'seg1',
});
assert((withAttempt.generation_attempts ?? []).length === 1, 'attempt recorded');

const bridge = continuityBridgeFromPreviousEpisode(project);
assert(bridge.opening_from_prev === '', 'unapproved prompts are not treated as an ending summary');
assert(bridge.continuity_bridge === undefined, 'unapproved handoff must not leak to the next episode');
assert(!('script_text' in bridge), 'bridge must not copy script body');
const approved = continuityBridgeFromPreviousEpisode({
  ...project,
  project_id: 'ep1',
  script_pipeline: {
    workflow: { stage: 'completed', status: 'completed', facts_approved: true, shots_approved: true },
    schema_version: '1', script_id: 'ep1', version_id: 'v1', source_hash: 'hash',
    episode_exit: {
      source_version_id: 'v1',
      ending_summary: '苏把刀丢进江里',
      character_look_ids: { c1: 'look-b' },
      prop_holder_ids: { knife: 'c1' },
    },
  },
});
assert(approved.opening_from_prev === '苏把刀丢进江里', 'approved summary is inherited');
assert(approved.continuity_bridge?.previous_episode_id === 'ep1', 'source episode id is retained');
assert(approved.continuity_bridge?.exit_state.character_look_ids?.c1 === 'look-b', 'look binding is inherited');
assert(approved.continuity_bridge?.exit_state.prop_holder_ids?.knife === 'c1', 'prop holder is inherited');

console.log('longVideoTimeline.unit: ok');
