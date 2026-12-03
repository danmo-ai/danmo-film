<template>
  <div v-if="selection" class="lv-inspector">
    <div class="lv-inspector__tabs">
      <DqSegmented
        v-model="activeTab"
        block
        size="sm"
        class="lv-inspector-segmented"
        :options="inspectorTabOptions"
      />
    </div>

    <DqAlert v-if="selectedShot?.error" type="error" :closable="false" class="lv-inspector__generation-error" :title="$tt('video.longVideoGenerationFailed')">
      <p>{{ selectedShot.error }}</p>
      <DqButton size="sm" @click="activeTab === 'frame' ? $emit('generate-keyframe', segmentIndex) : $emit('generate-segment', segmentIndex)">
        {{ $tt('video.filmRunRetryAction') }}
      </DqButton>
    </DqAlert>

    <!-- 分镜图 -->
    <div v-show="activeTab === 'frame' && selectedShot" class="lv-inspector__body">
      <DqAlert
        v-if="isTailChainSegment"
        type="info"
        :closable="false"
        class="lv-inspector__tail-hint"
        :title="tailChainHint"
      />

      <DqAlert
        v-else-if="isPostAnchorLinkedStart"
        type="info"
        :closable="false"
        class="lv-inspector__tail-hint"
        :title="$tt('video.longVideoPostAnchorStartHint')"
      />

      <section v-if="showFramePreview" class="lv-inspector__canvas">
        <div
          class="lv-inspector__preview"
          :class="{
            'is-generating': keyframeGenerating && showFrameCompose,
            'is-empty': !framePreviewUrl && !(keyframeGenerating && showFrameCompose),
          }"
        >
          <img v-if="framePreviewUrl" class="lv-inspector__img" :src="framePreviewUrl" alt="" />
          <div v-else class="lv-inspector__preview-empty">
            <DqIcon :size="22"><PictureFilled /></DqIcon>
            <span v-if="outputSizeLabel">{{ outputSizeLabel }}</span>
            <span v-else>{{ $tt('video.longVideoKeyframePending') }}</span>
          </div>
          <div v-if="keyframeGenerating && showFrameCompose" class="lv-inspector__loading" aria-live="polite">
            <DqIcon :size="24"><Loading /></DqIcon>
          </div>
          <div v-if="showFrameCompose" class="lv-inspector__preview-overlay">
            <button
              type="button"
              class="lv-inspector__overlay-btn"
              :disabled="keyframeGenerating"
              @click="$emit('pick-keyframe-gallery', segmentIndex)"
            >
              {{ $tt('video.longVideoCastPortraitImport') }}
            </button>
            <button
              v-if="selectedShot?.keyframe_asset_id"
              type="button"
              class="lv-inspector__overlay-btn lv-inspector__overlay-btn--danger"
              :disabled="keyframeGenerating"
              @click="$emit('clear-keyframe', segmentIndex)"
            >
              {{ $tt('video.longVideoClearShort') }}
            </button>
          </div>
        </div>
        <DqButton
          v-if="isPostAnchorLinkedStart && faceAnchorIndex != null"
          type="text"
          size="sm"
          class="lv-inspector__jump-anchor"
          @click="$emit('select-segment', faceAnchorIndex!)"
        >
          {{ $tt('video.longVideoJumpToAnchor') }}
        </DqButton>
      </section>

      <p v-if="firstFrameRequirementText" class="lv-inspector__requirement">
        <span class="lv-inspector__requirement-label">{{ $tt('video.longVideoFirstFrameRequirement') }}</span>
        {{ firstFrameRequirementText }}
      </p>
      <p v-if="visibilitySummary" class="lv-inspector__vis-meta">{{ visibilitySummary }}</p>

      <LongVideoKeyframeComposePanel
        v-if="showFrameCompose"
        :prompt="keyframePromptText"
        :model="composeModel"
        :mode="composeMode ?? 'text2img'"
        :params="composeParams"
        :generating="keyframeGenerating"
        :can-generate="canGenerateKeyframe"
        :styles="composeStyles"
        :show-negative-prompt="composeShowNegativePrompt"
        :reference-image="referenceImage"
        :control-image="controlImage"
        :inpaint-source-image="inpaintSourceImage"
        :inpaint-mask-image="inpaintMaskImage"
        :current-model-config="composeModelConfig"
        :compatible-loras="compatibleLoras"
        :compatible-control-nets="compatibleControlNets"
        :control-net-runtime-available="controlNetRuntimeAvailable"
        :enhancing="visualPolishing"
        @update:prompt="$emit('update-visual', segmentIndex, $event)"
        @update:mode="$emit('update-compose-mode', $event)"
        @generate="$emit('generate-keyframe', segmentIndex)"
        @pick-reference="$emit('pick-reference')"
        @remove-reference="$emit('remove-reference')"
        @pick-control="$emit('pick-control')"
        @remove-control="$emit('remove-control')"
        @pick-inpaint-source="$emit('pick-inpaint-source')"
        @remove-inpaint-source="$emit('remove-inpaint-source')"
        @pick-inpaint-mask="$emit('pick-inpaint-mask')"
        @remove-inpaint-mask="$emit('remove-inpaint-mask')"
        @reset-defaults="$emit('reset-compose-defaults')"
        @enhance="$emit('polish-visual', segmentIndex)"
      >
        <template #after-prompt>
          <LongVideoSceneLookPanel
            v-if="(scenes ?? []).length"
            :scenes="scenes ?? []"
            :scene-look="selectedShot?.scene_look"
            :beat-text="shotSceneBeatText"
            :select-id-prefix="`lv-scene-${segmentIndex}`"
            @update:scene-look="$emit('update-scene-look', segmentIndex, $event)"
          />
          <LongVideoCastLookPanel
            v-if="characters.length"
            :characters="characters"
            :cast-looks="selectedShot?.cast_looks ?? []"
            :scene-text="shotCastMatchTextValue"
            :select-id-prefix="`lv-cast-${segmentIndex}`"
            @update:cast-looks="$emit('update-cast-looks', segmentIndex, $event)"
          />
          <LongVideoGenerationPromptPreview
            :preview="keyframeT2iPromptPreview"
            :mode-hint="keyframePromptModeHint"
          />
          <LongVideoT2iProvenancePanel
            :provenance="keyframeT2iProvenance"
            :parse-run-id="parseRunId"
          />
        </template>
      </LongVideoKeyframeComposePanel>

      <DqAlert
        v-if="isFaceAnchor && selectedShot && !selectedShot.keyframe_asset_id && showFrameCompose"
        type="warning"
        :closable="false"
        :title="$tt('video.longVideoAnchorMissingWarn')"
      />
    </div>

    <!-- 分镜视频 -->
    <div v-show="activeTab === 'clip'" class="lv-inspector__body">
      <p v-if="!selectedShot" class="lv-inspector__tab-empty">
        {{ $tt('video.longVideoInspectorClipEmpty') }}
      </p>
      <LongVideoOmniGroupPreview
        v-else-if="omniMode"
        :preview="omniGroupPreview ?? null"
        :error="omniPreviewError ?? ''"
        :media-board="mediaBoard"
        :accepting-take-id="acceptingTakeId"
        :shots="shots"
        :episode-id="projectId"
        :model-ref="omniModelRef"
        :animatic-asset-id="animaticAssetId"
        @accept-take="emit('accept-take', $event)"
        @reviewed="emit('group-reviewed')"
      />
      <template v-else>
        <section class="lv-inspector__canvas">
          <div
            class="lv-inspector__preview"
            :class="{ 'is-generating': segmentGenerating, 'is-empty': !segmentVideoUrl && !segmentGenerating }"
          >
            <video
              v-if="segmentVideoUrl"
              class="lv-inspector__segment-video"
              :src="segmentVideoUrl"
              controls
              playsinline
              preload="metadata"
            />
            <div v-else-if="!segmentGenerating" class="lv-inspector__preview-empty">
              <DqIcon :size="22"><PictureFilled /></DqIcon>
              <span>{{ segmentDurationLabel }}</span>
              <span class="lv-inspector__preview-empty-hint">{{ $tt('video.longVideoSegmentPreviewEmpty') }}</span>
            </div>
            <div v-if="segmentGenerating" class="lv-inspector__loading" aria-live="polite">
              <DqIcon :size="24"><Loading /></DqIcon>
            </div>
            <div v-if="selectedShot.segment_asset_id" class="lv-inspector__preview-overlay">
              <button
                type="button"
                class="lv-inspector__overlay-btn lv-inspector__overlay-btn--danger"
                :disabled="segmentGenerating"
                @click="$emit('clear-segment', segmentIndex)"
              >
                {{ $tt('video.longVideoClearShort') }}
              </button>
            </div>
          </div>
        </section>

        <LongVideoSegmentComposePanel
          :motion-prompt="segmentVideoPrompt"
          :duration-sec="segmentDurationSec"
          :duration-options="segmentDurationOptions"
          :chain-mode="clipChainMode"
          :omni-mode="omniMode"
          :can-use-last-frame="canUseLastFrame"
          :can-use-reference-r2v="canUseReferenceR2v"
          :params="segmentComposeParams"
          :param-schema="segmentParamSchema"
          :num-frames="segmentNumFrames"
          :generating="segmentGenerating"
          :can-generate="canGenerateSegment"
          :can-polish="canPolishMotion"
          :polishing="motionPolishing"
          :missing-keyframe="segmentMissingKeyframe"
          :missing-anchor="segmentMissingAnchor"
          :show-negative-prompt="segmentShowNegativePrompt"
          :show-seed-field="segmentShowSeedField"
          :show-lora="segmentShowLora"
          :compatible-loras="segmentCompatibleLoras"
          @update:motion="$emit('update-motion', segmentIndex, $event)"
          @update:duration="$emit('update-duration', segmentIndex, $event)"
          @update:chain-mode="$emit('update-chain-mode', segmentIndex, $event)"
          @generate="$emit('generate-segment', segmentIndex)"
          @polish="$emit('polish-motion', segmentIndex)"
          @reset-defaults="$emit('reset-segment-defaults')"
        />
        <LongVideoGenerationPromptPreview
          :preview="segmentI2vPromptPreview"
          :mode-hint="$tt('video.longVideoGenerationPromptI2vHint')"
        />
      </template>
    </div>

    <LongVideoRelatedTasks
      v-if="selectedShot?.id"
      :project-id="projectId"
      :shot-id="selectedShot.id"
      :refresh-token="relatedTasksRefreshToken"
      @retry="onRetryRelatedTask"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Loading, PictureFilled } from '@danqing/dq-shell';
