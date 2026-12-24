<template>
  <section class="final-cut">
    <header class="final-cut__bar">
      <ol class="final-cut__steps">
        <li v-for="(step, index) in steps" :key="step.label" :class="{ 'is-done': step.done, 'is-current': index === currentStep }">
          <span>{{ step.done ? '✓' : index + 1 }}</span>{{ step.label }}
        </li>
      </ol>
      <span v-if="timeline" class="final-cut__state">{{ stateLabel }}</span>
      <div v-if="timeline" class="final-cut__actions">
        <DqButton size="sm" :disabled="!canUndo || busy" :title="copy('撤销 ⌘Z', 'Undo ⌘Z')" @click="history('undo')">{{ copy('撤销', 'Undo') }}</DqButton>
        <DqButton size="sm" :disabled="!canRedo || busy" :title="copy('重做 ⇧⌘Z', 'Redo ⇧⌘Z')" @click="history('redo')">{{ copy('重做', 'Redo') }}</DqButton>
        <DqButton size="sm" :disabled="busy" @click="reimport">{{ copy('从分镜重新导入', 'Re-import from storyboard') }}</DqButton>
        <DqButton size="sm" :disabled="!dirty || busy" :loading="operation === 'saving'" @click="editor.save()">{{ copy('保存', 'Save') }}</DqButton>
        <DqButton size="sm" type="primary" :disabled="busy || (!dirty && !renderDirty)" :loading="operation === 'rendering'" @click="render">
          {{ operation === 'rendering' ? copy('渲染中…', 'Rendering…') : dirty ? copy('保存并渲染', 'Save and render') : copy('渲染成片', 'Render') }}
        </DqButton>
      </div>
    </header>

    <DqAlert v-if="displayError" type="error" :closable="false" :title="displayError">
      <DqButton size="sm" @click="load">{{ copy('重新读取', 'Reload') }}</DqButton>
    </DqAlert>
    <details v-if="timeline?.warnings?.length" class="final-cut__warnings">
      <summary>{{ copy(`导入时有 ${timeline.warnings.length} 条提示`, `${timeline.warnings.length} import notes`) }}</summary>
      <p v-for="warning in timeline.warnings" :key="warning">{{ warning }}</p>
    </details>

    <div v-if="!timeline" class="final-cut__empty">
      <p v-if="operation !== 'idle'">{{ copy('读取中…', 'Loading…') }}</p>
      <template v-else>
        <h3>{{ copy('把选定的镜头接成第一版成片', 'Assemble the accepted takes into a first cut') }}</h3>
        <p>{{ copy('按分镜顺序排好画面、配音和字幕。之后的剪辑单独保存，不会改动分镜。', 'Picture, dubbing and subtitles are laid out in storyboard order. Edits here never change the storyboard.') }}</p>
        <div v-if="waiting.length" class="final-cut__waiting">
          <strong>{{ copy(`还有 ${waiting.length}/${groupTotal} 组没有选定视频`, `${waiting.length} of ${groupTotal} groups have no accepted take`) }}</strong>
          <ul><li v-for="group in waiting.slice(0, 8)" :key="group.id">{{ group.title }}</li></ul>
          <DqButton size="sm" type="primary" @click="emit('back')">{{ copy('去分镜制作', 'Go to storyboard') }}</DqButton>
        </div>
        <DqButton v-else type="primary" :disabled="!episodeId" @click="reimport">{{ copy('导入并建立剪辑', 'Import and build the cut') }}</DqButton>
      </template>
    </div>

    <template v-else>
      <div class="final-cut__work">
        <aside class="final-cut__panel">
          <CutClipList
            :views="views"
            :selected-id="selectedClip?.clipId ?? ''"
            :playing-id="playingId"
            :disabled="busy"
            @select="selectPicture"
            @move="moveClip"
          />
        </aside>
        <main class="final-cut__player">
          <CutPlayer ref="player" v-model:time="currentTime" :timeline="timeline" />
        </main>
        <aside class="final-cut__panel">
          <div class="final-cut__tabs" role="tablist">
            <button v-for="item in tabs" :key="item.id" type="button" role="tab" :aria-selected="tab === item.id" :class="{ 'is-active': tab === item.id }" @click="tab = item.id">{{ item.label }}</button>
          </div>
          <div class="final-cut__tabbody">
            <CutInspector
              v-if="tab === 'clip'"
              :timeline="timeline"
              :kind="selectedClip?.kind ?? 'video'"
              :clip="selected.clip"
              :cue="selected.cue"
              :view="selected.view"
              :label="labels[selectedClip?.clipId ?? ''] ?? ''"
              :time="currentTime"
              :names="names"
              :disabled="busy"
              @edit="edit"
              @remove="removeSelected"
              @add-subtitle="addSubtitle"
            />
            <CutSoundPanel
              v-else-if="tab === 'sound'"
              :timeline="timeline"
              :music="music"
              :notes="musicNotes ?? []"
              :labels="labels"
              :selected-id="selectedClip?.clipId ?? ''"
              :disabled="busy"
              @pick="openAudio"
              @select="select"
              @music-gain="setMusicGain"
              @remove-music="removeMusic"
            />
            <CutExportPanel
              v-else
              :timeline="timeline"
              :final-id="finalId"
              :stale="dirty || renderDirty"
              :approval="approval"
              :can-approve="!dirty && !renderDirty && renderStatus === 'rendered' && !busy"
              :approving="operation === 'reviewing'"
              @approve="approve"
            />
          </div>
        </aside>
      </div>

      <CutTimeline
        :timeline="timeline"
        :time="currentTime"
        :selected-id="selectedClip?.clipId ?? ''"
        :disabled="busy"
        :labels="labels"
        @seek="seek"
        @select="select"
        @reorder="reorder"
        @trim="trimByDrag"
        @move-audio="(kind, id, start) => edit((current) => moveAudioClip(current, kind, id, start))"
        @mute="(kind, muted) => edit((current) => setTrackMuted(current, kind, muted))"
      />
    </template>

    <CutAudioDialog v-model:open="audioDialog" :title="audioDialogTitle" @pick="useAudio" />
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useLongVideoTimelineEditor } from '@/composables/useLongVideoTimelineEditor';
import { confirm, toast } from '@/utils/feedback';
import { api } from '@/utils/api';
import {
  addClip,
  layMusicBed,
  moveAudioClip,
  nextTimelineId,
  removeClip,
  removeCue,
  reorderVideo,
  setTrackMuted,
  splitClip,
  trimClip,
  upsertCue,
  videoClipAt,
  type EditableTimeline,
} from '@/utils/longVideoTimelineEdit';
import type { EdlTrackKind, MediaGroupPreview } from '@/utils/omniRequestCompile';
import CutAudioDialog from './delivery/CutAudioDialog.vue';
import CutClipList from './delivery/CutClipList.vue';
import CutExportPanel from './delivery/CutExportPanel.vue';
import CutInspector from './delivery/CutInspector.vue';
import CutPlayer from './delivery/CutPlayer.vue';
import CutSoundPanel from './delivery/CutSoundPanel.vue';
import CutTimeline from './delivery/CutTimeline.vue';
import { audioAssetName, audioSeconds, listAudioAssets } from './delivery/audioAssets';
import { clipEnd, useCopy, videoViews, type CutGroupInfo } from './delivery/cutModel';

