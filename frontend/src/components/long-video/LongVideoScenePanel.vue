<template>
  <section class="lv-scene-workshop lv-section" :style="projectAspectStyle">
    <div v-if="!scenes.length" class="lv-scene-workshop__empty">
      <div class="lv-scene-workshop__empty-card">
        <p class="lv-scene-workshop__empty-text">{{ $tt('video.longVideoSceneRosterEmpty') }}</p>
        <DqButton type="primary" @click="onAddScene">
          <DqIcon :size="12"><Plus /></DqIcon>
          {{ $tt('video.longVideoSceneAdd') }}
        </DqButton>
      </div>
    </div>

    <div v-else class="lv-scene-workshop__body">
      <nav class="lv-scene-workshop__sidebar" :aria-label="$tt('video.longVideoSceneSidebarAria')">
        <button
          v-for="(sc, si) in scenes"
          :key="sc.id"
          type="button"
          class="lv-scene-workshop__scene"
          :class="{ 'lv-scene-workshop__scene--active': selectedIndex === si }"
          @click="selectedIndex = si"
        >
          <div
            class="lv-scene-workshop__scene-thumb"
            :class="{ 'lv-scene-workshop__scene-thumb--empty': !primaryRefAsset(sc) }"
          >
            <img v-if="primaryRefAsset(sc)" :src="refUrl(primaryRefAsset(sc)!)" alt="" />
            <span v-else class="lv-scene-workshop__scene-initial">{{ sceneInitial(sc.name) }}</span>
          </div>
          <div class="lv-scene-workshop__scene-info">
            <span class="lv-scene-workshop__scene-name">{{ sc.name.trim() || $tt('video.longVideoSceneUntitled') }}</span>
            <span class="lv-scene-workshop__scene-meta">
              <span
                v-if="seriesLinked"
                class="lv-scene-workshop__source-badge"
                :class="sceneSource(sc) === 'series' ? 'is-series' : 'is-episode'"
              >
                {{
                  sceneSource(sc) === 'series'
                    ? $tt('video.longVideoCastSourceSeries')
                    : $tt('video.longVideoCastSourceEpisode')
                }}
              </span>
              {{
                sceneMasterRefAssetId(sc)
                  ? $tt('video.longVideoSceneMasterReady')
                  : $tt('video.longVideoSceneMasterMissing')
              }}
              ·
              {{ $tt('video.longVideoSceneVariantCount', { n: Math.max(0, sc.looks.length - 1) }) }}
            </span>
          </div>
          <span
            v-if="!sceneRefsComplete(sc)"
            class="lv-scene-workshop__scene-warn"
            :title="$tt('video.longVideoSceneRefMissing')"
          />
        </button>
        <button type="button" class="lv-scene-workshop__scene lv-scene-workshop__scene--add" @click="onAddScene">
          <span class="lv-scene-workshop__scene-add-icon" aria-hidden="true">
            <DqIcon :size="14"><Plus /></DqIcon>
          </span>
          <span>{{ $tt('video.longVideoSceneAdd') }}</span>
        </button>
      </nav>

      <div v-if="selectedScene" class="lv-scene-workshop__detail">
        <header class="lv-scene-workshop__detail-head">
          <div class="lv-scene-workshop__detail-identity">
            <div
              class="lv-scene-workshop__detail-avatar"
              :class="{ 'lv-scene-workshop__detail-avatar--photo': Boolean(primaryRefAsset(selectedScene)) }"
            >
              <img
                v-if="primaryRefAsset(selectedScene)"
                :src="refUrl(primaryRefAsset(selectedScene)!)"
                alt=""
              />
              <span v-else>{{ sceneInitial(selectedScene.name) }}</span>
            </div>
          <div class="lv-scene-workshop__detail-copy">
            <DqInput
              :model-value="selectedScene.name"
              size="sm"
              class="lv-scene-workshop__detail-name"
              :placeholder="$tt('video.longVideoSceneNamePh')"
              :disabled="identityReadOnly"
              @update:model-value="onSceneName(selectedIndex, $event)"
            />
            <div class="lv-scene-workshop__detail-meta">
              <span
                v-if="seriesLinked"
                class="lv-scene-workshop__detail-chip"
                :class="isSelectedSeriesRef ? 'is-series' : 'is-episode'"
              >
                {{
                  isSelectedSeriesRef
                    ? $tt('video.longVideoCastSourceSeries')
                    : $tt('video.longVideoCastSourceEpisode')
                }}
              </span>
              <span
                class="lv-scene-workshop__detail-chip"
                :class="{ 'is-complete': Boolean(sceneMasterRefAssetId(selectedScene)) }"
              >
                {{
                  sceneMasterRefAssetId(selectedScene)
                    ? $tt('video.longVideoSceneMasterReady')
                    : $tt('video.longVideoSceneMasterMissing')
                }}
              </span>
              <span class="lv-scene-workshop__detail-chip">
                {{ $tt('video.longVideoSceneVariantCount', { n: Math.max(0, selectedScene.looks.length - 1) }) }}
              </span>
              <span
                class="lv-scene-workshop__detail-chip"
                :class="{ 'is-complete': sceneRefsComplete(selectedScene) }"
              >
                {{
                  $tt('video.longVideoSceneReadyStat', {
                    ready: refCountForScene(selectedScene),
                    total: selectedScene.looks.length,
                  })
                }}
              </span>
            </div>
          </div>
        </div>
          <div class="lv-scene-workshop__detail-actions">
            <DqButton
              v-if="canRestoreFromSeries"
              size="sm"
              type="text"
              @click="emit('restore-series-master', selectedScene?.id)"
            >
              {{ $tt('video.longVideoRestoreSeriesMaster') }}
            </DqButton>
            <DqButton
              v-if="canPromoteSelectedToSeries"
              size="sm"
              type="text"
              @click="emit('promote-to-series', selectedScene!.id)"
            >
              {{ $tt('video.longVideoPromoteSceneToSeries') }}
            </DqButton>
            <DqButton size="sm" type="default" @click="addLook(selectedIndex)">
              <DqIcon :size="12"><Plus /></DqIcon>
              {{ $tt('video.longVideoSceneAddVariant') }}
            </DqButton>
            <DqButton
              type="primary"
              size="sm"
              :loading="saving"
              @click="emit('save')"
            >
              {{ $tt('video.longVideoSaveStepScenes') }}
            </DqButton>
            <DqIconButton
              type="text"
              size="sm"
              class="lv-scene-workshop__detail-delete"
              :label="$tt('video.longVideoSceneRemove')"
              @click="removeScene(selectedIndex)"
            >
              <DqIcon :size="14"><Delete /></DqIcon>
            </DqIconButton>
          </div>
        </header>

        <section
          v-if="masterLookEntry"
          class="lv-scene-workshop__master"
          :aria-label="$tt('video.longVideoSceneMasterSection')"
        >
          <div class="lv-scene-workshop__looks-head">
            <h3 class="lv-scene-workshop__looks-title">{{ $tt('video.longVideoSceneMasterSection') }}</h3>
            <p class="lv-scene-workshop__looks-hint">{{ $tt('video.longVideoSceneMasterSectionHint') }}</p>
          </div>
          <article
            class="lv-scene-workshop__look-card lv-scene-workshop__look-card--master"
            :class="{ 'lv-scene-workshop__look-card--ready': Boolean(masterLookEntry.look.reference_asset_id) }"
          >
            <div
              class="lv-scene-workshop__look-ref"
              :class="{
                'is-empty': !masterLookEntry.look.reference_asset_id,
                'is-loading': refGeneratingKey === refKey(selectedIndex, masterLookEntry.index),
              }"
            >
              <img
                v-if="masterLookEntry.look.reference_asset_id"
                :src="refUrl(masterLookEntry.look.reference_asset_id)"
                alt=""
              />
              <div v-else class="lv-scene-workshop__look-ref-empty">
                <DqIcon :size="22"><PictureFilled /></DqIcon>
              </div>
              <div
                v-if="refGeneratingKey === refKey(selectedIndex, masterLookEntry.index)"
                class="lv-scene-workshop__look-loading"
                aria-live="polite"
              >
                <DqIcon :size="20"><Loading /></DqIcon>
              </div>
              <div
                v-if="!lookReadOnly(selectedScene, masterLookEntry.look.id)"
                class="lv-scene-workshop__look-ref-overlay"
              >
                <button
                  type="button"
                  class="lv-scene-workshop__look-overlay-btn"
                  :disabled="batchGenerating || refGeneratingKey != null"
                  @click="emit('pick-ref-gallery', selectedIndex, masterLookEntry.index)"
                >
                  {{ $tt('video.longVideoSceneRefImport') }}
                </button>
                <button
                  v-if="masterLookEntry.look.reference_asset_id"
                  type="button"
                  class="lv-scene-workshop__look-overlay-btn lv-scene-workshop__look-overlay-btn--danger"
                  :disabled="batchGenerating || refGeneratingKey != null"
                  @click="emit('clear-ref', selectedIndex, masterLookEntry.index)"
                >
                  {{ $tt('video.longVideoClearShort') }}
                </button>
              </div>
            </div>

            <div class="lv-scene-workshop__look-meta">
              <span class="lv-scene-workshop__look-badge is-master">{{ $tt('video.longVideoSceneMasterBadge') }}</span>
              <span
                class="lv-scene-workshop__look-status"
                :class="masterLookEntry.look.reference_asset_id ? 'is-ready' : 'is-pending'"
              >
                {{
                  masterLookEntry.look.reference_asset_id
                    ? $tt('video.longVideoSceneRefReady')
                    : $tt('video.longVideoSceneRefMissing')
                }}
              </span>
            </div>

            <div class="lv-scene-workshop__look-body">
              <label class="lv-scene-workshop__field">
                <span class="lv-scene-workshop__field-label">{{ $tt('video.longVideoSceneBodyLabel') }}</span>
                <DqInput
                  :model-value="masterLookEntry.look.body"
                  type="textarea"
                  :rows="3"
                  class="lv-scene-workshop__look-desc"
                  :placeholder="$tt('video.longVideoSceneMasterBodyPh')"
                  :disabled="lookReadOnly(selectedScene, masterLookEntry.look.id)"
                  @update:model-value="onLookBody(selectedIndex, masterLookEntry.index, $event)"
                />
              </label>
              <label v-if="masterLookEntry.look.environment_prompt" class="lv-scene-workshop__field">
                <span class="lv-scene-workshop__field-label">{{ $tt('video.longVideoSceneEnvPromptLabel') }}</span>
                <DqInput
                  :model-value="masterLookEntry.look.environment_prompt || ''"
                  type="textarea"
                  :rows="3"
                  class="lv-scene-workshop__look-env"
                  :placeholder="$tt('video.longVideoSceneEnvPromptLabel')"
                  :disabled="lookReadOnly(selectedScene, masterLookEntry.look.id)"
                  @update:model-value="onLookEnvironmentPrompt(selectedIndex, masterLookEntry.index, $event)"
                />
              </label>
              <label
                v-if="masterLookEntry.look.reference_asset_id || masterLookEntry.look.vision_description"
                class="lv-scene-workshop__field"
              >
                <span class="lv-scene-workshop__field-label">{{ $tt('video.longVideoSceneVisionDescriptionPh') }}</span>
                <DqInput
                  :model-value="masterLookEntry.look.vision_description || ''"
                  type="textarea"
                  :rows="2"
                  class="lv-scene-workshop__look-vision"
                  :placeholder="$tt('video.longVideoSceneVisionDescriptionExamplePh')"
                  :disabled="lookReadOnly(selectedScene, masterLookEntry.look.id)"
                  @update:model-value="onLookVisionDescription(selectedIndex, masterLookEntry.index, $event)"
                />
              </label>
            </div>

            <section v-if="masterLookFacts" class="lv-scene-workshop__facts">
              <h4 class="lv-scene-workshop__facts-title">{{ uiLocale === 'zh' ? '环境要素' : 'Environment facts' }}</h4>
              <dl class="lv-scene-workshop__facts-list">
                <div><dt>{{ uiLocale === 'zh' ? '氛围' : 'Atmosphere' }}</dt><dd>{{ masterLookFacts.atmosphere || '—' }}</dd></div>
                <div><dt>{{ uiLocale === 'zh' ? '基础光' : 'Base lighting' }}</dt><dd>{{ masterLookFacts.baseLighting || '—' }}</dd></div>
                <div><dt>{{ uiLocale === 'zh' ? '固定陈设' : 'Fixed dressing' }}</dt><dd>{{ masterLookFacts.fixedProps.join(' · ') || '—' }}</dd></div>
                <div><dt>{{ uiLocale === 'zh' ? '空间锚点' : 'Spatial anchors' }}</dt><dd>{{ masterLookFacts.anchors.join(' · ') || '—' }}</dd></div>
                <div><dt>{{ uiLocale === 'zh' ? '场景道具' : 'Scene props' }}</dt><dd>{{ masterLookFacts.props.join(' · ') || '—' }}</dd></div>
              </dl>
              <p class="lv-scene-workshop__facts-hint">{{ uiLocale === 'zh' ? '固定陈设与空间锚点属于地点永久事实；临时置景（如雨后积水）归属场次元素。' : 'Fixed dressing and spatial anchors are permanent location facts; temporary staging belongs to scene elements.' }}</p>
            </section>

            <footer class="lv-scene-workshop__look-foot">
              <template v-if="!lookReadOnly(selectedScene, masterLookEntry.look.id)">
                <DqButton
                  size="sm"
                  type="default"
                  :loading="envExpandingKey === refKey(selectedIndex, masterLookEntry.index)"
                  :disabled="
                    batchGenerating
                    || refGeneratingKey != null
                    || Boolean(envExpandingKey)
                    || !(masterLookEntry.look.body || '').trim()
                  "
                  @click="emit('expand-env', selectedIndex, masterLookEntry.index)"
                >
                  {{ $tt('video.longVideoSceneEnvExpand') }}
                </DqButton>
                <DqButton
                  size="sm"
                  type="primary"
                  :loading="refGeneratingKey === refKey(selectedIndex, masterLookEntry.index)"
                  :disabled="batchGenerating || refGeneratingKey != null"
                  @click="emit('generate-ref', selectedIndex, masterLookEntry.index)"
                >
                  {{ $tt('video.longVideoSceneMasterGenerate') }}
                </DqButton>
                <DqButton
                  v-if="masterLookEntry.look.reference_asset_id"
                  size="sm"
                  type="text"
                  :loading="visionBackfillKey === refKey(selectedIndex, masterLookEntry.index)"
                  @click="emit('vision-backfill', selectedIndex, masterLookEntry.index)"
                >
                  {{ $tt('video.longVideoSceneVisionBackfill') }}
                </DqButton>
                <DqButton
                  v-if="canPromoteLook(selectedScene, masterLookEntry.look.id)"
                  size="sm"
                  type="text"
                  @click="emit('promote-look-to-series', selectedScene.id, masterLookEntry.look.id)"
                >
                  {{ $tt('video.longVideoPromoteLookToSeries') }}
                </DqButton>
              </template>
            </footer>
            <LongVideoEntityRelatedTasks
              v-if="projectId"
              :project-id="projectId"
              phase="scene_ref"
              :match="{ scene_id: selectedScene.id, scene_look_id: masterLookEntry.look.id }"
              :label="$tt('video.longVideoRelatedTasksSceneRef')"
              :refresh-token="refGeneratingKey"
              @retry="emit('generate-ref', selectedIndex, masterLookEntry.index)"
            />
          </article>
        </section>

        <div class="lv-scene-workshop__looks-head">
          <h3 class="lv-scene-workshop__looks-title">{{ $tt('video.longVideoSceneLooksSection') }}</h3>
          <p class="lv-scene-workshop__looks-hint">{{ $tt('video.longVideoSceneLooksSectionHint') }}</p>
        </div>

        <div v-if="!variantLookEntries.length" class="lv-scene-workshop__variants-empty">
          {{ $tt('video.longVideoSceneVariantsEmpty') }}
        </div>

        <div v-else class="lv-scene-workshop__looks">
          <article
            v-for="entry in variantLookEntries"
            :key="entry.look.id"
            class="lv-scene-workshop__look-card"
            :class="{ 'lv-scene-workshop__look-card--ready': Boolean(entry.look.reference_asset_id) }"
          >
            <div
              class="lv-scene-workshop__look-ref"
              :class="{
                'is-empty': !entry.look.reference_asset_id,
                'is-loading': refGeneratingKey === refKey(selectedIndex, entry.index),
              }"
            >
              <img
                v-if="entry.look.reference_asset_id"
                :src="refUrl(entry.look.reference_asset_id)"
                alt=""
              />
              <div v-else class="lv-scene-workshop__look-ref-empty">
                <DqIcon :size="22"><PictureFilled /></DqIcon>
              </div>
              <div
                v-if="refGeneratingKey === refKey(selectedIndex, entry.index)"
                class="lv-scene-workshop__look-loading"
                aria-live="polite"
              >
                <DqIcon :size="20"><Loading /></DqIcon>
              </div>
              <div
                v-if="!lookReadOnly(selectedScene, entry.look.id)"
                class="lv-scene-workshop__look-ref-overlay"
              >
                <button
                  type="button"
                  class="lv-scene-workshop__look-overlay-btn"
                  :disabled="batchGenerating || refGeneratingKey != null"
                  @click="emit('pick-ref-gallery', selectedIndex, entry.index)"
                >
                  {{ $tt('video.longVideoSceneRefImport') }}
                </button>
                <button
                  v-if="entry.look.reference_asset_id"
                  type="button"
                  class="lv-scene-workshop__look-overlay-btn lv-scene-workshop__look-overlay-btn--danger"
                  :disabled="batchGenerating || refGeneratingKey != null"
                  @click="emit('clear-ref', selectedIndex, entry.index)"
                >
                  {{ $tt('video.longVideoClearShort') }}
                </button>
              </div>
            </div>

            <div class="lv-scene-workshop__look-meta">
              <span
                class="lv-scene-workshop__look-status"
                :class="entry.look.reference_asset_id ? 'is-ready' : 'is-pending'"
              >
                {{
                  entry.look.reference_asset_id
                    ? $tt('video.longVideoSceneRefReady')
                    : $tt('video.longVideoSceneRefMissing')
                }}
              </span>
            </div>

            <div class="lv-scene-workshop__look-body">
              <label class="lv-scene-workshop__field">
                <span class="lv-scene-workshop__field-label">{{ $tt('video.longVideoSceneVariantPh') }}</span>
                <DqInput
                  :model-value="entry.look.label"
                  class="lv-scene-workshop__look-label"
                  :placeholder="formatSceneLookOptionLabel(entry.look, uiLocale)"
                  @update:model-value="onLookLabel(selectedIndex, entry.index, $event)"
                />
              </label>
              <label class="lv-scene-workshop__field">
                <span class="lv-scene-workshop__field-label">{{ $tt('video.longVideoSceneBodyLabel') }}</span>
                <DqInput
                  :model-value="entry.look.body"
                  type="textarea"
                  :rows="3"
                  class="lv-scene-workshop__look-desc"
                  :placeholder="$tt('video.longVideoSceneVariantBodyPh')"
                  @update:model-value="onLookBody(selectedIndex, entry.index, $event)"
                />
              </label>
              <label v-if="entry.look.environment_prompt" class="lv-scene-workshop__field">
                <span class="lv-scene-workshop__field-label">{{ $tt('video.longVideoSceneEnvPromptLabel') }}</span>
                <DqInput
                  :model-value="entry.look.environment_prompt || ''"
                  type="textarea"
                  :rows="3"
                  class="lv-scene-workshop__look-env"
                  :placeholder="$tt('video.longVideoSceneEnvPromptLabel')"
                  @update:model-value="onLookEnvironmentPrompt(selectedIndex, entry.index, $event)"
                />
              </label>
              <label
                v-if="entry.look.reference_asset_id || entry.look.vision_description"
                class="lv-scene-workshop__field"
              >
                <span class="lv-scene-workshop__field-label">{{ $tt('video.longVideoSceneVisionDescriptionPh') }}</span>
                <DqInput
                  :model-value="entry.look.vision_description || ''"
                  type="textarea"
                  :rows="2"
                  class="lv-scene-workshop__look-vision"
                  :placeholder="$tt('video.longVideoSceneVisionDescriptionExamplePh')"
                  @update:model-value="onLookVisionDescription(selectedIndex, entry.index, $event)"
                />
              </label>
            </div>

            <footer class="lv-scene-workshop__look-foot">
              <DqButton
                size="sm"
                type="default"
                :loading="envExpandingKey === refKey(selectedIndex, entry.index)"
                :disabled="
                  batchGenerating
                  || refGeneratingKey != null
                  || Boolean(envExpandingKey)
                  || !(entry.look.body || '').trim()
                "
                @click="emit('expand-env', selectedIndex, entry.index)"
              >
                {{ $tt('video.longVideoSceneEnvExpand') }}
              </DqButton>
              <DqButton
                size="sm"
                type="primary"
                :loading="refGeneratingKey === refKey(selectedIndex, entry.index)"
                :disabled="batchGenerating || refGeneratingKey != null || !hasMasterRef"
                @click="emit('generate-ref', selectedIndex, entry.index)"
              >
                {{ $tt('video.longVideoSceneVariantGenerateFromMaster') }}
              </DqButton>
              <DqButton
                v-if="entry.look.reference_asset_id"
                size="sm"
                type="text"
                :loading="visionBackfillKey === refKey(selectedIndex, entry.index)"
                @click="emit('vision-backfill', selectedIndex, entry.index)"
              >
                {{ $tt('video.longVideoSceneVisionBackfill') }}
              </DqButton>
              <DqButton
                v-if="canPromoteLook(selectedScene, entry.look.id)"
                size="sm"
                type="text"
                @click="emit('promote-look-to-series', selectedScene.id, entry.look.id)"
              >
                {{ $tt('video.longVideoPromoteLookToSeries') }}
              </DqButton>
              <DqIconButton
                type="text"
                size="sm"
                class="lv-scene-workshop__look-remove"
                :label="$tt('common.delete')"
                @click="removeLook(selectedIndex, entry.index)"
              >
                <DqIcon :size="12"><Close /></DqIcon>
              </DqIconButton>
            </footer>
            <LongVideoEntityRelatedTasks
              v-if="projectId"
              :project-id="projectId"
              phase="scene_ref"
              :match="{ scene_id: selectedScene.id, scene_look_id: entry.look.id }"
              :label="$tt('video.longVideoRelatedTasksSceneRef')"
              :refresh-token="refGeneratingKey"
              @retry="emit('generate-ref', selectedIndex, entry.index)"
            />
          </article>
        </div>
      <section v-if="selectedScene && (selectedSceneDesigns.length || relatedProps.length)" class="lv-director-designs">
        <h3>{{ locale.startsWith('zh') ? '导演设计与相关道具 · 只读' : 'Director design & related props · read-only' }}</h3>
        <details v-for="design in selectedSceneDesigns" :key="design.design_id"><summary>{{ design.design_id }}</summary>
          <p v-if="design.layout">{{ design.layout }}</p><p v-if="design.atmosphere">{{ design.atmosphere }}</p><p v-if="design.base_lighting">{{ design.base_lighting }}</p>
        </details>
        <p v-if="relatedProps.length">{{ locale.startsWith('zh') ? '道具' : 'Props' }}: {{ relatedProps.map((row) => row.name).join(locale.startsWith('zh') ? '、' : ', ') }}</p>
      </section>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Close, Delete, Loading, PictureFilled, Plus } from '@danqing/dq-shell';
