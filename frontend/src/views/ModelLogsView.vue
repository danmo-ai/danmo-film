<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { api, type ModelCallLog } from '@/utils/api';
import { toast } from '@/utils/feedback';

const { t } = useI18n();
const logs = ref<ModelCallLog[]>([]);
const loading = ref(true);
const kind = ref('');
const model = ref('');
const status = ref('');
const query = ref('');
const expanded = ref('');
const expandedLog = ref<ModelCallLog | null>(null);

const models = computed(() => [...new Set(logs.value.map((item) => item.model).filter(Boolean))].sort());
const filtered = computed(() => logs.value.filter((item) => {
  if (kind.value && item.kind !== kind.value) return false;
  if (model.value && item.model !== model.value) return false;
  if (status.value && item.status !== status.value) return false;
  const haystack = `${item.project_title} ${item.project_id} ${item.model} ${item.operation} ${item.task_id} ${item.error}`.toLowerCase();
  return !query.value || haystack.includes(query.value.toLowerCase());
}));
const totals = computed(() => filtered.value.reduce((sum, item) => ({
  llm: sum.llm + Number(item.kind === 'llm'),
  media: sum.media + Number(item.kind !== 'llm'),
  input: sum.input + (item.input_tokens || 0),
  output: sum.output + (item.output_tokens || 0),
  duration: sum.duration + (item.duration_ms || 0),
}), { llm: 0, media: 0, input: 0, output: 0, duration: 0 }));

