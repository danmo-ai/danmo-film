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
        <div class="lv-omni-preview__ref-roles">
          <div v-for="bucket in referenceBuckets" :key="bucket.label" class="lv-omni-preview__ref-role">
            <span class="lv-omni-preview__ref-role-label" :data-role="bucket.role">{{ bucket.label }}</span>
            <span
              v-for="ref in bucket.refs"
              :key="`${bucket.role}:${ref.asset_ref}`"
              class="lv-omni-preview__ref"
              :title="ref.asset_ref"
            >
              {{ ref.prompt_alias || ref.asset_ref }} · {{ ref.kind }}
            </span>
          </div>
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

        <details class="lv-omni-preview__request-json">
          <summary>{{ $tt('video.longVideoOmniGroupRequestJson') }}</summary>
          <pre class="lv-omni-preview__prompt">{{ requestJson }}</pre>
        </details>

        <template v-if="groupIRs.length">
          <p class="lv-omni-preview__label">{{ $tt('video.longVideoOmniGroupIRTitle') }}</p>
          <details v-for="ir in groupIRs" :key="ir.shot_id" class="lv-shot-ir">
            <summary><strong>{{ ir.shot_id }}</strong><span v-if="ir.quality_tier">{{ $tt('video.longVideoOmniGroupIRTier') }} {{ ir.quality_tier }}</span></summary>
            <dl>
              <div v-if="ir.composition"><dt>{{ $tt('video.longVideoOmniGroupIRComposition') }}</dt><dd>{{ ir.composition }}</dd></div>
              <div v-if="ir.camera_move"><dt>{{ $tt('video.longVideoOmniGroupIRCamera') }}</dt><dd>{{ cameraLabel(ir.camera_move) }}</dd></div>
              <div v-if="ir.lighting"><dt>{{ $tt('video.longVideoOmniGroupIRLighting') }}</dt><dd>{{ lightingLabel(ir.lighting) }}</dd></div>
              <div v-for="plan in ir.performance_plans ?? []" :key="plan.character_id">
                <dt>{{ $tt('video.longVideoOmniGroupIRPerformance') }} · {{ plan.character_id }}</dt>
                <dd>{{ performanceLabel(plan) }}</dd>
              </div>
              <div v-if="ir.start_state || ir.end_state"><dt>{{ $tt('video.longVideoOmniGroupIRStates') }}</dt><dd>{{ ir.start_state || '—' }} → {{ ir.end_state || '—' }}</dd></div>
              <div v-if="ir.continuity_notes"><dt>{{ $tt('video.longVideoOmniGroupIRContinuity') }}</dt><dd>{{ ir.continuity_notes }}</dd></div>
              <div v-if="ir.prop_ids?.length"><dt>{{ $tt('video.longVideoOmniGroupIRProps') }}</dt><dd>{{ ir.prop_ids.join(', ') }}</dd></div>
            </dl>
            <template v-if="ir.acceptance?.length">
              <p class="lv-omni-preview__label">{{ $tt('video.longVideoOmniGroupIRAcceptance') }}</p>
              <ul class="lv-shot-ir__acceptance">
                <li v-for="clause in ir.acceptance" :key="clause">{{ clause }}</li>
              </ul>
            </template>
          </details>
        </template>
    </template>

    <section v-if="animaticAssetId" class="lv-omni-preview__animatic">
      <p class="lv-omni-preview__label">{{ $tt('video.longVideoOmniGroupAnimatic') }}</p>
      <video :src="`/api/assets/${encodeURIComponent(animaticAssetId)}/file`" controls playsinline preload="metadata" />
    </section>

    <section v-if="mediaBoard" class="lv-take-browser" aria-label="Candidate takes">
      <header class="lv-take-browser__head">
        <strong>{{ zh ? '候选素材' : 'Candidate takes' }}</strong>
        <span>{{ mediaBoard.takes.length }}</span>
        <DqButton
          size="sm"
          :loading="reviewing"
          :disabled="reviewing || !episodeId || !modelRef || !preview"
          @click="runSemanticReview"
        >{{ reviewing ? $tt('video.longVideoOmniGroupReviewRunning') : $tt('video.longVideoOmniGroupReviewAction') }}</DqButton>
      </header>
      <p v-if="reviewError" class="lv-omni-preview__error">{{ $tt('video.longVideoOmniGroupReviewFailed') }}: {{ reviewError }}</p>
      <article v-if="reviewResult" class="lv-review-result" :class="{ 'is-human': reviewNeedsHuman }">
        <div class="lv-review-result__meta">
          <span>{{ reviewResult.status }}</span>
          <span>{{ $tt('video.longVideoOmniGroupReviewRound') }} {{ reviewResult.repair_round }}</span>
          <span v-if="reviewResult.auto_accepted_take_id">{{ $tt('video.longVideoOmniGroupReviewAutoAccepted') }}: {{ reviewResult.auto_accepted_take_id }}</span>
          <span v-else-if="reviewNeedsHuman">{{ $tt('video.longVideoOmniGroupReviewNeedsHuman') }}</span>
        </div>
        <template v-if="reviewResult.findings?.length">
          <p class="lv-omni-preview__label">{{ $tt('video.longVideoOmniGroupReviewFindings') }}</p>
          <p v-for="finding in reviewResult.findings" :key="finding.finding_id" class="lv-review-result__finding" :data-severity="finding.severity">
            <strong>[{{ finding.severity || 'info' }}]</strong> {{ finding.problem }}
          </p>
        </template>
      </article>
      <p v-if="!mediaBoard.takes.length" class="lv-omni-preview__empty">{{ zh ? '生成完成后，在这里预览并选择一个用于成片的 Take。' : 'Generated takes appear here for preview and explicit acceptance.' }}</p>
      <article v-for="(take, index) in mediaBoard.takes" :key="take.take_id" class="lv-take-card" :class="{ 'is-selected': take.accepted }">
        <video :src="take.file_url || take.url" controls playsinline preload="metadata" :aria-label="`${zh ? '候选' : 'Take'} ${index + 1}`" />
        <div class="lv-take-card__meta"><span>Take {{ index + 1 }}</span><span>{{ take.duration_sec.toFixed(2) }}s</span><span v-if="take.accepted">{{ zh ? '当前成片' : 'Accepted' }}</span></div>
        <details v-if="take.qa_card" class="lv-take-card__qa">
          <summary>{{ zh ? '质检卡片' : 'QA card' }} · {{ take.qa_card.technical_status }}<template v-if="take.qa_card.quality_tier"> · {{ take.qa_card.quality_tier }}</template></summary>
          <p>{{ zh ? '内容验收' : 'Content acceptance' }}: {{ take.qa_card.content_status || 'pending' }}</p>
          <p class="lv-take-card__qa-flags">
            <span v-if="take.qa_card.needs_human" class="is-human">{{ $tt('video.longVideoOmniGroupQaNeedsHuman') }}</span>
            <span v-if="take.qa_card.auto_accept_eligible" class="is-auto">{{ $tt('video.longVideoOmniGroupQaAutoEligible') }}</span>
          </p>
          <template v-if="take.qa_card.acceptance_criteria?.length">
            <p class="lv-omni-preview__label">{{ $tt('video.longVideoOmniGroupQaAcceptance') }}</p>
            <ul class="lv-shot-ir__acceptance">
              <li v-for="clause in take.qa_card.acceptance_criteria" :key="clause">{{ clause }}</li>
            </ul>
          </template>
          <p v-for="(check, ci) in take.qa_card.checks ?? []" :key="`${check.kind}:${ci}`" :data-status="check.status">{{ check.kind }} · {{ check.status }}<template v-if="check.detail"> · {{ check.detail }}</template></p>
        </details>
        <DqButton size="sm" :type="take.accepted ? 'default' : 'primary'" :disabled="take.accepted || Boolean(acceptingTakeId)" :loading="acceptingTakeId === take.take_id" @click="$emit('accept-take', take.take_id)">{{ take.accepted ? (zh ? '已用于成片' : 'Used in final cut') : (zh ? '用于成片' : 'Use in final cut') }}</DqButton>
      </article>
    </section>
    <p v-else class="lv-omni-preview__empty">{{ $tt('video.longVideoOmniGroupPending') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { api } from '@/utils/api';
import { classifyOmniReferences, type GroupMediaBoard, type MediaGroupPreview } from '@/utils/omniRequestCompile';
import type { LongVideoShotState, MediaReviewResult, ShotExecutionIR } from '@/types';

const props = defineProps<{
  preview: MediaGroupPreview | null;
  error?: string;
  mediaBoard?: GroupMediaBoard | null;
  acceptingTakeId?: string;
  /** Episode shots — execution IRs of the group's member shots are shown per-shot. */
  shots?: LongVideoShotState[];
  episodeId?: string;
  /** Video model ref (profile_id/model_id) for the semantic review compile. */
  modelRef?: string;
  /** Episode animatic asset from the production snapshot state. */
  animaticAssetId?: string;
}>();

const emit = defineEmits<{ (e: 'accept-take', takeId: string): void; (e: 'reviewed'): void }>();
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

/** Real contract roles from the compiled request — plain refs never pose as frames. */
const referenceBuckets = computed(() => {
  const buckets = classifyOmniReferences(props.preview?.references);
  return [
    { role: 'plain', label: $tt('video.longVideoOmniGroupRefPlain'), refs: buckets.plain },
    { role: 'start_frame', label: $tt('video.longVideoOmniGroupRefStart'), refs: buckets.startFrame },
    { role: 'end_frame', label: $tt('video.longVideoOmniGroupRefEnd'), refs: buckets.endFrame },
    { role: 'source_video', label: $tt('video.longVideoOmniGroupRefSource'), refs: buckets.sourceVideo },
  ].filter((bucket) => bucket.refs.length > 0);
});

const requestJson = computed(() => (props.preview ? JSON.stringify(props.preview, null, 2) : ''));

const groupIRs = computed<ShotExecutionIR[]>(() => {
  const ids = props.preview?.shot_ids ?? [];
  return (props.shots ?? [])
    .filter((shot) => ids.includes(shot.id) && shot.execution_ir)
    .map((shot) => shot.execution_ir!);
});

function cameraLabel(move: NonNullable<ShotExecutionIR['camera_move']>): string {
  return [move.type, move.subject, [move.start_framing, move.end_framing].filter(Boolean).join(' → ')]
    .filter(Boolean).join(' · ');
}

function lightingLabel(lighting: NonNullable<ShotExecutionIR['lighting']>): string {
  return [lighting.motivated_source, lighting.direction, lighting.quality, lighting.color, lighting.change]
    .filter(Boolean).join('; ');
}

function performanceLabel(plan: NonNullable<ShotExecutionIR['performance_plans']>[number]): string {
  const poses = [plan.start_pose, plan.end_pose].filter(Boolean).join(' → ');
  const expressions = [plan.start_expression, plan.end_expression].filter(Boolean).join(' → ');
  const beats = (plan.action_beats ?? [])
    .map((beat) => [beat.action, beat.micro_action, beat.expression].filter(Boolean).join(' '))
    .filter(Boolean).join(' / ');
  return [poses, plan.gaze_target, expressions, plan.hand_prop_action, beats].filter(Boolean).join('; ');
}

const reviewing = ref(false);
const reviewError = ref('');
const reviewResult = ref<MediaReviewResult | null>(null);
const reviewNeedsHuman = computed(() => {
  const result = reviewResult.value;
  if (!result) return false;
  return !result.auto_accepted_take_id
    && (result.status === 'needs_human' || (result.findings ?? []).some((f) => f.severity === 'blocker' || f.severity === 'major'));
});

watch(() => props.preview?.group_id, () => {
  reviewResult.value = null;
  reviewError.value = '';
});

async function runSemanticReview() {
  const preview = props.preview;
  if (!preview || !props.episodeId || !props.modelRef || reviewing.value) return;
  reviewing.value = true;
  reviewError.value = '';
  try {
    reviewResult.value = await api.production.mediaReviewGroup(props.episodeId, preview.group_id, {
      model_profile: props.modelRef,
    });
    emit('reviewed');
  } catch (e: unknown) {
    reviewError.value = e instanceof Error ? e.message : String(e);
  } finally {
    reviewing.value = false;
  }
}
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
.lv-take-card__qa p[data-status='failed'] { color: var(--dq-danger); }
.lv-take-card__qa-flags { display: flex; gap: 6px; }
.lv-take-card__qa-flags span { padding: 1px 7px; border-radius: 999px; border: 0.5px solid var(--line); font-size: 11px; }
.lv-take-card__qa-flags .is-human { color: var(--dq-warning, #a15c12); border-color: color-mix(in srgb, var(--dq-warning, #a15c12) 45%, transparent); }
.lv-take-card__qa-flags .is-auto { color: var(--dq-green, #34c759); border-color: color-mix(in srgb, var(--dq-green, #34c759) 45%, transparent); }
.lv-omni-preview__ref-roles { display: grid; gap: 6px; }
.lv-omni-preview__ref-role { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
.lv-omni-preview__ref-role-label { padding: 2px 7px; border-radius: 6px; background: var(--dq-fill-secondary); font-size: var(--dq-font-size-caption); font-weight: 600; color: var(--dq-label-secondary); }
.lv-omni-preview__ref-role-label[data-role='start_frame'],
.lv-omni-preview__ref-role-label[data-role='end_frame'] { color: var(--film-accent, var(--dq-primary)); }
.lv-omni-preview__ref-role-label[data-role='source_video'] { color: var(--dq-warning, #a15c12); }
.lv-omni-preview__request-json summary, .lv-shot-ir summary { cursor: pointer; font-size: var(--dq-font-size-caption); color: var(--dq-label-secondary); }
.lv-omni-preview__request-json pre { margin-top: 8px; }
.lv-shot-ir { padding: 8px 10px; border: 1px solid var(--line); border-radius: 10px; }
.lv-shot-ir summary { display: flex; align-items: center; gap: 8px; }
.lv-shot-ir summary span { color: var(--dq-label-tertiary); font-size: 11px; }
.lv-shot-ir dl { margin: 8px 0 0; }
.lv-shot-ir dt { margin-top: 6px; font-size: 11px; color: var(--dq-label-tertiary); }
.lv-shot-ir dd { margin: 2px 0 0; font-size: 12px; line-height: 1.55; white-space: pre-wrap; }
.lv-shot-ir__acceptance { margin: 4px 0; padding-left: 18px; font-size: 12px; line-height: 1.6; color: var(--dq-label-secondary); }
.lv-omni-preview__animatic video { display: block; width: 100%; max-height: 260px; background: #000; border-radius: 8px; }
.lv-review-result { display: grid; gap: 6px; padding: 10px 12px; border: 1px solid color-mix(in srgb, var(--dq-green, #34c759) 40%, transparent); border-radius: 10px; font-size: 12px; }
.lv-review-result.is-human { border-color: color-mix(in srgb, var(--dq-warning, #a15c12) 45%, transparent); }
.lv-review-result__meta { display: flex; flex-wrap: wrap; gap: 10px; color: var(--dq-label-secondary); }
.lv-review-result__finding { margin: 0; line-height: 1.55; }
.lv-review-result__finding[data-severity='blocker'] strong { color: var(--dq-danger); }
.lv-review-result__finding[data-severity='major'] strong { color: var(--dq-warning, #a15c12); }
</style>
