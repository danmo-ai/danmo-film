<template>
  <LongVideoDataView :value="prompt" :text="prompt" :title="title">
    <div class="lv-prompt">
      <section v-for="(section, index) in sections" :key="index" :class="{ 'is-shot': section.title }">
        <h5 v-if="section.title">{{ section.title }}</h5>
        <p v-for="(row, line) in section.rows" :key="line" :class="{ 'is-labelled': row.label }">
          <span v-if="row.label">{{ row.label }}</span>
          <span>{{ row.text }}</span>
        </p>
      </section>
    </div>
  </LongVideoDataView>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { promptSections } from '@/utils/promptSections';
import LongVideoDataView from './LongVideoDataView.vue';

const props = defineProps<{ prompt: string; title?: string }>();
const sections = computed(() => promptSections(props.prompt));
</script>

<style scoped>
.lv-prompt { display: grid; gap: 8px; }
.lv-prompt section.is-shot { padding: 8px 10px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); }
.lv-prompt h5 { margin: 0 0 6px; font-size: var(--film-text-xs); }
.lv-prompt p { margin: 0 0 3px; word-break: break-word; }
.lv-prompt p.is-labelled { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 10px; }
.lv-prompt p.is-labelled span:first-child { color: var(--dq-label-tertiary); }
</style>