import { api } from '@/utils/api';
import {
  buildKeyframeReferenceBindings,
  castReferenceScope,
  keyframeGenerationPrompt,
  keyframePromptContextForShot,
  buildKeyframeT2iProvenance,
  keyframeThumbnailUrl,
  numFramesForDurationSec,
  shotDurationSec,
  shotKeyframeText,
  shotNeedsKeyframe,
  shotVideoPrompt,
  segmentVideoSubmitPreview,
  canGenerateSegmentShot,
  effectiveShotChainMode,
  extractKeyframeShotScene,
  findFaceAnchorShot,
  shotCastMatchText,
  visibilityShortLabel,
} from '@/utils/longVideoProject';
import LongVideoCastLookPanel from './LongVideoCastLookPanel.vue';
import LongVideoSceneLookPanel from './LongVideoSceneLookPanel.vue';
import LongVideoGenerationPromptPreview from './LongVideoGenerationPromptPreview.vue';
import LongVideoT2iProvenancePanel from './LongVideoT2iProvenancePanel.vue';
import LongVideoKeyframeComposePanel from './LongVideoKeyframeComposePanel.vue';
import LongVideoSegmentComposePanel from './LongVideoSegmentComposePanel.vue';
import LongVideoOmniGroupPreview from './LongVideoOmniGroupPreview.vue';
import type { GroupMediaBoard, MediaGroupPreview } from '@/utils/omniRequestCompile';
import LongVideoRelatedTasks from './LongVideoRelatedTasks.vue';
import type { KeyframeComposeParams } from '@/composables/useLongVideoKeyframeCompose';
import type { SegmentComposeParams } from '@/composables/useLongVideoSegmentCompose';
import type {
  LongVideoChainMode,
  LongVideoCharacter,
  LongVideoInspectorTab,
  LongVideoScene,
  LongVideoSelection,
  LongVideoShotCastLook,
  LongVideoShotSceneLook,
  LongVideoShotState,
} from '@/types';
import type { NormalizedParamSpec } from '@/utils/registryParamSchema';