const DEFAULT_MUSIC_GAIN = 0.25;

const props = defineProps<{
  episodeId: string;
  /** True only while the tab is visible; nothing loads in the background. */
  active?: boolean;
  outputWidth?: number;
  outputHeight?: number;
  finalAssetId?: string;
  /** Video model used to read the shot groups when the storyboard has not loaded them. */
  modelRef?: string;
  groupPreviews?: MediaGroupPreview[];
  /** Scene id to scene heading. */
  sceneHeadings?: Record<string, string>;
  characterNames?: Map<string, string>;
  /** Direction-layer per-shot music suggestions. */
  musicNotes?: Array<{ shot_id: string; note: string }>;
}>();
const emit = defineEmits<{
  rendered: [result: Record<string, unknown>];
  changed: [];
  back: [];
  'status-change': [status: {
    timeline_hash?: string;
    render_status?: string;
    render_dirty: boolean;
    final_review_invalid?: boolean;
    final_review_ref?: Record<string, unknown> | null;
  }];
}>();

const copy = useCopy();
const episodeId = computed(() => props.episodeId || '');

/** Server refusals about missing footage belong in the empty state. */
function friendlyError(raw: string): string {
  return /accepted take|media_ready|take is missing|measured duration/i.test(raw)
    ? copy('还有镜头组没有选定视频，请先在分镜制作里完成。', 'Some shot groups still have no accepted take. Finish them in the storyboard first.')
    : raw;
}

