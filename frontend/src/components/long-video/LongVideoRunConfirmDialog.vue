<template>
  <DqDialog
    :open="open"
    class="lv-run-confirm"
    :title="$tt('video.filmRunConfirmTitle')"
    width="min(680px, 94vw)"
    variant="solid"
    @update:open="onOpenChange"
  >
    <div class="lv-run-confirm__layout">
      <header class="lv-run-confirm__head">
        <span class="film-eyebrow">{{ $tt('video.filmRunConfirmKicker') }}</span>
        <h3>{{ title }}</h3>
        <p>{{ blueprintPreview ? $tt('video.filmRunBlueprintLead') : $tt('video.filmRunInstructionHint') }}</p>
      </header>

      <div class="lv-run-confirm__meta">
        <div class="lv-run-confirm__meta-item">
          <small>{{ $tt('video.filmRunModel') }}</small>
          <strong :title="shownModel">{{ shownModel || $tt('video.filmRunModelDefault') }}</strong>
        </div>
        <div class="lv-run-confirm__meta-item">
          <small>{{ blueprintPreview ? $tt('video.filmRunSession') : $tt('video.filmRunBudget') }}</small>
          <strong>{{ sessionLabel }}</strong>
        </div>
      </div>

      <div class="lv-run-confirm__body">
        <div v-if="warning" class="lv-run-confirm__warning" role="alert">{{ warning }}</div>
        <div v-for="note in packet?.warnings ?? []" :key="note" class="lv-run-confirm__warning" role="alert">{{ note }}</div>

        <div v-if="lastError || packet?.lastError" class="lv-run-confirm__error" role="alert">
          <strong>{{ $tt('video.filmRunPreviousError') }}</strong>
          <p>{{ lastError || packet?.lastError }}</p>
        </div>

        <p v-if="loading" class="lv-run-confirm__loading">{{ $tt('video.filmRunBuildingPreview') }}</p>
        <div v-else-if="error" class="lv-run-confirm__preview-error" role="alert">
          <p>{{ error }}</p>
          <button type="button" @click="loadPreview">{{ $tt('video.filmRetry') }}</button>
        </div>
        <template v-else-if="packet">
          <section v-if="blueprintPreview" class="lv-run-confirm__turns">
            <p class="lv-run-confirm__lead">{{ $tt('video.filmRunBlueprintTurns') }}</p>
            <ol>
              <li v-for="turn in packet.turns" :key="turn.id">
                <details class="lv-run-confirm__block">
                  <summary>
                    <span class="lv-run-confirm__turn-head">
                      <span class="lv-run-confirm__block-label">{{ turnLabel(turn.id) }}</span>
                      <span>{{ turn.skill }} · {{ turn.tools.filter((tool) => tool.startsWith('gate_') || tool.startsWith('compile_')).join(' · ') }}</span>
                    </span>
                    <small class="lv-run-confirm__block-meta">{{ formatBytes(turn.goal.length) }}</small>
                  </summary>
                  <div class="lv-run-confirm__prompt">
                    <div class="lv-run-confirm__system">
                      <small>{{ $tt('video.filmRunTurnUser') }}</small>
                    </div>
                    <pre>{{ turn.goal }}</pre>
                  </div>
                </details>
              </li>
            </ol>
            <p v-if="packet.script" class="lv-run-confirm__script">
              {{ $tt('video.filmRunScriptChars', { n: packet.script.chars }) }}
            </p>
            <details
              v-for="block in scriptBlocks"
              :key="block.id"
              class="lv-run-confirm__block lv-run-confirm__script-block"
            >
              <summary>
                <span class="lv-run-confirm__block-label">{{ block.label }}</span>
                <small class="lv-run-confirm__block-meta">
                  <template v-if="block.source">{{ block.source }} · </template>{{ formatBytes(block.bytes) }}
                </small>
              </summary>
              <pre>{{ block.content || '—' }}</pre>
            </details>
          </section>

          <details v-else class="lv-run-confirm__advanced">
            <summary>
              <span>{{ $tl('promptPreview') }}</span>
              <small>{{ $tt('video.filmRunContextSize', { n: previewBlockCount, kb: totalKilobytes }) }}</small>
            </summary>
            <div class="lv-run-confirm__blocks">
              <details
                v-for="block in contextBlocks"
                :key="block.id"
                class="lv-run-confirm__block"
              >
                <summary>
                  <span class="lv-run-confirm__block-label">{{ block.label }}</span>
                  <small class="lv-run-confirm__block-meta">
                    <template v-if="block.source">{{ block.source }} · </template>{{ formatBytes(block.bytes) }}
                  </small>
                </summary>
                <pre>{{ block.content || '—' }}</pre>
              </details>

              <details
                v-for="call in legacyCalls"
                :key="call.id"
                class="lv-run-confirm__block"
              >
                <summary>
                  <span class="lv-run-confirm__block-label">{{ call.label }}</span>
                  <small class="lv-run-confirm__block-meta">{{ formatBytes(call.system.length + call.user.length) }}</small>
                </summary>
                <div class="lv-run-confirm__prompt">
                  <div class="lv-run-confirm__system">
                    <small>{{ $tt('video.filmRunSystemPrompt') }}</small>
                    <p>{{ call.system }}</p>
                  </div>
                  <pre>{{ call.user }}</pre>
                </div>
              </details>
            </div>
          </details>
        </template>
      </div>

      <div class="lv-run-confirm__foot">
        <section v-if="showInstruction" class="lv-run-confirm__instruction">
          <label for="film-run-instruction">{{ $tt('video.filmRunInstruction') }}</label>
          <p v-if="blueprintPreview" class="lv-run-confirm__instruction-hint">
            {{ $tt('video.filmRunInstructionStoryOnlyHint') }}
          </p>
          <textarea
            id="film-run-instruction"
            v-model="instruction"
            rows="3"
            :placeholder="$tt('video.filmRunInstructionPlaceholder')"
            :disabled="loading || running"
            spellcheck="false"
          />
          <div v-if="instruction.trim()" class="lv-run-confirm__instruction-foot">
            <span>{{ blueprintPreview ? $tt('video.filmRunInstructionStoryOnly') : $tt('video.filmRunInstructionIncluded') }}</span>
            <button type="button" class="lv-run-confirm__refresh" :disabled="loading || running" @click="loadPreview">
              {{ $tt('video.filmRunRefreshPreview') }}
            </button>
          </div>
        </section>

        <footer class="lv-run-confirm__actions">
          <span>{{ sessionLabel }}</span>
          <DqButton type="text" :disabled="running" @click="emit('cancel')">{{ $tt('common.cancel') }}</DqButton>
          <DqButton type="primary" :loading="running" :disabled="loading || Boolean(error) || !packet" @click="confirmRun">
            {{ confirmLabel || $tt('video.filmRunConfirmAction') }}
          </DqButton>
        </footer>
      </div>
    </div>
  </DqDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ScriptRunPreview } from '@/types';
