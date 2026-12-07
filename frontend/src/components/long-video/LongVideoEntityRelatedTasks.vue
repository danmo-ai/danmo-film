<template>
  <div v-if="episodeId && (row || loading)" class="lv-entity-task">
    <span class="lv-entity-task__label">{{ label }}</span>
    <template v-if="loading">
      <span class="lv-entity-task__hint">{{ $tt('common.loading') }}</span>
    </template>
    <template v-else-if="row">
      <code class="lv-entity-task__tid" :title="row.id">{{ shortId(row.id) }}</code>
      <DqTag size="sm" effect="plain" :type="statusTagType(row.status)">
        {{ statusLabel(row.status) }}
      </DqTag>
      <DqButton v-if="row.model_call_id" size="sm" type="text" @click="openLog(row.id)">
        {{ $tt('video.longVideoRelatedTasksViewLog') }}
      </DqButton>
      <DqButton v-if="row.status === 'failed' || row.status === 'cancelled'" size="sm" type="text" @click="emit('retry')">
        {{ $tt('video.filmRunRetryAction') }}
      </DqButton>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { api } from '@/utils/api';
import { activityStatusLabelKey, shortActivityId } from '@/utils/longVideoActivity';
import type { Job } from '@/types';

const props = defineProps<{
  episodeId?: string;
  /** Job phase for this entity, e.g. cast_identity / scene_ref / prop_ref. */
  phase: string;
  /** Target keys that must match, e.g. { cast_character_id, cast_identity_angle }. */
  match: Record<string, string>;
  label: string;
  refreshToken?: string | null;
}>();

const emit = defineEmits<{
  (e: 'retry'): void;
}>();

const { t: $tt } = useI18n();
const router = useRouter();
const loading = ref(false);
const jobs = ref<Job[]>([]);

const row = computed<Job | null>(() => {
  const match = props.match ?? {};
  if (!Object.values(match).every((value) => String(value || '').trim())) return null;
  return jobs.value.find((job) => job.phase === props.phase
    && Object.entries(match).every(([key, value]) => String(job.target?.[key] ?? '') === String(value))) ?? null;
});

function shortId(id: string) {
  return shortActivityId(id);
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

function openLog(jobId: string) {
  void router.push({ name: 'model_logs', query: { job_id: jobId } });
}

async function load() {
  const episodeId = props.episodeId?.trim();
  if (!episodeId) {
    jobs.value = [];
    return;
  }
  loading.value = true;
  try {
    const response = await api.jobs.list({ episode_id: episodeId, phase: props.phase, limit: 40 });
    jobs.value = response.jobs ?? [];
  } catch {
    jobs.value = [];
  } finally {
    loading.value = false;
  }
}

watch(
  () => [props.episodeId, props.phase, JSON.stringify(props.match), props.refreshToken] as const,
  () => {
    void load();
  },
  { immediate: true },
);
</script>

<style scoped>
.lv-entity-task {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin-top: 8px;
  padding-top: 8px;
  border-top: 0.5px dashed var(--dq-border-subtle);
  font-size: var(--dq-font-size-caption);
}

.lv-entity-task__label {
  font-weight: 600;
  color: var(--dq-label-secondary);
}

.lv-entity-task__tid {
  color: var(--dq-label-secondary);
}

.lv-entity-task__hint {
  color: var(--dq-label-tertiary);
}
</style>
