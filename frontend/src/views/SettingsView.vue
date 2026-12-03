<template>
  <div class="settings-page settings-page--rail">
    <header class="settings-hero">
      <p class="settings-eyebrow">Settings</p>
      <h1>{{ $tt('settings.heroTitle') }}</h1>
      <p>{{ $tt('settings.heroLead') }}</p>
    </header>
    <nav class="settings-nav" role="navigation" :aria-label="$tt('settings.title')">
      <button
        v-for="item in navItems"
        :key="item.id"
        type="button"
        class="settings-nav__item"
        :class="{ 'settings-nav__item--active': activeSection === item.id }"
        @click="activeSection = item.id"
      >
        {{ $tt(item.labelKey) }}
      </button>
    </nav>

    <div class="settings-content">
      <div class="settings-content__body">
        <p v-if="loadError" class="settings-panel__error">{{ loadError }}</p>

        <SettingsGeneralPanel
          v-if="activeSection === 'general'"
          :path-rows="pathRows"
        />

        <SettingsLlmPanel
          v-else-if="activeSection === 'llm'"
          :profiles="llmProfiles"
          :default-model="llmDefaultModel"
          :model-options="enabledModelOptions"
          :protocols="llmProtocols"
          :presets="llmPresets"
          :dialects="llmDialects"
          :url-placeholder="llmUrlPlaceholder"
          :refresh-state="llmRefreshState"
          @update:default-model="setDefaultModel"
          @remove-profile="removeProfile"
          @set-protocol="setProfileProtocol"
          @set-default-dialect="setDefaultDialect"
          @set-model-dialect="setModelDialect"
          @apply-preset="applyPresetToProfile"
          @refresh-models="refreshProviderModels"
          @toggle-remote-model="toggleRemoteModel"
        />

        <SettingsGenerationPanel
          v-else-if="activeSection === 'generation'"
          :title="$tt('settings.genProvider')"
          :default-model-label="$tt('settings.genDefaultModel')"
          :empty-hint="$tt('settings.genProvidersEmpty')"
          :profiles="genProfiles"
          :presets="genPresets"
          :default-model="genDefaultModel"
          :model-options="enabledGenModelRefs()"
          :saving="saving"
          :refresh-state="genRefreshState"
          @update:default-model="setGenDefaultModel"
          @refresh-models="refreshGenModels"
          @remove-profile="removeGenProfile"
          @toggle-model="toggleGenModel"
        />

        <SettingsGenerationPanel
          v-else
          :title="$tt('settings.imgProvider')"
          :default-model-label="$tt('settings.imgDefaultModel')"
          :empty-hint="$tt('settings.imgProvidersEmpty')"
          :profiles="imgProfiles"
          :presets="imgPresets"
          :default-model="imgDefaultModel"
          :model-options="enabledImgModelRefs()"
          :saving="saving"
          :refresh-state="imgRefreshState"
          @update:default-model="setImgDefaultModel"
          @refresh-models="refreshImgModels"
          @remove-profile="removeImgProfile"
          @toggle-model="toggleImgModel"
        />
      </div>

      <LongVideoStepSaveBar
        v-if="activeSection === 'llm' || activeSection === 'generation' || activeSection === 'image'"
        :save-label="$tt('settings.saveProviders')"
        :hint="
          activeSection === 'llm'
            ? $tt('settings.saveLlmProvidersHint')
            : activeSection === 'image'
              ? $tt('settings.saveImgProvidersHint')
              : $tt('settings.saveGenProvidersHint')
        "
        :status="providerSaveStatus"
        :status-label="providerSaveStatusLabel"
        :loading="saving"
        @save="save"
      >
        <template v-if="activeSection === 'llm'" #actions-before>
          <DqButton size="sm" @click="openAddLlmProvider">
            {{ $tt('settings.llmAddProvider') }}
          </DqButton>
        </template>
        <template v-else-if="activeSection === 'generation'" #actions-before>
          <DqButton size="sm" @click="openAddGenProvider">
            {{ $tt('settings.llmAddProvider') }}
          </DqButton>
        </template>
        <template v-else-if="activeSection === 'image'" #actions-before>
          <DqButton size="sm" @click="openAddImgProvider">
            {{ $tt('settings.llmAddProvider') }}
          </DqButton>
        </template>
      </LongVideoStepSaveBar>
    </div>

    <DqDrawer
      v-model:open="llmAddDrawerOpen"
      :title="$tt('settings.llmAddProvider')"
      direction="rtl"
      size="400px"
      class="settings-provider-drawer"
    >
      <div class="settings-provider-drawer__body">
        <p class="settings-provider-drawer__hint">{{ $tt('settings.llmAddProviderHint') }}</p>
        <label class="settings-provider-drawer__field">
          <span class="settings-provider-drawer__label">{{ $tt('settings.llmPreset') }}</span>
          <DqSelect
            size="sm"
            class="settings-provider-drawer__select"
            :model-value="llmAddPresetId"
            @update:model-value="(v: unknown) => (llmAddPresetId = String(v ?? 'openai-chat'))"
          >
            <DqOption
              v-for="p in llmPresets"
              :key="p.id"
              :value="p.id"
              :label="p.label"
            />
          </DqSelect>
        </label>
        <p v-if="llmAddPresetMeta" class="settings-provider-drawer__meta">
          {{ llmAddPresetMeta }}
        </p>
        <div class="settings-provider-drawer__actions">
          <DqButton size="sm" @click="llmAddDrawerOpen = false">
            {{ $tt('common.cancel') }}
          </DqButton>
          <DqButton type="primary" size="sm" @click="confirmAddLlmProvider">
            {{ $tt('settings.llmAddProviderConfirm') }}
          </DqButton>
        </div>
      </div>
    </DqDrawer>

    <DqDrawer
      v-model:open="genAddDrawerOpen"
      :title="$tt('settings.llmAddProvider')"
      direction="rtl"
      size="400px"
      class="settings-provider-drawer"
    >
      <div class="settings-provider-drawer__body">
        <p class="settings-provider-drawer__hint">{{ $tt('settings.genAddProviderHint') }}</p>
        <label class="settings-provider-drawer__field">
          <span class="settings-provider-drawer__label">{{ $tt('settings.genPreset') }}</span>
          <DqSelect
            size="sm"
            class="settings-provider-drawer__select"
            :model-value="genAddPresetId"
            @update:model-value="(v: unknown) => (genAddPresetId = String(v ?? 'volcengine'))"
          >
            <DqOption
              v-for="opt in genPresets"
              :key="opt.value"
              :value="opt.value"
              :label="opt.label"
            />
          </DqSelect>
        </label>
        <p v-if="genAddPresetMeta" class="settings-provider-drawer__meta">
          {{ genAddPresetMeta }}
        </p>
        <div class="settings-provider-drawer__actions">
          <DqButton size="sm" @click="genAddDrawerOpen = false">
            {{ $tt('common.cancel') }}
          </DqButton>
          <DqButton type="primary" size="sm" @click="confirmAddGenProvider">
            {{ $tt('settings.llmAddProviderConfirm') }}
          </DqButton>
        </div>
      </div>
    </DqDrawer>

    <DqDrawer
      v-model:open="imgAddDrawerOpen"
      :title="$tt('settings.llmAddProvider')"
      direction="rtl"
      size="400px"
      class="settings-provider-drawer"
    >
      <div class="settings-provider-drawer__body">
        <p class="settings-provider-drawer__hint">{{ $tt('settings.imgAddProviderHint') }}</p>
        <label class="settings-provider-drawer__field">
          <span class="settings-provider-drawer__label">{{ $tt('settings.genPreset') }}</span>
          <DqSelect
            size="sm"
            class="settings-provider-drawer__select"
            :model-value="imgAddPresetId"
            @update:model-value="(v: unknown) => (imgAddPresetId = String(v ?? 'danmo-make'))"
          >
            <DqOption
              v-for="opt in imgPresets"
              :key="opt.value"
              :value="opt.value"
              :label="opt.label"
            />
          </DqSelect>
        </label>
        <p v-if="imgAddPresetMeta" class="settings-provider-drawer__meta">
          {{ imgAddPresetMeta }}
        </p>
        <div class="settings-provider-drawer__actions">
          <DqButton size="sm" @click="imgAddDrawerOpen = false">
            {{ $tt('common.cancel') }}
          </DqButton>
          <DqButton type="primary" size="sm" @click="confirmAddImgProvider">
            {{ $tt('settings.llmAddProviderConfirm') }}
          </DqButton>
        </div>
      </div>
    </DqDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { toast } from '@/utils/feedback';
