<template>
  <div class="copilot-page long-video-page long-video-page--episode" :class="{ 'long-video-page--embedded': embedded }">
    <div class="copilot-page__main">
      <header v-if="!embedded" class="lv-episode-header">
        <div class="lv-episode-header__identity">
          <button class="lv-episode-header__back" type="button" :aria-label="$tt('video.filmBackToSeries')" @click="openEpisodeSettings">
            <span aria-hidden="true">←</span>
          </button>
          <div>
            <span class="lv-episode-header__eyebrow">
              {{ activeSeriesDetail?.title || $tt('video.filmSeries') }}
              <template v-if="episode?.season_number"> / {{ $tt('video.longVideoSeasonLabel', { n: episode.season_number }) }}</template>
              <template v-if="episode?.episode_number"> / {{ $tt('video.longVideoEpisodeTab', { n: episode.episode_number }) }}</template>
            </span>
            <input
              v-if="episode"
              class="lv-episode-header__title"
              type="text"
              :value="episodeDisplayTitle"
              :placeholder="$tt('video.longVideoPageTitle')"
              @input="patchEpisodeField('chapter_title', ($event.target as HTMLInputElement).value)"
            />
            <h1 v-else>{{ $tt('video.longVideoPageTitle') }}</h1>
          </div>
        </div>
      </header>
      <nav v-if="!embedded" class="lv-episode-nav" :aria-label="$tt('video.longVideoEditorTabsAria')">
        <LongVideoEditorTabs
          variant="rail"
          :model-value="editorTab"
          :workflow-stages="longVideoWorkflow.stages"
          :cast-count="effectiveCharacters.length"
          :scene-entity-count="effectiveScenes.length"
          :prop-count="episodeProps.length"
          :shot-count="shots.length"
          :script-done="scriptStepDone"
          :cast-done="castStepDone"
          :scenes-done="scenesStepDone"
          :storyboard-done="storyboardStepDone"
          :delivery-done="deliveryStepDone"
          :storyboard-disabled="storyboardTabBlocked"
          :storyboard-disabled-reason="storyboardTabBlockedReason"
          @update:model-value="onEditorTabChange"
          @storyboard-blocked="onStoryboardTabBlocked"
        />
        <div v-if="awaitingBlueprintGate" class="lv-episode-nav__gate">
          <span>{{ $tt('video.filmBlueprintPending') }}</span>
          <button type="button" @click="openScriptReviewTaskCenter">
            {{ uiLocale.startsWith('zh') ? '剧本制作方案待确认' : 'Review blueprint' }}
          </button>
        </div>
      </nav>
      <div class="lv-editor-workspace-shell copilot-page__workspace-card">
        <div class="lv-workbench">
          <aside v-if="embedded" class="lv-workbench__steps">
            <div v-if="episode" class="lv-workbench__episode-title">
              <span v-if="episode.season_number">{{ $tt('video.longVideoSeasonLabel', { n: episode.season_number }) }}</span>
              <strong>{{ episodeDisplayTitle || $tt('video.longVideoEpisodeTab', { n: episode.episode_number || 1 }) }}</strong>
            </div>
            <LongVideoEditorTabs
              variant="rail"
              :model-value="editorTab"
              :workflow-stages="longVideoWorkflow.stages"
              :cast-count="effectiveCharacters.length"
              :scene-entity-count="effectiveScenes.length"
              :prop-count="episodeProps.length"
              :shot-count="shots.length"
              :script-done="scriptStepDone"
              :cast-done="castStepDone"
              :scenes-done="scenesStepDone"
              :storyboard-done="storyboardStepDone"
              :delivery-done="deliveryStepDone"
              :storyboard-disabled="storyboardTabBlocked"
              :storyboard-disabled-reason="storyboardTabBlockedReason"
              @update:model-value="onEditorTabChange"
              @storyboard-blocked="onStoryboardTabBlocked"
            />
            <div v-if="awaitingBlueprintGate" class="lv-workbench__gates">
              <span class="lv-workbench__gates-label">{{ $tt('video.filmBlueprintPending') }}</span>
              <button
                type="button"
                class="lv-workbench__gate"
                @click="openScriptReviewTaskCenter"
              >
                {{ uiLocale.startsWith('zh') ? '剧本制作方案待确认' : 'Production blueprint needs review' }}
              </button>
            </div>
          </aside>

          <div class="lv-workbench__editor lv-editor-workspace">
          <div class="lv-editor-pane-host">
        <div v-show="editorTab === 'script'" class="lv-editor-pane lv-editor-pane--script">
          <LongVideoBriefPanel
            ref="briefPanelRef"
            :episode-id="episode?.episode_id"
            :script-text="scriptText"
            :chapter-analysis="episode?.chapter_analysis ?? null"
            :characters="effectiveCharacters"
            :script-parsed="scriptStepDone"
            :style-anchor="effectiveStyleAnchor"
            :parsing="isChapterAnalyzing"
            :parse-progress-phase="scriptParseProgressPhase"
            :parse-progress-message="scriptParseProgressMessage"
            :beat-regenerating-index="beatRegeneratingIndex"
            :generating-storyboard="isStoryboardGenerating"
            :parse-error="scriptParseError"
            :failed-run-error="failedRun?.error ?? ''"
            :parse-blocked="scriptParseHardBlocked"
            :parse-blocked-reason="scriptParseHardBlockedReason"
            :script-pipeline="activeScriptPipeline"
            :series-episode="Boolean(episode?.series_id)"
            :pipeline-approving="pipelineApproving"
            :pipeline-repairing="pipelineRepairing"
            :pipeline-applying-repair="pipelineApplyingRepair"
            :script-expanding="isScriptExpanding"
            :saving="savingEpisode"
            @update:script-text="onScriptTextChange"
            @update:chapter-analysis="onChapterAnalysisChange"
            @update:style-anchor="onUpdateStyleAnchor"
            @generate-storyboard="onGenerateStoryboard"
            @regenerate-beat="onRegenerateBeat"
            @clear-parse-blocked="clearParseBlocked"
            @approve-blueprint="openBlueprintReview"
            @reparse="reparseOpen = true"
            @resume-pipeline="onResumePipeline"
            @open-task-center="openScriptReviewTaskCenter"
            @expand-script="onScriptExpand"
            @parse-script="onScriptParse"
            @save="saveEpisode"
          >
            <template #artifacts>
              <LongVideoStoryArtifacts
                v-if="activeScriptPipeline"
                :pipeline="activeScriptPipeline"
                @open-shot="onOpenStoryboardShot"
                @open-artifact="openArtifactInventory('script')"
              />
            </template>
          </LongVideoBriefPanel>
        </div>

        <div v-show="editorTab === 'cast'" class="lv-editor-pane lv-editor-pane--cast">
          <LongVideoCastPanel
            :characters="effectiveCharacters"
            :registry-characters="activeScriptPipeline?.entity_registry?.characters ?? []"
            :output-size="episodeOutputSize"
            :episode-id="episode?.episode_id ?? ''"
            :series-linked="Boolean(episode?.series_id)"
            :series-scoped="Boolean(episode?.series_id)"
            :default-audio-model="matchedSeriesState?.audio_model ?? ''"
            :compatible-loras="keyframeCompatibleLoras"
            :portrait-generating-key="portraitGeneratingKey"
            :vision-backfill-key="visionBackfillKey"
            :batch-generating="batchPortraitGenerating"
            :saving="savingEpisode"
            @restore-series-master="onRestoreCharacterFromSeries"
            @promote-to-series="onPromoteCharacterToSeries"
            @promote-look-to-series="onPromoteCharacterLookToSeries"
            @update:characters="onUpdateCharacters"
            @save="saveEpisode"
            @generate-identity-front="onGenerateIdentityFront"
            @generate-identity-angle="onGenerateIdentityAngle"
            @pick-identity-gallery="onPickIdentityGallery"
            @clear-identity-view="onClearIdentityView"
            @generate-portrait="onGenerateWardrobeRef"
            @pick-portrait-gallery="onPickWardrobeGallery"
            @clear-portrait="onClearWardrobeRef"
            @vision-backfill="onVisionBackfillLook"
            @voice-preset="onCastVoicePreset"
            @voice-bind="onCastVoiceBind"
            @voice-bound="onCastVoiceBound"
            @batch-generate-refs="onBatchGenerateWardrobeRefs"
          />
        </div>

        <div v-show="editorTab === 'scenes'" class="lv-editor-pane lv-editor-pane--scenes">
          <LongVideoScenePanel
            :scenes="effectiveScenes"
            :props-registry="activeScriptPipeline?.entity_registry?.props ?? []"
            :output-size="episodeOutputSize"
            :episode-id="episode?.episode_id ?? ''"
            :series-linked="Boolean(episode?.series_id)"
            :ref-generating-key="sceneRefGeneratingKey"
            :env-expanding-key="sceneEnvExpandingKey"
            :vision-backfill-key="sceneVisionBackfillKey"
            :batch-generating="batchSceneRefGenerating"
            :saving="savingEpisode"
            :registry-locations="activeScriptPipeline?.entity_registry?.locations ?? []"
            :location-scene-facts="locationSceneFacts"
            :series-id="episode?.series_id"
            @staging-saved="onShotSaved"
            @restore-series-master="onRestoreSceneFromSeries"
            @promote-to-series="onPromoteSceneToSeries"
            @promote-look-to-series="onPromoteSceneLookToSeries"
            @update:scenes="onUpdateScenes"
            @save="saveEpisode"
            @generate-ref="onGenerateSceneRef"
            @expand-env="onExpandSceneEnv"
            @pick-ref-gallery="onPickSceneRefGallery"
            @clear-ref="onClearSceneRef"
            @vision-backfill="onVisionBackfillSceneLook"
          />
        </div>

        <div v-show="editorTab === 'props'" class="lv-editor-pane lv-editor-pane--props">
          <LongVideoPropPanel
            show-source
            promotable
            :assets="episodeProps"
            :characters="effectiveCharacters"
            :saving="savingEpisode"
            :generating-key="propGeneratingKey"
            :output-size="episodeOutputSize"
            :prop-scenes="propSceneLabels"
            :empty-hint="$tt('video.longVideoPropsPanelEmpty')"
            @update:assets="onUpdateProps"
            @pick-ref="onPickPropRef"
            @generate-ref="onGeneratePropRef"
            @promote="onPromotePropToSeries"
            @save="saveEpisode"
          />
        </div>

        <div v-show="editorTab === 'storyboard'" class="lv-editor-pane lv-editor-pane--storyboard">
          <LongVideoStoryboardPanel
            :shots="shots"
            :selection="selection"
            :batch-generating="batchGroupGenerating"
            :compiling-groups="compilingGroups"
            :groups-need-compile="groupsNeedCompile"
            :failed-count="failedGroupCount"
            :blocked="storyboardTabBlocked"
            :blocked-reason="storyboardTabBlockedReason"
            :output-width="outputSizePixels.width"
            :output-height="outputSizePixels.height"
            :group-previews="omniGroupPreviews"
            :scene-headings="sceneHeadings"
            :group-preview="omniPreviewForSelection"
            :group-preview-error="omniPreviewError"
            :group-run-error="selectedGroupRunError"
            :media-board="selectedMediaBoard"
            :accepting-take-id="acceptingTakeId"
            :group-model-ref="omniVideoModelRef"
            :output-size="episodeOutputSize"
            :episode-id="episode?.episode_id ?? ''"
            :characters="effectiveCharacters"
            :scenes="effectiveScenes"
            :scene-bindings="sceneBindings"
            :props-assets="effectiveProps"
            @compile-groups="compileOmniGroups"
            @shot-saved="onShotSaved"
            @accept-take="onAcceptGroupTake"
            @open-artifact="openShotArtifact"
            @group-reviewed="refreshMediaCandidates"
            @generate-group="onBatchGenerateGroup"
            @update-audio-mode="onUpdateGroupAudioMode"
            @retry-failed="onRetryFailedGeneration"
            @generate-all-segments="onBatchGenerateAllSegments"
            :still-busy="stillBusy"
            @generate-still="(groupId: string) => onGenerateStills([groupId])"
            @approve-still="(groupId: string, approved: boolean) => onApproveStills([groupId], approved)"
            @generate-stills="onGenerateStills()"
            @approve-stills="onApproveStills()"
            @render-animatic="onRenderAnimatic"
            @select-group="onSelectBeatGroup"
            @go-script="onEditorTabChange('script')"
            @select-segment="onSelectSegment"
          />
        </div>

        <div v-show="editorTab === 'delivery'" class="lv-editor-pane lv-delivery-pane">
          <LongVideoDeliveryBoard
            v-if="episode?.episode_id"
            :episode-id="episode.episode_id"
            :active="editorTab === 'delivery'"
            :output-width="outputSizePixels.width"
            :output-height="outputSizePixels.height"
            :final-asset-id="episode.final_asset_id"
            :model-ref="omniVideoModelRef"
            :group-previews="omniGroupPreviews"
            :scene-headings="sceneHeadings"
            :character-names="characterNameMap"
            :music-notes="shotMusicNotes"
            @rendered="onDeliveryRendered"
            @status-change="onDeliveryStatusChange"
            @changed="loadGallery(true)"
            @back="onEditorTabChange('storyboard')"
          />
          <DqAlert v-else type="warning" :closable="false" :title="$tt('video.longVideoPipelineLead')" />
        </div>

          </div>
          </div>
        </div>
      </div>
    </div>

    <LongVideoArtifactDrawer
      v-if="episode?.episode_id"
      v-model:open="artifactDrawerOpen"
      :episode-id="episode.episode_id"
      :initial-workspace="artifactWorkspace"
      :initial-artifact-id="artifactFocusId"
      @open-shot="openArtifactShot"
      @open-workspace="openArtifactWorkspace"
    />
    <LongVideoReparseDialog
      :open="reparseOpen"
      :busy="reparseBusy"
      :error="reparseError"
      @update:open="reparseOpen = $event"
      @confirm="onReparseConfirm"
    />

    <LongVideoTaskReviewDialog
      v-if="blueprintReviewItem"
      :open="Boolean(blueprintReviewItem)"
      :item="blueprintReviewItem"
      :busy="pipelineApproving"
      :approving="pipelineApproving"
      :show-open-episode="false"
      @close="blueprintReviewItem = null"
      @approve-blueprint="onApprovePipelineBlueprint"
      @reject="rejectEpisodeBlueprint"
      @resume="rerunEpisodeBlueprint"
    />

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
      @confirm="onRunConfirm"
      @cancel="runConfirmation.close"
    />

    <DqDialog
      :open="Boolean(animaticAssetId)"
      :title="$tt('video.longVideoAnimatic')"
      width="min(720px, 92vw)"
      @update:open="animaticAssetId = ''"
    >
      <video v-if="animaticAssetId" class="lv-animatic" :src="`/api/assets/${encodeURIComponent(animaticAssetId)}/file`" controls autoplay playsinline />
      <p v-for="warning in animaticWarnings" :key="warning" class="lv-animatic__warning">{{ warning }}</p>
    </DqDialog>

    <DqDialog v-model:open="showAssetPicker" :title="$tt('assetPicker.dialogTitle')" width="70%">
      <AssetPicker media="image" @pick="onAssetPickerPick" />
    </DqDialog>

    <LongVideoGalleryDrawer
      v-model:open="showKeyframePicker"
      :recent-gallery="recentImages"
      @pick="onGalleryDrawerPick"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, onUnmounted, watch, nextTick, inject, type Ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import LongVideoStoryArtifacts from '@/components/long-video/LongVideoStoryArtifacts.vue';
import LongVideoArtifactDrawer from '@/components/long-video/LongVideoArtifactDrawer.vue';
import LongVideoRunConfirmDialog from '@/components/long-video/LongVideoRunConfirmDialog.vue';
import LongVideoTaskReviewDialog from '@/components/long-video/LongVideoTaskReviewDialog.vue';
import LongVideoReparseDialog from '@/components/long-video/LongVideoReparseDialog.vue';
import type { ArtifactWorkspace } from '@/utils/longVideoArtifacts';
import { toast, confirm } from '@/utils/feedback';
import {
  api,
  taskIdFromSubmitResponse,
  type FilmSettingsPayload,
  type LongVideoChapterAnalyzeShot,
} from '@/utils/api';
import { directorProfileFor, sceneHintsFor } from '@/utils/scriptDirection';
import {
  type MediaGroupPreview,
  type GroupMediaBoard,
  type MediaGroupView,
  type OmniGroupPlan,
} from '@/utils/omniRequestCompile';
import {
  analyzeReferenceViaChat,
  checkKeyframeConsistencyViaChat,
  expandKeyframePromptViaChat,
  expandSceneEnvironmentViaChat,
  expandScriptViaChat,
  buildScriptExpandMessages,
  expandVideoPromptViaChat,
  flattenExpandBeatsFromChapter,
  flattenExpandBeatsFromPipeline,
  resolveExpandBeatsAround,
} from '@/utils/llmMessages';
import { $tt } from '@/utils/i18n';
import { useRunConfirmationStore } from '@/stores/runConfirmation';
import { useRegistryStore } from '@/stores/registry';
import type {
  Job,
  LongVideoChainMode,
  CharacterIdentityAngle,
  CharacterIdentityView,
  LongVideoCharacter,
  LongVideoChapterAnalysis,
  LongVideoEditorTab,
  LongVideoEpisodeState,
  LongVideoProp,
  LongVideoScene,
  LongVideoSceneLook,
  LongVideoSeriesDetail,
  LongVideoSeriesState,
  LongVideoShotCastLook,
  LongVideoShotSceneLook,
  LongVideoShotState,
  SystemInfo,
} from '@/types';
import LongVideoBriefPanel from '@/components/long-video/LongVideoBriefPanel.vue';
import LongVideoCastPanel from '@/components/long-video/LongVideoCastPanel.vue';
import LongVideoScenePanel from '@/components/long-video/LongVideoScenePanel.vue';
import LongVideoPropPanel from '@/components/long-video/LongVideoPropPanel.vue';
import LongVideoEditorTabs from '@/components/long-video/LongVideoEditorTabs.vue';

import LongVideoStoryboardPanel from '@/components/long-video/LongVideoStoryboardPanel.vue';
import LongVideoGalleryDrawer from '@/components/long-video/LongVideoGalleryDrawer.vue';
import LongVideoOutputStrip from '@/components/long-video/LongVideoOutputStrip.vue';
import LongVideoDeliveryBoard from '@/components/long-video/LongVideoDeliveryBoard.vue';
import AssetPicker from '@/components/asset/AssetPicker.vue';
import { useLongVideoEpisode } from '@/composables/useLongVideoEpisode';
import { useLongVideoRegistry } from '@/composables/useLongVideoRegistry';
import {
  useLongVideoKeyframeCompose,
  type KeyframeComposeParams,
} from '@/composables/useLongVideoKeyframeCompose';
import { useLongVideoSegmentCompose } from '@/composables/useLongVideoSegmentCompose';
import { useComposerLlm } from '@/composables/useComposerLlm';
import { useStudioGallery } from '@/composables/useStudioGallery';
import {
  appendImageInferenceFields,
  appendZImageEnhancementFields,
  isControlNetHostRuntimeAvailable,
  resolveControlAssetId,
} from '@/composables/useStructuralGuide';
import { assetIdFromGalleryPath } from '@/utils/copilotHandoff';
import { waitForJob, waitForJobAsset } from '@/utils/jobWait';
import { cropIdentitySheet } from '@/utils/longVideoIdentitySheet';
import { appEvents, openGlobalTaskQueue } from '@/utils/appEvents';
import {
  appendActiveEnumFields,
  formatResolutionOptionLabel,
  imageSizeForTarget,
  LONG_VIDEO_DEFAULT_OUTPUT_SIZE,
  normalizeParamsDef,
  parseSizeValue,
  VIDEO_INFERENCE_ENUM_KEYS,
} from '@/utils/registryParamSchema';
import {
  allocateShotDurations,
  IDENTITY_PANEL_PIXELS,
  IDENTITY_SHEET_PIXELS,
  PROP_REFERENCE_PIXELS,
  WARDROBE_REFERENCE_PIXELS,
  buildIdentityAnglePrompt,
  buildIdentitySheetPrompt,
  buildWardrobeRefPrompt,
  buildCastVisionBackfillQuestion,
  buildSceneVisionBackfillQuestion,
  buildSceneEnvironmentPrompt,
  buildSceneVariantPrompt,
  isSceneMasterLook,
  sceneMasterRefAssetId,
  sceneEnvironmentForPrompt,
  resolveLongVideoLocale,
  buildWorkspaceSnapshot,
  buildKeyframeReferenceBindings,
  buildSegmentReferenceBindings,
  enhanceSegmentVideoPrompt,
  orderBindingsByAssetIds,
  PRODUCTION_BLOCKER_LABEL_KEYS,
  episodeDeliveryChecklist,
  productionBlockers,
  serializeReferenceBindings,
  castReferenceScope,
  segmentI2vEndFrameAssetId,
  createEmptyShot,
  defaultLongVideoEpisode,
  effectiveShotChainMode,
  enrichShotsWithSceneLooks,
  mergeParsedShotsWithPrevious,
  insertKeyframeAfter,
  insertKeyframeBefore,
  invalidateSegmentAsset,
  resolveScriptText,
  longVideoHasPersistableContent,
  PORTRAIT_NEGATIVE_PROMPT_ZH,
  PORTRAIT_NEGATIVE_PROMPT_EN,
  sceneReferencePixels,
  SCENE_ENV_NEGATIVE_ZH,
  SCENE_ENV_NEGATIVE_EN,
  keyframeGenerationPrompt,
  keyframePromptContextForShot,
  KEYFRAME_CAST_NEGATIVE_ZH,
  KEYFRAME_CAST_NEGATIVE_EN,
  charactersMissingIdentityFront,
  identityFrontAssetId,
  patchIdentitySheetPack,
  lookWardrobeRefId,
  looksMissingPortrait,
  looksMissingSceneReference,
  normalizeCharacterLookLabels,
  normalizeCharacterRoster,
  patchIdentityView,
  mergeCharacterRosters,
  mergeSceneRosters,
  mergeKeyframeLoraAdapters,
  resolvePrimaryCastIdentityForShot,
  shotCastMatchText,
  shotSceneText,
  shotKeyframeText,
  shotNeedsKeyframe,
  shotVideoPrompt,
  canGenerateSegmentShot,
  segmentI2vSourceAssetId,
  findFaceAnchorShot,
  groupShotsByBeat,
  planGroupGeneration,
  allPendingAnchorKeyframeIndices,
  allPendingSegmentIndices,
  insertFaceAnchorIntoGroup,
  resplitBeatGroupRule,
  groupHasFaceAnchor,
  syncChapterAnalysisFields,
  syncRosterToCharacterAnchor,
  hydrateCharacterRoster,
  MIN_LONG_VIDEO_KEYFRAMES,
  MAX_SHOT_DURATION_SEC,
  SEGMENT_DURATION_CHOICES,
  nextShotId,
  numFramesForDurationSec,
  episodeStateForServer,
  removeKeyframeAt,
  removeKeyframeNeedsConfirm,
  shotDurationSec,
  buildKeyframeGroundingMetadata,
  resolveSceneForShot,
  invalidateShotArtifactsOnBindingChange,
  invalidateStructuredShotForReview,
  markShotStalePreservingTakes,
  pushShotTake,
} from '@/utils/longVideoEpisode';
import {
  bindEpisodeLookReferences,
} from '@/utils/longVideoTaskCenter';
import {
  assertProviderSupports,
  capReferenceAssetIds,
  chainModeToCapabilityMode,
  validateReferenceRequirement,
} from '@/utils/generationCapabilities';
import {
  isScriptParseError,
  mergeQualityIssues,
  type ScriptParseQualityIssue,
} from '@/utils/scriptParseError';
import {
  chapterAnalysisFromPipeline,
  rerunClearsBlueprintApproval,
} from '@/utils/scriptPipeline';
import { continuityBridgeForParse } from '@/utils/longVideoTimeline';
import { buildLongVideoWorkflow } from '@/utils/longVideoWorkflow';
import {
  defaultSeriesState,
  effectiveEpisodeRoster,
} from '@/utils/longVideoSeries';
import {
  clearEpisodeLooksForSeriesRef,
  materializeEpisodeCast,
  persistEpisodeCastEdits,
  promoteCastCharacterToSeries,
  promoteCastLookToSeries,
  type EffectiveEpisodeCharacter,
} from '@/utils/longVideoEpisodeCast';
import {
  clearEpisodeLooksForSeriesSceneRef,
  materializeEpisodeScenes,
  persistEpisodeSceneEdits,
  promoteSceneLookToSeries,
  promoteSceneToSeries,
  type EffectiveEpisodeScene,
} from '@/utils/longVideoEpisodeScenes';
import {
  episodeOwnedProps,
  promotePropToSeries,
  resolveEffectiveProps,
} from '@/utils/longVideoEpisodeProps';
import {
  attachParseRosterToEpisode,
  remapShotsThroughCharacterLinks,
} from '@/utils/longVideoEpisodeAttach';
import { buildSeriesRosterForParse } from '@/utils/longVideoParseRoster';
import { DQ_STORAGE, setItem } from '@/utils/storage';
import '@/styles/long-video.css';