const props = defineProps<{
  shots: LongVideoShotState[];
  selection: LongVideoSelection;
  segmentDurationOptions: number[];
  segmentModelLabel?: string;
  segmentModelSupportsR2v?: boolean;
  segmentComposeParams: SegmentComposeParams;
  segmentParamSchema: Record<string, NormalizedParamSpec>;
  segmentCompatibleLoras?: Record<string, unknown>[];
  segmentShowNegativePrompt?: boolean;
  segmentShowSeedField?: boolean;
  segmentShowLora?: boolean;
  defaultChainMode: LongVideoChainMode;
  /** v4 omni production: group generation only; no keyframe tab or chain modes. */
  omniMode?: boolean;
  /** Server-compiled ShotGroup request for the selected shot (read-only). */
  omniGroupPreview?: MediaGroupPreview | null;
  omniPreviewError?: string;
  mediaBoard?: GroupMediaBoard | null;
  acceptingTakeId?: string;
  /** Video model ref (profile_id/model_id) for group semantic review. */
  omniModelRef?: string;
  /** Episode animatic asset id from the production snapshot state. */
  animaticAssetId?: string;
  keyframeGenerating?: boolean;
  segmentGenerating?: boolean;
  visualPolishing?: boolean;
  motionPolishing?: boolean;
  outputSizeLabel?: string;
  composeModel: string;
  composeParams: KeyframeComposeParams;
  composeStyles: Record<string, { applies_to?: string[]; positive?: string; negative?: string; trigger_words?: string; media_scope?: string }>;
  composeShowNegativePrompt?: boolean;
  composeMode?: string;
  composeModelConfig?: Record<string, unknown> | null;
  compatibleLoras?: Record<string, unknown>[];
  compatibleControlNets?: Record<string, unknown>[];
  controlNetRuntimeAvailable?: boolean;
  referenceImage: { previewUrl: string; path: string } | null;
  controlImage?: { previewUrl: string; path: string } | null;
  inpaintSourceImage?: { previewUrl: string; path: string } | null;
  inpaintMaskImage?: { previewUrl: string; path: string } | null;
  canGenerateKeyframe?: boolean;
  characters?: LongVideoCharacter[];
  scenes?: LongVideoScene[];
  characterAnchor?: string;
  styleAnchor?: string;
  projectId?: string;
  parseRunId?: string;
}>();

