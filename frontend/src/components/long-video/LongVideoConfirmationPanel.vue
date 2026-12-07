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
      :saving-ending="endingSaveBusy"
      @close="reviewItem = null"
      @approve-blueprint="onApproveBlueprint"
      @resume="onResume"
      @repair="onRepair"
      @reject="rejectReview"
      @open-episode="emit('open-episode', $event)"
      @update-episode-exit="onUpdateEpisodeExit"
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
import { chapterAnalysisFromPipeline, resumeStageFromPipeline } from '@/utils/scriptPipeline';
import { isScriptParseError } from '@/utils/scriptParseError';
import LongVideoTaskConfirmCard from './LongVideoTaskConfirmCard.vue';
import LongVideoTaskReviewDialog from './LongVideoTaskReviewDialog.vue';
import type {
  EpisodeExitState,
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
const endingSaveBusy = ref(false);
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
    model: props.seriesDetail?.state.script_parse_llm_model || undefined,
    long_video_episode_id: item.episodeId,
    existing_pipeline: rerun?.stage ? item.pipeline : undefined,
    existing_roster: buildSeriesRosterForParse(
      props.seriesDetail?.state.characters,
      props.seriesDetail?.state.scenes,
      snapshot?.characters ?? state.characters ?? [],
      snapshot?.scenes ?? state.scenes ?? [],
    ),
    continuity_bridge: continuityBridgeForParse(state),
    target_duration_sec: state.target_duration_sec ?? 60,
    segment_duration_sec: state.segment_duration_sec ?? 5,
    max_clip_sec: 15,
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
    modelLabel: props.seriesDetail?.state.script_parse_llm_model || '',
    lastError: item.pipeline?.workflow.error || '',
    resumeStage: stage,
    running: () => executionBusy.value,
    parseParameters: rerun?.stage === 'direction_scenes' ? {
      targetDurationSec: item.episodeState?.target_duration_sec ?? 60,
      segmentDurationSec: item.episodeState?.segment_duration_sec ?? 5,
      targetDurationOptions: [8, 12, 30, 60, 90, 120],
      segmentDurationOptions: [5, 8, 10, 12, 15],
      estimatedShotCount: Math.max(1, Math.ceil((item.episodeState?.target_duration_sec ?? 60) / (item.episodeState?.segment_duration_sec ?? 5))),
      estimatedTotalDurationSec: item.episodeState?.target_duration_sec ?? 60,
      onChange: (patch) => {
        const next = { ...item.episodeState!, ...patch };
        item = { ...item, episodeState: next };
        episodeStates.value = { ...episodeStates.value, [item.episodeId]: next };
      },
    } : undefined,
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
async function onApproveBlueprint(item: FilmTaskItem, exit: EpisodeExitState) {
  if (actionBusy.value || executionBusy.value || endingSaveBusy.value) return;
  actionBusy.value = true;
  try {
    if (!(await persistEpisodeExit(item, exit))) return;
    await api.production.blueprintReview(item.episodeId);
    await api.production.approveBlueprint(item.episodeId, { approved_by: 'series_review' });
    const result = await api.gen.scriptParseGetPipeline(item.episodeId);
    if (!result.episode_state) throw new Error('authoritative approved episode projection missing');
    episodeStates.value = { ...episodeStates.value, [item.episodeId]: result.episode_state };
    const approvedExit = result.script_pipeline.episode_exit;
    const state = item.episodeState;
    if (approvedExit && state && props.seriesDetail) {
      const sourceID = state.continuity_bridge?.previous_episode_id;
      const sourceExit = sourceID
        ? props.seriesDetail.state.episode_continuity?.[sourceID]?.exit_state?.ending_summary
          ?? props.seriesDetail.state.episode_continuity?.[sourceID]?.prev_summary
        : undefined;
      await api.longVideo.updateSeries(props.seriesId, {
        title: props.seriesDetail.title,
        state: {
          ...props.seriesDetail.state,
          episode_continuity: {
            ...(props.seriesDetail.state.episode_continuity ?? {}),
            [item.episodeId]: {
              prev_summary: sourceExit ?? state.continuity_bridge?.previous_ending_summary ?? state.opening_from_prev ?? '',
              ending_summary: approvedExit.ending_summary,
              exit_state: approvedExit,
            },
          },
        },
      });
    }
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

/** A failed parse has no blueprint to approve yet: resume from its saved checkpoint. */
function onResume(item: FilmTaskItem) {
  if (item.kind !== 'review' || !item.pipeline) return;
  const stage = resumeStageFromPipeline(item.pipeline) || 'story_scenes';
  reviewItem.value = null;
  openProcessConfirmation(item, { stage });
}

function onRepair(item: FilmTaskItem) {
  if (item.kind !== 'review' || !item.pipeline) return;
  const sceneId = item.pipeline.rule_findings?.find((finding) => finding.severity === 'blocker' && finding.status === 'open')?.scene_id;
  reviewItem.value = null;
  openProcessConfirmation(item, { stage: 'story_scenes', sceneId });
}

/** Reject = send the blueprint back for a full re-run (story → direction → review). */
async function rejectReview(item: FilmTaskItem) {
  if (!item.pipeline || actionBusy.value || executionBusy.value) return;
  try {
    await confirm($tt('video.filmTaskRejectConfirm'), $tt('video.filmTaskRejectAction'), { type: 'warning' });
  } catch {
    return;
  }
  reviewItem.value = null;
  openProcessConfirmation(item, { stage: 'story_scenes' });
}

async function persistEpisodeExit(item: FilmTaskItem, exit: EpisodeExitState): Promise<FilmTaskItem | null> {
  if (!item.episodeState || !item.pipeline) return null;
  const next = {
    ...item.episodeState,
    episode_exit: exit,
    script_pipeline: { ...item.pipeline, episode_exit: exit },
  };
  await api.longVideo.updateEpisode(item.episodeId, { state: next });
  episodeStates.value = { ...episodeStates.value, [item.episodeId]: next };
  const updated = { ...item, episodeState: next, pipeline: next.script_pipeline };
  if (reviewItem.value?.id === item.id) reviewItem.value = updated;
  return updated;
}

async function onUpdateEpisodeExit(item: FilmTaskItem, exit: EpisodeExitState) {
  if (endingSaveBusy.value || actionBusy.value) return;
  endingSaveBusy.value = true;
  try {
    if (await persistEpisodeExit(item, exit)) {
      if (reviewItem.value?.id === item.id) {
        reviewItem.value = {
          ...reviewItem.value,
          episodeState: episodeStates.value[item.episodeId],
          pipeline: episodeStates.value[item.episodeId]?.script_pipeline,
        };
      }
      emit('changed');
    }
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    endingSaveBusy.value = false;
  }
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
