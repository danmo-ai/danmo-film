<template>
  <section class="lv-script-studio lv-section">
    <div class="lv-script-studio__body">
        <div class="lv-script-studio__composer">
          <h3>{{ locale.startsWith('zh') ? '剧本原文' : 'Source script' }}</h3>
        <div class="lv-script-studio__composer-bar">
          <span class="lv-script-studio__composer-label">{{ $tt('video.longVideoScriptInputLabel') }}</span>
          <div class="lv-script-studio__composer-bar-actions">
            <input class="lv-script-studio__chapter-title dq-input" type="text" :value="chapterTitle" :placeholder="$tt('video.longVideoChapterTitlePh')" @input="onChapterTitleInput" />
            <DqButton size="sm" type="text" @click="fileInputRef?.click()">{{ $tt('video.longVideoScriptUploadTxt') }}</DqButton>
          </div>
          <input ref="fileInputRef" type="file" accept=".txt,text/plain" class="lv-script-studio__file-input" @change="onFileSelected" />
        </div>
        <textarea class="lv-script-studio__textarea dq-input dq-input--textarea lv-script-studio__textarea--long" :value="scriptText" :placeholder="$tt('video.longVideoScriptInputPlaceholder')" @input="onScriptInput" />
        <div v-if="parseLoading && parseProgressPhase" class="lv-script-studio__parse-progress" role="status" aria-live="polite">
          <span class="lv-script-studio__parse-progress-label">{{ parseProgressMessage || $tt('video.longVideoParseProgressTitle') }}</span>
          <span v-for="phase in parsePhaseOrder" :key="phase" class="lv-script-studio__parse-step" :class="{ 'is-done': phase === parseProgressPhase }">{{ stageLabel(phase) }}</span>
        </div>
        <DqAlert v-if="parseBlocked" type="error" :closable="false" class="lv-script-studio__parse-blocked" :title="parseBlockedReason || $tt('video.longVideoStoryboardTabBlocked')">
          <DqButton size="sm" type="primary" :loading="parseLoading" @click="emit('generate-storyboard')">{{ $tt('video.longVideoParseBlockedRetry') }}</DqButton>
          <DqButton size="sm" type="text" @click="emit('clear-parse-blocked')">{{ $tt('video.longVideoParseBlockedDismiss') }}</DqButton>
        </DqAlert>
        <DqAlert v-if="parseError" type="error" :closable="false" class="lv-script-studio__parse-error" :title="parseError">
          <DqButton v-if="canResumePipeline" size="sm" type="primary" :loading="parseLoading" @click="emit('resume-pipeline')">{{ $tt('video.longVideoPipeResumeFrom', { stage: resumeStageLabel }) }}</DqButton>
        </DqAlert>
        <DqAlert v-if="qualityNotices.length" type="warning" :closable="false" class="lv-script-studio__parse-quality" :title="$tt('video.longVideoParseQualityPanelTitle', { count: qualityNotices.length })">
          <ul class="lv-script-studio__parse-quality-list"><li v-for="(item, index) in qualityNotices" :key="index">{{ item }}</li></ul>
        </DqAlert>
        <div class="lv-script-studio__composer-foot">
          <div class="lv-script-studio__composer-foot-meta">
            <span v-if="editorFootStat" class="lv-script-studio__composer-stat">{{ editorFootStat }}</span>
            <span v-if="expandHint" class="lv-script-studio__composer-expand-hint">{{ expandHint }}</span>
          </div>
          <div class="lv-script-studio__composer-foot-actions">
            <DqButton size="sm" :loading="scriptExpanding" :disabled="scriptExpanding || parsing || !scriptText.trim()" @click="emit('expand-script')">{{ scriptExpanding ? $tt('video.longVideoScriptExpanding') : $tt('video.longVideoScriptExpand') }}</DqButton>
            <DqButton size="sm" type="primary" :loading="parsing" :disabled="parsing || !scriptText.trim()" @click="emit('parse-script')">{{ parsing ? $tt('video.longVideoScriptParsing') : $tt('video.longVideoScriptParseUnified') }}</DqButton>
            <DqButton size="sm" :loading="saving" @click="emit('save')">{{ $tt('video.longVideoSaveStepScript') }}</DqButton>
          </div>
        </div>
      </div>
      <section v-if="reviewGate" class="lv-script-review" aria-label="Script review">
        <div class="lv-script-review__copy">
          <span class="lv-script-review__eyebrow">{{ locale.startsWith('zh') ? '复验后的制作蓝图' : 'Revalidated production blueprint' }}</span>
          <h3>{{ reviewGate === 'facts' ? $tt('video.longVideoPipeNeedFacts') : (locale.startsWith('zh') ? '故事与镜头方案一次确认' : 'Approve story and direction together') }}</h3>
          <p>{{ reviewSummary }}</p>
          <p v-if="pipelineIssueCount" class="lv-script-review__issues">{{ $tt('video.longVideoPipeIssues', { n: pipelineIssueCount }) }}</p>
        </div>
        <div class="lv-script-review__actions">
          <DqButton size="sm" :loading="pipelineApproving"           :disabled="parseLoading || (reviewGate === 'facts' && pipelineIssueCount > 0)"
          :title="reviewGate === 'facts' && pipelineIssueCount ? $tt('video.filmTaskHasBlockers') : undefined"
          @click="emit('approve-blueprint')">{{ locale.startsWith('zh') ? '确认当前蓝图版本' : 'Approve this blueprint version' }}</DqButton>
          <DqButton size="sm" type="text" :disabled="parseLoading" @click="emit('open-task-center')">{{ $tt('video.filmTaskReview') }}</DqButton>
          <DqButton v-if="reviewGate === 'shots'" size="sm" type="text" :disabled="parseLoading" @click="emit('generate-storyboard')">{{ $tt('video.longVideoEditorTabStoryboard') }}</DqButton>
          <DqButton size="sm" type="text" :disabled="parseLoading" @click="emit(reviewGate === 'facts' ? 'reject-facts' : 'reject-shots')">{{ $tt(reviewGate === 'facts' ? 'video.longVideoPipeRejectFacts' : 'video.longVideoPipeRejectShots') }}</DqButton>
        </div>
      </section>
      <section v-if="seriesEpisode && scriptPipeline" class="lv-script-exit">
        <label for="lv-script-ending-summary">{{ $tt('video.longVideoEpisodeExitSummary') }}</label>
        <textarea id="lv-script-ending-summary" v-model="endingSummaryDraft" class="dq-input" rows="2" :disabled="Boolean(scriptPipeline.workflow.shots_approved)" />
        <DqButton size="sm" :disabled="endingSummarySaved || parseLoading || Boolean(scriptPipeline.workflow.shots_approved)" @click="saveEndingSummary">{{ $tt('video.longVideoSaveStepScript') }}</DqButton>
      </section>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { toast } from '@/utils/feedback';
