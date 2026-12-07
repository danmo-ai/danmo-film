<template>
  <section class="lv-task-page">
    <header class="lv-task-page__head">
      <div>
        <p class="film-eyebrow">Tasks</p>
        <h2>{{ $tt('video.filmTaskPageTitle') }}</h2>
        <p class="lv-task-page__sub">{{ $tt('video.filmTaskPageLead') }}</p>
      </div>
      <div class="lv-task-page__totals">
        <span><strong>{{ running.length }}</strong>{{ $tt('video.filmTaskActive') }}</span>
        <span><strong>{{ closed.length }}</strong>{{ $tt('video.filmTaskSectionHistory') }}</span>
        <DqButton size="sm" type="text" :loading="loading" @click="load">{{ $tt('gallery.refresh') }}</DqButton>
      </div>
    </header>

    <p v-if="loadError" class="lv-task-page__error" role="alert">{{ loadError }}</p>
    <p v-else-if="loading && !items.length" class="lv-task-page__empty">{{ $tt('common.loading') }}</p>

    <div v-else-if="!items.length" class="lv-task-page__blank">
      <h3>{{ $tt('video.filmTaskEmptyTitle') }}</h3>
      <p>{{ $tt('video.filmTaskEmptyLead') }}</p>
    </div>

    <template v-else>
      <div v-if="!running.length" class="lv-task-page__none">
        {{ $tt('video.filmTaskNonePending') }}
      </div>

      <section v-if="running.length" class="lv-task-page__section">
        <h3>{{ $tt('video.filmTaskSectionRunning', { n: running.length }) }}</h3>
        <LongVideoTaskConfirmCard
          v-for="item in running"
          :key="item.id"
          :item="item"
          :busy="actionBusy"
          @cancel-generation="cancelGeneration"
          @retry-generation="retryGeneration"
          @open-episode="openEpisode"
        />
      </section>

      <details v-if="closed.length" class="lv-task-page__history" :open="showHistory" @toggle="onHistoryToggle">
        <summary>
          <strong>{{ $tt('video.filmTaskSectionHistory') }}</strong>
          <span class="muted"> · {{ closed.length }}</span>
        </summary>
        <div class="lv-task-page__history-body">
          <LongVideoTaskConfirmCard
            v-for="item in closed.slice(0, 40)"
            :key="item.id"
            :item="item"
            :busy="actionBusy"
            @retry-generation="retryGeneration"
            @open-episode="openEpisode"
          />
        </div>
      </details>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { api } from '@/utils/api';
import { appEvents } from '@/utils/appEvents';
import { confirm, toast } from '@/utils/feedback';
import { $tt } from '@/utils/i18n';
import { buildFilmTaskItems, filmTaskSections, type FilmTaskItem } from '@/utils/longVideoTaskCenter';
import { useJobsStore } from '@/stores/jobs';
import LongVideoTaskConfirmCard from './LongVideoTaskConfirmCard.vue';
import type { LongVideoSeriesEpisodeSummary } from '@/types';

const props = defineProps<{
  seriesId: string;
  seriesDetail?: unknown;
  episodes: LongVideoSeriesEpisodeSummary[];
}>();

const emit = defineEmits<{
  (e: 'changed'): void;
  (e: 'open-episode', episodeId: string): void;
}>();

const jobsStore = useJobsStore();
const loading = ref(false);
const loadError = ref('');
const actionBusy = ref(false);
const showHistory = ref(false);
const items = ref<FilmTaskItem[]>([]);

const episodeById = computed(() => new Map(props.episodes.map((episode) => [episode.episode_id, episode])));
const episodeIds = computed(() => new Set(props.episodes.map((episode) => episode.episode_id)));

function episodeTitle(episodeId: string): string {
  return episodeById.value.get(episodeId)?.title ?? $tt('video.filmTaskEpisodeAssets');
}

const sections = computed(() => filmTaskSections(items.value));
const running = computed(() => sections.value.running);
const closed = computed(() => sections.value.closed);