import { api } from '@/utils/api';
import { taskReviewLabel, type TaskReviewLabelKey } from './taskReviewLabels';

const props = withDefaults(defineProps<{
  open: boolean;
  title: string;
  confirmLabel?: string;
  modelLabel?: string;
  lastError?: string;
  warning?: string;
  resumeStage?: string;
  showInstruction?: boolean;
  running?: boolean;
  previewRequest?: (instruction: string) => Promise<ScriptRunPreview>;
  buildRequest: (instruction: string) => Record<string, unknown>;
}>(), {
  confirmLabel: '',
  modelLabel: '',
  lastError: '',
  warning: '',
  resumeStage: '',
  showInstruction: false,
  running: false,
});

const emit = defineEmits<{
  (e: 'confirm', instruction: string): void;
  (e: 'cancel'): void;
}>();

const { t: $tt, locale } = useI18n();
const packet = ref<ScriptRunPreview | null>(null);
const loading = ref(false);
const error = ref('');
const instruction = ref('');
let requestSerial = 0;

function $tl(key: TaskReviewLabelKey): string {
  return taskReviewLabel(locale.value, key);
}

const blueprintPreview = computed(() => Boolean(packet.value?.turns?.length));
const shownModel = computed(() => packet.value?.model || props.modelLabel || '');
const contextBlocks = computed(() =>
  (packet.value?.blocks ?? []).filter((block) => block.id !== 'instructions'),
);
const scriptBlocks = computed(() =>
  contextBlocks.value.filter((block) => block.id === 'script'),
);
const legacyCalls = computed(() => (blueprintPreview.value ? [] : packet.value?.calls ?? []));
const previewBlockCount = computed(() =>
  contextBlocks.value.length + (packet.value?.turns?.length ?? 0) + legacyCalls.value.length,
);
const totalKilobytes = computed(() => {
  const bytes = contextBlocks.value.reduce((sum, block) => sum + block.bytes, 0)
    + (packet.value?.turns ?? []).reduce((sum, turn) => sum + turn.goal.length, 0)
    + legacyCalls.value.reduce((sum, call) => sum + call.system.length + call.user.length, 0);
  return (bytes / 1024).toFixed(1);
});
const sessionLabel = computed(() => {
  if (!packet.value) return loading.value ? $tt('video.filmRunBuildingPreview') : '…';
  if (blueprintPreview.value) {
    return $tt('video.filmRunSessionCount', {
      turns: packet.value.policy.turns ?? packet.value.turns?.length ?? 4,
      steps: packet.value.policy.maxStepsPerTurn ?? 160,
    });
  }
  return $tt('video.filmRunBudgetCount', { n: packet.value.policy.maxCalls });
});

