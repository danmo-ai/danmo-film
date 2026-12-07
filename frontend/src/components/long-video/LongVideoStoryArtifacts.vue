<template>
  <section class="lv-story-artifacts lv-section" :aria-label="$tt('video.longVideoArtifactsTitle')">
    <header class="lv-story-artifacts__header">
      <div class="lv-story-artifacts__heading">
        <p>{{ copy('流程：剧本规范化 → 故事包 → 导演镜头表 → 导演执行包 → 确认制作方案；镜头组不属于故事层级。', 'Flow: script normalization → story bundle → shot list → direction bundle → approval; ShotGroups are not story hierarchy.') }}</p>
      </div>
      <dl v-if="pipeline" class="lv-story-artifacts__totals" aria-label="Story artifact totals">
        <div><dt>{{ copy('场', 'Scenes') }}</dt><dd>{{ story.scenes.length }}</dd></div>
        <div><dt>{{ $tt('video.longVideoArtifactsBeats') }}</dt><dd>{{ beatCount }}</dd></div>
        <div><dt>{{ $tt('video.longVideoArtifactsDialogueOccurrences') }}</dt><dd>{{ story.dialogues.length }}</dd></div>
        <div><dt>{{ copy('待处理问题', 'Open issues') }}</dt><dd>{{ story.issueSummary.open }}</dd></div>
      </dl>
    </header>

    <div class="lv-story-artifacts__tabs" role="tablist" :aria-label="$tt('video.longVideoArtifactsSectionStory')">
      <button
        v-for="tab in tabs"
        :id="`lv-story-tab-${tab.id}`"
        :key="tab.id"
        type="button"
        role="tab"
        :aria-selected="activeTab === tab.id"
        :aria-controls="`lv-story-panel-${tab.id}`"
        :tabindex="activeTab === tab.id ? 0 : -1"
        :class="{ 'is-active': activeTab === tab.id }"
        @click="activeTab = tab.id"
        @keydown.left.prevent="moveTab(-1)"
        @keydown.right.prevent="moveTab(1)"
      >
        {{ tab.label }}
        <span v-if="tab.count != null">{{ tab.count }}</span>
      </button>
    </div>

    <div v-if="!pipeline" class="lv-story-artifacts__empty lv-story-artifacts__empty--page">
      <strong>{{ copy('尚无故事产物', 'No story artifacts yet') }}</strong>
      <p>{{ copy('完成剧本解析后，这里会显示真实的场、节拍、台词与审校记录。', 'Story scenes, beats, dialogue and review records appear here after script parsing.') }}</p>
    </div>

    <div
      v-else
      :id="`lv-story-panel-${activeTab}`"
      class="lv-story-artifacts__panel"
      role="tabpanel"
      :aria-labelledby="`lv-story-tab-${activeTab}`"
    >
      <!-- Episode overview: global story facts only. -->
      <div v-if="activeTab === 'overview'" class="lv-story-artifacts__overview">
        <div class="lv-story-artifacts__summary-grid">
          <article class="lv-story-card lv-story-card--lead">
            <span class="lv-story-card__label">{{ $tt('video.longVideoArtifactsLogline') }}</span>
            <p v-if="pipeline.story_map?.logline">{{ pipeline.story_map.logline }}</p>
            <p v-else class="lv-story-artifacts__muted">{{ copy('暂未生成一句话梗概。', 'No logline has been generated.') }}</p>
          </article>
          <article class="lv-story-card lv-story-card--lead">
            <span class="lv-story-card__label">{{ $tt('video.longVideoArtifactsConflict') }}</span>
            <p v-if="pipeline.story_map?.core_conflict">{{ pipeline.story_map.core_conflict }}</p>
            <p v-else class="lv-story-artifacts__muted">{{ copy('暂未记录核心冲突。', 'No core conflict has been recorded.') }}</p>
          </article>
        </div>

        <section class="lv-story-section">
          <header class="lv-story-section__head">
            <h3>{{ $tt('video.longVideoArtifactsGlobalBeats') }}</h3>
            <span>{{ pipeline.global_beats?.length ?? 0 }}</span>
          </header>
          <p v-if="!pipeline.global_beats?.length" class="lv-story-artifacts__empty">
            {{ copy('暂无全局事件；不会用场节拍或镜头组补造。', 'No global beats. Scene beats or ShotGroups are not substituted.') }}
          </p>
          <ol v-else class="lv-global-beats">
            <li v-for="beat in pipeline.global_beats" :key="beat.beat_id">
              <span class="lv-story-artifacts__id">{{ beat.beat_id }}</span>
              <div><p>{{ beat.event || copy('事件文本为空', 'Event text is empty') }}</p><small>{{ beat.scene_id || copy('未关联场', 'No scene') }}</small></div>
              <span v-if="beat.cause_ids?.length" class="lv-story-artifacts__causes">
                {{ $tt('video.longVideoArtifactsBeatCause') }} · {{ beat.cause_ids.join(' → ') }}
              </span>
            </li>
          </ol>
        </section>

        <div class="lv-story-artifacts__summary-grid">
          <section class="lv-story-section">
            <header class="lv-story-section__head"><h3>{{ $tt('video.longVideoArtifactsHypotheses') }}</h3><span>{{ story.hypothesisCount }}</span></header>
            <p v-if="!pipeline.story_map?.hypotheses?.length" class="lv-story-artifacts__empty">{{ copy('暂无推断假设。', 'No hypotheses recorded.') }}</p>
            <ul v-else class="lv-story-list"><li v-for="(item, index) in pipeline.story_map.hypotheses" :key="`${index}-${item}`">{{ item }}</li></ul>
          </section>
          <section class="lv-story-section">
            <header class="lv-story-section__head"><h3>{{ $tt('video.longVideoArtifactsOpenQuestions') }}</h3><span>{{ story.openQuestionCount }}</span></header>
            <p v-if="!pipeline.story_map?.open_questions?.length" class="lv-story-artifacts__empty">{{ copy('暂无待确认问题。', 'No open questions recorded.') }}</p>
            <ul v-else class="lv-story-list"><li v-for="(item, index) in pipeline.story_map.open_questions" :key="`${index}-${item}`">{{ item }}</li></ul>
          </section>
        </div>
      </div>

      <!-- Scene → beat → shot. There is intentionally no ShotGroup column. -->
      <div v-else-if="activeTab === 'scenes'" class="lv-story-scenes">
        <nav v-if="story.scenes.length" class="lv-story-scenes__rail" :aria-label="copy('场列表', 'Scene list')">
          <button
            v-for="(scene, index) in story.scenes"
            :key="scene.sceneId"
            type="button"
            :class="{ 'is-active': scene.sceneId === activeSceneId }"
            :aria-pressed="scene.sceneId === activeSceneId"
            @click="selectScene(scene.sceneId)"
          >
            <span class="lv-story-scenes__number">{{ String(index + 1).padStart(2, '0') }}</span>
            <span class="lv-story-scenes__scene-copy"><strong>{{ scene.heading }}</strong><small>{{ scene.sceneId }}<template v-if="scene.scene"> · {{ formatSourceLines(scene.scene.source_start_line, scene.scene.source_end_line) }}</template></small></span>
            <span class="lv-story-scenes__beat-count">{{ scene.beats.length }}</span>
          </button>
        </nav>
        <p v-else class="lv-story-artifacts__empty lv-story-artifacts__empty--page">{{ copy('暂无场索引或场故事产物。', 'No scene index or scene story artifacts.') }}</p>

        <div v-if="activeScene" class="lv-story-scenes__detail">
          <header class="lv-story-scene-head">
            <div><span class="lv-story-artifacts__id">{{ activeScene.sceneId }}</span><h3>{{ activeScene.heading }}</h3></div>
            <div v-if="activeScene.scene" class="lv-story-scene-head__meta">
              <span v-if="activeScene.scene.int_ext">{{ activeScene.scene.int_ext }}</span>
              <span v-if="activeScene.scene.location_text">{{ activeScene.scene.location_text }}</span>
              <span v-if="activeScene.scene.story_time">{{ activeScene.scene.story_time }}</span>
              <span v-if="formatSourceLines(activeScene.scene.source_start_line, activeScene.scene.source_end_line)">{{ formatSourceLines(activeScene.scene.source_start_line, activeScene.scene.source_end_line) }}</span>
            </div>
            <p v-if="activeScene.scene?.synopsis">{{ activeScene.scene.synopsis }}</p>
          </header>

          <p v-if="!activeScene.beats.length" class="lv-story-artifacts__empty">{{ copy('该场尚未生成节拍。', 'No beats have been generated for this scene.') }}</p>
          <div v-else class="lv-story-beats">
            <article v-for="(entry, beatIndex) in activeScene.beats" :key="entry.beat.beat_id" class="lv-story-beat">
              <div class="lv-story-beat__rail"><span>{{ String(beatIndex + 1).padStart(2, '0') }}</span><i /></div>
              <div class="lv-story-beat__body">
                <header><span class="lv-story-artifacts__id">{{ entry.beat.beat_id }}</span><span v-if="entry.beat.beat_type">{{ entry.beat.beat_type }}</span><span v-if="entry.beat.interpretive">{{ copy('解释性', 'Interpretive') }}</span></header>
                <dl class="lv-story-beat__facts">
                  <div><dt>{{ $tt('video.longVideoArtifactsBeatEvent') }} · source_event</dt><dd>{{ entry.beat.source_event || copy('未记录', 'Not recorded') }}</dd></div>
                  <div><dt>{{ copy('效果', 'Effect') }} · effect</dt><dd>{{ entry.beat.effect || copy('未记录', 'Not recorded') }}</dd></div>
                </dl>
                <p class="lv-story-beat__source">{{ copy('原文行', 'Source') }} · {{ formatSourceLines(entry.beat.source_start_line, entry.beat.source_end_line) || copy('未记录', 'Not recorded') }}</p>
                <div class="lv-story-beat__shots">
                  <span class="lv-story-card__label">{{ copy('关联镜头', 'Related shots') }} · {{ entry.shots.length }}</span>
                  <p v-if="!entry.shots.length" class="lv-story-artifacts__muted">{{ copy('没有镜头引用此节拍。', 'No shot references this beat.') }}</p>
                  <div v-else class="lv-story-shot-links">
                    <button v-for="shot in entry.shots" :key="shot.shot_id" type="button" :title="copy('打开镜头', 'Open shot')" @click="emit('open-shot', shot.shot_id)">
                      <span class="lv-story-artifacts__id">{{ shot.shot_id }}</span>
                      <span>{{ [shot.shot_size, shot.camera_angle].filter(Boolean).join(' · ') }}</span>
                      <strong>{{ shot.visual_action || shot.narrative_purpose || copy('镜头内容未记录', 'Shot content not recorded') }}</strong>
                      <span aria-hidden="true">↗</span>
                    </button>
                  </div>
                </div>
              </div>
            </article>
          </div>

          <section v-if="activeScene.unlinkedShots.length" class="lv-story-unlinked">
            <h4>{{ copy('本场未关联到已知节拍的镜头', 'Shots in this scene without a known beat link') }}</h4>
            <p>{{ copy('保留显示用于排查，不归入任何故事节拍。', 'Shown for diagnosis; these shots are not assigned to a story beat.') }}</p>
            <button v-for="shot in activeScene.unlinkedShots" :key="shot.shot_id" type="button" @click="emit('open-shot', shot.shot_id)">{{ shot.shot_id }} ↗</button>
          </section>
        </div>
      </div>

      <!-- Verbatim dialogue occurrences and evidence. -->
      <div v-else-if="activeTab === 'dialogue'" class="lv-story-dialogue">
        <header class="lv-story-section__head"><div><h3>{{ $tt('video.longVideoArtifactsDialogueOccurrences') }}</h3><p>{{ copy('逐字展示 occurrence 文本，不从镜头对白反向拼接。', 'Verbatim occurrence text; dialogue is not reconstructed from shots.') }}</p></div><span>{{ story.dialogues.length }}</span></header>
        <p v-if="!story.dialogues.length" class="lv-story-artifacts__empty lv-story-artifacts__empty--page">{{ copy('暂无台词 occurrence。无台词场景不会被填入示例文本。', 'No dialogue occurrences. Empty scenes are never filled with sample text.') }}</p>
        <div v-else class="lv-story-dialogue__groups">
          <section v-for="group in dialogueGroups" :key="group.sceneId" class="lv-story-dialogue__scene">
            <button type="button" class="lv-story-dialogue__scene-head" @click="openScene(group.sceneId)"><span>{{ group.sceneHeading }}</span><small>{{ group.sceneId }} · {{ group.rows.length }}</small></button>
            <article v-for="row in group.rows" :key="row.occurrence.occurrence_id" class="lv-dialogue-row">
              <header><span class="lv-story-artifacts__id">{{ row.occurrence.occurrence_id }}</span><strong>{{ speakerName(row.occurrence) }}</strong><span class="lv-story-chip">{{ dialogueVisibilityLabel(row.occurrence.visibility, uiLocale) }}</span></header>
              <blockquote>{{ row.occurrence.text }}</blockquote>
              <p v-if="row.occurrence.parenthetical" class="lv-dialogue-row__cue">{{ row.occurrence.parenthetical }}</p>
              <dl class="lv-dialogue-row__evidence">
                <div><dt>speaker_id</dt><dd>{{ row.occurrence.speaker_id || copy('未解析', 'Unresolved') }}</dd></div>
                <div><dt>resolution_status</dt><dd>{{ row.occurrence.resolution_status || copy('未记录', 'Not recorded') }}</dd></div>
                <div><dt>{{ copy('证据行', 'Evidence lines') }}</dt><dd>{{ formatSourceLines(row.occurrence.evidence?.source_start_line, row.occurrence.evidence?.source_end_line) || copy('未记录', 'Not recorded') }}</dd></div>
              </dl>
              <p class="lv-dialogue-row__quote"><span>evidence</span>{{ row.occurrence.evidence?.quote || copy('未提供原文证据引文。', 'No source evidence quote provided.') }}</p>
            </article>
          </section>
        </div>
      </div>

      <!-- Continuity state per scene. -->
      <div v-else-if="activeTab === 'continuity'" class="lv-story-continuity">
        <header class="lv-story-section__head"><div><h3>{{ $tt('video.longVideoArtifactsContinuity') }}</h3><p>{{ copy('逐场展示连续性状态；空缺字段保持未记录。', 'Continuity state by scene; missing fields remain unrecorded.') }}</p></div><span>{{ continuityRows.length }}</span></header>
        <p v-if="!continuityRows.length" class="lv-story-artifacts__empty lv-story-artifacts__empty--page">{{ copy('暂无逐场连续性状态。', 'No scene continuity states have been recorded.') }}</p>
        <div v-else class="lv-continuity-list">
          <article v-for="row in continuityRows" :key="row.sceneId" class="lv-continuity-card">
            <header><div><span class="lv-story-artifacts__id">{{ row.sceneId }}</span><h3>{{ row.heading }}</h3></div><button type="button" @click="openScene(row.sceneId)">{{ copy('查看场与节拍', 'View scene & beats') }} ↗</button></header>
            <p v-if="!row.state" class="lv-story-artifacts__empty">{{ copy('该场暂无 continuity_report.scene_states 记录。', 'This scene has no continuity_report.scene_states record.') }}</p>
            <template v-else>
              <dl class="lv-continuity-card__location">
                <div><dt>{{ copy('场景', 'Scene') }}</dt><dd>{{ locationLabel(row) }}</dd></div>
                <div><dt>{{ $tt('video.longVideoArtifactsStoryTime') }}</dt><dd>{{ storyTimeLabel(row) }}</dd></div>
                <div><dt>{{ copy('场景装扮', 'Scene look') }}</dt><dd>{{ row.state.location_look_id || copy('未记录', 'Not recorded') }}</dd></div>
              </dl>
              <div class="lv-continuity-card__states">
                <section><h4>{{ copy('人物 look', 'Character looks') }}</h4><RecordRows :record="row.state.character_look_ids" :empty="copy('未记录人物 look。', 'No character looks recorded.')" /></section>
                <section><h4>{{ copy('人物状态', 'Character states') }}</h4><RecordRows :record="row.state.character_states" :empty="copy('未记录人物状态。', 'No character states recorded.')" /></section>
                <section><h4>{{ $tt('video.longVideoArtifactsProps') }}</h4><RecordRows :record="propRows(row.state)" :empty="copy('未记录道具状态或持有人。', 'No prop state or holder recorded.')" /></section>
              </div>
              <p v-if="row.state.entry_notes || row.state.exit_notes" class="lv-continuity-card__notes"><span v-if="row.state.entry_notes">{{ copy('入场', 'Entry') }} · {{ row.state.entry_notes }}</span><span v-if="row.state.exit_notes">{{ copy('出场', 'Exit') }} · {{ row.state.exit_notes }}</span></p>
            </template>
          </article>
        </div>
      </div>

      <!-- Story review, deterministic rules and continuity findings. -->
      <div v-else class="lv-story-review">
        <ol class="lv-review-flow" :aria-label="copy('审校流程', 'Review flow')">
          <li v-for="(step, index) in reviewFlowSteps" :key="step.id" :class="{ 'is-done': step.done, 'is-current': step.current }">
            <span class="lv-review-flow__index">{{ index + 1 }}</span>
            <span class="lv-review-flow__copy"><strong>{{ step.label }}</strong><small>{{ step.hint }}</small></span>
          </li>
        </ol>
        <header class="lv-story-review__summary">
          <div><h3>{{ copy('审校记录', 'Review records') }}</h3><p>{{ copy('按来源列出 story_review、rule_findings 与 continuity issues，不用旧 Gate 推断状态。', 'Story review, rule findings and continuity issues; states are never inferred from legacy gates.') }}</p></div>
          <dl><div><dt>{{ copy('全部', 'Total') }}</dt><dd>{{ story.issueSummary.total }}</dd></div><div><dt>{{ reviewStage === 'confirm' ? copy('待确认', 'Awaiting confirm') : copy('待处理', 'Open') }}</dt><dd>{{ story.issueSummary.open }}</dd></div><div><dt>{{ copy('已解决', 'Resolved') }}</dt><dd>{{ story.issueSummary.resolved }}</dd></div><div><dt>{{ copy('已确认', 'Confirmed') }}</dt><dd>{{ story.issueSummary.accepted }}</dd></div></dl>
        </header>
        <div class="lv-story-review__filters" role="group" :aria-label="copy('按来源筛选', 'Filter by source')">
          <button type="button" :class="{ 'is-active': reviewFilter === 'all' }" @click="reviewFilter = 'all'">{{ copy('全部来源', 'All sources') }} · {{ story.issues.length }}</button>
          <button v-for="source in storyIssueSources" :key="source" type="button" :class="{ 'is-active': reviewFilter === source }" @click="reviewFilter = source">{{ storyIssueSourceLabel(source, uiLocale) }} · {{ story.issueSummary.bySource[source] }}</button>
        </div>
        <p v-if="!story.issues.length" class="lv-story-artifacts__empty lv-story-artifacts__empty--page">{{ copy('暂无审校问题。这仅表示记录为空，不推断审批状态。', 'No review findings. This does not imply an approval state.') }}</p>
        <p v-else-if="!filteredIssues.length" class="lv-story-artifacts__empty lv-story-artifacts__empty--page">{{ copy('该来源暂无记录。', 'No findings for this source.') }}</p>
        <div v-else class="lv-finding-list">
          <article v-for="issue in filteredIssues" :key="`${issue.source}-${issue.id}`" class="lv-finding-card" :class="`is-${issue.severity || 'unspecified'}`">
            <header><div><span class="lv-story-chip">{{ storyIssueSourceLabel(issue.source, uiLocale) }}</span><span v-if="issue.severity" class="lv-story-chip lv-story-chip--severity">{{ issue.severity }}</span><span class="lv-story-artifacts__id">{{ issue.id }}</span></div><strong>{{ copy('状态', 'Status') }} · {{ findingStatusLabel(issue.status) }}</strong></header>
            <p class="lv-finding-card__problem">{{ issue.problem || copy('问题描述为空', 'Problem description is empty') }}</p>
            <dl><div><dt>field_path</dt><dd><code>{{ issue.fieldPath || copy('未记录', 'Not recorded') }}</code></dd></div><div v-if="issue.sceneId"><dt>scene_id</dt><dd>{{ issue.sceneId }}</dd></div><div v-if="issue.artifactId"><dt>artifact_id</dt><dd>{{ issue.artifactId }}</dd></div><div v-if="issue.action"><dt>action</dt><dd>{{ issue.action }}</dd></div></dl>
            <section><span>repair_instruction</span><p>{{ issue.repairInstruction || copy('未提供修复说明。', 'No repair instruction provided.') }}</p></section>
            <blockquote v-if="issue.evidenceQuote">{{ issue.evidenceQuote }}</blockquote>
            <small v-if="formatSourceLines(issue.sourceStartLine, issue.sourceEndLine)">{{ formatSourceLines(issue.sourceStartLine, issue.sourceEndLine) }}</small>
          </article>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, defineComponent, h, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { PropType } from 'vue';