import LongVideoEntityRelatedTasks from './LongVideoEntityRelatedTasks.vue';
import { api } from '@/utils/api';
import type { EpisodeSceneSource, LongVideoScene, LongVideoSceneLook } from '@/types';
import {
  createSceneEntry,
  createSceneLookEntry,
  formatSceneLookOptionLabel,
  isSceneMasterLook,
  sceneMasterLook,
  sceneMasterRefAssetId,
  projectReferencePixels,
} from '@/utils/longVideoProject';

type ScenePanelScene = LongVideoScene & {
  source?: EpisodeSceneSource;
  series_look_ids?: string[];
};

const props = defineProps<{
  scenes: ScenePanelScene[];
  visualDesigns?: Array<Extract<NonNullable<import('@/types').ScriptPipeline['visual_designs']>, unknown[]>[number]>;
  propsRegistry?: NonNullable<import('@/types').ScriptEntityRegistry['props']>;
  projectId?: string;
  refGeneratingKey?: string | null;
  envExpandingKey?: string | null;
  visionBackfillKey?: string | null;
  batchGenerating?: boolean;
  saving?: boolean;
  seriesLinked?: boolean;
  /** Project output_size — master / variant previews match storyboard ratio. */
  outputSize?: string;
  registryLocations?: NonNullable<import('@/types').ScriptEntityRegistry['locations']>;
  locationSceneFacts?: Record<string, { props: string[]; setDressing: string[] }>;
}>();