function turnLabel(id: string): string {
  const key = `video.filmRunTurn_${id}` as 'video.filmRunTurn_story';
  const label = $tt(key);
  return label === key ? id : label;
}

function formatBytes(bytes: number): string {
  return bytes >= 1024 ? `${(bytes / 1024).toFixed(1)} KB` : `${bytes} B`;
}

async function loadPreview() {
  const serial = ++requestSerial;
  loading.value = true;
  error.value = '';
  packet.value = null;
  try {
    const body = props.buildRequest(instruction.value.trim());
    const preview = props.previewRequest
      ? await props.previewRequest(instruction.value.trim())
      : await api.gen.scriptParsePreview(body as never);
    if (serial === requestSerial) packet.value = preview;
  } catch (e: unknown) {
    if (serial === requestSerial) error.value = e instanceof Error ? e.message : String(e);
  } finally {
    if (serial === requestSerial) loading.value = false;
  }
}

function confirmRun() {
  if (!packet.value || loading.value || error.value || props.running) return;
  emit('confirm', props.showInstruction ? instruction.value.trim() : '');
}

function onOpenChange(value: boolean) {
  if (!value) emit('cancel');
}

watch(() => props.open, (open) => {
  if (!open) {
    requestSerial += 1;
    instruction.value = '';
    packet.value = null;
    error.value = '';
    return;
  }
  void loadPreview();
}, { immediate: true });
</script>

<style scoped>
.lv-run-confirm__layout {
  display: flex;
  flex-direction: column;
  gap: 0;
  max-height: calc(90dvh - 112px);
  min-height: 0;
  overflow: hidden;
}

.lv-run-confirm__head { flex-shrink: 0; }

.lv-run-confirm__head h3 {
  margin: 7px 0 0;
  font-size: var(--film-text-xl);
  font-weight: 600;
  letter-spacing: -0.02em;
  line-height: 1.35;
  color: var(--dq-label-primary);
}

.lv-run-confirm__head p,
.lv-run-confirm__lead {
  margin: 8px 0 0;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  line-height: 1.6;
}

.lv-run-confirm__meta {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  flex-shrink: 0;
  gap: 24px;
  margin-top: 18px;
  padding: 14px 0;
  border-top: 1px solid var(--dq-border-subtle);
  border-bottom: 1px solid var(--dq-border-subtle);
}

.lv-run-confirm__meta-item {
  display: grid;
  gap: 5px;
  min-width: 0;
}

.lv-run-confirm__meta-item small {
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
}

.lv-run-confirm__meta-item strong {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  font-weight: 500;
}

.lv-run-confirm__body {
  display: flex;
  flex: 1 1 auto;
  min-height: 40px;
  flex-direction: column;
  gap: 12px;
  overflow-y: auto;
  overscroll-behavior: contain;
  margin-top: 16px;
}

.lv-run-confirm__turns ol {
  display: grid;
  gap: 8px;
  margin: 12px 0 0;
  padding: 0;
  list-style: none;
}

.lv-run-confirm__turns li {
  min-width: 0;
}

.lv-run-confirm__turn-head {
  display: grid;
  flex: 1;
  gap: 2px;
  min-width: 0;
}

.lv-run-confirm__turns .lv-run-confirm__block-label {
  color: var(--dq-label-primary);
}

.lv-run-confirm__turn-head span:last-child,
.lv-run-confirm__script {
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
  font-weight: 400;
}

.lv-run-confirm__script { margin: 10px 0 0; }

.lv-run-confirm__script-block { margin-top: 8px; }

.lv-run-confirm__turns .lv-run-confirm__block summary::before {
  content: '›';
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-lg);
  transition: transform .15s;
}

.lv-run-confirm__turns .lv-run-confirm__block[open] summary::before { transform: rotate(90deg); }

.lv-run-confirm__warning {
  padding: 10px 12px;
  border-radius: var(--film-radius-sm);
  background: var(--dq-accent-tint);
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  line-height: 1.55;
}

.lv-run-confirm__error {
  padding: 12px 14px;
  border: 1px solid color-mix(in srgb, var(--dq-danger) 22%, transparent);
  border-radius: var(--film-radius-sm);
  background: color-mix(in srgb, var(--dq-danger) 5%, transparent);
}

.lv-run-confirm__error strong {
  color: var(--dq-danger);
  font-size: var(--film-text-xs);
  font-weight: 600;
}

.lv-run-confirm__error p {
  margin: 6px 0 0;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  line-height: 1.65;
  overflow-wrap: anywhere;
}

.lv-run-confirm__loading,
.lv-run-confirm__preview-error {
  margin: 0;
  padding: 14px 0;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
}

