<template>
  <DqDialog
    v-model:open="open"
    :title="copy('产物详情', 'Artifact details')"
    width="min(1040px, 94vw)"
    variant="solid"
    class="lv-artifacts-dialog"
  >
    <div class="lv-artifacts">
      <header class="lv-artifacts__intro">
        <div>
          <p>{{ copy('当前解析产物与制作依据。', 'Current artifacts and production evidence.') }}</p>
        </div>
        <span v-if="inventory">{{ copy('有效记录', 'Active records') }} · {{ inventory.total }}</span>
      </header>
      <DqAlert v-if="error" type="error" :closable="false" :title="error">
        <DqButton size="sm" @click="loadInventory">{{ copy('重试', 'Retry') }}</DqButton>
      </DqAlert>
      <nav class="lv-artifacts__filters" :aria-label="copy('按业务页面筛选', 'Filter by workspace')">
        <button v-for="filter in filters" :key="filter.id" type="button" :aria-pressed="workspace === filter.id" :class="{ 'is-active': workspace === filter.id }" @click="selectWorkspace(filter.id)">
          {{ filter.label }} <span>{{ countFor(filter.id) }}</span>
        </button>
      </nav>
      <div class="lv-artifacts__layout" aria-live="polite">
        <aside class="lv-artifacts__list" :aria-label="copy('当前产物列表', 'Artifact list')">
          <p v-if="loading" class="lv-artifacts__empty">{{ $tt('common.loading') }}</p>
          <div v-else-if="!visibleItems.length" class="lv-artifacts__empty">
            <strong>{{ copy('当前分类暂无产物记录', 'No artifact records in this workspace') }}</strong>
            <p>{{ copy('内容请在对应业务页面创建；保存后才会出现在这里。', 'Create content in its workspace. Saved artifacts appear here.') }}</p>
          </div>
          <button v-for="item in visibleItems" :key="item.key" type="button" class="lv-artifact-row" :class="{ 'is-active': selected?.key === item.key }" @click="selectItem(item)">
            <span class="lv-artifact-row__body">
              <strong :title="item.title">{{ item.title }}</strong>
              <small>{{ workspaceLabel(activeWorkspace) }} · {{ formatDate(item.updatedAt) }}</small>
            </span>
            <span class="lv-artifact-row__arrow" aria-hidden="true">›</span>
          </button>
        </aside>
        <article v-if="selected" class="lv-artifacts__detail">
          <header class="lv-artifacts__detail-head">
            <div class="lv-artifacts__detail-heading">
              <span class="lv-artifacts__eyebrow">{{ copy('当前产物', 'Current artifact') }}</span>
              <h2>{{ selected.title }}</h2>
              <p>{{ workspaceLabel(activeWorkspace) }} · {{ selected.kind }}</p>
            </div>
            <span class="lv-artifacts__status" :data-tone="selected.statusTone">{{ artifactStatusLabel(selected.status, uiLocale) }}</span>
          </header>
          <dl class="lv-artifacts__summary">
            <div><dt>{{ copy('最近更新', 'Updated') }}</dt><dd>{{ formatDate(selected.updatedAt) }}</dd></div>
          </dl>
          <div class="lv-artifacts__detail-actions">
            <DqButton size="sm" @click="openWorkspace">{{ selected.shotId ? copy('打开关联分镜', 'Open related shot') : copy('前往对应页面', 'Open workspace') }} ↗</DqButton>
            <span>{{ copy('此面板只读，不提供第二套编辑入口。', 'Read-only record. Editing stays in the workspace.') }}</span>
          </div>
          <section class="lv-artifacts__content" :aria-label="copy('产物摘要', 'Artifact summary')">
            <div v-if="envelopeLoading" class="lv-artifacts__empty">{{ $tt('common.loading') }}</div>
            <template v-else-if="envelope">
              <div v-if="bodyText" class="lv-artifacts__document"><pre>{{ bodyText }}</pre></div>
              <dl v-if="bodyFields.length" class="lv-artifacts__fields">
                <div v-for="field in bodyFields" :key="field.key"><dt>{{ field.key }}</dt><dd>{{ field.value }}</dd></div>
              </dl>
              <div v-if="!bodyText && !bodyFields.length" class="lv-artifacts__empty">
                <strong>{{ copy('此产物没有可读摘要', 'No readable summary for this artifact') }}</strong>
                <p>{{ copy('前往对应页面查看业务内容；原始数据可在下方技术详情中检查。', 'View content in its workspace, or inspect raw data in technical details below.') }}</p>
              </div>
            </template>
            <p v-else class="lv-artifacts__empty">{{ copy('无法展开此产物的摘要；元数据与关联信息仍可查看。', 'The artifact summary cannot be expanded. Metadata and links remain available.') }}</p>
          </section>
          <details class="lv-artifacts__technical">
            <summary>{{ copy('技术与关联详情', 'Technical & link details') }}</summary>
            <div class="lv-artifacts__technical-body">
              <dl class="lv-artifacts__metadata">
                <div><dt>artifact_id</dt><dd>{{ selected.artifactId || '—' }}</dd></div>
                <div><dt>kind</dt><dd>{{ selected.kind || '—' }}</dd></div>
              </dl>
              <section v-if="selected.approvals.length" class="lv-artifacts__approvals">
                <h3>{{ copy('审批记录', 'Approval records') }}</h3>
                <div v-for="approval in selected.approvals" :key="approval.id" class="lv-artifacts__approval"><strong>{{ approval.decision || 'approved' }}</strong><span>{{ approval.approved_by || '—' }} · {{ approval.kind || 'review' }}</span><small v-if="approval.note">{{ approval.note }}</small></div>
              </section>
              <template v-if="envelope">
                <dl class="lv-artifacts__lineage"><div><dt>{{ copy('生成方式', 'Producer') }}</dt><dd>{{ [envelope.producer?.model, envelope.producer?.run_id].filter(Boolean).join(' · ') || '—' }}</dd></div><div><dt>{{ copy('创建时间', 'Created') }}</dt><dd>{{ formatDate(envelope.created_at) }}</dd></div></dl>
                <div v-for="group in lineage" :key="group.label" class="lv-artifacts__refs"><strong>{{ group.label }}</strong><button v-for="ref in group.refs" :key="`${ref.kind}:${ref.artifact_id}`" type="button" @click="loadRef(ref)">{{ ref.artifact_id }} <small>{{ ref.kind }}</small></button></div>
                <details class="lv-artifacts__json"><summary>{{ copy('原始 JSON', 'Raw JSON') }}</summary><pre>{{ JSON.stringify(envelope.body ?? null, null, 2) }}</pre></details>
              </template>
            </div>
          </details>
        </article>
        <div v-else class="lv-artifacts__empty lv-artifacts__empty--detail">{{ copy('选择一条产物记录，查看摘要与制作依据。', 'Select an artifact record to inspect its summary and production evidence.') }}</div>
      </div>
    </div>
  </DqDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { api } from '@/utils/api';
