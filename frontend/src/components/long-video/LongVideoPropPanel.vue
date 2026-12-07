<template>
  <section class="lv-prop-workshop lv-section" :style="episodeAspectStyle">
    <LongVideoDeleteEntityDialog
      :open="Boolean(deleteTarget)"
      :name="deleteTarget?.name || ''"
      :kind-label="locale.startsWith('zh') ? '道具' : 'Prop'"
      :title="locale.startsWith('zh') ? '删除道具并备份' : 'Delete prop and back up'"
      @cancel="deleteTarget = null"
      @confirm="confirmEntityDelete"
    />
    <div v-if="!assets.length" class="lv-prop-workshop__empty">
      <div class="lv-prop-workshop__empty-card">
        <p class="lv-prop-workshop__empty-text">{{ emptyHint || $tt('video.longVideoPropRosterEmpty') }}</p>
        <DqButton type="primary" @click="onAddProp">
          <DqIcon :size="12"><Plus /></DqIcon>
          {{ $tt('video.longVideoPropAdd') }}
        </DqButton>
      </div>
    </div>

    <div v-else class="lv-prop-workshop__body">
      <nav class="lv-prop-workshop__sidebar" :aria-label="$tt('video.longVideoPropSidebarAria')">
        <button
          v-for="prop in assets"
          :key="prop.id"
          type="button"
          class="lv-prop-workshop__prop"
          :class="{ 'lv-prop-workshop__prop--active': selectedProp?.id === prop.id }"
          :aria-pressed="selectedProp?.id === prop.id"
          @click="selectedId = prop.id"
        >
          <div
            class="lv-prop-workshop__prop-thumb"
            :class="{ 'lv-prop-workshop__prop-thumb--empty': !prop.reference_asset_id }"
          >
            <img v-if="prop.reference_asset_id" :src="refUrl(prop.reference_asset_id)" alt="" />
            <span v-else class="lv-prop-workshop__prop-initial">{{ propInitial(prop.name) }}</span>
          </div>
          <div class="lv-prop-workshop__prop-info">
            <span class="lv-prop-workshop__prop-name">{{ prop.name.trim() || $tt('video.longVideoPropUntitled') }}</span>
            <span class="lv-prop-workshop__prop-meta">
              <span
                v-if="showSource"
                class="lv-prop-workshop__source-badge"
                :class="prop.scope === 'series' ? 'is-series' : 'is-episode'"
              >
                {{ prop.scope === 'series' ? $tt('video.longVideoCastSourceSeries') : $tt('video.longVideoCastSourceEpisode') }}
              </span>
              {{ propSceneMeta(prop) }}
            </span>
          </div>
          <span
            v-if="!prop.description?.trim() && !prop.reference_asset_id"
            class="lv-prop-workshop__prop-warn"
            :title="$tt('video.longVideoPropMissingAppearance')"
          />
        </button>
        <button type="button" class="lv-prop-workshop__prop lv-prop-workshop__prop--add" @click="onAddProp">
          <span class="lv-prop-workshop__prop-add-icon" aria-hidden="true">
            <DqIcon :size="14"><Plus /></DqIcon>
          </span>
          <span>{{ $tt('video.longVideoPropAdd') }}</span>
        </button>
      </nav>

      <div
        v-if="selectedProp"
        class="lv-prop-workshop__detail"
        :aria-busy="Boolean(pendingDeletion)"
      >
        <header class="lv-prop-workshop__detail-head">
          <div class="lv-prop-workshop__detail-identity">
            <div
              class="lv-prop-workshop__detail-avatar"
              :class="{ 'lv-prop-workshop__detail-avatar--photo': Boolean(selectedProp.reference_asset_id) }"
            >
              <img
                v-if="selectedProp.reference_asset_id"
                :src="refUrl(selectedProp.reference_asset_id)"
                alt=""
              />
              <span v-else>{{ propInitial(selectedProp.name) }}</span>
            </div>
            <div class="lv-prop-workshop__detail-copy">
              <DqInput
                :model-value="selectedProp.name"
                size="sm"
                class="lv-prop-workshop__detail-name"
                :placeholder="$tt('video.longVideoPropNamePh')"
                @update:model-value="patch(selectedProp.id, { name: $event })"
              />
              <div class="lv-prop-workshop__detail-meta">
                <span
                  v-if="showSource"
                  class="lv-prop-workshop__detail-chip"
                  :class="selectedProp.scope === 'series' ? 'is-series' : 'is-episode'"
                >
                  {{ selectedProp.scope === 'series'
                    ? $tt('video.longVideoCastSourceSeries')
                    : $tt('video.longVideoCastSourceEpisode') }}
                </span>
                <span
                  class="lv-prop-workshop__detail-chip"
                  :class="{ 'is-complete': Boolean(selectedProp.reference_asset_id) }"
                >
                  {{ selectedProp.reference_asset_id
                    ? $tt('video.longVideoPropRefReady')
                    : $tt('video.longVideoPropRefMissing') }}
                </span>
              </div>
            </div>
          </div>
          <div class="lv-prop-workshop__detail-actions">
            <DqButton
              v-if="promotable && selectedProp.scope !== 'series'"
              size="sm"
              type="text"
              :disabled="pendingDeletion != null"
              @click="emit('promote', selectedProp.id)"
            >
              {{ $tt('video.longVideoPropPromoteToSeries') }}
            </DqButton>
            <DqButton
              type="primary"
              size="sm"
              :loading="saving"
              :disabled="pendingDeletion != null"
              @click="emit('save')"
            >
              {{ $tt('video.longVideoPropSave') }}
            </DqButton>
            <DqIconButton
              type="text"
              size="sm"
              class="lv-prop-workshop__detail-delete"
              :class="{ 'is-pending': pendingDeletion === selectedProp.id }"
              :label="$tt('video.longVideoPropRemove')"
              :disabled="pendingDeletion != null"
              @click="removeProp(selectedProp)"
            >
              <DqIcon :size="14"><Delete /></DqIcon>
            </DqIconButton>
          </div>
        </header>

        <section class="lv-prop-workshop__master" :aria-label="$tt('video.longVideoPropMasterSection')">
          <div class="lv-prop-workshop__looks-head">
            <h3 class="lv-prop-workshop__looks-title">{{ $tt('video.longVideoPropMasterSection') }}</h3>
            <p class="lv-prop-workshop__looks-hint">{{ $tt('video.longVideoPropMasterSectionHint') }}</p>
          </div>
          <article
            class="lv-prop-workshop__look-card"
            :class="{
              'lv-prop-workshop__look-card--ready': Boolean(selectedProp.reference_asset_id),
              'lv-prop-workshop__look-card--danger': pendingDeletion === selectedProp.id,
            }"
          >
            <div
              class="lv-prop-workshop__look-ref lv-media-hover-host"
              :class="{
                'is-empty': !selectedProp.reference_asset_id,
                'is-loading': generatingKey === selectedProp.id,
              }"
            >
              <img
                v-if="selectedProp.reference_asset_id"
                :src="refUrl(selectedProp.reference_asset_id)"
                alt=""
              />
              <div v-else class="lv-prop-workshop__look-ref-empty lv-media-hover-empty">
                <DqIcon :size="22"><PictureFilled /></DqIcon>
                <span>{{ $tt('video.longVideoPropRefOptional') }}</span>
              </div>
              <div v-if="generatingKey === selectedProp.id" class="lv-prop-workshop__look-loading" aria-live="polite">
                <DqIcon :size="20"><Loading /></DqIcon>
              </div>
              <div class="lv-prop-workshop__look-ref-overlay lv-media-hover">
                <button
                  type="button"
                  class="lv-prop-workshop__look-overlay-btn lv-media-hover-btn"
                  :disabled="saving || generatingKey != null"
                  @click="emit('pick-ref', selectedProp.id)"
                >
                  {{ refImportLabel }}
                </button>
                <button
                  v-if="selectedProp.reference_asset_id"
                  type="button"
                  class="lv-prop-workshop__look-overlay-btn lv-prop-workshop__look-overlay-btn--danger lv-media-hover-btn lv-media-hover-btn--danger"
                  :disabled="saving || generatingKey != null"
                  @click="clearRef(selectedProp.id)"
                >
                  {{ $tt('video.longVideoClearShort') }}
                </button>
              </div>
            </div>

            <div class="lv-prop-workshop__look-meta">
              <span class="lv-prop-workshop__look-badge is-master">{{ $tt('video.longVideoPropMasterBadge') }}</span>
              <span
                class="lv-prop-workshop__look-status"
                :class="selectedProp.reference_asset_id ? 'is-ready' : 'is-optional'"
              >
                {{ selectedProp.reference_asset_id
                  ? $tt('video.longVideoPropRefReady')
                  : $tt('video.longVideoPropRefMissing') }}
              </span>
            </div>

            <div class="lv-prop-workshop__look-body">
              <label class="lv-prop-workshop__field">
                <span class="lv-prop-workshop__field-label">{{ $tt('video.longVideoPropDescriptionLabel') }}</span>
                <DqInput
                  :model-value="selectedProp.description ?? ''"
                  type="textarea"
                  :rows="4"
                  class="lv-prop-workshop__look-desc"
                  :placeholder="$tt('video.longVideoPropDescriptionPh')"
                  @update:model-value="patch(selectedProp.id, { description: $event })"
                />
              </label>

              <div class="lv-prop-workshop__look-form">
                <label class="lv-prop-workshop__field">
                  <span class="lv-prop-workshop__field-label">{{ $tt('video.longVideoPropHolderLabel') }}</span>
                  <DqSelect
                    :model-value="selectedProp.holder_character_id || ''"
                    :placeholder="$tt('video.longVideoPropHolderNone')"
                    @update:model-value="patch(selectedProp.id, { holder_character_id: String($event) || undefined })"
                  >
                    <DqOption :label="$tt('video.longVideoPropHolderNone')" value="" />
                    <DqOption
                      v-for="ch in characters ?? []"
                      :key="ch.id"
                      :label="ch.name"
                      :value="ch.id"
                    />
                  </DqSelect>
                </label>
                <div class="lv-prop-workshop__field">
                  <span class="lv-prop-workshop__field-label">{{ $tt('video.longVideoPropScenesLabel') }}</span>
                  <span class="lv-prop-workshop__scenes">
                    {{ propSceneMeta(selectedProp) }}
                  </span>
                </div>
              </div>
            </div>

            <div class="lv-prop-workshop__look-foot">
              <DqButton
                size="sm"
                type="default"
                :loading="generatingKey === selectedProp.id"
                :disabled="saving || (generatingKey != null && generatingKey !== selectedProp.id)"
                @click="emit('generate-ref', selectedProp.id)"
              >
                {{ $tt('video.longVideoPropRefGenerate') }}
              </DqButton>
            </div>
          </article>
        </section>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Delete, Loading, PictureFilled, Plus } from '@danqing/dq-shell';
