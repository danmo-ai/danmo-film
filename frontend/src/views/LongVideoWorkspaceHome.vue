<template>
  <div class="film-library">
    <main class="film-library__content">
      <section class="film-library__intro">
        <div>
          <span class="film-eyebrow">{{ $tt('video.filmWorkspaceKicker') }}</span>
          <h1>{{ $tt('video.filmLibraryTitle') }}</h1>
          <p>{{ $tt('video.filmLibraryLead') }}</p>
        </div>
        <button class="film-button film-button--primary film-library__create" type="button" @click="createOpen = true">
          <DqIcon :size="16"><Plus /></DqIcon>
          {{ $tt('video.filmCreateSeriesTitle') }}
        </button>
      </section>

      <section class="film-library__collection">
        <div v-if="projects.length" class="film-library__toolbar">
          <div class="film-library__collection-title">
            <h2>{{ $tt('video.filmAllProjects') }}</h2>
            <span>{{ filteredProjects.length }}</span>
          </div>
          <label class="film-library__search">
            <DqIcon :size="15"><Search /></DqIcon>
            <input
              v-model="query"
              type="search"
              :placeholder="$tt('video.filmSearchProjects')"
              :aria-label="$tt('video.filmSearchProjects')"
            />
          </label>
        </div>

        <div v-if="loading" class="film-library__grid" aria-label="loading projects">
          <div v-for="i in 3" :key="i" class="film-project-card film-project-card--skeleton">
            <span class="film-project-card__skeleton-cover" />
            <span class="film-project-card__skeleton-line" />
            <span class="film-project-card__skeleton-line film-project-card__skeleton-line--short" />
          </div>
        </div>

        <div v-else-if="loadError" class="film-library__notice" role="alert">
          <span class="film-library__notice-mark">!</span>
          <div>
            <h3>{{ $tt('video.filmLibraryLoadFailed') }}</h3>
            <p>{{ loadError }}</p>
            <button class="film-button" type="button" @click="load">{{ $tt('video.filmRetry') }}</button>
          </div>
        </div>

        <div v-else-if="!projects.length" class="film-library__empty">
          <h2>{{ $tt('video.filmEmptyTitle') }}</h2>
          <p>{{ $tt('video.filmEmptyLead') }}</p>
          <button class="film-button film-button--primary" type="button" @click="createOpen = true">
            <DqIcon :size="16"><Plus /></DqIcon>
            {{ $tt('video.filmCreateSeriesTitle') }}
          </button>
        </div>

        <div v-else-if="!filteredProjects.length" class="film-library__notice">
          <p>{{ $tt('video.filmSearchEmpty') }}</p>
          <button class="film-button" type="button" @click="query = ''">{{ $tt('video.filmSearchClear') }}</button>
        </div>

        <div v-else class="film-library__grid">
          <article
            v-for="(project, index) in filteredProjects"
            :key="project.id"
            class="film-project-card"
            tabindex="0"
            role="link"
            :aria-label="project.title"
            @click="openProject(project.id)"
            @keydown.enter="openProject(project.id)"
            @keydown.space.prevent="openProject(project.id)"
          >
            <div class="film-project-card__cover" :class="`film-project-card__cover--${index % 4}`">
              <span class="film-project-card__series">{{ $tt('video.filmSeries') }}</span>
              <span class="film-project-card__cover-title">{{ project.title }}</span>
              <span class="film-project-card__cover-count">
                {{ $tt('video.longVideoSeriesEpisodeCount', { n: project.episode_count }) }}
              </span>
            </div>
            <div class="film-project-card__body">
              <div>
                <h3>{{ project.title }}</h3>
                <p v-if="project.incompatible" class="film-project-card__legacy">
                  {{ $tt('video.novelLegacyIncompatible') }}
                </p>
                <p v-else>{{ $tt('video.filmUpdatedAt', { time: formatUpdated(project.updated_at) }) }}</p>
              </div>
              <div class="film-project-card__actions">
                <button
                  v-if="!project.incompatible"
                  class="film-project-card__adapt"
                  type="button"
                  @click.stop="openNovelAdaptation(project.id)"
                  @keydown.enter.stop
                >
                  {{ $tt('video.novelAdaptEntry') }}
                </button>
                <span class="film-project-card__cta">{{ $tt('video.filmOpenProject') }}</span>
              </div>
            </div>
          </article>

          <button class="film-project-card film-project-card--new" type="button" @click="createOpen = true">
            <span class="film-project-card--new__icon"><DqIcon :size="20"><Plus /></DqIcon></span>
            <strong>{{ $tt('video.filmCreateSeriesTitle') }}</strong>
            <span>{{ $tt('video.filmCreateSeriesShort') }}</span>
          </button>
        </div>
      </section>
    </main>

    <DqDialog
      v-model:open="createOpen"
      :title="$tt('video.filmCreateSeriesTitle')"
      width="min(460px, 92vw)"
      class="film-create-dialog"
    >
      <form class="film-create-dialog__form" @submit.prevent="createSeries">
        <p>{{ $tt('video.filmCreateSeriesLead') }}</p>
        <label>
          <span>{{ $tt('video.longVideoSeriesNameLabel') }}</span>
          <input
            ref="titleInput"
            v-model="title"
            class="dq-input"
            :placeholder="$tt('video.longVideoNewSeriesTitlePrompt')"
            maxlength="100"
          />
        </label>
        <p v-if="createError" class="film-create-dialog__error" role="alert">{{ createError }}</p>
        <div class="film-create-dialog__actions">
          <DqButton type="text" :disabled="creating" @click="createOpen = false">{{ $tt('common.cancel') }}</DqButton>
          <DqButton type="primary" :loading="creating" :disabled="!title.trim()" @click="createSeries">
            {{ $tt('video.filmCreateAndOpen') }}
          </DqButton>
        </div>
      </form>
    </DqDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { Plus, Search } from '@danqing/dq-shell';
