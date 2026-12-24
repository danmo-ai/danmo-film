<template>
  <section
    class="lv-settings"
    :class="{
      'lv-settings--inline': inline,
      'lv-settings--episode': mode === 'episode' && !inline,
      'lv-settings--series': mode === 'series' && !inline,
    }"
  >
    <!-- Episode page: compact inline toolbar (series workspace) -->
    <template v-if="inline">
      <div class="lv-settings-bar" role="group" :aria-label="panelAriaLabel">
        <div class="lv-settings-bar__field">
          <label class="lv-settings-bar__label" :for="ids.title">{{ titleLabel }}</label>
          <DqInput
            :id="ids.title"
            :model-value="title"
            size="sm"
            class="lv-settings-bar__control"
            :placeholder="titlePlaceholder"
            @update:model-value="$emit('update:title', $event)"
          />
        </div>

        <div class="lv-settings-bar__field">
          <label class="lv-settings-bar__label" :for="ids.keyframe">{{ $tt('video.longVideoKeyframeModel') }}</label>
          <DqSelect
            :id="ids.keyframe"
            :model-value="keyframeModel"
            size="sm"
            variant="ghost"
            class="lv-settings-bar__control"
            @update:model-value="$emit('update:keyframeModel', $event)"
          >
            <DqOption v-for="optId in keyframeModelOptions" :key="optId" :label="modelLabel(optId)" :value="optId" />
          </DqSelect>
        </div>

        <div class="lv-settings-bar__field">
          <label class="lv-settings-bar__label" :for="ids.segment">{{ $tt('video.longVideoSegmentModel') }}</label>
          <DqSelect
            :id="ids.segment"
            :model-value="segmentModel"
            size="sm"
            variant="ghost"
            class="lv-settings-bar__control"
            @update:model-value="$emit('update:segmentModel', $event)"
          >
            <DqOption v-for="optId in segmentModelOptions" :key="optId" :label="modelLabel(optId)" :value="optId" />
          </DqSelect>
        </div>

        <div class="lv-settings-bar__field">
          <label class="lv-settings-bar__label" :for="ids.size">{{ $tt('video.longVideoOutputSize') }}</label>
          <DqSelect
            :id="ids.size"
            :model-value="outputSize"
            size="sm"
            variant="ghost"
            class="lv-settings-bar__control"
            @update:model-value="$emit('update:outputSize', $event)"
          >
            <DqOption
              v-for="opt in outputSizeOptions"
              :key="opt.value"
              :label="formatResolutionOptionLabel(opt)"
              :value="opt.value"
            />
          </DqSelect>
        </div>
      </div>
    </template>

    <!-- Episode: flat fields only (workspace card is already the surface) -->
    <template v-else-if="mode === 'episode'">
      <div class="lv-ep-settings">
        <div class="lv-ep-settings__row lv-ep-settings__row--title">
          <div class="lv-ep-settings__field">
            <label class="lv-ep-settings__label" :for="ids.title">{{ titleLabel }}</label>
            <DqInput
              :id="ids.title"
              :model-value="title"
              class="lv-ep-settings__control"
              :placeholder="titlePlaceholder"
              @update:model-value="$emit('update:title', $event)"
            />
          </div>
          <div class="lv-ep-settings__field lv-ep-settings__field--duration">
            <label class="lv-ep-settings__label" :for="ids.duration">{{ $tt('video.longVideoTargetDuration') }}</label>
            <div class="lv-ep-settings__duration">
              <DqInput
                :id="ids.duration"
                type="number"
                class="lv-ep-settings__control"
                :model-value="String(targetDurationSec ?? 60)"
                @update:model-value="$emit('update:targetDurationSec', Number($event) || 60)"
              />
              <span class="lv-ep-settings__unit">{{ $tt('video.longVideoSecondsUnit') }}</span>
            </div>
          </div>
        </div>

        <div class="lv-ep-settings__row lv-ep-settings__row--models">
          <div class="lv-ep-settings__field">
            <label class="lv-ep-settings__label" :for="ids.keyframe">{{ $tt('video.longVideoKeyframeModel') }}</label>
            <DqSelect
              :id="ids.keyframe"
              :model-value="keyframeModel"
              class="lv-ep-settings__control"
              @update:model-value="$emit('update:keyframeModel', $event)"
            >
              <DqOption
                v-for="optId in keyframeSelectOptions"
                :key="optId"
                :label="modelLabel(optId) || optId"
                :value="optId"
              />
            </DqSelect>
          </div>
          <div class="lv-ep-settings__field">
            <label class="lv-ep-settings__label" :for="ids.segment">{{ $tt('video.longVideoSegmentModel') }}</label>
            <DqSelect
              :id="ids.segment"
              :model-value="segmentModel"
              class="lv-ep-settings__control"
              @update:model-value="$emit('update:segmentModel', $event)"
            >
              <DqOption
                v-for="optId in segmentSelectOptions"
                :key="optId"
                :label="modelLabel(optId) || optId"
                :value="optId"
              />
            </DqSelect>
          </div>
        </div>

        <p class="lv-ep-settings__meta">
          <span>
            {{ $tt('video.longVideoOutputSize') }}
            {{ lockedOutputSizeLabel }}
          </span>
          <button
            v-if="canOpenEpisodeSettings"
            type="button"
            class="lv-ep-settings__meta-link"
            @click="$emit('open-episode-settings')"
          >
            {{ $tt('video.longVideoOpenEpisodeSettings') }}
          </button>
        </p>
      </div>
    </template>

    <!-- Episode: same Apple Settings-style grouped form as application settings. -->
    <template v-else>
      <DqPrefPane class="lv-settings-group">
        <DqPrefRow :label="titleLabel">
          <DqInput
            :id="ids.title"
            :model-value="title"
            size="sm"
            class="lv-settings-group__control"
            :placeholder="titlePlaceholder"
            @update:model-value="$emit('update:title', $event)"
          />
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoKeyframeModel')">
          <DqSelect
            :id="ids.keyframe"
            :model-value="keyframeModel"
            size="sm"
            class="lv-settings-group__control"
            @update:model-value="$emit('update:keyframeModel', $event)"
          >
            <DqOption v-for="optId in keyframeSelectOptions" :key="optId" :label="modelLabel(optId) || optId" :value="optId" />
          </DqSelect>
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoSegmentModel')">
          <DqSelect
            :id="ids.segment"
            :model-value="segmentModel"
            size="sm"
            class="lv-settings-group__control"
            @update:model-value="$emit('update:segmentModel', $event)"
          >
            <DqOption v-for="optId in segmentSelectOptions" :key="optId" :label="modelLabel(optId) || optId" :value="optId" />
          </DqSelect>
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoAudioModel')">
          <DqSelect
            :id="ids.audio"
            :model-value="audioModel || ''"
            size="sm"
            class="lv-settings-group__control"
            :placeholder="$tt('video.longVideoAudioModelEmpty')"
            @update:model-value="$emit('update:audioModel', String($event ?? ''))"
          >
            <DqOption v-for="opt in audioSelectOptions" :key="opt.value" :label="opt.label" :value="opt.value" />
          </DqSelect>
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoScriptParseLlm')">
          <DqSelect
            :id="ids.parseLlm"
            :model-value="scriptParseLlmModel || ''"
            size="sm"
            class="lv-settings-group__control"
            :placeholder="$tt('video.filmRunModelDefault')"
            @update:model-value="$emit('update:scriptParseLlmModel', String($event ?? ''))"
          >
            <DqOption v-for="opt in scriptParseLlmModelOptions" :key="opt.value" :label="opt.label" :value="opt.value" />
          </DqSelect>
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoSpeechRate')">
          <DqInput
            :id="ids.speechRate"
            type="number"
            size="sm"
            class="lv-settings-group__control"
            :model-value="String(speechCharsPerSec ?? '')"
            placeholder="4.5"
            @update:model-value="$emit('update:speechCharsPerSec', String($event ?? ''))"
          />
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoShotGrouping')">
          <DqSelect
            size="sm"
            class="lv-settings-group__control"
            :model-value="shotGrouping || 'auto'"
            @update:model-value="$emit('update:shotGrouping', $event === 'auto' ? '' : String($event))"
          >
            <DqOption value="auto" :label="$tt('video.longVideoShotGroupingAuto')" />
            <DqOption value="off" :label="$tt('video.longVideoShotGroupingOff')" />
          </DqSelect>
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoPreviewFirst')">
          <DqSelect
            size="sm"
            class="lv-settings-group__control"
            :model-value="previewFirst || 'auto'"
            @update:model-value="$emit('update:previewFirst', $event === 'auto' ? '' : String($event))"
          >
            <DqOption value="auto" :label="$tt('video.longVideoPreviewFirstAuto')" />
            <DqOption value="on" :label="$tt('video.longVideoPreviewFirstOn')" />
            <DqOption value="off" :label="$tt('video.longVideoPreviewFirstOff')" />
          </DqSelect>
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoMaxTakeAttempts')">
          <DqInput
            type="number"
            size="sm"
            class="lv-settings-group__control"
            :model-value="String(maxTakeAttempts ?? '')"
            placeholder="3"
            @update:model-value="$emit('update:maxTakeAttempts', String($event ?? ''))"
          />
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoOutputSize')">
          <DqSelect
            :id="ids.size"
            :model-value="outputSize"
            size="sm"
            class="lv-settings-group__control"
            @update:model-value="$emit('update:outputSize', $event)"
          >
            <DqOption
              v-for="opt in sizeSelectOptions"
              :key="opt.value"
              :label="formatResolutionOptionLabel(opt)"
              :value="opt.value"
            />
          </DqSelect>
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoSeriesStyleLabel')">
          <DqSelect
            :id="ids.style"
            :model-value="visualStyleId || ''"
            size="sm"
            class="lv-settings-group__control"
            @update:model-value="$emit('update:visualStyleId', String($event ?? ''))"
          >
            <DqOption
              v-for="opt in (visualStyleOptions || [])"
              :key="opt.value"
              :label="opt.label"
              :value="opt.value"
            />
          </DqSelect>
          <p v-if="visualStyleId && styleAnchor" class="lv-settings-style-preview">{{ styleAnchor }}</p>
          <p v-else-if="styleSuggestion" class="lv-settings-style-preview">
            {{ $tt('video.longVideoStyleSuggestion') }}: {{ styleSuggestion }}
          </p>
        </DqPrefRow>
        <DqPrefRow :label="$tt('video.longVideoSeriesWorld')">
          <DqSelect
            :id="ids.world"
            :model-value="worldId || undefined"
            size="sm"
            clearable
            class="lv-settings-group__control"
            :placeholder="$tt('video.longVideoSeriesWorldUnbound')"
            @update:model-value="$emit('update:worldId', String($event ?? ''))"
          >
            <DqOption v-for="opt in (worldOptions || [])" :key="opt.value" :label="opt.label" :value="opt.value" />
          </DqSelect>
          <p class="lv-settings-style-preview">{{ worldHint || $tt('video.longVideoSeriesWorldHint') }}</p>
        </DqPrefRow>
        <DqPrefRow v-if="$slots.save" no-label class="lv-settings-group__footer">
          <span class="lv-settings-group__footer-hint">{{ $tt('video.longVideoSeriesSaveSettingsHint') }}</span>
          <slot name="save" />
        </DqPrefRow>
      </DqPrefPane>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { formatResolutionOptionLabel, type ResolutionSizeOption } from '@/utils/registryParamSchema';