const projectAspectStyle = computed(() => {
  const { width, height } = projectReferencePixels(props.outputSize);
  return {
    '--lv-project-aspect': `${width} / ${height}`,
    '--lv-project-aspect-number': (width / height).toFixed(6),
  };
});

const emit = defineEmits<{
  (e: 'update:scenes', value: LongVideoScene[]): void;
  (e: 'save'): void;
  (e: 'restore-series-master', sceneId?: string): void;
  (e: 'promote-to-series', sceneId: string): void;
  (e: 'promote-look-to-series', sceneId: string, lookId: string): void;
  (e: 'generate-ref', sceneIndex: number, lookIndex: number): void;
  (e: 'expand-env', sceneIndex: number, lookIndex: number): void;
  (e: 'pick-ref-gallery', sceneIndex: number, lookIndex: number): void;
  (e: 'clear-ref', sceneIndex: number, lookIndex: number): void;
  (e: 'vision-backfill', sceneIndex: number, lookIndex: number): void;
}>();

const seriesLinked = computed(() => Boolean(props.seriesLinked));

const { t: $tt, locale } = useI18n();
const uiLocale = computed(() => (locale.value.startsWith('zh') ? 'zh' : 'en'));
const selectedIndex = ref(0);

const selectedScene = computed(() => props.scenes[selectedIndex.value] ?? null);
const masterLookFacts = computed(() => {
  const scene = selectedScene.value;
  if (!scene) return null;
  const reg = (props.registryLocations ?? []).find((loc) => loc.location_id === scene.id);
  const lookID = masterLookEntry.value?.look.id ?? scene.looks?.[0]?.id;
  const regLook = reg?.looks?.find((look) => look.look_id === lookID) ?? reg?.looks?.[0];
  const facts = props.locationSceneFacts?.[scene.id];
  const fixedProps = [...new Set([...(regLook?.fixed_props ?? []), ...(facts?.setDressing ?? [])])].filter(Boolean);
  const props_ = [...new Set(facts?.props ?? [])].filter(Boolean);
  return {
    atmosphere: regLook?.atmosphere ?? '',
    baseLighting: regLook?.base_lighting ?? '',
    fixedProps,
    anchors: [...new Set(regLook?.spatial_anchors ?? [])].filter(Boolean),
    props: props_,
  };
});

