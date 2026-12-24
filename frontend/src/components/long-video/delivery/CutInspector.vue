<template>
  <div class="cut-insp">
    <template v-if="clip">
      <header>
        <span>{{ kindLabel }}</span>
        <h3>{{ view ? `${view.index + 1}. ${view.title}` : label }}</h3>
        <p v-if="view?.scene">{{ view.scene }}</p>
      </header>

      <fieldset :disabled="disabled">
        <legend>{{ copy('裁剪', 'Trim') }} · {{ clip.duration_sec.toFixed(2) }}s</legend>
        <label>{{ copy('入点（秒）', 'In (s)') }}<input type="number" min="0" step="0.1" :value="clip.source_in_sec" @change="trim({ source_in_sec: num($event) })" /></label>
        <label>{{ copy('出点（秒）', 'Out (s)') }}<input type="number" min="0" step="0.1" :value="clip.source_out_sec" @change="trim({ source_out_sec: num($event) })" /></label>
        <label v-if="kind !== 'video'" class="is-wide">{{ copy('开始时间（秒）', 'Starts at (s)') }}<input type="number" min="0" step="0.1" :value="clip.timeline_start_sec" @change="move(num($event))" /></label>
      </fieldset>

      <fieldset :disabled="disabled">
        <legend>{{ copy('声音', 'Sound') }}</legend>
        <label v-if="kind === 'video'" class="is-check is-wide"><input type="checkbox" :checked="clip.native_audio" @change="audio({ native_audio: checked($event) })" />{{ copy('使用画面原声', 'Use take audio') }}</label>
        <label class="is-check is-wide"><input type="checkbox" :checked="clip.muted" @change="audio({ muted: checked($event) })" />{{ copy('静音', 'Mute') }}</label>
        <label class="is-wide">{{ copy('音量', 'Volume') }} {{ Math.round((clip.gain ?? 1) * 100) }}%<input type="range" min="0" max="2" step="0.05" :value="clip.gain ?? 1" @change="audio({ gain: num($event) })" /></label>
        <label>{{ copy('淡入（秒）', 'Fade in (s)') }}<input type="number" min="0" step="0.1" :value="clip.fade_in_sec ?? 0" @change="audio({ fade_in_sec: num($event) })" /></label>
        <label>{{ copy('淡出（秒）', 'Fade out (s)') }}<input type="number" min="0" step="0.1" :value="clip.fade_out_sec ?? 0" @change="audio({ fade_out_sec: num($event) })" /></label>
      </fieldset>

      <section v-if="view" class="cut-insp__lines">
        <h4>{{ copy('本段字幕', 'Subtitles in this clip') }}</h4>
        <div v-for="item in clipCues" :key="item.cue_id" class="cut-insp__line">
          <small>{{ names.get(item.speaker_ref || '') || copy('旁白', 'Voiceover') }} · {{ timecode(item.start_sec) }}</small>
          <textarea rows="2" :value="item.text" :disabled="disabled" @change="retext(item.cue_id, $event)" />
        </div>
        <DqButton size="sm" type="text" :disabled="disabled" @click="emit('add-subtitle')">{{ copy('在播放头加字幕', 'Add subtitle at playhead') }}</DqButton>
      </section>

      <div class="cut-insp__actions">
        <DqButton size="sm" :disabled="disabled" @click="split">{{ copy('在播放头切分', 'Split at playhead') }}</DqButton>
        <DqButton size="sm" type="danger" :disabled="disabled" @click="emit('remove')">{{ copy('从成片移除', 'Remove') }}</DqButton>
      </div>

      <LongVideoDataView :value="clip" :title="copy('片段数据', 'Clip data')" :names="names" />
    </template>

    <template v-else-if="cue">
      <header><span>{{ copy('字幕', 'Subtitle') }}</span></header>
      <fieldset :disabled="disabled">
        <legend>{{ names.get(cue.speaker_ref || '') || copy('旁白', 'Voiceover') }}</legend>
        <label class="is-wide">{{ copy('文字', 'Text') }}<textarea rows="4" :value="cue.text" @change="retext(cue.cue_id, $event)" /></label>
        <label>{{ copy('开始（秒）', 'Start (s)') }}<input type="number" min="0" step="0.1" :value="cue.start_sec" @change="recue({ start_sec: num($event) })" /></label>
        <label>{{ copy('结束（秒）', 'End (s)') }}<input type="number" min="0" step="0.1" :value="cue.end_sec" @change="recue({ end_sec: num($event) })" /></label>
      </fieldset>
      <div class="cut-insp__actions">
        <DqButton size="sm" type="danger" :disabled="disabled" @click="emit('remove')">{{ copy('删除字幕', 'Delete subtitle') }}</DqButton>
      </div>
    </template>

    <div v-else class="cut-insp__empty">
      <p>{{ copy('在左侧片段或下方时间线里选一段，在这里裁剪、调声音、改字幕。', 'Pick a clip on the left or in the timeline to trim it, set its sound and edit subtitles.') }}</p>
      <p class="cut-insp__keys">{{ copy('空格 播放 · ←→ 逐帧 · S 切分 · Delete 移除 · ⌘Z 撤销', 'Space play · ←→ step · S split · Delete remove · ⌘Z undo') }}</p>
      <DqButton size="sm" :disabled="disabled" @click="emit('add-subtitle')">{{ copy('在播放头加字幕', 'Add subtitle at playhead') }}</DqButton>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import {
  moveAudioClip,
  splitClip,
  trimClip,
  updateClipAudio,
  updateCue,
  type ClipAudioPatch,
  type ClipTrim,
  type CuePatch,
  type EditableClip,
  type EditableCue,
  type EditableTimeline,
} from '@/utils/longVideoTimelineEdit';
import type { EdlTrackKind } from '@/utils/omniRequestCompile';
import LongVideoDataView from '../LongVideoDataView.vue';
import { clipEnd, timecode, useCopy, type CutClipView } from './cutModel';

