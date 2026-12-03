<template>
  <div v-if="shots.length" class="lv-group-toolbar">
    <DqButton
      type="primary"
      size="sm"
      :loading="generating"
      :disabled="generating || batchBlocked || !canGenerateGroup"
      @click="$emit('generate-group')"
    >
      {{ $tt('video.longVideoBatchGenerateGroup') }}
    </DqButton>
    <DqButton
      v-if="!omniMode"
      type="default"
      size="sm"
      :loading="generating"
      :disabled="generating || batchBlocked || pendingAnchorCount === 0"
      @click="$emit('generate-all-anchors')"
    >
      {{ $tt('video.longVideoBatchGenerateAnchors', { n: pendingAnchorCount }) }}
    </DqButton>
    <DqButton
      type="default"
      size="sm"
      :loading="generating"
      :disabled="generating || batchBlocked || pendingSegmentCount === 0"
      @click="$emit('generate-all-segments')"
    >
      {{ $tt('video.longVideoBatchGenerateSegments', { n: pendingSegmentCount }) }}
    </DqButton>
    <DqButton
      v-if="failedCount"
      type="danger"
      size="sm"
      :disabled="generating"
      @click="$emit('retry-failed')"
    >
      {{ $tt('video.longVideoBatchRetryFailed', { n: failedCount }) }}
    </DqButton>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import {
  allPendingAnchorKeyframeIndices,
  allPendingSegmentIndices,
  groupShotsByBeat,
  planGroupGeneration,
  selectedBeatGroupId,
} from '@/utils/longVideoProject';
import type { LongVideoSelection, LongVideoShotState } from '@/types';

const props = defineProps<{
  shots: LongVideoShotState[];
  selection: LongVideoSelection | null;
  chainMode?: import('@/types').LongVideoChainMode;
  generating?: boolean;
  batchBlocked?: boolean;
  failedCount?: number;
  /** v4 omni production: group generation only, no per-shot keyframes/anchors. */
  omniMode?: boolean;
}>();

defineEmits<{
  (e: 'generate-group'): void;
  (e: 'generate-all-anchors'): void;
  (e: 'generate-all-segments'): void;
  (e: 'retry-failed'): void;
}>();

const { t: $tt } = useI18n();

const pipelineRef = computed(() =>
  props.omniMode ? { workflow: { status: 'completed' } } : undefined,
);

const pendingAnchorCount = computed(() =>
  props.omniMode ? 0 : allPendingAnchorKeyframeIndices(props.shots).length,
);

const pendingSegmentCount = computed(() =>
  allPendingSegmentIndices({ shots: props.shots, chain_mode: props.chainMode, script_pipeline: pipelineRef.value }).length,
);

const canGenerateGroup = computed(() => {
  const groupId = selectedBeatGroupId(props.shots, props.selection);
  if (!groupId) return false;
  if (props.omniMode) return true;
  const group = groupShotsByBeat(props.shots).find((g) => g.groupId === groupId);
  if (!group) return false;
  const plan = planGroupGeneration({ shots: props.shots, chain_mode: props.chainMode, script_pipeline: pipelineRef.value }, group);
  return plan.keyframeIndices.length > 0 || plan.segmentIndices.length > 0;
});
</script>

<style scoped>
.lv-group-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 0;
}
</style>
