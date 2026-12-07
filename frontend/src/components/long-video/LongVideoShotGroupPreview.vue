<template>
  <section class="lv-shot-group-preview">
    <DqAlert
      v-if="error"
      type="error"
      :closable="false"
      :title="$tt('video.longVideoOmniGroupCompileFailed')"
    >
      <p class="lv-shot-group-preview__error">{{ error }}</p>
    </DqAlert>

    <template v-else-if="preview">
      <DqAlert
        v-if="preview.pending_reason"
        type="warning"
        :closable="false"
        class="lv-shot-group-preview__warning"
      >
        <p>{{ preview.pending_reason }}</p>
      </DqAlert>

      <section
        v-if="preview.continuation_frame_asset_ref || preview.continuation_video_asset_ref"
        class="lv-shot-group-preview__section"
      >
        <header class="lv-shot-group-preview__section-head">
          <h4>{{ zh ? '延续输入' : 'Continuation input' }}</h4>
          <span>{{ zh ? '上一组结尾' : 'Previous group end' }}</span>
        </header>
        <div v-if="preview.continuation_frame_asset_ref" class="lv-shot-group-preview__continuation">
          <img :src="thumbURL(preview.continuation_frame_asset_ref)" alt="" />
          <p>{{ zh ? '上一镜头组最后一帧，作为本组首帧。' : 'Previous group final frame, used as this group first frame.' }}</p>
        </div>
        <div v-else-if="preview.continuation_video_asset_ref" class="lv-shot-group-preview__continuation">
          <video :src="assetURL(preview.continuation_video_asset_ref)" controls playsinline preload="metadata"></video>
          <p>{{ zh ? '上一镜头组最后 2 秒，作为本组源视频延展。' : 'Previous group final 2 seconds, used as this group source video.' }}</p>
        </div>
      </section>

      <header class="lv-shot-group-preview__head">
        <div class="lv-shot-group-preview__head-main">
          <span class="lv-shot-group-preview__group">{{ preview.group_id }}</span>
          <span class="lv-shot-group-preview__meta">{{ metaLine }}</span>
          <DqButton size="sm" :loading="previzBusy" @click="exportPreviz">
            {{ zh ? '导出白模清单' : 'Export previz manifest' }}
          </DqButton>
          <DqButton size="sm" :loading="previzRenderBusy" @click="renderPreviz">
            {{ zh ? '生成并绑定白模' : 'Render and bind blockout' }}
          </DqButton>
        </div>
        <div class="lv-shot-group-preview__chips">
          <span
            class="lv-shot-group-preview__chip"
            :title="zh
              ? '一个生成组只对应一个连续编辑镜头；延续尾帧会使用上一组最后一帧，尾段延展会截取上一组最后 2 秒视频。'
              : 'One generation group is one continuous editorial shot; continue-tail uses the previous group final frame, and extend-tail uses its final 2 seconds.'"
          >
            {{ $tt('video.longVideoOmniControlLabel') }}：{{ controlLabel }}
          </span>
          <span
            v-if="preview.needs_audio_track"
            class="lv-shot-group-preview__chip"
            :title="$tt('video.longVideoOmniAudioHint')"
          >
            {{ $tt('video.longVideoOmniGroupAudioTts') }}
          </span>
          <span
            v-else-if="preview.generate_audio"
            class="lv-shot-group-preview__chip lv-shot-group-preview__chip--audio"
            :title="$tt('video.longVideoOmniAudioHint')"
          >
            {{ $tt('video.longVideoOmniGroupAudioOn') }}
          </span>
          <span v-else class="lv-shot-group-preview__chip" :title="$tt('video.longVideoOmniAudioHint')">
            {{ $tt('video.longVideoOmniAudioSilent') }}
          </span>
          <span v-if="dialogueCount" class="lv-shot-group-preview__chip">
            {{ $tt('video.longVideoOmniGroupDialogue', { n: dialogueCount }) }}
          </span>
          <span v-if="preview.spatial_control_level" class="lv-shot-group-preview__chip" :title="zh ? '空间控制能力：L0 文本 / L1 图像 / L2 白模引导 / L3 原生三维或相机轨迹' : 'Spatial control: L0 text / L1 image / L2 guide video / L3 native 3D or camera trajectory'">
            {{ zh ? '空间' : 'Spatial' }} {{ preview.spatial_control_level }}
          </span>
        </div>
      </header>

      <details class="lv-shot-group-preview__hints">
        <summary>{{ zh ? '生成说明' : 'Generation notes' }}</summary>
        <p>{{ $tt('video.longVideoOmniSemanticHint') }}<template v-if="semanticLabel"> · {{ $tt('video.longVideoOmniSemanticServer') }}：{{ semanticLabel }}</template></p>
        <p>{{ $tt('video.longVideoOmniAudioHint') }}</p>
        <p>
          {{ zh
            ? '一个生成组只对应一个连续机位。参考图负责身份与外观，白模视频负责运动、站位与节奏；空间等级 L2 仍是引导而非硬保证。'
            : 'One generation group is one continuous camera take. Images govern identity and appearance; guide videos govern motion, blocking and pacing. L2 remains guidance, not a guarantee.' }}
        </p>
      </details>

      <section class="lv-shot-group-preview__section">
        <header class="lv-shot-group-preview__section-head">
          <h4>{{ zh ? '组引用' : 'Group references' }}</h4>
          <span>{{ castRows.length }} {{ zh ? '角色' : 'cast' }} · {{ sceneRow ? 1 : 0 }} {{ zh ? '场景' : 'scene' }} · {{ propRows.length }} {{ zh ? '道具' : 'props' }}</span>
        </header>
        <input ref="guideInput" type="file" accept="video/*" class="lv-shot-group-preview__file" @change="onGuideSelected" />
        <div class="lv-ref-entities">
          <article v-if="preview.spatial_floor_plan_asset_ref" class="lv-ref-entity">
            <div class="lv-ref-thumb"><img :src="assetURL(preview.spatial_floor_plan_asset_ref)" alt="" loading="lazy" /></div>
            <div class="lv-ref-copy">
              <strong>{{ zh ? '空间顶视图' : 'Spatial floor plan' }}</strong>
              <span>{{ zh ? '机位、站位与固定陈设' : 'Camera, marks and fixed set' }}</span>
            </div>
            <span class="lv-ref-lock">{{ preview.spatial_floor_plan_asset_ref }}</span>
          </article>
          <article v-if="(preview.spatial_reference_asset_refs ?? []).length" class="lv-ref-entity lv-ref-entity--frames">
            <div class="lv-ref-frames">
              <img v-for="ref in preview.spatial_reference_asset_refs" :key="ref" :src="assetURL(ref)" alt="" loading="lazy" />
            </div>
            <div class="lv-ref-copy">
              <strong>{{ zh ? '空间参考帧' : 'Spatial reference frames' }}</strong>
              <span>{{ zh ? '白模首 / 中 / 尾' : 'Blockout start / mid / end' }}</span>
            </div>
          </article>
          <article class="lv-ref-entity lv-ref-entity--guide">
            <div class="lv-ref-thumb">
              <video v-if="guideAssetId" :src="assetURL(guideAssetId)" muted playsinline preload="metadata"></video>
              <span v-else>{{ zh ? '白模' : '3D' }}</span>
            </div>
            <div class="lv-ref-copy">
              <strong>{{ zh ? '白模参考视频' : 'Blockout reference video' }}</strong>
              <span>{{ guideAssetId ? (zh ? '运动 / 站位 / 节奏引导' : 'Motion / blocking / pacing guide') : (zh ? '未绑定，可导入 Blender 白模视频' : 'Not bound; import a Blender blockout') }}</span>
            </div>
            <DqButton size="sm" type="text" :loading="guideBusy" @click="guideInput?.click()">
              {{ guideAssetId ? (zh ? '更换' : 'Replace') : (zh ? '导入' : 'Import') }}
            </DqButton>
          </article>
          <article v-for="row in castRows" :key="row.key" class="lv-ref-entity">
            <div class="lv-ref-thumb"><img v-if="row.assetId" :src="thumbURL(row.assetId)" alt="" loading="lazy" /></div>
            <div class="lv-ref-copy">
              <strong>{{ row.name }}</strong>
              <span>{{ row.sublabel }}</span>
              <em v-if="row.voice">{{ row.voice }}</em>
            </div>
            <span class="lv-ref-lock" :class="{ 'is-text': !row.assetId }">{{ refBadge(row.assetId) }}</span>
          </article>
          <article v-if="sceneRow" :key="sceneRow.key" class="lv-ref-entity">
            <div class="lv-ref-thumb"><img v-if="sceneRow.assetId" :src="thumbURL(sceneRow.assetId)" alt="" loading="lazy" /></div>
            <div class="lv-ref-copy">
              <strong>{{ sceneRow.name }}</strong>
              <span>{{ sceneRow.sublabel || (zh ? '场景' : 'Scene') }}</span>
            </div>
            <span class="lv-ref-lock" :class="{ 'is-text': !sceneRow.assetId }">{{ refBadge(sceneRow.assetId) }}</span>
          </article>
          <article v-for="row in propRows" :key="row.key" class="lv-ref-entity">
            <div class="lv-ref-thumb"><img v-if="row.assetId" :src="thumbURL(row.assetId)" alt="" loading="lazy" /></div>
            <div class="lv-ref-copy">
              <strong>{{ row.name }}</strong>
              <span>{{ row.sublabel || (zh ? '道具' : 'Prop') }}</span>
            </div>
            <span class="lv-ref-lock" :class="{ 'is-text': !row.assetId }">{{ refBadge(row.assetId) }}</span>
          </article>
        </div>
        <p v-if="guideError" class="lv-shot-group-preview__error">{{ guideError }}</p>
      </section>

      <section class="lv-shot-group-preview__section">
        <header class="lv-shot-group-preview__section-head">
          <h4>{{ zh ? '镜头列表' : 'Shots' }}</h4>
          <span>{{ (preview.shot_specs ?? []).length }} {{ zh ? '个镜头' : 'shots' }}</span>
        </header>
        <div class="lv-shot-specs">
          <article
            v-for="(spec, index) in (preview.shot_specs ?? [])"
            :key="spec.shot_ref"
            class="lv-shot-spec-card"
            :class="{ 'is-focused': shotForSpec(index)?.id === focusedShotId }"
            :data-shot-id="shotForSpec(index)?.id || undefined"
          >
            <header>
              <strong>
                {{ zh ? '镜头' : 'Shot' }} {{ index + 1 }}
                <em class="lv-shot-function">{{ shotFunctionLabel(shotForSpec(index)?.shot_function) }}</em>
              </strong>
              <span>{{ spec.start_sec.toFixed(1) }}–{{ spec.end_sec.toFixed(1) }}s · {{ spec.framing }} · {{ spec.camera }}</span>
              <DqButton v-if="shotForSpec(index)" size="sm" type="text" @click="startEdit(shotForSpec(index)!.id)">
                {{ zh ? '编辑镜头' : 'Edit shot' }}
              </DqButton>
            </header>
            <p>{{ spec.action }}</p>
            <p v-for="line in spec.dialogue" :key="line.occurrence_id || line.text" class="lv-shot-dialogue">
              <strong>{{ line.speaker_name || line.speaker_ref }}</strong>：{{ line.text }}
            </p>
            <LongVideoShotExecutionForm
              v-if="shotForSpec(index) && editingShotId === shotForSpec(index)!.id && episodeId"
              :shot="shotForSpec(index)!"
              :episode-id="episodeId"
              @saved="onShotSaved"
              @cancel="editingShotId = ''"
            />
          </article>
        </div>
      </section>


      <DqAlert
        v-for="warning in preview.warnings ?? []"
        :key="warning"
        type="warning"
        :closable="false"
        class="lv-shot-group-preview__warning"
      >
        {{ warning }}
      </DqAlert>

    </template>

    <section v-if="mediaBoard" class="lv-take-browser" aria-label="Candidate takes">
      <header class="lv-take-browser__head">
        <strong>{{ zh ? 'Take 验收' : 'Take review' }}</strong>
        <span>{{ mediaBoard.takes.length }}</span>
        <DqButton
          size="sm"
          :loading="reviewing"
          :disabled="reviewing || !episodeId || !modelRef || !preview"
          @click="runSemanticReview"
        >{{ reviewing ? $tt('video.longVideoOmniGroupReviewRunning') : $tt('video.longVideoOmniGroupReviewAction') }}</DqButton>
      </header>
      <p v-if="reviewError" class="lv-shot-group-preview__error">{{ $tt('video.longVideoOmniGroupReviewFailed') }}: {{ reviewError }}</p>
      <article v-if="reviewResult" class="lv-review-result" :class="{ 'is-human': reviewNeedsHuman }">
        <div class="lv-review-result__meta">
          <span>{{ reviewResult.status }}</span>
          <span>{{ $tt('video.longVideoOmniGroupReviewRound') }} {{ reviewResult.repair_round }}</span>
          <span v-if="reviewResult.auto_accepted_take_id">{{ $tt('video.longVideoOmniGroupReviewAutoAccepted') }}: {{ reviewResult.auto_accepted_take_id }}</span>
          <span v-else-if="reviewNeedsHuman">{{ $tt('video.longVideoOmniGroupReviewNeedsHuman') }}</span>
        </div>
        <template v-if="reviewResult.findings?.length">
          <p class="lv-shot-group-preview__label">{{ $tt('video.longVideoOmniGroupReviewFindings') }}</p>
          <p v-for="finding in reviewResult.findings" :key="finding.finding_id" class="lv-review-result__finding" :data-severity="finding.severity">
            <strong>[{{ finding.severity || 'info' }}]</strong> {{ finding.problem }}
          </p>
        </template>
      </article>
      <p v-if="!mediaBoard.takes.length" class="lv-shot-group-preview__empty">{{ zh ? '生成完成后，在这里预览并选择一个用于成片的 Take。' : 'Generated takes appear here for preview and explicit acceptance.' }}</p>
      <article v-for="(take, index) in mediaBoard.takes" :key="take.take_id" class="lv-take-card" :class="{ 'is-selected': take.accepted }">
        <video :src="previewURL(take.asset_id || take.asset_ref)" controls playsinline preload="metadata" :aria-label="`${zh ? 'Take' : 'Take'} ${index + 1}`" />
        <div class="lv-take-card__meta"><span>Take {{ index + 1 }}</span><span>{{ take.duration_sec.toFixed(2) }}s</span><span v-if="take.accepted">{{ zh ? '当前成片' : 'Accepted' }}</span></div>
        <details v-if="take.qa_card" class="lv-take-card__qa">
          <summary>{{ zh ? '质检卡片' : 'QA card' }} · {{ take.qa_card.technical_status }}<template v-if="take.qa_card.quality_tier"> · {{ take.qa_card.quality_tier }}</template></summary>
          <p>{{ zh ? '内容确认' : 'Content check' }}: {{ take.qa_card.content_status || 'pending' }}</p>
          <p class="lv-take-card__qa-flags">
            <span v-if="take.qa_card.needs_human" class="is-human">{{ $tt('video.longVideoOmniGroupQaNeedsHuman') }}</span>
            <span v-if="take.qa_card.auto_accept_eligible" class="is-auto">{{ $tt('video.longVideoOmniGroupQaAutoEligible') }}</span>
          </p>
          <template v-if="take.qa_card.acceptance_criteria?.length">
            <p class="lv-shot-group-preview__label">{{ $tt('video.longVideoOmniGroupQaAcceptance') }}</p>
            <ul class="lv-shot-ir__acceptance">
              <li v-for="clause in take.qa_card.acceptance_criteria" :key="clause">{{ clause }}</li>
            </ul>
          </template>
          <p v-for="(check, ci) in take.qa_card.checks ?? []" :key="`${check.kind}:${ci}`" :data-status="check.status">{{ check.kind }} · {{ check.status }}<template v-if="check.detail"> · {{ check.detail }}</template></p>
        </details>
        <DqButton size="sm" :type="take.accepted ? 'default' : 'primary'" :disabled="take.accepted || Boolean(acceptingTakeId)" :loading="acceptingTakeId === take.take_id" @click="$emit('accept-take', take.take_id)">{{ take.accepted ? (zh ? '已用于成片' : 'Used in final cut') : (zh ? '用于成片' : 'Use in final cut') }}</DqButton>
      </article>
    </section>
    <p v-else class="lv-shot-group-preview__empty">{{ $tt('video.longVideoOmniGroupPending') }}</p>

    <section v-if="preview" class="lv-shot-group-preview__section lv-shot-group-preview__final">
      <header class="lv-shot-group-preview__section-head">
        <h4>{{ zh ? '最终提示词' : 'Final prompt' }}</h4>
        <DqButton size="sm" type="text" @click="copyPrompt">{{ copiedPrompt ? (zh ? '已复制' : 'Copied') : (zh ? '复制' : 'Copy') }}</DqButton>
      </header>
      <p class="lv-prompt-hint">
        {{ zh ? '模型实际收到的文本提示词。' : 'The text prompt sent to the model.' }}
      </p>
      <pre class="lv-final-prompt">{{ preview.scene_prompt }}</pre>
    </section>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { api } from '@/utils/api';
