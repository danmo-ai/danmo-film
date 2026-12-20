<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { Film } from '@danqing/dq-shell';

defineProps<{
  activePage: string;
}>();

const emit = defineEmits<{
  (e: 'navigate', page: string): void;
}>();

const { t } = useI18n();

interface NavItem {
  id: string;
  label: string;
}

const items = computed((): NavItem[] => [
  { id: 'long_video_create', label: t('nav.library') },
  { id: 'previz_worlds', label: t('nav.previz_worlds') },
  { id: 'model_logs', label: t('nav.model_logs') },
  { id: 'task_logs', label: t('nav.task_logs') },
]);

function go(item: NavItem) {
  emit('navigate', item.id);
}
</script>

<template>
  <div class="dq-sidebar-nav">
    <button
      type="button"
      class="dq-sidebar-nav__brand-link"
      :aria-label="t('video.filmAllSeries')"
      @click="emit('navigate', 'long_video_create')"
    >
      <span class="dq-sidebar-nav__brand" aria-hidden="true">
        <DqIcon :size="17"><Film /></DqIcon>
      </span>
      <span class="dq-sidebar-nav__wordmark">{{ t('app.name') }}</span>
    </button>

    <nav
      class="dq-sidebar-nav__group"
      role="navigation"
      :aria-label="t('nav.main')"
    >
      <button
        v-for="item in items"
        :key="item.id"
        type="button"
        class="dq-sidebar-nav__item"
        :class="{ 'is-active': activePage === item.id }"
        :aria-current="activePage === item.id ? 'page' : undefined"
        @click="go(item)"
      >
        {{ item.label }}
      </button>
      <button
        type="button"
        class="dq-sidebar-nav__item dq-sidebar-nav__item--settings"
        :class="{ 'is-active': activePage === 'settings' }"
        :aria-current="activePage === 'settings' ? 'page' : undefined"
        @click="emit('navigate', 'settings')"
      >
        {{ t('nav.settings') }}
      </button>
    </nav>
  </div>
</template>

<style scoped>
.dq-sidebar-nav {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  width: 100%;
  min-width: 0;
}

.dq-sidebar-nav__brand-link {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  min-height: 36px;
  padding: 0;
  border: 0;
  border-radius: var(--film-radius-sm);
  background: transparent;
  color: var(--dq-label-primary);
  cursor: pointer;
}

.dq-sidebar-nav__brand {
  display: grid;
  place-items: center;
  width: 34px;
  height: 34px;
  border-radius: var(--film-radius-sm);
  background: var(--dq-label-primary);
  color: var(--film-panel);
  flex-shrink: 0;
}

.dq-sidebar-nav__wordmark {
  color: var(--dq-label-primary);
  font-size: var(--film-text-md);
  font-weight: 650;
  letter-spacing: -0.02em;
  white-space: nowrap;
}

.dq-sidebar-nav__group {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.dq-sidebar-nav__item {
  position: relative;
  min-height: 36px;
  padding: 7px 12px;
  border: 0;
  border-radius: var(--film-radius-sm);
  background: transparent;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-sm);
  font-weight: 500;
  cursor: pointer;
  transition: color 150ms ease, background-color 150ms ease;
}

.dq-sidebar-nav__item:hover {
  background: color-mix(in srgb, var(--film-accent) 5%, transparent);
  color: var(--dq-label-primary);
}

.dq-sidebar-nav__item.is-active {
  background: transparent;
  color: var(--film-accent);
  font-weight: 650;
}

.dq-sidebar-nav__item.is-active::after {
  content: '';
  position: absolute;
  right: 12px;
  bottom: 1px;
  left: 12px;
  height: 2px;
  border-radius: var(--film-radius-xs);
  background: var(--film-accent);
}

.dq-sidebar-nav__item:focus-visible,
.dq-sidebar-nav__brand-link:focus-visible {
  outline: 2px solid color-mix(in srgb, var(--film-accent) 50%, transparent);
  outline-offset: 3px;
}

@media (max-width: 600px) {
  .dq-sidebar-nav { gap: 12px; }
  .dq-sidebar-nav__wordmark { display: none; }
  .dq-sidebar-nav__group { gap: 0; }
  .dq-sidebar-nav__item { padding-right: 9px; padding-left: 9px; font-size: var(--film-text-2xs); }
}
</style>