import type { ScriptDialogueOccurrence, ScriptContinuityState, ScriptPipeline } from '@/types';
import { pipelineBlueprintApproved } from '@/utils/scriptPipeline';
import {
  buildStoryProjection,
  dialogueVisibilityLabel,
  formatSourceLines,
  storyIssueSourceLabel,
  storyIssueSources,
  type StoryIssueSource,
} from '@/utils/longVideoArtifacts';

const props = withDefaults(defineProps<{
  pipeline: ScriptPipeline | null;
  selectedSceneId?: string | null;
}>(), { selectedSceneId: null });

const emit = defineEmits<{
  (e: 'select-scene', sceneId: string): void;
  (e: 'open-shot', shotId: string): void;
  (e: 'open-artifact'): void;
}>();

const { t: $tt, locale } = useI18n();
const uiLocale = computed(() => (locale.value.startsWith('zh') ? 'zh' : 'en'));
const copy = (zh: string, en: string) => (uiLocale.value === 'zh' ? zh : en);
const activeTab = ref<'overview' | 'scenes' | 'dialogue' | 'continuity' | 'review'>('overview');
const localSceneId = ref('');
const reviewFilter = ref<'all' | StoryIssueSource>('all');
const story = computed(() => buildStoryProjection(props.pipeline));
const reviewStage = computed<'draft' | 'review' | 'repair' | 'confirm' | 'done'>(() => {
  const pipe = props.pipeline;
  if (!pipe) return 'draft';
  if (pipelineBlueprintApproved(pipe)) return 'done';
  if (pipe.workflow?.status === 'repairing') return 'repair';
  const stage = String(pipe.workflow?.stage || '');
  if (pipe.workflow?.status === 'awaiting_review' || stage === 'blueprint') return 'confirm';
  if (stage === 'story_review' || stage === 'direction_review') return 'review';
  return 'draft';
});
const reviewFlowSteps = computed(() => {
  const order = ['draft', 'review', 'repair', 'confirm'] as const;
  const current = reviewStage.value === 'done' ? order.length : order.indexOf(reviewStage.value);
  return [
    { id: 'draft', label: copy('草稿', 'Draft'), hint: copy('自动解析', 'Automatic') },
    { id: 'review', label: copy('审校', 'Review'), hint: copy('自动检查', 'Automatic') },
    { id: 'repair', label: copy('修复', 'Repair'), hint: copy('自动修复', 'Automatic') },
    { id: 'confirm', label: copy('确认', 'Confirm'), hint: copy('人工确认', 'Human') },
  ].map((step, index) => ({ ...step, done: index < current, current: index === current }));
});
const beatCount = computed(() => story.value.scenes.reduce((count, scene) => count + scene.beats.length, 0));
const tabs = computed(() => [
  { id: 'overview' as const, label: copy('整集概览', 'Episode overview'), count: null },
  { id: 'scenes' as const, label: copy('场与节拍', 'Scenes & beats'), count: story.value.scenes.length },
  { id: 'dialogue' as const, label: copy('台词', 'Dialogue'), count: story.value.dialogues.length },
  { id: 'continuity' as const, label: copy('连续性', 'Continuity'), count: story.value.scenes.filter((scene) => scene.continuity).length },
  { id: 'review' as const, label: copy('审校记录', 'Review records'), count: story.value.issueSummary.total },
]);
const activeSceneId = computed(() => {
  if (props.selectedSceneId && story.value.scenes.some((scene) => scene.sceneId === props.selectedSceneId)) return props.selectedSceneId;
  if (localSceneId.value && story.value.scenes.some((scene) => scene.sceneId === localSceneId.value)) return localSceneId.value;
  return story.value.scenes[0]?.sceneId ?? '';
});
const activeScene = computed(() => story.value.scenes.find((scene) => scene.sceneId === activeSceneId.value) ?? null);
const filteredIssues = computed(() => reviewFilter.value === 'all' ? story.value.issues : story.value.issues.filter((issue) => issue.source === reviewFilter.value));
const dialogueGroups = computed(() => story.value.scenes.map((scene) => ({
  sceneId: scene.sceneId,
  sceneHeading: scene.heading,
  rows: story.value.dialogues.filter((row) => row.sceneId === scene.sceneId),
})).filter((group) => group.rows.length));
const continuityRows = computed(() => story.value.scenes.map((scene) => ({ sceneId: scene.sceneId, heading: scene.heading, state: scene.continuity, scene: scene.scene })));

