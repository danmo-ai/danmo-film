<template>
  <div class="settings-panel">
    <header class="settings-panel__head">
      <div>
        <h2>{{ $tt('settings.modelsTitle') }}</h2>
        <p>{{ $tt('settings.modelsLead') }}</p>
      </div>
      <div class="settings-head-actions">
        <DqButton size="sm" @click="openCatalog">{{ $tt('settings.llmAddProvider') }}</DqButton>
        <DqButton size="sm" @click="addCustom">{{ $tt('settings.modelsAddCustom') }}</DqButton>
        <DqButton type="primary" size="sm" :loading="saving" @click="save">{{ $tt('settings.saveProviders') }}</DqButton>
      </div>
    </header>

    <p v-if="error" class="settings-panel__error">{{ error }}</p>
    <p v-if="saved" class="settings-panel__ok">{{ saved }}</p>

    <DqPrefPane class="settings-grouped-form settings-pref-pane-form">
      <DqPrefRow :label="$tt('settings.llmDefaultModel')">
        <DqSelect size="sm" :model-value="defaults.chat" @update:model-value="(v: unknown) => (defaults.chat = String(v ?? ''))">
          <DqOption v-for="opt in defaultOptions('chat')" :key="opt.value" :value="opt.value" :label="opt.label" />
        </DqSelect>
      </DqPrefRow>
      <DqPrefRow
        v-for="stage in blueprintStageKeys"
        :key="stage"
        :label="$tt(`settings.${stage}`)"
      >
        <DqSelect size="sm" :model-value="defaults[stage]" @update:model-value="(v: unknown) => (defaults[stage] = String(v ?? ''))">
          <DqOption value="" :label="$tt('settings.stageModelInherit')" />
          <DqOption v-for="opt in defaultOptions('chat')" :key="opt.value" :value="opt.value" :label="opt.label" />
        </DqSelect>
      </DqPrefRow>
      <DqPrefRow
        v-for="flag in blueprintFlagKeys"
        :key="flag"
        :label="$tt(`settings.${flag}`)"
      >
        <DqSwitch v-model="blueprintFlags[flag]" />
      </DqPrefRow>
      <DqPrefRow :label="$tt('settings.imgDefaultModel')">
        <DqSelect size="sm" :model-value="defaults.image" @update:model-value="(v: unknown) => (defaults.image = String(v ?? ''))">
          <DqOption v-for="opt in defaultOptions('image')" :key="opt.value" :value="opt.value" :label="opt.label" />
        </DqSelect>
      </DqPrefRow>
      <DqPrefRow :label="$tt('settings.genDefaultModel')">
        <DqSelect size="sm" :model-value="defaults.video" @update:model-value="(v: unknown) => (defaults.video = String(v ?? ''))">
          <DqOption v-for="opt in defaultOptions('video')" :key="opt.value" :value="opt.value" :label="opt.label" />
        </DqSelect>
      </DqPrefRow>
      <DqPrefRow :label="$tt('settings.audioDefaultModel')">
        <DqSelect size="sm" :model-value="defaults.speech" @update:model-value="(v: unknown) => (defaults.speech = String(v ?? ''))">
          <DqOption v-for="opt in defaultOptions('speech')" :key="opt.value" :value="opt.value" :label="opt.label" />
        </DqSelect>
      </DqPrefRow>
    </DqPrefPane>

    <p v-if="!providerIds.length" class="settings-panel__hint">{{ $tt('settings.modelsEmpty') }}</p>

    <DqPrefPane
      v-for="id in providerIds"
      :key="id"
      class="settings-grouped-form settings-pref-pane-form film-llm-card"
    >
      <div class="settings-group-heading">
        <div class="settings-group-heading__identity">
          <h3>{{ providers[id].name || id }}</h3>
          <p>{{ providers[id].catalog_provider_id || $tt('settings.modelsCustom') }} · {{ id }}</p>
        </div>
        <div class="settings-head-actions">
          <DqButton size="sm" :loading="refreshing[id]" @click="refreshModels(id)">{{ $tt('settings.llmRefreshModels') }}</DqButton>
          <DqButton size="sm" class="dq-btn--danger-text" @click="removeProvider(id)">{{ $tt('settings.llmRemoveProvider') }}</DqButton>
        </div>
      </div>

      <div class="film-llm-card__connection">
        <DqPrefRow :label="$tt('settings.llmProviderName')">
          <DqInput v-model="providers[id].name" size="sm" />
        </DqPrefRow>
        <DqPrefRow :label="$tt('settings.llmEnabled')">
          <DqSwitch v-model="providers[id].enabled" size="sm" />
        </DqPrefRow>
        <DqPrefRow :label="$tt('settings.baseUrl')">
          <DqInput v-model="providers[id].base_url" size="sm" />
        </DqPrefRow>
        <DqPrefRow :label="$tt('settings.modelsMediaBaseUrl')">
          <DqInput v-model="providers[id].media_base_url" size="sm" />
        </DqPrefRow>
        <DqPrefRow :label="$tt('settings.apiKey')">
          <DqInput v-model="providers[id].api_key" size="sm" type="password" :placeholder="$tt('settings.apiKeyPh')" />
        </DqPrefRow>
        <DqPrefRow :label="$tt('settings.llmProtocol')">
          <DqSelect size="sm" :model-value="providers[id].protocol || 'openai_chat'" @update:model-value="(v: unknown) => (providers[id].protocol = String(v ?? 'openai_chat'))">
            <DqOption value="openai_chat" label="OpenAI Chat" />
            <DqOption value="openai_responses" label="OpenAI Responses" />
            <DqOption value="anthropic_messages" label="Anthropic Messages" />
          </DqSelect>
        </DqPrefRow>
      </div>

      <div class="film-llm-models">
        <div class="film-llm-models__head">
          <div class="film-llm-models__copy">
            <span>{{ $tt('settings.llmModels') }}</span>
            <p class="settings-panel__hint">{{ $tt('settings.modelsEnableHint') }}</p>
          </div>
          <div class="settings-models-tabs">
            <button
              v-for="kind in modelKinds"
              :key="kind"
              type="button"
              :class="{ 'is-active': modelTab[id] === kind }"
              @click="modelTab[id] = kind"
            >{{ $tt(`settings.modelsKind.${kind}`) }}</button>
          </div>
        </div>
        <p v-if="refreshError[id]" class="settings-panel__error">{{ refreshError[id] }}</p>
        <p v-else-if="!visibleModels(id).length" class="settings-panel__hint">{{ $tt('settings.llmModelsEmpty') }}</p>
        <div v-else class="film-llm-catalog">
          <DqPrefRow
            v-for="model in visibleModels(id)"
            :key="`${model.type}:${model.id}`"
            class="film-llm-catalog__row"
            :label="`${model.name} · ${model.id}`"
          >
            <DqSwitch
              size="sm"
              :model-value="isEnabled(id, model.id)"
              @update:model-value="(on: boolean) => toggleModel(id, model, on)"
            />
          </DqPrefRow>
        </div>
      </div>
    </DqPrefPane>

    <DqDrawer v-model:open="catalogOpen" :title="$tt('settings.llmAddProvider')" direction="rtl" size="440px">
      <div class="settings-provider-drawer__body">
        <p class="settings-provider-drawer__hint">{{ $tt('settings.modelsCatalogHint') }}</p>
        <DqInput v-model="catalogQuery" size="sm" :placeholder="$tt('settings.catalogSearchPh')" />
        <p v-if="catalogError" class="settings-panel__error">{{ catalogError }}</p>
        <div class="settings-catalog__list">
          <button
            v-for="provider in filteredCatalog"
            :key="provider.id"
            type="button"
            class="settings-catalog__row"
            :class="{ 'settings-catalog__row--active': provider.id === selectedCatalogId }"
            @click="selectCatalog(provider.id)"
          >
            <span class="settings-catalog__name">{{ provider.name || provider.id }}</span>
            <span class="settings-catalog__meta">{{ provider.id }} · {{ (provider.types || []).join(', ') }}</span>
          </button>
        </div>
        <p v-if="catalogNote" class="settings-panel__hint">{{ catalogNote }}</p>
        <div class="settings-provider-drawer__actions">
          <DqButton size="sm" @click="catalogOpen = false">{{ $tt('common.cancel') }}</DqButton>
          <DqButton type="primary" size="sm" :disabled="!selectedCatalogId" @click="addCatalogProvider">{{ $tt('settings.llmAddProviderConfirm') }}</DqButton>
        </div>
      </div>
    </DqDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { $tt } from '@/utils/i18n';
