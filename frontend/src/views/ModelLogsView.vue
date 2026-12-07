<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { api, type ModelCallLog, type ModelCallRun } from '@/utils/api';
import { toast } from '@/utils/feedback';
import FilmPageHeader from '@/components/shell/FilmPageHeader.vue';

type KindTab = 'llm' | 'image' | 'video';
type CellKey = 'time' | 'operation' | 'model' | 'cache' | 'tokens' | 'prompt' | 'refs' | 'final' | 'preview' | 'fields' | 'task' | 'duration' | 'status';
type ColumnDef = { key: CellKey; label: string; track: string };
type SummaryCard = { label: string; value: string; hint: string };
type KeyField = { label: string; value: string };

const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const jobId = ref(typeof route.query.job_id === 'string' ? route.query.job_id : '');
const logs = ref<ModelCallLog[]>([]);
/** LLM 运行：一次解析（或其它多轮操作）一行，含内部每次调用。 */
const runs = ref<ModelCallRun[]>([]);
const loading = ref(true);
const ALL = '__all__';
const kind = ref<KindTab>('llm');
const model = ref(ALL);
const status = ref(ALL);
const query = ref('');
const expanded = ref('');
const expandedLog = ref<ModelCallLog | null>(null);
const expandedRunId = ref('');
const expandedCallId = ref('');

const KIND_LABEL_KEYS: Record<string, string> = { llm: 'kind_llm', image: 'kind_image', video: 'kind_video', audio: 'kind_audio' };
const STATUS_IDS = ['completed', 'failed', 'running', 'queued', 'cancelled'];

const kindCounts = computed(() => logs.value.reduce((counts, item) => {
  if (item.kind === 'image' || item.kind === 'video') counts[item.kind] += 1;
  return counts;
}, { llm: runs.value.length, image: 0, video: 0 }));

const tabs = computed(() => [
  { id: 'llm' as KindTab, label: t('modelLogs.tabLlm'), count: kindCounts.value.llm },
  { id: 'image' as KindTab, label: t('modelLogs.tabImage'), count: kindCounts.value.image },
  { id: 'video' as KindTab, label: t('modelLogs.tabVideo'), count: kindCounts.value.video },
]);

const models = computed(() => {
  const ids = kind.value === 'llm'
    ? runs.value.flatMap((run) => run.models)
    : logs.value.filter((item) => item.kind === kind.value).map((item) => item.model);
  return [...new Set(ids.filter(Boolean))].sort();
});
const filtered = computed(() => logs.value.filter((item) => {
  if (item.kind !== kind.value) return false;
  if (model.value !== ALL && item.model !== model.value) return false;
  if (status.value !== ALL && item.status !== status.value) return false;
  if (jobId.value && item.job_id !== jobId.value) return false;
  const haystack = `${item.episode_title} ${item.episode_id} ${item.model} ${item.provider} ${item.operation} ${item.task_id} ${item.job_id} ${item.error}`.toLowerCase();
  return !query.value || haystack.includes(query.value.toLowerCase());
}));

/** Runs filter on the aggregated row, its models, its steps and its error. */
const filteredRuns = computed(() => runs.value.filter((run) => {
  if (model.value !== ALL && !run.models.includes(model.value)) return false;
  if (status.value !== ALL && run.status !== status.value) return false;
  if (jobId.value && !run.calls.some((call) => call.job_id === jobId.value)) return false;
  if (!query.value) return true;
  const haystack = [run.episode_title, run.episode_id, run.series_title, run.operation, run.error, run.id,
    ...run.models, ...run.steps.map((step) => step.name)].join(' ').toLowerCase();
  return haystack.includes(query.value.toLowerCase());
}));
/** The LLM tab counts runs; the media tab counts provider calls. */
const visibleCount = computed(() => (kind.value === 'llm' ? filteredRuns.value.length : filtered.value.length));

/** Each model type owns its table: LLM adds cache, image adds previews. */
const columns = computed<ColumnDef[]>(() => {
  const time: ColumnDef = { key: 'time', label: t('modelLogs.seriesEpisode'), track: '1.1fr' };
  const operation: ColumnDef = { key: 'operation', label: t('modelLogs.kindTarget'), track: '.95fr' };
  const modelColumn: ColumnDef = { key: 'model', label: t('modelLogs.model'), track: '1.2fr' };
  const duration: ColumnDef = { key: 'duration', label: t('modelLogs.callDuration'), track: '.5fr' };
  const statusColumn: ColumnDef = { key: 'status', label: t('modelLogs.status'), track: '.55fr' };
  if (kind.value === 'llm') {
    return [
      time, operation, modelColumn,
      { key: 'tokens', label: t('modelLogs.inputOutput'), track: '1fr' },
      duration, statusColumn,
    ];
  }
  return [
    time, operation, modelColumn,
    { key: 'prompt', label: t('modelLogs.prompt'), track: '1.6fr' },
    { key: 'refs', label: t('modelLogs.refImages'), track: '.5fr' },
    { key: 'final', label: kind.value === 'video' ? t('modelLogs.finalVideo') : t('modelLogs.finalImages'), track: '.62fr' },
    duration, statusColumn,
  ];
});
const gridTemplate = computed(() => `${columns.value.map((column) => column.track).join(' ')} 20px`);

const runTotals = computed(() => filteredRuns.value.reduce((total, run) => ({
  runs: total.runs + 1,
  calls: total.calls + run.call_count,
  input: total.input + run.input_tokens,
  output: total.output + run.output_tokens,
  cacheRead: total.cacheRead + run.cache_read_tokens,
  cacheCreation: total.cacheCreation + run.cache_creation_tokens,
  duration: total.duration + run.duration_ms,
}), { runs: 0, calls: 0, input: 0, output: 0, cacheRead: 0, cacheCreation: 0, duration: 0 }));

