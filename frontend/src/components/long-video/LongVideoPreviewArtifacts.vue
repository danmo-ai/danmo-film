<template>
  <section class="lv-artifact-preview">
    <header class="lv-artifact-preview__head">
      <div>
        <span class="lv-artifact-preview__eyebrow">{{ zh ? '分镜预演' : 'Storyboard preview' }}</span>
        <h3>{{ zh ? '分镜图、Animatic 与执行 IR' : 'Storyboard, Animatic and execution IR' }}</h3>
      </div>
      <DqButton size="sm" :loading="generating" :disabled="!shot" @click="$emit('generate-preview')">
        {{ zh ? '生成低成本分镜图' : 'Generate preview frame' }}
      </DqButton>
    </header>

    <div v-if="shot" class="lv-artifact-preview__grid">
      <section class="lv-artifact-preview__card">
        <header class="lv-artifact-preview__card-head">
          <h4>{{ zh ? '预演帧' : 'Preview frame' }}</h4>
          <span class="lv-artifact-preview__badge">{{ zh ? '默认不作为视频首帧' : 'Not a video condition by default' }}</span>
        </header>
        <div class="lv-artifact-preview__frame">
          <img v-if="shot.preview_frame_asset_id" :src="assetURL(shot.preview_frame_asset_id)" :alt="`${shot.id} preview frame`" />
          <div v-else class="lv-artifact-preview__frame-empty">
            <span>{{ zh ? '尚未选择预演帧' : 'No preview frame yet' }}</span>
            <small>{{ zh ? '生成结果进入本地资产库后，可在此绑定' : 'Bind a generated local asset here' }}</small>
          </div>
        </div>
        <details class="lv-artifact-preview__bind">
          <summary>{{ zh ? '手动绑定资产' : 'Bind an asset manually' }}</summary>
          <label>
            <span>{{ zh ? '本地图片资产 ID' : 'Film image asset ID' }}</span>
            <input v-model="assetID" class="dq-input" placeholder="fas_*" />
          </label>
          <div class="lv-artifact-preview__actions">
            <DqButton size="sm" :disabled="!assetID.trim()" @click="bind(false)">{{ zh ? '采用为预演帧' : 'Use as preview' }}</DqButton>
            <DqButton size="sm" type="text" :disabled="!assetID.trim()" @click="bind(true)">{{ zh ? '明确用作视频首帧' : 'Use as first frame' }}</DqButton>
          </div>
        </details>
      </section>

      <section class="lv-artifact-preview__card">
        <header class="lv-artifact-preview__card-head">
          <h4>{{ zh ? '模型中立执行方案' : 'Model-neutral execution' }}</h4>
          <span class="lv-artifact-preview__badge">{{ shot.id }} · {{ shot.duration_sec }}s</span>
        </header>
        <dl class="lv-artifact-preview__dl">
          <div v-for="row in executionRows" :key="row[0]">
            <dt>{{ row[0] }}</dt>
            <dd>{{ row[1] }}</dd>
          </div>
        </dl>
        <div class="lv-artifact-preview__roles">
          <span v-if="shot.start_frame_asset_ref" class="is-frame">{{ zh ? '首帧' : 'First' }} · {{ shot.start_frame_asset_ref }}</span>
          <span v-if="shot.end_frame_asset_ref" class="is-frame">{{ zh ? '尾帧' : 'Last' }} · {{ shot.end_frame_asset_ref }}</span>
          <span v-if="shot.source_video_asset_ref" class="is-source">{{ zh ? '源视频' : 'Source' }} · {{ shot.source_video_asset_ref }}</span>
          <span v-if="!shot.start_frame_asset_ref && !shot.end_frame_asset_ref && !shot.source_video_asset_ref" class="is-plain">
            {{ zh ? '原生多镜 / 参考组，无强制首尾帧' : 'Native multishot / reference group; no forced frame chain' }}
          </span>
        </div>
      </section>
    </div>

    <section class="lv-artifact-preview__card lv-artifact-preview__animatic">
      <header class="lv-artifact-preview__card-head">
        <div>
          <h4>Animatic</h4>
          <p>{{ zh ? '由已采用的预演帧与镜头时长确定性合成，不额外调用 LLM。' : 'Deterministically compiled from selected frames and shot timing; no extra LLM call.' }}</p>
        </div>
        <DqButton size="sm" :disabled="!previewCount" @click="$emit('generate-animatic')">
          {{ zh ? `生成动态预演（${previewCount} 镜）` : `Generate animatic (${previewCount} shots)` }}
        </DqButton>
      </header>
      <video v-if="animaticAssetId" :src="assetURL(animaticAssetId)" controls preload="metadata" />
      <div v-else class="lv-artifact-preview__animatic-empty">
        {{ previewCount ? (zh ? '已选择预演帧，可生成动态预演。' : 'Frames selected; ready to compile.') : (zh ? '先在镜头中选择预演帧。' : 'Select preview frames first.') }}
      </div>
    </section>

    <p v-if="error" class="lv-artifact-preview__error">{{ error }}</p>
  </section>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { LongVideoShotState } from '@/types';
