import {
  applyShotsApprovalToEpisode,
  buildFilmTaskItems,
  filmTaskSections,
  filmTaskReviewCounts,
  filmTaskReviewFindings,
  filmTaskShotReviewRows,
} from './longVideoTaskCenter';
import { buildConfirmationItems, confirmationKind } from './longVideoConfirmations';
import { defaultLongVideoEpisode } from './longVideoEpisode';
import type { ScriptParsePipelineResult } from './api';
import type { Job, ScriptPipeline, LongVideoShotState } from '@/types';

function assert(condition: unknown, message: string) {
  if (!condition) throw new Error(message);
}

const episode = defaultLongVideoEpisode({ title: '第一集', chapter_analysis: { synopsis: '', scene_beats: [] } });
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
const shots = applyShotsApprovalToEpisode(episode, {
  script_pipeline: { ...pipeline, episode_exit: exit },
  shots: [shot],
});
assert(shots.shots.length === 1 && shots.shots[0].id === 'sh1', 'shots merged');
assert(shots.episode_exit?.ending_summary === '行者留在竹林', 'episode exit persisted');
const cleared = applyShotsApprovalToEpisode(episode, {
  script_pipeline: { ...pipeline, shot_list: [] },
  shots: [],
});
assert(cleared.shots.length === 0, 'authoritative empty shot projection clears a rejected storyboard');

const jobs: Job[] = [
  {
    id: 'job_1', kind: 'image', phase: 'keyframe', status: 'running', progress: 0.2, attempt: 1,
    episode_id: 'ep1', request: { prompt: '行者入林' }, target: { long_video_shot_id: 'sh1' },
    created_at: '2026-01-02T00:00:00Z', updated_at: '2026-01-02T00:00:00Z',
  },
  {
    id: 'job_2', kind: 'video_group', phase: 'segment', status: 'completed', attempt: 1,
    episode_id: 'ep1', group_id: 'grp_1', target: { group_id: 'grp_1' },
    created_at: '2026-01-01T00:00:00Z', finished_at: '2026-01-01T00:05:00Z', updated_at: '2026-01-01T00:05:00Z',
  },
];

const items = buildFilmTaskItems({ jobs, episodeTitle: () => '第一集' });
const sections = filmTaskSections(items);
assert(sections.running.length === 1 && sections.running[0].id === 'job:job_1', 'live job in running');
assert(sections.running[0].title === '行者入林', 'prompt becomes the job title');
assert(sections.closed.length === 1 && sections.closed[0].id === 'job:job_2', 'terminal job in closed');

// Human decisions are confirmations, not jobs.
const labels = {
  blueprintReview: '制作蓝图确认',
  needBlueprint: '请先确认制作蓝图',
  reviewFailed: '解析失败',
};
const confirmations = buildConfirmationItems({
  episodeStates: {
    ep1: { ...defaultLongVideoEpisode({ title: '第一集' }), script_pipeline: pipeline },
  },
  episodeTitle: () => '第一集',
  labels,
});
assert(
  confirmations.some((i) => i.kind === 'review' && i.title === '制作蓝图确认' && i.id === 'confirmation:ep1:blueprint'),
  'awaiting blueprint is a confirmation',
);
assert(confirmations[0]?.section === 'needsAction', 'confirmations render in needsAction');

// A completed workflow is no longer a confirmation.
const approvedPipe: ScriptPipeline = {
  ...pipeline,
  workflow: { stage: 'completed', status: 'completed', facts_approved: true, shots_approved: true, awaiting_review: '' },
};
assert(
  buildConfirmationItems({
    episodeStates: { ep1: { ...defaultLongVideoEpisode({ title: '第一集' }), script_pipeline: approvedPipe } },
    episodeTitle: () => '第一集',
    labels,
  }).length === 0,
  'completed workflow needs no human action',
);

// A failed run stays needsAction so the author can resume.
const failedPipe: ScriptPipeline = {
  ...pipeline,
  workflow: { stage: 'story_review', status: 'failed', facts_approved: false, shots_approved: false, awaiting_review: '', error: 'boom' },
};
const failedConfirmations = buildConfirmationItems({
  episodeStates: { ep1: { ...defaultLongVideoEpisode({ title: '第一集' }), script_pipeline: failedPipe } },
  episodeTitle: () => '第一集',
  labels,
});
assert(
  failedConfirmations.some((i) => i.section === 'needsAction' && i.error === 'boom' && confirmationKind(i) === 'parse_failed'),
  'failed parse stays needsAction with its error',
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