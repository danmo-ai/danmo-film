<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { api, type ModelCallLog } from '@/utils/api';
import { toast } from '@/utils/feedback';
import FilmPageHeader from '@/components/shell/FilmPageHeader.vue';

type KindTab = 'llm' | 'image' | 'video' | 'audio';
type CellKey = 'time' | 'operation' | 'model' | 'cache' | 'tokens' | 'prompt' | 'refs' | 'final' | 'preview' | 'fields' | 'task' | 'duration' | 'status';
type ColumnDef = { key: CellKey; label: string; track: string };
type SummaryCard = { label: string; value: string; hint: string };
type KeyField = { label: string; value: string };

const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const jobId = ref(typeof route.query.job_id === 'string' ? route.query.job_id : '');
const logs = ref<ModelCallLog[]>([]);
const loading = ref(true);
const ALL = '__all__';
const kind = ref<KindTab>('llm');
const model = ref(ALL);
const status = ref(ALL);
const query = ref('');
const expanded = ref('');
const expandedLog = ref<ModelCallLog | null>(null);

const KIND_LABEL_KEYS: Record<string, string> = { llm: 'kind_llm', image: 'kind_image', video: 'kind_video', audio: 'kind_audio' };
const STATUS_IDS = ['completed', 'failed', 'running', 'queued', 'cancelled'];

const kindCounts = computed(() => logs.value.reduce((counts, item) => {
  if (item.kind === 'llm' || item.kind === 'image' || item.kind === 'video' || item.kind === 'audio') counts[item.kind] += 1;
  return counts;
}, { llm: 0, image: 0, video: 0, audio: 0 }));

const tabs = computed(() => [
  { id: 'llm' as KindTab, label: t('modelLogs.tabLlm'), count: kindCounts.value.llm },
  { id: 'image' as KindTab, label: t('modelLogs.tabImage'), count: kindCounts.value.image },
  { id: 'video' as KindTab, label: t('modelLogs.tabVideo'), count: kindCounts.value.video },
  { id: 'audio' as KindTab, label: t('modelLogs.tabAudio'), count: kindCounts.value.audio },
]);

const models = computed(() => {
  const ids = logs.value.filter((item) => item.kind === kind.value).map((item) => item.model);
  return [...new Set(ids.filter(Boolean))].sort();
});
const filtered = computed(() => logs.value.filter((item) => {
  if (item.kind !== kind.value) return false;
  if (model.value !== ALL && item.model !== model.value) return false;
  if (status.value !== ALL && item.status !== status.value) return false;
  if (jobId.value && item.job_id !== jobId.value) return false;
  const haystack = `${item.episode_title} ${item.episode_id} ${item.model} ${item.provider} ${item.operation} ${item.task_id} ${item.job_id} ${item.run_id} ${item.error} ${promptText(item)}`.toLowerCase();
  return !query.value || haystack.includes(query.value.toLowerCase());
}));

const visibleCount = computed(() => filtered.value.length);

