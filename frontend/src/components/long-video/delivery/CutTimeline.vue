<template>
  <section class="cut-tl">
    <header>
      <strong>{{ copy('时间线', 'Timeline') }}</strong>
      <small>{{ copy('拖动画面调整顺序，拖两端裁剪；拖动声音改变起点。', 'Drag picture to reorder, drag its ends to trim; drag sound to move it.') }}</small>
      <label>
        {{ copy('缩放', 'Zoom') }}
        <input v-model.number="zoom" type="range" min="8" max="160" step="2" />
      </label>
    </header>
    <div ref="scroller" class="cut-tl__scroll">
      <div class="cut-tl__canvas" :style="{ width: `${width + LABEL}px` }">
        <div class="cut-tl__row cut-tl__row--ruler">
          <span class="cut-tl__label" />
          <div class="cut-tl__lane" @pointerdown="scrub">
            <span v-for="tick in ticks" :key="tick" class="cut-tl__tick" :style="{ left: `${tick * zoom}px` }">{{ timecode(tick) }}</span>
          </div>
        </div>
        <div v-for="row in rows" :key="row.kind" class="cut-tl__row" :class="`is-${row.kind}`">
          <span class="cut-tl__label">
            <strong>{{ row.label }}</strong>
            <button
              v-if="row.kind !== 'video'"
              type="button"
              :class="{ 'is-muted': row.muted }"
              :aria-pressed="row.muted"
              :title="row.kind === 'subtitle' ? copy('是否烧录进画面', 'Burn into picture') : copy('轨道静音', 'Mute track')"
              @click="emit('mute', row.kind, !row.muted)"
            >{{ row.kind === 'subtitle' ? (row.muted ? copy('不烧录', 'Off') : copy('烧录', 'On')) : (row.muted ? copy('已静音', 'Muted') : copy('静音', 'Mute')) }}</button>
          </span>
          <div class="cut-tl__lane" @pointerdown="scrub">
            <div
              v-for="item in row.items"
              :key="item.id"
              class="cut-tl__item"
              :class="{ 'is-selected': item.id === selectedId, 'is-muted': item.muted || row.muted }"
              :style="itemStyle(row.kind, item)"
              :title="`${item.label} · ${item.start.toFixed(1)}–${(item.start + item.length).toFixed(1)}s`"
              role="button"
              tabindex="0"
              :aria-pressed="item.id === selectedId"
              @pointerdown.stop="startDrag($event, row.kind, item, 'move')"
              @keydown.enter.prevent="emit('select', row.kind, item.id)"
            >
              <span v-if="row.kind === 'video'" class="cut-tl__handle is-left" @pointerdown.stop="startDrag($event, row.kind, item, 'in')" />
              <em>{{ item.label }}</em>
              <span v-if="row.kind === 'video'" class="cut-tl__handle is-right" @pointerdown.stop="startDrag($event, row.kind, item, 'out')" />
            </div>
          </div>
        </div>
        <div class="cut-tl__playhead" :style="{ left: `${LABEL + time * zoom}px` }" />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import type { EditableTimeline } from '@/utils/longVideoTimelineEdit';
import type { EdlTrackKind } from '@/utils/omniRequestCompile';
import { timecode, useCopy } from './cutModel';

interface Item { id: string; label: string; start: number; length: number; muted: boolean }
type DragMode = 'move' | 'in' | 'out';

const LABEL = 116;
const props = defineProps<{
  timeline: EditableTimeline;
  time: number;
  selectedId: string;
  disabled: boolean;
  /** Readable names keyed by clip id. */
  labels: Record<string, string>;
}>();
const emit = defineEmits<{
  (e: 'seek', sec: number): void;
  (e: 'select', kind: EdlTrackKind, id: string): void;
  (e: 'reorder', id: string, index: number): void;
  (e: 'trim', id: string, edge: 'in' | 'out', deltaSec: number): void;
  (e: 'move-audio', kind: EdlTrackKind, id: string, startSec: number): void;
  (e: 'mute', kind: EdlTrackKind, muted: boolean): void;
}>();
const copy = useCopy();

