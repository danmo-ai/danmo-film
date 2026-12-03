<template>
  <section
    class="lv-beat-group"
    :class="{ 'lv-beat-group--list': variant === 'list' }"
    :data-group-id="group.groupId"
  >
    <header class="lv-beat-group__head">
      <span class="lv-beat-group__title">{{ groupTitle }}</span>
      <div class="lv-beat-group__actions">
        <DqIconButton
          v-if="!omniMode"
          type="text"
          size="sm"
          :label="$tt('video.longVideoBeatGroupMenu')"
          @click.stop="menuOpen = !menuOpen"
        >
          <DqIcon :size="14"><MoreFilled /></DqIcon>
        </DqIconButton>
        <div v-if="menuOpen && !omniMode" class="lv-beat-group__menu" @click.stop>
          <button
            type="button"
            class="lv-beat-group__menu-item"
            :disabled="hasAnchor"
            @click="onInsertAnchor"
          >
            {{ $tt('video.longVideoInsertFaceAnchor') }}
          </button>
          <button type="button" class="lv-beat-group__menu-item" @click="onResplitBeat">
            {{ $tt('video.longVideoResplitBeat') }}
          </button>
          <button
            type="button"
            class="lv-beat-group__menu-item"
            :disabled="parseRegenerating"
            @click="onRegenerateParse"
          >
            {{ $tt('video.longVideoBeatRegenerate') }}
          </button>
        </div>
      </div>
    </header>

    <div class="lv-beat-group__row">
      <template v-for="(shotIdx, pos) in group.shotIndices" :key="shots[shotIdx].id">
        <div v-if="variant !== 'list' && pos > 0" class="lv-beat-group__link" aria-hidden="true">→</div>
        <button
          type="button"
          class="lv-beat-node"
          :class="nodeClasses(shotIdx)"
          :aria-label="nodeAria(shots[shotIdx], shotIdx)"
          :title="shots[shotIdx].error || undefined"
          @click="$emit('select-segment', shotIdx)"
        >
          <template v-if="variant === 'list'">
            <div class="lv-beat-node__list-main">
              <span class="lv-beat-node__index">#{{ shotIdx + 1 }}</span>
              <span class="lv-beat-node__role">{{ roleLabel(shots[shotIdx]) }}</span>
              <span v-if="!omniMode && shotSizeLabel(shots[shotIdx])" class="lv-beat-node__size">{{ shotSizeLabel(shots[shotIdx]) }}</span>
              <span class="lv-beat-node__dur">{{ shotDurationSec(shots[shotIdx]) }}s</span>
            </div>
            <p v-if="shotSummary(shots[shotIdx])" class="lv-beat-node__summary">{{ shotSummary(shots[shotIdx]) }}</p>
            <div class="lv-beat-node__meta">
              <span class="lv-beat-node__status" :data-status="shotStatusKey(shots[shotIdx])">
                {{ shotStatusLabel(shots[shotIdx]) }}
              </span>
              <span v-if="castLabel(shots[shotIdx])" class="lv-beat-node__cast">{{ castLabel(shots[shotIdx]) }}</span>
              <span v-if="isLinkedStart(shots[shotIdx])" class="lv-beat-node__chip">link</span>
            </div>
          </template>
          <template v-else>
            <div class="lv-beat-node__thumb" :class="{ 'is-anchor': isAnchor(shots[shotIdx]) }">
              <img v-if="thumbUrl(shots[shotIdx])" :src="thumbUrl(shots[shotIdx])" alt="" />
              <div v-else class="lv-rail__node-empty">
                <span>{{ $tt('video.longVideoKeyframePending') }}</span>
              </div>
              <span v-if="isLinkedStart(shots[shotIdx])" class="lv-beat-node__link-badge" title="linked">🔗</span>
              <span v-if="visibilityLabel(shots[shotIdx])" class="lv-beat-node__vis-badge">
                {{ visibilityLabel(shots[shotIdx]) }}
              </span>
            </div>
            <span class="lv-beat-node__role">{{ roleLabel(shots[shotIdx]) }}</span>
            <span class="lv-beat-node__index">#{{ shotIdx + 1 }}</span>
          </template>
        </button>
      </template>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { MoreFilled } from '@danqing/dq-shell';
import {
  groupHasFaceAnchor,
  segmentRoleLabelKey,
  shotDurationSec,
  visibilityShortLabel,
} from '@/utils/longVideoProject';
import type { LongVideoBeatGroup, LongVideoSelection, LongVideoShotState } from '@/types';

const props = withDefaults(defineProps<{
  group: LongVideoBeatGroup;
  shots: LongVideoShotState[];
  selection: LongVideoSelection;
  keyframeGeneratingIndex?: number | null;
  segmentGeneratingIndices?: number[];
  parseRegenerating?: boolean;
  variant?: 'rail' | 'list';
  /** v4 omni production: group actions are server-owned; hide legacy menu. */
  omniMode?: boolean;
}>(), {
  variant: 'rail',
});

