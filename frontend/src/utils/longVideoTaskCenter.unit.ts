import {
  applyFactsApprovalToProject,
  applyShotsApprovalToProject,
  buildFilmTaskItems,
  filmTaskSections,
  filmTaskReviewCounts,
  filmTaskReviewFindings,
  filmTaskShotReviewRows,
  projectTaskOwnerId,
} from './longVideoTaskCenter';
import { defaultLongVideoProject } from './longVideoProject';
import { defaultSeriesState } from './longVideoSeries';
import type { ScriptParsePipelineResult } from './api';
import type { ScriptPipeline, LongVideoCharacter, LongVideoScene, LongVideoShotState } from '@/types';

function assert(condition: unknown, message: string) {
  if (!condition) throw new Error(message);
}

const project = defaultLongVideoProject({ title: '第一集', chapter_analysis: { synopsis: '', scene_beats: [] } });
const pipeline: ScriptPipeline = {
  schema_version: '1.0',
  script_id: 'script_1',
  version_id: 'v1',
  source_hash: 'hash',
  story_map: { logline: '行者归乡' },
  workflow: { stage: 'gate1', status: 'awaiting_review', facts_approved: true, shots_approved: false, awaiting_review: 'facts' },
};
const result: ScriptParsePipelineResult = {
  script_pipeline: pipeline,
  characters: [{
    id: 'char_1', name: '行者', role: 'protagonist', default_look_id: 'look_1',
    looks: [{ id: 'look_1', label: '默认', body: '青衫' }],
  }],
  scenes: [{
    id: 'loc_1', name: '竹林', default_look_id: 'look_1',
    looks: [{ id: 'look_1', label: '雨', body: '雨中竹林' }],
  }],
  scene_beats: [{ order: 1, title: '归乡', beat: '行者回到竹林' }],
  style_anchor: '水墨',
  shots: [],
};
const facts = applyFactsApprovalToProject(project, null, result);
assert(facts.characters?.[0]?.name === '行者', 'facts roster persisted');
assert(facts.scenes?.[0]?.name === '竹林', 'scene roster persisted');
assert(facts.chapter_analysis?.scene_beats?.[0]?.beat === '行者回到竹林', 'chapter analysis persisted');
assert(facts.character_anchor?.includes('青衫'), 'character anchor rebuilt');

const oldEpisodeCharacter = { ...result.characters![0], id: 'char_luchen', name: '陆沉', episode_only: true } as LongVideoCharacter;
const oldEpisodeScene = { ...result.scenes![0], id: 'loc_command_center', name: '指挥中心', episode_only: true } as LongVideoScene;
const staleCache = defaultLongVideoProject({
  series_id: 'series_1',
  characters: [oldEpisodeCharacter],
  scenes: [oldEpisodeScene],
});
const attached = applyFactsApprovalToProject(staleCache, defaultSeriesState({
  characters: [{
    id: 'char_1', name: '行者', default_look_id: 'look_traveler',
    looks: [{ id: 'look_traveler', label: '默认', body: '蓑衣' }],
  }],
  scenes: [],
}), result);
assert(attached.cast?.some((member) => member.character_id === 'char_1'), `episode-only roster restored: ${JSON.stringify(attached.cast)}`);
assert(!attached.cast?.some((member) => member.character_id === 'char_traveler'), 'unrelated series character is not resurrected');
assert(!attached.scenes?.some((scene) => scene.id === 'loc_command_center'), 'unscoped scene cache is not duplicated before linking');

const shot: LongVideoShotState = {
  id: 'sh1', order: 0, visual_prompt: '行者入林', motion_prompt: '行者前行',
  segment_role: 'keyframe', start_frame_mode: 'keyframe',
};
const exit = { ending_summary: '行者留在竹林' };
const shots = applyShotsApprovalToProject(facts, {
  script_pipeline: { ...pipeline, episode_exit: exit },
  shots: [shot],
});
assert(shots.shots.length === 1 && shots.shots[0].id === 'sh1', 'shots merged');
assert(shots.episode_exit?.ending_summary === '行者留在竹林', 'episode exit persisted');
assert(projectTaskOwnerId({ params: { metadata: { long_video_project_id: 'lvp_1' } } }) === 'lvp_1', 'project metadata owner');
assert(projectTaskOwnerId({ params: { metadata: { owner_id: 'lvs_1' } } }) === 'lvs_1', 'series metadata owner');
const cleared = applyShotsApprovalToProject(facts, {
  script_pipeline: { ...pipeline, shot_list: [] },
  shots: [],
});
assert(cleared.shots.length === 0, 'authoritative empty shot projection clears a rejected storyboard');

