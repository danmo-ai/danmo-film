<template>
  <dl class="lv-shot-summary">
    <template v-for="row in rows" :key="row.label">
      <dt>{{ row.label }}</dt>
      <dd>{{ row.value }}</dd>
    </template>
  </dl>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ScriptShotListItem } from '@/types';

const props = defineProps<{ shot: ScriptShotListItem; names: Map<string, string> }>();

const { locale } = useI18n();
const zh = computed(() => locale.value.startsWith('zh'));
const copy = (cn: string, en: string) => (zh.value ? cn : en);

const SIZES: Record<string, [string, string]> = {
  extreme_wide: ['大远景', 'Extreme wide'], wide: ['远景', 'Wide'], medium: ['中景', 'Medium'],
  medium_close: ['中近景', 'Medium close'], close: ['近景', 'Close'], extreme_close: ['特写', 'Extreme close'],
  insert: ['插入', 'Insert'], empty: ['空镜', 'Empty'],
};
const ANGLES: Record<string, [string, string]> = {
  eye: ['平视', 'Eye level'], high: ['俯拍', 'High'], low: ['仰拍', 'Low'], overhead: ['顶拍', 'Overhead'],
};
const MOVES: Record<string, [string, string]> = {
  static: ['固定', 'Static'], push_in: ['推', 'Push in'], pull_out: ['拉', 'Pull out'],
  pan: ['摇', 'Pan'], track: ['移', 'Track'], handheld: ['手持', 'Handheld'],
};
const SIDES: Record<string, [string, string]> = {
  front: ['正面', 'Front'], profile: ['侧面', 'Profile'], back: ['背面', 'Back'],
};
const term = (table: Record<string, [string, string]>, value?: string) =>
  value ? table[value]?.[zh.value ? 0 : 1] ?? value : '';
const person = (id: string) => props.names.get(id) || id;

const rows = computed(() => {
  const shot = props.shot;
  const framed = (shot.spatial_intent?.framed ?? []).map(person).join('、');
  const dialogue = (shot.dialogue_lines ?? [])
    .map((line) => (line.kind === 'voiceover'
      ? `${copy('旁白', 'Voiceover')}：${line.text}`
      : [line.speaker_id && person(line.speaker_id), line.text].filter(Boolean).join('：')))
    .join('\n');
  const performance = (shot.performance ?? [])
    .map((row) => `${person(row.character_id)}：${[row.action, row.emotion, row.subtext].filter(Boolean).join(' · ')}`)
    .join('\n');
  return [
    [copy('内容', 'Content'), shot.excerpt],
    [copy('镜头', 'Camera'), [term(SIZES, shot.shot_size), term(ANGLES, shot.camera_angle), term(MOVES, shot.camera_move)].filter(Boolean).join(' · ')],
    [copy('拍谁', 'Framed'), framed],
    [copy('从哪侧', 'Side'), framed ? term(SIDES, shot.spatial_intent?.side) : ''],
    [copy('构图', 'Composition'), shot.composition],
    [copy('视频提示词', 'Video prompt'), shot.video_prompt],
    [copy('起始画面', 'Opening frame'), shot.start_visual],
    [copy('结束画面', 'Closing frame'), shot.end_visual],
    [copy('表演', 'Performance'), performance],
    [copy('台词', 'Dialogue'), dialogue],
    [copy('声音', 'Audio'), shot.audio_prompt],
  ]
    .filter(([, value]) => value)
    .map(([label, value]) => ({ label: String(label), value: String(value) }));
});
</script>

<style scoped>
.lv-shot-summary { display: grid; grid-template-columns: 88px minmax(0, 1fr); gap: 6px 12px; margin: 0; }
.lv-shot-summary dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-shot-summary dd { margin: 0; font-size: var(--film-text-xs); line-height: 1.55; white-space: pre-wrap; word-break: break-word; }
</style>
