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

const props = defineProps<{
  shots: LongVideoShotState[];
  generating?: boolean;
  failedCount?: number;
}>();

defineEmits<{
  (e: 'generate-all-segments'): void;
  (e: 'retry-failed'): void;
}>();

const { t: $tt } = useI18n();

const pendingSegmentCount = computed(() =>
  allPendingSegmentIndices({
    shots: props.shots,
    script_pipeline: { workflow: { status: 'completed' } },
  }).length,
);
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
