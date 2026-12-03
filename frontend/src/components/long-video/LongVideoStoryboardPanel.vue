<template>
  <section class="lv-storyboard-workshop lv-section" :style="projectAspectStyle">
    <div class="lv-storyboard-workshop__toolbar">
      <LongVideoGroupToolbar
        :shots="shots"
        :selection="selection"
        :chain-mode="chainMode"
        :generating="batchGenerating"
        :batch-blocked="batchBlocked"
        :failed-count="failedCount"
        :omni-mode="omniMode"
        @generate-group="$emit('generate-group')"
        @retry-failed="$emit('retry-failed')"
        @generate-all-anchors="$emit('generate-all-anchors')"
        @generate-all-segments="$emit('generate-all-segments')"
      />
      <LongVideoGroupProgressBar
        :shots="shots"
        @select-group="$emit('select-group', $event)"
      />
    </div>

    <DqAlert
      v-if="blocked && !shots.length"
      type="error"
      :closable="false"
      class="lv-storyboard-workshop__blocked"
      :title="blockedReason || $tt('video.longVideoStoryboardTabBlocked')"
    >
      <DqButton size="sm" type="primary" @click="$emit('go-script')">
        {{ $tt('video.longVideoParseBlockedGoScript') }}
      </DqButton>
    </DqAlert>

    <div v-else class="lv-storyboard-workshop__body">
      <aside class="lv-storyboard-workshop__sidebar" :aria-label="$tt('video.longVideoEditorTabStoryboard')">
        <LongVideoBeatGroupRail
          variant="list"
          :shots="shots"
          :selection="selection"
          :keyframe-generating-index="keyframeGeneratingIndex"
          :segment-generating-indices="segmentGeneratingIndices"
          :output-width="outputWidth"
          :output-height="outputHeight"
          :beat-regenerating-index="beatRegeneratingIndex"
          :omni-mode="omniMode"
          @select-segment="$emit('select-segment', $event)"
          @insert-anchor="$emit('insert-anchor', $event)"
          @resplit-beat="$emit('resplit-beat', $event)"
          @regenerate-beat="$emit('regenerate-beat', $event)"
        />
      </aside>

      <div class="lv-storyboard-workshop__detail">
        <LongVideoPreviewArtifacts
          v-if="previewShot"
          :shot="previewShot"
          :shots="shots"
          :generating="previewGenerating"
          :animating="previewAnimaticGenerating"
          :animatic-asset-id="animaticAssetId"
          :error="previewArtifactError"
          @generate-preview="$emit('generate-preview')"
          @generate-animatic="$emit('generate-animatic')"
          @bind-preview="(assetId, asFirst) => $emit('bind-preview', assetId, asFirst)"
        />
        <LongVideoInspector
          v-if="selection"
          :shots="shots"
          :selection="selection"
          :segment-duration-options="segmentDurationOptions"
          :keyframe-generating="keyframeGenerating"
          :segment-generating="segmentGenerating"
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
          :default-chain-mode="defaultChainMode"
          :omni-mode="omniMode"
          :omni-group-preview="omniGroupPreview"
          :omni-preview-error="omniPreviewError"
          :media-board="mediaBoard"
          :accepting-take-id="acceptingTakeId"
          :omni-model-ref="omniModelRef"
          :animatic-asset-id="animaticAssetId"
          :compose-model="composeModel"
          :compose-params="composeParams"
          :compose-styles="composeStyles"
          :compose-show-negative-prompt="composeShowNegativePrompt"
          :compose-mode="composeMode"
          :compose-model-config="composeModelConfig"
          :compatible-loras="compatibleLoras"
          :compatible-control-nets="compatibleControlNets"
          :control-net-runtime-available="controlNetRuntimeAvailable"
          :reference-image="referenceImage"
          :control-image="controlImage"
          :inpaint-source-image="inpaintSourceImage"
          :inpaint-mask-image="inpaintMaskImage"
          :can-generate-keyframe="canGenerateKeyframe"
          :characters="characters"
          :scenes="scenes"
          :character-anchor="characterAnchor"
          :style-anchor="styleAnchor"
          :project-id="projectId"
          :parse-run-id="parseRunId"
        @accept-take="$emit('accept-take', $event)"
          @group-reviewed="$emit('group-reviewed')"
          @update-visual="(i, v) => $emit('update-visual', i, v)"
          @update-cast-looks="(i, v) => $emit('update-cast-looks', i, v)"
          @update-scene-look="(i, v) => $emit('update-scene-look', i, v)"
          @update-motion="(i, v) => $emit('update-motion', i, v)"
          @update-duration="(i, v) => $emit('update-duration', i, v)"
          @update-chain-mode="(i, v) => $emit('update-chain-mode', i, v)"
          @update-compose-mode="$emit('update-compose-mode', $event)"
          @reset-compose-defaults="$emit('reset-compose-defaults')"
          @reset-segment-defaults="$emit('reset-segment-defaults')"
          @generate-keyframe="$emit('generate-keyframe', $event)"
          @generate-segment="$emit('generate-segment', $event)"
          @pick-keyframe-gallery="$emit('pick-keyframe-gallery', $event)"
          @clear-keyframe="$emit('clear-keyframe', $event)"
          @clear-segment="$emit('clear-segment', $event)"
          @select-segment="$emit('select-segment', $event)"
          @polish-visual="$emit('polish-visual', $event)"
          @polish-motion="$emit('polish-motion', $event)"
          @pick-reference="$emit('pick-reference')"
          @remove-reference="$emit('remove-reference')"
          @pick-control="$emit('pick-control')"
          @remove-control="$emit('remove-control')"
          @pick-inpaint-source="$emit('pick-inpaint-source')"
          @remove-inpaint-source="$emit('remove-inpaint-source')"
          @pick-inpaint-mask="$emit('pick-inpaint-mask')"
          @remove-inpaint-mask="$emit('remove-inpaint-mask')"
        />
        <div v-else class="lv-storyboard-workshop__empty">
          <p>{{ $tt('video.longVideoEmptyRailTitle') }}</p>
          <p class="muted">{{ $tt('video.longVideoInspectorTitle') }}</p>
        </div>
      </div>
    </div>
    <LongVideoStepSaveBar
      :save-label="$tt('video.longVideoSaveStepStoryboard')"
      :hint="$tt('video.longVideoSaveStepStoryboardHint')"
      :loading="saving"
      :next-label="$tt('video.longVideoStepNextDelivery')"
      flush
      @save="$emit('save')"
      @next="$emit('next')"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import LongVideoBeatGroupRail from './LongVideoBeatGroupRail.vue';
