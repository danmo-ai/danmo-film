<template>
  <div class="lv-rail lv-beat-rail" :style="railAspectStyle">
    <div class="lv-beat-rail__track">
      <div v-if="!shots.length" class="lv-rail__empty">
        <p class="lv-rail__empty-title">{{ $tt('video.longVideoEmptyRailTitle') }}</p>
      </div>
      <div v-else class="lv-beat-rail__groups">
        <template v-for="section in sections" :key="section.key">
          <h5 v-if="section.heading" class="lv-beat-rail__scene">{{ section.heading }}</h5>
          <LongVideoBeatGroupCard
            v-for="group in section.groups"
            :key="group.groupId"
            :group="group"
            :shots="shots"
            :selection="selection"
            :preview="previewFor(group.groupId)"
            @select-group="$emit('select-group', $event)"
          />
        </template>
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
  /** Scene id to scene heading. */
  sceneHeadings?: Record<string, string>;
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

const sections = computed(() => {
  const ordered = [...groups.value].sort((a, b) => a.shotIndices[0]! - b.shotIndices[0]!);
  const out: { key: string; heading: string; groups: typeof ordered }[] = [];
  let current = '';
  for (const group of ordered) {
    const sceneId = previewById.value.get(group.groupId)?.scene_id ?? '';
    if (!out.length || sceneId !== current) {
      current = sceneId;
      out.push({ key: group.groupId, heading: props.sceneHeadings?.[sceneId] || sceneId, groups: [] });
    }
    out[out.length - 1]!.groups.push(group);
  }
  return out;
});

const railAspectStyle = computed(() => {
  const w = props.outputWidth ?? 1280;
  const h = props.outputHeight ?? 704;
  return {
    '--lv-rail-thumb-aspect': `${w} / ${h}`,
    '--lv-rail-thumb-h-ratio': String(h / w),
  };
});
</script>

<style scoped>
.lv-beat-rail__scene { margin: 8px 8px 2px; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); font-weight: 650; }
</style>
