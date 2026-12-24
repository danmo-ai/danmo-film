<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { api } from '@/utils/api';
import { toast } from '@/utils/feedback';
import WorldSetsPanel from '@/components/long-video/WorldSetsPanel.vue';
import FilmPageHeader from '@/components/shell/FilmPageHeader.vue';
import type { LongVideoSeriesSummary, PrevizWorldSummary } from '@/types';

const { locale } = useI18n();
const zh = computed(() => locale.value.startsWith('zh'));
const copy = (cn: string, en: string) => (zh.value ? cn : en);

const worlds = ref<PrevizWorldSummary[]>([]);
const series = ref<LongVideoSeriesSummary[]>([]);
const loading = ref(true);
const loadError = ref('');
const creating = ref(false);
const createError = ref('');
const newWorldId = ref('');
const bindSelection = reactive<Record<string, string>>({});
const bindingWorld = ref('');

const readyCount = computed(() => worlds.value.filter((world) => world.status === 'ready').length);
const pendingCount = computed(() => worlds.value.filter((world) => world.status === 'pending').length);

function statusLabel(status: PrevizWorldSummary['status']) {
  switch (status) {
    case 'ready': return copy('可用', 'Ready');
    case 'pending': return copy('待构建', 'Pending');
    case 'invalid': return copy('无效', 'Invalid');
    case 'stale': return copy('需重绑', 'Stale');
    default: return status;
  }
}

async function load() {
  loading.value = true;
  loadError.value = '';
  try {
    const [worldRows, seriesRows] = await Promise.all([
      api.longVideo.listPrevizWorlds(),
      api.longVideo.listSeries(200),
    ]);
    worlds.value = worldRows;
    series.value = seriesRows;
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : String(error);
  } finally {
    loading.value = false;
  }
}

async function createWorld() {
  const worldId = newWorldId.value.trim();
  if (!worldId) return;
  creating.value = true;
  createError.value = '';
  try {
    const created = await api.longVideo.createPrevizWorld(worldId);
    newWorldId.value = '';
    toast.success(copy('已创建空白 Blender 世界项目', 'Blank Blender world project created'));
    await load();
    bindSelection[created.world_id] = bindSelection[created.world_id] || '';
  } catch (error) {
    createError.value = error instanceof Error ? error.message : String(error);
  } finally {
    creating.value = false;
  }
}

async function bindWorld(world: PrevizWorldSummary) {
  const seriesId = bindSelection[world.world_id];
  if (!seriesId || world.status !== 'ready') return;
  bindingWorld.value = world.world_id;
  try {
    await api.longVideo.bindSeriesPrevizWorld(seriesId, world.world_id);
    toast.success(copy('世界已绑定到剧', 'World bound to series'));
    await load();
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    bindingWorld.value = '';
  }
}

async function copyText(text: string, message: string) {
  try {
    await navigator.clipboard.writeText(text);
    toast.success(message);
  } catch {
    toast.error(copy('复制失败', 'Copy failed'));
  }
}

function agentBrief(world: PrevizWorldSummary) {
  const selectedSeries = bindSelection[world.world_id] || world.bound_series?.[0]?.series_id || '';
  const lines = [
    copy('## 白模世界', '## White-model world'),
    `- world_id: ${world.world_id}`,
    `- world_dir: ${world.root}`,
    '- expected: world.blend, world.json',
  ];
  if (selectedSeries) lines.push(`- series_id: ${selectedSeries}`);
  lines.push(
    '',
    zh.value
      ? '剧的绑定由操作员在 Film 完成。已建成的世界只读。镜头组白模由工作台「生成白模」直接渲染。'
      : 'The operator binds the series in Film. A built world stays read-only. Render blockout renders shot-group blockouts directly.',
  );
  return lines.join('\n');
}

onMounted(load);
</script>

