<template>
  <div class="novel-adapt">
    <header class="novel-adapt__header">
      <div>
        <span class="film-eyebrow">{{ seriesTitle }}</span>
        <h1>{{ $tt('video.novelWorkspaceTitle') }}</h1>
        <p>{{ $tt('video.novelWorkspaceLead') }}</p>
      </div>
      <button class="film-button" type="button" @click="backToSeries">
        {{ $tt('common.back') }}
      </button>
    </header>

    <p v-if="error" class="novel-adapt__error" role="alert">{{ error }}</p>
    <p v-if="notice" class="novel-adapt__notice">{{ notice }}</p>

    <nav class="novel-adapt__steps">
      <button
        v-for="(step, i) in steps"
        :key="step"
        type="button"
        class="novel-adapt__step"
        :class="{ 'novel-adapt__step--active': activeStep === i }"
        @click="activeStep = i"
      >
        {{ $tt(step) }}
      </button>
    </nav>

    <!-- 1. Chapters -->
    <section v-if="activeStep === 0" class="novel-adapt__panel">
      <h2>{{ $tt('video.novelImportTitle') }}</h2>
      <label class="novel-adapt__field">
        <span>{{ $tt('video.novelNovelTitle') }}</span>
        <input v-model="novelTitle" class="dq-input" maxlength="100" />
      </label>
      <textarea
        v-model="novelText"
        class="novel-adapt__textarea"
        rows="12"
        :placeholder="$tt('video.novelImportPlaceholder')"
      />
      <div class="novel-adapt__row">
        <button class="film-button film-button--primary" type="button" :disabled="busy || !novelText.trim()" @click="importSource">
          {{ $tt('video.novelImportButton') }}
        </button>
        <label class="film-button novel-adapt__file">
          {{ $tt('video.novelImportFile') }}
          <input type="file" accept=".txt,.md,text/plain,text/markdown" hidden @change="importFile" />
        </label>
      </div>
      <div v-if="sources.length" class="novel-adapt__list">
        <h3>{{ $tt('video.novelChapters') }}</h3>
        <button
          v-for="src in sources"
          :key="src.id"
          type="button"
          class="novel-adapt__item"
          :class="{ 'novel-adapt__item--selected': sourceId === src.id }"
          @click="sourceId = src.id"
        >
          <strong>{{ String(src.state.title || src.id) }}</strong>
          <span>{{ src.status }} · {{ String(src.state.chapter_count || 0) }} {{ $tt('video.novelChapters') }}</span>
        </button>
      </div>
      <p v-else class="novel-adapt__empty">{{ $tt('video.novelNoSources') }}</p>
      <div class="novel-adapt__row">
        <button class="film-button film-button--primary" type="button" :disabled="busy || !sourceId" @click="activeStep = 1">
          {{ $tt('video.filmNextStep') }}
        </button>
      </div>
    </section>

    <!-- 2. Bible -->
    <section v-if="activeStep === 1" class="novel-adapt__panel">
      <h2>{{ $tt('video.novelStepBible') }}</h2>
      <label class="novel-adapt__field">
        <span>{{ $tt('video.novelModelLabel') }}</span>
        <input v-model="model" class="dq-input" placeholder="profile/model" />
      </label>
      <button class="film-button film-button--primary" type="button" :disabled="busy || !sourceId" @click="extractBible">
        {{ $tt('video.novelExtractBible') }}
      </button>
      <div v-if="bibles.length" class="novel-adapt__list">
        <button
          v-for="b in bibles"
          :key="b.id"
          type="button"
          class="novel-adapt__item"
          :class="{ 'novel-adapt__item--selected': bibleId === b.id }"
          @click="bibleId = b.id"
        >
          <strong>{{ b.id }}</strong>
          <span>{{ b.status }} · {{ $tt('video.novelBibleBlockers') }}: {{ String(b.state.blockers ?? 0) }}</span>
        </button>
      </div>
      <div v-if="bibleFindings.length" class="novel-adapt__findings">
        <h3>{{ $tt('video.novelFindings') }}</h3>
        <div v-for="f in bibleFindings" :key="String(f.finding_id)" class="novel-adapt__finding" :class="`novel-adapt__finding--${f.severity}`">
          <strong>{{ f.finding_id }}</strong> {{ f.category }} — {{ f.detail || f.question || '' }}
        </div>
      </div>
      <div class="novel-adapt__row">
        <button class="film-button film-button--primary" type="button" :disabled="busy || !bibleId" @click="activeStep = 2">
          {{ $tt('video.filmNextStep') }}
        </button>
      </div>
    </section>

    <!-- 3. Plan -->
    <section v-if="activeStep === 2" class="novel-adapt__panel">
      <h2>{{ $tt('video.novelStepPlan') }}</h2>
      <div class="novel-adapt__grid">
        <label class="novel-adapt__field">
          <span>{{ $tt('video.novelEpisodeCount') }}</span>
          <input v-model.number="config.episode_count" type="number" min="1" max="200" class="dq-input" />
        </label>
        <label class="novel-adapt__field">
          <span>{{ $tt('video.novelDurationTarget') }}</span>
          <input v-model.number="config.duration_target_sec" type="number" min="10" class="dq-input" />
        </label>
        <label class="novel-adapt__field">
          <span>{{ $tt('video.novelFidelity') }}</span>
          <select v-model="config.fidelity" class="dq-input">
            <option value="faithful">{{ $tt('video.novelFidelityFaithful') }}</option>
            <option value="balanced">{{ $tt('video.novelFidelityBalanced') }}</option>
            <option value="strong">{{ $tt('video.novelFidelityStrong') }}</option>
          </select>
        </label>
        <label class="novel-adapt__field">
          <span>{{ $tt('video.novelSceneBudget') }}</span>
          <input v-model.number="config.scene_budget" type="number" min="0" class="dq-input" />
        </label>
      </div>
      <label class="novel-adapt__field">
        <span>{{ $tt('video.novelMustKeep') }}</span>
        <input v-model="mustKeepText" class="dq-input" />
      </label>
      <div class="novel-adapt__row">
        <button class="film-button film-button--primary" type="button" :disabled="busy || !bibleId" @click="buildPlan">
          {{ $tt('video.novelBuildPlan') }}
        </button>
        <button
          v-if="planId && !planApproved"
          class="film-button"
          type="button"
          :disabled="busy || planBlockers > 0"
          @click="approvePlan"
        >
          {{ $tt('video.novelApprovePlan') }}
        </button>
        <span v-if="planApproved" class="novel-adapt__ok">{{ $tt('video.novelPlanApproved') }}</span>
      </div>
      <div v-if="planFindings.length" class="novel-adapt__findings">
        <h3>{{ $tt('video.novelFindings') }}</h3>
        <div v-for="f in planFindings" :key="String(f.finding_id)" class="novel-adapt__finding" :class="`novel-adapt__finding--${f.severity}`">
          <strong>{{ f.finding_id }}</strong> {{ f.category }} — {{ f.detail || '' }}
        </div>
      </div>
      <div class="novel-adapt__row">
        <button class="film-button film-button--primary" type="button" :disabled="busy || !planApproved" @click="activeStep = 3">
          {{ $tt('video.filmNextStep') }}
        </button>
      </div>
    </section>

    <!-- 4. Candidates -->
    <section v-if="activeStep === 3" class="novel-adapt__panel">
      <h2>{{ $tt('video.novelStepCandidates') }}</h2>
      <div class="novel-adapt__row">
        <label class="novel-adapt__field">
          <span>{{ $tt('video.novelEpisodeCount') }}</span>
          <input v-model.number="candidateEpisode" type="number" min="1" class="dq-input" />
        </label>
        <button class="film-button film-button--primary" type="button" :disabled="busy || !planApproved" @click="generateCandidate">
          {{ $tt('video.novelGenerateCandidate') }}
        </button>
        <button class="film-button" type="button" :disabled="busy || candidates.length < 2" @click="crossAudit">
          {{ $tt('video.novelCrossAudit') }}
        </button>
      </div>
      <div v-if="candidates.length" class="novel-adapt__list">
        <button
          v-for="c in candidates"
          :key="c.id"
          type="button"
          class="novel-adapt__item"
          :class="{ 'novel-adapt__item--selected': selectedCandidate === c.id }"
          @click="selectCandidate(c)"
        >
          <strong>{{ c.id }}</strong>
          <span>{{ c.status }} · rev {{ c.revision }} · {{ $tt('video.novelBibleBlockers') }}: {{ String(c.state.blockers ?? 0) }}</span>
        </button>
      </div>
      <div v-if="selectedCandidate" class="novel-adapt__row">
        <button class="film-button" type="button" :disabled="busy" @click="auditCandidate">
          {{ $tt('video.novelAudit') }}
        </button>
        <button class="film-button" type="button" :disabled="busy || !auditRunId" @click="repairCandidate">
          {{ $tt('video.novelRepair') }}
        </button>
        <label class="novel-adapt__check">
          <input v-model="lockChecked[selectedCandidate]" type="checkbox" />
          {{ $tt('video.novelLockSelected') }}
        </label>
      </div>
      <div v-if="candidateFindings.length" class="novel-adapt__findings">
        <h3>{{ $tt('video.novelFindings') }}</h3>
        <div v-for="f in candidateFindings" :key="String(f.finding_id)" class="novel-adapt__finding" :class="`novel-adapt__finding--${f.severity}`">
          <strong>{{ f.finding_id }}</strong> {{ f.category }} — {{ f.detail || '' }}
        </div>
      </div>
      <div v-if="scriptPreview" class="novel-adapt__script">
        <h3>{{ $tt('video.novelScriptPreview') }}</h3>
        <pre>{{ scriptPreview }}</pre>
      </div>
      <div class="novel-adapt__row">
        <button class="film-button film-button--primary" type="button" :disabled="busy || !checkedCandidates.length" @click="lockSelected">
          {{ $tt('video.novelLockSelected') }}
        </button>
        <button class="film-button" type="button" :disabled="busy || !locks.length" @click="activeStep = 4">
          {{ $tt('video.filmNextStep') }}
        </button>
      </div>
    </section>

    <!-- 5. Write season -->
    <section v-if="activeStep === 4" class="novel-adapt__panel">
      <h2>{{ $tt('video.novelStepWrite') }}</h2>
      <div class="novel-adapt__list">
        <div v-for="lock in locks" :key="lock.locked_script_id" class="novel-adapt__item novel-adapt__item--static">
          <strong>{{ lock.locked_script_id }}</strong>
          <span>{{ lock.lock_ref.version }}</span>
        </div>
      </div>
      <div class="novel-adapt__grid">
        <label class="novel-adapt__field">
          <span>{{ $tt('video.novelSeasonNumber') }}</span>
          <input v-model.number="seasonNumber" type="number" min="1" class="dq-input" />
        </label>
        <label class="novel-adapt__field">
          <span>{{ $tt('video.novelWriteAppend') }}</span>
          <select v-model="writeMode" class="dq-input">
            <option value="append">{{ $tt('video.novelWriteAppend') }}</option>
            <option value="replace">{{ $tt('video.novelWriteReplace') }}</option>
          </select>
        </label>
      </div>
      <label v-if="writeMode === 'replace'" class="novel-adapt__field">
        <span>{{ $tt('video.novelWriteReplace') }}</span>
        <select v-model="replaceProjectId" class="dq-input">
          <option value="">—</option>
          <option v-for="ep in episodes" :key="ep.episode_project_id" :value="ep.episode_project_id">
            S{{ ep.season_number }}E{{ ep.episode_number }} {{ ep.title }}
          </option>
        </select>
      </label>
      <label v-if="writeMode === 'replace'" class="novel-adapt__check">
        <input v-model="confirmReplace" type="checkbox" />
        {{ $tt('video.novelConfirmReplace') }}
      </label>
      <div class="novel-adapt__row">
        <button
          class="film-button film-button--primary"
          type="button"
          :disabled="busy || !locks.length || (writeMode === 'replace' && (!confirmReplace || !replaceProjectId))"
          @click="writeSeason"
        >
          {{ $tt('video.novelWriteSeason') }}
        </button>
      </div>
    </section>

    <p v-if="busy" class="novel-adapt__busy">{{ $tt('video.novelRunning') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { api } from '@/utils/api';
import { $tt } from '@/utils/i18n';
import type {
  LongVideoSeriesEpisodeSummary,
  NovelFinding,
  NovelLockResult,
  NovelPlanConfig,
  V4Aggregate,
} from '@/types';

const route = useRoute();
const router = useRouter();
const seriesId = computed(() => String(route.params.seriesId || ''));
const seriesTitle = ref('');

const steps = [
  'video.novelStepSource',
  'video.novelStepBible',
  'video.novelStepPlan',
  'video.novelStepCandidates',
  'video.novelStepWrite',
];
const activeStep = ref(0);
const busy = ref(false);
const error = ref('');
const notice = ref('');

const novelTitle = ref('');
const novelText = ref('');
const model = ref('');
const sources = ref<V4Aggregate[]>([]);
const sourceId = ref('');
const bibles = ref<V4Aggregate[]>([]);
const bibleId = ref('');
const bibleFindings = ref<NovelFinding[]>([]);
const plans = ref<V4Aggregate[]>([]);
const planId = ref('');
const planFindings = ref<NovelFinding[]>([]);
const planBlockers = ref(0);
const candidates = ref<V4Aggregate[]>([]);
const selectedCandidate = ref('');
const candidateEpisode = ref(1);
const candidateFindings = ref<NovelFinding[]>([]);
const auditRunId = ref('');
const auditRevision = ref(0);
const scriptPreview = ref('');
const lockChecked = reactive<Record<string, boolean>>({});
const locks = ref<NovelLockResult[]>([]);
const episodes = ref<LongVideoSeriesEpisodeSummary[]>([]);
const seasonNumber = ref(1);
const writeMode = ref<'append' | 'replace'>('append');
const replaceProjectId = ref('');
const confirmReplace = ref(false);
const mustKeepText = ref('');
const config = reactive<NovelPlanConfig>({
  episode_count: 1,
  duration_target_sec: 90,
  fidelity: 'balanced',
  scene_budget: 6,
});

const planApproved = computed(() => {
  const plan = plans.value.find((p) => p.id === planId.value);
  return plan?.status === 'approved';
});

const checkedCandidates = computed(() =>
  candidates.value.filter((c) => lockChecked[c.id]),
);

function fail(e: unknown) {
  error.value = e instanceof Error ? e.message : String(e);
}

async function run<T>(fn: () => Promise<T>): Promise<T | null> {
  busy.value = true;
  error.value = '';
  notice.value = '';
  try {
    return await fn();
  } catch (e) {
    fail(e);
    return null;
  } finally {
    busy.value = false;
  }
}

function backToSeries() {
  void router.push({ name: 'long_video_series', params: { seriesId: seriesId.value } });
}

async function refresh() {
  const [src, bib, pl, cand, eps] = await Promise.all([
    api.novel.listSources(seriesId.value),
    api.novel.listAggregates(seriesId.value, 'source_bible'),
    api.novel.listAggregates(seriesId.value, 'adaptation_plan'),
    api.novel.listAggregates(seriesId.value, 'script_candidate'),
    api.longVideo.listSeriesEpisodes(seriesId.value),
  ]);
  sources.value = src;
  bibles.value = bib;
  plans.value = pl;
  candidates.value = cand;
  episodes.value = eps;
  if (!sourceId.value && src.length) sourceId.value = src[0].id;
  if (!bibleId.value && bib.length) bibleId.value = bib[0].id;
  if (!planId.value && pl.length) {
    planId.value = pl[0].id;
    planBlockers.value = Number(pl[0].state.blockers ?? 0);
  }
}

async function importSource() {
  const result = await run(() =>
    api.novel.importSource({
      series_id: seriesId.value,
      title: novelTitle.value.trim() || undefined,
      text: novelText.value,
      import_kind: 'paste',
    }),
  );
  if (!result) return;
  sourceId.value = result.source_id;
  notice.value = `${result.chapters.length} ${$tt('video.novelChapters')}`;
  await refresh();
}

async function importFile(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  const text = await file.text();
  novelText.value = text;
  if (!novelTitle.value) novelTitle.value = file.name.replace(/\.(txt|md)$/i, '');
  input.value = '';
}

async function extractBible() {
  const result = await run(() =>
    api.novel.extractBible({ series_id: seriesId.value, source_id: sourceId.value, model: model.value || undefined }),
  );
  if (!result) return;
  bibleId.value = result.bible_id;
  bibleFindings.value = result.findings || [];
  await refresh();
}

async function buildPlan() {
  const result = await run(() =>
    api.novel.buildPlan({
      series_id: seriesId.value,
      bible_id: bibleId.value,
      model: model.value || undefined,
      config: {
        ...config,
        must_keep: mustKeepText.value.split(/[,，]/).map((s) => s.trim()).filter(Boolean),
      },
    }),
  );
  if (!result) return;
  planId.value = result.plan_id;
  planFindings.value = result.findings || [];
  planBlockers.value = result.blockers;
  await refresh();
}

async function approvePlan() {
  const ok = await run(() =>
    api.novel.approvePlan({ series_id: seriesId.value, plan_id: planId.value }),
  );
  if (ok === null) return;
  await refresh();
}

async function generateCandidate() {
  const result = await run(() =>
    api.novel.generateCandidate({
      series_id: seriesId.value,
      plan_id: planId.value,
      episode_number: candidateEpisode.value,
      model: model.value || undefined,
    }),
  );
  if (!result) return;
  scriptPreview.value = result.script_md;
  selectedCandidate.value = result.candidate_id;
  await refresh();
}

async function selectCandidate(c: V4Aggregate) {
  selectedCandidate.value = c.id;
  auditRunId.value = String(c.state.audit_run_id || '');
  auditRevision.value = c.revision;
  candidateFindings.value = [];
  const md = await run(() => api.novel.candidateScript(c.id));
  if (md !== null) scriptPreview.value = md;
}

async function auditCandidate() {
  const result = await run(() =>
    api.novel.auditCandidate({ series_id: seriesId.value, candidate_id: selectedCandidate.value, model: model.value || undefined }),
  );
  if (!result) return;
  auditRunId.value = result.run_id;
  candidateFindings.value = result.findings || [];
  await refresh();
  const c = candidates.value.find((x) => x.id === selectedCandidate.value);
  if (c) auditRevision.value = c.revision;
}

async function crossAudit() {
  const result = await run(() =>
    api.novel.crossAudit({ series_id: seriesId.value, plan_id: planId.value, model: model.value || undefined }),
  );
  if (!result) return;
  candidateFindings.value = result.findings || [];
}

async function repairCandidate() {
  const result = await run(() =>
    api.novel.repairCandidate({
      series_id: seriesId.value,
      candidate_id: selectedCandidate.value,
      model: model.value || undefined,
      base_revision: auditRevision.value,
      audit_run_id: auditRunId.value,
    }),
  );
  if (!result) return;
  scriptPreview.value = result.script_md;
  auditRunId.value = '';
  await refresh();
}

async function lockSelected() {
  const entries = checkedCandidates.value.map((c) => ({
    episode_number: Number(c.state.episode_number || 1),
    candidate_id: c.id,
    candidate_version: c.active_version,
  }));
  const result = await run(() =>
    api.novel.selectAndLock({ series_id: seriesId.value, plan_id: planId.value, entries }),
  );
  if (!result) return;
  locks.value = result.locks;
  await refresh();
}

async function writeSeason() {
  const writes = locks.value.map((lock) => ({
    locked_script_id: lock.locked_script_id,
    replace_project_id: writeMode.value === 'replace' ? replaceProjectId.value : undefined,
  }));
  const result = await run(() =>
    api.novel.writeSeason({
      series_id: seriesId.value,
      season_number: seasonNumber.value,
      writes,
      confirm_replace: writeMode.value === 'replace' ? confirmReplace.value : false,
    }),
  );
  if (!result) return;
  notice.value = $tt('video.novelWriteDone', { n: result.episodes.length });
  await refresh();
}

onMounted(async () => {
  try {
    const series = await api.longVideo.getSeries(seriesId.value);
    seriesTitle.value = series.title;
    if (series.incompatible) {
      error.value = $tt('video.novelLegacyIncompatible');
      return;
    }
    await refresh();
  } catch (e) {
    fail(e);
  }
});
</script>

<style scoped>
.novel-adapt {
  display: flex;
  flex-direction: column;
  gap: 16px;
  height: 100%;
  min-height: 0;
  overflow-y: auto;
  padding: clamp(24px, 4vh, 48px) 8px 32px;
  box-sizing: border-box;
  color: var(--dq-label-primary);
}

.novel-adapt__header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.novel-adapt__header h1 {
  margin: 4px 0 8px;
  font-size: clamp(22px, 2.6vw, 32px);
  font-weight: 600;
  letter-spacing: -0.03em;
}

.novel-adapt__header p {
  margin: 0;
  max-width: 720px;
  color: var(--dq-label-secondary);
  font-size: 13px;
  line-height: 1.7;
}

.film-eyebrow {
  color: var(--film-accent);
  font-size: 11px;
  font-weight: 650;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}

.novel-adapt__steps {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.novel-adapt__step {
  padding: 8px 14px;
  border: 1px solid var(--film-line);
  border-radius: 8px;
  background: var(--film-panel);
  color: var(--dq-label-secondary);
  font-size: 12px;
  cursor: pointer;
}

.novel-adapt__step--active {
  border-color: var(--film-accent);
  color: var(--film-accent);
  font-weight: 600;
}

.novel-adapt__panel {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 20px;
  border: 1px solid var(--film-line);
  border-radius: 12px;
  background: var(--film-panel);
}

.novel-adapt__panel h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
}

.novel-adapt__panel h3 {
  margin: 0 0 8px;
  font-size: 13px;
  font-weight: 600;
}

.novel-adapt__field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
  color: var(--dq-label-secondary);
}

.novel-adapt__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: 12px;
}