const emit = defineEmits<{
  (e: 'accept-take', takeId: string): void;
  (e: 'group-reviewed'): void;
  (e: 'update-visual', index: number, value: string): void;
  (e: 'update-cast-looks', index: number, value: LongVideoShotCastLook[]): void;
  (e: 'update-scene-look', index: number, value: LongVideoShotSceneLook | undefined): void;
  (e: 'update-motion', index: number, value: string): void;
  (e: 'update-duration', index: number, value: number): void;
  (e: 'update-chain-mode', index: number, value: LongVideoChainMode): void;
  (e: 'update-compose-mode', value: string): void;
  (e: 'reset-compose-defaults'): void;
  (e: 'reset-segment-defaults'): void;
  (e: 'generate-keyframe', index: number): void;
  (e: 'generate-segment', index: number): void;
  (e: 'pick-keyframe-gallery', index: number): void;
  (e: 'clear-keyframe', index: number): void;
  (e: 'clear-segment', index: number): void;
  (e: 'select-segment', index: number): void;
  (e: 'polish-visual', index: number): void;
  (e: 'polish-motion', index: number): void;
  (e: 'pick-reference'): void;
  (e: 'remove-reference'): void;
  (e: 'pick-control'): void;
  (e: 'remove-control'): void;
  (e: 'pick-inpaint-source'): void;
  (e: 'remove-inpaint-source'): void;
  (e: 'pick-inpaint-mask'): void;
  (e: 'remove-inpaint-mask'): void;
}>();