import LongVideoDeleteEntityDialog from './LongVideoDeleteEntityDialog.vue';
import { api } from '@/utils/api';
import { confirm } from '@/utils/feedback';
import { episodeReferencePixels } from '@/utils/longVideoEpisode';
import type { LongVideoProp } from '@/types';

const props = defineProps<{
  assets: LongVideoProp[];
  saving?: boolean;
  generatingKey?: string | null;
  /** Show the episode/episode ownership badge on each item. */
  showSource?: boolean;
  /** Offer "promote to episode" on episode-owned props. */
  promotable?: boolean;
  /** Episode output_size — reference previews match the storyboard ratio. */
  outputSize?: string;
  emptyHint?: string;
  /** Optional cast list: a prop may be carried by a character across sets. */
  characters?: Array<{ id: string; name: string }>;
  /** Scenes that actually use each prop (derived from shot prop_ids). */
  propScenes?: Record<string, string[]>;
  /** Series page restores from generated history instead of the whole gallery. */
  historyPick?: boolean;
}>();

const emit = defineEmits<{
  (e: 'update:assets', value: LongVideoProp[]): void;
  (e: 'pick-ref', propId: string): void;
  (e: 'generate-ref', propId: string): void;
  (e: 'promote', propId: string): void;
  (e: 'delete-entity', payload: { kind: 'prop'; id: string; confirmName: string }): void;
  (e: 'save'): void;
}>();