const props = withDefaults(
  defineProps<{
    mode?: 'episode' | 'series';
    title: string;
    keyframeModel: string;
    segmentModel: string;
    outputSize: string;
    outputSizeOptions: ResolutionSizeOption[];
    keyframeModelOptions: string[];
    segmentModelOptions: string[];
    modelLabel: (id: string) => string;
    inline?: boolean;
    episodeId?: string;
    targetDurationSec?: number;
    lockedOutputSize?: string;
    canOpenEpisodeSettings?: boolean;
    styleAnchor?: string;
    styleSuggestion?: string;
    visualStyleId?: string;
    visualStyleOptions?: Array<{ value: string; label: string; prompt?: string }>;
    audioModel?: string;
    audioModelOptions?: Array<{ value: string; label: string }>;
    scriptParseLlmModel?: string;
    scriptParseLlmModelOptions?: Array<{ value: string; label: string }>;
    speechCharsPerSec?: string | number;
  shotGrouping?: string;
  previewFirst?: string;
  maxTakeAttempts?: string | number;
    /** Shared read-only previz world bound to the series. */
    worldId?: string;
    worldOptions?: Array<{ value: string; label: string }>;
    /** Replaces the default explanation when set (bound world status, missing world). */
    worldHint?: string;
  }>(),
  {
    inline: false,
    mode: 'series',
    targetDurationSec: 60,
    canOpenEpisodeSettings: false,
    styleAnchor: '',
    styleSuggestion: '',
    visualStyleId: '',
    visualStyleOptions: () => [],
    audioModel: '',
    audioModelOptions: () => [],
    worldId: '',
    worldOptions: () => [],
    worldHint: '',
  },
);