watch(() => props.selectedSceneId, (sceneId) => { if (sceneId) localSceneId.value = sceneId; }, { immediate: true });

function selectScene(sceneId: string) {
  localSceneId.value = sceneId;
  emit('select-scene', sceneId);
}
function openScene(sceneId: string) {
  selectScene(sceneId);
  activeTab.value = 'scenes';
}
function moveTab(direction: number) {
  const index = tabs.value.findIndex((tab) => tab.id === activeTab.value);
  const next = tabs.value[(index + direction + tabs.value.length) % tabs.value.length];
  if (next) {
    activeTab.value = next.id;
    requestAnimationFrame(() => document.getElementById(`lv-story-tab-${next.id}`)?.focus());
  }
}
function findingStatusLabel(status?: string) {
  switch (status) {
    case 'open': return reviewStage.value === 'confirm' ? copy('待确认', 'Awaiting confirmation') : copy('待处理', 'Open');
    case 'resolved': return copy('已解决', 'Resolved');
    case 'accepted': return copy('已确认', 'Confirmed');
    case '': case undefined: return copy('未记录', 'Not recorded');
    default: return status;
  }
}
function speakerName(occurrence: ScriptDialogueOccurrence) {
  return occurrence.speaker_name || occurrence.speaker_id || copy('说话人未解析', 'Unresolved speaker');
}
function locationLabel(row: { state: ScriptContinuityState | null; scene: { location_text?: string } | null }) {
  const locationId = row.state?.location_id;
  return [row.scene?.location_text, locationId].filter((value, index, values) => value && values.indexOf(value) === index).join(' · ') || copy('未记录', 'Not recorded');
}
function storyTimeLabel(row: { state: ScriptContinuityState | null; scene: { story_time?: string } | null }) {
  return [row.state?.story_day, row.state?.story_time || row.scene?.story_time].filter(Boolean).join(' · ') || copy('未记录', 'Not recorded');
}
function propRows(state: ScriptContinuityState): Record<string, string> {
  const keys = new Set([...Object.keys(state.prop_states ?? {}), ...Object.keys(state.prop_holder_ids ?? {})]);
  return Object.fromEntries([...keys].map((key) => {
    const status = state.prop_states?.[key];
    const holder = state.prop_holder_ids?.[key];
    return [key, [status, holder ? `${copy('持有人', 'Holder')}: ${holder}` : ''].filter(Boolean).join(' · ')];
  }));
}

