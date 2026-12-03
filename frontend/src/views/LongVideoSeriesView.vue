<template>
  <div class="copilot-page long-video-page long-video-page--episode lv-series-detail">
    <div class="copilot-page__main">
    <p v-if="loading" class="lv-series-detail__status">{{ $tt('common.loading') }}</p>
    <template v-else-if="series">
      <header class="lv-series-head">
        <div class="lv-series-head__copy">
          <h1>{{ seriesTitle }}</h1>
        </div>
        <div v-if="firstEpisodeId" class="lv-primary-task">
          <DqButton type="primary" @click="firstEpisodeId && openEpisode(firstEpisodeId)">
            {{ $tt('video.filmContinueEpisode') }}
          </DqButton>
        </div>
      </header>
      <div class="lv-editor-workspace-shell copilot-page__workspace-card">
        <div class="lv-editor-workspace">
          <div class="lv-editor-tabs-wrapper lv-series-seg-wrap">
            <DqSegmented
              v-model="workspaceTab"
              class="lv-seg-tabs"
              :options="workspaceTabOptions"
              @keydown="onWorkspaceTabKeydown"
            />
          </div>

          <div class="lv-editor-pane-host">
      <div v-show="workspaceTab === 'settings'" class="lv-editor-pane lv-editor-pane--settings">
        <header class="settings-panel__head">
          <h2>{{ $tt('video.longVideoProjectSettings') }}</h2>
          <p>{{ $tt('video.longVideoSeriesSaveSettingsHint') }}</p>
        </header>
        <div class="lv-ep-sheet">
        <LongVideoSettingsPanel
          mode="project"
          :title="seriesTitle"
          :keyframe-model="seriesState.keyframe_model ?? defaultKeyframeModel"
          :segment-model="seriesState.segment_video_model ?? defaultSegmentModel"
          :output-size="seriesState.output_size || '1280x720'"
          :output-size-options="outputSizeOptions"
          :keyframe-model-options="keyframeModelOptions"
          :segment-model-options="segmentModelOptions"
          :model-label="modelLabel"
          :overlap-frames="seriesState.overlap_frames ?? 4"
          :style-anchor="seriesState.style_anchor ?? ''"
          :script-parse-llm-model="seriesState.script_parse_llm_model ?? ''"
          :script-parse-llm-model-options="scriptParseLlmModelOptions"
          :project-id="seriesId"
          @update:title="seriesTitle = $event"
          @update:keyframe-model="patchSeriesField('keyframe_model', $event)"
          @update:segment-model="patchSeriesField('segment_video_model', $event)"
          @update:output-size="patchSeriesField('output_size', $event)"
          @update:overlap-frames="patchSeriesField('overlap_frames', Number($event))"
          @update:style-anchor="patchSeriesField('style_anchor', $event)"
          @update:script-parse-llm-model="patchSeriesField('script_parse_llm_model', $event)"
        >
          <template #save>
            <DqButton type="primary" :loading="saving" @click="saveSeries()">
              {{ $tt('video.longVideoSeriesSaveSettings') }}
            </DqButton>
          </template>
        </LongVideoSettingsPanel>
        </div>
      </div>

      <div v-show="workspaceTab === 'cast'" class="lv-editor-pane lv-editor-pane--cast">
        <LongVideoCastPanel
          :characters="seriesState.characters ?? []"
          :output-size="seriesState.output_size || '1280x720'"
          :project-id="seriesId"
          :portrait-generating-key="portraitGeneratingKey"
          :batch-generating="batchGenerating"
          :saving="saving"
          @update:characters="onSeriesCharacters"
          @save="saveSeriesCast"
          @generate-identity-front="generateIdentityFront"
          @generate-identity-angle="generateIdentityAngle"
          @pick-identity-gallery="onPickIdentityGallery"
          @clear-identity-view="onClearIdentityView"
          :vision-backfill-key="visionBackfillKey"
          @generate-portrait="generateWardrobeRef"
          @clear-portrait="clearWardrobeRef"
          @vision-backfill="onVisionBackfillLook"
        />
      </div>

      <div v-show="workspaceTab === 'scenes'" class="lv-editor-pane lv-editor-pane--scenes">
        <LongVideoScenePanel
          :scenes="seriesState.scenes ?? []"
          :output-size="seriesState.output_size || '1280x720'"
          :project-id="seriesId"
          :ref-generating-key="sceneRefGeneratingKey"
          :env-expanding-key="sceneEnvExpandingKey"
          :vision-backfill-key="sceneVisionBackfillKey"
          :batch-generating="batchGenerating"
          :saving="saving"
          @update:scenes="onSeriesScenes"
          @save="saveSeriesScenes"
          @generate-ref="onGenerateSceneRef"
          @expand-env="onExpandSceneEnv"
          @pick-ref-gallery="onPickSceneRefGallery"
          @clear-ref="onClearSceneRef"
          @vision-backfill="onVisionBackfillSceneLook"
        />
      </div>

      <div v-show="workspaceTab === 'episodes'" class="lv-editor-pane lv-series-pane lv-series-episodes">
        <div class="lv-series-episodes__layout">
          <aside class="lv-series-episodes__list">
            <div class="lv-series-tree-head">
              <span class="lv-series-tree-title">{{ $tt('video.filmEpisodeCollection') }}</span>
              <span class="lv-series-tree-count">{{ episodes.length }}</span>
            </div>
            <div class="lv-series-tree-actions">
              <button type="button" class="lv-series-tree-btn lv-series-tree-btn--accent" @click="onNewSeason">
                + {{ $tt('video.longVideoNewSeason') }}
              </button>
            </div>
            <div v-if="continuityIssueRows.length && !continuityNoticeDismissed" class="lv-series-continuity">
              <h4>{{ $tt('video.continuityPanelTitle') }}</h4>
              <ul>
                <li v-for="(row, i) in continuityIssueRows" :key="`${row.code}-${i}`">
                  {{ $tt(row.messageKey) }}
                  <span v-if="row.detail" class="lv-series-continuity__detail">{{ row.detail }}</span>
                </li>
              </ul>
              <p v-if="consistencyReport" class="lv-series-continuity__meta">
                {{ $tt('video.continuitySharedCast', { n: consistencyReport.sharedCharacterIds.length }) }}
                ·
                {{ $tt('video.continuityEpisodeOnlyCast', { n: consistencyReport.episodeOnlyCharacterIds.length }) }}
                <template v-if="consistencyReport.styleAnchorMismatch">
                  · {{ $tt('video.continuityStyleMismatch') }}
                </template>
              </p>
              <button type="button" class="lv-series-continuity__dismiss" @click="continuityNoticeDismissed = true">
                {{ $tt('common.close') }}
              </button>
            </div>
            <p v-if="!seasonGroups.length" class="lv-series-tree-empty">
              {{ $tt('video.longVideoSeasonsEmpty') }}
            </p>
            <div
              v-for="group in seasonGroups"
              :key="group.season.id"
              class="lv-season-group"
            >
              <button
                type="button"
                class="lv-season-head"
                :class="{ 'is-active': group.season.season_number === activeSeasonNumber }"
                @click="toggleSeason(group.season.season_number)"
              >
                <span
                  class="lv-season-caret"
                  :class="{ 'is-collapsed': isSeasonCollapsed(group.season.season_number) }"
                  aria-hidden="true"
                >
                  <DqIcon :size="14"><ChevronDown /></DqIcon>
                </span>
                <span class="lv-season-label">
                  {{ group.season.title || $tt('video.longVideoSeasonLabel', { n: group.season.season_number }) }}
                </span>
                <span class="lv-season-progress">
                  {{ group.readyCount }}/{{ group.episodes.length }}
                </span>
              </button>
              <template v-if="!isSeasonCollapsed(group.season.season_number)">
                <p v-if="!group.episodes.length" class="lv-season-empty">
                  {{ $tt('video.longVideoSeasonEpisodesEmpty') }}
                </p>
                <button
                  v-for="ep in group.episodes"
                  :key="ep.episode_project_id"
                  type="button"
                  class="lv-episode-row"
                  :class="{ 'is-active': ep.episode_project_id === selectedEpisodeId }"
                  @click="openEpisode(ep.episode_project_id)"
                >
                  <span class="lv-episode-row__dot" :data-ready="ep.has_final ? '1' : '0'" aria-hidden="true" />
                  <span class="lv-episode-row__main">
                    <span class="lv-episode-row__line">
                      <span class="lv-episode-row__id">{{ String(ep.episode_number).padStart(2, '0') }}</span>
                      <span class="lv-episode-row__status" :data-ready="ep.has_final ? '1' : '0'">
                        {{ ep.has_final ? $tt('video.filmEpisodeReady') : $tt('video.filmEpisodeDraft') }}
                      </span>
                    </span>
                    <span class="lv-episode-row__title">{{ ep.title }}</span>
                    <span class="lv-episode-row__meta">
                      {{ $tt('video.longVideoProjectListMeta', { shots: ep.shot_count }) }}
                    </span>
                  </span>
                  <span
                    class="lv-episode-row__delete"
                    role="button"
                    tabindex="0"
                    :aria-label="$tt('common.delete')"
                    @click.stop="onDeleteEpisode(ep.episode_project_id)"
                    @keydown.enter.stop.prevent="onDeleteEpisode(ep.episode_project_id)"
                  >
                    ×
                  </span>
                </button>
                <button
                  type="button"
                  class="lv-season-add-episode"
                  @click="onNewEpisode(group.season.season_number)"
                >
                  + {{ $tt('video.longVideoNewEpisode') }}
                </button>
              </template>
            </div>
          </aside>
          <section class="lv-series-episodes__detail">
            <LongVideoCreateView
              v-if="selectedEpisodeId"
              :key="selectedEpisodeId"
              embedded
              :project-id="selectedEpisodeId"
              :series-detail="series"
            />
            <div v-else class="lv-series-episodes__empty">
              {{ $tt('video.longVideoEpisodesEmpty') }}
            </div>
          </section>
        </div>
      </div>

      <div v-show="workspaceTab === 'tasks'" class="lv-editor-pane lv-series-pane lv-series-task-pane">
        <LongVideoTaskCenter
          :series-id="seriesId"
          :series-detail="series"
          :episodes="episodes"
          @changed="onProjectTasksChanged"
          @open-episode="openEpisode"
        />
      </div>
          </div>
        </div>
      </div>
    </template>
    <p v-else class="lv-series-detail__status">{{ $tt('video.longVideoSeriesLoadFailed') }}</p>
    </div>

    <LongVideoRunConfirmDialog
      v-if="runConfirmation.pending"
      :open="Boolean(runConfirmation.pending)"
      :title="runConfirmation.pending?.title || ''"
      :confirm-label="runConfirmation.pending?.confirmLabel || ''"
      :model-label="runConfirmation.pending?.modelLabel || ''"
      :last-error="runConfirmation.pending?.lastError || ''"
      :warning="runConfirmation.pending?.warning || ''"
      :resume-stage="runConfirmation.pending?.resumeStage || ''"
      :running="Boolean(runConfirmation.pending?.running?.())"
      :parse-parameters="runConfirmation.pending?.parseParameters"
      :preview-request="runConfirmation.pending!.previewRequest"
      :build-request="runConfirmation.pending!.buildRequest"
      @confirm="onProjectRunConfirm"
      @cancel="runConfirmation.close"
    />

  </div>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { ChevronDown } from '@danqing/dq-shell';