function onRetryRelatedTask(phase: string) {
  if (phase === 'segment') emit('generate-segment', segmentIndex.value);
  else emit('generate-keyframe', segmentIndex.value);
}

const { t: $tt, locale } = useI18n();

const activeTab = ref<LongVideoInspectorTab>('frame');

const segmentIndex = computed(() => {
  if (!props.selection) return 0;
  if (props.selection.kind === 'segment' || props.selection.kind === 'clip') return props.selection.index;
  return 0;
});

const selectedShot = computed(() => props.shots[segmentIndex.value] ?? null);

const relatedTasksRefreshToken = computed(() =>
  `${props.keyframeGenerating ? 1 : 0}:${props.segmentGenerating ? 1 : 0}:${selectedShot.value?.id ?? ''}`,
);

const inspectorTabOptions = computed(() => [
  {
    label: $tt('video.longVideoInspectorTabFrame'),
    value: 'frame' as LongVideoInspectorTab,
    disabled: Boolean(props.omniMode),
  },
  {
    label: $tt('video.longVideoInspectorTabClip'),
    value: 'clip' as LongVideoInspectorTab,
    disabled: !selectedShot.value || !shotVideoPrompt(selectedShot.value),
  },
]);

watch(
  () => props.selection,
  (sel) => {
    if (!sel) return;
    activeTab.value = props.omniMode || sel.kind === 'clip' ? 'clip' : 'frame';
  },
  { immediate: true },
);

watch(
  () => props.omniMode,
  (omni) => {
    if (omni) activeTab.value = 'clip';
  },
  { immediate: true },
);

const characters = computed(() => props.characters ?? []);

const isFaceAnchor = computed(() => selectedShot.value?.segment_role === 'face_anchor');

const isTailChainSegment = computed(() => !props.omniMode && !shotNeedsKeyframe(selectedShot.value ?? undefined));

const isPostAnchorLinkedStart = computed(
  () =>
    selectedShot.value?.segment_role === 'post_anchor' ||
    selectedShot.value?.start_frame_mode === 'anchor_link',
);

const showFrameCompose = computed(
  () => !props.omniMode && shotNeedsKeyframe(selectedShot.value ?? undefined) && !isPostAnchorLinkedStart.value,
);

const showFramePreview = computed(
  () => showFrameCompose.value || isPostAnchorLinkedStart.value || Boolean(framePreviewUrl.value),
);

const tailChainHint = computed(() => {
  if (props.omniMode) return '';
  if (selectedShot.value?.segment_role === 'tail_continuation') {
    return $tt('video.longVideoSegmentTailFrameNoKeyframe');
  }
  return $tt('video.longVideoSegmentTailFrameHint');
});

const firstFrameRequirementText = computed(() =>
  (selectedShot.value?.first_frame_requirement || '').trim(),
);

const visibilitySummary = computed(() => {
  const shot = selectedShot.value;
  if (!shot?.first_frame_visibility) return '';
  const start = visibilityShortLabel(shot.first_frame_visibility);
  const end = shot.end_visibility ? visibilityShortLabel(shot.end_visibility) : '';
  return end && end !== start
    ? $tt('video.longVideoVisibilityRange', { start, end })
    : $tt('video.longVideoVisibilityStart', { vis: start });
});

const faceAnchorShot = computed(() =>
  selectedShot.value ? findFaceAnchorShot(props.shots, selectedShot.value) : undefined,
);

const faceAnchorIndex = computed(() => {
  const anchor = faceAnchorShot.value;
  if (!anchor) return null;
  return props.shots.findIndex((s) => s.id === anchor.id);
});