const zoom = ref(40);
const scroller = ref<HTMLElement | null>(null);
const drag = ref<{ kind: EdlTrackKind; item: Item; mode: DragMode; x: number; delta: number } | null>(null);

const width = computed(() => Math.max(400, props.timeline.duration_sec * zoom.value));
const ticks = computed(() => {
  const step = [1, 2, 5, 10, 15, 30, 60].find((value) => value * zoom.value >= 64) ?? 120;
  return Array.from({ length: Math.floor(props.timeline.duration_sec / step) + 1 }, (_, index) => index * step);
});
const names = computed<Record<EdlTrackKind, string>>(() => ({
  video: copy('画面', 'Picture'), dialogue: copy('对白', 'Dialogue'), voiceover: copy('旁白', 'Voiceover'),
  ambience: copy('环境声', 'Ambience'), music: copy('音乐', 'Music'), subtitle: copy('字幕', 'Subtitles'),
}));
const rows = computed(() => props.timeline.tracks
  .map((track) => ({
    kind: track.kind,
    label: names.value[track.kind],
    muted: Boolean(track.muted),
    items: track.kind === 'subtitle'
      ? (track.cues ?? []).map<Item>((cue) => ({ id: cue.cue_id, label: cue.text, start: cue.start_sec, length: cue.end_sec - cue.start_sec, muted: false }))
      : (track.clips ?? []).map<Item>((clip) => ({
        id: clip.clip_id,
        label: props.labels[clip.clip_id] || clip.clip_id,
        start: clip.timeline_start_sec,
        length: clip.duration_sec,
        muted: Boolean(clip.muted),
      })),
  }))
  .filter((row) => row.items.length || row.kind === 'video' || row.kind === 'subtitle'));

function itemStyle(kind: EdlTrackKind, item: Item) {
  const active = drag.value?.kind === kind && drag.value.item.id === item.id ? drag.value : null;
  let left = item.start * zoom.value;
  let size = item.length * zoom.value;
  if (active?.mode === 'move') left += active.delta * zoom.value;
  if (active?.mode === 'in') { left += active.delta * zoom.value; size -= active.delta * zoom.value; }
  if (active?.mode === 'out') size += active.delta * zoom.value;
  return { left: `${Math.max(0, left)}px`, width: `${Math.max(6, size - 1)}px`, zIndex: active ? 3 : undefined };
}

function secondsAt(event: PointerEvent, lane: HTMLElement): number {
  return Math.max(0, (event.clientX - lane.getBoundingClientRect().left) / zoom.value);
}

function scrub(event: PointerEvent): void {
  const lane = event.currentTarget as HTMLElement;
  emit('seek', secondsAt(event, lane));
  const move = (next: PointerEvent) => emit('seek', secondsAt(next, lane));
  window.addEventListener('pointermove', move);
  window.addEventListener('pointerup', () => window.removeEventListener('pointermove', move), { once: true });
}

function startDrag(event: PointerEvent, kind: EdlTrackKind, item: Item, mode: DragMode): void {
  event.preventDefault();
  emit('select', kind, item.id);
  if (props.disabled || kind === 'subtitle') return;
  drag.value = { kind, item, mode, x: event.clientX, delta: 0 };
  window.addEventListener('pointermove', onMove);
  window.addEventListener('pointerup', onUp, { once: true });
}

function onMove(event: PointerEvent): void {
  if (drag.value) drag.value = { ...drag.value, delta: (event.clientX - drag.value.x) / zoom.value };
}

/** One edit per gesture, so a drag is a single undo step. */
function onUp(): void {
  window.removeEventListener('pointermove', onMove);
  const done = drag.value;
  drag.value = null;
  if (!done || Math.abs(done.delta * zoom.value) < 4) return;
  if (done.mode !== 'move') emit('trim', done.item.id, done.mode, done.delta);
  else if (done.kind === 'video') {
    const centre = done.item.start + done.item.length / 2 + done.delta;
    const others = rows.value.find((row) => row.kind === 'video')!.items.filter((item) => item.id !== done.item.id);
    emit('reorder', done.item.id, others.filter((item) => item.start + item.length / 2 < centre).length);
  } else emit('move-audio', done.kind, done.item.id, done.item.start + done.delta);
}