import { $tt } from '@/utils/i18n';
import {
  api,
  type FilmGenProfile,
  type FilmLlmPreset,
  type FilmLlmProfile,
  type FilmSettingsPayload,
} from '@/utils/api';
import { DQ_STORAGE, getItem, setItem } from '@/utils/storage';
import SettingsGeneralPanel from '@/components/settings/SettingsGeneralPanel.vue';
import SettingsLlmPanel from '@/components/settings/SettingsLlmPanel.vue';
import SettingsGenerationPanel from '@/components/settings/SettingsGenerationPanel.vue';
import LongVideoStepSaveBar from '@/components/long-video/LongVideoStepSaveBar.vue';

type SectionId = 'general' | 'llm' | 'generation' | 'image';

interface NavItem {
  id: SectionId;
  labelKey: string;
}

const SECTION_IDS: SectionId[] = ['general', 'llm', 'generation', 'image'];

const navItems: NavItem[] = [
  { id: 'general', labelKey: 'settings.general' },
  { id: 'llm', labelKey: 'settings.llmProvider' },
  { id: 'image', labelKey: 'settings.imgProvider' },
  { id: 'generation', labelKey: 'settings.genProvider' },
];

function readStoredSection(): SectionId {
  const raw = String(getItem(DQ_STORAGE.SETTINGS_TAB) || '').trim();
  return (SECTION_IDS.includes(raw as SectionId) ? raw : 'general') as SectionId;
}

const activeSection = ref<SectionId>(readStoredSection());

watch(activeSection, (id) => {
  setItem(DQ_STORAGE.SETTINGS_TAB, id);
});

const llmUrlPlaceholder = 'https://api.openai.com/v1';

const llmProtocols = ref([
  { value: 'openai', label: 'OpenAI Chat' },
  { value: 'openai_responses', label: 'OpenAI Responses' },
  { value: 'anthropic', label: 'Anthropic Messages' },
]);

const llmPresets = ref<FilmLlmPreset[]>([]);

const llmDialects = ref<Array<{ id: string; label: string }>>([]);

const genPresets = computed(() => [
  { value: 'danmo-make', label: $tt('settings.genVendorMake') },
  { value: 'volcengine', label: $tt('settings.genVendorVolcengine') },
  { value: 'dashscope', label: $tt('settings.genVendorDashscope') },
  { value: 'minimax', label: $tt('settings.genVendorMinimax') },
]);

const imgPresets = computed(() => [
  { value: 'danmo-make', label: $tt('settings.genVendorMake') },
  { value: 'volcengine', label: $tt('settings.genVendorVolcengine') },
  { value: 'dashscope', label: $tt('settings.genVendorDashscope') },
  { value: 'minimax', label: $tt('settings.genVendorMinimax') },
  { value: 'openai', label: $tt('settings.imgVendorOpenAI') },
]);

const PATH_LABEL_KEYS: Record<string, string> = {
  assets_root: 'settings.pathAssetsRoot',
  film_db: 'settings.pathFilmDb',
  settings_file: 'settings.pathSettingsFile',
  user_data_dir: 'settings.pathUserDataDir',
  workspace_dir: 'settings.pathWorkspaceDir',
};

