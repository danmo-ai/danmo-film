<template>
  <div class="lv-rail lv-beat-rail" :style="railAspectStyle">
    <div class="lv-beat-rail__track">
      <div v-if="!shots.length" class="lv-rail__empty">
        <p class="lv-rail__empty-title">{{ $tt('video.longVideoEmptyRailTitle') }}</p>
      </div>
      <div v-else class="lv-beat-rail__groups">
        <LongVideoBeatGroupCard
          v-for="group in groups"
          :key="group.groupId"
          :group="group"
          :shots="shots"
          :selection="selection"
          :preview="previewFor(group.groupId)"
          @select-group="$emit('select-group', $event)"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { groupShotsByPreview } from '@/utils/longVideoEpisode';
import type { MediaGroupPreview } from '@/utils/omniRequestCompile';
import LongVideoBeatGroupCard from './LongVideoBeatGroupCard.vue';
import type { LongVideoSelection, LongVideoShotState } from '@/types';

const props = defineProps<{
  shots: LongVideoShotState[];
  selection: LongVideoSelection;
  outputWidth?: number;
  outputHeight?: number;
  groupPreviews?: MediaGroupPreview[];
}>();

defineEmits<{
  (e: 'select-group', groupId: string): void;
}>();

const { t: $tt } = useI18n();

const groups = computed(() => groupShotsByPreview(props.shots, props.groupPreviews));

const previewById = computed(() => new Map(
  (props.groupPreviews ?? []).map((preview) => [preview.group_id, preview]),
));

function previewFor(groupId: string): MediaGroupPreview | undefined {
  return previewById.value.get(groupId);
}

const railAspectStyle = computed(() => {
  const w = props.outputWidth ?? 1280;
  const h = props.outputHeight ?? 704;
  return {
    '--lv-rail-thumb-aspect': `${w} / ${h}`,
    '--lv-rail-thumb-h-ratio': String(h / w),
  };
});
</script>
