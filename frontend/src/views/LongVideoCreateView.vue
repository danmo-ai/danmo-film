<template>
  <div class="copilot-page long-video-page long-video-page--episode" :class="{ 'long-video-page--embedded': embedded }">
    <div class="copilot-page__main">
      <header v-if="!embedded" class="lv-episode-header">
        <div class="lv-episode-header__identity">
          <button class="lv-episode-header__back" type="button" :aria-label="$tt('video.filmBackToSeries')" @click="openProjectSettings">
            <span aria-hidden="true">←</span>
          </button>
          <div>
            <span class="lv-episode-header__eyebrow">
              {{ activeSeriesDetail?.title || $tt('video.filmSeries') }}
              <template v-if="project?.season_number"> / {{ $tt('video.longVideoSeasonLabel', { n: project.season_number }) }}</template>
              <template v-if="project?.episode_number"> / {{ $tt('video.longVideoEpisodeTab', { n: project.episode_number }) }}</template>
            </span>
            <h1>{{ projectTitle || $tt('video.longVideoPageTitle') }}</h1>
          </div>
        </div>
        <div class="lv-episode-header__right">
          <button
            type="button"
            class="film-button film-button--text lv-episode-header__ctx-toggle"
            @click="contextCollapsed = !contextCollapsed"
          >
            {{ contextCollapsed ? $tt('video.filmExpandContext') : $tt('video.filmCollapseContext') }}
          </button>
        </div>
      </header>
      <div class="lv-editor-workspace-shell copilot-page__workspace-card">
        <div class="lv-workbench" :class="{ 'is-context-collapsed': embedded || contextCollapsed }">
          <aside class="lv-workbench__steps">
            <div v-if="embedded && project" class="lv-workbench__episode-title">
              <span v-if="project.season_number">{{ $tt('video.longVideoSeasonLabel', { n: project.season_number }) }}</span>
              <strong>{{ projectTitle || $tt('video.longVideoEpisodeTab', { n: project.episode_number || 1 }) }}</strong>
            </div>
            <LongVideoEditorTabs
              variant="rail"
              :model-value="editorTab"
              :workflow-stages="longVideoWorkflow.stages"
              :cast-count="effectiveCharacters.length"
              :scene-entity-count="effectiveScenes.length"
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
            <div v-if="awaitingFactsGate || (activeScriptPipeline && !shotsApproved)" class="lv-workbench__gates">
              <span class="lv-workbench__gates-label">{{ $tt('video.filmGatePending') }}</span>
              <button
                v-if="awaitingFactsGate"
                type="button"
                class="lv-workbench__gate"
                @click="onEditorTabChange('script')"
              >
                {{ $tt('video.longVideoPipeNeedFacts') }}
              </button>
              <button
                v-else-if="activeScriptPipeline && !shotsApproved"
                type="button"
                class="lv-workbench__gate"
                @click="openScriptReviewTaskCenter"
              >
                {{ uiLocale.startsWith('zh') ? '制作蓝图待确认' : 'Production blueprint needs review' }}
              </button>
            </div>
          </aside>

          <div class="lv-workbench__editor lv-editor-workspace">
          <div class="lv-editor-pane-host">
        <div v-show="editorTab === 'script'" class="lv-editor-pane lv-editor-pane--script">
          <LongVideoStoryArtifacts
            v-if="activeScriptPipeline"
            :pipeline="activeScriptPipeline"
            @open-shot="onOpenStoryboardShot"
          />
          <LongVideoBriefPanel
            ref="briefPanelRef"
            :script-text="scriptText"
            :chapter-title="project?.chapter_title ?? ''"
            :chapter-analysis="project?.chapter_analysis ?? null"
            :characters="effectiveCharacters"
            :script-parsed="scriptStepDone"
            :style-anchor="effectiveStyleAnchor"
            :parsing="isChapterAnalyzing"
            :parse-progress-phase="scriptParseProgressPhase"
            :parse-progress-message="scriptParseProgressMessage"
            :beat-regenerating-index="beatRegeneratingIndex"
            :generating-storyboard="isStoryboardGenerating"
            :parse-error="scriptParseError"
            :parse-blocked="scriptParseHardBlocked"
            :parse-blocked-reason="scriptParseHardBlockedReason"
            :script-pipeline="activeScriptPipeline"
            :series-episode="Boolean(project?.series_id)"
            :episode-exit="project?.episode_exit"
            :pipeline-approving="pipelineApproving"
            :pipeline-repairing="pipelineRepairing"
            :pipeline-applying-repair="pipelineApplyingRepair"
            :script-expanding="isScriptExpanding"
            :saving="savingProject"
            @update:script-text="onScriptTextChange"
            @update:chapter-title="patchProjectField('chapter_title', $event)"
            @update:chapter-analysis="onChapterAnalysisChange"
            @update:style-anchor="onUpdateStyleAnchor"
            @generate-storyboard="onGenerateStoryboard"
            @regenerate-beat="onRegenerateBeat"
            @clear-parse-blocked="clearParseBlocked"
            @approve-facts="onApprovePipelineFacts"
            @approve-blueprint="onApprovePipelineBlueprint"
            @approve-shots="onApprovePipelineShots"
            @update-episode-exit="onUpdateEpisodeExit"
            @resume-pipeline="onResumePipeline"
            @open-task-center="openScriptReviewTaskCenter"
            @expand-script="onScriptExpand"
            @parse-script="onScriptParse"
            @save="saveProject"
          />
        </div>

        <div v-show="editorTab === 'cast'" class="lv-editor-pane lv-editor-pane--cast">
          <LongVideoCastPanel
            :characters="effectiveCharacters"
            :visual-designs="activeScriptPipeline?.visual_designs ?? []"
            :output-size="projectOutputSize"
            :project-id="project?.project_id ?? ''"
            :series-linked="Boolean(project?.series_id)"
            :compatible-loras="keyframeCompatibleLoras"
            :portrait-generating-key="portraitGeneratingKey"
            :vision-backfill-key="visionBackfillKey"
            :batch-generating="batchPortraitGenerating"
            :saving="savingProject"
            @restore-series-master="onRestoreCharacterFromSeries"
            @promote-to-series="onPromoteCharacterToSeries"
            @promote-look-to-series="onPromoteCharacterLookToSeries"
            @update:characters="onUpdateCharacters"
            @save="saveProject"
            @generate-identity-front="onGenerateIdentityFront"
            @generate-identity-angle="onGenerateIdentityAngle"
            @pick-identity-gallery="onPickIdentityGallery"
            @clear-identity-view="onClearIdentityView"
            @generate-portrait="onGenerateWardrobeRef"
            @pick-portrait-gallery="onPickWardrobeGallery"
            @clear-portrait="onClearWardrobeRef"
            @vision-backfill="onVisionBackfillLook"
          />
        </div>

        <div v-show="editorTab === 'scenes'" class="lv-editor-pane lv-editor-pane--scenes">
          <LongVideoScenePanel
            :scenes="effectiveScenes"
            :visual-designs="activeScriptPipeline?.visual_designs ?? []"
            :props-registry="activeScriptPipeline?.entity_registry?.props ?? []"
            :output-size="projectOutputSize"
            :project-id="project?.project_id ?? ''"
            :series-linked="Boolean(project?.series_id)"
            :ref-generating-key="sceneRefGeneratingKey"
            :env-expanding-key="sceneEnvExpandingKey"
            :vision-backfill-key="sceneVisionBackfillKey"
            :batch-generating="batchSceneRefGenerating"
            :saving="savingProject"
            @restore-series-master="onRestoreSceneFromSeries"
            @promote-to-series="onPromoteSceneToSeries"
            @promote-look-to-series="onPromoteSceneLookToSeries"
            @update:scenes="onUpdateScenes"
            @save="saveProject"
            @generate-ref="onGenerateSceneRef"
            @expand-env="onExpandSceneEnv"
            @pick-ref-gallery="onPickSceneRefGallery"
            @clear-ref="onClearSceneRef"
            @vision-backfill="onVisionBackfillSceneLook"
          />
        </div>

        <div v-show="editorTab === 'storyboard'" class="lv-editor-pane lv-editor-pane--storyboard">
          <LongVideoPreviewArtifacts
            v-if="project?.project_id && activeScriptPipeline"
            :shot="previewSelectedShot"
            :shots="shots"
            :generating="previewGenerating"
            :animating="animaticGenerating"
            :animatic-asset-id="previewAnimaticAssetId"
            :error="previewArtifactError"
            @generate-preview="onGeneratePreviewFrame"
            @generate-animatic="onGenerateAnimatic"
            @bind-preview="onBindPreviewFrame"
          />
          <LongVideoStoryboardPanel
            :shots="shots"
            :selection="selection"
            :chain-mode="project?.chain_mode ?? 'keyframe_only'"
            :batch-generating="batchGroupGenerating"
            :batch-blocked="batchGenerateBlocked"
            :failed-count="failedGenerationRuns.length"
            :blocked="storyboardTabBlocked"
            :blocked-reason="storyboardTabBlockedReason"
            :saving="savingProject"
            :keyframe-generating-index="keyframeGeneratingIndex"
            :segment-generating-indices="segmentGeneratingIndicesList"
            :output-width="outputSizePixels.width"
            :output-height="outputSizePixels.height"
            :beat-regenerating-index="beatRegeneratingIndex"
            :segment-duration-options="segmentDurationOptions"
            :keyframe-generating="keyframeGenerating"
            :segment-generating="segmentGeneratingForSelection"
            :segment-model-supports-r2v="segmentModelSupportsR2v"
            :visual-polishing="visualPolishing"
            :motion-polishing="motionPolishing"
            :output-size-label="outputSizeLabel"
            :segment-model-label="segmentModelLabel"
            :segment-compose-params="segmentComposeParams"
            :segment-param-schema="segmentParamSchema"
            :segment-compatible-loras="segmentCompatibleLoras"
            :segment-show-negative-prompt="segmentShowNegativePrompt"
            :segment-show-seed-field="segmentShowSeedField"
            :segment-show-lora="segmentShowLora"
            :default-chain-mode="project?.chain_mode ?? 'keyframe_only'"
            :omni-mode="shotsApproved"
            :omni-group-preview="omniPreviewForSelection"
            :omni-preview-error="omniPreviewError"
            :media-board="selectedMediaBoard"
            :accepting-take-id="acceptingTakeId"
            :compose-model="keyframeModelId"
            :compose-params="keyframeComposeParams"
            :compose-styles="composeStyles"
            :compose-show-negative-prompt="composeShowNegativePrompt"
            :compose-mode="composeMode"
            :compose-model-config="keyframeModelConfig"
            :compatible-loras="keyframeCompatibleLoras"
            :compatible-control-nets="keyframeCompatibleControlNets"
            :control-net-runtime-available="controlNetRuntimeAvailable"
            :reference-image="referenceImage"
            :control-image="keyframeControlImage"
            :inpaint-source-image="keyframeInpaintSourceImage"
            :inpaint-mask-image="keyframeInpaintMaskImage"
            :can-generate-keyframe="canGenerateKeyframe"
            :characters="effectiveCharacters"
            :scenes="effectiveScenes"
            :character-anchor="project?.character_anchor ?? ''"
            :style-anchor="effectiveStyleAnchor"
            :project-id="project?.project_id ?? ''"
            :parse-run-id="project?.chapter_analysis?.parse_run_id ?? ''"
            @accept-take="onAcceptGroupTake"
            @generate-group="onBatchGenerateCurrentGroup"
            @retry-failed="onRetryFailedGeneration"
            @generate-all-anchors="onBatchGenerateAllAnchors"
            @generate-all-segments="onBatchGenerateAllSegments"
            @select-group="onSelectBeatGroup"
            @go-script="onEditorTabChange('script')"
            @select-segment="onSelectSegment"
            @insert-anchor="onInsertFaceAnchor"
            @resplit-beat="onResplitBeatGroup"
            @regenerate-beat="onRegenerateBeatFromGroup"
            @save="saveProject"
            @next="onEditorTabChange('delivery')"
            @update-visual="onUpdateVisual"
            @update-cast-looks="onUpdateCastLooks"
            @update-scene-look="onUpdateSceneLook"
            @update-motion="onUpdateMotion"
            @update-duration="onUpdateDuration"
            @update-chain-mode="onUpdateChainMode"
            @update-compose-mode="composeMode = $event"
            @reset-compose-defaults="resetKeyframeComposeDefaults()"
            @reset-segment-defaults="resetSegmentComposeDefaults()"
            @generate-keyframe="onGenerateKeyframe"
            @generate-segment="onGenerateSegment"
            @pick-keyframe-gallery="onPickKeyframeGallery"
            @clear-keyframe="onClearKeyframe"
            @clear-segment="onClearSegment"
            @polish-visual="onPolishVisual"
            @polish-motion="onPolishMotion"
            @pick-reference="openAssetPicker('reference')"
            @remove-reference="onRemoveReference"
            @pick-control="openAssetPicker('control')"
            @remove-control="onRemoveControl"
            @pick-inpaint-source="openAssetPicker('inpaint_source')"
            @remove-inpaint-source="onRemoveInpaintSource"
            @pick-inpaint-mask="openAssetPicker('inpaint_mask')"
            @remove-inpaint-mask="onRemoveInpaintMask"
          />
        </div>

        <div v-show="editorTab === 'delivery'" class="lv-editor-pane lv-delivery-pane">
          <LongVideoDeliveryBoard
            v-if="project?.project_id"
            :episode-id="project.project_id"
            :output-width="outputSizePixels.width"
            :output-height="outputSizePixels.height"
            :final-asset-id="project.final_asset_id"
            :model-ref="omniVideoModelRef"
            @rendered="onDeliveryRendered"
            @changed="loadGallery(true)"
            @back="onEditorTabChange('storyboard')"
          />
          <DqAlert v-else type="warning" :closable="false" :title="$tt('video.longVideoPipelineLead')" />
        </div>

          </div>
          </div>

          <aside v-if="!embedded && !contextCollapsed" class="lv-workbench__context">
            <section class="lv-workbench__card">
              <div class="lv-workbench__workflow" :aria-label="$tt('video.filmWorkflowProgress')">
                <div>
                  <strong>{{ longVideoWorkflow.readyCount }} / {{ longVideoWorkflow.stages.length }}</strong>
                  <span v-if="longVideoWorkflow.issueCount">· {{ longVideoWorkflow.issueCount }}</span>
                </div>
                <progress :value="longVideoWorkflow.readyCount" :max="longVideoWorkflow.stages.length" />
              </div>
              <h4>{{ $tt('video.filmNextStep') }}</h4>
              <p>{{ episodeNextStepLabel }}</p>
              <DqButton
                v-if="episodeNextStepTab"
                type="primary"
                size="sm"
                @click="onEditorTabChange(episodeNextStepTab)"
              >
                {{ $tt('video.filmContinueEpisode') }}
              </DqButton>
            </section>
            <section class="lv-workbench__card">
              <h4>{{ $tt('video.filmContextPanel') }}</h4>
              <p class="lv-workbench__meta">
                {{ $tt('video.filmSharedCastScenes') }}
                · {{ effectiveCharacters.length }} / {{ effectiveScenes.length }}
              </p>
            </section>
            <section
              v-if="productionBlockerLabels.length && editorTab !== 'delivery'"
              class="lv-workbench__card lv-workbench__card--warn"
              role="status"
            >
              <h4>{{
                $tt('video.longVideoProductionBlockersTitle', { n: productionBlockerLabels.length })
              }}</h4>
              <ul>
                <li v-for="(label, i) in productionBlockerLabels" :key="i">{{ label }}</li>
              </ul>
            </section>
          </aside>
        </div>
      </div>
    </div>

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
import { ref, reactive, computed, onMounted, watch, nextTick, inject, type Ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import LongVideoStoryArtifacts from '@/components/long-video/LongVideoStoryArtifacts.vue';
import LongVideoPreviewArtifacts from '@/components/long-video/LongVideoPreviewArtifacts.vue';
import { toast, confirm } from '@/utils/feedback';
import {
  api,
  isRevisionConflictError,
  taskIdFromSubmitResponse,
  type FilmSettingsPayload,
  type LongVideoChapterAnalyzeShot,
} from '@/utils/api';
import {
  buildOmniGroupPlans,
  validateOmniCapability,
  type MediaGroupPreview,
  type GroupMediaBoard,
  type MediaGroupView,
  type OmniCapability,
  type OmniShotInput,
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
import { useTasksStore } from '@/stores/tasks';
import { useRunConfirmationStore, type ScriptParseRunParameters } from '@/stores/runConfirmation';
import { useRegistryStore } from '@/stores/registry';
import type {
  LongVideoChainMode,
  CharacterIdentityAngle,
  LongVideoCharacter,
  LongVideoChapterAnalysis,
  LongVideoEditorTab,
  LongVideoProjectState,
  LongVideoScene,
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
import LongVideoEditorTabs from '@/components/long-video/LongVideoEditorTabs.vue';
import LongVideoStepSaveBar from '@/components/long-video/LongVideoStepSaveBar.vue';

import LongVideoStoryboardPanel from '@/components/long-video/LongVideoStoryboardPanel.vue';
import LongVideoGalleryDrawer from '@/components/long-video/LongVideoGalleryDrawer.vue';
import LongVideoOutputStrip from '@/components/long-video/LongVideoOutputStrip.vue';
import LongVideoDeliveryBoard from '@/components/long-video/LongVideoDeliveryBoard.vue';
import AssetPicker from '@/components/asset/AssetPicker.vue';
import { useLongVideoProject } from '@/composables/useLongVideoProject';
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
import { appEvents, openGlobalTaskQueue } from '@/utils/appEvents';
import {
  appendActiveEnumFields,
  formatResolutionOptionLabel,
  normalizeParamsDef,
  parseSizeValue,
  VIDEO_INFERENCE_ENUM_KEYS,
} from '@/utils/registryParamSchema';
import {
  allocateShotDurations,
  buildIdentityAnglePrompt,
  buildIdentityFrontPrompt,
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
  defaultLongVideoProject,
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
  projectReferencePixels,
  SCENE_ENV_NEGATIVE_ZH,
  SCENE_ENV_NEGATIVE_EN,
  keyframeGenerationPrompt,
  keyframePromptContextForShot,
  KEYFRAME_CAST_NEGATIVE_ZH,
  KEYFRAME_CAST_NEGATIVE_EN,
  charactersMissingIdentityFront,
  identityFrontAssetId,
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
  selectedBeatGroupId,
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
  projectStateForServer,
  removeKeyframeAt,
  removeKeyframeNeedsConfirm,
  shotDurationSec,
  buildKeyframeGroundingMetadata,
  resolveSceneForShot,
  invalidateShotArtifactsOnBindingChange,
  invalidateStructuredShotForReview,
  markShotStalePreservingTakes,
  pushShotTake,
} from '@/utils/longVideoProject';
import {
  applyFactsApprovalToProject,
  applyShotsApprovalToProject,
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
  pipelineAuditFresh,
  resumeStageFromPipeline,
  rerunClearsFactsApproval,
  rerunClearsShotsApproval,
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
  attachParseRosterToEpisode,
  remapShotsThroughCharacterLinks,
} from '@/utils/longVideoEpisodeAttach';
import { buildSeriesRosterForParse } from '@/utils/longVideoParseRoster';
import { DQ_STORAGE, setItem } from '@/utils/storage';
import '@/styles/long-video.css';

const props = defineProps<{
  embedded?: boolean;
  projectId?: string;
  /** When embedded under SeriesView, keep episode cast in sync with project roster edits. */
  seriesDetail?: LongVideoSeriesDetail | null;
}>();

const embedded = computed(() => Boolean(props.embedded));
const embeddedProjectId = computed(() => String(props.projectId || route.params.projectId || ''));
const route = useRoute();
const router = useRouter();
const tasksStore = useTasksStore();
const runConfirmation = useRunConfirmationStore();
const registryStore = useRegistryStore();
const systemInfo = inject<Ref<SystemInfo>>('systemInfo', ref({} as SystemInfo));
const refreshWorkspaceNav = inject<() => void>('lvRefreshWorkspaceNav', () => undefined);
const longVideoProject = useLongVideoProject();
const {
  profile,
  modelLabel,
  modelParameters,
  modelHasBerniniRenderer,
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
const previewFrameGenerating = ref(false);
const previewAnimaticAssetId = ref('');
const { galleryItems, loadGallery } = useStudioGallery('image', { defaultGroupMode: false });

const generating = ref(false);
const assembleError = ref('');
const savingProject = ref(false);
const keyframeGeneratingIndex = ref<number | null>(null);
const segmentGeneratingIndices = ref<Set<number>>(new Set());
const segmentGeneratingIndicesList = computed(() => [...segmentGeneratingIndices.value]);
const segmentGeneratingForSelection = computed(() => {
  const sel = selection.value;
  if (sel?.kind !== 'segment' && sel?.kind !== 'clip') return false;
  return segmentGeneratingIndices.value.has(sel.index);
});

const segmentModelSupportsR2v = computed(() =>
  modelHasBerniniRenderer(segmentModelId.value),
);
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
const galleryPickMode = ref<'keyframe' | 'portrait' | 'scene_ref' | 'identity'>('keyframe');
const galleryPickIdentity = ref<{ ci: number; angle: CharacterIdentityAngle } | null>(null);
const galleryPickPortrait = ref<{ ci: number; li: number } | null>(null);
const galleryPickSceneRef = ref<{ si: number; li: number } | null>(null);
const consistencyWarnings = ref<Record<number, string>>({});
const consistencyChecking = ref(false);
const contextCollapsed = ref(typeof window !== 'undefined' && window.innerWidth <= 1280);
const scriptParseError = ref('');
const scriptParseProgressPhase = ref('');
const scriptParseProgressMessage = ref('');
const beatRegeneratingIndex = ref<number | null>(null);
const isScriptExpanding = ref(false);
/** Episode cast/scene page always edits episode variants; series masters change via promote. */

const project = computed(() => longVideoProject.project.value);
const shots = computed(() => project.value?.shots ?? []);
const selection = computed(() => project.value?.selection ?? null);
const editorTab = computed((): LongVideoEditorTab =>
  project.value?.editor_tab && !['settings', 'artifacts'].includes(project.value.editor_tab) ? project.value.editor_tab : 'script',
);

const matchedSeriesState = computed((): LongVideoSeriesState | null => {
  const lv = project.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !detail || detail.id !== lv.series_id) return null;
  return detail.state ?? null;
});

const effectiveRoster = computed(() => {
  const lv = project.value;
  if (!lv) return { characters: [] as LongVideoCharacter[], scenes: [] as LongVideoScene[] };
  return effectiveEpisodeRoster(lv, matchedSeriesState.value);
});

const effectiveCharacters = computed((): EffectiveEpisodeCharacter[] => {
  const lv = project.value;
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
  const lv = project.value;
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
  const lv = project.value;
  if (!lv) return '';
  if (matchedSeriesState.value) {
    return matchedSeriesState.value.style_anchor ?? lv.style_anchor ?? '';
  }
  return lv.style_anchor ?? '';
});

const workspaceSnapshot = computed(() => {
  const lv = project.value;
  if (!lv) return null;
  return buildWorkspaceSnapshot(lv, matchedSeriesState.value);
});

const productionBlockerCodes = computed(() => {
  const lv = project.value;
  if (!lv) return [];
  const roster = effectiveEpisodeRoster(lv, matchedSeriesState.value);
  return productionBlockers(projectWithEffectiveRoster(lv), roster);
});

const productionBlockerLabels = computed(() =>
  productionBlockerCodes.value.map((c) => {
    const key = PRODUCTION_BLOCKER_LABEL_KEYS[c];
    const t = $tt(key);
    return t !== key ? t : c;
  }),
);

const batchGenerateBlocked = computed(() =>
  productionBlockerCodes.value.some((c) =>
    [
      'missing_cast_reference',
      'missing_scene_reference',
      'missing_keyframe',
      'reference_r2v_missing_refs',
      'last_frame_missing_tail',
      'first_last_missing_end_frame',
    ].includes(c),
  ),
);

const assembleBlocked = computed(() => productionBlockerCodes.value.length > 0);

const deliveryChecklist = computed(() => {
  const lv = project.value;
  if (!lv) return { ready: false, items: [] as ReturnType<typeof episodeDeliveryChecklist>['items'] };
  const roster = effectiveEpisodeRoster(lv, matchedSeriesState.value);
  return episodeDeliveryChecklist(projectWithEffectiveRoster(lv), roster);
});

const deliveryChecklistItems = computed(() => deliveryChecklist.value.items);
const deliveryChecklistReady = computed(() => deliveryChecklist.value.ready);

const deliveryStepDone = computed(() => false);

function onRestoreCharacterFromSeries(characterId?: string) {
  const lv = project.value;
  if (!lv?.series_id || !characterId) return;
  longVideoProject.patchProject({
    cast: clearEpisodeLooksForSeriesRef(lv.cast, characterId),
  });
}

function onRestoreSceneFromSeries(sceneId?: string) {
  const lv = project.value;
  if (!lv?.series_id || !sceneId) return;
  longVideoProject.patchProject({
    scene_cast: clearEpisodeLooksForSeriesSceneRef(lv.scene_cast, sceneId),
  });
}

async function onPromoteCharacterToSeries(characterId: string) {
  const lv = project.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !detail || detail.id !== lv.series_id || !characterId) return;
  const effective = effectiveCharacters.value.find((c) => c.id === characterId);
  if (!effective || effective.source !== 'episode') return;
  try {
    const result = promoteCastCharacterToSeries(
      detail.state,
      effective,
      lv.cast,
      lv.characters,
    );
    activeSeriesDetail.value = { ...detail, state: result.series };
    longVideoProject.patchProject({
      cast: result.cast,
      characters: result.characters,
    });
    await persistActiveSeries();
    toast.success($tt('video.longVideoPromoteEntityToSeriesOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onPromoteCharacterLookToSeries(characterId: string, lookId: string) {
  const lv = project.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !detail || detail.id !== lv.series_id || !characterId || !lookId) return;
  const effective = effectiveCharacters.value.find((c) => c.id === characterId);
  const look = effective?.looks.find((lk) => lk.id === lookId);
  if (!effective || effective.source !== 'series' || !look || effective.series_look_ids.includes(lookId)) {
    toast.warning($tt('video.longVideoPromoteLookNeedCharacter'));
    return;
  }
  try {
    const result = promoteCastLookToSeries(detail.state, characterId, look, lv.cast);
    activeSeriesDetail.value = { ...detail, state: result.series };
    longVideoProject.patchProject({ cast: result.cast });
    await persistActiveSeries();
    toast.success($tt('video.longVideoPromoteLookToSeriesOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onPromoteSceneToSeries(sceneId: string) {
  const lv = project.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !detail || detail.id !== lv.series_id || !sceneId) return;
  const effective = effectiveScenes.value.find((s) => s.id === sceneId);
  if (!effective || effective.source !== 'episode') return;
  try {
    const result = promoteSceneToSeries(
      detail.state,
      effective,
      lv.scene_cast,
      lv.scenes,
    );
    activeSeriesDetail.value = { ...detail, state: result.series };
    longVideoProject.patchProject({
      scene_cast: result.scene_cast,
      scenes: result.scenes,
    });
    await persistActiveSeries();
    toast.success($tt('video.longVideoPromoteEntityToSeriesOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

async function onPromoteSceneLookToSeries(sceneId: string, lookId: string) {
  const lv = project.value;
  const detail = activeSeriesDetail.value;
  if (!lv?.series_id || !detail || detail.id !== lv.series_id || !sceneId || !lookId) return;
  const effective = effectiveScenes.value.find((s) => s.id === sceneId);
  const look = effective?.looks.find((lk) => lk.id === lookId);
  if (!effective || effective.source !== 'series' || !look || effective.series_look_ids.includes(lookId)) {
    toast.warning($tt('video.longVideoPromoteLookNeedScene'));
    return;
  }
  try {
    const result = promoteSceneLookToSeries(detail.state, sceneId, look, lv.scene_cast);
    activeSeriesDetail.value = { ...detail, state: result.series };
    longVideoProject.patchProject({ scene_cast: result.scene_cast });
    await persistActiveSeries();
    toast.success($tt('video.longVideoPromoteLookToSeriesOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  }
}

/** Project snapshot with series-effective cast/scenes for production helpers. */
function toastProductionBlockers(): boolean {
  const lv = project.value;
  if (!lv) return true;
  const roster = effectiveEpisodeRoster(lv, matchedSeriesState.value);
  const lvProd = projectWithEffectiveRoster(lv);
  const codes = productionBlockers(lvProd, roster);
  if (!codes.length) return false;
  const labels = codes.slice(0, 4).map((c) => {
    const key = PRODUCTION_BLOCKER_LABEL_KEYS[c];
    const t = $tt(key);
    return t !== key ? t : c;
  });
  toast.error($tt('video.longVideoProductionBlocked', { items: labels.join(' · ') }));
  return true;
}

function projectWithEffectiveRoster(lv: LongVideoProjectState): LongVideoProjectState {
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
  const lv = project.value;
  const snap = workspaceSnapshot.value;
  const base = {
    character_anchor: lv?.character_anchor ?? '',
    characters: snap?.characters ?? lv?.characters ?? [],
    scenes: snap?.scenes ?? lv?.scenes ?? [],
    style_anchor: snap?.style_anchor ?? effectiveStyleAnchor.value,
  };
  return keyframePromptContextForShot(shot, base);
}

function isStillActiveProject(projectId: string | undefined): boolean {
  return Boolean(projectId) && project.value?.project_id === projectId;
}

function currentReviewGate(): 'facts' | 'shots' {
  const awaiting = activeScriptPipeline.value?.workflow.awaiting_review;
  if (awaiting === 'facts') return 'facts';
  if (awaiting === 'shots') return 'shots';
  return factsApproved.value ? 'shots' : 'facts';
}

function openScriptReviewTaskCenter() {
  const seriesId = project.value?.series_id;
  const projectId = project.value?.project_id;
  if (!seriesId) {
    openGlobalTaskQueue();
    return;
  }
  void router.push({
    name: 'long_video_series',
    params: { seriesId },
    query: { tab: 'tasks', project: projectId, gate: currentReviewGate() },
  });
}

function withProjectMetadata(meta: Record<string, unknown> = {}): Record<string, unknown> {
  const pid = project.value?.project_id;
  if (!pid) return meta;
  const sid = project.value?.series_id;
  return {
    ...meta,
    group_id: pid,
    long_video_project_id: pid,
    long_video_project_title: project.value?.title ?? '',
    ...(sid ? { long_video_series_id: sid } : {}),
  };
}

/** Best-effort save so generated assets get a gallery group via project_id,
 *  and so parse/preview always run against the latest editor script. */
async function ensureProjectSavedForGeneration(): Promise<void> {
  const lv = project.value;
  if (!lv) return;
  if (!lv.project_id && !longVideoHasPersistableContent(lv)) return;
  await persistProjectToServer({ silent: true });
}

const scriptText = computed(() => {
  const lv = project.value;
  return lv ? resolveScriptText(lv) : '';
});

const projectSynopsis = computed(() => {
  const lv = project.value;
  if (!lv) return '';
  return lv.chapter_analysis?.synopsis?.trim() || '';
});

const activeScriptPipeline = computed(() => {
  const lv = project.value;
  return lv?.script_pipeline ?? null;
});

const factsApproved = computed(() => Boolean(activeScriptPipeline.value?.workflow?.facts_approved));
const shotsApproved = computed(() => Boolean(activeScriptPipeline.value?.workflow?.shots_approved));

const longVideoWorkflow = computed(() => buildLongVideoWorkflow({
  project: project.value,
  characters: effectiveCharacters.value,
  scenes: effectiveScenes.value,
  productionBlockerCount: productionBlockerCodes.value.length,
  mediaGroups: omniMediaBoards.value,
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
  const lv = project.value;
  if (!lv) return false;
  return Boolean(activeScriptPipeline.value && factsApproved.value);
});

const castStepDone = computed(() => workflowStage('cast').status === 'ready');

const scenesStepDone = computed(() => workflowStage('scenes').status === 'ready');

const storyboardStepDone = computed(() => workflowStage('storyboard').status === 'ready');

/** Soft gate: facts not approved — blocks cast/scenes/storyboard tabs, not a parse failure. */
const awaitingFactsGate = computed(
  () => Boolean(activeScriptPipeline.value && !factsApproved.value),
);

/** Hard block shown as error alert (failed parse / critical quality / audit blockers). */
const scriptParseHardBlocked = computed(() => {
  const analysis = project.value?.chapter_analysis;
  if (analysis?.parse_blocked) return true;
  if (activeScriptPipeline.value?.audit_report?.issues?.some((i) => i.severity === 'blocker' && i.status !== 'resolved')) {
    return true;
  }
  return (analysis?.quality_issues ?? []).some((i) => i.severity === 'critical');
});

const scriptParseHardBlockedReason = computed(() => {
  const analysis = project.value?.chapter_analysis;
  return analysis?.parse_blocked_reason?.trim()
    || (analysis?.quality_issues ?? []).find((i) => i.severity === 'critical')?.message
    || '';
});

const storyboardTabBlocked = computed(() => awaitingFactsGate.value || scriptParseHardBlocked.value);

const storyboardTabBlockedReason = computed(() => {
  if (awaitingFactsGate.value) return $tt('video.longVideoPipeNeedFacts');
  return scriptParseHardBlockedReason.value;
});

const episodeNextStepTab = computed((): LongVideoEditorTab | '' => longVideoWorkflow.value.nextStage ?? '');

const episodeNextStepLabel = computed(() => {
  const tab = episodeNextStepTab.value;
  if (awaitingFactsGate.value) return $tt('video.longVideoPipeNeedFacts');
  if (activeScriptPipeline.value && scriptStepDone.value && !shotsApproved.value) {
    return $tt('video.longVideoPipeNeedShotsReview');
  }
  if (!tab) return $tt('video.filmReviewBeforeGenerate');
  const map: Record<string, string> = {
    settings: 'video.longVideoEditorTabSettingsDesc',
    script: 'video.longVideoEditorTabScriptDesc',
    cast: 'video.longVideoEditorTabCastDesc',
    scenes: 'video.longVideoEditorTabScenesDesc',
    storyboard: 'video.longVideoEditorTabStoryboardDesc',
    delivery: 'video.longVideoEditorTabDeliveryDesc',
  };
  return $tt(map[tab] || 'video.filmReviewBeforeGenerate');
});

const effectiveScriptParseLlmModel = computed(() => matchedSeriesState.value?.script_parse_llm_model ?? '');
const defaultKeyframeModel = computed(() => matchedSeriesState.value?.keyframe_model ?? profile.value?.keyframe_models[0] ?? 'z-image-turbo');
const defaultSegmentModel = computed(() => matchedSeriesState.value?.segment_video_model ?? profile.value?.segment_models[0] ?? 'wan-2.2-i2v-14b');
const segmentDurationOptions = [...SEGMENT_DURATION_CHOICES];
const omniVideoModelRef = computed(() => String(
  matchedSeriesState.value?.segment_video_model
  || filmProvidersSettings.value?.generation_default_model
  || '',
).trim());

const keyframeGenerating = computed(() => keyframeGeneratingIndex.value != null);

const composeModelId = ref('z-image-turbo');
const composeOutputSize = ref('1280x720');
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
  const lv = project.value;
  if (!lv) return;
  const prev = lv.chapter_analysis ?? {
    synopsis: '',
    scene_beats: [],
  };
  const structured = incomingIssues.length
    ? incomingIssues
    : [{ code: 'parse_blocked', message: reason, severity: 'critical' as const }];
  const mergedIssues = mergeQualityIssues(prev.quality_issues, structured);
  setProjectWithChapterSync({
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
  const lv = project.value;
  if (!lv?.chapter_analysis?.parse_blocked) return;
  const prev = lv.chapter_analysis;
  setProjectWithChapterSync({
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
    && !factsApproved.value
    && (tab === 'cast' || tab === 'scenes' || tab === 'storyboard')
  ) {
    toast.warning($tt('video.longVideoPipeNeedFacts'));
    return;
  }
  if (tab === 'storyboard' && storyboardTabBlocked.value) {
    onStoryboardTabBlocked();
    return;
  }
  patchProjectField('editor_tab', tab);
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
  patch: { asset_id?: string | null; prompt?: string | null },
) {
  const base = normalizeCharacterRoster(effectiveCharacters.value);
  const ch = base[ci];
  if (!ch) return;
  const next = base.map((c, i) => (i === ci ? patchIdentityView(c, angle, patch) : c));
  onUpdateCharacters(next);
}

function sceneRefKey(si: number, li: number): string {
  return `${si}-${li}`;
}

function patchSceneLookRef(
  si: number,
  li: number,
  patch: { reference_asset_id?: string; environment_prompt?: string; body?: string; vision_description?: string },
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
  onUpdateScenes(scenes);
}

function onUpdateScenes(scenes: LongVideoScene[]) {
  const lv = project.value;
  if (!lv) return;
  if (lv.series_id && activeSeriesDetail.value?.id === lv.series_id) {
    const seriesScenes = activeSeriesDetail.value.state.scenes ?? [];
    const persisted = persistEpisodeSceneEdits(scenes, lv.scene_cast, seriesScenes);
    longVideoProject.patchProject({
      scenes: persisted.scenes,
      scene_cast: persisted.scene_cast,
    });
    return;
  }
  longVideoProject.patchProject({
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

async function onExpandSceneEnv(si: number, li: number) {
  const lv = project.value;
  if (!lv) return;
  const sc = effectiveScenes.value[si];
  const look = sc?.looks[li];
  if (!sc || !look) return;
  const seed = (look.body || look.environment_prompt || '').trim();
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
    const wrapped =
      locale === 'zh'
        ? (expanded.startsWith('【场景参考】') ? expanded : `【场景参考】纯无人空镜，画面中不出现任何人物或人物服饰。地点：${sc.name}（${look.label}）。环境：${expanded}。`)
        : (expanded.startsWith('[Set reference]')
          ? expanded
          : `[Set reference] Completely unpopulated environment; no people or worn clothing. Location: ${sc.name} (${look.label}). Environment: ${expanded}.`);
    patchSceneLookRef(si, li, { environment_prompt: wrapped });
    toast.success($tt('video.longVideoSceneEnvExpandDone'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('video.longVideoSceneEnvExpandFailed', { msg }));
  } finally {
    if (sceneEnvExpandingKey.value === key) sceneEnvExpandingKey.value = null;
  }
}

async function onGenerateSceneRef(si: number, li: number): Promise<boolean> {
  const lv = project.value;
  if (!lv) return false;
  const boundProjectId = lv.project_id;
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
  const prompt = master
    ? buildSceneEnvironmentPrompt(sc, look, effectiveStyleAnchor.value, locale, { useCache: false })
    : buildSceneVariantPrompt(sc, look, effectiveStyleAnchor.value, locale, { useCache: false });
  const model = keyframeModelId.value;
  const { width, height } = projectReferencePixels(projectOutputSize.value);
  const key = sceneRefKey(si, li);
  const modelParameters = (registryStore.registry?.models?.[model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;

  sceneRefGeneratingKey.value = key;
  try {
    await ensureProjectSavedForGeneration();
    const genBody: Record<string, unknown> = {
      model,
      mode: master ? 't2i' : 'i2i',
      prompt,
      negative_prompt: locale === 'zh' ? SCENE_ENV_NEGATIVE_ZH : SCENE_ENV_NEGATIVE_EN,
      size: `${width}x${height}`,
      n: 1,
      steps: keyframeComposeParams.steps,
      guidance: keyframeComposeParams.guidance,
      metadata: withProjectMetadata({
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
    if (!tid) throw new Error('no task id');
    tasksStore.registerPageOwnedStream(tid);
    const { assetId } = await waitForImageTask(tid);
    if (!assetId) throw new Error('no asset');
    if (!isStillActiveProject(boundProjectId)) return false;
    patchSceneLookRef(si, li, { reference_asset_id: assetId, environment_prompt: prompt });
    if (master) {
      patchSceneGrounding(si, { grounding_panorama_asset_id: assetId });
      try {
        const depth = await api.longVideo.sceneGroundingDepthFromAsset({
          source_asset_id: assetId,
          width,
          height,
        });
        if (depth.depth_asset_id && isStillActiveProject(boundProjectId)) {
          patchSceneGrounding(si, {
            grounding_panorama_asset_id: assetId,
            grounding_depth_asset_id: depth.depth_asset_id,
          });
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

function onPickSceneRefGallery(si: number, li: number) {
  galleryPickMode.value = 'scene_ref';
  galleryPickSceneRef.value = { si, li };
  showKeyframePicker.value = true;
}

function onClearSceneRef(si: number, li: number) {
  patchSceneLookRef(si, li, {
    reference_asset_id: undefined,
    environment_prompt: undefined,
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
  if (!project.value || batchSceneRefGenerating.value) return;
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

async function submitCastImageGen(opts: {
  key: string;
  model: string;
  prompt: string;
  size: string;
  metadata: Record<string, unknown>;
  referenceAssetIds?: string[];
  boundProjectId: string;
}): Promise<string | null> {
  const locale = resolveLongVideoLocale(uiLocale.value);
  const modelParameters = (registryStore.registry?.models?.[opts.model] as Record<string, unknown> | undefined)
    ?.parameters as Record<string, unknown> | undefined;
  portraitGeneratingKey.value = opts.key;
  await ensureProjectSavedForGeneration();
  const genBody: Record<string, unknown> = {
    model: opts.model,
    mode: opts.referenceAssetIds?.length ? 'i2i' : 't2i',
    prompt: opts.prompt,
    negative_prompt: locale === 'zh' ? PORTRAIT_NEGATIVE_PROMPT_ZH : PORTRAIT_NEGATIVE_PROMPT_EN,
    size: opts.size,
    n: 1,
    steps: keyframeComposeParams.steps,
    guidance: keyframeComposeParams.guidance,
    metadata: withProjectMetadata(opts.metadata),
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
  if (!tid) throw new Error('no task id');
  tasksStore.registerPageOwnedStream(tid);
  const taskResult = await waitForImageTask(tid);
  const assetId = taskResult?.assetId;
  if (!assetId) throw new Error('no asset');
  if (!isStillActiveProject(opts.boundProjectId)) return null;
  return assetId;
}

async function onGenerateIdentityFront(ci: number): Promise<boolean> {
  const lv = project.value;
  if (!lv) return false;
  const boundProjectId = lv.project_id;
  const chars = normalizeCharacterRoster(effectiveCharacters.value);
  const ch = chars[ci];
  if (!ch) return false;
  const locale = resolveLongVideoLocale(uiLocale.value);
  const prompt = buildIdentityFrontPrompt(ch, effectiveStyleAnchor.value, locale, { useCache: false });
  const model = keyframeModelId.value;
  const { width, height } = outputSizePixels.value;
  const key = identityGenKey(ci, 'front');
  try {
    const assetId = await submitCastImageGen({
      key,
      model,
      prompt,
      size: `${width}x${height}`,
      metadata: {
        long_video_phase: 'cast_identity',
        cast_character_id: ch.id,
        cast_identity_angle: 'front',
      },
        boundProjectId: boundProjectId ?? '',
    });
    if (!assetId) return false;
    patchCharacterIdentity(ci, 'front', { asset_id: assetId, prompt });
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
  const lv = project.value;
  if (!lv) return;
  const boundProjectId = lv.project_id;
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
  const { width, height } = outputSizePixels.value;
  const key = identityGenKey(ci, angle);
  try {
    const assetId = await submitCastImageGen({
      key,
      model,
      prompt,
      size: `${width}x${height}`,
      metadata: {
        long_video_phase: 'cast_identity',
        cast_character_id: ch.id,
        cast_identity_angle: angle,
      },
      referenceAssetIds: [frontId],
      boundProjectId: boundProjectId ?? '',
    });
    if (!assetId) return;
    patchCharacterIdentity(ci, angle, { asset_id: assetId, prompt });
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
  const lv = project.value;
  if (!lv) return false;
  const boundProjectId = lv.project_id;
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
  const { width, height } = outputSizePixels.value;
  const key = portraitKey(ci, li);
  try {
    const assetId = await submitCastImageGen({
      key,
      model,
      prompt,
      size: `${width}x${height}`,
      metadata: {
        long_video_phase: 'cast_wardrobe',
        cast_character_id: ch.id,
        cast_look_id: look.id,
      },
      referenceAssetIds: identityRefs,
      boundProjectId: boundProjectId ?? '',
    });
    if (!assetId) return false;
    patchLookWardrobe(ci, li, { wardrobe_ref_asset_id: assetId });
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
  if (!project.value || batchPortraitGenerating.value) return;
  const missingFront = charactersMissingIdentityFront(effectiveCharacters.value);
  const missing = looksMissingPortrait(effectiveCharacters.value);
  if (!missing.length && !missingFront.length) return;
  batchPortraitGenerating.value = true;
  const failures: Array<{ kind: 'front' | 'look'; ci: number; li?: number }> = [];
  try {
    for (const ci of missingFront) {
      if (!(await onGenerateIdentityFront(ci))) failures.push({ kind: 'front', ci });
    }
    for (const { characterIndex, lookIndex } of missing) {
      if (!(await onGenerateWardrobeRef(characterIndex, lookIndex))) failures.push({ kind: 'look', ci: characterIndex, li: lookIndex });
    }
  } finally {
    castBatchFailures.value = failures;
    batchPortraitGenerating.value = false;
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
  const lv = project.value;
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
  const lv = project.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) =>
    i === index ? { ...s, reference_asset_id: assetId } : s,
  );
  longVideoProject.setProject({ ...lv, shots: shotsNext });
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

const projectTitle = computed(() => project.value?.title ?? '');

function effectiveTargetDurationSec(lv: LongVideoProjectState): number {
  if (!lv.shots.length) return lv.target_duration_sec ?? 60;
  const total = lv.shots.reduce((sum, s) => sum + shotDurationSec(s), 0);
  return Math.max(lv.target_duration_sec ?? 60, total);
}

const segmentModelId = computed(() => matchedSeriesState.value?.segment_video_model ?? defaultSegmentModel.value);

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

/** Resolution is project-scoped; episode inherits series output_size. */
const projectOutputSize = computed(() => {
  const seriesSize = matchedSeriesState.value?.output_size;
  const saved =
    project.value?.series_id && seriesSize
      ? seriesSize
      : project.value?.output_size || seriesSize;
  const picked = pickOutputSizeForModel(segmentModelId.value, saved);
  return picked ?? segmentResolutionOptions.value[0]?.value ?? '1280x720';
});

const effectiveOverlapFrames = computed(() => {
  if (project.value?.series_id && matchedSeriesState.value) {
    return matchedSeriesState.value.overlap_frames ?? 4;
  }
  return project.value?.overlap_frames ?? 4;
});

const outputSizePixels = computed(() => {
  const parsed = parseSizeValue(projectOutputSize.value);
  return parsed ?? { width: 1280, height: 720 };
});

const outputSizeLabel = computed(() => {
  const opt = segmentResolutionOptions.value.find((o) => o.value === projectOutputSize.value);
  if (opt) return formatResolutionOptionLabel(opt);
  return projectOutputSize.value.replace('x', '×');
});

function scalarDefault(modelId: string, key: string, fallback: number): number {
  const spec = normalizeParamsDef(modelParameters(modelId))[key];
  const def = spec?.default;
  return typeof def === 'number' ? def : fallback;
}

function syncOutputSizeForSegmentModel(modelId: string) {
  // Under a series, resolution is project-locked — do not write episode.output_size.
  if (project.value?.series_id) return;
  const next = pickOutputSizeForModel(modelId, project.value?.output_size);
  if (next && next !== project.value?.output_size) {
    patchProjectField('output_size', next);
  }
}

function openProjectSettings() {
  const sid = project.value?.series_id;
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
  projectOutputSize,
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
  // v4 omni delivery: one ingested group take per shot; the server EDL compile
  // + final review are the authority. No per-shot keyframe/segment_ready gate.
  if (shotsApproved.value) {
    return !shots.value.every((s) => Boolean(s.segment_asset_id));
  }
  return !shots.value.every((s) => s.status === 'segment_ready' && s.segment_asset_id);
});

const keyframeReadyCount = computed(() => shots.value.filter((shot) => shotNeedsKeyframe(shot) && shot.keyframe_asset_id).length);
const keyframeRequiredCount = computed(() => shots.value.filter((shot) => shotNeedsKeyframe(shot)).length);
const segmentReadyCount = computed(() => shots.value.filter((shot) => Boolean(shot.segment_asset_id)).length);

const recentImages = computed(() => galleryItems.value.slice(0, 40) as Array<Record<string, unknown>>);

function patchProjectField<K extends keyof LongVideoProjectState>(key: K, value: LongVideoProjectState[K]) {
  longVideoProject.patchProject({ [key]: value } as Partial<LongVideoProjectState>);
}

function setProjectWithChapterSync(next: LongVideoProjectState) {
  const locale: 'zh' | 'en' = uiLocale.value.startsWith('zh') ? 'zh' : 'en';
  const beatTexts = (next.chapter_analysis?.scene_beats ?? []).map((b) => b.beat);
  const characters = normalizeCharacterLookLabels(next.characters ?? [], locale, beatTexts);
  const style = (next.style_anchor ?? '').trim();
  const characterAnchor =
    characters.length > 0
      ? syncRosterToCharacterAnchor(characters, style)
      : next.character_anchor;
  let patched: LongVideoProjectState = {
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
  longVideoProject.setProject(patched);
}

function onScriptTextChange(text: string) {
  const lv = project.value;
  if (!lv) return;
  longVideoProject.patchProject({ script_text: text });
}

type RunConfirmKind = 'parse' | 'expand' | 'shots' | 'resume' | 'rerun' | 'repair';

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
    shots: $tt('video.filmRunShotsTitle'),
    resume: $tt('video.filmRunResumeTitle'),
    rerun: $tt('video.filmRunRerunTitle', { stage: runConfirmStage.value }),
    repair: $tt('video.filmRunRepairTitle'),
  };
  return titles[runConfirmKind.value];
});

const runConfirmActionLabel = computed(() =>
  runConfirmKind.value === 'resume' || runConfirmKind.value === 'rerun'
    ? $tt('video.filmRunRetryAction')
    : $tt('video.filmRunConfirmAction'),
);

function buildRunPreviewRequest(instruction: string): Record<string, unknown> {
  const lv = project.value;
  const kind = runConfirmKind.value;
  const stage = runConfirmStage.value;
  const untilShots = ['shots', 'repair'].includes(kind)
    || (kind === 'resume' && Boolean(activeScriptPipeline.value?.workflow.facts_approved));
  const stopAt = kind === 'parse' && stage === 'r1' ? 'r1' : ['shots', 'repair'].includes(kind) ? 'gate2' : 'gate1';
  // Fresh facts parse/re-parse must not seed from this episode's prior pipeline;
  // series roster is still injected. Shots / resume / rerun / repair keep existing_pipeline.
  const keepExisting = untilShots || kind === 'rerun' || kind === 'resume' || kind === 'repair';
  return {
    script_text: scriptText.value.trim(),
    title: (lv?.chapter_title || '').trim(),
    locale: uiLocale.value,
    existing_pipeline: keepExisting ? (activeScriptPipeline.value ?? undefined) : undefined,
    existing_roster: buildSeriesRosterForParse(
      matchedSeriesState.value?.characters,
      matchedSeriesState.value?.scenes,
      effectiveCharacters.value,
      effectiveScenes.value,
    ),
    until_shots: untilShots,
    stop_at: stopAt,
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
    if (!project.value?.project_id) throw new Error('repair project must be saved first');
    return api.gen.scriptParseRepairRequestPreview({
      project_id: project.value.project_id,
      finding_ids: pendingRepairPayload.value.findingIds,
      user_note: instruction || pendingRepairPayload.value.userNote,
    });
  }
  return api.gen.scriptParsePreview(buildRunPreviewRequest(instruction) as never);
}

const scriptTargetDurationOptions = [45, 60, 90, 120, 180, 240];

function scriptParseDurationEstimate(targetDurationSec: number, segmentDurationSec: number) {
  const beats = project.value?.chapter_analysis?.scene_beats ?? [];
  const count = Math.max(2, beats.length);
  const total = allocateShotDurations({
    sceneCount: count,
    targetDurationSec,
    defaultSegmentSec: segmentDurationSec,
    beatTexts: beats.length ? beats.map((scene) => scene.beat) : undefined,
  }).reduce((sum, sec) => sum + sec, 0);
  return { count, total };
}

function currentScriptParseRunParameters(): ScriptParseRunParameters {
  const lv = project.value;
  const segmentDurationSec = Math.max(1, lv?.segment_duration_sec ?? 5);
  const targetDurationSec = Math.max(segmentDurationSec, lv?.target_duration_sec ?? 60);
  const targetDurationOptions = Array.from(new Set([...scriptTargetDurationOptions, targetDurationSec])).sort((a, b) => a - b);
  const estimate = scriptParseDurationEstimate(targetDurationSec, segmentDurationSec);
  return {
    targetDurationSec,
    segmentDurationSec,
    targetDurationOptions,
    segmentDurationOptions: Array.from(new Set([...segmentDurationOptions, segmentDurationSec])).sort((a, b) => a - b),
    estimatedShotCount: estimate.count,
    estimatedTotalDurationSec: estimate.total,
    onChange: onScriptParseParametersChange,
  };
}

function onScriptParseParametersChange(patch: { targetDurationSec?: number; segmentDurationSec?: number }) {
  if (patch.targetDurationSec) onTargetDurationChange(patch.targetDurationSec);
  if (patch.segmentDurationSec) onSegmentDurationChange(patch.segmentDurationSec);
  const params = runConfirmation.pending?.parseParameters;
  if (!params) return;
  const next = currentScriptParseRunParameters();
  params.targetDurationSec = next.targetDurationSec;
  params.segmentDurationSec = next.segmentDurationSec;
  params.targetDurationOptions = next.targetDurationOptions;
  params.estimatedShotCount = next.estimatedShotCount;
  params.estimatedTotalDurationSec = next.estimatedTotalDurationSec;
}

function openRunConfirmation(kind: RunConfirmKind, stage = '') {
  const seriesId = project.value?.series_id;
  if (!seriesId) {
    toast.warning($tt('video.longVideoStandaloneRemoved'));
    return;
  }
  runConfirmKind.value = kind;
  runConfirmStage.value = stage;
  runConfirmLastError.value = scriptParseError.value || activeScriptPipeline.value?.workflow.error || '';
  runConfirmation.open({
    title: runConfirmTitle.value,
    confirmLabel: runConfirmActionLabel.value,
    modelLabel: effectiveScriptParseLlmModel.value || '',
    lastError: runConfirmLastError.value,
    warning: runConfirmWarning.value,
    resumeStage: runConfirmStage.value,
    running: () => runConfirmBusy.value,
    // Duration knobs belong to shot generation (gate2), not facts parse (gate1).
    parseParameters: kind === 'shots' ? currentScriptParseRunParameters() : undefined,
    previewRequest: previewRunRequest,
    buildRequest: buildRunPreviewRequest,
    confirm: onRunConfirm,
  });
  const gate = kind === 'parse' || (kind === 'resume' && !factsApproved.value)
    ? 'facts'
    : kind === 'shots'
      ? 'shots'
      : currentReviewGate();
  void router.push({
    name: 'long_video_series',
    params: { seriesId },
    query: { tab: 'tasks', confirm: '1', project: project.value?.project_id, gate },
  });
}

async function onRunConfirm(instruction: string) {
  if (pipelineBusy()) return;
  const kind = runConfirmKind.value;
  if (kind === 'expand') {
    await executeScriptExpand(instruction);
    await finalizeProjectRunConfirmation();
    return;
  }
  // Persist local edits so preview/run use the same script as the editor.
  await persistProjectToServer({ silent: true });
  runConfirmation.close();
  if (kind === 'parse') {
    await runScriptParsePipeline(instruction, runConfirmStage.value === 'r1' ? 'r1' : 'gate1');
  } else if (kind === 'shots') {
    await runExpandPipeline({ mode: 'full', instruction });
  } else if (kind === 'resume') {
    await executeResumePipeline(instruction);
  } else if (kind === 'rerun' && pendingRerunPayload.value) {
    await executeRerunPipelineStage(pendingRerunPayload.value, instruction);
  } else if (kind === 'repair' && pendingRepairPayload.value) {
    await executePipelineRepairPreview(pendingRepairPayload.value, instruction);
  }
  await finalizeProjectRunConfirmation();
}

async function finalizeProjectRunConfirmation() {
  await persistProjectToServer({ silent: true });
  const seriesId = project.value?.series_id;
  if (seriesId) appEvents.emit('project-tasks-changed', { seriesId });
}

async function onScriptExpand() {
  const lv = project.value;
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
    longVideoProject.patchProject({ script_text: next });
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

async function runBlueprintProjectPipeline(projectId: string, options: import('@/utils/api').ProductionRunOptions): Promise<import('@/utils/api').ScriptParsePipelineResult | null> {
  scriptParseProgressPhase.value = 'story_global';
  scriptParseProgressMessage.value = uiLocale.value.startsWith('zh') ? '生成故事包、独立审校并复验' : 'Generating and independently reviewing the story bundle';
  try {
    await api.production.runBlueprint(projectId, options);
    scriptParseProgressPhase.value = 'direction_scenes';
    scriptParseProgressMessage.value = uiLocale.value.startsWith('zh') ? '载入复验后的制作蓝图' : 'Loading the revalidated production blueprint';
    return await api.gen.scriptParseGetPipeline(projectId);
  } catch (error: unknown) {
    const message = error instanceof Error ? error.message : String(error);
    scriptParseError.value = message;
    handlePipelineStreamError(message, error);
    return null;
  }
}

async function onApprovePipelineBlueprint() {
  const projectId = project.value?.project_id;
  if (!projectId) return;
  pipelineApproving.value = true;
  scriptParseError.value = '';
  try {
    const review = await api.production.blueprintReview(projectId);
    await api.production.approveBlueprint(projectId, { version: String(review.version ?? ''), hash: String(review.content_hash ?? ''), approved_by: 'workbench' });
    const result = await api.gen.scriptParseGetPipeline(projectId);
    await applyPipelineResult(result, { mergeCharacters: true, applyShots: true });
    if (result.script_pipeline.episode_exit) {
      await persistApprovedEpisodeExit(result.script_pipeline.episode_exit);
    }
    toast.success(uiLocale.value.startsWith('zh') ? '制作蓝图已确认，可开始媒体生产' : 'Production blueprint approved; media production is unlocked');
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

async function onScriptParse() {
  openRunConfirmation('parse');
}

/**
 * Standalone projects: write cast/scenes onto the project.
 * Episode mode: style only onto series — cast/scenes attach via {@link attachParseRosterToEpisode}.
 */
function commitSharedRoster(opts: {
  characters: LongVideoCharacter[];
  scenes: LongVideoScene[];
  style_anchor?: string;
  character_anchor?: string;
}): Pick<LongVideoProjectState, 'characters' | 'scenes' | 'style_anchor' | 'character_anchor'> {
  const lv = project.value;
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
  cast: NonNullable<LongVideoProjectState['cast']>;
  characters: LongVideoCharacter[];
  scene_cast: NonNullable<LongVideoProjectState['scene_cast']>;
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
  const lv = project.value!;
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
  const lv = project.value;
  if (!lv) return;
  if (!value) {
    setProjectWithChapterSync({ ...lv, chapter_analysis: value });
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
  setProjectWithChapterSync({
    ...lv,
    chapter_analysis: value,
    ...roster,
  });
}

function onTargetDurationChange(value: number) {
  patchProjectField('target_duration_sec', value);
}

function onSegmentDurationChange(value: number) {
  const sec = Math.max(1, Number(value) || 5);
  longVideoProject.patchProject({ segment_duration_sec: sec });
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
  const lv = project.value;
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
  let episodePatch: Partial<LongVideoProjectState> = {};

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

  setProjectWithChapterSync({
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
  const lv = project.value;
  if (!lv) return;
  setProjectWithChapterSync({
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

async function runScriptParsePipeline(instruction = '', stopAt = 'gate1') {
  if (pipelineBusy()) return;
  scriptParseError.value = '';
  scriptParseProgressPhase.value = 'r0';

  const lv = project.value;
  if (!lv) return;
  const text = scriptText.value.trim();
  if (!text) {
    toast.warning($tt('video.longVideoScriptNeedText'));
    return;
  }

  const mergeCharacters = true;

  await ensureProjectSavedForGeneration();
  const projectId = project.value?.project_id ?? lv.project_id ?? '';
  const parseModel = effectiveScriptParseLlmModel.value?.trim() || '';

  const pipelineResult = await runBlueprintProjectPipeline(projectId, {
    model: parseModel,
    locale: uiLocale.value,
    target_duration_sec: lv.target_duration_sec,
    preferred_shot_sec: lv.segment_duration_sec,
    instruction,
  });
  scriptParseProgressPhase.value = '';
  scriptParseProgressMessage.value = '';
  if (!pipelineResult?.script_pipeline) {
    if (!scriptParseError.value) {
      scriptParseError.value = $tt('video.longVideoChapterAnalyzeFailedGeneric');
    }
    return;
  }

  await applyPipelineResult(pipelineResult, { mergeCharacters, clearShots: true });
  toast.success($tt('video.longVideoPipeParseOk'));
  // Stay on script tab for Gate1 review — do not auto-jump to cast.
}

async function onResumePipeline() {
  if (pipelineBusy()) return;
  const pipe = activeScriptPipeline.value;
  const stage = resumeStageFromPipeline(pipe);
  if (!pipe || !stage) return;
  openRunConfirmation('resume', stage);
}

async function executeResumePipeline(instruction = '') {
  const pipe = activeScriptPipeline.value;
  const stage = resumeStageFromPipeline(pipe);
  if (!pipe || !stage) return;
  scriptParseError.value = '';
  if (pipe.workflow.facts_approved || ['r5', 'r6', 'r7', 'gate2'].includes(stage)) {
    await runExpandPipeline({ mode: 'full', instruction });
    return;
  }
  await runScriptParsePipeline(instruction);
}

async function onRerunPipelineStage(payload: { stage: string; sceneId?: string; sceneIds?: string[]; shotId?: string }) {
  if (pipelineBusy()) return;
  const pipe = activeScriptPipeline.value;
  if (!pipe) return;
  const warnings: string[] = [];
  if (rerunClearsFactsApproval(payload.stage) && pipe.workflow.facts_approved) {
    warnings.push($tt('video.longVideoPipeRerunClearsFacts'));
  }
  if (rerunClearsShotsApproval(payload.stage) && pipe.workflow.shots_approved) {
    warnings.push($tt('video.longVideoPipeRerunClearsShots'));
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
  const lv = project.value;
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
    long_video_project_id: lv?.project_id,
    rerun_stage: payload.stage,
    only_scene_ids: payload.sceneIds ?? (payload.sceneId ? [payload.sceneId] : undefined),
    only_shot_ids: payload.shotId ? [payload.shotId] : undefined,
    target_duration_sec: lv?.target_duration_sec ?? 60,
    segment_duration_sec: lv?.segment_duration_sec ?? 5,
    max_clip_sec: MAX_SHOT_DURATION_SEC,
  }, {
    quietSuccess: true,
    forShots: factsApproved.value,
    onProgress: onParseProgress,
    onCheckpoint: persistPipelineCheckpoint,
    onError: handlePipelineStreamError,
  });
  if (!result?.script_pipeline) return false;
  await applyPipelineResult(result, {
    mergeCharacters: true,
    clearShots: false,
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

async function applyPipelineResult(
  result: import('@/utils/api').ScriptParsePipelineResult,
  opts: { mergeCharacters?: boolean; clearShots?: boolean; applyShots?: boolean } = {},
) {
  const lv = project.value;
  if (!lv) return;
  if (result.project_state) {
    applyServerProject({ id: lv.project_id!, title: lv.title ?? '', state: result.project_state }, { silent: true });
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
  if (pipe.workflow.facts_approved && result.characters?.length) {
    await applyPipelineRoster(result, { mergeCharacters: opts.mergeCharacters ?? true });
  }
  const base = project.value ?? lv;
  let nextShots = base.shots;
  if (opts.clearShots) {
    nextShots = [];
    // Drop stale gate2 artifacts from the pipeline copy so Tasks shows facts confirm.
    if (pipe.workflow?.awaiting_review === 'facts' || !pipe.workflow?.facts_approved) {
      pipe = {
        ...pipe,
        shot_list: [],
        generation_packages: [],
        audit_report: undefined,
        workflow: {
          ...pipe.workflow,
          shots_approved: false,
        },
      };
    }
  } else if (opts.applyShots && result.shots?.length) {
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
  setProjectWithChapterSync({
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

async function onApprovePipelineFacts() {
  const pipe = activeScriptPipeline.value;
  if (!pipe) return;
  pipelineApproving.value = true;
  scriptParseError.value = '';
  try {
    const saved = await persistProjectToServer({ silent: true });
    const projectId = project.value?.project_id;
    if (!saved || !projectId) throw new Error('facts review project could not be saved');
    const result = await api.gen.scriptParseApproveFacts(projectId);
    await applyPipelineResult(result, { mergeCharacters: true, clearShots: false });
    toast.success($tt('video.longVideoPipeFactsOk'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    scriptParseError.value = msg;
    toast.error($tt('studio.error', { msg }));
  } finally {
    pipelineApproving.value = false;
  }
}

function onUpdateEpisodeExit(exit: NonNullable<LongVideoProjectState['episode_exit']>) {
  const pipe = activeScriptPipeline.value;
  if (!pipe) return;
  const nextExit = { ...exit, source_episode_id: project.value?.project_id, source_version_id: pipe.version_id };
  longVideoProject.patchProject({
    episode_exit: nextExit,
    script_pipeline: { ...pipe, episode_exit: nextExit },
  });
}

/**
 * Gate 2 stores the audited exit contract on the pipeline. If the series-side
 * continuity write was lost (revision race), heal it on project load so the next
 * episode still inherits a read-only opening bridge.
 */
async function backfillEpisodeExitFromPipeline() {
  const lv = project.value;
  const series = activeSeriesDetail.value;
  const exit = lv?.script_pipeline?.episode_exit;
  if (!lv?.project_id || !lv.series_id || !series || series.id !== lv.series_id) return;
  if (!exit?.ending_summary?.trim()) return;
  if (series.state.episode_continuity?.[lv.project_id]?.exit_state) return;
  try {
    await persistApprovedEpisodeExit(exit);
  } catch {
    /* best-effort heal; the pipeline still holds the approved exit contract */
  }
}

async function persistApprovedEpisodeExit(exit: NonNullable<LongVideoProjectState['episode_exit']>) {  const lv = project.value;
  const series = activeSeriesDetail.value;
  if (!lv?.project_id || !lv.series_id || !series) return;
  const projectId = lv.project_id;
  const sourceID = lv.continuity_bridge?.previous_episode_id;
  const sourceExit = sourceID
    ? series.state.episode_continuity?.[sourceID]?.exit_state?.ending_summary
      ?? series.state.episode_continuity?.[sourceID]?.prev_summary
    : undefined;
  const withExit = (state: LongVideoSeriesState): LongVideoSeriesState => ({
    ...state,
    episode_continuity: {
      ...(state.episode_continuity ?? {}),
      [projectId]: {
        prev_summary: sourceExit ?? lv.continuity_bridge?.previous_ending_summary ?? lv.opening_from_prev ?? '',
        ending_summary: exit.ending_summary,
        exit_state: exit,
      },
    },
  });
  let saved: Awaited<ReturnType<typeof api.longVideo.updateSeries>>;
  try {
    saved = await api.longVideo.updateSeries(series.id, {
      title: series.title,
      state: withExit(series.state),
    });
  } catch (e: unknown) {
    if (!isRevisionConflictError(e)) throw e;
    // The Gate 2 approval bumped the series revision server-side; adopt it and
    // merge this episode's exit into the latest series state so parallel episode
    // writes are not clobbered.
    const fresh = await api.longVideo.getSeries(series.id);
    saved = await api.longVideo.updateSeries(series.id, {
      title: fresh.title || series.title,
      state: withExit(defaultSeriesState(fresh.state ?? {})),
    });
  }
  activeSeriesDetail.value = {
    ...saved,
    state: defaultSeriesState(saved.state ?? series.state),
  };
}

async function onApprovePipelineShots() {
  const pipe = activeScriptPipeline.value;
  if (!pipe) return;
  pipelineApproving.value = true;
  scriptParseError.value = '';
  try {
    const saved = await persistProjectToServer({ silent: true });
    const projectId = project.value?.project_id;
    if (!saved || !projectId) throw new Error('shots review project could not be saved');
    let result: import('@/utils/api').ScriptParsePipelineResult;
    try {
      result = await api.gen.scriptParseApproveShots(projectId);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      if (!/direction review required/i.test(msg)) throw e;
      // A shot edit (or a rerun) invalidated the direction audit; Gate 2 cannot
      // approve without a review bound to this version. Run it, persist, retry once.
      toast.info($tt('video.longVideoPipeAuditRunning'));
      const audited = await runRerunPipelineStage({ stage: 'direction_review' });
      if (!audited || !pipelineAuditFresh(activeScriptPipeline.value)) throw e;
      const reSaved = await persistProjectToServer({ silent: true });
      if (!reSaved) throw e;
      result = await api.gen.scriptParseApproveShots(projectId);
    }
    await applyPipelineResult(result, { applyShots: true });
    const approved = await persistProjectToServer({ silent: true });
    if (!approved) throw new Error('approved Gate 2 artifacts could not be saved');
    const exit = result.script_pipeline.episode_exit;
    if (exit) {
      await persistApprovedEpisodeExit(exit);
      longVideoProject.patchProject({ episode_exit: exit, script_pipeline: result.script_pipeline });
      await persistProjectToServer({ silent: true });
    }
    toast.success($tt('video.longVideoPipeShotsOk'));
    onEditorTabChange('storyboard');
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    scriptParseError.value = msg;
    toast.error($tt('studio.error', { msg }));
  } finally {
    pipelineApproving.value = false;
  }
}

function onRunPipelineToGate(gate: 'gate1' | 'gate2') {
  if (pipelineBusy()) return;
  pendingRerunPayload.value = null;
  runConfirmWarning.value = '';
  if (gate === 'gate1') {
    openRunConfirmation('parse', 'gate1');
  } else {
    openRunConfirmation('shots', 'gate2');
  }
}

async function onGeneratePipelineShots() {
  if (!factsApproved.value) {
    toast.warning($tt('video.longVideoPipeNeedFacts'));
    return;
  }
  openRunConfirmation('shots', 'r5');
}

/** Gate 2 production edit: the server validates the patch against the locked
 * story, publishes a new immutable shot version and re-opens Gate 2. */
async function onEditProductionShot(payload: { shot_id: string; patch: Record<string, unknown> }) {
  const projectId = project.value?.project_id;
  if (!projectId || !payload?.shot_id || pipelineBusy()) return;
  scriptParseError.value = '';
  try {
    const saved = await persistProjectToServer({ silent: true });
    if (!saved) throw new Error('shot edit project could not be saved');
    const result = await api.gen.scriptParseEditShot(
      projectId,
      payload.shot_id,
      payload.patch as import('@/types').ShotProductionEditPayload,
    );
    await applyPipelineResult(result, {
      mergeCharacters: true,
      clearShots: false,
      applyShots: Boolean(result.shots?.length),
    });
    await persistProjectToServer({ silent: true });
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
    const saved = await persistProjectToServer({ silent: true });
    const projectId = project.value?.project_id;
    if (!saved || !projectId) throw new Error('repair project could not be saved');
    const result = await api.gen.scriptParseRepairPreview({
      project_id: projectId,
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

async function onPipelineApplyRepair(previewPipe: import('@/types').ScriptPipeline) {
  const pipe = previewPipe || pendingRepairPipeline.value;
  if (!pipe?.repair_run_id || !project.value?.project_id) return;
  pipelineApplyingRepair.value = true;
  try {
    const result = await api.gen.scriptParseApplyPatches(project.value.project_id, pipe.repair_run_id);
    if (result.script_pipeline.workflow.awaiting_review === 'facts') {
      // Commit invalidation before replacing the storyboard; otherwise a repair
      // that clears shots is lost and stale media can be rendered under a new version.
      const current = project.value;
      if (current) longVideoProject.patchProject({ script_pipeline: result.script_pipeline });
      await persistProjectToServer({ silent: true });
      await applyPipelineResult(result, { mergeCharacters: true, clearShots: true });
      return;
    }
    await applyPipelineResult(result, {
      mergeCharacters: true,
      clearShots: false,
      applyShots: Boolean(result.shots?.length),
    });
    pendingRepairPipeline.value = null;
    briefPanelRef.value?.discardRepairPreview?.();
    toast.success($tt('video.longVideoPipeRepairApplied'));
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.error($tt('studio.error', { msg }));
  } finally {
    pipelineApplyingRepair.value = false;
  }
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
  const lv = project.value;
  if (opts.mode === 'beat') beatRegeneratingIndex.value = opts.beatIndex;
  if (!lv || !pipe?.workflow.facts_approved) {
    scriptParseError.value = $tt('video.longVideoPipeNeedFacts');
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
  scriptParseProgressPhase.value = opts.mode === 'beat' ? 'r6' : 'r5';

  await ensureProjectSavedForGeneration();
  const result = await scriptParseProcess(
    {
      script_text: scriptText.value.trim(),
      title: (lv.chapter_title || '').trim(),
      locale: uiLocale.value,
      model: effectiveScriptParseLlmModel.value || undefined,
      long_video_project_id: project.value?.project_id ?? lv.project_id,
      existing_pipeline: pipe,
      existing_roster: buildSeriesRosterForParse(
        matchedSeriesState.value?.characters,
        matchedSeriesState.value?.scenes,
        effectiveCharacters.value,
        effectiveScenes.value,
      ),
      continuity_bridge: continuityBridgeForParse(lv),
      instruction: opts.mode === 'full' ? opts.instruction : undefined,
      rerun_stage: opts.mode === 'beat' ? 'r6' : undefined,
      only_shot_ids: opts.mode === 'beat' ? onlyShotIds : undefined,
      until_shots: opts.mode === 'full',
      stop_at: opts.mode === 'full' ? 'gate2' : undefined,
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
  longVideoProject.setSelection(null);
}

function onSelectSegment(index: number) {
  longVideoProject.setSelection({ kind: 'segment', index });
}

function onSelectBeatGroup(groupId: string) {
  longVideoProject.setSelection({ kind: 'beat_group', groupId });
  const idx = shots.value.findIndex((s) => s.segment_group_id === groupId);
  if (idx >= 0) onSelectSegment(idx);
  requestAnimationFrame(() => {
    const el = document.querySelector(`[data-group-id="${CSS.escape(groupId)}"]`);
    el?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });
}

function onUpdateCharacters(characters: LongVideoCharacter[]) {
  const lv = project.value;
  if (!lv) return;
  characters = normalizeCharacterRoster(characters);
  const style = effectiveStyleAnchor.value;
  const character_anchor = syncRosterToCharacterAnchor(characters, style);
  if (lv.series_id && activeSeriesDetail.value?.id === lv.series_id) {
    const seriesChars = activeSeriesDetail.value.state.characters ?? [];
    const persisted = persistEpisodeCastEdits(characters, lv.cast, seriesChars);
    setProjectWithChapterSync({
      ...lv,
      characters: persisted.characters,
      cast: persisted.cast,
      character_anchor,
    });
    return;
  }
  setProjectWithChapterSync({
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
  const lv = project.value;
  if (!lv) return;
  const character_anchor = syncRosterToCharacterAnchor(effectiveCharacters.value, styleAnchor);
  if (lv.series_id && activeSeriesDetail.value?.id === lv.series_id) {
    const st = { ...activeSeriesDetail.value.state, style_anchor: styleAnchor };
    activeSeriesDetail.value = { ...activeSeriesDetail.value, state: st };
    setProjectWithChapterSync({
      ...lv,
      style_anchor: styleAnchor,
      character_anchor,
    });
    scheduleSeriesPersist();
    return;
  }
  setProjectWithChapterSync({
    ...lv,
    style_anchor: styleAnchor,
    character_anchor,
  });
}

function onUpdateVisual(index: number, value: string) {
  const lv = project.value;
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
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

function onUpdateMotion(index: number, value: string) {
  const lv = project.value;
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
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

function onUpdateCastLooks(index: number, castLooks: LongVideoShotCastLook[]) {
  const lv = project.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) => {
    if (i !== index) return s;
    return invalidateShotArtifactsOnBindingChange(s, { ...s, cast_looks: castLooks });
  });
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

function onUpdateSceneLook(index: number, sceneLook: LongVideoShotSceneLook | undefined) {
  const lv = project.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) => {
    if (i !== index) return s;
    const next = { ...s };
    if (sceneLook) next.scene_look = sceneLook;
    else delete next.scene_look;
    return invalidateShotArtifactsOnBindingChange(s, next);
  });
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

function onUpdateDuration(index: number, value: number) {
  const lv = project.value;
  if (!lv) return;
  const sec = Math.max(1, Number(value) || 5);
  const shotsNext = lv.shots.map((s, i) =>
    i === index ? markShotStalePreservingTakes({ ...s, duration_sec: sec }) : s,
  );
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

function onUpdateChainMode(index: number, value: LongVideoChainMode) {
  const lv = project.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) => {
    if (i !== index) return s;
    const stored = value === lv.chain_mode ? undefined : value;
    if (stored === s.chain_mode) return s;
    return invalidateSegmentAsset({ ...s, chain_mode: stored });
  });
  longVideoProject.setProject({ ...lv, shots: shotsNext });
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
      : flattenExpandBeatsFromChapter(project.value?.chapter_analysis?.scene_beats);
  return resolveExpandBeatsAround(flat, shot.narrative_beat_index);
}

async function onPolishMotion(index: number) {
  const lv = project.value;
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
  const lv = project.value;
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
  const id = project.value?.final_asset_id;
  if (!id) return;
  window.open(`/api/assets/${encodeURIComponent(id)}/file`, '_blank', 'noopener,noreferrer');
}

function onAddKeyframe() {
  const lv =
    project.value ||
    defaultLongVideoProject({
      keyframe_model: defaultKeyframeModel.value,
      segment_video_model: defaultSegmentModel.value,
      title: projectTitle.value,
    });
  const id = nextShotId(lv.shots);
  const shotsNext = [...lv.shots, createEmptyShot(lv.shots.length, id)];
  longVideoProject.setProject({
    ...lv,
    shots: shotsNext,
    selection: { kind: 'segment', index: shotsNext.length - 1 },
  });
}

function onInsertKeyframeBefore(index: number) {
  const lv = project.value;
  if (!lv) return;
  const id = nextShotId(lv.shots);
  const { shots: shotsNext, newIndex } = insertKeyframeBefore(lv.shots, index, id);
  longVideoProject.setProject({
    ...lv,
    shots: shotsNext,
    selection: { kind: 'segment', index: newIndex },
  });
}

function onInsertKeyframeAfter(index: number) {
  const lv = project.value;
  if (!lv) return;
  const id = nextShotId(lv.shots);
  const { shots: shotsNext, newIndex } = insertKeyframeAfter(lv.shots, index, id);
  longVideoProject.setProject({
    ...lv,
    shots: shotsNext,
    selection: { kind: 'segment', index: newIndex },
  });
}

async function onRemoveKeyframe(index: number) {
  const lv = project.value;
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
  longVideoProject.setProject({
    ...lv,
    shots: result.shots,
    selection: result.selection,
  });
}

function onClearKeyframe(index: number) {
  const lv = project.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) =>
    i === index ? { ...s, keyframe_asset_id: undefined, status: 'draft' as const } : s,
  );
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

function onClearSegment(index: number) {
  const lv = project.value;
  if (!lv) return;
  const shotsNext = lv.shots.map((s, i) => {
    if (i !== index) return s;
    const next = { ...s, segment_asset_id: undefined };
    if (next.status === 'segment_ready') {
      next.status = next.keyframe_asset_id ? ('keyframe_ready' as const) : ('draft' as const);
    }
    return next;
  });
  longVideoProject.setProject({ ...lv, shots: shotsNext });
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
  const lv = project.value;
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
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

function markShotGenerationError(index: number, message: string) {
  const lv = project.value;
  if (!lv?.shots[index]) return;
  const shotsNext = lv.shots.map((shot, i) => i === index ? { ...shot, status: 'failed' as const, error: message } : shot);
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

function clearFailedGenerationRun(index: number, kind: 'keyframe' | 'segment') {
  failedGenerationRuns.value = failedGenerationRuns.value.filter((row) => row.index !== index || row.kind !== kind);
}

function clearShotGenerationError(index: number) {
  const lv = project.value;
  const shot = lv?.shots[index];
  if (!lv || !shot?.error) return;
  const shotsNext = lv.shots.map((row, i) => i === index ? {
    ...row,
    status: row.segment_asset_id ? 'segment_ready' as const : row.keyframe_asset_id ? 'keyframe_ready' as const : 'draft' as const,
    error: undefined,
  } : row);
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

function waitForImageTask(tid: string): Promise<{ assetId: string | null }> {
  return new Promise((resolve, reject) => {
    let assetId: string | null = null;
    api.gen.streamMediaTask(tid, {
      onResult: (resultData: unknown) => {
        const data = resultData as { asset_ids?: string[] };
        const ids = data?.asset_ids || [];
        if (ids.length > 0) assetId = ids[0];
      },
      onDone: (doneData: unknown) => {
        tasksStore.unregisterPageOwnedStream(tid);
        const data = doneData as { status: string };
        if (data.status === 'completed') resolve({ assetId });
        else reject(new Error('keyframe generation failed'));
      },
      onError: () => {
        tasksStore.unregisterPageOwnedStream(tid);
        reject(new Error('connection lost'));
      },
    });
  });
}

async function onGenerateKeyframe(index: number): Promise<boolean> {
  const lv = project.value;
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
  if (activeScriptPipeline.value && !shotsApproved.value) {
    toast.warning($tt('video.longVideoPipeNeedShotsReview'));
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

  const meta = withProjectMetadata({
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
  const { width, height } = outputSizePixels.value;
  const t2iPrompt = keyframeGenerationPrompt(keyframeText, keyframeContextForShot(shot), {
    referenceBindings: orderBindingsByAssetIds(refBindings, castRefIds),
  });

  clearShotGenerationError(index);
  keyframeGeneratingIndex.value = index;
  try {
    await ensureProjectSavedForGeneration();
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
    // v4: keyframe T2I/I2I stays per-shot; the legacy render-plan staging wrapper is gone.
    const genBody: Record<string, unknown> = {
      model: modelStr,
      prompt: t2iPrompt,
      ...(negativePrompt ? { negative_prompt: negativePrompt } : {}),
      ...inference,
      metadata: meta,
    };
    const submitRes = await api.gen.createImageGeneration(genBody);

    const tid = taskIdFromSubmitResponse(submitRes);
    if (!tid) throw new Error('no task id');
    tasksStore.registerPageOwnedStream(tid);
    const { assetId } = await waitForImageTask(tid);
    if (!assetId) throw new Error('no asset');
    const latest = project.value ?? lv;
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
    longVideoProject.setProject({ ...latest, shots: shotsNext });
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
  const lv = project.value;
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
  longVideoProject.setProject({ ...lv, shots: shotsNext });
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
    const lv = project.value;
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
    longVideoProject.setProject({ ...lv, shots: shotsNext });
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e);
    toast.warning($tt('video.longVideoTailFrameExtractFailed', { msg }));
  }
}

// ---- v4 ShotGroup media execution (the only video path; no per-shot slots) ----

const filmProvidersSettings = ref<FilmSettingsPayload['providers'] | null>(null);
async function ensureFilmProviders(): Promise<FilmSettingsPayload['providers']> {
  if (filmProvidersSettings.value) return filmProvidersSettings.value;
  const settings = await api.settings.getFilmSettings();
  filmProvidersSettings.value = settings.providers;
  return settings.providers;
}

/** Resolve the verified capability row for a profile_id/model_id ref. Fail loud. */
function omniCapabilityForRef(providers: FilmSettingsPayload['providers'], modelRef: string): OmniCapability {
  const bare = modelRef.includes('/') ? modelRef.slice(modelRef.indexOf('/') + 1) : modelRef;
  const row = providers.video_model_params?.[bare];
  if (!row) {
    throw new Error(`model ${bare} has no verified v4 capability row; configure providers.video_model_params (Wan 3.0 / LTX 2.5 / MiniMax H3)`);
  }
  const capability: OmniCapability = {
    model_id: bare,
    omni_multishot: Boolean(row.omni_multishot),
    reference_group: Boolean(row.reference_group),
    audio_driven: Boolean(row.audio_driven),
    native_audio: Boolean(row.native_audio),
    reference_image: Boolean(row.reference_image),
    reference_video: Boolean(row.reference_video),
    reference_audio: Boolean(row.reference_audio),
    keyframed_shot: Boolean(row.keyframed_shot),
    first_frame: Boolean(row.first_frame),
    last_frame: Boolean(row.last_frame),
    video_extend: Boolean(row.video_extend),
    max_group_duration: Number(row.max_group_duration ?? 0),
    min_group_duration: row.min_group_duration,
    max_references: Number(row.max_references ?? 0),
    supported_resolutions: row.supported_resolutions,
    fps: row.fps,
  };
  const err = validateOmniCapability(capability);
  if (err) throw new Error(err);
  return capability;
}

/** Deterministic grouping preview mirroring the server's BuildShotGroups. */
function omniShotInputs(lv: LongVideoProjectState): OmniShotInput[] {
  const lvProd = projectWithEffectiveRoster(lv);
  const chars = lvProd.characters ?? [];
  const scenes = lvProd.scenes ?? [];
  return lvProd.shots.map((shot, index) => {
    const sceneId = shot.scene_look?.scene_id || `S${String(index + 1).padStart(2, '0')}`;
    const locationLook = shot.scene_look?.look_id || '';
    // Mirror BuildShotGroups continuity: scene + location look. Cast looks are
    // carried as the group's reference union, never as a grouping boundary.
    const refs: string[] = [];
    for (const b of shot.cast_looks ?? []) {
      const look = chars.find((c) => c.id === b.character_id)?.looks.find((l) => l.id === b.look_id);
      if (look?.wardrobe_ref_asset_id) refs.push(look.wardrobe_ref_asset_id);
    }
    const sceneLook = scenes.find((s) => s.id === sceneId)?.looks.find((l) => l.id === locationLook);
    if (sceneLook?.reference_asset_id) refs.push(sceneLook.reference_asset_id);
    return {
      shot_ref: shot.id,
      scene_ref: sceneId,
      duration_sec: shotDurationSec(shot),
      continuity_key: `${sceneId}|${sceneId}:${locationLook}`,
      needs_audio_track: shot.audio_plan?.mode === 'post_tts_lipsync_pending',
      reference_asset_refs: [...new Set(refs)],
    };
  });
}

// Read-only server compile shown in the storyboard so the operator sees the
// exact ShotGroup request (dialogue included) before any spend.
const omniGroupPreviews = ref<MediaGroupPreview[]>([]);
const omniPreviewError = ref('');
const omniMediaBoards = ref<GroupMediaBoard[]>([]);
const acceptingTakeId = ref('');
const selectedMediaBoard = computed(() => {
  const preview = omniPreviewForSelection.value;
  return preview ? omniMediaBoards.value.find((board) => board.group_id === preview.group_id) ?? null : null;
});
async function refreshMediaCandidates() {
  const episodeId = project.value?.project_id;
  if (!episodeId || !shotsApproved.value) { omniMediaBoards.value = []; return; }
  try {
    const result = await api.production.mediaCandidates(episodeId);
    omniMediaBoards.value = result.groups ?? [];
  } catch (e: unknown) {
    toast.error(e instanceof Error ? e.message : String(e));
  }
}
async function onAcceptGroupTake(takeId: string) {
  const board = selectedMediaBoard.value;
  const episodeId = project.value?.project_id;
  if (!board || !episodeId || acceptingTakeId.value) return;
  acceptingTakeId.value = takeId;
  try {
    await api.production.mediaAcceptGroup(episodeId, board.group_id, { take_id: takeId, approved_by: 'workbench' });
    await refreshMediaCandidates();
    toast.success(uiLocale.value.startsWith('zh') ? '已选择用于成片的 Take' : 'Take accepted for the final cut');
  } catch (e: unknown) { toast.error(e instanceof Error ? e.message : String(e)); }
  finally { acceptingTakeId.value = ''; }
}
let omniPreviewToken = 0;

async function refreshOmniGroupPreviews() {
  const lv = project.value;
  if (!lv?.project_id || !shotsApproved.value) {
    omniGroupPreviews.value = [];
    omniPreviewError.value = '';
    return;
  }
    const token = ++omniPreviewToken;
    void refreshMediaCandidates();
    try {
    const providers = await ensureFilmProviders();
    const modelRef = String(
      matchedSeriesState.value?.segment_video_model
      || providers.generation_default_model
      || profile.value?.segment_models[0]
      || '',
    ).trim();
    if (!modelRef.includes('/')) {
      omniGroupPreviews.value = [];
      return;
    }
    const { groups } = await api.production.mediaPreview(lv.project_id, { model_profile: modelRef });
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
  if (!shotsApproved.value || !omniGroupPreviews.value.length) return null;
  const sel = selection.value;
  if (!sel || sel.kind !== 'segment') return null;
  const shotId = shots.value[sel.index]?.id;
  if (!shotId) return null;
  return omniGroupPreviews.value.find((g) => g.shot_ids.includes(shotId)) ?? null;
});

watch(
  [() => project.value?.project_id, shotsApproved, () => editorTab.value],
  () => {
    if (editorTab.value === 'storyboard') void refreshOmniGroupPreviews();
  },
  { immediate: true },
);

interface OmniGroupRun {
  plan: ReturnType<typeof buildOmniGroupPlans>[number];  view?: MediaGroupView;
  taskId?: string;
  error?: string;
}

const omniGroupRuns = ref<OmniGroupRun[]>([]);

/** Compile → confirm → submit → ingest every deterministic ShotGroup. */
async function runOmniGroupGeneration(scopeShotIds?: string[]): Promise<void> {
  const lv = project.value;
  if (!lv?.project_id) return;
  if (batchGroupGenerating.value) return;
  if (activeScriptPipeline.value && !shotsApproved.value) {
    toast.warning($tt('video.longVideoPipeNeedShotsReview'));
    return;
  }
  if (toastProductionBlockers()) return;
  batchGroupGenerating.value = true;
  try {
    const providers = await ensureFilmProviders();
    const modelRef = String(
      matchedSeriesState.value?.segment_video_model
      || providers.generation_default_model
      || profile.value?.segment_models[0]
      || '',
    ).trim();
    if (!modelRef || !modelRef.includes('/')) {
      throw new Error('no v4 video model configured; set a profile_id/model_id video default in Settings');
    }
    const capability = omniCapabilityForRef(providers, modelRef);
    const inputs = omniShotInputs(lv);
    const plans = buildOmniGroupPlans(inputs, capability);
    const scoped = scopeShotIds?.length
      ? plans.filter((g) => g.shot_ids.some((id) => scopeShotIds.includes(id)))
      : plans;
    if (!scoped.length) {
      toast.info($tt('video.longVideoBatchNothingToDo'));
      return;
    }
    const ttsPending = scoped.filter((g) => g.needs_audio_track);
    if (ttsPending.length) {
      throw new Error(`${ttsPending.length} group(s) need deterministic TTS tracks (audio_driven); generate the audio tracks before video`);
    }
    const totalSec = scoped.reduce((sum, g) => sum + g.duration_sec, 0);
    try {
      await confirm(
        `${scoped.length} ShotGroups · ${totalSec.toFixed(1)}s · ${modelRef}`,
        scopeShotIds?.length ? $tt('video.filmRunRetryAction') : $tt('video.filmRunConfirmAction'),
        { type: 'warning' },
      );
    } catch {
      return;
    }
    // Server is authoritative: it recompiles every group from the Gate 2 lock.
    await bindEpisodeLookReferences(
      lv.project_id,
      effectiveCharacters.value,
      effectiveScenes.value,
      activeScriptPipeline.value,
    );
    const { groups } = await api.production.mediaCompile(lv.project_id, { model_profile: modelRef });
    const byId = new Map(groups.map((g) => [g.group_id, g]));
    const runs: OmniGroupRun[] = scoped.map((plan) => ({ plan, view: byId.get(plan.group_id) }));
    omniGroupRuns.value = runs;
    for (const run of runs) {
      if (!run.view) {
        run.error = `group ${run.plan.group_id} missing from server compile`;
        continue;
      }
      if (run.view.status === 'generating' || run.view.status === 'media_ready' || run.view.status === 'accepted') {
        // A submitted group is already owned by the production task. Recover
        // its ingest loop instead of double-billing after a page reload.
        run.taskId = run.view.group_id;
        continue;
      }
      try {
        const submitted = await api.production.mediaSubmitGroup(lv.project_id, run.plan.group_id, { model_profile: modelRef });
        const tid = taskIdFromSubmitResponse(submitted);
        if (!tid) throw new Error(submitted.error || 'no task id');
        run.taskId = tid;
      } catch (e: unknown) {
        run.error = e instanceof Error ? e.message : String(e);
      }
    }
    // Poll + ingest: Film downloads the bytes and publishes immutable takes.
    const pending = runs.filter((r) => r.taskId);
    const deadline = Date.now() + 30 * 60_000;
    while (pending.length && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, 5000));
      for (let i = pending.length - 1; i >= 0; i -= 1) {
        const run = pending[i];
        try {
          const task = await api.production.mediaIngestGroup(lv.project_id!, run.plan.group_id);
          if (task.status === 'completed') {
            const assetId = task.asset_ids?.[0];
            if (assetId) applyOmniGroupTake(run, assetId);
            await refreshMediaCandidates();
            pending.splice(i, 1);
          } else if (task.status === 'failed' || task.error) {
            run.error = task.error || 'group generation failed';
            pending.splice(i, 1);
          }
        } catch (e: unknown) {
          run.error = e instanceof Error ? e.message : String(e);
          pending.splice(i, 1);
        }
      }
    }
    for (const run of pending) run.error = 'group ingest timed out; retry from the task center';
    const failed = runs.filter((r) => r.error);
    failedGenerationRuns.value = failed.flatMap((r) =>
      r.plan.shot_ids
        .map((id) => lv.shots.findIndex((s) => s.id === id))
        .filter((idx) => idx >= 0)
        .map((idx) => ({ index: idx, kind: 'segment' as const })),
    );
    if (!failed.length) toast.success($tt('video.batchSubmitted', { count: runs.length }));
    else toast.warning($tt('video.longVideoBatchPartial', { ok: runs.length - failed.length, fail: failed.length }));
  } catch (e: unknown) {
    toast.error($tt('studio.genFailed', { msg: e instanceof Error ? e.message : String(e) }));
  } finally {
    batchGroupGenerating.value = false;
    await loadGallery(true);
  }
}

/** Bind the group take onto its member shots (preview only; EDL stays server-owned). */
function applyOmniGroupTake(run: OmniGroupRun, assetId: string) {
  const lv = project.value;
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
  longVideoProject.setProject({ ...lv, shots: shotsNext });
}

async function onGenerateSegment(index: number) {
  const lv = project.value;
  const shot = lv?.shots[index];
  if (!lv || !shot) return;
  await runOmniGroupGeneration([shot.id]);
}

async function onRetryFailedGeneration() {
  const lv = project.value;
  if (!lv) return;
  const ids = failedGenerationRuns.value
    .map((row) => lv.shots[row.index]?.id)
    .filter((id): id is string => Boolean(id));
  if (!ids.length) return;
  await runOmniGroupGeneration(ids);
}

async function onBatchGenerateCurrentGroup() {
  const lv = project.value;
  if (!lv) return;
  const groupId = selectedBeatGroupId(lv.shots, selection.value);
  if (!groupId) {
    toast.warning($tt('video.longVideoBatchSelectGroup'));
    return;
  }
  const group = groupShotsByBeat(lv.shots).find((g) => g.groupId === groupId);
  const ids = group
    ? group.shotIndices.map((i) => lv.shots[i]?.id).filter((id): id is string => Boolean(id))
    : [];
  if (!ids.length) {
    toast.warning($tt('video.longVideoBatchSelectGroup'));
    return;
  }
  await runOmniGroupGeneration(ids);
}

async function onBatchGenerateAllAnchors() {
  const lv = project.value;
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
  const lv = project.value;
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
  longVideoProject.setProject({
    ...lv,
    shots: shotsNext,
    selection: firstIdx >= 0 ? { kind: 'segment', index: firstIdx } : lv.selection,
  });
  toast.success($tt('video.longVideoInsertAnchorDone'));
}

async function onResplitBeatGroup(groupId: string) {
  const lv = project.value;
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
  longVideoProject.setProject({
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
  } catch (e: unknown) {
    activeSeriesDetail.value = null;
    if (isRevisionConflictError(e)) {
      toast.error($tt('video.longVideoRevisionConflict'));
    } else {
      toast.warning($tt('video.longVideoSeriesLoadFailed'));
    }
  }
}

watch(
  () => props.seriesDetail,
  (detail) => {
    if (!detail?.id) return;
    if (project.value?.series_id && project.value.series_id !== detail.id) return;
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
    if (isRevisionConflictError(e)) {
      toast.error($tt('video.longVideoRevisionConflict'));
      return false;
    }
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
  await persistProjectToServer({ silent: true });
}

function applyServerProject(
  detail: { id: string; title: string; state: Partial<LongVideoProjectState> },
  opts?: { silent?: boolean },
) {
  const base = hydrateCharacterRoster(
    defaultLongVideoProject(detail.state),
    uiLocale.value.startsWith('zh') ? 'zh' : 'en',
  );
  setProjectWithChapterSync({
    ...base,
    project_id: detail.id,
    title: detail.title || detail.state.title,
    series_id: detail.state.series_id,
    episode_number: detail.state.episode_number,
    revision: detail.state.revision,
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
    toast.success($tt('video.longVideoProjectLoaded'));
  }
}

async function persistProjectToServer(opts: { silent?: boolean } = {}): Promise<boolean> {
  const lv = project.value;
  if (!lv) return false;
  if (!lv.project_id && !longVideoHasPersistableContent(lv)) {
    if (!opts.silent) {
      toast.warning($tt('video.longVideoSaveNothing'));
    }
    return false;
  }
  for (let i = 0; i < 50 && savingProject.value; i += 1) {
    await new Promise((r) => setTimeout(r, 40));
  }
  if (savingProject.value) return false;
  savingProject.value = true;
  const title = lv.title?.trim() || $tt('video.longVideoPageTitle');
  try {
    const state = projectStateForServer({ ...lv, title });
    if (lv.project_id) {
      const saved = await api.longVideo.updateProject(lv.project_id, { title, state });
      patchProjectField('title', saved.title);
      if (typeof saved.state?.revision === 'number') {
        patchProjectField('revision', saved.state.revision);
      }
    } else if (lv.series_id) {
      const { project: created } = await api.longVideo.createSeriesEpisode(lv.series_id, {
        title,
        state,
      });
      longVideoProject.patchProject({ project_id: created.id, title: created.title });
      if (!opts.silent) {
        toast.success($tt('video.longVideoProjectCreated'));
      }
    } else {
      toast.warning($tt('video.longVideoStandaloneRemoved'));
      return false;
    }
    longVideoProject.persistNow();
    refreshWorkspaceNav();
    if (!opts.silent && lv.project_id) {
      toast.success($tt('video.longVideoSaveProjectOk'));
    }
    return true;
  } catch (e: unknown) {
    if (isRevisionConflictError(e) && lv.project_id) {
      // A pipeline checkpoint bumped the server revision after this client
      // captured its state. Adopt the server revision and retry once — the
      // in-memory project holds the newer interactive edits (shot edits,
      // ending summary) that must reach the server before Gate approval.
      try {
        const detail = await api.longVideo.getProject(lv.project_id);
        const serverRevision = detail.state?.revision;
        if (typeof serverRevision === 'number') {
          patchProjectField('revision', serverRevision);
          const current = project.value ?? lv;
          const retryState = projectStateForServer({ ...current, title });
          const saved = await api.longVideo.updateProject(lv.project_id, { title, state: retryState });
          patchProjectField('title', saved.title);
          if (typeof saved.state?.revision === 'number') {
            patchProjectField('revision', saved.state.revision);
          }
          longVideoProject.persistNow();
          refreshWorkspaceNav();
          return true;
        }
      } catch (retryErr: unknown) {
        e = retryErr;
      }
    }
    if (isRevisionConflictError(e)) {
      if (!opts.silent) toast.error($tt('video.longVideoRevisionConflict'));
      return false;
    }
    if (!opts.silent) {
      const msg = e instanceof Error ? e.message : String(e);
      toast.error($tt('studio.error', { msg }));
    }
    return false;
  } finally {
    savingProject.value = false;
  }
}

const previewArtifactError = ref('');
const previewGenerating = previewFrameGenerating;
const animaticGenerating = ref(false);
const previewSelectedShot = computed(() => {
  const selected = selection.value;
  return selected?.kind === 'segment' ? shots.value[selected.index] : undefined;
});

async function onGeneratePreviewFrame() {
  const shot = previewSelectedShot.value;
  const episodeId = project.value?.project_id;
  if (!shot || !episodeId || previewGenerating.value) return;
  previewGenerating.value = true;
  previewArtifactError.value = '';
  try {
    const result = await api.production.generatePreviewFrame(episodeId, {
      shot_id: shot.id,
      model_profile: keyframeModelId.value,
      size: projectOutputSize.value,
    });
    const taskId = taskIdFromSubmitResponse(result);
    if (!taskId) throw new Error(uiLocale.value.startsWith('zh') ? '未返回图片任务 ID' : 'No image task id returned');
    await runGenerationTask({ task_id: taskId, id: taskId });
    toast.success(uiLocale.value.startsWith('zh') ? '分镜图已存入本地资产库，请绑定为预演帧。' : 'Preview image saved locally; bind it to the shot.');
  } catch (error) {
    previewArtifactError.value = error instanceof Error ? error.message : String(error);
  } finally {
    previewGenerating.value = false;
    await loadGallery(true);
  }
}

async function onBindPreviewFrame(assetId: string, asFirstFrame: boolean) {
  const shot = previewSelectedShot.value;
  const episodeId = project.value?.project_id;
  if (!shot || !episodeId) return;
  previewArtifactError.value = '';
  try {
    await api.production.bindPreviewFrame(episodeId, { shot_id: shot.id, asset_id: assetId, as_first_frame: asFirstFrame });
    await loadSavedProject(episodeId, { silent: true });
    toast.success(asFirstFrame ? '已明确绑定为视频首帧' : '已采用为预演帧，未改变视频生成语义');
  } catch (error) {
    previewArtifactError.value = error instanceof Error ? error.message : String(error);
  }
}

async function onGenerateAnimatic() {
  const episodeId = project.value?.project_id;
  if (!episodeId || animaticGenerating.value) return;
  animaticGenerating.value = true;
  previewArtifactError.value = '';
  try {
    const result = await api.production.renderAnimatic(episodeId);
    previewAnimaticAssetId.value = result.asset_id;
    await loadGallery(true);
    toast.success(uiLocale.value.startsWith('zh') ? '动态预演已确定性渲染' : 'Animatic rendered deterministically');
  } catch (error) {
    previewArtifactError.value = error instanceof Error ? error.message : String(error);
  } finally {
    animaticGenerating.value = false;
  }
}

async function reconcileAuthoritativePipeline(
  detail: { id: string; state: Partial<LongVideoProjectState> },
  seriesId: string,
) {
  const pipe = detail.state.script_pipeline;
  if (!pipe?.script_id || !pipe.version_id) return;
  try {
    const latest = await api.gen.scriptParseGetPipeline(detail.id);
    if (!latest.project_state) throw new Error('authoritative episode projection missing');
    const fresh = await api.longVideo.getProject(detail.id);
    applyServerProject({ id: fresh.id, title: fresh.title, state: latest.project_state }, { silent: true });
  } catch (e: unknown) {
    // Never silently fall back to a stale approved roster. The error remains
    // visible and the parse/review path can be retried by the user.
    toast.error(e instanceof Error ? e.message : String(e));
    if (seriesId !== activeSeriesDetail.value?.id) await loadSeriesDetail(seriesId);
  }
}

async function loadSavedProject(projectId: string, opts?: { silent?: boolean }) {
  if (project.value?.project_id && project.value.project_id !== projectId) {
    await flushBeforeSwitch();
  }
  try {
    const detail = await api.longVideo.getProject(projectId);
    const sid = detail.state?.series_id;
    if (!sid) {
      // Standalone episodes are no longer supported — only project → episode.
      toast.warning($tt('video.longVideoStandaloneRemoved'));
      await router.replace({ name: 'long_video_projects' });
      return;
    }
    await loadSeriesDetail(sid);
    applyServerProject(detail, opts);
    await reconcileAuthoritativePipeline(detail, sid);
    await backfillEpisodeExitFromPipeline();
  } catch (e: unknown) {
    if (!opts?.silent) {
      toast.warning($tt('video.longVideoProjectLoadFailed'));
    }
    const msg = e instanceof Error ? e.message : String(e);
    if (!opts?.silent) toast.error($tt('studio.error', { msg }));
    throw e;
  }
}

async function saveProject() {
  if (seriesPersistTimer) {
    clearTimeout(seriesPersistTimer);
    seriesPersistTimer = null;
  }
  await persistActiveSeries();
  const saved = await persistProjectToServer({ silent: false });
  if (saved && project.value?.project_id && shotsApproved.value) {
    await bindEpisodeLookReferences(
      project.value.project_id,
      effectiveCharacters.value,
      effectiveScenes.value,
      activeScriptPipeline.value,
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
  const tid = taskIdFromSubmitResponse(submitRes);
  if (!tid) throw new Error('missing task id');
  tasksStore.registerPageOwnedStream(tid);
  generating.value = true;
  return new Promise<void>((resolve, reject) => {
    api.gen.streamMediaTask(tid, {
      onDone: async (doneData: unknown) => {
        generating.value = false;
        tasksStore.unregisterPageOwnedStream(tid);
        const data = doneData as { status: string };
        if (data.status === 'completed') {
          const updated = (await api.gen.getMediaTask(tid)) as {
            result?: { metadata?: { shots?: LongVideoProjectState['shots']; primary_asset_id?: string } };
            metadata?: { long_video?: { shots?: LongVideoProjectState['shots'] } };
          };
          const shotsMeta =
            updated?.result?.metadata?.shots ?? updated?.metadata?.long_video?.shots;
          const primaryId = updated?.result?.metadata?.primary_asset_id;
          if (longVideoProject.project.value) {
            const patch: Partial<LongVideoProjectState> = {};
            if (Array.isArray(shotsMeta)) patch.shots = shotsMeta;
            if (primaryId) patch.final_asset_id = primaryId;
            longVideoProject.patchProject(patch);
          }
          toast.success($tt('studio.genComplete'));
          resolve();
        } else {
          toast.error($tt('studio.genFailed', { msg: '' }));
          reject(new Error('generation failed'));
        }
      },
      onError: () => {
        generating.value = false;
        tasksStore.unregisterPageOwnedStream(tid);
        reject(new Error('connection lost'));
      },
    });
  });
}

async function onDeliveryRendered(result: Record<string, unknown>) {
  const assetId = String(result.asset_id || result.render_asset_id || '');
  if (assetId) longVideoProject.patchProject({ final_asset_id: assetId });
  await loadGallery(true);
}

async function bootstrapEpisodeFromRoute() {
  const projectId = embeddedProjectId.value;
  if (!projectId) {
    await router.replace({ name: 'long_video_projects' });
    return;
  }
  try {
    await loadSavedProject(projectId, { silent: true });
  } catch {
    toast.warning($tt('video.longVideoProjectLoadFailed'));
    await router.replace({ name: 'long_video_projects' });
  }
}

onMounted(async () => {
  await loadRegistry();
  await bootstrapEpisodeFromRoute();
  syncOutputSizeForSegmentModel(segmentModelId.value);
  await loadGallery(true);
});

watch(
  () => embeddedProjectId.value,
  (pid, prev) => {
    if (pid && pid !== prev) void bootstrapEpisodeFromRoute();
  },
);

watch(segmentModelId, (modelId) => {
  syncOutputSizeForSegmentModel(modelId);
});

</script>
