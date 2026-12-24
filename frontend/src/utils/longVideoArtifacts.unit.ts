/** Run: npx tsx frontend/src/utils/longVideoArtifacts.unit.ts */
import {
  buildStoryProjection,
  dialogueSpeechKind,
  dialogueSpeechKindLabel,
  dialogueVisibilityLabel,
  formatSourceLines,
  storyIssueSourceLabel,
} from './longVideoArtifacts';
import type { ScriptPipeline } from '@/types';

function assert(condition: unknown, message: string): asserts condition {
  if (!condition) throw new Error(message);
}

const pipeline: ScriptPipeline = {
  schema_version: '3.0',
  script_id: 'script_1',
  version_id: 'v1',
  source_hash: 'source-hash',
  workflow: {
    stage: 'blueprint',
    status: 'awaiting_review',
    facts_approved: false,
    shots_approved: false,
    awaiting_review: 'blueprint',
  },
  story_map: {
    logline: '雨夜里，一把钥匙改变两个人的选择。',
    open_questions: ['陈屿是否认识屋主？'],
  },
  entity_registry: {
    characters: [{ character_id: 'char_lin', name: '林夏' }],
    locations: [{ location_id: 'loc_from_breakdown', name: '林夏公寓' }],
  },
  global_beats: [
    { beat_id: 'GB01', scene_id: 'S001', event: '林夏发现钥匙' },
    { beat_id: 'GB02', scene_id: 'S002', event: '陈屿发出警告', cause_ids: ['GB01'] },
  ],
  scene_index: [
    {
      scene_id: 'S001',
      heading: '内景 林夏公寓 夜',
      location_text: '林夏公寓',
      story_time: '夜',
      source_start_line: 1,
      source_end_line: 9,
      source_hash: 'scene-hash',
    },
    {
      scene_id: 'S002',
      heading: '外景 巷口 夜',
      location_text: '巷口',
      source_start_line: 10,
      source_end_line: 20,
      source_hash: 'scene-hash-2',
    },
  ],
  scene_artifacts: {
    S001: {
      scene_id: 'S001',
      breakdown: {
        artifact_id: 'breakdown_S001',
        scene_id: 'S001',
        story_time: '清晨',
        location_id: 'loc_from_breakdown',
        location_look_id: 'look_from_breakdown',
        cast_present: ['char_lin'],
        light: '左侧冷白窗光',
        cast_state: [{ character_id: 'char_lin', look_id: 'clk_lin', hand_props: ['prp_key'] }],
      },
      analysis: {
        artifact_id: 'analysis_S001',
        scene_id: 'S001',
        beats: [
          { beat_id: 'B01', source_event: '林夏停在门前', effect: '建立悬念', source_start_line: 2, source_end_line: 3 },
          { beat_id: 'B02', source_event: '林夏拾起钥匙', effect: '获得线索', source_start_line: 5 },
        ],
      },
    },
    S002: {
      scene_id: 'S002',
      analysis: {
        artifact_id: 'analysis_S002',
        scene_id: 'S002',
        beats: [{ beat_id: 'B03', source_event: '陈屿从雨中走近' }],
      },
    },
  },
  shot_list: [
    { shot_id: 'shot_1', scene_id: 'S001', source_beat_ids: ['B01'], dialogue_lines: [{ speaker_id: 'char_lin', text: '谁把它放在这里？', visibility: 'on_camera' }] },
    { shot_id: 'shot_2', scene_id: 'S001', source_beat_ids: ['B01', 'B02'], visual_action: '钥匙进入画面' },
    { shot_id: 'shot_3', scene_id: 'S001', source_beat_ids: ['unknown_beat'], visual_action: '门缝特写' },
    { shot_id: 'shot_4', scene_id: 'S002', source_beat_ids: [], visual_action: '雨中空镜' },
  ],
  story_review: {
    artifact_id: 'story_review_1',
    version_id: 'v1',
    reviewed: true,
    issues: [{ issue_id: 'story_issue_1', severity: 'major', status: 'open', field_path: 'story_map.logline', problem: '冲突不够明确', repair_instruction: '只依据原文澄清冲突' }],
  },
  rule_findings: [
    {
      finding_id: 'rule_1',
      source: 'rule',
      severity: 'blocker',
      status: 'open',
      action: 'fix_value',
      scene_id: 'S001',
      field_path: 'analysis.beats[1].source_end_line',
      problem: '缺少结束行',
      repair_instruction: '补充证据结束行',
      needs_llm: false,
    },
    {
      finding_id: 'rule_2',
      source: 'rule',
      severity: 'minor',
      status: 'resolved',
      action: 'fill_field',
      field_path: 'analysis.entry_state',
      problem: '入场状态缺失',
      needs_llm: false,
    },
  ],
  continuity_report: {
    artifact_id: 'continuity_1',
    scene_states: [
      {
        scene_id: 'S001',
        story_day: 'Day 1',
        story_time: '夜',
        location_id: 'loc_flat',
        location_look_id: 'look_rain',
        character_look_ids: { char_lin: 'look_coat' },
        character_states: { char_lin: '戒备' },
        prop_states: { prop_key: '在林夏手中' },
        prop_holder_ids: { prop_key: 'char_lin' },
      },
    ],
    issues: [
      { issue_id: 'cont_1', severity: 'minor', status: 'resolved', scene_id: 'S001', field_path: 'scene_states[0].story_time', problem: '时间不一致' },
    ],
  },
};

