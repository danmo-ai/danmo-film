<template>
  <span v-if="kind === 'vector'" class="lv-data__text">{{ vector }}</span>
  <span v-else-if="kind === 'scalar'" class="lv-data__text">{{ fieldValue(field, value, zh, names) }}</span>
  <span v-else-if="kind === 'list'" class="lv-data__chips">
    <span v-for="(item, index) in (value as unknown[])" :key="index">{{ fieldValue(field, item, zh, names) }}</span>
  </span>
  <ol v-else-if="kind === 'items'" class="lv-data__items">
    <li v-for="(item, index) in (value as unknown[])" :key="index">
      <LongVideoDataNode :value="item" :field="field" :names="names" :depth="depth + 1" />
    </li>
  </ol>
  <dl v-else class="lv-data__fields">
    <template v-for="[key, item] in entries" :key="key">
      <dt>{{ fieldLabel(key, zh) }}</dt>
      <dd>
        <details v-if="depth >= 1 && isNested(item)">
          <summary>{{ Array.isArray(item) ? copy(`${item.length} 项`, `${item.length} items`) : copy('展开', 'Expand') }}</summary>
          <LongVideoDataNode :value="item" :field="key" :names="names" :depth="depth + 1" />
        </details>
        <LongVideoDataNode v-else :value="item" :field="key" :names="names" :depth="depth + 1" />
      </dd>
    </template>
  </dl>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { fieldLabel, fieldValue, isEmptyValue } from '@/utils/artifactFields';

const props = withDefaults(defineProps<{
  value: unknown;
  field?: string;
  names?: Map<string, string>;
  depth?: number;
}>(), { field: '', names: undefined, depth: 0 });

const { locale } = useI18n();
const zh = computed(() => locale.value.startsWith('zh'));
const copy = (cn: string, en: string) => (zh.value ? cn : en);

const isObject = (item: unknown): item is Record<string, unknown> => Boolean(item) && typeof item === 'object';
const isVector = (item: unknown): boolean => isObject(item) && !Array.isArray(item)
  && ['x', 'y', 'z'].every((axis) => typeof item[axis] === 'number') && Object.keys(item).length === 3;
const isNested = (item: unknown): boolean => isObject(item) && !isVector(item)
  && (!Array.isArray(item) || item.some(isObject));

const kind = computed(() => {
  const value = props.value;
  if (!isObject(value)) return 'scalar';
  if (isVector(value)) return 'vector';
  if (!Array.isArray(value)) return 'fields';
  return value.some(isObject) ? 'items' : 'list';
});
const vector = computed(() => {
  const point = props.value as Record<string, number>;
  return ['x', 'y', 'z'].map((axis) => `${axis} ${Math.round(point[axis]! * 100) / 100}`).join(' · ');
});
const entries = computed(() => Object.entries((props.value ?? {}) as Record<string, unknown>)
  .filter(([, item]) => !isEmptyValue(item)));
</script>

<style scoped>
.lv-data__text { white-space: pre-wrap; word-break: break-word; }
.lv-data__chips { display: flex; flex-wrap: wrap; gap: 4px; }
.lv-data__chips span { padding: 1px 8px; border-radius: 999px; background: var(--dq-fill-secondary); }
.lv-data__items { display: grid; gap: 6px; margin: 0; padding: 0; list-style: none; }
.lv-data__items > li { padding: 8px 10px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); }
.lv-data__fields { display: grid; grid-template-columns: minmax(72px, max-content) minmax(0, 1fr); gap: 5px 12px; margin: 0; }
.lv-data__fields dt { color: var(--dq-label-tertiary); }
.lv-data__fields dd { margin: 0; min-width: 0; }
.lv-data__fields summary { color: var(--dq-label-secondary); cursor: pointer; }
.lv-data__fields details > :not(summary) { margin-top: 6px; }
</style>