import { toast } from '@/utils/feedback';
import LongVideoShotExecutionForm from './LongVideoShotExecutionForm.vue';
import type { GroupMediaBoard, MediaGroupPreview } from '@/utils/omniRequestCompile';
import type { LongVideoCharacter, LongVideoProp, LongVideoScene, LongVideoShotState, MediaReviewResult } from '@/types';
import { identityFrontAssetId } from '@/utils/longVideoEpisode';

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
  /** Episode output WxH snapshot; the server normalizes it to the vendor tier. */
  outputSize?: string;
  characters?: LongVideoCharacter[];
  scenes?: LongVideoScene[];
  propsAssets?: LongVideoProp[];
  focusedShotId?: string;
}>();

const emit = defineEmits<{
  (e: 'accept-take', takeId: string): void;
  (e: 'reviewed'): void;
  (e: 'saved'): void;
}>();
const { locale } = useI18n();
const zh = computed(() => locale.value.startsWith('zh'));

const { t: $tt } = useI18n();

const editingShotId = ref('');

const guideInput = ref<HTMLInputElement | null>(null);
const guideAssetId = ref(props.preview?.guide_video_asset_ref ?? '');
const guideBusy = ref(false);
const guideError = ref('');
const previzBusy = ref(false);
const previzRenderBusy = ref(false);

