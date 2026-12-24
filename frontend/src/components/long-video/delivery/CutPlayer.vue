<template>
  <div class="cut-player">
    <div class="cut-player__stage" :style="{ aspectRatio: `${timeline.width} / ${timeline.height}` }" @click="toggle">
      <video ref="video" playsinline preload="auto" :style="{ opacity: picture }" />
      <div v-if="cues.length" class="cut-player__subtitle">
        <p v-for="cue in cues" :key="cue.cue_id">{{ cue.text }}</p>
      </div>
    </div>
    <div class="cut-player__transport">
      <button type="button" :aria-label="copy('回到开头', 'Back to start')" :title="copy('回到开头', 'Back to start')" @click="seek(0)">⏮</button>
      <button
        type="button"
        class="cut-player__play"
        :aria-label="playing ? copy('暂停', 'Pause') : copy('播放', 'Play')"
        :title="copy('空格', 'Space')"
        @click="toggle"
      >{{ playing ? '❚❚' : '▶' }}</button>
      <span class="cut-player__time">{{ timecode(time) }} / {{ timecode(timeline.duration_sec) }}</span>
      <input
        class="cut-player__scrub"
        type="range"
        min="0"
        step="0.05"
        :max="timeline.duration_sec"
        :value="time"
        :aria-label="copy('播放位置', 'Playback position')"
        @input="seek(Number(($event.target as HTMLInputElement).value))"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { videoClipAt, type EditableClip, type EditableTimeline } from '@/utils/longVideoTimelineEdit';
import { assetUrl, clipEnd, fadeAt, timecode, useCopy } from './cutModel';

const props = defineProps<{ timeline: EditableTimeline }>();
const time = defineModel<number>('time', { required: true });
const copy = useCopy();

const video = ref<HTMLVideoElement | null>(null);
const playing = ref(false);
const picture = ref(1);
const sounds = new Map<string, HTMLAudioElement>();
let frame = 0;
let previous = 0;

const cues = computed(() => {
  const track = props.timeline.tracks.find((item) => item.kind === 'subtitle');
  if (track?.muted) return [];
  return (track?.cues ?? []).filter((cue) => cue.start_sec <= time.value && cue.end_sec > time.value);
});

function sourceTime(clip: EditableClip): number {
  const rate = (clip.source_out_sec - clip.source_in_sec) / clip.duration_sec;
  return clip.source_in_sec + Math.max(0, time.value - clip.timeline_start_sec) * rate;
}

/** Keep one media element on the playhead, seeking only when it has drifted. */
function follow(element: HTMLMediaElement, at: number): void {
  const slack = playing.value ? 0.3 : 0.03;
  if (Math.abs(element.currentTime - at) > slack) element.currentTime = at;
  if (playing.value && element.paused && !element.ended) void element.play().catch(() => undefined);
  if (!playing.value && !element.paused) element.pause();
}

function syncPicture(): void {
  const element = video.value;
  if (!element) return;
  const clip = videoClipAt(props.timeline, Math.min(time.value, props.timeline.duration_sec - 0.01));
  if (!clip) {
    element.pause();
    picture.value = 0;
    return;
  }
  if (element.dataset.asset !== clip.asset_ref) {
    element.dataset.asset = clip.asset_ref;
    element.src = assetUrl(clip.asset_ref);
  }
  const track = props.timeline.tracks.find((item) => item.kind === 'video');
  element.muted = !clip.native_audio || Boolean(clip.muted || track?.muted);
  element.volume = Math.max(0, Math.min(1, clip.gain ?? 1));
  picture.value = fadeAt(clip, time.value);
  follow(element, sourceTime(clip));
}

function syncSound(): void {
  const live = new Set<string>();
  for (const track of props.timeline.tracks) {
    if (track.kind === 'video' || track.kind === 'subtitle') continue;
    for (const clip of track.clips ?? []) {
      // Elements are created a second early so they start on time.
      if (time.value < clip.timeline_start_sec - 1 || time.value >= clipEnd(clip)) continue;
      const key = `${clip.clip_id}:${clip.asset_ref}`;
      live.add(key);
      let audio = sounds.get(key);
      if (!audio) {
        audio = new Audio(assetUrl(clip.asset_ref));
        audio.preload = 'auto';
        sounds.set(key, audio);
      }
      if (track.muted || clip.muted || time.value < clip.timeline_start_sec) {
        audio.pause();
        continue;
      }
      audio.volume = Math.max(0, Math.min(1, (clip.gain ?? 1) * fadeAt(clip, time.value)));
      follow(audio, sourceTime(clip));
    }
  }
  for (const [key, audio] of sounds) {
    if (live.has(key)) continue;
    audio.pause();
    sounds.delete(key);
  }
}

function sync(): void {
  syncPicture();
  syncSound();
}

function tick(now: number): void {
  if (!playing.value) return;
  const element = video.value;
  // Hold the clock while the picture is still loading or seeking.
  const waiting = Boolean(element && !element.ended && (element.seeking || element.readyState < 3));
  if (!waiting) time.value = Math.min(props.timeline.duration_sec, time.value + Math.min(0.25, (now - previous) / 1000));
  previous = now;
  if (time.value >= props.timeline.duration_sec) {
    pause();
    return;
  }
  sync();
  frame = requestAnimationFrame(tick);
}

function play(): void {
  if (time.value >= props.timeline.duration_sec - 0.05) time.value = 0;
  playing.value = true;
  previous = performance.now();
  sync();
  frame = requestAnimationFrame(tick);
}

function pause(): void {
  playing.value = false;
  cancelAnimationFrame(frame);
  sync();
}

function toggle(): void {
  if (playing.value) pause();
  else play();
}

function seek(value: number): void {
  time.value = Math.max(0, Math.min(props.timeline.duration_sec, value));
  if (!playing.value) void nextTick(sync);
}

watch(() => props.timeline, () => void nextTick(sync));
watch(time, () => { if (!playing.value) void nextTick(sync); });
onMounted(sync);
onBeforeUnmount(() => {
  playing.value = false;
  cancelAnimationFrame(frame);
  for (const audio of sounds.values()) audio.pause();
  sounds.clear();
});

defineExpose({ toggle, pause, seek });
</script>

<style scoped>
.cut-player { display: grid; gap: 8px; min-width: 0; }
.cut-player__stage { position: relative; justify-self: center; width: 100%; max-height: 52vh; overflow: hidden; border-radius: var(--film-radius-md); background: #000; cursor: pointer; container-type: inline-size; }
.cut-player__stage video { width: 100%; height: 100%; object-fit: contain; }
.cut-player__subtitle { position: absolute; left: 6%; right: 6%; bottom: 7%; text-align: center; pointer-events: none; }
.cut-player__subtitle p { display: inline-block; margin: 2px 0; padding: 2px 8px; border-radius: var(--film-radius-xs); background: #000a; color: #fff; font-size: clamp(12px, 2.4cqw, 20px); line-height: 1.5; }
.cut-player__transport { display: flex; align-items: center; gap: 10px; }
.cut-player__transport button { width: 32px; height: 32px; flex: 0 0 32px; border: 1px solid var(--dq-border); border-radius: 999px; background: var(--dq-bg-base); color: var(--dq-label-primary); cursor: pointer; }
.cut-player__transport button.cut-player__play { border-color: var(--dq-accent); background: var(--dq-accent); color: var(--film-on-accent); }
.cut-player__time { flex: 0 0 auto; font: var(--film-text-xs) var(--dq-font-family-mono, monospace); color: var(--dq-label-secondary); }
.cut-player__scrub { flex: 1; min-width: 60px; accent-color: var(--dq-accent); }
</style>