const selectedSceneDesigns = computed(() => (props.visualDesigns ?? []).filter((design) => design.entity_id === selectedScene.value?.id || selectedScene.value?.looks.some((look) => look.id === design.look_id)));
const relatedProps = computed(() => (props.propsRegistry ?? []).filter((row) => row.scene_ids?.includes(selectedScene.value?.id ?? '')));

const masterLookEntry = computed((): { look: LongVideoSceneLook; index: number } | null => {
  const sc = selectedScene.value;
  if (!sc) return null;
  const look = sceneMasterLook(sc);
  if (!look) return null;
  const index = sc.looks.findIndex((lk) => lk.id === look.id);
  return index >= 0 ? { look, index } : null;
});

const variantLookEntries = computed((): Array<{ look: LongVideoSceneLook; index: number }> => {
  const sc = selectedScene.value;
  if (!sc) return [];
  return sc.looks
    .map((look, index) => ({ look, index }))
    .filter((row) => !isSceneMasterLook(sc, row.look.id));
});

const hasMasterRef = computed(() => Boolean(sceneMasterRefAssetId(selectedScene.value)));

function sceneSource(sc: ScenePanelScene | null | undefined): EpisodeSceneSource {
  return sc?.source === 'series' ? 'series' : 'episode';
}

function seriesLookIds(sc: ScenePanelScene | null | undefined): string[] {
  return sc?.series_look_ids ?? [];
}