async function ask(message: string, title: string): Promise<boolean> {
  try {
    await confirm(message, title, { type: 'warning' });
    return true;
  } catch {
    return false;
  }
}

const editor = useLongVideoTimelineEditor(
  episodeId,
  computed(() => props.outputWidth || 720),
  computed(() => props.outputHeight || 1280),
  {
    onToast: (message, kind) => {
      if (kind === 'error') toast.error(friendlyError(message));
    },
    onChanged: () => emit('changed'),
    confirmCompile: () => ask(
      copy('重新导入会丢掉现在的剪辑（排序、裁剪、字幕修改），按分镜当前选定的视频重新排。继续？', 'Re-importing discards the current cut (order, trims, subtitle edits) and rebuilds it from the accepted takes. Continue?'),
      copy('从分镜重新导入', 'Re-import from storyboard'),
    ),
    confirmFinalReview: () => ask(
      copy('确认这一版渲染结果为本集成片？', 'Approve this render as the finished episode?'),
      copy('确认定稿', 'Approve'),
    ),
  },
);
const {
  timeline, dirty, busy, operation, status, currentHash, currentTime, selectedClip, error,
  renderStatus, renderDirty, renderResult, finalReviewInvalid, finalReviewRef, canUndo, canRedo,
} = editor;

const player = ref<InstanceType<typeof CutPlayer> | null>(null);
const tab = ref<'clip' | 'sound' | 'export'>('clip');
const audioDialog = ref(false);
const audioTarget = ref<EdlTrackKind>('music');
const audioNames = ref<Record<string, string>>({});
const fetchedPreviews = ref<MediaGroupPreview[]>([]);

const names = computed(() => props.characterNames ?? new Map<string, string>());
const previews = computed(() => (props.groupPreviews?.length ? props.groupPreviews : fetchedPreviews.value));
const groups = computed<Record<string, CutGroupInfo>>(() => Object.fromEntries(previews.value.map((preview) => {
  const first = preview.shots?.[0];
  const text = (first?.excerpt || first?.video_prompt || preview.group_id).replace(/\s+/g, ' ').trim();
  return [preview.group_id, {
    title: text.length > 40 ? `${text.slice(0, 40)}…` : text,
    scene: props.sceneHeadings?.[preview.scene_id] || preview.scene_id || '',
    stillAssetId: preview.still_asset_ref ?? undefined,
  }];
})));
const groupTotal = computed(() => previews.value.length);
const waiting = computed(() => previews.value
  .filter((preview) => preview.status !== 'accepted')
  .map((preview) => ({ id: preview.group_id, title: `${preview.group_id} · ${groups.value[preview.group_id]?.title ?? ''}` })));

const views = computed(() => (timeline.value ? videoViews(timeline.value, groups.value) : []));
const playingId = computed(() => (timeline.value ? videoClipAt(timeline.value, currentTime.value)?.clip_id ?? '' : ''));