const emit = defineEmits<{
  (e: 'select-segment', index: number): void;
  (e: 'insert-anchor', groupId: string): void;
  (e: 'resplit-beat', groupId: string): void;
  (e: 'regenerate-beat', beatIndex: number): void;
}>();

const { t: $tt } = useI18n();
const menuOpen = ref(false);

const hasAnchor = computed(() => groupHasFaceAnchor(props.shots, props.group.groupId));

const groupTitle = computed(() => {
  const beat = $tt('video.longVideoBeatGroupFallback', {
    n: (props.group.displayIndex ?? props.group.beatIndex) + 1,
  });
  const first = props.shots[props.group.shotIndices[0]!];
  const loc = (first?.location || '').replace(/\s+/g, ' ').trim();
  if (loc) return `${beat} · ${loc.slice(0, 24)}`;
  return beat;
});

function closeMenu() {
  menuOpen.value = false;
}

function onInsertAnchor() {
  closeMenu();
  emit('insert-anchor', props.group.groupId);
}

function onResplitBeat() {
  closeMenu();
  emit('resplit-beat', props.group.groupId);
}

function onRegenerateParse() {
  closeMenu();
  emit('regenerate-beat', props.group.beatIndex);
}

function onDocClick() {
  closeMenu();
}

onMounted(() => document.addEventListener('click', onDocClick));
onUnmounted(() => document.removeEventListener('click', onDocClick));

function isAnchor(shot: LongVideoShotState) {
  return shot.segment_role === 'face_anchor';
}

function isLinkedStart(shot: LongVideoShotState) {
  return !props.omniMode && shot.start_frame_mode === 'anchor_link';
}

function visibilityLabel(shot: LongVideoShotState) {
  return visibilityShortLabel(shot.first_frame_visibility);
}

function thumbUrl(shot: LongVideoShotState) {
  const id = shot.keyframe_asset_id;
  return id ? `/api/assets/${id}/thumbnail` : '';
}

function isSelected(idx: number) {
  return props.selection?.kind === 'segment' && props.selection.index === idx;
}

function isGenerating(idx: number) {
  return props.keyframeGeneratingIndex === idx || props.segmentGeneratingIndices?.includes(idx);
}

function nodeClasses(idx: number) {
  const shot = props.shots[idx];
  return {
    'lv-beat-node--list': props.variant === 'list',
    'lv-beat-node--selected': isSelected(idx),
    'lv-beat-node--ready': Boolean(shot?.keyframe_asset_id || shot?.segment_asset_id),
    'lv-beat-node--generating': isGenerating(idx),
    'lv-beat-node--anchor': shot?.segment_role === 'face_anchor',
    'lv-beat-node--failed': shot?.status === 'failed' || Boolean(shot?.error),
  };
}

function roleLabel(shot: LongVideoShotState) {
  // v4 omni groups have no keyframe/tail-chain roles; show the cut size instead.
  if (props.omniMode) return shotSizeLabel(shot);
  return $tt(segmentRoleLabelKey(shot.segment_role));
}

function normalizeLine(text: string) {
  return text.replace(/\s+/g, ' ').trim();
}

function shotSizeLabel(shot: LongVideoShotState) {
  return normalizeLine(shot.shot_size || '');
}

/** Prefer per-shot narrative/action — not scene/visual (already covered by group). */
function shotSummary(shot: LongVideoShotState) {
  const purpose = normalizeLine(shot.narrative_purpose || '');
  if (purpose) return purpose.slice(0, 72);

  const dialogueLines = (shot.dialogue_lines ?? [])
    .map((line) => normalizeLine([line.speaker_name, line.text].filter(Boolean).join('：')))
    .filter(Boolean)
    .join(' / ');
  const dialogue = dialogueLines || normalizeLine(shot.dialogue || '');
  if (dialogue) return dialogue.slice(0, 72);

  const motion = normalizeLine(shot.motion_prompt || shot.video_prompt || '');
  if (motion) return motion.slice(0, 72);

  const clip = normalizeLine([shot.clip_start_state, shot.clip_end_state].filter(Boolean).join(' → '));
  if (clip) return clip.slice(0, 72);

  return '';
}

function castLabel(shot: LongVideoShotState) {
  const names = (shot.characters_on_screen ?? []).map((n) => n.trim()).filter(Boolean);
  if (names.length) return names.slice(0, 3).join(' · ');
  const looks = shot.cast_looks ?? [];
  if (!looks.length) return '';
  return $tt('video.longVideoShotCastCount', { n: looks.length });
}

function shotStatusKey(shot: LongVideoShotState) {
  if (shot.status === 'failed' || shot.error) return 'failed';
  if (shot.segment_asset_id || shot.status === 'segment_ready') return 'segment';
  // v4 omni: a shot is pending group media until its group take is accepted.
  if (props.omniMode) return 'draft';
  if (shot.keyframe_asset_id || shot.status === 'keyframe_ready') return 'keyframe';
  return 'draft';
}

