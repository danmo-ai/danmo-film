<template>
  <section v-if="items.length" class="lv-confirm-panel" aria-live="polite">
    <header class="lv-confirm-panel__head">
      <div>
        <p class="film-eyebrow">{{ $tt('video.filmTaskReview') }}</p>
        <h3>{{ $tt('video.filmTaskSectionNeedsAction', { n: items.length }) }}</h3>
      </div>
      <DqButton size="sm" type="text" :loading="loading" @click="load">{{ $tt('gallery.refresh') }}</DqButton>
    </header>
    <p class="lv-confirm-panel__lead">{{ $tt('video.longVideoConfirmationLead') }}</p>
    <div class="lv-confirm-panel__list">
      <LongVideoTaskConfirmCard
        v-for="item in items"
        :key="item.id"
        :item="item"
        :busy="actionBusy || executionBusy"
        @start-review="startReview"
        @open-episode="emit('open-episode', $event)"
      />
    </div>

    <LongVideoTaskReviewDialog
      v-if="reviewItem"
      :open="Boolean(reviewItem)"
      :item="reviewItem"
      :busy="actionBusy || executionBusy"
      :approving="actionBusy"
      @close="reviewItem = null"
      @approve-blueprint="onApproveBlueprint"
      @resume="onResume"
      @reject="rejectReview"
      @open-episode="emit('open-episode', $event)"
    />
  </section>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { api } from '@/utils/api';
import { appEvents } from '@/utils/appEvents';
import { confirm, toast } from '@/utils/feedback';
import { $tt } from '@/utils/i18n';
import { buildConfirmationItems } from '@/utils/longVideoConfirmations';
import { applyShotsApprovalToEpisode, type FilmTaskItem } from '@/utils/longVideoTaskCenter';
import { useRunConfirmationStore } from '@/stores/runConfirmation';
import { buildSeriesRosterForParse } from '@/utils/longVideoParseRoster';
import { continuityBridgeForParse } from '@/utils/longVideoTimeline';
import { buildWorkspaceSnapshot, resolveScriptText } from '@/utils/longVideoEpisode';
import { chapterAnalysisFromPipeline } from '@/utils/scriptPipeline';
import { isScriptParseError } from '@/utils/scriptParseError';
import LongVideoTaskConfirmCard from './LongVideoTaskConfirmCard.vue';
import LongVideoTaskReviewDialog from './LongVideoTaskReviewDialog.vue';
import type {
  LongVideoEpisodeState,
  LongVideoSeriesDetail,
  LongVideoSeriesEpisodeSummary,
} from '@/types';

const props = defineProps<{
  seriesId: string;
  seriesDetail: LongVideoSeriesDetail | null;
  episodes: LongVideoSeriesEpisodeSummary[];
}>();

const emit = defineEmits<{
  (e: 'changed'): void;
  (e: 'open-episode', episodeId: string): void;
}>();

const runConfirmation = useRunConfirmationStore();
const loading = ref(false);
const actionBusy = ref(false);
const executionBusy = ref(false);
const reviewItem = ref<FilmTaskItem | null>(null);
const items = ref<FilmTaskItem[]>([]);
const episodeStates = ref<Record<string, LongVideoEpisodeState>>({});

function episodeTitle(episodeId: string): string {
  return props.episodes.find((episode) => episode.episode_id === episodeId)?.title
    ?? $tt('video.filmTaskEpisodeAssets');
}

async function load() {
  if (loading.value || !props.episodes.length) return;
  loading.value = true;
  try {
    const states: Record<string, LongVideoEpisodeState> = {};
    await Promise.all(props.episodes.map(async (episode) => {
      try {
        const detail = await api.longVideo.getEpisode(episode.episode_id);
        if (detail.state) states[episode.episode_id] = detail.state;
      } catch {
        /* a missing episode never blocks the other confirmations */
      }
    }));
    episodeStates.value = states;
    items.value = buildConfirmationItems({
      episodeStates: states,
      episodeTitle,
      labels: {
        blueprintReview: $tt('video.filmTaskBlueprintReview'),
        needBlueprint: $tt('video.longVideoPipeNeedBlueprint'),
        reviewFailed: $tt('video.filmTaskReviewResult'),
      },
    });
  } finally {
    loading.value = false;
  }
}

function startReview(item: FilmTaskItem) {
  if (item.kind !== 'review') return;
  reviewItem.value = item;
  void api.production.blueprintReview(item.episodeId).then((packet) => {
    if (reviewItem.value?.id === item.id) {
      reviewItem.value = { ...item, reviewPacket: packet };
    }
  }).catch((error) => {
    toast.error(error instanceof Error ? error.message : String(error));
  });
}

function applyProcessResultToState(state: LongVideoEpisodeState, result: import('@/utils/api').ScriptParsePipelineResult): LongVideoEpisodeState {
  const next = applyShotsApprovalToEpisode(state, result);
  return {
    ...next,
    chapter_analysis: chapterAnalysisFromPipeline(result.script_pipeline),
  };
}

function buildProcessBody(
  item: FilmTaskItem,
  instruction: string,
  rerun?: { stage: string; sceneId?: string; sceneIds?: string[]; shotId?: string },
): Record<string, unknown> {
  const state = item.episodeState!;
  const snapshot = buildWorkspaceSnapshot(state, props.seriesDetail?.state ?? null);
  return {
    script_text: resolveScriptText(state),
    title: state.chapter_title || state.title,
    locale: item.pipeline?.locale || 'zh',
    long_video_episode_id: item.episodeId,
    existing_pipeline: rerun?.stage ? item.pipeline : undefined,
    existing_roster: buildSeriesRosterForParse(
      props.seriesDetail?.state.characters,
      props.seriesDetail?.state.scenes,
      snapshot?.characters ?? state.characters ?? [],
      snapshot?.scenes ?? state.scenes ?? [],
    ),
    continuity_bridge: continuityBridgeForParse(state),
    rerun_stage: rerun?.stage,
    only_scene_ids: rerun?.sceneIds ?? (rerun?.sceneId ? [rerun.sceneId] : undefined),
    only_shot_ids: rerun?.shotId ? [rerun.shotId] : undefined,
    instruction,
  };
}