import {
  api,
  providerModelLabel,
  type FilmCatalogModel,
  type FilmCatalogProvider,
  type FilmModelType,
  type FilmProviderSettings,
  type FilmSettingsPayload,
} from '@/utils/api';

type ModelRow = { id: string; name: string; type: string; release_date?: string; modalities?: unknown; capabilities?: unknown; limit?: unknown };

const modelKinds: FilmModelType[] = ['chat', 'image', 'video', 'speech'];
const providers = reactive<Record<string, FilmProviderSettings>>({});
const blueprintStageKeys = ['story_llm', 'direction_llm', 'review_llm'] as const;
const defaults = reactive({ chat: '', image: '', video: '', speech: '', story_llm: '', direction_llm: '', review_llm: '' });
const blueprintFlagDefaults = { blueprint_intent_review: true, blueprint_review: false, blueprint_thinking: false };
const blueprintFlagKeys = Object.keys(blueprintFlagDefaults) as (keyof typeof blueprintFlagDefaults)[];
const blueprintFlags = reactive({ ...blueprintFlagDefaults });
const modelParams = ref<FilmSettingsPayload['model_params']>({});
const catalogModels = reactive<Record<string, ModelRow[]>>({});
const liveModels = reactive<Record<string, ModelRow[]>>({});
const modelTab = reactive<Record<string, FilmModelType>>({});
const refreshing = reactive<Record<string, boolean>>({});
const refreshError = reactive<Record<string, string>>({});
const error = ref('');
const saved = ref('');
const saving = ref(false);
const catalogOpen = ref(false);
const catalogQuery = ref('');
const catalogError = ref('');
const catalogNote = ref('');
const catalogProviders = ref<FilmCatalogProvider[]>([]);
const selectedCatalogId = ref('');