const genProfiles = ref<FilmGenProfile[]>([]);
const imgProfiles = ref<FilmGenProfile[]>([]);
const paths = ref<Record<string, string>>({});
const llmProfiles = ref<FilmLlmProfile[]>([]);
const llmDefaultModel = ref('');
/** Per-model capacity + sampling + thinking; round-tripped (not edited on provider page). */
const llmModelParams = ref<Record<string, {
  context_window?: number;
  max_output_tokens?: number;
  temperature?: number;
  top_p?: number;
  thinking_mode?: string;
  thinking_budget?: number;
}>>({});
/** Verified v4 omni capability catalog; round-tripped like llm_model_params. */
const videoModelParams = ref<Record<string, import('@/utils/api').FilmVideoModelParams>>({});
const imageModelParams = ref<Record<string, {
  modes?: string[];
  protocol?: string;
  max_reference_images?: number;
}>>({});
const llmDefaultContextWindow = ref(256000);
const llmDefaultMaxOutput = ref(128000);
const llmDefaultTemperature = ref(0.35);
const llmDefaultTopP = ref(0);
const llmDefaultThinkingMode = ref('off');
const llmRefreshState = reactive<
  Record<string, { loading?: boolean; error?: string; items?: Array<{ id: string; label: string }> }>
>({});

const loadError = ref('');
const saveError = ref('');
const saveMsg = ref('');
const saving = ref(false);
const genRefreshState = reactive<
  Record<string, { loading?: boolean; error?: string; items?: Array<{ id: string; label: string }> }>
>({});
const imgRefreshState = reactive<
  Record<string, { loading?: boolean; error?: string; items?: Array<{ id: string; label: string }> }>
>({});
const llmAddPresetId = ref('openai-chat');
const llmAddDrawerOpen = ref(false);
const genAddPresetId = ref('volcengine');
const genAddDrawerOpen = ref(false);
const imgAddPresetId = ref('danmo-make');
const imgAddDrawerOpen = ref(false);
const genDefaultModel = ref('');
const imgDefaultModel = ref('');

const GEN_DEFAULTS: Record<string, { base_url: string }> = {
  'danmo-make': { base_url: 'http://127.0.0.1:7800' },
  volcengine: { base_url: 'https://ark.cn-beijing.volces.com' },
  dashscope: { base_url: 'https://dashscope.aliyuncs.com' },
  minimax: { base_url: 'https://api.minimax.chat' },
  openai: { base_url: 'https://api.openai.com/v1' },
};

const llmAddPresetMeta = computed(() => {
  const preset = llmPresets.value.find((p) => p.id === llmAddPresetId.value);
  if (!preset) return '';
  const parts: string[] = [];
  if (preset.protocol) parts.push(preset.protocol);
  if (preset.base_url) parts.push(preset.base_url);
  return parts.join(' · ');
});

const genAddPresetMeta = computed(() => {
  const id = normalizeGenVendor(genAddPresetId.value);
  return GEN_DEFAULTS[id]?.base_url || '';
});

const imgAddPresetMeta = computed(() => {
  const id = normalizeImgVendor(imgAddPresetId.value);
  return GEN_DEFAULTS[id]?.base_url || '';
});

const providerSaveStatus = computed(() => {
  if (saving.value) return 'saving';
  if (saveError.value) return 'error';
  if (saveMsg.value) return 'saved';
  return 'idle';
});

const providerSaveStatusLabel = computed(() => {
  if (saving.value) return $tt('video.longVideoAutoSaveSaving');
  if (saveError.value) return saveError.value;
  if (saveMsg.value) return saveMsg.value;
  return '';
});

const pathRows = computed(() =>
  Object.entries(paths.value).map(([key, value]) => ({
    key,
    value,
    label: PATH_LABEL_KEYS[key] ? $tt(PATH_LABEL_KEYS[key]) : key,
  })),
);

function newProfile(partial?: Partial<FilmLlmProfile>): FilmLlmProfile {
  const id = partial?.id || `llm-${Date.now().toString(36)}`;
  return {
    id,
    label: partial?.label || 'OpenAI · Chat',
    protocol: partial?.protocol || 'openai',
    base_url: partial?.base_url || llmUrlPlaceholder,
    api_key: partial?.api_key || '',
    auth_style: partial?.auth_style || 'bearer',
    enabled: partial?.enabled ?? true,
    default_dialect: partial?.default_dialect || '',
    preset_id: partial?.preset_id || '',
    models: (partial?.models || []).map((m) => ({
      id: m.id || '',
      label: m.label || m.id || '',
      enabled: m.enabled ?? true,
      reasoning_dialect: m.reasoning_dialect || '',
    })),
  };
}

const enabledModelOptions = computed(() => {
  const opts: Array<{ value: string; label: string }> = [];
  for (const p of llmProfiles.value) {
    if (!p.enabled) continue;
    const pid = (p.id || '').trim();
    if (!pid) continue;
    for (const m of p.models) {
      if (!m.enabled || !m.id.trim()) continue;
      const mid = m.id.trim();
      const name = (m.label || mid).trim();
      opts.push({
        value: `${pid}/${mid}`,
        label: `${(p.label || pid).trim()} / ${name}`,
      });
    }
  }
  return opts;
});

function normalizeGenVendor(v: unknown): string {
  const raw = String(v ?? '').trim();
  return genPresets.value.some((p) => p.value === raw) ? raw : 'volcengine';
}

function normalizeImgVendor(v: unknown): string {
  const raw = String(v ?? '').trim();
  return imgPresets.value.some((p) => p.value === raw) ? raw : 'danmo-make';
}

function newGenProfile(partial?: Partial<FilmGenProfile>): FilmGenProfile {
  const vendor = normalizeGenVendor(partial?.vendor || 'volcengine');
  const preset = genPresets.value.find((p) => p.value === vendor);
  const id =
    partial?.id?.trim() ||
    `${vendor}-${Date.now().toString(36)}`;
  return {
    id,
    label: (partial?.label || preset?.label || vendor).trim(),
    vendor,
    base_url: (partial?.base_url || GEN_DEFAULTS[vendor]?.base_url || '').trim(),
    api_key: partial?.api_key || '',
    enabled: partial?.enabled ?? true,
    models: (partial?.models || []).map((m) => ({
      id: String(m.id || '').trim(),
      label: String(m.label || m.id || '').trim(),
      enabled: m.enabled !== false,
    })).filter((m) => m.id),
  };
}

