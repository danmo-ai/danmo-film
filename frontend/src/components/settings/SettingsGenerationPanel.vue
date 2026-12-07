<template>
  <div class="settings-panel">
    <header class="settings-panel__head">
      <h2>{{ title }}</h2>
      <slot name="head-action" />
    </header>

    <DqPrefPane class="settings-grouped-form settings-pref-pane-form film-llm-default">
      <DqPrefRow :label="defaultModelLabel">
        <DqSelect
          size="sm"
          :model-value="defaultModel"
          @update:model-value="(v: unknown) => emit('update:defaultModel', String(v ?? ''))"
        >
          <DqOption
            v-for="opt in modelOptions"
            :key="opt.value"
            :value="opt.value"
            :label="opt.label"
          />
        </DqSelect>
      </DqPrefRow>
    </DqPrefPane>

    <p v-if="!profiles.length" class="settings-panel__hint">
      {{ emptyHint }}
    </p>

    <DqPrefPane
      v-for="(profile, pIdx) in profiles"
      :key="profile.id"
      class="settings-grouped-form settings-pref-pane-form film-llm-card"
    >
      <div class="settings-group-heading">
        <div class="settings-group-heading__identity">
          <h3>{{ profile.label || title }}</h3>
          <p>{{ vendorLabel(profile.vendor) }} · {{ profile.id }}</p>
        </div>
        <DqButton
          size="sm"
          type="default"
          plain
          class="settings-group-heading__delete dq-btn--danger-text"
          :aria-label="`${$tt('settings.llmRemoveProvider')} ${profile.label}`"
          @click="emit('remove-profile', pIdx)"
        >
          {{ $tt('settings.llmRemoveProvider') }}
        </DqButton>
      </div>
      <div class="film-llm-card__connection">
        <DqPrefRow :label="$tt('settings.llmProviderName')">
          <DqInput
            :model-value="profile.label"
            size="sm"
            :placeholder="$tt('settings.llmProviderNamePh')"
            @update:model-value="(v: string) => (profile.label = v)"
          />
        </DqPrefRow>
        <DqPrefRow :label="$tt('settings.llmEnabled')">
          <DqSwitch v-model="profile.enabled" size="sm" />
        </DqPrefRow>
        <DqPrefRow :label="$tt('settings.genPreset')">
          <code class="film-page__path">{{ vendorLabel(profile.vendor) }}</code>
        </DqPrefRow>
        <DqPrefRow :label="$tt('settings.baseUrl')">
          <DqInput
            v-model="profile.base_url"
            size="sm"
            :placeholder="urlPlaceholder(profile.vendor)"
          />
        </DqPrefRow>
        <DqPrefRow :label="$tt('settings.apiKey')">
          <DqInput
            v-model="profile.api_key"
            size="sm"
            type="password"
            :placeholder="$tt('settings.apiKeyPh')"
          />
        </DqPrefRow>
      </div>

      <div class="film-llm-models">
        <div class="film-llm-models__head">
          <div class="film-llm-models__copy">
            <span>{{ $tt('settings.llmModels') }}</span>
            <p class="settings-panel__hint">{{ $tt('settings.genSelectModelsHint') }}</p>
          </div>
          <DqButton
            size="sm"
            type="text"
            :disabled="isRefreshing(profile.id) || saving"
            @click="emit('refresh-models', profile)"
          >
            {{ isRefreshing(profile.id) ? $tt('settings.llmRefreshingModels') : $tt('settings.llmRefreshModels') }}
          </DqButton>
        </div>

        <p v-if="refreshError(profile.id)" class="settings-panel__error">{{ refreshError(profile.id) }}</p>

        <div v-if="modelChoices(profile).length" class="film-llm-catalog">
          <div
            v-for="item in modelChoices(profile)"
            :key="item.id"
            class="film-llm-catalog__row"
          >
            <div class="film-llm-catalog__meta">
              <span class="film-llm-catalog__label">{{ item.label || item.id }}</span>
              <code class="film-llm-catalog__id">{{ item.id }}</code>
            </div>
            <div class="film-llm-catalog__controls">
              <DqSwitch
                size="sm"
                :model-value="isModelSelected(profile, item.id)"
                @update:model-value="(v: boolean) => emit('toggle-model', profile, item, Boolean(v))"
              />
            </div>
          </div>
        </div>
        <p v-else class="settings-panel__hint">{{ $tt('settings.llmModelsEmpty') }}</p>
      </div>
    </DqPrefPane>
  </div>
</template>

<script setup lang="ts">
import { $tt } from '@/utils/i18n';
import type { FilmGenProfile } from '@/utils/api';

type GenModelRow = { id: string; label?: string; enabled?: boolean };

const props = defineProps<{
  title: string;
  defaultModelLabel: string;
  emptyHint: string;
  profiles: FilmGenProfile[];
  presets: Array<{ value: string; label: string }>;
  defaultModel: string;
  modelOptions: Array<{ value: string; label: string }>;
  saving: boolean;
  refreshState: Record<string, { loading?: boolean; error?: string; items?: GenModelRow[] }>;
}>();

const emit = defineEmits<{
  (e: 'update:defaultModel', v: string): void;
  (e: 'refresh-models', profile: FilmGenProfile): void;
  (e: 'remove-profile', idx: number): void;
  (e: 'toggle-model', profile: FilmGenProfile, model: GenModelRow, on: boolean): void;
}>();

const VENDOR_URL: Record<string, string> = {
  'danmo-make': 'http://127.0.0.1:7800',
  volcengine: 'https://ark.cn-beijing.volces.com',
  dashscope: 'https://dashscope.aliyuncs.com',
  minimax: 'https://api.minimax.chat',
  openai: 'https://api.openai.com/v1',
};

function vendorLabel(vendor: string) {
  return props.presets.find((p) => p.value === vendor)?.label || vendor;
}

function urlPlaceholder(vendor: string) {
  return VENDOR_URL[vendor] || VENDOR_URL.volcengine;
}

function isRefreshing(id: string) {
  return Boolean(props.refreshState[id]?.loading);
}

function refreshError(id: string) {
  return props.refreshState[id]?.error || '';
}

function modelChoices(profile: FilmGenProfile): GenModelRow[] {
  const byId = new Map<string, GenModelRow>();
  const add = (id: string, label?: string) => {
    const key = id.trim();
    if (!key || byId.has(key)) return;
    byId.set(key, { id: key, label: (label || key).trim() || key });
  };
  for (const m of props.refreshState[profile.id]?.items || []) add(m.id, m.label);
  for (const m of profile.models || []) {
    if (m.enabled) add(m.id, m.label);
  }
  return [...byId.values()];
}

function isModelSelected(profile: FilmGenProfile, id: string) {
  return (profile.models || []).some((m) => m.id === id && m.enabled !== false);
}
</script>

<style scoped>
.film-llm-catalog {
  display: flex;
  flex-direction: column;
  margin-top: 2px;
  max-height: 280px;
  overflow-y: auto;
}

.film-llm-catalog__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 20px;
  font-size: var(--film-text-sm);
  color: var(--dq-label-primary);
}

.film-llm-catalog__row:hover { background: var(--dq-fill-secondary); }

.film-llm-catalog__row + .film-llm-catalog__row {
  border-top: 1px solid var(--dq-border-subtle);
}

.film-llm-catalog__meta {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.film-llm-catalog__label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.film-llm-catalog__id {
  font-size: var(--film-text-2xs);
  color: var(--dq-label-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.film-llm-catalog__controls {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}
</style>
