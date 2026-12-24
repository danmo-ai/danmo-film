<template>
  <section class="lv-scene-workshop lv-section" :style="episodeAspectStyle">
    <LongVideoDeleteEntityDialog
      :open="Boolean(deleteTarget)"
      :name="deleteTarget?.name || ''"
      :kind-label="isZh ? '场景' : 'Scene'"
      :title="isZh ? '删除场景并备份' : 'Delete scene and back up'"
      @cancel="deleteTarget = null"
      @confirm="confirmEntityDelete"
    />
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
          :aria-pressed="selectedIndex === si"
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
              <span class="lv-scene-workshop__scene-status">
                {{
                  sceneMasterRefAssetId(sc)
                    ? $tt('video.longVideoSceneMasterReady')
                    : $tt('video.longVideoSceneMasterMissing')
                }}
                <template v-if="sc.looks.length > 1">
                  · {{ $tt('video.longVideoSceneVariantCount', { n: sc.looks.length - 1 }) }}
                </template>
              </span>
            </span>
          </div>
        </button>
        <button type="button" class="lv-scene-workshop__scene lv-scene-workshop__scene--add" @click="onAddScene">
          <span class="lv-scene-workshop__scene-add-icon" aria-hidden="true">
            <DqIcon :size="14"><Plus /></DqIcon>
          </span>
          <span>{{ $tt('video.longVideoSceneAdd') }}</span>
        </button>
      </nav>

      <div
        v-if="selectedScene"
        class="lv-scene-workshop__detail"
        :aria-busy="Boolean(pendingDeletion)"
      >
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
            <DqButton size="sm" type="default" :disabled="Boolean(pendingDeletion)" @click="addLook(selectedIndex)">
              <DqIcon :size="12"><Plus /></DqIcon>
              {{ $tt('video.longVideoSceneAddVariant') }}
            </DqButton>
            <DqButton
              type="primary"
              size="sm"
              :loading="saving"
              :disabled="Boolean(pendingDeletion)"
              @click="emit('save')"
            >
              {{ $tt('video.longVideoSaveStepScenes') }}
            </DqButton>
            <DqIconButton
              type="text"
              size="sm"
              class="lv-scene-workshop__detail-delete"
              :class="{ 'is-pending': pendingDeletion === 'scene' }"
              :label="$tt('video.longVideoSceneRemove')"
              :disabled="Boolean(pendingDeletion)"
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
            :class="{ 'lv-scene-workshop__look-card--ready': lookReady(masterLookEntry.look) }"
          >
            <div
              class="lv-scene-workshop__look-ref lv-media-hover-host"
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
              <div v-else class="lv-scene-workshop__look-ref-empty lv-media-hover-empty">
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
                class="lv-scene-workshop__look-ref-overlay lv-media-hover"
              >
                <button
                  type="button"
                  class="lv-scene-workshop__look-overlay-btn lv-media-hover-btn"
                  :disabled="batchGenerating || refGeneratingKey != null"
                  @click="emit('pick-ref-gallery', selectedIndex, masterLookEntry.index)"
                >
                  {{ refImportLabel }}
                </button>
                <button
                  v-if="masterLookEntry.look.reference_asset_id"
                  type="button"
                  class="lv-scene-workshop__look-overlay-btn lv-scene-workshop__look-overlay-btn--danger lv-media-hover-btn lv-media-hover-btn--danger"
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
                :class="masterLookEntry.look.reference_asset_id ? 'is-ready' : 'is-optional'"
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
              <p class="lv-scene-workshop__facts-hint">{{ uiLocale === 'zh' ? '固定陈设与空间锚点属于场景永久事实；临时置景（如雨后积水）归属场景元素。' : 'Fixed dressing and spatial anchors are permanent location facts; temporary staging belongs to scene elements.' }}</p>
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
              v-if="episodeId"
              :episode-id="episodeId"
              phase="scene_ref"
              :match="{ scene_id: selectedScene.id, scene_look_id: masterLookEntry.look.id }"
              :label="$tt('video.longVideoRelatedTasksSceneRef')"
              :refresh-token="refGeneratingKey"
              @retry="emit('generate-ref', selectedIndex, masterLookEntry.index)"
            />
          </article>
        </section>

        <LongVideoSceneStaging
          v-if="episodeId"
          :episode-id="episodeId"
          :location-id="selectedScene.id"
          :series-id="seriesId"
          @saved="emit('staging-saved')"
        />

        <section v-if="episodeId" class="lv-director-designs lv-space-editor">
          <header class="lv-space-editor__head">
            <div>
              <h3>{{ uiLocale === 'zh' ? 'SceneSpace 三维空间档' : 'SceneSpace 3D layout' }}</h3>
              <p>{{ spaceSummary }}</p>
            </div>
            <DqButton size="sm" @click="spaceEditing = !spaceEditing">
              {{ spaceEditing ? (uiLocale === 'zh' ? '收起' : 'Close') : (uiLocale === 'zh' ? '编辑空间档' : 'Edit space') }}
            </DqButton>
          </header>
          <LongVideoDataView v-if="space && !spaceEditing" class="lv-space-editor__view" :value="space" />
          <div v-if="spaceEditing" class="lv-space-editor__body">
            <textarea v-model="spaceText" class="lv-space-editor__json" rows="18" spellcheck="false"></textarea>
            <div class="lv-space-editor__actions">
              <DqButton size="sm" :loading="spaceSaving" @click="saveSpace">
                {{ uiLocale === 'zh' ? '保存并重算镜头' : 'Save and recompile shots' }}
              </DqButton>
              <DqButton size="sm" @click="spaceFileInput?.click()">{{ uiLocale === 'zh' ? '导入 JSON' : 'Import JSON' }}</DqButton>
              <DqButton size="sm" @click="exportSpace">{{ uiLocale === 'zh' ? '导出 JSON' : 'Export JSON' }}</DqButton>
              <input ref="spaceFileInput" type="file" accept="application/json,.json" hidden @change="importSpace" />
            </div>
            <p class="lv-space-editor__hint">
              {{ uiLocale === 'zh'
                ? '米制 Z-up；ground_origin、摄影机位、拍摄目标和人物站位使用稳定锚点 ID。保存后相关镜头重新计算并重新审核。'
                : 'Metric Z-up. Stable anchor IDs are required for the origin, cameras, targets and character marks. Saving recompiles and reopens affected shots.' }}
            </p>
            <p v-if="spaceError" class="lv-space-editor__error">{{ spaceError }}</p>
          </div>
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
            :class="{ 'lv-scene-workshop__look-card--ready': lookReady(entry.look) }"
          >
            <div
              class="lv-scene-workshop__look-ref lv-media-hover-host"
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
              <div v-else class="lv-scene-workshop__look-ref-empty lv-media-hover-empty">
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
                class="lv-scene-workshop__look-ref-overlay lv-media-hover"
              >
                <button
                  type="button"
                  class="lv-scene-workshop__look-overlay-btn lv-media-hover-btn"
                  :disabled="batchGenerating || refGeneratingKey != null"
                  @click="emit('pick-ref-gallery', selectedIndex, entry.index)"
                >
                  {{ refImportLabel }}
                </button>
                <button
                  v-if="entry.look.reference_asset_id"
                  type="button"
                  class="lv-scene-workshop__look-overlay-btn lv-scene-workshop__look-overlay-btn--danger lv-media-hover-btn lv-media-hover-btn--danger"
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
                :class="entry.look.reference_asset_id ? 'is-ready' : 'is-optional'"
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
                class="lv-scene-workshop__look-remove dq-icon-btn--danger-hover"
                :class="{ 'is-pending': pendingDeletion === `look:${selectedIndex}:${entry.index}` }"
                :label="$tt('common.delete')"
                :disabled="Boolean(pendingDeletion)"
                @click="removeLook(selectedIndex, entry.index)"
              >
                <DqIcon :size="12"><Close /></DqIcon>
              </DqIconButton>
            </footer>
            <LongVideoEntityRelatedTasks
              v-if="episodeId"
              :episode-id="episodeId"
              phase="scene_ref"
              :match="{ scene_id: selectedScene.id, scene_look_id: entry.look.id }"
              :label="$tt('video.longVideoRelatedTasksSceneRef')"
              :refresh-token="refGeneratingKey"
              @retry="emit('generate-ref', selectedIndex, entry.index)"
            />
          </article>
        </div>
      <section v-if="selectedScene && relatedProps.length" class="lv-director-designs">
        <h3>{{ locale.startsWith('zh') ? '相关道具 · 只读' : 'Related props · read-only' }}</h3>
        <p>{{ relatedProps.map((row) => row.name).join(locale.startsWith('zh') ? '、' : ', ') }}</p>
      </section>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Close, Delete, Loading, PictureFilled, Plus } from '@danqing/dq-shell';
