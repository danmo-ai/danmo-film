<template>
  <article
    class="lv-task-card"
    :data-section="item.section"
    :data-kind="item.kind"
  >
    <header class="lv-task-card__head">
      <div class="lv-task-card__identity">
        <strong>{{ item.episodeTitle }}</strong>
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
      <button v-if="item.episodeId" type="button" class="lv-task-card__link" @click="emit('open-episode', item.episodeId)">
        {{ $tt('video.filmTaskOpenEpisode') }}
      </button>
    </div>

    <div class="lv-task-card__meta">
      <span>{{ kindLabel }}</span>
      <span v-if="item.subtitle" class="muted">{{ item.subtitle }}</span>
      <span v-if="item.job?.attempt && item.job.attempt > 1" class="muted">#{{ item.job.attempt }}</span>
      <span v-if="item.progress != null && isLive" class="muted">{{ Math.round(item.progress * 100) }}%</span>
    </div>
    <progress v-if="isLive && item.progress != null" :value="item.progress" max="1" />

    <template v-if="isPendingReview">
      <div class="lv-task-card__stats" aria-label="Review counts">
        <span><strong>{{ counts.characters }}</strong>{{ $tt('video.filmTaskStatCharacters') }}</span>
        <span><strong>{{ counts.locations }}</strong>{{ $tt('video.filmTaskStatLocations') }}</span>
        <span><strong>{{ counts.scenes }}</strong>{{ $tt('video.filmTaskStatScenes') }}</span>
        <span><strong>{{ counts.shots }}</strong>{{ $tt('video.filmTaskStatShots') }}</span>
        <span><strong>{{ counts.packages }}</strong>{{ $tt('video.filmTaskStatPackages') }}</span>
        <span v-if="counts.shotIssues" class="is-warn"><strong>{{ counts.shotIssues }}</strong>{{ $tt('video.filmTaskStatShotIssues') }}</span>
        <span v-if="counts.issues" :class="{ 'is-warn': counts.blockers }">
          <strong>{{ counts.issues }}</strong>{{ $tt('video.filmTaskStatFindings') }}
        </span>
      </div>
      <p v-if="counts.blockers" class="lv-task-card__warn">
        {{ $tl('blockers', { n: counts.blockers }) }} · {{ $tt('video.filmTaskHasBlockers') }}
      </p>
    </template>

    <footer v-if="hasActions" class="lv-task-card__actions">
      <DqButton
        v-if="isPendingReview"
        size="sm"
        type="primary"
        :disabled="busy"
        @click="emit('start-review', item)"
      >{{ $tl('startReview') }}</DqButton>
      <template v-else>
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
  (e: 'open-episode', episodeId: string): void;
  (e: 'cancel-generation', item: FilmTaskItem): void;
  (e: 'retry-generation', item: FilmTaskItem): void;
}>();

const { t: $tt, locale } = useI18n();
const isPendingReview = computed(() => props.item.kind === 'review' && props.item.section === 'needsAction');
const counts = computed(() => filmTaskReviewCounts(props.item.pipeline));
const isLive = computed(() => props.item.status === 'running' || props.item.status === 'queued');
const canRetry = computed(() => Boolean(
  props.item.job && (props.item.status === 'failed' || props.item.status === 'cancelled'),
));
const hasActions = computed(() => isPendingReview.value || isLive.value || canRetry.value);
const kindLabel = computed(() => $tt(`video.filmTaskKind_${props.item.kind}`));
const stageLabel = computed(() => {
  if (isPendingReview.value) return $tt('video.filmTaskBlueprintKicker');
  const phase = props.item.job?.phase;
  if (!phase) return kindLabel.value;
  const key = `video.filmPhase_${phase}`;
  const label = $tt(key);
  return label === key ? phase : label;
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
.lv-task-card { display: grid; gap: 10px; padding: 14px 16px; border: 1px solid var(--film-line); border-radius: var(--film-radius-md); background: color-mix(in srgb, var(--film-panel) 92%, transparent); }
.lv-task-card[data-section='running'] { border-color: color-mix(in srgb, var(--film-accent) 28%, var(--film-line)); }
.lv-task-card__head, .lv-task-card__content, .lv-task-card__identity, .lv-task-card__meta { display: flex; align-items: center; gap: 8px 12px; }
.lv-task-card__head { justify-content: space-between; }
.lv-task-card__identity { flex-wrap: wrap; }
.lv-task-card__head strong { font-size: var(--film-text); font-weight: 650; }
.lv-task-card__status { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-task-card__status[data-status='completed'] { color: var(--dq-success, var(--dq-success)); }
.lv-task-card__status[data-status='failed'] { color: var(--dq-danger); }
.lv-task-card__status[data-status='cancelled'] { color: var(--dq-warning, var(--dq-warning)); }
.lv-task-card__content { align-items: flex-start; }
.lv-task-card__main { display: grid; gap: 4px; min-width: 0; }
.lv-task-card__stage { color: var(--film-accent); font-size: var(--film-text-2xs); font-weight: 700; }
.lv-task-card__summary { margin: 0; color: var(--dq-label-secondary); font-size: var(--film-text-sm); line-height: 1.55; overflow-wrap: anywhere; }
.lv-task-card__link { margin-left: auto; padding: 0; border: 0; background: none; color: var(--film-accent); font-size: var(--film-text-xs); white-space: nowrap; cursor: pointer; }
.lv-task-card__error { margin: 3px 0 0; color: var(--dq-danger); font-size: var(--film-text-xs); overflow-wrap: anywhere; }
.lv-task-card__stats { display: flex; flex-wrap: wrap; gap: 8px 18px; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-task-card__stats strong { margin-right: 4px; color: var(--dq-label-primary); font-size: var(--film-text-lg); }
.lv-task-card__stats .is-warn strong, .lv-task-card__warn { color: var(--dq-warning, var(--dq-warning)); }
.lv-task-card__warn { margin: 0; font-size: var(--film-text-2xs); }
.lv-task-card__meta { flex-wrap: wrap; color: var(--film-accent); font-size: var(--film-text-2xs); }
.lv-task-card progress { width: 100%; height: 4px; accent-color: var(--film-accent); }
.lv-task-card__actions { display: flex; justify-content: flex-end; gap: 8px; }
.muted { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
@media (max-width: 560px) { .lv-task-card__content { flex-wrap: wrap; } .lv-task-card__link { margin-left: 0; } }
</style>