async function renderPreviz() {
  if (!props.episodeId || !props.modelRef || !props.preview?.group_id || previzRenderBusy.value) return;
  previzRenderBusy.value = true;
  try {
    const [width, height] = (props.outputSize ?? '1280x720').split('x').map((v) => Number(v) || 0);
    const result = await api.production.renderPreviz(props.episodeId, {
      model_profile: props.modelRef,
      output_size: props.outputSize,
      group_id: props.preview.group_id,
      fps: 24,
      width: width || 1280,
      height: height || 720,
    });
    toast.success(zh ? `Blender 白模任务已启动：${result.job_id}` : `Blender previz job started: ${result.job_id}`);
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    previzRenderBusy.value = false;
  }
}

async function exportPreviz() {
  if (!props.episodeId || !props.modelRef || previzBusy.value) return;
  previzBusy.value = true;
  try {
    const [width, height] = (props.outputSize ?? '1280x720').split('x').map((v) => Number(v) || 0);
    const manifest = await api.production.exportPrevizManifest(props.episodeId, {
      model_profile: props.modelRef,
      output_size: props.outputSize,
      fps: 24,
      width: width || 1280,
      height: height || 720,
    });
    const blob = new Blob([JSON.stringify(manifest, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = `${props.preview?.group_id ?? 'shot'}-previz.json`;
    anchor.click();
    URL.revokeObjectURL(url);
    toast.success(zh ? '白模清单已导出，可交给 Blender 逐镜预演' : 'Previz manifest exported for Blender');
  } catch (error) {
    toast.error(error instanceof Error ? error.message : String(error));
  } finally {
    previzBusy.value = false;
  }
}
// A preview component is reused while the operator moves between groups. Never
// show the previous group's bound blockout on the newly selected group.
watch(
  () => [props.preview?.group_id, props.preview?.guide_video_asset_ref],
  () => {
    guideAssetId.value = props.preview?.guide_video_asset_ref ?? '';
    guideError.value = '';
  },
);

// onGuideSelected uploads the blockout as a Film asset, then binds it to this
// group as a motion/layout guide. The next compile includes it in the request.
async function onGuideSelected(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0];
  if (!file || !props.episodeId || !props.preview?.group_id) return;
  guideBusy.value = true;
  guideError.value = '';
  try {
    const uploaded = (await api.gen.uploadAsset(file)) as { id?: string; asset_id?: string };
    const assetId = uploaded.id ?? uploaded.asset_id;
    if (!assetId) throw new Error(zh.value ? '上传未返回资产 ID' : 'Upload returned no asset id');
    await api.production.bindGroupGuideVideo(props.episodeId, props.preview.group_id, assetId);
    guideAssetId.value = assetId;
    toast.success(zh ? '参考视频已绑定为本组引导' : 'Guide video bound to this group');
  } catch (e) {
    guideError.value = e instanceof Error ? e.message : String(e);
  } finally {
    guideBusy.value = false;
    if (guideInput.value) guideInput.value.value = '';
  }
}

function shotForSpec(index: number): LongVideoShotState | undefined {
  const shotId = props.preview?.shot_ids[index];
  return shotId ? props.shots?.find((shot) => shot.id === shotId) : undefined;
}

function shotFunctionLabel(value?: string): string {
  const zhLabels: Record<string, string> = {
    establishing: '建立', narrative: '叙事', dialogue: '对话', emotion: '情绪',
    action: '动作', insert: '插入', long_take: '长镜头',
  };
  const enLabels: Record<string, string> = {
    establishing: 'establishing', narrative: 'narrative', dialogue: 'dialogue', emotion: 'emotion',
    action: 'action', insert: 'insert', long_take: 'long take',
  };
  const key = value || 'narrative';
  return (zh.value ? zhLabels : enLabels)[key] || key;
}

function startEdit(shotId: string) {
  editingShotId.value = shotId;
}

function onShotSaved() {
  editingShotId.value = '';
  emit('saved');
}

watch(
  () => props.focusedShotId,
  async (shotId) => {
    // Focusing a shot scrolls and highlights it — it must never OPEN the
    // editor. Editing starts only from the explicit 编辑镜头 action, so entering
    // the page no longer drops the operator into a form.
    if (editingShotId.value && editingShotId.value !== shotId) {
      editingShotId.value = '';
    }
    if (!shotId) {
      return;
    }
    await nextTick();
    document.querySelector(`[data-shot-id="${CSS.escape(shotId)}"]`)?.scrollIntoView({ block: 'nearest' });
  },
  { immediate: true },
);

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

const controlLabel = computed(() => {
  const mode = props.preview?.control_mode;
  if (mode === 'extend_tail') return $tt('video.longVideoControlExtendTail');
  if (mode === 'continue_tail') return $tt('video.longVideoControlContinueTail');
  if (mode === 'keyframe') return $tt('video.longVideoControlKeyframe');
  if (mode === 'reference') return $tt('video.longVideoControlReference');
  const refs = props.preview?.references ?? [];
  const hasStart = refs.some((ref) => ref.role === 'start_frame');
  const hasEnd = refs.some((ref) => ref.role === 'end_frame');
  const hasSource = refs.some((ref) => ref.role === 'source_video');
  const hasPlain = refs.some((ref) => !['start_frame', 'end_frame', 'source_video'].includes(ref.role));
  const bits: string[] = [];
  if (hasStart) bits.push($tt('video.longVideoOmniControlStart'));
  if (hasEnd) bits.push($tt('video.longVideoOmniControlEnd'));
  if (hasSource) bits.push($tt('video.longVideoOmniControlSource'));
  if (hasPlain) bits.push($tt('video.longVideoOmniControlRefs'));
  return bits.length ? bits.join(' + ') : $tt('video.longVideoOmniControlNone');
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

const assetURL = (id: string) => `/api/assets/${encodeURIComponent(id)}/file`;
const previewURL = (id: string) => `/api/assets/${encodeURIComponent(id)}/preview`;
const thumbURL = (id: string) => `/api/assets/${encodeURIComponent(id)}/thumbnail`;

const groupShots = computed(() => {
  const ids = new Set(props.preview?.shot_ids ?? []);
  return (props.shots ?? []).filter((shot) => ids.has(shot.id));
});

type EntityRef = { key: string; name: string; sublabel?: string; assetId?: string; voice?: string; audioAssetId?: string };

const castRows = computed<EntityRef[]>(() => {
  const rows = new Map<string, EntityRef>();
  for (const shot of groupShots.value) {
    for (const look of shot.cast_looks ?? []) {
      const key = `${look.character_id}:${look.look_id}`;
      if (rows.has(key)) continue;
      const ch = (props.characters ?? []).find((item) => item.id === look.character_id);
      const lk = ch?.looks.find((item) => item.id === look.look_id);
      rows.set(key, {
        key,
        name: ch?.name || look.character_id,
        sublabel: lk?.label || look.look_id,
        assetId: lk?.wardrobe_ref_asset_id || identityFrontAssetId(ch),
        voice: ch?.voice_description || ch?.voice_manner || ch?.voice_preset_id,
        audioAssetId: ch?.voice_sample_asset_id,
      });
    }
  }
  return [...rows.values()];
});

const sceneRow = computed<EntityRef | null>(() => {
  const look = groupShots.value.find((shot) => shot.scene_look?.scene_id)?.scene_look;
  if (!look) return null;
  const scene = (props.scenes ?? []).find((item) => item.id === look.scene_id);
  const lk = scene?.looks.find((item) => item.id === look.look_id);
  return {
    key: `${look.scene_id}:${look.look_id}`,
    name: scene?.name || look.scene_id,
    sublabel: lk?.label,
    assetId: lk?.reference_asset_id,
  };
});

const propRows = computed<EntityRef[]>(() => {
  const ids = new Set(groupShots.value.flatMap((shot) => shot.prop_ids ?? []));
  return [...ids].map((id) => {
    const prop = (props.propsAssets ?? []).find((item) => item.id === id);
    return { key: id, name: prop?.name || id, sublabel: prop?.category, assetId: prop?.reference_asset_id };
  });
});

const imageRefIndex = computed(() => {
  const map = new Map<string, number>();
  let index = 0;
  for (const ref of props.preview?.references ?? []) {
    if (ref.kind !== 'image') continue;
    index += 1;
    if (!map.has(ref.asset_ref)) map.set(ref.asset_ref, index);
  }
  return map;
});

function refBadge(assetId?: string): string {
  const index = assetId ? imageRefIndex.value.get(assetId) : undefined;
  if (index) return `图${index}`;
  return zh.value ? '文字' : 'Text';
}

const copiedPrompt = ref(false);
const reviewing = ref(false);
const reviewResult = ref<MediaReviewResult | null>(null);
const reviewError = ref('');
const reviewNeedsHuman = computed(() => Boolean(reviewResult.value && !reviewResult.value.auto_accepted_take_id));

async function copyPrompt() {
  const text = props.preview?.scene_prompt ?? '';
  if (!text) return;
  try {
    await navigator.clipboard.writeText(text);
    copiedPrompt.value = true;
    setTimeout(() => { copiedPrompt.value = false; }, 1500);
  } catch {
    copiedPrompt.value = false;
  }
}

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
      output_size: props.outputSize || '',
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
.lv-shot-group-preview {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 0;
}

.lv-shot-group-preview__semantic-note { margin: 6px 0 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.5; }
.lv-shot-function { margin-left: 6px; padding: 1px 6px; border-radius: 999px; background: var(--dq-fill-secondary); color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); font-style: normal; font-weight: 500; }
.lv-shot-spec-card.is-focused { outline: 1px solid var(--dq-primary); outline-offset: 2px; }
.lv-shot-group-preview__continuation { display: flex; gap: 10px; align-items: center; }
.lv-shot-group-preview__continuation img,
.lv-shot-group-preview__continuation video { width: 160px; max-height: 110px; border-radius: 8px; object-fit: cover; background: #000; }
.lv-shot-group-preview__continuation p { margin: 0; color: var(--dq-label-secondary); font-size: var(--film-text-xs); line-height: 1.5; }
.lv-shot-group-preview__server-mode { color: var(--dq-label-tertiary); opacity: .8; }
.lv-shot-group-preview__head {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.lv-shot-group-preview__group {
  font-size: var(--dq-font-size-body);
  font-weight: 600;
  color: var(--dq-label-primary);
}

.lv-shot-group-preview__meta {
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
}

.lv-shot-group-preview__head-main { display: flex; align-items: baseline; gap: 10px; min-width: 0; }
.lv-shot-group-preview__hints { font-size: var(--film-text-xs); color: var(--dq-label-tertiary); }
.lv-shot-group-preview__hints summary { cursor: pointer; }
.lv-shot-group-preview__hints p { margin: 6px 0 0; line-height: 1.6; }
.lv-shot-group-preview__section { display: grid; gap: 10px; padding-top: 14px; border-top: 1px solid var(--dq-border); }
.lv-shot-group-preview__section-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.lv-shot-group-preview__section-head h4 { margin: 0; font-size: var(--film-text-sm); }
.lv-shot-group-preview__section-head span { color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.lv-ref-entities { display: grid; grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); gap: 8px; }
.lv-shot-group-preview__file { display: none; }
.lv-ref-entity { display: flex; gap: 8px; align-items: center; padding: 8px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); min-width: 0; }
.lv-ref-lock { margin-left: auto; align-self: flex-start; flex: 0 0 auto; padding: 1px 6px; border-radius: 999px; background: var(--dq-fill-secondary); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); white-space: nowrap; }
.lv-ref-lock.is-text { color: var(--dq-label-tertiary); }
.lv-ref-thumb { width: 44px; height: 44px; flex: 0 0 44px; border-radius: var(--film-radius-xs); overflow: hidden; background: var(--dq-fill-secondary); display: grid; place-items: center; color: var(--dq-label-tertiary); font-size: 10px; }
.lv-ref-thumb img, .lv-ref-thumb video { width: 100%; height: 100%; object-fit: cover; display: block; }
.lv-ref-copy { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.lv-ref-copy strong { font-size: var(--film-text-xs); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lv-ref-copy span, .lv-ref-copy em { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); font-style: normal; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lv-ref-assets { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 8px; }
.lv-ref-asset { display: grid; gap: 5px; padding: 8px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); min-width: 0; }
.lv-ref-asset .lv-ref-thumb { width: 100%; height: auto; aspect-ratio: 3 / 4; flex: none; }
.lv-ref-asset .lv-ref-thumb img { object-fit: contain; background: var(--dq-fill-secondary); }
.lv-ref-role { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); font-weight: 600; }
.lv-ref-asset strong { font-size: var(--film-text-xs); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lv-ref-asset--audio audio { width: 100%; height: 30px; }
.lv-prompt-hint { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.5; }
.lv-final-prompt { margin: 0; padding: 14px 16px; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--panel); font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); font-size: var(--film-text-xs); line-height: 1.65; white-space: pre-wrap; word-break: break-word; max-height: 420px; overflow: auto; }
.lv-shot-specs { display: grid; gap: 8px; }
.lv-shot-spec-card { padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); }
.lv-shot-spec-card header { display: flex; justify-content: space-between; gap: 12px; align-items: baseline; margin-bottom: 6px; }
.lv-shot-spec-card header span { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-shot-spec-card p { margin: 4px 0; font-size: var(--film-text-xs); line-height: 1.6; }
.lv-shot-dialogue strong { color: var(--dq-label-secondary); }
.lv-shot-group-preview__chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.lv-shot-group-preview__chip {
  padding: 2px 8px;
  border-radius: var(--film-radius-pill);
  border: 0.5px solid var(--line);
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-secondary);
}

.lv-shot-group-preview__chip--audio {
  border-color: color-mix(in srgb, var(--dq-green, var(--dq-success)) 45%, transparent);
  color: var(--dq-green, var(--dq-success));
}

.lv-shot-group-preview__label {
  margin: 0;
  font-size: var(--dq-font-size-caption);
  font-weight: 600;
  color: var(--dq-label-secondary);
}

.lv-shot-group-preview__refs {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.lv-shot-group-preview__ref {
  padding: 2px 7px;
  border-radius: var(--film-radius-xs);
  background: var(--dq-fill-secondary);
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-secondary);
}

.lv-shot-group-preview__prompt {
  margin: 0;
  padding: 10px 12px;
  border-radius: var(--film-radius-sm);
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

.lv-shot-group-preview__note,
.lv-shot-group-preview__empty,
.lv-shot-group-preview__error {
  margin: 0;
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
}

.lv-shot-group-preview__empty {
  padding: 24px 14px;
  text-align: center;
}
.lv-shot-ir__acceptance { margin: 4px 0; padding-left: 18px; font-size: var(--film-text-xs); line-height: 1.6; color: var(--dq-label-secondary); }
.lv-take-browser { display: grid; gap: 12px; margin-top: 18px; padding-top: 16px; border-top: 1px solid var(--dq-border); }
.lv-take-browser__head, .lv-take-card__meta { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.lv-take-browser__head span { color: var(--dq-label-secondary); }
.lv-take-card { display: grid; gap: 8px; padding: 10px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-sm); }
.lv-take-card.is-selected { border-color: var(--dq-primary); }
.lv-take-card video { display: block; width: 100%; max-height: 220px; background: #000; border-radius: var(--film-radius-xs); }
.lv-take-card__meta { color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-take-card button { justify-self: end; }
.lv-take-card__qa { font-size: var(--film-text-xs); color: var(--dq-label-secondary); }
.lv-take-card__qa p { margin: 5px 0; }
.lv-take-card__qa p[data-status='failed'] { color: var(--dq-danger); }
.lv-take-card__qa-flags { display: flex; gap: 6px; }
.lv-take-card__qa-flags span { padding: 1px 7px; border-radius: var(--film-radius-pill); border: 0.5px solid var(--line); font-size: var(--film-text-2xs); }
.lv-take-card__qa-flags .is-human { color: var(--dq-warning, var(--dq-warning)); border-color: color-mix(in srgb, var(--dq-warning, var(--dq-warning)) 45%, transparent); }
.lv-take-card__qa-flags .is-auto { color: var(--dq-green, var(--dq-success)); border-color: color-mix(in srgb, var(--dq-green, var(--dq-success)) 45%, transparent); }
.lv-shot-group-preview__animatic video { display: block; width: 100%; max-height: 260px; background: #000; border-radius: var(--film-radius-sm); }
.lv-review-result { display: grid; gap: 6px; padding: 10px 12px; border: 1px solid color-mix(in srgb, var(--dq-green, var(--dq-success)) 40%, transparent); border-radius: var(--film-radius-sm); font-size: var(--film-text-xs); }
.lv-review-result.is-human { border-color: color-mix(in srgb, var(--dq-warning, var(--dq-warning)) 45%, transparent); }
.lv-review-result__meta { display: flex; flex-wrap: wrap; gap: 10px; color: var(--dq-label-secondary); }
.lv-review-result__finding { margin: 0; line-height: 1.55; }
.lv-review-result__finding[data-severity='blocker'] strong { color: var(--dq-danger); }
.lv-review-result__finding[data-severity='major'] strong { color: var(--dq-warning, var(--dq-warning)); }
.lv-ref-entity--frames { grid-column: 1 / -1; align-items: flex-start; }
.lv-ref-frames { display: flex; gap: 4px; flex: 0 0 auto; }
.lv-ref-frames img { width: 80px; height: 45px; object-fit: cover; border-radius: var(--film-radius-xs); background: var(--dq-fill-secondary); }
</style>