const shotSceneBeatText = computed(() => {
  const shot = selectedShot.value;
  if (!shot) return '';
  return (shot.scene_prompt || extractKeyframeShotScene(shot.visual_prompt)).trim();
});

const shotCastMatchTextValue = computed(() =>
  selectedShot.value ? shotCastMatchText(selectedShot.value) : '',
);

const keyframePromptText = computed(() => shotKeyframeText(selectedShot.value ?? undefined));

const keyframeT2iPromptPreview = computed(() => {
  if (!selectedShot.value || !showFrameCompose.value) return '';
  const visual = keyframePromptText.value;
  if (!visual && !(props.characters?.length)) return '';
  const shot = selectedShot.value;
  const bindings = buildKeyframeReferenceBindings(
    props.characters ?? [],
    shot.cast_looks ?? [],
    shotCastMatchText(shot),
    castReferenceScope(
      shot.first_frame_visibility,
      shot.segment_role,
      shot.is_establishing_empty,
    ),
    shot.scene_look,
    props.scenes,
  );
  return keyframeGenerationPrompt(visual, keyframePromptCtx.value, {
    referenceBindings: bindings,
  });
});

const keyframePromptCtx = computed(() => {
  if (!selectedShot.value) return { characterAnchor: props.characterAnchor ?? '' };
  return keyframePromptContextForShot(selectedShot.value, {
    character_anchor: props.characterAnchor,
    characters: props.characters,
    scenes: props.scenes,
    style_anchor: props.styleAnchor,
  });
});

const keyframeT2iProvenance = computed(() => {
  if (!selectedShot.value || !showFrameCompose.value) return null;
  const visual = keyframePromptText.value;
  if (!visual && !(props.characters?.length)) return null;
  return buildKeyframeT2iProvenance(visual, keyframePromptCtx.value);
});

const keyframePromptModeHint = computed(() => {
  if ((props.composeMode ?? 'text2img') === 'img2img') {
    return $tt('video.longVideoGenerationPromptImg2imgHint');
  }
  return $tt('video.longVideoGenerationPromptT2iHint');
});

const clipChainMode = computed(() =>
  effectiveShotChainMode(selectedShot.value ?? undefined, props.defaultChainMode),
);

const canUseLastFrame = computed(() => {
  const idx = segmentIndex.value;
  if (idx <= 0) return false;
  return Boolean(props.shots[idx - 1]?.segment_asset_id);
});

const canUseReferenceR2v = computed(() => props.segmentModelSupportsR2v ?? false);

const segmentVideoPrompt = computed(() => shotVideoPrompt(selectedShot.value ?? undefined));

const segmentI2vPromptPreview = computed(() => {
  const shot = selectedShot.value;
  if (!shot || activeTab.value !== 'clip') return '';
  return segmentVideoSubmitPreview(shot, props.shots, {
    chainMode: props.defaultChainMode,
    locale: String(locale.value).startsWith('zh') ? 'zh' : 'en',
    shotIndex: segmentIndex.value,
    characters: props.characters,
  });
});

const segmentDurationSec = computed(() => shotDurationSec(selectedShot.value ?? undefined));

const segmentNumFrames = computed(() => {
  const schema = props.segmentParamSchema.num_frames;
  return numFramesForDurationSec(
    segmentDurationSec.value,
    props.segmentComposeParams.fps,
    schema as { min?: number; max?: number; step?: number } | undefined,
  );
});

const segmentDurationLabel = computed(() =>
  $tt('video.longVideoSegmentDurationSec', { sec: segmentDurationSec.value }),
);

const segmentVideoUrl = computed(() => {
  const id = selectedShot.value?.segment_asset_id;
  return id ? `/api/assets/${id}/file` : '';
});

const canPolishMotion = computed(() => Boolean(segmentVideoPrompt.value));

