<template>
  <section class="lv-script-studio">
    <header class="lv-script-studio__top">
      <nav v-if="scriptPipeline" class="lv-script-studio__view-switch" role="tablist">
        <button type="button" role="tab" :aria-selected="activeView === 'source'" :class="{ 'is-active': activeView === 'source' }" @click="activeView = 'source'">
          {{ locale.startsWith('zh') ? '剧本原文' : 'Source' }}
        </button>
        <button type="button" role="tab" :aria-selected="activeView === 'artifacts'" :class="{ 'is-active': activeView === 'artifacts' }" @click="activeView = 'artifacts'">
          {{ locale.startsWith('zh') ? '解析产物' : 'Parsed output' }}
        </button>
      </nav>
      <div class="lv-script-studio__sub">
        <span v-if="editorFootStat">{{ editorFootStat }}</span>
        <span class="lv-script-studio__status-chip" :data-tone="blueprintApproved ? 'success' : scriptPipeline ? 'warning' : 'neutral'">
          {{ blueprintApproved ? (locale.startsWith('zh') ? '已解析' : 'Parsed') : scriptPipeline ? (locale.startsWith('zh') ? '待确认' : 'Needs review') : (locale.startsWith('zh') ? '未解析' : 'Not parsed') }}
        </span>
        <span v-if="parseLoading" class="lv-script-studio__status-chip" data-tone="busy">
          {{ locale.startsWith('zh') ? '解析中' : 'Parsing' }}
        </span>
      </div>
      <div v-if="effectiveView === 'source'" class="lv-script-studio__actions">
        <input ref="fileInputRef" type="file" accept=".txt,text/plain" class="lv-script-studio__file-input" @change="onFileSelected" />
        <DqButton size="sm" :type="scriptText.trim() ? 'text' : 'primary'" @click="fileInputRef?.click()">{{ $tt('video.longVideoScriptUploadTxt') }}</DqButton>
        <template v-if="scriptText.trim()">
          <DqButton v-if="!parseLoading" size="sm" :loading="scriptExpanding" :disabled="scriptExpanding" @click="emit('expand-script')">
            {{ scriptExpanding ? $tt('video.longVideoScriptExpanding') : $tt('video.longVideoScriptExpand') }}
          </DqButton>
          <DqButton size="sm" type="primary" :loading="parsing" :disabled="parsing" @click="emit('parse-script')">
            {{ parsing ? $tt('video.longVideoScriptParsing') : $tt('video.longVideoScriptParseUnified') }}
          </DqButton>
          <DqButton v-if="!parseLoading" size="sm" :loading="saving" @click="emit('save')">{{ $tt('video.longVideoSaveStepScript') }}</DqButton>
          <DqButton v-if="scriptPipeline && !parseLoading" size="sm" @click="emit('reparse')">{{ locale.startsWith('zh') ? '重新解析' : 'Re-parse' }}</DqButton>
        </template>
      </div>
    </header>

    <div v-if="effectiveView === 'source'" class="lv-script-studio__source">
      <LongVideoScriptTools
        :episode-id="episodeId"
        :script-text="scriptText"
        :disabled="parsing"
        @applied="(text) => emit('update:scriptText', text)"
      />
      <DqAlert v-if="failedRunError && !parsing" type="error" :closable="false" :title="$tt('video.longVideoLastRunFailed', { error: failedRunError })">
        <p class="lv-failed-run__hint">{{ $tt('video.longVideoLastRunHint') }}</p>
        <DqButton size="sm" type="primary" @click="emit('resume-pipeline')">{{ $tt('video.longVideoRunResume') }}</DqButton>
        <DqButton size="sm" type="text" @click="emit('parse-script')">{{ $tt('video.longVideoRunAgain') }}</DqButton>
      </DqAlert>
      <section class="lv-script-editor">
        <div class="lv-script-editor__bar">
          <span class="lv-script-editor__label">{{ locale.startsWith('zh') ? '剧本正文' : 'Script body' }}</span>
          <span class="lv-script-editor__meta">{{ locale.startsWith('zh') ? '支持纯文本 / Markdown' : 'Plain text / Markdown' }}</span>
        </div>
        <textarea
          class="lv-script-studio__textarea"
          :value="scriptText"
          :placeholder="$tt('video.longVideoScriptInputPlaceholder')"
          @input="onScriptInput"
        />
        <footer class="lv-script-editor__foot">
          <span>{{ editorFootStat || (locale.startsWith('zh') ? '尚未输入正文' : 'No script yet') }}</span>
          <span v-if="expandHint" class="lv-script-editor__hint">{{ expandHint }}</span>
        </footer>
      </section>

      <div v-if="parseLoading && parseProgressPhase" class="lv-script-progress" role="status" aria-live="polite">
        <span class="lv-script-progress__label">{{ parseProgressMessage || $tt('video.longVideoParseProgressTitle') }}</span>
        <span v-for="phase in parsePhaseOrder" :key="phase" class="lv-script-progress__step" :class="{ 'is-done': phase === parseProgressPhase }">{{ stageLabel(phase) }}</span>
      </div>

      <DqAlert v-if="parseBlocked" type="error" :closable="false" :title="parseBlockedReason || $tt('video.longVideoStoryboardTabBlocked')">
        <DqButton size="sm" type="primary" :loading="parseLoading" @click="emit('generate-storyboard')">{{ $tt('video.longVideoParseBlockedRetry') }}</DqButton>
        <DqButton size="sm" type="text" @click="emit('clear-parse-blocked')">{{ $tt('video.longVideoParseBlockedDismiss') }}</DqButton>
      </DqAlert>
      <DqAlert v-if="parseError && !failedRunError" type="error" :closable="false" :title="parseError" />
      <DqAlert v-if="qualityNotices.length" type="warning" :closable="false" :title="$tt('video.longVideoParseQualityPanelTitle', { count: qualityNotices.length })">
        <ul class="lv-script-quality-list"><li v-for="(item, index) in qualityNotices" :key="index">{{ item }}</li></ul>
      </DqAlert>
    </div>

    <template v-else>
      <section v-if="awaitingBlueprint" class="lv-script-review" aria-label="Script review">
        <div class="lv-script-review__copy">
          <span class="lv-script-review__eyebrow">{{ locale.startsWith('zh') ? '剧本制作方案待确认' : 'Production plan ready for confirmation' }}</span>
          <h3>{{ locale.startsWith('zh') ? '确认故事与导演产物' : 'Confirm story and direction artifacts' }}</h3>
          <p>{{ reviewSummary }}</p>
          <p v-if="pipelineIssueCount" class="lv-script-review__issues">{{ $tt('video.longVideoPipeIssues', { n: pipelineIssueCount }) }}</p>
        </div>
        <div class="lv-script-review__actions">
          <DqButton size="sm" :loading="pipelineApproving" :disabled="parseLoading" @click="emit('approve-blueprint')">{{ locale.startsWith('zh') ? '确认制作方案' : 'Approve this blueprint' }}</DqButton>
          <DqButton size="sm" type="text" :disabled="parseLoading" @click="emit('open-task-center')">{{ $tt('video.filmTaskReview') }}</DqButton>
        </div>
      </section>
      <slot name="artifacts" />
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { toast } from '@/utils/feedback';
import LongVideoScriptTools from '@/components/long-video/LongVideoScriptTools.vue';
import type { LongVideoChapterAnalysis, ScriptPipeline } from '@/types';
import { pipelineOpenIssueCount } from '@/utils/longVideoWorkflow';
import { suggestScriptExpand } from '@/utils/llmMessages';
import { pipelineAwaitingBlueprint, pipelineBlueprintApproved } from '@/utils/scriptPipeline';