const props = defineProps<{ shot?: LongVideoShotState; shots: LongVideoShotState[]; generating?: boolean; animating?: boolean; animaticAssetId?: string; error?: string }>();
const emit = defineEmits<{ (e: 'generate-preview' | 'generate-animatic'): void; (e: 'bind-preview', assetId: string, asFirstFrame: boolean): void }>();
const { locale } = useI18n();
const zh = computed(() => locale.value.startsWith('zh'));
const assetID = ref('');
watch(() => props.shot?.preview_frame_asset_id, (value) => { assetID.value = value ?? ''; }, { immediate: true });
const previewCount = computed(() => props.shots.filter((shot) => shot.preview_frame_asset_id).length);
const dash = (v?: string) => (v && v.trim() ? v : '—');
const executionRows = computed(() => {
  const shot = props.shot;
  if (!shot) return [];
  const ir = shot.execution_ir;
  const framing = [shot.shot_size, shot.camera_angle, shot.composition || ir?.composition].filter(Boolean).join(' · ');
  const camera = shot.camera_move
    ? [shot.camera_move.type, shot.camera_move.subject, `${shot.camera_move.start_framing || ''} → ${shot.camera_move.end_framing || ''}`].filter(Boolean).join(' ')
    : shot.camera_movement;
  const performers = (shot.performance_plans?.length ?? ir?.performance_plans?.length ?? 0);
  const props_ = (shot.prop_ids ?? ir?.prop_ids ?? []).filter(Boolean);
  return [
    [zh.value ? '镜头任务' : 'Shot task', dash(shot.narrative_purpose || shot.visual_action)],
    [zh.value ? '景别与构图' : 'Framing', dash(framing)],
    [zh.value ? '运镜' : 'Camera', dash(camera)],
    [zh.value ? '起止状态' : 'Entry / exit', `${dash(shot.clip_start_state || ir?.start_state)} → ${dash(shot.clip_end_state || ir?.end_state)}`],
    [zh.value ? '表演' : 'Performance', performers ? (zh.value ? `${performers} 条表演设计` : `${performers} performance plans`) : '—'],
    [zh.value ? '灯光' : 'Lighting', dash(shot.lighting?.motivated_source || ir?.lighting?.motivated_source)],
    [zh.value ? '连续性' : 'Continuity', dash(shot.continuity_notes || ir?.continuity_notes)],
    [zh.value ? '道具' : 'Props', props_.length ? props_.join(' · ') : '—'],
  ];
});
function bind(asFirstFrame: boolean) { if (assetID.value.trim()) emit('bind-preview', assetID.value.trim(), asFirstFrame); }
function assetURL(id: string) { return `/api/assets/${encodeURIComponent(id)}/file`; }
</script>
<style scoped>
.lv-artifact-preview { display: grid; gap: 16px; margin-top: 24px; padding-top: 20px; border-top: 1px solid var(--line); }
.lv-artifact-preview__head { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.lv-artifact-preview__eyebrow { color: var(--dq-primary); font-size: 12px; font-weight: 600; letter-spacing: .04em; }
.lv-artifact-preview__head h3 { margin: 4px 0 0; font-size: 18px; }
.lv-artifact-preview__grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 16px; }
.lv-artifact-preview__card { display: flex; flex-direction: column; gap: 12px; padding: 16px; border: 1px solid var(--line); border-radius: 14px; background: var(--panel); min-width: 0; }
.lv-artifact-preview__card-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.lv-artifact-preview__card-head h4 { margin: 0; font-size: 14px; }
.lv-artifact-preview__card-head p { margin: 4px 0 0; color: var(--dq-label-secondary); font-size: 12px; line-height: 1.6; }
.lv-artifact-preview__badge { padding: 2px 8px; border-radius: 20px; background: var(--dq-fill-secondary); color: var(--dq-label-secondary); font-size: 11px; white-space: nowrap; }
.lv-artifact-preview__frame { position: relative; border-radius: 10px; overflow: hidden; background: var(--dq-fill-secondary); }
.lv-artifact-preview__frame img { display: block; width: 100%; max-height: 320px; object-fit: contain; }
.lv-artifact-preview__frame-empty { display: grid; place-items: center; gap: 4px; min-height: 180px; padding: 24px; border: 1px dashed var(--line); border-radius: 10px; color: var(--dq-label-secondary); font-size: 13px; text-align: center; }
.lv-artifact-preview__frame-empty small { color: var(--dq-label-tertiary, var(--dq-label-secondary)); font-size: 12px; }
.lv-artifact-preview__bind summary { cursor: pointer; color: var(--dq-label-secondary); font-size: 12px; }
.lv-artifact-preview__bind label { display: grid; gap: 6px; margin: 10px 0; font-size: 12px; color: var(--dq-label-secondary); }
.lv-artifact-preview__actions { display: flex; gap: 8px; flex-wrap: wrap; }
.lv-artifact-preview__dl { display: grid; gap: 8px; margin: 0; }
.lv-artifact-preview__dl > div { display: grid; grid-template-columns: 84px minmax(0, 1fr); gap: 10px; align-items: baseline; }
.lv-artifact-preview__dl dt { color: var(--dq-label-secondary); font-size: 12px; white-space: nowrap; }
.lv-artifact-preview__dl dd { margin: 0; font-size: 13px; line-height: 1.6; white-space: pre-wrap; word-break: break-word; }
.lv-artifact-preview__roles { display: flex; flex-wrap: wrap; gap: 8px; }
.lv-artifact-preview__roles span { padding: 3px 9px; border-radius: 20px; font-size: 11px; }
.lv-artifact-preview__roles .is-frame { background: var(--dq-accent-tint-strong); color: var(--dq-accent, var(--dq-primary)); }
.lv-artifact-preview__roles .is-source { background: var(--dq-fill-secondary); color: var(--dq-label-secondary); }
.lv-artifact-preview__roles .is-plain { background: var(--dq-fill-secondary); color: var(--dq-label-secondary); }
.lv-artifact-preview__animatic video { display: block; width: 100%; max-height: 360px; border-radius: 10px; background: #000; }
.lv-artifact-preview__animatic-empty { display: grid; place-items: center; min-height: 120px; border: 1px dashed var(--line); border-radius: 10px; color: var(--dq-label-secondary); font-size: 12px; }
.lv-artifact-preview__error { color: var(--dq-danger); font-size: 12px; }
</style>