import { toast, confirm } from '@/utils/feedback';
import { api, isRevisionConflictError, taskIdFromSubmitResponse } from '@/utils/api';
import { $tt } from '@/utils/i18n';
import type {
  CharacterIdentityAngle,
  LongVideoCharacter,
  LongVideoProjectState,
  LongVideoScene,
  LongVideoSceneLook,
  LongVideoSeriesDetail,
  LongVideoSeriesEpisodeSummary,
  LongVideoSeriesState,
} from '@/types';
import {
  defaultSeason,
  defaultSeriesState,
  groupEpisodesBySeason,
  newStableId,
  nextSeasonNumber,
  normalizeSeasons,
} from '@/utils/longVideoSeries';
import LongVideoCastPanel from '@/components/long-video/LongVideoCastPanel.vue';
import LongVideoScenePanel from '@/components/long-video/LongVideoScenePanel.vue';
import LongVideoSettingsPanel from '@/components/long-video/LongVideoSettingsPanel.vue';
import LongVideoRunConfirmDialog from '@/components/long-video/LongVideoRunConfirmDialog.vue';
import LongVideoTaskCenter from '@/components/long-video/LongVideoTaskCenter.vue';
import LongVideoCreateView from './LongVideoCreateView.vue';
import { useRunConfirmationStore } from '@/stores/runConfirmation';
import { appEvents } from '@/utils/appEvents';
import { useCastIdentityGeneration } from '@/composables/useCastIdentityGeneration';
import { useLongVideoRegistry } from '@/composables/useLongVideoRegistry';
import {
  continuityIssues,
  crossEpisodeConsistencyReport,
} from '@/utils/longVideoContinuity';
import { analyzeReferenceViaChat, expandSceneEnvironmentViaChat } from '@/utils/llmMessages';
import { appendImageInferenceFields } from '@/composables/useStructuralGuide';
import { useRegistryStore } from '@/stores/registry';
import { useTasksStore } from '@/stores/tasks';
import {
  SCENE_ENV_NEGATIVE_EN,
  SCENE_ENV_NEGATIVE_ZH,
  projectReferencePixels,
  buildCastVisionBackfillQuestion,
  buildSceneEnvironmentPrompt,
  buildSceneVariantPrompt,
  buildSceneVisionBackfillQuestion,
  isSceneMasterLook,
  lookWardrobeRefId,
  normalizeCharacterRoster,
  resolveLongVideoLocale,
  sceneEnvironmentForPrompt,
  sceneMasterRefAssetId,
} from '@/utils/longVideoProject';
type WorkspaceTab = 'settings' | 'cast' | 'scenes' | 'episodes' | 'tasks';