function enabledGenModelRefs(): Array<{ value: string; label: string }> {
  const opts: Array<{ value: string; label: string }> = [];
  for (const p of genProfiles.value) {
    if (!p.enabled) continue;
    const pid = (p.id || '').trim();
    if (!pid) continue;
    const plabel = (p.label || pid).trim();
    for (const m of p.models || []) {
      if (!m.enabled || !m.id?.trim()) continue;
      const mid = m.id.trim();
      opts.push({
        value: `${pid}/${mid}`,
        label: `${plabel} / ${(m.label || mid).trim()}`,
      });
    }
  }
  return opts;
}

function resolveGenModelRef(raw: string): string {
  const s = String(raw || '').trim();
  const opts = enabledGenModelRefs();
  if (s && opts.some((o) => o.value === s)) return s;
  return opts[0]?.value || '';
}

function syncGenDefaultModel() {
  genDefaultModel.value = resolveGenModelRef(genDefaultModel.value);
}

function setGenDefaultModel(v: unknown) {
  genDefaultModel.value = String(v ?? '').trim();
  syncGenDefaultModel();
  void save({ quiet: true });
}

function openAddGenProvider() {
  if (!genPresets.value.some((p) => p.value === genAddPresetId.value)) {
    genAddPresetId.value = genPresets.value[0]?.value || 'volcengine';
  }
  genAddDrawerOpen.value = true;
}

function confirmAddGenProvider() {
  const vendor = normalizeGenVendor(genAddPresetId.value);
  if (!genPresets.value.some((o) => o.value === vendor)) return;
  const profile = newGenProfile({ vendor });
  genProfiles.value = [...genProfiles.value, profile];
  syncGenDefaultModel();
  genAddDrawerOpen.value = false;
  void save({ quiet: true });
}

function removeGenProfile(idx: number) {
  if (idx < 0 || idx >= genProfiles.value.length) return;
  genProfiles.value = genProfiles.value.filter((_, i) => i !== idx);
  syncGenDefaultModel();
  void save({ quiet: true });
}

function toggleGenModel(
  profile: FilmGenProfile,
  model: { id: string; label?: string },
  on: boolean,
) {
  if (!profile.models) profile.models = [];
  const id = model.id.trim();
  const idx = profile.models.findIndex((m) => m.id === id);
  if (on) {
    if (idx >= 0) {
      profile.models[idx].enabled = true;
      if (model.label) profile.models[idx].label = model.label;
    } else {
      profile.models.push({ id, label: model.label || id, enabled: true });
    }
  } else if (idx >= 0) {
    profile.models[idx].enabled = false;
  }
  syncGenDefaultModel();
  void save({ quiet: true });
}

function newImgProfile(partial?: Partial<FilmGenProfile>): FilmGenProfile {
  const vendor = normalizeImgVendor(partial?.vendor || 'danmo-make');
  const preset = imgPresets.value.find((p) => p.value === vendor);
  const id = partial?.id?.trim() || `${vendor}-${Date.now().toString(36)}`;
  return {
    id,
    label: (partial?.label || preset?.label || vendor).trim(),
    vendor,
    base_url: (partial?.base_url || GEN_DEFAULTS[vendor]?.base_url || '').trim(),
    api_key: partial?.api_key || '',
    enabled: partial?.enabled ?? true,
    models: (partial?.models || [])
      .map((m) => ({
        id: String(m.id || '').trim(),
        label: String(m.label || m.id || '').trim(),
        enabled: m.enabled !== false,
      }))
      .filter((m) => m.id),
  };
}

function enabledImgModelRefs(): Array<{ value: string; label: string }> {
  const opts: Array<{ value: string; label: string }> = [];
  for (const p of imgProfiles.value) {
    if (!p.enabled) continue;
    const pid = (p.id || '').trim();
    if (!pid) continue;
    const plabel = (p.label || pid).trim();
    for (const m of p.models || []) {
      if (!m.enabled || !m.id?.trim()) continue;
      const mid = m.id.trim();
      opts.push({
        value: `${pid}/${mid}`,
        label: `${plabel} / ${(m.label || mid).trim()}`,
      });
    }
  }
  return opts;
}

function resolveImgModelRef(raw: string): string {
  const s = String(raw || '').trim();
  const opts = enabledImgModelRefs();
  if (s && opts.some((o) => o.value === s)) return s;
  return opts[0]?.value || '';
}

function syncImgDefaultModel() {
  imgDefaultModel.value = resolveImgModelRef(imgDefaultModel.value);
}

function setImgDefaultModel(v: unknown) {
  imgDefaultModel.value = String(v ?? '').trim();
  syncImgDefaultModel();
  void save({ quiet: true });
}

function openAddImgProvider() {
  if (!imgPresets.value.some((p) => p.value === imgAddPresetId.value)) {
    imgAddPresetId.value = imgPresets.value[0]?.value || 'danmo-make';
  }
  imgAddDrawerOpen.value = true;
}

function confirmAddImgProvider() {
  const vendor = normalizeImgVendor(imgAddPresetId.value);
  if (!imgPresets.value.some((o) => o.value === vendor)) return;
  imgProfiles.value = [...imgProfiles.value, newImgProfile({ vendor })];
  syncImgDefaultModel();
  imgAddDrawerOpen.value = false;
  void save({ quiet: true });
}

function removeImgProfile(idx: number) {
  if (idx < 0 || idx >= imgProfiles.value.length) return;
  imgProfiles.value = imgProfiles.value.filter((_, i) => i !== idx);
  syncImgDefaultModel();
  void save({ quiet: true });
}

function toggleImgModel(
  profile: FilmGenProfile,
  model: { id: string; label?: string },
  on: boolean,
) {
  if (!profile.models) profile.models = [];
  const id = model.id.trim();
  const idx = profile.models.findIndex((m) => m.id === id);
  if (on) {
    if (idx >= 0) {
      profile.models[idx].enabled = true;
      if (model.label) profile.models[idx].label = model.label;
    } else {
      profile.models.push({ id, label: model.label || id, enabled: true });
    }
  } else if (idx >= 0) {
    profile.models[idx].enabled = false;
  }
  syncImgDefaultModel();
  void save({ quiet: true });
}