import type { ArtifactRef, LongVideoEditorTab } from '@/types';
import {
  artifactStatusLabel,
  buildArtifactInventoryProjection,
  type ArtifactInventoryProjectionItem,
  type ArtifactWorkspace,
} from '@/utils/longVideoArtifacts';
import { serverDate } from '@/utils/serverDate';

interface ArtifactEnvelope {
  kind?: string; artifact_id?: string;
  created_at?: string; body?: unknown; parents?: ArtifactRef[]; source_refs?: ArtifactRef[];
  producer?: { model?: string; run_id?: string };
}
const props = defineProps<{ episodeId: string; initialWorkspace?: ArtifactWorkspace | 'all'; initialArtifactId?: string }>();
const open = defineModel<boolean>('open', { required: true });
const emit = defineEmits<{
  (e: 'open-shot', shotId: string): void;
  (e: 'open-workspace', workspace: LongVideoEditorTab): void;
}>();
const { t: $tt, locale } = useI18n();
const uiLocale = computed(() => locale.value.startsWith('zh') ? 'zh' : 'en');
const copy = (zh: string, en: string) => uiLocale.value === 'zh' ? zh : en;
const loading = ref(false);
const envelopeLoading = ref(false);
const error = ref('');
const inventory = ref<ReturnType<typeof buildArtifactInventoryProjection> | null>(null);
const selected = ref<ArtifactInventoryProjectionItem | null>(null);
const envelope = ref<ArtifactEnvelope | null>(null);
const workspace = ref<ArtifactWorkspace | 'all'>('all');
const filters = computed(() => [
  { id: 'all' as const, label: copy('全部', 'All') },
  { id: 'script' as const, label: copy('剧本与故事', 'Script & story') },
  { id: 'cast' as const, label: copy('角色', 'Cast') },
  { id: 'scenes' as const, label: copy('场景', 'Scenes') },
  { id: 'storyboard' as const, label: copy('分镜与媒体', 'Storyboard & media') },
  { id: 'delivery' as const, label: copy('成片', 'Final cut') },
]);
const visibleItems = computed(() => {
  if (workspace.value === 'all') return inventory.value?.items ?? [];
  return [...(inventory.value?.byWorkspace[workspace.value] ?? []), ...(workspace.value === 'script' ? inventory.value?.unassigned ?? [] : [])];
});
function countFor(id: ArtifactWorkspace | 'all'): number {
  return id === 'all' ? inventory.value?.total ?? 0 : id === 'script' ? visibleItemsForScript() : inventory.value?.byWorkspace[id].length ?? 0;
}
function visibleItemsForScript(): number { return (inventory.value?.byWorkspace.script.length ?? 0) + (inventory.value?.unassigned.length ?? 0); }
const activeWorkspace = computed(() => {
  if (!selected.value) return undefined;
  if (workspace.value !== 'all' && selected.value.workspaces.includes(workspace.value)) return workspace.value;
  return selected.value.workspaces[0];
});
function workspaceLabel(value?: ArtifactWorkspace): string {
  const labels: Record<ArtifactWorkspace, string> = {
    script: copy('剧本与故事', 'Script & story'), cast: copy('角色', 'Cast'), scenes: copy('场景', 'Scenes'),
    storyboard: copy('分镜与媒体', 'Storyboard & media'), delivery: copy('成片', 'Final cut'),
  };
  return value ? labels[value] : copy('其他制作记录', 'Other production record');
}
function formatDate(value?: string): string {
  if (!value) return '—';
  const date = serverDate(value);
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat(uiLocale.value === 'zh' ? 'zh-CN' : 'en-US', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }).format(date);
}
function openWorkspace(): void {
  if (!selected.value) return;
  if (selected.value.shotId) { emit('open-shot', selected.value.shotId); return; }
  const target = workspace.value !== 'all' && selected.value.workspaces.includes(workspace.value)
    ? workspace.value
    : selected.value.workspaces[0] ?? 'script';
  emit('open-workspace', target);
}
function selectWorkspace(value: ArtifactWorkspace | 'all'): void {
  workspace.value = value;
  const item = visibleItems.value[0];
  if (item) selectItem(item);
  else { selected.value = null; envelope.value = null; }
}
async function loadInventory(): Promise<void> {
  if (!props.episodeId) return;
  loading.value = true; error.value = '';
  try { inventory.value = buildArtifactInventoryProjection(await api.production.artifactInventory(props.episodeId)); }
  catch (cause) { inventory.value = null; error.value = cause instanceof Error ? cause.message : String(cause); }
  finally { loading.value = false; }
}
let envelopeRequest = 0;
async function loadRef(ref: ArtifactRef | Record<string, unknown>): Promise<void> {
  const request = ++envelopeRequest;
  const valid = ref as ArtifactRef;
  if (!valid.kind || !valid.artifact_id) { envelope.value = null; return; }
  envelopeLoading.value = true;
  error.value = '';
  try {
    const result = await api.production.loadArtifact(valid) as ArtifactEnvelope;
    if (request !== envelopeRequest) return;
    envelope.value = result;
  } catch (cause) {
    if (request !== envelopeRequest) return;
    envelope.value = null; error.value = cause instanceof Error ? cause.message : String(cause);
  } finally {
    if (request === envelopeRequest) envelopeLoading.value = false;
  }
}
function selectItem(item: ArtifactInventoryProjectionItem): void {
  if (selected.value?.key === item.key && envelope.value) return;
  selected.value = item;
  envelope.value = null;
  if (item.ref) void loadRef(item.ref);
}
const bodyText = computed(() => {
  const body = envelope.value?.body;
  if (!body || typeof body !== 'object') return typeof body === 'string' ? body : '';
  const record = body as Record<string, unknown>;
  const key = ['text', 'script', 'script_markdown', 'synopsis', 'note'].find((name) => typeof record[name] === 'string');
  return key ? String(record[key]) : '';
});
const bodyFields = computed(() => Object.entries((envelope.value?.body ?? {}) as Record<string, unknown>)
  .filter(([key, value]) => !['text', 'script', 'script_markdown'].includes(key) && ['string', 'number', 'boolean'].includes(typeof value))
  .slice(0, 8).map(([key, value]) => ({ key, value: String(value) })));