import LongVideoPreviewArtifacts from './LongVideoPreviewArtifacts.vue';
import LongVideoGroupProgressBar from './LongVideoGroupProgressBar.vue';
import LongVideoGroupToolbar from './LongVideoGroupToolbar.vue';
import LongVideoInspector from './LongVideoInspector.vue';
import LongVideoStepSaveBar from './LongVideoStepSaveBar.vue';
import type { KeyframeComposeParams } from '@/composables/useLongVideoKeyframeCompose';
import type { SegmentComposeParams } from '@/composables/useLongVideoSegmentCompose';
import type {
  LongVideoChainMode,
  LongVideoCharacter,
  LongVideoScene,
  LongVideoSelection,
  LongVideoShotCastLook,
  LongVideoShotSceneLook,
  LongVideoShotState,
} from '@/types';
import type { NormalizedParamSpec } from '@/utils/registryParamSchema';
import type { GroupMediaBoard, MediaGroupPreview } from '@/utils/omniRequestCompile';

const props = defineProps<{
  shots: LongVideoShotState[];
  selection: LongVideoSelection;
  chainMode: LongVideoChainMode;
  batchGenerating?: boolean;
  batchBlocked?: boolean;
  failedCount?: number;
  blocked?: boolean;
  blockedReason?: string;
  saving?: boolean;
  keyframeGeneratingIndex?: number | null;
  segmentGeneratingIndices?: number[];
  outputWidth?: number;
  outputHeight?: number;
  beatRegeneratingIndex?: number | null;
  segmentDurationOptions: number[];
  keyframeGenerating?: boolean;
  segmentGenerating?: boolean;
  segmentModelSupportsR2v?: boolean;
  visualPolishing?: boolean;
  motionPolishing?: boolean;
  outputSizeLabel?: string;
  segmentModelLabel?: string;
  segmentComposeParams: SegmentComposeParams;
  segmentParamSchema: Record<string, NormalizedParamSpec>;
  segmentCompatibleLoras?: Record<string, unknown>[];
  segmentShowNegativePrompt?: boolean;
  segmentShowSeedField?: boolean;
  segmentShowLora?: boolean;
  defaultChainMode: LongVideoChainMode;
  /** v4 omni production: no per-shot keyframes / chain modes / face anchors. */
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
  previewGenerating?: boolean;
  previewAnimaticGenerating?: boolean;
  previewArtifactError?: string;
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
  (e: 'generate-preview' | 'generate-animatic'): void;
  (e: 'bind-preview', assetId: string, asFirstFrame: boolean): void;
  (e: 'accept-take', takeId: string): void;
  (e: 'group-reviewed'): void;
  (e: 'generate-group'): void;
  (e: 'retry-failed'): void;
  (e: 'generate-all-anchors'): void;
  (e: 'generate-all-segments'): void;
  (e: 'select-group', groupId: string): void;
  (e: 'go-script'): void;
  (e: 'select-segment', index: number): void;
  (e: 'insert-anchor', groupId: string): void;
  (e: 'resplit-beat', groupId: string): void;
  (e: 'regenerate-beat', beatIndex: number): void;
  (e: 'save'): void;
  (e: 'next'): void;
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

const { t: $tt } = useI18n();

const previewShot = computed(() => (props.selection?.kind === 'segment' ? props.shots[props.selection.index] : undefined));

const projectAspectStyle = computed(() => {
  const w = props.outputWidth ?? 1280;
  const h = props.outputHeight ?? 704;
  return {
    '--lv-project-aspect': `${w} / ${h}`,
    '--lv-rail-thumb-aspect': `${w} / ${h}`,
  };
});

watch(
  () => [props.shots.length, props.selection] as const,
  ([count, sel]) => {
    if (count > 0 && !sel) emit('select-segment', 0);
  },
  { immediate: true },
);
</script>

<style scoped>
.lv-storyboard-workshop {
  display: flex;
  flex-direction: column;
  gap: 8px;
  flex: 1;
  min-height: 0;
}

.lv-storyboard-workshop__toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-shrink: 0;
  flex-wrap: wrap;
}

