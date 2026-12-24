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
        </div>
        <div class="lv-shot-group-preview__chips">
          <span
            class="lv-shot-group-preview__chip"
            :title="zh
              ? '一个生成组是一个或几个相邻镜头；延续尾帧会使用上一组最后一帧，尾段延展会截取上一组最后 2 秒视频。'
              : 'One generation group is one or a few adjacent shots; continue-tail uses the previous group final frame, and extend-tail uses its final 2 seconds.'"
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
            ? '组内镜头按时间顺序硬切，一次生成。参考图负责身份与外观，白模视频负责运动、站位与节奏；空间等级 L2 仍是引导而非硬保证。'
            : 'Shots in a group are cut in order and generated together. Images govern identity and appearance; guide videos govern motion, blocking and pacing. L2 remains guidance, not a guarantee.' }}
        </p>
      </details>

      <section class="lv-shot-group-preview__section">
        <header class="lv-shot-group-preview__section-head">
          <h4>{{ zh ? '静帧' : 'Still' }}</h4>
          <span>{{ stillState }}</span>
        </header>
        <div class="lv-shot-group-preview__still">
          <img v-if="preview.still_asset_ref" :src="thumbURL(preview.still_asset_ref)" :alt="zh ? '本镜静帧' : 'Shot still'" />
          <div class="lv-shot-group-preview__still-actions">
            <DqButton size="sm" :type="preview.still_asset_ref ? 'default' : 'primary'" :loading="stillBusy" @click="$emit('generate-still', preview.group_id)">
              {{ preview.still_asset_ref ? (zh ? '重新生成静帧' : 'Regenerate still') : (zh ? '生成静帧' : 'Generate still') }}
            </DqButton>
            <DqButton
              v-if="preview.still_asset_ref"
              size="sm"
              :type="preview.still_approved ? 'default' : 'primary'"
              :disabled="stillBusy"
              @click="$emit('approve-still', preview.group_id, !preview.still_approved)"
            >
              {{ preview.still_approved ? (zh ? '撤销通过' : 'Undo approval') : (zh ? '通过静帧' : 'Approve still') }}
            </DqButton>
          </div>
        </div>
      </section>

      <section class="lv-shot-group-preview__section">
        <header class="lv-shot-group-preview__section-head">
          <h4>{{ zh ? '白模参考' : 'Blockout reference' }}</h4>
          <span>{{ guideSummary }}</span>
        </header>
        <p v-if="tierHint" class="lv-guide-tier">{{ tierHint }}</p>
        <input ref="guideInput" type="file" accept="video/*" class="lv-shot-group-preview__file" @change="onGuideSelected" />
        <div class="lv-ref-entities">
          <article class="lv-ref-entity lv-ref-entity--guide">
            <div class="lv-ref-thumb">
              <video v-if="guideAssetId" :src="assetURL(guideAssetId)" muted playsinline preload="metadata"></video>
              <span v-else>{{ zh ? '白模' : '3D' }}</span>
            </div>
            <div class="lv-ref-copy">
              <strong>{{ zh ? '白模参考' : 'Blockout' }}</strong>
              <span>{{ guideAssetId ? (zh ? '运动 / 站位 / 节奏引导' : 'Motion / blocking / pacing guide') : guideStills.length ? (zh ? '机位 / 左右 / 朝向引导' : 'Camera / left-right / facing guide') : (zh ? '生成白模，或上传已有视频' : 'Render a blockout, or upload an existing clip') }}</span>
            </div>
            <DqButton size="sm" type="text" :loading="guideBusy" @click="onGeneratePreviz">
              {{ renderStatus?.group === preview.group_id ? renderStatus.label : (zh ? '生成白模' : 'Render blockout') }}
            </DqButton>
            <DqButton size="sm" type="text" :loading="guideBusy" @click="guideInput?.click()">
              {{ guideAssetId ? (zh ? '更换' : 'Replace') : (zh ? '绑定' : 'Bind') }}
            </DqButton>
            <DqButton v-if="guideAssetId || guideStills.length" size="sm" type="text" :loading="guideBusy" @click="onGuideRemove">
              {{ zh ? '删除' : 'Remove' }}
            </DqButton>
          </article>
          <div v-if="guideAssetId" class="lv-guide-preview">
            <video :src="previewURL(guideAssetId)" controls playsinline preload="metadata"></video>
          </div>
          <div v-if="guideStills.length" class="lv-guide-stills">
            <figure v-for="still in guideStills" :key="still.asset_ref">
              <img :src="previewURL(still.asset_ref)" :alt="stillCaption(still.shots)" loading="lazy" />
              <figcaption>{{ stillCaption(still.shots) }}</figcaption>
            </figure>
          </div>
        </div>
        <p v-if="guideStale" class="lv-shot-group-preview__error">
          {{ zh ? '这条白模来自上一版剪辑，与当前镜头组不一致，请重新渲染并更换绑定。' : 'This blockout was rendered from an earlier cut. Re-render and replace it before using it as a guide.' }}
        </p>
        <p v-if="guideError" class="lv-shot-group-preview__error">{{ guideError }}</p>
        <ul v-if="(guideAssetId || guideStills.length) && preview.guide_video_warnings?.length" class="lv-guide-warnings">
          <li v-for="warning in preview.guide_video_warnings" :key="warning">{{ warning }}</li>
        </ul>
      </section>

      <section class="lv-shot-group-preview__section">
        <header class="lv-shot-group-preview__section-head">
          <h4>{{ zh ? '组引用' : 'Group references' }}</h4>
          <span>{{ castRows.length }} {{ zh ? '角色' : 'cast' }} · {{ sceneRow ? 1 : 0 }} {{ zh ? '场景' : 'scene' }} · {{ propRows.length }} {{ zh ? '道具' : 'props' }}</span>
        </header>
        <div class="lv-ref-entities">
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
      </section>

      <section class="lv-shot-group-preview__section">
        <header class="lv-shot-group-preview__section-head">
          <h4>{{ zh ? '镜头产物' : 'Shot artifacts' }}</h4>
          <span>{{ artifactShots.length }} {{ zh ? '个镜头' : 'shots' }}</span>
        </header>
        <div class="lv-shot-specs">
          <article
            v-for="(shot, index) in artifactShots"
            :key="shotIdOf(shot, index)"
            class="lv-shot-spec-card"
            :class="{ 'is-focused': shotIdOf(shot, index) === focusedShotId }"
            :data-shot-id="shotIdOf(shot, index) || undefined"
          >
            <header>
              <strong>
                {{ shotIdOf(shot, index) }}
                <em class="lv-shot-function">{{ shotFunctionLabel(String(shot.shot_function || '')) }}</em>
              </strong>
              <span>{{ shotMeta(shot, index) }}</span>
              <DqButton v-if="shotForSpec(index)" size="sm" type="text" @click="startEdit(shotForSpec(index)!.id)">
                {{ zh ? '编辑镜头' : 'Edit shot' }}
              </DqButton>
            </header>
            <LongVideoShotSummary :shot="shot" :names="characterNames" />
            <details class="lv-shot-preview__raw">
              <summary>{{ zh ? '原始字段' : 'Raw fields' }}</summary>
              <LongVideoArtifactFields
                :title="zh ? '镜头文件' : 'Shot file'"
                :path="shotPath(shot, index)"
                :value="shot"
                :keys="shotFieldKeys"
              />
            </details>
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
        <p v-for="check in take.checks ?? []" :key="check" class="lv-shot-group-preview__error">{{ check }}</p>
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
      <div class="lv-prompt-nav">
        <div class="lv-prompt-tabs" role="tablist" :aria-label="zh ? '提示词类型' : 'Prompt type'">
        <button
          id="lv-prompt-tab-video"
          type="button"
          role="tab"
          class="lv-prompt-tab"
          :class="{ 'is-active': activePromptTab === 'video' }"
          :aria-selected="activePromptTab === 'video'"
          aria-controls="lv-final-prompt"
          @click="selectPromptTab('video')"
        >{{ zh ? '视频生成提示词' : 'Video generation prompt' }}</button>
        <button
          id="lv-prompt-tab-previz"
          type="button"
          role="tab"
          class="lv-prompt-tab"
          :class="{ 'is-active': activePromptTab === 'previz' }"
          :aria-selected="activePromptTab === 'previz'"
          aria-controls="lv-final-prompt"
          @click="selectPromptTab('previz')"
        >{{ zh ? '白模预演提示词' : 'White-model previz prompt' }}</button>
        </div>
        <DqButton
          class="lv-prompt-copy"
          size="sm"
          type="text"
          :disabled="!activePromptText"
          @click="copyPrompt"
        >{{ copiedPrompt ? (zh ? '已复制' : 'Copied') : (zh ? '复制' : 'Copy') }}</DqButton>
      </div>
      <p class="lv-prompt-hint">
        {{ activePromptTab === 'video'
          ? (zh ? '视频模型实际收到的文本提示词。' : 'The text prompt sent to the video model.')
          : (zh
            ? '复制给外部 3D 工具使用。页面上的「生成白模」直接按空间数据渲染。'
            : 'For an external 3D tool. Render blockout works from the spatial data directly.') }}
      </p>
      <p v-if="activePromptTab === 'previz' && preview.previz_error" class="lv-shot-group-preview__error">{{ preview.previz_error }}</p>
      <pre
        v-if="activePromptText"
        id="lv-final-prompt"
        class="lv-final-prompt"
        role="tabpanel"
        :aria-labelledby="activePromptTab === 'previz' ? 'lv-prompt-tab-previz' : 'lv-prompt-tab-video'"
      >{{ activePromptText }}</pre>
    </section>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { api } from '@/utils/api';