const providerIds = computed(() => Object.keys(providers).sort((a, b) => (providers[a].name || a).localeCompare(providers[b].name || b)));
const filteredCatalog = computed(() => {
  const q = catalogQuery.value.trim().toLowerCase();
  if (!q) return catalogProviders.value;
  return catalogProviders.value.filter((item) => `${item.id} ${item.name}`.toLowerCase().includes(q));
});

function defaultOptions(kind: FilmModelType) {
  const out: Array<{ value: string; label: string }> = [];
  for (const id of providerIds.value) {
    const provider = providers[id];
    if (provider.enabled === false) continue;
    for (const [modelId, model] of Object.entries(provider.models || {})) {
      if (!model.enabled || normalizeType(model.type) !== kind) continue;
      out.push({
        value: `${id}/${modelId}`,
        label: `${provider.name || id} · ${providerModelLabel(modelId, model)}`,
      });
    }
  }
  return out;
}

function normalizeType(value: string): FilmModelType {
  if (value === 'audio' || value === 'speech') return 'speech';
  if (value === 'image' || value === 'video' || value === 'chat') return value;
  return 'chat';
}

function visibleModels(id: string): ModelRow[] {
  const kind = modelTab[id] || 'chat';
  const merged = new Map<string, ModelRow>();
  for (const row of [...(catalogModels[id] || []), ...(liveModels[id] || [])]) {
    if (normalizeType(row.type) !== kind) continue;
    merged.set(row.id, row);
  }
  for (const [modelId, model] of Object.entries(providers[id]?.models || {})) {
    if (normalizeType(model.type) !== kind || merged.has(modelId)) continue;
    merged.set(modelId, { id: modelId, name: providerModelLabel(modelId, model), type: normalizeType(model.type) });
  }
  return [...merged.values()].sort((a, b) => a.name.localeCompare(b.name));
}

