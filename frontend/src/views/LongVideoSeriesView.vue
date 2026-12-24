<template>
  <div class="copilot-page long-video-page long-video-page--episode lv-series-detail">
    <div class="copilot-page__main">
    <p v-if="loading" class="lv-series-detail__status">{{ $tt('common.loading') }}</p>
    <template v-else-if="series">
      <header class="lv-series-head">
        <div class="lv-series-head__copy">
          <h1>{{ seriesTitle }}</h1>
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
        <header class="settings-panel__head lv-series-settings-head">
          <div class="lv-series-settings-head__copy">
            <h2>{{ $tt('video.longVideoSeriesSettings') }}</h2>
            <p>{{ $tt('video.longVideoSeriesSaveSettingsHint') }}</p>
          </div>
          <DqButton type="primary" :loading="saving" @click="saveSeries()">
            {{ $tt('video.longVideoSeriesSaveSettings') }}
          </DqButton>
        </header>
        <div class="lv-ep-sheet">
        <LongVideoSettingsPanel
          mode="series"
          :title="seriesTitle"
          :keyframe-model="seriesState.keyframe_model ?? defaultKeyframeModel"
          :segment-model="seriesState.segment_video_model ?? defaultSegmentModel"
          :output-size="seriesState.output_size || LONG_VIDEO_DEFAULT_OUTPUT_SIZE"
          :output-size-options="outputSizeOptions"
          :keyframe-model-options="keyframeModelOptions"
          :segment-model-options="segmentModelOptions"
          :model-label="modelLabel"
          :style-anchor="seriesState.style_anchor ?? ''"
          :style-suggestion="visualStyleSuggestion"
          :visual-style-id="seriesState.visual_style_id ?? ''"
          :visual-style-options="visualStyleOptions"
          :audio-model="defaultAudioModel"
          :audio-model-options="audioModelOptions"
          :script-parse-llm-model="seriesState.script_parse_llm_model ?? ''"
          :speech-chars-per-sec="seriesState.speech_chars_per_sec ?? ''"
          :shot-grouping="seriesState.shot_grouping ?? ''"
          :preview-first="seriesState.preview_first ?? ''"
          :max-take-attempts="seriesState.max_take_attempts ?? ''"
          :script-parse-llm-model-options="scriptParseLlmModelOptions"
          :world-id="seriesState.world_id ?? ''"
          :world-options="previzWorldOptions"
          :world-hint="previzWorldHint"
          :episode-id="seriesId"
          @update:title="seriesTitle = $event"
          @update:keyframe-model="patchSeriesField('keyframe_model', $event)"
          @update:segment-model="patchSeriesField('segment_video_model', $event)"
          @update:audio-model="patchSeriesField('audio_model', $event)"
          @update:output-size="patchSeriesField('output_size', $event)"
          @update:visual-style-id="onVisualStyleId"
          @update:style-anchor="patchSeriesField('style_anchor', $event)"
          @update:script-parse-llm-model="patchSeriesField('script_parse_llm_model', $event)"
          @update:speech-chars-per-sec="patchSeriesField('speech_chars_per_sec', $event)"
          @update:shot-grouping="patchSeriesField('shot_grouping', $event)"
          @update:preview-first="patchSeriesField('preview_first', $event)"
          @update:max-take-attempts="patchSeriesField('max_take_attempts', $event)"
          @update:world-id="patchSeriesField('world_id', $event)"
        />
        </div>
      </div>

      <div v-show="workspaceTab === 'cast'" class="lv-editor-pane lv-editor-pane--cast">
        <LongVideoCastPanel
          :characters="seriesState.characters ?? []"
          :output-size="seriesState.output_size || LONG_VIDEO_DEFAULT_OUTPUT_SIZE"
          :episode-id="seriesId"
          :series-scoped="true"
          history-pick
          :default-audio-model="defaultAudioModel"
          :portrait-generating-key="portraitGeneratingKey"
          :batch-generating="batchGenerating"
          :saving="saving"
          @update:characters="onSeriesCharacters"
          @voice-preset="onVoicePreset"
          @voice-bind="onVoiceBind"
          @delete-entity="onDeleteSeriesEntity"
          @save="saveSeriesCast"
          @generate-identity-front="generateIdentityFront"
          @generate-identity-angle="generateIdentityAngle"
          @pick-identity-gallery="onPickIdentityGallery"
          @clear-identity-view="onClearIdentityView"
          :vision-backfill-key="visionBackfillKey"
          @generate-portrait="generateWardrobeRef"
          @pick-portrait-gallery="onPickWardrobeGallery"
          @clear-portrait="clearWardrobeRef"
          @vision-backfill="onVisionBackfillLook"
        />
      </div>

      <div v-show="workspaceTab === 'scenes'" class="lv-editor-pane lv-editor-pane--scenes">
        <LongVideoScenePanel
          :scenes="seriesState.scenes ?? []"
          :output-size="seriesState.output_size || LONG_VIDEO_DEFAULT_OUTPUT_SIZE"
          :episode-id="seriesId"
          history-pick
          :ref-generating-key="sceneRefGeneratingKey"
          :env-expanding-key="sceneEnvExpandingKey"
          :vision-backfill-key="sceneVisionBackfillKey"
          :batch-generating="batchGenerating"
          :saving="saving"
          @update:scenes="onSeriesScenes"
          @delete-entity="onDeleteSeriesEntity"
          @save="saveSeriesScenes"
          @generate-ref="onGenerateSceneRef"
          @expand-env="onExpandSceneEnv"
          @pick-ref-gallery="onPickSceneRefGallery"
          @clear-ref="onClearSceneRef"
          @vision-backfill="onVisionBackfillSceneLook"
        />
      </div>

      <div v-show="workspaceTab === 'props'" class="lv-editor-pane lv-editor-pane--props">
        <LongVideoPropPanel
          show-source
          history-pick
          :assets="seriesState.props ?? []"
          :characters="seriesState.characters ?? []"
          :saving="saving"
          :generating-key="seriesPropGeneratingKey"
          :output-size="seriesState.output_size || LONG_VIDEO_DEFAULT_OUTPUT_SIZE"
          :empty-hint="zhCopy(
            '暂无剧道具。在分集页把需要跨集复用的关键道具升级到剧，如佩剑、信物。',
            'No episode props yet. Promote reusable items such as a sword or a token from an episode.',
          )"
          @update:assets="onSeriesProps"
          @delete-entity="onDeleteSeriesEntity"
          @pick-ref="onPickSeriesPropRef"
          @generate-ref="onGenerateSeriesPropRef"
          @save="saveSeriesProps"
        />
      </div>

      <div v-show="workspaceTab === 'episodes'" class="lv-editor-pane lv-series-pane lv-series-episodes">
        <div class="lv-series-collection">
          <header class="lv-series-collection__head">
            <div><h2>{{ $tt('video.filmEpisodeCollection') }}</h2><p>{{ $tt('video.filmLibraryLead') }}</p></div>
            <div class="lv-series-collection__actions">
              <DqButton @click="openNovelAdaptation">{{ $tt('video.novelAdaptEntry') }}</DqButton>
              <DqButton type="primary" @click="onNewSeason">+ {{ $tt('video.longVideoNewSeason') }}</DqButton>
            </div>
          </header>
          <DqAlert v-if="continuityIssueRows.length && !continuityNoticeDismissed" type="warning" :title="continuityAlertTitle" closable @close="continuityNoticeDismissed = true">
            <ul class="lv-series-continuity__list"><li v-for="(row, i) in continuityIssueRows" :key="`${row.code}-${i}`">{{ $tt(row.messageKey) }} {{ row.detail }}</li></ul>
          </DqAlert>
          <LongVideoConfirmationPanel
            :series-id="seriesId"
            :series-detail="series"
            :episodes="episodes"
            @changed="onEpisodeTasksChanged"
            @open-episode="openEpisode"
          />
          <nav v-if="seasonGroups.length" class="lv-season-nav" :aria-label="$tt('video.longVideoSeasonsNav')">
            <button
              v-for="group in seasonGroups"
              :key="group.season.id"
              type="button"
              class="lv-season-nav__item"
              :class="{ 'is-active': group.season.season_number === activeSeasonNumber }"
              :aria-current="group.season.season_number === activeSeasonNumber ? 'page' : undefined"
              @click="onSeasonChange(String(group.season.season_number))"
            >
              <span class="lv-season-nav__title">
                {{ group.season.title || $tt('video.longVideoSeasonLabel', { n: group.season.season_number }) }}
              </span>
              <span class="lv-season-nav__meta">{{ group.readyCount }}/{{ group.episodes.length }}</span>
            </button>
          </nav>

          <div v-if="seasonGroups.length" class="lv-episode-toolbar">
            <DqInput
              class="lv-episode-toolbar__search"
              size="sm"
              :model-value="episodeQuery"
              clearable
              :placeholder="$tt('video.longVideoEpisodeSearchPh')"
              @update:model-value="episodeQuery = String($event ?? '')"
            />
            <DqSelect
              class="lv-episode-toolbar__status"
              size="sm"
              :model-value="episodeStatusFilter"
              @update:model-value="episodeStatusFilter = String($event ?? '')"
            >
              <DqOption value="all" :label="$tt('video.longVideoEpisodeStatusAll')" />
              <DqOption
                v-for="opt in episodeStatusOptions"
                :key="opt.value"
                :value="opt.value"
                :label="opt.label"
              />
            </DqSelect>
            <span class="lv-episode-toolbar__count">
              {{ filteredSeasonEpisodes.length }} / {{ activeSeasonEpisodes.length }}
              {{ $tt('video.longVideoSeriesTabEpisodes') }}
            </span>
            <DqButton size="sm" @click="onNewEpisode(activeSeasonNumber)">
              + {{ $tt('video.longVideoNewEpisode') }}
            </DqButton>
          </div>

          <div v-if="filteredSeasonEpisodes.length" class="lv-episode-table">
            <div class="lv-episode-table__head" aria-hidden="true">
              <span>#</span>
              <span>{{ $tt('video.longVideoEpisodeTitleColumn') }}</span>
              <span>{{ $tt('video.longVideoEpisodeStatusColumn') }}</span>
              <span>{{ $tt('video.longVideoEpisodeShotsColumn') }}</span>
              <span>{{ $tt('video.longVideoEpisodeUpdatedColumn') }}</span>
              <span></span>
            </div>
            <article v-for="ep in pagedSeasonEpisodes" :key="ep.episode_id" class="lv-episode-row-item">
              <div class="lv-episode-row-item__number-cell">
                <input
                  v-if="renumberingId === ep.episode_id"
                  id="lv-episode-renumber-input"
                  v-model="renumberDraft"
                  class="lv-episode-row-item__number-input"
                  type="number"
                  min="1"
                  step="1"
                  inputmode="numeric"
                  :disabled="renumberSaving"
                  @keydown.enter.prevent="commitRenumber(ep)"
                  @keydown.esc.prevent="cancelRenumber"
                  @blur="commitRenumber(ep)"
                />
                <button
                  v-else
                  type="button"
                  class="lv-episode-row-item__number"
                  :title="$tt('video.longVideoEpisodeRenumberHint')"
                  @click="startRenumber(ep)"
                >{{ String(ep.episode_number).padStart(2, '0') }}</button>
              </div>
              <button type="button" class="lv-episode-row-item__open" @click="openEpisode(ep.episode_id)">
                <span class="lv-episode-row-item__title">{{ ep.chapter_title || ep.title || $tt('video.longVideoEpisodeTab', { n: ep.episode_number }) }}</span>
                <span class="lv-episode-row-item__status" :data-status="episodeStatus(ep)">{{ episodeStatusLabel(ep) }}</span>
                <span class="lv-episode-row-item__meta">{{ ep.shot_count }}</span>
                <span class="lv-episode-row-item__meta">{{ formatUpdated(ep.updated_at) }}</span>
                <span class="lv-episode-row-item__arrow" aria-hidden="true">→</span>
              </button>
              <button
                type="button"
                class="lv-episode-row-item__delete"
                :aria-label="`${$tt('common.delete')} ${ep.title}`"
                @click="onDeleteEpisode(ep.episode_id)"
              >×</button>
            </article>
          </div>
          <div v-else-if="seasonGroups.length" class="lv-series-collection__empty">
            <p>{{ activeSeasonEpisodes.length ? $tt('video.longVideoEpisodeNoMatch') : $tt('video.longVideoEpisodesEmpty') }}</p>
          </div>

          <div v-if="episodePageCount > 1" class="lv-episode-pager">
            <DqButton size="sm" :disabled="episodePage <= 1" @click="goEpisodePage(episodePage - 1)">
              {{ $tt('video.longVideoEpisodePrevPage') }}
            </DqButton>
            <span>{{ $tt('video.longVideoEpisodePage', { page: episodePage, pages: episodePageCount }) }}</span>
            <DqButton size="sm" :disabled="episodePage >= episodePageCount" @click="goEpisodePage(episodePage + 1)">
              {{ $tt('video.longVideoEpisodeNextPage') }}
            </DqButton>
          </div>

          <div v-if="!seasonGroups.length" class="lv-series-collection__empty">
            <h3>{{ $tt('video.longVideoSeasonsEmpty') }}</h3>
            <DqButton @click="onNewSeason">+ {{ $tt('video.longVideoNewSeason') }}</DqButton>
          </div>
        </div>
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
      :show-instruction="Boolean(runConfirmation.pending?.showInstruction)"
      :preview-request="runConfirmation.pending!.previewRequest"
      :build-request="runConfirmation.pending!.buildRequest"
      @confirm="onEpisodeRunConfirm"
      @cancel="runConfirmation.close"
    />

    <LongVideoAssetHistoryDialog
      v-model:open="assetHistoryOpen"
      :title="assetHistoryTitle"
      :hint="assetHistoryHint"
      :target="assetHistoryTarget"
      :phases="assetHistoryPhases"
      :exclude-asset-ids="assetHistoryExclude"
      @pick="onAssetHistoryPick"
    />

  </div>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { toast, confirm } from '@/utils/feedback';