import { confirm, toast } from '@/utils/feedback';
import LongVideoShotExecutionForm from './LongVideoShotExecutionForm.vue';
import LongVideoShotSummary from './LongVideoShotSummary.vue';
import LongVideoArtifactFields from './LongVideoArtifactFields.vue';
import type { GroupMediaBoard, MediaGroupPreview } from '@/utils/omniRequestCompile';
import type { LongVideoCharacter, LongVideoProp, LongVideoScene, LongVideoShotState, MediaReviewResult, ScriptShotListItem } from '@/types';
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
  /** Scene id to location binding from the scene breakdown. */
  sceneBindings?: Record<string, { locationId: string; lookId?: string }>;
  propsAssets?: LongVideoProp[];
  focusedShotId?: string;
  stillBusy?: boolean;
}>();

const emit = defineEmits<{
  (e: 'accept-take', takeId: string): void;
  (e: 'reviewed'): void;
  (e: 'saved'): void;
  (e: 'generate-still', groupId: string): void;
  (e: 'approve-still', groupId: string, approved: boolean): void;
}>();
const { locale } = useI18n();
const zh = computed(() => locale.value.startsWith('zh'));

const { t: $tt } = useI18n();

const editingShotId = ref('');

const stillState = computed(() => {
  const preview = props.preview;
  if (!preview) return '';
  const parts = [
    !preview.still_asset_ref
      ? (zh.value ? '未生成' : 'None')
      : preview.still_approved
        ? (zh.value ? '已通过' : 'Approved')
        : (zh.value ? '待审' : 'Needs review'),
  ];
  if (preview.still_stale) parts.push(zh.value ? '描述已变' : 'Out of date');
  if (preview.attempts != null && preview.max_attempts != null) {
    parts.push(zh.value
      ? `视频已提交 ${preview.attempts}/${preview.max_attempts} 次`
      : `${preview.attempts}/${preview.max_attempts} video attempts`);
  }
  return parts.join(' · ');
});

