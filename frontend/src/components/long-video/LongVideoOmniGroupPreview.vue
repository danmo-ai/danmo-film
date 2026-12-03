<template>
  <section class="lv-omni-preview">
    <DqAlert
      v-if="error"
      type="error"
      :closable="false"
      :title="$tt('video.longVideoOmniGroupCompileFailed')"
    >
      <p class="lv-omni-preview__error">{{ error }}</p>
    </DqAlert>

    <template v-else-if="preview">
      <header class="lv-omni-preview__head">
        <span class="lv-omni-preview__group">{{ preview.group_id }}</span>
        <span class="lv-omni-preview__meta">{{ metaLine }}</span>
      </header>

      <div class="lv-omni-preview__chips">
        <span class="lv-omni-preview__chip">{{ semanticLabel }}</span>
        <span
          v-if="preview.generate_audio"
          class="lv-omni-preview__chip lv-omni-preview__chip--audio"
        >
          {{ $tt('video.longVideoOmniGroupAudioOn') }}
        </span>
        <span v-if="preview.needs_audio_track" class="lv-omni-preview__chip">
          {{ $tt('video.longVideoOmniGroupAudioTts') }}
        </span>
        <span v-if="dialogueCount" class="lv-omni-preview__chip">
          {{ $tt('video.longVideoOmniGroupDialogue', { n: dialogueCount }) }}
        </span>
      </div>

      <template v-if="preview.references?.length">
        <p class="lv-omni-preview__label">{{ $tt('video.longVideoOmniGroupRefs') }}</p>
        <div class="lv-omni-preview__refs">
          <span
            v-for="ref in preview.references"
            :key="ref.asset_ref"
            class="lv-omni-preview__ref"
            :title="ref.asset_ref"
          >
            {{ ref.prompt_alias || ref.asset_ref }} · {{ ref.role }}
          </span>
        </div>
      </template>

      <p class="lv-omni-preview__label">{{ $tt('video.longVideoOmniGroupPrompt') }}</p>
      <pre class="lv-omni-preview__prompt">{{ preview.scene_prompt }}</pre>

      <DqAlert
        v-for="warning in preview.warnings ?? []"
        :key="warning"
        type="warning"
        :closable="false"
        class="lv-omni-preview__warning"
      >
        {{ warning }}
      </DqAlert>

        <p class="lv-omni-preview__note">{{ $tt('video.longVideoOmniGroupNote') }}</p>
        <section v-for="spec in preview.shot_specs" :key="spec.shot_ref" class="lv-shot-spec">
          <strong>{{ spec.shot_ref }}</strong><span>{{ spec.framing }} · {{ spec.camera }}</span>
          <p>{{ spec.action }}</p>
        </section>
    </template>

    <section v-if="mediaBoard" class="lv-take-browser" aria-label="Candidate takes">
      <header class="lv-take-browser__head"><strong>{{ zh ? '候选素材' : 'Candidate takes' }}</strong><span>{{ mediaBoard.takes.length }}</span></header>
      <p v-if="!mediaBoard.takes.length" class="lv-omni-preview__empty">{{ zh ? '生成完成后，在这里预览并选择一个用于成片的 Take。' : 'Generated takes appear here for preview and explicit acceptance.' }}</p>
      <article v-for="(take, index) in mediaBoard.takes" :key="take.take_id" class="lv-take-card" :class="{ 'is-selected': take.accepted }">
        <video :src="take.file_url || take.url" controls playsinline preload="metadata" :aria-label="`${zh ? '候选' : 'Take'} ${index + 1}`" />
        <div class="lv-take-card__meta"><span>Take {{ index + 1 }}</span><span>{{ take.duration_sec.toFixed(2) }}s</span><span v-if="take.accepted">{{ zh ? '当前成片' : 'Accepted' }}</span></div>
        <details v-if="take.qa_card" class="lv-take-card__qa">
          <summary>{{ zh ? '质检卡片' : 'QA card' }} · {{ take.qa_card.technical_status }}</summary>
          <p>{{ zh ? '内容验收' : 'Content acceptance' }}: {{ take.qa_card.content_status || 'pending' }}</p>
          <p v-for="check in take.qa_card.checks ?? []" :key="check.kind">{{ check.kind }} · {{ check.status }} · {{ check.detail }}</p>
        </details>
        <DqButton size="sm" :type="take.accepted ? 'default' : 'primary'" :disabled="take.accepted || Boolean(acceptingTakeId)" :loading="acceptingTakeId === take.take_id" @click="$emit('accept-take', take.take_id)">{{ take.accepted ? (zh ? '已用于成片' : 'Used in final cut') : (zh ? '用于成片' : 'Use in final cut') }}</DqButton>
      </article>
    </section>
    <p v-else class="lv-omni-preview__empty">{{ $tt('video.longVideoOmniGroupPending') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { GroupMediaBoard, MediaGroupPreview } from '@/utils/omniRequestCompile';

const props = defineProps<{
  preview: MediaGroupPreview | null;
  error?: string;
  mediaBoard?: GroupMediaBoard | null;
  acceptingTakeId?: string;
}>();

defineEmits<{ (e: 'accept-take', takeId: string): void }>();
const { locale } = useI18n();
const zh = computed(() => locale.value.startsWith('zh'));

const { t: $tt } = useI18n();

const dialogueCount = computed(() =>
  (props.preview?.shot_specs ?? []).reduce((n, spec) => n + (spec.dialogue?.length ?? 0), 0),
);

const metaLine = computed(() => {
  const p = props.preview;
  if (!p) return '';
  return $tt('video.longVideoOmniGroupMeta', {
    shots: p.shot_ids.length,
    sec: Number(p.duration_sec.toFixed(1)),
  });
});

const semanticLabel = computed(() => {
  const semantic = props.preview?.generation_semantic;
  if (semantic === 'omni_multishot') return $tt('video.longVideoOmniSemanticMultishot');
  if (semantic === 'audio_driven') return $tt('video.longVideoOmniSemanticAudioDriven');
  if (semantic === 'reference_group') return $tt('video.longVideoOmniSemanticReference');
  if (semantic === 'keyframed_shot') return zh.value ? '首尾帧控制' : 'Keyframe controlled';
  if (semantic === 'video_extend') return zh.value ? '源视频延展' : 'Video extension';
  return semantic ?? '';
});
</script>

<style scoped>
.lv-omni-preview {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 14px;
}

.lv-omni-preview__head {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.lv-omni-preview__group {
  font-size: var(--dq-font-size-body);
  font-weight: 600;
  color: var(--dq-label-primary);
}

.lv-omni-preview__meta {
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
}

.lv-omni-preview__chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.lv-omni-preview__chip {
  padding: 2px 8px;
  border-radius: 999px;
  border: 0.5px solid var(--line);
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-secondary);
}

.lv-omni-preview__chip--audio {
  border-color: color-mix(in srgb, var(--dq-green, #34c759) 45%, transparent);
  color: var(--dq-green, #34c759);
}

.lv-omni-preview__label {
  margin: 0;
  font-size: var(--dq-font-size-caption);
  font-weight: 600;
  color: var(--dq-label-secondary);
}

.lv-omni-preview__refs {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.lv-omni-preview__ref {
  padding: 2px 7px;
  border-radius: 6px;
  background: var(--dq-fill-secondary);
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-secondary);
}

.lv-omni-preview__prompt {
  margin: 0;
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--dq-fill-secondary);
  font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: var(--dq-font-size-caption);
  line-height: 1.55;
  color: var(--dq-label-primary);
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 46vh;
  overflow: auto;
}

.lv-omni-preview__note,
.lv-omni-preview__empty,
.lv-omni-preview__error {
  margin: 0;
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
}

.lv-omni-preview__empty {
  padding: 24px 14px;
  text-align: center;
}
.lv-take-browser { display: grid; gap: 12px; margin-top: 18px; padding-top: 16px; border-top: 1px solid var(--dq-border); }
.lv-take-browser__head, .lv-take-card__meta { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.lv-take-browser__head span { color: var(--dq-label-secondary); }
.lv-take-card { display: grid; gap: 8px; padding: 10px; border: 1px solid var(--dq-border); border-radius: 10px; }
.lv-take-card.is-selected { border-color: var(--dq-primary); }
.lv-take-card video { display: block; width: 100%; max-height: 220px; background: #000; border-radius: 6px; }
.lv-take-card__meta { color: var(--dq-label-secondary); font-size: 12px; }
.lv-take-card button { justify-self: end; }
.lv-take-card__qa { font-size: 12px; color: var(--dq-label-secondary); }
.lv-take-card__qa p { margin: 5px 0; }
</style>