const labels = computed<Record<string, string>>(() => {
  const out: Record<string, string> = {};
  for (const view of views.value) out[view.clip.clip_id] = `${view.index + 1}. ${view.title}`;
  const cues = timeline.value?.tracks.find((track) => track.kind === 'subtitle')?.cues ?? [];
  for (const track of timeline.value?.tracks ?? []) {
    if (track.kind === 'video' || track.kind === 'subtitle') continue;
    for (const clip of track.clips ?? []) {
      const spoken = (track.kind === 'dialogue' || track.kind === 'voiceover')
        ? cues.find((cue) => Math.abs(cue.start_sec - clip.timeline_start_sec) < 0.5)
        : undefined;
      out[clip.clip_id] = spoken
        ? `${names.value.get(spoken.speaker_ref || '') || copy('旁白', 'Voiceover')}：${spoken.text}`
        : audioNames.value[clip.asset_ref] || copy('音频', 'Audio');
    }
  }
  return out;
});

const selected = computed(() => {
  const selection = selectedClip.value;
  const track = timeline.value?.tracks.find((item) => item.kind === selection?.kind);
  const clip = track?.clips?.find((item) => item.clip_id === selection?.clipId) ?? null;
  return {
    clip,
    cue: track?.cues?.find((item) => item.cue_id === selection?.clipId) ?? null,
    view: clip && selection?.kind === 'video'
      ? views.value.find((view) => view.clip.clip_id === clip.clip_id) ?? null
      : null,
  };
});

const music = computed(() => {
  const clip = timeline.value?.tracks.find((track) => track.kind === 'music')?.clips?.[0];
  return clip
    ? { assetId: clip.asset_ref, name: audioNames.value[clip.asset_ref] || clip.asset_ref, gain: clip.gain ?? 1 }
    : null;
});

const finalId = computed(() => String(
  renderResult.value?.asset_id || renderResult.value?.render_asset_id || props.finalAssetId || '',
));
const approved = computed(() => status.value === 'final_approved' && !finalReviewInvalid.value);
const approval = computed(() => (approved.value ? finalReviewRef.value : null));
const rendered = computed(() => Boolean(timeline.value) && !dirty.value && !renderDirty.value);
const steps = computed(() => [
  { label: copy('导入分镜', 'Import'), done: Boolean(timeline.value) },
  { label: copy('剪辑', 'Edit'), done: rendered.value },
  { label: copy('渲染成片', 'Render'), done: rendered.value },
  { label: copy('定稿', 'Approve'), done: approved.value },
]);
const currentStep = computed(() => steps.value.findIndex((step) => !step.done));
const stateLabel = computed(() => {
  if (dirty.value) return copy('有未保存的修改', 'Unsaved changes');
  if (approved.value) return copy('已定稿', 'Approved');
  return renderDirty.value ? copy('已保存，待渲染', 'Saved, not rendered') : copy('成片是最新的', 'Render is current');
});
const tabs = computed(() => [
  { id: 'clip' as const, label: copy('片段', 'Clip') },
  { id: 'sound' as const, label: copy('声音', 'Sound') },
  { id: 'export' as const, label: copy('成片', 'Export') },
]);
const displayError = computed(() => (error.value ? friendlyError(error.value) : ''));
const audioDialogTitle = computed(() => (audioTarget.value === 'music'
  ? copy('选择背景音乐', 'Choose background music')
  : copy('添加音频到播放头位置', 'Add audio at the playhead')));

watch(
  [timeline, renderStatus, renderDirty, finalReviewInvalid, status],
  () => emit('status-change', {
    timeline_hash: timeline.value ? currentHash.value : '',
    render_status: renderStatus.value,
    render_dirty: renderDirty.value,
    final_review_invalid: finalReviewInvalid.value,
    final_review_ref: approval.value,
  }),
  { immediate: true, deep: true },
);