const guideInput = ref<HTMLInputElement | null>(null);
const guideAssetId = ref(props.preview?.guide_video_asset_ref ?? '');
const guideBusy = ref(false);
const guideError = ref('');
const renderStatus = ref<{ group: string; label: string } | null>(null);
// The server flags a clip rendered from another cut; bind/unbind stays manual.
const guideStale = computed(() => props.preview?.guide_video_stale === true);
const guideStills = computed(() => props.preview?.guide_stills ?? []);
const guideSummary = computed(() => {
  if (guideAssetId.value) return zh.value ? '已绑定视频' : 'Clip bound';
  const count = guideStills.value.length;
  if (count) return zh.value ? `${count} 张静帧` : `${count} still${count > 1 ? 's' : ''}`;
  return zh.value ? '未绑定' : 'Not bound';
});
const tierHint = computed(() => {
  switch (props.preview?.previz_tier) {
    case 'video':
      return zh.value ? '本组有走位或运镜，生成白模视频。' : 'Someone or the camera moves, so this renders a clip.';
    case 'still':
      return zh.value ? '本组多人、固定机位，每个机位生成一张静帧。' : 'Several people in a fixed frame, so this renders one still per setup.';
    case 'none':
      return zh.value ? '本组单人固定镜头，一般不需要白模。' : 'One person in a fixed frame rarely needs a blockout.';
    default:
      return '';
  }
});
const stillCaption = (shots: number[]) =>
  zh.value ? `镜头 ${shots.join('、')}` : `Shot ${shots.join(', ')}`;
