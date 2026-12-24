<template>
  <div class="cut-export">
    <section>
      <h4>{{ copy('成片', 'Rendered video') }}</h4>
      <template v-if="finalId">
        <video :key="finalId" :src="assetUrl(finalId)" controls playsinline preload="metadata" />
        <p v-if="stale" class="cut-export__warn">{{ copy('这是旧版本：剪辑已经改过，需要重新渲染。', 'Out of date: the cut changed since this render.') }}</p>
        <a :href="assetUrl(finalId)" download="episode.mp4">{{ copy('下载 MP4', 'Download MP4') }}</a>
      </template>
      <p v-else class="cut-export__hint">{{ copy('还没有渲染过。渲染在本机用 ffmpeg 完成。', 'Not rendered yet. Rendering runs locally with ffmpeg.') }}</p>
      <dl>
        <div><dt>{{ copy('分辨率', 'Size') }}</dt><dd>{{ timeline.width }}×{{ timeline.height }}</dd></div>
        <div><dt>{{ copy('帧率', 'Frame rate') }}</dt><dd>{{ timeline.fps }} fps</dd></div>
        <div><dt>{{ copy('时长', 'Length') }}</dt><dd>{{ timecode(timeline.duration_sec) }}</dd></div>
        <div><dt>{{ copy('响度', 'Loudness') }}</dt><dd>{{ timeline.loudness_target ?? -14 }} LUFS</dd></div>
      </dl>
    </section>

    <section>
      <h4>{{ copy('定稿', 'Final approval') }}</h4>
      <template v-if="approval">
        <p class="cut-export__done">
          {{ copy('本版已定稿', 'This version is approved') }}<template v-if="approval.approved_by"> · {{ approval.approved_by }}</template><template v-if="approvedAt"> · {{ approvedAt }}</template>
        </p>
        <p v-if="approval.note" class="cut-export__hint">{{ approval.note }}</p>
        <p class="cut-export__hint">{{ copy('之后再改剪辑，定稿会自动撤销。', 'Editing the cut again withdraws the approval.') }}</p>
      </template>
      <template v-else>
        <label>{{ copy('定稿人', 'Approved by') }}<input v-model="reviewer" /></label>
        <label>{{ copy('备注', 'Note') }}<textarea v-model="note" rows="3" /></label>
        <DqButton type="primary" size="sm" :disabled="!canApprove || !reviewer.trim()" :loading="approving" @click="emit('approve', reviewer.trim(), note.trim())">
          {{ copy('确认本版成片', 'Approve this version') }}
        </DqButton>
        <p v-if="!canApprove" class="cut-export__hint">{{ copy('先把当前剪辑渲染出来，看过之后再定稿。', 'Render the current cut and watch it before approving.') }}</p>
      </template>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import type { EditableTimeline } from '@/utils/longVideoTimelineEdit';
import { assetUrl, timecode, useCopy } from './cutModel';

const props = defineProps<{
  timeline: EditableTimeline;
  finalId: string;
  stale: boolean;
  approval: Record<string, unknown> | null;
  canApprove: boolean;
  approving: boolean;
}>();
const emit = defineEmits<{ (e: 'approve', approvedBy: string, note: string): void }>();
const copy = useCopy();
const reviewer = ref('');
const note = ref('');
// Server stamps are unix seconds.
const approvedAt = computed(() => {
  const stamp = Number(props.approval?.approved_at);
  return Number.isFinite(stamp) && stamp > 0
    ? new Date(stamp * 1000).toLocaleString()
    : String(props.approval?.approved_at ?? '');
});
</script>

<style scoped>
.cut-export { display: grid; gap: 18px; font-size: var(--film-text-xs); }
.cut-export section { display: grid; gap: 8px; }
.cut-export h4 { margin: 0; font-size: var(--film-text-xs); }
.cut-export video { width: 100%; max-height: 300px; border-radius: var(--film-radius-xs); background: #000; }
.cut-export dl { display: grid; grid-template-columns: 1fr 1fr; gap: 6px; margin: 0; }
.cut-export dl div { padding: 6px 8px; border-radius: var(--film-radius-xs); background: var(--dq-fill-secondary); }
.cut-export dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.cut-export dd { margin: 0; }
.cut-export label { display: grid; gap: 4px; color: var(--dq-label-secondary); }
.cut-export input, .cut-export textarea { box-sizing: border-box; width: 100%; padding: 6px 8px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); background: var(--dq-bg-base); color: var(--dq-label-primary); font: inherit; }
.cut-export__hint { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.6; }
.cut-export__warn { margin: 0; color: var(--dq-warning); }
.cut-export__done { margin: 0; color: var(--dq-success); font-weight: 600; }
</style>
