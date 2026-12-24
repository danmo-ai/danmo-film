<template>
  <button
    type="button"
    class="lv-beat-group lv-beat-group--list"
    :class="{ 'is-selected': groupSelected }"
    :data-group-id="group.groupId"
    @click="$emit('select-group', group.groupId)"
  >
    <img v-if="thumb" class="lv-beat-group__thumb" :src="thumbURL(thumb)" alt="" loading="lazy" />
    <span class="lv-beat-group__body">
      <strong :title="$tt('video.longVideoShotGroupHint')">{{ groupTitle }}</strong>
      <span v-if="content" class="lv-beat-group__content">{{ content }}</span>
      <small class="lv-beat-group__meta">
        <span class="lv-beat-group__status" :data-status="groupStatus">{{ groupStatusLabel }}</span>
        <span>
          {{ $tt('video.longVideoGroupShots', { n: group.shotIndices.length }) }} ·
          {{ shotDurationLabel(groupDurationSec, locale.startsWith('zh') ? 'zh' : 'en') }}
        </span>
      </small>
    </span>
  </button>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { shotDurationLabel, shotDurationSec } from '@/utils/longVideoEpisode';
import type { MediaGroupPreview } from '@/utils/omniRequestCompile';
import type { LongVideoBeatGroup, LongVideoSelection, LongVideoShotState } from '@/types';

const props = defineProps<{
  group: LongVideoBeatGroup;
  shots: LongVideoShotState[];
  selection: LongVideoSelection;
  preview?: MediaGroupPreview;
}>();

defineEmits<{
  (e: 'select-group', groupId: string): void;
}>();

const { t: $tt, locale } = useI18n();
const groupSelected = computed(() => {
  const selection = props.selection;
  if (!selection) return false;
  if (selection.kind === 'beat_group') return selection.groupId === props.group.groupId;
  if (selection.kind === 'segment') return props.group.shotIndices.includes(selection.index);
  return false;
});

const groupDurationSec = computed(() =>
  Math.round(props.group.shotIndices.reduce((sum, idx) => sum + shotDurationSec(props.shots[idx]), 0)),
);

const groupStatus = computed(() => props.preview?.status || 'uncompiled');

const groupStatusLabel = computed(() => {
  const zh = locale.value.startsWith('zh');
  switch (groupStatus.value) {
    case 'accepted':
      return zh ? '已验收' : 'Accepted';
    case 'review':
    case 'media_ready':
      return zh ? '待验收' : 'Review';
    case 'generating':
      return zh ? '生成中' : 'Generating';
    case 'stale':
    case 'needs_revision':
      return zh ? '需重生成' : 'Needs revision';
    case 'pending_control_input':
      return zh ? '等待输入' : 'Waiting';
    case 'locked':
      return zh ? '待生成' : 'Ready';
    default:
      return zh ? '未生成' : 'Not generated';
  }
});

const thumb = computed(() =>
  props.preview?.still_asset_ref
  || props.shots[props.group.shotIndices[0]!]?.keyframe_asset_id
  || '',
);

const thumbURL = (id: string) => `/api/assets/${encodeURIComponent(id)}/thumbnail`;

const content = computed(() => {
  const spec = props.preview?.shots?.[0];
  return spec?.excerpt || spec?.video_prompt || props.shots[props.group.shotIndices[0]!]?.visual_prompt || '';
});

const groupTitle = computed(() => {
  const first = props.shots[props.group.shotIndices[0]!];
  const shotId = props.preview?.shot_ids?.[0] || first?.id || '';
  if (shotId) return shotId;
  return $tt('video.longVideoBeatGroupFallback', {
    n: (props.group.displayIndex ?? props.group.beatIndex) + 1,
  });
});
</script>

<style scoped>
.lv-beat-group--list {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-height: 64px;
  padding: 8px;
  border: 0;
  border-radius: var(--film-radius-sm);
  background: transparent;
  color: var(--ink);
  text-align: left;
  cursor: pointer;
  transition: background 0.15s, color 0.15s;
}

.lv-beat-group--list:hover {
  background: var(--dq-fill-control-hover);
}

.lv-beat-group--list.is-selected {
  background: var(--dq-accent-tint-strong);
  color: var(--accent);
}

.lv-beat-group__thumb {
  width: 56px;
  aspect-ratio: var(--lv-rail-thumb-aspect);
  flex: 0 0 auto;
  border-radius: var(--film-radius-sm);
  object-fit: cover;
}

.lv-beat-group__content {
  overflow: hidden;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-beat-group__body {
  display: grid;
  gap: 3px;
  flex: 1;
  min-width: 0;
}

.lv-beat-group__body strong,
.lv-beat-group__body small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-beat-group__body strong {
  font-size: var(--film-text-sm);
  font-weight: 650;
  color: var(--dq-label-primary);
}

.lv-beat-group__body small {
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
}

.lv-beat-group__meta {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.lv-beat-group__status {
  flex: 0 0 auto;
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--dq-fill-secondary);
  color: var(--dq-label-tertiary);
  font-size: var(--film-text-2xs);
}

.lv-beat-group__status[data-status='accepted'] {
  background: color-mix(in srgb, var(--dq-success) 12%, transparent);
  color: var(--dq-success);
}

.lv-beat-group__status[data-status='review'],
.lv-beat-group__status[data-status='media_ready'],
.lv-beat-group__status[data-status='pending_control_input'] {
  background: color-mix(in srgb, var(--dq-warning) 12%, transparent);
  color: var(--dq-warning);
}

.lv-beat-group__status[data-status='generating'] {
  background: var(--dq-accent-tint);
  color: var(--dq-accent);
}

.lv-beat-group__status[data-status='stale'],
.lv-beat-group__status[data-status='needs_revision'] {
  background: color-mix(in srgb, var(--dq-danger) 10%, transparent);
  color: var(--dq-danger);
}

.lv-beat-group--list.is-selected .lv-beat-group__body strong {
  color: var(--accent);
}

</style>