defineEmits<{
  (e: 'update:title', value: string): void;
  (e: 'update:keyframeModel', value: string): void;
  (e: 'update:segmentModel', value: string): void;
  (e: 'update:outputSize', value: string): void;
  (e: 'update:targetDurationSec', value: number): void;
  (e: 'update:styleAnchor', value: string): void;
  (e: 'update:visualStyleId', value: string): void;
  (e: 'update:audioModel', value: string): void;
  (e: 'update:scriptParseLlmModel', value: string): void;
  (e: 'update:speechCharsPerSec', value: string): void;
  (e: 'update:shotGrouping', value: string): void;
  (e: 'update:previewFirst', value: string): void;
  (e: 'update:maxTakeAttempts', value: string): void;
  (e: 'update:worldId', value: string): void;
  (e: 'open-episode-settings'): void;
}>();

const { t: $tt } = useI18n();

const ids = {
  title: 'lv-settings-title',
  keyframe: 'lv-settings-keyframe',
  segment: 'lv-settings-segment',
  size: 'lv-settings-size',
  speechRate: 'lv-settings-speech-rate',
  duration: 'lv-settings-duration',
  style: 'lv-settings-style',
  audio: 'lv-settings-audio',
  parseLlm: 'lv-settings-parse-llm',
  world: 'lv-settings-world',
} as const;