import LongVideoSceneStaging from './LongVideoSceneStaging.vue';
import LongVideoEntityRelatedTasks from './LongVideoEntityRelatedTasks.vue';
import LongVideoDeleteEntityDialog from './LongVideoDeleteEntityDialog.vue';
import { api } from '@/utils/api';
import { confirm, toast } from '@/utils/feedback';
import type { EpisodeSceneSource, LongVideoScene, LongVideoSceneLook } from '@/types';
import {
  createSceneEntry,
  createSceneLookEntry,
  formatSceneLookOptionLabel,
  isSceneMasterLook,
  sceneMasterLook,
  sceneMasterRefAssetId,
  episodeReferencePixels,
} from '@/utils/longVideoEpisode';

type ScenePanelScene = LongVideoScene & {
  source?: EpisodeSceneSource;
  series_look_ids?: string[];
};

const props = defineProps<{
  scenes: ScenePanelScene[];
  propsRegistry?: NonNullable<import('@/types').ScriptEntityRegistry['props']>;
  episodeId?: string;
  refGeneratingKey?: string | null;
  envExpandingKey?: string | null;
  visionBackfillKey?: string | null;
  batchGenerating?: boolean;
  saving?: boolean;
  seriesLinked?: boolean;
  seriesId?: string;
  /** Episode output_size — master / variant previews match storyboard ratio. */
  outputSize?: string;
  registryLocations?: NonNullable<import('@/types').ScriptEntityRegistry['locations']>;
  locationSceneFacts?: Record<string, { props: string[]; setDressing: string[] }>;
  /** Series page restores from generated history instead of the whole gallery. */
  historyPick?: boolean;
}>();