const canGenerateSegment = computed(() =>
  canGenerateSegmentShot(
    {
      shots: props.shots,
      chain_mode: props.defaultChainMode,
      characters: props.characters,
      script_pipeline: props.omniMode ? { workflow: { status: 'completed' } } : undefined,
    },
    segmentIndex.value,
  ),
);

const segmentMissingAnchor = computed(() => {
  const shot = selectedShot.value;
  if (!shot || props.omniMode) return false;
  if (shot.start_frame_mode === 'anchor_link' || shot.segment_role === 'post_anchor') {
    return !faceAnchorShot.value?.keyframe_asset_id;
  }
  return false;
});

const segmentMissingKeyframe = computed(() => {
  const shot = selectedShot.value;
  if (!shot) return true;
  if (props.omniMode) return false;
  if (clipChainMode.value === 'last_frame' || !shotNeedsKeyframe(shot)) return false;
  if (shot.start_frame_mode === 'anchor_link') return false;
  return !shot.keyframe_asset_id;
});

function thumbForAsset(assetId: string | undefined) {
  if (!assetId) return '';
  return keyframeThumbnailUrl(assetId, (p) => api.gallery.getImageUrl(p));
}

const framePreviewUrl = computed(() => {
  if (isPostAnchorLinkedStart.value) {
    return thumbForAsset(faceAnchorShot.value?.keyframe_asset_id);
  }
  return thumbForAsset(selectedShot.value?.keyframe_asset_id);
});
</script>

<style scoped>
.lv-inspector {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.lv-inspector__tab-empty {
  margin: 12px 0;
  font-size: var(--dq-font-size-caption);
  line-height: 1.5;
  color: var(--dq-label-tertiary);
}

.lv-inspector__tail-hint {
  margin: 0 0 8px;
}

.lv-inspector__body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 4px 2px 12px;
}

.lv-inspector__canvas {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  background: transparent;
}

.lv-inspector__preview {
  position: relative;
  aspect-ratio: var(--lv-project-aspect, 16 / 9);
  height: min(48vh, 480px);
  width: auto;
  max-width: 100%;
  margin-inline: auto;
  border-radius: 12px;
  overflow: hidden;
  background: var(--film-inset);
}

.lv-inspector__preview.is-empty {
  background: var(--film-inset);
}

.lv-inspector__preview-empty {
  height: 100%;
  min-height: 140px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 16px;
  color: var(--dq-label-tertiary);
  font-size: var(--dq-font-size-caption);
  text-align: center;
}

.lv-inspector__preview-empty-hint {
  max-width: 16em;
  line-height: 1.45;
  opacity: 0.85;
}

.lv-inspector__img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-inspector__segment-video {
  width: 100%;
  height: 100%;
  object-fit: contain;
  display: block;
  background: #111;
}

.lv-inspector__preview-overlay {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: flex;
  flex-direction: row;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: center;
  gap: 8px;
  opacity: 0;
  background: color-mix(in srgb, black 58%, transparent);
  transition: opacity 0.18s;
}

.lv-inspector__preview:hover .lv-inspector__preview-overlay,
.lv-inspector__preview:focus-within .lv-inspector__preview-overlay {
  opacity: 1;
}

.lv-inspector__overlay-btn {
  padding: 6px 12px;
  border-radius: 8px;
  border: 0.5px solid rgba(255, 255, 255, 0.22);
  background: rgba(255, 255, 255, 0.1);
  color: white;
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  cursor: pointer;
  transition: background 0.15s;
  white-space: nowrap;
}

.lv-inspector__overlay-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.18);
}

.lv-inspector__overlay-btn--danger {
  border-color: color-mix(in srgb, var(--dq-danger) 50%, transparent);
  color: #ffc9c9;
}

.lv-inspector__overlay-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.lv-inspector__jump-anchor {
  align-self: center;
}

.lv-inspector__loading {
  position: absolute;
  inset: 0;
  z-index: 3;
  display: flex;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, black 50%, transparent);
  color: white;
}

.lv-inspector__preview.is-generating .lv-inspector__segment-video,
.lv-inspector__preview.is-generating .lv-inspector__preview-empty {
  opacity: 0.35;
}
</style>