function isSeriesLook(sc: ScenePanelScene | null | undefined, lookId: string): boolean {
  return seriesLookIds(sc).includes(lookId);
}

const isSelectedSeriesRef = computed(() => sceneSource(selectedScene.value) === 'series');
const identityReadOnly = computed(() => seriesLinked.value && isSelectedSeriesRef.value);

const canPromoteSelectedToSeries = computed(() => {
  if (!seriesLinked.value || !selectedScene.value) return false;
  return sceneSource(selectedScene.value) === 'episode';
});

const canRestoreFromSeries = computed(() => {
  if (!seriesLinked.value || !isSelectedSeriesRef.value || !selectedScene.value) return false;
  return selectedScene.value.looks.some((lk) => !isSeriesLook(selectedScene.value, lk.id));
});

function canPromoteLook(sc: ScenePanelScene, lookId: string): boolean {
  if (!seriesLinked.value || sceneSource(sc) !== 'series') return false;
  return !isSeriesLook(sc, lookId);
}

function lookReadOnly(sc: ScenePanelScene | null | undefined, lookId: string): boolean {
  return Boolean(seriesLinked.value && isSeriesLook(sc, lookId));
}

watch(
  () => props.scenes.length,
  (n) => {
    if (selectedIndex.value >= n) selectedIndex.value = Math.max(0, n - 1);
  },
);

