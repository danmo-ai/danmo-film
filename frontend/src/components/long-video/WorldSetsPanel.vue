<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { api } from '@/utils/api';
import { toast } from '@/utils/feedback';
import type {
  LongVideoSeriesEpisodeSummary,
  PrevizWorldSummary,
  WorldFixture,
  WorldProposalItem,
  WorldSet,
} from '@/types';

const props = defineProps<{ world: PrevizWorldSummary }>();

const { locale } = useI18n();
const zh = computed(() => locale.value.startsWith('zh'));
const copy = (cn: string, en: string) => (zh.value ? cn : en);

type DraftItem = WorldProposalItem & { description: string; parent_id: string; picked: string[] };

const sets = ref<WorldSet[]>([]);
const episodes = ref<(LongVideoSeriesEpisodeSummary & { label: string })[]>([]);
const episodeId = ref('');
const items = ref<DraftItem[] | null>(null);
const busy = ref(false);
const error = ref('');

const label = (row: WorldFixture) =>
  `${row.name || row.entity_id}${row.kind === 'position' ? copy('（位置点）', ' (position)') : ''}`;
const setName = (id: string) => sets.value.find((set) => set.set_id === id)?.name || id;
// A later episode's additions to a set are often that story's own things, so
// only a new set starts with everything ticked.
function defaultPicks(item: WorldProposalItem) {
  return item.set_id ? [] : item.new_fixtures.map((row) => row.entity_id);
}

// Fixtures the chosen set already has are not additions.
function additions(item: DraftItem) {
  const known = sets.value.find((set) => set.set_id === item.set_id)?.fixtures ?? [];
  return item.new_fixtures.filter(
    (row) => !known.some((fixture) => fixture.entity_id === row.entity_id || (row.name && fixture.name === row.name)),
  );
}

const chosen = computed(() =>
  (items.value ?? [])
    .map((item) => ({ item, ids: additions(item).map((row) => row.entity_id).filter((id) => item.picked.includes(id)) }))
    .filter(({ item, ids }) => ids.length || !item.set_id),
);

function fail(cause: unknown) {
  error.value = cause instanceof Error ? cause.message : String(cause);
}

async function load() {
  error.value = '';
  try {
    sets.value = await api.longVideo.listWorldSets(props.world.world_id);
    const rows = await Promise.all(
      (props.world.bound_series ?? []).map(async (series) =>
        (await api.longVideo.listSeriesEpisodes(series.series_id)).map((episode) => ({
          ...episode,
          label: `${series.title || series.series_id} · ${episode.episode_number}. ${episode.chapter_title || episode.title}`,
        })),
      ),
    );
    episodes.value = rows.flat();
  } catch (cause) {
    fail(cause);
  }
}

async function propose() {
  if (!episodeId.value) return;
  busy.value = true;
  error.value = '';
  try {
    const proposal = await api.longVideo.getWorldProposal(episodeId.value);
    sets.value = proposal.sets;
    items.value = proposal.items.map((item) => ({
      ...item,
      description: '',
      parent_id: '',
      picked: defaultPicks(item),
    }));
  } catch (cause) {
    items.value = null;
    fail(cause);
  } finally {
    busy.value = false;
  }
}

async function confirm() {
  if (!chosen.value.length) return;
  busy.value = true;
  error.value = '';
  try {
    const result = await api.longVideo.confirmWorldProposal(
      episodeId.value,
      chosen.value.map(({ item, ids }) => ({
        space_id: item.space_id,
        set_id: item.set_id,
        name: item.name,
        description: item.description,
        parent_id: item.parent_id,
        entity_ids: ids,
      })),
    );
    toast.success(copy(
      `已写入世界：新片场 ${result.new_sets} 个，陈设 ${result.new_fixtures} 件`,
      `Added ${result.new_sets} sets and ${result.new_fixtures} fixtures`,
    ));
    items.value = null;
    await load();
  } catch (cause) {
    fail(cause);
  } finally {
    busy.value = false;
  }
}

watch(episodeId, () => { items.value = null; });
watch(() => props.world.bound_series?.map((series) => series.series_id).join(), load);
onMounted(load);
</script>