const summaryCards = computed<SummaryCard[]>(() => {
  const items = filtered.value;
  const totals = items.reduce((total, item) => ({
    input: total.input + (item.input_tokens || 0),
    output: total.output + (item.output_tokens || 0),
    cacheRead: total.cacheRead + (item.cache_read_tokens || 0),
    cacheCreation: total.cacheCreation + (item.cache_creation_tokens || 0),
    completed: total.completed + Number(item.status === 'completed'),
    running: total.running + Number(item.status === 'running' || item.status === 'queued'),
    failed: total.failed + Number(item.status === 'failed'),
    duration: total.duration + (item.duration_ms || 0),
  }), { input: 0, output: 0, cacheRead: 0, cacheCreation: 0, completed: 0, running: 0, failed: 0, duration: 0 });
  if (kind.value === 'llm') {
    const run = runTotals.value;
    const rate = run.cacheRead > 0 && run.input > 0 ? `${Math.round((run.cacheRead / run.input) * 100)}%` : '—';
    return [
      { label: t('modelLogs.runs'), value: run.runs.toLocaleString(), hint: t('modelLogs.runCallsHint', { n: run.calls }) },
      { label: t('modelLogs.inputTokens'), value: run.input.toLocaleString(), hint: t('modelLogs.tokenHint') },
      { label: t('modelLogs.outputTokens'), value: run.output.toLocaleString(), hint: t('modelLogs.tokenHint') },
      { label: t('modelLogs.cacheHit'), value: run.cacheRead > 0 ? `${run.cacheRead.toLocaleString()} / ${rate}` : '—', hint: run.cacheRead > 0 ? t('modelLogs.cacheOfInput', { rate }) : t('modelLogs.noCacheData') },
      { label: t('modelLogs.duration'), value: formatDuration(run.duration), hint: t('modelLogs.providerDuration') },
    ];
  }
  return [
    { label: t('modelLogs.records'), value: items.length.toLocaleString(), hint: t('modelLogs.currentFilter') },
    { label: t('modelLogs.completed'), value: totals.completed.toLocaleString(), hint: t('modelLogs.completedHint') },
    { label: t('modelLogs.inProgress'), value: totals.running.toLocaleString(), hint: t('modelLogs.inProgressHint') },
    { label: t('modelLogs.failed'), value: totals.failed.toLocaleString(), hint: t('modelLogs.failedHint') },
    { label: t('modelLogs.duration'), value: formatDuration(totals.duration), hint: t('modelLogs.providerDuration') },
  ];
});

