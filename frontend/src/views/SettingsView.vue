<template>
  <div class="settings-page settings-page--rail">
    <FilmPageHeader
      :eyebrow="$tt('settings.eyebrow')"
      :title="$tt('settings.heroTitle')"
      :lead="$tt('settings.heroLead')"
    />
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
        <SettingsModelsPanel v-else />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { $tt } from '@/utils/i18n';
import { api } from '@/utils/api';
import { DQ_STORAGE, getItem, setItem } from '@/utils/storage';
import FilmPageHeader from '@/components/shell/FilmPageHeader.vue';
import SettingsGeneralPanel from '@/components/settings/SettingsGeneralPanel.vue';
import SettingsModelsPanel from '@/components/settings/SettingsModelsPanel.vue';

type SectionId = 'general' | 'models';

const navItems = [
  { id: 'general' as SectionId, labelKey: 'settings.general' },
  { id: 'models' as SectionId, labelKey: 'settings.modelsTitle' },
];

function readStoredSection(): SectionId {
  const raw = String(getItem(DQ_STORAGE.SETTINGS_TAB) || '').trim();
  if (raw === 'general') return 'general';
  return 'models';
}

const activeSection = ref<SectionId>(readStoredSection());
const loadError = ref('');
const paths = ref<Record<string, string>>({});

watch(activeSection, (id) => {
  setItem(DQ_STORAGE.SETTINGS_TAB, id);
});

const PATH_LABEL_KEYS: Record<string, string> = {
  assets_root: 'settings.pathAssetsRoot',
  film_db: 'settings.pathFilmDb',
  settings_file: 'settings.pathSettingsFile',
  user_data_dir: 'settings.pathUserDataDir',
  workspace_dir: 'settings.pathWorkspaceDir',
};

const pathRows = computed(() =>
  Object.entries(paths.value).map(([key, value]) => ({
    key,
    value,
    label: PATH_LABEL_KEYS[key] ? $tt(PATH_LABEL_KEYS[key]) : key,
  })),
);

onMounted(async () => {
  try {
    const data = await api.settings.getFilmSettings();
    paths.value = data.paths ?? {};
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : String(err);
  }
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
.settings-nav {
  display: flex;
  gap: 28px;
  margin: 8px 0 20px;
}
.settings-nav__item {
  position: relative;
  border: 0;
  background: transparent;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-sm);
  padding: 12px 0 14px;
  cursor: pointer;
}
.settings-nav__item--active { color: var(--film-accent); font-weight: 600; }
.settings-nav__item--active::after {
  content: '';
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  height: 2px;
  background: var(--film-accent);
}
.settings-content { flex: 1; min-width: 0; padding: 0 4px 32px; }
.settings-content__body { flex: 1; min-width: 0; padding-bottom: 20px; }
.settings-panel__error { margin: 0 0 12px; color: var(--dq-danger); font-size: var(--film-text-sm); }
</style>

<style>
.settings-page--rail .settings-grouped-form,
.settings-page--rail .dq-pref-pane.settings-pref-pane-form {
  border: 1px solid var(--dq-border-subtle);
  border-radius: var(--film-radius-md);
  background: var(--dq-surface-elevated);
  overflow: hidden;
}
.settings-page--rail .dq-pref-pane.settings-pref-pane-form .dq-pref-row {
  min-height: 54px;
  padding: 12px 20px;
  gap: 16px 28px;
}
.settings-page--rail .dq-pref-pane.settings-pref-pane-form .dq-pref-row + .dq-pref-row {
  border-top: 1px solid var(--dq-border-subtle);
}
.film-llm-card__connection { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 32px; }
.film-llm-card__connection > .dq-pref-row { border-top: 1px solid var(--dq-border-subtle); }
.settings-panel { display: flex; flex-direction: column; gap: 16px; width: 100%; }
.settings-panel__head { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: start; gap: 2px 16px; }
.settings-panel__head h2 { margin: 0 0 4px; font-size: var(--film-text-lg); font-weight: 600; }
.settings-panel__head p { margin: 0; font-size: var(--film-text-xs); color: var(--dq-label-secondary); }
.settings-head-actions { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 8px; }
.settings-group-heading { display: flex; justify-content: space-between; align-items: center; gap: 16px; min-height: 62px; padding: 14px 20px; border-bottom: 1px solid var(--dq-border-subtle); }
.settings-group-heading h3 { margin: 0 0 3px; font-size: var(--film-text); font-weight: 600; }
.settings-group-heading p { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.film-llm-models { border-top: 1px solid var(--dq-border-subtle); }
.film-llm-models__head { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 12px 20px; }
.film-llm-catalog__row { justify-content: space-between; }
.film-llm-catalog__row .dq-pref-row__label {
  flex: 1 1 auto !important;
  min-width: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.film-llm-catalog__row .dq-pref-row__content {
  flex: 0 0 auto !important;
  width: auto !important;
  justify-content: flex-end !important;
}
.settings-panel__hint { margin: 0; padding: 12px 20px; font-size: var(--film-text-2xs); color: var(--dq-label-tertiary); }
.settings-panel__ok { margin: 0; font-size: var(--film-text-sm); color: var(--dq-success, #30d158); }
.settings-provider-drawer__body { display: flex; flex-direction: column; gap: 16px; }
.settings-provider-drawer__hint { margin: 0; color: var(--dq-label-secondary); font-size: var(--film-text-sm); }
.settings-provider-drawer__actions { display: flex; justify-content: flex-end; gap: 8px; }
@media (max-width: 1180px) {
  .film-llm-card__connection { grid-template-columns: minmax(0, 1fr); }
}
</style>