import { api, taskIdFromSubmitResponse } from '@/utils/api';
import { waitForJobAsset } from '@/utils/jobWait';
import { $tt } from '@/utils/i18n';
import type {
  AssetHistoryPick,
  CharacterIdentityAngle,
  LongVideoCharacter,
  LongVideoEpisodeState,
  LongVideoProp,
  LongVideoScene,
  LongVideoSceneLook,
  VisualStyle,
  LongVideoSeriesDetail,
  LongVideoSeriesEpisodeSummary,
  LongVideoSeriesState,
  PrevizWorldSummary,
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
import LongVideoPropPanel from '@/components/long-video/LongVideoPropPanel.vue';
import LongVideoScenePanel from '@/components/long-video/LongVideoScenePanel.vue';
import LongVideoSettingsPanel from '@/components/long-video/LongVideoSettingsPanel.vue';
import LongVideoRunConfirmDialog from '@/components/long-video/LongVideoRunConfirmDialog.vue';
import LongVideoConfirmationPanel from '@/components/long-video/LongVideoConfirmationPanel.vue';
import LongVideoAssetHistoryDialog from '@/components/long-video/LongVideoAssetHistoryDialog.vue';
import { cropIdentitySheet } from '@/utils/longVideoIdentitySheet';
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
import {
  imageSizeForTarget,
  LONG_VIDEO_DEFAULT_OUTPUT_SIZE,
  parseSizeValue,
} from '@/utils/registryParamSchema';
import { useRegistryStore } from '@/stores/registry';
import {
  SCENE_ENV_NEGATIVE_EN,
  SCENE_ENV_NEGATIVE_ZH,
  PROP_REFERENCE_PIXELS,
  sceneReferencePixels,
  buildCastVisionBackfillQuestion,
  buildSceneEnvironmentPrompt,
  buildSceneVariantPrompt,
  buildSceneVisionBackfillQuestion,
  identityViewAssetId,
  isSceneMasterLook,
  lookWardrobeRefId,
  normalizeCharacterRoster,
  patchIdentitySheetPack,
  patchIdentityView,
  resolveLongVideoLocale,
  sceneEnvironmentForPrompt,
  sceneMasterRefAssetId,
} from '@/utils/longVideoEpisode';
import { serverDate } from '@/utils/serverDate';
type WorkspaceTab = 'settings' | 'cast' | 'scenes' | 'props' | 'episodes';

const route = useRoute();
const router = useRouter();
const { locale } = useI18n();
const zhCopy = (zh: string, en: string) => (String(locale.value).startsWith('zh') ? zh : en);
const refreshWorkspaceNav = inject<() => void>('lvRefreshWorkspaceNav', () => undefined);

function refreshNav() {
  refreshWorkspaceNav();
}
const {
  profile,
  modelLabel,
  audioModelOptions,
  resolutionOptionsForModel,
  pickOutputSizeForModel,
  loadRegistry,
} = useLongVideoRegistry();

const loading = ref(true);
const saving = ref(false);
const series = ref<LongVideoSeriesDetail | null>(null);
const episodes = ref<LongVideoSeriesEpisodeSummary[]>([]);
const workspaceTab = ref<WorkspaceTab>(
  ['episodes', 'cast', 'scenes', 'props', 'settings'].includes(String(route.query.tab))
    ? route.query.tab as WorkspaceTab
    : 'episodes',
);
const runConfirmation = useRunConfirmationStore();
const seriesTitle = ref('');
const seriesId = computed(() => String(route.params.seriesId || ''));
const seriesState = computed((): LongVideoSeriesState =>
  series.value?.state ?? defaultSeriesState(),
);
const activeSeasonNumber = ref(1);
const episodeQuery = ref('');
const episodeStatusFilter = ref('all');
const episodePage = ref(1);
const EPISODE_PAGE_SIZE = 50;
const renumberingId = ref('');
const renumberDraft = ref('');
const renumberSaving = ref(false);

const seasonGroups = computed(() =>
  groupEpisodesBySeason(seriesState.value.seasons, episodes.value),
);

const activeSeasonGroup = computed(() =>
  seasonGroups.value.find((g) => g.season.season_number === activeSeasonNumber.value)
  ?? seasonGroups.value[0]
  ?? null,
);

const activeSeasonEpisodes = computed(() => activeSeasonGroup.value?.episodes ?? []);

const episodeStatusOptions = computed(() => {
  const out: Array<{ value: string; label: string }> = [];
  const seen = new Set<string>();
  for (const ep of activeSeasonEpisodes.value) {
    const value = episodeStatus(ep);
    if (seen.has(value)) continue;
    seen.add(value);
    out.push({ value, label: episodeStatusLabel(ep) });
  }
  return out;
});

const filteredSeasonEpisodes = computed(() => {
  const q = episodeQuery.value.trim().toLowerCase();
  const status = episodeStatusFilter.value;
  return activeSeasonEpisodes.value.filter((ep) => {
    if (status !== 'all' && episodeStatus(ep) !== status) return false;
    if (!q) return true;
    const n = ep.episode_number;
    const hay = [
      ep.chapter_title,
      ep.title,
      String(n),
      String(n).padStart(2, '0'),
      `第${n}集`,
      `ep ${n}`,
    ].join(' ').toLowerCase();
    return hay.includes(q);
  });
});

const episodePageCount = computed(() =>
  Math.max(1, Math.ceil(filteredSeasonEpisodes.value.length / EPISODE_PAGE_SIZE)),
);

const pagedSeasonEpisodes = computed(() => {
  const start = (episodePage.value - 1) * EPISODE_PAGE_SIZE;
  return filteredSeasonEpisodes.value.slice(start, start + EPISODE_PAGE_SIZE);
});

watch(episodes, (list) => {
  if (!list.some((episode) => Math.max(1, Number(episode.season_number) || 1) === activeSeasonNumber.value)) {
    activeSeasonNumber.value = Math.max(1, Number(list[0]?.season_number) || 1);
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

watch([activeSeasonNumber, episodeQuery, episodeStatusFilter], () => {
  episodePage.value = 1;
});

watch(episodePageCount, (pages) => {
  if (episodePage.value > pages) episodePage.value = pages;
});

function onSeasonChange(raw: string) {
  activeSeasonNumber.value = Math.max(1, Number(raw) || 1);
  episodeStatusFilter.value = 'all';
}

function goEpisodePage(next: number) {
  episodePage.value = Math.min(Math.max(1, next), episodePageCount.value);
}

const continuityIssueRows = ref<ReturnType<typeof continuityIssues>>([]);
const continuityNoticeDismissed = ref(false);
const continuityEpisodeLabel = computed(() => {
  const ep = episodes.value[0];
  if (!ep) return '';
  return $tt('video.longVideoEpisodeLabel', { n: ep.episode_number, title: ep.title });
});
const continuityAlertTitle = computed(() => {
  const base = $tt('video.continuityPanelTitle');
  return continuityEpisodeLabel.value ? `${base} · ${continuityEpisodeLabel.value}` : base;
});
const consistencyReport = ref<ReturnType<typeof crossEpisodeConsistencyReport> | null>(null);
const defaultKeyframeModel = computed(() => profile.value?.keyframe_models[0] ?? 'z-image-turbo');
const defaultSegmentModel = computed(() => profile.value?.segment_models[0] ?? 'wan-2.2-i2v-14b');
const keyframeModelOptions = computed(() => profile.value?.keyframe_models ?? []);
const segmentModelOptions = computed(() => profile.value?.segment_models ?? []);
const outputSizeOptions = computed(() =>
  resolutionOptionsForModel(seriesState.value.segment_video_model ?? defaultSegmentModel.value),
);

/** Keep the stored WxH snapshot aligned with the model's priced resolution tiers. */
watch(
  () => [
    seriesState.value.segment_video_model ?? defaultSegmentModel.value,
    seriesState.value.output_size,
  ] as const,
  ([modelId, size]) => {
    if (!series.value) return;
    const next = pickOutputSizeForModel(modelId, size || LONG_VIDEO_DEFAULT_OUTPUT_SIZE);
    if (next && next !== size) patchSeriesField('output_size', next);
  },
  { immediate: true },
);
const scriptParseLlmModelOptions = ref<Array<{ value: string; label: string }>>([]);
/** Shared read-only previz worlds; the bound one is written into series state. */
const previzWorlds = ref<PrevizWorldSummary[]>([]);
/** Series settings own the audio default; an unset value uses the first enabled audio model. */
const visualStyles = ref<VisualStyle[]>([]);
const visualStyleOptions = computed(() => visualStyles.value.map((style) => ({
  value: style.id,
  label: style.label,
  prompt: style.prompt,
})));
const visualStyleSuggestion = computed(() =>
  seriesState.value.visual_style_id ? '' : String(seriesState.value.style_anchor || '').trim(),
);

function onVisualStyleId(id: string) {
  const style = visualStyles.value.find((row) => row.id === id);
  patchSeriesField('visual_style_id', id);
  if (style) patchSeriesField('style_anchor', style.prompt);
}

async function loadVisualStyles() {
  try {
    const { items } = await api.production.listVisualStyles();
    visualStyles.value = items ?? [];
  } catch {
    visualStyles.value = [];
  }
}

async function loadPrevizWorlds() {
  try {
    previzWorlds.value = await api.longVideo.listPrevizWorlds();
  } catch (error) {
    previzWorlds.value = [];
    toast.error(error instanceof Error ? error.message : String(error));
  }
}

function previzWorldStatusLabel(status: PrevizWorldSummary['status']) {
  switch (status) {
    case 'ready': return $tt('video.longVideoPrevizWorldReady');
    case 'pending': return $tt('video.longVideoPrevizWorldPending');
    case 'invalid': return $tt('video.longVideoPrevizWorldInvalid');
    case 'stale': return $tt('video.longVideoPrevizWorldStale');
    default: return status;
  }
}

/**
 * Ready and not-yet-built worlds are offered (an operator may bind first and let
 * the white-model Agent build inside it); invalid/stale ones are not, and the
 * currently bound world always stays visible even if it drifted.
 */
const previzWorldOptions = computed(() => previzWorlds.value
  .filter((world) => world.status === 'ready' || world.status === 'pending'
    || world.world_id === seriesState.value.world_id)
  .map((world) => ({
    value: world.world_id,
    label: world.status === 'ready'
      ? world.world_id
      : `${world.world_id} · ${previzWorldStatusLabel(world.status)}`,
  })));

const previzWorldHint = computed(() => {
  const worldId = String(seriesState.value.world_id || '').trim();
  if (!worldId) {
    return previzWorlds.value.length ? '' : $tt('video.longVideoPrevizWorldNone');
  }
  const world = previzWorlds.value.find((row) => row.world_id === worldId);
  if (!world) return $tt('video.longVideoPrevizWorldMissing');
  return previzWorldStatusLabel(world.status);
});

const defaultAudioModel = computed(() => {
  const saved = String(seriesState.value.audio_model || '').trim();
  const valid = audioModelOptions.value.find((option) => option.value === saved)?.value;
  return String(valid || audioModelOptions.value[0]?.value || '').trim();
});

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
  { id: 'props' as const, label: $tt('video.longVideoSeriesTabProps') },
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
    return serverDate(iso).toLocaleString(locale.value === 'zh' ? 'zh-CN' : 'en-US', {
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

function onVoicePreset(payload: {
  characterId: string;
  presetId: string;
  description: string;
}) {
  onSeriesCharacters((seriesState.value.characters ?? []).map((character) =>
    character.id === payload.characterId
      ? {
          ...character,
          voice_preset_id: payload.presetId,
          voice_description: payload.description,
        }
      : character,
  ));
  void persistSeriesQuiet();
}

async function onVoiceBind(payload: {
  characterId: string;
  voiceId: string;
  modelRef: string;
  vendorVoiceId: string;
  timbre: string;
  voiceLabel: string;
  voiceDescription: string;
  voicePresetId?: string;
  voiceSampleAssetId?: string;
  voiceSampleText?: string;
  voiceSampleDurationSec?: number;
}) {
  const characters = (seriesState.value.characters ?? []).map((character) =>
    character.id === payload.characterId
      ? {
          ...character,
          voice_id: payload.voiceId,
          voice_preset_id: payload.voicePresetId || character.voice_preset_id,
          voice_model_ref: payload.modelRef,
          voice_vendor_id: payload.vendorVoiceId,
          voice_timbre: payload.timbre,
          voice_label: payload.voiceLabel,
          voice_description: payload.voiceDescription,
          voice_sample_asset_id: payload.voiceSampleAssetId,
          voice_sample_text: payload.voiceSampleText,
          voice_sample_duration_sec: payload.voiceSampleDurationSec,
        }
      : character,
  );
  onSeriesCharacters(characters);
  await persistSeriesQuiet();
}

async function onDeleteSeriesEntity(payload: { kind: 'character' | 'scene' | 'prop'; id: string; confirmName: string }) {
  try {
    await api.longVideo.deleteSeriesEntity(seriesId.value, {
      kind: payload.kind,
      id: payload.id,
      confirm_name: payload.confirmName,
    });
    toast.success(zhCopy('已删除并备份到历史目录', 'Deleted and moved to history backup'));
    await load();
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  }
}

function onSeriesScenes(scenes: LongVideoScene[]) {
  patchSeriesField('scenes', scenes);
}

const seriesPropGeneratingKey = ref<string | null>(null);

const assetHistoryOpen = ref(false);
const assetHistoryTitle = ref('');
const assetHistoryHint = ref('');
const assetHistoryTarget = ref<Record<string, string>>({});
const assetHistoryPhases = ref<string[]>([]);
const assetHistoryExclude = ref<string[]>([]);
let assetHistoryApply: ((pick: AssetHistoryPick) => Promise<void> | void) | null = null;

/** Open the history picker for one slot; `apply` receives the chosen asset. */
function openAssetHistory(opts: {
  target: Record<string, string>;
  phases: string[];
  exclude?: Array<string | undefined>;
  apply: (pick: AssetHistoryPick) => Promise<void> | void;
}) {
  assetHistoryTitle.value = $tt('video.longVideoAssetHistoryTitle');
  assetHistoryHint.value = $tt('video.longVideoAssetHistoryHint');
  assetHistoryTarget.value = { ...opts.target };
  assetHistoryPhases.value = [...opts.phases];
  assetHistoryExclude.value = (opts.exclude ?? [])
    .map((id) => String(id ?? '').trim())
    .filter(Boolean);
  assetHistoryApply = opts.apply;
  assetHistoryOpen.value = true;
}

function onAssetHistoryPick(pick: AssetHistoryPick) {
  const apply = assetHistoryApply;
  assetHistoryApply = null;
  assetHistoryOpen.value = false;
  if (!apply) return;
  void Promise.resolve(apply(pick)).catch((error: unknown) => {
    const msg = error instanceof Error ? error.message : String(error);
    toast.error(msg);
  });
}

function onSeriesProps(props: LongVideoProp[]) {
  patchSeriesField('props', props);
}

function saveSeriesProps() {
  void saveSeries('video.longVideoSeriesSavePropsOk');
}

function onPickSeriesPropRef(propId: string) {
  const prop = (seriesState.value.props ?? []).find((item) => item.id === propId);
  if (!prop) return;
  openAssetHistory({
    target: { prop_id: prop.id },
    phases: ['prop_ref'],
    exclude: [prop.reference_asset_id],
    apply: async (pick) => {
      onSeriesProps((seriesState.value.props ?? []).map((item) =>
        item.id === prop.id ? { ...item, reference_asset_id: pick.assetId } : item,
      ));
      await persistSeriesQuiet();
      toast.success(zhCopy('已从历史图片还原', 'Restored from history'));
    },
  });
}

async function onGenerateSeriesPropRef(propId: string) {
  const prop = (seriesState.value.props ?? []).find((item) => item.id === propId);
  if (!prop) return;
  const model = String(
    seriesState.value.keyframe_model || defaultKeyframeModel.value || '',
  ).trim();
  if (!model) {
    toast.warning($tt('video.selectModel'));
    return;
  }
  const loc = resolveLongVideoLocale(String(locale.value));
  const description = prop.description?.trim()
    || (loc === 'zh' ? '按剧情需要的关键道具' : 'Story-critical prop');
  const modelParameters = (registryStore.registry?.models?.[model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;
  const { width, height } = parseSizeValue(
    imageSizeForTarget(modelParameters, PROP_REFERENCE_PIXELS),
  ) ?? PROP_REFERENCE_PIXELS;
  seriesPropGeneratingKey.value = propId;
  try {
    await persistSeriesQuiet();
    const genBody: Record<string, unknown> = {
      model,
      mode: 't2i',
      n: 1,
      size: `${width}x${height}`,
      prompt: (() => {
        const style = String(seriesState.value.style_anchor || '').trim();
        return loc === 'zh'
          ? `关键道具「${prop.name}」主视图。${description}。单一完整道具，主体居中，结构清楚，中性纯色背景，柔和均匀光线，无人物，无文字，无边框。${style ? `视觉风格：${style}。` : ''}`
          : `Master view of key prop "${prop.name}". ${description}. One complete prop, centered, clear structure, neutral plain background, soft even lighting, no people, text or border.${style ? ` Visual style: ${style}.` : ''}`;
      })(),
      metadata: {
        long_video_phase: 'prop_ref',
        series_id: seriesId.value,
        prop_id: prop.id,
        prop_ref_role: 'master',
      },
      priority: 'normal',
    };
    appendImageInferenceFields(genBody, {}, modelParameters);
    const submitRes = await api.gen.createImageGeneration(genBody);
    const tid = taskIdFromSubmitResponse(submitRes);
    if (!tid) throw new Error('no task id');
    const { assetId } = await waitForSceneImageTask(tid);
    if (!assetId) throw new Error('no asset');
    onSeriesProps((seriesState.value.props ?? []).map((item) =>
      item.id === propId ? { ...item, reference_asset_id: assetId } : item));
    await persistSeriesQuiet();
    toast.success(zhCopy('道具参考图已生成；未出图的道具仍可直接使用文字描述。', 'Prop reference saved. Text-only props remain supported.'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.genFailed', { msg }));
  } finally {
    if (seriesPropGeneratingKey.value === propId) seriesPropGeneratingKey.value = null;
  }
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
  getOutputSize: () => seriesState.value.output_size || LONG_VIDEO_DEFAULT_OUTPUT_SIZE,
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

function onPickIdentityGallery(ci: number, angle: CharacterIdentityAngle) {
  const ch = normalizeCharacterRoster(seriesState.value.characters ?? [])[ci];
  if (!ch) return;
  openAssetHistory({
    target: { cast_character_id: ch.id },
    phases: ['cast_identity'],
    exclude: [ch.identity_sheet?.sheet_asset_id, identityViewAssetId(ch, 'front')],
    apply: async (pick) => {
      const imageAngle = String(pick.target.cast_identity_angle ?? '').trim();
      const list = normalizeCharacterRoster(seriesState.value.characters ?? []);
      if (imageAngle === 'sheet') {
        // A historical turnaround sheet is a full identity pack: re-crop it so
        // every derived view matches the restored master again.
        const pack = await cropIdentitySheet(pick.assetId);
        onSeriesCharacters(list.map((c, i) =>
          i === ci ? patchIdentitySheetPack(c, { ...pack, sheetPrompt: pick.prompt ?? '' }) : c,
        ));
      } else {
        const restoreAngle = (imageAngle || angle) as CharacterIdentityAngle;
        onSeriesCharacters(list.map((c, i) =>
          i === ci ? patchIdentityView(c, restoreAngle, { asset_id: pick.assetId, source: 'imported' }) : c,
        ));
      }
      await persistSeriesQuiet();
      toast.success(zhCopy('已从历史图片还原', 'Restored from history'));
    },
  });
}

function onPickWardrobeGallery(ci: number, li: number) {
  const ch = normalizeCharacterRoster(seriesState.value.characters ?? [])[ci];
  const look = ch?.looks?.[li];
  if (!ch || !look) return;
  openAssetHistory({
    target: { cast_character_id: ch.id, cast_look_id: look.id },
    phases: ['cast_wardrobe'],
    exclude: [look.wardrobe_ref_asset_id],
    apply: async (pick) => {
      const list = normalizeCharacterRoster(seriesState.value.characters ?? []);
      onSeriesCharacters(list.map((c, i) => {
        if (i !== ci) return c;
        return {
          ...c,
          looks: c.looks.map((lk, j) => (j === li ? { ...lk, wardrobe_ref_asset_id: pick.assetId } : lk)),
        };
      }));
      await persistSeriesQuiet();
      toast.success(zhCopy('已从历史图片还原', 'Restored from history'));
    },
  });
}

const registryStore = useRegistryStore();
const sceneRefGeneratingKey = ref<string | null>(null);
const sceneEnvExpandingKey = ref<string | null>(null);
const sceneVisionBackfillKey = ref<string | null>(null);

function sceneRefKey(si: number, li: number): string {
  return `${si}-${li}`;
}

function patchSceneLookRef(
  si: number,
  li: number,
  patch: Partial<Pick<LongVideoSceneLook, 'reference_asset_id' | 'vision_description' | 'body' | 'label'>>,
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
        if ('vision_description' in patch && patch.vision_description === undefined) {
          delete next.vision_description;
        }
        return next;
      }),
    };
  });
  onSeriesScenes(scenes);
}

function waitForSceneImageTask(jobId: string): Promise<{ assetId: string | null }> {
  return waitForJobAsset(jobId);
}

async function onExpandSceneEnv(si: number, li: number) {
  const sc = (seriesState.value.scenes ?? [])[si];
  const look = sc?.looks[li];
  if (!sc || !look) return;
  const seed = (look.body || '').trim();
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
    patchSceneLookRef(si, li, { body: expanded });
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
  const facts = {
    atmosphere: look.atmosphere,
    baseLighting: look.base_lighting,
    fixedProps: look.fixed_props ?? [],
    anchors: look.spatial_anchors ?? [],
  };
  const prompt = master
    ? buildSceneEnvironmentPrompt(sc, look, styleAnchor, loc, { facts })
    : buildSceneVariantPrompt(sc, look, styleAnchor, loc);
  const model = String(
    seriesState.value.keyframe_model || defaultKeyframeModel.value || '',
  ).trim();
  if (!model) {
    toast.warning($tt('video.selectModel'));
    return false;
  }
  const key = sceneRefKey(si, li);
  const modelParameters = (registryStore.registry?.models?.[model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;
  const target = sceneReferencePixels(seriesState.value.output_size);
  const { width, height } = parseSizeValue(imageSizeForTarget(modelParameters, target)) ?? target;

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
    const { assetId } = await waitForSceneImageTask(tid);
    if (!assetId) throw new Error('no asset');
    patchSceneLookRef(si, li, { reference_asset_id: assetId });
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

function onPickSceneRefGallery(si: number, li: number) {
  const scene = (seriesState.value.scenes ?? [])[si];
  const look = scene?.looks?.[li];
  if (!scene || !look) return;
  openAssetHistory({
    target: { scene_id: scene.id, scene_look_id: look.id },
    phases: ['scene_ref'],
    exclude: [look.reference_asset_id],
    apply: async (pick) => {
      patchSceneLookRef(si, li, { reference_asset_id: pick.assetId });
      await persistSeriesQuiet();
      toast.success(zhCopy('已从历史图片还原', 'Restored from history'));
    },
  });
}

function onClearSceneRef(si: number, li: number) {
  patchSceneLookRef(si, li, {
    reference_asset_id: undefined,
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

function openEpisode(episodeId: string) {
  if (!episodeId) return;
  void router.push({ name: 'long_video_create', params: { episodeId } });
}

function openNovelAdaptation() {
  void router.push({ name: 'long_video_novel_adaptation', params: { seriesId: seriesId.value } });
}

function episodeStatus(episode: LongVideoSeriesEpisodeSummary): string {
  if (episode.production_status) return episode.production_status;
  if (!episode.shot_count) return 'created';
  return 'blueprint_approved';
}

function episodeStatusLabel(episode: LongVideoSeriesEpisodeSummary): string {
  const status = episodeStatus(episode);
  const zh = locale.value.startsWith('zh');
  const labels: Record<string, [string, string]> = {
    created: ['待编写剧本', 'Script needed'], story_running: ['故事解析中', 'Story processing'],
    direction_running: ['分镜规划中', 'Direction processing'], awaiting_blueprint: ['待审校', 'Awaiting review'],
    blueprint_approved: ['制作中', 'In production'], media_running: ['媒体生成中', 'Media generating'],
    editing: ['剪辑中', 'Editing'], rendered: ['待终审', 'Final review needed'],
    awaiting_final_review: ['待终审', 'Final review needed'], final_approved: ['已终审', 'Final approved'],
    completed: ['已完成', 'Completed'], stale: ['需处理', 'Needs attention'], failed: ['失败', 'Failed'],
  };
  return labels[status]?.[zh ? 0 : 1] || (zh ? '制作中' : 'In production');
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
    toast.warning($tt('video.longVideoSeriesLoadFailed'));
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
  const states: LongVideoEpisodeState[] = [];
  for (const ep of episodes.value.slice(0, 8)) {
    try {
      const detail = await api.longVideo.getEpisode(ep.episode_id);
      if (detail.state) states.push(detail.state as LongVideoEpisodeState);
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
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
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
    toast.success($tt('video.longVideoNewSeasonDone', { n: created.season_number }));
    refreshNav();
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onNewEpisode(seasonNumber?: number) {
  const id = seriesId.value;
  if (!id) return;
  const sn = Math.max(1, Number(seasonNumber) || activeSeasonNumber.value || 1);
  activeSeasonNumber.value = sn;
  try {
    const ep = await api.longVideo.createSeriesEpisode(id, { season_number: sn });
    toast.success($tt('video.longVideoNewEpisodeDone', { n: ep.membership.episode_number }));
    refreshNav();
    await load();
    openEpisode(ep.episode.id);
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function startRenumber(ep: LongVideoSeriesEpisodeSummary) {
  if (renumberSaving.value) return;
  renumberingId.value = ep.episode_id;
  renumberDraft.value = String(ep.episode_number);
  await nextTick();
  const input = document.getElementById('lv-episode-renumber-input') as HTMLInputElement | null;
  input?.focus();
  input?.select();
}

function cancelRenumber() {
  renumberingId.value = '';
}

async function commitRenumber(ep: LongVideoSeriesEpisodeSummary) {
  if (renumberingId.value !== ep.episode_id) return;
  const next = Math.floor(Number(renumberDraft.value));
  const current = ep.episode_number;
  renumberingId.value = '';
  if (!Number.isFinite(next) || next < 1) {
    toast.warning($tt('video.longVideoEpisodeNumberInvalid'));
    return;
  }
  if (next === current) return;
  renumberSaving.value = true;
  try {
    await api.longVideo.updateSeriesEpisode(seriesId.value, ep.episode_id, { episode_number: next });
    toast.success($tt('video.longVideoEpisodeRenumbered', { n: next }));
    await load();
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  } finally {
    renumberSaving.value = false;
  }
}

async function onDeleteEpisode(episodeId: string) {
  try {
    await confirm(
      $tt('video.longVideoEpisodeDeleteConfirm'),
      $tt('common.delete'),
      { type: 'warning' },
    );
  } catch {
    return;
  }
  try {
    await api.longVideo.deleteEpisode(episodeId);
    toast.success($tt('video.longVideoEpisodeDeleted'));
    refreshNav();
    await load();
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onEpisodeRunConfirm(instruction: string) {
  const request = runConfirmation.pending;
  if (!request) return;
  try {
    await request.confirm(instruction);
    appEvents.emit('episode-tasks-changed', { seriesId: seriesId.value });
  } finally {
    if (runConfirmation.pending === request) runConfirmation.close();
  }
}

function onEpisodeTasksChanged() {
  appEvents.emit('episode-tasks-changed', { seriesId: seriesId.value });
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
  if (['episodes', 'cast', 'scenes', 'props', 'tasks', 'settings'].includes(String(tab))) {
    workspaceTab.value = tab as WorkspaceTab;
  }
});

onMounted(async () => {
  await Promise.all([loadRegistry(), loadVisualStyles()]);
  await Promise.all([load(), loadScriptParseLlmModels(), loadPrevizWorlds()]);
});
</script>

<style scoped>
.lv-series-collection { display: grid; gap: 24px; padding: 0 0 40px; }
.lv-series-collection__head { display: flex; align-items: center; justify-content: space-between; gap: 20px; }
.lv-series-collection__head h2 { margin: 0 0 6px; font-size: var(--film-text-lg); font-weight: 600; }
.lv-series-collection__head p { margin: 0; color: var(--dq-label-secondary); font-size: var(--film-text-sm); line-height: 1.6; }
.lv-series-collection__actions { display: flex; gap: 8px; flex-shrink: 0; }
.lv-series-collection__empty { display: grid; justify-items: start; gap: 16px; padding: 60px 0; color: var(--dq-label-secondary); }
.lv-season-nav {
  display: flex;
  gap: 24px;
  overflow-x: auto;
  padding: 0 2px;
  border-bottom: 1px solid var(--dq-border-subtle);
}
.lv-season-nav__item {
  position: relative;
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
  flex-shrink: 0;
  padding: 10px 2px 12px;
  border: 0;
  background: transparent;
  color: var(--dq-label-secondary);
  font: inherit;
  font-size: var(--film-text-sm);
  cursor: pointer;
}
.lv-season-nav__item:hover { color: var(--dq-label-primary); }
.lv-season-nav__item.is-active { color: var(--film-accent); font-weight: 600; }
.lv-season-nav__item.is-active::after {
  content: '';
  position: absolute;
  right: 0;
  bottom: -1px;
  left: 0;
  height: 2px;
  border-radius: 2px;
  background: var(--film-accent);
}
.lv-season-nav__meta {
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
  font-variant-numeric: tabular-nums;
}
.lv-season-nav__item.is-active .lv-season-nav__meta { color: inherit; opacity: 0.7; }

.lv-episode-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}
.lv-episode-toolbar__search { width: 260px; flex: 0 1 260px; }
.lv-episode-toolbar__status { width: 140px; }
.lv-episode-toolbar__count { margin-left: auto; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); font-variant-numeric: tabular-nums; white-space: nowrap; }

.lv-episode-table {
  overflow: hidden;
  border: 1px solid var(--dq-border-subtle);
  border-radius: var(--film-radius-md);
  background: var(--dq-bg-base);
}
.lv-episode-table__head {
  display: grid;
  grid-template-columns: 56px minmax(0, 1fr) 96px 64px 132px 28px;
  align-items: center;
  gap: 12px;
}
.lv-episode-table__head {
  padding: 9px 16px;
  border-bottom: 1px solid var(--dq-border-subtle);
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
}
.lv-episode-row-item {
  position: relative;
  display: grid;
  grid-template-columns: 56px minmax(0, 1fr) 96px 64px 132px 28px;
  align-items: center;
  gap: 12px;
  min-height: 48px;
  padding: 0 16px;
  border-bottom: 1px solid var(--dq-border-subtle);
}
.lv-episode-row-item:last-child { border-bottom: 0; }
.lv-episode-row-item:hover { background: var(--dq-fill-secondary); }
.lv-episode-row-item__number-cell { display: flex; align-items: center; min-width: 0; }
.lv-episode-row-item__number {
  padding: 0;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--dq-label-quaternary);
  font: inherit;
  font-size: var(--film-text-xs);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  cursor: pointer;
}
.lv-episode-row-item__number:hover { color: var(--film-accent); text-decoration: underline; }
.lv-episode-row-item__number-input {
  width: 48px;
  padding: 1px 3px;
  border: 1px solid var(--film-accent);
  border-radius: 4px;
  background: var(--dq-bg-base);
  color: var(--dq-label-primary);
  font: inherit;
  font-size: var(--film-text-xs);
  font-variant-numeric: tabular-nums;
}
.lv-episode-row-item__open {
  grid-column: 2 / 7;
  display: grid;
  grid-template-columns: minmax(0, 1fr) 96px 64px 132px 28px;
  align-items: center;
  gap: 12px;
  min-height: 48px;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.lv-episode-row-item__title {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--film-text-sm);
  font-weight: 500;
}
.lv-episode-row-item__status {
  justify-self: start;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--dq-fill-secondary);
  color: var(--dq-label-secondary);
  font-size: var(--film-text-2xs);
  white-space: nowrap;
}
.lv-episode-row-item__status[data-status='final_approved'],
.lv-episode-row-item__status[data-status='completed'] {
  background: color-mix(in srgb, var(--dq-success) 12%, transparent);
  color: var(--dq-success);
}
.lv-episode-row-item__status[data-status='awaiting_blueprint'],
.lv-episode-row-item__status[data-status='rendered'],
.lv-episode-row-item__status[data-status='awaiting_final_review'] {
  background: color-mix(in srgb, var(--dq-warning) 12%, transparent);
  color: var(--dq-warning);
}
.lv-episode-row-item__status[data-status='failed'],
.lv-episode-row-item__status[data-status='stale'] {
  background: color-mix(in srgb, var(--dq-danger) 10%, transparent);
  color: var(--dq-danger);
}
.lv-episode-row-item__meta {
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-xs);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.lv-episode-row-item__arrow { color: var(--dq-label-tertiary); text-align: right; }
.lv-episode-row-item__delete {
  position: absolute;
  top: 50%;
  right: 8px;
  display: grid;
  place-items: center;
  width: 28px;
  height: 28px;
  border: 0;
  border-radius: var(--film-radius-xs);
  background: transparent;
  color: var(--dq-label-tertiary);
  cursor: pointer;
  opacity: 0;
  transform: translateY(-50%);
}
.lv-episode-row-item:hover .lv-episode-row-item__delete { opacity: 1; }
.lv-episode-row-item__delete:hover { color: var(--dq-danger); background: var(--dq-fill-muted-control-hover); }

.lv-episode-pager {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
}

@media (max-width: 760px) {
  .lv-episode-table__head { display: none; }
  .lv-episode-row-item { grid-template-columns: 40px minmax(0, 1fr); padding: 0 10px; }
  .lv-episode-row-item__open { grid-column: 2; grid-template-columns: minmax(0, 1fr) auto 24px; }
  .lv-episode-row-item__meta { display: none; }
  .lv-episode-toolbar__search { flex: 1 1 100%; width: auto; }
  .lv-episode-toolbar__status { flex: 1 1 140px; width: auto; }
}
.lv-series-continuity__list { margin: 0; padding-left: 20px; }
.lv-series-settings-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}
.lv-series-settings-head__copy {
  display: grid;
  gap: 4px;
  min-width: 0;
}
.lv-series-settings-head h2 {
  margin: 0;
  font-size: var(--film-text-lg);
  font-weight: 600;
}
.lv-series-settings-head p {
  margin: 0;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-sm);
  line-height: 1.6;
}

.lv-series-detail {
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow-y: auto;
  box-sizing: border-box;
}

/* The series page scrolls as one surface; panes grow with their content. */
.lv-series-detail .lv-editor-workspace-shell,
.lv-series-detail .lv-editor-workspace,
.lv-series-detail .lv-editor-pane-host,
.lv-series-detail .lv-editor-pane {
  flex: 0 0 auto;
  height: auto;
  min-height: 0;
  overflow: visible;
}

.lv-series-pane {
  overflow-y: auto;
}

.lv-series-detail .lv-editor-pane--cast,
.lv-series-detail .lv-editor-pane--scenes {
  overflow-y: auto;
}

.lv-series-head {
  display: flex;
  flex-direction: row;
  align-items: flex-end;
  justify-content: space-between;
  gap: 24px;
  padding: 24px 24px 20px;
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
  font-size: var(--film-text-3xl);
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.02em;
}

.lv-series-seg-wrap {
  flex-shrink: 0;
  background: transparent;
}

.lv-series-episodes {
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
  font-size: var(--film-text-sm);
}

.lv-series-tree-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px 8px;
}

.lv-series-tree-title {
  font-size: var(--film-text-xs);
  font-weight: 600;
  color: var(--dq-label-secondary);
}

.lv-series-tree-count {
  font-size: var(--film-text-2xs);
  font-variant-numeric: tabular-nums;
  padding: 1px 8px;
  border-radius: var(--film-radius-lg);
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
  border-radius: var(--film-radius-sm);
  background: transparent;
  color: var(--dq-label-secondary);
  font: inherit;
  font-size: var(--film-text-2xs);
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
  font-size: var(--film-text-xs);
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
  font-size: var(--film-text);
  font-weight: 600;
}

.lv-series-pane__intro p {
  margin: 0;
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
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
  border-radius: var(--film-radius-sm);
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
  font-size: var(--film-text-xs);
  font-weight: 700;
  color: var(--dq-label-primary);
}

.lv-season-progress {
  margin-left: auto;
  font-size: var(--film-text-2xs);
  font-variant-numeric: tabular-nums;
  color: var(--dq-success);
  background: color-mix(in srgb, var(--dq-success) 10%, transparent);
  padding: 1px 8px;
  border-radius: var(--film-radius-lg);
}

.lv-season-empty {
  margin: 0 10px 6px 28px;
  font-size: var(--film-text-2xs);
  color: var(--dq-label-tertiary);
  line-height: 1.45;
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
  border-radius: var(--film-radius-sm);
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
  font-size: var(--film-text-xs);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.lv-episode-row__status {
  font-size: var(--film-text-2xs);
  padding: 1px 7px;
  border-radius: var(--film-radius-lg);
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
  font-size: var(--film-text-2xs);
  font-weight: 500;
  color: var(--dq-label-secondary);
  line-height: 1.4;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-episode-row__meta {
  font-size: var(--film-text-2xs);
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
}
</style>