function parseImgProfilesFromSettings(data: FilmSettingsPayload): FilmGenProfile[] {
  const raw = data.providers?.image_profiles as unknown;
  const known = new Set(imgPresets.value.map((o) => o.value));
  if (!Array.isArray(raw) || !raw.length) return [];
  if (typeof raw[0] === 'object' && raw[0] !== null) {
    return (raw as FilmGenProfile[])
      .map((p) =>
        newImgProfile({
          id: p.id,
          label: p.label,
          vendor: p.vendor,
          base_url: p.base_url,
          api_key: p.api_key,
          enabled: p.enabled,
          models: p.models,
        }),
      )
      .filter((p) => known.has(p.vendor) && p.id);
  }
  return [];
}

function parseGenProfilesFromSettings(data: FilmSettingsPayload): FilmGenProfile[] {
  const raw = data.providers?.generation_profiles as unknown;
  const known = new Set(genPresets.value.map((o) => o.value));
  if (Array.isArray(raw) && raw.length && typeof raw[0] === 'object' && raw[0] !== null) {
    return (raw as FilmGenProfile[])
      .map((p) =>
        newGenProfile({
          id: p.id,
          label: p.label,
          vendor: p.vendor,
          base_url: p.base_url,
          api_key: p.api_key,
          enabled: p.enabled,
          models: p.models,
        }),
      )
      .filter((p) => known.has(p.vendor) && p.id);
  }
  return [];
}

function setDefaultModel(v: unknown) {
  llmDefaultModel.value = String(v ?? '').trim();
  void save({ quiet: true });
}

function setProfileProtocol(profile: FilmLlmProfile, v: unknown) {
  profile.protocol = String(v ?? '').trim();
}

function openAddLlmProvider() {
  if (!llmPresets.value.some((p) => p.id === llmAddPresetId.value)) {
    llmAddPresetId.value = llmPresets.value[0]?.id || 'openai-chat';
  }
  llmAddDrawerOpen.value = true;
}

function confirmAddLlmProvider() {
  addProfileFromPreset(llmAddPresetId.value);
  llmAddDrawerOpen.value = false;
}

function addProfileFromPreset(presetId?: string) {
  const preset = llmPresets.value.find((p) => p.id === (presetId || 'openai-chat'))
    || llmPresets.value.find((p) => p.id === 'custom')
    || {
      id: 'openai-chat',
      label: 'OpenAI · Chat',
      protocol: 'openai',
      base_url: llmUrlPlaceholder,
      auth_style: 'bearer',
      default_dialect: 'openai',
      models: [{ id: 'gpt-4.1', label: 'GPT-4.1', enabled: true, reasoning_dialect: 'openai' }],
    };
  const suffix = Date.now().toString(36);
  const id = preset.id === 'custom' ? `custom-${suffix}` : `${preset.id}-${suffix}`;
  llmProfiles.value.push(
    newProfile({
      id,
      label: preset.label,
      protocol: preset.protocol || 'openai',
      base_url: preset.base_url || '',
      auth_style: preset.auth_style || 'bearer',
      default_dialect: preset.default_dialect || '',
      preset_id: preset.id,
      models: (preset.models || []).map((m) => mapPresetModel(m)),
    }),
  );
  void save({ quiet: true });
}

function mapPresetModel(m: {
  id: string;
  label?: string;
  enabled?: boolean;
  reasoning_dialect?: string;
}) {
  return {
    id: m.id,
    label: m.label || m.id,
    enabled: m.enabled ?? true,
    reasoning_dialect: m.reasoning_dialect || '',
  };
}

function applyPresetToProfile(profile: FilmLlmProfile, presetId: string) {
  const preset = llmPresets.value.find((p) => p.id === presetId);
  if (!preset) return;
  profile.label = preset.label;
  profile.protocol = preset.protocol || 'openai';
  profile.base_url = preset.base_url || '';
  profile.auth_style = preset.auth_style || 'bearer';
  profile.default_dialect = preset.default_dialect || '';
  profile.preset_id = preset.id;
  if (preset.models?.length) {
    profile.models = preset.models.map((m) => mapPresetModel(m));
  }
  syncDefaultModel();
  void save({ quiet: true });
}

function normalizeDialectId(raw: string): string {
  const s = String(raw || '').trim();
  if (!s || s === '__infer__' || s === '__inherit__') return '';
  const byId = llmDialects.value.find((d) => d.id === s);
  if (byId) return byId.id;
  const byLabel = llmDialects.value.find((d) => d.label === s);
  if (byLabel) return byLabel.id;
  // i18n sentinel labels
  if (s === $tt('settings.llmDialectInfer') || s === $tt('settings.llmDialectInherit')) return '';
  return s;
}

function setDefaultDialect(profile: FilmLlmProfile, dialect: string) {
  profile.default_dialect = normalizeDialectId(dialect);
  void save({ quiet: true });
}

function setModelDialect(profile: FilmLlmProfile, modelId: string, dialect: string) {
  const m = profile.models.find((x) => x.id.trim() === modelId.trim());
  if (m) m.reasoning_dialect = normalizeDialectId(dialect);
  void save({ quiet: true });
}

function removeProfile(idx: number) {
  if (llmProfiles.value.length <= 1) return;
  llmProfiles.value.splice(idx, 1);
  syncDefaultModel();
  void save({ quiet: true });
}

async function refreshProviderModels(profile: FilmLlmProfile) {
  const key = profile.id || profile.base_url || 'default';
  llmRefreshState[key] = {
    ...(llmRefreshState[key] || {}),
    loading: true,
    error: '',
  };
  try {
    const data = await api.settings.fetchLlmProviderModels({
      profile_id: profile.id,
      protocol: profile.protocol,
      base_url: profile.base_url,
      api_key: profile.api_key,
    });
    llmRefreshState[key] = {
      loading: false,
      error: '',
      items: (data.items || []).map((m) => ({
        id: String(m.id || '').trim(),
        label: String(m.label || m.id || '').trim(),
      })).filter((m) => m.id),
    };
    if (!llmRefreshState[key].items?.length) {
      llmRefreshState[key].error = $tt('settings.llmRefreshModelsEmpty');
      return;
    }
    // Credentials + endpoint validated — persist so refresh replaces explicit save.
    await save({ quiet: true });
  } catch (e: any) {
    llmRefreshState[key] = {
      loading: false,
      error: e?.response?.data?.detail || e?.message || String(e),
      items: llmRefreshState[key]?.items || [],
    };
  }
}