onMounted(() => {
  const room = (scroller.value?.clientWidth ?? 900) - LABEL - 24;
  zoom.value = Math.round(Math.max(8, Math.min(160, room / Math.max(1, props.timeline.duration_sec))));
});
onBeforeUnmount(() => window.removeEventListener('pointermove', onMove));
</script>

<style scoped>
.cut-tl { overflow: hidden; border: 1px solid var(--dq-border); border-radius: var(--film-radius-md); background: var(--dq-bg-base); }
.cut-tl header { display: flex; align-items: center; gap: 10px; padding: 8px 12px; font-size: var(--film-text-sm); }
.cut-tl header small { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.cut-tl header label { display: flex; align-items: center; gap: 6px; margin-left: auto; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.cut-tl__scroll { overflow: auto; border-top: 1px solid var(--dq-border); }
.cut-tl__canvas { position: relative; min-width: 100%; }
.cut-tl__row { display: flex; height: 34px; border-bottom: 1px solid var(--dq-border); }
.cut-tl__row.is-video { height: 54px; }
.cut-tl__row--ruler { height: 24px; }
.cut-tl__label { position: sticky; left: 0; z-index: 4; display: flex; flex: 0 0 116px; align-items: center; justify-content: space-between; gap: 6px; box-sizing: border-box; padding: 0 8px 0 12px; border-right: 1px solid var(--dq-border); background: var(--dq-bg-base); font-size: var(--film-text-2xs); }
.cut-tl__label button { padding: 1px 6px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); background: none; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); cursor: pointer; }
.cut-tl__label button.is-muted { border-color: var(--dq-warning); color: var(--dq-warning); }
.cut-tl__lane { position: relative; flex: 1; touch-action: none; }
.cut-tl__tick { position: absolute; top: 0; bottom: 0; padding: 4px 0 0 4px; border-left: 1px solid var(--dq-border); color: var(--dq-label-tertiary); font: var(--film-text-2xs) var(--dq-font-family-mono, monospace); pointer-events: none; }
.cut-tl__item { position: absolute; top: 3px; bottom: 3px; display: flex; align-items: center; overflow: hidden; border: 1px solid color-mix(in srgb, var(--dq-accent) 45%, var(--dq-border)); border-radius: var(--film-radius-xs); background: color-mix(in srgb, var(--dq-accent) 14%, var(--dq-bg-base)); cursor: grab; }
.is-dialogue .cut-tl__item, .is-voiceover .cut-tl__item { border-color: #6f9a6e; background: color-mix(in srgb, #6f9a6e 20%, var(--dq-bg-base)); }
.is-ambience .cut-tl__item, .is-music .cut-tl__item { border-color: #8a70a0; background: color-mix(in srgb, #8a70a0 18%, var(--dq-bg-base)); }
.is-subtitle .cut-tl__item { border-color: #a38c50; background: color-mix(in srgb, #c5a75a 20%, var(--dq-bg-base)); cursor: pointer; }
.cut-tl__item.is-selected { border-color: var(--dq-accent); box-shadow: 0 0 0 2px color-mix(in srgb, var(--dq-accent) 40%, transparent); z-index: 2; }
.cut-tl__item.is-muted { opacity: .45; }
.cut-tl__item em { flex: 1; overflow: hidden; padding: 0 8px; font-size: var(--film-text-2xs); font-style: normal; text-overflow: ellipsis; white-space: nowrap; pointer-events: none; }
.cut-tl__handle { flex: 0 0 6px; align-self: stretch; background: color-mix(in srgb, var(--dq-accent) 45%, transparent); cursor: ew-resize; }
.cut-tl__playhead { position: absolute; top: 0; bottom: 0; z-index: 3; width: 1px; background: var(--dq-danger); pointer-events: none; }
</style>