const route = useRoute();
const router = useRouter();
const { locale } = useI18n();
const refreshWorkspaceNav = inject<() => void>('lvRefreshWorkspaceNav', () => undefined);

function refreshNav() {
  refreshWorkspaceNav();
}
const {
  profile,
  modelLabel,
  resolutionOptionsForModel,
  loadRegistry,
} = useLongVideoRegistry();

const loading = ref(true);
const saving = ref(false);
const series = ref<LongVideoSeriesDetail | null>(null);
const episodes = ref<LongVideoSeriesEpisodeSummary[]>([]);
const workspaceTab = ref<WorkspaceTab>(
  ['episodes', 'cast', 'scenes', 'tasks', 'settings'].includes(String(route.query.tab))
    ? route.query.tab as WorkspaceTab
    : 'episodes',
);
const runConfirmation = useRunConfirmationStore();
const seriesTitle = ref('');
const seriesId = computed(() => String(route.params.seriesId || ''));
const seriesState = computed((): LongVideoSeriesState =>
  series.value?.state ?? defaultSeriesState(),
);
const firstEpisodeId = computed(() => episodes.value[0]?.episode_project_id);
const selectedEpisodeId = ref('');
const activeSeasonNumber = ref(1);
const collapsedSeasons = ref<Record<number, boolean>>({});

const seasonGroups = computed(() =>
  groupEpisodesBySeason(seriesState.value.seasons, episodes.value),
);

const activeSeasonEpisodes = computed(() => {
  const sn = activeSeasonNumber.value;
  return episodes.value.filter((ep) => Math.max(1, Number(ep.season_number) || 1) === sn);
});

watch([episodes, () => route.query.episode], ([list, queryEpisode]) => {
  const candidate = String(queryEpisode || selectedEpisodeId.value || list[0]?.episode_project_id || '');
  selectedEpisodeId.value = list.some((episode) => episode.episode_project_id === candidate)
    ? candidate
    : list[0]?.episode_project_id ?? '';
  const selected = list.find((ep) => ep.episode_project_id === selectedEpisodeId.value);
  if (selected) {
    activeSeasonNumber.value = Math.max(1, Number(selected.season_number) || 1);
  } else if (seasonGroups.value[0]) {
    activeSeasonNumber.value = seasonGroups.value[0].season.season_number;
  }
}, { immediate: true });

watch(
  seasonGroups,
  (groups) => {
    if (!groups.some((g) => g.season.season_number === activeSeasonNumber.value) && groups[0]) {
      activeSeasonNumber.value = groups[0].season.season_number;
    }
  },
  { immediate: true },
);

function isSeasonCollapsed(seasonNumber: number): boolean {
  return Boolean(collapsedSeasons.value[seasonNumber]);
}

function toggleSeason(seasonNumber: number) {
  activeSeasonNumber.value = seasonNumber;
  collapsedSeasons.value = {
    ...collapsedSeasons.value,
    [seasonNumber]: !collapsedSeasons.value[seasonNumber],
  };
}

const continuityIssueRows = ref<ReturnType<typeof continuityIssues>>([]);
const continuityNoticeDismissed = ref(false);
const consistencyReport = ref<ReturnType<typeof crossEpisodeConsistencyReport> | null>(null);
const defaultKeyframeModel = computed(() => profile.value?.keyframe_models[0] ?? 'z-image-turbo');
const defaultSegmentModel = computed(() => profile.value?.segment_models[0] ?? 'wan-2.2-i2v-14b');
const keyframeModelOptions = computed(() => profile.value?.keyframe_models ?? []);
const segmentModelOptions = computed(() => profile.value?.segment_models ?? []);
const outputSizeOptions = computed(() =>
  resolutionOptionsForModel(seriesState.value.segment_video_model ?? defaultSegmentModel.value),
);
const scriptParseLlmModelOptions = ref<Array<{ value: string; label: string }>>([]);

async function loadScriptParseLlmModels() {
  try {
    const data = await api.settings.listLlmModels();
    scriptParseLlmModelOptions.value = [
      { value: '', label: $tt('video.filmRunModelDefault') },
      ...(data.items || []).map((model) => ({
        value: model.ref || (model.provider_id ? `${model.provider_id}/${model.id}` : model.id),
        label: model.provider_label ? `${model.provider_label} / ${model.label || model.id}` : model.label || model.id,
      })),
    ];
  } catch {
    scriptParseLlmModelOptions.value = [{ value: '', label: $tt('video.filmRunModelDefault') }];
  }
}

