<template>
  <section class="lv-task-page">
    <header class="lv-task-page__head">
      <div>
        <p class="film-eyebrow">Tasks</p>
        <h2>{{ $tt('video.filmTaskPageTitle') }}</h2>
        <p class="lv-task-page__sub">{{ $tt('video.filmTaskPageLead') }}</p>
      </div>
      <div class="lv-task-page__totals">
        <span><strong>{{ needsAction.length }}</strong>{{ $tt('video.filmTaskReview') }}</span>
        <span><strong>{{ running.length }}</strong>{{ $tt('video.filmTaskActive') }}</span>
        <DqButton size="sm" type="text" :loading="loading" @click="load">{{ $tt('gallery.refresh') }}</DqButton>
      </div>
    </header>

    <p v-if="loadError" class="lv-task-page__error" role="alert">{{ loadError }}</p>
    <p v-else-if="loading && !allItems.length" class="lv-task-page__empty">{{ $tt('common.loading') }}</p>

    <div v-else-if="!allItems.length" class="lv-task-page__blank">
      <h3>{{ $tt('video.filmTaskEmptyTitle') }}</h3>
      <p>{{ $tt('video.filmTaskEmptyLead') }}</p>
    </div>

    <template v-else>
      <div v-if="!needsAction.length && !running.length" class="lv-task-page__none">
        {{ $tt('video.filmTaskNonePending') }}
      </div>

      <section v-if="needsAction.length" class="lv-task-page__section">
        <h3>{{ $tt('video.filmTaskSectionNeedsAction', { n: needsAction.length }) }}</h3>
        <LongVideoTaskConfirmCard
          v-for="item in needsAction"
          :key="item.id"
          :item="item"
          :busy="actionBusy || executionBusy"
          @start-review="startReview"
          @open-episode="openEpisode"
        />
      </section>

      <section v-if="running.length" class="lv-task-page__section">
        <h3>{{ $tt('video.filmTaskSectionRunning', { n: running.length }) }}</h3>
        <LongVideoTaskConfirmCard
          v-for="item in running"
          :key="item.id"
          :item="item"
          :busy="actionBusy || executionBusy"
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
            :busy="actionBusy || executionBusy"
            @cancel-generation="cancelGeneration"
            @retry-generation="retryGeneration"
            @open-episode="openEpisode"
          />
        </div>
      </details>
    </template>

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
      @open-episode="openEpisode"
      @update-episode-exit="onUpdateEpisodeExit"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { storeToRefs } from 'pinia';
import { api } from '@/utils/api';
import type { LongVideoProjectActivityItem } from '@/utils/api';
import { appEvents } from '@/utils/appEvents';
import { confirm, toast } from '@/utils/feedback';
import { $tt } from '@/utils/i18n';
import {
  applyShotsApprovalToProject,
  buildFilmTaskItems,
  filmTaskSections,
  projectTaskOwnerId,
  type FilmTaskItem,
} from '@/utils/longVideoTaskCenter';
import { useTasksStore } from '@/stores/tasks';
import { useRunConfirmationStore } from '@/stores/runConfirmation';
import LongVideoTaskConfirmCard from './LongVideoTaskConfirmCard.vue';
import LongVideoTaskReviewDialog from './LongVideoTaskReviewDialog.vue';
import { buildSeriesRosterForParse } from '@/utils/longVideoParseRoster';
import { continuityBridgeForParse } from '@/utils/longVideoTimeline';
import { buildWorkspaceSnapshot, resolveScriptText } from '@/utils/longVideoProject';
import { chapterAnalysisFromPipeline, resumeStageFromPipeline } from '@/utils/scriptPipeline';
import { isScriptParseError } from '@/utils/scriptParseError';
import type {
  EpisodeExitState,
  LongVideoProjectState,
  LongVideoSeriesDetail,
  LongVideoSeriesEpisodeSummary,
  Task,
} from '@/types';

interface TaskRow extends Task {
  created_at?: string;
  completed_at?: string;
  error_message?: string;
  error?: string;
}

const props = defineProps<{
  seriesId: string;
  seriesDetail: LongVideoSeriesDetail | null;
  episodes: LongVideoSeriesEpisodeSummary[];
}>();