async function load() {
  if (loading.value) return;
  loading.value = true;
  loadError.value = '';
  try {
    // Jobs resolve their own episode/series scope server-side; filter locally so
    // legacy jobs without series_id still show up.
    const rows = await jobsStore.refresh({ limit: 200 });
    const scoped = rows.filter((job) => job.series_id === props.seriesId
      || (job.episode_id != null && episodeIds.value.has(job.episode_id)));
    items.value = buildFilmTaskItems({
      jobs: scoped,
      episodeTitle,
      liveProgress: jobsStore.liveProgress,
    });
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : String(error);
  } finally {
    loading.value = false;
  }
}

function openEpisode(episodeId: string) {
  if (episodeId) emit('open-episode', episodeId);
}

function onHistoryToggle(event: Event) {
  showHistory.value = (event.target as HTMLDetailsElement).open;
}

async function cancelGeneration(item: FilmTaskItem) {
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

async function retryGeneration(item: FilmTaskItem) {
  const job = item.job;
  if (!job) return;
  try {
    await confirm($tt('video.filmTaskRetryConfirm'), $tt('video.filmRunRetryAction'), { type: 'warning' });
  } catch {
    return;
  }
  actionBusy.value = true;
  try {
    await api.jobs.retry(job.id);
    toast.success($tt('video.filmTaskRetrySubmitted'));
    await load();
    emit('changed');
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    actionBusy.value = false;
  }
}

function onTasksChanged() {
  void load();
}

let refreshTimer: ReturnType<typeof setInterval> | null = null;

watch(() => [props.seriesId, props.episodes.map((episode) => episode.episode_id).join(',')], () => {
  void load();
}, { immediate: true });

onMounted(() => {
  appEvents.on('episode-tasks-changed', onTasksChanged);
  refreshTimer = setInterval(() => {
    void load();
  }, 5000);
});

onBeforeUnmount(() => {
  appEvents.off('episode-tasks-changed', onTasksChanged);
  if (refreshTimer) clearInterval(refreshTimer);
});
</script>

<style scoped>
.lv-task-page {
  display: grid;
  gap: 18px;
  width: 100%;
  padding: 8px 4px 32px;
  min-height: 0;
}

.lv-task-page__head {
  display: flex;
  justify-content: space-between;
  align-items: flex-end;
  gap: 20px;
}

.lv-task-page__head h2 {
  margin: 6px 0 8px;
  font-size: var(--film-text-2xl);
  font-weight: 650;
  letter-spacing: -0.02em;
  color: var(--dq-label-primary);
}

.lv-task-page__sub {
  margin: 0;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-sm);
  line-height: 1.65;
}

.lv-task-page__totals {
  display: flex;
  align-items: baseline;
  gap: 16px;
  flex-shrink: 0;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-xs);
}

.lv-task-page__totals strong {
  margin-right: 4px;
  color: var(--dq-label-primary);
  font-size: var(--film-text-xl);
  font-weight: 650;
}

.lv-task-page__section {
  display: grid;
  gap: 12px;
}

.lv-task-page__section h3 {
  margin: 0;
  color: var(--dq-label-secondary);
  font-size: var(--film-text);
  font-weight: 600;
}

.lv-task-page__none,
.lv-task-page__blank,
.lv-task-page__empty {
  padding: 18px 16px;
  border: 1px solid var(--film-line);
  border-radius: var(--film-radius-md);
  background: var(--film-panel);
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-sm);
}

.lv-task-page__blank {
  padding: 36px 24px;
  text-align: center;
}

.lv-task-page__blank h3 {
  margin: 0 0 8px;
  color: var(--dq-label-primary);
  font-size: var(--film-text-lg);
}

.lv-task-page__blank p {
  margin: 0;
}

.lv-task-page__error {
  margin: 0;
  color: var(--dq-danger);
  font-size: var(--film-text-sm);
}

.lv-task-page__history {
  padding: 14px 16px;
  border: 1px solid var(--film-line);
  border-radius: var(--film-radius-md);
  background: var(--film-panel);
}

.lv-task-page__history summary {
  cursor: pointer;
  font-size: var(--film-text);
}

.lv-task-page__history-body {
  display: grid;
  gap: 12px;
  margin-top: 12px;
}

.muted {
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-xs);
}

@media (max-width: 720px) {
  .lv-task-page__head {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