function shotStatusLabel(shot: LongVideoShotState) {
  const key = shotStatusKey(shot);
  if (key === 'failed') return $tt('video.longVideoShotStatusFailed');
  if (key === 'segment') return $tt('video.longVideoShotStatusSegment');
  if (key === 'keyframe') return $tt('video.longVideoShotStatusKeyframe');
  return $tt('video.longVideoShotStatusDraft');
}

function nodeAria(shot: LongVideoShotState, idx: number) {
  return `${roleLabel(shot)} #${idx + 1} ${shotDurationSec(shot)}s`;
}
</script>

<style scoped>
.lv-beat-group--list {
  padding: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
}

.lv-beat-group--list + .lv-beat-group--list {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--line);
}

.lv-beat-group--list .lv-beat-group__head {
  margin-bottom: 4px;
  padding: 0 6px;
}

.lv-beat-group--list .lv-beat-group__title {
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.02em;
  color: var(--dq-label-tertiary);
  text-transform: none;
}

.lv-beat-group--list .lv-beat-group__row {
  flex-direction: column;
  align-items: stretch;
  flex-wrap: nowrap;
  gap: 2px;
}

.lv-beat-node--list {
  width: 100%;
  align-items: stretch;
  gap: 4px;
  padding: 8px 10px;
  border: 0;
  border-radius: 10px;
  background: transparent;
  text-align: left;
  transition: background 0.15s, color 0.15s;
}

.lv-beat-node--list:hover {
  background: var(--dq-fill-control-hover);
}

.lv-beat-node--list.lv-beat-node--selected {
  background: var(--dq-accent-tint-strong);
  color: var(--accent);
}

.lv-beat-node__list-main {
  display: flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
}

.lv-beat-node--list .lv-beat-node__index {
  flex-shrink: 0;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: var(--dq-label-tertiary);
}

.lv-beat-node--list.lv-beat-node--selected .lv-beat-node__index,
.lv-beat-node--list.lv-beat-node--selected .lv-beat-node__dur,
.lv-beat-node--list.lv-beat-node--selected .lv-beat-node__summary {
  color: inherit;
}

.lv-beat-node--list .lv-beat-node__role {
  min-width: 0;
  font-size: 12px;
  font-weight: 600;
  color: var(--dq-label-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-beat-node__size {
  flex: 1;
  min-width: 0;
  font-size: 11px;
  color: var(--dq-label-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-beat-node--list.lv-beat-node--selected .lv-beat-node__size {
  color: inherit;
  opacity: 0.85;
}

.lv-beat-node--list.lv-beat-node--selected .lv-beat-node__role {
  color: var(--accent);
}

.lv-beat-node__dur {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--dq-label-tertiary);
  font-variant-numeric: tabular-nums;
}

.lv-beat-node__summary {
  margin: 0;
  font-size: 11px;
  line-height: 1.35;
  color: var(--dq-label-secondary);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.lv-beat-node__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
}

.lv-beat-node__status,
.lv-beat-node__chip,
.lv-beat-node__cast {
  font-size: 10px;
  line-height: 1.2;
  color: var(--dq-label-tertiary);
}

.lv-beat-node__status[data-status='keyframe'] {
  color: var(--accent);
}

.lv-beat-node__status[data-status='segment'] {
  color: var(--dq-success, #1f8f5f);
}

.lv-beat-node__status[data-status='failed'] {
  color: var(--dq-danger);
}

.lv-beat-node__cast {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 100%;
}

.lv-beat-node--failed.lv-beat-node--list {
  box-shadow: inset 2px 0 0 var(--dq-danger);
}

.lv-beat-node--failed .lv-beat-node__thumb {
  border-color: color-mix(in srgb, var(--dq-danger) 55%, transparent);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--dq-danger) 12%, transparent);
}

.lv-beat-group__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}

.lv-beat-group__actions {
  position: relative;
  flex-shrink: 0;
}

.lv-beat-group__menu {
  position: absolute;
  right: 0;
  top: calc(100% + 4px);
  z-index: 20;
  min-width: 168px;
  padding: 4px;
  border-radius: 8px;
  border: 0.5px solid var(--dq-glass-border, var(--dq-border-subtle));
  background: var(--dq-surface-elevated);
  box-shadow: var(--dq-shadow-popover, 0 8px 24px rgba(0, 0, 0, 0.12));
}

.lv-beat-group__menu-item {
  display: block;
  width: 100%;
  text-align: left;
  padding: 8px 10px;
  border: none;
  border-radius: 6px;
  background: transparent;
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-secondary);
  cursor: pointer;
}

.lv-beat-group__menu-item:hover:not(:disabled) {
  background: color-mix(in srgb, var(--dq-accent) 10%, transparent);
  color: var(--dq-accent);
}

.lv-beat-group__menu-item:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
</style>
