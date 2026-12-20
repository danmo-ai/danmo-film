<template>
  <section class="lv-artifact">
    <header class="lv-artifact__head">
      <strong>{{ title }}</strong>
      <code>{{ path }}</code>
    </header>
    <dl class="lv-artifact__fields">
      <template v-for="field in fields" :key="field.key">
        <dt>{{ field.key }}</dt>
        <dd>
          <p v-if="field.kind === 'text'">{{ field.text }}</p>
          <ul v-else-if="field.kind === 'lines'">
            <li v-for="(line, index) in field.lines" :key="`${field.key}-${index}`">{{ line }}</li>
          </ul>
          <pre v-else>{{ field.text }}</pre>
        </dd>
      </template>
    </dl>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue';

const props = defineProps<{
  title: string;
  path: string;
  value: object | null | undefined;
  keys: string[];
}>();

type FieldView = {
  key: string;
  kind: 'text' | 'lines' | 'json';
  text: string;
  lines: string[];
};

const fields = computed(() => {
  const row = (props.value ?? {}) as Record<string, unknown>;
  return props.keys.map((key) => renderField(key, row[key]));
});

function renderField(key: string, value: unknown): FieldView {
  if (value == null || value === '') {
    return { key, kind: 'text', text: '—', lines: [] };
  }
  if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
    return { key, kind: 'text', text: String(value), lines: [] };
  }
  if (Array.isArray(value)) {
    if (!value.length) return { key, kind: 'text', text: '—', lines: [] };
    if (value.every((item) => typeof item === 'string' || typeof item === 'number')) {
      return { key, kind: 'text', text: value.map(String).join('、'), lines: [] };
    }
    if (key === 'dialogue_lines') {
      return {
        key,
        kind: 'lines',
        text: '',
        lines: value.map((item) => dialogueLine(item)),
      };
    }
    return { key, kind: 'json', text: JSON.stringify(value, null, 2), lines: [] };
  }
  return { key, kind: 'json', text: JSON.stringify(value, null, 2), lines: [] };
}

function dialogueLine(value: unknown): string {
  if (!value || typeof value !== 'object') return String(value ?? '');
  const row = value as Record<string, unknown>;
  const kind = String(row.kind || 'dialogue').trim();
  const speaker = String(row.speaker_id || '').trim();
  const text = String(row.text || '').trim();
  if (kind === 'voiceover') return `旁白：${text}`;
  return speaker ? `${speaker}：${text}` : text;
}
</script>

<style scoped>
.lv-artifact { display: grid; gap: 8px; padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); }
.lv-artifact__head { display: flex; flex-wrap: wrap; gap: 8px; align-items: baseline; justify-content: space-between; }
.lv-artifact__head strong { font-size: var(--film-text-xs); }
.lv-artifact__head code { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-artifact__fields { display: grid; grid-template-columns: minmax(120px, 180px) minmax(0, 1fr); gap: 6px 12px; margin: 0; }
.lv-artifact__fields dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-artifact__fields dd { margin: 0; min-width: 0; }
.lv-artifact__fields p, .lv-artifact__fields li { margin: 0; font-size: var(--film-text-xs); line-height: 1.55; white-space: pre-wrap; word-break: break-word; }
.lv-artifact__fields ul { margin: 0; padding-left: 16px; }
.lv-artifact__fields pre { margin: 0; font-size: var(--film-text-2xs); line-height: 1.5; white-space: pre-wrap; word-break: break-word; }
</style>
