<template>
  <section class="lv-storyboard-workshop lv-section" :style="episodeAspectStyle">
    <div class="lv-storyboard-workshop__toolbar">
      <LongVideoGroupProgressBar
        :shots="shots"
        :group-previews="groupPreviews"
      />
      <LongVideoGroupToolbar
        :shots="shots"
        :generating="batchGenerating"
        :compiling="compilingGroups"
        :failed-count="failedCount"
        :needs-compile="groupsNeedCompile"
        @retry-failed="$emit('retry-failed')"
        @generate-all-segments="$emit('generate-all-segments')"
        @compile-groups="$emit('compile-groups')"
        :group-previews="groupPreviews"
        :still-busy="stillBusy"
        @generate-stills="$emit('generate-stills')"
        @approve-stills="$emit('approve-stills')"
        @render-animatic="$emit('render-animatic')"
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
          :shots="shots"
          :selection="selection"
          :group-previews="groupPreviews"
          :scene-headings="sceneHeadings"
          :output-width="outputWidth"
          :output-height="outputHeight"
          @select-group="$emit('select-group', $event)"
        />
      </aside>

      <div class="lv-storyboard-workshop__detail">
        <LongVideoInspector
          v-if="selection"
          :shots="shots"
          :selection="selection"
          :group-preview="groupPreview"
          :group-preview-error="groupPreviewError"
          :group-run-error="groupRunError"
          :media-board="mediaBoard"
          :accepting-take-id="acceptingTakeId"
          :group-model-ref="groupModelRef"
          :output-size="outputSize"
          :episode-id="episodeId"
          :characters="characters"
          :scenes="scenes"
          :scene-bindings="sceneBindings"
          :props-assets="propsAssets"
          :generating="batchGenerating"
          @open-artifact="$emit('open-artifact', $event)"
          @accept-take="$emit('accept-take', $event)"
          @group-reviewed="$emit('group-reviewed')"
          @retry-failed="$emit('retry-failed')"
          @generate-group="$emit('generate-group', $event)"
          @update-audio-mode="$emit('update-audio-mode', $event)"
          @shot-saved="$emit('shot-saved')"
          :still-busy="stillBusy"
          @generate-still="$emit('generate-still', $event)"
          @approve-still="(groupId: string, approved: boolean) => $emit('approve-still', groupId, approved)"
        />
        <div v-else class="lv-storyboard-workshop__empty">
          <p>{{ $tt('video.longVideoEmptyRailTitle') }}</p>
          <p class="muted">{{ $tt('video.longVideoInspectorTitle') }}</p>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import LongVideoBeatGroupRail from './LongVideoBeatGroupRail.vue';
import LongVideoGroupProgressBar from './LongVideoGroupProgressBar.vue';
import LongVideoGroupToolbar from './LongVideoGroupToolbar.vue';
import LongVideoInspector from './LongVideoInspector.vue';
import type {
  LongVideoCharacter,
  LongVideoProp,
  LongVideoScene,
  LongVideoSelection,
  LongVideoShotState,
} from '@/types';
import type { GroupMediaBoard, MediaGroupPreview } from '@/utils/omniRequestCompile';

const props = defineProps<{
  shots: LongVideoShotState[];
  selection: LongVideoSelection;
  batchGenerating?: boolean;
  compilingGroups?: boolean;
  groupsNeedCompile?: boolean;
  failedCount?: number;
  blocked?: boolean;
  blockedReason?: string;
  outputWidth?: number;
  outputHeight?: number;
  /** All server-compiled groups for the episode; the rail mirrors them. */
  groupPreviews?: MediaGroupPreview[];
  sceneHeadings?: Record<string, string>;
  /** Server-compiled ShotGroup request for the selected shot. */
  groupPreview?: MediaGroupPreview | null;
  groupPreviewError?: string;
  stillBusy?: boolean;
  groupRunError?: string;
  mediaBoard?: GroupMediaBoard | null;
  acceptingTakeId?: string;
  /** Video model ref (profile_id/model_id) for group semantic review. */
  groupModelRef?: string;
  /** Episode output WxH snapshot for vendor tier normalization. */
  outputSize?: string;
  episodeId?: string;
  characters?: LongVideoCharacter[];
  scenes?: LongVideoScene[];
  sceneBindings?: Record<string, { locationId: string; lookId?: string }>;
  propsAssets?: LongVideoProp[];
}>();

const emit = defineEmits<{
  (e: 'accept-take', takeId: string): void;
  (e: 'group-reviewed'): void;
  (e: 'open-artifact', shotId: string): void;
  (e: 'generate-group', groupId: string): void;
  (e: 'update-audio-mode', mode: string): void;
  (e: 'retry-failed'): void;
  (e: 'generate-all-segments'): void;
  (e: 'compile-groups'): void;
  (e: 'select-group', groupId: string): void;
  (e: 'shot-saved'): void;
  (e: 'go-script'): void;
  (e: 'select-segment', index: number): void;
  (e: 'generate-still', groupId: string): void;
  (e: 'approve-still', groupId: string, approved: boolean): void;
  (e: 'generate-stills'): void;
  (e: 'approve-stills'): void;
  (e: 'render-animatic'): void;
}>();

const { t: $tt } = useI18n();


const episodeAspectStyle = computed(() => {
  const w = props.outputWidth ?? 1280;
  const h = props.outputHeight ?? 704;
  return {
    '--lv-episode-aspect': `${w} / ${h}`,
    '--lv-rail-thumb-aspect': `${w} / ${h}`,
  };
});

watch(
  () => [props.shots.length, props.groupPreviews?.length, props.selection] as const,
  ([count, , sel]) => {
    if (sel) return;
    const firstGroup = props.groupPreviews?.[0]?.group_id;
    if (firstGroup) {
      emit('select-group', firstGroup);
      return;
    }
    if (count > 0) emit('select-segment', 0);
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

.lv-storyboard-workshop__toolbar :deep(.lv-group-progress) {
  flex: 1 1 auto;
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
  padding: 12px 10px;
}

.lv-storyboard-workshop__sidebar :deep(.lv-beat-rail__groups) {
  gap: 4px;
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
  font-size: var(--film-text-sm);
}

@media (max-width: 960px) {
  .lv-storyboard-workshop__body {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(220px, 40%) minmax(0, 1fr);
  }
}
</style>