function isEnabled(providerId: string, modelId: string) {
  return Boolean(providers[providerId]?.models?.[modelId]?.enabled);
}

function metadataFor(provider: FilmProviderSettings, model: ModelRow) {
  return {
    provider: {
      id: provider.catalog_provider_id || provider.name,
      name: provider.name,
      api: provider.base_url,
      env: provider.env || [],
    },
    model: {
      id: model.id,
      name: model.name,
      release_date: model.release_date || '',
      modalities: (model.modalities as { input?: string[]; output?: string[] }) || { input: [], output: [model.type] },
      capabilities: (model.capabilities as Record<string, unknown>) || {},
      limit: (model.limit as Record<string, unknown>) || {},
      extra: { type: model.type },
    },
  };
}

function toggleModel(providerId: string, model: ModelRow, on: boolean) {
  const provider = providers[providerId];
  if (!provider.models) provider.models = {};
  const current = provider.models[model.id];
  provider.models[model.id] = {
    enabled: on,
    type: normalizeType(model.type),
    metadata: current?.metadata || metadataFor(provider, model),
  };
}

async function loadCatalogModels(providerId: string, catalogId: string) {
  if (!catalogId || catalogId === 'custom') {
    catalogModels[providerId] = [];
    return;
  }
  try {
    const data = await api.settings.listCatalogModels(catalogId, '');
    catalogModels[providerId] = (data.models || []).map((model: FilmCatalogModel) => ({
      id: model.id,
      name: model.name || model.id,
      type: model.type || 'chat',
      release_date: model.release_date,
      modalities: model.modalities,
      capabilities: model.capabilities,
      limit: model.limit,
    }));
  } catch {
    catalogModels[providerId] = [];
  }
}

