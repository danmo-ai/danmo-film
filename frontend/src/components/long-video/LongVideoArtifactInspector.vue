<template>
  <section class="lv-artifact-inspector" :aria-label="title || $tt('video.longVideoArtifactsViewerTitle')">
    <header class="lv-artifact-inspector__header">
      <button
        v-if="collapsible"
        type="button"
        class="lv-artifact-inspector__toggle"
        :aria-expanded="expanded"
        :aria-controls="bodyId"
        @click="expanded = !expanded"
      >
        <span class="lv-artifact-inspector__chevron" :class="{ 'is-open': expanded }" aria-hidden="true">›</span>
        <span class="lv-artifact-inspector__title">
          <strong>{{ title || $tt('video.longVideoArtifactsViewerTitle') }}</strong>
          <small v-if="resolvedArtifactId">{{ resolvedArtifactId }}</small>
        </span>
      </button>
      <div v-else class="lv-artifact-inspector__title">
        <strong>{{ title || $tt('video.longVideoArtifactsViewerTitle') }}</strong>
        <small v-if="resolvedArtifactId">{{ resolvedArtifactId }}</small>
      </div>
      <span class="lv-artifact-inspector__status" :class="`is-${statusTone}`">
        {{ artifactStatusLabel(resolvedStatus, uiLocale) }}
      </span>
    </header>

    <dl class="lv-artifact-inspector__metadata">
      <div><dt>kind</dt><dd>{{ resolvedKind || missing }}</dd></div>
      <div><dt>{{ $tt('video.longVideoArtifactsVersion') }}</dt><dd>{{ resolvedVersion || missing }}</dd></div>
      <div class="lv-artifact-inspector__metadata-hash"><dt>{{ $tt('video.longVideoArtifactsHash') }}</dt><dd :title="resolvedHash || undefined">{{ resolvedHash || missing }}</dd></div>
      <div><dt>{{ $tt('video.longVideoArtifactsStatus') }}</dt><dd>{{ resolvedStatus || missing }}</dd></div>
      <div v-if="resolvedRevision != null"><dt>revision</dt><dd>{{ resolvedRevision }}</dd></div>
      <div v-if="resolvedUpdatedAt"><dt>updated_at</dt><dd>{{ resolvedUpdatedAt }}</dd></div>
    </dl>

    <div v-show="expanded" :id="bodyId" class="lv-artifact-inspector__body">
      <section v-if="$slots.summary" class="lv-artifact-inspector__summary">
        <slot name="summary" :artifact="artifact" :status="resolvedStatus" />
      </section>

      <details class="lv-artifact-inspector__section" :open="jsonOpen">
        <summary><span>{{ $tt('video.longVideoArtifactsRawJson') }}</span><small>JSON</small></summary>
        <div class="lv-artifact-inspector__section-body">
          <slot name="details" :artifact="artifact" :data="resolvedData" :json="jsonText">
            <pre v-if="jsonText" class="lv-artifact-inspector__json"><code>{{ jsonText }}</code></pre>
            <p v-else class="lv-artifact-inspector__empty">{{ copy('未提供产物 JSON。元数据不会用来伪造详情。', 'No artifact JSON was provided. Metadata is not used to fabricate details.') }}</p>
          </slot>
        </div>
      </details>

      <details v-if="$slots.review" class="lv-artifact-inspector__section">
        <summary><span>{{ copy('审校与决策', 'Review & decisions') }}</span><small>review</small></summary>
        <div class="lv-artifact-inspector__section-body"><slot name="review" :artifact="artifact" :status="resolvedStatus" /></div>
      </details>

      <details v-if="$slots.execution" class="lv-artifact-inspector__section">
        <summary><span>{{ copy('执行信息', 'Execution') }}</span><small>execution</small></summary>
        <div class="lv-artifact-inspector__section-body"><slot name="execution" :artifact="artifact" :status="resolvedStatus" /></div>
      </details>

      <details v-if="$slots.lineage" class="lv-artifact-inspector__section">
        <summary><span>{{ copy('来源与血缘', 'Lineage') }}</span><small>lineage</small></summary>
        <div class="lv-artifact-inspector__section-body"><slot name="lineage" :artifact="artifact" :status="resolvedStatus" /></div>
      </details>

      <slot :artifact="artifact" :status="resolvedStatus" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, getCurrentInstance, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import {
  artifactStatusLabel,
  artifactStatusTone,
  formatArtifactJson,
  type ArtifactInspectorModel,
} from '@/utils/longVideoArtifacts';