function refKey(si: number, li: number) {
  return `${si}-${li}`;
}

function refUrl(assetId: string) {
  return api.gallery.getImageUrl(`asset:${assetId}`);
}

function sceneInitial(name: string) {
  return (name.trim()[0] || '?').toUpperCase();
}

function primaryRefAsset(sc: LongVideoScene) {
  return sceneMasterRefAssetId(sc);
}

function refCountForScene(sc: LongVideoScene) {
  return sc.looks.filter((lk) => Boolean(lk.reference_asset_id)).length;
}

function sceneRefsComplete(sc: LongVideoScene) {
  return sc.looks.length > 0 && sc.looks.every((lk) => Boolean(lk.reference_asset_id));
}

function patchScenes(next: LongVideoScene[]) {
  emit('update:scenes', next);
}

function onAddScene() {
  const loc = locale.value.startsWith('zh') ? 'zh' : 'en';
  const entry = createSceneEntry(loc === 'zh' ? '新场景' : 'New scene', loc);
  patchScenes([...props.scenes, entry]);
  selectedIndex.value = props.scenes.length;
}

function removeScene(si: number) {
  const next = props.scenes.filter((_, i) => i !== si);
  patchScenes(next);
  if (selectedIndex.value >= next.length) {
    selectedIndex.value = Math.max(0, next.length - 1);
  }
}

function onSceneName(si: number, name: string) {
  const sc = props.scenes[si];
  if (!sc || (seriesLinked.value && sceneSource(sc) === 'series')) return;
  patchScenes(props.scenes.map((row, i) => (i === si ? { ...row, name } : row)));
}

function addLook(si: number) {
  const sc = props.scenes[si];
  if (!sc) return;
  const loc = locale.value.startsWith('zh') ? 'zh' : 'en';
  const lk = createSceneLookEntry(sc.name, loc === 'zh' ? '变体' : 'variant', loc);
  patchScenes(props.scenes.map((s, i) => (i === si ? { ...s, looks: [...s.looks, lk] } : s)));
}

function removeLook(si: number, li: number) {
  const sc = props.scenes[si];
  const lookId = sc?.looks[li]?.id ?? '';
  if (!sc || isSceneMasterLook(sc, lookId) || lookReadOnly(sc, lookId)) return;
  patchScenes(
    props.scenes.map((row, i) => {
      if (i !== si) return row;
      return { ...row, looks: row.looks.filter((_, j) => j !== li) };
    }),
  );
}

function onLookLabel(si: number, li: number, label: string) {
  const sc = props.scenes[si];
  const lookId = sc?.looks[li]?.id ?? '';
  if (!sc || lookReadOnly(sc, lookId)) return;
  patchScenes(
    props.scenes.map((row, i) =>
      i !== si
        ? row
        : {
            ...row,
            looks: row.looks.map((lk, j) => (j === li ? { ...lk, label } : lk)),
          },
    ),
  );
}

function onLookBody(si: number, li: number, body: string) {
  const sc = props.scenes[si];
  const lookId = sc?.looks[li]?.id ?? '';
  if (!sc || lookReadOnly(sc, lookId)) return;
  patchScenes(
    props.scenes.map((row, i) =>
      i !== si
        ? row
        : {
            ...row,
            looks: row.looks.map((lk, j) =>
              j === li ? { ...lk, body, environment_prompt: undefined } : lk,
            ),
          },
    ),
  );
}

function onLookEnvironmentPrompt(si: number, li: number, environmentPrompt: string) {
  const trimmed = environmentPrompt.trim();
  patchScenes(
    props.scenes.map((sc, i) =>
      i !== si
        ? sc
        : {
            ...sc,
            looks: sc.looks.map((lk, j) => {
              if (j !== li) return lk;
              const next = { ...lk, environment_prompt: trimmed || undefined };
              if (!trimmed) delete next.environment_prompt;
              return next;
            }),
          },
    ),
  );
}

function onLookVisionDescription(si: number, li: number, visionDescription: string) {
  const trimmed = visionDescription.trim();
  patchScenes(
    props.scenes.map((sc, i) =>
      i !== si
        ? sc
        : {
            ...sc,
            looks: sc.looks.map((lk, j) => {
              if (j !== li) return lk;
              const next = { ...lk, vision_description: trimmed || undefined };
              if (!trimmed) delete next.vision_description;
              return next;
            }),
          },
    ),
  );
}
</script>

<style scoped>
.lv-scene-workshop {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  width: 100%;
  box-sizing: border-box;
}

.lv-scene-workshop__empty {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 240px;
}

.lv-scene-workshop__empty-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 14px;
  padding: 36px 40px;
  border-radius: 14px;
  border: 1px dashed color-mix(in srgb, var(--dq-accent) 25%, var(--dq-border-subtle));
  background: color-mix(in srgb, var(--dq-surface-elevated) 45%, transparent);
  box-shadow: inset 0 1px 0 color-mix(in srgb, white 4%, transparent);
}

.lv-scene-workshop__empty-text {
  margin: 0;
  font-size: var(--dq-font-size-body);
  line-height: 1.5;
  color: var(--dq-label-tertiary);
  text-align: center;
  max-width: 280px;
}

.lv-scene-workshop__body {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr);
  gap: 18px;
  overflow: hidden;
  font-family: var(--dq-font-sans);
}

