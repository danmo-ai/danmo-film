<template>
  <div v-if="selection" class="lv-inspector">
    <div v-if="groupPreview" class="lv-inspector__head">
      <span class="lv-inspector__section-title">{{ zh ? '镜头组详情' : 'Shot group' }}</span>
      <div class="lv-inspector__head-actions">
        <span v-if="groupPreview" class="lv-inspector__control-chip">
          {{ $tt('video.longVideoOmniControlLabel') }}：{{ groupControlLabel }}
        </span>
        <DqSelect
          v-if="groupPreview"
          :model-value="groupAudioMode"
          size="sm"
          :disabled="generating"
          :placeholder="zh ? '音频模式' : 'Audio mode'"
          @update:model-value="emit('update-audio-mode', String($event))"
        >
          <DqOption :label="zh ? '原生音频' : 'Native audio'" value="native_audio" />
          <DqOption :label="zh ? 'TTS 音轨' : 'TTS track'" value="post_tts_lipsync_pending" />
          <DqOption :label="zh ? '静音' : 'Silent'" value="silent" />
        </DqSelect>
        <DqButton
          v-if="groupPreview"
          type="primary"
          size="sm"
          :loading="generating"
          :disabled="generating || Boolean(groupPreview.pending_reason)"
          :title="groupPreview.pending_reason || ''"
          @click="emit('generate-group', groupPreview.group_id)"
        >{{ $tt('video.longVideoGroupGenerate') }}</DqButton>
      </div>
    </div>

    <DqAlert
      v-if="groupRunError"
      type="error"
      :closable="false"
      class="lv-inspector__generation-error"
      :title="zh ? '镜头组生成失败' : 'Shot group generation failed'"
    >
      <p>{{ groupRunError }}</p>
    </DqAlert>

    <DqAlert
      v-if="selectedShot?.error"
      type="error"
      :closable="false"
      class="lv-inspector__generation-error"
      :title="$tt('video.longVideoGenerationFailed')"
    >
      <p>{{ selectedShot.error }}</p>
    </DqAlert>

    <div class="lv-inspector__body">
      <p v-if="!selectedShot && !groupPreview" class="lv-inspector__empty">
        {{ $tt('video.longVideoInspectorClipEmpty') }}
      </p>
      <div v-else-if="selectedShot && episodeId && !groupPreview" class="lv-inspector__body">
        <p class="lv-inspector__empty">
          {{ zh ? '制作方案确认后可生成视频；现在可以先编辑镜头内容。' : 'Video becomes available after blueprint confirmation; shot content can be edited now.' }}
        </p>
        <DqButton v-if="!shotEditing" size="sm" @click="shotEditing = true">
          {{ zh ? '编辑镜头' : 'Edit shot' }}
        </DqButton>
        <LongVideoShotExecutionForm
          v-if="shotEditing"
          :shot="selectedShot"
          :episode-id="episodeId"
          @saved="onShotEditSaved"
          @cancel="shotEditing = false"
        />
      </div>

      <LongVideoShotGroupPreview
        v-if="groupPreview"
        :preview="groupPreview"
        :error="groupPreviewError ?? ''"
        :media-board="mediaBoard"
        :accepting-take-id="acceptingTakeId"
        :shots="shots"
        :episode-id="episodeId"
        :characters="characters"
        :scenes="scenes"
        :scene-bindings="sceneBindings"
        :props-assets="propsAssets"
        :model-ref="groupModelRef"
        :output-size="outputSize"
        :focused-shot-id="isGroupSelection ? undefined : selectedShot?.id"
        @accept-take="emit('accept-take', $event)"
        @reviewed="emit('group-reviewed')"
        @saved="emit('shot-saved')"
        :still-busy="stillBusy"
        @generate-still="emit('generate-still', $event)"
        @approve-still="(groupId: string, approved: boolean) => emit('approve-still', groupId, approved)"
      />
    </div>

    <LongVideoRelatedTasks
      v-if="selectedShot?.id"
      :episode-id="episodeId"
      :shot-id="selectedShot.id"
      :refresh-token="relatedTasksRefreshToken"
      @retry="emit('retry-failed')"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import LongVideoShotGroupPreview from './LongVideoShotGroupPreview.vue';