async function load() {
  error.value = '';
  try {
    const data = await api.settings.getFilmSettings();
    for (const key of Object.keys(providers)) delete providers[key];
    Object.assign(providers, data.providers || {});
    defaults.chat = data.defaults?.chat || '';
    defaults.image = data.defaults?.image || '';
    defaults.video = data.defaults?.video || '';
    defaults.speech = data.defaults?.speech || '';
    for (const stage of blueprintStageKeys) defaults[stage] = data.defaults?.[stage] || '';
    for (const flag of blueprintFlagKeys) blueprintFlags[flag] = data.defaults?.[flag] ?? blueprintFlagDefaults[flag];
    modelParams.value = data.model_params || {};
    for (const id of Object.keys(providers)) {
      if (providers[id].enabled === undefined) providers[id].enabled = true;
      if (!providers[id].models) providers[id].models = {};
      if (!providers[id].media_base_url) providers[id].media_base_url = '';
      if (!providers[id].api_key) providers[id].api_key = '';
      modelTab[id] = modelTab[id] || firstKind(providers[id]);
      await loadCatalogModels(id, providers[id].catalog_provider_id);
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
  }
}

function firstKind(provider: FilmProviderSettings): FilmModelType {
  for (const kind of modelKinds) {
    if (Object.values(provider.models || {}).some((model) => normalizeType(model.type) === kind)) return kind;
  }
  return 'chat';
}

async function save() {
  saving.value = true;
  error.value = '';
  saved.value = '';
  try {
    await api.settings.updateFilmSettings({
      version: 2,
      defaults: { ...defaults, ...blueprintFlags },
      providers: JSON.parse(JSON.stringify(providers)),
      model_params: modelParams.value,
    });
    saved.value = $tt('settings.saveProvidersOk');
    await load();
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
  } finally {
    saving.value = false;
  }
}

async function openCatalog() {
  catalogOpen.value = true;
  catalogError.value = '';
  selectedCatalogId.value = '';
  catalogNote.value = '';
  try {
    const data = await api.settings.listCatalogProviders('', false);
    catalogProviders.value = data.providers || [];
  } catch (err) {
    catalogError.value = err instanceof Error ? err.message : $tt('settings.catalogUnavailable');
    catalogProviders.value = [];
  }
}

async function selectCatalog(id: string) {
  selectedCatalogId.value = id;
  catalogNote.value = '';
  try {
    const maps = await Promise.all(modelKinds.map((kind) => api.settings.catalogFilmMap(id, kind)));
    catalogNote.value = maps.map((item) => item.note).find(Boolean) || '';
  } catch (err) {
    catalogNote.value = err instanceof Error ? err.message : '';
  }
}

async function addCatalogProvider() {
  const catalog = catalogProviders.value.find((item) => item.id === selectedCatalogId.value);
  if (!catalog) return;
  const maps = await Promise.all(modelKinds.map((kind) => api.settings.catalogFilmMap(catalog.id, kind)));
  const chat = maps[0];
  const media = maps.find((item, index) => index > 0 && item.supported) || maps[1];
  const idBase = catalog.id.replace(/[^a-zA-Z0-9_-]/g, '-');
  let id = idBase;
  let n = 2;
  while (providers[id]) {
    id = `${idBase}-${n}`;
    n += 1;
  }
  providers[id] = {
    name: catalog.name || catalog.id,
    catalog_provider_id: catalog.id,
    base_url: chat.supported ? chat.base_url : (media?.base_url || ''),
    media_base_url: media?.supported ? media.base_url : '',
    api_key: '',
    protocol: 'openai_chat',
    auth_style: 'bearer',
    env: [],
    film_vendor: chat.film_vendor || media?.film_vendor || catalog.id,
    enabled: true,
    models: {},
  };
  modelTab[id] = 'chat';
  catalogOpen.value = false;
  await loadCatalogModels(id, catalog.id);
}

function addCustom() {
  const id = `custom-${Date.now().toString(36)}`;
  providers[id] = {
    name: $tt('settings.modelsCustom'),
    catalog_provider_id: '',
    base_url: '',
    media_base_url: '',
    api_key: '',
    protocol: 'openai_chat',
    auth_style: 'bearer',
    film_vendor: '',
    enabled: true,
    models: {},
  };
  modelTab[id] = 'chat';
}

function removeProvider(id: string) {
  delete providers[id];
  delete catalogModels[id];
  delete liveModels[id];
}

async function refreshModels(id: string) {
  const provider = providers[id];
  refreshing[id] = true;
  refreshError[id] = '';
  try {
    const kinds = modelKinds.filter((kind) => {
      if (kind === 'chat') return Boolean(provider.base_url);
      return Boolean(provider.media_base_url || provider.base_url);
    });
    const rows: ModelRow[] = [];
    for (const kind of kinds) {
      const data = await api.settings.refreshProviderModels({
        provider_id: id,
        media: kind,
        base_url: provider.base_url,
        media_base_url: provider.media_base_url,
        api_key: provider.api_key,
        film_vendor: provider.film_vendor,
      });
      for (const item of data.items || []) {
        rows.push({ id: item.id, name: item.label || item.id, type: kind });
      }
    }
    liveModels[id] = rows;
    if (!rows.length) refreshError[id] = $tt('settings.llmRefreshModelsEmpty');
  } catch (err) {
    refreshError[id] = err instanceof Error ? err.message : String(err);
  } finally {
    refreshing[id] = false;
  }
}

onMounted(() => {
  void load();
});
</script>

<style scoped>
.settings-models-tabs { display: flex; gap: 10px; }
.settings-models-tabs button {
  border: 0;
  background: transparent;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-2xs);
  cursor: pointer;
}
.settings-models-tabs button.is-active { color: var(--film-accent); font-weight: 600; }
.settings-catalog__list { max-height: 360px; overflow: auto; border-top: 1px solid var(--dq-border-subtle); }
.settings-catalog__row {
  display: flex;
  flex-direction: column;
  width: 100%;
  padding: 8px 0;
  border: 0;
  border-bottom: 1px solid var(--dq-border-subtle);
  background: transparent;
  text-align: left;
  cursor: pointer;
}
.settings-catalog__row--active { background: var(--dq-fill-secondary); }
.settings-catalog__name { font-size: var(--film-text-sm); }
.settings-catalog__meta { margin-top: 4px; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
</style>