function toggleRemoteModel(
  profile: FilmLlmProfile,
  model: { id: string; label: string },
  selected: boolean,
) {
  const id = String(model.id || '').trim();
  if (!id) return;
  const idx = profile.models.findIndex((m) => m.id.trim() === id);
  if (selected) {
    if (idx >= 0) {
      profile.models[idx].enabled = true;
      if (!profile.models[idx].label) {
        profile.models[idx].label = model.label || id;
      }
    } else {
      profile.models.push({
        id,
        label: model.label || id,
        enabled: true,
        reasoning_dialect: '',
      });
    }
  } else if (idx >= 0) {
    profile.models.splice(idx, 1);
  }
  syncDefaultModel();
  void save({ quiet: true });
}

function resolveModelRef(raw: string): string {
  const s = String(raw || '').trim();
  const opts = enabledModelOptions.value;
  if (s && opts.some((o) => o.value === s)) return s;
  return opts[0]?.value || '';
}

function syncDefaultModel() {
  llmDefaultModel.value = resolveModelRef(llmDefaultModel.value);
}

async function load() {
  loadError.value = '';
  try {
    const data = await api.settings.getFilmSettings();
    genProfiles.value = parseGenProfilesFromSettings(data);
    imgProfiles.value = parseImgProfilesFromSettings(data);
    genDefaultModel.value = data.providers?.generation_default_model || '';
    imgDefaultModel.value = data.providers?.image_default_model || '';
    syncGenDefaultModel();
    syncImgDefaultModel();
    paths.value = data.paths ?? {};

    try {
      const presets = await api.settings.listLlmPresets();
      llmPresets.value = presets.items || [];
      llmDialects.value = presets.reasoning_dialects || [];
      llmProtocols.value = presets.protocols || [];
    } catch {
      loadError.value = '无法加载模型预设，请重试。';
      return;
    }

    llmProfiles.value = (data.providers?.llm_profiles || []).map((p) => newProfile(p));
    llmDefaultModel.value =
      data.providers?.llm_default_model || enabledModelOptions.value[0]?.value || '';
    llmModelParams.value = { ...(data.providers?.llm_model_params || {}) };
    videoModelParams.value = { ...(data.providers?.video_model_params || {}) };
    imageModelParams.value = { ...(data.providers?.image_model_params || {}) };
    llmDefaultContextWindow.value = Number(data.providers?.llm_default_context_window) || 256000;
    llmDefaultMaxOutput.value = Number(data.providers?.llm_default_max_output_tokens) || 128000;
    llmDefaultTemperature.value =
      data.providers?.llm_default_temperature != null
        ? Number(data.providers.llm_default_temperature)
        : 0.35;
    llmDefaultTopP.value =
      data.providers?.llm_default_top_p != null ? Number(data.providers.llm_default_top_p) : 0;
    llmDefaultThinkingMode.value =
      String(data.providers?.llm_default_thinking_mode || 'off').trim() || 'off';
    syncDefaultModel();
  } catch (e: any) {
    loadError.value = e?.response?.data?.detail || e?.message || String(e);
  }
}

function payload(): FilmSettingsPayload {
  const firstModel = enabledModelOptions.value[0]?.value || '';
  const profiles = llmProfiles.value.map((p) => ({
    ...p,
    id: p.id.trim() || `llm-${Date.now().toString(36)}`,
    label: (p.label || '').trim() || p.id,
    protocol: p.protocol || 'openai',
    base_url: (p.base_url || '').trim(),
    api_key: p.api_key ?? '',
    auth_style: p.auth_style || 'bearer',
    default_dialect: p.default_dialect || '',
    preset_id: p.preset_id || '',
    enabled: Boolean(p.enabled),
    models: p.models
      .filter((m) => m.id.trim())
      .map((m) => ({
        id: m.id.trim(),
        label: (m.label || m.id).trim(),
        enabled: Boolean(m.enabled),
        reasoning_dialect: m.reasoning_dialect || '',
      })),
  }));
  return {
    providers: {
      llm_profiles: profiles,
      llm_default_model: llmDefaultModel.value || firstModel,
      llm_default_context_window: llmDefaultContextWindow.value,
      llm_default_max_output_tokens: llmDefaultMaxOutput.value,
      llm_default_temperature: llmDefaultTemperature.value,
      llm_default_top_p: llmDefaultTopP.value,
      llm_default_thinking_mode: llmDefaultThinkingMode.value,
      llm_model_params: { ...llmModelParams.value },
      video_model_params: { ...videoModelParams.value },
      image_model_params: { ...imageModelParams.value },
      generation_profiles: genProfiles.value.map((p) => ({
        id: p.id.trim(),
        label: (p.label || '').trim() || p.id,
        vendor: normalizeGenVendor(p.vendor),
        base_url: (p.base_url || '').trim(),
        api_key: p.api_key ?? '',
        enabled: Boolean(p.enabled),
        models: (p.models || [])
          .filter((m) => m.id?.trim())
          .map((m) => ({
            id: m.id.trim(),
            label: (m.label || m.id).trim(),
            enabled: Boolean(m.enabled),
          })),
      })),
      generation_default_model: genDefaultModel.value || enabledGenModelRefs()[0]?.value || '',
      image_profiles: imgProfiles.value.map((p) => ({
        id: p.id.trim(),
        label: (p.label || '').trim() || p.id,
        vendor: normalizeImgVendor(p.vendor),
        base_url: (p.base_url || '').trim(),
        api_key: p.api_key ?? '',
        enabled: Boolean(p.enabled),
        models: (p.models || [])
          .filter((m) => m.id?.trim())
          .map((m) => ({
            id: m.id.trim(),
            label: (m.label || m.id).trim(),
            enabled: Boolean(m.enabled),
          })),
      })),
      image_default_model: imgDefaultModel.value || enabledImgModelRefs()[0]?.value || '',
    },
  };
}