/** Apply one local edit, keeping the selection when its clip survives. */
function edit(change: (current: EditableTimeline) => EditableTimeline): void {
  const selection = selectedClip.value;
  player.value?.pause();
  if (!editor.applyEdit(change) || !selection) return;
  const track = timeline.value?.tracks.find((item) => item.kind === selection.kind);
  const survives = track?.clips?.some((clip) => clip.clip_id === selection.clipId)
    || track?.cues?.some((cue) => cue.cue_id === selection.clipId);
  if (survives) editor.setSelectedClip(selection.kind, selection.clipId);
}

function history(action: 'undo' | 'redo'): void {
  player.value?.pause();
  editor[action]();
}

function seek(sec: number): void {
  player.value?.seek(sec);
}

function select(kind: EdlTrackKind, id: string): void {
  editor.setSelectedClip(kind, id);
  tab.value = 'clip';
}

function selectPicture(id: string): void {
  select('video', id);
  const view = views.value.find((item) => item.clip.clip_id === id);
  if (view) seek(view.clip.timeline_start_sec);
}

function reorder(id: string, index: number): void {
  edit((current) => reorderVideo(current, id, index));
}

function moveClip(id: string, direction: -1 | 1): void {
  const view = views.value.find((item) => item.clip.clip_id === id);
  if (view) reorder(id, view.index + direction);
}

function trimByDrag(id: string, side: 'in' | 'out', deltaSec: number): void {
  const clip = views.value.find((view) => view.clip.clip_id === id)?.clip;
  if (!clip) return;
  const delta = deltaSec * ((clip.source_out_sec - clip.source_in_sec) / clip.duration_sec);
  edit((current) => trimClip(current, 'video', id, side === 'in'
    ? { source_in_sec: clip.source_in_sec + delta }
    : { source_out_sec: clip.source_out_sec + delta }));
}

async function removeSelected(): Promise<void> {
  const selection = selectedClip.value;
  if (!selection) return;
  if (selection.kind === 'video' && !await ask(
    copy('移除这段画面，它上面的对白和字幕会一起移除。', 'Removing this picture also removes its dialogue and subtitles.'),
    copy('从成片移除', 'Remove from cut'),
  )) return;
  edit((current) => (selection.kind === 'subtitle'
    ? removeCue(current, selection.clipId)
    : removeClip(current, selection.kind, selection.clipId)));
}

function addSubtitle(): void {
  const current = timeline.value;
  if (!current) return;
  const cues = current.tracks.find((track) => track.kind === 'subtitle')?.cues ?? [];
  const start = Math.min(currentTime.value, current.duration_sec - 0.5);
  if (cues.some((cue) => start >= cue.start_sec && start < cue.end_sec)) {
    toast.info(copy('播放头处已经有字幕。', 'There is already a subtitle at the playhead.'));
    return;
  }
  const next = cues.find((cue) => cue.start_sec > start);
  const end = Math.min(current.duration_sec, start + 2, next?.start_sec ?? Infinity);
  const id = nextTimelineId(current, 'cue');
  edit((value) => upsertCue(value, { cue_id: id, start_sec: start, end_sec: end, text: copy('新字幕', 'New subtitle') }));
  select('subtitle', id);
}

function openAudio(kind: EdlTrackKind): void {
  player.value?.pause();
  audioTarget.value = kind;
  audioDialog.value = true;
}

/** The music choice is also stored on the episode, so a re-import keeps it. */
async function setMusic(assetId: string, gain: number): Promise<void> {
  try {
    const seconds = assetId ? await audioSeconds(assetId) : 0;
    await api.production.bindMusicBed(episodeId.value, { asset_id: assetId, gain });
    edit((current) => layMusicBed(current, assetId, seconds, gain));
  } catch (cause) {
    toast.error(cause instanceof Error ? cause.message : String(cause));
  }
}
const setMusicGain = (gain: number) => (music.value ? setMusic(music.value.assetId, gain) : Promise.resolve());
const removeMusic = () => setMusic('', DEFAULT_MUSIC_GAIN);

