<template>
  <ol ref="list" class="cut-clips" :aria-label="copy('成片顺序', 'Cut order')">
    <li v-for="view in views" :key="view.clip.clip_id" :data-clip="view.clip.clip_id">
      <p v-if="view.index === 0 || views[view.index - 1]!.scene !== view.scene" class="cut-clips__scene">{{ view.scene }}</p>
      <div class="cut-clips__row" :class="{ 'is-selected': view.clip.clip_id === selectedId, 'is-playing': view.clip.clip_id === playingId }">
        <button type="button" class="cut-clips__main" :aria-pressed="view.clip.clip_id === selectedId" @click="emit('select', view.clip.clip_id)">
          <span class="cut-clips__thumb">
            <img v-if="view.stillAssetId" :src="assetUrl(view.stillAssetId)" alt="" loading="lazy" />
            <video v-else :src="`${assetUrl(view.clip.asset_ref)}#t=${view.clip.source_in_sec + 0.3}`" preload="metadata" muted playsinline />
          </span>
          <span class="cut-clips__copy">
            <strong>{{ view.index + 1 }}. {{ view.title }}</strong>
            <small>
              {{ view.clip.duration_sec.toFixed(1) }}s · {{ soundLabel(view) }}<template v-if="view.lines"> · {{ copy(`${view.lines} 句字幕`, `${view.lines} subtitles`) }}</template>
            </small>
          </span>
        </button>
        <span class="cut-clips__order">
          <button type="button" :disabled="disabled || view.index === 0" :aria-label="copy('上移', 'Move up')" @click="emit('move', view.clip.clip_id, -1)">↑</button>
          <button type="button" :disabled="disabled || view.index === views.length - 1" :aria-label="copy('下移', 'Move down')" @click="emit('move', view.clip.clip_id, 1)">↓</button>
        </span>
      </div>
    </li>
  </ol>
</template>

<script setup lang="ts">
import { nextTick, ref, watch } from 'vue';
import { assetUrl, useCopy, type CutClipView } from './cutModel';

const props = defineProps<{ views: CutClipView[]; selectedId: string; playingId: string; disabled: boolean }>();
const emit = defineEmits<{
  (e: 'select', clipId: string): void;
  (e: 'move', clipId: string, direction: -1 | 1): void;
}>();
const copy = useCopy();
const list = ref<HTMLElement | null>(null);

const soundLabel = (view: CutClipView) => {
  if (view.clip.muted) return copy('静音', 'Muted');
  return view.clip.native_audio ? copy('画面原声', 'Take audio') : copy('无原声', 'Silent picture');
};

watch(() => props.playingId, async (id) => {
  await nextTick();
  const row = list.value?.querySelector<HTMLElement>(`[data-clip="${CSS.escape(id)}"]`);
  if (!row || !list.value) return;
  const top = row.offsetTop - list.value.offsetTop;
  if (top < list.value.scrollTop || top + row.offsetHeight > list.value.scrollTop + list.value.clientHeight) {
    list.value.scrollTop = top;
  }
});
</script>

<style scoped>
.cut-clips { display: grid; align-content: start; gap: 4px; margin: 0; padding: 8px; overflow: auto; list-style: none; }
.cut-clips__scene { margin: 6px 4px 4px; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); font-weight: 650; }
.cut-clips__row { display: flex; align-items: center; gap: 4px; border: 1px solid transparent; border-radius: var(--film-radius-sm); }
.cut-clips__row:hover { background: var(--dq-fill-control-hover); }
.cut-clips__row.is-playing { border-color: var(--dq-border); }
.cut-clips__row.is-selected { border-color: var(--dq-accent); background: var(--dq-accent-tint); }
.cut-clips__main { display: flex; flex: 1; align-items: center; gap: 8px; min-width: 0; padding: 6px; border: 0; background: none; color: var(--dq-label-primary); text-align: left; cursor: pointer; }
.cut-clips__thumb { width: 44px; height: 60px; flex: 0 0 44px; overflow: hidden; border-radius: var(--film-radius-xs); background: #000; }
.cut-clips__thumb img, .cut-clips__thumb video { width: 100%; height: 100%; object-fit: cover; pointer-events: none; }
.cut-clips__copy { display: grid; gap: 3px; min-width: 0; }
.cut-clips__copy strong { display: -webkit-box; overflow: hidden; font-size: var(--film-text-xs); font-weight: 550; line-height: 1.45; -webkit-box-orient: vertical; -webkit-line-clamp: 2; }
.cut-clips__copy small { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.cut-clips__order { display: grid; gap: 2px; padding-right: 4px; }
.cut-clips__order button { width: 22px; height: 20px; padding: 0; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); background: var(--dq-bg-base); color: var(--dq-label-secondary); cursor: pointer; }
.cut-clips__order button:disabled { opacity: .3; cursor: default; }
</style>