import { api } from '@/utils/api';
import { $tt } from '@/utils/i18n';
import type { LongVideoSeriesSummary } from '@/types';
import { defaultSeriesState } from '@/utils/longVideoSeries';
import { useLongVideoRegistry } from '@/composables/useLongVideoRegistry';

const router = useRouter();
const { locale } = useI18n();
const { loadRegistry } = useLongVideoRegistry();
const projects = ref<LongVideoSeriesSummary[]>([]);
const loading = ref(true);
const loadError = ref('');
const query = ref('');
const createOpen = ref(false);
const title = ref('');
const titleInput = ref<HTMLInputElement | null>(null);
const creating = ref(false);
const createError = ref('');

const filteredProjects = computed(() => {
  const q = query.value.trim().toLocaleLowerCase();
  if (!q) return projects.value;
  return projects.value.filter((p) => p.title.toLocaleLowerCase().includes(q));
});

function formatUpdated(iso: string): string {
  try {
    return new Intl.DateTimeFormat(locale.value === 'zh' ? 'zh-CN' : 'en-US', {
      month: 'short', day: 'numeric',
    }).format(new Date(iso));
  } catch {
    return '';
  }
}

function openProject(seriesId: string) {
  void router.push({ name: 'long_video_series', params: { seriesId } });
}

function openNovelAdaptation(seriesId: string) {
  void router.push({ name: 'long_video_novel_adaptation', params: { seriesId } });
}

async function load() {
  loading.value = true;
  loadError.value = '';
  try {
    projects.value = await api.longVideo.listSeries(100);
  } catch (e: unknown) {
    projects.value = [];
    loadError.value = e instanceof Error ? e.message : String(e);
  } finally {
    loading.value = false;
  }
}