.lv-run-confirm__preview-error p {
  margin: 0 0 8px;
  overflow-wrap: anywhere;
  color: var(--dq-danger);
}

.lv-run-confirm__preview-error button {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--film-accent);
  font-size: var(--film-text-xs);
  cursor: pointer;
}

.lv-run-confirm__advanced {
  border-top: 1px solid var(--dq-border-subtle);
  border-bottom: 1px solid var(--dq-border-subtle);
}

.lv-run-confirm__advanced > summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 0;
  cursor: pointer;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  list-style: none;
}

.lv-run-confirm__advanced > summary::-webkit-details-marker { display: none; }
.lv-run-confirm__advanced > summary > span { display: inline-flex; align-items: center; gap: 8px; }
.lv-run-confirm__advanced > summary > span::before { content: '›'; color: var(--dq-label-tertiary); font-size: var(--film-text-lg); transition: transform .15s; }
.lv-run-confirm__advanced[open] > summary > span::before { transform: rotate(90deg); }

.lv-run-confirm__advanced > summary small {
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
}

.lv-run-confirm__blocks {
  display: grid;
  gap: 8px;
  padding-bottom: 12px;
}

.lv-run-confirm__block {
  overflow: hidden;
  border: 1px solid var(--dq-border-subtle);
  border-radius: var(--film-radius-sm);
  background: var(--dq-bg-base);
}

.lv-run-confirm__block summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px;
  cursor: pointer;
  color: var(--dq-label-primary);
  list-style: none;
}

.lv-run-confirm__block summary::-webkit-details-marker { display: none; }

.lv-run-confirm__block-label {
  font-size: var(--film-text-xs);
  font-weight: 600;
}

.lv-run-confirm__block-meta {
  flex-shrink: 0;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
  font-weight: 400;
}

.lv-run-confirm__block > pre {
  max-height: 240px;
  margin: 0;
  padding: 12px;
  overflow: auto;
  border-top: 1px solid var(--film-line);
  background: var(--film-inset);
  color: var(--dq-label-secondary);
  font: var(--film-text-2xs)/1.7 ui-monospace, var(--dq-font-mono), monospace;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.lv-run-confirm__prompt {
  display: grid;
  gap: 10px;
  padding: 0 12px 12px;
  border-top: 1px solid var(--film-line);
}

.lv-run-confirm__system {
  margin-top: 10px;
  padding: 12px 14px;
  border-radius: var(--film-radius-sm);
  background: var(--dq-accent-tint);
}

.lv-run-confirm__system small {
  color: var(--film-accent);
  font-size: var(--film-text-2xs);
  font-weight: 700;
}

.lv-run-confirm__system p {
  margin: 6px 0 0;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  line-height: 1.7;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.lv-run-confirm__prompt > pre {
  max-height: 220px;
  margin: 0;
  padding: 12px;
  overflow: auto;
  border-radius: var(--film-radius-sm);
  background: var(--film-inset);
  color: var(--dq-label-secondary);
  font: var(--film-text-2xs)/1.7 ui-monospace, var(--dq-font-mono), monospace;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.lv-run-confirm__foot {
  flex-shrink: 0;
  padding-top: 16px;
  background: var(--dq-bg-base);
}

.lv-run-confirm__instruction > label {
  display: block;
  margin-bottom: 8px;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  font-weight: 500;
}

.lv-run-confirm__instruction-hint {
  margin: -2px 0 8px;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
  line-height: 1.55;
}

.lv-run-confirm__instruction textarea {
  width: 100%;
  min-height: 68px;
  max-height: 160px;
  padding: 10px 12px;
  border: 1px solid var(--dq-border-strong);
  border-radius: var(--film-radius-sm);
  outline: none;
  background: var(--dq-bg-base);
  color: var(--dq-label-primary);
  box-sizing: border-box;
  font: var(--film-text-sm)/1.65 var(--dq-font-sans);
  resize: vertical;
}

.lv-run-confirm__instruction textarea:focus {
  border-color: var(--dq-glass-control-border-focus);
  box-shadow: var(--dq-glass-control-focus-ring);
}

.lv-run-confirm__instruction-foot {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px 14px;
  margin-top: 8px;
}

.lv-run-confirm__instruction-foot > span {
  color: var(--film-accent);
  font-size: var(--film-text-2xs);
}

.lv-run-confirm__refresh {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--film-accent);
  font-size: var(--film-text-2xs);
  cursor: pointer;
}

.lv-run-confirm__actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 16px;
  padding-top: 14px;
  border-top: 1px solid var(--dq-border-subtle);
}

.lv-run-confirm__actions > span {
  margin-right: auto;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
}

@media (max-width: 620px) {
  .lv-run-confirm__meta { gap: 16px; }
  .lv-run-confirm__actions > span { display: none; }
}
</style>