const { t: $tt, locale } = useI18n();
const refImportLabel = computed(() =>
  props.historyPick ? $tt('video.longVideoRestoreFromHistory') : $tt('video.longVideoPropRefImport'),
);

const episodeAspectStyle = computed(() => {
  const { width, height } = episodeReferencePixels(props.outputSize);
  return {
    '--lv-episode-aspect': `${width} / ${height}`,
    '--lv-episode-aspect-number': (width / height).toFixed(6),
  };
});

const selectedId = ref('');
const pendingDeletion = ref<string | null>(null);
const deleteTarget = ref<{ id: string; name: string } | null>(null);

const selectedProp = computed(
  () => props.assets.find((prop) => prop.id === selectedId.value) ?? props.assets[0],
);

watch(
  () => props.assets,
  (list) => {
    if (!list.length) {
      selectedId.value = '';
      return;
    }
    if (!list.some((prop) => prop.id === selectedId.value)) selectedId.value = list[0].id;
  },
  { immediate: true },
);

function refUrl(assetId: string) {
  return api.gallery.getImageUrl(`asset:${assetId}`);
}

function propInitial(name: string) {
  return name.trim().slice(0, 1) || '?';
}

function propSceneMeta(prop: LongVideoProp) {
  const scenes = props.propScenes?.[prop.id] ?? [];
  const sep = String(locale.value).startsWith('zh') ? '、' : ', ';
  return scenes.length
    ? $tt('video.longVideoPropSceneCount', { names: scenes.join(sep) })
    : $tt('video.longVideoPropScenesUnbound');
}