function openProcessConfirmation(
  item: FilmTaskItem,
  rerun?: { stage: string; sceneId?: string; sceneIds?: string[]; shotId?: string },
) {
  const stage = rerun?.stage ?? '';
  runConfirmation.open({
    title: rerun
      ? $tt('video.filmRunRerunTitle', { stage })
      : $tt('video.filmRunParseTitle'),
    confirmLabel: rerun ? $tt('video.filmRunRetryAction') : $tt('video.filmRunConfirmAction'),
    modelLabel: '',
    lastError: item.pipeline?.workflow.error || '',
    resumeStage: stage,
    showInstruction: true,
    running: () => executionBusy.value,
    previewRequest: (instruction) => api.gen.scriptParsePreview(buildProcessBody(item, instruction, rerun) as never),
    buildRequest: (instruction) => buildProcessBody(item, instruction, rerun),
    confirm: async (instruction) => {
      await executeProcess(item, buildProcessBody(item, instruction, rerun));
    },
  });
}

async function executeProcess(item: FilmTaskItem, body: Record<string, unknown>) {
  if (!item.episodeState) return;
  executionBusy.value = true;
  const episodeId = item.episodeId;
  const baseState = () => episodeStates.value[episodeId] ?? item.episodeState!;
  try {
    const result = await api.gen.scriptParseProcessStream(body as never, undefined, (checkpoint) => {
      episodeStates.value = {
        ...episodeStates.value,
        [episodeId]: applyProcessResultToState(baseState(), checkpoint),
      };
    });
    const saved = result.episode_state
      ? { state: result.episode_state }
      : await api.longVideo.updateEpisode(episodeId, {
        state: applyProcessResultToState((await api.longVideo.getEpisode(episodeId)).state, result),
      });
    episodeStates.value = { ...episodeStates.value, [episodeId]: saved.state as LongVideoEpisodeState };
    toast.success($tt('video.filmTaskRunSaved'));
    emit('changed');
    await load();
  } catch (error) {
    const msg = error instanceof Error ? error.message : String(error);
    const failedPipe = (isScriptParseError(error) ? error.scriptPipeline : null)
      ?? baseState().script_pipeline;
    if (failedPipe) {
      const failedState = {
        ...baseState(),
        script_pipeline: {
          ...failedPipe,
          workflow: {
            ...failedPipe.workflow,
            status: 'failed',
            error: msg,
          },
        },
      };
      episodeStates.value = { ...episodeStates.value, [episodeId]: failedState };
      try {
        await api.longVideo.updateEpisode(episodeId, { state: failedState });
      } catch {
        /* keep local failed state */
      }
    }
    toast.error(msg);
    void load();
  } finally {
    executionBusy.value = false;
  }
}

/** The single human checkpoint: approve the reviewed blueprint. */
async function onApproveBlueprint(item: FilmTaskItem) {
  if (actionBusy.value || executionBusy.value) return;
  actionBusy.value = true;
  try {
    await api.production.blueprintReview(item.episodeId);
    await api.production.approveBlueprint(item.episodeId, { approved_by: 'series_review' });
    const result = await api.gen.scriptParseGetPipeline(item.episodeId);
    if (!result.episode_state) throw new Error('authoritative approved episode projection missing');
    episodeStates.value = { ...episodeStates.value, [item.episodeId]: result.episode_state };
    reviewItem.value = null;
    toast.success('剧本制作方案已确认 / Production blueprint approved');
    emit('changed');
    await load();
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    actionBusy.value = false;
  }
}

/** A failed parse reruns the full blueprint session. */
function onResume(item: FilmTaskItem) {
  if (item.kind !== 'review' || !item.pipeline) return;
  reviewItem.value = null;
  openProcessConfirmation(item);
}

/** Reject reruns the full blueprint session: story, story review, direction, direction review. */
async function rejectReview(item: FilmTaskItem) {
  if (!item.pipeline || actionBusy.value || executionBusy.value) return;
  try {
    await confirm($tt('video.filmTaskRejectConfirm'), $tt('video.filmTaskRejectAction'), { type: 'warning' });
  } catch {
    return;
  }
  reviewItem.value = null;
  openProcessConfirmation(item);
}

watch(
  () => [props.seriesId, props.episodes.map((episode) => episode.episode_id).join(',')] as const,
  () => { void load(); },
  { immediate: true },
);

onMounted(() => {
  appEvents.on('episode-tasks-changed', load);
});

onBeforeUnmount(() => {
  appEvents.off('episode-tasks-changed', load);
});

defineExpose({ reload: load });
</script>

<style scoped>
.lv-confirm-panel {
  display: grid;
  gap: 10px;
  padding: 16px 18px;
  border: 1px solid color-mix(in srgb, var(--film-accent) 26%, var(--film-line));
  border-radius: var(--film-radius-md);
  background: color-mix(in srgb, var(--film-panel) 94%, transparent);
}

.lv-confirm-panel__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.lv-confirm-panel__head h3 {
  margin: 4px 0 0;
  color: var(--dq-label-primary);
  font-size: var(--film-text-lg);
  font-weight: 650;
}

.lv-confirm-panel__lead {
  margin: 0;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-xs);
  line-height: 1.6;
}

.lv-confirm-panel__list {
  display: grid;
  gap: 10px;
}
</style>