import LongVideoShotExecutionForm from './LongVideoShotExecutionForm.vue';
import LongVideoRelatedTasks from './LongVideoRelatedTasks.vue';
import type { GroupMediaBoard, MediaGroupPreview } from '@/utils/omniRequestCompile';
import type { LongVideoCharacter, LongVideoProp, LongVideoScene, LongVideoSelection, LongVideoShotState } from '@/types';

const props = defineProps<{
  shots: LongVideoShotState[];
  selection: LongVideoSelection;
  groupPreview?: MediaGroupPreview | null;
  groupPreviewError?: string;
  stillBusy?: boolean;
  groupRunError?: string;
  mediaBoard?: GroupMediaBoard | null;
  acceptingTakeId?: string;
  groupModelRef?: string;
  outputSize?: string;
  episodeId?: string;
  characters?: LongVideoCharacter[];
  scenes?: LongVideoScene[];
  sceneBindings?: Record<string, { locationId: string; lookId?: string }>;
  propsAssets?: LongVideoProp[];
  generating?: boolean;
}>();

const emit = defineEmits<{
  (e: 'accept-take', takeId: string): void;
  (e: 'group-reviewed'): void;
  (e: 'open-artifact', shotId: string): void;
  (e: 'retry-failed'): void;
  (e: 'generate-group', groupId: string): void;
  (e: 'update-audio-mode', mode: string): void;
  (e: 'shot-saved'): void;
  (e: 'generate-still', groupId: string): void;
  (e: 'approve-still', groupId: string, approved: boolean): void;
}>();

const { t: $tt, locale } = useI18n();
const zh = computed(() => locale.value.startsWith('zh'));

// Editing is opt-in: selecting a shot shows its content, never an open form.
const shotEditing = ref(false);
watch(() => props.selection, () => {
  shotEditing.value = false;
});
function onShotEditSaved() {
  shotEditing.value = false;
  emit('shot-saved');
}

const isGroupSelection = computed(() => props.selection?.kind === 'beat_group');
const groupAudioMode = computed(() => {
  const ids = new Set(props.groupPreview?.shot_ids ?? []);
  const modes = new Set(
    props.shots
      .filter((shot) => ids.has(shot.id))
      .map((shot) => shot.audio_plan?.mode ?? 'native_audio'),
  );
  return modes.size === 1 ? [...modes][0] : '';
});
const groupControlLabel = computed(() => {
  const mode = props.groupPreview?.control_mode;
  if (mode === 'extend_tail') return $tt('video.longVideoControlExtendTail');
  if (mode === 'continue_tail') return $tt('video.longVideoControlContinueTail');
  if (mode === 'keyframe') return $tt('video.longVideoControlKeyframe');
  if (mode === 'reference') return $tt('video.longVideoControlReference');
  return $tt('video.longVideoControlPending');
});
const selectedShot = computed(() => {
  const selection = props.selection;
  if (!selection || selection.kind === 'beat_group') return null;
  return props.shots[selection.index] ?? null;
});

const relatedTasksRefreshToken = computed(() =>
  `${selectedShot.value?.id ?? ''}:${selectedShot.value?.status ?? ''}:${selectedShot.value?.segment_asset_id ?? ''}`,
);
</script>

<style scoped>
.lv-inspector { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
.lv-inspector__head { display: flex; align-items: center; gap: 10px; }
.lv-inspector__group { border-top: 1px solid var(--dq-border); padding-top: 10px; }
.lv-inspector__group-summary { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; cursor: pointer; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }

.lv-inspector__section-title { font-size: var(--film-text-sm); font-weight: 600; color: var(--ink); }
.lv-inspector__head-actions { display: flex; align-items: center; gap: 8px; margin-left: auto; }
.lv-inspector__control-chip { font-size: var(--film-text-xs); color: var(--dq-label-secondary); white-space: nowrap; }
.lv-inspector__body { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
.lv-inspector__empty { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
</style>