.lv-scene-workshop__sidebar {
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px 10px;
  border: 1px solid var(--line);
  border-radius: var(--dq-radius-group);
  background: var(--panel);
}

.lv-scene-workshop__scene {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 10px;
  border: 0;
  border-radius: 10px;
  background: transparent;
  color: var(--ink);
  cursor: pointer;
  text-align: left;
  transition: background 0.15s, color 0.15s;
}

.lv-scene-workshop__scene::before { display: none; }
.lv-scene-workshop__scene:hover { background: var(--dq-fill-control-hover); }

.lv-scene-workshop__scene--active {
  background: var(--dq-accent-tint-strong);
  color: var(--accent);
}

.lv-scene-workshop__scene--active .lv-scene-workshop__scene-name { color: var(--accent); }

.lv-scene-workshop__scene--add {
  justify-content: center;
  padding-left: 10px;
  color: var(--dq-label-tertiary);
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  border-style: solid;
  border-width: 1px;
  border-color: var(--line);
  margin-top: 4px;
}

.lv-scene-workshop__scene--add::before {
  display: none;
}

.lv-scene-workshop__scene-thumb {
  width: 52px;
  height: 36px;
  flex-shrink: 0;
  border-radius: 8px;
  overflow: hidden;
  background: var(--film-inset);
}

.lv-scene-workshop__scene-thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-scene-workshop__scene-thumb--empty {
  display: flex;
  align-items: center;
  justify-content: center;
  background: repeating-linear-gradient(
    -45deg,
    transparent,
    transparent 5px,
    color-mix(in srgb, var(--dq-label-tertiary) 7%, transparent) 5px,
    color-mix(in srgb, var(--dq-label-tertiary) 7%, transparent) 6px
  );
}

.lv-scene-workshop__scene-initial {
  font-size: var(--dq-font-size-body);
  font-weight: 700;
  color: var(--dq-label-secondary);
}

.lv-scene-workshop__scene-info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.lv-scene-workshop__scene-name {
  font-size: var(--dq-font-size-body);
  font-weight: 650;
  color: var(--dq-label-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-scene-workshop__scene-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  color: var(--dq-label-tertiary);
}

.lv-scene-workshop__source-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 11px;
  font-weight: 600;
}

.lv-scene-workshop__source-badge.is-series,
.lv-scene-workshop__detail-chip.is-series {
  color: var(--dq-label-secondary);
  background: color-mix(in srgb, var(--dq-fill-muted-control) 80%, var(--dq-border-subtle));
}

.lv-scene-workshop__source-badge.is-episode,
.lv-scene-workshop__detail-chip.is-episode {
  color: var(--dq-accent);
  background: color-mix(in srgb, var(--dq-accent) 12%, transparent);
}

.lv-scene-workshop__scene-warn {
  width: 8px;
  height: 8px;
  flex-shrink: 0;
  border-radius: 50%;
  background: var(--dq-warning);
}

.lv-scene-workshop__scene-add-icon {
  display: flex;
}

.lv-scene-workshop__detail {
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  display: flex;
  flex-direction: column;
  gap: 20px;
  padding: 24px;
  min-width: 0;
  width: 100%;
  border: 1px solid var(--line);
  border-radius: var(--dq-radius-group);
  background: var(--panel);
  box-sizing: border-box;
}

.lv-scene-workshop__detail-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 0 0 20px;
  border-bottom: 1px solid var(--line);
  flex-shrink: 0;
}

.lv-scene-workshop__detail-identity {
  display: flex;
  align-items: center;
  gap: 14px;
  flex: 1;
  min-width: 0;
}

.lv-scene-workshop__detail-avatar {
  width: 60px;
  height: 42px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 10px;
  overflow: hidden;
  font-size: var(--dq-font-size-title);
  font-weight: 600;
  color: var(--accent);
  background: var(--dq-accent-tint-strong);
}

.lv-scene-workshop__detail-avatar--photo {
  padding: 0;
  background: var(--film-inset);
}

.lv-scene-workshop__detail-avatar img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-scene-workshop__detail-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.lv-scene-workshop__detail-name {
  width: 100%;
  max-width: 420px;
}

.lv-scene-workshop__detail-name :deep(.dq-input) {
  width: 100%;
  padding: 0;
  font-family: var(--font-prose);
  font-size: 24px;
  font-weight: 600;
  line-height: 1.35;
  color: var(--dq-label-primary);
  background: transparent;
  border: none;
  box-shadow: none;
  border-radius: 8px;
}

.lv-scene-workshop__detail-name :deep(.dq-input::placeholder) {
  color: var(--dq-label-tertiary);
  font-weight: 500;
}

.lv-scene-workshop__detail-name :deep(.dq-input:hover:not(:disabled)) {
  background: color-mix(in srgb, var(--dq-fill-control) 35%, transparent);
}

.lv-scene-workshop__detail-name :deep(.dq-input:focus) {
  outline: none;
  background: color-mix(in srgb, var(--dq-fill-control) 50%, transparent);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--dq-accent) 22%, transparent);
  padding: 4px 10px;
}

.lv-scene-workshop__detail-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.lv-scene-workshop__detail-chip {
  display: inline-flex;
  align-items: center;
  padding: 3px 9px;
  border-radius: 999px;
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  color: var(--dq-label-secondary);
  background: var(--dq-fill-muted-control);
}

.lv-scene-workshop__detail-chip.is-complete {
  color: var(--dq-success);
  background: var(--dq-success-surface);
}

.lv-scene-workshop__detail-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  flex-shrink: 0;
}

.lv-scene-workshop__detail-delete {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  color: var(--dq-label-tertiary);
}

.lv-scene-workshop__detail-delete:hover {
  color: var(--dq-danger);
  background: color-mix(in srgb, var(--dq-danger) 7%, transparent);
}

.lv-scene-workshop__master {
  display: flex;
  flex-direction: column;
  gap: 0;
}

.lv-scene-workshop__look-card--master {
  max-width: 560px;
}