const props = defineProps<{
  embedded?: boolean;
  episodeId?: string;
  /** When embedded under SeriesView, keep episode cast in sync with episode roster edits. */
  seriesDetail?: LongVideoSeriesDetail | null;
}>();

const embedded = computed(() => Boolean(props.embedded));
const embeddedEpisodeId = computed(() => String(props.episodeId || route.params.episodeId || ''));
const route = useRoute();
const router = useRouter();
const runConfirmation = useRunConfirmationStore();
const reparseOpen = ref(false);
const reparseBusy = ref(false);
const reparseError = ref('');
const registryStore = useRegistryStore();
const systemInfo = inject<Ref<SystemInfo>>('systemInfo', ref({} as SystemInfo));
const refreshWorkspaceNav = inject<() => void>('lvRefreshWorkspaceNav', () => undefined);
const longVideoEpisode = useLongVideoEpisode();
const {
  profile,
  modelLabel,
  modelParameters,
  resolutionOptionsForModel,
  pickOutputSizeForModel,
  loadRegistry,
} = useLongVideoRegistry();
const {
  scriptParseProcess,
  isChapterAnalyzing,
  isStoryboardGenerating,
} = useComposerLlm();
const pipelineApproving = ref(false);
const pipelineRepairing = ref(false);
const pipelineApplyingRepair = ref(false);
const briefPanelRef = ref<{
  setRepairPreview?: (patches: import('@/types').ScriptRepairPatch[], pipe: import('@/types').ScriptPipeline) => void;
  discardRepairPreview?: () => void;
} | null>(null);
const pendingRepairPipeline = ref<import('@/types').ScriptPipeline | null>(null);
const { locale: uiLocale } = useI18n();
const { galleryItems, loadGallery } = useStudioGallery('image', { defaultGroupMode: false });

