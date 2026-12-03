<template>
  <section class="lv-script-studio lv-section">
    <div class="lv-script-studio__body">
        <div class="lv-script-studio__composer">
        <div class="lv-script-studio__composer-bar">
          <button type="button" class="lv-script-studio__composer-toggle" :aria-expanded="composerOpen" @click="composerOpen = !composerOpen">
            <svg class="lv-script-studio__composer-caret" :class="{ 'is-open': composerOpen }" viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
              <path d="M4 2 L9 6 L4 10" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
            <span class="lv-script-studio__composer-title">{{ locale.startsWith('zh') ? '剧本原文' : 'Source script' }}</span>
            <span v-if="editorFootStat" class="lv-script-studio__composer-stat">{{ editorFootStat }}</span>
            <span v-if="expandHint" class="lv-script-studio__composer-hint">{{ expandHint }}</span>
          </button>
          <div class="lv-script-studio__composer-bar-actions">
            <input class="lv-script-studio__chapter-title dq-input" type="text" :value="chapterTitle" :placeholder="$tt('video.longVideoChapterTitlePh')" @input="onChapterTitleInput" />
            <DqButton size="sm" type="text" @click="fileInputRef?.click()">{{ $tt('video.longVideoScriptUploadTxt') }}</DqButton>
            <DqButton size="sm" :loading="scriptExpanding" :disabled="scriptExpanding || parsing || !scriptText.trim()" @click="emit('expand-script')">{{ scriptExpanding ? $tt('video.longVideoScriptExpanding') : $tt('video.longVideoScriptExpand') }}</DqButton>
            <DqButton size="sm" type="primary" :loading="parsing" :disabled="parsing || !scriptText.trim()" @click="emit('parse-script')">{{ parsing ? $tt('video.longVideoScriptParsing') : $tt('video.longVideoScriptParseUnified') }}</DqButton>
            <DqButton size="sm" :loading="saving" @click="emit('save')">{{ $tt('video.longVideoSaveStepScript') }}</DqButton>
          </div>
          <input ref="fileInputRef" type="file" accept=".txt,text/plain" class="lv-script-studio__file-input" @change="onFileSelected" />
        </div>
        <template v-if="composerOpen">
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
        </template>
      </div>
      <section v-if="seriesEpisode && scriptPipeline" class="lv-script-exit">
        <label for="lv-script-ending-summary">{{ $tt('video.longVideoEpisodeExitSummary') }}</label>
        <textarea id="lv-script-ending-summary" v-model="endingSummaryDraft" class="dq-input" rows="2" :disabled="blueprintApproved" />
        <DqButton size="sm" :disabled="endingSummarySaved || parseLoading || blueprintApproved" @click="saveEndingSummary">{{ $tt('video.longVideoSaveStepScript') }}</DqButton>
      </section>
      <section v-if="awaitingBlueprint" class="lv-script-review" aria-label="Script review">
        <div class="lv-script-review__copy">
          <span class="lv-script-review__eyebrow">{{ locale.startsWith('zh') ? '复验后的制作蓝图' : 'Revalidated production blueprint' }}</span>
          <h3>{{ locale.startsWith('zh') ? '故事与镜头方案一次确认' : 'Approve story and direction together' }}</h3>
          <p>{{ reviewSummary }}</p>
          <p v-if="pipelineIssueCount" class="lv-script-review__issues">{{ $tt('video.longVideoPipeIssues', { n: pipelineIssueCount }) }}</p>
        </div>
        <div class="lv-script-review__actions">
          <DqButton size="sm" :loading="pipelineApproving" :disabled="parseLoading"
          @click="emit('approve-blueprint')">{{ locale.startsWith('zh') ? '确认当前蓝图版本' : 'Approve this blueprint version' }}</DqButton>
          <DqButton size="sm" type="text" :disabled="parseLoading" @click="emit('open-task-center')">{{ $tt('video.filmTaskReview') }}</DqButton>
        </div>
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
import { resumeStageFromPipeline, pipelineAwaitingBlueprint, pipelineBlueprintApproved } from '@/utils/scriptPipeline';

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
  (e: 'approve-blueprint' | 'open-task-center'): void;
  (e: 'update-episode-exit', value: import('@/types').EpisodeExitState): void;
}>();