import type { LongVideoChapterAnalysis, ScriptPipeline } from '@/types';
import { pipelineOpenIssueCount } from '@/utils/longVideoWorkflow';
import { suggestScriptExpand } from '@/utils/llmMessages';
import { resumeStageFromPipeline } from '@/utils/scriptPipeline';

const props = defineProps<{
  scriptText: string;
  chapterTitle: string;
  chapterAnalysis?: LongVideoChapterAnalysis | null;
  parsing?: boolean;
  parseProgressPhase?: string;
  parseProgressMessage?: string;
  generatingStoryboard?: boolean;
  parseError?: string;
  parseBlocked?: boolean;
  parseBlockedReason?: string;
  scriptPipeline?: ScriptPipeline | null;
  seriesEpisode?: boolean;
  episodeExit?: import('@/types').EpisodeExitState;
  pipelineApproving?: boolean;
  pipelineRepairing?: boolean;
  pipelineApplyingRepair?: boolean;
  scriptExpanding?: boolean;
  saving?: boolean;
}>();

const emit = defineEmits<{
  (e: 'update:scriptText', value: string): void;
  (e: 'update:chapterTitle', value: string): void;
  (e: 'generate-storyboard' | 'clear-parse-blocked' | 'resume-pipeline' | 'parse-script' | 'expand-script' | 'save'): void;
  (e: 'approve-facts' | 'approve-shots' | 'approve-blueprint' | 'reject-facts' | 'reject-shots' | 'open-task-center'): void;
  (e: 'update-episode-exit', value: import('@/types').EpisodeExitState): void;
}>();

