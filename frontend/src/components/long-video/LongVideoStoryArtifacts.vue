<template>
  <section class="lv-story-artifacts lv-section" :aria-label="$tt('video.longVideoArtifactsTitle')">
    <header class="lv-story-artifacts__header">
      <div class="lv-story-artifacts__heading">
        <p>{{ copy('流程：故事 → 分镜意图 → 空间编译 → 画面描述 → 确认制作方案（评审可在设置中开启）；镜头组不属于故事层级。', 'Flow: story → shot intent → spatial compile → picture writing → blueprint approval (review passes are a setting); ShotGroups are not story hierarchy.') }}</p>
      </div>
      <dl v-if="pipeline" class="lv-story-artifacts__totals" aria-label="Story artifact totals">
        <div><dt>{{ copy('场', 'Scenes') }}</dt><dd>{{ story.scenes.length }}</dd></div>
        <div><dt>{{ $tt('video.longVideoArtifactsBeats') }}</dt><dd>{{ beatCount }}</dd></div>
        <div><dt>{{ $tt('video.longVideoArtifactsDialogueOccurrences') }}</dt><dd>{{ story.dialogues.length }}</dd></div>
      </dl>
    </header>

    <div class="lv-story-artifacts__tabs" role="tablist" :aria-label="$tt('video.longVideoArtifactsSectionStory')">
      <button
        v-for="tab in tabs"
        :id="`lv-story-tab-${tab.id}`"
        :key="tab.id"
        type="button"
        role="tab"
        :aria-selected="activeTab === tab.id"
        :aria-controls="`lv-story-panel-${tab.id}`"
        :tabindex="activeTab === tab.id ? 0 : -1"
        :class="{ 'is-active': activeTab === tab.id }"
        @click="activeTab = tab.id"
        @keydown.left.prevent="moveTab(-1)"
        @keydown.right.prevent="moveTab(1)"
      >
        {{ tab.label }}
        <span v-if="tab.count != null">{{ tab.count }}</span>
      </button>
    </div>

    <div v-if="!pipeline" class="lv-story-artifacts__empty lv-story-artifacts__empty--page">
      <strong>{{ copy('尚无故事产物', 'No story artifacts yet') }}</strong>
      <p>{{ copy('完成剧本解析后，这里会显示真实的场、节拍与台词。', 'Story scenes, beats and dialogue appear here after script parsing.') }}</p>
    </div>

    <div
      v-else
      :id="`lv-story-panel-${activeTab}`"
      class="lv-story-artifacts__panel"
      role="tabpanel"
      :aria-labelledby="`lv-story-tab-${activeTab}`"
    >
      <!-- Episode overview: global story facts only. -->
      <div v-if="activeTab === 'overview'" class="lv-story-artifacts__overview">
        <div class="lv-story-artifacts__summary-grid">
          <article class="lv-story-card lv-story-card--lead">
            <span class="lv-story-card__label">{{ $tt('video.longVideoArtifactsLogline') }}</span>
            <p v-if="pipeline.story_map?.logline">{{ pipeline.story_map.logline }}</p>
            <p v-else class="lv-story-artifacts__muted">{{ copy('暂未生成一句话梗概。', 'No logline has been generated.') }}</p>
          </article>
          <article class="lv-story-card lv-story-card--lead">
            <span class="lv-story-card__label">{{ copy('类型与情绪', 'Genre and mood') }}</span>
            <p v-if="pipeline.story_map?.genre || pipeline.story_map?.mood">{{ [pipeline.story_map?.genre, pipeline.story_map?.mood].filter(Boolean).join(' · ') }}</p>
            <p v-else class="lv-story-artifacts__muted">{{ copy('暂未记录类型与情绪。', 'No genre or mood has been recorded.') }}</p>
          </article>
        </div>

        <div class="lv-story-artifacts__summary-grid">
          <article class="lv-story-card">
            <span class="lv-story-card__label">{{ copy('导演预设', 'Director profile') }}</span>
            <p>{{ pipeline.story_map?.director_profile_id || 'default' }}</p>
          </article>
          <section class="lv-story-section">
            <header class="lv-story-section__head"><h3>{{ $tt('video.longVideoArtifactsOpenQuestions') }}</h3><span>{{ story.openQuestionCount }}</span></header>
            <p v-if="!pipeline.story_map?.open_questions?.length" class="lv-story-artifacts__empty">{{ copy('暂无待确认问题。', 'No open questions recorded.') }}</p>
            <ul v-else class="lv-story-list"><li v-for="(item, index) in pipeline.story_map.open_questions" :key="`${index}-${item}`">{{ item }}</li></ul>
          </section>
        </div>
      </div>

      <!-- Scene → beat → shot. There is intentionally no ShotGroup column. -->
      <div v-else-if="activeTab === 'scenes'" class="lv-story-scenes">
        <nav v-if="story.scenes.length" class="lv-story-scenes__rail" :aria-label="copy('场列表', 'Scene list')">
          <button
            v-for="(scene, index) in story.scenes"
            :key="scene.sceneId"
            type="button"
            :class="{ 'is-active': scene.sceneId === activeSceneId }"
            :aria-pressed="scene.sceneId === activeSceneId"
            @click="selectScene(scene.sceneId)"
          >
            <span class="lv-story-scenes__number">{{ String(index + 1).padStart(2, '0') }}</span>
            <span class="lv-story-scenes__scene-copy"><strong>{{ scene.heading }}</strong><small>{{ scene.sceneId }}<template v-if="scene.scene"> · {{ formatSourceLines(scene.scene.source_start_line, scene.scene.source_end_line) }}</template></small></span>
            <span class="lv-story-scenes__beat-count">{{ scene.beats.length }}</span>
          </button>
        </nav>
        <p v-else class="lv-story-artifacts__empty lv-story-artifacts__empty--page">{{ copy('暂无场索引或场故事产物。', 'No scene index or scene story artifacts.') }}</p>

        <div v-if="activeScene" class="lv-story-scenes__detail">
          <header class="lv-story-scene-head">
            <div><span class="lv-story-artifacts__id">{{ activeScene.sceneId }}</span><h3>{{ activeScene.heading }}</h3></div>
            <div class="lv-story-scene-head__meta">
              <span v-if="locationName(activeScene.continuity?.location_id)">{{ locationName(activeScene.continuity?.location_id) }}</span>
              <span v-if="activeScene.continuity?.story_time">{{ activeScene.continuity.story_time }}</span>
              <span v-if="activeScene.scene && formatSourceLines(activeScene.scene.source_start_line, activeScene.scene.source_end_line)">{{ formatSourceLines(activeScene.scene.source_start_line, activeScene.scene.source_end_line) }}</span>
            </div>
            <p v-if="activeScene.scene?.synopsis">{{ activeScene.scene.synopsis }}</p>
            <dl v-if="directorFacts.length" class="lv-story-beat__facts">
              <div v-for="fact in directorFacts" :key="fact.label"><dt>{{ fact.label }}</dt><dd>{{ fact.value }}</dd></div>
            </dl>
            <dl v-if="activeScene.artifact?.analysis?.pov_character_id || activeScene.artifact?.analysis?.dramatic_question" class="lv-story-beat__facts">
              <div v-if="activeScene.artifact?.analysis?.pov_character_id"><dt>{{ copy('视角人物', 'POV') }}</dt><dd>{{ characterName(activeScene.artifact.analysis.pov_character_id) }}</dd></div>
              <div v-if="activeScene.artifact?.analysis?.dramatic_question"><dt>{{ copy('戏剧问题', 'Dramatic question') }}</dt><dd>{{ activeScene.artifact.analysis.dramatic_question }}</dd></div>
            </dl>
          </header>

          <p v-if="!activeScene.beats.length" class="lv-story-artifacts__empty">{{ copy('该场尚未生成节拍。', 'No beats have been generated for this scene.') }}</p>
          <div v-else class="lv-story-beats">
            <article v-for="(entry, beatIndex) in activeScene.beats" :key="entry.beat.beat_id" class="lv-story-beat">
              <div class="lv-story-beat__rail"><span>{{ String(beatIndex + 1).padStart(2, '0') }}</span><i /></div>
              <div class="lv-story-beat__body">
                <header><span class="lv-story-artifacts__id">{{ entry.beat.beat_id }}</span><span v-if="entry.beat.beat_type">{{ entry.beat.beat_type }}</span></header>
                <dl class="lv-story-beat__facts">
                  <div><dt>{{ $tt('video.longVideoArtifactsBeatEvent') }} · source_event</dt><dd>{{ entry.beat.source_event || copy('未记录', 'Not recorded') }}</dd></div>
                  <div v-for="fact in beatCraft(entry.beat)" :key="fact.key"><dt>{{ fact.label }}</dt><dd>{{ fact.value }}</dd></div>
                </dl>
                <p class="lv-story-beat__source">{{ copy('原文行', 'Source') }} · {{ formatSourceLines(entry.beat.source_start_line, entry.beat.source_end_line) || copy('未记录', 'Not recorded') }}</p>
                <div class="lv-story-beat__shots">
                  <span class="lv-story-card__label">{{ copy('关联镜头', 'Related shots') }} · {{ entry.shots.length }}</span>
                  <p v-if="!entry.shots.length" class="lv-story-artifacts__muted">{{ copy('没有镜头引用此节拍。', 'No shot references this beat.') }}</p>
                  <div v-else class="lv-story-shot-links">
                    <button v-for="shot in entry.shots" :key="shot.shot_id" type="button" :title="copy('打开镜头', 'Open shot')" @click="emit('open-shot', shot.shot_id)">
                      <span class="lv-story-artifacts__id">{{ shot.shot_id }}</span>
                      <span>{{ [shot.shot_size, shot.shot_function].filter(Boolean).join(' · ') }}</span>
                      <strong>{{ shotLine(shot) }}</strong>
                      <span aria-hidden="true">↗</span>
                    </button>
                  </div>
                </div>
              </div>
            </article>
          </div>

          <section v-if="activeScene.unlinkedShots.length" class="lv-story-unlinked">
            <h4>{{ copy('本场未关联到已知节拍的镜头', 'Shots in this scene without a known beat link') }}</h4>
            <p>{{ copy('保留显示用于排查，不归入任何故事节拍。', 'Shown for diagnosis; these shots are not assigned to a story beat.') }}</p>
            <button v-for="shot in activeScene.unlinkedShots" :key="shot.shot_id" type="button" @click="emit('open-shot', shot.shot_id)">{{ shot.shot_id }} ↗</button>
          </section>
        </div>
      </div>

      <!-- Shot-owned dialogue lines. -->
      <div v-else-if="activeTab === 'dialogue'" class="lv-story-dialogue">
        <header class="lv-story-section__head"><div><h3>{{ $tt('video.longVideoArtifactsDialogueOccurrences') }}</h3><p>{{ copy('按镜头展示 dialogue_lines。说话人姓名从角色文件读取。', 'Dialogue lines from each shot. Speaker names come from the character files.') }}</p></div><span>{{ story.dialogues.length }}</span></header>
        <p v-if="!story.dialogues.length" class="lv-story-artifacts__empty lv-story-artifacts__empty--page">{{ copy('镜头尚未写入台词。', 'No shot has dialogue lines yet.') }}</p>
        <div v-else class="lv-story-dialogue__groups">
          <section v-for="group in dialogueGroups" :key="group.sceneId" class="lv-story-dialogue__scene">
            <button type="button" class="lv-story-dialogue__scene-head" @click="openScene(group.sceneId)"><span>{{ group.sceneHeading }}</span><small>{{ group.sceneId }} · {{ group.rows.length }}</small></button>
            <article v-for="row in group.rows" :key="`${row.shotId}-${row.lineIndex}`" class="lv-dialogue-row">
              <header>
                <button type="button" class="lv-story-artifacts__id" @click="emit('open-shot', row.shotId)">{{ row.shotId }}</button>
                <strong>{{ row.kind === 'voiceover' ? copy('旁白', 'Voiceover') : (row.speakerName || copy('说话人未解析', 'Unresolved speaker')) }}</strong>
                <span class="lv-story-chip">{{ dialogueSpeechKindLabel(row.kind, uiLocale) }}</span>
                <span class="lv-story-chip">{{ dialogueVisibilityLabel(row.visibility, uiLocale) }}</span>
              </header>
              <blockquote>{{ row.text }}</blockquote>
              <dl class="lv-dialogue-row__evidence">
                <div><dt>kind</dt><dd>{{ row.kind }}</dd></div>
                <div><dt>speaker_id</dt><dd>{{ row.speakerId || (row.kind === 'voiceover' ? '—' : copy('未解析', 'Unresolved')) }}</dd></div>
              </dl>
            </article>
          </section>
        </div>
      </div>

      <!-- Continuity state per scene. -->
      <div v-else-if="activeTab === 'continuity'" class="lv-story-continuity">
        <header class="lv-story-section__head"><div><h3>{{ $tt('video.longVideoArtifactsContinuity') }}</h3><p>{{ copy('逐场展示连续性状态；空缺字段保持未记录。', 'Continuity state by scene; missing fields remain unrecorded.') }}</p></div><span>{{ continuityRows.length }}</span></header>
        <p v-if="!continuityRows.length" class="lv-story-artifacts__empty lv-story-artifacts__empty--page">{{ copy('暂无逐场连续性状态。', 'No scene continuity states have been recorded.') }}</p>
        <div v-else class="lv-continuity-list">
          <article v-for="row in continuityRows" :key="row.sceneId" class="lv-continuity-card">
            <header><div><span class="lv-story-artifacts__id">{{ row.sceneId }}</span><h3>{{ row.heading }}</h3></div><button type="button" @click="openScene(row.sceneId)">{{ copy('查看场与节拍', 'View scene & beats') }} ↗</button></header>
            <p v-if="!row.state" class="lv-story-artifacts__empty">{{ copy('该场暂无场拆解记录。', 'This scene has no breakdown record.') }}</p>
            <template v-else>
              <dl class="lv-continuity-card__location">
                <div><dt>{{ copy('场景', 'Scene') }}</dt><dd>{{ locationLabel(row.state?.location_id) }}</dd></div>
                <div><dt>{{ $tt('video.longVideoArtifactsStoryTime') }}</dt><dd>{{ row.state?.story_time || copy('未记录', 'Not recorded') }}</dd></div>
                <div><dt>{{ copy('场景装扮', 'Scene look') }}</dt><dd>{{ row.state.location_look_id || copy('未记录', 'Not recorded') }}</dd></div>
              </dl>
              <p v-if="sceneAir(row.state)" class="lv-continuity-card__notes">{{ copy('天气与光线', 'Weather and light') }} · {{ sceneAir(row.state) }}</p>
              <p v-if="row.state.space_id" class="lv-continuity-card__notes">{{ copy('场景空间', 'Space') }} · {{ row.state.space_id }}</p>
              <p v-if="row.state.set_dressing" class="lv-continuity-card__notes">{{ copy('场内陈设', 'Set dressing') }} · {{ row.state.set_dressing }}</p>
              <p class="lv-continuity-card__notes">{{ copy('出场人物', 'Cast present') }} · {{ castLabel(row.state) }}</p>
            </template>
          </article>
        </div>
      </div>

    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ScriptPipeline, ScriptSceneBeat, ScriptShotListItem } from '@/types';