const panelAriaLabel = computed(() =>
  props.mode === 'episode'
    ? $tt('video.longVideoEditorTabSettings')
    : $tt('video.longVideoSeriesTabSettings'),
);

const titleLabel = computed(() =>
  props.mode === 'episode'
    ? $tt('video.longVideoEpisodeTitle')
    : $tt('video.longVideoSeriesNameLabel'),
);

const titlePlaceholder = computed(() =>
  props.mode === 'episode'
    ? $tt('video.longVideoEpisodeTitlePh')
    : $tt('video.longVideoSeriesNamePh'),
);

const lockedOutputSizeLabel = computed(() => {
  const raw = (props.lockedOutputSize || props.outputSize || '').trim();
  if (!raw) return '—';
  const opt = props.outputSizeOptions.find((o) => o.value === raw);
  return opt ? formatResolutionOptionLabel(opt) : raw.replace(/x/i, '×');
});

/** Keep current value selectable even if registry list is sparse / stale. */
const keyframeSelectOptions = computed(() => {
  const opts = [...props.keyframeModelOptions];
  const cur = props.keyframeModel?.trim();
  if (cur && !opts.includes(cur)) opts.unshift(cur);
  return opts;
});

const sizeSelectOptions = computed(() => {
  const opts = [...props.outputSizeOptions];
  const cur = props.outputSize?.trim();
  if (cur && !opts.some((o) => o.value === cur)) {
    const [w, h] = cur.toLowerCase().split('x').map(Number);
    if (Number.isFinite(w) && Number.isFinite(h) && w > 0 && h > 0) {
      const g = (a: number, b: number): number => (b ? g(b, a % b) : a);
      const d = g(w, h) || 1;
      opts.unshift({
        label: w === h ? '1:1' : `${w / d}:${h / d}`,
        value: cur,
        pixelLabel: `${w}×${h}`,
      });
    } else {
      opts.unshift({ label: cur.replace(/x/i, '×'), value: cur, pixelLabel: cur.replace(/x/i, '×') });
    }
  }
  return opts;
});

const segmentSelectOptions = computed(() => {
  const opts = [...props.segmentModelOptions];
  const cur = props.segmentModel?.trim();
  if (cur && !opts.includes(cur)) opts.unshift(cur);
  return opts;
});

const audioSelectOptions = computed(() => {
  const opts = [...(props.audioModelOptions || [])];
  const cur = props.audioModel?.trim();
  if (cur && !opts.some((o) => o.value === cur)) opts.push({ value: cur, label: cur });
  return opts;
});
</script>

<style scoped>
.lv-settings-style-preview { margin: 6px 0 0; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); line-height: 1.5; }
.lv-settings--episode {
  width: 100%;
  margin: 0;
  padding: 0;
  align-self: stretch;
}

.lv-settings--series,
.lv-settings-group {
  width: 100%;
}

.lv-settings-group {
  overflow: hidden;
  border: 1px solid var(--dq-border-subtle);
  border-radius: var(--film-radius-sm);
  background: var(--dq-surface-elevated);
  box-shadow: none;
}

.lv-settings-group :deep(.dq-pref-row) {
  min-height: 52px;
  padding: 12px 18px;
  gap: 16px 24px;
}