async function load() {
  loading.value = true;
  try {
    const [calls, runRows] = await Promise.all([api.modelLogs.list(), api.modelLogs.runs()]);
    logs.value = calls;
    runs.value = runRows;
    syncExpanded();
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    loading.value = false;
  }
}
async function toggleExpand(item: ModelCallLog) {
  if (expanded.value === item.id) {
    expanded.value = '';
    expandedLog.value = null;
    return;
  }
  expanded.value = item.id;
  expandedLog.value = null;
  try {
    expandedLog.value = await api.modelLogs.get(item.id);
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  }
}
function toggleRun(run: ModelCallRun) {
  expandedRunId.value = expandedRunId.value === run.id ? '' : run.id;
  expandedCallId.value = '';
}
function toggleCall(id: string) {
  expandedCallId.value = expandedCallId.value === id ? '' : id;
}
/** Drop an expanded run/call when a refresh no longer returns it. */
function syncExpanded() {
  if (expandedRunId.value && !runs.value.some((run) => run.id === expandedRunId.value)) {
    expandedRunId.value = '';
    expandedCallId.value = '';
  }
}
function reset() {
  model.value = ALL;
  status.value = ALL;
  query.value = '';
  clearJobFilter();
}
function clearJobFilter() {
  if (!jobId.value) return;
  jobId.value = '';
  if (route.query.job_id) void router.replace({ query: { ...route.query, job_id: undefined } });
}
function selectKind(next: KindTab) {
  if (kind.value === next) return;
  kind.value = next;
  model.value = ALL;
  expanded.value = '';
  expandedLog.value = null;
  expandedCallId.value = '';
}
function kindLabel(value: string) {
  const key = KIND_LABEL_KEYS[value];
  return key ? t(`modelLogs.${key}`) : value || t('modelLogs.unknownKind');
}
function statusLabel(value: string) {
  return STATUS_IDS.includes(value) ? t(`modelLogs.${value}`) : value || '—';
}
function formatDate(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}
function formatDuration(value: number) {
  if (!value) return '—';
  return value < 1000 ? `${value}ms` : `${(value / 1000).toFixed(1)}s`;
}
function asText(value: unknown): string {
  if (value === null || value === undefined || value === '') return '';
  if (Array.isArray(value)) return value.map(asText).join(' → ');
  if (typeof value === 'object') return JSON.stringify(value);
  return String(value);
}
function requestValue(item: ModelCallLog, key: string): string {
  return asText(item.request?.[key]);
}
function cacheStat(item: ModelCallLog) {
  const read = item.cache_read_tokens || 0;
  const creation = item.cache_creation_tokens || 0;
  const input = item.input_tokens || 0;
  return { read, creation, input, rate: input > 0 ? read / input : 0, hasData: read > 0 || creation > 0 };
}
function llmFields(item: ModelCallLog): KeyField[] {
  const fields: KeyField[] = [];
  const push = (label: string, value: unknown) => {
    const text = asText(value);
    if (text) fields.push({ label, value: text });
  };
  push(t('modelLogs.inputTokens'), (item.input_tokens || 0).toLocaleString());
  push(t('modelLogs.outputTokens'), (item.output_tokens || 0).toLocaleString());
  const cache = cacheStat(item);
  if (cache.hasData) {
    push(t('modelLogs.cacheRead'), cache.read.toLocaleString());
    push(t('modelLogs.cacheCreation'), cache.creation.toLocaleString());
  }
  push(t('modelLogs.messages'), item.request?.messages);
  push(t('modelLogs.tools'), item.request?.tools);
  push(t('modelLogs.maxTokens'), item.request?.max_tokens);
  push(t('modelLogs.temperature'), item.request?.temperature);
  push(t('modelLogs.thinkingMode'), item.request?.thinking_mode);
  return fields;
}
function mediaFields(item: ModelCallLog): KeyField[] {
  const fields: KeyField[] = [];
  const push = (label: string, value: string) => {
    if (value) fields.push({ label, value });
  };
  push(t('modelLogs.size'), requestValue(item, 'size'));
  push(t('modelLogs.resolution'), requestValue(item, 'resolution'));
  push(t('modelLogs.ratio'), requestValue(item, 'ratio'));
  const seconds = Number(item.request?.duration_sec ?? item.request?.duration);
  if (Number.isFinite(seconds) && seconds > 0) fields.push({ label: t('modelLogs.durationSec'), value: `${seconds}s` });
  push(t('modelLogs.fps'), requestValue(item, 'fps'));
  push(t('modelLogs.numFrames'), requestValue(item, 'num_frames'));
  push(t('modelLogs.seed'), requestValue(item, 'seed'));
  const count = requestValue(item, 'n');
  if (count) fields.push({ label: t('modelLogs.count'), value: `×${count}` });
  push(t('modelLogs.semantic'), requestValue(item, 'generation_semantic'));
  return fields;
}
function keyFields(item: ModelCallLog): KeyField[] {
  return item.kind === 'llm' ? llmFields(item) : mediaFields(item);
}
function tableFields(item: ModelCallLog): KeyField[] {
  return keyFields(item).slice(0, 3);
}
function assetIds(item?: ModelCallLog | null): string[] {
  const raw = item?.response?.asset_ids;
  return Array.isArray(raw) ? raw.map(String).filter(Boolean) : [];
}
function promptText(item: ModelCallLog): string {
  const value = item.request?.prompt;
  return typeof value === 'string' ? value.trim() : '';
}
/** Only Film ids resolve through /api/assets; staged provider ids are skipped. */
function referenceIds(item?: ModelCallLog | null): string[] {
  const raw = item?.request?.film_reference_asset_ids
    ?? item?.request?.reference_images
    ?? item?.request?.reference_asset_ids;
  return Array.isArray(raw) ? raw.map(String).filter((id) => id.startsWith('fas_')) : [];
}
function assetThumb(id: string) {
  return `/api/assets/${encodeURIComponent(id)}/thumbnail`;
}
function assetFile(id: string) {
  return `/api/assets/${encodeURIComponent(id)}/file`;
}
function hideBrokenImage(event: Event) {
  const img = event.target as HTMLImageElement;
  img.style.display = 'none';
}
function responseFields(item: ModelCallLog): KeyField[] {
  const fields: KeyField[] = [];
  const push = (label: string, value: string) => {
    if (value) fields.push({ label, value });
  };
  if (item.kind === 'llm') {
    push(t('modelLogs.contentChars'), asText(item.response?.content_chars));
    push(t('modelLogs.reasoningChars'), asText(item.response?.reasoning_chars));
    push(t('modelLogs.toolCalls'), asText(item.response?.tool_calls));
    return fields;
  }
  push(t('modelLogs.nativeStatus'), asText(item.response?.status));
  const assets = assetIds(item);
  if (assets.length) fields.push({ label: t('modelLogs.assetCount'), value: String(assets.length) });
  push(t('modelLogs.taskId'), asText(item.response?.id));
  return fields;
}
function shortId(value?: string) {
  if (!value) return '';
  return value.length > 16 ? `${value.slice(0, 8)}…${value.slice(-6)}` : value;
}
const OPERATION_LABEL_KEYS: Record<string, string> = {
  script_pipeline: 'opScriptPipeline',
  cast_identity: 'opCastIdentity',
  cast_wardrobe: 'opCastWardrobe',
  scene_ref: 'opSceneRef',
  prop_ref: 'opPropRef',
  keyframe: 'opKeyframe',
  segment: 'opSegment',
  preview_frame: 'opPreviewFrame',
  audio: 'opAudio',
  video: 'opVideo',
};
/** Type column mirrors danmo-novel: the business operation, not the modality. */
function operationLabel(item: ModelCallLog): string {
  const key = OPERATION_LABEL_KEYS[item.operation];
  return key ? t(`modelLogs.${key}`) : (item.operation || kindLabel(item.kind));
}
/** Target column: shot / group / entity, then pipeline phase, then scope. */
function callTarget(item: ModelCallLog): string {
  const shot = requestValue(item, 'long_video_shot_id');
  if (shot) return shot;
  const shots = item.request?.shot_ids;
  if (Array.isArray(shots) && shots.length) {
    return shots.length === 1 ? String(shots[0]) : t('modelLogs.shotCount', { n: shots.length });
  }
  const group = requestValue(item, 'group_id');
  if (group) return shortId(group);
  const entityTargets: Array<[string, string]> = [
    ['cast_character_id', 'characterTarget'],
    ['cast_look_id', 'lookTarget'],
    ['scene_id', 'sceneTarget'],
    ['scene_look_id', 'sceneLookTarget'],
    ['prop_id', 'propTarget'],
  ];
  for (const [field, labelKey] of entityTargets) {
    const value = requestValue(item, field);
    if (value) return `${t(`modelLogs.${labelKey}`)} ${shortId(value)}`;
  }
  const phase = requestValue(item, 'long_video_phase');
  if (phase && phase !== item.operation) return phase;
  if (item.episode_id) return t('modelLogs.wholeEpisode');
  if (item.series_id) return t('modelLogs.seriesLevel');
  return '—';
}
/** 剧 / 集 column: a resolved title, else the raw scope id, never a vague word. */
function scopeLabel(seriesTitle?: string, episodeTitle?: string, seriesID?: string, episodeID?: string): string {
  const series = seriesTitle?.trim();
  const episode = episodeTitle?.trim();
  if (series && episode) return `${series} · ${episode}`;
  if (episode) return episode;
  if (series) return `${series} · ${t('modelLogs.seriesLevel')}`;
  if (episodeID) return t('modelLogs.unknownEpisode', { id: shortId(episodeID) });
  if (seriesID) return t('modelLogs.unknownSeries', { id: shortId(seriesID) });
  return t('modelLogs.unscoped');
}
function episodeLabel(item: ModelCallLog): string {
  return scopeLabel(item.series_title, item.episode_title, item.series_id, item.episode_id);
}
const STEP_LABEL_KEYS: Record<string, string> = {
  source: 'stepSource',
  story_scenes: 'stepStoryScenes',
  story_review: 'stepStoryReview',
  story_repair: 'stepStoryRepair',
  direction_scenes: 'stepDirectionScenes',
  direction_shots: 'stepDirectionShots',
  direction_execution: 'stepDirectionExecution',
  direction_review: 'stepDirectionReview',
  direction_repair: 'stepDirectionRepair',
  blueprint: 'stepBlueprint',
};
/** Stage/pass path ("direction_scenes/direction_shots") → readable label. */
function stepLabel(name: string): string {
  const value = (name || '').trim();
  if (!value) return t('modelLogs.stepUnlabeled');
  return value.split('/').map((part) => {
    if (part.startsWith('repair_')) return `${t('modelLogs.stepRepair')} ${part.slice('repair_'.length)}`;
    const key = STEP_LABEL_KEYS[part];
    return key ? t(`modelLogs.${key}`) : part;
  }).join(' / ');
}
function runEpisodeLabel(run: ModelCallRun): string {
  return scopeLabel(run.series_title, run.episode_title, run.series_id, run.episode_id);
}
function runOperationLabel(run: ModelCallRun): string {
  const key = OPERATION_LABEL_KEYS[run.operation];
  return key ? t(`modelLogs.${key}`) : (run.operation || t('modelLogs.kind_llm'));
}
function runSubtitle(run: ModelCallRun): string {
  const parts = [t('modelLogs.runCalls', { n: run.call_count })];
  if (run.steps.length > 1) parts.push(t('modelLogs.runSteps', { n: run.steps.length }));
  return parts.join(' · ');
}
function runModels(run: ModelCallRun): string {
  if (!run.models.length) return '—';
  if (run.models.length === 1) return run.models[0];
  return `${run.models[0]} + ${run.models.length - 1}`;
}
/** The failing round is readable from the collapsed row, not only on expand. */
function shortError(error: string): string {
  const text = (error || '').trim();
  return text.length > 70 ? `${text.slice(0, 70)}…` : text;
}
function runCache(run: ModelCallRun) {
  const read = run.cache_read_tokens || 0;
  const creation = run.cache_creation_tokens || 0;
  const input = run.input_tokens || 0;
  return { read, creation, input, rate: input > 0 ? read / input : 0, hasData: read > 0 || creation > 0 };
}