async function useAudio(assetId: string, name: string): Promise<void> {
  audioDialog.value = false;
  audioNames.value = { ...audioNames.value, [assetId]: name };
  const kind = audioTarget.value;
  if (kind === 'music') {
    await setMusic(assetId, music.value?.gain ?? DEFAULT_MUSIC_GAIN);
    return;
  }
  const current = timeline.value;
  if (!current) return;
  try {
    const seconds = await audioSeconds(assetId);
    const id = nextTimelineId(current, kind);
    const start = Math.min(currentTime.value, current.duration_sec - 0.1);
    edit((value) => addClip(value, kind, {
      clip_id: id, asset_ref: assetId, source_in_sec: 0, source_out_sec: seconds,
      timeline_start_sec: start, duration_sec: seconds, gain: 1,
    }));
    select(kind, id);
  } catch (cause) {
    toast.error(cause instanceof Error ? cause.message : String(cause));
  }
}

async function reimport(): Promise<void> {
  player.value?.pause();
  // Only replacing an existing cut goes through the confirmation hook.
  await editor.compile({ confirmed: timeline.value ? undefined : true, discardEdits: true });
}

async function render(): Promise<void> {
  player.value?.pause();
  if (dirty.value) {
    await editor.save();
    if (dirty.value) return;
  }
  const result = await editor.render();
  if (!result) return;
  tab.value = 'export';
  emit('rendered', result);
}

async function approve(approvedBy: string, note: string): Promise<void> {
  const result = await editor.finalReview({ approved_by: approvedBy, note });
  if (result) toast.success(copy('已定稿', 'Approved'));
}

async function load(): Promise<void> {
  player.value?.pause();
  await editor.load();
}

async function loadLabels(): Promise<void> {
  try {
    audioNames.value = Object.fromEntries((await listAudioAssets()).map((asset) => [String(asset.id), audioAssetName(asset)]));
  } catch {
    audioNames.value = {};
  }
  if (props.groupPreviews?.length) return;
  try {
    const result = await api.production.mediaPreview(episodeId.value, { model_profile: props.modelRef || '' });
    fetchedPreviews.value = result.groups;
  } catch {
    // Clips fall back to their group ids; the cut itself still works.
    fetchedPreviews.value = [];
  }
}

let tabbed = false;
const onPointerdown = () => { tabbed = false; };

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Tab') tabbed = true;
  if (!props.active || !timeline.value || audioDialog.value) return;
  const element = event.target as HTMLElement | null;
  if (element?.matches('input:not([type="range"]), textarea, select, [contenteditable="true"]')) return;
  const command = event.metaKey || event.ctrlKey;
  const key = event.key.toLowerCase();
  if (command && key === 'z') history(event.shiftKey ? 'redo' : 'undo');
  else if (command && key === 's') void editor.save();
  else if (command) return;
  // A button reached with Tab keeps its own Space; a clicked one does not.
  else if (event.code === 'Space' && !(tabbed && element?.tagName === 'BUTTON')) player.value?.toggle();
  else if (key === 'arrowleft' || key === 'arrowright') {
    player.value?.pause();
    seek(currentTime.value + (key === 'arrowleft' ? -1 : 1) * (event.shiftKey ? 1 : 1 / timeline.value.fps));
  } else if (key === 's') {
    const clip = selected.value.clip;
    const kind = selectedClip.value?.kind;
    const video = videoClipAt(timeline.value, currentTime.value);
    const target = clip && currentTime.value > clip.timeline_start_sec && currentTime.value < clipEnd(clip)
      ? { kind: kind!, id: clip.clip_id }
      : video ? { kind: 'video' as const, id: video.clip_id } : null;
    if (target) edit((current) => splitClip(current, target.kind, target.id, currentTime.value));
  } else if ((key === 'delete' || key === 'backspace') && selectedClip.value) void removeSelected();
  else return;
  event.preventDefault();
}