const awaitingPipe: ScriptPipeline = {
  ...pipeline,
  workflow: { stage: 'gate1', status: 'awaiting_review', facts_approved: false, shots_approved: false, awaiting_review: 'facts' },
};
const items = buildFilmTaskItems({
  generationTasks: [{
    id: 't1', kind: 'video.create', status: 'running', progress: 0.2,
    params: { title: '镜头 1', model: 'demo', metadata: { long_video_project_id: 'ep1' } },
    created_at: '2026-01-02T00:00:00Z',
  }],
  activities: {
    ep1: [{
      id: 'a1', project_id: 'ep1', category: 'parse', event_type: 'parse_progress', summary: 'r1',
      created_at: '2026-01-01T00:00:00Z', parse_run_id: 'prun_1',
    }],
  },
  projectStates: {
    ep1: { ...defaultLongVideoProject({ title: '第一集' }), script_pipeline: awaitingPipe },
  },
  projectTitle: () => '第一集',
  labels: {
    parseKind: '剧本解析',
    factsReview: '事实审校',
    shotsReview: '分镜审校',
    runShots: '生成分镜',
    needFacts: '需确认事实',
    needShots: '需确认分镜',
    reviewDone: '已完成',
  },
});
const sections = filmTaskSections(items);
assert(sections.needsAction.some((i) => i.kind === 'review' && i.reviewGate === 'facts'), 'gate1 in needsAction');
assert(sections.running.some((i) => i.kind === 'generation' || i.kind === 'parse'), 'live work in running');
assert(sections.needsAction[0]?.section === 'needsAction', 'needsAction section tag');

const factsOkPipe: ScriptPipeline = {
  ...pipeline,
  workflow: { stage: 'gate1', status: 'completed', facts_approved: true, shots_approved: false, awaiting_review: '' },
  shot_list: [],
};
const readyItems = buildFilmTaskItems({
  generationTasks: [],
  activities: {},
  projectStates: {
    ep1: { ...defaultLongVideoProject({ title: '第一集' }), script_pipeline: factsOkPipe },
  },
  projectTitle: () => '第一集',
  labels: {
    parseKind: '剧本解析',
    factsReview: '事实审校',
    shotsReview: '分镜审校',
    runShots: '生成分镜',
    needFacts: '需确认事实',
    needShots: '需确认分镜',
    reviewDone: '已完成',
  },
});
assert(
  readyItems.some((i) => i.kind === 'review' && i.awaitingShotsRun && i.section === 'needsAction' && i.title === '生成分镜'),
  'facts approved without shots stays needsAction as run-shots CTA',
);

// Fresh gate1 park with leftover shot_list must still classify as facts, not stale shots.
const staleShotsPipe: ScriptPipeline = {
  ...pipeline,
  workflow: { stage: 'gate1', status: 'awaiting_review', facts_approved: false, shots_approved: false, awaiting_review: 'facts' },
  shot_list: [{ shot_id: 'old', scene_id: 'S01', duration_sec: 5 } as never],
};
const staleItems = buildFilmTaskItems({
  generationTasks: [],
  activities: {},
  projectStates: {
    ep1: { ...defaultLongVideoProject({ title: '第一集' }), script_pipeline: staleShotsPipe },
  },
  projectTitle: () => '第一集',
  labels: {
    parseKind: '剧本解析',
    factsReview: '事实审校',
    shotsReview: '分镜审校',
    runShots: '生成分镜',
    needFacts: '需确认事实',
    needShots: '需确认分镜',
    reviewDone: '已完成',
  },
});
assert(
  staleItems.some((i) => i.kind === 'review' && i.reviewGate === 'facts' && i.section === 'needsAction'),
  'gate1 awaiting facts wins over leftover shot_list',
);

const reviewPipe: ScriptPipeline = {
  ...awaitingPipe,
  entity_registry: {
    characters: [{ character_id: 'c1', name: '行者' }],
    locations: [{ location_id: 'l1', name: '竹林' }],
  },
  scene_index: [{
    scene_id: 'S01', heading: '竹林', synopsis: '归乡',
    source_start_line: 1, source_end_line: 2, source_hash: 'hash',
  }],
  rule_findings: [
    { finding_id: 'f1', source: 'rule', severity: 'blocker', action: 'fix_value', problem: '缺身份', needs_llm: false },
    { finding_id: 'f2', source: 'rule', severity: 'warning', action: 'fix_value', problem: '已解决', status: 'resolved', needs_llm: false },
  ],
  shot_list: [{ shot_id: 'sh1', scene_id: 'S01', duration_sec: 5, narrative_purpose: '归乡' }],
  generation_packages: [],
};
const reviewCounts = filmTaskReviewCounts(reviewPipe);
assert(reviewCounts.characters === 1 && reviewCounts.locations === 1 && reviewCounts.scenes === 1, 'entity counts');
assert(reviewCounts.blockers === 1 && reviewCounts.issues === 1, 'open findings and blockers counted');
assert(reviewCounts.shotIssues === 1 && reviewCounts.shots === 1, 'shot issues counted');
assert(filmTaskReviewFindings(reviewPipe)[0]?.id === 'f1', 'resolved findings omitted');
assert(filmTaskShotReviewRows(reviewPipe)[0]?.missingPack, 'missing generation package classified');

console.log('longVideoTaskCenter.unit: ok');