const lineage = computed(() => [
  { label: copy('上游引用', 'Parent artifacts'), refs: envelope.value?.parents ?? [] },
  { label: copy('来源引用', 'Source references'), refs: envelope.value?.source_refs ?? [] },
].filter((group) => group.refs.length));
watch(open, async (visible) => {
  if (!visible) { envelopeRequest += 1; return; }
  workspace.value = props.initialWorkspace ?? 'all';
  selected.value = null; envelope.value = null; error.value = '';
  await loadInventory();
  const requested = props.initialArtifactId;
  const target = requested
    ? (inventory.value?.items.find((item) => item.shotId === requested || item.artifactId === requested || item.id === requested) ?? null)
    : null;
  const fallback = target || visibleItems.value[0];
  if (fallback) selectItem(fallback);
});
watch(() => props.episodeId, () => { inventory.value = null; selected.value = null; envelope.value = null; });
</script>

<style scoped>
.lv-artifacts { display: flex; flex-direction: column; gap: 16px; height: min(680px, calc(90vh - 116px)); min-height: 440px; color: var(--dq-label-primary); }
.lv-artifacts__intro { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.lv-artifacts__intro p { margin: 0; color: var(--dq-label-secondary); font-size: var(--film-text-sm); line-height: 1.6; }
.lv-artifacts__intro > span { flex: 0 0 auto; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.lv-artifacts__filters { display: flex; gap: 3px; padding: 4px; overflow-x: auto; border: 1px solid var(--dq-border-subtle); border-radius: var(--film-radius-sm); background: var(--dq-surface-inset); }
.lv-artifacts__filters button { display: inline-flex; align-items: center; justify-content: center; gap: 7px; min-height: 34px; padding: 6px 12px; border: 0; border-radius: var(--film-radius-xs); background: transparent; color: var(--dq-label-secondary); white-space: nowrap; cursor: pointer; }
.lv-artifacts__filters button:hover { color: var(--dq-label-primary); background: var(--dq-fill-control-hover); }
.lv-artifacts__filters button.is-active { background: var(--dq-bg-elevated); color: var(--dq-accent); box-shadow: var(--dq-shadow-sm); font-weight: 600; }
.lv-artifacts__filters button span { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; }
.lv-artifacts__filters button.is-active span { color: var(--dq-accent); }
.lv-artifacts__layout { display: grid; grid-template-columns: minmax(240px, 32%) minmax(0, 1fr); flex: 1; min-height: 0; overflow: hidden; border: 1px solid var(--dq-border-subtle); border-radius: var(--film-radius-md); }
.lv-artifacts__list { display: flex; flex-direction: column; gap: 2px; min-height: 0; padding: 10px; overflow-y: auto; border-right: 1px solid var(--dq-border-subtle); background: var(--dq-surface-inset); }
.lv-artifact-row { display: flex; align-items: center; gap: 8px; width: 100%; padding: 12px 10px; border: 1px solid transparent; border-radius: var(--film-radius-sm); background: transparent; color: inherit; text-align: left; cursor: pointer; }
.lv-artifact-row:hover { background: var(--dq-fill-control-hover); }
.lv-artifact-row.is-active { border-color: var(--dq-border-subtle); background: var(--dq-surface-elevated); box-shadow: var(--dq-shadow-sm); }
.lv-artifact-row__body { display: grid; gap: 5px; flex: 1; min-width: 0; }
.lv-artifact-row__body strong, .lv-artifact-row__body small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lv-artifact-row__body strong { font-size: var(--film-text-sm); font-weight: 550; }
.lv-artifact-row__body small { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-artifact-row.is-active .lv-artifact-row__body strong { color: var(--dq-accent); }
.lv-artifact-row__version { flex: 0 0 auto; color: var(--dq-label-tertiary); font: var(--film-text-2xs) var(--dq-font-family-mono, monospace); }
.lv-artifact-row__arrow { color: var(--dq-label-tertiary); font-size: var(--film-text-lg); }
.lv-artifacts__detail { display: flex; flex-direction: column; min-width: 0; overflow-y: auto; padding: 24px; background: var(--dq-bg-base); }
.lv-artifacts__detail-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; }
.lv-artifacts__detail-heading { min-width: 0; }
.lv-artifacts__eyebrow { color: var(--dq-accent); font-size: var(--film-text-2xs); font-weight: 600; }
.lv-artifacts__detail-heading h2 { margin: 6px 0; font-size: var(--film-text-lg); font-weight: 600; line-height: 1.45; overflow-wrap: anywhere; }
.lv-artifacts__detail-heading p { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); overflow-wrap: anywhere; }
.lv-artifacts__status { flex: 0 0 auto; padding: 3px 8px; border-radius: var(--film-radius-xs); background: var(--dq-fill-muted-control); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.lv-artifacts__status[data-tone='success'], .lv-artifacts__status[data-tone='active'] { background: var(--dq-accent-tint); color: var(--dq-accent); }
.lv-artifacts__status[data-tone='warning'], .lv-artifacts__status[data-tone='review'] { background: var(--dq-warning-surface, var(--dq-fill-muted-control)); color: var(--dq-warning); }
.lv-artifacts__summary { display: grid; grid-template-columns: .7fr .7fr 1.6fr; gap: 16px; margin: 20px 0 0; padding: 14px 0; border-top: 1px solid var(--dq-border-subtle); border-bottom: 1px solid var(--dq-border-subtle); }
.lv-artifacts__summary dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-artifacts__summary dd { margin: 4px 0 0; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-artifacts__detail-actions { display: flex; align-items: center; gap: 12px; margin: 16px 0; }
.lv-artifacts__detail-actions > span { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.5; }
.lv-artifacts__content { flex: 1; min-height: 120px; }
.lv-artifacts__empty { margin: 0; padding: 28px 18px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); line-height: 1.7; text-align: center; }
.lv-artifacts__empty strong { color: var(--dq-label-primary); font-size: var(--film-text-sm); font-weight: 550; }
.lv-artifacts__empty p { margin: 6px 0 0; }
.lv-artifacts__empty--detail { display: grid; place-content: center; }
.lv-artifacts__document { max-height: 260px; overflow: auto; }
.lv-artifacts__document pre { margin: 0; color: var(--dq-label-primary); font: var(--film-text-sm)/1.85 var(--dq-font-sans); white-space: pre-wrap; overflow-wrap: anywhere; }
.lv-artifacts__fields, .lv-artifacts__lineage { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; margin: 0; }
.lv-artifacts__fields dt, .lv-artifacts__lineage dt, .lv-artifacts__metadata dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-artifacts__fields dd, .lv-artifacts__lineage dd, .lv-artifacts__metadata dd { margin: 4px 0 0; color: var(--dq-label-secondary); font-size: var(--film-text-xs); overflow-wrap: anywhere; }
.lv-artifacts__technical { flex: 0 0 auto; margin-top: 16px; border-top: 1px solid var(--dq-border-subtle); }
.lv-artifacts__technical > summary { display: flex; align-items: center; gap: 10px; padding: 14px 0 0; color: var(--dq-label-secondary); font-size: var(--film-text-xs); font-weight: 550; cursor: pointer; list-style: none; }
.lv-artifacts__technical > summary::before { content: '›'; color: var(--dq-label-tertiary); font-size: var(--film-text-lg); transition: transform .15s; }
.lv-artifacts__technical[open] > summary::before { transform: rotate(90deg); }
.lv-artifacts__technical > summary small { margin-left: auto; color: var(--dq-label-tertiary); font: var(--film-text-2xs) var(--dq-font-family-mono, monospace); }
.lv-artifacts__technical-body { display: grid; gap: 20px; padding: 18px 0 0; }
.lv-artifacts__metadata { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; margin: 0; }
.lv-artifacts__metadata dd { font: var(--film-text-2xs)/1.6 var(--dq-font-family-mono, monospace); }
.lv-artifacts__metadata-hash { grid-column: 1 / -1; }
.lv-artifacts__approvals h3 { margin: 0 0 8px; font-size: var(--film-text-xs); }
.lv-artifacts__approval { display: grid; gap: 5px; padding: 8px 0; font-size: var(--film-text-xs); }
.lv-artifacts__approval span, .lv-artifacts__approval small { color: var(--dq-label-secondary); }
.lv-artifacts__refs { display: grid; gap: 6px; font-size: var(--film-text-xs); }
.lv-artifacts__refs button { padding: 10px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-sm); background: var(--dq-surface-inset); color: var(--dq-accent); text-align: left; overflow-wrap: anywhere; cursor: pointer; }
.lv-artifacts__refs small { display: block; margin-top: 4px; color: var(--dq-label-tertiary); }
.lv-artifacts__json summary { color: var(--dq-label-secondary); font-size: var(--film-text-xs); cursor: pointer; }
.lv-artifacts__json pre { max-height: 300px; margin: 12px 0 0; padding: 12px; overflow: auto; border-radius: var(--film-radius-sm); background: var(--dq-surface-inset); color: var(--dq-label-secondary); font: var(--film-text-2xs)/1.6 var(--dq-font-family-mono, monospace); white-space: pre-wrap; overflow-wrap: anywhere; }
@media (max-width: 700px) {
  .lv-artifacts { height: calc(90vh - 110px); min-height: 0; gap: 12px; }
  .lv-artifacts__intro > span { display: none; }
  .lv-artifacts__layout { grid-template-columns: 1fr; grid-template-rows: minmax(100px, 32%) minmax(0, 1fr); }
  .lv-artifacts__list { border-right: 0; border-bottom: 1px solid var(--dq-border); }
  .lv-artifacts__detail { padding: 16px; }
  .lv-artifacts__detail-actions { align-items: flex-start; flex-direction: column; gap: 8px; }
  .lv-artifacts__summary { gap: 10px; }
}
</style>
