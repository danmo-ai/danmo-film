<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { api } from '@/utils/api';
import { confirm, toast } from '@/utils/feedback';
import { $tt } from '@/utils/i18n';
import { useJobsStore } from '@/stores/jobs';
import { buildFilmTaskItems, type FilmTaskItem, type FilmTaskKind } from '@/utils/longVideoTaskCenter';
import FilmPageHeader from '@/components/shell/FilmPageHeader.vue';
import { serverDate } from '@/utils/serverDate';

const ALL = '__all__';
const { t } = useI18n();
const router = useRouter();
const jobsStore = useJobsStore();
const items = ref<FilmTaskItem[]>([]);
const loading = ref(true);
const loadError = ref('');
const kind = ref(ALL);
const status = ref(ALL);
const query = ref('');
const expanded = ref('');
const actionBusy = ref(false);

const KIND_IDS: FilmTaskKind[] = ['generation', 'parse', 'review'];
const STATUS_IDS = ['queued', 'running', 'completed', 'failed', 'cancelled'];

function kindLabel(value: FilmTaskKind) {
  return t(`taskLogs.kind${value.charAt(0).toUpperCase()}${value.slice(1)}`);
}
function statusLabel(value: string) {
  return STATUS_IDS.includes(value) ? t(`taskLogs.${value}`) : (value || '—');
}
function formatDate(value?: string) {
  if (!value) return '—';
  const date = serverDate(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}
function durationMs(item: FilmTaskItem): number {
  const job = item.job;
  if (!job) return 0;
  const start = serverDate(job.started_at || job.created_at).getTime();
  const end = serverDate(job.finished_at || job.updated_at).getTime();
  return Number.isFinite(start) && Number.isFinite(end) && end > start ? end - start : 0;
}
function formatDuration(value: number) {
  if (!value) return '—';
  return value < 1000 ? `${value}ms` : `${(value / 1000).toFixed(1)}s`;
}
function progressValue(item: FilmTaskItem): number {
  const job = item.job;
  const live = job ? jobsStore.liveProgress[job.id] : undefined;
  const raw = typeof item.progress === 'number' ? item.progress : live;
  return typeof raw === 'number' && Number.isFinite(raw) ? Math.max(0, Math.min(100, raw * 100)) : 0;
}
function haystack(item: FilmTaskItem): string {
  return [item.title, item.subtitle, item.summary, item.episodeTitle, item.episodeId, item.error, item.job?.id, item.job?.provider_task_id, item.job?.model_profile]
    .filter(Boolean).join(' ').toLowerCase();
}
const filtered = computed(() => items.value.filter((item) => {
  if (kind.value !== ALL && item.kind !== kind.value) return false;
  if (status.value !== ALL && item.status !== status.value) return false;
  return !query.value || haystack(item).includes(query.value.toLowerCase());
}));
const summary = computed(() => filtered.value.reduce((acc, item) => {
  acc.total += 1;
  if (item.status === 'running' || item.status === 'queued') acc.running += 1;
  if (item.status === 'completed') acc.completed += 1;
  if (item.status === 'failed') acc.failed += 1;
  acc.duration += durationMs(item);
  return acc;
}, { total: 0, running: 0, completed: 0, failed: 0, duration: 0 }));

async function load() {
  loading.value = true;
  loadError.value = '';
  try {
    const rows = await jobsStore.refresh({ limit: 300 });
    const titles = new Map(rows.map((job) => [job.episode_id || '', job.episode_title || '']));
    items.value = buildFilmTaskItems({
      jobs: rows,
      episodeTitle: (episodeId) => titles.get(episodeId) || '',
      liveProgress: jobsStore.liveProgress,
    });
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : String(error);
  } finally {
    loading.value = false;
  }
}
function reset() {
  kind.value = ALL;
  status.value = ALL;
  query.value = '';
}
function toggleExpand(item: FilmTaskItem) {
  expanded.value = expanded.value === item.id ? '' : item.id;
}
function openEpisode(item: FilmTaskItem) {
  if (!item.episodeId) return;
  void router.push({ name: 'long_video_create', params: { episodeId: item.episodeId } });
}
async function cancelTask(item: FilmTaskItem) {
  if (!item.job) return;
  actionBusy.value = true;
  try {
    await jobsStore.cancel(item.job.id);
    await load();
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    actionBusy.value = false;
  }
}
async function retryTask(item: FilmTaskItem) {
  if (!item.job) return;
  try {
    await confirm($tt('video.filmTaskRetryConfirm'), $tt('video.filmRunRetryAction'), { type: 'warning' });
  } catch {
    return;
  }
  actionBusy.value = true;
  try {
    await api.jobs.retry(item.job.id);
    toast.success($tt('video.filmTaskRetrySubmitted'));
    await load();
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    actionBusy.value = false;
  }
}
onMounted(load);
</script>

<template>
  <section class="task-logs-page">
    <FilmPageHeader :eyebrow="t('taskLogs.eyebrow')" :title="t('taskLogs.title')" :lead="t('taskLogs.lead')">
      <template #actions>
        <DqButton :loading="loading" @click="load">{{ t('taskLogs.refresh') }}</DqButton>
      </template>
    </FilmPageHeader>

    <div class="task-logs-body">
      <div class="task-logs-summary-grid">
        <div class="task-logs-summary"><small>{{ t('taskLogs.records') }}</small><strong>{{ summary.total }}</strong><span>{{ t('taskLogs.recordsHint') }}</span></div>
        <div class="task-logs-summary"><small>{{ t('taskLogs.running') }}</small><strong>{{ summary.running }}</strong><span>{{ t('taskLogs.runningHint') }}</span></div>
        <div class="task-logs-summary"><small>{{ t('taskLogs.completed') }}</small><strong>{{ summary.completed }}</strong><span>{{ t('taskLogs.completedHint') }}</span></div>
        <div class="task-logs-summary"><small>{{ t('taskLogs.failed') }}</small><strong>{{ summary.failed }}</strong><span>{{ t('taskLogs.failedHint') }}</span></div>
        <div class="task-logs-summary"><small>{{ t('taskLogs.duration') }}</small><strong>{{ formatDuration(summary.duration) }}</strong><span>{{ t('taskLogs.durationHint') }}</span></div>
      </div>

      <div class="task-logs-filters">
        <DqSelect
          class="task-logs-filter"
          size="sm"
          :aria-label="t('taskLogs.kindTarget')"
          :model-value="kind"
          @update:model-value="(value: unknown) => (kind = String(value ?? ALL))"
        >
          <DqOption :value="ALL" :label="t('taskLogs.allKinds')" />
          <DqOption v-for="id in KIND_IDS" :key="id" :value="id" :label="kindLabel(id)" />
        </DqSelect>
        <DqSelect
          class="task-logs-filter"
          size="sm"
          :aria-label="t('taskLogs.status')"
          :model-value="status"
          @update:model-value="(value: unknown) => (status = String(value ?? ALL))"
        >
          <DqOption :value="ALL" :label="t('taskLogs.allStatuses')" />
          <DqOption v-for="id in STATUS_IDS" :key="id" :value="id" :label="statusLabel(id)" />
        </DqSelect>
        <DqInput v-model="query" class="task-logs-search" size="sm" :placeholder="t('taskLogs.search')" :aria-label="t('taskLogs.search')" />
        <DqButton size="sm" @click="reset">{{ t('taskLogs.reset') }}</DqButton>
      </div>

      <div v-if="loading" class="task-logs-empty">{{ t('common.loading') }}</div>
      <div v-else-if="loadError" class="task-logs-empty">{{ loadError }}</div>
      <div v-else-if="!filtered.length" class="task-logs-empty">
        <h2>{{ t('taskLogs.emptyTitle') }}</h2><p>{{ t('taskLogs.emptyLead') }}</p>
      </div>
      <div v-else class="task-logs-table">
        <div class="task-logs-table-header">
          <span>{{ t('taskLogs.timeProject') }}</span><span>{{ t('taskLogs.kindTarget') }}</span>
          <span>{{ t('taskLogs.model') }}</span><span>{{ t('taskLogs.progress') }}</span>
          <span>{{ t('taskLogs.status') }}</span><span></span>
        </div>
        <article v-for="item in filtered" :key="item.id" class="task-logs-record">
          <button type="button" class="task-logs-row" @click="toggleExpand(item)">
            <span>
              <strong :title="[item.job?.series_title, item.episodeTitle].filter(Boolean).join(' · ')">
                {{ item.job?.series_title
                  ? `${item.job.series_title} · ${item.episodeTitle || t('taskLogs.standalone')}`
                  : (item.episodeTitle || t('taskLogs.standalone')) }}
              </strong>
              <small>{{ formatDate(item.time) }}</small>
            </span>
            <span>
              <strong class="task-logs-kind" :data-kind="item.kind">{{ kindLabel(item.kind) }}</strong>
              <small :title="item.title">{{ item.title || '—' }}</small>
            </span>
            <span class="task-logs-model" :title="item.subtitle">{{ item.subtitle || '—' }}</span>
            <span class="task-logs-progress">
              <span v-if="progressValue(item) > 0" class="task-logs-progress__track"><i :style="{ width: `${progressValue(item)}%` }" /></span>
              <small>{{ formatDuration(durationMs(item)) }}</small>
            </span>
            <span class="task-logs-status" :data-status="item.status">{{ statusLabel(item.status) }}</span>
            <span class="task-logs-expand">{{ expanded === item.id ? '−' : '+' }}</span>
          </button>
          <div v-if="expanded === item.id" class="task-logs-details">
            <div v-if="item.error" class="task-logs-error"><strong>{{ t('taskLogs.error') }}</strong><p>{{ item.error }}</p></div>
            <div class="task-logs-meta">
              <span>{{ t('taskLogs.jobId') }}：{{ item.job?.id || item.id }}</span>
              <span v-if="item.job?.provider_task_id">{{ t('taskLogs.providerTask') }}：{{ item.job.provider_task_id }}</span>
              <span v-if="item.job?.model_profile">{{ t('taskLogs.modelProfile') }}：{{ item.job.model_profile }}</span>
              <span v-if="item.job?.attempt">{{ t('taskLogs.attempt') }}：{{ item.job.attempt }}</span>
              <span>{{ t('taskLogs.created') }}：{{ formatDate(item.job?.created_at) }}</span>
              <span>{{ t('taskLogs.updated') }}：{{ formatDate(item.job?.updated_at) }}</span>
            </div>
            <div class="task-logs-actions">
              <DqButton v-if="item.episodeId" size="sm" @click="openEpisode(item)">{{ t('taskLogs.openEpisode') }}</DqButton>
              <DqButton v-if="item.status === 'running' || item.status === 'queued'" size="sm" type="text" class="dq-btn--danger-text" :disabled="actionBusy" @click="cancelTask(item)">
                {{ t('taskLogs.cancel') }}
              </DqButton>
              <DqButton v-if="(item.kind === 'parse' || item.kind === 'previz') && (item.status === 'failed' || item.status === 'cancelled')" size="sm" type="primary" :disabled="actionBusy" @click="retryTask(item)">
                {{ t('taskLogs.retry') }}
              </DqButton>
            </div>
          </div>
        </article>
      </div>
    </div>
  </section>
</template>

<style scoped>
.task-logs-page { display: flex; flex-direction: column; gap: 0; width: 100%; min-height: 0; padding: 0 0 24px; color: var(--dq-label-primary); }
.task-logs-body { display: flex; flex-direction: column; gap: 20px; min-height: 0; }

.task-logs-summary-grid { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 12px; }
.task-logs-summary {
  display: grid;
  gap: 6px;
  padding: 18px 20px;
  border: 1px solid var(--film-line);
  border-radius: var(--film-radius-lg);
  background: var(--panel);
  box-shadow: var(--dq-shadow-sm);
  backdrop-filter: blur(10px);
}
.task-logs-summary small, .task-logs-summary span { color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.task-logs-summary strong { font-family: var(--dq-font-serif, var(--dq-font-sans)); font-size: var(--film-text-2xl); font-weight: 600; }

.task-logs-filters { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 12px; border: 1px solid var(--film-line); border-radius: var(--film-radius-lg); background: var(--panel); box-shadow: var(--dq-shadow-sm); backdrop-filter: blur(10px); }
.task-logs-filter { flex: 0 0 200px; width: 200px; }
.task-logs-search { flex: 1 1 240px; min-width: 240px; }

.task-logs-table { min-height: 0; overflow: auto; overscroll-behavior: contain; border: 1px solid var(--film-line); border-radius: var(--film-radius-lg); background: var(--panel); box-shadow: var(--dq-shadow-sm); backdrop-filter: blur(10px); }
.task-logs-table-header, .task-logs-row { display: grid; grid-template-columns: 1.1fr 1.4fr 1fr 1fr .6fr 20px; gap: 14px; align-items: center; }
.task-logs-table-header { position: sticky; top: 0; z-index: 1; padding: 12px 18px; background: var(--dq-fill-secondary); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); box-shadow: inset 0 -1px 0 var(--film-line); }
.task-logs-row { width: 100%; padding: 14px 18px; border: 0; border-top: 1px solid var(--film-line); border-radius: 0; background: transparent; text-align: left; font-size: var(--film-text-sm); }
.task-logs-row:hover { background: var(--dq-fill-secondary); }
.task-logs-row strong { display: block; font-size: var(--film-text-sm); font-weight: 550; }
.task-logs-row small { display: block; margin-top: 4px; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.task-logs-kind { color: var(--film-accent); }
.task-logs-kind[data-kind='parse'] { color: var(--dq-warning); }
.task-logs-kind[data-kind='review'] { color: var(--dq-info); }
.task-logs-model { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--dq-label-secondary); }
.task-logs-progress { display: grid; gap: 5px; }
.task-logs-progress__track { display: block; height: 4px; overflow: hidden; border-radius: var(--film-radius-pill); background: var(--dq-fill-muted-control); }
.task-logs-progress__track i { display: block; height: 100%; border-radius: inherit; background: var(--film-accent); }
.task-logs-status { color: var(--film-accent); font-size: var(--film-text-xs); }
.task-logs-status[data-status='failed'] { color: var(--dq-danger); }
.task-logs-status[data-status='queued'], .task-logs-status[data-status='running'] { color: var(--dq-warning); }
.task-logs-expand { color: var(--dq-label-secondary); text-align: right; }
.task-logs-details { padding: 16px 20px; border-top: 1px solid var(--film-line); background: color-mix(in srgb, var(--dq-fill-secondary) 45%, var(--panel)); }
.task-logs-error { color: var(--dq-danger); font-size: var(--film-text-xs); margin-bottom: 12px; }
.task-logs-error p { margin: 6px 0 0; }
.task-logs-meta { display: flex; flex-wrap: wrap; gap: 8px 20px; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); overflow-wrap: anywhere; }
.task-logs-actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 14px; }
.task-logs-empty { padding: 48px 24px; border: 1px solid var(--film-line); border-radius: var(--film-radius-lg); background: var(--panel); color: var(--dq-label-secondary); text-align: center; font-size: var(--film-text-sm); }
.task-logs-empty h2 { margin: 0 0 8px; color: var(--dq-label-primary); font-size: var(--film-text-lg); }
.task-logs-empty p { margin: 0; }

@media (max-width: 1100px) {
  .task-logs-summary-grid { grid-template-columns: repeat(3, 1fr); }
  .task-logs-table-header { display: none; }
  .task-logs-row { grid-template-columns: repeat(3, 1fr); row-gap: 14px; }
  .task-logs-expand { position: absolute; right: 18px; }
  .task-logs-record { position: relative; }
}
@media (max-width: 640px) {
  .task-logs-summary-grid { grid-template-columns: repeat(2, 1fr); }
  .task-logs-row { grid-template-columns: 1fr 1fr; }
}
</style>
