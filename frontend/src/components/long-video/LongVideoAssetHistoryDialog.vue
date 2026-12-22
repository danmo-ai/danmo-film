<template>
  <DqDialog
    v-model:open="modelOpen"
    :title="title || $tt('video.longVideoAssetHistoryTitle')"
    width="min(760px, 94vw)"
  >
    <p class="lv-asset-history__hint">{{ hint || $tt('video.longVideoAssetHistoryHint') }}</p>
    <div v-if="loading" class="lv-asset-history__status">{{ $tt('video.longVideoAssetHistoryLoading') }}</div>
    <div v-else-if="!rows.length" class="lv-asset-history__status">
      {{ $tt('video.longVideoAssetHistoryEmpty') }}
    </div>
    <div v-else class="lv-asset-history__grid">
      <button
        v-for="row in rows"
        :key="row.key"
        type="button"
        class="lv-asset-history__cell"
        :class="{ 'is-broken': broken[row.assetId] }"
        :disabled="broken[row.assetId]"
        @click="pick(row)"
      >
        <span class="lv-asset-history__thumb">
          <img :src="thumbUrl(row.assetId)" alt="" loading="lazy" @error="onThumbError(row.assetId)" />
        </span>
        <span class="lv-asset-history__label">{{ row.label }}</span>
        <span class="lv-asset-history__date">{{ formatDate(row.createdAt) }}</span>
      </button>
    </div>
  </DqDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { api } from '@/utils/api';
import { toast } from '@/utils/feedback';
import type { AssetHistoryPick, Job } from '@/types';
import { serverDate } from '@/utils/serverDate';

const props = withDefaults(
  defineProps<{
    open: boolean;
    /** Dialog title; defaults to the generic history title. */
    title?: string;
    hint?: string;
    /** Exact job target matches, e.g. { cast_character_id: 'chr_hero' }. */
    target: Record<string, string>;
    /** Phases this slot accepts, e.g. ['cast_identity']. */
    phases: string[];
    /** Assets already bound elsewhere in this slot; not offered again. */
    excludeAssetIds?: string[];
  }>(),
  {
    title: '',
    hint: '',
    excludeAssetIds: () => [],
  },
);

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void;
  (e: 'pick', payload: AssetHistoryPick): void;
}>();

const { t: $tt, locale } = useI18n();

const loading = ref(false);
const jobs = ref<Job[]>([]);
const broken = ref<Record<string, boolean>>({});

const modelOpen = computed({
  get: () => props.open,
  set: (value: boolean) => emit('update:open', value),
});

type HistoryRow = {
  key: string;
  assetId: string;
  jobId: string;
  phase: string;
  createdAt: string;
  target: Record<string, unknown>;
  label: string;
  prompt: string;
};

function assetIdsOf(job: Job): string[] {
  const result = (job.result ?? {}) as Record<string, unknown>;
  const raw = result.asset_ids ?? result.asset_id;
  const list = Array.isArray(raw) ? raw : raw != null ? [raw] : [];
  return list
    .map((value) => String(value ?? '').trim())
    .filter((value) => value.startsWith('fas_'));
}

function phaseLabel(phase: string): string {
  const key = {
    cast_identity: 'video.longVideoAssetHistoryPhaseCastIdentity',
    cast_wardrobe: 'video.longVideoAssetHistoryPhaseCastWardrobe',
    scene_ref: 'video.longVideoAssetHistoryPhaseSceneRef',
    prop_ref: 'video.longVideoAssetHistoryPhasePropRef',
  }[phase];
  return key ? $tt(key) : phase;
}

function angleLabel(angle: string): string {
  if (angle === 'sheet') return $tt('video.longVideoCastIdentityAngleSheet');
  const key = {
    front: 'video.longVideoCastIdentityAngleFront',
    three_quarter: 'video.longVideoCastIdentityAngleThreeQuarter',
    profile: 'video.longVideoCastIdentityAngleProfile',
    back: 'video.longVideoCastIdentityAngleBack',
    full_body: 'video.longVideoCastIdentityAngleFullBody',
  }[angle];
  return key ? $tt(key) : phaseLabel('cast_identity');
}