// Tiny local renderer keeps repeated key/value state markup consistent without a new dependency.
const RecordRows = defineComponent({
  props: {
    record: { type: Object as PropType<Record<string, string> | undefined>, default: undefined },
    empty: { type: String, required: true },
  },
  setup(recordProps) {
    return () => {
      const entries = Object.entries(recordProps.record ?? {});
      if (!entries.length) return h('p', { class: 'lv-record-rows__empty' }, recordProps.empty);
      return h('dl', { class: 'lv-record-rows' }, entries.map(([key, value]) => h('div', { key }, [h('dt', key), h('dd', value || '—')])));
    };
  },
});

</script>

<style scoped>
.lv-story-artifacts { display: flex; flex-direction: column; gap: 16px; min-width: 0; min-height: 0; color: var(--ink); font-family: var(--dq-font-sans); }
.lv-story-artifacts *, .lv-story-artifacts *::before, .lv-story-artifacts *::after { box-sizing: border-box; }
.lv-story-artifacts__header { display: flex; align-items: flex-end; justify-content: space-between; flex-wrap: wrap; gap: 20px; }
.lv-story-artifacts__heading { max-width: 760px; }
.lv-story-artifacts__inventory { margin: 4px 0 8px; padding: 0; border: 0; background: transparent; color: var(--dq-accent); font: inherit; cursor: pointer; }
.lv-story-artifacts__heading h2 { margin: 2px 0 6px; font-family: var(--font-prose); font-size: var(--film-text-2xl); font-weight: 650; color: var(--dq-label-primary); }
.lv-story-artifacts__heading > p:last-child { margin: 0; color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); line-height: 1.55; }
.lv-story-artifacts__totals { display: flex; margin: 0; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--panel); overflow: hidden; }
.lv-story-artifacts__totals div { min-width: 70px; padding: 10px 14px; text-align: center; }
.lv-story-artifacts__totals div + div { border-left: 1px solid var(--line); }
.lv-story-artifacts__totals dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-artifacts__totals dd { margin: 2px 0 0; color: var(--dq-label-primary); font-size: var(--film-text-lg); font-weight: 650; font-variant-numeric: tabular-nums; }
.lv-story-artifacts__tabs { display: flex; gap: 4px; padding: 4px; overflow-x: auto; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--panel); }
.lv-story-artifacts__tabs button { display: flex; align-items: center; justify-content: center; gap: 7px; flex: 1 0 auto; min-height: 34px; padding: 6px 14px; border: 0; border-radius: var(--film-radius-sm); background: transparent; color: var(--dq-label-secondary); font: inherit; font-size: var(--dq-font-size-caption); cursor: pointer; }
.lv-story-artifacts__tabs button:hover { background: var(--dq-fill-control-hover); }
.lv-story-artifacts__tabs button.is-active { background: var(--dq-accent-tint-strong); color: var(--accent); font-weight: 650; }
.lv-story-artifacts__tabs button span { min-width: 18px; padding: 1px 5px; border-radius: var(--film-radius-pill); background: var(--dq-fill-muted-control); font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; }
.lv-story-artifacts__panel { min-width: 0; min-height: 0; }
.lv-story-artifacts__overview { display: flex; flex-direction: column; gap: 16px; }
.lv-story-artifacts__summary-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; }
.lv-story-card, .lv-story-section { min-width: 0; padding: 18px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px); background: var(--panel); }
.lv-story-card__label { color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); font-weight: 600; }
.lv-story-card--lead p { margin: 10px 0 0; font-family: var(--font-prose); font-size: var(--film-text-lg); line-height: 1.65; white-space: pre-wrap; color: var(--dq-label-primary); }
.lv-story-section__head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; margin-bottom: 12px; }
.lv-story-section__head h3, .lv-story-review__summary h3 { margin: 0; font-size: var(--dq-font-size-body); font-weight: 650; color: var(--dq-label-primary); }
.lv-story-section__head p, .lv-story-review__summary p { margin: 5px 0 0; font-size: var(--dq-font-size-caption); color: var(--dq-label-tertiary); line-height: 1.45; }
.lv-story-section__head > span { color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); }
.lv-story-artifacts__empty { margin: 0; padding: 18px; border: 1px dashed var(--line); border-radius: var(--film-radius-sm); color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); line-height: 1.55; text-align: center; }
.lv-story-artifacts__empty--page { padding: 48px 24px; background: color-mix(in srgb, var(--panel) 55%, transparent); }
.lv-story-artifacts__empty--page strong { display: block; margin-bottom: 8px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-body); }
.lv-story-artifacts__empty--page p { margin: 0; }
.lv-story-artifacts__muted { color: var(--dq-label-tertiary) !important; font-family: var(--dq-font-sans) !important; font-size: var(--dq-font-size-caption) !important; font-weight: 400; }
.lv-story-artifacts__id { font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); font-size: var(--film-text-2xs); color: var(--dq-label-tertiary); }
.lv-global-beats { display: flex; flex-direction: column; gap: 0; margin: 0; padding: 0; list-style: none; }
.lv-global-beats li { display: grid; grid-template-columns: 86px minmax(0, 1fr) auto; gap: 12px; align-items: start; padding: 12px 0; border-top: 1px solid var(--line); }
.lv-global-beats p { margin: 0; line-height: 1.55; color: var(--dq-label-primary); }
.lv-global-beats small { color: var(--dq-label-tertiary); }
.lv-story-artifacts__causes { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-list { display: flex; flex-direction: column; gap: 10px; margin: 0; padding-left: 20px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-body); line-height: 1.55; }
.lv-story-scenes { display: grid; grid-template-columns: minmax(190px, 240px) minmax(0, 1fr); gap: 16px; min-height: 360px; }
.lv-story-scenes__rail { display: flex; flex-direction: column; gap: 4px; align-self: start; max-height: 70vh; overflow-y: auto; padding: 8px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px); background: var(--panel); }
.lv-story-scenes__rail button { display: grid; grid-template-columns: 26px minmax(0, 1fr) 22px; gap: 8px; align-items: center; width: 100%; padding: 10px 8px; border: 0; border-radius: var(--film-radius-sm); background: transparent; color: var(--dq-label-secondary); text-align: left; cursor: pointer; }
.lv-story-scenes__rail button:hover { background: var(--dq-fill-control-hover); }
.lv-story-scenes__rail button.is-active { background: var(--dq-accent-tint-strong); color: var(--accent); }
.lv-story-scenes__number { font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; color: var(--dq-label-tertiary); }
.lv-story-scenes__scene-copy { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
.lv-story-scenes__scene-copy strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--dq-font-size-caption); }
.lv-story-scenes__scene-copy small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-scenes__beat-count { text-align: center; font-size: var(--film-text-2xs); color: var(--dq-label-tertiary); }
.lv-story-scenes__detail { min-width: 0; padding: 20px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px); background: var(--panel); }
.lv-story-scene-head { padding-bottom: 16px; border-bottom: 1px solid var(--line); }
.lv-story-scene-head h3 { margin: 4px 0 8px; font-family: var(--font-prose); font-size: var(--film-text-xl); color: var(--dq-label-primary); }
.lv-story-scene-head__meta { display: flex; flex-wrap: wrap; gap: 6px 14px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
.lv-story-scene-head > p { margin: 10px 0 0; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); line-height: 1.55; }
.lv-story-beats { display: flex; flex-direction: column; }
.lv-story-beat { display: grid; grid-template-columns: 34px minmax(0, 1fr); gap: 10px; padding-top: 18px; }
.lv-story-beat__rail { display: flex; flex-direction: column; align-items: center; gap: 8px; color: var(--accent); font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; }
.lv-story-beat__rail i { width: 1px; flex: 1; min-height: 50px; background: var(--line); }
.lv-story-beat:last-child .lv-story-beat__rail i { background: linear-gradient(var(--line), transparent); }
.lv-story-beat__body { min-width: 0; padding: 0 0 20px; border-bottom: 1px solid var(--line); }
.lv-story-beat__body > header { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.lv-story-beat__facts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; margin: 10px 0; }
.lv-story-beat__facts dt { margin-bottom: 4px; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-beat__facts dd { margin: 0; color: var(--dq-label-primary); font-size: var(--dq-font-size-body); line-height: 1.55; white-space: pre-wrap; }
.lv-story-beat__source { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-beat__shots { margin-top: 14px; padding: 12px; border-radius: var(--film-radius-sm); background: var(--film-inset); }
.lv-story-beat__shots > p { margin: 6px 0 0; }
.lv-story-shot-links { display: flex; flex-direction: column; gap: 6px; margin-top: 8px; }
.lv-story-shot-links button { display: grid; grid-template-columns: minmax(80px, auto) minmax(80px, auto) minmax(0, 1fr) 14px; gap: 10px; align-items: center; width: 100%; padding: 8px 10px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); color: var(--dq-label-secondary); text-align: left; cursor: pointer; }
.lv-story-shot-links button:hover { border-color: color-mix(in srgb, var(--accent) 35%, var(--line)); color: var(--accent); }
.lv-story-shot-links button strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--dq-font-size-caption); font-weight: 500; }
.lv-story-unlinked { margin-top: 18px; padding: 14px; border: 1px dashed var(--line); border-radius: var(--film-radius-sm); }
.lv-story-unlinked h4 { margin: 0; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
.lv-story-unlinked p { margin: 4px 0 10px; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-unlinked button { margin: 0 6px 6px 0; padding: 4px 8px; border: 1px solid var(--line); border-radius: var(--film-radius-xs); background: transparent; color: var(--accent); cursor: pointer; }
.lv-story-dialogue, .lv-story-continuity { padding: 20px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px); background: var(--panel); }
.lv-story-dialogue__groups { display: flex; flex-direction: column; gap: 20px; }
.lv-story-dialogue__scene-head { display: flex; justify-content: space-between; align-items: center; gap: 10px; width: 100%; margin-bottom: 8px; padding: 0 0 8px; border: 0; border-bottom: 1px solid var(--line); background: transparent; color: var(--dq-label-primary); text-align: left; cursor: pointer; }
.lv-story-dialogue__scene-head small { color: var(--dq-label-tertiary); }
.lv-dialogue-row { padding: 16px 4px; border-bottom: 1px solid var(--line); }
.lv-dialogue-row:last-child { border-bottom: 0; }
.lv-dialogue-row > header { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.lv-dialogue-row > header strong { color: var(--accent); font-size: var(--dq-font-size-caption); }
.lv-story-chip { display: inline-flex; padding: 2px 7px; border-radius: var(--film-radius-pill); background: var(--dq-fill-muted-control); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.lv-dialogue-row blockquote { margin: 12px 0 8px; padding-left: 14px; border-left: 2px solid var(--accent); font-family: var(--font-prose); font-size: var(--film-text-lg); line-height: 1.7; color: var(--dq-label-primary); white-space: pre-wrap; }
.lv-dialogue-row__cue { margin: 0 0 8px 16px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
.lv-dialogue-row__evidence { display: flex; flex-wrap: wrap; gap: 8px 20px; margin: 12px 0; }
.lv-dialogue-row__evidence div { display: flex; gap: 6px; font-size: var(--film-text-2xs); }
.lv-dialogue-row__evidence dt { color: var(--dq-label-tertiary); }
.lv-dialogue-row__evidence dd { margin: 0; color: var(--dq-label-secondary); }
.lv-dialogue-row__quote { margin: 0; padding: 8px 10px; border-radius: var(--film-radius-sm); background: var(--film-inset); color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); white-space: pre-wrap; }
.lv-dialogue-row__quote span { margin-right: 8px; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-continuity-list { display: flex; flex-direction: column; gap: 14px; }
.lv-continuity-card { padding: 16px; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--film-inset); }
.lv-continuity-card > header { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.lv-continuity-card h3 { margin: 3px 0 0; font-size: var(--dq-font-size-body); color: var(--dq-label-primary); }
.lv-continuity-card > header button { padding: 5px 8px; border: 0; background: transparent; color: var(--accent); font-size: var(--dq-font-size-caption); cursor: pointer; }
.lv-continuity-card__location { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; margin: 16px 0; }
.lv-continuity-card dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-continuity-card dd { margin: 4px 0 0; color: var(--dq-label-primary); font-size: var(--dq-font-size-caption); overflow-wrap: anywhere; }
.lv-continuity-card__states { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.lv-continuity-card__states section { min-width: 0; padding: 12px; border-radius: var(--film-radius-sm); background: var(--panel); }
.lv-continuity-card__states h4 { margin: 0 0 10px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
:deep(.lv-record-rows) { display: flex; flex-direction: column; gap: 8px; margin: 0; }
:deep(.lv-record-rows) div { padding-top: 7px; border-top: 1px solid var(--line); }
:deep(.lv-record-rows__empty) { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.45; }
.lv-continuity-card__notes { display: flex; flex-direction: column; gap: 5px; margin: 12px 0 0; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
.lv-story-review__summary { display: flex; align-items: flex-start; justify-content: space-between; gap: 20px; padding: 18px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px) 14px 0 0; background: var(--panel); }
.lv-story-review__summary dl { display: flex; gap: 20px; margin: 0; }
.lv-story-review__summary dl div { text-align: center; }
.lv-story-review__summary dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-review__summary dd { margin: 3px 0 0; font-size: var(--film-text-xl); font-weight: 650; color: var(--dq-label-primary); }
.lv-story-review__filters { display: flex; flex-wrap: wrap; gap: 6px; padding: 10px; border: 1px solid var(--line); border-top: 0; background: var(--panel); }
.lv-story-review__filters button { padding: 5px 10px; border: 1px solid transparent; border-radius: var(--film-radius-pill); background: transparent; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); cursor: pointer; }
.lv-story-review__filters button.is-active { border-color: var(--line); background: var(--dq-accent-tint-strong); color: var(--accent); }
.lv-story-review > .lv-story-artifacts__empty--page { border-top: 0; }
.lv-review-flow { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; margin: 0 0 12px; padding: 0; list-style: none; }
.lv-review-flow li { display: flex; align-items: center; gap: 9px; min-width: 0; padding: 9px 12px; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--panel); color: var(--dq-label-tertiary); }
.lv-review-flow li.is-done { color: var(--dq-label-secondary); }
.lv-review-flow li.is-current { border-color: var(--dq-accent-tint-strong); background: var(--dq-accent-tint); color: var(--dq-accent); }
.lv-review-flow__index { display: grid; place-items: center; width: 20px; height: 20px; border-radius: 50%; background: var(--dq-fill-muted-control); color: currentColor; font-size: var(--film-text-2xs); font-weight: 700; flex: 0 0 auto; }
.lv-review-flow li.is-current .lv-review-flow__index { background: var(--dq-accent); color: var(--dq-bg-elevated); }
.lv-review-flow__copy { display: flex; flex-direction: column; min-width: 0; }
.lv-review-flow__copy strong { font-size: var(--film-text-xs); font-weight: 650; }
.lv-review-flow__copy small { overflow: hidden; color: currentColor; font-size: var(--film-text-2xs); opacity: .8; text-overflow: ellipsis; white-space: nowrap; }
@media (max-width: 760px) { .lv-review-flow { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.lv-finding-list { display: flex; flex-direction: column; gap: 10px; padding-top: 12px; }
.lv-finding-card { padding: 16px; border: 1px solid var(--line); border-left: 3px solid var(--dq-label-tertiary); border-radius: var(--film-radius-sm); background: var(--panel); }
.lv-finding-card.is-blocker, .lv-finding-card.is-critical { border-left-color: var(--dq-danger); }
.lv-finding-card.is-major, .lv-finding-card.is-warning { border-left-color: var(--dq-warning); }
.lv-finding-card > header { display: flex; justify-content: space-between; gap: 12px; align-items: center; }
.lv-finding-card > header > div { display: flex; flex-wrap: wrap; align-items: center; gap: 7px; }
.lv-finding-card > header > strong { color: var(--dq-label-secondary); font-size: var(--film-text-2xs); font-weight: 500; }
.lv-story-chip--severity { color: var(--dq-warning); }
.lv-finding-card__problem { margin: 12px 0; color: var(--dq-label-primary); font-size: var(--dq-font-size-body); line-height: 1.55; white-space: pre-wrap; }
.lv-finding-card > dl { display: flex; flex-wrap: wrap; gap: 8px 20px; margin: 0 0 12px; }
.lv-finding-card > dl div { display: flex; gap: 6px; font-size: var(--film-text-2xs); }
.lv-finding-card dt { color: var(--dq-label-tertiary); }
.lv-finding-card dd { margin: 0; color: var(--dq-label-secondary); overflow-wrap: anywhere; }
.lv-finding-card code { font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); }
.lv-finding-card > section { padding: 10px 12px; border-radius: var(--film-radius-sm); background: var(--film-inset); }
.lv-finding-card > section > span { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-finding-card > section p { margin: 5px 0 0; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); line-height: 1.5; white-space: pre-wrap; }
.lv-finding-card blockquote { margin: 10px 0 0; color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); }
.lv-finding-card > small { display: block; margin-top: 8px; color: var(--dq-label-tertiary); }
button:focus-visible { outline: 2px solid color-mix(in srgb, var(--accent) 55%, transparent); outline-offset: 2px; }
@media (max-width: 960px) {
  .lv-story-scenes { grid-template-columns: 1fr; }
  .lv-story-scenes__rail { flex-direction: row; max-height: none; overflow-x: auto; overflow-y: hidden; }
  .lv-story-scenes__rail button { min-width: 210px; }
  .lv-story-shot-links button { grid-template-columns: minmax(80px, auto) minmax(0, 1fr) 14px; }
  .lv-story-shot-links button > span:nth-child(2) { display: none; }
}
@media (max-width: 720px) {
  .lv-story-artifacts__summary-grid, .lv-story-beat__facts, .lv-continuity-card__location, .lv-continuity-card__states { grid-template-columns: 1fr; }
  .lv-global-beats li { grid-template-columns: 70px minmax(0, 1fr); }
  .lv-story-artifacts__causes { grid-column: 2; }
  .lv-story-artifacts__totals { width: 100%; }
  .lv-story-artifacts__totals div { flex: 1; min-width: 0; padding-inline: 6px; }
  .lv-story-review__summary { flex-direction: column; }
  .lv-story-scenes__detail, .lv-story-dialogue, .lv-story-continuity { padding: 14px; }
}
</style>