const props = withDefaults(defineProps<{
  artifact?: ArtifactInspectorModel | null;
  title?: string;
  kind?: string;
  artifactId?: string;
  version?: string;
  hash?: string;
  status?: string;
  revision?: number | null;
  updatedAt?: string;
  data?: unknown;
  collapsible?: boolean;
  defaultOpen?: boolean;
  jsonOpen?: boolean;
}>(), {
  artifact: null,
  title: '',
  kind: '',
  artifactId: '',
  version: '',
  hash: '',
  status: '',
  revision: null,
  updatedAt: '',
  collapsible: true,
  defaultOpen: true,
  jsonOpen: false,
});

const { t: $tt, locale } = useI18n();
const uiLocale = computed(() => (locale.value.startsWith('zh') ? 'zh' : 'en'));
const copy = (zh: string, en: string) => (uiLocale.value === 'zh' ? zh : en);
const missing = computed(() => copy('未记录', 'Not recorded'));
const expanded = ref(props.defaultOpen);
const bodyId = `lv-artifact-inspector-body-${getCurrentInstance()?.uid ?? 'root'}`;

watch(() => props.defaultOpen, (open) => { expanded.value = open; });

function clean(value: unknown): string {
  return typeof value === 'string' ? value.trim() : '';
}
function refValue(key: string): string {
  return clean(props.artifact?.ref?.[key]);
}

const resolvedKind = computed(() => clean(props.kind) || clean(props.artifact?.kind) || refValue('kind'));
const resolvedArtifactId = computed(() => clean(props.artifactId) || clean(props.artifact?.artifactId) || refValue('artifact_id') || clean(props.artifact?.id));
const resolvedVersion = computed(() => clean(props.version) || clean(props.artifact?.version) || refValue('version'));
const resolvedHash = computed(() => clean(props.hash) || clean(props.artifact?.hash) || refValue('hash'));
const resolvedStatus = computed(() => clean(props.status) || clean(props.artifact?.status));
const resolvedRevision = computed(() => props.revision ?? props.artifact?.revision ?? null);
const resolvedUpdatedAt = computed(() => clean(props.updatedAt) || clean(props.artifact?.updatedAt));
const statusTone = computed(() => artifactStatusTone(resolvedStatus.value));
const resolvedData = computed(() => props.data !== undefined ? props.data : props.artifact?.data !== undefined ? props.artifact.data : props.artifact ?? undefined);
const jsonText = computed(() => formatArtifactJson(resolvedData.value));
</script>