onMounted(load);
</script>

<template>
  <section class="model-logs-page">
    <FilmPageHeader
      :eyebrow="t('modelLogs.eyebrow')"
      :title="t('modelLogs.title')"
      :lead="t('modelLogs.lead')"
    >
      <template #actions>
        <DqButton @click="load">{{ t('modelLogs.refresh') }}</DqButton>
      </template>
    </FilmPageHeader>

    <div class="model-logs-tabs" role="tablist" :aria-label="t('modelLogs.tabList')">
      <button
        v-for="tab in tabs"
        :key="tab.id"
        type="button"
        role="tab"
        :aria-selected="kind === tab.id"
        :class="{ 'is-active': kind === tab.id }"
        @click="selectKind(tab.id)"
      >
        {{ tab.label }}
        <span>{{ tab.count }}</span>
      </button>
    </div>

    <div class="model-logs-summary-grid">
      <div v-for="card in summaryCards" :key="card.label" class="model-logs-summary">
        <small>{{ card.label }}</small><strong>{{ card.value }}</strong><span>{{ card.hint }}</span>
      </div>
    </div>

    <div class="model-logs-filters">
      <DqSelect
        class="model-logs-filter"
        size="sm"
        :aria-label="t('modelLogs.model')"
        :model-value="model"
        @update:model-value="(value: unknown) => (model = String(value ?? ALL))"
      >
        <DqOption :value="ALL" :label="t('modelLogs.allModels')" />
        <DqOption v-for="id in models" :key="id" :value="id" :label="id" />
      </DqSelect>
      <DqSelect
        class="model-logs-filter"
        size="sm"
        :aria-label="t('modelLogs.status')"
        :model-value="status"
        @update:model-value="(value: unknown) => (status = String(value ?? ALL))"
      >
        <DqOption :value="ALL" :label="t('modelLogs.allStatuses')" />
        <DqOption v-for="id in STATUS_IDS" :key="id" :value="id" :label="t(`modelLogs.${id}`)" />
      </DqSelect>
      <DqInput
        v-model="query"
        class="model-logs-search"
        size="sm"
        :placeholder="t('modelLogs.search')"
        :aria-label="t('modelLogs.search')"
      />
      <button v-if="jobId" type="button" class="model-logs-job-chip" @click="clearJobFilter">
        {{ t('modelLogs.jobFilter', { job: jobId }) }} ×
      </button>
      <DqButton size="sm" @click="reset">{{ t('modelLogs.reset') }}</DqButton>
    </div>

    <div v-if="loading" class="model-logs-empty">{{ t('modelLogs.loading') }}</div>
    <div v-else-if="!visibleCount" class="model-logs-empty">
      <h2>{{ t('modelLogs.emptyTitle') }}</h2><p>{{ t('modelLogs.emptyLead') }}</p>
    </div>
    <div v-else class="model-logs-table">
      <div class="model-logs-table-header" :style="{ '--log-grid': gridTemplate }">
        <span v-for="column in columns" :key="column.key">{{ column.label }}</span>
        <span></span>
      </div>
      <template v-if="kind === 'llm'">
        <article v-for="run in filteredRuns" :key="run.id" class="model-logs-record">
          <button type="button" class="model-logs-row" :style="{ '--log-grid': gridTemplate }" @click="toggleRun(run)">
            <span>
              <strong :title="runEpisodeLabel(run)">{{ runEpisodeLabel(run) }}</strong>
              <small>{{ formatDate(run.started_at) }}</small>
              <small v-if="run.error" class="model-logs-run-error" :title="run.error">{{ shortError(run.error) }}</small>
            </span>
            <span>
              <strong class="model-logs-kind" data-kind="llm">{{ runOperationLabel(run) }}</strong>
              <small :title="run.id">{{ runSubtitle(run) }}</small>
            </span>
            <span class="model-logs-model" :title="run.models.join(', ')">
              {{ runModels(run) }}
              <small>{{ run.inferred ? t('modelLogs.runInferred') : shortId(run.id) }}</small>
            </span>
            <span class="model-logs-tokens">
              <span class="model-logs-tokens__count"><strong>{{ run.input_tokens.toLocaleString() }}</strong><small> / {{ run.output_tokens.toLocaleString() }}</small></span>
              <em v-if="runCache(run).hasData">{{ t('modelLogs.cache') }} {{ Math.round(runCache(run).rate * 100) }}%</em>
            </span>
            <span>{{ formatDuration(run.duration_ms) }}</span>
            <span class="model-logs-status" :data-status="run.status">{{ statusLabel(run.status) }}</span>
            <span class="model-logs-expand">{{ expandedRunId === run.id ? '−' : '+' }}</span>
          </button>
          <div v-if="expandedRunId === run.id" class="model-logs-details">
            <div v-if="run.error" class="model-logs-error"><strong>{{ t('modelLogs.error') }}</strong><p>{{ run.error }}</p></div>
            <div class="model-logs-meta">
              <span>{{ t('modelLogs.runId') }}：{{ run.id }}</span>
              <span>{{ t('modelLogs.runCalls', { n: run.call_count }) }}</span>
              <span>{{ formatDate(run.started_at) }} → {{ formatDate(run.finished_at) }}</span>
              <span v-if="run.episode_title">{{ t('modelLogs.episode') }}：{{ run.episode_title }}</span>
            </div>
            <section class="model-logs-steps">
              <h3>{{ t('modelLogs.runStepsTitle') }}</h3>
              <div class="model-logs-step-grid">
                <div v-for="(step, index) in run.steps" :key="`${step.name}-${index}`" class="model-logs-step" :data-status="step.status">
                  <strong>{{ stepLabel(step.name) }}</strong>
                  <small>{{ t('modelLogs.runCalls', { n: step.calls }) }}</small>
                  <small>{{ step.input_tokens.toLocaleString() }} / {{ step.output_tokens.toLocaleString() }}</small>
                  <small>{{ formatDuration(step.duration_ms) }} · {{ statusLabel(step.status) }}</small>
                  <em v-if="step.error" :title="step.error">{{ step.error }}</em>
                </div>
              </div>
            </section>
            <section class="model-logs-calls">
              <h3>{{ t('modelLogs.runCallsTitle') }}</h3>
              <div v-for="(call, index) in run.calls" :key="call.id" class="model-logs-call">
                <button type="button" class="model-logs-call__row" @click="toggleCall(call.id)">
                  <span class="model-logs-call__index">#{{ index + 1 }}</span>
                  <span class="model-logs-call__step">
                    {{ stepLabel(call.step || '') }}
                    <em v-if="(call.attempt || 0) > 1">{{ t('modelLogs.attemptN', { n: call.attempt }) }}</em>
                  </span>
                  <span class="model-logs-call__tokens">{{ (call.input_tokens || 0).toLocaleString() }} / {{ (call.output_tokens || 0).toLocaleString() }}</span>
                  <span>{{ formatDuration(call.duration_ms) }}</span>
                  <span class="model-logs-status" :data-status="call.status">{{ statusLabel(call.status) }}</span>
                  <span class="model-logs-expand">{{ expandedCallId === call.id ? '−' : '+' }}</span>
                </button>
                <div v-if="expandedCallId === call.id" class="model-logs-call__detail">
                  <div v-if="call.error" class="model-logs-error"><strong>{{ t('modelLogs.error') }}</strong><p>{{ call.error }}</p></div>
                  <div class="model-logs-meta">
                    <span>{{ t('modelLogs.callId') }}：{{ call.id }}</span>
                    <span>{{ t('modelLogs.model') }}：{{ call.model || '—' }}</span>
                    <span>{{ t('modelLogs.provider') }}：{{ call.provider || '—' }}</span>
                    <span>{{ formatDate(call.created_at) }}</span>
                  </div>
                  <div v-if="keyFields(call).length || responseFields(call).length" class="model-logs-field-grid">
                    <div v-for="field in [...keyFields(call), ...responseFields(call)]" :key="field.label" class="model-logs-field">
                      <span>{{ field.label }}</span><strong>{{ field.value }}</strong>
                    </div>
                  </div>
                </div>
              </div>
            </section>
          </div>
        </article>
      </template>
      <template v-else>
      <article v-for="item in filtered" :key="item.id" class="model-logs-record">
        <button type="button" class="model-logs-row" :style="{ '--log-grid': gridTemplate }" @click="toggleExpand(item)">
          <template v-for="column in columns" :key="column.key">
            <span v-if="column.key === 'time'">
              <strong :title="episodeLabel(item)">{{ episodeLabel(item) }}</strong>
              <small>{{ formatDate(item.created_at) }}</small>
            </span>
            <span v-else-if="column.key === 'operation'">
              <strong class="model-logs-kind" :data-kind="item.kind">{{ operationLabel(item) }}</strong>
              <small :title="callTarget(item)">{{ callTarget(item) }}</small>
            </span>
            <span v-else-if="column.key === 'model'" class="model-logs-model" :title="item.model">
              {{ item.model || '—' }}<small>{{ item.provider || '—' }}</small>
            </span>
            <span v-else-if="column.key === 'tokens'" class="model-logs-tokens">
              <span class="model-logs-tokens__count"><strong>{{ (item.input_tokens || 0).toLocaleString() }}</strong><small> / {{ (item.output_tokens || 0).toLocaleString() }}</small></span>
              <em v-if="cacheStat(item).hasData">{{ t('modelLogs.cache') }} {{ Math.round(cacheStat(item).rate * 100) }}%</em>
            </span>
            <span v-else-if="column.key === 'prompt'" class="model-logs-prompt">
              <span class="model-logs-prompt__text" :title="promptText(item)">{{ promptText(item) || '—' }}</span>
              <span v-if="mediaFields(item).length" class="model-logs-prompt__meta">
                <em v-for="field in mediaFields(item).slice(0, 3)" :key="field.label" :title="`${field.label}: ${field.value}`">{{ field.value }}</em>
              </span>
            </span>
            <span v-else-if="column.key === 'refs'" class="model-logs-preview">
              <template v-if="referenceIds(item).length">
                <img v-for="id in referenceIds(item).slice(0, 2)" :key="id" :src="assetThumb(id)" :alt="id" loading="lazy" @error="hideBrokenImage">
              </template>
              <span v-else>—</span>
            </span>
            <span v-else-if="column.key === 'final'" class="model-logs-preview">
              <template v-if="assetIds(item).length">
                <span v-for="id in assetIds(item).slice(0, 2)" :key="id" class="model-logs-preview__item">
                  <img :src="assetThumb(id)" :alt="id" loading="lazy" @error="hideBrokenImage">
                  <span v-if="item.kind === 'video'" class="model-logs-preview__play" aria-hidden="true">▶</span>
                </span>
              </template>
              <span v-else>—</span>
            </span>
            <span v-else-if="column.key === 'fields'" class="model-logs-field-chips">
              <em v-for="(field, index) in tableFields(item)" :key="index" :title="`${field.label}: ${field.value}`">{{ field.value }}</em>
              <small v-if="!tableFields(item).length">—</small>
            </span>
            <span v-else-if="column.key === 'task'" class="model-logs-task" :title="item.task_id || ''">
              {{ shortId(item.task_id) || '—' }}
            </span>
            <span v-else-if="column.key === 'duration'">{{ formatDuration(item.duration_ms) }}</span>
            <span v-else-if="column.key === 'status'" class="model-logs-status" :data-status="item.status">{{ statusLabel(item.status) }}</span>
          </template>
          <span class="model-logs-expand">{{ expanded === item.id ? '−' : '+' }}</span>
        </button>
        <div v-if="expanded === item.id" class="model-logs-details">
          <template v-if="expandedLog && expandedLog.id === item.id">
            <div v-if="expandedLog.error" class="model-logs-error"><strong>{{ t('modelLogs.error') }}</strong><p>{{ expandedLog.error }}</p></div>
            <div class="model-logs-meta">
              <span>{{ t('modelLogs.callId') }}：{{ expandedLog.id }}</span>
              <span>{{ t('modelLogs.provider') }}：{{ expandedLog.provider || '—' }}</span>
              <span v-if="expandedLog.episode_title">{{ t('modelLogs.episode') }}：{{ expandedLog.episode_title }}</span>
              <span v-if="expandedLog.job_id">{{ t('modelLogs.jobId') }}：{{ expandedLog.job_id }}</span>
              <span v-if="expandedLog.task_id">{{ t('modelLogs.taskId') }}：{{ expandedLog.task_id }}</span>
            </div>
            <div v-if="(expandedLog.kind === 'image' || expandedLog.kind === 'video') && promptText(expandedLog)" class="model-logs-prompt-detail">
              <h3>{{ t('modelLogs.prompt') }}</h3>
              <p>{{ promptText(expandedLog) }}</p>
            </div>
            <div v-if="(expandedLog.kind === 'image' || expandedLog.kind === 'video') && (referenceIds(expandedLog).length || assetIds(expandedLog).length)" class="model-logs-image-groups">
              <section v-if="referenceIds(expandedLog).length">
                <h3>{{ t('modelLogs.refImages') }}</h3>
                <div class="model-logs-previews">
                  <a v-for="id in referenceIds(expandedLog)" :key="id" :href="assetFile(id)" target="_blank" rel="noreferrer" :title="id">
                    <img :src="assetThumb(id)" :alt="id" loading="lazy" @error="hideBrokenImage">
                  </a>
                </div>
              </section>
              <section v-if="assetIds(expandedLog).length">
                <h3>{{ expandedLog.kind === 'video' ? t('modelLogs.finalVideo') : t('modelLogs.finalImages') }}</h3>
                <div v-if="expandedLog.kind === 'video'" class="model-logs-videos">
                  <video v-for="id in assetIds(expandedLog)" :key="id" :src="assetFile(id)" controls preload="metadata"></video>
                </div>
                <div v-else class="model-logs-previews">
                  <a v-for="id in assetIds(expandedLog)" :key="id" :href="assetFile(id)" target="_blank" rel="noreferrer" :title="id">
                    <img :src="assetThumb(id)" :alt="id" loading="lazy" @error="hideBrokenImage">
                  </a>
                </div>
              </section>
            </div>
            <div v-if="keyFields(expandedLog).length || responseFields(expandedLog).length" class="model-logs-field-grid">
              <div v-for="field in [...keyFields(expandedLog), ...responseFields(expandedLog)]" :key="field.label" class="model-logs-field">
                <span>{{ field.label }}</span><strong>{{ field.value }}</strong>
              </div>
            </div>
          </template>
          <p v-else>{{ t('modelLogs.detailsLoading') }}</p>
        </div>
      </article>
      </template>
    </div>
  </section>
