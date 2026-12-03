/**
 * Run: npx tsx frontend/src/utils/scriptPipeline.unit.ts
 */
import {
  chapterAnalysisFromPipeline,
  findingAutoRepairable,
  findingFieldPathLabel,
  pipelineAuditFresh,
  pipelineAwaitingBlueprint,
  pipelineBlueprintApproved,
  pipelineHasBlockers,
  pipelineStageLabelKey,
  resolveScriptPipeline,
  resumeStageFromPipeline,
  rerunClearsBlueprintApproval,
} from './scriptPipeline';
import type { ScriptPipeline } from '@/types';

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg);
}

const base: ScriptPipeline = {
  schema_version: '3.0',
  script_id: 'script_1',
  version_id: 'ver_1',
  source_hash: 'abc',
  workflow: {
    stage: 'blueprint',
    status: 'awaiting_review',
    facts_approved: false,
    shots_approved: false,
    awaiting_review: 'blueprint',
  },
  scene_index: [
    {
      scene_id: 'S001',
      heading: '内景 林夏公寓 夜',
      source_start_line: 1,
      source_end_line: 10,
      source_hash: 'h1',
      location_text: '林夏公寓',
    },
  ],
  story_map: { logline: '钥匙滑落的警告之夜', mood: '悬疑' },
  scene_artifacts: {
    S001: {
      scene_id: 'S001',
      analysis: {
        artifact_id: 'a',
        scene_id: 'S001',
        beats: [
          { beat_id: 'S001_B01', source_event: '暴雨与绷带', beat_type: '状态建立' },
          { beat_id: 'S001_B02', source_event: '陈屿警告', beat_type: '信息释放' },
        ],
      },
    },
  },
  audit_report: {
    artifact_id: 'aud',
    issues: [{ issue_id: '1', severity: 'blocker', problem: 'x', status: 'open' }],
  },
};

assert(!pipelineBlueprintApproved(base), 'blueprint not approved while awaiting review');
assert(pipelineAwaitingBlueprint(base), 'single blueprint checkpoint is open');
assert(pipelineHasBlockers(base), 'has blockers');
assert(resolveScriptPipeline({ script_pipeline: base })?.script_id === 'script_1', 'resolve');

const ca = chapterAnalysisFromPipeline(base);
assert(ca.synopsis.includes('钥匙'), 'synopsis from logline');
assert(ca.scene_beats.length === 2, 'beats flattened');
assert(!(ca as { script_pipeline?: unknown }).script_pipeline, 'no nested pipeline copy');

base.workflow.status = 'completed';
base.workflow.stage = 'completed';
base.workflow.awaiting_review = '';
assert(pipelineBlueprintApproved(base), 'completed workflow means blueprint approved');
assert(!pipelineAwaitingBlueprint(base), 'approved blueprint is no longer awaiting review');

assert(resumeStageFromPipeline(base) == null, 'no resume when ok');
base.workflow.status = 'failed';
base.workflow.error = 'boom';
base.workflow.stage = 'story_review';
assert(resumeStageFromPipeline(base) === 'story_review', 'resume from failed stage');
assert(rerunClearsBlueprintApproval('story_scenes'), 'story_scenes rerun revokes blueprint');
assert(rerunClearsBlueprintApproval('story_review'), 'story_review rerun revokes blueprint');
assert(rerunClearsBlueprintApproval('direction_scenes'), 'direction_scenes rerun revokes blueprint');
assert(rerunClearsBlueprintApproval('direction_review'), 'direction_review rerun revokes blueprint');
assert(!rerunClearsBlueprintApproval('blueprint'), 'blueprint checkpoint is not a rerunnable stage');
assert(!pipelineAuditFresh(base), 'missing audit version is stale');
base.audit_report!.source_version_id = 'old';
assert(!pipelineAuditFresh(base), 'old audit version is stale');
base.audit_report!.source_version_id = base.version_id;
assert(pipelineAuditFresh(base), 'current audit version is fresh');
assert(findingAutoRepairable('breakdown.elements'), 'path ok');
assert(!findingAutoRepairable(''), 'empty path not auto');
assert(pipelineStageLabelKey('story_review') === 'video.longVideoPipeStageR4', 'story_review pipe key');
assert(pipelineStageLabelKey('blueprint') === 'video.longVideoPipeStageBlueprint', 'blueprint pipe key');
assert(pipelineStageLabelKey('gate1') === '', 'removed gate stage has no label');
assert(pipelineStageLabelKey('beat_plan') === '', 'legacy phase has no i18n fallback');
assert(findingFieldPathLabel('entity_registry.characters[0].visual_identity') === 'visual_identity', 'path short');
assert(findingFieldPathLabel('breakdown.elements') === 'breakdown.elements', 'elements path');

console.log('scriptPipeline.unit: ok');