import {
  buildStoryProjection,
  dialogueSpeechKindLabel,
  dialogueVisibilityLabel,
  formatSourceLines,
  type StorySceneProjection,
} from '@/utils/longVideoArtifacts';

const props = withDefaults(defineProps<{
  pipeline: ScriptPipeline | null;
  selectedSceneId?: string | null;
}>(), { selectedSceneId: null });

const emit = defineEmits<{
  (e: 'select-scene', sceneId: string): void;
  (e: 'open-shot', shotId: string): void;
  (e: 'open-artifact'): void;
}>();

const { t: $tt, locale } = useI18n();
const uiLocale = computed(() => (locale.value.startsWith('zh') ? 'zh' : 'en'));
const copy = (zh: string, en: string) => (uiLocale.value === 'zh' ? zh : en);
const activeTab = ref<'overview' | 'scenes' | 'dialogue' | 'continuity'>('overview');
const localSceneId = ref('');
const story = computed(() => buildStoryProjection(props.pipeline));
const beatCount = computed(() => story.value.scenes.reduce((count, scene) => count + scene.beats.length, 0));
const tabs = computed(() => [
  { id: 'overview' as const, label: copy('整集概览', 'Episode overview'), count: null },
  { id: 'scenes' as const, label: copy('场与节拍', 'Scenes & beats'), count: story.value.scenes.length },
  { id: 'dialogue' as const, label: copy('台词', 'Dialogue'), count: story.value.dialogues.length },
  { id: 'continuity' as const, label: copy('连续性', 'Continuity'), count: story.value.scenes.filter((scene) => scene.continuity).length },
]);
const activeSceneId = computed(() => {
  if (props.selectedSceneId && story.value.scenes.some((scene) => scene.sceneId === props.selectedSceneId)) return props.selectedSceneId;
  if (localSceneId.value && story.value.scenes.some((scene) => scene.sceneId === localSceneId.value)) return localSceneId.value;
  return story.value.scenes[0]?.sceneId ?? '';
});
const activeScene = computed(() => story.value.scenes.find((scene) => scene.sceneId === activeSceneId.value) ?? null);
const directorFacts = computed(() => {
  const plan = activeScene.value?.artifact?.analysis;
  return [
    { label: copy('戏剧作用', 'Function'), value: plan?.dramatic_function },
    { label: copy('开场状态', 'Entry state'), value: plan?.entry_state },
    { label: copy('结束状态', 'Exit state'), value: plan?.exit_state },
    { label: copy('情绪走向', 'Emotional arc'), value: plan?.emotional_arc },
    { label: copy('轴线', 'Axis'), value: plan?.axis },
    { label: copy('站位与走位', 'Blocking'), value: plan?.blocking },
    { label: copy('景别节奏', 'Size rhythm'), value: plan?.size_rhythm },
  ].filter((fact) => typeof fact.value === 'string' && fact.value);
});
const dialogueGroups = computed(() => story.value.scenes.map((scene) => ({
  sceneId: scene.sceneId,
  sceneHeading: scene.heading,
  rows: story.value.dialogues.filter((row) => row.sceneId === scene.sceneId),
})).filter((group) => group.rows.length));
const continuityRows = computed(() => story.value.scenes.map((scene) => ({ sceneId: scene.sceneId, heading: scene.heading, state: scene.continuity })));