/** Each model type owns its table: LLM adds tokens, media adds prompt and previews. */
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
  if (kind.value === 'audio') {
    return [
      time, operation, modelColumn,
      { key: 'prompt', label: t('modelLogs.prompt'), track: '1.8fr' },
      { key: 'final', label: t('modelLogs.finalAudio'), track: '.7fr' },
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

const BLUEPRINT_STAGE_KEYS: Record<string, string> = {
  story: 'stageStory',
  story_review: 'stageStoryReview',
  direction_intent: 'stageDirectionIntent',
  direction_execution: 'stageDirectionExecution',
  direction_review: 'stageDirectionReview',
};
/** Blueprint token and time per turn, so cost can be compared stage by stage. */
const blueprintStages = computed(() => {
  if (kind.value !== 'llm') return [];
  const rows = new Map<string, { step: string; label: string; calls: number; input: number; output: number; duration: number }>();
  for (const item of filtered.value) {
    if (item.operation !== 'blueprint' || !item.step) continue;
    const row = rows.get(item.step) || {
      step: item.step,
      label: BLUEPRINT_STAGE_KEYS[item.step] ? t(`modelLogs.${BLUEPRINT_STAGE_KEYS[item.step]}`) : item.step,
      calls: 0, input: 0, output: 0, duration: 0,
    };
    row.calls += 1;
    row.input += item.input_tokens || 0;
    row.output += item.output_tokens || 0;
    row.duration += item.duration_ms || 0;
    rows.set(item.step, row);
  }
  const order = Object.keys(BLUEPRINT_STAGE_KEYS);
  return [...rows.values()].sort((a, b) => order.indexOf(a.step) - order.indexOf(b.step));
});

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
    const rate = totals.cacheRead > 0 && totals.input > 0 ? `${Math.round((totals.cacheRead / totals.input) * 100)}%` : '—';
    return [
      { label: t('modelLogs.records'), value: items.length.toLocaleString(), hint: t('modelLogs.currentFilter') },
      { label: t('modelLogs.inputTokens'), value: totals.input.toLocaleString(), hint: t('modelLogs.tokenHint') },
      { label: t('modelLogs.outputTokens'), value: totals.output.toLocaleString(), hint: t('modelLogs.tokenHint') },
      { label: t('modelLogs.cacheHit'), value: totals.cacheRead > 0 ? `${totals.cacheRead.toLocaleString()} / ${rate}` : '—', hint: totals.cacheRead > 0 ? t('modelLogs.cacheOfInput', { rate }) : t('modelLogs.noCacheData') },
      { label: t('modelLogs.duration'), value: formatDuration(totals.duration), hint: t('modelLogs.providerDuration') },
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
    logs.value = await api.modelLogs.list();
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
function syncExpanded() {
  if (expanded.value && !logs.value.some((item) => item.id === expanded.value)) {
    expanded.value = '';
    expandedLog.value = null;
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
  if (item.request && 'images' in item.request) push(t('modelLogs.images'), item.request.images);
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
  push(t('modelLogs.mode'), requestValue(item, 'mode'));
  push(t('modelLogs.voice'), requestValue(item, 'voice'));
  push(t('modelLogs.resolution'), requestValue(item, 'resolution'));
  push(t('modelLogs.ratio'), requestValue(item, 'ratio'));
  const seconds = Number(item.request?.duration_sec ?? item.request?.duration);
  if (Number.isFinite(seconds) && seconds > 0) fields.push({ label: t('modelLogs.durationSec'), value: `${seconds}s` });
  push(t('modelLogs.fps'), requestValue(item, 'fps'));
  push(t('modelLogs.numFrames'), requestValue(item, 'num_frames'));
  push(t('modelLogs.seed'), requestValue(item, 'seed'));
  const count = requestValue(item, 'n');
  if (count) fields.push({ label: t('modelLogs.count'), value: `×${count}` });
  return fields;
}
function keyFields(item: ModelCallLog): KeyField[] {
  return item.kind === 'llm' ? llmFields(item) : mediaFields(item);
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
  const raw = item?.request?.reference_asset_ids;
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
  llm: 'opLlm',
  enhance_prompt: 'opEnhancePrompt',
  normalize: 'opNormalize',
  repair: 'opRepair',
  novel_bible: 'opNovelBible',
  novel_plan: 'opNovelPlan',
  novel_candidate: 'opNovelCandidate',
  novel_audit: 'opNovelAudit',
  novel_cross_audit: 'opNovelCrossAudit',
  novel_repair: 'opNovelRepair',
  media_review: 'opMediaReview',
  image: 'opImage',
  segment: 'opSegment',
  audio: 'opAudio',
  blueprint: 'opBlueprint',
  previz: 'opPreviz',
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
  const group = requestValue(item, 'group_id');
  if (group) return shortId(group);
  const voice = requestValue(item, 'voice');
  if (voice) return voice;
  if (item.step && BLUEPRINT_STAGE_KEYS[item.step]) return t(`modelLogs.${BLUEPRINT_STAGE_KEYS[item.step]}`);
  if (item.run_id) return shortId(item.run_id);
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

    <div v-if="blueprintStages.length" class="model-logs-stages">
      <small>{{ t('modelLogs.blueprintStages') }}</small>
      <div v-for="stage in blueprintStages" :key="stage.step" class="model-logs-stage">
        <strong>{{ stage.label }}</strong>
        <span>{{ t('modelLogs.stageCalls', { count: stage.calls }) }}</span>
        <span>{{ stage.input.toLocaleString() }} / {{ stage.output.toLocaleString() }}</span>
        <span>{{ formatDuration(stage.duration) }}</span>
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
              <template v-if="item.kind === 'audio'">
                <span v-if="assetIds(item).length" class="model-logs-task" :title="assetIds(item)[0]">{{ shortId(assetIds(item)[0]) }}</span>
                <span v-else>—</span>
              </template>
              <template v-else-if="assetIds(item).length">
                <span v-for="id in assetIds(item).slice(0, 2)" :key="id" class="model-logs-preview__item">
                  <img :src="assetThumb(id)" :alt="id" loading="lazy" @error="hideBrokenImage">
                  <span v-if="item.kind === 'video'" class="model-logs-preview__play" aria-hidden="true">▶</span>
                </span>
              </template>
              <span v-else>—</span>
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
              <span v-if="expandedLog.run_id">{{ t('modelLogs.runId') }}：{{ expandedLog.run_id }}</span>
              <span>{{ formatDate(expandedLog.created_at) }}</span>
            </div>
            <div v-if="(expandedLog.kind === 'image' || expandedLog.kind === 'video' || expandedLog.kind === 'audio') && promptText(expandedLog)" class="model-logs-prompt-detail">
              <h3>{{ t('modelLogs.prompt') }}</h3>
              <p>{{ promptText(expandedLog) }}</p>
            </div>
            <div v-if="expandedLog.kind === 'audio' && assetIds(expandedLog).length" class="model-logs-audios">
              <h3>{{ t('modelLogs.finalAudio') }}</h3>
              <audio v-for="id in assetIds(expandedLog)" :key="id" :src="assetFile(id)" controls preload="metadata"></audio>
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
.model-logs-stages { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 16px; margin: -8px 0 20px; }
.model-logs-stages > small { color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.model-logs-stage { display: flex; gap: 8px; align-items: baseline; padding: 6px 10px; border-radius: 8px; background: var(--dq-fill-quaternary, rgba(127, 127, 127, .08)); font-size: var(--film-text-xs); }
.model-logs-stage span { color: var(--dq-label-secondary); }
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
.model-logs-task { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--dq-label-secondary); font-family: var(--dq-font-mono, monospace); font-size: var(--film-text-2xs); }
.model-logs-audios { display: grid; gap: 10px; margin-bottom: 16px; }
.model-logs-audios h3 { margin: 0; font-size: var(--film-text-xs); font-weight: 550; }
.model-logs-audios audio { width: min(420px, 100%); }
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
@media (max-width: 1100px) { .model-logs-summary-grid { grid-template-columns: repeat(3, 1fr); } .model-logs-table-header { display: none; } .model-logs-row { grid-template-columns: repeat(3, 1fr); row-gap: 16px; } .model-logs-expand { position: absolute; right: 18px; } .model-logs-record { position: relative; } }
@media (max-width: 640px) { .model-logs-summary-grid { grid-template-columns: repeat(2, 1fr); gap: 8px; } .model-logs-summary { padding: 14px; } .model-logs-row { grid-template-columns: 1fr 1fr; } .model-logs-tabs { gap: 20px; } }
</style>
