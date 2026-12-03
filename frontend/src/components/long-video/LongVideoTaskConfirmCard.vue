<template>
  <article
    class="lv-task-card"
    :class="{ 'is-compact': !isPendingReview }"
    :data-section="item.section"
    :data-kind="item.kind"
  >
    <header class="lv-task-card__head">
      <div class="lv-task-card__identity">
        <strong>{{ item.projectTitle }}</strong>
        <span v-if="item.time" class="muted">{{ formatTime(item.time) }}</span>
      </div>
      <span class="lv-task-card__status" :data-status="item.status">{{ statusLabel(item.status) }}</span>
    </header>

    <div class="lv-task-card__content">
      <div class="lv-task-card__main">
        <span class="lv-task-card__stage">{{ stageLabel }}</span>
        <p class="lv-task-card__summary">{{ item.summary }}</p>
        <p v-if="item.error" class="lv-task-card__error">{{ item.error }}</p>
      </div>
      <button type="button" class="lv-task-card__link" @click="emit('open-episode', item.projectId)">
        {{ $tt('video.filmTaskOpenEpisode') }}
      </button>
    </div>

    <template v-if="isPendingReview">
      <div v-if="awaitingShotsRun" class="lv-task-card__ready">
        <strong>{{ $tt('video.filmTaskReadyForShotsTitle') }}</strong>
        <span class="muted">{{ $tt('video.filmTaskReadyForShotsLead') }}</span>
      </div>
      <div v-else class="lv-task-card__stats" aria-label="Review counts">
        <template v-if="item.reviewGate === 'facts'">
          <span><strong>{{ counts.characters }}</strong>{{ $tt('video.filmTaskStatCharacters') }}</span>
          <span><strong>{{ counts.locations }}</strong>{{ $tt('video.filmTaskStatLocations') }}</span>
          <span><strong>{{ counts.scenes }}</strong>{{ $tt('video.filmTaskStatScenes') }}</span>
        </template>
        <template v-else>
          <span><strong>{{ counts.shots }}</strong>{{ $tt('video.filmTaskStatShots') }}</span>
          <span><strong>{{ counts.packages }}</strong>{{ $tt('video.filmTaskStatPackages') }}</span>
          <span v-if="counts.shotIssues" class="is-warn"><strong>{{ counts.shotIssues }}</strong>{{ $tt('video.filmTaskStatShotIssues') }}</span>
        </template>
        <span v-if="counts.issues" :class="{ 'is-warn': counts.blockers }">
          <strong>{{ counts.issues }}</strong>{{ $tt('video.filmTaskStatFindings') }}
        </span>
      </div>
      <p v-if="counts.blockers" class="lv-task-card__warn">
        {{ $tl('blockers', { n: counts.blockers }) }} · {{ $tt('video.filmTaskHasBlockers') }}
      </p>
    </template>

    <template v-else>
      <div class="lv-task-card__meta">
        <span>{{ kindLabel }}</span>
        <span v-if="item.subtitle" class="muted">{{ item.subtitle }}</span>
        <span v-if="item.progress != null && isLive" class="muted">{{ Math.round(item.progress * 100) }}%</span>
      </div>
      <progress v-if="isLive && item.progress != null" :value="item.progress" max="1" />
    </template>

    <footer v-if="hasActions" class="lv-task-card__actions">
      <DqButton
        v-if="awaitingShotsRun"
        size="sm"
        type="primary"
        :disabled="busy"
        @click="emit('continue-shots', item)"
      >{{ $tt('video.filmTaskRunShotsAction') }}</DqButton>
      <DqButton
        v-else-if="isPendingReview"
        size="sm"
        type="primary"
        :disabled="busy"
        @click="emit('start-review', item)"
      >{{ $tl('startReview') }}</DqButton>
      <template v-else-if="item.kind === 'generation'">
        <DqButton v-if="isLive" size="sm" type="danger" :disabled="busy" @click="emit('cancel-generation', item)">
          {{ $tt('studio.cancelTask') }}
        </DqButton>
        <DqButton v-if="canRetry" size="sm" type="primary" :disabled="busy" @click="emit('retry-generation', item)">
          {{ $tt('video.filmRunRetryAction') }}
        </DqButton>
      </template>
    </footer>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { filmTaskReviewCounts, type FilmTaskItem } from '@/utils/longVideoTaskCenter';
import { activityStatusLabelKey, formatActivityTime } from '@/utils/longVideoActivity';
import { taskReviewLabel, type TaskReviewLabelKey } from './taskReviewLabels';

const props = defineProps<{ item: FilmTaskItem; busy?: boolean }>();
const emit = defineEmits<{
  (e: 'start-review', item: FilmTaskItem): void;
  (e: 'continue-shots', item: FilmTaskItem): void;
  (e: 'open-episode', projectId: string): void;
  (e: 'cancel-generation', item: FilmTaskItem): void;
  (e: 'retry-generation', item: FilmTaskItem): void;
}>();

