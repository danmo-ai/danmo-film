<template>
  <DqDialog v-model:open="open" :title="title" width="min(620px, 94vw)" variant="solid" destroy-on-close>
    <div class="cut-audio">
      <div class="cut-audio__bar">
        <input v-model="search" :placeholder="copy('搜索音频', 'Search audio')" :aria-label="copy('搜索音频', 'Search audio')" />
        <DqButton size="sm" :loading="loading" @click="input?.click()">{{ copy('上传音频', 'Upload audio') }}</DqButton>
        <input ref="input" type="file" accept="audio/*" hidden @change="upload" />
      </div>
      <p v-if="error" class="cut-audio__error">{{ error }}</p>
      <ul>
        <li v-for="asset in matches" :key="asset.id">
          <strong>{{ audioAssetName(asset) }}</strong>
          <audio :src="assetUrl(String(asset.id))" controls preload="none" />
          <DqButton size="sm" type="primary" @click="emit('pick', String(asset.id), audioAssetName(asset))">{{ copy('使用', 'Use') }}</DqButton>
        </li>
      </ul>
      <p v-if="!loading && !matches.length" class="cut-audio__empty">{{ copy('没有匹配的音频，上传一个本地文件。', 'No matching audio. Upload a local file.') }}</p>
    </div>
  </DqDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { api } from '@/utils/api';
import type { AssetRow } from '@/types';
import { assetUrl, useCopy } from './cutModel';
import { audioAssetName, listAudioAssets } from './audioAssets';

defineProps<{ title: string }>();
const open = defineModel<boolean>('open', { required: true });
const emit = defineEmits<{ (e: 'pick', assetId: string, name: string): void }>();
const copy = useCopy();
const assets = ref<AssetRow[]>([]);
const search = ref('');
const loading = ref(false);
const error = ref('');
const input = ref<HTMLInputElement | null>(null);

const matches = computed(() => {
  const needle = search.value.trim().toLowerCase();
  return assets.value.filter((asset) => `${audioAssetName(asset)} ${asset.id}`.toLowerCase().includes(needle));
});

async function load(): Promise<void> {
  loading.value = true;
  error.value = '';
  try {
    assets.value = await listAudioAssets();
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : String(cause);
  } finally {
    loading.value = false;
  }
}

async function upload(event: Event): Promise<void> {
  const target = event.target as HTMLInputElement;
  const file = target.files?.[0];
  if (!file) return;
  loading.value = true;
  try {
    await api.gen.uploadAsset(file, { title: file.name });
    await load();
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : String(cause);
    loading.value = false;
  } finally {
    target.value = '';
  }
}

watch(open, (value) => { if (value) void load(); });
</script>

<style scoped>
.cut-audio { display: grid; gap: 10px; font-size: var(--film-text-xs); }
.cut-audio__bar { display: flex; gap: 8px; }
.cut-audio__bar > input:first-child { flex: 1; min-width: 0; padding: 6px 8px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); background: var(--dq-bg-base); color: var(--dq-label-primary); }
.cut-audio ul { display: grid; gap: 6px; max-height: 50vh; margin: 0; padding: 0; overflow: auto; list-style: none; }
.cut-audio li { display: grid; grid-template-columns: minmax(0, 1fr) 240px auto; align-items: center; gap: 10px; padding: 8px 10px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); }
.cut-audio li strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.cut-audio audio { width: 100%; height: 32px; }
.cut-audio__error { margin: 0; color: var(--dq-danger); }
.cut-audio__empty { margin: 0; color: var(--dq-label-tertiary); }
</style>