watch(() => props.selectedSceneId, (sceneId) => { if (sceneId) localSceneId.value = sceneId; }, { immediate: true });

function selectScene(sceneId: string) {
  localSceneId.value = sceneId;
  emit('select-scene', sceneId);
}
function openScene(sceneId: string) {
  selectScene(sceneId);
  activeTab.value = 'scenes';
}
function moveTab(direction: number) {
  const index = tabs.value.findIndex((tab) => tab.id === activeTab.value);
  const next = tabs.value[(index + direction + tabs.value.length) % tabs.value.length];
  if (next) {
    activeTab.value = next.id;
    requestAnimationFrame(() => document.getElementById(`lv-story-tab-${next.id}`)?.focus());
  }
}
function shotLine(shot: ScriptShotListItem) {
  const dialogue = shot.dialogue_lines?.map((line) => line.text).filter(Boolean).join(' ');
  return dialogue || shot.start_visual || shot.excerpt || copy('镜头内容未记录', 'Shot content not recorded');
}
function beatCraft(beat: ScriptSceneBeat) {
  const rows: Array<[keyof ScriptSceneBeat, string, string]> = [
    ['objective', '目标', 'Objective'],
    ['obstacle', '阻碍', 'Obstacle'],
    ['tactic', '策略', 'Tactic'],
    ['subtext', '潜台词', 'Subtext'],
    ['value_shift', '价值变化', 'Value shift'],
  ];
  return rows
    .map(([key, zh, en]) => ({ key, label: copy(zh, en), value: String(beat[key] ?? '').trim() }))
    .filter((row) => row.value);
}
function characterName(characterId?: string) {
  const id = characterId?.trim();
  if (!id) return '';
  return props.pipeline?.entity_registry?.characters?.find((row) => row.character_id === id)?.name || id;
}
function locationName(locationId?: string) {
  const id = locationId?.trim();
  if (!id) return '';
  return props.pipeline?.entity_registry?.locations?.find((row) => row.location_id === id)?.name || id;
}
function locationLabel(locationId?: string) {
  return locationName(locationId) || copy('未记录', 'Not recorded');
}
type ContinuityState = NonNullable<StorySceneProjection['continuity']>;
function sceneAir(state: ContinuityState) {
  return [state.weather, state.light, state.atmosphere].filter(Boolean).join(' · ');
}
function propName(entry: string) {
  const id = entry.split(':')[0];
  return props.pipeline?.entity_registry?.props?.find((row) => row.prop_id === id)?.name || id;
}
function castLabel(state: ContinuityState) {
  const held = new Map((state.cast_state ?? []).map((row) => [row.character_id, row.hand_props ?? []]));
  const names = (state.cast_present ?? []).map((id) => {
    const items = (held.get(id) ?? []).map(propName);
    return items.length ? `${characterName(id)}（${copy('持', 'holding')} ${items.join('、')}）` : characterName(id);
  });
  return names.join('、') || copy('未记录', 'Not recorded');
}
</script>