<template>
  <div class="world-sets">
    <h3>{{ copy('片场', 'Sets') }}（{{ sets.length }}）</h3>
    <p v-if="!sets.length" class="world-sets__muted">{{ copy('世界里还没有片场。', 'No sets yet.') }}</p>
    <details v-for="set in sets" :key="set.set_id" class="world-sets__set">
      <summary>
        {{ set.name }}<span v-if="set.parent_id" class="world-sets__muted"> · {{ copy('属于', 'in') }} {{ setName(set.parent_id) }}</span>
        <span class="world-sets__muted"> · {{ set.fixtures.length }} {{ copy('件陈设', 'fixtures') }}</span>
      </summary>
      <p v-if="set.description" class="world-sets__muted">{{ set.description }}</p>
      <ul>
        <li v-for="row in set.fixtures" :key="row.entity_id">{{ label(row) }}</li>
      </ul>
    </details>

    <div v-if="episodes.length" class="world-sets__row">
      <select v-model="episodeId" class="dq-input" :aria-label="copy('选择分集', 'Episode')">
        <option value="">{{ copy('选择分集', 'Select an episode') }}</option>
        <option v-for="episode in episodes" :key="episode.episode_id" :value="episode.episode_id">{{ episode.label }}</option>
      </select>
      <DqButton size="sm" :disabled="!episodeId" :loading="busy" @click="propose">
        {{ copy('查看扩建清单', 'Show additions') }}
      </DqButton>
    </div>

    <template v-if="items">
      <p v-if="!items.length" class="world-sets__muted">{{ copy('这一集没有要加进世界的内容。', 'This episode adds nothing.') }}</p>
      <fieldset v-for="item in items" :key="item.space_id" class="world-sets__item">
        <legend>{{ item.location_name || item.name }}</legend>
        <div class="world-sets__row">
          <select v-model="item.set_id" class="dq-input" :aria-label="copy('写入哪个片场', 'Target set')" @change="item.picked = defaultPicks(item)">
            <option value="">{{ copy('新建片场', 'New set') }}</option>
            <option v-for="set in sets" :key="set.set_id" :value="set.set_id">{{ set.name }}</option>
          </select>
          <template v-if="!item.set_id">
            <input v-model="item.name" class="dq-input" :placeholder="copy('片场名称', 'Set name')" />
            <select v-model="item.parent_id" class="dq-input" :aria-label="copy('所属片场', 'Parent set')">
              <option value="">{{ copy('不属于其他片场', 'No parent') }}</option>
              <option v-for="set in sets" :key="set.set_id" :value="set.set_id">{{ set.name }}</option>
            </select>
            <input v-model="item.description" class="dq-input world-sets__grow" :placeholder="copy('片场描述（供后续分集查找）', 'Description, used by later episodes')" />
          </template>
        </div>
        <label v-for="row in additions(item)" :key="row.entity_id" class="world-sets__fixture">
          <input v-model="item.picked" type="checkbox" :value="row.entity_id" />
          {{ label(row) }}
        </label>
      </fieldset>
      <div v-if="items.length" class="world-sets__row">
        <DqButton type="primary" size="sm" :disabled="!chosen.length" :loading="busy" @click="confirm">
          {{ copy('确认写入世界', 'Add to world') }}
        </DqButton>
        <span class="world-sets__muted">{{ copy('世界只增不改；不勾选的陈设只留在本集。', 'The world only grows; unticked fixtures stay with this episode.') }}</span>
      </div>
    </template>
    <p v-if="error" class="world-sets__error">{{ error }}</p>
  </div>
</template>

<style scoped>
.world-sets { display: grid; gap: 8px; border-top: 1px solid var(--film-line); padding-top: 12px; }
.world-sets h3 { margin: 0; font-size: var(--film-text-xs); font-weight: 650; }
.world-sets__muted { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.world-sets__set { font-size: var(--film-text-xs); }
.world-sets__set ul { margin: 6px 0 0; padding-left: 18px; }
.world-sets__row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.world-sets__grow { flex: 1 1 240px; }
.world-sets__item { display: flex; flex-wrap: wrap; gap: 8px 16px; border: 1px solid var(--film-line); border-radius: var(--film-radius-lg); font-size: var(--film-text-xs); }
.world-sets__item .world-sets__row { flex-basis: 100%; }
.world-sets__fixture { display: flex; align-items: center; gap: 4px; }
.world-sets__error { margin: 0; color: var(--dq-danger); font-size: var(--film-text-xs); }
</style>
