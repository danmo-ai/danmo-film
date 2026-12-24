<template>
  <section class="lv-data-view">
    <header>
      <span v-if="title" class="lv-data-view__title">
        <strong>{{ title }}</strong>
        <code v-if="path">{{ path }}</code>
      </span>
      <button type="button" :aria-pressed="showRaw" @click="showRaw = !showRaw">
        {{ showRaw ? copy('结构化显示', 'Structured') : copy('查看原文', 'View raw') }}
      </button>
    </header>
    <pre v-if="showRaw">{{ raw }}</pre>
    <slot v-else>
      <LongVideoDataNode :value="value" :names="names" />
    </slot>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import LongVideoDataNode from './LongVideoDataNode.vue';

const props = defineProps<{
  value: unknown;
  title?: string;
  path?: string;
  /** Original text, when the artifact is not JSON. */
  text?: string;
  names?: Map<string, string>;
}>();

const { locale } = useI18n();
const copy = (cn: string, en: string) => (locale.value.startsWith('zh') ? cn : en);
const showRaw = ref(false);
const raw = computed(() => props.text ?? JSON.stringify(props.value ?? null, null, 2));
</script>

<style scoped>
.lv-data-view { display: grid; gap: 8px; min-width: 0; font-size: var(--film-text-xs); line-height: 1.6; }
.lv-data-view header { display: flex; align-items: baseline; justify-content: flex-end; gap: 10px; }
.lv-data-view__title { display: flex; flex-wrap: wrap; gap: 8px; margin-right: auto; }
.lv-data-view__title code { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-data-view header button { flex: 0 0 auto; padding: 1px 8px; border: 1px solid var(--dq-border); border-radius: 999px; background: none; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); cursor: pointer; }
.lv-data-view pre { max-height: 420px; margin: 0; overflow: auto; padding: 10px 12px; border-radius: var(--film-radius-xs); background: var(--dq-fill-secondary); font-size: var(--film-text-2xs); line-height: 1.55; white-space: pre-wrap; word-break: break-word; }
</style>
