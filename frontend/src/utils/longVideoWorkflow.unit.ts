import { buildLongVideoWorkflow } from './longVideoWorkflow';
import { defaultLongVideoProject } from './longVideoProject';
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
    stage: 'gate1',
    status: 'awaiting_review',
    facts_approved: false,
    shots_approved: false,
    awaiting_review: 'facts',
  },
};

const base = defaultLongVideoProject({ keyframe_model: '', segment_video_model: '' });
let model = buildLongVideoWorkflow({ project: base });
assert(model.nextStage === 'script', 'script is first');
assert(model.stages.length === 5, 'production settings is not a workflow stage');

base.keyframe_model = 'image-model';
base.segment_video_model = 'video-model';
model = buildLongVideoWorkflow({ project: base });
assert(model.nextStage === 'script', 'script follows settings');

base.chapter_analysis = { synopsis: '故事', scene_beats: [{ order: 1, beat: '开场' }, { order: 2, beat: '承接' }] };
model = buildLongVideoWorkflow({ project: base, characters: [character], scenes: [scene] });
assert(model.stages[0].status === 'pending', 'chapter summary without pipeline is not approval');
assert(model.stages[1].status === 'ready' && model.stages[2].status === 'ready', 'asset readiness counts identity and references');
assert(model.nextStage === 'script', 'pipeline approval gates production');

base.script_pipeline = pipeline;
model = buildLongVideoWorkflow({ project: base, characters: [character], scenes: [scene] });
assert(model.stages[0].status === 'awaiting_review', 'facts gate awaits review');
assert(model.nextStage === 'script', 'facts gate blocks production');

pipeline.workflow.facts_approved = true;
pipeline.workflow.stage = 'gate2';
pipeline.workflow.awaiting_review = 'shots';
base.shots = [shot];
model = buildLongVideoWorkflow({ project: base, characters: [character], scenes: [scene] });
assert(model.nextStage === 'storyboard', 'shot gate still needs approval');
assert(model.stages[3].status === 'awaiting_review', 'shot review state is explicit');
assert(model.stages[3].completed === 2 && model.stages[3].total === 2, 'media counts are independent from approval');

pipeline.workflow.shots_approved = true;
model = buildLongVideoWorkflow({ project: base, characters: [character], scenes: [scene] });
assert(model.stages[3].status === 'ready', 'approved and generated storyboard is ready');
assert(model.nextStage === 'delivery', 'delivery follows storyboard');
model = buildLongVideoWorkflow({ project: base, characters: [character], scenes: [scene], running: { storyboard: true } });
assert(model.stages[3].status === 'running', 'running state wins over ready state');

base.final_asset_id = 'fas_final';
model = buildLongVideoWorkflow({ project: base, characters: [character], scenes: [scene] });
assert(model.nextStage === null && model.readyCount === 5, 'final asset completes all five stages');

base.shots = [{ ...shot, status: 'failed', error: 'provider failed', segment_asset_id: undefined }];
model = buildLongVideoWorkflow({ project: base, characters: [character], scenes: [scene] });
assert(model.stages[3].status === 'needs_attention', 'failed shot needs attention');
assert(model.stages[3].issueCount > 0, 'failed shot contributes issue count');

console.log('longVideoWorkflow.unit: ok');