const { t: $tt, locale } = useI18n();
const fileInputRef = ref<HTMLInputElement | null>(null);
const composerOpen = ref(true);
const parseLoading = computed(() => Boolean(props.parsing || props.generatingStoryboard || props.pipelineApproving || props.pipelineRepairing || props.pipelineApplyingRepair));
const resumeStageLabel = computed(() => resumeStageFromPipeline(props.scriptPipeline) || '');
const canResumePipeline = computed(() => Boolean(resumeStageLabel.value));
const pipelineIssueCount = computed(() => pipelineOpenIssueCount(props.scriptPipeline));
const awaitingBlueprint = computed(() => pipelineAwaitingBlueprint(props.scriptPipeline));
const blueprintApproved = computed(() => pipelineBlueprintApproved(props.scriptPipeline));
const reviewSummary = computed(() => {
  const pipe = props.scriptPipeline;
  if (!pipe) return '';
  return `${locale.value.startsWith('zh') ? '角色、场景与镜头规划已就绪' : 'Cast, scenes and shot planning are ready'} · ${pipe.entity_registry?.characters?.length ?? 0} / ${pipe.entity_registry?.locations?.length ?? 0} / ${pipe.shot_list?.length ?? 0}`;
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
const parsePhaseOrder = ['source', 'story_scenes', 'story_review', 'direction_scenes', 'direction_review', 'blueprint'];
function stageLabel(phase: string): string {
  const keys: Record<string, string> = { source: 'R0', story_scenes: 'R2', story_review: 'R4', direction_scenes: 'R5', direction_review: 'R6', blueprint: 'Blueprint' };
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
.lv-script-studio__composer-bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; padding-bottom: 8px; border-bottom: 1px solid var(--dq-border); }
.lv-script-studio__composer-bar-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-left: auto; }
.lv-script-studio__composer-toggle { display: inline-flex; align-items: center; gap: 8px; min-width: 0; padding: 2px 0; border: 0; background: transparent; color: inherit; font: inherit; cursor: pointer; }
.lv-script-studio__composer-toggle:hover .lv-script-studio__composer-title { color: var(--dq-primary); }
.lv-script-studio__composer-caret { width: 12px; height: 12px; flex: 0 0 12px; color: var(--dq-text-secondary); transition: transform .15s ease; }
.lv-script-studio__composer-caret.is-open { transform: rotate(90deg); }
.lv-script-studio__composer-title { font-size: 15px; font-weight: 600; }
.lv-script-studio__composer-stat { color: var(--dq-text-secondary); font-size: 12px; white-space: nowrap; }
.lv-script-studio__composer-hint { color: var(--dq-warning); font-size: 12px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 260px; }
.lv-script-studio__chapter-title { width: min(220px, 40vw); }
.lv-script-studio__textarea { min-height: 380px; resize: vertical; line-height: 1.8; }
.lv-script-studio__parse-progress { display: flex; flex-wrap: wrap; gap: 12px; color: var(--dq-text-secondary); font-size: 12px; }
.lv-script-studio__parse-step.is-done { color: var(--dq-primary); }
.lv-script-studio__parse-quality-list { margin: 8px 0 0; }
.lv-script-review { display: flex; align-items: center; justify-content: space-between; gap: 20px; padding: 20px; border: 1px solid var(--dq-border); border-radius: 12px; background: var(--dq-bg-container); }
.lv-script-review h3 { margin: 6px 0; }
.lv-script-review p { margin: 4px 0; color: var(--dq-text-secondary); }
.lv-script-review__eyebrow { color: var(--dq-primary); font-size: 12px; font-weight: 700; letter-spacing: .08em; }
.lv-script-review__actions { justify-content: flex-end; }
.lv-script-review__issues { color: var(--dq-warning) !important; }
.lv-script-exit { display: grid; gap: 8px; padding: 16px 20px; border: 1px solid var(--dq-border); border-radius: 12px; background: var(--dq-bg-container); }
.lv-script-exit label { font-weight: 600; }
.lv-script-exit button { justify-self: end; }
@media (max-width: 760px) { .lv-script-review { align-items: stretch; flex-direction: column; } .lv-script-review__actions { justify-content: flex-start; } .lv-script-studio__composer-bar { align-items: flex-start; flex-direction: column; } }
</style>