const { t: $tt, locale } = useI18n();
const fileInputRef = ref<HTMLInputElement | null>(null);
const parseLoading = computed(() => Boolean(props.parsing || props.generatingStoryboard || props.pipelineApproving || props.pipelineRepairing || props.pipelineApplyingRepair));
const resumeStageLabel = computed(() => resumeStageFromPipeline(props.scriptPipeline) || '');
const canResumePipeline = computed(() => Boolean(resumeStageLabel.value));
const pipelineIssueCount = computed(() => pipelineOpenIssueCount(props.scriptPipeline));
const reviewGate = computed(() => props.scriptPipeline?.workflow.awaiting_review === 'facts' || props.scriptPipeline?.workflow.awaiting_review === 'shots' ? props.scriptPipeline.workflow.awaiting_review : '');
const reviewSummary = computed(() => {
  const pipe = props.scriptPipeline;
  if (!pipe) return '';
  return reviewGate.value === 'facts'
    ? `${locale.value.startsWith('zh') ? '角色、场景与镜头规划已就绪' : 'Cast, scenes and shot planning are ready'} · ${pipe.entity_registry?.characters?.length ?? 0} / ${pipe.entity_registry?.locations?.length ?? 0} / ${pipe.shot_list?.length ?? 0}`
    : `${locale.value.startsWith('zh') ? '镜头与生成契约等待确认' : 'Shots and generation contracts await review'} · ${pipe.shot_list?.length ?? 0}`;
});
const qualityNotices = computed(() => props.chapterAnalysis?.quality_issues?.length ? props.chapterAnalysis.quality_issues.map((i) => i.message) : props.chapterAnalysis?.quality_warnings ?? []);
const editorFootStat = computed(() => {
  const text = props.scriptText.trim();
  if (!text) return '';
  return (text.match(/[\u4e00-\u9fff]/g)?.length ?? 0) / text.length > 0.25
    ? $tt('video.longVideoScriptCharCount', { n: text.length })
    : $tt('video.longVideoScriptWordCount', { n: text.split(/\s+/).filter(Boolean).length });
});
const expandHint = computed(() => props.scriptText.trim() && suggestScriptExpand(props.scriptText.trim()) ? $tt('video.longVideoScriptExpandHint') : '');
const parsePhaseOrder = ['source', 'story_global', 'roster', 'shots', 'gate1', 'gate2'];
function stageLabel(phase: string): string {
  const keys: Record<string, string> = { source: 'R0', story_global: 'R1', roster: 'R2', shots: 'R5', gate1: 'Gate1', gate2: 'Gate2' };
  return $tt(`video.longVideoPipeStage${keys[phase] || 'R0'}`);
}
function onScriptInput(event: Event) { emit('update:scriptText', (event.target as HTMLTextAreaElement).value); }
function onChapterTitleInput(event: Event) { emit('update:chapterTitle', (event.target as HTMLInputElement).value); }
async function onFileSelected(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  if (file.size > 512 * 1024) { toast.error($tt('video.longVideoChapterFileTooLarge')); input.value = ''; return; }
  try { emit('update:scriptText', await file.text()); } catch { toast.error($tt('video.longVideoChapterFileReadFailed')); }
  input.value = '';
}
const endingSummaryDraft = ref(props.episodeExit?.ending_summary ?? '');
watch(() => props.episodeExit?.ending_summary, (value) => { endingSummaryDraft.value = value ?? ''; });
const endingSummarySaved = computed(() => endingSummaryDraft.value === (props.episodeExit?.ending_summary ?? ''));
function saveEndingSummary() {
  if (!props.scriptPipeline) return;
  emit('update-episode-exit', { ...(props.scriptPipeline.episode_exit ?? {}), ending_summary: endingSummaryDraft.value.trim() });
}
</script>

<style scoped>
.lv-script-studio__file-input { display: none; }
.lv-script-studio__composer { display: flex; flex-direction: column; gap: 12px; }
.lv-script-studio__composer-bar, .lv-script-studio__composer-bar-actions, .lv-script-studio__composer-foot, .lv-script-studio__composer-foot-actions, .lv-script-review__actions { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.lv-script-studio__composer-bar { justify-content: space-between; }
.lv-script-studio__composer-bar-actions { margin-left: auto; }
.lv-script-studio__chapter-title { width: min(320px, 60vw); }
.lv-script-studio__composer-label { font-weight: 600; }
.lv-script-studio__textarea { min-height: 380px; resize: vertical; line-height: 1.8; }
.lv-script-studio__composer-foot { justify-content: space-between; }
.lv-script-studio__composer-foot-meta { color: var(--dq-text-secondary); font-size: 12px; }
.lv-script-studio__parse-progress { display: flex; flex-wrap: wrap; gap: 12px; color: var(--dq-text-secondary); font-size: 12px; }
.lv-script-studio__parse-step.is-done { color: var(--dq-primary); }
.lv-script-studio__parse-quality-list { margin: 8px 0 0; }
.lv-script-review { display: flex; align-items: center; justify-content: space-between; gap: 20px; padding: 20px; border: 1px solid var(--dq-border); border-radius: 12px; background: var(--dq-bg-container); }
.lv-script-review h3 { margin: 6px 0; }
.lv-script-review p { margin: 4px 0; color: var(--dq-text-secondary); }
.lv-script-review__eyebrow { color: var(--dq-primary); font-size: 12px; font-weight: 700; letter-spacing: .08em; }
.lv-script-review__actions { justify-content: flex-end; }
.lv-script-review__issues { color: var(--dq-warning) !important; }
.lv-script-exit { display: grid; gap: 8px; padding: 16px; border-top: 1px solid var(--dq-border); }
.lv-script-exit label { font-weight: 600; }
.lv-script-exit button { justify-self: end; }
@media (max-width: 760px) { .lv-script-review { align-items: stretch; flex-direction: column; } .lv-script-review__actions { justify-content: flex-start; } .lv-script-studio__composer-foot { align-items: flex-start; flex-direction: column; } }
</style>