async function createSeries() {
  const name = title.value.trim();
  if (!name || creating.value) return;
  creating.value = true;
  createError.value = '';
  try {
    const created = await api.longVideo.createSeries({
      title: name,
      state: defaultSeriesState(),
    });
    createOpen.value = false;
    title.value = '';
    openProject(created.id);
  } catch (e: unknown) {
    createError.value = e instanceof Error ? e.message : String(e);
  } finally {
    creating.value = false;
  }
}

watch(createOpen, async (open) => {
  if (!open) return;
  createError.value = '';
  await nextTick();
  titleInput.value?.focus();
});

onMounted(async () => {
  await Promise.all([loadRegistry(), load()]);
});
</script>

<style scoped>
.film-library {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  background: var(--film-canvas, var(--dq-bg-page));
  color: var(--dq-label-primary);
}

.film-library__content {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  width: 100%;
  margin: 0;
  padding: clamp(32px, 5vh, 56px) 4px 24px;
  box-sizing: border-box;
}

.film-library__intro {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 24px;
  padding-bottom: 28px;
}

.film-eyebrow {
  display: block;
  margin-bottom: 12px;
  color: var(--film-accent);
  font-size: 11px;
  font-weight: 650;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}

.film-library__intro h1 {
  margin: 0 0 10px;
  font-size: clamp(28px, 3.2vw, 40px);
  font-weight: 600;
  line-height: 1.15;
  letter-spacing: -0.04em;
}

.film-library__intro p {
  margin: 0;
  color: var(--dq-label-secondary);
  font-size: 13px;
  line-height: 1.7;
}

.film-library__create {
  flex-shrink: 0;
}

.film-library__collection {
  padding-top: 8px;
}

.film-library__toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}

.film-library__collection-title {
  display: flex;
  align-items: center;
  gap: 8px;
}

.film-library__collection-title h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
}

.film-library__collection-title > span {
  color: var(--dq-label-tertiary);
  font-size: 12px;
}

.film-library__search {
  display: flex;
  align-items: center;
  gap: 8px;
  width: min(240px, 48vw);
  padding: 8px 12px;
  border: 1px solid var(--film-line);
  border-radius: 8px;
  background: var(--film-panel);
  color: var(--dq-label-tertiary);
}

.film-library__search:focus-within {
  border-color: color-mix(in srgb, var(--film-accent) 40%, transparent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--film-accent) 8%, transparent);
}

.film-library__search input {
  width: 100%;
  min-width: 0;
  padding: 0;
  border: none;
  outline: none;
  background: transparent;
  box-shadow: none;
  color: var(--dq-label-primary);
  font-size: 12px;
}

.film-library__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 18px;
}

.film-project-card {
  min-width: 0;
  padding: 0;
  overflow: hidden;
  border: 1px solid var(--film-line);
  border-radius: 14px;
  background: var(--film-panel);
  color: var(--dq-label-primary);
  text-align: left;
  cursor: pointer;
  transition: transform 0.18s ease, border-color 0.18s ease;
}

.film-project-card:hover,
.film-project-card:focus-visible {
  border-color: color-mix(in srgb, var(--film-accent) 35%, transparent);
  transform: translateY(-2px);
  outline: none;
}