const emit = defineEmits<{
  (e: 'changed'): void;
  (e: 'open-episode', projectId: string): void;
}>();

const route = useRoute();
const tasksStore = useTasksStore();
const runConfirmation = useRunConfirmationStore();
const { liveTaskProgress } = storeToRefs(tasksStore);

const loading = ref(false);
const loadError = ref('');
const actionBusy = ref(false);
const executionBusy = ref(false);
const endingSaveBusy = ref(false);
const reviewItem = ref<FilmTaskItem | null>(null);
const showHistory = ref(false);
const generationTasks = ref<TaskRow[]>([]);
const activities = ref<Record<string, LongVideoProjectActivityItem[]>>({});
const projectStates = ref<Record<string, LongVideoProjectState>>({});
const focusProjectId = ref('');

const episodeById = computed(() => new Map(props.episodes.map((episode) => [episode.episode_project_id, episode])));
const ownerIds = computed(() => new Set<string>([
  props.seriesId,
  ...props.episodes.map((episode) => episode.episode_project_id),
]));

function projectTitle(projectId: string): string {
  return episodeById.value.get(projectId)?.title ?? $tt('video.filmTaskProjectAssets');
}

const allItems = computed(() => buildFilmTaskItems({
  generationTasks: generationTasks.value,
  activities: activities.value,
  projectStates: projectStates.value,
  projectTitle,
  labels: {
    parseKind: $tt('video.filmTaskKind_parse'),
    blueprintReview: $tt('video.filmTaskBlueprintReview'),
    needBlueprint: $tt('video.longVideoPipeNeedBlueprint'),
    reviewDone: $tt('video.filmTaskReviewResult'),
  },
  liveProgress: liveTaskProgress.value,
}));

const sections = computed(() => filmTaskSections(allItems.value));
const needsAction = computed(() => sections.value.needsAction);
const running = computed(() => sections.value.running);
const closed = computed(() => sections.value.closed);

watch(() => route.query, (query) => {
  focusProjectId.value = String(query.project || '');
}, { immediate: true });

async function refreshGeneration() {
  const response = await api.gen.listMediaTasks({ limit: 200 }) as { tasks?: TaskRow[] };
  generationTasks.value = (response.tasks ?? []).filter((task) => ownerIds.value.has(projectTaskOwnerId(task)));
}

async function load() {
  if (loading.value) return;
  loading.value = true;
  loadError.value = '';
  try {
    await refreshGeneration();
    const states: Record<string, LongVideoProjectState> = {};
    const activityRows: Record<string, LongVideoProjectActivityItem[]> = {};
    await Promise.all(props.episodes.map(async (episode) => {
      const projectId = episode.episode_project_id;
      try {
        const [detail, activity] = await Promise.all([
          api.longVideo.getProject(projectId),
          api.longVideo.listProjectActivity(projectId, { limit: 300 }),
        ]);
        if (detail.state) {
          let state = detail.state;
          if (state.script_pipeline?.script_id) {
            // The engine file is authoritative. Reconcile the roster and shots
            // once, including work done from the task center in another tab.
            const result = await api.gen.scriptParseGetPipeline(projectId);
            if (!result.project_state) throw new Error('authoritative episode projection missing');
            state = result.project_state;
          }
          states[projectId] = state;
        }
        activityRows[projectId] = activity.items ?? [];
      } catch {
        activityRows[projectId] = [];
      }
    }));
    projectStates.value = states;
    activities.value = activityRows;
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : String(error);
  } finally {
    loading.value = false;
  }
}

function openEpisode(projectId: string) {
  if (projectId) {
    reviewItem.value = null;
    emit('open-episode', projectId);
  }
}

function startReview(item: FilmTaskItem) {
  if (item.kind === 'review' && item.section === 'needsAction') {
    reviewItem.value = item;
    void api.production.blueprintReview(item.projectId).then((packet) => {
      if (reviewItem.value?.id === item.id) {
        reviewItem.value = { ...item, reviewPacket: packet as import('@/utils/longVideoTaskCenter').ProductionReviewPacket };
      }
    }).catch((error) => {
      toast.error(error instanceof Error ? error.message : String(error));
    });
  }
}