const props = defineProps<{
  scriptText: string;
  episodeId?: string;
  chapterAnalysis?: LongVideoChapterAnalysis | null;
  parsing?: boolean;
  parseProgressPhase?: string;
  parseProgressMessage?: string;
  generatingStoryboard?: boolean;
  parseError?: string;
  /** Error of the episode's last blueprint job when that job failed. */
  failedRunError?: string;
  parseBlocked?: boolean;
  parseBlockedReason?: string;
  scriptPipeline?: ScriptPipeline | null;
  seriesEpisode?: boolean;
  pipelineApproving?: boolean;
  pipelineRepairing?: boolean;
  pipelineApplyingRepair?: boolean;
  scriptExpanding?: boolean;
  saving?: boolean;
}>();

const emit = defineEmits<{
  (e: 'update:scriptText', value: string): void;
  (e: 'generate-storyboard' | 'clear-parse-blocked' | 'resume-pipeline' | 'parse-script' | 'expand-script' | 'reparse' | 'save'): void;
  (e: 'approve-blueprint' | 'open-task-center'): void;
}>();

const { t: $tt, locale } = useI18n();
const fileInputRef = ref<HTMLInputElement | null>(null);
const activeView = ref<'source' | 'artifacts'>(props.scriptPipeline ? 'artifacts' : 'source');
const effectiveView = computed<'source' | 'artifacts'>(() => props.scriptPipeline ? activeView.value : 'source');
watch(() => props.scriptPipeline, (pipe, previous) => {
  if (!pipe) activeView.value = 'source';
  else if (!previous) activeView.value = 'artifacts';
});
const parseLoading = computed(() => Boolean(props.parsing || props.generatingStoryboard || props.pipelineApproving || props.pipelineRepairing || props.pipelineApplyingRepair));
const pipelineIssueCount = computed(() => pipelineOpenIssueCount(props.scriptPipeline));
const awaitingBlueprint = computed(() => pipelineAwaitingBlueprint(props.scriptPipeline));
const blueprintApproved = computed(() => pipelineBlueprintApproved(props.scriptPipeline));
const reviewSummary = computed(() => {
  const pipe = props.scriptPipeline;
  if (!pipe) return '';
  return `${locale.value.startsWith('zh') ? '产物已生成，请检查当前门禁' : 'Artifacts generated; check the current gates'} · ${pipe.entity_registry?.characters?.length ?? 0} / ${pipe.entity_registry?.locations?.length ?? 0} / ${pipe.shot_list?.length ?? 0}`;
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
const parsePhaseOrder = ['source', 'story_scenes', 'story_review', 'direction_scenes', 'direction_execution', 'direction_review', 'blueprint'];
function stageLabel(phase: string): string {
  const keys: Record<string, string> = { source: 'R0', story_scenes: 'R2', story_review: 'R4', direction_scenes: 'R5', direction_execution: 'R5B', direction_review: 'R6', blueprint: 'Blueprint' };
  return $tt(`video.longVideoPipeStage${keys[phase] || 'R0'}`);
}
function onScriptInput(event: Event) { emit('update:scriptText', (event.target as HTMLTextAreaElement).value); }
async function onFileSelected(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  if (file.size > 512 * 1024) { toast.error($tt('video.longVideoChapterFileTooLarge')); input.value = ''; return; }
  try { emit('update:scriptText', await file.text()); } catch { toast.error($tt('video.longVideoChapterFileReadFailed')); }
  input.value = '';
}
</script>

<style scoped>
.lv-script-studio { display: flex; flex-direction: column; gap: 20px; min-width: 0; }
.lv-script-studio__file-input { display: none; }

.lv-script-studio__top { display: flex; align-items: center; flex-wrap: wrap; gap: 10px 16px; }
.lv-script-studio__sub { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; min-height: 20px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-script-studio__status-chip { display: inline-flex; align-items: center; padding: 2px 8px; border-radius: 999px; background: var(--dq-fill-muted-control); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.lv-script-studio__status-chip[data-tone="success"] { background: var(--dq-success-bg); color: var(--dq-success); }
.lv-script-studio__status-chip[data-tone="warning"] { background: var(--dq-warning-bg); color: var(--dq-warning); }
.lv-script-studio__status-chip[data-tone="busy"] { background: var(--dq-accent-tint); color: var(--dq-accent); }

.lv-script-studio__view-switch { display: inline-flex; gap: 2px; padding: 3px; border-radius: var(--film-radius-md); background: var(--dq-fill-muted-surface); }
.lv-script-studio__view-switch button { padding: 6px 12px; border: 0; border-radius: var(--film-radius-sm); background: transparent; color: var(--dq-label-secondary); font-size: var(--film-text-xs); font-weight: 500; cursor: pointer; }
.lv-script-studio__view-switch button.is-active { background: var(--dq-bg-elevated); color: var(--dq-accent); box-shadow: var(--dq-shadow-sm); }
.lv-script-studio__actions { display: flex; align-items: center; justify-content: flex-end; flex-wrap: wrap; gap: 8px; margin-left: auto; }

.lv-script-studio__source { display: flex; flex-direction: column; gap: 12px; }
.lv-script-editor { overflow: hidden; border: 1px solid var(--line); border-radius: var(--film-radius-lg); background: var(--panel); box-shadow: var(--dq-shadow-sm); }
.lv-script-editor__bar, .lv-script-editor__foot { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 10px 18px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-script-editor__bar { border-bottom: 1px solid var(--line); }
.lv-script-editor__label { color: var(--ink); font-weight: 600; }
.lv-script-editor__foot { border-top: 1px solid var(--line); min-height: 42px; }
.lv-script-editor__hint { color: var(--dq-warning); text-align: right; }
.lv-script-studio__textarea { display: block; width: 100%; min-height: clamp(420px, calc(100vh - 360px), 900px); padding: 26px 30px; border: 0; background: transparent; color: var(--ink); font-family: var(--font-prose); font-size: 16px; line-height: 1.9; resize: vertical; box-sizing: border-box; }
.lv-script-studio__textarea:focus { outline: none; }
.lv-script-studio__textarea::placeholder { color: var(--dq-label-tertiary); }

.lv-script-progress { display: flex; align-items: center; flex-wrap: wrap; gap: 8px 14px; padding: 10px 14px; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--dq-fill-muted-surface); color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-script-progress__label { color: var(--ink); font-weight: 600; }
.lv-script-progress__step { opacity: .5; }
.lv-script-progress__step.is-done { color: var(--dq-accent); opacity: 1; }
.lv-script-quality-list { margin: 8px 0 0; }

.lv-script-review { display: flex; align-items: center; justify-content: space-between; gap: 20px; padding: 20px; border: 1px solid var(--line); border-radius: var(--film-radius-lg); background: var(--panel); box-shadow: var(--dq-shadow-sm); }
.lv-script-review h3 { margin: 6px 0; }
.lv-script-review p { margin: 4px 0; color: var(--dq-label-secondary); }
.lv-script-review__eyebrow { color: var(--dq-accent); font-size: var(--film-text-xs); font-weight: 700; letter-spacing: .08em; }
.lv-script-review__actions { display: flex; justify-content: flex-end; gap: 8px; flex-wrap: wrap; }
.lv-script-review__issues { color: var(--dq-warning) !important; }

@media (max-width: 900px) {
  .lv-script-studio__top { align-items: flex-start; gap: 12px; }
  .lv-script-studio__actions { margin-left: 0; width: 100%; justify-content: flex-start; }
  .lv-script-studio__textarea { padding: 20px; min-height: 420px; }
}
@media (max-width: 640px) {
  .lv-script-studio__view-switch { align-self: flex-start; }
  .lv-script-review { align-items: stretch; flex-direction: column; }
  .lv-script-review__actions { justify-content: flex-start; }
}
.lv-failed-run__hint { margin: 0 0 8px; }
</style>
