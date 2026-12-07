import { buildLongVideoWorkflow } from './longVideoWorkflow';
import { defaultLongVideoEpisode } from './longVideoEpisode';
import type {
  LongVideoCharacter,
  LongVideoScene,
  LongVideoShotState,
  ScriptPipeline,
} from '@/types';

function assert(condition: unknown, message: string) {
  if (!condition) throw new Error(message);
}

const character: LongVideoCharacter = {
  id: 'char_1',
  name: '林夏',
  default_look_id: 'look_1',
  identity_sheet: { master_angle: 'front', views: [{ angle: 'front', asset_id: 'fas_front' }] },
  looks: [{ id: 'look_1', label: '默认', body: '雨衣', wardrobe_ref_asset_id: 'fas_look' }],
};
const scene: LongVideoScene = {
  id: 'loc_1',
  name: '公寓',
  default_look_id: 'look_1',
  looks: [{ id: 'look_1', label: '夜', body: '雨天', reference_asset_id: 'fas_scene' }],
};
const shot: LongVideoShotState = {
  id: 'sh1',
  order: 0,
  visual_prompt: '林夏进门',
  motion_prompt: '林夏回身关门',
  segment_role: 'keyframe',
  start_frame_mode: 'keyframe',
  keyframe_asset_id: 'fas_keyframe',
  segment_asset_id: 'fas_segment',
  status: 'segment_ready',
};
const pipeline: ScriptPipeline = {
  schema_version: '1.0',
  script_id: 'script_1',
  version_id: 'v1',
  source_hash: 'hash',
  workflow: {
    stage: 'blueprint',
    status: 'awaiting_review',
    facts_approved: false,
    shots_approved: false,
    awaiting_review: 'blueprint',
  },
};

const base = defaultLongVideoEpisode({ keyframe_model: '', segment_video_model: '' });
let model = buildLongVideoWorkflow({ episode: base });
assert(model.nextStage === 'script', 'script is first');
assert(model.stages.length === 5, 'production settings is not a workflow stage');

base.keyframe_model = 'image-model';
base.segment_video_model = 'video-model';
model = buildLongVideoWorkflow({ episode: base });
assert(model.nextStage === 'script', 'script follows settings');

base.chapter_analysis = { synopsis: '故事', scene_beats: [{ order: 1, beat: '开场' }, { order: 2, beat: '承接' }] };
model = buildLongVideoWorkflow({ episode: base, characters: [character], scenes: [scene] });
assert(model.stages[0].status === 'pending', 'chapter summary without pipeline is not approval');
assert(model.stages[1].status === 'ready' && model.stages[2].status === 'ready', 'asset readiness counts identity and references');
assert(model.nextStage === 'script', 'pipeline approval gates production');

base.script_pipeline = pipeline;
model = buildLongVideoWorkflow({ episode: base, characters: [character], scenes: [scene] });
assert(model.stages[0].status === 'awaiting_review', 'blueprint awaits review');
assert(model.nextStage === 'script', 'unapproved blueprint blocks production');

// Shots exist but the single blueprint is still unapproved → storyboard awaits
// review and nextStage stays on script (no separate shot gate).
base.shots = [shot];
model = buildLongVideoWorkflow({ episode: base, characters: [character], scenes: [scene] });
assert(model.stages[3].status === 'awaiting_review', 'storyboard review state is explicit');
assert(model.stages[3].completed === 2 && model.stages[3].total === 2, 'media counts are independent from approval');
assert(model.nextStage === 'script', 'blueprint approval still gates production');

// Approve the one blueprint → backend completes the workflow.
pipeline.workflow.status = 'completed';
pipeline.workflow.stage = 'completed';
pipeline.workflow.awaiting_review = '';
model = buildLongVideoWorkflow({ episode: base, characters: [character], scenes: [scene] });
assert(model.stages[0].status === 'ready', 'approved blueprint marks script ready');
assert(model.stages[3].status === 'ready', 'approved and generated storyboard is ready');
assert(model.nextStage === 'delivery', 'delivery follows storyboard');
model = buildLongVideoWorkflow({ episode: base, characters: [character], scenes: [scene], running: { storyboard: true } });
assert(model.stages[3].status === 'running', 'running state wins over ready state');

base.final_asset_id = 'fas_final';
model = buildLongVideoWorkflow({ episode: base, characters: [character], scenes: [scene] });
assert(model.nextStage === null && model.readyCount === 5, 'legacy summaries retain final asset compatibility');
model = buildLongVideoWorkflow({
  episode: base, characters: [character], scenes: [scene],
  delivery: { timeline_hash: 'sha', render_status: 'rendered', render_dirty: false },
});
assert(model.stages[4].status === 'awaiting_review' && model.nextStage === 'delivery', 'a render is not final approval');
model = buildLongVideoWorkflow({
  episode: base, characters: [character], scenes: [scene],
  delivery: { timeline_hash: 'sha', render_status: 'rendered', render_dirty: true },
});
assert(model.stages[4].status === 'stale', 'an edited render is stale');
model = buildLongVideoWorkflow({
  episode: base, characters: [character], scenes: [scene],
  delivery: { timeline_hash: 'sha', render_status: 'rendered', render_dirty: false, final_review_invalid: false, final_review_ref: { hash: 'approved' } },
});
assert(model.nextStage === null && model.readyCount === 5, 'a matching explicit final review completes delivery');

base.shots = [{ ...shot, status: 'failed', error: 'provider failed', segment_asset_id: undefined }];
model = buildLongVideoWorkflow({ episode: base, characters: [character], scenes: [scene] });
assert(model.stages[3].status === 'needs_attention', 'failed shot needs attention');
assert(model.stages[3].issueCount > 0, 'failed shot contributes issue count');

// A stale blueprint is surfaced as stale (not silently blocked).
pipeline.workflow.status = 'stale';
model = buildLongVideoWorkflow({ episode: base, characters: [character], scenes: [scene] });
assert(model.stages[0].status === 'stale', 'stale blueprint is surfaced as stale');

console.log('longVideoWorkflow.unit: ok');

// Scene reference images are optional: an environment description alone keeps
// the stage ready, while a look with no text still needs attention.
model = buildLongVideoWorkflow({
  episode: base, characters: [character],
  scenes: [{ ...scene, looks: [{ id: 'look_1', label: '夜', body: '雨天' }] }],
});
assert(model.stages[2].status === 'ready', 'a described scene needs no reference image');
model = buildLongVideoWorkflow({
  episode: base, characters: [character],
  scenes: [{ ...scene, looks: [{ id: 'look_1', label: '夜', body: '  ' }] }],
});
assert(model.stages[2].status === 'needs_attention', 'a scene with no environment text needs attention');
