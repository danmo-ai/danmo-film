<template>
  <div v-if="groups.length" class="lv-group-progress">
    <span class="lv-group-progress__summary">{{ summaryLabel }}</span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { groupShotsByPreview } from '@/utils/longVideoEpisode';
import type { LongVideoBeatGroup, LongVideoShotState } from '@/types';

const props = defineProps<{
  shots: LongVideoShotState[];
  groupPreviews?: import('@/utils/omniRequestCompile').MediaGroupPreview[];
}>();

const { t: $tt } = useI18n();

const groups = computed(() => groupShotsByPreview(props.shots, props.groupPreviews));

function isReady(group: LongVideoBeatGroup) {
  return group.shotIndices.every((idx) => {
    const shot = props.shots[idx];
    return Boolean(shot?.segment_asset_id) || shot?.status === 'segment_ready';
  });
}

const readyCount = computed(() => groups.value.filter((g) => isReady(g)).length);

const summaryLabel = computed(() =>
  $tt('video.longVideoGroupProgressSummary', {
    ready: readyCount.value,
    total: groups.value.length,
  }),
);
</script>