.lv-storyboard-workshop__toolbar > :first-child {
  flex: 1;
  min-width: 0;
}

.lv-storyboard-workshop__blocked {
  flex-shrink: 0;
}

.lv-storyboard-workshop__body {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr);
  gap: 18px;
  overflow: hidden;
}

.lv-storyboard-workshop__sidebar {
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  border: 1px solid var(--line);
  border-radius: var(--dq-radius-group, 14px);
  background: var(--panel);
}

.lv-storyboard-workshop__sidebar :deep(.lv-rail) {
  flex: 1;
  min-height: 0;
  height: 100%;
}

.lv-storyboard-workshop__sidebar :deep(.lv-beat-rail__track) {
  padding: 10px 8px;
}

.lv-storyboard-workshop__sidebar :deep(.lv-beat-rail__groups) {
  gap: 0;
}

.lv-storyboard-workshop__detail {
  min-height: 0;
  min-width: 0;
  overflow: auto;
  border: 1px solid var(--line);
  border-radius: var(--dq-radius-group, 14px);
  background: var(--panel);
  padding: 20px 22px;
}

.lv-storyboard-workshop__detail :deep(.lv-inspector__img),
.lv-storyboard-workshop__detail :deep(.lv-inspector__segment-video) {
  object-fit: cover;
}

.lv-storyboard-workshop__empty {
  display: grid;
  place-content: center;
  gap: 6px;
  min-height: 280px;
  color: var(--dq-label-secondary);
  text-align: center;
}

.lv-storyboard-workshop__empty .muted {
  color: var(--dq-label-tertiary);
  font-size: 13px;
}

@media (max-width: 960px) {
  .lv-storyboard-workshop__body {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(220px, 40%) minmax(0, 1fr);
  }
}
</style>