const activePromptTab = ref<'video' | 'previz'>('video');
const activePromptText = computed(() =>
  (activePromptTab.value === 'previz' ? props.preview?.previz_prompt : props.preview?.scene_prompt) ?? '',
);

function selectPromptTab(tab: 'video' | 'previz') {
  activePromptTab.value = tab;
  copiedPrompt.value = false;
}

// A preview component is reused while the operator moves between groups. Never
// show the previous group's bound blockout on the newly selected group.
watch(
  () => [props.preview?.group_id, props.preview?.guide_video_asset_ref, props.modelRef, props.outputSize],
  () => {
    guideAssetId.value = props.preview?.guide_video_asset_ref ?? '';
    guideError.value = '';
    activePromptTab.value = 'video';
    copiedPrompt.value = false;
  },
);

async function onGeneratePreviz() {
  if (!props.episodeId || !props.preview?.group_id) return;
  const groupID = props.preview.group_id;
  guideBusy.value = true;
  guideError.value = '';
  try {
    const started = await api.production.runGroupPreviz(props.episodeId, groupID, props.outputSize || '');
    if (!started.job_id) throw new Error(zh.value ? '白模任务没有返回 job_id' : 'Previz job returned no job_id');
    const deadline = Date.now() + 21 * 60 * 1000;
    for (;;) {
      const job = await api.jobs.get(started.job_id);
      if (job.status === 'completed') break;
      renderStatus.value = {
        group: groupID,
        label: job.phase === 'queued'
          ? (zh.value ? '排队中' : 'Queued')
          : `${zh.value ? '渲染中' : 'Rendering'} ${Math.round((job.progress ?? 0) * 100)}%`,
      };
      if (job.status === 'failed' || job.status === 'cancelled') {
        throw new Error(job.error || (zh.value ? '白模生成失败' : 'Blockout render failed'));
      }
      if (Date.now() > deadline) throw new Error(zh.value ? '白模生成超时' : 'Blockout render timed out');
      await new Promise((resolve) => setTimeout(resolve, 1500));
    }
    emit('saved');
    toast.success(zh.value ? '白模已生成并绑定' : 'Blockout rendered and bound');
  } catch (e) {
    const message = e instanceof Error ? e.message : String(e);
    guideError.value = props.preview?.group_id === groupID ? message : `${groupID}: ${message}`;
  } finally {
    guideBusy.value = false;
    renderStatus.value = null;
  }
}