const generating = ref(false);
const assembleError = ref('');
const savingEpisode = ref(false);
const keyframeGeneratingIndex = ref<number | null>(null);
const segmentGeneratingIndices = ref<Set<number>>(new Set());
const visualPolishing = ref(false);
const motionPolishing = ref(false);
const showKeyframePicker = ref(false);
const keyframePickIndex = ref<number | null>(null);
const showAssetPicker = ref(false);
const assetPickerMode = ref<'reference' | 'control' | 'inpaint_source' | 'inpaint_mask'>('reference');
const composeMode = ref('text2img');
const referenceImage = ref<{ previewUrl: string; path: string; assetId?: string } | null>(null);
const activeSeriesDetail = ref<LongVideoSeriesDetail | null>(null);
let seriesPersistTimer: ReturnType<typeof setTimeout> | null = null;
const portraitGeneratingKey = ref<string | null>(null);
const visionBackfillKey = ref<string | null>(null);
const sceneVisionBackfillKey = ref<string | null>(null);
const batchPortraitGenerating = ref(false);
const sceneRefGeneratingKey = ref<string | null>(null);
const sceneEnvExpandingKey = ref<string | null>(null);
const batchSceneRefGenerating = ref(false);
const batchGroupGenerating = ref(false);
const failedGenerationRuns = ref<Array<{ index: number; kind: 'keyframe' | 'segment' }>>([]);
const castBatchFailures = ref<Array<{ kind: 'front' | 'look'; ci: number; li?: number }>>([]);
const sceneBatchFailures = ref<Array<{ si: number; li: number }>>([]);
const galleryPickMode = ref<'keyframe' | 'portrait' | 'scene_ref' | 'identity' | 'prop_ref'>('keyframe');
const galleryPickPropId = ref('');
const propGeneratingKey = ref<string | null>(null);
const effectiveProps = computed((): LongVideoProp[] => {
  const registry: LongVideoProp[] = (activeScriptPipeline.value?.entity_registry?.props ?? []).map((row) => ({
    id: row.prop_id || row.element_id, name: row.name, description: row.description,
    category: row.category, scene_ids: row.scene_ids,
    reference_asset_id: row.reference_asset_id, holder_character_id: row.holder_character_id, scope: 'episode',
  } as LongVideoProp));
  return resolveEffectiveProps(
    registry,
    episode.value?.props,
    matchedSeriesState.value?.props,
  );
});
/** Episode-owned props shown on the props tab; promoted ones live on the episode. */
const episodeProps = computed(() => episodeOwnedProps(effectiveProps.value));
// Which sets each prop actually appears in, derived from the approved shot list;
// a carried prop (sword, token) may span several scenes or none of them.
const propSceneLabels = computed((): Record<string, string[]> => {
  const names = new Map(effectiveScenes.value.map((scene) => [scene.id, scene.name.trim() || scene.id]));
  const sceneLocation = new Map<string, string>();
  for (const [sceneId, artifact] of Object.entries(activeScriptPipeline.value?.scene_artifacts ?? {})) {
    const locationId = artifact?.breakdown?.location_id;
    if (locationId) sceneLocation.set(sceneId, locationId);
  }
  const out: Record<string, string[]> = {};
  for (const prop of effectiveProps.value) {
    const labels = (prop.scene_ids ?? []).map((sceneId) => {
      const locationId = sceneLocation.get(sceneId);
      return (locationId && names.get(locationId)) || names.get(sceneId) || sceneId;
    }).filter(Boolean);
    if (labels.length) out[prop.id] = [...new Set(labels)];
  }
  return out;
});
function onUpdateProps(next: LongVideoProp[]) {
  const lv = episode.value;
  if (!lv) return;
  // Episode-owned props are edited on the episode page; the episode tab only
  // owns episode props, so promoting never silently rewrites the series copy.
  longVideoEpisode.patchEpisode({ props: episodeOwnedProps(next) });
}
async function onPromotePropToSeries(propId: string) {
  const lv = episode.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !lv.episode_id || !detail || detail.id !== lv.series_id) {
    toast.warning($tt('video.longVideoPropPromoteNeedSeries'));
    return;
  }
  if (!propId) return;
  const prop = effectiveProps.value.find((item) => item.id === propId);
  if (!prop || prop.scope === 'series') return;
  try {
    if (!(await persistActiveSeries())) throw new Error('Failed to save current series edits');
    const saved = await api.longVideo.promoteEpisodeEntity(lv.episode_id, {
      kind: 'prop', entity_id: propId, entity: prop,
    });
    activeSeriesDetail.value = saved.series;
    longVideoEpisode.patchEpisode({
      props: (lv.props ?? []).filter((item) => item.id !== propId),
    });
    toast.success($tt('video.longVideoPropPromoteOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}
function onPickPropRef(propId: string) {
  galleryPickPropId.value = propId;
  galleryPickMode.value = 'prop_ref';
  showKeyframePicker.value = true;
}
const galleryPickIdentity = ref<{ ci: number; angle: CharacterIdentityAngle } | null>(null);
const galleryPickPortrait = ref<{ ci: number; li: number } | null>(null);
const galleryPickSceneRef = ref<{ si: number; li: number } | null>(null);
const consistencyWarnings = ref<Record<number, string>>({});
const consistencyChecking = ref(false);
const scriptParseError = ref('');
/** The episode's last blueprint job, kept while it is a failed one. */
const failedRun = ref<{ id: string; error: string } | null>(null);

async function refreshFailedRun() {
  const episodeId = episode.value?.episode_id;
  if (!episodeId) {
    failedRun.value = null;
    return;
  }
  const { jobs } = await api.jobs.list({ episode_id: episodeId, kind: 'parse', limit: 1 });
  if (episodeId !== episode.value?.episode_id) return;
  const last = jobs[0];
  failedRun.value = last?.status === 'failed' ? { id: last.id, error: last.error ?? '' } : null;
}
const scriptParseProgressPhase = ref('');
const scriptParseProgressMessage = ref('');
const beatRegeneratingIndex = ref<number | null>(null);
const isScriptExpanding = ref(false);
/** Episode cast/scene page always edits episode variants; series masters change via promote. */

const episode = computed(() => longVideoEpisode.episode.value);
const shots = computed(() => episode.value?.shots ?? []);
const selection = computed(() => episode.value?.selection ?? null);
const editorTab = computed((): LongVideoEditorTab =>
  episode.value?.editor_tab && !['settings', 'artifacts'].includes(episode.value.editor_tab) ? episode.value.editor_tab : 'script',
);

const matchedSeriesState = computed((): LongVideoSeriesState | null => {
  const lv = episode.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !lv.episode_id || !detail || detail.id !== lv.series_id) return null;
  return detail.state ?? null;
});

const effectiveRoster = computed(() => {
  const lv = episode.value;
  if (!lv) return { characters: [] as LongVideoCharacter[], scenes: [] as LongVideoScene[] };
  return effectiveEpisodeRoster(lv, matchedSeriesState.value);
});

const effectiveCharacters = computed((): EffectiveEpisodeCharacter[] => {
  const lv = episode.value;
  if (!lv) return [];
  if (lv.series_id && matchedSeriesState.value) {
    return materializeEpisodeCast(
      lv.cast,
      lv.characters,
      matchedSeriesState.value.characters ?? [],
    );
  }
  return normalizeCharacterRoster(lv.characters ?? []).map((ch) => ({
    ...ch,
    source: 'episode' as const,
    series_look_ids: [] as string[],
  }));
});
const effectiveScenes = computed((): EffectiveEpisodeScene[] => {
  const lv = episode.value;
  if (!lv) return [];
  if (lv.series_id && matchedSeriesState.value) {
    return materializeEpisodeScenes(
      lv.scene_cast,
      lv.scenes,
      matchedSeriesState.value.scenes ?? [],
    );
  }
  return (lv.scenes ?? []).map((sc) => ({
    ...sc,
    source: 'episode' as const,
    series_look_ids: [] as string[],
  }));
});

const effectiveStyleAnchor = computed(() => {
  const lv = episode.value;
  if (!lv) return '';
  if (matchedSeriesState.value) {
    return matchedSeriesState.value.style_anchor ?? lv.style_anchor ?? '';
  }
  return lv.style_anchor ?? '';
});

const workspaceSnapshot = computed(() => {
  const lv = episode.value;
  if (!lv) return null;
  return buildWorkspaceSnapshot(lv, matchedSeriesState.value);
});

const productionBlockerCodes = computed(() => {
  const lv = episode.value;
  if (!lv) return [];
  const roster = effectiveEpisodeRoster(lv, matchedSeriesState.value);
  return productionBlockers(episodeWithEffectiveRoster(lv), roster);
});

const productionBlockerLabels = computed(() =>
  productionBlockerCodes.value.map((c) => {
    const key = PRODUCTION_BLOCKER_LABEL_KEYS[c];
    const t = $tt(key);
    return t !== key ? t : c;
  }),
);

const assembleBlocked = computed(() => productionBlockerCodes.value.length > 0);

const deliveryChecklist = computed(() => {
  const lv = episode.value;
  if (!lv) return { ready: false, items: [] as ReturnType<typeof episodeDeliveryChecklist>['items'] };
  const roster = effectiveEpisodeRoster(lv, matchedSeriesState.value);
  return episodeDeliveryChecklist(episodeWithEffectiveRoster(lv), roster);
});

const deliveryChecklistItems = computed(() => deliveryChecklist.value.items);
const deliveryChecklistReady = computed(() => deliveryChecklist.value.ready);

type EpisodeDeliveryStatus = NonNullable<import('@/utils/longVideoWorkflow').LongVideoWorkflowInput['delivery']>;
const episodeDeliveryStatus = ref<EpisodeDeliveryStatus | null>(null);
const deliveryStepDone = computed(() => workflowStage('delivery').status === 'ready');

function onDeliveryStatusChange(status: EpisodeDeliveryStatus) {
  episodeDeliveryStatus.value = status;
}

function onRestoreCharacterFromSeries(characterId?: string) {
  const lv = episode.value;
  if (!lv?.series_id || !characterId) return;
  longVideoEpisode.patchEpisode({
    cast: clearEpisodeLooksForSeriesRef(lv.cast, characterId),
  });
}

function onRestoreSceneFromSeries(sceneId?: string) {
  const lv = episode.value;
  if (!lv?.series_id || !sceneId) return;
  longVideoEpisode.patchEpisode({
    scene_cast: clearEpisodeLooksForSeriesSceneRef(lv.scene_cast, sceneId),
  });
}

async function onPromoteCharacterToSeries(characterId: string) {
  const lv = episode.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !lv.episode_id || !detail || detail.id !== lv.series_id || !characterId) return;
  const effective = effectiveCharacters.value.find((c) => c.id === characterId);
  if (!effective || effective.source !== 'episode') return;
  try {
    const result = promoteCastCharacterToSeries(
      detail.state,
      effective,
      lv.cast,
      lv.characters,
    );
    if (!(await persistActiveSeries())) throw new Error('Failed to save current series edits');
    const saved = await api.longVideo.promoteEpisodeEntity(lv.episode_id, {
      kind: 'character', entity_id: characterId, entity: effective,
    });
    activeSeriesDetail.value = saved.series;
    longVideoEpisode.patchEpisode({
      cast: result.cast,
      characters: result.characters,
    });
    toast.success($tt('video.longVideoPromoteEntityToSeriesOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onPromoteCharacterLookToSeries(characterId: string, lookId: string) {
  const lv = episode.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !lv.episode_id || !detail || detail.id !== lv.series_id || !characterId || !lookId) return;
  const effective = effectiveCharacters.value.find((c) => c.id === characterId);
  const look = effective?.looks.find((lk) => lk.id === lookId);
  if (!effective || effective.source !== 'series' || !look || effective.series_look_ids.includes(lookId)) {
    toast.warning($tt('video.longVideoPromoteLookNeedCharacter'));
    return;
  }
  try {
    const result = promoteCastLookToSeries(detail.state, characterId, look, lv.cast);
    if (!(await persistActiveSeries())) throw new Error('Failed to save current series edits');
    const saved = await api.longVideo.promoteEpisodeEntity(lv.episode_id, {
      kind: 'character', entity_id: characterId, entity: effective, look_id: lookId, look,
    });
    activeSeriesDetail.value = saved.series;
    longVideoEpisode.patchEpisode({ cast: result.cast });
    toast.success($tt('video.longVideoPromoteLookToSeriesOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onPromoteSceneToSeries(sceneId: string) {
  const lv = episode.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !lv.episode_id || !detail || detail.id !== lv.series_id || !sceneId) return;
  const effective = effectiveScenes.value.find((s) => s.id === sceneId);
  if (!effective || effective.source !== 'episode') return;
  try {
    const result = promoteSceneToSeries(
      detail.state,
      effective,
      lv.scene_cast,
      lv.scenes,
    );
    if (!(await persistActiveSeries())) throw new Error('Failed to save current series edits');
    const saved = await api.longVideo.promoteEpisodeEntity(lv.episode_id, {
      kind: 'scene', entity_id: sceneId, entity: effective,
    });
    activeSeriesDetail.value = saved.series;
    longVideoEpisode.patchEpisode({
      scene_cast: result.scene_cast,
      scenes: result.scenes,
    });
    toast.success($tt('video.longVideoPromoteEntityToSeriesOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onPromoteSceneLookToSeries(sceneId: string, lookId: string) {
  const lv = episode.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !lv.episode_id || !detail || detail.id !== lv.series_id || !sceneId || !lookId) return;
  const effective = effectiveScenes.value.find((s) => s.id === sceneId);
  const look = effective?.looks.find((lk) => lk.id === lookId);
  if (!effective || effective.source !== 'series' || !look || effective.series_look_ids.includes(lookId)) {
    toast.warning($tt('video.longVideoPromoteLookNeedScene'));
    return;
  }
  try {
    const result = promoteSceneLookToSeries(detail.state, sceneId, look, lv.scene_cast);
    if (!(await persistActiveSeries())) throw new Error('Failed to save current series edits');
    const saved = await api.longVideo.promoteEpisodeEntity(lv.episode_id, {
      kind: 'scene', entity_id: sceneId, entity: effective, look_id: lookId, look,
    });
    activeSeriesDetail.value = saved.series;
    longVideoEpisode.patchEpisode({ scene_cast: result.scene_cast });
    toast.success($tt('video.longVideoPromoteLookToSeriesOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

function episodeWithEffectiveRoster(lv: LongVideoEpisodeState): LongVideoEpisodeState {
  const snap = workspaceSnapshot.value;
  if (snap) {
    return {
      ...lv,
      characters: snap.characters,
      scenes: snap.scenes,
      style_anchor: snap.style_anchor,
    };
  }
  const roster = effectiveEpisodeRoster(lv, matchedSeriesState.value);
  return {
    ...lv,
    characters: roster.characters,
    scenes: roster.scenes,
    style_anchor: matchedSeriesState.value?.style_anchor ?? lv.style_anchor,
  };
}

function keyframeContextForShot(shot: LongVideoShotState) {
  const lv = episode.value;
  const snap = workspaceSnapshot.value;
  const base = {
    character_anchor: lv?.character_anchor ?? '',
    characters: snap?.characters ?? lv?.characters ?? [],
    scenes: snap?.scenes ?? lv?.scenes ?? [],
    props: effectiveProps.value,
    style_anchor: snap?.style_anchor ?? effectiveStyleAnchor.value,
  };
  return keyframePromptContextForShot(shot, base);
}

function isStillActiveEpisode(episodeId: string | undefined): boolean {
  return Boolean(episodeId) && episode.value?.episode_id === episodeId;
}

function openScriptReviewTaskCenter() {
  const seriesId = episode.value?.series_id;
  const episodeId = episode.value?.episode_id;
  if (!seriesId) {
    openGlobalTaskQueue();
    return;
  }
  void router.push({
    name: 'long_video_series',
    params: { seriesId },
    query: { tab: 'tasks', episode: episodeId },
  });
}

function withEpisodeMetadata(meta: Record<string, unknown> = {}): Record<string, unknown> {
  const pid = episode.value?.episode_id;
  if (!pid) return meta;
  const sid = episode.value?.series_id;
  return {
    ...meta,
    group_id: pid,
    long_video_episode_id: pid,
    long_video_episode_title: episode.value?.title ?? '',
    ...(sid ? { long_video_series_id: sid } : {}),
  };
}

/** Best-effort save so generated assets get a gallery group via episode_id,
 *  and so parse/preview always run against the latest editor script. */
async function ensureEpisodeSavedForGeneration(): Promise<void> {
  const lv = episode.value;
  if (!lv) return;
  if (!lv.episode_id && !longVideoHasPersistableContent(lv)) return;
  await persistEpisodeToServer({ silent: true });
}

const scriptText = computed(() => {
  const lv = episode.value;
  return lv ? resolveScriptText(lv) : '';
});

const episodeSynopsis = computed(() => {
  const lv = episode.value;
  if (!lv) return '';
  return lv.chapter_analysis?.synopsis?.trim() || '';
});

const activeScriptPipeline = computed(() => {
  const lv = episode.value;
  return lv?.script_pipeline ?? null;
});

/** Single human approval: the backend completes the workflow only on blueprint approval. */
const blueprintApproved = computed(() => activeScriptPipeline.value?.workflow?.status === 'completed');

const longVideoWorkflow = computed(() => buildLongVideoWorkflow({
  episode: episode.value,
  characters: effectiveCharacters.value,
  scenes: effectiveScenes.value,
  productionBlockerCount: productionBlockerCodes.value.length,
  mediaGroups: omniMediaBoards.value,
  delivery: episodeDeliveryStatus.value ?? undefined,
  running: {
    script: pipelineBusy(),
    cast: batchPortraitGenerating.value || portraitGeneratingKey.value != null,
    scenes: batchSceneRefGenerating.value || sceneRefGeneratingKey.value != null,
    storyboard: batchGroupGenerating.value || keyframeGeneratingIndex.value != null || segmentGeneratingIndices.value.size > 0,
    delivery: generating.value,
  },
}));

function workflowStage(id: import('@/types').LongVideoEditorTab) {
  return longVideoWorkflow.value.stages.find((stage) => stage.id === id)!;
}

const scriptStepDone = computed(() => {
  const lv = episode.value;
  if (!lv) return false;
  return Boolean(activeScriptPipeline.value && blueprintApproved.value);
});

const castStepDone = computed(() => workflowStage('cast').status === 'ready');

const scenesStepDone = computed(() => workflowStage('scenes').status === 'ready');

const storyboardStepDone = computed(() => workflowStage('storyboard').status === 'ready');

/** Soft gate: blueprint not approved — blocks cast/scenes/storyboard tabs, not a parse failure. */
const awaitingBlueprintGate = computed(
  () => Boolean(activeScriptPipeline.value && !blueprintApproved.value),
);

/** Hard block shown as error alert (failed parse / critical quality / audit blockers). */
const scriptParseHardBlocked = computed(() => {
  const analysis = episode.value?.chapter_analysis;
  if (analysis?.parse_blocked) return true;
  return (analysis?.quality_issues ?? []).some((i) => i.severity === 'critical');
});

const scriptParseHardBlockedReason = computed(() => {
  const analysis = episode.value?.chapter_analysis;
  return analysis?.parse_blocked_reason?.trim()
    || (analysis?.quality_issues ?? []).find((i) => i.severity === 'critical')?.message
    || '';
});

const storyboardTabBlocked = computed(() => awaitingBlueprintGate.value || scriptParseHardBlocked.value);

const storyboardTabBlockedReason = computed(() => {
  if (awaitingBlueprintGate.value) return $tt('video.longVideoPipeNeedBlueprint');
  return scriptParseHardBlockedReason.value;
});

const effectiveScriptParseLlmModel = computed(() => matchedSeriesState.value?.script_parse_llm_model ?? '');
const defaultKeyframeModel = computed(() => matchedSeriesState.value?.keyframe_model ?? profile.value?.keyframe_models[0] ?? 'z-image-turbo');
const defaultSegmentModel = computed(() => matchedSeriesState.value?.segment_video_model ?? profile.value?.segment_models[0] ?? 'wan-2.2-i2v-14b');
const segmentDurationOptions = [...SEGMENT_DURATION_CHOICES];
// Declared before every computed that reads it: an immediate watcher evaluates
// omniVideoModelRef during setup, so a later declaration would hit the TDZ and
// abort the whole setup (which also left $tt uninitialized).
const filmProvidersSettings = ref<FilmSettingsPayload | null>(null);

const omniVideoModelRef = computed(() => String(
  matchedSeriesState.value?.segment_video_model
  || filmProvidersSettings.value?.defaults?.video
  || '',
).trim());

const keyframeGenerating = computed(() => keyframeGeneratingIndex.value != null);

const composeModelId = ref('z-image-turbo');
const composeOutputSize = ref(LONG_VIDEO_DEFAULT_OUTPUT_SIZE);
const keyframeCompose = useLongVideoKeyframeCompose(composeModelId, composeOutputSize);
const {
  params: keyframeComposeParams,
  compatibleLoras: keyframeCompatibleLoras,
  compatibleControlNets: keyframeCompatibleControlNets,
  controlImage: keyframeControlImage,
  inpaintSourceImage: keyframeInpaintSourceImage,
  inpaintMaskImage: keyframeInpaintMaskImage,
  currentModelConfig: keyframeModelConfig,
  filteredPresets: composeStyles,
  showNegativePrompt: composeShowNegativePrompt,
  resetToDefaults: resetKeyframeComposeDefaults,
} = keyframeCompose;

const keyframeModelId = computed(() => matchedSeriesState.value?.keyframe_model ?? defaultKeyframeModel.value);

const controlNetRuntimeAvailable = computed(() =>
  isControlNetHostRuntimeAvailable(
    systemInfo.value?.controlnet_runtime_available,
    [],
    systemInfo.value,
  ),
);

const selectedNodeIndex = computed(() =>
  selection.value?.kind === 'segment' ? selection.value.index : null,
);

const canGenerateKeyframe = computed(() => {
  const idx = selectedNodeIndex.value;
  if (idx == null) return false;
  const shot = shots.value[idx];
  if (!shotNeedsKeyframe(shot)) return false;
  if (!shotKeyframeText(shot)) return false;
  if (composeMode.value === 'img2img' && !referenceImage.value) return false;
  return true;
});

const consistencyWarningForSelection = computed(() => {
  const idx = selectedNodeIndex.value;
  if (idx == null) return null;
  return consistencyWarnings.value[idx] ?? null;
});

function onParseProgress(phase: string, message?: string) {
  scriptParseProgressPhase.value = phase;
  scriptParseProgressMessage.value = message?.trim() || '';
}

function markParseBlocked(reason: string, incomingIssues: ScriptParseQualityIssue[] = []) {
  const lv = episode.value;
  if (!lv) return;
  const prev = lv.chapter_analysis ?? {
    synopsis: '',
    scene_beats: [],
  };
  const structured = incomingIssues.length
    ? incomingIssues
    : [{ code: 'parse_blocked', message: reason, severity: 'critical' as const }];
  const mergedIssues = mergeQualityIssues(prev.quality_issues, structured);
  setEpisodeWithChapterSync({
    ...lv,
    chapter_analysis: {
      ...prev,
      parse_blocked: true,
      parse_blocked_reason: reason,
      quality_issues: mergedIssues,
    },
  });
}

function clearParseBlocked() {
  const lv = episode.value;
  if (!lv?.chapter_analysis?.parse_blocked) return;
  const prev = lv.chapter_analysis;
  setEpisodeWithChapterSync({
    ...lv,
    chapter_analysis: {
      ...prev,
      parse_blocked: false,
      parse_blocked_reason: undefined,
      quality_issues: (prev.quality_issues ?? []).filter(
        (i) => i.severity !== 'critical' && i.code !== 'parse_blocked',
      ),
    },
  });
  scriptParseError.value = '';
}

function onStoryboardTabBlocked() {
  const reason = storyboardTabBlockedReason.value;
  toast.warning(reason || $tt('video.longVideoStoryboardTabBlocked'));
}

function onEditorTabChange(tab: LongVideoEditorTab) {
  if (
    activeScriptPipeline.value
    && !blueprintApproved.value
    && (tab === 'cast' || tab === 'scenes' || tab === 'props' || tab === 'storyboard')
  ) {
    toast.warning($tt('video.longVideoPipeNeedBlueprint'));
    return;
  }
  if (tab === 'storyboard' && storyboardTabBlocked.value) {
    onStoryboardTabBlocked();
    return;
  }
  patchEpisodeField('editor_tab', tab);
}

function portraitKey(ci: number, li: number): string {
  return `${ci}-${li}`;
}

function patchLookWardrobe(
  ci: number,
  li: number,
  patch: {
    wardrobe_ref_asset_id?: string;
    body?: string;
    vision_description?: string;
  },
) {
  const base = normalizeCharacterRoster(effectiveCharacters.value);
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
        if ('wardrobe_ref_asset_id' in patch && patch.wardrobe_ref_asset_id === undefined) {
          delete next.wardrobe_ref_asset_id;
        }
        return next;
      }),
    };
  });
  onUpdateCharacters(characters);
}

function patchCharacterIdentity(
  ci: number,
  angle: CharacterIdentityAngle,
  patch: { asset_id?: string | null; prompt?: string | null; source?: CharacterIdentityView['source'] | null },
) {
  const base = normalizeCharacterRoster(effectiveCharacters.value);
  const ch = base[ci];
  if (!ch) return;
  const next = base.map((c, i) => (i === ci ? patchIdentityView(c, angle, patch) : c));
  onUpdateCharacters(next);
}

function patchCharacterSheet(ci: number, sheetAssetId: string, faceAssetId: string, sheetPrompt: string, views: Parameters<typeof patchIdentitySheetPack>[1]['views']) {
  const base = normalizeCharacterRoster(effectiveCharacters.value);
  if (!base[ci]) return;
  onUpdateCharacters(base.map((c, i) => (i === ci ? patchIdentitySheetPack(c, { sheetAssetId, faceAssetId, sheetPrompt, views }) : c)));
}

function sceneRefKey(si: number, li: number): string {
  return `${si}-${li}`;
}

function patchSceneLookRef(
  si: number,
  li: number,
  patch: { reference_asset_id?: string; body?: string; vision_description?: string },
) {
  const base = effectiveScenes.value;
  if (!base[si]?.looks[li]) return;
  const scenes = base.map((sc, i) => {
    if (i !== si) return sc;
    return {
      ...sc,
      looks: sc.looks.map((lk, j) => {
        if (j !== li) return lk;
        const next = { ...lk, ...patch };
        if ('vision_description' in patch && patch.vision_description === undefined) {
          delete next.vision_description;
        }
        return next;
      }),
    };
  });
  onUpdateScenes(scenes);
}

function onUpdateScenes(scenes: LongVideoScene[]) {
  const lv = episode.value;
  if (!lv) return;
  if (lv.series_id && activeSeriesDetail.value?.id === lv.series_id) {
    const seriesScenes = activeSeriesDetail.value.state.scenes ?? [];
    const persisted = persistEpisodeSceneEdits(scenes, lv.scene_cast, seriesScenes);
    longVideoEpisode.patchEpisode({
      scenes: persisted.scenes,
      scene_cast: persisted.scene_cast,
    });
    return;
  }
  longVideoEpisode.patchEpisode({
    scenes,
    scene_cast: scenes.map((sc) => ({
      scene_id: sc.id,
      source: 'episode' as const,
      default_look_id: sc.default_look_id,
    })),
  });
}

function patchSceneGrounding(
  si: number,
  patch: { grounding_panorama_asset_id?: string; grounding_depth_asset_id?: string },
) {
  const base = effectiveScenes.value;
  if (!base[si]) return;
  const scenes = base.map((sc, i) => (i === si ? { ...sc, ...patch } : sc));
  onUpdateScenes(scenes);
}

/**
 * Mirror a generated scene-look ref onto the series copy. Episode records only
 * persist episode-owned looks, so a series look's new reference would otherwise
 * vanish on the next load. Episode-only scenes are ignored (not in the series).
 */
function persistSeriesSceneLookRef(
  sceneId: string,
  lookId: string,
  patch: {
    reference_asset_id?: string;
    grounding_panorama_asset_id?: string;
    grounding_depth_asset_id?: string;
  },
) {
  const detail = activeSeriesDetail.value;
  if (!detail?.state.scenes?.some((sc) => sc.id === sceneId)) return;
  const scenePatch: Record<string, string> = {};
  if (patch.grounding_panorama_asset_id) {
    scenePatch.grounding_panorama_asset_id = patch.grounding_panorama_asset_id;
  }
  if (patch.grounding_depth_asset_id) {
    scenePatch.grounding_depth_asset_id = patch.grounding_depth_asset_id;
  }
  const scenes = detail.state.scenes.map((sc) => {
    if (sc.id !== sceneId) return sc;
    return {
      ...sc,
      ...scenePatch,
      looks: sc.looks.map((lk) => {
        if (lk.id !== lookId) return lk;
        const next = { ...lk };
        if (patch.reference_asset_id) next.reference_asset_id = patch.reference_asset_id;
        return next;
      }),
    };
  });
  activeSeriesDetail.value = { ...detail, state: { ...detail.state, scenes } };
  scheduleSeriesPersist();
}

async function onExpandSceneEnv(si: number, li: number) {
  const lv = episode.value;
  if (!lv) return;
  const sc = effectiveScenes.value[si];
  const look = sc?.looks[li];
  if (!sc || !look) return;
  const seed = (look.body || '').trim();
  if (!seed) {
    toast.warning($tt('video.longVideoSceneEnvExpandNeedBody'));
    return;
  }
  const key = sceneRefKey(si, li);
  const locale = uiLocale.value.startsWith('zh') ? 'zh' : 'en';
  sceneEnvExpandingKey.value = key;
  try {
    const expanded = (
      await expandSceneEnvironmentViaChat({
        seed: sceneEnvironmentForPrompt(look, locale) || seed,
        locationName: sc.name,
        locationBody: look.body,
        styleAnchor: effectiveStyleAnchor.value,
        mood: lv.chapter_analysis?.mood || activeScriptPipeline.value?.story_map?.mood,
        locale,
        model: effectiveScriptParseLlmModel.value?.trim() || undefined,
      })
    ).trim();
    if (!expanded) throw new Error($tt('video.longVideoSceneEnvExpandEmpty'));
    patchSceneLookRef(si, li, { body: expanded });
    toast.success($tt('video.longVideoSceneEnvExpandDone'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('video.longVideoSceneEnvExpandFailed', { msg }));
  } finally {
    if (sceneEnvExpandingKey.value === key) sceneEnvExpandingKey.value = null;
  }
}

async function onGenerateSceneRef(si: number, li: number): Promise<boolean> {
  const lv = episode.value;
  if (!lv) return false;
  const boundEpisodeId = lv.episode_id;
  const sc = effectiveScenes.value[si];
  const look = sc?.looks[li];
  if (!sc || !look) return false;

  const locale = uiLocale.value.startsWith('zh') ? 'zh' : 'en';
  const master = isSceneMasterLook(sc, look.id);
  const masterRef = sceneMasterRefAssetId(sc);
  if (!master && !masterRef) {
    toast.warning($tt('video.longVideoSceneMasterRequired'));
    return false;
  }
  const facts = scenePromptFacts(sc, look);
  const prompt = master
    ? buildSceneEnvironmentPrompt(sc, look, effectiveStyleAnchor.value, locale, { facts })
    : buildSceneVariantPrompt(sc, look, effectiveStyleAnchor.value, locale);
  const model = keyframeModelId.value;
  const key = sceneRefKey(si, li);
  const modelParameters = (registryStore.registry?.models?.[model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;
  const target = sceneReferencePixels(episodeOutputSize.value);
  const { width, height } = parseSizeValue(imageSizeForTarget(modelParameters, target)) ?? target;

  sceneRefGeneratingKey.value = key;
  try {
    await ensureEpisodeSavedForGeneration();
    const genBody: Record<string, unknown> = {
      model,
      mode: master ? 't2i' : 'i2i',
      prompt,
      negative_prompt: locale === 'zh' ? SCENE_ENV_NEGATIVE_ZH : SCENE_ENV_NEGATIVE_EN,
      size: `${width}x${height}`,
      n: 1,
      steps: keyframeComposeParams.steps,
      guidance: keyframeComposeParams.guidance,
      metadata: withEpisodeMetadata({
        long_video_phase: 'scene_ref',
        scene_id: sc.id,
        scene_look_id: look.id,
        scene_ref_role: master ? 'master' : 'variant',
      }),
      priority: 'normal',
    };
    if (!master && masterRef) {
      genBody.reference_asset_ids = [masterRef];
    }
    appendImageInferenceFields(
      genBody,
      keyframeComposeParams as Record<string, unknown>,
      modelParameters,
    );
    const submitRes = await api.gen.createImageGeneration(genBody);
    const tid = taskIdFromSubmitResponse(submitRes);
    if (!tid) throw new Error('no job id');
    const { assetId } = await waitForImageTask(tid);
    if (!assetId) throw new Error('no asset');
    if (!isStillActiveEpisode(boundEpisodeId)) return false;
    patchSceneLookRef(si, li, { reference_asset_id: assetId });
    if (master) {
      patchSceneGrounding(si, { grounding_panorama_asset_id: assetId });
    }
    // Series-owned scenes live in the series state; the episode only stores
    // episode-scoped looks, so write the generated ref back to the series copy
    // or it would be dropped on reload.
    persistSeriesSceneLookRef(sc.id, look.id, {
      reference_asset_id: assetId,
      grounding_panorama_asset_id: master ? assetId : undefined,
    });
    // The generation is asynchronous: persist the backfilled ref immediately so
    // a reload or tab switch cannot drop it.
    await persistEpisodeToServer({ silent: true });
    if (master) {
      try {
        const depth = await api.longVideo.sceneGroundingDepthFromAsset({
          source_asset_id: assetId,
          width,
          height,
        });
        if (depth.depth_asset_id && isStillActiveEpisode(boundEpisodeId)) {
          patchSceneGrounding(si, {
            grounding_panorama_asset_id: assetId,
            grounding_depth_asset_id: depth.depth_asset_id,
          });
          persistSeriesSceneLookRef(sc.id, look.id, {
            grounding_depth_asset_id: depth.depth_asset_id,
          });
          await persistEpisodeToServer({ silent: true });
        }
      } catch {
        /* depth-pro optional; panorama still usable */
      }
    }
    try {
      await loadGallery(true);
    } catch {
      /* gallery refresh must not fail the generation flow */
    }
    sceneBatchFailures.value = sceneBatchFailures.value.filter((row) => row.si !== si || row.li !== li);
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

async function onGeneratePropRef(propId: string) {
  const prop = effectiveProps.value.find((item) => item.id === propId);
  if (!prop) return;
  const model = String(episode.value?.portrait_model || episode.value?.keyframe_model || defaultKeyframeModel.value || '').trim();
  if (!model) {
    toast.warning($tt('video.selectModel'));
    return;
  }
  const zh = uiLocale.value.startsWith('zh');
  const description = prop.description?.trim() || (zh ? '按剧情需要的关键道具' : 'Story-critical prop');
  const modelParameters = (registryStore.registry?.models?.[model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;
  const { width, height } = parseSizeValue(imageSizeForTarget(modelParameters, PROP_REFERENCE_PIXELS))
    ?? PROP_REFERENCE_PIXELS;
  propGeneratingKey.value = propId;
  try {
    await ensureEpisodeSavedForGeneration();
    const response = await api.gen.createImageGeneration({
      model, mode: 't2i', n: 1, size: `${width}x${height}`,
      prompt: (() => {
        const style = effectiveStyleAnchor.value.trim();
        return zh
          ? `关键道具「${prop.name}」主视图。${description}。单一完整道具，主体居中，结构清楚，中性纯色背景，柔和均匀光线，无人物，无文字，无边框。${style ? `视觉风格：${style}。` : ''}`
          : `Master view of key prop "${prop.name}". ${description}. One complete prop, centered, clear structure, neutral plain background, soft even lighting, no people, text or border.${style ? ` Visual style: ${style}.` : ''}`;
      })(),
      metadata: withEpisodeMetadata({ long_video_phase: 'prop_ref', prop_id: prop.id, prop_ref_role: 'master' }),
      priority: 'normal',
    });
    const taskId = taskIdFromSubmitResponse(response);
    if (!taskId) throw new Error('no job id');
    const { assetId } = await waitForImageTask(taskId);
    if (!assetId) throw new Error('no asset');
    onUpdateProps(episodeProps.value.map((item) => item.id === propId ? { ...item, reference_asset_id: assetId } : item));
    await saveEpisode();
    await loadGallery(true);
    toast.success(zh ? '道具参考图已生成；未出图的道具仍可直接使用文字描述。' : 'Prop reference saved. Text-only props remain supported.');
  } catch (e: unknown) {
    toast.error($tt('studio.genFailed', { msg: e instanceof Error ? e.message : String(e) }));
  } finally {
    propGeneratingKey.value = null;
  }
}

function onPickSceneRefGallery(si: number, li: number) {
  galleryPickMode.value = 'scene_ref';
  galleryPickSceneRef.value = { si, li };
  showKeyframePicker.value = true;
}

function onClearSceneRef(si: number, li: number) {
  patchSceneLookRef(si, li, {
    reference_asset_id: undefined,
    vision_description: undefined,
  });
}

async function onVisionBackfillSceneLook(si: number, li: number) {
  const sc = effectiveScenes.value[si];
  const look = sc?.looks[li];
  const assetId = look?.reference_asset_id;
  if (!sc || !look || !assetId) return;
  const key = sceneRefKey(si, li);
  sceneVisionBackfillKey.value = key;
  const locale = resolveLongVideoLocale(uiLocale.value);
  try {
    const visionInfo = await api.gen.getVisionModelInfo();
    if (!visionInfo.available) {
      toast.warning($tt('video.longVideoSceneVisionUnavailable'));
      return;
    }
    const question = buildSceneVisionBackfillQuestion(sc, look, locale);
    const text = await analyzeReferenceViaChat(assetId, question, { locale });
    if (text) {
      patchSceneLookRef(si, li, { vision_description: text });
      toast.success($tt('video.longVideoSceneVisionBackfillDone'));
    }
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  } finally {
    if (sceneVisionBackfillKey.value === key) sceneVisionBackfillKey.value = null;
  }
}

async function onBatchGenerateSceneRefs() {
  if (!episode.value || batchSceneRefGenerating.value) return;
  const missing = looksMissingSceneReference(effectiveScenes.value);
  if (!missing.length) return;
  batchSceneRefGenerating.value = true;
  const failures: Array<{ si: number; li: number }> = [];
  try {
    for (const { sceneIndex, lookIndex } of missing) {
      if (!(await onGenerateSceneRef(sceneIndex, lookIndex))) failures.push({ si: sceneIndex, li: lookIndex });
    }
  } finally {
    sceneBatchFailures.value = failures;
    batchSceneRefGenerating.value = false;
  }
}

async function onRetryFailedSceneRefs() {
  const pending = [...sceneBatchFailures.value];
  if (!pending.length || batchSceneRefGenerating.value) return;
  batchSceneRefGenerating.value = true;
  const failures: Array<{ si: number; li: number }> = [];
  try {
    for (const row of pending) {
      if (!(await onGenerateSceneRef(row.si, row.li))) failures.push(row);
    }
  } finally {
    sceneBatchFailures.value = failures;
    batchSceneRefGenerating.value = false;
  }
}

function identityGenKey(ci: number, angle: CharacterIdentityAngle): string {
  return `id-${ci}-${angle}`;
}

async function submitCastImageGenTask(opts: {
  key: string;
  model: string;
  prompt: string;
  size: string;
  metadata: Record<string, unknown>;
  referenceAssetIds?: string[];
}): Promise<string> {
  const locale = resolveLongVideoLocale(uiLocale.value);
  const modelParameters = (registryStore.registry?.models?.[opts.model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;
  const genBody: Record<string, unknown> = {
    model: opts.model,
    mode: opts.referenceAssetIds?.length ? 'i2i' : 't2i',
    prompt: opts.prompt,
    negative_prompt: locale === 'zh' ? PORTRAIT_NEGATIVE_PROMPT_ZH : PORTRAIT_NEGATIVE_PROMPT_EN,
    size: opts.size,
    n: 1,
    steps: keyframeComposeParams.steps,
    guidance: keyframeComposeParams.guidance,
    metadata: withEpisodeMetadata(opts.metadata),
    priority: 'normal',
  };
  if (opts.referenceAssetIds?.length) {
    genBody.reference_asset_ids = opts.referenceAssetIds;
  }
  appendImageInferenceFields(
    genBody,
    keyframeComposeParams as Record<string, unknown>,
    modelParameters,
  );
  const submitRes = await api.gen.createImageGeneration(genBody);
  const tid = taskIdFromSubmitResponse(submitRes);
  if (!tid) throw new Error('no job id');
  return tid;
}

/** Await one queued cast task and return its first asset id. */
async function awaitCastImageTask(tid: string, boundEpisodeId: string): Promise<string | null> {
  const taskResult = await waitForImageTask(tid);
  const assetId = taskResult?.assetId;
  if (!assetId) throw new Error('no asset');
  if (!isStillActiveEpisode(boundEpisodeId)) return null;
  return assetId;
}

async function submitCastImageGen(opts: {
  key: string;
  model: string;
  prompt: string;
  size: string;
  metadata: Record<string, unknown>;
  referenceAssetIds?: string[];
  boundEpisodeId: string;
}): Promise<string | null> {
  portraitGeneratingKey.value = opts.key;
  await ensureEpisodeSavedForGeneration();
  const tid = await submitCastImageGenTask(opts);
  return awaitCastImageTask(tid, opts.boundEpisodeId);
}

async function onGenerateIdentityFront(ci: number): Promise<boolean> {
  const lv = episode.value;
  if (!lv) return false;
  const boundEpisodeId = lv.episode_id;
  const chars = normalizeCharacterRoster(effectiveCharacters.value);
  const ch = chars[ci];
  if (!ch) return false;
  const locale = resolveLongVideoLocale(uiLocale.value);
  const prompt = buildIdentitySheetPrompt(ch, effectiveStyleAnchor.value, locale);
  const model = keyframeModelId.value;
  const size = `${IDENTITY_SHEET_PIXELS.width}x${IDENTITY_SHEET_PIXELS.height}`;
  const key = identityGenKey(ci, 'front');
  try {
    const sheetAssetId = await submitCastImageGen({
      key,
      model,
      prompt,
      size,
      metadata: {
        long_video_phase: 'cast_identity',
        cast_character_id: ch.id,
        cast_identity_angle: 'sheet',
      },
      boundEpisodeId: boundEpisodeId ?? '',
    });
    if (!sheetAssetId) return false;
    const pack = await cropIdentitySheet(sheetAssetId);
    patchCharacterSheet(ci, sheetAssetId, pack.faceAssetId, prompt, pack.views);
    await persistEpisodeToServer({ silent: true });
    try {
      await loadGallery(true);
    } catch { /* ignore */ }
    castBatchFailures.value = castBatchFailures.value.filter((row) => row.kind !== 'front' || row.ci !== ci);
    toast.success($tt('video.longVideoIdentityFrontDone'));
    return true;
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.genFailed', { msg }));
    return false;
  } finally {
    if (portraitGeneratingKey.value === key) portraitGeneratingKey.value = null;
  }
}

async function onGenerateIdentityAngle(ci: number, angle: CharacterIdentityAngle) {
  if (angle === 'front') {
    await onGenerateIdentityFront(ci);
    return;
  }
  if (angle === 'three_quarter' || angle === 'profile') return;
  const lv = episode.value;
  if (!lv) return;
  const boundEpisodeId = lv.episode_id;
  const chars = normalizeCharacterRoster(effectiveCharacters.value);
  const ch = chars[ci];
  if (!ch) return;
  const frontId = identityFrontAssetId(ch);
  if (!frontId) {
    toast.warning($tt('video.longVideoIdentityFrontRequired'));
    return;
  }
  const locale = resolveLongVideoLocale(uiLocale.value);
  const prompt = buildIdentityAnglePrompt(ch, angle, effectiveStyleAnchor.value, locale);
  const model = keyframeModelId.value;
  const modelParameters = (registryStore.registry?.models?.[model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;
  const size = imageSizeForTarget(modelParameters, IDENTITY_PANEL_PIXELS);
  const key = identityGenKey(ci, angle);
  try {
    const assetId = await submitCastImageGen({
      key,
      model,
      prompt,
      size,
      metadata: {
        long_video_phase: 'cast_identity',
        cast_character_id: ch.id,
        cast_identity_angle: angle,
      },
      referenceAssetIds: [frontId],
      boundEpisodeId: boundEpisodeId ?? '',
    });
    if (!assetId) return;
    patchCharacterIdentity(ci, angle, { asset_id: assetId, prompt, source: 'generated' });
    await persistEpisodeToServer({ silent: true });
    try {
      await loadGallery(true);
    } catch { /* ignore */ }
    toast.success($tt('video.longVideoIdentityAngleDone'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.genFailed', { msg }));
  } finally {
    if (portraitGeneratingKey.value === key) portraitGeneratingKey.value = null;
  }
}

function onPickIdentityGallery(ci: number, angle: CharacterIdentityAngle) {
  galleryPickMode.value = 'identity';
  galleryPickIdentity.value = { ci, angle };
  showKeyframePicker.value = true;
}

function onClearIdentityView(ci: number, angle: CharacterIdentityAngle) {
  patchCharacterIdentity(ci, angle, { asset_id: null, prompt: null });
}

async function onGenerateWardrobeRef(ci: number, li: number): Promise<boolean> {
  const lv = episode.value;
  if (!lv) return false;
  const boundEpisodeId = lv.episode_id;
  const chars = normalizeCharacterRoster(effectiveCharacters.value);
  const ch = chars[ci];
  const look = ch?.looks[li];
  if (!ch || !look) return false;
  const identityAngleRefs: { angle: CharacterIdentityAngle; id: string }[] = [];
  const frontId = identityFrontAssetId(ch);
  if (frontId) identityAngleRefs.push({ angle: 'front', id: frontId });
  const tqId = ch.identity_sheet?.views.find((v) => v.angle === 'three_quarter')?.asset_id?.trim();
  if (tqId) identityAngleRefs.push({ angle: 'three_quarter', id: tqId });
  const identityRefs = identityAngleRefs.map((r) => r.id);
  if (!identityRefs.length) {
    toast.warning($tt('video.longVideoIdentityFrontRequired'));
    return false;
  }
  const locale = resolveLongVideoLocale(uiLocale.value);
  const prompt = buildWardrobeRefPrompt(
    ch,
    look,
    effectiveStyleAnchor.value,
    locale,
    identityAngleRefs.map((r) => r.angle),
  );
  const model = keyframeModelId.value;
  const modelParameters = (registryStore.registry?.models?.[model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;
  const size = imageSizeForTarget(modelParameters, WARDROBE_REFERENCE_PIXELS);
  const key = portraitKey(ci, li);
  try {
    const assetId = await submitCastImageGen({
      key,
      model,
      prompt,
      size,
      metadata: {
        long_video_phase: 'cast_wardrobe',
        cast_character_id: ch.id,
        cast_look_id: look.id,
      },
      referenceAssetIds: identityRefs,
      boundEpisodeId: boundEpisodeId ?? '',
    });
    if (!assetId) return false;
    patchLookWardrobe(ci, li, { wardrobe_ref_asset_id: assetId });
    await persistEpisodeToServer({ silent: true });
    try {
      await loadGallery(true);
    } catch { /* ignore */ }
    castBatchFailures.value = castBatchFailures.value.filter((row) => row.kind !== 'look' || row.ci !== ci || row.li !== li);
    toast.success($tt('video.longVideoWardrobeRefDone'));
    return true;
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.genFailed', { msg }));
    return false;
  } finally {
    if (portraitGeneratingKey.value === key) portraitGeneratingKey.value = null;
  }
}

function onPickWardrobeGallery(ci: number, li: number) {
  galleryPickMode.value = 'portrait';
  galleryPickPortrait.value = { ci, li };
  showKeyframePicker.value = true;
}

function onClearWardrobeRef(ci: number, li: number) {
  patchLookWardrobe(ci, li, {
    wardrobe_ref_asset_id: undefined,
    vision_description: undefined,
  });
}

async function onVisionBackfillLook(ci: number, li: number) {
  const chars = normalizeCharacterRoster(effectiveCharacters.value);
  const ch = chars[ci];
  const look = ch?.looks[li];
  const assetId = lookWardrobeRefId(look);
  if (!ch || !look || !assetId) return;
  const key = portraitKey(ci, li);
  visionBackfillKey.value = key;
  const locale = resolveLongVideoLocale(uiLocale.value);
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
    const question = buildCastVisionBackfillQuestion(ch, otherNames, locale);
    const text = await analyzeReferenceViaChat(assetId, question, { locale });
    if (text) {
      patchLookWardrobe(ci, li, { vision_description: text });
      toast.success($tt('video.longVideoCastVisionBackfillDone'));
    }
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  } finally {
    if (visionBackfillKey.value === key) visionBackfillKey.value = null;
  }
}

async function onBatchGenerateWardrobeRefs() {
  if (!episode.value || batchPortraitGenerating.value) return;
  const boundEpisodeId = episode.value.episode_id ?? '';
  const chars = normalizeCharacterRoster(effectiveCharacters.value);
  const missingFront = charactersMissingIdentityFront(chars);
  const missing = looksMissingPortrait(chars);
  if (!missing.length && !missingFront.length) return;
  const model = keyframeModelId.value;
  if (!model) {
    toast.warning($tt('video.selectModel'));
    return;
  }
  const locale = resolveLongVideoLocale(uiLocale.value);
  const modelParameters = (registryStore.registry?.models?.[model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;
  const sheetSize = `${IDENTITY_SHEET_PIXELS.width}x${IDENTITY_SHEET_PIXELS.height}`;
  const wardrobeSize = imageSizeForTarget(modelParameters, WARDROBE_REFERENCE_PIXELS);
  const failures: Array<{ kind: 'front' | 'look'; ci: number; li?: number }> = [];
  batchPortraitGenerating.value = true;
  try {
    await ensureEpisodeSavedForGeneration();

    // Queue every missing identity front in one pass. Make's scheduler owns the
    // run order; this client only awaits completion and backfills the result.
    const frontJobs: Array<{ ci: number; tid: string; prompt: string }> = [];
    for (const ci of missingFront) {
      const ch = chars[ci];
      if (!ch) continue;
      const prompt = buildIdentitySheetPrompt(ch, effectiveStyleAnchor.value, locale);
      portraitGeneratingKey.value = identityGenKey(ci, 'front');
      try {
        const tid = await submitCastImageGenTask({
          key: identityGenKey(ci, 'front'),
          model,
          prompt,
          size: sheetSize,
          metadata: {
            long_video_phase: 'cast_identity',
            cast_character_id: ch.id,
            cast_identity_angle: 'sheet',
          },
        });
        frontJobs.push({ ci, tid, prompt });
      } catch (e: unknown) {
        failures.push({ kind: 'front', ci });
        toast.error($tt('studio.genFailed', { msg: e instanceof Error ? e.message : String(e) }));
      }
    }
    for (const job of frontJobs) {
      try {
        const sheetAssetId = await awaitCastImageTask(job.tid, boundEpisodeId);
        if (!sheetAssetId) throw new Error('no sheet asset');
        const pack = await cropIdentitySheet(sheetAssetId);
        patchCharacterSheet(job.ci, sheetAssetId, pack.faceAssetId, job.prompt, pack.views);
      } catch {
        failures.push({ kind: 'front', ci: job.ci });
      }
    }
    if (frontJobs.some((job) => !failures.some((f) => f.kind === 'front' && f.ci === job.ci))) {
      await persistEpisodeToServer({ silent: true });
    }

    // Wardrobe refs condition on the freshly backfilled identity fronts. The
    // sheet pack invalidates old wardrobe refs, so recompute what is missing.
    const latest = normalizeCharacterRoster(effectiveCharacters.value);
    const lookJobs: Array<{ ci: number; li: number; tid: string }> = [];
    for (const { characterIndex: ci, lookIndex: li } of looksMissingPortrait(latest)) {
      const ch = latest[ci];
      const look = ch?.looks[li];
      if (!ch || !look) continue;
      const identityRefs: { angle: CharacterIdentityAngle; id: string }[] = [];
      const frontId = identityFrontAssetId(ch);
      if (frontId) identityRefs.push({ angle: 'front', id: frontId });
      const tqId = ch.identity_sheet?.views.find((v) => v.angle === 'three_quarter')?.asset_id?.trim();
      if (tqId) identityRefs.push({ angle: 'three_quarter', id: tqId });
      if (!identityRefs.length) {
        failures.push({ kind: 'look', ci, li });
        continue;
      }
      const prompt = buildWardrobeRefPrompt(
        ch,
        look,
        effectiveStyleAnchor.value,
        locale,
        identityRefs.map((r) => r.angle),
      );
      portraitGeneratingKey.value = portraitKey(ci, li);
      try {
        const tid = await submitCastImageGenTask({
          key: portraitKey(ci, li),
          model,
          prompt,
          size: wardrobeSize,
          metadata: {
            long_video_phase: 'cast_wardrobe',
            cast_character_id: ch.id,
            cast_look_id: look.id,
          },
          referenceAssetIds: identityRefs.map((r) => r.id),
        });
        lookJobs.push({ ci, li, tid });
      } catch (e: unknown) {
        failures.push({ kind: 'look', ci, li });
        toast.error($tt('studio.genFailed', { msg: e instanceof Error ? e.message : String(e) }));
      }
    }
    for (const job of lookJobs) {
      try {
        const assetId = await awaitCastImageTask(job.tid, boundEpisodeId);
        if (assetId) patchLookWardrobe(job.ci, job.li, { wardrobe_ref_asset_id: assetId });
      } catch {
        failures.push({ kind: 'look', ci: job.ci, li: job.li });
      }
    }
    if (lookJobs.length) await persistEpisodeToServer({ silent: true });
  } finally {
    castBatchFailures.value = failures;
    batchPortraitGenerating.value = false;
    portraitGeneratingKey.value = null;
    try {
      await loadGallery(true);
    } catch {
      /* gallery refresh must not fail the batch */
    }
  }
}

async function onRetryFailedCastRefs() {
  const pending = [...castBatchFailures.value];
  if (!pending.length || batchPortraitGenerating.value) return;
  batchPortraitGenerating.value = true;
  const failures: Array<{ kind: 'front' | 'look'; ci: number; li?: number }> = [];
  try {
    for (const row of pending) {
      const success = row.kind === 'front'
        ? await onGenerateIdentityFront(row.ci)
        : await onGenerateWardrobeRef(row.ci, row.li!);
      if (!success) failures.push(row);
    }
  } finally {
    castBatchFailures.value = failures;
    batchPortraitGenerating.value = false;
  }
}

async function onCheckConsistency(index: number) {
  const lv = episode.value;
  const shot = lv?.shots[index];
  if (!lv || !shot?.keyframe_asset_id) return;
  const scene = shotCastMatchText(shot);
  const portrait = resolvePrimaryCastIdentityForShot(
    effectiveCharacters.value,
    shot.cast_looks ?? [],
    scene,
  );
  if (!portrait?.reference_asset_id) return;

  consistencyChecking.value = true;
  try {
    const visionInfo = await api.gen.getVisionModelInfo();
    if (!visionInfo.available) {
      toast.warning($tt('video.longVideoCastVisionUnavailable'));
      return;
    }
    const locale = resolveLongVideoLocale(uiLocale.value);
    const answer = await checkKeyframeConsistencyViaChat(
      portrait.reference_asset_id,
      shot.keyframe_asset_id,
      locale,
    );
    const ok = /一致|consistent/i.test(answer);
    if (ok) {
      const next = { ...consistencyWarnings.value };
      delete next[index];
      consistencyWarnings.value = next;
    } else {
      consistencyWarnings.value = {
        ...consistencyWarnings.value,
        [index]: answer || $tt('video.longVideoConsistencyWarning'),
      };
    }
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  } finally {
    consistencyChecking.value = false;
  }
}

function onGalleryDrawerPick(payload: { path: string }) {
  if (galleryPickMode.value === 'prop_ref' && galleryPickPropId.value) {
    const assetId = assetIdFromGalleryPath(payload.path);
    if (!assetId) {
      toast.warning($tt('canvas.controlImageAssetRequired'));
      return;
    }
    onUpdateProps(episodeProps.value.map((prop) => prop.id === galleryPickPropId.value ? { ...prop, reference_asset_id: assetId } : prop));
    galleryPickPropId.value = '';
    galleryPickMode.value = 'keyframe';
    showKeyframePicker.value = false;
    void saveEpisode();
    return;
  }
  if (galleryPickMode.value === 'identity' && galleryPickIdentity.value) {
    const assetId = assetIdFromGalleryPath(payload.path);
    if (!assetId) {
      toast.warning($tt('canvas.controlImageAssetRequired'));
      return;
    }
    const { ci, angle } = galleryPickIdentity.value;
    patchCharacterIdentity(ci, angle, { asset_id: assetId });
    galleryPickIdentity.value = null;
    galleryPickMode.value = 'keyframe';
    showKeyframePicker.value = false;
    return;
  }
  if (galleryPickMode.value === 'portrait' && galleryPickPortrait.value) {
    const assetId = assetIdFromGalleryPath(payload.path);
    if (!assetId) {
      toast.warning($tt('canvas.controlImageAssetRequired'));
      return;
    }
    const { ci, li } = galleryPickPortrait.value;
    patchLookWardrobe(ci, li, { wardrobe_ref_asset_id: assetId });
    galleryPickPortrait.value = null;
    galleryPickMode.value = 'keyframe';
    showKeyframePicker.value = false;
    return;
  }
  if (galleryPickMode.value === 'scene_ref' && galleryPickSceneRef.value) {
    const assetId = assetIdFromGalleryPath(payload.path);
    if (!assetId) {
      toast.warning($tt('canvas.controlImageAssetRequired'));
      return;
    }
    const { si, li } = galleryPickSceneRef.value;
    patchSceneLookRef(si, li, { reference_asset_id: assetId });
    galleryPickSceneRef.value = null;
    galleryPickMode.value = 'keyframe';
    showKeyframePicker.value = false;
    return;
  }
  onKeyframeAssetPick(payload);
}

function bindReferenceFromShot(shot: LongVideoShotState | undefined) {
  const refId = shot?.reference_asset_id;
  if (refId) {
    referenceImage.value = {
      path: `asset:${refId}`,
      previewUrl: api.gallery.getImageUrl(`asset:${refId}`),
      assetId: refId,
    };
    composeMode.value = 'img2img';
    return;
  }
  referenceImage.value = null;
  if (composeMode.value === 'img2img') composeMode.value = 'text2img';
}

watch(
  () => (selection.value?.kind === 'segment' ? shots.value[selection.value.index] : null),
  (shot) => bindReferenceFromShot(shot ?? undefined),
  { immediate: true },
);

function openAssetPicker(mode: 'reference' | 'control' | 'inpaint_source' | 'inpaint_mask') {
  assetPickerMode.value = mode;
  showAssetPicker.value = true;
}

function assetIdFromPickPath(path: string): string | undefined {
  return path.startsWith('asset:') ? path.slice('asset:'.length) : undefined;
}

function resolveInpaintAssetId(ref: { path: string; assetId?: string } | null): string {
  if (!ref) return '';
  if (ref.assetId) return ref.assetId;
  if (ref.path.startsWith('asset:')) return ref.path.slice('asset:'.length);
  return '';
}

function patchShotReference(index: number, assetId: string | undefined) {
  const lv = episode.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) =>
    i === index ? { ...s, reference_asset_id: assetId } : s,
  );
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function onRemoveReference() {
  referenceImage.value = null;
  composeMode.value = 'text2img';
  const idx = selectedNodeIndex.value;
  if (idx != null) patchShotReference(idx, undefined);
}

function onAssetPickerPick(payload: { path: string; previewUrl: string }) {
  const { path, previewUrl } = payload;
  const assetId = assetIdFromPickPath(path);
  showAssetPicker.value = false;

  if (assetPickerMode.value === 'control') {
    keyframeControlImage.value = { path, previewUrl };
    return;
  }
  if (assetPickerMode.value === 'inpaint_source') {
    if (!path.startsWith('asset:')) {
      toast.warning($tt('canvas.controlImageAssetRequired'));
      return;
    }
    keyframeInpaintSourceImage.value = { path, previewUrl };
    return;
  }
  if (assetPickerMode.value === 'inpaint_mask') {
    if (!path.startsWith('asset:')) {
      toast.warning($tt('canvas.controlImageAssetRequired'));
      return;
    }
    keyframeInpaintMaskImage.value = { path, previewUrl };
    return;
  }

  referenceImage.value = { path, previewUrl, assetId };
  composeMode.value = 'img2img';
  const idx = selectedNodeIndex.value;
  if (idx != null && assetId) patchShotReference(idx, assetId);
}

const episodeTitle = computed(() => episode.value?.title ?? '');
/** Prefer the authored chapter title; the container title is only the episode number. */
const episodeDisplayTitle = computed(
  () => (episode.value?.chapter_title ?? '').trim() || episodeTitle.value,
);

function effectiveTargetDurationSec(lv: LongVideoEpisodeState): number {
  if (!lv.shots.length) return lv.target_duration_sec ?? 60;
  const total = lv.shots.reduce((sum, s) => sum + shotDurationSec(s), 0);
  return Math.max(lv.target_duration_sec ?? 60, total);
}

const segmentModelId = computed(() =>
  matchedSeriesState.value?.segment_video_model
  || omniVideoModelRef.value
  || defaultSegmentModel.value,
);

const segmentModelLabel = computed(() => modelLabel(segmentModelId.value));

const segmentCompose = useLongVideoSegmentCompose(segmentModelId);
const {
  params: segmentComposeParams,
  compatibleLoras: segmentCompatibleLoras,
  paramSchema: segmentParamSchema,
  showNegativePrompt: segmentShowNegativePrompt,
  showSeedField: segmentShowSeedField,
  showLora: segmentShowLora,
  resetToDefaults: resetSegmentComposeDefaults,
} = segmentCompose;

const segmentResolutionOptions = computed(() => resolutionOptionsForModel(segmentModelId.value));

/** Resolution is episode-scoped; episode inherits series output_size. */
const episodeOutputSize = computed(() => {
  const seriesSize = matchedSeriesState.value?.output_size;
  const saved =
    episode.value?.series_id && seriesSize
      ? seriesSize
      : episode.value?.output_size || seriesSize;
  const picked = pickOutputSizeForModel(segmentModelId.value, saved || LONG_VIDEO_DEFAULT_OUTPUT_SIZE);
  return picked ?? LONG_VIDEO_DEFAULT_OUTPUT_SIZE;
});

const outputSizePixels = computed(() => {
  const parsed = parseSizeValue(episodeOutputSize.value);
  return parsed ?? { width: 720, height: 1280 };
});

const outputSizeLabel = computed(() => {
  const opt = segmentResolutionOptions.value.find((o) => o.value === episodeOutputSize.value);
  if (opt) return formatResolutionOptionLabel(opt);
  return episodeOutputSize.value.replace('x', '×');
});

function scalarDefault(modelId: string, key: string, fallback: number): number {
  const spec = normalizeParamsDef(modelParameters(modelId))[key];
  const def = spec?.default;
  return typeof def === 'number' ? def : fallback;
}

function syncOutputSizeForSegmentModel(modelId: string) {
  // Under a series, resolution is episode-locked — do not write episode.output_size.
  if (episode.value?.series_id) return;
  const next = pickOutputSizeForModel(modelId, episode.value?.output_size || LONG_VIDEO_DEFAULT_OUTPUT_SIZE);
  if (next && next !== episode.value?.output_size) {
    patchEpisodeField('output_size', next);
  }
}

function openEpisodeSettings() {
  const sid = episode.value?.series_id;
  if (!sid) return;
  void router.push({ name: 'long_video_series', params: { seriesId: sid } });
}

watch(
  keyframeModelId,
  (id) => {
    composeModelId.value = id;
  },
  { immediate: true },
);

watch(
  episodeOutputSize,
  (size) => {
    composeOutputSize.value = size;
  },
  { immediate: true },
);

function onRemoveControl() {
  keyframeControlImage.value = null;
}

function onRemoveInpaintSource() {
  keyframeInpaintSourceImage.value = null;
}

function onRemoveInpaintMask() {
  keyframeInpaintMaskImage.value = null;
}

const mergeDisabled = computed(() => {
  if (!shots.value.length || generating.value || segmentGeneratingIndices.value.size > 0) return true;
  // omni delivery: one ingested group take per shot; the server EDL compile
  // + final review are the authority. No per-shot keyframe/segment_ready gate.
  if (blueprintApproved.value) {
    return !shots.value.every((s) => Boolean(s.segment_asset_id));
  }
  return !shots.value.every((s) => s.status === 'segment_ready' && s.segment_asset_id);
});

const keyframeReadyCount = computed(() => shots.value.filter((shot) => shotNeedsKeyframe(shot) && shot.keyframe_asset_id).length);
const keyframeRequiredCount = computed(() => shots.value.filter((shot) => shotNeedsKeyframe(shot)).length);
const segmentReadyCount = computed(() => shots.value.filter((shot) => Boolean(shot.segment_asset_id)).length);

const recentImages = computed(() => galleryItems.value.slice(0, 40) as Array<Record<string, unknown>>);

function patchEpisodeField<K extends keyof LongVideoEpisodeState>(key: K, value: LongVideoEpisodeState[K]) {
  longVideoEpisode.patchEpisode({ [key]: value } as Partial<LongVideoEpisodeState>);
}

function setEpisodeWithChapterSync(next: LongVideoEpisodeState) {
  const locale: 'zh' | 'en' = uiLocale.value.startsWith('zh') ? 'zh' : 'en';
  const beatTexts = (next.chapter_analysis?.scene_beats ?? []).map((b) => b.beat);
  const characters = normalizeCharacterLookLabels(next.characters ?? [], locale, beatTexts);
  const style = (next.style_anchor ?? '').trim();
  const characterAnchor =
    characters.length > 0
      ? syncRosterToCharacterAnchor(characters, style)
      : next.character_anchor;
  let patched: LongVideoEpisodeState = {
    ...next,
    characters,
    character_anchor: characterAnchor,
  };
  const analysis = patched.chapter_analysis;
  if (analysis) {
    patched = {
      ...patched,
      chapter_analysis: syncChapterAnalysisFields(analysis, {
        characters,
        character_anchor: characterAnchor,
        style_anchor: patched.style_anchor ?? analysis.style_anchor,
      }),
    };
  }
  longVideoEpisode.setEpisode(patched);
}

function onScriptTextChange(text: string) {
  const lv = episode.value;
  if (!lv) return;
  longVideoEpisode.patchEpisode({ script_text: text });
}

type RunConfirmKind = 'parse' | 'expand' | 'rerun' | 'repair';

const runConfirmKind = ref<RunConfirmKind>('parse');
const runConfirmStage = ref('');
const runConfirmLastError = ref('');
const runConfirmWarning = ref('');
const pendingExpandText = ref('');
const pendingExpandTargetShotCount = ref(2);
const runConfirmBusy = computed(() =>
  isScriptExpanding.value || isChapterAnalyzing.value || isStoryboardGenerating.value || pipelineRepairing.value,
);
const pendingRerunPayload = ref<{ stage: string; sceneId?: string; sceneIds?: string[]; shotId?: string } | null>(null);
const pendingRepairPayload = ref<{ findingIds: string[]; userNote: string } | null>(null);

const runConfirmTitle = computed(() => {
  const titles: Record<RunConfirmKind, string> = {
    parse: $tt('video.filmRunParseTitle'),
    expand: $tt('video.filmRunExpandTitle'),
    rerun: $tt('video.filmRunRerunTitle', { stage: runConfirmStage.value }),
    repair: $tt('video.filmRunRepairTitle'),
  };
  return titles[runConfirmKind.value];
});

const runConfirmActionLabel = computed(() =>
  runConfirmKind.value === 'rerun'
    ? $tt('video.filmRunRetryAction')
    : $tt('video.filmRunConfirmAction'),
);

function buildRunPreviewRequest(instruction: string): Record<string, unknown> {
  const lv = episode.value;
  const kind = runConfirmKind.value;
  const stage = runConfirmStage.value;
  // Fresh blueprint parse/re-parse must not seed from this episode's prior pipeline;
  // series roster is still injected. Rerun / repair keep existing_pipeline.
  const keepExisting = kind === 'rerun' || kind === 'repair';
  return {
    script_text: scriptText.value.trim(),
    title: (lv?.chapter_title || '').trim(),
    locale: uiLocale.value,
    model: effectiveScriptParseLlmModel.value?.trim() || undefined,
    existing_pipeline: keepExisting ? (activeScriptPipeline.value ?? undefined) : undefined,
    existing_roster: buildSeriesRosterForParse(
      matchedSeriesState.value?.characters,
      matchedSeriesState.value?.scenes,
      effectiveCharacters.value,
      effectiveScenes.value,
    ),
    long_video_episode_id: lv?.episode_id,
    rerun_stage: kind === 'rerun' ? stage : undefined,
    only_scene_ids: kind === 'rerun'
      ? pendingRerunPayload.value?.sceneIds ?? (pendingRerunPayload.value?.sceneId ? [pendingRerunPayload.value.sceneId] : undefined)
      : undefined,
    only_shot_ids: kind === 'rerun' && pendingRerunPayload.value?.shotId
      ? [pendingRerunPayload.value.shotId]
      : undefined,
    target_duration_sec: lv?.target_duration_sec ?? 60,
    segment_duration_sec: lv?.segment_duration_sec ?? 5,
    max_clip_sec: MAX_SHOT_DURATION_SEC,
    instruction,
    director_profile_id: directorProfileFor(lv?.episode_id ?? '') || undefined,
    scene_hints: sceneHintsFor(lv?.episode_id ?? '', scriptText.value),
  };
}

async function previewRunRequest(instruction: string): Promise<import('@/types').ScriptRunPreview> {
  if (runConfirmKind.value === 'expand') {
    const messages = buildScriptExpandMessages(pendingExpandText.value, {
      locale: uiLocale.value,
      targetShotCount: pendingExpandTargetShotCount.value,
      narrativeBudget: 'standard',
      instruction,
    });
    return {
      contractVersion: 'film-run-preview-v2', kind: 'script_expand', sourceHash: '',
      blocks: messages.map((message, index) => ({
        id: index === 0 ? 'system' : 'user',
        label: index === 0 ? 'System / 扩写合同' : 'User / 剧本与追加指令',
        source: 'script_expand',
        content: String(message.content),
        bytes: String(message.content).length,
      })),
      policy: { minCalls: 1, maxCalls: 1, allowRepair: false, maxRepairs: 0, noAutoCommit: true },
    };
  }
  if (runConfirmKind.value === 'repair' && activeScriptPipeline.value && pendingRepairPayload.value) {
    if (!episode.value?.episode_id) throw new Error('repair episode must be saved first');
    return api.gen.scriptParseRepairRequestPreview({
      episode_id: episode.value.episode_id,
      finding_ids: pendingRepairPayload.value.findingIds,
      user_note: instruction || pendingRepairPayload.value.userNote,
    });
  }
  return api.gen.scriptParsePreview(buildRunPreviewRequest(instruction) as never);
}

function openRunConfirmation(kind: RunConfirmKind, stage = '') {
  const seriesId = episode.value?.series_id;
  if (!seriesId) {
    toast.warning($tt('video.longVideoStandaloneRemoved'));
    return;
  }
  runConfirmKind.value = kind;
  runConfirmStage.value = stage;
  runConfirmLastError.value = scriptParseError.value || activeScriptPipeline.value?.workflow.error || '';
  const usesSeriesChat = kind === 'expand' || kind === 'repair';
  runConfirmation.open({
    title: runConfirmTitle.value,
    confirmLabel: runConfirmActionLabel.value,
    modelLabel: usesSeriesChat ? (effectiveScriptParseLlmModel.value || '') : '',
    lastError: runConfirmLastError.value,
    warning: runConfirmWarning.value,
    resumeStage: runConfirmStage.value,
    showInstruction: true,
    running: () => runConfirmBusy.value,
    previewRequest: previewRunRequest,
    buildRequest: buildRunPreviewRequest,
    confirm: onRunConfirm,
  });
}

async function onRunConfirm(instruction: string) {
  if (pipelineBusy()) return;
  const kind = runConfirmKind.value;
  if (kind === 'expand') {
    await executeScriptExpand(instruction);
    await finalizeEpisodeRunConfirmation();
    return;
  }
  // Persist local edits so preview/run use the same script as the editor.
  await persistEpisodeToServer({ silent: true });
  runConfirmation.close();
  if (kind === 'parse') {
    await runScriptParsePipeline(instruction);
  } else if (kind === 'rerun' && pendingRerunPayload.value) {
    await executeRerunPipelineStage(pendingRerunPayload.value, instruction);
  } else if (kind === 'repair' && pendingRepairPayload.value) {
    await executePipelineRepairPreview(pendingRepairPayload.value, instruction);
  }
  await finalizeEpisodeRunConfirmation();
}

async function finalizeEpisodeRunConfirmation() {
  await persistEpisodeToServer({ silent: true });
  const seriesId = episode.value?.series_id;
  if (seriesId) appEvents.emit('episode-tasks-changed', { seriesId });
}

async function onScriptExpand() {
  const lv = episode.value;
  if (!lv) return;
  const text = scriptText.value.trim();
  if (!text) {
    toast.warning($tt('video.longVideoScriptNeedText'));
    return;
  }
  pendingExpandText.value = text;
  const seg = Math.max(1, lv.segment_duration_sec ?? 5);
  const target = Math.max(seg, lv.target_duration_sec ?? 60);
  pendingExpandTargetShotCount.value = Math.max(2, Math.round(target / seg));
  openRunConfirmation('expand');
}

async function executeScriptExpand(instruction = '') {
  if (isScriptExpanding.value) return;
  isScriptExpanding.value = true;
  scriptParseError.value = '';
  runConfirmLastError.value = '';
  try {
    const expanded = await expandScriptViaChat(pendingExpandText.value, {
      locale: uiLocale.value,
      targetShotCount: pendingExpandTargetShotCount.value,
      narrativeBudget: 'standard',
      instruction,
      model: effectiveScriptParseLlmModel.value?.trim() || undefined,
    });
    const next = expanded.trim();
    if (!next) throw new Error($tt('video.longVideoChapterAnalyzeEmpty'));
    longVideoEpisode.patchEpisode({ script_text: next });
    runConfirmation.close();
    toast.success($tt('video.longVideoScriptExpandDone'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    runConfirmLastError.value = msg;
    scriptParseError.value = msg;
    toast.error($tt('video.longVideoScriptExpandFailed', { msg }));
  } finally {
    isScriptExpanding.value = false;
  }
}


// waitForProductionJob follows a persisted blueprint/reparse job by its task id.
// The run continues on the server even if this tab closes; on return, the same
// job id resumes the progress display instead of losing the run.
async function waitForProductionJob(jobId: string): Promise<void> {
  const deadline = Date.now() + 21 * 60 * 1000;
  for (;;) {
    const job = await api.jobs.get(jobId);
    const steps = job.steps ?? [];
    if (job.phase) scriptParseProgressPhase.value = job.phase;
    const current = steps.filter((s) => s.status === 'running').map((s) => s.name).join(', ');
    if (current) {
      const percent = typeof job.progress === 'number' ? ` · ${Math.round(job.progress * 100)}%` : '';
      scriptParseProgressMessage.value = uiLocale.value.startsWith('zh')
        ? `执行中：${current}${percent}（任务 ${jobId}）`
        : `Running: ${current}${percent} (job ${jobId})`;
    }
    if (job.status === 'completed') return;
    if (job.status === 'failed') throw new Error(job.error || $tt('video.longVideoChapterAnalyzeFailedGeneric'));
    if (job.status === 'cancelled') throw new Error($tt('video.longVideoChapterAnalyzeFailedGeneric'));
    if (Date.now() > deadline) throw new Error($tt('video.longVideoChapterAnalyzeFailedGeneric'));
    await new Promise((resolve) => setTimeout(resolve, 1500));
  }
}
async function runBlueprintEpisodePipeline(episodeId: string, options: import('@/utils/api').ProductionRunOptions): Promise<import('@/utils/api').ScriptParsePipelineResult | null> {
  scriptParseProgressPhase.value = 'story_scenes';
  scriptParseProgressMessage.value = uiLocale.value.startsWith('zh') ? '生成故事、审校并规划镜头' : 'Authoring, reviewing, and directing the blueprint';
  try {
    const started = await api.production.runBlueprint(episodeId, options);
    scriptParseProgressPhase.value = 'direction_scenes';
    if (started.job_id) {
      await waitForProductionJob(started.job_id);
    }
    scriptParseProgressMessage.value = uiLocale.value.startsWith('zh') ? '载入复验后的剧本制作方案' : 'Loading the revalidated blueprint';
    return await api.gen.scriptParseGetPipeline(episodeId);
  } catch (error: unknown) {
    const message = error instanceof Error ? error.message : String(error);
    scriptParseError.value = message;
    handlePipelineStreamError(message, error);
    return null;
  }
}

async function onReparseConfirm(value: {
  preserveCharacters: boolean;
  preserveScenes: boolean;
  preserveProps: boolean;
}) {
  const episodeId = episode.value?.episode_id;
  if (!episodeId || reparseBusy.value) return;
  reparseBusy.value = true;
  reparseError.value = '';
  try {
    const reparseStart = await api.production.reparse(episodeId, {
      // The re-parse always uses the current editor text; there is no "keep the
      // locked text" option, because re-parsing means re-parsing what you see.
      preserve_script: false,
      preserve_characters: value.preserveCharacters,
      preserve_scenes: value.preserveScenes,
      preserve_props: value.preserveProps,
      script_text: scriptText.value,
      model: effectiveScriptParseLlmModel.value || undefined,
      locale: uiLocale.value,
      target_duration_sec: episode.value?.target_duration_sec,
      preferred_shot_sec: episode.value?.segment_duration_sec,
      director_profile_id: directorProfileFor(episodeId) || undefined,
      scene_hints: sceneHintsFor(episodeId, scriptText.value),
      max_shot_sec: 20,
    });
    const reparseJobId = reparseStart.job_id;
    if (reparseJobId) {
      await waitForProductionJob(reparseJobId);
    }
    const result = await api.gen.scriptParseGetPipeline(episodeId);
    await applyPipelineResult(result, { mergeCharacters: true, applyShots: true });
    reparseOpen.value = false;
    toast.success(uiLocale.value.startsWith('zh')
      ? '重新解析完成，请审核剧本制作方案'
      : 'Re-parse complete; review the production plan');
    onEditorTabChange('storyboard');
  } catch (error) {
    reparseError.value = error instanceof Error ? error.message : String(error);
  } finally {
    reparseBusy.value = false;
  }
}

const blueprintReviewItem = ref<import('@/utils/longVideoTaskCenter').FilmTaskItem | null>(null);

function openBlueprintReview() {
  const episodeId = episode.value?.episode_id;
  const pipe = activeScriptPipeline.value;
  if (!episodeId || !pipe) return;
  const item = {
    id: `confirmation:${episodeId}:blueprint`,
    kind: 'review' as const,
    section: 'needsAction' as const,
    status: pipe.workflow.status,
    title: $tt('video.filmTaskBlueprintReview'),
    subtitle: episodeDisplayTitle.value || '',
    summary: $tt('video.longVideoPipeNeedBlueprint'),
    episodeId,
    episodeTitle: episodeDisplayTitle.value || episode.value?.title || episodeId,
    time: '',
    pipeline: pipe,
    episodeState: episode.value ?? undefined,
    error: pipe.workflow.error || '',
  };
  blueprintReviewItem.value = item;
  void api.production.blueprintReview(episodeId).then((packet) => {
    if (blueprintReviewItem.value?.id === item.id) {
      blueprintReviewItem.value = { ...item, reviewPacket: packet };
    }
  }).catch((error) => {
    toast.error(error instanceof Error ? error.message : String(error));
  });
}

async function rejectEpisodeBlueprint() {
  try {
    await confirm($tt('video.filmTaskRejectConfirm'), $tt('video.filmTaskRejectAction'), { type: 'warning' });
  } catch {
    return;
  }
  blueprintReviewItem.value = null;
  openRunConfirmation('parse');
}

async function rerunEpisodeBlueprint() {
  blueprintReviewItem.value = null;
  await refreshFailedRun();
  if (failedRun.value) await onResumePipeline();
  else openRunConfirmation('parse');
}

async function onApprovePipelineBlueprint() {
  const episodeId = episode.value?.episode_id;
  if (!episodeId) return;
  pipelineApproving.value = true;
  scriptParseError.value = '';
  try {
    await api.production.blueprintReview(episodeId);
    await api.production.approveBlueprint(episodeId, { approved_by: 'workbench' });
    blueprintReviewItem.value = null;
    const result = await api.gen.scriptParseGetPipeline(episodeId);
    await applyPipelineResult(result, { mergeCharacters: true, applyShots: true });
    toast.success(uiLocale.value.startsWith('zh') ? '剧本制作方案已确认，可开始媒体生产' : 'Production blueprint approved; media production is unlocked');
    onEditorTabChange('storyboard');
  } catch (error: unknown) {
    const message = error instanceof Error ? error.message : String(error);
    scriptParseError.value = message;
    toast.error(message);
  } finally {
    pipelineApproving.value = false;
  }
}

async function onOpenStoryboardShot(shotId: string) {
  const index = shots.value.findIndex((shot) => shot.id === shotId);
  if (index < 0) return;
  onSelectSegment(index);
  onEditorTabChange('storyboard');
}

const artifactDrawerOpen = ref(false);
const artifactWorkspace = ref<ArtifactWorkspace | 'all'>('all');
const artifactFocusId = ref('');
function openArtifactInventory(tab: LongVideoEditorTab = editorTab.value, artifactId = ''): void {
  artifactWorkspace.value = ['script', 'cast', 'scenes', 'storyboard', 'delivery'].includes(tab)
    ? tab as ArtifactWorkspace
    : 'all';
  artifactFocusId.value = artifactId;
  artifactDrawerOpen.value = true;
}
function openArtifactWorkspace(workspace: LongVideoEditorTab): void {
  artifactDrawerOpen.value = false;
  onEditorTabChange(workspace);
}
function openArtifactShot(shotId: string): void {
  if (!shots.value.some((shot) => shot.id === shotId)) {
    toast.warning(uiLocale.value.startsWith('zh') ? '当前分镜中未找到此产物关联的镜头。' : 'The shot linked to this artifact is not in the current storyboard.');
    return;
  }
  artifactDrawerOpen.value = false;
  onOpenStoryboardShot(shotId);
}
function openShotArtifact(shotId: string): void {
  openArtifactInventory('storyboard', shotId);
}

async function onScriptParse() {
  openRunConfirmation('parse');
}

/**
 * Standalone episodes: write cast/scenes onto the episode.
 * Episode mode: style only onto series — cast/scenes attach via {@link attachParseRosterToEpisode}.
 */
function commitSharedRoster(opts: {
  characters: LongVideoCharacter[];
  scenes: LongVideoScene[];
  style_anchor?: string;
  character_anchor?: string;
}): Pick<LongVideoEpisodeState, 'characters' | 'scenes' | 'style_anchor' | 'character_anchor'> {
  const lv = episode.value;
  if (lv?.series_id && activeSeriesDetail.value?.id === lv.series_id) {
    if (opts.style_anchor !== undefined) {
      const st: LongVideoSeriesState = {
        ...activeSeriesDetail.value.state,
        style_anchor: opts.style_anchor,
      };
      activeSeriesDetail.value = { ...activeSeriesDetail.value, state: st };
      scheduleSeriesPersist();
    }
    return {
      characters: [],
      scenes: [],
      style_anchor: opts.style_anchor,
      character_anchor: opts.character_anchor,
    };
  }
  return {
    characters: opts.characters,
    scenes: opts.scenes,
    style_anchor: opts.style_anchor,
    character_anchor: opts.character_anchor,
  };
}

/** Attach parse characters/scenes to episode (link or episode-owned); never mutates series cast/scenes. */
async function attachIncomingRosterToEpisode(
  incomingChars: LongVideoCharacter[],
  incomingScenes: LongVideoScene[],
): Promise<{
  cast: NonNullable<LongVideoEpisodeState['cast']>;
  characters: LongVideoCharacter[];
  scene_cast: NonNullable<LongVideoEpisodeState['scene_cast']>;
  scenes: LongVideoScene[];
  characterLinks: Record<string, string>;
  sceneLinks: Record<string, string>;
  displayCharacters: LongVideoCharacter[];
  displayScenes: LongVideoScene[];
  reusedNames: string[];
  newEpisodeNames: string[];
  ambiguities: Array<{
    kind: 'character' | 'scene';
    incoming_id: string;
    incoming_name: string;
    candidate_ids: string[];
    candidate_names: string[];
  }>;
}> {
  const lv = episode.value!;
  const series = matchedSeriesState.value;
  const seriesChars = series?.characters ?? [];
  const seriesScenes = series?.scenes ?? [];
  const attach = attachParseRosterToEpisode({
    incomingCharacters: incomingChars,
    incomingScenes,
    seriesCharacters: seriesChars,
    seriesScenes,
    priorCharacterLinks: lv.character_links,
    priorSceneLinks: lv.scene_links,
    priorCast: lv.cast,
    priorEpisodeCharacters: lv.characters,
    priorSceneCast: lv.scene_cast,
    priorEpisodeScenes: lv.scenes,
  });
  const displayCharacters = materializeEpisodeCast(
    attach.cast,
    attach.characters,
    seriesChars,
  );
  const displayScenes = materializeEpisodeScenes(
    attach.scene_cast,
    attach.scenes,
    seriesScenes,
  );
  return {
    cast: attach.cast,
    characters: attach.characters,
    scene_cast: attach.scene_cast,
    scenes: attach.scenes,
    characterLinks: attach.characterLinks,
    sceneLinks: attach.sceneLinks,
    displayCharacters,
    displayScenes,
    reusedNames: attach.reusedNames,
    newEpisodeNames: attach.newEpisodeNames,
    ambiguities: attach.ambiguities,
  };
}

function toastParseAttachSummary(
  reusedNames: string[],
  newEpisodeNames: string[],
  ambiguities: Array<{ incoming_name: string; candidate_names: string[] }> = [],
) {
  if (reusedNames.length) {
    toast.success(
      $tt('video.longVideoParseReuseCast', {
        names: reusedNames.slice(0, 4).join('、'),
        n: reusedNames.length,
      }),
    );
  }
  if (newEpisodeNames.length) {
    toast.info(
      $tt('video.longVideoParseNewEpisodeCast', {
        names: newEpisodeNames.slice(0, 4).join('、'),
        n: newEpisodeNames.length,
      }),
    );
  }
  if (ambiguities.length) {
    toast.warning(
      $tt('video.longVideoParseAmbiguousCast', {
        names: ambiguities
          .slice(0, 3)
          .map((a) => `${a.incoming_name}→${a.candidate_names.slice(0, 2).join('/')}`)
          .join('、'),
        n: ambiguities.length,
      }),
    );
  }
}

function onChapterAnalysisChange(value: LongVideoChapterAnalysis | undefined) {
  const lv = episode.value;
  if (!lv) return;
  if (!value) {
    setEpisodeWithChapterSync({ ...lv, chapter_analysis: value });
    return;
  }
  const nextChars = value.characters?.length ? value.characters : effectiveCharacters.value;
  const nextScenes = value.scenes?.length ? value.scenes : effectiveScenes.value;
  const roster = commitSharedRoster({
    characters: nextChars,
    scenes: nextScenes,
    style_anchor: value.style_anchor ?? effectiveStyleAnchor.value,
    character_anchor: value.character_anchor ?? lv.character_anchor,
  });
  setEpisodeWithChapterSync({
    ...lv,
    chapter_analysis: value,
    ...roster,
  });
}

function onTargetDurationChange(value: number) {
  patchEpisodeField('target_duration_sec', value);
}

function onSegmentDurationChange(value: number) {
  const sec = Math.max(1, Number(value) || 5);
  longVideoEpisode.patchEpisode({ segment_duration_sec: sec });
}

function storyboardShotsFromResponse(
  apiShots: LongVideoChapterAnalyzeShot[],
  opts?: {
    defaultSegmentSec?: number;
    targetDurationSec?: number;
    beatTexts?: string[];
  },
): LongVideoShotState[] {
  const fallbackDurations = allocateShotDurations({
    sceneCount: apiShots.length,
    targetDurationSec: opts?.targetDurationSec ?? 60,
    defaultSegmentSec: opts?.defaultSegmentSec ?? 5,
    beatTexts: opts?.beatTexts,
  });
  return apiShots.map((s, i) => {
    const videoPrompt = (s.video_prompt || s.motion_prompt || '').trim();
    const startVisual = (s.start_visual_prompt || s.visual_prompt || '').trim();
    const chainMode =
      s.chain_mode ??
      (s.flf_mode === 'first_last'
        ? ('first_last' as const)
        : s.start_frame_mode === 'prev_segment_tail'
          ? ('last_frame' as const)
          : ('keyframe_only' as const));
    return {
      id: s.id || `shot_${String(i).padStart(2, '0')}`,
      order: i,
      visual_prompt: startVisual,
      motion_prompt: videoPrompt,
      video_prompt: videoPrompt,
      start_visual_prompt: startVisual || undefined,
      end_visual_prompt: s.end_visual_prompt?.trim() || undefined,
      anchor_visual_prompt: s.anchor_visual_prompt?.trim() || undefined,
      segment_role: s.segment_role ?? 'keyframe',
      start_frame_mode: s.start_frame_mode ?? 'keyframe',
      segment_group_id: s.segment_group_id,
      segment_group_index: s.segment_group_index,
      face_anchor_shot_id: s.face_anchor_shot_id,
      flf_mode: s.flf_mode ?? 'none',
      end_frame_sync_anchor: s.end_frame_sync_anchor,
      chain_mode: chainMode,
      scene_prompt: s.scene_prompt || '',
      cast_looks: s.cast_looks ?? [],
      scene_look: s.scene_look,
      first_frame_visibility: s.first_frame_visibility,
      end_visibility: s.end_visibility,
      characters_on_screen: s.characters_on_screen ?? [],
      clip_start_state: s.clip_start_state,
      clip_end_state: s.clip_end_state,
      first_frame_requirement: s.first_frame_requirement,
      camera_zone_id: s.camera_zone_id,
      first_frame_strategy: s.first_frame_strategy,
      location: s.location?.trim() || undefined,
      narrative_beat_index:
        typeof s.narrative_beat_index === 'number' ? s.narrative_beat_index : undefined,
      shot_size: s.shot_size?.trim() || undefined,
      camera_angle: s.camera_angle?.trim() || undefined,
      camera_movement: s.camera_movement?.trim() || undefined,
      dialogue: s.dialogue?.trim() || undefined,
      dialogue_lines: s.dialogue_lines,
      prop_ids: s.prop_ids,
      performance_plans: s.performance_plans,
      lighting: s.lighting,
      audio_plan: s.audio_plan,
      audio_mode: s.audio_mode ?? s.audio_plan?.mode ?? s.render_plan?.audio.mode,
      render_plan: s.render_plan,
      plan_version: s.plan_version ?? s.render_plan?.plan_version,
      input_manifest_hash: s.input_manifest_hash ?? s.render_plan?.input_manifest_hash,
      artifact_version: s.artifact_version,
      continuity_notes: s.continuity_notes?.trim() || undefined,
      duration_sec:
        typeof s.duration_sec === 'number' && s.duration_sec > 0
          ? s.duration_sec
          : fallbackDurations[i] ?? opts?.defaultSegmentSec ?? 5,
      status: 'draft' as const,
    };
  });
}

async function applyPipelineRoster(
  result: import('@/utils/api').ScriptParsePipelineResult,
  opts: { mergeCharacters?: boolean } = {},
): Promise<void> {
  const lv = episode.value;
  if (!lv || !result.characters?.length) return;

  const rosterPatch = hydrateCharacterRoster(
    {
      characters: result.characters as LongVideoCharacter[],
      character_anchor: lv.character_anchor || '',
      style_anchor: result.style_anchor || effectiveStyleAnchor.value || '',
    },
    uiLocale.value.startsWith('zh') ? 'zh' : 'en',
  );
  const incomingScenes = (result.scenes ?? []) as LongVideoScene[];
  const inEpisode = Boolean(lv.series_id && matchedSeriesState.value);
  let displayChars = rosterPatch.characters ?? [];
  let displayScenes = incomingScenes;
  let episodePatch: Partial<LongVideoEpisodeState> = {};

  if (inEpisode) {
    const attached = await attachIncomingRosterToEpisode(displayChars, incomingScenes);
    displayChars = attached.displayCharacters;
    displayScenes = attached.displayScenes;
    episodePatch = {
      characters: attached.characters,
      cast: attached.cast,
      scenes: attached.scenes,
      scene_cast: attached.scene_cast,
      character_links: attached.characterLinks,
      scene_links: attached.sceneLinks,
      style_anchor: rosterPatch.style_anchor,
      character_anchor: rosterPatch.character_anchor,
    };
    if (rosterPatch.style_anchor !== undefined) {
      commitSharedRoster({
        characters: [],
        scenes: [],
        style_anchor: rosterPatch.style_anchor,
        character_anchor: rosterPatch.character_anchor,
      });
    }
    toastParseAttachSummary(attached.reusedNames, attached.newEpisodeNames, attached.ambiguities);
  } else {
    const mergedChars = opts.mergeCharacters !== false
      ? mergeCharacterRosters(effectiveCharacters.value, displayChars)
      : displayChars;
    const mergedScenes = opts.mergeCharacters !== false
      ? mergeSceneRosters(effectiveScenes.value, incomingScenes)
      : incomingScenes;
    const hydrated = hydrateCharacterRoster(
      {
        characters: mergedChars,
        character_anchor: rosterPatch.character_anchor || '',
        style_anchor: rosterPatch.style_anchor || '',
      },
      uiLocale.value.startsWith('zh') ? 'zh' : 'en',
    );
    displayChars = hydrated.characters ?? mergedChars;
    displayScenes = mergedScenes;
    episodePatch = commitSharedRoster({
      characters: displayChars,
      scenes: displayScenes,
      style_anchor: hydrated.style_anchor,
      character_anchor: hydrated.character_anchor,
    });
  }

  setEpisodeWithChapterSync({
    ...lv,
    ...episodePatch,
    chapter_analysis: {
      ...(lv.chapter_analysis ?? { synopsis: '', scene_beats: [] }),
      characters: displayChars,
      scenes: displayScenes,
      character_anchor: rosterPatch.character_anchor,
      style_anchor: rosterPatch.style_anchor,
    },
  });
}

function persistPipelineCheckpoint(result: import('@/utils/api').ScriptParsePipelineResult) {
  const pipe = result.script_pipeline;
  if (!pipe) return;
  const lv = episode.value;
  if (!lv) return;
  setEpisodeWithChapterSync({
    ...lv,
    script_pipeline: pipe,
    chapter_analysis: chapterAnalysisFromPipeline(pipe),
  });
}

function handlePipelineStreamError(msg: string, err?: unknown) {
  scriptParseError.value = msg;
  if (isScriptParseError(err) && err.scriptPipeline) {
    persistPipelineCheckpoint({ script_pipeline: err.scriptPipeline });
  }
}

function pipelineBusy(): boolean {
  return isChapterAnalyzing.value || isStoryboardGenerating.value || pipelineApproving.value || pipelineRepairing.value || pipelineApplyingRepair.value;
}

async function runScriptParsePipeline(instruction = '') {
  if (pipelineBusy()) return;
  scriptParseError.value = '';
  scriptParseProgressPhase.value = 'source';

  const lv = episode.value;
  if (!lv) return;
  const text = scriptText.value.trim();
  if (!text) {
    toast.warning($tt('video.longVideoScriptNeedText'));
    return;
  }

  const mergeCharacters = true;
  isChapterAnalyzing.value = true;
  try {
    await ensureEpisodeSavedForGeneration();
    const episodeId = episode.value?.episode_id ?? lv.episode_id ?? '';
    const parseModel = effectiveScriptParseLlmModel.value?.trim() || '';

    const pipelineResult = await runBlueprintEpisodePipeline(episodeId, {
      model: parseModel,
      locale: uiLocale.value,
      target_duration_sec: lv.target_duration_sec,
      preferred_shot_sec: lv.segment_duration_sec,
      instruction,
      script_text: text,
      title: lv.title,
      director_profile_id: directorProfileFor(episodeId) || undefined,
      scene_hints: sceneHintsFor(episodeId, text),
    });
    if (!pipelineResult?.script_pipeline) {
      if (!scriptParseError.value) {
        scriptParseError.value = $tt('video.longVideoChapterAnalyzeFailedGeneric');
      }
      return;
    }

    await applyPipelineResult(pipelineResult, { mergeCharacters, applyShots: true });
    toast.success($tt('video.longVideoPipeParseOk'));
    // Stay on script tab for blueprint review — do not auto-jump to cast.
  } finally {
    scriptParseProgressPhase.value = '';
    scriptParseProgressMessage.value = '';
    isChapterAnalyzing.value = false;
    await refreshFailedRun();
  }
}

// Retrying the job keeps its request, so the server continues from its checkpoint.
async function onResumePipeline() {
  const job = failedRun.value;
  const episodeId = episode.value?.episode_id;
  if (pipelineBusy() || !job || !episodeId) return;
  scriptParseError.value = '';
  isChapterAnalyzing.value = true;
  try {
    const started = (await api.jobs.retry(job.id)) as { job_id?: string };
    if (started.job_id) await waitForProductionJob(started.job_id);
    const result = await api.gen.scriptParseGetPipeline(episodeId);
    await applyPipelineResult(result, { mergeCharacters: true, applyShots: true });
    toast.success($tt('video.longVideoPipeParseOk'));
  } catch (error: unknown) {
    scriptParseError.value = error instanceof Error ? error.message : String(error);
    toast.error(scriptParseError.value);
  } finally {
    scriptParseProgressPhase.value = '';
    scriptParseProgressMessage.value = '';
    isChapterAnalyzing.value = false;
    await refreshFailedRun();
  }
}

async function onRerunPipelineStage(payload: { stage: string; sceneId?: string; sceneIds?: string[]; shotId?: string }) {
  if (pipelineBusy()) return;
  const pipe = activeScriptPipeline.value;
  if (!pipe) return;
  const warnings: string[] = [];
  if (rerunClearsBlueprintApproval(payload.stage) && blueprintApproved.value) {
    warnings.push($tt('video.longVideoPipeRerunClearsBlueprint'));
  }
  pendingRerunPayload.value = payload;
  runConfirmWarning.value = warnings.join(' ');
  openRunConfirmation('rerun', payload.stage);
}

/** Runs one pipeline stage rerun and applies the result. Throws on failure. */
async function runRerunPipelineStage(
  payload: { stage: string; sceneId?: string; sceneIds?: string[]; shotId?: string },
  instruction = '',
): Promise<boolean> {
  const pipe = activeScriptPipeline.value;
  if (!pipe) return false;
  scriptParseProgressPhase.value = payload.stage;
  const lv = episode.value;
  const result = await scriptParseProcess({
    script_text: scriptText.value.trim(),
    title: (lv?.chapter_title || '').trim(),
    existing_pipeline: pipe,
    existing_roster: buildSeriesRosterForParse(
      matchedSeriesState.value?.characters,
      matchedSeriesState.value?.scenes,
      effectiveCharacters.value,
      effectiveScenes.value,
    ),
    continuity_bridge: continuityBridgeForParse(lv ?? {}),
    model: effectiveScriptParseLlmModel.value || undefined,
    locale: uiLocale.value,
    instruction,
    long_video_episode_id: lv?.episode_id,
    rerun_stage: payload.stage,
    only_scene_ids: payload.sceneIds ?? (payload.sceneId ? [payload.sceneId] : undefined),
    only_shot_ids: payload.shotId ? [payload.shotId] : undefined,
    target_duration_sec: lv?.target_duration_sec ?? 60,
    segment_duration_sec: lv?.segment_duration_sec ?? 5,
    max_clip_sec: MAX_SHOT_DURATION_SEC,
  }, {
    quietSuccess: true,
    forShots: payload.stage.startsWith('direction'),
    onProgress: onParseProgress,
    onCheckpoint: persistPipelineCheckpoint,
    onError: handlePipelineStreamError,
  });
  if (!result?.script_pipeline) return false;
  await applyPipelineResult(result, {
    mergeCharacters: true,
    applyShots: Boolean(result.shots?.length),
  });
  return true;
}

async function executeRerunPipelineStage(payload: { stage: string; sceneId?: string; sceneIds?: string[]; shotId?: string }, instruction = '') {
  if (!activeScriptPipeline.value || pipelineBusy()) return;
  pipelineApproving.value = true;
  scriptParseError.value = '';
  try {
    const ok = await runRerunPipelineStage(payload, instruction);
    if (ok) toast.success($tt('video.longVideoPipeRerunOk', { stage: payload.stage }));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    scriptParseError.value = msg;
    toast.error($tt('studio.error', { msg }));
  } finally {
    pipelineApproving.value = false;
    scriptParseProgressPhase.value = '';
    scriptParseProgressMessage.value = '';
  }
}

/**
 * Seed the series visual style from the LLM's parse choice once. A style that
 * is already set on the series is authoritative (the user may have changed it).
 */
function applyParsedVisualStyle(result: import('@/utils/api').ScriptParsePipelineResult) {
  const lv = episode.value;
  if (!lv?.series_id) return;
  const id = String(result.script_pipeline?.story_map?.visual_style_id ?? '').trim();
  if (!id) return;
  const detail = activeSeriesDetail.value;
  if (!detail || detail.id !== lv.series_id) return;
  if (String(detail.state.visual_style_id ?? '').trim()) return;
  const anchor = String(
    result.style_anchor || result.script_pipeline?.story_map?.style_anchor || '',
  ).trim();
  const state = { ...detail.state, visual_style_id: id };
  if (anchor) state.style_anchor = anchor;
  activeSeriesDetail.value = { ...detail, state };
  scheduleSeriesPersist();
}

async function applyPipelineResult(
  result: import('@/utils/api').ScriptParsePipelineResult,
  opts: { mergeCharacters?: boolean; applyShots?: boolean } = {},
) {
  const lv = episode.value;
  if (!lv) return;
  applyParsedVisualStyle(result);
  if (result.episode_state) {
    applyServerEpisode({ id: lv.episode_id!, title: lv.title ?? '', state: result.episode_state }, { silent: true });
    return;
  }
  let pipe = result.script_pipeline;
  const scene_beats = result.scene_beats ?? [];
  const analysis = {
    ...(lv.chapter_analysis ?? { synopsis: '', scene_beats: [] }),
    synopsis: result.synopsis || pipe.story_map?.logline || lv.chapter_analysis?.synopsis || '',
    mood: result.mood || pipe.story_map?.mood,
    style_anchor: result.style_anchor || pipe.story_map?.style_anchor,
    scene_beats: scene_beats.length ? scene_beats : lv.chapter_analysis?.scene_beats ?? [],
    parse_run_id: result.parse_run_id || pipe.parse_run_id,
    last_parse_at: new Date().toISOString(),
    parse_blocked: false,
    parse_blocked_reason: '',
  };
  if (result.characters?.length) {
    await applyPipelineRoster(result, { mergeCharacters: opts.mergeCharacters ?? true });
  }
  const base = episode.value ?? lv;
  let nextShots = base.shots;
  if (opts.applyShots && result.shots?.length) {
    let parsed = enrichShotsWithSceneLooks(
      storyboardShotsFromResponse(result.shots as never, {
        defaultSegmentSec: base.segment_duration_sec ?? 5,
        targetDurationSec: base.target_duration_sec ?? 60,
        beatTexts: (result.scene_beats ?? analysis.scene_beats ?? []).map(
          (b: { beat?: string }) => b.beat || '',
        ),
      }),
      effectiveScenes.value,
    );
    if (base.series_id && matchedSeriesState.value) {
      parsed = remapShotsThroughCharacterLinks(
        parsed,
        base.character_links ?? {},
        effectiveCharacters.value,
      );
    }
    nextShots = mergeParsedShotsWithPrevious(base.shots ?? [], parsed);
  }
  setEpisodeWithChapterSync({
    ...base,
    script_pipeline: pipe,
    chapter_analysis: {
      ...analysis,
      scene_beats: analysis.scene_beats?.length
        ? analysis.scene_beats
        : base.chapter_analysis?.scene_beats ?? [],
    },
    shots: nextShots,
  });
}

/** Blueprint production edit: the server validates the patch against the locked
 * story, publishes a new immutable shot version and re-opens blueprint review. */
async function onEditProductionShot(payload: { shot_id: string; patch: Record<string, unknown> }) {
  const episodeId = episode.value?.episode_id;
  if (!episodeId || !payload?.shot_id || pipelineBusy()) return;
  scriptParseError.value = '';
  try {
    const saved = await persistEpisodeToServer({ silent: true });
    if (!saved) throw new Error('shot edit episode could not be saved');
    const result = await api.gen.scriptParseEditShot(
      episodeId,
      payload.shot_id,
      payload.patch as import('@/types').ShotProductionEditPayload,
    );
    await applyPipelineResult(result, {
      mergeCharacters: true,
      applyShots: Boolean(result.shots?.length),
    });
    await persistEpisodeToServer({ silent: true });
    toast.success($tt('video.longVideoPipeShotEditSaved'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    scriptParseError.value = msg;
    toast.error($tt('studio.error', { msg }));
  }
}

async function onPipelineRepairPreview(payload: { findingIds: string[]; userNote: string }) {
  const pipe = activeScriptPipeline.value;
  if (!pipe || !payload.findingIds.length || pipelineBusy()) return;
  pendingRepairPayload.value = payload;
  openRunConfirmation('repair');
}

async function executePipelineRepairPreview(payload: { findingIds: string[]; userNote: string }, instruction = '') {
  const pipe = activeScriptPipeline.value;
  if (!pipe || !payload.findingIds.length) return;
  pipelineRepairing.value = true;
  try {
    const saved = await persistEpisodeToServer({ silent: true });
    const episodeId = episode.value?.episode_id;
    if (!saved || !episodeId) throw new Error('repair episode could not be saved');
    const result = await api.gen.scriptParseRepairPreview({
      episode_id: episodeId,
      finding_ids: payload.findingIds,
      user_note: instruction || payload.userNote,
      model: effectiveScriptParseLlmModel.value || undefined,
    });
    pendingRepairPipeline.value = result.script_pipeline;
    runConfirmation.close();
    briefPanelRef.value?.setRepairPreview?.(result.patches ?? [], result.script_pipeline);
    toast.success($tt('video.longVideoPipeRepairPreviewReady', { n: result.patches?.length ?? 0 }));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    runConfirmLastError.value = msg;
    scriptParseError.value = msg;
    toast.error($tt('studio.error', { msg }));
  } finally {
    pipelineRepairing.value = false;
  }
}

async function onPipelineApplyRepair(_previewPipe: import('@/types').ScriptPipeline) {
  return;
}

function onPipelineDiscardRepair() {
  pendingRepairPipeline.value = null;
}

async function runStoryboardExpandPipeline() {
  await runExpandPipeline({ mode: 'full' });
}

async function runExpandPipeline(
  opts: { mode: 'full'; instruction?: string } | { mode: 'beat'; beatIndex: number },
) {
  scriptParseError.value = '';
  scriptParseProgressMessage.value = '';
  const pipe = activeScriptPipeline.value;
  const lv = episode.value;
  if (opts.mode === 'beat') beatRegeneratingIndex.value = opts.beatIndex;
  if (!lv || !pipe) {
    scriptParseError.value = $tt('video.longVideoPipeNeedBlueprint');
    beatRegeneratingIndex.value = null;
    return;
  }
  if (pipelineBusy()) {
    beatRegeneratingIndex.value = null;
    return;
  }

  const beatShots = opts.mode === 'beat'
    ? shots.value.filter((s) => s.narrative_beat_index === opts.beatIndex)
    : [];
  const onlyShotIds = beatShots.map((s) => s.id);
  if (opts.mode === 'beat' && !onlyShotIds.length) {
    scriptParseError.value = $tt('video.longVideoBeatExpandFailedGeneric');
    beatRegeneratingIndex.value = null;
    return;
  }
  scriptParseProgressPhase.value = opts.mode === 'beat' ? 'direction_review' : 'direction_scenes';

  await ensureEpisodeSavedForGeneration();
  const result = await scriptParseProcess(
    {
      script_text: scriptText.value.trim(),
      title: (lv.chapter_title || '').trim(),
      locale: uiLocale.value,
      model: effectiveScriptParseLlmModel.value || undefined,
      long_video_episode_id: episode.value?.episode_id ?? lv.episode_id,
      existing_pipeline: pipe,
      existing_roster: buildSeriesRosterForParse(
        matchedSeriesState.value?.characters,
        matchedSeriesState.value?.scenes,
        effectiveCharacters.value,
        effectiveScenes.value,
      ),
      continuity_bridge: continuityBridgeForParse(lv),
      instruction: opts.mode === 'full' ? opts.instruction : undefined,
      rerun_stage: opts.mode === 'beat' ? 'direction_review' : undefined,
      only_shot_ids: opts.mode === 'beat' ? onlyShotIds : undefined,
      target_duration_sec: lv.target_duration_sec ?? 60,
      segment_duration_sec: lv.segment_duration_sec ?? 5,
      max_clip_sec: MAX_SHOT_DURATION_SEC,
    },
    {
      quietSuccess: true,
      forShots: true,
      onProgress: onParseProgress,
      onCheckpoint: persistPipelineCheckpoint,
      onError: (msg, err) => {
        handlePipelineStreamError(msg, err);
        markParseBlocked(msg, []);
      },
    },
  );
  beatRegeneratingIndex.value = null;
  scriptParseProgressPhase.value = '';
  scriptParseProgressMessage.value = '';
  if (!result?.script_pipeline) {
    if (!scriptParseError.value) {
      scriptParseError.value = opts.mode === 'beat'
        ? $tt('video.longVideoBeatExpandFailedGeneric')
        : $tt('video.longVideoScriptGenerateStoryboardFailedGeneric');
    }
    return;
  }
  await applyPipelineResult(result, { applyShots: true });
  toast.success(opts.mode === 'full'
    ? $tt('video.longVideoStoryboardReady')
    : $tt('video.longVideoBeatExpandDone', { index: opts.beatIndex + 1 }));
}

async function onRegenerateBeat(beatIndex: number) {
  if (!scriptStepDone.value) {
    toast.warning($tt('video.longVideoStoryboardSynopsisEmpty'));
    return;
  }
  const ok = window.confirm($tt('video.longVideoBeatExpandConfirm', { index: beatIndex + 1 }));
  if (!ok) return;
  await runExpandPipeline({ mode: 'beat', beatIndex });
}

async function onRegenerateBeatFromGroup(beatIndex: number) {
  if (isStoryboardGenerating.value || isChapterAnalyzing.value) return;
  await onRegenerateBeat(beatIndex);
}

async function onGenerateStoryboard() {
  if (!scriptStepDone.value) {
    toast.warning($tt('video.longVideoStoryboardSynopsisEmpty'));
    return;
  }
  if (shots.value.length > 0) {
    const ok = window.confirm($tt('video.longVideoStoryboardOverwriteConfirm'));
    if (!ok) return;
  }
  await runStoryboardExpandPipeline();
}

async function onCastGoToStoryboard() {
  if (storyboardTabBlocked.value) {
    onStoryboardTabBlocked();
    return;
  }
  if (!shots.value.length && scriptStepDone.value) {
    await runStoryboardExpandPipeline();
    return;
  }
  onEditorTabChange('storyboard');
}

function clearSelection() {
  longVideoEpisode.setSelection(null);
}

function onSelectSegment(index: number) {
  longVideoEpisode.setSelection({ kind: 'segment', index });
}

function onSelectBeatGroup(groupId: string) {
  longVideoEpisode.setSelection({ kind: 'beat_group', groupId });
  requestAnimationFrame(() => {
    const el = document.querySelector(`[data-group-id="${CSS.escape(groupId)}"]`);
    el?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });
}

function onUpdateCharacters(characters: LongVideoCharacter[]) {
  const lv = episode.value;
  if (!lv) return;
  characters = normalizeCharacterRoster(characters);
  const style = effectiveStyleAnchor.value;
  const character_anchor = syncRosterToCharacterAnchor(characters, style);
  if (lv.series_id && activeSeriesDetail.value?.id === lv.series_id) {
    const seriesChars = activeSeriesDetail.value.state.characters ?? [];
    const persisted = persistEpisodeCastEdits(characters, lv.cast, seriesChars);
    setEpisodeWithChapterSync({
      ...lv,
      characters: persisted.characters,
      cast: persisted.cast,
      character_anchor,
    });
    return;
  }
  setEpisodeWithChapterSync({
    ...lv,
    characters,
    cast: characters.map((ch) => ({
      character_id: ch.id,
      source: 'episode' as const,
      default_look_id: ch.default_look_id,
    })),
    character_anchor,
  });
}

function onUpdateStyleAnchor(styleAnchor: string) {
  const lv = episode.value;
  if (!lv) return;
  const character_anchor = syncRosterToCharacterAnchor(effectiveCharacters.value, styleAnchor);
  if (lv.series_id && activeSeriesDetail.value?.id === lv.series_id) {
    const st = { ...activeSeriesDetail.value.state, style_anchor: styleAnchor };
    activeSeriesDetail.value = { ...activeSeriesDetail.value, state: st };
    setEpisodeWithChapterSync({
      ...lv,
      style_anchor: styleAnchor,
      character_anchor,
    });
    scheduleSeriesPersist();
    return;
  }
  setEpisodeWithChapterSync({
    ...lv,
    style_anchor: styleAnchor,
    character_anchor,
  });
}

function onUpdateVisual(index: number, value: string) {
  const lv = episode.value;
  if (!lv) return;
  const scene = value.trim();
  const shotsNext = lv.shots.map((s, i) => {
    if (i !== index) return s;
    const next = { ...s, visual_prompt: scene };
    if (s.segment_role === 'face_anchor') {
      next.anchor_visual_prompt = scene;
    } else {
      next.start_visual_prompt = scene;
    }
    return invalidateStructuredShotForReview(s, lv.script_pipeline?.shot_list?.find((row) => row.shot_id === s.id), {
      visual_prompt: scene, start_visual_prompt: s.segment_role === 'face_anchor' ? s.start_visual_prompt : scene,
      anchor_visual_prompt: s.segment_role === 'face_anchor' ? scene : s.anchor_visual_prompt,
      visual_action: scene,
    });
  });
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function onUpdateMotion(index: number, value: string) {
  const lv = episode.value;
  if (!lv) return;
  const motion = value;
  const shotsNext = lv.shots.map((s, i) =>
    i === index
      ? invalidateStructuredShotForReview(s, lv.script_pipeline?.shot_list?.find((row) => row.shot_id === s.id), {
        motion_prompt: motion,
        video_prompt: motion,
      })
      : s,
  );
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function onUpdateCastLooks(index: number, castLooks: LongVideoShotCastLook[]) {
  const lv = episode.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) => {
    if (i !== index) return s;
    return invalidateShotArtifactsOnBindingChange(s, { ...s, cast_looks: castLooks });
  });
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function onUpdateSceneLook(index: number, sceneLook: LongVideoShotSceneLook | undefined) {
  const lv = episode.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) => {
    if (i !== index) return s;
    const next = { ...s };
    if (sceneLook) next.scene_look = sceneLook;
    else delete next.scene_look;
    return invalidateShotArtifactsOnBindingChange(s, next);
  });
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function onUpdateDuration(index: number, value: number) {
  const lv = episode.value;
  if (!lv) return;
  const sec = Math.max(1, Number(value) || 5);
  const shotsNext = lv.shots.map((s, i) =>
    i === index ? markShotStalePreservingTakes({ ...s, duration_sec: sec }) : s,
  );
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function onUpdateChainMode(index: number, value: LongVideoChainMode) {
  const lv = episode.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) => {
    if (i !== index) return s;
    const stored = value === lv.chain_mode ? undefined : value;
    if (stored === s.chain_mode) return s;
    return invalidateSegmentAsset({ ...s, chain_mode: stored });
  });
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function shotExpandCastLooksText(shot: (typeof shots.value)[number]): string {
  const chars = effectiveCharacters.value;
  const lines: string[] = [];
  for (const binding of shot.cast_looks ?? []) {
    const ch = chars.find((c) => c.id === binding.character_id);
    if (!ch) continue;
    const look = ch.looks.find((lk) => lk.id === binding.look_id) ?? ch.looks[0];
    const body = (look?.body || '').trim();
    lines.push(`${ch.name}${look?.label ? `（${look.label}）` : ''}${body ? `：${body}` : ''}`);
  }
  return lines.join('\n');
}

function shotExpandSceneContext(shot: (typeof shots.value)[number]): {
  locationName?: string;
  locationBody?: string;
} {
  const binding = shot.scene_look;
  if (!binding?.scene_id) return {};
  const sc = effectiveScenes.value.find((s) => s.id === binding.scene_id);
  if (!sc) return {};
  const look = sc.looks.find((lk) => lk.id === binding.look_id) ?? sc.looks[0];
  return {
    locationName: sc.name,
    locationBody: look ? sceneEnvironmentForPrompt(look, uiLocale.value.startsWith('zh') ? 'zh' : 'en') : undefined,
  };
}

/** Prefer pipeline analysis beats; fall back to chapter scene_beats. Never full script. */
function shotExpandBeatContext(shot: (typeof shots.value)[number]) {
  const fromPipe = flattenExpandBeatsFromPipeline(activeScriptPipeline.value);
  const flat =
    fromPipe.length > 0
      ? fromPipe
      : flattenExpandBeatsFromChapter(episode.value?.chapter_analysis?.scene_beats);
  return resolveExpandBeatsAround(flat, shot.narrative_beat_index);
}

async function onPolishMotion(index: number) {
  const lv = episode.value;
  if (!lv) return;
  const shot = lv.shots[index];
  if (!shot) return;

  const motion = shotVideoPrompt(shot);
  const seed = motion || shotKeyframeText(shot);
  if (!seed.trim()) {
    toast.warning($tt('video.longVideoPolishNeedContext'));
    return;
  }

  const sceneCtx = shotExpandSceneContext(shot);
  const beatCtx = shotExpandBeatContext(shot);
  motionPolishing.value = true;
  try {
    const enhanced = (
      await expandVideoPromptViaChat({
        seed,
        styleAnchor: effectiveStyleAnchor.value,
        shotSize: shot.shot_size,
        cameraMovement: shot.camera_movement,
        durationSec: shot.duration_sec,
        dialogue: shot.dialogue,
        continuityNotes: shot.continuity_notes,
        locationName: sceneCtx.locationName,
        locationBody: sceneCtx.locationBody,
        currentBeat: beatCtx.currentBeat,
        prevBeat: beatCtx.prevBeat,
        nextBeat: beatCtx.nextBeat,
        locale: uiLocale.value,
        model: effectiveScriptParseLlmModel.value?.trim() || undefined,
      })
    ).trim();
    if (enhanced) onUpdateMotion(index, enhanced);
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('create.enhanceFailed', { msg }));
  } finally {
    motionPolishing.value = false;
  }
}

async function onPolishVisual(index: number) {
  const lv = episode.value;
  if (!lv) return;
  const shot = lv.shots[index];
  const prompt = shot ? shotKeyframeText(shot) : '';
  if (!prompt.trim()) return;

  const sceneCtx = shotExpandSceneContext(shot);
  const beatCtx = shotExpandBeatContext(shot);
  visualPolishing.value = true;
  try {
    const enhanced = (
      await expandKeyframePromptViaChat({
        seed: prompt,
        styleAnchor: effectiveStyleAnchor.value,
        castLooks: shotExpandCastLooksText(shot),
        shotSize: shot.shot_size,
        cameraAngle: shot.camera_angle,
        continuityNotes: shot.continuity_notes,
        locationName: sceneCtx.locationName,
        locationBody: sceneCtx.locationBody,
        currentBeat: beatCtx.currentBeat,
        locale: uiLocale.value,
        model: effectiveScriptParseLlmModel.value?.trim() || undefined,
      })
    ).trim();
    if (enhanced) onUpdateVisual(index, enhanced);
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('create.enhanceFailed', { msg }));
  } finally {
    visualPolishing.value = false;
  }
}

function openFinalInGallery() {
  const id = episode.value?.final_asset_id;
  if (!id) return;
  window.open(`/api/assets/${encodeURIComponent(id)}/file`, '_blank', 'noopener,noreferrer');
}

function onAddKeyframe() {
  const lv =
    episode.value ||
    defaultLongVideoEpisode({
      keyframe_model: defaultKeyframeModel.value,
      segment_video_model: defaultSegmentModel.value,
      title: episodeTitle.value,
    });
  const id = nextShotId(lv.shots);
  const shotsNext = [...lv.shots, createEmptyShot(lv.shots.length, id)];
  longVideoEpisode.setEpisode({
    ...lv,
    shots: shotsNext,
    selection: { kind: 'segment', index: shotsNext.length - 1 },
  });
}

function onInsertKeyframeBefore(index: number) {
  const lv = episode.value;
  if (!lv) return;
  const id = nextShotId(lv.shots);
  const { shots: shotsNext, newIndex } = insertKeyframeBefore(lv.shots, index, id);
  longVideoEpisode.setEpisode({
    ...lv,
    shots: shotsNext,
    selection: { kind: 'segment', index: newIndex },
  });
}

function onInsertKeyframeAfter(index: number) {
  const lv = episode.value;
  if (!lv) return;
  const id = nextShotId(lv.shots);
  const { shots: shotsNext, newIndex } = insertKeyframeAfter(lv.shots, index, id);
  longVideoEpisode.setEpisode({
    ...lv,
    shots: shotsNext,
    selection: { kind: 'segment', index: newIndex },
  });
}

async function onRemoveKeyframe(index: number) {
  const lv = episode.value;
  if (!lv) return;
  if (lv.shots.length <= MIN_LONG_VIDEO_KEYFRAMES) {
    toast.warning($tt('video.longVideoRemoveKeyframeMin'));
    return;
  }

  const n = index + 1;
  const isFirst = index === 0;
  const isLast = index === lv.shots.length - 1;

  if (removeKeyframeNeedsConfirm(lv.shots, index)) {
    let body: string;
    if (isFirst) {
      body = $tt('video.longVideoRemoveKeyframeConfirmFirst', { n });
    } else if (isLast) {
      body = $tt('video.longVideoRemoveKeyframeConfirmLast', { n });
    } else {
      body = $tt('video.longVideoRemoveKeyframeConfirmMiddle', {
        n,
        from: index,
        to: index + 2,
      });
    }
    try {
      await confirm(body, $tt('video.longVideoRemoveKeyframeConfirmTitle'), { type: 'warning' });
    } catch {
      return;
    }
  }

  const result = removeKeyframeAt(lv.shots, index);
  if (!result) return;
  longVideoEpisode.setEpisode({
    ...lv,
    shots: result.shots,
    selection: result.selection,
  });
}

function onClearKeyframe(index: number) {
  const lv = episode.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) =>
    i === index ? { ...s, keyframe_asset_id: undefined, status: 'draft' as const } : s,
  );
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function onClearSegment(index: number) {
  const lv = episode.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) => {
    if (i !== index) return s;
    const next = { ...s, segment_asset_id: undefined };
    if (next.status === 'segment_ready') {
      next.status = next.keyframe_asset_id ? ('keyframe_ready' as const) : ('draft' as const);
    }
    return next;
  });
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function onPickKeyframeGallery(index: number) {
  keyframePickIndex.value = index;
  showKeyframePicker.value = true;
}

function onKeyframeAssetPick(payload: { path: string }) {
  const index = keyframePickIndex.value;
  showKeyframePicker.value = false;
  keyframePickIndex.value = null;
  if (index == null) return;
  const assetId = assetIdFromGalleryPath(payload.path);
  if (!assetId) return;
  const lv = episode.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) =>
    i === index
      ? pushShotTake(s, {
          kind: 'keyframe',
          asset_id: assetId,
          prompt: shotKeyframeText(s),
          note: 'gallery_pick',
        })
      : s,
  );
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function markShotGenerationError(index: number, message: string) {
  const lv = episode.value;
  if (!lv?.shots[index]) return;
  const shotsNext = lv.shots.map((shot, i) => i === index ? { ...shot, status: 'failed' as const, error: message } : shot);
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function clearFailedGenerationRun(index: number, kind: 'keyframe' | 'segment') {
  failedGenerationRuns.value = failedGenerationRuns.value.filter((row) => row.index !== index || row.kind !== kind);
}

function clearShotGenerationError(index: number) {
  const lv = episode.value;
  const shot = lv?.shots[index];
  if (!lv || !shot?.error) return;
  const shotsNext = lv.shots.map((row, i) => i === index ? {
    ...row,
    status: row.segment_asset_id ? 'segment_ready' as const : row.keyframe_asset_id ? 'keyframe_ready' as const : 'draft' as const,
    error: undefined,
  } : row);
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

function waitForImageTask(jobId: string): Promise<{ assetId: string | null }> {
  // Job state is server-owned; the reconciler ingests + projects the asset.
  return waitForJobAsset(jobId);
}

async function onGenerateKeyframe(index: number): Promise<boolean> {
  const lv = episode.value;
  if (!lv) return false;
  const shot = lv.shots[index];
  const keyframeText = shotKeyframeText(shot);
  if (!shotNeedsKeyframe(shot)) {
    toast.warning($tt('video.longVideoSegmentTailFrameNoKeyframe'));
    return false;
  }
  if (!keyframeText.trim()) {
    toast.warning($tt('studio.enterPrompt'));
    return false;
  }
  if (composeMode.value === 'img2img') {
    toast.error($tt('video.longVideoKeyframeImg2imgUnsupported'));
    return false;
  }

  const scene = shotCastMatchText(shot);
  const snap = workspaceSnapshot.value;
  const chars = snap?.characters ?? effectiveCharacters.value;
  const scenes = snap?.scenes ?? effectiveScenes.value;
  if (activeScriptPipeline.value && !blueprintApproved.value) {
    toast.warning($tt('video.longVideoPipeNeedBlueprint'));
    return false;
  }
  const castScope = castReferenceScope(
    shot.first_frame_visibility,
    shot.segment_role,
    shot.is_establishing_empty,
  );
  const refBindings = buildKeyframeReferenceBindings(
    chars,
    shot.cast_looks ?? [],
    scene,
    castScope,
    shot.scene_look,
    scenes,
    effectiveProps.value,
    shot.prop_ids ?? [],
    { shotSize: shot.shot_size, visibility: shot.first_frame_visibility },
  );
  const keyframeModelRow = registryStore.registry?.models?.[keyframeModelId.value] as
    | Record<string, unknown>
    | undefined;
  const refErr = validateReferenceRequirement(refBindings.length, keyframeModelRow);
  if (refErr) {
    toast.error(refErr);
    return false;
  }
  const { ids: castRefIds, capped: refsCapped } = capReferenceAssetIds(
    refBindings.map((b) => b.asset_id),
    keyframeModelRow,
  );
  if (refsCapped) {
    toast.warning($tt('video.longVideoReferenceCapApplied'));
  }

  const p = keyframeComposeParams;
  const modelStr = keyframeModelId.value;
  const adapters = mergeKeyframeLoraAdapters(
    p.lora ? [{ id: String(p.lora), weight: Number(p.lora_scale) || 0.8 }] : [],
    chars,
    shot.cast_looks ?? [],
    scene,
    lv.character_lora_id,
    Number(p.lora_scale) || 0.8,
  );

  let control_asset_id: string | null = null;
  if (p.controlnet) {
    try {
      control_asset_id = resolveControlAssetId(keyframeControlImage.value, {
        assetRequired: $tt('canvas.controlImageAssetRequired'),
        required: $tt('canvas.controlImageRequired'),
      });
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      toast.warning(msg);
      return false;
    }
  }

  const locale = uiLocale.value.startsWith('zh') ? 'zh' : 'en';
  const castNegative = locale === 'zh' ? KEYFRAME_CAST_NEGATIVE_ZH : KEYFRAME_CAST_NEGATIVE_EN;
  const negativePrompt = [p.negative_prompt, castRefIds.length ? castNegative : '']
    .filter(Boolean)
    .join(', ');

  const meta = withEpisodeMetadata({
    long_video_shot_id: shot.id,
    long_video_phase: 'keyframe',
  });
  if (snap?.revisions && Object.keys(snap.revisions).length) {
    meta.long_video_asset_revisions = JSON.stringify(snap.revisions);
  }
  if (shot.cast_looks?.length) {
    meta.long_video_cast_looks = JSON.stringify(shot.cast_looks);
  }
  if (shot.scene_look) {
    meta.long_video_scene_look = JSON.stringify(shot.scene_look);
  }
  if (refBindings.length) {
    meta.long_video_reference_bindings = serializeReferenceBindings(
      refBindings.slice(0, castRefIds.length),
    );
  }
  if (shot.first_frame_strategy === 't2i_from_grounding' || shot.first_frame_strategy === 'scene_composite') {
    const grounded = resolveSceneForShot(lv, shot, scenes);
    Object.assign(meta, buildKeyframeGroundingMetadata(shot, grounded));
  }
  if (p.scheduler) meta.scheduler = p.scheduler;

  const inpSrc = resolveInpaintAssetId(keyframeInpaintSourceImage.value);
  const inpMsk = resolveInpaintAssetId(keyframeInpaintMaskImage.value);
  const enhCommon = {
    parameters: keyframeModelConfig.value?.parameters as Record<string, unknown> | undefined,
    params: p,
    controlnet: String(p.controlnet || ''),
    controlAssetId: control_asset_id,
    controlnetStrength: Number(p.controlnet_strength) || 0.8,
    inpaintSourceId: inpSrc,
    inpaintMaskId: inpMsk,
  };

  const seedNum = p.seed ? parseInt(String(p.seed), 10) : null;
  const targetPixels = outputSizePixels.value;
  const keyframeSize = imageSizeForTarget(
    keyframeModelConfig.value?.parameters as Record<string, unknown> | undefined,
    targetPixels,
  );
  const { width, height } = parseSizeValue(keyframeSize) ?? targetPixels;
  const t2iPrompt = keyframeGenerationPrompt(keyframeText, keyframeContextForShot(shot), {
    referenceBindings: orderBindingsByAssetIds(refBindings, castRefIds),
  });

  clearShotGenerationError(index);
  keyframeGeneratingIndex.value = index;
  try {
    await ensureEpisodeSavedForGeneration();
    const inference: Record<string, unknown> = {
      mode: castRefIds.length ? 'i2i' : 't2i',
      size: `${width}x${height}`,
      n: 1,
      steps: p.steps,
      guidance: p.guidance,
      seed: seedNum,
      adapters,
      priority: 'normal',
    };
    if (castRefIds.length) inference.reference_asset_ids = castRefIds;
    const genEnh = appendZImageEnhancementFields(inference, enhCommon);
    if (!genEnh.ok) throw new Error($tt('create.inpaintPairRequired'));
    appendImageInferenceFields(
      inference,
      p as Record<string, unknown>,
      keyframeModelConfig.value?.parameters as Record<string, unknown> | undefined,
    );
    // : keyframe T2I/I2I stays per-shot; the legacy render-plan staging wrapper is gone.
    const genBody: Record<string, unknown> = {
      model: modelStr,
      prompt: t2iPrompt,
      ...(negativePrompt ? { negative_prompt: negativePrompt } : {}),
      ...inference,
      metadata: meta,
    };
    const submitRes = await api.gen.createImageGeneration(genBody);

    const tid = taskIdFromSubmitResponse(submitRes);
    if (!tid) throw new Error('no job id');
    const { assetId } = await waitForImageTask(tid);
    if (!assetId) throw new Error('no asset');
    const latest = episode.value ?? lv;
    const shotsNext = latest.shots.map((s, i) =>
      i === index
        ? pushShotTake(s, {
            kind: 'keyframe',
            asset_id: assetId,
            model: modelStr,
            seed: seedNum ?? undefined,
            prompt: t2iPrompt,
            negative_prompt: negativePrompt || undefined,
            reference_asset_ids: castRefIds.length ? castRefIds : undefined,
            input_revision: snap?.revisions,
          })
        : s,
    );
    longVideoEpisode.setEpisode({ ...latest, shots: shotsNext });
    const nextWarnings = { ...consistencyWarnings.value };
    delete nextWarnings[index];
    consistencyWarnings.value = nextWarnings;
    try {
      await loadGallery(true);
    } catch {
      /* gallery refresh must not fail the generation flow */
    }
    clearFailedGenerationRun(index, 'keyframe');
    toast.success($tt('video.longVideoKeyframeDone'));
    return true;
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    markShotGenerationError(index, msg);
    toast.error($tt('studio.genFailed', { msg }));
    return false;
  } finally {
    if (keyframeGeneratingIndex.value === index) {
      keyframeGeneratingIndex.value = null;
    }
  }
}

function markSegmentPending(index: number) {
  const next = new Set(segmentGeneratingIndices.value);
  next.add(index);
  segmentGeneratingIndices.value = next;
}

function unmarkSegmentPending(index: number) {
  const next = new Set(segmentGeneratingIndices.value);
  next.delete(index);
  segmentGeneratingIndices.value = next;
}

function applySegmentGenerationResult(index: number, shotId: string, assetId: string) {
  const lv = episode.value;
  if (!lv?.shots[index] || lv.shots[index].id !== shotId) return;
  const shotsNext = lv.shots.map((s, i) =>
    i === index
      ? pushShotTake(s, {
          kind: 'segment',
          asset_id: assetId,
          prompt: shotVideoPrompt(s),
          chain_mode: effectiveShotChainMode(s, lv.chain_mode),
          model: s.generation_model,
          seed: s.generation_seed,
        })
      : s,
  );
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
  clearFailedGenerationRun(index, 'segment');
  void extractAndBindPrevTailFrame(index, shotId, assetId);
}

/** Extract real last frame from completed segment for last_frame chain continuity. */
async function extractAndBindPrevTailFrame(
  index: number,
  shotId: string,
  segmentAssetId: string,
) {
  try {
    const frame = await api.gen.extractLastFrame(segmentAssetId);
    const frameId = String((frame as { id?: string }).id || '').trim();
    if (!frameId) return;
    const lv = episode.value;
    if (!lv?.shots[index] || lv.shots[index].id !== shotId) return;
    const shotsNext = lv.shots.map((s, i) => {
      if (i === index) {
        return { ...s, end_frame_asset_id: frameId };
      }
      if (i === index + 1) {
        const nextMode = effectiveShotChainMode(s, lv.chain_mode);
        if (nextMode === 'last_frame' || s.start_frame_mode === 'prev_segment_tail') {
          return {
            ...s,
            start_frame_asset_id: frameId,
            prev_tail_frame_asset_id: frameId,
          };
        }
      }
      return s;
    });
    longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.warning($tt('video.longVideoTailFrameExtractFailed', { msg }));
  }
}

// ---- ShotGroup media execution (the only video path; no per-shot slots) ----

async function ensureFilmProviders(): Promise<FilmSettingsPayload> {
  if (filmProvidersSettings.value) return filmProvidersSettings.value;
  const settings = await api.settings.getFilmSettings();
  filmProvidersSettings.value = settings;
  return settings;
}

// Read-only server compile shown in the storyboard so the operator sees the
// exact ShotGroup request (dialogue included) before any spend.
const omniGroupPreviews = ref<MediaGroupPreview[]>([]);
const omniPreviewError = ref('');
const omniMediaBoards = ref<GroupMediaBoard[]>([]);
const acceptingTakeId = ref('');

/** Production snapshot state (animatic / music bed) — server-authoritative. */
const productionState = ref<Record<string, unknown> | null>(null);
async function refreshProductionState() {
  const episodeId = episode.value?.episode_id;
  if (!episodeId || !blueprintApproved.value) { productionState.value = null; return; }
  try {
    const snapshot = await api.production.get(episodeId);
    productionState.value = snapshot.state ?? null;
  } catch {
    productionState.value = null;
  }
}

/** Direction-layer BGM suggestions for the delivery music-bed selector. */
const characterNameMap = computed(() => new Map(effectiveCharacters.value.map((row) => [row.id, row.name])));
const shotMusicNotes = computed(() =>
  shots.value.flatMap((shot) => {
    const note = shot.audio_plan?.music_note?.trim();
    return note ? [{ shot_id: shot.id, note }] : [];
  }),
);

async function onCastVoicePreset(payload: {
  characterId: string;
  presetId: string;
  description: string;
}) {
  const patch = {
    voice_preset_id: payload.presetId,
    voice_description: payload.description,
  };
  const selected = effectiveCharacters.value.find((character) => character.id === payload.characterId);
  if (selected?.source === 'series' && activeSeriesDetail.value) {
    const detail = activeSeriesDetail.value;
    const characters = (detail.state.characters ?? []).map((character) =>
      character.id === payload.characterId ? { ...character, ...patch } : character,
    );
    activeSeriesDetail.value = { ...detail, state: { ...detail.state, characters } };
    await persistActiveSeries();
    return;
  }
  onUpdateCharacters(normalizeCharacterRoster(effectiveCharacters.value).map((character) =>
    character.id === payload.characterId ? { ...character, ...patch } : character,
  ));
}

async function onCastVoiceBind(payload: {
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
  const patch = {
    voice_id: payload.voiceId,
    voice_preset_id: payload.voicePresetId,
    voice_model_ref: payload.modelRef,
    voice_vendor_id: payload.vendorVoiceId,
    voice_timbre: payload.timbre,
    voice_label: payload.voiceLabel,
    voice_description: payload.voiceDescription,
    voice_sample_asset_id: payload.voiceSampleAssetId,
    voice_sample_text: payload.voiceSampleText,
    voice_sample_duration_sec: payload.voiceSampleDurationSec,
  };
  const selected = effectiveCharacters.value.find((character) => character.id === payload.characterId);
  if (selected?.source === 'series' && activeSeriesDetail.value) {
    const detail = activeSeriesDetail.value;
    const characters = (detail.state.characters ?? []).map((character) =>
      character.id === payload.characterId ? { ...character, ...patch } : character,
    );
    activeSeriesDetail.value = { ...detail, state: { ...detail.state, characters } };
    await persistActiveSeries();
    return;
  }
  const characters = normalizeCharacterRoster(effectiveCharacters.value).map((character) =>
    character.id === payload.characterId ? { ...character, ...patch } : character,
  );
  onUpdateCharacters(characters);
}

async function onCastVoiceBound() {
  const episodeId = episode.value?.episode_id;
  if (episodeId) await loadSavedEpisode(episodeId, { silent: true });
}
const selectedMediaBoard = computed(() => {
  const preview = omniPreviewForSelection.value;
  return preview ? omniMediaBoards.value.find((board) => board.group_id === preview.group_id) ?? null : null;
});
async function refreshMediaCandidates() {
  const episodeId = episode.value?.episode_id;
  if (!episodeId || !blueprintApproved.value) { omniMediaBoards.value = []; return; }
  try {
    const result = await api.production.mediaCandidates(episodeId);
    omniMediaBoards.value = result.groups ?? [];
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : String(e));
  }
}
async function onAcceptGroupTake(takeId: string) {
  const board = selectedMediaBoard.value;
  const episodeId = episode.value?.episode_id;
  if (!board || !episodeId || acceptingTakeId.value) return;
  acceptingTakeId.value = takeId;
  try {
    await api.production.mediaAcceptGroup(episodeId, board.group_id, { take_id: takeId, approved_by: 'workbench' });
    // Accepting can unblock or stale the shot that continues from this one.
    await refreshOmniGroupPreviews();
    toast.success(uiLocale.value.startsWith('zh') ? '已选择用于成片的 Take' : 'Take accepted for the final cut');
  } catch (e: unknown) { toast.error(e instanceof Error ? e.message : String(e)); }
  finally { acceptingTakeId.value = ''; }
}
let omniPreviewToken = 0;
const compilingGroups = ref(false);
const stillBusy = ref(false);
const animaticAssetId = ref('');
const animaticWarnings = ref<string[]>([]);

async function onGenerateStills(groupIds?: string[]) {
  const episodeId = episode.value?.episode_id;
  if (!episodeId || stillBusy.value) return;
  const targets = groupIds
    ?? omniGroupPreviews.value.filter((group) => !group.still_asset_ref).map((group) => group.group_id);
  stillBusy.value = true;
  const failed: string[] = [];
  try {
    await api.production.mediaCompile(episodeId, {
      model_profile: String(omniVideoModelRef.value || '').trim(),
      style_anchor: effectiveStyleAnchor.value,
      output_size: episodeOutputSize.value,
    });
    for (const groupId of targets) {
      try {
        await api.production.createStill(episodeId, groupId, {
          style_anchor: effectiveStyleAnchor.value,
          output_size: episodeOutputSize.value,
        });
        await refreshOmniGroupPreviews();
      } catch (e: unknown) {
        failed.push(`${groupId}: ${e instanceof Error ? e.message : String(e)}`);
      }
    }
    if (failed.length) toast.error(failed.join('\n'));
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : String(e));
  } finally {
    stillBusy.value = false;
  }
}

async function onApproveStills(groupIds?: string[], approved = true) {
  const episodeId = episode.value?.episode_id;
  if (!episodeId) return;
  try {
    await api.production.approveStills(episodeId, { group_ids: groupIds, approved });
    await refreshOmniGroupPreviews();
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : String(e));
  }
}

async function onRenderAnimatic() {
  const episodeId = episode.value?.episode_id;
  if (!episodeId || stillBusy.value) return;
  stillBusy.value = true;
  try {
    const animatic = await api.production.renderAnimatic(episodeId);
    animaticWarnings.value = animatic.warnings;
    animaticAssetId.value = animatic.asset_id;
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : String(e));
  } finally {
    stillBusy.value = false;
  }
}

// Compiled group records lag behind a changed cut (for example after a new
// parse). Surface that as an explicit action instead of silently recompiling.
const groupsNeedCompile = computed(() => {
  if (!blueprintApproved.value) return false;
  const previews = omniGroupPreviews.value;
  if (!previews.length) return false;
  const board = new Set(omniMediaBoards.value.map((g) => g.group_id));
  if (board.size !== previews.length) return true;
  return previews.some((g) => !board.has(g.group_id));
});

async function compileOmniGroups() {
  const lv = episode.value;
  if (!lv?.episode_id || compilingGroups.value) return;
  compilingGroups.value = true;
  try {
    await api.production.mediaCompile(lv.episode_id, {
      model_profile: String(omniVideoModelRef.value || '').trim(),
      style_anchor: effectiveStyleAnchor.value,
      output_size: episodeOutputSize.value,
    });
    await refreshMediaCandidates();
    await refreshOmniGroupPreviews();
    toast.success(uiLocale.value.startsWith('zh') ? '镜头组已按当前剪辑重新编译' : 'Shot groups recompiled for the current cut');
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : String(e));
  } finally {
    compilingGroups.value = false;
  }
}

async function refreshOmniGroupPreviews() {
  const lv = episode.value;
  if (!lv?.episode_id || !blueprintApproved.value) {
    omniGroupPreviews.value = [];
    omniPreviewError.value = '';
    return;
  }
    const token = ++omniPreviewToken;
    void refreshMediaCandidates();
    void refreshProductionState();
    try {
    const providers = await ensureFilmProviders();
    const modelRef = String(
      matchedSeriesState.value?.segment_video_model
      || providers.defaults?.video
      || profile.value?.segment_models[0]
      || '',
    ).trim();
    if (!modelRef.includes('/')) {
      omniGroupPreviews.value = [];
      return;
    }
    // Compile reads reference images from the episode's production bindings,
    // not from the editor state. Sync look/scene/prop inputs first so a newly
    // generated reference is part of this preview instead of a stale text-only
    // group that the model may not be able to execute.
    try {
      await bindEpisodeLookReferences(
        lv.episode_id,
        effectiveCharacters.value,
        effectiveScenes.value,
        activeScriptPipeline.value,
        effectiveProps.value,
      );
    } catch (e: unknown) {
      omniPreviewError.value = e instanceof Error ? e.message : String(e);
      return;
    }
    if (token !== omniPreviewToken) return;
    const { groups } = await api.production.mediaPreview(lv.episode_id, {
      model_profile: modelRef,
      style_anchor: effectiveStyleAnchor.value,
      output_size: episodeOutputSize.value,
    });
    if (token !== omniPreviewToken) return;
    omniGroupPreviews.value = groups;
    omniPreviewError.value = '';
  } catch (e: unknown) {
    if (token !== omniPreviewToken) return;
    omniGroupPreviews.value = [];
    omniPreviewError.value = e instanceof Error ? e.message : String(e);
  }
}

const omniPreviewForSelection = computed<MediaGroupPreview | null>(() => {
  if (!blueprintApproved.value || !omniGroupPreviews.value.length) return null;
  const sel = selection.value;
  if (!sel) return null;
  if (sel.kind === 'beat_group') {
    return omniGroupPreviews.value.find((group) => group.group_id === sel.groupId) ?? null;
  }
  if (sel.kind !== 'segment' && sel.kind !== 'clip') return null;
  const shotId = shots.value[sel.index]?.id;
  if (!shotId) return null;
  return omniGroupPreviews.value.find((g) => g.shot_ids.includes(shotId)) ?? null;
});

watch(
  () => episode.value?.episode_id,
  () => void refreshFailedRun().catch(() => { failedRun.value = null; }),
  { immediate: true },
);

watch(
  [() => episode.value?.episode_id, blueprintApproved, () => editorTab.value],
  () => {
    if (editorTab.value === 'storyboard') {
      void refreshOmniGroupPreviews();
      void resumeOmniIngestFromServer();
    }
  },
  { immediate: true },
);

interface OmniGroupRun {
  plan: OmniGroupPlan;  view?: MediaGroupView;
  taskId?: string;
  error?: string;
  done?: boolean;
  assetId?: string;
}

const omniGroupRuns = ref<OmniGroupRun[]>([]);
const failedGroupCount = computed(() => omniGroupRuns.value.filter((run) => run.error).length);
const selectedGroupRunError = computed(() => {
  const preview = omniPreviewForSelection.value;
  if (!preview) return '';
  return omniGroupRuns.value.find((run) => run.plan.group_id === preview.group_id)?.error || '';
});

// Generation is slow. Submit returns a `fjob_*` id and the server reconciler
// polls the provider + ingests the take; this timer only mirrors that state so
// the editor never blocks and still resumes after a reload.
let omniPollTimer: ReturnType<typeof setInterval> | null = null;
const omniPollBusy = ref(false);

function omniRunsPending(): OmniGroupRun[] {
  return omniGroupRuns.value.filter((run) => run.taskId && !run.error && !run.done);
}

function stopOmniPoll() {
  if (omniPollTimer) {
    clearInterval(omniPollTimer);
    omniPollTimer = null;
  }
}

onUnmounted(() => {
  stopOmniPoll();
});

function syncFailedGenerationRuns() {
  const lv = episode.value;
  const failed = omniGroupRuns.value.filter((run) => run.error);
  failedGenerationRuns.value = failed.flatMap((run) =>
    run.plan.shot_ids
      .map((id) => lv?.shots.findIndex((s) => s.id === id) ?? -1)
      .filter((idx) => idx >= 0)
      .map((idx) => ({ index: idx, kind: 'segment' as const })),
  );
}

async function pollOmniRunsOnce() {
  const lv = episode.value;
  if (!lv?.episode_id || omniPollBusy.value) return;
  const pending = omniRunsPending();
  if (!pending.length) {
    stopOmniPoll();
    return;
  }
  omniPollBusy.value = true;
  let settled = 0;
  try {
    // The server reconciler owns provider polling and take ingest. The editor
    // only reads the authoritative job state and the resulting take asset.
    const [board, jobsResponse] = await Promise.all([
      api.production.mediaCandidates(lv.episode_id),
      api.jobs.list({ episode_id: lv.episode_id, kind: 'video_group', limit: 100 }),
    ]);
    const boards = new Map((board.groups ?? []).map((group) => [group.group_id, group]));
    const latestJobs = new Map<string, Job>();
    for (const job of jobsResponse.jobs ?? []) {
      if (job.group_id && !latestJobs.has(job.group_id)) latestJobs.set(job.group_id, job);
    }
    for (const run of pending) {
      const groupId = run.plan.group_id;
      const group = boards.get(groupId);
      const job = latestJobs.get(groupId);
      if (job?.status === 'failed' || job?.status === 'cancelled') {
        run.error = job.error || job.status;
        settled += 1;
        continue;
      }
      const ready = job?.status === 'completed'
        || group?.status === 'media_ready'
        || group?.status === 'accepted'
        || Boolean(group?.accepted_take_id);
      if (!ready) continue;
      const assetId = jobAssetId(job) || boardTakeAssetId(group);
      if (assetId) {
        run.assetId = assetId;
        applyOmniGroupTake(run, assetId);
      }
      run.done = true;
      settled += 1;
    }
  } catch {
    /* a transient board/job read failure retries on the next tick */
  } finally {
    omniPollBusy.value = false;
  }
  if (settled) {
    await refreshMediaCandidates();
    void refreshOmniGroupPreviews();
    try {
      await loadGallery(true);
    } catch {
      /* gallery refresh is best-effort; the take is already in Film assets */
    }
    const failed = omniGroupRuns.value.filter((run) => run.error).length;
    const ok = omniGroupRuns.value.filter((run) => run.assetId).length;
    if (failed) {
      toast.error($tt('video.longVideoBatchFailed', { count: failed }));
    } else if (ok) {
      toast.success($tt('video.batchSubmitted', { count: ok }));
    }
    await saveEpisode();
  }
}

function jobAssetId(job?: Job): string {
  const ids = job?.result?.asset_ids;
  if (!Array.isArray(ids)) return '';
  return String(ids[0] ?? '').trim();
}

function boardTakeAssetId(group?: GroupMediaBoard): string {
  if (!group) return '';
  const take = group.takes.find((row) => row.accepted || row.selected) ?? group.takes[0];
  return String(take?.asset_id ?? '').trim();
}

function ensureOmniPoll() {
  if (omniPollTimer || !omniRunsPending().length) return;
  omniPollTimer = setInterval(() => {
    void pollOmniRunsOnce();
  }, 8000);
  void pollOmniRunsOnce();
}

/** Reattach to groups the server already owns after a reload or tab switch. */
async function resumeOmniIngestFromServer() {
  const lv = episode.value;
  if (!lv?.episode_id) return;
  try {
    const board = await api.production.mediaCandidates(lv.episode_id);
    const active = (board.groups ?? []).filter(
      (g) => g.status === 'generating' || g.status === 'media_ready',
    );
    if (!active.length) return;
    const known = new Map(omniGroupRuns.value.map((run) => [run.plan.group_id, run]));
    for (const group of active) {
      if (known.has(group.group_id)) continue;
      const plan = {
        group_id: group.group_id,
        scene_id: '',
        shot_ids: group.shot_ids ?? [],
        duration_sec: group.duration_sec ?? 0,
        reference_asset_refs: [] as string[],
        needs_audio_track: false,
      } satisfies OmniGroupPlan;
      omniGroupRuns.value.push({
        plan,
        taskId: group.group_id,
        done: group.status === 'media_ready' || Boolean(group.accepted_take_id),
      });
    }
    ensureOmniPoll();
  } catch {
    /* resume is best-effort; explicit compile still works */
  }
}

/** Compile → confirm → submit every deterministic ShotGroup; the server ingests. */
async function runOmniGroupGeneration(scopeShotIds?: string[], opts?: { retry?: boolean }): Promise<void> {
  const lv = episode.value;
  if (!lv?.episode_id) return;
  if (batchGroupGenerating.value) return;
  if (activeScriptPipeline.value && !blueprintApproved.value) {
    toast.warning($tt('video.longVideoPipeNeedBlueprint'));
    return;
  }
  batchGroupGenerating.value = true;
  try {
    const providers = await ensureFilmProviders();
    const modelRef = String(
      matchedSeriesState.value?.segment_video_model
      || providers.defaults?.video
      || profile.value?.segment_models[0]
      || '',
    ).trim();
    if (!modelRef || !modelRef.includes('/')) {
      throw new Error('no video model configured; set a profile_id/model_id video default in Settings');
    }
    // The server is the only grouping authority. Do not mirror BuildShotGroups
    // in the client: a stale mirror produces a group id that the server compile
    // never emitted, and submission silently fails before reaching a task.
    await bindEpisodeLookReferences(
      lv.episode_id,
      effectiveCharacters.value,
      effectiveScenes.value,
      activeScriptPipeline.value,
      effectiveProps.value,
    );
    const { groups } = await api.production.mediaCompile(lv.episode_id, {
      model_profile: modelRef,
      style_anchor: effectiveStyleAnchor.value,
      output_size: episodeOutputSize.value,
    });
    const { groups: planned } = await api.production.mediaPreview(lv.episode_id, {
      model_profile: modelRef,
      style_anchor: effectiveStyleAnchor.value,
      output_size: episodeOutputSize.value,
    });
    const plannedById = new Map(planned.map((group) => [group.group_id, group]));
    const requested = scopeShotIds?.length
      ? groups.filter((g) => g.shot_ids.some((id) => scopeShotIds.includes(id)))
      : groups;
    const blocked = requested.filter((g) => plannedById.get(g.group_id)?.pending_reason);
    const scoped = requested.filter((g) => !plannedById.get(g.group_id)?.pending_reason);
    if (!scoped.length && blocked.length) {
      toast.warning(`${blocked[0].group_id}: ${plannedById.get(blocked[0].group_id)?.pending_reason}`);
      return;
    }
    if (!scoped.length) {
      toast.info($tt('video.longVideoBatchNothingToDo'));
      return;
    }
    const totalSec = scoped.reduce((sum, g) => sum + g.duration_sec, 0);
    const billedSec = scoped.reduce(
      (sum, g) => sum + (plannedById.get(g.group_id)?.request?.requested_duration_sec ?? g.duration_sec),
      0,
    );
    const zh = uiLocale.value.startsWith('zh');
    const estimate = [
      `${scoped.length} ${zh ? '个镜头组' : 'shot groups'}`,
      `${zh ? '成片' : 'final'} ${totalSec.toFixed(1)}s`,
      `${zh ? '计费' : 'billed'} ${billedSec.toFixed(1)}s`,
      modelRef,
      ...(blocked.length
        ? [zh ? `另有 ${blocked.length} 组未就绪，不提交` : `${blocked.length} not ready, skipped`]
        : []),
    ].join(' · ');
    const retry = Boolean(opts?.retry);
    try {
      await confirm(
        estimate,
        retry ? (zh ? '重试生成镜头组' : 'Retry shot groups') : (zh ? '确认生成镜头组' : 'Generate shot groups'),
        {
          type: 'warning',
          confirmButtonText: retry ? (zh ? '重试' : 'Retry') : (zh ? '确认生成' : 'Generate'),
          cancelButtonText: zh ? '取消' : 'Cancel',
        },
      );
    } catch {
      return;
    }
    const plans: OmniGroupPlan[] = scoped.map((g) => ({
      group_id: g.group_id,
      scene_id: g.scene_id,
      shot_ids: g.shot_ids,
      duration_sec: g.duration_sec,
      reference_asset_refs: [],
      needs_audio_track: false,
    }));
    const runs: OmniGroupRun[] = plans.map((plan, index) => ({ plan, view: scoped[index] }));
    omniGroupRuns.value = runs;
    // Submit every group, then let the server reconciler poll + ingest. Waiting
    // here would freeze the editor for the whole render.
    for (const run of runs) {
      if (!run.view) {
        run.error = `group ${run.plan.group_id} missing from server compile`;
        continue;
      }
      if (run.view.status === 'generating' || run.view.status === 'media_ready' || run.view.status === 'accepted') {
        // A submitted group is already owned by a job (or an adopted legacy
        // task). Mirror its state instead of double-billing after a reload.
        run.taskId = run.view.group_id;
        run.done = run.view.status === 'media_ready' || run.view.status === 'accepted';
        continue;
      }
      if (run.view.status === 'pending_control_input') {
        run.error = run.view.pending_reason || 'waiting for control input';
        run.done = true;
        continue;
      }
      try {
        const submitted = await api.production.mediaSubmitGroup(lv.episode_id, run.plan.group_id, {
          model_profile: modelRef,
          style_anchor: effectiveStyleAnchor.value,
          output_size: episodeOutputSize.value,
        });
        const tid = taskIdFromSubmitResponse(submitted);
        if (!tid) throw new Error(submitted.error || 'no task id');
        run.taskId = tid;
      } catch (e: unknown) {
        run.error = e instanceof Error ? e.message : String(e);
      }
    }
    syncFailedGenerationRuns();
    void refreshOmniGroupPreviews();
    const queued = runs.filter((r) => r.taskId && !r.done).length;
    if (queued) {
      ensureOmniPoll();
      toast.success($tt('video.longVideoBatchQueued', { n: queued }));
    }
    if (!queued) {
      const failed = runs.filter((r) => r.error);
      if (failed.length) {
        toast.warning($tt('video.longVideoBatchPartial', { ok: runs.length - failed.length, fail: failed.length }));
      }
    }
  } catch (e: unknown) {
    toast.error($tt('studio.genFailed', { msg: e instanceof Error ? e.message : String(e) }));
  } finally {
    batchGroupGenerating.value = false;
  }
}

/** Bind the group take onto its member shots (preview only; EDL stays server-owned). */
function applyOmniGroupTake(run: OmniGroupRun, assetId: string) {
  const lv = episode.value;
  if (!lv) return;
  const memberIds = new Set(run.plan.shot_ids);
  const shotsNext = lv.shots.map((s) => {
    if (!memberIds.has(s.id)) return s;
    return pushShotTake(s, {
      kind: 'segment',
      asset_id: assetId,
      prompt: shotVideoPrompt(s),
      chain_mode: effectiveShotChainMode(s, lv.chain_mode),
      model: s.generation_model,
      seed: s.generation_seed,
      note: `shot_group:${run.plan.group_id}`,
    });
  });
  longVideoEpisode.setEpisode({ ...lv, shots: shotsNext });
}

async function onGenerateSegment(index: number) {
  const lv = episode.value;
  const shot = lv?.shots[index];
  if (!lv || !shot) return;
  await runOmniGroupGeneration([shot.id]);
}

async function onRetryFailedGeneration() {
  const ids = omniGroupRuns.value
    .filter((run) => run.error)
    .flatMap((run) => run.plan.shot_ids);
  if (!ids.length) return;
  await runOmniGroupGeneration(ids, { retry: true });
}

async function onUpdateGroupAudioMode(mode: string) {
  const lv = episode.value;
  const preview = omniPreviewForSelection.value;
  const episodeId = lv?.episode_id;
  if (!lv || !episodeId || !preview) return;
  const valid = ['native_audio', 'post_tts_lipsync_pending', 'silent'];
  if (!valid.includes(mode)) return;
  try {
    for (const shotId of preview.shot_ids) {
      await api.production.editShot(episodeId, shotId, { audio_mode: mode });
    }
    await loadSavedEpisode(episodeId, { silent: true });
    toast.success(uiLocale.value.startsWith('zh')
      ? '镜头组音频模式已更新'
      : 'Shot group audio mode updated');
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  }
}

async function onBatchGenerateGroup(groupId: string) {
  const ids = omniGroupPreviews.value.find((group) => group.group_id === groupId)?.shot_ids ?? [];
  if (!ids.length) {
    toast.warning($tt('video.longVideoBatchNothingToDo'));
    return;
  }
  await runOmniGroupGeneration(ids);
}

async function onBatchGenerateAllAnchors() {
  const lv = episode.value;
  if (!lv) return;
  const indices = allPendingAnchorKeyframeIndices(lv.shots);
  if (!indices.length) {
    toast.info($tt('video.longVideoBatchNothingToDo'));
    return;
  }
  batchGroupGenerating.value = true;
  try {
    for (const idx of indices) await onGenerateKeyframe(idx);
  } finally {
    batchGroupGenerating.value = false;
    await loadGallery(true);
  }
}

async function onBatchGenerateAllSegments() {
  await runOmniGroupGeneration();
}

function onInsertFaceAnchor(groupId: string) {
  const lv = episode.value;
  if (!lv) return;
  if (groupHasFaceAnchor(lv.shots, groupId)) {
    toast.warning($tt('video.longVideoAnchorAlreadyExists'));
    return;
  }
  const shotsNext = insertFaceAnchorIntoGroup(lv.shots, groupId);
  if (shotsNext === lv.shots) {
    toast.warning($tt('video.longVideoInsertAnchorFailed'));
    return;
  }
  const firstIdx = shotsNext.findIndex((s) => s.segment_group_id === groupId);
  longVideoEpisode.setEpisode({
    ...lv,
    shots: shotsNext,
    selection: firstIdx >= 0 ? { kind: 'segment', index: firstIdx } : lv.selection,
  });
  toast.success($tt('video.longVideoInsertAnchorDone'));
}

async function onResplitBeatGroup(groupId: string) {
  const lv = episode.value;
  if (!lv) return;
  try {
    await confirm($tt('video.longVideoResplitBeatConfirm'), $tt('video.longVideoResplitBeat'), {
      type: 'warning',
    });
  } catch {
    return;
  }
  const shotsNext = resplitBeatGroupRule(lv.shots, groupId);
  const firstIdx = shotsNext.findIndex((s) => s.segment_group_id === groupId);
  longVideoEpisode.setEpisode({
    ...lv,
    shots: shotsNext,
    selection: firstIdx >= 0 ? { kind: 'segment', index: firstIdx } : null,
  });
  toast.success($tt('video.longVideoResplitBeatDone'));
}

function applySeriesDetail(detail: LongVideoSeriesDetail) {
  activeSeriesDetail.value = {
    ...detail,
    state: defaultSeriesState(detail.state ?? {}),
  };
  setItem(DQ_STORAGE.LONG_VIDEO_SERIES_ID, detail.id);
}

async function loadSeriesDetail(seriesId: string) {
  if (!seriesId) {
    activeSeriesDetail.value = null;
    return;
  }
  const parent = props.seriesDetail;
  if (parent && parent.id === seriesId) {
    applySeriesDetail(parent);
    return;
  }
  try {
    const detail = await api.longVideo.getSeries(seriesId);
    applySeriesDetail(detail);
  } catch {
    activeSeriesDetail.value = null;
    toast.warning($tt('video.longVideoSeriesLoadFailed'));
  }
}

watch(
  () => props.seriesDetail,
  (detail) => {
    if (!detail?.id) return;
    if (episode.value?.series_id && episode.value.series_id !== detail.id) return;
    applySeriesDetail(detail);
  },
  { deep: true },
);

function scheduleSeriesPersist() {
  if (seriesPersistTimer) clearTimeout(seriesPersistTimer);
  seriesPersistTimer = setTimeout(() => {
    seriesPersistTimer = null;
    void persistActiveSeries();
  }, 800);
}

async function persistActiveSeries(): Promise<boolean> {
  const detail = activeSeriesDetail.value;
  if (!detail) return false;
  try {
    const saved = await api.longVideo.updateSeries(detail.id, {
      title: detail.title,
      state: detail.state,
    });
    if (activeSeriesDetail.value?.id === saved.id) {
      activeSeriesDetail.value = {
        ...saved,
        state: defaultSeriesState(saved.state ?? {}),
      };
    }
    return true;
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
    return false;
  }
}

async function flushBeforeSwitch(): Promise<void> {
  if (seriesPersistTimer) {
    clearTimeout(seriesPersistTimer);
    seriesPersistTimer = null;
    await persistActiveSeries();
  }
  await persistEpisodeToServer({ silent: true });
}

function applyServerEpisode(
  detail: { id: string; title: string; state: Partial<LongVideoEpisodeState> },
  opts?: { silent?: boolean },
) {
  const base = hydrateCharacterRoster(
    defaultLongVideoEpisode(detail.state),
    uiLocale.value.startsWith('zh') ? 'zh' : 'en',
  );
  // The server copy carries no open tab, so reloading the open episode keeps the current one.
  const openTab = episode.value?.episode_id === detail.id ? episode.value.editor_tab : undefined;
  setEpisodeWithChapterSync({
    ...base,
    editor_tab: openTab ?? base.editor_tab,
    episode_id: detail.id,
    title: detail.title || detail.state.title,
    series_id: detail.state.series_id,
    episode_number: detail.state.episode_number,
    cast: detail.state.cast ?? [],
    characters: detail.state.characters ?? [],
    scene_cast: detail.state.scene_cast ?? [],
    scenes: detail.state.scenes ?? [],
    selection: null,
  });
  syncOutputSizeForSegmentModel(detail.state.segment_video_model ?? defaultSegmentModel.value);
  resetKeyframeComposeDefaults();
  resetSegmentComposeDefaults();
  referenceImage.value = null;
  keyframeControlImage.value = null;
  keyframeInpaintSourceImage.value = null;
  keyframeInpaintMaskImage.value = null;
  consistencyWarnings.value = {};
  if (!opts?.silent) {
    toast.success($tt('video.longVideoEpisodeLoaded'));
  }
}

async function persistEpisodeToServer(opts: { silent?: boolean } = {}): Promise<boolean> {
  const lv = episode.value;
  if (!lv) return false;
  if (!lv.episode_id && !longVideoHasPersistableContent(lv)) {
    if (!opts.silent) {
      toast.warning($tt('video.longVideoSaveNothing'));
    }
    return false;
  }
  for (let i = 0; i < 50 && savingEpisode.value; i += 1) {
    await new Promise((r) => setTimeout(r, 40));
  }
  if (savingEpisode.value) return false;
  savingEpisode.value = true;
  const title = lv.title?.trim() || $tt('video.longVideoPageTitle');
  try {
    const state = episodeStateForServer({ ...lv, title });
    if (lv.episode_id) {
      const saved = await api.longVideo.updateEpisode(lv.episode_id, { title, state });
      patchEpisodeField('title', saved.title);
    } else if (lv.series_id) {
      const { episode: created } = await api.longVideo.createSeriesEpisode(lv.series_id, {
        title,
        state,
      });
      longVideoEpisode.patchEpisode({ episode_id: created.id, title: created.title });
      if (!opts.silent) {
        toast.success($tt('video.longVideoEpisodeCreated'));
      }
    } else {
      toast.warning($tt('video.longVideoStandaloneRemoved'));
      return false;
    }
    longVideoEpisode.persistNow();
    refreshWorkspaceNav();
    if (!opts.silent && lv.episode_id) {
      toast.success($tt('video.longVideoSaveEpisodeOk'));
    }
    return true;
  } catch (e: unknown) {
    if (!opts.silent) {
      const msg = e instanceof Error ? e.message : String(e);
      toast.error($tt('studio.error', { msg }));
    }
    return false;
  } finally {
    savingEpisode.value = false;
  }
}

function scenePromptFacts(sc: LongVideoScene, look: LongVideoSceneLook): {
  atmosphere?: string;
  baseLighting?: string;
  fixedProps: string[];
  anchors: string[];
} | undefined {
  const reg = (activeScriptPipeline.value?.entity_registry?.locations ?? []).find((row) => row.location_id === sc.id);
  const regLook = reg?.looks?.find((row) => row.look_id === look.id) ?? reg?.looks?.[0];
  const dressing = locationSceneFacts.value[sc.id]?.setDressing ?? [];
  const fixedProps = [...new Set([
    ...(regLook?.fixed_props ?? []),
    ...(look.fixed_props ?? []),
    ...dressing,
  ])].filter(Boolean);
  const anchors = [...new Set([...(regLook?.spatial_anchors ?? []), ...(look.spatial_anchors ?? [])])].filter(Boolean);
  const atmosphere = regLook?.atmosphere || look.atmosphere;
  const baseLighting = regLook?.base_lighting || look.base_lighting;
  if (!fixedProps.length && !anchors.length && !baseLighting && !atmosphere) return undefined;
  return { atmosphere, baseLighting, fixedProps, anchors };
}

const sceneHeadings = computed(() => Object.fromEntries(
  (activeScriptPipeline.value?.scene_index ?? []).map((scene) => [scene.scene_id, scene.heading]),
));

const sceneBindings = computed(() => {
  const out: Record<string, { locationId: string; lookId?: string }> = {};
  for (const [sceneId, artifact] of Object.entries(activeScriptPipeline.value?.scene_artifacts ?? {})) {
    const locationId = artifact?.breakdown?.location_id;
    if (!locationId) continue;
    out[sceneId] = { locationId, lookId: artifact?.breakdown?.location_look_id };
  }
  return out;
});

const locationSceneFacts = computed(() => {
  const out: Record<string, { props: string[]; setDressing: string[] }> = {};
  const artifacts = activeScriptPipeline.value?.scene_artifacts ?? {};
  const props = activeScriptPipeline.value?.entity_registry?.props ?? [];
  for (const [sceneId, art] of Object.entries(artifacts)) {
    const loc = art?.breakdown?.location_id;
    if (!loc) continue;
    const row = (out[loc] ??= { props: [], setDressing: [] });
    for (const prop of props) {
      if (!(prop.scene_ids ?? []).includes(sceneId) && !(prop.scene_ids ?? []).includes(loc)) continue;
      const name = String(prop.name ?? '').trim();
      if (name) row.props.push(name);
    }
  }
  return out;
});

async function onShotSaved() {
  const episodeId = episode.value?.episode_id;
  if (!episodeId) return;
  await loadSavedEpisode(episodeId, { silent: true });
  await refreshOmniGroupPreviews();
}

async function reconcileAuthoritativePipeline(
  detail: { id: string; state: Partial<LongVideoEpisodeState> },
  seriesId: string,
) {
  const pipe = detail.state.script_pipeline;
  if (!pipe?.script_id) return;
  try {
    const latest = await api.gen.scriptParseGetPipeline(detail.id);
    if (!latest.episode_state) throw new Error('authoritative episode projection missing');
    const fresh = await api.longVideo.getEpisode(detail.id);
    applyServerEpisode({ id: fresh.id, title: fresh.title, state: latest.episode_state }, { silent: true });
  } catch (e: unknown) {
    // Never silently fall back to a stale approved roster. The error remains
    // visible and the parse/review path can be retried by the user.
    toast.error(e instanceof Error ? e.message : String(e));
    if (seriesId !== activeSeriesDetail.value?.id) await loadSeriesDetail(seriesId);
  }
}

async function loadSavedEpisode(episodeId: string, opts?: { silent?: boolean }) {
  if (episode.value?.episode_id && episode.value.episode_id !== episodeId) {
    await flushBeforeSwitch();
  }
  try {
    const detail = await api.longVideo.getEpisode(episodeId);
    const sid = detail.state?.series_id;
    if (!sid) {
      // Standalone episodes are no longer supported — only episode → episode.
      toast.warning($tt('video.longVideoStandaloneRemoved'));
      await router.replace({ name: 'long_video_home' });
      return;
    }
    await loadSeriesDetail(sid);
    applyServerEpisode(detail, opts);
    await reconcileAuthoritativePipeline(detail, sid);
  } catch (e: unknown) {
    if (!opts?.silent) {
      toast.warning($tt('video.longVideoEpisodeLoadFailed'));
    }
    const msg = e instanceof Error ? e.message : String(e);
    if (!opts?.silent) toast.error($tt('studio.error', { msg }));
    throw e;
  }
}

async function saveEpisode() {
  const saved = await persistEpisodeToServer({ silent: false });
  if (saved && episode.value?.episode_id && blueprintApproved.value) {
    await bindEpisodeLookReferences(
      episode.value.episode_id,
      effectiveCharacters.value,
      effectiveScenes.value,
      activeScriptPipeline.value,
      effectiveProps.value,
    );
    await refreshOmniGroupPreviews();
  }
}

function buildSegmentAdapters() {
  const adapters: { id: string; weight: number }[] = [];
  if (segmentComposeParams.lora) {
    adapters.push({
      id: String(segmentComposeParams.lora),
      weight: Number(segmentComposeParams.lora_scale) || 1.0,
    });
  }
  return adapters;
}

async function runGenerationTask(submitRes: unknown) {
  const jobId = taskIdFromSubmitResponse(submitRes);
  if (!jobId) throw new Error('missing job id');
  generating.value = true;
  try {
    // The reconciler ingests the provider output into Film assets; waiting on
    // the job is enough — no browser-side ingest call and no provider polling.
    await waitForJob(jobId);
    toast.success($tt('studio.genComplete'));
  } finally {
    generating.value = false;
  }
}

async function onDeliveryRendered(result: Record<string, unknown>) {
  const assetId = String(result.asset_id || result.render_asset_id || '');
  if (assetId) longVideoEpisode.patchEpisode({ final_asset_id: assetId });
  await loadGallery(true);
}

async function bootstrapEpisodeFromRoute() {
  const episodeId = embeddedEpisodeId.value;
  if (!episodeId) {
    await router.replace({ name: 'long_video_home' });
    return;
  }
  try {
    await loadSavedEpisode(episodeId, { silent: true });
  } catch {
    toast.warning($tt('video.longVideoEpisodeLoadFailed'));
    await router.replace({ name: 'long_video_home' });
  }
}

onMounted(async () => {
  await loadRegistry();
  await bootstrapEpisodeFromRoute();
  syncOutputSizeForSegmentModel(segmentModelId.value);
  await loadGallery(true);
});

watch(
  () => embeddedEpisodeId.value,
  (pid, prev) => {
    if (pid && pid !== prev) void bootstrapEpisodeFromRoute();
  },
);

watch(segmentModelId, (modelId) => {
  syncOutputSizeForSegmentModel(modelId);
});

</script>