<style scoped>
.lv-story-artifacts { display: flex; flex-direction: column; gap: 16px; min-width: 0; min-height: 0; color: var(--ink); font-family: var(--dq-font-sans); }
.lv-story-artifacts *, .lv-story-artifacts *::before, .lv-story-artifacts *::after { box-sizing: border-box; }
.lv-story-artifacts__header { display: flex; align-items: flex-end; justify-content: space-between; flex-wrap: wrap; gap: 20px; }
.lv-story-artifacts__heading { max-width: 760px; }
.lv-story-artifacts__inventory { margin: 4px 0 8px; padding: 0; border: 0; background: transparent; color: var(--dq-accent); font: inherit; cursor: pointer; }
.lv-story-artifacts__heading h2 { margin: 2px 0 6px; font-family: var(--font-prose); font-size: var(--film-text-2xl); font-weight: 650; color: var(--dq-label-primary); }
.lv-story-artifacts__heading > p:last-child { margin: 0; color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); line-height: 1.55; }
.lv-story-artifacts__totals { display: flex; margin: 0; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--panel); overflow: hidden; }
.lv-story-artifacts__totals div { min-width: 70px; padding: 10px 14px; text-align: center; }
.lv-story-artifacts__totals div + div { border-left: 1px solid var(--line); }
.lv-story-artifacts__totals dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-artifacts__totals dd { margin: 2px 0 0; color: var(--dq-label-primary); font-size: var(--film-text-lg); font-weight: 650; font-variant-numeric: tabular-nums; }
.lv-story-artifacts__tabs { display: flex; gap: 4px; padding: 4px; overflow-x: auto; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--panel); }
.lv-story-artifacts__tabs button { display: flex; align-items: center; justify-content: center; gap: 7px; flex: 1 0 auto; min-height: 34px; padding: 6px 14px; border: 0; border-radius: var(--film-radius-sm); background: transparent; color: var(--dq-label-secondary); font: inherit; font-size: var(--dq-font-size-caption); cursor: pointer; }
.lv-story-artifacts__tabs button:hover { background: var(--dq-fill-control-hover); }
.lv-story-artifacts__tabs button.is-active { background: var(--dq-accent-tint-strong); color: var(--accent); font-weight: 650; }
.lv-story-artifacts__tabs button span { min-width: 18px; padding: 1px 5px; border-radius: var(--film-radius-pill); background: var(--dq-fill-muted-control); font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; }
.lv-story-artifacts__panel { min-width: 0; min-height: 0; }
.lv-story-artifacts__overview { display: flex; flex-direction: column; gap: 16px; }
.lv-story-artifacts__summary-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; }
.lv-story-card, .lv-story-section { min-width: 0; padding: 18px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px); background: var(--panel); }
.lv-story-card__label { color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); font-weight: 600; }
.lv-story-card--lead p { margin: 10px 0 0; font-family: var(--font-prose); font-size: var(--film-text-lg); line-height: 1.65; white-space: pre-wrap; color: var(--dq-label-primary); }
.lv-story-section__head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; margin-bottom: 12px; }
.lv-story-section__head h3, .lv-story-review__summary h3 { margin: 0; font-size: var(--dq-font-size-body); font-weight: 650; color: var(--dq-label-primary); }
.lv-story-section__head p, .lv-story-review__summary p { margin: 5px 0 0; font-size: var(--dq-font-size-caption); color: var(--dq-label-tertiary); line-height: 1.45; }
.lv-story-section__head > span { color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); }
.lv-story-artifacts__empty { margin: 0; padding: 18px; border: 1px dashed var(--line); border-radius: var(--film-radius-sm); color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); line-height: 1.55; text-align: center; }
.lv-story-artifacts__empty--page { padding: 48px 24px; background: color-mix(in srgb, var(--panel) 55%, transparent); }
.lv-story-artifacts__empty--page strong { display: block; margin-bottom: 8px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-body); }
.lv-story-artifacts__empty--page p { margin: 0; }
.lv-story-artifacts__muted { color: var(--dq-label-tertiary) !important; font-family: var(--dq-font-sans) !important; font-size: var(--dq-font-size-caption) !important; font-weight: 400; }
.lv-story-artifacts__id { font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); font-size: var(--film-text-2xs); color: var(--dq-label-tertiary); }
.lv-global-beats { display: flex; flex-direction: column; gap: 0; margin: 0; padding: 0; list-style: none; }
.lv-global-beats li { display: grid; grid-template-columns: 86px minmax(0, 1fr) auto; gap: 12px; align-items: start; padding: 12px 0; border-top: 1px solid var(--line); }
.lv-global-beats p { margin: 0; line-height: 1.55; color: var(--dq-label-primary); }
.lv-global-beats small { color: var(--dq-label-tertiary); }
.lv-story-artifacts__causes { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-list { display: flex; flex-direction: column; gap: 10px; margin: 0; padding-left: 20px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-body); line-height: 1.55; }
.lv-story-scenes { display: grid; grid-template-columns: minmax(190px, 240px) minmax(0, 1fr); gap: 16px; min-height: 360px; }
.lv-story-scenes__rail { display: flex; flex-direction: column; gap: 4px; align-self: start; max-height: 70vh; overflow-y: auto; padding: 8px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px); background: var(--panel); }
.lv-story-scenes__rail button { display: grid; grid-template-columns: 26px minmax(0, 1fr) 22px; gap: 8px; align-items: center; width: 100%; padding: 10px 8px; border: 0; border-radius: var(--film-radius-sm); background: transparent; color: var(--dq-label-secondary); text-align: left; cursor: pointer; }
.lv-story-scenes__rail button:hover { background: var(--dq-fill-control-hover); }
.lv-story-scenes__rail button.is-active { background: var(--dq-accent-tint-strong); color: var(--accent); }
.lv-story-scenes__number { font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; color: var(--dq-label-tertiary); }
.lv-story-scenes__scene-copy { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
.lv-story-scenes__scene-copy strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--dq-font-size-caption); }
.lv-story-scenes__scene-copy small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-scenes__beat-count { text-align: center; font-size: var(--film-text-2xs); color: var(--dq-label-tertiary); }
.lv-story-scenes__detail { min-width: 0; padding: 20px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px); background: var(--panel); }
.lv-story-scene-head { padding-bottom: 16px; border-bottom: 1px solid var(--line); }
.lv-story-scene-head h3 { margin: 4px 0 8px; font-family: var(--font-prose); font-size: var(--film-text-xl); color: var(--dq-label-primary); }
.lv-story-scene-head__meta { display: flex; flex-wrap: wrap; gap: 6px 14px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
.lv-story-scene-head > p { margin: 10px 0 0; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); line-height: 1.55; }
.lv-story-beats { display: flex; flex-direction: column; }
.lv-story-beat { display: grid; grid-template-columns: 34px minmax(0, 1fr); gap: 10px; padding-top: 18px; }
.lv-story-beat__rail { display: flex; flex-direction: column; align-items: center; gap: 8px; color: var(--accent); font-size: var(--film-text-2xs); font-variant-numeric: tabular-nums; }
.lv-story-beat__rail i { width: 1px; flex: 1; min-height: 50px; background: var(--line); }
.lv-story-beat:last-child .lv-story-beat__rail i { background: linear-gradient(var(--line), transparent); }
.lv-story-beat__body { min-width: 0; padding: 0 0 20px; border-bottom: 1px solid var(--line); }
.lv-story-beat__body > header { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.lv-story-beat__facts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; margin: 10px 0; }
.lv-story-beat__facts dt { margin-bottom: 4px; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-beat__facts dd { margin: 0; color: var(--dq-label-primary); font-size: var(--dq-font-size-body); line-height: 1.55; white-space: pre-wrap; }
.lv-story-beat__source { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-beat__shots { margin-top: 14px; padding: 12px; border-radius: var(--film-radius-sm); background: var(--film-inset); }
.lv-story-beat__shots > p { margin: 6px 0 0; }
.lv-story-shot-links { display: flex; flex-direction: column; gap: 6px; margin-top: 8px; }
.lv-story-shot-links button { display: grid; grid-template-columns: minmax(80px, auto) minmax(80px, auto) minmax(0, 1fr) 14px; gap: 10px; align-items: center; width: 100%; padding: 8px 10px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); color: var(--dq-label-secondary); text-align: left; cursor: pointer; }
.lv-story-shot-links button:hover { border-color: color-mix(in srgb, var(--accent) 35%, var(--line)); color: var(--accent); }
.lv-story-shot-links button strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--dq-font-size-caption); font-weight: 500; }
.lv-story-unlinked { margin-top: 18px; padding: 14px; border: 1px dashed var(--line); border-radius: var(--film-radius-sm); }
.lv-story-unlinked h4 { margin: 0; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
.lv-story-unlinked p { margin: 4px 0 10px; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-unlinked button { margin: 0 6px 6px 0; padding: 4px 8px; border: 1px solid var(--line); border-radius: var(--film-radius-xs); background: transparent; color: var(--accent); cursor: pointer; }
.lv-story-dialogue, .lv-story-continuity { padding: 20px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px); background: var(--panel); }
.lv-story-dialogue__groups { display: flex; flex-direction: column; gap: 20px; }
.lv-story-dialogue__scene-head { display: flex; justify-content: space-between; align-items: center; gap: 10px; width: 100%; margin-bottom: 8px; padding: 0 0 8px; border: 0; border-bottom: 1px solid var(--line); background: transparent; color: var(--dq-label-primary); text-align: left; cursor: pointer; }
.lv-story-dialogue__scene-head small { color: var(--dq-label-tertiary); }
.lv-dialogue-row { padding: 16px 4px; border-bottom: 1px solid var(--line); }
.lv-dialogue-row:last-child { border-bottom: 0; }
.lv-dialogue-row > header { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.lv-dialogue-row > header button.lv-story-artifacts__id { padding: 0; border: 0; background: transparent; cursor: pointer; }
.lv-dialogue-row > header strong { color: var(--accent); font-size: var(--dq-font-size-caption); }
.lv-story-chip { display: inline-flex; padding: 2px 7px; border-radius: var(--film-radius-pill); background: var(--dq-fill-muted-control); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.lv-dialogue-row blockquote { margin: 12px 0 8px; padding-left: 14px; border-left: 2px solid var(--accent); font-family: var(--font-prose); font-size: var(--film-text-lg); line-height: 1.7; color: var(--dq-label-primary); white-space: pre-wrap; }
.lv-dialogue-row__cue { margin: 0 0 8px 16px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
.lv-dialogue-row__evidence { display: flex; flex-wrap: wrap; gap: 8px 20px; margin: 12px 0; }
.lv-dialogue-row__evidence div { display: flex; gap: 6px; font-size: var(--film-text-2xs); }
.lv-dialogue-row__evidence dt { color: var(--dq-label-tertiary); }
.lv-dialogue-row__evidence dd { margin: 0; color: var(--dq-label-secondary); }
.lv-dialogue-row__quote { margin: 0; padding: 8px 10px; border-radius: var(--film-radius-sm); background: var(--film-inset); color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); white-space: pre-wrap; }
.lv-dialogue-row__quote span { margin-right: 8px; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-continuity-list { display: flex; flex-direction: column; gap: 14px; }
.lv-continuity-card { padding: 16px; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--film-inset); }
.lv-continuity-card > header { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.lv-continuity-card h3 { margin: 3px 0 0; font-size: var(--dq-font-size-body); color: var(--dq-label-primary); }
.lv-continuity-card > header button { padding: 5px 8px; border: 0; background: transparent; color: var(--accent); font-size: var(--dq-font-size-caption); cursor: pointer; }
.lv-continuity-card__location { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; margin: 16px 0; }
.lv-continuity-card dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-continuity-card dd { margin: 4px 0 0; color: var(--dq-label-primary); font-size: var(--dq-font-size-caption); overflow-wrap: anywhere; }
.lv-continuity-card__states { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.lv-continuity-card__states section { min-width: 0; padding: 12px; border-radius: var(--film-radius-sm); background: var(--panel); }
.lv-continuity-card__states h4 { margin: 0 0 10px; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
:deep(.lv-record-rows) { display: flex; flex-direction: column; gap: 8px; margin: 0; }
:deep(.lv-record-rows) div { padding-top: 7px; border-top: 1px solid var(--line); }
:deep(.lv-record-rows__empty) { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.45; }
.lv-continuity-card__notes { display: flex; flex-direction: column; gap: 5px; margin: 12px 0 0; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); }
.lv-story-review__summary { display: flex; align-items: flex-start; justify-content: space-between; gap: 20px; padding: 18px; border: 1px solid var(--line); border-radius: var(--dq-radius-group, 14px) 14px 0 0; background: var(--panel); }
.lv-story-review__summary dl { display: flex; gap: 20px; margin: 0; }
.lv-story-review__summary dl div { text-align: center; }
.lv-story-review__summary dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-story-review__summary dd { margin: 3px 0 0; font-size: var(--film-text-xl); font-weight: 650; color: var(--dq-label-primary); }
.lv-story-review__filters { display: flex; flex-wrap: wrap; gap: 6px; padding: 10px; border: 1px solid var(--line); border-top: 0; background: var(--panel); }
.lv-story-review__filters button { padding: 5px 10px; border: 1px solid transparent; border-radius: var(--film-radius-pill); background: transparent; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); cursor: pointer; }
.lv-story-review__filters button.is-active { border-color: var(--line); background: var(--dq-accent-tint-strong); color: var(--accent); }
.lv-story-review > .lv-story-artifacts__empty--page { border-top: 0; }
.lv-review-flow { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; margin: 0 0 12px; padding: 0; list-style: none; }
.lv-review-flow li { display: flex; align-items: center; gap: 9px; min-width: 0; padding: 9px 12px; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--panel); color: var(--dq-label-tertiary); }
.lv-review-flow li.is-done { color: var(--dq-label-secondary); }
.lv-review-flow li.is-current { border-color: var(--dq-accent-tint-strong); background: var(--dq-accent-tint); color: var(--dq-accent); }
.lv-review-flow__index { display: grid; place-items: center; width: 20px; height: 20px; border-radius: 50%; background: var(--dq-fill-muted-control); color: currentColor; font-size: var(--film-text-2xs); font-weight: 700; flex: 0 0 auto; }
.lv-review-flow li.is-current .lv-review-flow__index { background: var(--dq-accent); color: var(--dq-bg-elevated); }
.lv-review-flow__copy { display: flex; flex-direction: column; min-width: 0; }
.lv-review-flow__copy strong { font-size: var(--film-text-xs); font-weight: 650; }
.lv-review-flow__copy small { overflow: hidden; color: currentColor; font-size: var(--film-text-2xs); opacity: .8; text-overflow: ellipsis; white-space: nowrap; }
@media (max-width: 760px) { .lv-review-flow { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.lv-finding-list { display: flex; flex-direction: column; gap: 10px; padding-top: 12px; }
.lv-finding-card { padding: 16px; border: 1px solid var(--line); border-left: 3px solid var(--dq-label-tertiary); border-radius: var(--film-radius-sm); background: var(--panel); }
.lv-finding-card.is-blocker, .lv-finding-card.is-critical { border-left-color: var(--dq-danger); }
.lv-finding-card.is-major, .lv-finding-card.is-warning { border-left-color: var(--dq-warning); }
.lv-finding-card > header { display: flex; justify-content: space-between; gap: 12px; align-items: center; }
.lv-finding-card > header > div { display: flex; flex-wrap: wrap; align-items: center; gap: 7px; }
.lv-finding-card > header > strong { color: var(--dq-label-secondary); font-size: var(--film-text-2xs); font-weight: 500; }
.lv-story-chip--severity { color: var(--dq-warning); }
.lv-finding-card__problem { margin: 12px 0; color: var(--dq-label-primary); font-size: var(--dq-font-size-body); line-height: 1.55; white-space: pre-wrap; }
.lv-finding-card > dl { display: flex; flex-wrap: wrap; gap: 8px 20px; margin: 0 0 12px; }
.lv-finding-card > dl div { display: flex; gap: 6px; font-size: var(--film-text-2xs); }
.lv-finding-card dt { color: var(--dq-label-tertiary); }
.lv-finding-card dd { margin: 0; color: var(--dq-label-secondary); overflow-wrap: anywhere; }
.lv-finding-card code { font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); }
.lv-finding-card > section { padding: 10px 12px; border-radius: var(--film-radius-sm); background: var(--film-inset); }
.lv-finding-card > section > span { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-finding-card > section p { margin: 5px 0 0; color: var(--dq-label-secondary); font-size: var(--dq-font-size-caption); line-height: 1.5; white-space: pre-wrap; }
.lv-finding-card blockquote { margin: 10px 0 0; color: var(--dq-label-tertiary); font-size: var(--dq-font-size-caption); }
.lv-finding-card > small { display: block; margin-top: 8px; color: var(--dq-label-tertiary); }
button:focus-visible { outline: 2px solid color-mix(in srgb, var(--accent) 55%, transparent); outline-offset: 2px; }
@media (max-width: 960px) {
  .lv-story-scenes { grid-template-columns: 1fr; }
  .lv-story-scenes__rail { flex-direction: row; max-height: none; overflow-x: auto; overflow-y: hidden; }
  .lv-story-scenes__rail button { min-width: 210px; }
  .lv-story-shot-links button { grid-template-columns: minmax(80px, auto) minmax(0, 1fr) 14px; }
  .lv-story-shot-links button > span:nth-child(2) { display: none; }
}
@media (max-width: 720px) {
  .lv-story-artifacts__summary-grid, .lv-story-beat__facts, .lv-continuity-card__location, .lv-continuity-card__states { grid-template-columns: 1fr; }
  .lv-global-beats li { grid-template-columns: 70px minmax(0, 1fr); }
  .lv-story-artifacts__causes { grid-column: 2; }
  .lv-story-artifacts__totals { width: 100%; }
  .lv-story-artifacts__totals div { flex: 1; min-width: 0; padding-inline: 6px; }
  .lv-story-review__summary { flex-direction: column; }
  .lv-story-scenes__detail, .lv-story-dialogue, .lv-story-continuity { padding: 14px; }
}
</style>