.lv-scene-workshop__look-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.lv-scene-workshop__look-badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: var(--dq-font-size-caption);
  font-weight: 600;
}

.lv-scene-workshop__look-badge.is-master {
  color: var(--accent);
  background: var(--dq-accent-tint-strong);
}

.lv-scene-workshop__variants-empty {
  margin: 0 0 8px;
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
  line-height: 1.45;
}

.lv-scene-workshop__looks-head {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0 0 14px;
}

.lv-scene-workshop__looks-title {
  margin: 0;
  font-size: var(--dq-font-size-body);
  font-weight: 650;
  color: var(--dq-label-primary);
}

.lv-scene-workshop__looks-hint {
  margin: 0;
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
  line-height: 1.4;
}

.lv-scene-workshop__looks {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 18px;
  align-content: start;
  width: 100%;
  max-width: 100%;
  min-width: 0;
}

.lv-scene-workshop__look-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
  overflow: hidden;
  background: transparent;
  border: 0;
}

.lv-scene-workshop__look-ref {
  position: relative;
  aspect-ratio: var(--lv-project-aspect, 16 / 9);
  width: min(100%, calc(48vh * var(--lv-project-aspect-number, 1.777778)));
  max-width: calc(480px * var(--lv-project-aspect-number, 1.777778));
  height: auto;
  margin-inline: auto;
  overflow: hidden;
  border-radius: 12px;
  background: var(--film-inset);
}

.lv-scene-workshop__look-ref img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-scene-workshop__look-status {
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  color: var(--dq-label-secondary);
  line-height: 1.35;
}

.lv-scene-workshop__look-status.is-ready {
  color: var(--dq-success);
}

.lv-scene-workshop__look-status.is-pending {
  color: var(--dq-warning);
}

.lv-scene-workshop__look-ref-empty {
  height: 100%;
  min-height: 140px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  color: var(--dq-label-tertiary);
  font-size: var(--dq-font-size-caption);
}

.lv-scene-workshop__look-loading {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, black 50%, transparent);
  color: white;
}

.lv-scene-workshop__look-ref-overlay {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: row;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: center;
  gap: 8px;
  opacity: 0;
  background: color-mix(in srgb, black 58%, transparent);
  transition: opacity 0.18s;
}

.lv-scene-workshop__look-ref:hover .lv-scene-workshop__look-ref-overlay {
  opacity: 1;
}

.lv-scene-workshop__look-overlay-btn {
  padding: 6px 12px;
  border-radius: 8px;
  border: 0.5px solid rgba(255, 255, 255, 0.22);
  background: rgba(255, 255, 255, 0.1);
  color: white;
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  cursor: pointer;
  transition: background 0.15s;
  white-space: nowrap;
}

.lv-scene-workshop__look-overlay-btn:hover {
  background: rgba(255, 255, 255, 0.18);
}

.lv-scene-workshop__look-overlay-btn--danger {
  border-color: color-mix(in srgb, var(--dq-danger) 50%, transparent);
  color: #ffc9c9;
}

.lv-scene-workshop__look-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 0;
}

.lv-scene-workshop__field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin: 0;
}

.lv-scene-workshop__field-label {
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  line-height: 1.35;
  color: var(--dq-label-secondary);
}

.lv-scene-workshop__look-desc :deep(textarea) {
  min-height: 76px;
  resize: vertical;
}

.lv-scene-workshop__look-foot {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: 6px;
  padding: 0;
  margin-top: 0;
}

.lv-scene-workshop__look-foot :deep(.dq-btn) {
  flex: 0 1 auto;
  min-width: 0;
  white-space: nowrap;
}

.lv-scene-workshop__look-remove {
  margin-left: auto;
  color: var(--dq-label-tertiary);
}

@media (max-width: 900px) {
  .lv-scene-workshop__body {
    grid-template-columns: 1fr;
  }

  .lv-scene-workshop__sidebar {
    flex-direction: row;
    overflow-x: auto;
    overflow-y: hidden;
  }

  .lv-scene-workshop__scene {
    width: auto;
    min-width: 168px;
  }

  .lv-scene-workshop__scene::before {
    display: none;
  }

  .lv-scene-workshop__detail-actions {
    width: 100%;
    padding-left: 0;
    border-left: none;
    padding-top: 8px;
    border-top: 0.5px solid var(--dq-border-subtle);
    justify-content: flex-end;
  }

  .lv-scene-workshop__looks {
    grid-template-columns: 1fr;
  }

  .lv-scene-workshop__look-foot {
    flex-wrap: wrap;
  }
}

@media (min-width: 901px) and (max-width: 1200px) {
  .lv-scene-workshop__looks {
    grid-template-columns: 1fr;
  }
}
.lv-director-designs { margin-top: 18px; padding: 16px; border: 1px solid var(--dq-border); border-radius: 10px; background: var(--dq-bg-container); }
.lv-director-designs h3 { margin: 0 0 10px; font-size: 14px; }
.lv-director-designs details + details { margin-top: 8px; }
.lv-director-designs p { margin: 8px 0 0; white-space: pre-wrap; color: var(--dq-text-secondary); }
.lv-scene-workshop__facts { margin-top: 12px; padding: 12px 14px; border: 1px solid var(--line); border-radius: 12px; background: var(--dq-fill-secondary, var(--panel)); }
.lv-scene-workshop__facts-title { margin: 0 0 8px; font-size: 13px; }
.lv-scene-workshop__facts-list { display: grid; gap: 6px; margin: 0; }
.lv-scene-workshop__facts-list > div { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 10px; align-items: baseline; }
.lv-scene-workshop__facts-list dt { color: var(--dq-label-secondary); font-size: 12px; white-space: nowrap; }
.lv-scene-workshop__facts-list dd { margin: 0; font-size: 13px; line-height: 1.6; word-break: break-word; }
.lv-scene-workshop__facts-hint { margin: 8px 0 0; color: var(--dq-label-tertiary, var(--dq-label-secondary)); font-size: 11px; line-height: 1.5; }
</style>