function patch(id: string, next: Partial<LongVideoProp>) {
  emit('update:assets', props.assets.map((prop) => (prop.id === id ? { ...prop, ...next } : prop)));
}

function onAddProp() {
  const id = `prop_manual_${Date.now().toString(36)}`;
  emit('update:assets', [...props.assets, {
    id,
    name: '',
    description: '',
    scope: props.promotable ? 'episode' : 'series',
  }]);
  selectedId.value = id;
}

function clearRef(id: string) {
  patch(id, { reference_asset_id: undefined });
  emit('save');
}

function confirmEntityDelete(name: string) {
  const target = deleteTarget.value;
  if (!target) return;
  emit('delete-entity', { kind: 'prop', id: target.id, confirmName: name });
  deleteTarget.value = null;
}

async function removeProp(prop: LongVideoProp) {
  if (!props.promotable) {
    deleteTarget.value = { id: prop.id, name: prop.name.trim() || prop.id };
    return;
  }
  try {
    await confirm(
      $tt('video.longVideoPropDeleteConfirm', { name: prop.name.trim() || $tt('video.longVideoPropUntitled') }),
      $tt('video.longVideoPropRemove'),
      { type: 'warning' },
    );
  } catch {
    return;
  }
  pendingDeletion.value = prop.id;
  try {
    const rest = props.assets.filter((item) => item.id !== prop.id);
    emit('update:assets', rest);
    if (rest.length) selectedId.value = rest[0].id;
    emit('save');
  } finally {
    pendingDeletion.value = null;
  }
}
</script>

<style scoped>
.lv-prop-workshop {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  width: 100%;
  box-sizing: border-box;
}

.lv-prop-workshop__empty {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 240px;
}

.lv-prop-workshop__empty-card {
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

.lv-prop-workshop__empty-text {
  margin: 0;
  font-size: var(--dq-font-size-body);
  line-height: 1.5;
  color: var(--dq-label-tertiary);
  text-align: center;
  max-width: 280px;
}

.lv-prop-workshop__body {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr);
  gap: 18px;
  overflow: hidden;
  font-family: var(--dq-font-sans);
}