async function save(opts?: { quiet?: boolean }) {
  saving.value = true;
  saveError.value = '';
  if (!opts?.quiet) saveMsg.value = '';
  try {
    await api.settings.updateFilmSettings(payload());
    if (!opts?.quiet) {
      saveMsg.value = $tt('settings.saveProvidersOk');
      toast.success($tt('settings.saveProvidersOk'));
    }
    await load();
  } catch (e: any) {
    saveError.value = e?.response?.data?.detail || e?.message || String(e);
  } finally {
    saving.value = false;
  }
}

async function refreshProviderCatalog(
  profile: FilmGenProfile,
  media: 'video' | 'image',
  state: Record<string, { loading?: boolean; error?: string; items?: Array<{ id: string; label: string }> }>,
  onSync: () => void,
  okKey: string,
) {
  const id = String(profile.id || '').trim();
  if (!id) return;
  state[id] = { ...(state[id] || {}), loading: true, error: '' };
  try {
    await save({ quiet: true });
    // Make has a real media tag — pass it. Cloud catalogs / untyped vendor lists:
    // omit media so everything is shown; user enables what they want.
    const params: Record<string, unknown> = { provider: id };
    if (normalizeGenVendor(profile.vendor) === 'danmo-make' || normalizeImgVendor(profile.vendor) === 'danmo-make') {
      params.media = media;
    }
    const data = (await api.models.list(params)) as {
      items?: Array<Record<string, unknown>>;
    };
    const items = (data.items || [])
      .map((row) => {
        let mid = String(row.id || '').trim();
        if (mid.includes('/')) mid = mid.slice(mid.indexOf('/') + 1);
        if (!mid) return null;
        const label = String(row.label || mid).trim() || mid;
        return { id: mid, label };
      })
      .filter((x): x is { id: string; label: string } => Boolean(x));
    state[id] = { loading: false, error: '', items };
    if (!items.length) {
      state[id].error = $tt('settings.llmRefreshModelsEmpty');
      toast.error($tt('settings.llmRefreshModelsEmpty'));
      return;
    }
    const prevOn = new Set((profile.models || []).filter((m) => m.enabled).map((m) => m.id));
    profile.models = items.map((m) => ({
      id: m.id,
      label: m.label,
      enabled: prevOn.has(m.id),
    }));
    onSync();
    await save({ quiet: true });
    toast.success($tt(okKey, { n: items.length }));
  } catch (e: any) {
    const msg = e?.response?.data?.detail || e?.message || String(e);
    state[id] = { ...(state[id] || {}), loading: false, error: msg };
    toast.error(msg);
  }
}

async function refreshGenModels(profile: FilmGenProfile) {
  await refreshProviderCatalog(
    profile,
    'video',
    genRefreshState,
    syncGenDefaultModel,
    'settings.genRefreshModelsOk',
  );
}

async function refreshImgModels(profile: FilmGenProfile) {
  await refreshProviderCatalog(
    profile,
    'image',
    imgRefreshState,
    syncImgDefaultModel,
    'settings.imgRefreshModelsOk',
  );
}

onMounted(async () => {
  await load();
});
</script>

<style scoped>
.settings-page--rail {
  display: flex;
  flex-direction: column;
  width: 100%;
  min-height: 0;
  overflow-y: auto;
  box-sizing: border-box;
}

.settings-hero { padding: 32px 4px 24px; }
.settings-eyebrow { margin: 0; color: var(--film-accent); font-size: 11px; letter-spacing: .16em; text-transform: uppercase; }
.settings-hero h1 { margin: 8px 0; font-family: var(--dq-font-serif, var(--dq-font-sans)); font-size: clamp(28px, 3.5vw, 40px); font-weight: 600; line-height: 1.1; letter-spacing: -.035em; }
.settings-hero > p:last-child { margin: 0; color: var(--dq-label-secondary); font-size: 13px; }

.settings-nav {
  display: flex;
  gap: 24px;
  margin: 0 0 24px;
  padding: 0 4px;
  border-bottom: 1px solid var(--film-line);
}

.settings-nav__item {
  position: relative;
  padding: 12px 0 14px;
  border: 0;
  border-radius: 0;
  background: transparent;
  color: var(--dq-label-secondary);
  cursor: pointer;
  font-family: inherit;
  font-size: 13px;
}
.settings-nav__item:hover { color: var(--dq-label-primary); }
.settings-nav__item--active { color: var(--film-accent); font-weight: 600; }
.settings-nav__item--active::after { content: ''; position: absolute; right: 0; bottom: -1px; left: 0; height: 2px; background: var(--film-accent); }

.settings-content {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  padding: 0 4px 24px;
  box-sizing: border-box;
}

.settings-content__body { flex: 1; min-width: 0; padding-bottom: 16px; }

.settings-content :deep(.lv-step-save) {
  margin-top: 4px;
  padding: 14px 2px;
  border-top-color: var(--film-line);
}

.settings-content :deep(.lv-step-save__hint) { max-width: 520px; }
.settings-content :deep(.lv-step-save__status) { max-width: 160px; }
.settings-content :deep(.lv-step-save__actions .dq-btn[type='button']) { min-height: 32px; }
.settings-content :deep(.lv-step-save__actions .dq-btn--text:last-child) { padding: 6px 14px; border: 1px solid var(--film-accent); border-radius: 7px; background: var(--film-accent); color: white; }

.settings-provider-drawer__body {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 4px 0 8px;
}

.settings-provider-drawer__hint {
  margin: 0;
  font-size: 13px;
  line-height: 1.45;
  color: var(--dq-label-secondary);
}

.settings-provider-drawer__field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.settings-provider-drawer__label {
  font-size: 12px;
  font-weight: 600;
  color: var(--dq-label-secondary);
}

.settings-provider-drawer__select {
  width: 100%;
}

.settings-provider-drawer__meta {
  margin: -8px 0 0;
  font-size: 12px;
  line-height: 1.4;
  color: var(--dq-label-tertiary);
  word-break: break-all;
}

.settings-provider-drawer__actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 8px;
}