.novel-adapt__textarea {
  width: 100%;
  padding: 12px;
  border: 1px solid var(--film-line);
  border-radius: 8px;
  background: var(--film-canvas, var(--dq-bg-page));
  color: var(--dq-label-primary);
  font-size: 13px;
  line-height: 1.7;
  resize: vertical;
  box-sizing: border-box;
}

.novel-adapt__row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
}

.novel-adapt__file {
  cursor: pointer;
}

.novel-adapt__list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.novel-adapt__item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 14px;
  border: 1px solid var(--film-line);
  border-radius: 8px;
  background: transparent;
  color: var(--dq-label-primary);
  font-size: 12px;
  text-align: left;
  cursor: pointer;
}

.novel-adapt__item--static {
  cursor: default;
}

.novel-adapt__item--selected {
  border-color: var(--film-accent);
}

.novel-adapt__item span {
  color: var(--dq-label-tertiary);
}

.novel-adapt__findings {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.novel-adapt__finding {
  padding: 8px 12px;
  border-radius: 6px;
  background: var(--film-hover);
  font-size: 12px;
  line-height: 1.6;
}

.novel-adapt__finding--blocker {
  border-left: 3px solid var(--dq-danger);
}

.novel-adapt__finding--warning {
  border-left: 3px solid var(--dq-warning, #d9a514);
}

.novel-adapt__script pre {
  max-height: 320px;
  overflow-y: auto;
  margin: 0;
  padding: 14px;
  border: 1px solid var(--film-line);
  border-radius: 8px;
  background: var(--film-canvas, var(--dq-bg-page));
  font-size: 12px;
  line-height: 1.8;
  white-space: pre-wrap;
}

.novel-adapt__check {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--dq-label-secondary);
}

.novel-adapt__error {
  margin: 0;
  padding: 10px 14px;
  border: 1px solid color-mix(in srgb, var(--dq-danger) 35%, transparent);
  border-radius: 8px;
  color: var(--dq-danger);
  font-size: 13px;
}

.novel-adapt__notice {
  margin: 0;
  padding: 10px 14px;
  border: 1px solid color-mix(in srgb, var(--film-accent) 35%, transparent);
  border-radius: 8px;
  color: var(--film-accent);
  font-size: 13px;
}

.novel-adapt__ok {
  color: var(--film-accent);
  font-size: 12px;
  font-weight: 600;
}

.novel-adapt__empty,
.novel-adapt__busy {
  margin: 0;
  color: var(--dq-label-tertiary);
  font-size: 13px;
}
</style>