const episodeAspectStyle = computed(() => {
  const { width, height } = episodeReferencePixels(props.outputSize);
  return {
    '--lv-episode-aspect': `${width} / ${height}`,
    '--lv-episode-aspect-number': (width / height).toFixed(6),
  };
});

const emit = defineEmits<{
  (e: 'update:scenes', value: LongVideoScene[]): void;
  (e: 'save'): void;
  (e: 'staging-saved'): void;
  (e: 'restore-series-master', sceneId?: string): void;
  (e: 'promote-to-series', sceneId: string): void;
  (e: 'promote-look-to-series', sceneId: string, lookId: string): void;
  (e: 'delete-entity', payload: { kind: 'scene'; id: string; confirmName: string }): void;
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
const pendingDeletion = ref('');
const deleteTarget = ref<{ id: string; name: string } | null>(null);
const isZh = computed(() => uiLocale.value === 'zh');
const refImportLabel = computed(() =>
  props.historyPick ? $tt('video.longVideoRestoreFromHistory') : $tt('video.longVideoSceneRefImport'),
);

const selectedScene = computed(() => props.scenes[selectedIndex.value] ?? null);
const masterLookFacts = computed(() => {
  const scene = selectedScene.value;
  if (!scene) return null;
  const reg = (props.registryLocations ?? []).find((loc) => loc.location_id === scene.id);
  const lookID = masterLookEntry.value?.look.id ?? scene.looks?.[0]?.id;
  const regLook = reg?.looks?.find((look) => look.look_id === lookID) ?? reg?.looks?.[0];
  const facts = props.locationSceneFacts?.[scene.id];
  const look = masterLookEntry.value?.look ?? scene.looks?.[0];
  const fixedProps = [...new Set([
    ...(regLook?.fixed_props ?? []),
    ...(look?.fixed_props ?? []),
    ...(facts?.setDressing ?? []),
  ])].filter(Boolean);
  const props_ = [...new Set(facts?.props ?? [])].filter(Boolean);
  return {
    atmosphere: regLook?.atmosphere || look?.atmosphere || '',
    baseLighting: regLook?.base_lighting || look?.base_lighting || '',
    fixedProps,
    anchors: [...new Set([...(regLook?.spatial_anchors ?? []), ...(look?.spatial_anchors ?? [])])].filter(Boolean),
    props: props_,
  };
});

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

// A look is usable with text alone; an image only adds a reference plate.
function lookReady(look: LongVideoSceneLook) {
  return Boolean(look.reference_asset_id || (look.body || look.vision_description || '').trim());
}

function patchScenes(next: LongVideoScene[]) {
  emit('update:scenes', next);
}

function countLabel(count: number, zh: string, en: string): string {
  return isZh.value ? `${count} ${zh}` : `${count} ${en}${count === 1 ? '' : 's'}`;
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

async function requestDeletion(key: string, message: string, title: string): Promise<boolean> {
  if (pendingDeletion.value) return false;
  pendingDeletion.value = key;
  try {
    await confirm(message, title, {
      type: 'warning',
      confirmButtonText: $tt('common.delete'),
      cancelButtonText: $tt('common.cancel'),
    });
    return true;
  } catch (error: unknown) {
    // dq confirm rejects with the literal "cancel" for an intentional dismissal.
    if (error !== 'cancel') toast.error(errorMessage(error));
    return false;
  } finally {
    pendingDeletion.value = '';
  }
}

function sceneRegistryMatch(sc: ScenePanelScene): boolean {
  return (props.registryLocations ?? []).some(
    (entry) => entry.location_id === sc.id || entry.existing_location_id === sc.id,
  );
}

function sceneLookRegistryMatch(sc: ScenePanelScene, lookId: string): boolean {
  return (props.registryLocations ?? []).some(
    (entry) =>
      (entry.location_id === sc.id || entry.existing_location_id === sc.id)
      && (entry.looks ?? []).some((look) => look.look_id === lookId || look.existing_look_id === lookId),
  );
}

function deletionFooter(): string {
  return isZh.value ? '素材库中的图像文件不会被删除。' : 'Image files in the gallery will not be deleted.';
}

function onAddScene() {
  const loc = locale.value.startsWith('zh') ? 'zh' : 'en';
  const entry = createSceneEntry(loc === 'zh' ? '新场景' : 'New scene', loc);
  patchScenes([...props.scenes, entry]);
  selectedIndex.value = props.scenes.length;
}

function confirmEntityDelete(name: string) {
  const target = deleteTarget.value;
  if (!target) return;
  emit('delete-entity', { kind: 'scene', id: target.id, confirmName: name });
  deleteTarget.value = null;
}

async function removeScene(si: number) {
  const sc = props.scenes[si];
  if (!sc || pendingDeletion.value) return;
  const name = sc.name.trim() || $tt('video.longVideoSceneUntitled');
  if (!seriesLinked.value) {
    deleteTarget.value = { id: sc.id, name: sc.name.trim() || sc.id };
    return;
  }
  const variantCount = sc.looks.filter((look) => !isSceneMasterLook(sc, look.id)).length;
  const referenceCount = refCountForScene(sc);
  const details = [
    isZh.value
      ? `${seriesLinked.value && sceneSource(sc) === 'series' ? '从本集移除' : '从名单删除'}场景“${name}”。`
      : `${seriesLinked.value && sceneSource(sc) === 'series' ? 'Remove' : 'Delete'} “${name}” ${seriesLinked.value && sceneSource(sc) === 'series' ? 'from this episode’s roster' : 'from the roster'}.`,
    isZh.value
      ? `当前有主场景和 ${countLabel(variantCount, '个变体', 'variant')}。`
      : `Currently contains the master scene and ${countLabel(variantCount, '个变体', 'variant')}.`,
  ];
  if (referenceCount > 0) {
    details.push(
      isZh.value
        ? `将移除 ${countLabel(referenceCount, '张场景参考图', 'scene reference')}的关联。`
        : `This removes links to ${countLabel(referenceCount, '张场景参考图', 'scene reference')} image${referenceCount === 1 ? '' : 's'}.`,
    );
  }
  if (sceneRegistryMatch(sc)) {
    details.push(
      isZh.value
        ? '实体注册表中存在对应场景记录；本次只更新场景名单。'
        : 'A matching location exists in the entity registry; this action only updates the roster.',
    );
  }
  details.push(deletionFooter());
  if (!await requestDeletion('scene', details.join(' '), $tt('video.longVideoSceneRemove'))) return;

  const currentIndex = props.scenes.findIndex((row) => row.id === sc.id);
  if (currentIndex < 0) return;
  const next = props.scenes.filter((_, i) => i !== currentIndex);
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

async function removeLook(si: number, li: number) {
  const sc = props.scenes[si];
  const lookId = sc?.looks[li]?.id ?? '';
  if (!sc || isSceneMasterLook(sc, lookId) || lookReadOnly(sc, lookId) || pendingDeletion.value) return;
  const look = sc.looks[li];
  const details = [
    isZh.value
      ? `将删除场景“${sc.name}”的变体“${look.label || lookId}”。`
      : `Delete variant “${look.label || lookId}” from scene “${sc.name}”.`,
  ];
  if (look.reference_asset_id) {
    details.push(
      isZh.value ? '该变体参考图的绑定也会移除。' : 'Its reference-image binding will also be removed.',
    );
  }
  if (sceneLookRegistryMatch(sc, lookId)) {
    details.push(
      isZh.value
        ? '实体注册表中存在对应场景变体记录；本次只更新场景名单。'
        : 'A matching variant exists in the entity registry; this action only updates the roster.',
    );
  }
  details.push(deletionFooter());
  if (!await requestDeletion(`look:${si}:${li}`, details.join(' '), $tt('common.delete'))) return;
  const current = props.scenes.find((row) => row.id === sc.id);
  if (!current?.looks.some((row) => row.id === lookId)) return;
  patchScenes(
    props.scenes.map((row) => row.id === sc.id
      ? { ...row, looks: row.looks.filter((item) => item.id !== lookId) }
      : row),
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
            looks: row.looks.map((lk, j) => (j === li ? { ...lk, body } : lk)),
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

import type { SceneSpace } from '@/types';
import LongVideoDataView from './LongVideoDataView.vue';

const space = ref<SceneSpace | null>(null);
const spaceText = ref('');
const spaceEditing = ref(false);
const spaceSaving = ref(false);
const spaceLoading = ref(false);
const spaceError = ref('');
const spaceFileInput = ref<HTMLInputElement | null>(null);

const spaceSummary = computed(() => {
  if (spaceLoading.value) return uiLocale.value === 'zh' ? '正在读取空间档…' : 'Loading space…';
  if (!space.value) return uiLocale.value === 'zh' ? '尚未建立共享三维空间。' : 'No shared 3D space yet.';
  return `${space.value.space_id} · ${space.value.entities?.length ?? 0} ${uiLocale.value === 'zh' ? '实体' : 'entities'} · ${space.value.anchors.length} ${uiLocale.value === 'zh' ? '锚点' : 'anchors'}`;
});

function defaultSpace(scene: LongVideoScene): SceneSpace {
  return {
    space_id: `sp_${scene.id}`, location_id: scene.id, name: scene.name, units: 'm', up_axis: 'z', entities: [],
    anchors: [
      { anchor_id: 'ground_origin', name: uiLocale.value === 'zh' ? '地面原点' : 'Ground origin', position: { x: 0, y: 0, z: 0 } },
      { anchor_id: 'mark_character_a', name: uiLocale.value === 'zh' ? '人物甲站位' : 'Character A mark', position: { x: -0.5, y: 0, z: 0 } },
      { anchor_id: 'mark_character_b', name: uiLocale.value === 'zh' ? '人物乙站位' : 'Character B mark', position: { x: 0.5, y: 0, z: 0 } },
    ],
  };
}

async function loadSpace() {
  const scene = selectedScene.value;
  spaceError.value = '';
  space.value = null;
  if (!props.episodeId || !scene) return;
  spaceLoading.value = true;
  try {
    const result = await api.production.listSceneSpaces(props.episodeId);
    space.value = result.spaces.find((row) => row.location_id === scene.id) ?? null;
    spaceText.value = JSON.stringify(space.value ?? defaultSpace(scene), null, 2);
  } catch (error) {
    spaceText.value = JSON.stringify(defaultSpace(scene), null, 2);
    spaceError.value = error instanceof Error ? error.message : String(error);
  } finally {
    spaceLoading.value = false;
  }
}
watch(() => [props.episodeId, selectedScene.value?.id], loadSpace, { immediate: true });

async function saveSpace() {
  const scene = selectedScene.value;
  if (!props.episodeId || !scene) return;
  spaceSaving.value = true;
  spaceError.value = '';
  try {
    const parsed = JSON.parse(spaceText.value) as SceneSpace;
    await api.production.saveSceneSpace(props.episodeId, scene.id, parsed);
    space.value = { ...parsed, location_id: scene.id, space_id: `sp_${scene.id}` };
    spaceText.value = JSON.stringify(space.value, null, 2);
    toast.success(uiLocale.value === 'zh' ? '空间档已保存，相关镜头已重新计算并重开审核' : 'Space saved; affected shots recompiled and reopened for review');
  } catch (error) {
    spaceError.value = error instanceof Error ? error.message : String(error);
  } finally {
    spaceSaving.value = false;
  }
}

async function importSpace(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0];
  if (!file) return;
  spaceText.value = await file.text();
  spaceError.value = '';
  if (spaceFileInput.value) spaceFileInput.value.value = '';
}

function exportSpace() {
  const scene = selectedScene.value;
  const blob = new Blob([spaceText.value], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `${scene?.id ?? 'scene'}-space.json`;
  anchor.click();
  URL.revokeObjectURL(url);
}
</script>

<style scoped>
.lv-space-editor__view { max-height: 420px; overflow: auto; }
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
  border-radius: var(--film-radius-md);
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
  grid-template-columns: 240px minmax(0, 1fr);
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
  gap: 8px;
  width: 100%;
  min-height: 52px;
  padding: 8px;
  border: 0;
  border-radius: var(--film-radius-sm);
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
  width: 44px;
  height: 32px;
  flex-shrink: 0;
  border-radius: var(--film-radius-sm);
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
  gap: 2px;
}

.lv-scene-workshop__scene-name {
  font-size: var(--film-text-sm);
  font-weight: 650;
  color: var(--dq-label-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-scene-workshop__scene-meta {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: 4px;
  min-width: 0;
  overflow: hidden;
  font-size: var(--film-text-2xs);
  font-weight: 500;
  color: var(--dq-label-tertiary);
}

.lv-scene-workshop__scene-status {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-scene-workshop__source-badge {
  display: inline-flex;
  flex: none;
  align-items: center;
  padding: 0 5px;
  border-radius: var(--film-radius-xs);
  font-size: var(--film-text-2xs);
  line-height: 1.5;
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
  border-radius: var(--film-radius-sm);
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
  font-size: var(--film-text-2xl);
  font-weight: 600;
  line-height: 1.35;
  color: var(--dq-label-primary);
  background: transparent;
  border: none;
  box-shadow: none;
  border-radius: var(--film-radius-sm);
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
  border-radius: var(--film-radius-pill);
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
  border-radius: var(--film-radius-sm);
  color: var(--dq-label-tertiary);
}

.lv-scene-workshop__detail-delete:hover:not(:disabled) {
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
  border-radius: var(--film-radius-pill);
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
  aspect-ratio: var(--lv-episode-aspect, 16 / 9);
  width: min(100%, calc(48vh * var(--lv-episode-aspect-number, 1.777778)));
  max-width: calc(480px * var(--lv-episode-aspect-number, 1.777778));
  height: auto;
  margin-inline: auto;
  overflow: hidden;
  border-radius: var(--film-radius-md);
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

.lv-scene-workshop__look-status.is-optional {
  color: var(--dq-label-tertiary);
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
  transition: opacity 0.18s;
}

.lv-scene-workshop__look-loading {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, black 50%, transparent);
  color: var(--film-on-accent);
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
}

@media (max-width: 1200px) {
  .lv-scene-workshop__body {
    grid-template-columns: 190px minmax(0, 1fr);
    gap: 14px;
  }

  .lv-scene-workshop__detail {
    padding: 20px;
  }
}

@media (max-width: 900px) {
  .lv-scene-workshop__body {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto minmax(0, 1fr);
    gap: 12px;
  }

  .lv-scene-workshop__sidebar {
    flex-direction: row;
    overflow-x: auto;
    overflow-y: hidden;
    padding: 8px;
    scroll-padding-inline: 8px;
  }

  .lv-scene-workshop__scene {
    width: 180px;
    min-width: 180px;
    flex: 0 0 180px;
  }

  .lv-scene-workshop__scene::before {
    display: none;
  }

  .lv-scene-workshop__detail {
    padding: 16px;
    gap: 18px;
  }

  .lv-scene-workshop__detail-head {
    align-items: flex-start;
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
.lv-director-designs { margin-top: 18px; padding: 16px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-sm); background: var(--dq-bg-container); }
.lv-director-designs h3 { margin: 0 0 10px; font-size: var(--film-text); }
.lv-director-designs details + details { margin-top: 8px; }
.lv-director-designs p { margin: 8px 0 0; white-space: pre-wrap; color: var(--dq-text-secondary); }
.lv-scene-workshop__facts { margin-top: 12px; padding: 12px 14px; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--dq-fill-secondary, var(--panel)); }
.lv-scene-workshop__facts-title { margin: 0 0 8px; font-size: var(--film-text-sm); }
.lv-scene-workshop__facts-list { display: grid; gap: 6px; margin: 0; }
.lv-scene-workshop__facts-list > div { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 10px; align-items: baseline; }
.lv-scene-workshop__facts-list dt { color: var(--dq-label-secondary); font-size: var(--film-text-xs); white-space: nowrap; }
.lv-scene-workshop__facts-list dd { margin: 0; font-size: var(--film-text-sm); line-height: 1.6; word-break: break-word; }
.lv-scene-workshop__facts-hint { margin: 8px 0 0; color: var(--dq-label-tertiary, var(--dq-label-secondary)); font-size: var(--film-text-xs); line-height: 1.5; }
@media (max-width: 600px) {
  .lv-scene-workshop__detail {
    padding: 14px;
  }

  .lv-scene-workshop__detail-name :deep(.dq-input) {
    font-size: var(--film-text-xl);
  }

  .lv-scene-workshop__detail-actions {
    justify-content: flex-start;
  }
}
.lv-scene-workshop__detail-delete.is-pending,
.lv-scene-workshop__look-remove.is-pending {
  color: var(--dq-warning);
}
.lv-space-editor__head { display:flex; align-items:flex-start; justify-content:space-between; gap:12px; }
.lv-space-editor__body { display:grid; gap:10px; margin-top:12px; }
.lv-space-editor__json { width:100%; resize:vertical; padding:10px; border:1px solid var(--dq-border); border-radius:var(--film-radius-sm); background:var(--dq-bg-base); color:var(--dq-text-primary); font:12px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace; }
.lv-space-editor__actions { display:flex; flex-wrap:wrap; gap:8px; }
.lv-space-editor__hint { color:var(--dq-label-tertiary); font-size:var(--film-text-xs); }
.lv-space-editor__error { color:var(--dq-danger); white-space:pre-wrap; }</style>