let loaded = false;
function activate(): void {
  if (loaded || !props.active || !episodeId.value) return;
  loaded = true;
  void load();
  void loadLabels();
}
watch(episodeId, () => {
  loaded = false;
  fetchedPreviews.value = [];
  activate();
});
watch(() => props.active, (active) => {
  if (active) activate();
  else player.value?.pause();
});
onMounted(() => {
  activate();
  window.addEventListener('keydown', onKeydown);
  window.addEventListener('pointerdown', onPointerdown, true);
});
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown);
  window.removeEventListener('pointerdown', onPointerdown, true);
});
</script>

<style scoped>
.final-cut { display: grid; gap: 12px; min-width: 0; color: var(--dq-label-primary); }
.final-cut__bar { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; padding: 10px 14px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-md); background: var(--dq-bg-base); }
.final-cut__steps { display: flex; gap: 14px; margin: 0; padding: 0; list-style: none; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.final-cut__steps li { display: flex; align-items: center; gap: 6px; }
.final-cut__steps li span { display: grid; width: 18px; height: 18px; place-items: center; border: 1px solid var(--dq-border); border-radius: 999px; font-size: var(--film-text-2xs); }
.final-cut__steps li.is-done { color: var(--dq-label-secondary); }
.final-cut__steps li.is-done span { border-color: var(--dq-success); color: var(--dq-success); }
.final-cut__steps li.is-current { color: var(--dq-accent); font-weight: 600; }
.final-cut__steps li.is-current span { border-color: var(--dq-accent); }
.final-cut__state { color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.final-cut__actions { display: flex; flex-wrap: wrap; gap: 6px; margin-left: auto; }
.final-cut__warnings { padding: 8px 14px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-sm); color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.final-cut__warnings p { margin: 4px 0 0; }
.final-cut__empty { display: grid; justify-items: center; gap: 10px; padding: 56px 24px; border: 1px dashed var(--dq-border); border-radius: var(--film-radius-md); text-align: center; }
.final-cut__empty h3 { margin: 0; }
.final-cut__empty p { max-width: 560px; margin: 0; color: var(--dq-label-secondary); font-size: var(--film-text-sm); line-height: 1.7; }
.final-cut__waiting { display: grid; justify-items: center; gap: 8px; font-size: var(--film-text-xs); }
.final-cut__waiting ul { margin: 0; padding: 0; color: var(--dq-label-secondary); list-style: none; line-height: 1.8; }
.final-cut__work { display: grid; grid-template-columns: minmax(220px, 280px) minmax(0, 1fr) minmax(250px, 320px); gap: 12px; height: clamp(380px, calc(100vh - 500px), 640px); }
.final-cut__panel, .final-cut__player { display: flex; min-height: 0; flex-direction: column; overflow: hidden; border: 1px solid var(--dq-border); border-radius: var(--film-radius-md); background: var(--dq-bg-base); }
.final-cut__panel > :deep(.cut-clips) { flex: 1; min-height: 0; }
.final-cut__player { justify-content: center; padding: 10px; }
.final-cut__tabs { display: flex; border-bottom: 1px solid var(--dq-border); }
.final-cut__tabs button { flex: 1; padding: 10px 8px; border: 0; border-bottom: 2px solid transparent; background: none; color: var(--dq-label-secondary); font-size: var(--film-text-xs); cursor: pointer; }
.final-cut__tabs button.is-active { border-bottom-color: var(--dq-accent); color: var(--dq-accent); font-weight: 600; }
.final-cut__tabbody { flex: 1; min-height: 0; overflow: auto; padding: 14px; }
@media (max-width: 1050px) {
  .final-cut__work { grid-template-columns: minmax(0, 1fr) minmax(240px, 300px); height: auto; }
  .final-cut__work > :first-child { grid-column: 1 / -1; max-height: 260px; order: 3; }
}
@media (max-width: 720px) { .final-cut__work { grid-template-columns: 1fr; } }
</style>