// onGuideSelected uploads the blockout as a Film asset, then binds it to this
// group as a motion/layout guide. The next compile includes it in the request.
async function onGuideSelected(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0];
  if (!file || !props.episodeId || !props.preview?.group_id) return;
  guideBusy.value = true;
  guideError.value = '';
  try {
    const groupID = props.preview.group_id;
    const handoff = await api.production.previzHandoff(props.episodeId, {
      model_profile: props.modelRef || undefined,
      output_size: props.outputSize || undefined,
    });
    if (!handoff.groups.some((group) => group.group_id === groupID)) {
      const reason = handoff.skipped?.find((group) => group.group_id === groupID)?.error;
      throw new Error(reason || (zh.value ? '交接包中找不到当前镜头组' : 'The current shot group is missing from the handoff'));
    }
    const uploaded = (await api.gen.uploadAsset(file, {
      previz_world_id: handoff.world?.world_id ?? '',
      previz_cut_count: props.preview.shot_ids.length,
      shot_group_id: groupID,
    })) as { id?: string; asset_id?: string };
    const assetId = uploaded.id ?? uploaded.asset_id;
    if (!assetId) throw new Error(zh.value ? '上传未返回资产 ID' : 'Upload returned no asset id');
    await api.production.bindGroupGuideVideo(props.episodeId, groupID, assetId);
    guideAssetId.value = assetId;
    toast.success(zh.value ? '参考视频已绑定为本组引导' : 'Guide video bound to this group');
  } catch (e) {
    guideError.value = e instanceof Error ? e.message : String(e);
  } finally {
    guideBusy.value = false;
    if (guideInput.value) guideInput.value.value = '';
  }
}

// Unbind only the reference: the uploaded clip stays in the Film gallery, and
// the next compile drops it from the locked manifest.
async function onGuideRemove() {
  if (!props.episodeId || !props.preview?.group_id) return;
  if (!guideAssetId.value && !guideStills.value.length) return;
  try {
    // dq confirm rejects with 'cancel' when the operator dismisses the dialog.
    await confirm(
      zh.value
        ? '删除本组绑定的白模参考？删除后需要重新编译才能提交生成，资产库中的文件会保留。'
        : 'Remove the blockout bound to this group? The group must be recompiled before submit. The assets stay in the gallery.',
      zh.value ? '删除白模参考' : 'Remove blockout reference',
      { type: 'warning' },
    );
  } catch {
    return;
  }
  guideBusy.value = true;
  guideError.value = '';
  try {
    await api.production.unbindGroupGuideVideo(props.episodeId, props.preview.group_id);
    guideAssetId.value = '';
    toast.success(zh.value ? '已删除白模参考绑定' : 'Blockout reference unbound');
    emit('saved');
  } catch (e) {
    guideError.value = e instanceof Error ? e.message : String(e);
  } finally {
    guideBusy.value = false;
  }
}

const characterNames = computed(() => new Map((props.characters ?? []).map((row) => [row.id, row.name])));

const shotFieldKeys = [
  'shot_id',
  'scene_id',
  'source_beat_ids',
  'shot_size',
  'shot_function',
  'duration_sec',
  'spatial_intent',
  'transition_in',
  'control_mode',
  'source_start_line',
  'source_end_line',
  'excerpt',
  'dialogue_lines',
  'cast_bindings',
  'prop_ids',
  'start_visual',
  'end_visual',
  'video_prompt',
  'audio_prompt',
  'negative_prompt',
  'spatial',
  'input_manifest_hash',
  'review_status',
];

const artifactShots = computed(() => {
  if (props.preview?.shots?.length) return props.preview.shots;
  return (props.preview?.shot_ids ?? []).map((shotId) => {
    const shot = props.shots?.find((row) => row.id === shotId);
    return {
      shot_id: shotId,
      scene_id: shot?.scene_id,
      source_beat_ids: shot?.source_beat_ids,
      shot_size: shot?.shot_size,
      shot_function: shot?.shot_function,
      duration_sec: shot?.duration_sec,
      spatial_intent: shot?.spatial_intent,
      transition_in: shot?.transition_in,
      control_mode: shot?.control_mode,
      source_start_line: shot?.source_start_line,
      source_end_line: shot?.source_end_line,
      excerpt: shot?.excerpt,
      dialogue_lines: shot?.dialogue_lines,
      cast_bindings: shot?.cast_bindings,
      prop_ids: shot?.prop_ids,
      start_visual: shot?.start_visual,
      end_visual: shot?.end_visual,
      video_prompt: shot?.video_prompt,
      audio_prompt: shot?.audio_prompt,
      negative_prompt: shot?.negative_prompt,
      spatial: shot?.spatial,
      input_manifest_hash: shot?.input_manifest_hash,
      review_status: shot?.review_status,
    } as ScriptShotListItem;
  });
});

