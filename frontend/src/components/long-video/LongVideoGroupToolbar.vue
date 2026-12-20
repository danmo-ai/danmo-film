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
  compiling?: boolean;
  failedCount?: number;
  /** True when compiled group records lag behind the current cut. */
  needsCompile?: boolean;
}>();

defineEmits<{
  (e: 'generate-all-segments'): void;
  (e: 'retry-failed'): void;
  (e: 'compile-groups'): void;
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