.lv-settings-group :deep(.dq-pref-row + .dq-pref-row) {
  border-top: 1px solid var(--dq-border-subtle);
}

.lv-settings-group :deep(.dq-pref-row__label) {
  flex: 0 0 120px;
  font-size: var(--film-text-sm);
}

.lv-settings-group :deep(.dq-pref-row__content) {
  flex-direction: row;
  align-items: center;
  justify-content: flex-start;
}

.lv-settings-group__control {
  flex: 1 1 auto;
  width: 100%;
  max-width: 720px;
}

.lv-settings-group :deep(.dq-pref-row--stacked) {
  align-items: flex-start;
  flex-direction: column;
  gap: 10px;
}

.lv-settings-group :deep(.dq-pref-row--stacked .dq-pref-row__label) {
  flex: none;
  width: 100%;
}

.lv-settings-group :deep(.dq-pref-row--stacked .dq-pref-row__content) {
  width: 100%;
}

.lv-settings-group :deep(.lv-settings-group__footer .dq-pref-row__content) {
  justify-content: space-between;
  width: 100%;
}

.lv-settings-group__footer-hint {
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
}

.lv-settings-group__textarea {
  width: 100%;
  max-width: 720px;
  padding: 10px 12px;
  resize: vertical;
}

.lv-ep-settings {
  display: flex;
  flex-direction: column;
  width: 100%;
}

.lv-ep-settings__row {
  display: grid;
  grid-template-columns: 7.5em minmax(0, 1fr);
  gap: 8px 16px;
  align-items: center;
  min-width: 0;
  padding: 12px 0;
  border-bottom: 0.5px solid var(--dq-border-subtle);
}

.lv-ep-settings__row--title,
.lv-ep-settings__row--models {
  grid-template-columns: 7.5em minmax(0, 1fr);
}

.lv-ep-settings__row--title {
  display: contents;
}

.lv-ep-settings__row--models {
  display: contents;
}

.lv-ep-settings__row--title > .lv-ep-settings__field,
.lv-ep-settings__row--models > .lv-ep-settings__field,
.lv-ep-settings > .lv-ep-settings__field {
  display: grid;
  grid-template-columns: 7.5em minmax(0, 1fr);
  gap: 8px 16px;
  align-items: center;
  padding: 12px 0;
  border-bottom: 0.5px solid var(--dq-border-subtle);
}

.lv-ep-settings__field--top {
  align-items: start;
}

.lv-ep-settings__field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.lv-ep-settings__label {
  margin: 0;
  font-size: var(--film-text-xs);
  font-weight: 550;
  color: var(--dq-label-secondary);
}

.lv-ep-settings__control {
  width: 100%;
  min-width: 0;
}

.lv-ep-settings__control :deep(.dq-select__trigger),
.lv-ep-settings__control.dq-input {
  min-height: 36px;
}

.lv-ep-settings__duration {
  display: flex;
  align-items: center;
  gap: 8px;
  max-width: 160px;
}

.lv-ep-settings__unit {
  font-size: var(--film-text-sm);
  color: var(--dq-label-secondary);
  flex-shrink: 0;
}

.lv-ep-settings__meta {
  margin: 0;
  padding-top: 14px;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 14px;
  font-size: var(--film-text-xs);
  line-height: 1.4;
  color: var(--dq-label-tertiary);
}

.lv-ep-settings__meta-link {
  margin: 0;
  padding: 0;
  border: 0;
  background: none;
  color: var(--dq-accent);
  font: inherit;
  cursor: pointer;
}

.lv-ep-settings__meta-link:hover {
  text-decoration: underline;
}

@media (max-width: 640px) {
  .lv-settings--series {
    width: 100%;
  }

  .lv-settings-group :deep(.dq-pref-row) {
    align-items: flex-start;
    flex-direction: column;
    gap: 8px;
    padding: 12px 14px;
  }

  .lv-settings-group :deep(.dq-pref-row__label),
  .lv-settings-group :deep(.dq-pref-row__content),
  .lv-settings-group__control {
    flex: none;
    width: 100%;
  }

  .lv-settings-group :deep(.dq-pref-row__content) {
    justify-content: flex-start;
  }

  .lv-ep-settings__row--title > .lv-ep-settings__field,
  .lv-ep-settings__row--models > .lv-ep-settings__field,
  .lv-ep-settings > .lv-ep-settings__field {
    grid-template-columns: 1fr;
  }
}
</style>