function shotIdOf(shot: ScriptShotListItem, index: number): string {
  return shot.shot_id || props.preview?.shot_ids[index] || '';
}

function shotPath(shot: ScriptShotListItem, index: number): string {
  const id = shotIdOf(shot, index);
  if (shot.artifact_path) return shot.artifact_path;
  const sceneId = shot.scene_id;
  const beatId = shot.source_beat_ids?.[0];
  if (id && sceneId && beatId) {
    return `artifacts/scenes/${sceneId}/beats/${beatId}/shots/${id}/shot.json`;
  }
  return '';
}

function shotMeta(shot: ScriptShotListItem, index: number): string {
  const spec = props.preview?.shot_specs?.[index];
  const duration = shot.duration_sec ?? (spec ? spec.end_sec - spec.start_sec : 0);
  return `${Number(duration || 0).toFixed(1)}s · ${shot.shot_size || spec?.framing || '—'} · ${shot.control_mode || 'reference'}`;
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
  artifactShots.value.reduce((n, shot) => n + (shot.dialogue_lines?.length ?? 0), 0),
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

type EntityRef = { key: string; name: string; sublabel?: string; assetId?: string; voice?: string; audioAssetId?: string };

const castRows = computed<EntityRef[]>(() => {
  const rows = new Map<string, EntityRef>();
  for (const shot of artifactShots.value) {
    for (const look of shot.cast_bindings ?? []) {
      const lookId = look.look_id || '';
      const key = `${look.character_id}:${lookId}`;
      if (rows.has(key)) continue;
      const ch = (props.characters ?? []).find((item) => item.id === look.character_id);
      const lk = ch?.looks.find((item) => item.id === lookId);
      rows.set(key, {
        key,
        name: ch?.name || look.character_id,
        sublabel: lk?.label || lookId,
        assetId: lk?.wardrobe_ref_asset_id || identityFrontAssetId(ch),
        voice: ch?.voice_description || ch?.voice_manner || ch?.voice_preset_id,
        audioAssetId: ch?.voice_sample_asset_id,
      });
    }
  }
  return [...rows.values()];
});

const sceneRow = computed<EntityRef | null>(() => {
  const binding = props.sceneBindings?.[props.preview?.scene_id ?? ''];
  const locationId = binding?.locationId;
  if (!locationId) return null;
  const scene = (props.scenes ?? []).find((item) => item.id === locationId);
  const lk = scene?.looks.find((item) => item.id === binding?.lookId) ?? scene?.looks[0];
  return {
    key: `${locationId}:${lk?.id || ''}`,
    name: scene?.name || locationId,
    sublabel: lk?.label,
    assetId: lk?.reference_asset_id,
  };
});

const propRows = computed<EntityRef[]>(() => {
  const sceneId = props.preview?.scene_id ?? '';
  const ids = new Set<string>();
  for (const shot of artifactShots.value) {
    for (const id of shot.prop_ids ?? []) ids.add(id);
  }
  for (const prop of props.propsAssets ?? []) {
    if (sceneId && prop.scene_ids?.includes(sceneId)) ids.add(prop.id);
  }
  return [...ids].map((id) => {
    const prop = (props.propsAssets ?? []).find((item) => item.id === id);
    return { key: id, name: prop?.name || id, sublabel: prop?.category, assetId: prop?.reference_asset_id };
  });
});

const imageRefAlias = computed(() => {
  const map = new Map<string, string>();
  let index = 0;
  for (const ref of props.preview?.references ?? []) {
    if (ref.kind !== 'image') continue;
    index += 1;
    if (!map.has(ref.asset_ref)) map.set(ref.asset_ref, ref.prompt_alias || `图${index}`);
  }
  return map;
});

function refBadge(assetId?: string): string {
  const alias = assetId ? imageRefAlias.value.get(assetId) : undefined;
  if (alias) return alias;
  return zh.value ? '文字' : 'Text';
}

const copiedPrompt = ref(false);
const reviewing = ref(false);
const reviewResult = ref<MediaReviewResult | null>(null);
const reviewError = ref('');
const reviewNeedsHuman = computed(() => Boolean(reviewResult.value && !reviewResult.value.auto_accepted_take_id));

async function copyPrompt() {
  const text = activePromptText.value;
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
.lv-guide-preview { grid-column: 1 / -1; }
.lv-guide-tier { margin: 0; font-size: var(--film-text-xs); color: var(--dq-label-secondary); }
.lv-guide-stills { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 8px; }
.lv-guide-stills figure { margin: 0; }
.lv-guide-stills img { display: block; height: 220px; border-radius: var(--film-radius-md); }
.lv-guide-stills figcaption { font-size: var(--film-text-2xs); color: var(--dq-label-secondary); }
.lv-guide-warnings { margin: 0; padding-left: 18px; font-size: var(--film-text-xs); line-height: 1.6; color: var(--dq-warning); }
/* The blockout card is a full-width row of its own section: title/subtitle stay
   readable instead of being squeezed out by the thumbnail and action buttons. */
.lv-ref-entity--guide { grid-column: 1 / -1; }
.lv-ref-entity--guide .lv-ref-copy { flex: 1 1 auto; }
.lv-guide-preview video { display: block; width: 100%; max-height: 280px; border-radius: var(--film-radius-md); background: #000; }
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
.lv-prompt-nav { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.lv-prompt-tabs { display: inline-flex; gap: 2px; padding: 3px; border-radius: var(--film-radius-md); background: var(--dq-fill-muted-surface); }
.lv-prompt-tab { padding: 6px 12px; border: 0; border-radius: var(--film-radius-sm); background: transparent; color: var(--dq-label-secondary); font-size: var(--film-text-xs); font-weight: 500; cursor: pointer; }
.lv-prompt-tab:hover { background: var(--dq-fill-control-hover); }
.lv-prompt-tab.is-active { background: var(--dq-bg-elevated); color: var(--dq-accent); box-shadow: var(--dq-shadow-sm); font-weight: 600; }
.lv-prompt-tab:focus-visible { outline: 2px solid color-mix(in srgb, var(--dq-accent) 55%, transparent); outline-offset: 2px; }
.lv-prompt-copy { flex: 0 0 auto; }
.lv-prompt-hint { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.5; }
.lv-final-prompt { margin: 0; padding: 14px 16px; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--panel); font-family: var(--dq-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace); font-size: var(--film-text-xs); line-height: 1.65; white-space: pre-wrap; word-break: break-word; max-height: 420px; overflow: auto; }
.lv-shot-specs { display: grid; gap: 8px; }
.lv-shot-spec-card { display: grid; gap: 10px; padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); }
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
.lv-shot-group-preview__still { display: flex; align-items: flex-start; gap: 10px; }
.lv-shot-group-preview__still img { max-width: 120px; max-height: 213px; object-fit: contain; border-radius: var(--film-radius-sm); }
.lv-shot-group-preview__still-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.lv-shot-group-preview__animatic video { display: block; width: 100%; max-height: 260px; background: #000; border-radius: var(--film-radius-sm); }
.lv-review-result { display: grid; gap: 6px; padding: 10px 12px; border: 1px solid color-mix(in srgb, var(--dq-green, var(--dq-success)) 40%, transparent); border-radius: var(--film-radius-sm); font-size: var(--film-text-xs); }
.lv-review-result.is-human { border-color: color-mix(in srgb, var(--dq-warning, var(--dq-warning)) 45%, transparent); }
.lv-review-result__meta { display: flex; flex-wrap: wrap; gap: 10px; color: var(--dq-label-secondary); }
.lv-review-result__finding { margin: 0; line-height: 1.55; }
.lv-review-result__finding[data-severity='blocker'] strong { color: var(--dq-danger); }
.lv-review-result__finding[data-severity='major'] strong { color: var(--dq-warning, var(--dq-warning)); }
</style>