<template>
  <section class="previz-worlds-page">
    <FilmPageHeader
      :eyebrow="copy('共享世界库', 'Shared world library')"
      :title="copy('白模世界', 'Previz Worlds')"
      :lead="copy('生成白模按场景空间数据直接渲染，不需要先建世界。想让几部剧共用更精细的布景时，再在这里建世界并放入 world.blend。', 'Blockouts render straight from scene space data, so no world is needed. Add one here when series should share a more detailed set built in world.blend.')"
    >
      <template #actions>
        <DqButton size="sm" :loading="loading" @click="load">{{ copy('刷新', 'Refresh') }}</DqButton>
      </template>
    </FilmPageHeader>

    <form class="previz-worlds-create" @submit.prevent="createWorld">
      <label class="previz-worlds-create__field">
        <span>{{ copy('新世界 ID', 'New world ID') }}</span>
        <input
          v-model="newWorldId"
          class="dq-input"
          placeholder="city_01"
          pattern="[A-Za-z0-9][A-Za-z0-9_.\-]{0,63}"
          required
        />
      </label>
      <DqButton type="primary" size="sm" :loading="creating" :disabled="!newWorldId.trim()" @click="createWorld">
        {{ copy('创建空世界', 'Create empty world') }}
      </DqButton>
      <p class="previz-worlds-create__hint">
        {{ copy('创建时复制空白 Blender 项目。剧可以先绑定；渲染白模时只读使用已建成的世界。', 'Creation copies a blank Blender project. The series can bind first; blockout rendering reads a built world without modifying it.') }}
      </p>
      <p v-if="createError" class="previz-worlds-error">{{ createError }}</p>
    </form>

    <div class="previz-worlds-summary">
      <span>{{ copy('世界', 'Worlds') }}: {{ worlds.length }}</span>
      <span>{{ copy('可用', 'Ready') }}: {{ readyCount }}</span>
      <span>{{ copy('待构建', 'Pending') }}: {{ pendingCount }}</span>
    </div>

    <p v-if="loadError" class="previz-worlds-error">{{ loadError }}</p>
    <p v-else-if="loading" class="previz-worlds-empty">{{ copy('加载中…', 'Loading…') }}</p>
    <p v-else-if="!worlds.length" class="previz-worlds-empty">
      {{ copy('还没有共享世界，这不影响生成白模。需要精细布景时，创建一个世界目录，在 Blender 里搭建 world.blend。', 'No shared worlds yet, and blockouts work without one. For a detailed set, create a world directory and build world.blend in Blender.') }}
    </p>

    <div v-else class="previz-worlds-list">
      <article v-for="world in worlds" :key="world.world_id" class="previz-world-card">
        <header class="previz-world-card__head">
          <div>
            <h2>{{ world.world_id }}</h2>
            <span class="previz-world-status" :data-status="world.status">{{ statusLabel(world.status) }}</span>
          </div>
          <div class="previz-world-card__actions">
            <DqButton size="sm" type="text" @click="copyText(world.root, copy('已复制世界目录', 'World directory copied'))">
              {{ copy('复制目录', 'Copy directory') }}
            </DqButton>
            <DqButton size="sm" type="text" @click="copyText(agentBrief(world), copy('已复制世界说明', 'World notes copied'))">
              {{ copy('复制世界说明', 'Copy world notes') }}
            </DqButton>
          </div>
        </header>

        <dl class="previz-world-meta">
          <div><dt>{{ copy('目录', 'Directory') }}</dt><dd class="previz-world-path">{{ world.root }}</dd></div>
          <div><dt>world.blend</dt><dd class="previz-world-path">{{ world.blend }}</dd></div>
          <div>
            <dt>{{ copy('绑定剧', 'Bound series') }}</dt>
            <dd>
              <template v-if="world.bound_series?.length">
                <span v-for="bound in world.bound_series" :key="bound.series_id" class="previz-world-bound">{{ bound.title || bound.series_id }}</span>
              </template>
              <template v-else>{{ copy('未绑定', 'Unbound') }}</template>
            </dd>
          </div>
        </dl>

        <div class="previz-world-bind">
          <select v-model="bindSelection[world.world_id]" class="dq-input" :disabled="world.status !== 'ready'">
            <option value="">{{ copy('选择要绑定的剧', 'Select series to bind') }}</option>
            <option v-for="item in series" :key="item.id" :value="item.id">{{ item.title }}</option>
          </select>
          <DqButton
            size="sm"
            :disabled="world.status !== 'ready' || !bindSelection[world.world_id]"
            :loading="bindingWorld === world.world_id"
            @click="bindWorld(world)"
          >
            {{ copy('绑定到剧', 'Bind to series') }}
          </DqButton>
          <span v-if="world.status !== 'ready'" class="previz-world-bind__hint">
            {{ copy('世界尚未可用，暂不能绑定', 'World is not ready to bind') }}
          </span>
        </div>

        <WorldSetsPanel :world="world" />
      </article>
    </div>
  </section>
</template>

<style scoped>
.previz-worlds-page { display: grid; gap: 16px; width: 100%; padding-bottom: 32px; color: var(--dq-label-primary); }
.previz-worlds-create { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 12px; padding: 16px; border: 1px solid var(--film-line); border-radius: var(--film-radius-lg); background: var(--panel); box-shadow: var(--dq-shadow-sm); }
.previz-worlds-create__field { display: grid; gap: 6px; min-width: 240px; flex: 1 1 260px; }
.previz-worlds-create__field span { color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.previz-worlds-create__hint { flex-basis: 100%; margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.previz-worlds-summary { display: flex; gap: 16px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.previz-worlds-error { margin: 0; color: var(--dq-danger); font-size: var(--film-text-xs); }
.previz-worlds-empty { margin: 0; padding: 24px; border: 1px dashed var(--film-line); border-radius: var(--film-radius-lg); color: var(--dq-label-tertiary); text-align: center; }
.previz-worlds-list { display: grid; gap: 12px; }
.previz-world-card { display: grid; gap: 12px; padding: 16px; border: 1px solid var(--film-line); border-radius: var(--film-radius-lg); background: var(--panel); box-shadow: var(--dq-shadow-sm); }
.previz-world-card__head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.previz-world-card__head h2 { margin: 0 0 6px; font-size: var(--film-text-md); font-weight: 650; }
.previz-world-card__actions { display: flex; gap: 4px; flex-wrap: wrap; justify-content: flex-end; }
.previz-world-status { display: inline-block; padding: 2px 8px; border-radius: var(--film-radius-pill); background: var(--dq-fill-muted-control); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.previz-world-status[data-status='ready'] { background: var(--dq-success-bg); color: var(--dq-success); }
.previz-world-status[data-status='pending'] { background: var(--dq-warning-bg); color: var(--dq-warning); }
.previz-world-status[data-status='invalid'], .previz-world-status[data-status='stale'] { background: var(--dq-danger-bg); color: var(--dq-danger); }
.previz-world-meta { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 10px; margin: 0; }
.previz-world-meta div { display: grid; gap: 4px; min-width: 0; }
.previz-world-meta dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.previz-world-meta dd { margin: 0; color: var(--dq-label-secondary); font-size: var(--film-text-xs); overflow-wrap: anywhere; }
.previz-world-path { font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); }
.previz-world-bound { display: inline-block; margin-right: 6px; padding: 1px 6px; border-radius: var(--film-radius-pill); background: var(--dq-fill-muted-control); }
.previz-world-bind { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.previz-world-bind select { min-width: 220px; }
.previz-world-bind__hint { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
</style>