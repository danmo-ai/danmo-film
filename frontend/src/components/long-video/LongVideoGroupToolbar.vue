<template>
  <div v-if="shots.length" class="lv-group-toolbar">
    <DqButton
      v-if="failedCount"
      type="danger"
      size="sm"
      :disabled="generating"
      @click="$emit('retry-failed')"
    >
      {{ $tt('video.longVideoBatchRetryFailed', { n: failedCount }) }}
    </DqButton>
    <DqButton
      v-if="needsCompile"
      type="default"
      size="sm"
      :loading="compiling"
      :disabled="generating || compiling"
      @click="$emit('compile-groups')"
    >
      {{ $tt('video.longVideoCompileGroups') }}
    </DqButton>
    <template v-if="groupPreviews?.length">
      <DqButton
        v-if="missingStills"
        size="sm"
        :loading="stillBusy"
        :disabled="generating || stillBusy"
        @click="$emit('generate-stills')"
      >
        {{ $tt('video.longVideoGenerateStills', { n: missingStills }) }}
      </DqButton>
      <DqButton
        size="sm"
        :disabled="stillBusy || missingStills > 0"
        @click="$emit('render-animatic')"
      >
        {{ $tt('video.longVideoAnimatic') }}
      </DqButton>
      <DqButton
        v-if="unreviewedStills"
        size="sm"
        :disabled="stillBusy"
        @click="$emit('approve-stills')"
      >
        {{ $tt('video.longVideoApproveStills', { n: unreviewedStills }) }}
      </DqButton>
    </template>
    <DqButton
      type="default"
      size="sm"
      :loading="generating"
      :disabled="generating || pendingSegmentCount === 0"
      @click="$emit('generate-all-segments')"
    >
      {{ $tt('video.longVideoBatchGenerateSegments', { n: pendingSegmentCount }) }}
    </DqButton>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { allPendingSegmentIndices } from '@/utils/longVideoEpisode';
import type { LongVideoShotState } from '@/types';
import type { MediaGroupPreview } from '@/utils/omniRequestCompile';

const props = defineProps<{
  shots: LongVideoShotState[];
  generating?: boolean;
  compiling?: boolean;
  failedCount?: number;
  /** True when compiled group records lag behind the current cut. */
  needsCompile?: boolean;
  groupPreviews?: MediaGroupPreview[];
  stillBusy?: boolean;
}>();

defineEmits<{
  (e: 'generate-all-segments'): void;
  (e: 'retry-failed'): void;
  (e: 'compile-groups'): void;
  (e: 'generate-stills'): void;
  (e: 'approve-stills'): void;
  (e: 'render-animatic'): void;
}>();

const { t: $tt } = useI18n();

const missingStills = computed(
  () => (props.groupPreviews ?? []).filter((group) => !group.still_asset_ref).length,
);
const unreviewedStills = computed(
  () => (props.groupPreviews ?? []).filter((group) => group.still_asset_ref && !group.still_approved).length,
);

const pendingSegmentCount = computed(() => {
  const pending = allPendingSegmentIndices({
    shots: props.shots,
    script_pipeline: { workflow: { status: 'completed' } },
  }).map((index) => props.shots[index].id);
  if (!props.groupPreviews?.length) return pending.length;
  const ids = new Set(pending);
  return props.groupPreviews.filter((group) => group.shot_ids.some((id) => ids.has(id))).length;
});
</script>

<style scoped>
.lv-group-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  margin-left: auto;
  padding: 0;
}
</style>