function onHistoryToggle(event: Event) {
  showHistory.value = (event.target as HTMLDetailsElement).open;
}

function applyProcessResultToState(state: LongVideoProjectState, result: import('@/utils/api').ScriptParsePipelineResult): LongVideoProjectState {
  const next = applyShotsApprovalToProject(state, result);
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
  const state = item.projectState!;
  const snapshot = buildWorkspaceSnapshot(state, props.seriesDetail?.state ?? null);
  return {
    script_text: resolveScriptText(state),
    title: state.chapter_title || state.title,
    locale: item.pipeline?.locale || 'zh',
    model: props.seriesDetail?.state.script_parse_llm_model || undefined,
    long_video_project_id: item.projectId,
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
      targetDurationSec: item.projectState?.target_duration_sec ?? 60,
      segmentDurationSec: item.projectState?.segment_duration_sec ?? 5,
      targetDurationOptions: [8, 12, 30, 60, 90, 120],
      segmentDurationOptions: [5, 8, 10, 12, 15],
      estimatedShotCount: Math.max(1, Math.ceil((item.projectState?.target_duration_sec ?? 60) / (item.projectState?.segment_duration_sec ?? 5))),
      estimatedTotalDurationSec: item.projectState?.target_duration_sec ?? 60,
      onChange: (patch) => {
        const next = { ...item.projectState!, ...patch };
        item = { ...item, projectState: next };
        projectStates.value = { ...projectStates.value, [item.projectId]: next };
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
  if (!item.projectState) return;
  executionBusy.value = true;
  const projectId = item.projectId;
  const baseState = () => projectStates.value[projectId] ?? item.projectState!;
  try {
    const result = await api.gen.scriptParseProcessStream(body as never, undefined, (checkpoint) => {
      projectStates.value = {
        ...projectStates.value,
        [projectId]: applyProcessResultToState(baseState(), checkpoint),
      };
    });
    const saved = result.project_state
      ? { state: result.project_state }
      : await api.longVideo.updateProject(projectId, {
        state: applyProcessResultToState((await api.longVideo.getProject(projectId)).state, result),
      });
    projectStates.value = { ...projectStates.value, [projectId]: saved.state as LongVideoProjectState };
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
      projectStates.value = { ...projectStates.value, [projectId]: failedState };
      try {
        await api.longVideo.updateProject(projectId, { state: failedState });
      } catch {
        /* keep local failed state */
      }
    }
    toast.error(msg);
  } finally {
    executionBusy.value = false;
  }
}

/** The single human checkpoint: approve the reviewed production blueprint. */
async function onApproveBlueprint(item: FilmTaskItem, exit: EpisodeExitState) {
  if (actionBusy.value || executionBusy.value || endingSaveBusy.value) return;
  actionBusy.value = true;
  try {
    if (!(await persistEpisodeExit(item, exit))) return;
    const packet = item.reviewPacket ?? await api.production.blueprintReview(item.projectId);
    await api.production.approveBlueprint(item.projectId, {
      version: String(packet.version || ''), hash: String(packet.content_hash || ''), approved_by: 'task_center',
    });
    const result = await api.gen.scriptParseGetPipeline(item.projectId);
    if (!result.project_state) throw new Error('authoritative approved project projection missing');
    projectStates.value = { ...projectStates.value, [item.projectId]: result.project_state };
    const approvedExit = result.script_pipeline.episode_exit;
    const state = item.projectState;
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
            [item.projectId]: {
              prev_summary: sourceExit ?? state.continuity_bridge?.previous_ending_summary ?? state.opening_from_prev ?? '',
              ending_summary: approvedExit.ending_summary,
              exit_state: approvedExit,
            },
          },
        },
      });
    }
    reviewItem.value = null;
    toast.success('制作蓝图已确认 / Production blueprint approved');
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

async function cancelGeneration(item: FilmTaskItem) {
  if (!item.task) return;
  actionBusy.value = true;
  try {
    await api.gen.cancelMediaTask(item.task.id);
    await Promise.all([tasksStore.pollQueueOnce(), refreshGeneration()]);
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    actionBusy.value = false;
  }
}