.film-project-card__cover {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  height: 148px;
  padding: 18px;
  overflow: hidden;
  background: linear-gradient(145deg, #1a2e29 0%, #243d36 55%, #3d2a1f 130%);
  color: #edf3ee;
  box-sizing: border-box;
}

.film-project-card__cover--1 {
  background: linear-gradient(145deg, #2a2420 0%, #4a3a32 70%, #1f2e2a 130%);
}

.film-project-card__cover--2 {
  background: linear-gradient(145deg, #1e2430 0%, #334056 70%, #2a3832 130%);
}

.film-project-card__cover--3 {
  background: linear-gradient(145deg, #2c281f 0%, #564832 70%, #24332e 130%);
}

.film-project-card__series {
  position: absolute;
  top: 16px;
  left: 18px;
  font-size: 10px;
  letter-spacing: 0.14em;
  text-transform: uppercase;
  opacity: 0.7;
}

.film-project-card__cover-title {
  position: relative;
  display: -webkit-box;
  overflow: hidden;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  font-size: 22px;
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.02em;
}

.film-project-card__cover-count {
  position: relative;
  margin-top: 8px;
  font-size: 11px;
  opacity: 0.7;
}

.film-project-card__body {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 16px;
}

.film-project-card__body > div {
  min-width: 0;
}

.film-project-card__body h3 {
  margin: 0 0 4px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  font-weight: 550;
}

.film-project-card__body p {
  margin: 0;
  color: var(--dq-label-tertiary);
  font-size: 11px;
}

.film-project-card__cta {
  flex-shrink: 0;
  color: var(--film-accent);
  font-size: 12px;
  font-weight: 600;
}

.film-project-card__actions {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 6px;
  flex-shrink: 0;
}

.film-project-card__adapt {
  padding: 4px 10px;
  border: 1px solid color-mix(in srgb, var(--film-accent) 40%, transparent);
  border-radius: 6px;
  background: transparent;
  color: var(--film-accent);
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
}

.film-project-card__adapt:hover {
  background: color-mix(in srgb, var(--film-accent) 10%, transparent);
}

.film-project-card__legacy {
  color: var(--dq-danger);
}

.film-project-card--new {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 220px;
  border-style: dashed;
  background: transparent;
  color: var(--dq-label-tertiary);
  font-size: 12px;
}

.film-project-card--new:hover {
  background: color-mix(in srgb, var(--film-accent) 5%, transparent);
  color: var(--film-accent);
}

.film-project-card--new strong {
  color: var(--dq-label-secondary);
  font-size: 13px;
  font-weight: 500;
}

.film-project-card--new__icon {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  margin-bottom: 4px;
  border: 1px solid var(--film-line);
  border-radius: 50%;
  background: var(--film-panel);
}

.film-library__empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  max-width: 420px;
  margin: 8vh auto 0;
  text-align: center;
}

.film-library__empty h2 {
  margin: 0 0 12px;
  font-size: 24px;
  font-weight: 550;
  letter-spacing: -0.025em;
}

.film-library__empty > p {
  max-width: 340px;
  margin: 0 0 20px;
  color: var(--dq-label-secondary);
  font-size: 13px;
  line-height: 1.7;
}

.film-library__notice {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 16px;
  min-height: 180px;
  padding: 24px;
  color: var(--dq-label-secondary);
  font-size: 13px;
}

.film-library__notice-mark {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  border: 1px solid color-mix(in srgb, var(--dq-danger) 25%, transparent);
  border-radius: 50%;
  color: var(--dq-danger);
  font-size: 18px;
}

.film-library__notice h3 {
  margin: 0 0 6px;
  font-size: 14px;
  color: var(--dq-label-primary);
}

.film-library__notice p {
  max-width: 420px;
  margin: 0 0 14px;
  overflow-wrap: anywhere;
  line-height: 1.7;
}

.film-project-card--skeleton {
  pointer-events: none;
}

.film-project-card__skeleton-cover,
.film-project-card__skeleton-line {
  display: block;
  background: var(--film-hover);
  animation: film-skeleton 1.4s ease-in-out infinite alternate;
}

.film-project-card__skeleton-cover {
  height: 148px;
}

.film-project-card__skeleton-line {
  height: 10px;
  margin: 16px 16px 0;
  border-radius: 4px;
}

.film-project-card__skeleton-line--short {
  width: 40%;
  margin-top: 10px;
  margin-bottom: 16px;
}

@keyframes film-skeleton {
  to { opacity: 0.45; }
}

@media (max-width: 720px) {
  .film-library__intro {
    align-items: flex-start;
    flex-direction: column;
  }

  .film-library__toolbar {
    flex-direction: column;
    align-items: stretch;
  }

  .film-library__search {
    width: 100%;
  }
}
</style>