.lv-prop-workshop__sidebar {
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

.lv-prop-workshop__prop {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 10px;
  border: 0;
  border-radius: var(--film-radius-sm);
  background: transparent;
  color: var(--ink);
  cursor: pointer;
  text-align: left;
  transition: background 0.15s, color 0.15s;
}

.lv-prop-workshop__prop:hover { background: var(--dq-fill-control-hover); }

.lv-prop-workshop__prop--active {
  background: var(--dq-accent-tint-strong);
  color: var(--accent);
}

.lv-prop-workshop__prop--active .lv-prop-workshop__prop-name { color: var(--accent); }

.lv-prop-workshop__prop--add {
  justify-content: center;
  color: var(--dq-label-tertiary);
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  border: 1px dashed var(--dq-border-subtle);
  margin-top: 4px;
}

.lv-prop-workshop__prop-thumb {
  width: 42px;
  height: 52px;
  flex-shrink: 0;
  border-radius: var(--film-radius-sm);
  overflow: hidden;
  background: var(--film-inset);
}

.lv-prop-workshop__prop-thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-prop-workshop__prop-thumb--empty {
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

.lv-prop-workshop__prop-initial {
  font-size: var(--dq-font-size-title);
  font-weight: 700;
  color: var(--dq-label-secondary);
}

.lv-prop-workshop__prop-info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.lv-prop-workshop__prop-name {
  font-size: var(--dq-font-size-body);
  font-weight: 650;
  color: var(--dq-label-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-prop-workshop__prop-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  color: var(--dq-label-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
}

.lv-prop-workshop__source-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: var(--film-radius-xs);
  font-size: var(--film-text-xs);
  font-weight: 600;
  letter-spacing: 0.02em;
}

.lv-prop-workshop__source-badge.is-series,
.lv-prop-workshop__detail-chip.is-series {
  color: var(--dq-label-secondary);
  background: color-mix(in srgb, var(--dq-fill-muted-control) 80%, var(--dq-border-subtle));
}

.lv-prop-workshop__source-badge.is-episode,
.lv-prop-workshop__detail-chip.is-episode {
  color: var(--dq-accent);
  background: color-mix(in srgb, var(--dq-accent) 12%, transparent);
}

.lv-prop-workshop__prop-warn {
  width: 8px;
  height: 8px;
  flex-shrink: 0;
  border-radius: 50%;
  background: var(--dq-warning);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--dq-warning) 28%, transparent);
}

.lv-prop-workshop__prop-add-icon { display: flex; }

.lv-prop-workshop__detail {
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

.lv-prop-workshop__detail-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  padding: 0 0 20px;
  border-bottom: 1px solid var(--line);
  flex-shrink: 0;
}

.lv-prop-workshop__detail-identity {
  display: flex;
  align-items: center;
  gap: 14px;
  flex: 1;
  min-width: 0;
}

.lv-prop-workshop__detail-avatar {
  width: 50px;
  height: 60px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--film-radius-sm);
  overflow: hidden;
  font-size: var(--dq-font-size-body);
  font-weight: 600;
  color: var(--accent);
  background: var(--dq-accent-tint-strong);
}

.lv-prop-workshop__detail-avatar--photo {
  padding: 0;
  background: var(--film-inset);
}

.lv-prop-workshop__detail-avatar img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-prop-workshop__detail-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.lv-prop-workshop__detail-name { width: 100%; max-width: 420px; }

.lv-prop-workshop__detail-name :deep(.dq-input) {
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

.lv-prop-workshop__detail-name :deep(.dq-input::placeholder) {
  color: var(--dq-label-tertiary);
  font-weight: 500;
}

.lv-prop-workshop__detail-name :deep(.dq-input:hover:not(:disabled)) {
  background: color-mix(in srgb, var(--dq-fill-control) 35%, transparent);
}

.lv-prop-workshop__detail-name :deep(.dq-input:focus) {
  outline: none;
  background: color-mix(in srgb, var(--dq-fill-control) 50%, transparent);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--dq-accent) 22%, transparent);
  padding: 4px 10px;
}

