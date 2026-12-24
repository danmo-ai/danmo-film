<template>
  <div class="cut-sound">
    <section>
      <h4>{{ copy('背景音乐', 'Background music') }}</h4>
      <template v-if="music">
        <p class="cut-sound__name">{{ music.name }}</p>
        <audio :src="assetUrl(music.assetId)" controls preload="metadata" />
        <label>
          {{ copy('音量', 'Volume') }} {{ Math.round(music.gain * 100) }}%
          <input type="range" min="0.05" max="1" step="0.05" :value="music.gain" :disabled="disabled" @change="emit('music-gain', Number(($event.target as HTMLInputElement).value))" />
        </label>
        <p class="cut-sound__hint">{{ copy('循环铺满全片，结尾淡出。', 'Loops under the whole cut and fades out.') }}</p>
      </template>
      <p v-else class="cut-sound__hint">{{ copy('还没有背景音乐。', 'No background music yet.') }}</p>
      <div class="cut-sound__actions">
        <DqButton size="sm" :disabled="disabled" @click="emit('pick', 'music')">{{ music ? copy('换一首', 'Replace') : copy('选择音乐', 'Choose music') }}</DqButton>
        <DqButton v-if="music" size="sm" type="text" :disabled="disabled" @click="emit('remove-music')">{{ copy('移除', 'Remove') }}</DqButton>
      </div>
      <details v-if="notes.length">
        <summary>{{ copy(`导演的配乐建议（${notes.length}）`, `Director's music notes (${notes.length})`) }}</summary>
        <p v-for="row in notes" :key="row.shot_id" class="cut-sound__hint"><strong>{{ row.shot_id }}</strong> {{ row.note }}</p>
      </details>
    </section>

    <section v-for="group in groups" :key="group.kind">
      <h4>{{ group.label }} <span>{{ group.clips.length }}</span></h4>
      <button v-for="clip in group.clips" :key="clip.clip_id" type="button" class="cut-sound__row" :class="{ 'is-selected': clip.clip_id === selectedId }" @click="emit('select', group.kind, clip.clip_id)">
        <span>{{ labels[clip.clip_id] || clip.clip_id }}</span>
        <small>{{ timecode(clip.timeline_start_sec) }} · {{ clip.duration_sec.toFixed(1) }}s</small>
      </button>
      <DqButton size="sm" type="text" :disabled="disabled" @click="emit('pick', group.kind)">{{ copy('添加音频', 'Add audio') }}</DqButton>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import type { EditableTimeline } from '@/utils/longVideoTimelineEdit';
import type { EdlTrackKind } from '@/utils/omniRequestCompile';
import { assetUrl, timecode, useCopy } from './cutModel';

const props = defineProps<{
  timeline: EditableTimeline;
  music: { assetId: string; name: string; gain: number } | null;
  notes: Array<{ shot_id: string; note: string }>;
  labels: Record<string, string>;
  selectedId: string;
  disabled: boolean;
}>();
const emit = defineEmits<{
  (e: 'pick', kind: EdlTrackKind): void;
  (e: 'select', kind: EdlTrackKind, id: string): void;
  (e: 'music-gain', gain: number): void;
  (e: 'remove-music'): void;
}>();
const copy = useCopy();

const groups = computed(() => ([
  ['dialogue', copy('对白配音', 'Dialogue')],
  ['voiceover', copy('旁白配音', 'Voiceover')],
  ['ambience', copy('环境声与音效', 'Ambience and effects')],
] as const).map(([kind, label]) => ({
  kind,
  label,
  clips: props.timeline.tracks.find((track) => track.kind === kind)?.clips ?? [],
})));
</script>

<style scoped>
.cut-sound { display: grid; gap: 16px; font-size: var(--film-text-xs); }
.cut-sound section { display: grid; justify-items: start; gap: 6px; }
.cut-sound h4 { margin: 0; font-size: var(--film-text-xs); }
.cut-sound h4 span { color: var(--dq-label-tertiary); font-weight: 500; }
.cut-sound audio, .cut-sound label, .cut-sound input { width: 100%; }
.cut-sound input { accent-color: var(--dq-accent); }
.cut-sound__name { margin: 0; font-weight: 600; word-break: break-all; }
.cut-sound__hint { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.6; }
.cut-sound__actions { display: flex; gap: 8px; }
.cut-sound__row { display: grid; gap: 2px; width: 100%; padding: 6px 8px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); background: none; color: var(--dq-label-primary); font-size: var(--film-text-xs); text-align: left; cursor: pointer; }
.cut-sound__row.is-selected { border-color: var(--dq-accent); background: var(--dq-accent-tint); }
.cut-sound__row small { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
</style>
