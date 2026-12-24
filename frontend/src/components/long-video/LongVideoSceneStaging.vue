<template>
  <section class="lv-director-designs lv-staging">
    <header class="lv-staging__head">
      <h4>{{ copy('场面调度', 'Staging') }}</h4>
      <span v-if="setName">{{ copy('片场', 'Set') }} · {{ setName }}{{ fromWorld ? copy('（来自共享世界）', ' (shared world)') : '' }}</span>
    </header>
    <p v-if="!scenes.length" class="lv-staging__note">{{ copy('本场景还没有场面调度，解析剧本后生成。', 'No staging yet; parsing the script writes it.') }}</p>

    <article v-for="scene in scenes" :key="scene.sceneId" class="lv-staging__scene">
      <strong>{{ scene.heading }}</strong>
      <div class="lv-staging__group">
        <span class="lv-staging__label">{{ copy('开场位置', 'Starting positions') }}</span>
        <div v-for="(row, index) in scene.draft.positions" :key="index" class="lv-staging__row">
          <select v-model="row.character_id" :aria-label="copy('角色', 'Character')">
            <option v-for="person in people" :key="person.id" :value="person.id">{{ person.name }}</option>
          </select>
          <select v-model="row.anchor_id" :aria-label="copy('位置', 'Mark')">
            <option v-for="mark in marks" :key="mark.id" :value="mark.id">{{ mark.name }}</option>
          </select>
          <select v-model="row.posture" :aria-label="copy('姿势', 'Posture')">
            <option v-for="pose in postures" :key="pose.value" :value="pose.value">{{ pose.label }}</option>
          </select>
          <DqButton size="sm" type="text" @click="scene.draft.positions.splice(index, 1)">{{ copy('删除', 'Remove') }}</DqButton>
        </div>
        <DqButton size="sm" type="text" @click="addPosition(scene)">{{ copy('添加角色', 'Add character') }}</DqButton>
      </div>
      <div class="lv-staging__group">
        <span class="lv-staging__label">{{ copy('走位', 'Moves') }}</span>
        <div v-for="(row, index) in scene.draft.moves" :key="index" class="lv-staging__row">
          <select v-model="row.beat_id" class="lv-staging__beat" :aria-label="copy('节拍', 'Beat')">
            <option v-for="beat in scene.beats" :key="beat.id" :value="beat.id">{{ beat.label }}</option>
          </select>
          <select v-model="row.character_id" :aria-label="copy('角色', 'Character')">
            <option v-for="person in people" :key="person.id" :value="person.id">{{ person.name }}</option>
          </select>
          <select v-model="row.anchor_id" :disabled="row.exit" :aria-label="copy('走到', 'To')">
            <option :value="undefined">{{ copy('原地', 'Stays') }}</option>
            <option v-for="mark in marks" :key="mark.id" :value="mark.id">{{ mark.name }}</option>
          </select>
          <select v-model="row.posture" :disabled="row.exit" :aria-label="copy('姿势', 'Posture')">
            <option :value="undefined">{{ copy('不指定', 'Unset') }}</option>
            <option v-for="pose in postures" :key="pose.value" :value="pose.value">{{ pose.label }}</option>
          </select>
          <label class="lv-staging__exit"><input v-model="row.exit" type="checkbox" />{{ copy('离场', 'Leaves') }}</label>
          <DqButton size="sm" type="text" @click="scene.draft.moves.splice(index, 1)">{{ copy('删除', 'Remove') }}</DqButton>
        </div>
        <DqButton size="sm" type="text" @click="addMove(scene)">{{ copy('添加走位', 'Add move') }}</DqButton>
      </div>
      <div class="lv-staging__actions">
        <span class="lv-staging__note">{{ copy('保存后重算本场镜头的站位和机位，并重新打开制作方案确认。', 'Saving recomputes this scene\'s shots and reopens blueprint confirmation.') }}</span>
        <DqButton size="sm" type="primary" :loading="saving === scene.sceneId" @click="save(scene)">{{ copy('保存调度', 'Save staging') }}</DqButton>
      </div>
    </article>
    <p v-if="error" class="lv-staging__error">{{ error }}</p>

    <details v-if="world" class="lv-staging__world">
      <summary>{{ copy('共享世界：查看片场，确认扩建清单', 'Shared world: sets and additions') }}</summary>
      <WorldSetsPanel :world="world" />
    </details>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import WorldSetsPanel from './WorldSetsPanel.vue';
import { api } from '@/utils/api';
import { toast } from '@/utils/feedback';
import type { PrevizWorldSummary, SceneSpace, SceneStaging } from '@/types';

const props = defineProps<{ episodeId: string; locationId: string; seriesId?: string }>();
const emit = defineEmits<{ (e: 'saved'): void }>();