const { t: $tt, locale } = useI18n();
const pipe = computed(() => props.item.pipeline);
const isPendingReview = computed(() => props.item.kind === 'review' && props.item.section === 'needsAction');
const awaitingShotsRun = computed(() => Boolean(
  pipe.value?.workflow.facts_approved
  && !pipe.value?.workflow.shots_approved
  && pipe.value?.workflow.awaiting_review !== 'shots'
  && !pipe.value?.shot_list?.length,
));
const counts = computed(() => filmTaskReviewCounts(pipe.value));
const isLive = computed(() => props.item.status === 'running' || props.item.status === 'queued');
const canRetry = computed(() => {
  const task = props.item.task;
  if (!task || !['failed', 'cancelled'].includes(props.item.status)) return false;
  return task.kind.startsWith('image.') || task.kind.startsWith('video.');
});
const hasActions = computed(() => isPendingReview.value || (props.item.kind === 'generation' && (isLive.value || canRetry.value)));
const kindLabel = computed(() => $tt(`video.filmTaskKind_${props.item.kind}`));
const stageLabel = computed(() => {
  if (!isPendingReview.value) return kindLabel.value;
  if (awaitingShotsRun.value) return $tt('video.filmTaskRunShotsKicker');
  return props.item.reviewGate === 'shots' ? $tt('video.filmTaskGate2Kicker') : $tt('video.filmTaskGate1Kicker');
});

function $tl(key: TaskReviewLabelKey, params?: Record<string, string | number>): string {
  return taskReviewLabel(locale.value, key, params);
}

function statusLabel(status: string): string {
  if (status === 'awaiting_review') return $tt('video.filmWorkflowStatus_awaiting_review');
  if (status === 'rejected') return $tt('video.filmWorkflowStatus_rejected');
  const key = activityStatusLabelKey(status);
  const label = $tt(key);
  return label === key ? status : label;
}

function formatTime(value: string): string {
  return formatActivityTime(value, locale.value);
}
</script>

<style scoped>
.lv-task-card { display: grid; gap: 10px; padding: 14px 16px; border: 1px solid var(--film-line); border-radius: 14px; background: color-mix(in srgb, var(--film-panel) 92%, transparent); }
.lv-task-card[data-section='needsAction'] { border-color: color-mix(in srgb, var(--film-accent) 28%, var(--film-line)); }
.lv-task-card.is-compact { gap: 7px; padding-block: 11px; border-radius: 10px; box-shadow: none; }
.lv-task-card__head, .lv-task-card__content, .lv-task-card__identity, .lv-task-card__meta { display: flex; align-items: center; gap: 8px 12px; }
.lv-task-card__head { justify-content: space-between; }
.lv-task-card__identity { flex-wrap: wrap; }
.lv-task-card__head strong { font-size: 14px; font-weight: 650; }
.lv-task-card__status { color: var(--dq-label-tertiary); font-size: 11px; }
.lv-task-card__status[data-status='awaiting_review'], .lv-task-card__status[data-status='rejected'] { color: var(--dq-warning, #a15c12); }
.lv-task-card__status[data-status='completed'] { color: var(--dq-success, #1f7a4d); }
.lv-task-card__status[data-status='failed'] { color: var(--dq-danger); }
.lv-task-card__content { align-items: flex-start; }
.lv-task-card__main { display: grid; gap: 4px; min-width: 0; }
.lv-task-card__stage { color: var(--film-accent); font-size: 11px; font-weight: 700; }
.lv-task-card__summary { margin: 0; color: var(--dq-label-secondary); font-size: 13px; line-height: 1.55; }
.lv-task-card__link { margin-left: auto; padding: 0; border: 0; background: none; color: var(--film-accent); font-size: 12px; white-space: nowrap; cursor: pointer; }
.lv-task-card__error { margin: 3px 0 0; color: var(--dq-danger); font-size: 12px; overflow-wrap: anywhere; }
.lv-task-card__stats { display: flex; flex-wrap: wrap; gap: 8px 18px; color: var(--dq-label-tertiary); font-size: 11px; }
.lv-task-card__stats strong { margin-right: 4px; color: var(--dq-label-primary); font-size: 16px; }
.lv-task-card__stats .is-warn strong, .lv-task-card__warn { color: var(--dq-warning, #a15c12); }
.lv-task-card__warn { margin: 0; font-size: 11px; }
.lv-task-card__ready { display: grid; gap: 4px; font-size: 12px; }
.lv-task-card__meta { flex-wrap: wrap; color: var(--film-accent); font-size: 11px; }
.lv-task-card progress { width: 100%; height: 4px; accent-color: var(--film-accent); }
.lv-task-card__actions { display: flex; justify-content: flex-end; }
.muted { color: var(--dq-label-tertiary); font-size: 11px; }
@media (max-width: 560px) { .lv-task-card__content { flex-wrap: wrap; } .lv-task-card__link { margin-left: 0; } }
</style>