async function load() {
  loading.value = true;
  try {
    logs.value = await api.modelLogs.list();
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
function reset() {
  kind.value = '';
  model.value = '';
  status.value = '';
  query.value = '';
}
function formatDate(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}
function formatDuration(value: number) {
  if (!value) return '—';
  return value < 1000 ? `${value}ms` : `${(value / 1000).toFixed(1)}s`;
}
function formatJSON(value?: Record<string, unknown>) {
  return value && Object.keys(value).length ? JSON.stringify(value, null, 2) : '—';
}
onMounted(load);
</script>

<template>
  <section class="model-logs-page">
    <header class="model-logs-head">
      <div>
        <p class="model-logs-eyebrow">{{ t('modelLogs.eyebrow') }}</p>
        <h1>{{ t('modelLogs.title') }}</h1>
        <p>{{ t('modelLogs.lead') }}</p>
      </div>
      <button type="button" class="model-logs-refresh" @click="load">{{ t('modelLogs.refresh') }}</button>
    </header>

    <div class="model-logs-summary-grid">
      <div class="model-logs-summary"><small>{{ t('modelLogs.records') }}</small><strong>{{ filtered.length }}</strong><span>{{ t('modelLogs.currentFilter') }}</span></div>
      <div class="model-logs-summary"><small>{{ t('modelLogs.llmCalls') }}</small><strong>{{ totals.llm }}</strong><span>{{ t('modelLogs.actualCalls') }}</span></div>
      <div class="model-logs-summary"><small>{{ t('modelLogs.mediaCalls') }}</small><strong>{{ totals.media }}</strong><span>{{ t('modelLogs.mediaHint') }}</span></div>
      <div class="model-logs-summary"><small>{{ t('modelLogs.tokens') }}</small><strong>{{ totals.input.toLocaleString() }} <i>/</i> {{ totals.output.toLocaleString() }}</strong><span>Token</span></div>
      <div class="model-logs-summary"><small>{{ t('modelLogs.duration') }}</small><strong>{{ formatDuration(totals.duration) }}</strong><span>{{ t('modelLogs.providerDuration') }}</span></div>
    </div>

    <div class="model-logs-filters">
      <select v-model="kind" :aria-label="t('modelLogs.kindOperation')">
        <option value="">{{ t('modelLogs.allKinds') }}</option>
        <option v-for="id in ['llm', 'image', 'video']" :key="id" :value="id">{{ t(`modelLogs.kind_${id}`) }}</option>
      </select>
      <select v-model="model" :aria-label="t('modelLogs.model')">
        <option value="">{{ t('modelLogs.allModels') }}</option>
        <option v-for="id in models" :key="id" :value="id">{{ id }}</option>
      </select>
      <select v-model="status" :aria-label="t('modelLogs.status')">
        <option value="">{{ t('modelLogs.allStatuses') }}</option>
        <option v-for="id in ['completed', 'failed', 'running', 'queued', 'cancelled']" :key="id" :value="id">{{ t(`modelLogs.${id}`) }}</option>
      </select>
      <input v-model="query" :placeholder="t('modelLogs.search')" :aria-label="t('modelLogs.search')">
      <button type="button" @click="reset">{{ t('modelLogs.reset') }}</button>
    </div>

    <div v-if="loading" class="model-logs-empty">{{ t('modelLogs.loading') }}</div>
    <div v-else-if="!filtered.length" class="model-logs-empty">
      <h2>{{ t('modelLogs.emptyTitle') }}</h2><p>{{ t('modelLogs.emptyLead') }}</p>
    </div>
    <div v-else class="model-logs-table">
      <div class="model-logs-table-header">
        <span>{{ t('modelLogs.timeProject') }}</span><span>{{ t('modelLogs.kindOperation') }}</span>
        <span>{{ t('modelLogs.model') }}</span><span>{{ t('modelLogs.usage') }}</span>
        <span>{{ t('modelLogs.callDuration') }}</span><span>{{ t('modelLogs.status') }}</span><span></span>
      </div>
      <article v-for="item in filtered" :key="item.id" class="model-logs-record">
        <button type="button" class="model-logs-row" @click="toggleExpand(item)">
          <span><strong>{{ item.project_title || t('modelLogs.standalone') }}</strong><small>{{ formatDate(item.created_at) }}</small></span>
          <span><strong class="model-logs-kind" :data-kind="item.kind">{{ t(`modelLogs.kind_${item.kind}`) }}</strong><small>{{ item.operation || '—' }}</small></span>
          <span class="model-logs-model" :title="item.model">{{ item.model || '—' }}<small>{{ item.provider }}</small></span>
          <span class="model-logs-tokens"><template v-if="item.kind === 'llm'"><strong>{{ (item.input_tokens || 0).toLocaleString() }}</strong><small> / {{ (item.output_tokens || 0).toLocaleString() }}</small></template><template v-else>—</template></span>
          <span>{{ formatDuration(item.duration_ms) }}</span>
          <span class="model-logs-status" :data-status="item.status">{{ t(`modelLogs.${item.status}`) }}</span>
          <span class="model-logs-expand">{{ expanded === item.id ? '−' : '+' }}</span>
        </button>
        <div v-if="expanded === item.id" class="model-logs-details">
          <template v-if="expandedLog && expandedLog.id === item.id">
            <div v-if="expandedLog.error" class="model-logs-error"><strong>{{ t('modelLogs.error') }}</strong><p>{{ expandedLog.error }}</p></div>
            <div class="model-logs-meta"><span>{{ t('modelLogs.callId') }}：{{ expandedLog.id }}</span><span>{{ t('modelLogs.provider') }}：{{ expandedLog.provider || '—' }}</span><span v-if="expandedLog.task_id">{{ t('modelLogs.taskId') }}：{{ expandedLog.task_id }}</span></div>
            <div class="model-logs-payload-grid">
              <section><h3>{{ t('modelLogs.request') }}</h3><pre>{{ formatJSON(expandedLog.request) }}</pre></section>
              <section v-if="expandedLog.response"><h3>{{ t('modelLogs.response') }}</h3><pre>{{ formatJSON(expandedLog.response) }}</pre></section>
            </div>
          </template>
          <p v-else>{{ t('modelLogs.detailsLoading') }}</p>
        </div>
      </article>
    </div>
  </section>
</template>

<style scoped>
.model-logs-page { display: grid; grid-template-rows: auto auto auto minmax(0, 1fr); align-content: start; gap: 18px; width: 100%; min-height: 0; padding: 0 0 24px; color: var(--dq-label-primary); }
.model-logs-head { display: flex; justify-content: space-between; align-items: flex-end; gap: 20px; padding: 32px 4px 20px; }
.model-logs-eyebrow { margin: 0; color: var(--film-accent); font-size: 11px; letter-spacing: .16em; text-transform: uppercase; }
h1 { margin: 8px 0; font-family: var(--dq-font-serif, var(--dq-font-sans)); font-size: 36px; font-weight: 600; line-height: 1.1; letter-spacing: -.035em; }
.model-logs-head p:not(.model-logs-eyebrow) { margin: 0; color: var(--dq-label-secondary); font-size: 13px; }
button, select, input { font: inherit; }
button { border: 1px solid var(--film-line); border-radius: 6px; background: var(--film-panel); color: var(--dq-label-primary); cursor: pointer; }
.model-logs-refresh { padding: 9px 16px; }
.model-logs-summary-grid { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 12px; }
.model-logs-summary, .model-logs-filters, .model-logs-table, .model-logs-empty { border: 0; border-radius: 0; background: transparent; }
.model-logs-summary { display: grid; gap: 6px; padding: 16px 4px; border-bottom: 1px solid var(--film-line); }
.model-logs-summary small, .model-logs-summary span { color: var(--dq-label-secondary); font-size: 12px; }
.model-logs-summary strong { font-family: var(--dq-font-serif, var(--dq-font-sans)); font-size: 24px; font-weight: 600; }
.model-logs-summary i { color: var(--dq-label-secondary); font-style: normal; font-size: 16px; }
.model-logs-filters { display: flex; flex-wrap: wrap; gap: 8px; padding: 12px; border: 1px solid var(--film-line); border-radius: 10px; background: var(--film-panel); }
.model-logs-filters select, .model-logs-filters input { min-width: 140px; padding: 9px 12px; border: 1px solid var(--film-line); border-radius: 6px; background: var(--film-canvas); color: var(--dq-label-primary); font-size: 12px; }
.model-logs-filters input { flex: 1; min-width: 200px; }
.model-logs-filters button { padding: 9px 12px; font-size: 12px; }
.model-logs-table { overflow: hidden; border: 1px solid var(--film-line); border-radius: 10px; background: var(--film-panel); }
.model-logs-table-header, .model-logs-row { display: grid; grid-template-columns: 1.15fr 1fr 1.4fr .8fr .65fr .65fr 20px; gap: 14px; align-items: center; }
.model-logs-table-header { padding: 12px 18px; background: var(--dq-fill-secondary); color: var(--dq-label-secondary); font-size: 11px; }
.model-logs-row { width: 100%; padding: 16px 18px; border: 0; border-top: 1px solid var(--film-line); border-radius: 0; background: transparent; text-align: left; font-size: 12px; }
.model-logs-row:hover { background: var(--dq-fill-secondary); }
.model-logs-row strong { display: block; font-size: 13px; font-weight: 550; }
.model-logs-row small { display: block; margin-top: 5px; color: var(--dq-label-secondary); font-size: 11px; }
.model-logs-model { min-width: 0; overflow-wrap: anywhere; }
.model-logs-kind { color: var(--film-accent); }
.model-logs-kind[data-kind='image'] { color: #875ab1; }
.model-logs-kind[data-kind='video'] { color: #3b76a7; }
.model-logs-tokens strong, .model-logs-tokens small { display: inline; }
.model-logs-status { color: var(--film-accent); }
.model-logs-status[data-status='failed'] { color: #bd4141; }
.model-logs-status[data-status='running'], .model-logs-status[data-status='queued'] { color: #a97926; }
.model-logs-expand { color: var(--dq-label-secondary); text-align: right; }
.model-logs-details { padding: 18px 22px; border-top: 1px solid var(--film-line); background: color-mix(in srgb, var(--dq-fill-secondary) 45%, var(--film-panel)); }
.model-logs-error { color: #bd4141; font-size: 12px; }
.model-logs-error p { margin: 6px 0 12px; }
.model-logs-meta { display: flex; flex-wrap: wrap; gap: 8px 20px; margin-bottom: 16px; color: var(--dq-label-secondary); font-size: 11px; overflow-wrap: anywhere; }
.model-logs-payload-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(250px, 1fr)); gap: 16px; }
.model-logs-payload-grid h3 { margin: 0 0 8px; font-size: 12px; font-weight: 550; }
.model-logs-payload-grid pre { max-height: 340px; margin: 0; padding: 14px; overflow: auto; border: 1px solid var(--film-line); border-radius: 6px; background: var(--film-canvas); color: var(--dq-label-secondary); font-size: 11px; line-height: 1.65; white-space: pre-wrap; overflow-wrap: anywhere; }
.model-logs-empty { padding: 48px 24px; border: 1px solid var(--film-line); border-radius: 10px; background: var(--film-panel); color: var(--dq-label-secondary); text-align: center; font-size: 13px; }
.model-logs-empty h2 { margin: 0 0 10px; color: var(--dq-label-primary); font-size: 18px; font-weight: 550; }
.model-logs-empty p { margin: 0; }
@media (max-width: 1100px) { .model-logs-summary-grid { grid-template-columns: repeat(3, 1fr); } .model-logs-table-header { display: none; } .model-logs-row { grid-template-columns: repeat(3, 1fr); row-gap: 16px; } .model-logs-expand { position: absolute; right: 18px; } .model-logs-record { position: relative; } }
@media (max-width: 640px) { .model-logs-summary-grid { grid-template-columns: repeat(2, 1fr); gap: 8px; } .model-logs-summary { padding: 14px; } .model-logs-head { padding-top: 20px; } h1 { font-size: 30px; } .model-logs-row { grid-template-columns: 1fr 1fr; } }
</style>
