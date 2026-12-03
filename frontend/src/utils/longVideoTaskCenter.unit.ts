import {
  applyShotsApprovalToProject,
  buildFilmTaskItems,
  filmTaskSections,
  filmTaskReviewCounts,
  filmTaskReviewFindings,
  filmTaskShotReviewRows,
  projectTaskOwnerId,
} from './longVideoTaskCenter';
import { defaultLongVideoProject } from './longVideoProject';
import type { ScriptParsePipelineResult } from './api';
import type { ScriptPipeline, LongVideoShotState } from '@/types';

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
  workflow: { stage: 'blueprint', status: 'awaiting_review', facts_approved: false, shots_approved: false, awaiting_review: 'blueprint' },
};

const shot: LongVideoShotState = {
  id: 'sh1', order: 0, visual_prompt: '行者入林', motion_prompt: '行者前行',
  segment_role: 'keyframe', start_frame_mode: 'keyframe',
};
const exit = { ending_summary: '行者留在竹林' };
const shots = applyShotsApprovalToProject(project, {
  script_pipeline: { ...pipeline, episode_exit: exit },
  shots: [shot],
});
assert(shots.shots.length === 1 && shots.shots[0].id === 'sh1', 'shots merged');
assert(shots.episode_exit?.ending_summary === '行者留在竹林', 'episode exit persisted');
assert(projectTaskOwnerId({ params: { metadata: { long_video_project_id: 'lvp_1' } } }) === 'lvp_1', 'project metadata owner');
assert(projectTaskOwnerId({ params: { metadata: { owner_id: 'lvs_1' } } }) === 'lvs_1', 'series metadata owner');
const cleared = applyShotsApprovalToProject(project, {
  script_pipeline: { ...pipeline, shot_list: [] },
  shots: [],
});
assert(cleared.shots.length === 0, 'authoritative empty shot projection clears a rejected storyboard');

const labels = {
  parseKind: '剧本解析',
  blueprintReview: '制作蓝图确认',
  needBlueprint: '请先确认制作蓝图',
  reviewDone: '已完成',
};

const items = buildFilmTaskItems({
  generationTasks: [{
    id: 't1', kind: 'video.create', status: 'running', progress: 0.2,
    params: { title: '镜头 1', model: 'demo', metadata: { long_video_project_id: 'ep1' } },
    created_at: '2026-01-02T00:00:00Z',
  }],
  activities: {
    ep1: [{
      id: 'a1', project_id: 'ep1', category: 'parse', event_type: 'parse_progress', summary: 'story_scenes',
      created_at: '2026-01-01T00:00:00Z', parse_run_id: 'prun_1',
    }],
  },
  projectStates: {
    ep1: { ...defaultLongVideoProject({ title: '第一集' }), script_pipeline: pipeline },
  },
  projectTitle: () => '第一集',
  labels,
});
const sections = filmTaskSections(items);
assert(
  sections.needsAction.some((i) => i.kind === 'review' && i.title === '制作蓝图确认' && i.id === 'review:ep1:blueprint'),
  'awaiting blueprint is the single needsAction review',
);
assert(sections.running.some((i) => i.kind === 'generation' || i.kind === 'parse'), 'live work in running');
assert(sections.needsAction[0]?.section === 'needsAction', 'needsAction section tag');

// Approved blueprint (backend completes the workflow) → closed review.
const approvedPipe: ScriptPipeline = {
  ...pipeline,
  workflow: { stage: 'completed', status: 'completed', facts_approved: true, shots_approved: true, awaiting_review: '' },
  shot_list: [{ shot_id: 'sh1', scene_id: 'S01', duration_sec: 5 } as never],
};
const approvedItems = buildFilmTaskItems({
  generationTasks: [],
  activities: {},
  projectStates: {
    ep1: { ...defaultLongVideoProject({ title: '第一集' }), script_pipeline: approvedPipe },
  },
  projectTitle: () => '第一集',
  labels,
});
assert(
  approvedItems.some((i) => i.kind === 'review' && i.section === 'closed' && i.status === 'completed'),
  'completed workflow closes the blueprint review',
);

// A failed run stays needsAction so the author can resume.
const failedPipe: ScriptPipeline = {
  ...pipeline,
  workflow: { stage: 'story_review', status: 'failed', facts_approved: false, shots_approved: false, awaiting_review: '', error: 'boom' },
};
const failedItems = buildFilmTaskItems({
  generationTasks: [],
  activities: {},
  projectStates: {
    ep1: { ...defaultLongVideoProject({ title: '第一集' }), script_pipeline: failedPipe },
  },
  projectTitle: () => '第一集',
  labels,
});
assert(
  failedItems.some((i) => i.kind === 'review' && i.section === 'needsAction' && i.error === 'boom'),
  'failed blueprint run stays needsAction with its error',
);

const reviewPipe: ScriptPipeline = {
  ...pipeline,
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