const props = defineProps<{
  timeline: EditableTimeline;
  kind: EdlTrackKind;
  clip: EditableClip | null;
  cue: EditableCue | null;
  /** Set when the selection is a picture clip. */
  view: CutClipView | null;
  label: string;
  time: number;
  names: Map<string, string>;
  disabled: boolean;
}>();
const emit = defineEmits<{
  (e: 'edit', change: (current: EditableTimeline) => EditableTimeline): void;
  (e: 'remove'): void;
  (e: 'add-subtitle'): void;
}>();
const copy = useCopy();

const kindLabel = computed(() => ({
  video: copy('画面', 'Picture'), dialogue: copy('对白配音', 'Dialogue'), voiceover: copy('旁白配音', 'Voiceover'),
  ambience: copy('环境声', 'Ambience'), music: copy('背景音乐', 'Music'), subtitle: copy('字幕', 'Subtitle'),
}[props.kind]));
const clipCues = computed(() => {
  const clip = props.clip;
  if (!clip) return [];
  const cues = props.timeline.tracks.find((track) => track.kind === 'subtitle')?.cues ?? [];
  return cues.filter((item) => item.start_sec >= clip.timeline_start_sec && item.start_sec < clipEnd(clip));
});

const num = (event: Event) => Number((event.target as HTMLInputElement).value);
const checked = (event: Event) => (event.target as HTMLInputElement).checked;

function trim(patch: ClipTrim): void {
  const id = props.clip!.clip_id;
  emit('edit', (current) => trimClip(current, props.kind, id, patch));
}
function move(sec: number): void {
  const id = props.clip!.clip_id;
  emit('edit', (current) => moveAudioClip(current, props.kind, id, sec));
}
function audio(patch: ClipAudioPatch): void {
  const id = props.clip!.clip_id;
  emit('edit', (current) => updateClipAudio(current, props.kind, id, patch));
}
function split(): void {
  const id = props.clip!.clip_id;
  emit('edit', (current) => splitClip(current, props.kind, id, props.time));
}
function recue(patch: CuePatch): void {
  const id = props.cue!.cue_id;
  emit('edit', (current) => updateCue(current, id, patch));
}
function retext(cueId: string, event: Event): void {
  const text = (event.target as HTMLTextAreaElement).value;
  emit('edit', (current) => updateCue(current, cueId, { text }));
}
</script>

<style scoped>
.cut-insp { display: grid; align-content: start; gap: 14px; }
.cut-insp header span { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.cut-insp h3 { margin: 2px 0 0; font-size: var(--film-text-sm); line-height: 1.5; }
.cut-insp header p { margin: 2px 0 0; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.cut-insp fieldset { display: grid; grid-template-columns: 1fr 1fr; gap: 8px 10px; margin: 0; padding: 0; border: 0; }
.cut-insp legend, .cut-insp h4 { margin: 0 0 8px; padding: 0; font-size: var(--film-text-xs); font-weight: 600; }
.cut-insp label { display: grid; gap: 4px; min-width: 0; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.cut-insp label.is-wide { grid-column: 1 / -1; }
.cut-insp label.is-check { display: flex; align-items: center; gap: 8px; color: var(--dq-label-primary); font-size: var(--film-text-xs); }
.cut-insp input[type='number'], .cut-insp textarea { box-sizing: border-box; width: 100%; padding: 6px 8px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); background: var(--dq-bg-base); color: var(--dq-label-primary); font: inherit; font-size: var(--film-text-xs); }
.cut-insp textarea { resize: vertical; line-height: 1.5; }
.cut-insp input[type='range'] { width: 100%; accent-color: var(--dq-accent); }
.cut-insp__lines { display: grid; justify-items: start; gap: 6px; }
.cut-insp__lines h4 { margin: 0; }
.cut-insp__line { display: grid; gap: 3px; width: 100%; }
.cut-insp__line small { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.cut-insp__actions { display: flex; flex-wrap: wrap; gap: 8px; }
.cut-insp__empty { color: var(--dq-label-secondary); font-size: var(--film-text-xs); line-height: 1.7; }
.cut-insp__keys { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
</style>