.lv-prop-workshop__detail-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.lv-prop-workshop__detail-chip {
  display: inline-flex;
  align-items: center;
  padding: 3px 9px;
  border-radius: var(--film-radius-pill);
  font-size: var(--film-text-xs);
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  color: var(--dq-label-secondary);
  background: var(--dq-fill-muted-control);
}

.lv-prop-workshop__detail-chip.is-complete {
  color: var(--dq-success);
  background: var(--dq-success-surface);
}

.lv-prop-workshop__detail-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  flex-shrink: 0;
}

.lv-prop-workshop__detail-delete {
  width: 34px;
  height: 34px;
  border-radius: var(--film-radius-sm);
  color: var(--dq-label-tertiary);
  background: color-mix(in srgb, var(--dq-fill-control) 40%, transparent);
  border: 0.5px solid var(--dq-border-subtle);
}

.lv-prop-workshop__detail-delete:hover:not(:disabled) {
  color: var(--dq-danger);
  background: color-mix(in srgb, var(--dq-danger) 10%, transparent);
  border-color: color-mix(in srgb, var(--dq-danger) 35%, transparent);
}

.lv-prop-workshop__master {
  display: flex;
  flex-direction: column;
}

.lv-prop-workshop__looks-head {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0 0 14px;
}

.lv-prop-workshop__looks-title {
  margin: 0;
  font-size: var(--dq-font-size-body);
  font-weight: 650;
  color: var(--dq-label-primary);
}

.lv-prop-workshop__looks-hint {
  margin: 0;
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
  line-height: 1.4;
}

.lv-prop-workshop__look-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
}

.lv-prop-workshop__look-ref {
  position: relative;
  aspect-ratio: 1 / 1;
  width: min(100%, 360px);
  max-width: 360px;
  margin-inline: auto;
  overflow: hidden;
  border-radius: var(--film-radius-md);
  border: 1px solid var(--line);
  background: var(--film-inset);
}

.lv-prop-workshop__look-ref img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-prop-workshop__look-ref.is-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  border-style: dashed;
}

.lv-prop-workshop__look-ref-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 16px;
  color: var(--dq-label-tertiary);
  font-size: var(--dq-font-size-caption);
  text-align: center;
  transition: opacity 0.18s;
}

.lv-prop-workshop__look-loading {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, black 50%, transparent);
  color: var(--film-on-accent);
}

.lv-prop-workshop__look-meta {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  flex-wrap: wrap;
}

.lv-prop-workshop__look-badge {
  padding: 3px 8px;
  border-radius: var(--film-radius-pill);
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  color: var(--accent);
  background: color-mix(in srgb, var(--dq-accent) 12%, transparent);
}

.lv-prop-workshop__look-status {
  font-size: var(--dq-font-size-caption);
}

.lv-prop-workshop__look-status.is-ready { color: var(--dq-success); }
.lv-prop-workshop__look-status.is-optional { color: var(--dq-label-tertiary); }

.lv-prop-workshop__look-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.lv-prop-workshop__look-body .lv-prop-workshop__field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin: 0;
}

.lv-prop-workshop__look-form {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px 20px;
}

.lv-prop-workshop__field-label {
  font-weight: 500;
  color: var(--dq-label-secondary);
}

.lv-prop-workshop__look-desc :deep(textarea) {
  min-height: 88px;
  resize: vertical;
}

.lv-prop-workshop__scenes {
  padding-top: 7px;
  color: var(--dq-label-secondary);
  line-height: 1.5;
}

.lv-prop-workshop__look-foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 6px 8px;
}

@media (max-width: 1200px) {
  .lv-prop-workshop__body {
    grid-template-columns: 190px minmax(0, 1fr);
    gap: 14px;
  }

  .lv-prop-workshop__detail { padding: 20px; }
  .lv-prop-workshop__look-form { grid-template-columns: minmax(0, 1fr); }
}
</style>