async function retryGeneration(item: FilmTaskItem) {
  const task = item.task;
  if (!task) return;
  try {
    await confirm($tt('video.filmTaskRetryConfirm'), $tt('video.filmRunRetryAction'), { type: 'warning' });
  } catch {
    return;
  }
  actionBusy.value = true;
  try {
    const body = { ...(task.params ?? {}) } as Record<string, unknown>;
    if (task.kind.startsWith('image.')) await api.gen.createImageGeneration(body);
    else await api.gen.createVideoEdit(body);
    toast.success($tt('video.filmTaskRetrySubmitted'));
    await Promise.all([tasksStore.pollQueueOnce(), refreshGeneration()]);
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    actionBusy.value = false;
  }
}

async function persistEpisodeExit(item: FilmTaskItem, exit: EpisodeExitState): Promise<FilmTaskItem | null> {
  if (!item.projectState || !item.pipeline) return null;
  const next = {
    ...item.projectState,
    episode_exit: exit,
    script_pipeline: { ...item.pipeline, episode_exit: exit },
  };
  await api.longVideo.updateProject(item.projectId, { state: next });
  projectStates.value = { ...projectStates.value, [item.projectId]: next };
  const updated = { ...item, projectState: next, pipeline: next.script_pipeline };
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
          projectState: projectStates.value[item.projectId],
          pipeline: projectStates.value[item.projectId]?.script_pipeline,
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

function onTasksChanged() {
  void load();
}

let refreshTimer: ReturnType<typeof setInterval> | null = null;

watch(() => [props.seriesId, props.episodes.map((episode) => episode.episode_project_id).join(',')], () => {
  void load();
}, { immediate: true });

onMounted(() => {
  tasksStore.ensureQueuePoller();
  appEvents.on('project-tasks-changed', onTasksChanged);
  refreshTimer = setInterval(() => {
    void refreshGeneration().catch(() => undefined);
  }, 3000);
});

onBeforeUnmount(() => {
  tasksStore.releaseQueuePoller();
  appEvents.off('project-tasks-changed', onTasksChanged);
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
  font-size: 26px;
  font-weight: 650;
  letter-spacing: -0.02em;
  color: var(--dq-label-primary);
}

.lv-task-page__sub {
  margin: 0;
  color: var(--dq-label-tertiary);
  font-size: 13px;
  line-height: 1.65;
}

.lv-task-page__totals {
  display: flex;
  align-items: baseline;
  gap: 16px;
  flex-shrink: 0;
  color: var(--dq-label-tertiary);
  font-size: 12px;
}

.lv-task-page__totals strong {
  margin-right: 4px;
  color: var(--dq-label-primary);
  font-size: 20px;
  font-weight: 650;
}

.lv-task-page__section {
  display: grid;
  gap: 12px;
}

.lv-task-page__section h3 {
  margin: 0;
  color: var(--dq-label-secondary);
  font-size: 14px;
  font-weight: 600;
}

.lv-task-page__none,
.lv-task-page__blank,
.lv-task-page__empty {
  padding: 18px 16px;
  border: 1px solid var(--film-line);
  border-radius: 14px;
  background: var(--film-panel);
  color: var(--dq-label-tertiary);
  font-size: 13px;
}

.lv-task-page__blank {
  padding: 36px 24px;
  text-align: center;
}

.lv-task-page__blank h3 {
  margin: 0 0 8px;
  color: var(--dq-label-primary);
  font-size: 16px;
}

.lv-task-page__blank p {
  margin: 0;
}

.lv-task-page__error {
  margin: 0;
  color: var(--dq-danger);
  font-size: 13px;
}

.lv-task-page__history {
  padding: 14px 16px;
  border: 1px solid var(--film-line);
  border-radius: 14px;
  background: var(--film-panel);
}

.lv-task-page__history summary {
  cursor: pointer;
  font-size: 14px;
}

.lv-task-page__history-body {
  display: grid;
  gap: 12px;
  margin-top: 12px;
}

.muted {
  color: var(--dq-label-tertiary);
  font-size: 12px;
}

@media (max-width: 720px) {
  .lv-task-page__head {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