function rowLabel(job: Job): string {
  const phase = String(job.phase || '');
  if (phase === 'cast_identity') {
    const angle = String((job.target ?? {}).cast_identity_angle ?? '').trim();
    return angle ? angleLabel(angle) : phaseLabel(phase);
  }
  return phaseLabel(phase);
}

const rows = computed<HistoryRow[]>(() => {
  const exclude = new Set(props.excludeAssetIds.map((id) => id.trim()).filter(Boolean));
  const seen = new Set<string>();
  const out: HistoryRow[] = [];
  for (const job of jobs.value) {
    const phase = String(job.phase || '');
    if (!props.phases.includes(phase)) continue;
    for (const assetId of assetIdsOf(job)) {
      if (seen.has(assetId) || exclude.has(assetId)) continue;
      seen.add(assetId);
      out.push({
        key: `${job.id}:${assetId}`,
        assetId,
        jobId: job.id,
        phase,
        createdAt: job.finished_at || job.created_at,
        target: (job.target ?? {}) as Record<string, unknown>,
        label: rowLabel(job),
        prompt: String((job.request ?? {}).prompt ?? ''),
      });
    }
  }
  return out;
});

function thumbUrl(assetId: string): string {
  return `/api/assets/${encodeURIComponent(assetId)}/thumbnail`;
}

function onThumbError(assetId: string) {
  broken.value = { ...broken.value, [assetId]: true };
}

function formatDate(iso: string): string {
  if (!iso) return '';
  try {
    return serverDate(iso).toLocaleString(locale.value.startsWith('zh') ? 'zh-CN' : 'en-US', {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  } catch {
    return iso;
  }
}

function pick(row: HistoryRow) {
  emit('pick', {
    assetId: row.assetId,
    jobId: row.jobId,
    phase: row.phase,
    target: row.target,
    ...(row.prompt ? { prompt: row.prompt } : {}),
  });
  emit('update:open', false);
}

async function load() {
  loading.value = true;
  broken.value = {};
  try {
    const response = await api.jobs.list({
      kind: 'image',
      status: 'completed',
      target: props.target,
      limit: 200,
    });
    jobs.value = Array.isArray(response.jobs) ? response.jobs : [];
  } catch (error) {
    jobs.value = [];
    const msg = error instanceof Error ? error.message : String(error);
    toast.error($tt('studio.error', { msg }));
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.open,
  (open) => {
    if (open) void load();
  },
  { immediate: true },
);

watch(
  () => JSON.stringify([props.target, props.phases]),
  () => {
    if (props.open) void load();
  },
);
</script>

<style scoped>
.lv-asset-history__hint {
  margin: 0 0 12px;
  color: var(--dq-label-tertiary);
  font-size: var(--dq-font-size-caption);
  line-height: 1.5;
}

.lv-asset-history__status {
  padding: 28px 0;
  color: var(--dq-label-tertiary);
  font-size: var(--dq-font-size-caption);
  text-align: center;
}

.lv-asset-history__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(132px, 1fr));
  gap: 10px;
  max-height: 60vh;
  overflow-y: auto;
}

.lv-asset-history__cell {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 6px;
  border: 1px solid var(--line);
  border-radius: var(--film-radius-md);
  background: var(--panel);
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}

.lv-asset-history__cell:hover {
  border-color: var(--dq-accent);
}

.lv-asset-history__cell.is-broken {
  opacity: 0.45;
  cursor: not-allowed;
}

.lv-asset-history__thumb {
  display: block;
  aspect-ratio: 4 / 3;
  overflow: hidden;
  border-radius: calc(var(--film-radius-md) - 4px);
  background: var(--surface-2, var(--panel));
}

.lv-asset-history__thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-asset-history__label {
  font-size: var(--dq-font-size-caption);
  font-weight: 600;
  color: var(--dq-label-primary);
}

.lv-asset-history__date {
  font-size: var(--film-text-2xs, 11px);
  color: var(--dq-label-tertiary);
}
</style>