const workspaceTabs = computed(() => [
  { id: 'episodes' as const, label: $tt('video.longVideoSeriesTabEpisodes') },
  { id: 'cast' as const, label: $tt('video.longVideoSeriesTabCast') },
  { id: 'scenes' as const, label: $tt('video.longVideoSeriesTabScenes') },
  { id: 'tasks' as const, label: $tt('video.filmTaskCenter') },
  { id: 'settings' as const, label: $tt('video.longVideoSeriesTabSettings') },
]);

const workspaceTabOptions = computed(() =>
  workspaceTabs.value.map((tab) => ({ value: tab.id, label: tab.label })),
);

function onWorkspaceTabKeydown(event: KeyboardEvent) {
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
  const tabs = workspaceTabs.value;
  const current = tabs.findIndex((tab) => tab.id === workspaceTab.value);
  if (current < 0) return;
  event.preventDefault();
  let next = current;
  if (event.key === 'Home') next = 0;
  if (event.key === 'End') next = tabs.length - 1;
  if (event.key === 'ArrowLeft') next = (current - 1 + tabs.length) % tabs.length;
  if (event.key === 'ArrowRight') next = (current + 1) % tabs.length;
  workspaceTab.value = tabs[next].id;
  void nextTick(() => {
    const buttons = (event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('[role="tab"]');
    buttons[next]?.focus();
  });
}

function formatUpdated(iso: string): string {
  if (!iso) return '';
  try {
    return new Date(iso).toLocaleString(locale.value === 'zh' ? 'zh-CN' : 'en-US', {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  } catch {
    return iso;
  }
}

function patchSeriesField<K extends keyof LongVideoSeriesState>(key: K, value: LongVideoSeriesState[K]) {
  if (!series.value) return;
  series.value = {
    ...series.value,
    state: { ...series.value.state, [key]: value },
  };
}

function onSeriesCharacters(characters: LongVideoCharacter[]) {
  patchSeriesField('characters', characters);
}

function onSeriesScenes(scenes: LongVideoScene[]) {
  patchSeriesField('scenes', scenes);
}

async function persistSeriesQuiet() {
  const s = series.value;
  if (!s) return;
  const saved = await api.longVideo.updateSeries(s.id, {
    title: seriesTitle.value.trim() || s.title,
    state: s.state,
  });
  series.value = { ...saved, state: defaultSeriesState(saved.state ?? {}) };
  seriesTitle.value = saved.title;
}

const {
  portraitGeneratingKey,
  batchGenerating,
  generateIdentityFront,
  generateIdentityAngle,
  clearIdentityView,
  generateWardrobeRef,
  clearWardrobeRef,
} = useCastIdentityGeneration({
  getCharacters: () => seriesState.value.characters ?? [],
  setCharacters: (next) => onSeriesCharacters(next),
  getModel: () =>
    String(
      seriesState.value.portrait_model
        || seriesState.value.keyframe_model
        || defaultKeyframeModel.value
        || '',
    ).trim(),
  getStyleAnchor: () => seriesState.value.style_anchor ?? '',
  getLocale: () => String(locale.value),
  getOutputSize: () => seriesState.value.output_size || '1280x720',
  getOwnerId: () => seriesId.value,
  ensureSaved: persistSeriesQuiet,
  afterSuccess: persistSeriesQuiet,
});

const visionBackfillKey = ref<string | null>(null);

function portraitKey(ci: number, li: number): string {
  return `${ci}-${li}`;
}

function patchLookWardrobe(
  ci: number,
  li: number,
  patch: { vision_description?: string },
) {
  const base = normalizeCharacterRoster(seriesState.value.characters ?? []);
  if (!base[ci]?.looks[li]) return;
  const characters = base.map((ch, i) => {
    if (i !== ci) return ch;
    return {
      ...ch,
      looks: ch.looks.map((lk, j) => {
        if (j !== li) return lk;
        const next = { ...lk, ...patch };
        if ('vision_description' in patch && patch.vision_description === undefined) {
          delete next.vision_description;
        }
        return next;
      }),
    };
  });
  onSeriesCharacters(characters);
}

async function onVisionBackfillLook(ci: number, li: number) {
  const chars = normalizeCharacterRoster(seriesState.value.characters ?? []);
  const ch = chars[ci];
  const look = ch?.looks[li];
  const assetId = lookWardrobeRefId(look);
  if (!ch || !look || !assetId) {
    toast.warning($tt('video.longVideoCastWardrobeMissing'));
    return;
  }
  const key = portraitKey(ci, li);
  visionBackfillKey.value = key;
  const loc = resolveLongVideoLocale(String(locale.value));
  const otherNames = chars
    .filter((_, i) => i !== ci)
    .map((c) => c.name.trim())
    .filter(Boolean);
  try {
    const visionInfo = await api.gen.getVisionModelInfo();
    if (!visionInfo.available) {
      toast.warning($tt('video.longVideoCastVisionUnavailable'));
      return;
    }
    const question = buildCastVisionBackfillQuestion(ch, otherNames, loc);
    const text = await analyzeReferenceViaChat(assetId, question, { locale: loc });
    if (text) {
      patchLookWardrobe(ci, li, { vision_description: text });
      await persistSeriesQuiet();
      toast.success($tt('video.longVideoCastVisionBackfillDone'));
    }
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  } finally {
    if (visionBackfillKey.value === key) visionBackfillKey.value = null;
  }
}

function onClearIdentityView(ci: number, angle: CharacterIdentityAngle) {
  clearIdentityView(ci, angle);
}

function onPickIdentityGallery(_ci: number, _angle: CharacterIdentityAngle) {
  toast.warning($tt('video.longVideoSeriesIdentityGalleryHint'));
}

const registryStore = useRegistryStore();
const tasksStore = useTasksStore();
const sceneRefGeneratingKey = ref<string | null>(null);
const sceneEnvExpandingKey = ref<string | null>(null);
const sceneVisionBackfillKey = ref<string | null>(null);

function sceneRefKey(si: number, li: number): string {
  return `${si}-${li}`;
}

function patchSceneLookRef(
  si: number,
  li: number,
  patch: Partial<Pick<LongVideoSceneLook, 'reference_asset_id' | 'environment_prompt' | 'vision_description' | 'body' | 'label'>>,
) {
  const base = seriesState.value.scenes ?? [];
  if (!base[si]?.looks[li]) return;
  const scenes = base.map((sc, i) => {
    if (i !== si) return sc;
    return {
      ...sc,
      looks: sc.looks.map((lk, j) => {
        if (j !== li) return lk;
        const next = { ...lk, ...patch };
        if ('reference_asset_id' in patch && patch.reference_asset_id === undefined) {
          delete next.reference_asset_id;
        }
        if ('environment_prompt' in patch && patch.environment_prompt === undefined) {
          delete next.environment_prompt;
        }
        if ('vision_description' in patch && patch.vision_description === undefined) {
          delete next.vision_description;
        }
        return next;
      }),
    };
  });
  onSeriesScenes(scenes);
}

function waitForSceneImageTask(tid: string): Promise<{ assetId: string | null }> {
  return new Promise((resolve, reject) => {
    let assetId: string | null = null;
    api.gen.streamMediaTask(tid, {
      onResult: (resultData: unknown) => {
        const data = resultData as { asset_ids?: string[] };
        const ids = data?.asset_ids || [];
        if (ids.length > 0) assetId = ids[0] ?? null;
      },
      onDone: (doneData: unknown) => {
        tasksStore.unregisterPageOwnedStream(tid);
        const data = doneData as { status: string };
        if (data.status === 'completed') resolve({ assetId });
        else reject(new Error('image generation failed'));
      },
      onError: () => {
        tasksStore.unregisterPageOwnedStream(tid);
        reject(new Error('connection lost'));
      },
    });
  });
}

async function onExpandSceneEnv(si: number, li: number) {
  const sc = (seriesState.value.scenes ?? [])[si];
  const look = sc?.looks[li];
  if (!sc || !look) return;
  const seed = (look.body || look.environment_prompt || '').trim();
  if (!seed) {
    toast.warning($tt('video.longVideoSceneEnvExpandNeedBody'));
    return;
  }
  const key = sceneRefKey(si, li);
  const loc = resolveLongVideoLocale(String(locale.value));
  sceneEnvExpandingKey.value = key;
  try {
    const expanded = (
      await expandSceneEnvironmentViaChat({
        seed: sceneEnvironmentForPrompt(look, loc) || seed,
        locationName: sc.name,
        locationBody: look.body,
        styleAnchor: seriesState.value.style_anchor ?? '',
        locale: loc,
        model: String(seriesState.value.script_parse_llm_model || '').trim() || undefined,
      })
    ).trim();
    if (!expanded) throw new Error($tt('video.longVideoSceneEnvExpandEmpty'));
    const wrapped =
      loc === 'zh'
        ? (expanded.startsWith('【场景参考】') ? expanded : `【场景参考】纯无人空镜，画面中不出现任何人物或人物服饰。地点：${sc.name}（${look.label}）。环境：${expanded}。`)
        : (expanded.startsWith('[Set reference]')
          ? expanded
          : `[Set reference] Completely unpopulated environment; no people or worn clothing. Location: ${sc.name} (${look.label}). Environment: ${expanded}.`);
    patchSceneLookRef(si, li, { environment_prompt: wrapped });
    await persistSeriesQuiet();
    toast.success($tt('video.longVideoSceneEnvExpandDone'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('video.longVideoSceneEnvExpandFailed', { msg }));
  } finally {
    if (sceneEnvExpandingKey.value === key) sceneEnvExpandingKey.value = null;
  }
}

async function onGenerateSceneRef(si: number, li: number): Promise<boolean> {
  const sc = (seriesState.value.scenes ?? [])[si];
  const look = sc?.looks[li];
  if (!sc || !look) return false;
  const loc = resolveLongVideoLocale(String(locale.value));
  const master = isSceneMasterLook(sc, look.id);
  const masterRef = sceneMasterRefAssetId(sc);
  if (!master && !masterRef) {
    toast.warning($tt('video.longVideoSceneMasterRequired'));
    return false;
  }
  const styleAnchor = seriesState.value.style_anchor ?? '';
  const prompt = master
    ? buildSceneEnvironmentPrompt(sc, look, styleAnchor, loc, { useCache: false })
    : buildSceneVariantPrompt(sc, look, styleAnchor, loc, { useCache: false });
  const model = String(
    seriesState.value.keyframe_model || defaultKeyframeModel.value || '',
  ).trim();
  if (!model) {
    toast.warning($tt('video.selectModel'));
    return false;
  }
  const { width, height } = projectReferencePixels(seriesState.value.output_size);
  const key = sceneRefKey(si, li);
  const modelParameters = (registryStore.registry?.models?.[model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;

  sceneRefGeneratingKey.value = key;
  try {
    await persistSeriesQuiet();
    const genBody: Record<string, unknown> = {
      model,
      mode: master ? 't2i' : 'i2i',
      prompt,
      negative_prompt: loc === 'zh' ? SCENE_ENV_NEGATIVE_ZH : SCENE_ENV_NEGATIVE_EN,
      size: `${width}x${height}`,
      n: 1,
      metadata: {
        long_video_phase: 'scene_ref',
        series_id: seriesId.value,
        scene_id: sc.id,
        scene_look_id: look.id,
        scene_ref_role: master ? 'master' : 'variant',
      },
      priority: 'normal',
    };
    if (!master && masterRef) {
      genBody.reference_asset_ids = [masterRef];
    }
    appendImageInferenceFields(genBody, {}, modelParameters);
    const submitRes = await api.gen.createImageGeneration(genBody);
    const tid = taskIdFromSubmitResponse(submitRes);
    if (!tid) throw new Error('no task id');
    tasksStore.registerPageOwnedStream(tid);
    const { assetId } = await waitForSceneImageTask(tid);
    if (!assetId) throw new Error('no asset');
    patchSceneLookRef(si, li, { reference_asset_id: assetId, environment_prompt: prompt });
    await persistSeriesQuiet();
    toast.success($tt('video.longVideoSceneRefDone'));
    return true;
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.genFailed', { msg }));
    return false;
  } finally {
    if (sceneRefGeneratingKey.value === key) sceneRefGeneratingKey.value = null;
  }
}

function onPickSceneRefGallery(_si: number, _li: number) {
  toast.warning($tt('video.longVideoSeriesIdentityGalleryHint'));
}

function onClearSceneRef(si: number, li: number) {
  patchSceneLookRef(si, li, {
    reference_asset_id: undefined,
    environment_prompt: undefined,
    vision_description: undefined,
  });
  void persistSeriesQuiet();
}

async function onVisionBackfillSceneLook(si: number, li: number) {
  const sc = (seriesState.value.scenes ?? [])[si];
  const look = sc?.looks[li];
  const assetId = look?.reference_asset_id;
  if (!sc || !look || !assetId) return;
  const key = sceneRefKey(si, li);
  sceneVisionBackfillKey.value = key;
  const loc = resolveLongVideoLocale(String(locale.value));
  try {
    const visionInfo = await api.gen.getVisionModelInfo();
    if (!visionInfo.available) {
      toast.warning($tt('video.longVideoSceneVisionUnavailable'));
      return;
    }
    const question = buildSceneVisionBackfillQuestion(sc, look, loc);
    const text = await analyzeReferenceViaChat(assetId, question, { locale: loc });
    if (text) {
      patchSceneLookRef(si, li, { vision_description: text });
      await persistSeriesQuiet();
      toast.success($tt('video.longVideoSceneVisionBackfillDone'));
    }
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  } finally {
    if (sceneVisionBackfillKey.value === key) sceneVisionBackfillKey.value = null;
  }
}

function openEpisode(projectId: string) {
  if (!projectId) return;
  selectedEpisodeId.value = projectId;
  workspaceTab.value = 'episodes';
  void router.replace({ query: { ...route.query, tab: 'episodes', episode: projectId } });
}

async function load() {
  const id = seriesId.value;
  if (!id) return;
  loading.value = true;
  try {
    const detail = await api.longVideo.getSeries(id);
    series.value = { ...detail, state: defaultSeriesState(detail.state ?? {}) };
    seriesTitle.value = detail.title;
    episodes.value = await api.longVideo.listSeriesEpisodes(id);
    await refreshContinuity();
  } catch (e: unknown) {
    series.value = null;
    episodes.value = [];
    continuityIssueRows.value = [];
    consistencyReport.value = null;
    if (isRevisionConflictError(e)) {
      toast.error($tt('video.longVideoRevisionConflict'));
    } else {
      toast.warning($tt('video.longVideoSeriesLoadFailed'));
    }
  } finally {
    loading.value = false;
  }
}

async function refreshContinuity() {
  const s = series.value;
  if (!s) {
    continuityIssueRows.value = [];
    consistencyReport.value = null;
    return;
  }
  const states: LongVideoProjectState[] = [];
  for (const ep of episodes.value.slice(0, 8)) {
    try {
      const detail = await api.longVideo.getProject(ep.episode_project_id);
      if (detail.state) states.push(detail.state as LongVideoProjectState);
    } catch {
      /* skip unloadable episode */
    }
  }
  const summaries: Record<string, { prev_summary?: string; ending_summary?: string }> = {
    ...(s.state.episode_continuity ?? {}),
  };
  const latest = states[0];
  continuityIssueRows.value = latest
    ? continuityIssues(s.state, summaries, latest)
    : [];
  continuityNoticeDismissed.value = false;
  consistencyReport.value = crossEpisodeConsistencyReport(s.state, states);
}

async function saveSeries(okKey: string = 'video.longVideoSeriesSaveSettingsOk') {
  const s = series.value;
  if (!s) return;
  saving.value = true;
  try {
    const saved = await api.longVideo.updateSeries(s.id, {
      title: seriesTitle.value.trim() || s.title,
      state: s.state,
    });
    series.value = { ...saved, state: defaultSeriesState(saved.state ?? {}) };
    seriesTitle.value = saved.title;
    toast.success($tt(okKey));
    refreshNav();
  } catch (e: unknown) {
    if (isRevisionConflictError(e)) {
      toast.error($tt('video.longVideoRevisionConflict'));
      await load();
    } else {
      const msg = e instanceof Error ? e.message : String(e);
      toast.error($tt('studio.error', { msg }));
    }
  } finally {
    saving.value = false;
  }
}

function saveSeriesCast() {
  void saveSeries('video.longVideoSeriesSaveCastOk');
}

function saveSeriesScenes() {
  void saveSeries('video.longVideoSeriesSaveScenesOk');
}

async function persistSeriesSeasons(seasons = normalizeSeasons(seriesState.value.seasons)) {
  const s = series.value;
  if (!s) return;
  const nextState = defaultSeriesState({ ...s.state, seasons });
  const saved = await api.longVideo.updateSeries(s.id, {
    title: seriesTitle.value.trim() || s.title,
    state: nextState,
  });
  series.value = { ...saved, state: defaultSeriesState(saved.state ?? {}) };
  seriesTitle.value = saved.title;
}

async function onNewSeason() {
  const id = seriesId.value;
  if (!id || !series.value) return;
  try {
    const seasons = normalizeSeasons(seriesState.value.seasons);
    const next = nextSeasonNumber(seasons);
    const created = defaultSeason(next);
    await persistSeriesSeasons([...seasons, created]);
    activeSeasonNumber.value = created.season_number;
    collapsedSeasons.value = { ...collapsedSeasons.value, [created.season_number]: false };
    toast.success($tt('video.longVideoNewSeasonDone', { n: created.season_number }));
    refreshNav();
  } catch (e: unknown) {
    if (isRevisionConflictError(e)) {
      toast.error($tt('video.longVideoRevisionConflict'));
      await load();
    } else {
      const msg = e instanceof Error ? e.message : String(e);
      toast.error($tt('studio.error', { msg }));
    }
  }
}

async function onNewEpisode(seasonNumber?: number) {
  const id = seriesId.value;
  if (!id) return;
  const sn = Math.max(1, Number(seasonNumber) || activeSeasonNumber.value || 1);
  activeSeasonNumber.value = sn;
  collapsedSeasons.value = { ...collapsedSeasons.value, [sn]: false };
  try {
    const ep = await api.longVideo.createSeriesEpisode(id, { season_number: sn });
    toast.success($tt('video.longVideoNewEpisodeDone', { n: ep.episode.episode_number }));
    refreshNav();
    await load();
    openEpisode(ep.project.id);
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onDeleteEpisode(projectId: string) {
  try {
    await confirm(
      $tt('video.longVideoProjectDeleteConfirm'),
      $tt('common.delete'),
      { type: 'warning' },
    );
  } catch {
    return;
  }
  try {
    await api.longVideo.deleteProject(projectId);
    toast.success($tt('video.longVideoProjectDeleted'));
    refreshNav();
    await load();
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onProjectRunConfirm(instruction: string) {
  const request = runConfirmation.pending;
  if (!request) return;
  try {
    await request.confirm(instruction);
    appEvents.emit('project-tasks-changed', { seriesId: seriesId.value });
  } finally {
    if (runConfirmation.pending === request) runConfirmation.close();
  }
}

function onProjectTasksChanged() {
  appEvents.emit('project-tasks-changed', { seriesId: seriesId.value });
  void load();
}

watch(seriesId, () => {
  void load();
});

watch(workspaceTab, (tab) => {
  if (route.query.tab === tab) return;
  void router.replace({ query: { ...route.query, tab } });
});

watch(() => route.query.tab, (tab) => {
  if (['episodes', 'cast', 'scenes', 'tasks', 'settings'].includes(String(tab))) {
    workspaceTab.value = tab as WorkspaceTab;
  }
});

onMounted(async () => {
  await loadRegistry();
  await Promise.all([load(), loadScriptParseLlmModels()]);
});
</script>

<style scoped>
.lv-series-detail {
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow: hidden;
  box-sizing: border-box;
}

.lv-series-pane,
.lv-series-detail .lv-editor-pane--cast,
.lv-series-detail .lv-editor-pane--scenes {
  overflow: hidden;
  padding: 0;
}

.lv-series-head {
  display: flex;
  flex-direction: row;
  align-items: flex-end;
  justify-content: space-between;
  gap: 24px;
  padding: 24px 4px 20px;
  border: 0;
  background: transparent;
  flex-shrink: 0;
}

.lv-series-head__copy {
  min-width: 0;
}

.lv-series-head h1 {
  margin: 0;
  font-family: var(--font-prose);
  font-size: 30px;
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.02em;
}

.lv-series-seg-wrap {
  flex-shrink: 0;
  margin-bottom: 18px;
  padding: 0 !important;
  border: 0 !important;
  background: transparent !important;
}

.lv-series-episodes {
  padding: 0;
  overflow: hidden;
  background: transparent;
}

.lv-series-episodes__layout {
  display: grid;
  grid-template-columns: 236px minmax(0, 1fr);
  gap: 18px;
  height: 100%;
  min-height: 0;
}

.lv-series-episodes__list {
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow-y: auto;
  padding: 10px;
  border: 1px solid var(--line);
  border-radius: var(--dq-radius-group);
  background: var(--panel);
  box-sizing: border-box;
}

.lv-series-episodes__detail {
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: var(--dq-radius-group);
  background: var(--panel);
  padding: 10px;
  box-sizing: border-box;
}

.lv-series-episodes__empty {
  display: grid;
  place-items: center;
  height: 100%;
  color: var(--dq-label-tertiary);
  font-size: 13px;
}

.lv-series-tree-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px 8px;
}

.lv-series-tree-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--dq-label-secondary);
}

.lv-series-tree-count {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  padding: 1px 8px;
  border-radius: 20px;
  background: color-mix(in srgb, var(--dq-label-primary) 6%, transparent);
  color: var(--dq-label-secondary);
}

.lv-series-tree-actions {
  display: flex;
  margin: 0 4px 10px;
}

.lv-series-tree-btn {
  width: 100%;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--dq-label-secondary);
  font: inherit;
  font-size: 11px;
  font-weight: 600;
  text-align: left;
  padding: 7px 10px;
  cursor: pointer;
  white-space: nowrap;
}

.lv-series-tree-btn:hover:not(:disabled) {
  background: color-mix(in srgb, var(--film-accent) 8%, transparent);
  color: var(--dq-label-primary);
}

.lv-series-tree-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.lv-series-tree-btn--accent {
  color: var(--film-accent);
  background: color-mix(in srgb, var(--film-accent) 8%, transparent);
}

.lv-series-tree-empty {
  margin: 0;
  padding: 16px 10px;
  font-size: 12px;
  color: var(--dq-label-tertiary);
  line-height: 1.5;
}

.lv-series-detail__actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 18px;
}

.lv-series-pane__intro {
  width: 100%;
  margin-bottom: 0;
}

.lv-series-pane__intro h2 {
  margin: 0 0 5px;
  font-size: 14px;
  font-weight: 600;
}

.lv-series-pane__intro p {
  margin: 0;
  color: var(--dq-label-tertiary);
  font-size: 11px;
  line-height: 1.6;
}

.lv-season-group {
  margin-bottom: 6px;
}

.lv-season-head {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  border: none;
  background: transparent;
  padding: 8px 10px 6px;
  border-radius: 8px;
  text-align: left;
  color: inherit;
  font: inherit;
  cursor: pointer;
}

.lv-season-head:hover {
  background: color-mix(in srgb, var(--film-accent) 6%, transparent);
}

.lv-season-head.is-active .lv-season-label {
  color: var(--film-accent);
}

.lv-season-caret {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 16px;
  height: 16px;
  color: var(--dq-label-secondary);
  flex-shrink: 0;
  transition: transform 0.15s ease;
}

.lv-season-caret.is-collapsed {
  transform: rotate(-90deg);
}

.lv-season-caret :deep(svg) {
  display: block;
}

.lv-season-label {
  font-size: 12px;
  font-weight: 700;
  color: var(--dq-label-primary);
}

.lv-season-progress {
  margin-left: auto;
  font-size: 10px;
  font-variant-numeric: tabular-nums;
  color: var(--dq-success);
  background: color-mix(in srgb, var(--dq-success) 10%, transparent);
  padding: 1px 8px;
  border-radius: 20px;
}

.lv-season-empty {
  margin: 0 10px 6px 28px;
  font-size: 11px;
  color: var(--dq-label-tertiary);
  line-height: 1.45;
}

.lv-season-add-episode {
  display: flex;
  align-items: center;
  width: calc(100% - 6px);
  margin: 2px 0 4px 6px;
  padding: 8px 10px;
  border: 1px dashed color-mix(in srgb, var(--film-accent) 28%, var(--line));
  border-radius: 10px;
  background: transparent;
  color: var(--film-accent);
  font: inherit;
  font-size: 11px;
  font-weight: 600;
  text-align: left;
  cursor: pointer;
}

.lv-season-add-episode:hover {
  background: color-mix(in srgb, var(--film-accent) 8%, transparent);
  border-style: solid;
}

.lv-episode-row {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 8px;
  width: calc(100% - 6px);
  margin: 0 0 2px 6px;
  padding: 9px 28px 9px 10px;
  border: none;
  border-radius: 10px;
  background: transparent;
  color: inherit;
  text-align: left;
  font: inherit;
  cursor: pointer;
}

.lv-episode-row:hover {
  background: color-mix(in srgb, var(--film-accent) 6%, transparent);
}

.lv-episode-row.is-active {
  background: color-mix(in srgb, var(--film-accent) 10%, transparent);
}

.lv-episode-row.is-active .lv-episode-row__id {
  color: var(--film-accent);
}

.lv-episode-row__dot {
  width: 7px;
  height: 7px;
  margin-top: 5px;
  border-radius: 50%;
  background: #9aa;
  flex-shrink: 0;
}

.lv-episode-row__dot[data-ready='1'] {
  background: var(--dq-success);
}

.lv-episode-row__main {
  display: grid;
  gap: 3px;
  min-width: 0;
  flex: 1;
}

.lv-episode-row__line {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
}

.lv-episode-row__id {
  font-size: 12px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.lv-episode-row__status {
  font-size: 10px;
  padding: 1px 7px;
  border-radius: 20px;
  background: color-mix(in srgb, var(--dq-warning) 12%, transparent);
  color: var(--dq-warning);
  white-space: nowrap;
  flex-shrink: 0;
}

.lv-episode-row__status[data-ready='1'] {
  background: color-mix(in srgb, var(--dq-success) 12%, transparent);
  color: var(--dq-success);
}

.lv-episode-row__title {
  font-size: 11px;
  font-weight: 500;
  color: var(--dq-label-secondary);
  line-height: 1.4;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-episode-row__meta {
  font-size: 10px;
  color: var(--dq-label-tertiary);
  line-height: 1.35;
}

.lv-episode-row__delete {
  position: absolute;
  top: 6px;
  right: 6px;
  width: 20px;
  height: 20px;
  display: grid;
  place-items: center;
  border-radius: 6px;
  color: var(--dq-label-tertiary);
  font-size: 14px;
  line-height: 1;
  opacity: 0;
  pointer-events: none;
}

.lv-episode-row:hover .lv-episode-row__delete,
.lv-episode-row.is-active .lv-episode-row__delete {
  opacity: 1;
  pointer-events: auto;
}

.lv-episode-row__delete:hover {
  color: var(--dq-danger);
  background: color-mix(in srgb, var(--dq-danger) 8%, transparent);
}

.lv-series-task-pane {
  overflow: hidden;
}

.lv-series-detail__status {
  color: var(--dq-label-tertiary);
}

.lv-series-detail__hint {
  margin: 0 0 12px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--dq-label-tertiary);
}

.lv-series-continuity {
  margin: 0 4px 10px;
  padding: 8px 10px;
  border: none;
  border-radius: 10px;
  background: color-mix(in srgb, var(--dq-warning) 8%, transparent);
  font-size: 11px;
  color: var(--dq-label-secondary);
}

.lv-series-continuity h4 {
  margin: 0 0 6px;
  font-size: 12px;
  font-weight: 650;
  color: var(--dq-label-primary);
}

.lv-series-continuity ul {
  margin: 0;
  padding-left: 16px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.lv-series-continuity__detail {
  color: var(--dq-label-tertiary);
  margin-left: 4px;
}

.lv-series-continuity__meta {
  margin: 8px 0 0;
  color: var(--dq-label-tertiary);
}

.lv-series-detail__field-grid {
  display: grid;
  gap: 12px;
  margin: 16px 0;
  max-width: 640px;
}

.lv-series-detail__field span {
  display: block;
  font-size: 11px;
  color: var(--dq-label-tertiary);
  margin-bottom: 4px;
}

.lv-series-detail__ep-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-width: 640px;
}

.lv-series-detail__ep {
  display: flex;
  align-items: stretch;
  gap: 8px;
}

.lv-series-detail__ep-open {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  border-radius: 10px;
  border: none;
  background: transparent;
  color: inherit;
  text-align: left;
  cursor: pointer;
  font: inherit;
}

.lv-series-detail__ep-open:hover,
.lv-series-detail__ep-open.is-active {
  background: color-mix(in srgb, var(--film-accent) 10%, transparent);
}

.lv-series-detail__ep-number {
  color: var(--film-accent);
  font-family: var(--dq-font-mono);
  font-size: 16px;
  font-weight: 600;
  opacity: 0.8;
}

.lv-series-detail__ep-content {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  align-items: flex-start;
  gap: 3px;
}

.lv-series-detail__ep-status {
  padding: 1px 7px;
  border-radius: 20px;
  background: var(--film-hover);
  color: var(--dq-label-tertiary);
  font-size: 10px;
  font-weight: 500;
}

.lv-series-detail__ep-status.is-ready {
  background: color-mix(in srgb, var(--dq-success) 12%, transparent);
  color: var(--dq-success);
}

.lv-series-detail__ep-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--dq-label-primary);
}

.lv-series-detail__ep-meta {
  font-size: 11px;
  color: var(--dq-label-tertiary);
}

.lv-series-detail__ep-delete {
  border: none;
  background: transparent;
  color: var(--dq-label-tertiary);
  font-size: 12px;
  cursor: pointer;
  padding: 0 4px;
}

.lv-series-detail__ep-delete:hover {
  color: var(--dq-danger);
}

@media (max-width: 1100px) {
  .lv-series-episodes__layout {
    grid-template-columns: 220px minmax(0, 1fr);
  }

  .lv-series-episodes__list {
    padding-right: 8px;
    padding-left: 8px;
  }
}

@media (max-width: 760px) {
  .lv-series-episodes {
    overflow-y: auto;
  }

  .lv-series-episodes__layout {
    display: flex;
    flex-direction: column;
  }

  .lv-series-episodes__list {
    max-height: 48vh;
    border-right: none;
    border-bottom: 1px solid var(--film-line);
  }

  .lv-series-episodes__detail {
    min-height: 72vh;
  }
}

@media (max-width: 700px) {
  .lv-series-head {
    padding: 18px 16px 14px;
  }

  .lv-series-seg-wrap {
    padding-left: 16px !important;
    padding-right: 16px !important;
  }

  .lv-primary-task {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
