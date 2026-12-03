import type {
  LongVideoCharacter,
  LongVideoEditorTab,
  LongVideoProjectState,
  LongVideoScene,
  ScriptPipeline,
} from '@/types';
import {
  charactersMissingIdentityFront,
  looksMissingPortrait,
  looksMissingSceneReference,
} from './longVideoProject';

export type LongVideoWorkflowStatus =
  | 'pending'
  | 'running'
  | 'awaiting_review'
  | 'needs_attention'
  | 'ready'
  | 'blocked';

export interface LongVideoWorkflowStage {
  id: LongVideoEditorTab;
  status: LongVideoWorkflowStatus;
  completed: number;
  total: number;
  issueCount: number;
}

export interface LongVideoWorkflowModel {
  stages: LongVideoWorkflowStage[];
  readyCount: number;
  issueCount: number;
  nextStage: LongVideoEditorTab | null;
}

export interface LongVideoWorkflowInput {
  project: LongVideoProjectState | null;
  characters?: LongVideoCharacter[];
  scenes?: LongVideoScene[];
  running?: Partial<Record<LongVideoEditorTab, boolean>>;
  productionBlockerCount?: number;
  mediaGroups?: Array<{ approved: boolean; accepted_take_id?: string }>;
  delivery?: { timeline_hash?: string; render_dirty: boolean; final_review_invalid?: boolean };
}

const STAGE_IDS: LongVideoEditorTab[] = [
  'script',
  'cast',
  'scenes',
  'storyboard',
  'delivery',
];

export function pipelineOpenIssueCount(pipe: ScriptPipeline | null | undefined): number {
  if (!pipe) return 0;
  const open = (status?: string) => status !== 'resolved';
  return (pipe.rule_findings ?? []).filter((row) => open(row.status)).length
    + (pipe.continuity_report?.issues ?? []).filter((row) => open(row.status)).length
    + (pipe.audit_report?.issues ?? []).filter((row) => open(row.status)).length
    + (pipe.workflow.error ? 1 : 0);
}

function runningStatus(
  running: LongVideoWorkflowInput['running'],
  id: LongVideoEditorTab,
  fallback: LongVideoWorkflowStatus,
): LongVideoWorkflowStatus {
  return running?.[id] ? 'running' : fallback;
}

export function buildLongVideoWorkflow(input: LongVideoWorkflowInput): LongVideoWorkflowModel {
  const project = input.project;
  const characters = input.characters ?? [];
  const scenes = input.scenes ?? [];
  const shots = project?.shots ?? [];
  const pipe = project?.script_pipeline;
  const running = input.running;
  const blueprintApproved = Boolean(pipe?.workflow.shots_approved && pipe.workflow.facts_approved);
  const stale = pipe?.workflow.status === 'stale';

  const factsApproved = Boolean(pipe?.workflow.facts_approved);
  const shotsApproved = Boolean(pipe?.workflow.shots_approved);
  const scriptIssues = pipelineOpenIssueCount(pipe);
  let scriptStatus: LongVideoWorkflowStatus = 'pending';
  if (stale) scriptStatus = 'blocked';
  else if (pipe?.workflow.status === 'failed' || pipe?.workflow.error) scriptStatus = 'needs_attention';
  else if (pipe && !blueprintApproved) scriptStatus = 'awaiting_review';
  else if (blueprintApproved) scriptStatus = 'ready';
  const script: LongVideoWorkflowStage = {
    id: 'script',
    status: runningStatus(running, 'script', scriptStatus),
    completed: Number(blueprintApproved),
    total: 1,
    issueCount: scriptIssues,
  };

  const missingFront = charactersMissingIdentityFront(characters).length;
  const missingPortraits = looksMissingPortrait(characters).length;
  const castTotal = characters.length + characters.reduce((sum, row) => sum + row.looks.length, 0);
  const castIssues = missingFront + missingPortraits;
  const cast: LongVideoWorkflowStage = {
    id: 'cast',
    status: runningStatus(running, 'cast', !characters.length ? 'pending' : castIssues ? 'needs_attention' : 'ready'),
    completed: Math.max(0, castTotal - castIssues),
    total: castTotal,
    issueCount: castIssues,
  };

  const missingSceneRefs = looksMissingSceneReference(scenes).length;
  const sceneTotal = scenes.reduce((sum, row) => sum + row.looks.length, 0);
  const scenesStage: LongVideoWorkflowStage = {
    id: 'scenes',
    status: runningStatus(running, 'scenes', !scenes.length ? 'pending' : missingSceneRefs ? 'needs_attention' : 'ready'),
    completed: Math.max(0, sceneTotal - missingSceneRefs),
    total: sceneTotal,
    issueCount: missingSceneRefs,
  };

  const groups = input.mediaGroups;
  const approvedCount = groups?.filter((group) => group.approved && group.accepted_take_id).length
    ?? shots.reduce((count, shot) => count + Number(Boolean(shot.segment_asset_id)) + Number(Boolean(shot.keyframe_asset_id)), 0);
  const mediaTotal = groups?.length ?? shots.length * 2;
  const failedShots = shots.filter((shot) => shot.status === 'failed' || shot.error).length;
  let storyboardStatus: LongVideoWorkflowStatus = 'pending';
  if (failedShots) storyboardStatus = 'needs_attention';
  else if (shots.length && pipe && !shotsApproved) storyboardStatus = 'awaiting_review';
  else if (mediaTotal > 0 && approvedCount === mediaTotal && shotsApproved) storyboardStatus = 'ready';
  const storyboard: LongVideoWorkflowStage = {
    id: 'storyboard',
    status: runningStatus(running, 'storyboard', storyboardStatus),
    completed: approvedCount,
    total: mediaTotal,
    issueCount: Math.max(0, mediaTotal - approvedCount),
  };

  const blockerCount = input.productionBlockerCount ?? 0;
  const finalReady = Boolean(project?.final_asset_id) && (input.delivery == null
    ? true
    : Boolean(input.delivery.timeline_hash) && input.delivery.render_dirty === false && input.delivery.final_review_invalid === false);
  const delivery: LongVideoWorkflowStage = {
    id: 'delivery',
    status: runningStatus(running, 'delivery', finalReady ? 'ready' : blockerCount ? 'blocked' : 'pending'),
    completed: Number(finalReady),
    total: 1,
    issueCount: blockerCount,
  };

  const stages = [script, cast, scenesStage, storyboard, delivery];
  const byId = Object.fromEntries(stages.map((stage) => [stage.id, stage])) as Record<LongVideoEditorTab, LongVideoWorkflowStage>;
  let nextStage: LongVideoEditorTab | null = null;
  if (!blueprintApproved) nextStage = 'script';
  else if (cast.status !== 'ready') nextStage = 'cast';
  else if (scenesStage.status !== 'ready') nextStage = 'scenes';
  else if (storyboard.status !== 'ready') nextStage = 'storyboard';
  else if (!finalReady) nextStage = 'delivery';

  return {
    stages: STAGE_IDS.map((id) => byId[id]),
    readyCount: stages.filter((stage) => stage.status === 'ready').length,
    issueCount: stages.reduce((sum, stage) => sum + stage.issueCount, 0),
    nextStage,
  };
}
