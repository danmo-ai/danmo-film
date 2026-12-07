<template>
  <section v-if="episodeId && shotId" class="lv-related-tasks">
    <button type="button" class="lv-related-tasks__toggle" @click="expanded = !expanded">
      <span>{{ $tt('video.longVideoRelatedTasksTitle') }}</span>
      <span class="lv-related-tasks__chev" :class="{ 'is-open': expanded }" aria-hidden="true">▾</span>
    </button>
    <div v-show="expanded" class="lv-related-tasks__body">
      <p v-if="loading" class="lv-related-tasks__hint">{{ $tt('common.loading') }}</p>
      <p v-else-if="!rows.length" class="lv-related-tasks__hint">{{ $tt('video.longVideoRelatedTasksEmpty') }}</p>
      <ul v-else class="lv-related-tasks__list">
        <li v-for="row in rows" :key="row.job.id" class="lv-related-tasks__row">
          <span class="lv-related-tasks__label">{{ row.label }}</span>
          <code class="lv-related-tasks__tid" :title="row.job.id">{{ shortId(row.job.id) }}</code>
          <DqTag size="sm" effect="plain" :type="statusTagType(row.job.status)">
            {{ statusLabel(row.job.status) }}
          </DqTag>
          <span v-if="row.job.created_at" class="lv-related-tasks__time">{{ formatTime(row.job.created_at) }}</span>
          <DqButton v-if="row.job.model_call_id" size="sm" type="text" @click="openLog(row.job)">
            {{ $tt('video.longVideoRelatedTasksViewLog') }}
          </DqButton>
          <DqButton v-if="row.job.status === 'failed' || row.job.status === 'cancelled'" size="sm" type="text" @click="emit('retry', row.phase)">
            {{ $tt('video.filmRunRetryAction') }}
          </DqButton>
        </li>
      </ul>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { api } from '@/utils/api';
import { activityStatusLabelKey, formatActivityTime, shortActivityId } from '@/utils/longVideoActivity';
import type { Job } from '@/types';

const props = defineProps<{
  episodeId?: string;
  shotId?: string;
  /** Which generation phases to show (defaults: keyframe + segment). */
  phases?: string[];
  /** Bump to reload (e.g. after generation finishes). */
  refreshToken?: string;
}>();

const emit = defineEmits<{
  (e: 'retry', phase: string): void;
}>();

const { t: $tt, locale } = useI18n();
const router = useRouter();
const expanded = ref(false);
const loading = ref(false);
const jobs = ref<Job[]>([]);

const phaseList = computed(() => props.phases ?? ['keyframe', 'segment']);

interface Row {
  job: Job;
  phase: string;
  label: string;
}

const rows = computed<Row[]>(() => {
  const out: Row[] = [];
  for (const phase of phaseList.value) {
    const job = jobs.value.find((item) => item.phase === phase);
    if (job) out.push({ job, phase, label: phaseLabel(phase) });
  }
  return out;
});

function phaseLabel(phase: string) {
  const keys: Record<string, string> = {
    keyframe: 'video.longVideoRelatedTasksKeyframe',
    segment: 'video.longVideoRelatedTasksSegment',
    cast_identity: 'video.longVideoRelatedTasksPortrait',
    cast_wardrobe: 'video.longVideoRelatedTasksPortrait',
    scene_ref: 'video.longVideoRelatedTasksSceneRef',
  };
  const key = keys[phase] ?? `video.filmPhase_${phase}`;
  const label = $tt(key);
  return label !== key ? label : phase;
}

function shortId(id: string) {
  return shortActivityId(id);
}

function formatTime(iso: string) {
  return formatActivityTime(iso, locale.value);
}

function statusLabel(status: string) {
  const key = activityStatusLabelKey(status);
  const label = $tt(key);
  return label !== key ? label : status;
}

function statusTagType(status: string): 'success' | 'warning' | 'danger' | 'info' {
  if (status === 'completed') return 'success';
  if (status === 'failed') return 'danger';
  if (status === 'cancelled') return 'warning';
  return 'info';
}

/** Model calls are the audit trail behind a job; open the log filtered by job. */
function openLog(job: Job) {
  void router.push({ name: 'model_logs', query: { job_id: job.id } });
}

async function load() {
  const episodeId = props.episodeId?.trim();
  const shotId = props.shotId?.trim();
  if (!episodeId || !shotId) {
    jobs.value = [];
    return;
  }
  loading.value = true;
  try {
    const response = await api.jobs.list({ episode_id: episodeId, shot_id: shotId, limit: 40 });
    jobs.value = response.jobs ?? [];
  } catch {
    jobs.value = [];
  } finally {
    loading.value = false;
  }
}

watch(
  () => [props.episodeId, props.shotId, expanded.value, props.refreshToken] as const,
  ([pid, sid, isOpen]) => {
    if (pid && sid && isOpen) void load();
  },
  { immediate: true },
);

defineExpose({ reload: load });
</script>

<style scoped>
.lv-related-tasks {
  margin-top: 12px;
  padding-top: 10px;
  border-top: 0.5px solid var(--dq-border-subtle);
}

.lv-related-tasks__toggle {
  display: flex;
  width: 100%;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 0;
  border: none;
  background: none;
  font-size: var(--dq-font-size-caption);
  font-weight: 650;
  color: var(--dq-label-secondary);
  cursor: pointer;
}

.lv-related-tasks__chev {
  transition: transform 0.15s ease;
}

.lv-related-tasks__chev.is-open {
  transform: rotate(180deg);
}

.lv-related-tasks__body {
  margin-top: 8px;
}

.lv-related-tasks__hint {
  margin: 0;
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
}

.lv-related-tasks__list {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.lv-related-tasks__row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: var(--dq-font-size-caption);
}

.lv-related-tasks__label {
  min-width: 4.5em;
  font-weight: 600;
  color: var(--dq-label-primary);
}

.lv-related-tasks__tid {
  color: var(--dq-label-secondary);
}

.lv-related-tasks__time {
  color: var(--dq-label-tertiary);
}
</style>
