<template>
  <section class="lv-artifact-preview">
    <header class="lv-artifact-preview__head">
      <div><span class="lv-artifact-preview__eyebrow">{{ zh ? '分镜预演产物' : 'Storyboard preview artifacts' }}</span><h3>{{ zh ? '分镜图、Animatic 与执行 IR' : 'Preview frames, Animatic and execution IR' }}</h3></div>
      <DqButton size="sm" :loading="generating" :disabled="!shot" @click="$emit('generate-preview')">{{ zh ? '生成低成本分镜图' : 'Generate preview frame' }}</DqButton>
    </header>
    <div v-if="shot" class="lv-artifact-preview__grid">
      <section>
        <h4>{{ zh ? '预演帧（默认不作为视频首帧）' : 'Preview frame (not a video condition by default)' }}</h4>
        <img v-if="shot.preview_frame_asset_id" :src="assetURL(shot.preview_frame_asset_id)" :alt="`${shot.id} preview frame`" />
        <p v-else class="muted">{{ zh ? '尚未选择预演帧。生成结果进入本地资产库后，可在此绑定。' : 'No preview frame selected. Generated local assets can be bound here.' }}</p>
        <label>{{ zh ? '本地图片资产 ID' : 'Film image asset ID' }}<input v-model="assetID" class="dq-input" placeholder="fas_*" /></label>
        <div class="lv-artifact-preview__actions">
          <DqButton size="sm" :disabled="!assetID.trim()" @click="bind(false)">{{ zh ? '采用为预演帧' : 'Use as preview' }}</DqButton>
          <DqButton size="sm" type="text" :disabled="!assetID.trim()" @click="bind(true)">{{ zh ? '明确用作视频首帧' : 'Use as first frame' }}</DqButton>
        </div>
      </section>
      <section>
        <h4>{{ zh ? '模型中立执行方案' : 'Model-neutral execution' }}</h4>
        <dl><template v-for="row in executionRows" :key="row[0]"><dt>{{ row[0] }}</dt><dd>{{ row[1] }}</dd></template></dl>
        <p class="lv-artifact-preview__roles"><span v-if="shot.start_frame_asset_ref">首帧 {{ shot.start_frame_asset_ref }}</span><span v-if="shot.end_frame_asset_ref">尾帧 {{ shot.end_frame_asset_ref }}</span><span v-if="shot.source_video_asset_ref">源视频 {{ shot.source_video_asset_ref }}</span><span v-if="!shot.start_frame_asset_ref && !shot.end_frame_asset_ref && !shot.source_video_asset_ref">{{ zh ? '原生多镜/参考组，无强制首尾帧' : 'Native multishot/reference group; no forced frame chain' }}</span></p>
      </section>
    </div>
    <section class="lv-artifact-preview__animatic">
      <div><h4>Animatic</h4><p>{{ zh ? '由已采用的预演帧和镜头时长确定性合成，不额外调用 LLM。' : 'Deterministically compiled from selected preview frames and shot timing; no additional LLM call.' }}</p></div>
      <DqButton size="sm" :disabled="!previewCount" @click="$emit('generate-animatic')">{{ zh ? `生成动态预演（${previewCount} 镜）` : `Generate animatic (${previewCount} shots)` }}</DqButton>
      <video v-if="animaticAssetId" :src="assetURL(animaticAssetId)" controls preload="metadata" />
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
const executionRows = computed(() => {
  const shot = props.shot;
  if (!shot) return [];
  const ir = shot.execution_ir;
  return [
    [zh.value ? '镜头任务' : 'Shot task', shot.narrative_purpose || shot.visual_action || '—'],
    [zh.value ? '景别与构图' : 'Framing / composition', [shot.shot_size, shot.camera_angle, shot.composition || ir?.composition].filter(Boolean).join(' · ') || '—'],
    [zh.value ? '运镜' : 'Camera', shot.camera_move ? `${shot.camera_move.type} ${shot.camera_move.subject || ''} ${shot.camera_move.start_framing || ''} → ${shot.camera_move.end_framing || ''}` : shot.camera_movement || '—'],
    [zh.value ? '起止状态' : 'Entry / exit', `${shot.clip_start_state || ir?.start_state || '—'} → ${shot.clip_end_state || ir?.end_state || '—'}`],
    [zh.value ? '表演' : 'Performance', `${shot.performance_plans?.length ?? ir?.performance_plans?.length ?? 0}`],
    [zh.value ? '灯光' : 'Lighting', shot.lighting?.motivated_source || ir?.lighting?.motivated_source || '—'],
    [zh.value ? '连续性 / 道具' : 'Continuity / props', `${shot.continuity_notes || ir?.continuity_notes || '—'} · ${(shot.prop_ids ?? ir?.prop_ids ?? []).join(', ')}`],
  ];
});
function bind(asFirstFrame: boolean) { if (assetID.value.trim()) emit('bind-preview', assetID.value.trim(), asFirstFrame); }
function assetURL(id: string) { return `/api/assets/${encodeURIComponent(id)}/file`; }
</script>
<style scoped>
.lv-artifact-preview { display: grid; gap: 18px; margin-top: 24px; padding-top: 20px; border-top: 1px solid var(--line); }
.lv-artifact-preview__head, .lv-artifact-preview__animatic, .lv-artifact-preview__actions { display: flex; align-items: center; gap: 12px; justify-content: space-between; flex-wrap: wrap; }
.lv-artifact-preview h3, .lv-artifact-preview h4, .lv-artifact-preview p { margin: 4px 0; }
.lv-artifact-preview__eyebrow { font-size: 12px; color: var(--dq-primary); }
.lv-artifact-preview__grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 24px; }
.lv-artifact-preview img, .lv-artifact-preview video { display: block; width: 100%; max-height: 320px; object-fit: contain; background: var(--dq-fill-secondary); border-radius: 10px; }
.lv-artifact-preview label { display: grid; gap: 6px; margin: 10px 0; font-size: 12px; }
.lv-artifact-preview dt { font-size: 12px; color: var(--dq-label-secondary); margin-top: 8px; }
.lv-artifact-preview dd { margin: 3px 0; white-space: pre-wrap; }
.lv-artifact-preview__roles { display: flex; flex-wrap: wrap; gap: 8px; font-size: 12px; }
.lv-artifact-preview__roles span { padding: 4px 8px; background: var(--dq-fill-secondary); border-radius: 6px; }
.lv-artifact-preview__animatic > div { flex: 1; min-width: 260px; }
.muted, .lv-artifact-preview__animatic p { color: var(--dq-label-secondary); font-size: 12px; }
.lv-artifact-preview__error { color: var(--dq-danger); }
</style>