const story = buildStoryProjection(pipeline);
assert(story.scenes.length === 2, 'scene order follows scene_index');
assert(story.scenes[0].beats.length === 2, 'beats stay inside their scene');
assert(story.scenes[0].beats[0].shots.map((shot) => shot.shot_id).join(',') === 'shot_1,shot_2', 'source_beat_ids owns shot association');
assert(story.scenes[0].beats[1].shots.length === 1 && story.scenes[0].beats[1].shots[0].shot_id === 'shot_2', 'a multi-beat shot appears under each cited beat');
assert(story.linkedShotCount === 2, 'unique linked shot count does not double count multi-beat shots');
assert(story.orphanShots.map((shot) => shot.shot_id).join(',') === 'shot_3,shot_4', 'unknown and missing beat refs remain visible as orphans');
assert(story.scenes[0].unlinkedShots[0]?.shot_id === 'shot_3', 'same-scene orphan remains outside the story beats');
assert(story.scenes[1].unlinkedShots[0]?.shot_id === 'shot_4', 'unreferenced same-scene shot is retained');
assert(story.dialogues.length === 1 && story.dialogues[0].text === '谁把它放在这里？' && story.dialogues[0].shotId === 'shot_1' && story.dialogues[0].speakerName === '林夏' && story.dialogues[0].kind === 'dialogue', 'dialogue is projected from shot lines and missing kind is dialogue');
assert(story.issues.length === 0, 'legacy review records are not projected');
assert(story.issueSummary.total === 0 && story.issueSummary.open === 0, 'legacy findings stay out of the story summary');
assert(story.scenes[0].continuity?.story_time === '清晨', 'scene continuity time comes from the breakdown');
assert(story.scenes[0].continuity?.location_id === 'loc_from_breakdown', 'scene continuity location comes from the breakdown');
assert(story.scenes[0].continuity?.cast_present?.join(',') === 'char_lin', 'scene continuity cast comes from the breakdown');
assert(story.scenes[0].continuity?.light === '左侧冷白窗光', 'scene light comes from the breakdown');
assert(story.scenes[0].continuity?.cast_state?.[0].hand_props?.[0] === 'prp_key', 'carried props come from the breakdown');
assert(story.scenes[1].continuity === null, 'a scene without a breakdown has no continuity projection');

const artifactOnlyScene: ScriptPipeline = {
  ...pipeline,
  scene_index: undefined,
  scene_artifacts: { external_key: { scene_id: 'S009', analysis: { artifact_id: 'a9', scene_id: 'S009', beats: [] } } },
  shot_list: [],
  story_review: undefined,
  rule_findings: undefined,
  continuity_report: undefined,
};
assert(buildStoryProjection(artifactOnlyScene).scenes[0]?.sceneId === 'S009', 'artifact-only scenes are not dropped');
const empty = buildStoryProjection(null);
assert(empty.scenes.length === 0 && empty.issueSummary.total === 0 && empty.dialogues.length === 0, 'null input has honest empty projections');

assert(formatSourceLines(2, 5) === 'L2–L5', 'source range');
assert(formatSourceLines(4, 4) === 'L4', 'single source line');
assert(formatSourceLines(undefined, 8) === 'L8', 'one-sided line range');
assert(formatSourceLines() === '', 'missing source lines are not invented');
assert(dialogueVisibilityLabel('on_camera', 'zh') === '画内', 'on camera dialogue');
assert(dialogueVisibilityLabel('off_camera', 'en') === 'Off camera', 'off camera dialogue');
assert(dialogueVisibilityLabel('offscreen', 'en') === 'Offscreen', 'offscreen dialogue');
assert(dialogueSpeechKind(undefined) === 'dialogue', 'missing speech kind is dialogue');
assert(dialogueSpeechKindLabel('voiceover', 'zh') === '旁白', 'voiceover speech kind');
assert(dialogueVisibilityLabel('custom', 'zh') === 'custom', 'unknown values remain visible');

assert(storyIssueSourceLabel('rule_findings', 'en') === 'Rule findings', 'source labels');

console.log('longVideoArtifacts.unit: ok');