const { locale } = useI18n();
const copy = (zh: string, en: string) => (locale.value.startsWith('zh') ? zh : en);
const postures = computed(() => [
  { value: 'stand', label: copy('站', 'Stand') },
  { value: 'sit', label: copy('坐', 'Sit') },
  { value: 'lie', label: copy('躺', 'Lie') },
]);

interface StagedScene {
  sceneId: string;
  heading: string;
  beats: { id: string; label: string }[];
  draft: SceneStaging;
}

const scenes = ref<StagedScene[]>([]);
const people = ref<{ id: string; name: string }[]>([]);
const space = ref<SceneSpace | null>(null);
const world = ref<PrevizWorldSummary | null>(null);
const saving = ref('');
const error = ref('');

const setName = computed(() => space.value?.name || space.value?.space_id || '');
const fromWorld = computed(() => Boolean(space.value?.world_set_id));
const marks = computed(() => (space.value?.anchors ?? [])
  .filter((row) => row.kind === 'character_mark')
  .map((row) => ({ id: row.anchor_id, name: row.name || row.anchor_id })));

async function load() {
  const { episodeId, locationId } = props;
  error.value = '';
  const pipe = (await api.gen.scriptParseGetPipeline(episodeId)).script_pipeline;
  const spaces = (await api.production.listSceneSpaces(episodeId)).spaces;
  if (episodeId !== props.episodeId || locationId !== props.locationId) return;
  const here = Object.entries(pipe?.scene_artifacts ?? {})
    .filter(([, scene]) => scene.breakdown?.location_id === locationId && scene.staging?.positions);
  space.value = spaces.find((row) => row.space_id === here[0]?.[1].breakdown?.space_id) ?? null;
  people.value = (pipe?.entity_registry?.characters ?? [])
    .map((row) => ({ id: row.character_id, name: row.name || row.character_id }));
  scenes.value = here.map(([sceneId, scene]) => ({
    sceneId,
    heading: pipe?.scene_index?.find((row) => row.scene_id === sceneId)?.heading || sceneId,
    beats: (scene.analysis?.beats ?? []).map((beat, index) => ({
      id: beat.beat_id,
      label: `${index + 1}. ${beat.source_event || beat.beat_id}`,
    })),
    draft: {
      positions: (scene.staging?.positions ?? []).map((row) => ({ ...row, posture: row.posture || 'stand' })),
      moves: (scene.staging?.moves ?? []).map((row) => ({ ...row })),
    },
  }));
}

async function loadWorld() {
  const worlds = await api.longVideo.listPrevizWorlds();
  world.value = worlds.find((row) => row.bound_series?.some((s) => s.series_id === props.seriesId)) ?? null;
}

const fail = (e: unknown) => { error.value = e instanceof Error ? e.message : String(e); };

watch(() => [props.episodeId, props.locationId], () => {
  scenes.value = [];
  space.value = null;
  void load().catch(fail);
}, { immediate: true });
watch(() => props.seriesId, () => void loadWorld().catch(fail), { immediate: true });

function addPosition(scene: StagedScene) {
  scene.draft.positions.push({ character_id: people.value[0]?.id ?? '', anchor_id: marks.value[0]?.id, posture: 'stand' });
}

function addMove(scene: StagedScene) {
  scene.draft.moves.push({ beat_id: scene.beats[0]?.id, character_id: people.value[0]?.id ?? '', anchor_id: marks.value[0]?.id });
}

async function save(scene: StagedScene) {
  saving.value = scene.sceneId;
  error.value = '';
  try {
    await api.production.saveSceneStaging(props.episodeId, scene.sceneId, scene.draft);
    toast.success(copy('调度已保存，本场镜头已重算', 'Staging saved; shots recomputed'));
    emit('saved');
    await load();
  } catch (e) {
    fail(e);
  } finally {
    saving.value = '';
  }
}
</script>

<style scoped>
.lv-staging { display: grid; gap: 10px; }
.lv-staging__head { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
.lv-staging__head h4 { margin: 0; }
.lv-staging__head span, .lv-staging__note { color: var(--dq-label-tertiary); font-size: var(--film-text-xs); margin: 0; }
.lv-staging__scene { display: grid; gap: 8px; padding: 10px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); }
.lv-staging__group { display: grid; gap: 6px; justify-items: start; }
.lv-staging__label { color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-staging__row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.lv-staging select { max-width: 220px; padding: 6px 8px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); color: var(--ink); font: inherit; }
.lv-staging__row .lv-staging__beat { max-width: 280px; }
.lv-staging__exit { display: flex; align-items: center; gap: 4px; font-size: var(--film-text-xs); }
.lv-staging__actions { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.lv-staging__error { margin: 0; color: var(--dq-danger); font-size: var(--film-text-xs); }
</style>