<style scoped>
.lv-artifact-inspector { min-width: 0; overflow: hidden; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px); background: var(--panel); color: var(--ink); font-family: var(--dq-font-sans); }
.lv-artifact-inspector *, .lv-artifact-inspector *::before, .lv-artifact-inspector *::after { box-sizing: border-box; }
.lv-artifact-inspector__header { display: flex; align-items: center; gap: 12px; min-width: 0; padding: 14px 16px; }
.lv-artifact-inspector__toggle { display: flex; align-items: center; gap: 10px; flex: 1; min-width: 0; padding: 0; border: 0; background: transparent; color: inherit; text-align: left; cursor: pointer; }
.lv-artifact-inspector__chevron { display: inline-grid; place-items: center; flex: 0 0 auto; width: 20px; height: 20px; border-radius: 5px; background: var(--dq-fill-muted-control); color: var(--dq-label-secondary); font-size: 20px; line-height: 1; transform: rotate(0deg); transition: transform 0.16s ease; }
.lv-artifact-inspector__chevron.is-open { transform: rotate(90deg); }
.lv-artifact-inspector__title { display: flex; flex: 1; flex-direction: column; gap: 2px; min-width: 0; }
.lv-artifact-inspector__title strong { overflow: hidden; color: var(--dq-label-primary); font-size: var(--dq-font-size-body); font-weight: 650; text-overflow: ellipsis; white-space: nowrap; }
.lv-artifact-inspector__title small { overflow: hidden; color: var(--dq-label-tertiary); font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); font-size: 10px; text-overflow: ellipsis; white-space: nowrap; }
.lv-artifact-inspector__status { flex: 0 0 auto; padding: 3px 9px; border-radius: 999px; background: var(--dq-fill-muted-control); color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
.lv-artifact-inspector__status.is-active { background: var(--dq-accent-tint-strong); color: var(--accent); }
.lv-artifact-inspector__status.is-review { background: color-mix(in srgb, var(--dq-warning) 12%, transparent); color: var(--dq-warning); }
.lv-artifact-inspector__status.is-success { background: var(--dq-success-surface); color: var(--dq-success); }
.lv-artifact-inspector__status.is-warning { background: color-mix(in srgb, var(--dq-warning) 14%, transparent); color: var(--dq-warning); }
.lv-artifact-inspector__status.is-danger { background: color-mix(in srgb, var(--dq-danger) 10%, transparent); color: var(--dq-danger); }
.lv-artifact-inspector__status.is-stale { background: var(--dq-fill-muted-control); color: var(--dq-label-tertiary); text-decoration: line-through; }
.lv-artifact-inspector__metadata { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); margin: 0; padding: 0 16px 14px; gap: 10px 16px; }
.lv-artifact-inspector__metadata div { min-width: 0; }
.lv-artifact-inspector__metadata dt { margin-bottom: 3px; color: var(--dq-label-tertiary); font-size: 10px; }
.lv-artifact-inspector__metadata dd { margin: 0; overflow: hidden; color: var(--dq-label-secondary); font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); font-size: 11px; text-overflow: ellipsis; white-space: nowrap; }
.lv-artifact-inspector__body { border-top: 1px solid var(--line); }
.lv-artifact-inspector__summary { padding: 16px; border-bottom: 1px solid var(--line); }
.lv-artifact-inspector__section { border-bottom: 1px solid var(--line); }
.lv-artifact-inspector__section:last-child { border-bottom: 0; }
.lv-artifact-inspector__section > summary { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 12px 16px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); font-weight: 600; cursor: pointer; list-style: none; }
.lv-artifact-inspector__section > summary::-webkit-details-marker { display: none; }
.lv-artifact-inspector__section > summary::before { content: '›'; display: inline-block; margin-right: 2px; color: var(--dq-label-tertiary); font-size: 16px; transition: transform 0.15s; }
.lv-artifact-inspector__section[open] > summary::before { transform: rotate(90deg); }
.lv-artifact-inspector__section > summary > span { flex: 1; }
.lv-artifact-inspector__section > summary small { color: var(--dq-label-tertiary); font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); font-size: 10px; font-weight: 400; }
.lv-artifact-inspector__section > summary:hover { background: var(--dq-fill-control-hover); }
.lv-artifact-inspector__section-body { min-width: 0; padding: 0 16px 16px; }
.lv-artifact-inspector__json { max-height: 52vh; margin: 0; padding: 14px; overflow: auto; border: 1px solid var(--line); border-radius: 9px; background: var(--film-inset); color: var(--dq-label-primary); font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); font-size: 11px; line-height: 1.55; tab-size: 2; white-space: pre-wrap; overflow-wrap: anywhere; }
.lv-artifact-inspector__empty { margin: 0; padding: 16px; border: 1px dashed var(--line); border-radius: 9px; color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); line-height: 1.5; text-align: center; }
.lv-artifact-inspector__toggle:focus-visible, .lv-artifact-inspector__section > summary:focus-visible { outline: 2px solid color-mix(in srgb, var(--accent) 55%, transparent); outline-offset: -2px; border-radius: 6px; }
@media (max-width: 700px) {
  .lv-artifact-inspector__metadata { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .lv-artifact-inspector__metadata-hash { grid-column: auto; }
}
</style>
