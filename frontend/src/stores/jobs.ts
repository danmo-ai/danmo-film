import { computed, reactive, ref } from 'vue';
import { defineStore } from 'pinia';
import { api } from '@/utils/api';
import type { Job } from '@/types';

/**
 * Jobs store — the UI's only task state.
 *
 * Film's `film_jobs` table is authoritative; this store is a cache for the
 * drawers and pages that need a live list. It never derives task state from
 * episode activity or provider envelopes.
 */
export const useJobsStore = defineStore('jobs', () => {
  const jobs = ref<Job[]>([]);
  const loading = ref(false);
  const error = ref('');
  const liveProgress = reactive<Record<string, number>>({});

  let pollTimer: ReturnType<typeof setInterval> | null = null;
  let pollRefCount = 0;

  const activeJobs = computed(() => jobs.value.filter((job) => job.status === 'running' || job.status === 'queued'));
  const historyJobs = computed(() => jobs.value.filter((job) => job.status !== 'running' && job.status !== 'queued'));

  function patchProgress(job: Job) {
    if (typeof job.progress === 'number' && job.status !== 'completed') {
      liveProgress[job.id] = job.progress;
    } else if (job.status === 'completed') {
      delete liveProgress[job.id];
    }
  }

  async function refresh(params: { series_id?: string; episode_id?: string; limit?: number } = {}): Promise<Job[]> {
    loading.value = true;
    error.value = '';
    try {
      const response = await api.jobs.list({ limit: 200, ...params });
      jobs.value = response.jobs ?? [];
      jobs.value.forEach(patchProgress);
      return jobs.value;
    } catch (e: unknown) {
      error.value = e instanceof Error ? e.message : String(e);
      return jobs.value;
    } finally {
      loading.value = false;
    }
  }

  async function cancel(jobId: string): Promise<void> {
    await api.jobs.cancel(jobId);
    await refresh();
  }

  function upsert(job: Job) {
    const index = jobs.value.findIndex((row) => row.id === job.id);
    if (index >= 0) jobs.value.splice(index, 1, job);
    else jobs.value.unshift(job);
    patchProgress(job);
  }

  /** Background refresh for open drawers; ref-counted so pages can share it. */
  function ensurePoller() {
    pollRefCount += 1;
    if (pollTimer) return;
    void refresh();
    pollTimer = setInterval(() => {
      void refresh();
    }, 4000);
  }

  function releasePoller() {
    pollRefCount = Math.max(0, pollRefCount - 1);
    if (pollRefCount === 0 && pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  }

  return {
    jobs, loading, error, liveProgress,
    activeJobs, historyJobs,
    refresh, cancel, upsert, ensurePoller, releasePoller,
  };
});
