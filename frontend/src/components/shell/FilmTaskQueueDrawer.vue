<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { storeToRefs } from 'pinia';
import { useJobsStore } from '@/stores/jobs';
import { appEvents } from '@/utils/appEvents';
import { toast } from '@/utils/feedback';
import type { Job } from '@/types';

const { t: $tt } = useI18n();
const open = ref(false);
const jobsStore = useJobsStore();
const { activeJobs, liveProgress } = storeToRefs(jobsStore);

const running = computed(() => activeJobs.value.filter((job) => job.status === 'running'));
const queued = computed(() => activeJobs.value.filter((job) => job.status === 'queued'));
const isEmpty = computed(() => !running.value.length && !queued.value.length);

function onOpenEvent() {
  open.value = true;
}

watch(open, (value) => {
  if (value) {
    jobsStore.ensurePoller();
  } else {
    jobsStore.releasePoller();
  }
});

onMounted(() => {
  appEvents.on('open-global-task-queue', onOpenEvent);
});

onUnmounted(() => {
  appEvents.off('open-global-task-queue', onOpenEvent);
  if (open.value) jobsStore.releasePoller();
});

function progressLabel(jobId: string): string {
  const progress = liveProgress.value[jobId];
  if (typeof progress === 'number') return `${Math.round(progress * 100)}%`;
  return '';
}

function jobLabel(job: Job): string {
  const target = job.target ?? {};
  const entity = target.cast_character_id ?? target.scene_id ?? target.prop_id
    ?? target.long_video_shot_id ?? target.group_id ?? job.episode_title ?? '';
  return [job.phase || job.kind, entity].filter(Boolean).join(' · ') || job.id;
}

async function cancelJob(jobId: string) {
  try {
    await jobsStore.cancel(jobId);
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : String(e));
  }
}
</script>

<template>
  <DqDrawer
    v-model:open="open"
    class="dq-task-queue-drawer"
    :title="$tt('nav.task_queue')"
    size="400px"
    direction="rtl"
  >
    <div class="dq-task-queue-body">
      <p v-if="isEmpty" class="dq-task-queue-empty">{{ $tt('studio.queueEmpty') }}</p>

      <section v-if="running.length" class="dq-task-queue-section">
        <h3 class="dq-task-queue-heading dq-task-queue-heading--dq-accent">
          {{ $tt('studio.running') }}
        </h3>
        <article v-for="job in running" :key="job.id" class="dq-task-queue-item">
          <div class="dq-task-queue-item-head">
            <div class="dq-task-queue-item-main">
              <span class="dq-task-queue-kind">{{ job.kind }}</span>
              <span class="dq-task-queue-model">{{ jobLabel(job) }}</span>
            </div>
            <button type="button" class="dq-task-queue-cancel-btn" @click="cancelJob(job.id)">
              {{ $tt('studio.cancelTask') }}
            </button>
          </div>
          <p v-if="progressLabel(job.id)" class="dq-task-queue-progress-hint">
            {{ progressLabel(job.id) }}
          </p>
        </article>
      </section>

      <section v-if="queued.length" class="dq-task-queue-section">
        <h3 class="dq-task-queue-heading dq-task-queue-heading--muted">
          {{ $tt('studio.queued') }}
        </h3>
        <article v-for="(job, idx) in queued" :key="job.id" class="dq-task-queue-item">
          <div class="dq-task-queue-queued-layout">
            <div class="dq-task-queue-queued-left">
              <span class="dq-task-queue-idx">{{ idx + 1 }}</span>
              <div class="dq-task-queue-queued-main">
                <span class="dq-task-queue-kind">{{ job.kind }}</span>
                <span class="dq-task-queue-row-model">{{ jobLabel(job) }}</span>
              </div>
            </div>
            <button type="button" class="dq-task-queue-cancel-btn" @click="cancelJob(job.id)">
              {{ $tt('studio.cancelTask') }}
            </button>
          </div>
        </article>
      </section>
    </div>
  </DqDrawer>
</template>

<style scoped>
.dq-task-queue-body {
  display: flex;
  flex-direction: column;
  gap: 20px;
  padding: 4px 2px 24px;
}

.dq-task-queue-empty {
  margin: 24px 0;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-sm);
  text-align: center;
}

.dq-task-queue-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.dq-task-queue-heading {
  margin: 0;
  font-size: var(--film-text-2xs);
  font-weight: 650;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}

.dq-task-queue-heading--dq-accent {
  color: var(--film-accent, var(--dq-accent));
}

.dq-task-queue-heading--muted {
  color: var(--dq-label-tertiary);
}

.dq-task-queue-item {
  padding: 12px;
  border: 1px solid var(--film-line, var(--dq-border-subtle));
  border-radius: var(--film-radius-sm);
  background: var(--film-panel, var(--dq-surface-elevated));
}

.dq-task-queue-item-head,
.dq-task-queue-queued-layout {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.dq-task-queue-item-main,
.dq-task-queue-queued-main {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 4px;
}

.dq-task-queue-queued-left {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 10px;
}

.dq-task-queue-idx {
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  border-radius: var(--film-radius-xs);
  background: var(--film-hover);
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
  font-variant-numeric: tabular-nums;
  flex-shrink: 0;
}

.dq-task-queue-kind {
  color: var(--dq-label-primary);
  font-size: var(--film-text-xs);
  font-weight: 550;
}

.dq-task-queue-model,
.dq-task-queue-row-model {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
}

.dq-task-queue-progress-hint {
  margin: 8px 0 0;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-2xs);
}

.dq-task-queue-cancel-btn {
  flex-shrink: 0;
  padding: 4px 8px;
  border: none;
  border-radius: var(--film-radius-xs);
  background: transparent;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
  cursor: pointer;
}

.dq-task-queue-cancel-btn:hover {
  background: color-mix(in srgb, var(--dq-danger) 10%, transparent);
  color: var(--dq-danger);
}
</style>