</template>

<style scoped>
.model-logs-page { display: grid; grid-template-rows: auto auto auto auto minmax(0, 1fr); align-content: start; gap: 0; width: 100%; min-height: 0; padding: 0 0 24px; color: var(--dq-label-primary); }
.model-logs-tabs { display: flex; gap: 28px; margin-bottom: 20px; padding: 0 4px; overflow-x: auto; background: transparent; }
.model-logs-tabs button { position: relative; display: flex; align-items: center; flex: none; gap: 6px; min-height: 0; padding: 12px 0 14px; border: 0; border-radius: 0; background: transparent; color: var(--dq-label-secondary); font-size: var(--film-text-sm); white-space: nowrap; }
.model-logs-tabs button:hover { color: var(--dq-label-primary); }
.model-logs-tabs button.is-active { color: var(--film-accent); font-weight: 600; }
.model-logs-tabs button.is-active::after { content: ''; position: absolute; right: 0; bottom: -1px; left: 0; height: 2px; background: var(--film-accent); }
.model-logs-tabs button span { color: inherit; opacity: .55; font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; }
.model-logs-summary-grid { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 12px; margin-bottom: 20px; }
.model-logs-filters, .model-logs-table, .model-logs-empty { border: 0; border-radius: 0; background: transparent; }
.model-logs-summary {
  display: grid;
  gap: 6px;
  padding: 18px 20px;
  border: 1px solid var(--film-line);
  border-radius: var(--film-radius-lg);
  background: var(--panel);
  box-shadow: var(--dq-shadow-sm);
  backdrop-filter: blur(10px);
}
.model-logs-summary small, .model-logs-summary span { color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.model-logs-summary strong { font-family: var(--dq-font-serif, var(--dq-font-sans)); font-size: var(--film-text-2xl); font-weight: 600; }
.model-logs-filters { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-bottom: 20px; padding: 12px; border: 1px solid var(--film-line); border-radius: var(--film-radius-lg); background: var(--panel); box-shadow: var(--dq-shadow-sm); backdrop-filter: blur(10px); }
.model-logs-filter { flex: 0 0 200px; width: 200px; }
.model-logs-search { flex: 1 1 240px; min-width: 240px; }
.model-logs-job-chip { padding: 6px 10px; border: 1px solid var(--film-accent); border-radius: var(--film-radius-xs); background: transparent; color: var(--film-accent); font-size: var(--film-text-xs); max-width: 260px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.model-logs-table { min-height: 0; overflow: auto; overscroll-behavior: contain; border: 1px solid var(--film-line); border-radius: var(--film-radius-lg); background: var(--panel); box-shadow: var(--dq-shadow-sm); backdrop-filter: blur(10px); }
.model-logs-table-header, .model-logs-row { display: grid; grid-template-columns: var(--log-grid); gap: 14px; align-items: center; }
.model-logs-table-header { position: sticky; top: 0; z-index: 1; padding: 12px 18px; background: var(--dq-fill-secondary); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); box-shadow: inset 0 -1px 0 var(--film-line); }
.model-logs-row { width: 100%; padding: 16px 18px; border: 0; border-top: 1px solid var(--film-line); border-radius: 0; background: transparent; text-align: left; font-size: var(--film-text-xs); }
.model-logs-row:hover { background: var(--dq-fill-secondary); }
.model-logs-row strong { display: block; font-size: var(--film-text-sm); font-weight: 550; }
.model-logs-row small { display: block; margin-top: 5px; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.model-logs-model { min-width: 0; overflow-wrap: anywhere; }
.model-logs-kind { color: var(--film-accent); }
.model-logs-kind[data-kind='image'] { color: #875ab1; }
.model-logs-kind[data-kind='video'] { color: #3b76a7; }
.model-logs-kind[data-kind='audio'] { color: #2f8a6a; }
.model-logs-tokens { display: grid; gap: 4px; }
.model-logs-tokens__count strong, .model-logs-tokens__count small { display: inline; }
.model-logs-tokens em { color: var(--film-accent); font-size: var(--film-text-2xs); font-style: normal; font-variant-numeric: tabular-nums; }
.model-logs-prompt { display: grid; gap: 6px; min-width: 0; }
.model-logs-prompt__text { display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; color: var(--dq-label-primary); font-size: var(--film-text-xs); line-height: 1.5; overflow-wrap: anywhere; }
.model-logs-prompt__meta { display: flex; flex-wrap: wrap; gap: 4px; }
.model-logs-prompt__meta em { padding: 2px 6px; border-radius: var(--film-radius-xs); background: var(--dq-fill-secondary); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); font-style: normal; white-space: nowrap; }
.model-logs-prompt-detail { margin-bottom: 16px; }
.model-logs-prompt-detail h3, .model-logs-image-groups h3 { margin: 0 0 8px; font-size: var(--film-text-xs); font-weight: 550; }
.model-logs-prompt-detail p { margin: 0; padding: 12px 14px; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); background: var(--film-canvas); font-size: var(--film-text-xs); line-height: 1.65; white-space: pre-wrap; overflow-wrap: anywhere; }
.model-logs-image-groups { display: grid; gap: 16px; margin-bottom: 16px; }
.model-logs-image-groups .model-logs-previews { margin-bottom: 0; }
.model-logs-preview { display: flex; gap: 4px; min-width: 0; }
.model-logs-preview img { width: 38px; height: 38px; object-fit: cover; border: 1px solid var(--film-line); border-radius: var(--film-radius-xs); background: var(--dq-fill-secondary); }
.model-logs-preview__item { position: relative; display: inline-flex; }
.model-logs-preview__play { position: absolute; inset: 0; display: grid; place-items: center; border-radius: var(--film-radius-xs); background: rgb(0 0 0 / 28%); color: var(--film-on-accent); font-size: var(--film-text-2xs); line-height: 1; pointer-events: none; }
.model-logs-videos { display: flex; flex-wrap: wrap; gap: 10px; }
.model-logs-videos video { width: 320px; max-width: 100%; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); background: #000; }
.model-logs-field-chips { display: flex; flex-wrap: wrap; gap: 4px; min-width: 0; }
.model-logs-field-chips em { padding: 2px 6px; border-radius: var(--film-radius-xs); background: var(--dq-fill-secondary); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); font-style: normal; white-space: nowrap; }
.model-logs-field-chips small { display: inline; margin: 0; }
.model-logs-task { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--dq-label-secondary); font-family: var(--dq-font-mono, monospace); font-size: var(--film-text-2xs); }
.model-logs-status { color: var(--film-accent); }
.model-logs-status[data-status='failed'] { color: var(--dq-danger); }
.model-logs-status[data-status='running'], .model-logs-status[data-status='queued'] { color: var(--dq-warning); }
.model-logs-expand { color: var(--dq-label-secondary); text-align: right; }
.model-logs-details { padding: 18px 22px; border-top: 1px solid var(--film-line); background: color-mix(in srgb, var(--dq-fill-secondary) 45%, var(--film-panel)); }
.model-logs-error { color: var(--dq-danger); font-size: var(--film-text-xs); }
.model-logs-error p { margin: 6px 0 12px; }
.model-logs-meta { display: flex; flex-wrap: wrap; gap: 8px 20px; margin-bottom: 16px; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); overflow-wrap: anywhere; }
.model-logs-previews { display: flex; flex-wrap: wrap; gap: 10px; margin-bottom: 16px; }
.model-logs-previews a { display: block; }
.model-logs-previews img { width: 168px; max-height: 220px; object-fit: contain; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); background: var(--film-canvas); }
.model-logs-field-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 10px; margin-bottom: 16px; }
.model-logs-field { display: grid; gap: 4px; padding: 10px 12px; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); background: var(--film-canvas); }
.model-logs-field span { color: var(--dq-label-secondary); font-size: var(--film-text-2xs); letter-spacing: .04em; text-transform: uppercase; }
.model-logs-field strong { font-size: var(--film-text-xs); font-weight: 550; overflow-wrap: anywhere; }
.model-logs-empty { padding: 48px 24px; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); background: var(--film-panel); color: var(--dq-label-secondary); text-align: center; font-size: var(--film-text-sm); }
.model-logs-empty h2 { margin: 0 0 10px; color: var(--dq-label-primary); font-size: var(--film-text-lg); font-weight: 550; }
.model-logs-empty p { margin: 0; }
.model-logs-row .model-logs-run-error { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; color: var(--dq-danger); }
.model-logs-steps, .model-logs-calls { margin-bottom: 18px; }
.model-logs-steps h3, .model-logs-calls h3 { margin: 0 0 10px; color: var(--dq-label-primary); font-size: var(--film-text-xs); font-weight: 550; }
.model-logs-step-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 10px; }
.model-logs-step { display: grid; align-content: start; gap: 4px; padding: 10px 12px; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); background: var(--film-canvas); }
.model-logs-step[data-status='failed'] { border-color: color-mix(in srgb, var(--dq-danger) 45%, var(--film-line)); }
.model-logs-step strong { font-size: var(--film-text-sm); font-weight: 550; overflow-wrap: anywhere; }
.model-logs-step small { color: var(--dq-label-secondary); font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; }
.model-logs-step em { display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; color: var(--dq-danger); font-size: var(--film-text-2xs); font-style: normal; overflow-wrap: anywhere; }
.model-logs-call { border-top: 1px solid var(--film-line); }
.model-logs-call:first-of-type { border-top: 0; }
.model-logs-call__row { display: grid; grid-template-columns: 40px minmax(0, 1fr) 130px 70px 60px 20px; gap: 12px; align-items: center; width: 100%; padding: 9px 4px; border: 0; border-radius: 0; background: transparent; color: var(--dq-label-primary); font-size: var(--film-text-xs); text-align: left; }
.model-logs-call__row:hover { background: var(--dq-fill-secondary); }
.model-logs-call__index { color: var(--dq-label-secondary); font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; }
.model-logs-call__step { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.model-logs-call__step em { margin-left: 6px; color: var(--dq-warning); font-size: var(--film-text-2xs); font-style: normal; }
.model-logs-call__tokens { color: var(--dq-label-secondary); font-variant-numeric: tabular-nums; }
.model-logs-call__detail { padding: 4px 4px 14px 44px; }
@media (max-width: 1100px) { .model-logs-summary-grid { grid-template-columns: repeat(3, 1fr); } .model-logs-table-header { display: none; } .model-logs-row { grid-template-columns: repeat(3, 1fr); row-gap: 16px; } .model-logs-expand { position: absolute; right: 18px; } .model-logs-record { position: relative; } .model-logs-call__row { grid-template-columns: 34px minmax(0, 1fr) 100px 60px 54px 16px; gap: 8px; } }
@media (max-width: 640px) { .model-logs-summary-grid { grid-template-columns: repeat(2, 1fr); gap: 8px; } .model-logs-summary { padding: 14px; } .model-logs-row { grid-template-columns: 1fr 1fr; } .model-logs-tabs { gap: 20px; } }
</style>