.settings-panel__error {
  margin: 0 0 12px;
  color: var(--dq-danger, #ff453a);
  font-size: 13px;
}
</style>

<style>
/* One Apple Settings-style grouped surface for every Film settings tab. */
.settings-page--rail .settings-grouped-form,
.settings-page--rail .dq-pref-pane.settings-pref-pane-form {
  border: 1px solid var(--dq-border-subtle);
  border-radius: 10px;
  background: var(--dq-surface-elevated);
  box-shadow: none;
  overflow: hidden;
}

.settings-page--rail .dq-pref-pane.settings-pref-pane-form .dq-pref-row {
  min-height: 52px;
  padding: 12px 18px;
  gap: 16px 24px;
}

.settings-page--rail .dq-pref-pane.settings-pref-pane-form .dq-pref-row + .dq-pref-row {
  border-top: 1px solid var(--dq-border-subtle);
}

.settings-page--rail .dq-pref-row__label { flex: 0 0 148px; font-size: 13px; }
.settings-page--rail .dq-pref-row__content { flex-direction: row; align-items: center; justify-content: flex-end; }
.settings-page--rail .dq-pref-row__content > .dq-input,
.settings-page--rail .dq-pref-row__content > .dq-select { width: min(100%, 480px); }
.settings-page--rail .dq-pref-row__content > .dq-input input,
.settings-page--rail .dq-pref-row__content > .dq-input textarea { text-align: left; }
.settings-page--rail .dq-pref-row__content > .film-page__path { max-width: 100%; overflow-wrap: anywhere; text-align: right; font-family: var(--dq-font-sans); font-size: 12px; color: var(--dq-label-secondary); }

.settings-panel {
  display: flex;
  flex-direction: column;
  gap: 24px;
  width: 100%;
  max-width: 100%;
}

.settings-panel__head { margin-bottom: -10px; }
.settings-panel__head h2 { margin: 0 0 4px; font-size: 18px; font-weight: 600; color: var(--dq-label-primary); }
.settings-panel__head p { margin: 0; font-size: 12px; line-height: 1.5; color: var(--dq-label-secondary); }
.settings-group-heading { display: flex; justify-content: space-between; align-items: center; gap: 16px; min-height: 62px; padding: 10px 18px; border-bottom: 1px solid var(--dq-border-subtle); background: color-mix(in srgb, var(--dq-fill-secondary) 36%, var(--dq-surface-elevated)); box-sizing: border-box; }
.settings-group-heading__identity { min-width: 0; }
.settings-group-heading h3 { margin: 0 0 3px; font-size: 14px; font-weight: 600; line-height: 1.35; color: var(--dq-label-primary); }
.settings-group-heading p { margin: 0; color: var(--dq-label-tertiary); font-size: 11px; line-height: 1.4; overflow-wrap: anywhere; }
.settings-group-heading__delete { flex: none; margin-right: -8px; color: var(--dq-danger); }
.settings-group-heading__delete:disabled { color: var(--dq-label-tertiary); }

.settings-panel__head--row { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.settings-panel__actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 4px; }
.settings-panel__ok { margin: 0; font-size: 13px; color: var(--dq-success, #30d158); }
.settings-panel__error { margin: 0; font-size: 12px; color: var(--dq-danger, #ff453a); }
.settings-panel__hint { margin: 0; font-size: 11px; line-height: 1.55; color: var(--dq-label-tertiary); }
.settings-page--rail .film-llm-models > .settings-panel__error { padding: 10px 18px; }
.settings-page--rail .film-llm-models > .settings-panel__hint { padding: 14px 18px; }

.film-llm-default { margin: 0; }
.film-llm-card { display: block; margin: 0; }
.film-llm-card + .film-llm-card { margin-top: 4px; }
.film-llm-card__connection { background: var(--dq-surface-elevated); }
.film-llm-models { margin: 0; border: 0; border-top: 1px solid var(--dq-border-subtle); background: var(--dq-surface-elevated); overflow: hidden; }
.film-llm-models__head { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-height: 54px; margin: 0; padding: 10px 18px; border-bottom: 1px solid var(--dq-border-subtle); font-size: 13px; font-weight: 550; color: var(--dq-label-primary); }
.film-llm-models__copy { min-width: 0; }
.film-llm-models__copy > .settings-panel__hint { margin-top: 3px; }
.film-llm-models__head > .dq-btn { flex: none; margin-right: -8px; }
.film-llm-catalog { max-height: none; overflow: visible; }
.film-llm-catalog__row { min-height: 50px; padding: 8px 18px; gap: 16px; box-sizing: border-box; }
.film-llm-catalog__row + .film-llm-catalog__row { border-top: 1px solid var(--dq-border-subtle); }
.film-llm-catalog__meta { flex: 1; min-width: 0; }
.film-llm-catalog__label { font-size: 13px; line-height: 1.35; }
.film-llm-catalog__id { font-size: 11px; line-height: 1.35; }
.film-llm-catalog__controls { max-width: 50%; }
.film-llm-catalog__dialect { min-width: 160px; }

@media (max-width: 720px) {
  .settings-page--rail { padding: 0 16px; }
  .settings-hero { padding-top: 24px; }
  .settings-nav { gap: 20px; overflow-x: auto; }
  .settings-nav__item { flex: none; white-space: nowrap; }
  .settings-content :deep(.lv-step-save) { align-items: flex-start; flex-direction: column; }
  .settings-content :deep(.lv-step-save__hint) { max-width: 100%; }
  .settings-content :deep(.lv-step-save__actions) { justify-content: flex-start; }
  .settings-page--rail .dq-pref-pane.settings-pref-pane-form .dq-pref-row { align-items: flex-start; flex-direction: column; gap: 8px; padding: 12px 14px; }
  .settings-page--rail .dq-pref-row__label { flex: none; width: 100%; }
  .settings-page--rail .dq-pref-row__content { width: 100%; justify-content: flex-start; }
  .settings-page--rail .dq-pref-row__content > .film-page__path { text-align: left; }
  .settings-group-heading__delete { margin-right: -6px; }
  .film-llm-models__head { align-items: flex-start; padding: 10px 14px; }
  .film-llm-catalog__row { align-items: flex-start; padding: 8px 14px; }
  .film-llm-catalog__controls { max-width: 55%; }
  .film-llm-catalog__dialect { min-width: 0; width: 160px; }
}
</style>
