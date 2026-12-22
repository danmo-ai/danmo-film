<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useLongVideoTimelineEditor } from '@/composables/useLongVideoTimelineEditor';
import { confirm, toast } from '@/utils/feedback';
import { api } from '@/utils/api';
import type { AssetRow, MusicBedBinding } from '@/types';
import {
  moveAudioClip,
  nextTimelineId,
  removeClip,
  removeCue,
  reorderVideo,
  restoreClip,
  setTrackMuted,
  splitClip,
  trimClip,
  updateClipAudio,
  updateCue,
  upsertCue,
  type ClipAudioPatch,
  type EditableClip,
  type EditableCue,
  type EditableTimeline,
  type EditableTrack,
} from '@/utils/longVideoTimelineEdit';
import type { EdlTrackKind } from '@/utils/omniRequestCompile';

type AudioAssetRow = AssetRow;
type AudioTrackKind = 'dialogue' | 'voiceover' | 'ambience' | 'music';
const props = defineProps<{
  episodeId: string;
  /** True only while the delivery tab is visible; the board never loads or compiles in the background. */
  active?: boolean;
  outputWidth?: number;
  outputHeight?: number;
  finalAssetId?: string;
  modelRef?: string;
  /** Direction-layer per-shot BGM suggestions (AudioPlan.music_note). */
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
const { t: $tt } = useI18n();
const episodeId = computed(() => props.episodeId || '');
const width = computed(() => props.outputWidth || 720);
const height = computed(() => props.outputHeight || 1280);
/** Upstream "not generated yet" compile refusals, rewritten as one actionable hint. */
function notReadyHint(raw: string): string {
  const text = raw.toLowerCase();
  if (text.includes('pick one before compiling the edl') || text.includes('exactly one take')) {
    return '有镜头存在多个 Take，请先在分镜里选定一个再导入剪辑';
  }
  const notReady = [
    'before compiling the edl',
    'no accepted take',
    'has no media',
    'is locked',
    'is generating',
    'media_ready',
    'take is missing',
    '还没有生成',
  ];
  return notReady.some((pattern) => text.includes(pattern))
    ? '本集还有分镜镜头未生成完成，全部视频就绪后才能导入剪辑'
    : '';
}
function friendlyError(raw: string): string {
  return notReadyHint(raw) || raw;
}
function pushToast(message: string, kind: 'success' | 'info' | 'error' = 'info'): void {
  if (kind === 'error') toast.error(friendlyError(message));
  else if (kind === 'success') toast.success(message);
  else toast.info(message);
}
async function requestConfirmation(message: string, title: string): Promise<boolean> {
  try {
    await confirm(message, title, { type: 'warning' });
    return true;
  } catch {
    return false;
  }
}
const editor = useLongVideoTimelineEditor(episodeId, width, height, {
  onToast: pushToast,
  onChanged: () => emit('changed'),
  confirmCompile: () => requestConfirmation(
    '重新导入会替换当前剪辑，但不会修改上游剧本、分镜和已接受素材。是否继续？',
    '从分镜重新导入',
  ),
  confirmFinalReview: () => requestConfirmation(
    '确认当前已渲染版本为本集最终成片？后续剪辑会使本次终审失效。',
    '确认本版成片',
  ),
});
const {
  timeline, currentHash, currentRef, dirty, busy, operation, status,
  renderStatus, renderDirty, renderResult, finalReviewInvalid, finalReviewRef, error,
  selectedClip, currentTime, canUndo, canRedo,
} = editor;
/** A "media not ready" notice belongs in the empty state, not as a red error banner. */
const displayError = computed(() => (error.value && !notReadyHint(error.value) ? error.value : ''));

const videoElement = ref<HTMLVideoElement | null>(null);
const previewMode = ref<'cut' | 'final'>('cut');
const playing = ref(false);
const mutedTracks = ref<Record<string, boolean>>({});
const zoom = ref(42);
const activeAudio = ref<HTMLAudioElement[]>([]);
const lastVideoClipId = ref('');
const inspectorTab = ref<'clip' | 'output'>('clip');
const reviewer = ref('local_editor');
const reviewNote = ref('');
const assetDialog = ref(false);
const assetTrack = ref<AudioTrackKind>('music');
/** 'track' = manual timeline insertion; 'bed' = episode BGM binding. */
const assetPurpose = ref<'track' | 'bed'>('track');
const assets = ref<AudioAssetRow[]>([]);
const assetSearch = ref('');
const assetLoading = ref(false);
const selectedAssetId = ref('');
const audioStart = ref(0);
const audioIn = ref(0);
const audioOut = ref(0);
const audioGain = ref(1);
const audioDuration = ref(0);
const uploadInput = ref<HTMLInputElement | null>(null);
const timelineElement = ref<HTMLElement | null>(null);
const dragState = ref<{
  kind: EdlTrackKind; clipId: string; mode: 'in' | 'out' | 'move' | 'playhead';
  startX: number; origin: number; originalIn: number; originalOut: number; trackIndex: number;
} | null>(null);

interface FlatClip {
  track: EditableTrack;
  clip: EditableClip;
  trackIndex: number;
}
const tracks = computed(() => timeline.value?.tracks || []);
const clips = computed<FlatClip[]>(() => tracks.value.flatMap((track, trackIndex) => (track.clips || []).map((clip) => ({ track, clip, trackIndex }))));
const duration = computed(() => Math.max(1, timeline.value?.duration_sec || 1));
const timelineWidth = computed(() => Math.max(760, duration.value * zoom.value));
const selected = computed(() => {
  const selection = selectedClip.value;
  if (!selection) return null;
  const track = tracks.value.find((item) => item.kind === selection.kind);
  if (selection.kind === 'subtitle') {
    return { track, cue: track?.cues?.find((item) => item.cue_id === selection.clipId) || null, clip: null };
  }
  return { track, clip: track?.clips?.find((item) => item.clip_id === selection.clipId) || null, cue: null };
});
const selectedSource = computed(() => {
  const clip = selected.value?.clip;
  if (!clip) return '';
  return [
    clip.take_ref && `Take ${clip.take_ref}`,
    ...(clip.lineage_refs || []).filter((ref) => ref !== clip.take_ref).map((ref) => `来源 ${ref}`),
  ].filter(Boolean).join(' · ');
});
const currentVideo = computed(() => clips.value
  .filter(({ track, clip }) => track.kind === 'video' && clip.timeline_start_sec <= currentTime.value && clip.timeline_start_sec + clip.duration_sec > currentTime.value)
  .sort((a, b) => a.trackIndex - b.trackIndex)[0]?.clip || null);
const activeCues = computed(() => tracks.value.find((track) => track.kind === 'subtitle')?.cues?.filter((cue) => cue.start_sec <= currentTime.value && cue.end_sec > currentTime.value) || []);
const finalAsset = computed(() => {
  const asset = renderResult.value?.final_asset as Record<string, unknown> | undefined;
  if (asset) return asset;
  const id = String(renderResult.value?.render_asset_id || renderResult.value?.asset_id || props.finalAssetId || '');
  return id ? { id, asset_id: id } : undefined;
});
const finalUrl = computed(() => assetUrl(finalAsset.value));
const previewUrl = computed(() => previewMode.value === 'final' ? finalUrl.value : assetUrl(currentVideo.value));
const previewSourceTime = computed(() => {
  if (previewMode.value === 'final') return currentTime.value;
  const clip = currentVideo.value;
  return clip ? Math.max(0, clip.source_in_sec + currentTime.value - clip.timeline_start_sec) : 0;
});
const outputInfo = computed(() => {
  const output = renderResult.value?.output as Record<string, unknown> | undefined;
  return output || renderResult.value || {};
});
const isFinalApproved = computed(() => status.value === 'final_approved' && !finalReviewInvalid.value);
watch(
  [timeline, renderStatus, renderDirty, finalReviewInvalid, status],
  () => {
    emit('status-change', {
      timeline_hash: timeline.value ? currentHash.value : '',
      render_status: renderStatus.value,
      render_dirty: renderDirty.value,
      final_review_invalid: finalReviewInvalid.value,
      final_review_ref: isFinalApproved.value ? finalReviewRef.value : null,
    });
  },
  { immediate: true, deep: true },
);
const canRender = computed(() => Boolean(timeline.value && !dirty.value && !busy.value));
const canApprove = computed(() => canRender.value && renderStatus.value === 'rendered' && !renderDirty.value);
const isReady = computed(() => Boolean(props.episodeId));
const audioTrackLabels: Partial<Record<EdlTrackKind, string>> = { dialogue: '对白', voiceover: '旁白', ambience: '环境', music: '音乐' };
const filteredAssets = computed(() => assets.value.filter((asset) => {
  const text = JSON.stringify(asset).toLowerCase();
  return text.includes(assetSearch.value.trim().toLowerCase());
}));
const selectedAsset = computed(() => assets.value.find((asset) => String(asset.id || '') === selectedAssetId.value) || null);
const historyLabel = computed(() => dirty.value ? '有未保存剪辑' : '已与服务端版本同步');
const editorStatusLabel = computed(() => (({
  no_current_timeline: '尚未导入剪辑', loading: '读取剪辑中', compiling: '导入分镜中', saving: '保存版本中',
  rendering: '本地渲染中', reviewing: '提交终审中', edited: '剪辑已修改', final_approved: '本版已终审',
} as Record<string, string>)[status.value] || (dirty.value ? '未保存' : '当前版本')));

function assetUrl(value: unknown): string {
  if (!value || typeof value !== 'object') return '';
  const record = value as Record<string, unknown>;
  const direct = record.url || record.file_url || record.asset_url || record.local_url || record.download_url;
  if (typeof direct === 'string' && direct) return direct;
  const asset = (record.asset || record.source_asset) as Record<string, unknown> | undefined;
  if (asset) {
    const nested = assetUrl(asset);
    if (nested) return nested;
  }
  const id = record.asset_id || record.fas_id || record.id;
  return typeof id === 'string' && id.startsWith('fas_') ? `/api/assets/${encodeURIComponent(id)}/file` : '';
}

function timecode(seconds: number): string {
  const safe = Math.max(0, Number(seconds) || 0);
  const minutes = Math.floor(safe / 60);
  const secs = Math.floor(safe % 60);
  const frames = Math.floor((safe % 1) * (timeline.value?.fps || 25));
  return `${String(minutes).padStart(2, '0')}:${String(secs).padStart(2, '0')}.${String(frames).padStart(2, '0')}`;
}
function clipWidth(clip: EditableClip): number { return Math.max(8, clip.duration_sec * zoom.value); }
function clipLeft(clip: EditableClip): number { return clip.timeline_start_sec * zoom.value; }
function clipEnd(clip: EditableClip): number { return clip.timeline_start_sec + clip.duration_sec; }
function trackHeight(kind: EdlTrackKind): number { return kind === 'video' ? 78 : kind === 'subtitle' ? 50 : 54; }
function seek(value: number): void {
  pause();
  editor.setCurrentTime(Math.max(0, Math.min(duration.value, value)));
  nextTick(syncPreview);
}
function seekEvent(event: MouseEvent): void {
  const target = event.currentTarget as HTMLElement;
  const rect = target.getBoundingClientRect();
  seek((event.clientX - rect.left + (timelineElement.value?.scrollLeft || 0)) / zoom.value);
}
function step(direction: number): void { seek(currentTime.value + direction / (timeline.value?.fps || 25)); }

function stopAudio(): void {
  activeAudio.value.forEach((audio) => { audio.pause(); audio.src = ''; });
  activeAudio.value = [];
}
function pause(): void {
  playing.value = false;
  videoElement.value?.pause();
  stopAudio();
}
function syncPreview(): void {
  const video = videoElement.value;
  if (!video || !previewUrl.value) return;
  if (video.dataset.source !== previewUrl.value) {
    video.src = previewUrl.value;
    video.dataset.source = previewUrl.value;
    video.load();
  }
  if (Math.abs(video.currentTime - previewSourceTime.value) > 0.12 || !playing.value) {
    try { video.currentTime = previewSourceTime.value; } catch { /* Metadata will trigger a later sync. */ }
  }
  if (playing.value) void video.play().catch(() => { playing.value = false; });
}
function syncAudio(): void {
  stopAudio();
  if (!playing.value || previewMode.value === 'final') return;
  const next: HTMLAudioElement[] = [];
  clips.value.forEach(({ track, clip }) => {
    if (track.kind === 'video' || track.kind === 'subtitle' || track.muted || mutedTracks.value[track.kind] || clip.muted) return;
    const source = assetUrl(clip);
    if (!source) return;
    const audio = new Audio(source);
    audio.preload = 'auto';
    if (track.kind === 'voiceover') audio.dataset.linked = 'true';
    audio.volume = Math.max(0, Math.min(1, clip.gain ?? 1));
    audio.dataset.clipId = clip.clip_id;
    next.push(audio);
  });
  activeAudio.value = next;
  syncAudioClock();
}
function syncAudioClock(): void {
  activeAudio.value.forEach((audio) => {
    const found = clips.value.find(({ clip }) => clip.clip_id === audio.dataset.clipId);
    if (!found) return;
    const { clip, track } = found;
    const audible = track.kind !== 'video' && !track.muted && !mutedTracks.value[track.kind] && !clip.muted
      && currentTime.value >= clip.timeline_start_sec && currentTime.value < clipEnd(clip);
    if (!audible) { audio.pause(); return; }
    const at = clip.source_in_sec + currentTime.value - clip.timeline_start_sec;
    if (Math.abs(audio.currentTime - at) > 0.18) audio.currentTime = at;
    const fade = Math.min((clip.fade_in_sec ?? 0) > 0 ? (currentTime.value - clip.timeline_start_sec) / (clip.fade_in_sec ?? 0) : 1,
      (clip.fade_out_sec ?? 0) > 0 ? (clipEnd(clip) - currentTime.value) / (clip.fade_out_sec ?? 0) : 1);
    audio.volume = Math.max(0, Math.min(1, (clip.gain ?? 1) * fade));
    if (playing.value) void audio.play().catch(() => undefined);
  });
}
async function togglePlay(): Promise<void> {
  if (playing.value) { pause(); return; }
  if (!previewUrl.value) { pushToast(previewMode.value === 'final' ? '当前版本尚无成片' : '当前时间没有已接受的视频素材', 'info'); return; }
  playing.value = true;
  syncPreview();
  syncAudio();
}
function previewEnded(): void {
  if (previewMode.value === 'final' || currentTime.value >= duration.value - 0.08) pause();
}
function previewMetadata(): void { syncPreview(); }

let playbackTimer: ReturnType<typeof setInterval> | null = null;
function startClock(): void {
  if (playbackTimer) clearInterval(playbackTimer);
  let previous = performance.now();
  playbackTimer = setInterval(() => {
    const now = performance.now();
    if (playing.value && videoElement.value && !videoElement.value.paused) {
      const delta = Math.min(0.25, (now - previous) / 1000);
      editor.setCurrentTime(currentTime.value + delta);;
      if (currentTime.value >= duration.value) { pause(); return; }
      syncPreview();
      syncAudioClock();
    }
    previous = now;
  }, 60);
}

function selectClip(kind: EdlTrackKind, id: string): void {
  pause();
  editor.setSelectedClip(kind, id);
  inspectorTab.value = 'clip';
}
function selectClipKeyboard(event: KeyboardEvent, kind: EdlTrackKind, id: string): void {
  if (event.key !== 'Enter' && event.code !== 'Space') return;
  event.preventDefault();
  event.stopPropagation();
  selectClip(kind, id);
}
function editClip(fn: (clip: EditableClip) => void): void {
  const clip = selected.value?.clip;
  const track = selected.value?.track;
  if (!clip || !track) return;
  const draft = { ...clip };
  fn(draft);
  editor.applyEdit((current: EditableTimeline) => {
    if (draft.timeline_start_sec !== clip.timeline_start_sec) {
      if (track.kind === 'video') {
        const clips = current.tracks.find((item) => item.kind === 'video')?.clips || [];
        const ordered = [...clips].sort((a, b) => Math.abs(a.timeline_start_sec - draft.timeline_start_sec) - Math.abs(b.timeline_start_sec - draft.timeline_start_sec));
        const target = ordered.findIndex((item) => item.clip_id === clip.clip_id);
        return reorderVideo(current, clip.clip_id, Math.max(0, target));
      }
      return moveAudioClip(current, track.kind, clip.clip_id, draft.timeline_start_sec);
    }
    if (draft.source_in_sec !== clip.source_in_sec || draft.source_out_sec !== clip.source_out_sec) {
      return trimClip(current, track.kind, clip.clip_id, { source_in_sec: draft.source_in_sec, source_out_sec: draft.source_out_sec });
    }
    const patch: ClipAudioPatch = {
      gain: draft.gain,
      fade_in_sec: draft.fade_in_sec,
      fade_out_sec: draft.fade_out_sec,
      muted: draft.muted,
      native_audio: draft.native_audio,
    };
    return updateClipAudio(current, track.kind, clip.clip_id, patch);
  });
  nextTick(syncPreview);
}
function editCue(fn: (cue: EditableCue) => void): void {
  const cue = selected.value?.cue;
  if (!cue) return;
  const draft = { ...cue };
  fn(draft);
  editor.applyEdit((current: EditableTimeline) => updateCue(current, cue.cue_id, draft));
}
function removeSelectedCue(): void {
  const cue = selected.value?.cue;
  if (!cue) return;
  if (editor.applyEdit((current: EditableTimeline) => removeCue(current, cue.cue_id))) {
    editor.setSelectedClip('subtitle', null);
  }
}
function splitSelected(): void {
  const clip = selected.value?.clip;
  const track = selected.value?.track;
  if (!clip || !track) return;
  if (currentTime.value <= clip.timeline_start_sec || currentTime.value >= clipEnd(clip)) {
    pushToast('请把播放头放在选中片段内部再切分', 'info'); return;
  }
  if (editor.applyEdit((current: EditableTimeline) => splitClip(current, track.kind, clip.clip_id, currentTime.value))) {
    editor.setSelectedClip(track.kind, null);
    pushToast('已在播放头切分；关联音频与字幕按源血缘同步更新', 'success');
  }
}
async function deleteSelected(): Promise<void> {
  const clip = selected.value?.clip;
  const track = selected.value?.track;
  if (!clip || !track) return;
  if (track.kind === 'video' && !await requestConfirmation(
    '排除此片段会同时排除其源区间关联的对白、旁白和字幕。是否继续？',
    '排除视频片段',
  )) return;
  if (editor.applyEdit((current: EditableTimeline) => removeClip(current, track.kind, clip.clip_id))) {
    editor.setSelectedClip(track.kind, null);
  }
}
function moveSelected(direction: number): void {
  const clip = selected.value?.clip;
  if (!clip || selected.value?.track?.kind !== 'video') return;
  const videoClips = tracks.value.find((track) => track.kind === 'video')?.clips || [];
  const index = videoClips.findIndex((item) => item.clip_id === clip.clip_id);
  const target = index + direction;
  if (target < 0 || target >= videoClips.length) return;
  editor.applyEdit((current: EditableTimeline) => reorderVideo(current, clip.clip_id, target));
}

function applyTimelineEdit(edit: (current: EditableTimeline) => EditableTimeline): boolean {
  pause();
  const changed = editor.applyEdit(edit);
  if (changed) nextTick(syncPreview);
  return changed;
}
function toggleTrackMute(track: EditableTrack): void {
  applyTimelineEdit((current) => setTrackMuted(current, track.kind, !track.muted));
}

function pointerDown(event: PointerEvent, track: EditableTrack, clip: EditableClip, mode: 'in' | 'out' | 'move', trackIndex: number): void {
  if (busy.value || previewMode.value === 'final') return;
  event.preventDefault();
  event.stopPropagation();
  pause();
  selectClip(track.kind, clip.clip_id);
  dragState.value = { kind: track.kind, clipId: clip.clip_id, mode, startX: event.clientX,
    origin: mode === 'move' ? clip.timeline_start_sec : mode === 'in' ? clip.source_in_sec : clip.source_out_sec,
    originalIn: clip.source_in_sec, originalOut: clip.source_out_sec, trackIndex };
  (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
  window.addEventListener('pointermove', pointerMove);
  window.addEventListener('pointerup', pointerUp, { once: true });
}
function pointerMove(event: PointerEvent): void {
  const drag = dragState.value;
  if (!drag || !timeline.value) return;
  const delta = (event.clientX - drag.startX) / zoom.value;
  if (drag.mode === 'move') {
    if (drag.kind !== 'video') {
      editor.applyEdit((current: EditableTimeline) => moveAudioClip(current, drag.kind, drag.clipId, drag.origin + delta));
      return;
    }
    const ordered = tracks.value.find((track) => track.kind === 'video')?.clips || [];
    const index = ordered.findIndex((item) => item.clip_id === drag.clipId);
    const target = Math.max(0, Math.min(ordered.length - 1, index + Math.round(delta / Math.max(1, ordered[index]?.duration_sec || 1))));
    if (target !== index) {
      editor.applyEdit((current: EditableTimeline) => reorderVideo(current, drag.clipId, target));
      dragState.value = { ...drag, startX: event.clientX };
    }
    return;
  }
  editor.applyEdit((current: EditableTimeline) => trimClip(current, drag.kind, drag.clipId, drag.mode === 'in'
    ? { source_in_sec: drag.origin + delta }
    : { source_out_sec: drag.origin + delta }));
}
function pointerUp(): void {
  dragState.value = null;
  window.removeEventListener('pointermove', pointerMove);
}
function onKeydown(event: KeyboardEvent): void {
  const element = event.target as HTMLElement | null;
  if (element?.matches('input, textarea, select, [contenteditable="true"]')) return;
  if (event.code === 'Space' && element?.getAttribute('role') !== 'button' && element?.tagName !== 'BUTTON') {
    event.preventDefault();
    void togglePlay();
  }
  if (event.key === 'ArrowLeft') { event.preventDefault(); step(event.shiftKey ? -25 : -1); }
  if (event.key === 'ArrowRight') { event.preventDefault(); step(event.shiftKey ? 25 : 1); }
  if (event.key.toLowerCase() === 's' && !event.metaKey && !event.ctrlKey) { event.preventDefault(); splitSelected(); }
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'z') {
    event.preventDefault(); pause(); event.shiftKey ? editor.redo() : editor.undo();
  }
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
    event.preventDefault(); void editor.save();
  }
}

async function loadTimeline(): Promise<void> {
  pause();
  renderResultReset();
  // Read-only: an EDL is imported only by the explicit "导入分镜" action below.
  await editor.load();
  await nextTick(syncPreview);
}
function renderResultReset(): void {
  // Version state is owned by the editor; preview-only state is reset here.
  previewMode.value = 'cut';
  selectedAssetId.value = '';
}
async function reimport(): Promise<void> {
  const firstImport = !timeline.value;
  if (!firstImport && dirty.value && !await requestConfirmation(
    '当前还有未保存修改。重新导入将丢弃这些本地草稿，是否继续？',
    '放弃未保存剪辑',
  )) return;
  pause();
  // A first import is already an explicit user action; only replacing a live
  // timeline needs the extra confirmation from confirmCompile.
  await editor.compile({ confirmed: firstImport });
  await nextTick(syncPreview);
}
async function save(): Promise<void> { await editor.save(); }
async function render(): Promise<void> {
  if (dirty.value) { pushToast('请先保存剪辑，再渲染当前版本', 'info'); return; }
  pause();
  const result = await editor.render();
  if (result) {
    previewMode.value = 'final';
    emit('rendered', result);
    await nextTick(syncPreview);
  }
}
async function approve(): Promise<void> {
  const result = await editor.finalReview({ approved_by: reviewer.value.trim(), note: reviewNote.value.trim() });
  if (result) pushToast('本版成片已确认；后续剪辑会重新使终审失效', 'success');
}

// ---- Episode BGM bed: bound Film audio asset from the production snapshot ----

const productionState = ref<Record<string, unknown> | null>(null);
const bedBinding = ref(false);
async function loadProductionState(): Promise<void> {
  if (!episodeId.value) { productionState.value = null; return; }
  try {
    const snapshot = await api.production.get(episodeId.value);
    productionState.value = snapshot.state ?? null;
  } catch {
    productionState.value = null;
  }
}
const musicBed = computed<MusicBedBinding | null>(() => {
  const bed = productionState.value?.music_bed;
  if (!bed || typeof bed !== 'object') return null;
  const record = bed as Record<string, unknown>;
  const assetId = String(record.asset_id ?? '');
  return assetId ? { asset_id: assetId, gain: Number(record.gain ?? 0) } : null;
});
async function bindMusicBed(): Promise<void> {
  const id = selectedAssetId.value;
  if (!id.startsWith('fas_')) { pushToast('请选择已入库的本地音频资产', 'error'); return; }
  if (!episodeId.value || bedBinding.value) return;
  bedBinding.value = true;
  try {
    await api.production.bindMusicBed(episodeId.value, { asset_id: id, gain: audioGain.value });
    await loadProductionState();
    assetDialog.value = false;
    pushToast($tt('video.longVideoDeliveryBgmBound'), 'success');
    emit('changed');
  } catch (cause) { pushToast(cause instanceof Error ? cause.message : String(cause), 'error'); }
  finally { bedBinding.value = false; }
}

async function openAssets(kind: AudioTrackKind, purpose: 'track' | 'bed' = 'track'): Promise<void> {
  pause();
  assetTrack.value = kind;
  assetPurpose.value = purpose;
  if (purpose === 'bed') audioGain.value = musicBed.value?.gain ?? 1;
  assetDialog.value = true;
  assetLoading.value = true;
  try {
    const result = await api.gen.listAssets(null, 100, 0, { search: assetSearch.value || undefined });
    assets.value = (result.items || []).filter((asset) => asset.kind === 'audio' || String(asset.mime_type || '').startsWith('audio/'));
  } catch (cause) { pushToast(cause instanceof Error ? cause.message : String(cause), 'error'); }
  finally { assetLoading.value = false; }
}
function chooseAsset(asset: AudioAssetRow): void {
  selectedAssetId.value = String(asset.id || '');
  const metadata = asset.metadata && typeof asset.metadata === 'object' ? asset.metadata as Record<string, unknown> : {};
  audioDuration.value = Number(asset.duration_seconds || metadata.duration_sec || metadata.duration_seconds || 0);
  audioIn.value = 0;
  audioOut.value = audioDuration.value;
  audioStart.value = Math.min(currentTime.value, Math.max(0, duration.value - 0.1));
}
function assetName(asset: AudioAssetRow): string {
  return String(asset.metadata?.title || asset.metadata?.name || asset.path?.split('/').pop() || asset.id);
}
function onAssetMetadata(event: Event): void {
  const audio = event.target as HTMLAudioElement;
  if (Number.isFinite(audio.duration)) {
    audioDuration.value = audio.duration;
    if (!audioOut.value || audioOut.value > audio.duration) audioOut.value = audio.duration;
  }
}
async function uploadAudio(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  assetLoading.value = true;
  try {
    const created = await api.gen.uploadAsset(file);
    await openAssets(assetTrack.value, assetPurpose.value);
    chooseAsset(created as AudioAssetRow);
    pushToast('音频已保存为本地 Film 资产', 'success');
  } catch (cause) { pushToast(cause instanceof Error ? cause.message : String(cause), 'error'); }
  finally { assetLoading.value = false; input.value = ''; }
}
function addAudio(): void {
  const id = selectedAssetId.value;
  if (!id.startsWith('fas_')) { pushToast('请选择已入库的本地音频资产', 'error'); return; }
  if (!audioOut.value || audioOut.value <= audioIn.value) { pushToast('请先读取音频时长并设置有效源区间', 'error'); return; }
  const clip: EditableClip = {
    clip_id: nextTimelineId(timeline.value!, `audio_${assetTrack.value}`), asset_ref: id,
    timeline_start_sec: audioStart.value, duration_sec: audioOut.value - audioIn.value,
    source_in_sec: audioIn.value, source_out_sec: audioOut.value, gain: audioGain.value, muted: false,
    fade_in_sec: 0, fade_out_sec: 0,
  };
  editor.applyEdit((current: EditableTimeline) => restoreClip(current, assetTrack.value, clip));
  editor.setSelectedClip(assetTrack.value, clip.clip_id);
  assetDialog.value = false;
  pushToast('已加入本地音频；保存剪辑后生效', 'success');
}
function addSubtitle(): void {
  const id = nextTimelineId(timeline.value!, 'cue');
  const start = Math.min(currentTime.value, Math.max(0, duration.value - 0.5));
  editor.applyEdit((current: EditableTimeline) => upsertCue(current, { cue_id: id, start_sec: start, end_sec: Math.min(duration.value, start + 2), text: '新字幕' }));
  editor.setSelectedClip('subtitle', id);
  inspectorTab.value = 'clip';
}
function selectPreview(mode: 'cut' | 'final'): void {
  pause();
  previewMode.value = mode;
  nextTick(syncPreview);
}

/** Background tabs stay mounted (v-show) but must not touch the EDL until visible. */
let surfaceLoaded = false;
function markActiveSurface(): void {
  if (surfaceLoaded || !props.active || !episodeId.value) return;
  surfaceLoaded = true;
  void loadTimeline();
  void loadProductionState();
}

watch(episodeId, () => {
  surfaceLoaded = false;
  if (props.active) markActiveSurface();
});
watch(() => props.active, (active) => { if (active) markActiveSurface(); });
watch(previewUrl, () => { nextTick(syncPreview); });
watch(() => selected.value?.clip?.clip_id, (id) => { if (id && id !== lastVideoClipId.value) lastVideoClipId.value = id; });
watch(assetSearch, () => { if (assetDialog.value) void openAssets(assetTrack.value, assetPurpose.value); });
onMounted(() => { markActiveSurface(); startClock(); window.addEventListener('keydown', onKeydown); });
onBeforeUnmount(() => {
  pause();
  if (playbackTimer) clearInterval(playbackTimer);
  window.removeEventListener('keydown', onKeydown);
  window.removeEventListener('pointermove', pointerMove);
});
</script>

<template>
  <section class="final-cut" @click.self="editor.setSelectedClip('video', null)">
    <header class="cut-toolbar">
      <div class="cut-title">
        <div>
          <span class="cut-kicker">FINAL CUT / 本地六轨剪辑</span>
          <h2>剪辑成片</h2>
        </div>
        <span class="version-pill" :class="{ 'is-dirty': dirty }">{{ editorStatusLabel }}</span>
      </div>
      <div class="cut-version">
        <span>{{ historyLabel }}</span>
        <code :title="currentHash">{{ currentRef?.path || '等待服务端版本' }}</code>
        <small v-if="currentHash">{{ currentHash }}</small>
      </div>
      <div class="cut-actions" aria-label="剪辑版本操作">
        <DqButton
          size="sm"
          aria-label="撤销上一步剪辑"
          title="撤销 (⌘/Ctrl+Z)"
          :disabled="!canUndo || busy"
          @click="pause(); editor.undo()"
        >↶ 撤销</DqButton>
        <DqButton
          size="sm"
          aria-label="重做下一步剪辑"
          title="重做 (⌘/Ctrl+Shift+Z)"
          :disabled="!canRedo || busy"
          @click="pause(); editor.redo()"
        >↷ 重做</DqButton>
        <DqButton
          size="sm"
          aria-label="从分镜重新导入剪辑"
          title="以已接受镜头素材替换当前剪辑；会先请求确认"
          :disabled="busy"
          @click="reimport"
        >从分镜重新导入</DqButton>
        <DqButton
          size="sm"
          aria-label="保存当前剪辑版本"
          title="先保存，才能渲染当前剪辑"
          :loading="operation === 'saving'"
          :disabled="!dirty || busy"
          @click="save"
        >保存剪辑</DqButton>
        <DqButton
          size="sm"
          type="primary"
          aria-label="渲染已保存的当前剪辑版本"
          title="仅渲染已保存且未继续修改的版本"
          :loading="operation === 'rendering'"
          :disabled="!canRender"
          @click="render"
        >渲染当前版本</DqButton>
      </div>
    </header>

    <section class="bgm-panel">
      <div class="bgm-panel__head">
        <div><span class="cut-kicker">MUSIC BED</span><strong>{{ $tt('video.longVideoDeliveryBgmTitle') }}</strong></div>
        <DqButton
          size="sm"
          aria-label="选择本集背景音乐床"
          :disabled="!episodeId"
          @click="openAssets('music', 'bed')"
        >{{ $tt('video.longVideoDeliveryBgmBind') }}</DqButton>
      </div>
      <div v-if="musicBed" class="bgm-panel__current">
        <code>{{ musicBed.asset_id }}</code>
        <span>{{ $tt('video.longVideoDeliveryBgmGain') }} {{ musicBed.gain }}</span>
        <audio :src="`/api/assets/${encodeURIComponent(musicBed.asset_id)}/file`" controls preload="metadata" />
      </div>
      <p v-else class="muted">{{ $tt('video.longVideoDeliveryBgmUnbound') }}</p>
      <details v-if="(musicNotes ?? []).length" class="bgm-panel__notes">
        <summary>{{ $tt('video.longVideoDeliveryBgmNotes') }}</summary>
        <p v-for="row in musicNotes" :key="row.shot_id"><strong>{{ row.shot_id }}</strong> {{ row.note }}</p>
      </details>
    </section>

    <div v-if="displayError" class="cut-error" role="alert">
      <span>{{ displayError }}</span>
      <DqButton size="sm" aria-label="刷新服务端剪辑版本" @click="loadTimeline">刷新服务端版本</DqButton>
    </div>
    <details v-if="timeline?.warnings?.length" class="cut-warnings" open>
      <summary>导入提示 {{ timeline.warnings.length }} 条</summary>
      <p v-for="warning in timeline.warnings" :key="warning">{{ warning }}</p>
    </details>
    <div v-if="!timeline && !busy" class="cut-empty">
      <span class="cut-empty__icon">▦</span>
      <h3>从本集分镜建立第一版剪辑</h3>
      <p>只读取已生成的镜头视频；有多个 Take 时会等待你选定。导入后，裁剪、音频和字幕保存为独立版本，不反写上游分镜。</p>
      <DqButton
        type="primary"
        aria-label="导入分镜并建立第一版剪辑"
        :disabled="!episodeId"
        @click="reimport"
      >导入分镜并建立剪辑</DqButton>
    </div>

    <template v-if="timeline">
      <div class="cut-workspace">
        <section class="cut-preview-panel">
          <div class="cut-panel-heading">
            <div class="segmented" role="group" aria-label="预览来源">
              <button
                type="button"
                aria-label="预览当前剪辑"
                :aria-pressed="previewMode === 'cut'"
                :class="{ active: previewMode === 'cut' }"
                @click="selectPreview('cut')"
              >剪辑预览</button>
              <button
                type="button"
                aria-label="预览最终渲染成片"
                :aria-pressed="previewMode === 'final'"
                :class="{ active: previewMode === 'final' }"
                :disabled="!finalUrl"
                @click="selectPreview('final')"
              >最终成片</button>
            </div>
            <span v-if="previewMode === 'cut'" class="preview-notice">轻量预览 · 最终混音以 ffmpeg 成片为准</span>
            <span v-else class="preview-notice" :class="{ stale: renderDirty }">{{ renderDirty ? '旧成片 · 当前剪辑尚未重新渲染' : '当前渲染成片' }}</span>
          </div>
          <div class="cut-monitor">
            <video ref="videoElement" :key="previewMode" playsinline preload="auto" @loadedmetadata="previewMetadata" @ended="previewEnded" @click="togglePlay" />
            <div v-if="!previewUrl" class="monitor-empty"><span>▶</span><p>{{ previewMode === 'final' ? '渲染后可在此播放最终成片' : '此时间点没有视频，音频和字幕仍可预览' }}</p></div>
            <div v-if="previewMode === 'cut' && activeCues.length" class="subtitle-overlay">
              <p v-for="cue in activeCues" :key="cue.cue_id">{{ cue.text }}</p>
            </div>
            <span class="monitor-time">{{ timecode(currentTime) }}</span>
          </div>
          <div class="transport">
            <button type="button" class="transport-button" aria-label="回到时间线开头" title="回到开头" @click="seek(0)">|◀</button>
            <button type="button" class="transport-button" aria-label="上一帧" title="上一帧" @click="step(-1)">◀|</button>
            <button
              type="button"
              class="transport-button transport-button--play"
              :aria-label="playing ? '暂停预览' : '播放预览'"
              :title="playing ? '暂停（空格）' : '播放（空格）'"
              @click="togglePlay"
            >{{ playing ? 'Ⅱ' : '▶' }}</button>
            <button type="button" class="transport-button" aria-label="下一帧" title="下一帧" @click="step(1)">|▶</button>
            <strong>{{ timecode(currentTime) }}</strong><span>/ {{ timecode(duration) }}</span>
            <span class="transport-hint">空格播放 · S 切分 · 方向键步进</span>
          </div>
        </section>

        <aside class="cut-inspector">
          <div class="inspector-tabs" role="tablist" aria-label="剪辑检查器">
            <button
              type="button"
              role="tab"
              aria-label="片段检查器"
              :aria-selected="inspectorTab === 'clip'"
              :class="{ active: inspectorTab === 'clip' }"
              @click="inspectorTab = 'clip'"
            >片段检查器</button>
            <button
              type="button"
              role="tab"
              aria-label="输出与最终审核"
              :aria-selected="inspectorTab === 'output'"
              :class="{ active: inspectorTab === 'output' }"
              @click="inspectorTab = 'output'"
            >输出与终审</button>
          </div>
          <div v-if="inspectorTab === 'output'" class="output-panel">
            <span class="cut-kicker">LOCAL RENDER</span><h3>输出本版成片</h3>
            <p class="muted">渲染在本机使用 ffmpeg 完成，不上传剪辑决策或成片到生成供应商。</p>
            <dl class="output-specs">
              <div><dt>分辨率</dt><dd>{{ timeline.width }} × {{ timeline.height }}</dd></div>
              <div><dt>帧率</dt><dd>{{ timeline.fps }} fps</dd></div>
              <div><dt>响度</dt><dd>{{ timeline.loudness_target ?? outputInfo.loudness_target ?? '源音量' }}</dd></div>
              <div><dt>时长</dt><dd>{{ duration.toFixed(2) }} 秒</dd></div>
            </dl>
            <div class="render-state" :class="{ stale: renderDirty }">
              <strong>{{ operation === 'rendering' ? '正在本地渲染…' : renderDirty ? '当前剪辑待渲染' : renderStatus === 'rendered' ? '当前版本已渲染' : '尚无当前版本成片' }}</strong>
              <span v-if="finalAsset">{{ finalAsset.path || finalAsset.id }}</span>
              <span v-else>旧渲染会保留，不会被新剪辑覆盖。</span>
            </div>
            <DqButton
              class="full-width"
              type="primary"
              aria-label="在输出面板渲染已保存版本"
              title="渲染按钮仅在剪辑已保存且空闲时可用"
              :loading="operation === 'rendering'"
              :disabled="!canRender"
              @click="render"
            >保存版本后渲染</DqButton>
            <hr />
            <h3>最终确认</h3>
            <p class="muted">终审只接受当前已保存并完成渲染的剪辑版本。</p>
            <div v-if="finalReviewInvalid && renderResult" class="stale-warning">剪辑已变化，旧终审不能沿用。</div>
            <label class="field-label">审核人<input v-model="reviewer" placeholder="输入审核人" /></label>
            <label class="field-label">备注<textarea v-model="reviewNote" rows="3" placeholder="可选，记录本版确认意见" /></label>
            <DqButton
              class="full-width approval-button"
              type="primary"
              aria-label="确认当前已渲染版本为最终成片"
              title="仅当当前剪辑已保存、已渲染且渲染未过期时可终审"
              :loading="operation === 'reviewing'"
              :disabled="!canApprove || isFinalApproved"
              @click="approve"
            >{{ isFinalApproved ? '✓ 本版已终审' : '确认本版成片' }}</DqButton>
            <p v-if="!canApprove && !isFinalApproved" class="muted small">请先保存并渲染当前剪辑。</p>
          </div>
          <div v-else-if="selected?.clip" class="clip-inspector">
            <div class="inspector-heading"><span class="cut-kicker">{{ selected.track?.kind.toUpperCase() }}</span><button
              type="button"
              class="icon-button"
              aria-label="取消选择当前片段"
              title="取消选择"
              @click="editor.setSelectedClip(selected.track!.kind, null)"
            >×</button></div>
            <h3>{{ selected.clip.take_ref || selected.clip.lineage_refs?.[0] || selected.clip.clip_id }}</h3>
            <p v-if="selectedSource" class="source-lineage">{{ selectedSource }}</p>
            <code class="asset-id">{{ selected.clip.asset_ref }}</code>
            <div class="field-grid">
              <label class="field-label">时间线开始 (秒)<input type="number" min="0" step="0.04" :value="selected.clip.timeline_start_sec" @change="editClip((clip) => { clip.timeline_start_sec = Number(($event.target as HTMLInputElement).value) })" /></label>
              <label class="field-label">时间线结束 (秒)<input type="number" :value="clipEnd(selected.clip).toFixed(2)" disabled /></label>
              <label class="field-label">源入点 (秒)<input type="number" min="0" step="0.04" :value="selected.clip.source_in_sec" @change="editClip((clip) => { clip.source_in_sec = Number(($event.target as HTMLInputElement).value) })" /></label>
              <label class="field-label">源出点 (秒)<input type="number" min="0" step="0.04" :value="selected.clip.source_out_sec" @change="editClip((clip) => { clip.source_out_sec = Number(($event.target as HTMLInputElement).value) })" /></label>
              <label class="field-label">音量增益<input type="number" min="0" max="8" step="0.05" :value="selected.clip.gain ?? 1" @change="editClip((clip) => { clip.gain = Number(($event.target as HTMLInputElement).value) })" /></label>
              <label class="field-label">片段时长<input :value="`${selected.clip.duration_sec.toFixed(2)} 秒`" disabled /></label>
              <label class="field-label">淡入 (秒)<input type="number" min="0" step="0.1" :value="selected.clip.fade_in_sec" @change="editClip((clip) => { clip.fade_in_sec = Number(($event.target as HTMLInputElement).value) })" /></label>
              <label class="field-label">淡出 (秒)<input type="number" min="0" step="0.1" :value="selected.clip.fade_out_sec" @change="editClip((clip) => { clip.fade_out_sec = Number(($event.target as HTMLInputElement).value) })" /></label>
            </div>
            <label class="check-field"><input type="checkbox" :checked="selected.clip.muted" @change="editClip((clip) => { clip.muted = ($event.target as HTMLInputElement).checked })" /> 片段静音</label>
            <label v-if="selected.track?.kind === 'video'" class="check-field"><input type="checkbox" :checked="selected.clip.native_audio" @change="editClip((clip) => { clip.native_audio = ($event.target as HTMLInputElement).checked })" /> 启用 Take 原声</label>
            <div class="inspector-actions">
              <DqButton size="sm" aria-label="在播放头位置切分选中片段" title="将播放头置于片段内部后切分" @click="splitSelected">在播放头切分</DqButton>
              <template v-if="selected.track?.kind === 'video'">
                <DqButton size="sm" aria-label="将选中视频片段前移" title="调整视频片段顺序" @click="moveSelected(-1)">← 前移</DqButton>
                <DqButton size="sm" aria-label="将选中视频片段后移" title="调整视频片段顺序" @click="moveSelected(1)">后移 →</DqButton>
              </template>
              <DqButton size="sm" type="danger" aria-label="从时间线排除选中片段" @click="deleteSelected">排除片段</DqButton>
            </div>
          </div>
          <div v-else-if="selected?.cue" class="clip-inspector">
            <span class="cut-kicker">SUBTITLE CUE</span><h3>字幕编辑</h3>
            <label class="field-label">字幕文本<textarea :value="selected.cue.text" rows="5" @change="editCue((cue) => { cue.text = ($event.target as HTMLTextAreaElement).value })" /></label>
            <div class="field-grid">
              <label class="field-label">开始 (秒)<input type="number" min="0" step="0.04" :value="selected.cue.start_sec" @change="editCue((cue) => { cue.start_sec = Number(($event.target as HTMLInputElement).value) })" /></label>
              <label class="field-label">结束 (秒)<input type="number" min="0" step="0.04" :value="selected.cue.end_sec" @change="editCue((cue) => { cue.end_sec = Number(($event.target as HTMLInputElement).value) })" /></label>
            </div>
            <DqButton class="full-width" type="danger" aria-label="删除选中字幕" @click="removeSelectedCue">删除字幕</DqButton>
          </div>
          <div v-else class="inspector-empty"><span>⌁</span><h3>选择一个片段或字幕</h3><p>查看镜头组 / 镜头 / Take 血缘，精确调整源区间、时间线位置、音量、淡入淡出和原声。</p><DqButton size="sm" aria-label="在播放头添加字幕" @click="addSubtitle">＋ 在播放头添加字幕</DqButton></div>
        </aside>
      </div>

      <section class="timeline-panel">
        <div class="timeline-heading">
          <div><span class="cut-kicker">TIMELINE</span><strong>六轨剪辑</strong></div>
          <div class="timeline-tools">
            <DqButton size="sm" aria-label="切分选中的时间线片段" title="在播放头切分选中片段" :disabled="!selected?.clip" @click="splitSelected">切分</DqButton>
            <DqButton size="sm" aria-label="在播放头添加字幕" @click="addSubtitle">＋ 字幕</DqButton>
            <label class="timeline-zoom">
              <span>缩放</span>
              <input v-model.number="zoom" aria-label="时间线每秒像素缩放" title="调整时间线缩放" type="range" min="12" max="140" step="2" />
              <output>{{ zoom }} px/s</output>
            </label>
          </div>
        </div>
        <div ref="timelineElement" class="timeline-scroll">
          <div class="timeline-canvas" :style="{ width: `calc(${timelineWidth}px + var(--track-label-width))` }">
            <div class="timeline-ruler-row"><div class="track-label ruler-label">{{ timeline.fps }} fps</div><div class="timeline-ruler" @mousedown="seekEvent"><span v-for="tick in Math.ceil(duration / 2) + 1" :key="tick" class="ruler-tick" :style="{ left: `${(tick - 1) * 2 * zoom}px` }">{{ timecode((tick - 1) * 2) }}</span></div></div>
            <div v-for="(track, trackIndex) in tracks" :key="track.kind" class="timeline-track" :style="{ height: `${trackHeight(track.kind)}px` }">
              <div class="track-label">
                <strong>{{ { video: '视频', dialogue: '对白', voiceover: '旁白', ambience: '环境', music: '音乐', subtitle: '字幕' }[track.kind] }}</strong>
                <small>{{ track.kind === 'subtitle' ? `${track.cues?.length || 0} cues` : `${track.clips?.length || 0} clips` }}</small>
                <button
                  v-if="track.kind !== 'video' && track.kind !== 'subtitle'"
                  type="button"
                  class="track-add"
                  :aria-label="`向${audioTrackLabels[track.kind]}轨添加本地音频`"
                  title="添加本地音频"
                  @click="openAssets(track.kind)"
                >＋</button>
                <button
                  v-if="track.kind !== 'subtitle'"
                  type="button"
                  class="track-mute"
                  :class="{ muted: track.muted }"
                  :aria-label="track.muted ? '取消当前轨道静音' : '将当前轨道静音'"
                  :aria-pressed="Boolean(track.muted)"
                  :title="track.muted ? '取消轨道静音' : '轨道静音（保存到服务端）'"
                  @click="toggleTrackMute(track)"
                >{{ track.muted ? 'M✓' : 'M' }}</button>
              </div>
              <div class="track-lane" :class="`lane--${track.kind}`" :style="{ width: `${timelineWidth}px` }" @mousedown="seekEvent">
                <template v-if="track.kind === 'subtitle'">
                  <button
                    v-for="cue in track.cues"
                    :key="cue.cue_id"
                    type="button"
                    class="timeline-clip cue-clip"
                    :class="{ selected: selectedClip?.kind === track.kind && selectedClip.clipId === cue.cue_id }"
                    :style="{ left: `${cue.start_sec * zoom}px`, width: `${Math.max(8, (cue.end_sec - cue.start_sec) * zoom)}px` }"
                    :aria-label="`选择字幕：${cue.text}`"
                    :title="`${cue.text} · ${cue.start_sec.toFixed(2)}–${cue.end_sec.toFixed(2)} 秒`"
                    @mousedown.stop
                    @click="selectClip(track.kind, cue.cue_id)"
                  ><span>{{ cue.text }}</span></button>
                </template>
                <div
                  v-for="clip in track.clips"
                  v-else
                  :key="clip.clip_id"
                  class="timeline-clip"
                  :class="[{ selected: selectedClip?.kind === track.kind && selectedClip.clipId === clip.clip_id, muted: clip.muted }, `clip--${track.kind}`]"
                  :style="{ left: `${clipLeft(clip)}px`, width: `${clipWidth(clip)}px` }"
                  role="button"
                  tabindex="0"
                  :aria-label="`选择${audioTrackLabels[track.kind] || '视频'}片段：${clip.take_ref || clip.asset_ref || clip.clip_id}`"
                  :aria-pressed="selectedClip?.kind === track.kind && selectedClip.clipId === clip.clip_id"
                  title="选择片段；Enter 或空格打开检查器，数值字段可精确编辑"
                  @mousedown="pointerDown($event as PointerEvent, track, clip, 'move', trackIndex)"
                  @click="selectClip(track.kind, clip.clip_id)"
                  @keydown="selectClipKeyboard($event, track.kind, clip.clip_id)"
                >
                  <button
                    type="button"
                    class="clip-handle clip-handle--left"
                    aria-label="拖动裁剪片段源入点；也可在检查器中输入数值"
                    title="拖动裁剪源入点；精确数值请在检查器编辑"
                    tabindex="-1"
                    @mousedown="pointerDown($event as PointerEvent, track, clip, 'in', trackIndex)"
                  />
                  <div class="clip-content">
                    <strong>{{ track.kind === 'video' ? clip.take_ref || clip.lineage_refs?.[0] || clip.clip_id : clip.asset_ref }}</strong>
                    <span>{{ clip.duration_sec.toFixed(1) }}s · in {{ clip.source_in_sec.toFixed(1) }}</span>
                    <i v-if="(clip.gain ?? 1) !== 1">{{ (clip.gain ?? 1).toFixed(2) }}×</i>
                  </div>
                  <button
                    type="button"
                    class="clip-handle clip-handle--right"
                    aria-label="拖动裁剪片段源出点；也可在检查器中输入数值"
                    title="拖动裁剪源出点；精确数值请在检查器编辑"
                    tabindex="-1"
                    @mousedown="pointerDown($event as PointerEvent, track, clip, 'out', trackIndex)"
                  />
                </div>
              </div>
            </div>
            <div class="timeline-playhead" :style="{ left: `calc(var(--track-label-width) + ${currentTime * zoom}px)` }"><span>{{ timecode(currentTime) }}</span></div>
          </div>
        </div>
        <div class="timeline-footer"><span>拖动视频片段调整顺序 · 拖动片段两侧裁剪源区间 · 播放头位置切分</span><span>{{ clips.length }} 个媒体片段 · {{ tracks.find((track) => track.kind === 'subtitle')?.cues?.length || 0 }} 条字幕</span></div>
      </section>
    </template>

    <DqDialog
      v-model:open="assetDialog"
      class="asset-modal"
      :title="assetPurpose === 'bed' ? $tt('video.longVideoDeliveryBgmDialogTitle') : `加入${audioTrackLabels[assetTrack]}轨`"
      width="min(880px, 96vw)"
      variant="solid"
      destroy-on-close
    >
      <div class="asset-dialog-content">
        <span class="cut-kicker">FILM ASSETS / AUDIO · 本地资产</span>
        <div class="asset-search">
          <label class="sr-only" for="delivery-asset-search">搜索本地音频资产</label>
          <input id="delivery-asset-search" v-model="assetSearch" placeholder="搜索本地音频资产" />
          <DqButton size="sm" aria-label="上传本地音频到 Film 资产库" :loading="assetLoading" @click="uploadInput?.click()">上传本地音频</DqButton>
          <input ref="uploadInput" type="file" accept="audio/*" hidden @change="uploadAudio" />
        </div>
        <div class="asset-picker-body">
          <div class="asset-list" role="listbox" aria-label="本地音频资产">
            <button
              v-for="asset in filteredAssets"
              :key="String(asset.id || '')"
              type="button"
              role="option"
              :aria-selected="selectedAssetId === String(asset.id || '')"
              :class="{ active: selectedAssetId === String(asset.id || '') }"
              :aria-label="`选择音频 ${assetName(asset)}`"
              @click="chooseAsset(asset)"
            >
              <strong>{{ assetName(asset) }}</strong>
              <span>{{ asset.id }}</span>
              <small>{{ Number(asset.duration_seconds || 0).toFixed(1) }}s · {{ asset.kind || 'audio' }}</small>
            </button>
            <p v-if="!assetLoading && !filteredAssets.length" class="muted">没有匹配的音频，请上传本地文件。</p>
          </div>
          <div class="asset-settings">
            <template v-if="selectedAsset">
              <strong>{{ assetName(selectedAsset) }}</strong>
              <audio :src="assetUrl(selectedAsset)" controls preload="metadata" @loadedmetadata="onAssetMetadata" />
              <div class="field-grid">
                <template v-if="assetPurpose === 'track'">
                  <label class="field-label">时间线位置 (秒)<input v-model.number="audioStart" type="number" min="0" step="0.1" /></label>
                  <label class="field-label">源入点 (秒)<input v-model.number="audioIn" type="number" min="0" step="0.1" /></label>
                  <label class="field-label">源出点 (秒)<input v-model.number="audioOut" type="number" min="0" :max="audioDuration || undefined" step="0.1" /></label>
                </template>
                <label class="field-label">{{ assetPurpose === 'bed' ? $tt('video.longVideoDeliveryBgmGain') : '音量增益' }}<input v-model.number="audioGain" type="number" min="0" max="8" step="0.05" /></label>
              </div>
              <p v-if="assetPurpose === 'track'" class="muted small">使用本地媒体探测时长 {{ audioDuration.toFixed(2) }}s，不猜测可裁剪范围。</p>
              <DqButton
                v-if="assetPurpose === 'bed'"
                class="full-width"
                type="primary"
                aria-label="绑定选中的背景音乐床"
                :loading="bedBinding"
                @click="bindMusicBed"
              >{{ $tt('video.longVideoDeliveryBgmConfirm') }}</DqButton>
              <DqButton v-else class="full-width" type="primary" aria-label="将选中音频插入时间线" @click="addAudio">插入时间线</DqButton>
            </template>
            <p v-else class="muted">选择音频后设置源入出点和时间线位置。</p>
          </div>
        </div>
      </div>
    </DqDialog>
  </section>
</template>

<style scoped>
.final-cut {
  --dq-text: var(--dq-label-primary);
  --dq-text-secondary: var(--dq-label-secondary);
  --dq-text-tertiary: var(--dq-label-tertiary);
  --dq-surface: var(--dq-bg-base);
  --dq-surface-hover: var(--dq-fill-control-hover);
  --dq-bg: var(--dq-bg-base);
  --dq-bg-inset: var(--dq-surface-inset);
  --dq-accent-soft: var(--dq-accent-tint);
  --dq-success-bg: var(--dq-success-surface, var(--dq-accent-tint));
  --dq-warning-bg: var(--dq-warning-surface, var(--dq-fill-muted-control));
  --dq-font-mono: var(--dq-font-family-mono, monospace);
  --cut-border: var(--dq-border);
  display: grid;
  gap: 16px;
  min-width: 0;
  color: var(--dq-text);
}
.cut-toolbar, .cut-panel-heading, .timeline-heading, .transport, .inspector-heading, .asset-modal > header { display: flex; align-items: center; gap: 12px; }
.cut-toolbar { flex-wrap: wrap; padding: 14px 16px; border: 1px solid var(--cut-border); border-radius: var(--film-radius-sm); background: var(--dq-surface); }
.cut-title { display: flex; align-items: center; gap: 10px; }.cut-title h2 { margin: 0; font-size: var(--film-text-xl); }.cut-kicker { display: block; color: var(--dq-text-tertiary); font: 600 var(--film-text-2xs)/1.4 var(--dq-font-mono); letter-spacing: .09em; }.cut-title .cut-kicker { position: absolute; transform: translateY(-23px); }
.cut-version { display: grid; gap: 2px; margin-right: auto; font-size: var(--film-text-sm); color: var(--dq-text-secondary); }.cut-version code { max-width: 250px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--film-text-sm); }.cut-version small { color: var(--dq-text-tertiary); }
.cut-actions { display: flex; gap: 6px; flex-wrap: wrap; }.full-width { width: 100%; }.version-pill { padding: 3px 7px; border-radius: var(--film-radius-sm); background: var(--dq-success-bg); color: var(--dq-success); font-size: var(--film-text-sm); }.version-pill.is-dirty { color: var(--dq-warning); background: var(--dq-warning-bg); }
.cut-warnings { margin: 0; padding: 8px 14px; border: 1px solid var(--film-line); border-radius: 8px; color: var(--dq-label-secondary); font-size: var(--film-text-sm); }
.cut-warnings p { margin: 4px 0 0; }
.cut-error { padding: 12px; border: 1px solid var(--dq-danger); border-radius: var(--film-radius-sm); color: var(--dq-danger); font-size: var(--film-text-sm); }.cut-error button { float: right; }.cut-empty { padding: 60px 24px; text-align: center; border: 1px dashed var(--dq-border); border-radius: var(--film-radius-sm); }.cut-empty__icon { font-size: var(--film-text-display); color: var(--dq-accent); }.cut-empty h3 { margin-bottom: 8px; }.cut-empty p { max-width: 600px; margin: 0 auto 22px; color: var(--dq-text-secondary); font-size: var(--film-text-sm); line-height: 1.7; }
.cut-workspace { display: grid; grid-template-columns: minmax(0, 1fr) 330px; gap: 12px; }.cut-preview-panel, .cut-inspector, .timeline-panel { border: 1px solid var(--cut-border); border-radius: var(--film-radius-sm); background: var(--dq-surface); overflow: hidden; }.cut-panel-heading { justify-content: space-between; padding: 9px 12px; }.segmented { display: flex; padding: 2px; background: var(--dq-bg-inset); border-radius: var(--film-radius-xs); }.segmented button { border: 0; border-radius: var(--film-radius-xs); padding: 5px 10px; color: var(--dq-text-secondary); background: transparent; font-size: var(--film-text-sm); cursor: pointer; }.segmented button.active { background: var(--dq-surface); color: var(--dq-text); box-shadow: var(--dq-shadow-sm); }.segmented button:disabled { opacity: .35; }.preview-notice { font-size: var(--film-text-sm); color: var(--dq-text-tertiary); }.preview-notice.stale { color: var(--dq-warning); }
.cut-monitor { position: relative; display: grid; place-items: center; aspect-ratio: 16/9; max-height: 460px; background: #111216; overflow: hidden; }.cut-monitor video { width: 100%; height: 100%; object-fit: contain; }.monitor-empty { position: absolute; inset: 0; display: grid; place-content: center; text-align: center; color: #8a8d96; pointer-events: none; }.monitor-empty span { font-size: var(--film-text-2xl); }.monitor-empty p { font-size: var(--film-text-sm); }.subtitle-overlay { position: absolute; left: 10%; right: 10%; bottom: 8%; text-align: center; pointer-events: none; }.subtitle-overlay p { display: inline-block; margin: 2px; padding: 3px 8px; border-radius: var(--film-radius-xs); color: var(--film-on-accent); background: #000b; font-size: clamp(12px, 2vw, 22px); line-height: 1.5; text-shadow: 0 1px 3px #000; }.monitor-time { position: absolute; top: 10px; right: 12px; padding: 3px 6px; color: #ddd; background: #0008; font: var(--film-text-xs) var(--dq-font-mono); }
.transport { padding: 10px 14px; }.transport-button { width: 30px; height: 30px; border: 1px solid transparent; border-radius: var(--film-radius-xs); background: transparent; color: var(--dq-text); cursor: pointer; }.transport-button:hover { background: var(--dq-surface-hover); }.transport-button--play { border-color: var(--dq-border); background: var(--dq-surface-hover); }.transport strong, .transport > span { font: var(--film-text-xs) var(--dq-font-mono); }.transport > span { color: var(--dq-text-tertiary); }.transport .transport-hint { margin-left: auto; font-family: inherit; font-size: var(--film-text-sm); }
.inspector-tabs { display: flex; border-bottom: 1px solid var(--cut-border); }.inspector-tabs button { flex: 1; border: 0; border-bottom: 2px solid transparent; padding: 11px 8px; background: transparent; color: var(--dq-text-secondary); font-size: var(--film-text-sm); cursor: pointer; }.inspector-tabs button.active { color: var(--dq-accent); border-bottom-color: var(--dq-accent); }.clip-inspector, .output-panel { display: grid; gap: 12px; padding: 16px; max-height: 530px; overflow: auto; }.clip-inspector h3, .output-panel h3 { margin: 0; font-size: var(--film-text); word-break: break-word; }.source-lineage { margin: -5px 0 0; color: var(--dq-accent); font-size: var(--film-text-sm); }.asset-id { font-size: var(--film-text-sm); color: var(--dq-text-tertiary); word-break: break-all; }.field-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }.field-label { display: grid; gap: 5px; color: var(--dq-text-secondary); font-size: var(--film-text-sm); }.field-label input, .field-label textarea, .asset-search input { width: 100%; min-width: 0; padding: 7px 8px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); background: var(--dq-bg); color: var(--dq-text); font: var(--film-text-xs) var(--dq-font-mono); box-sizing: border-box; }.field-label textarea { font-family: inherit; resize: vertical; }.field-label input:disabled { opacity: .6; }.check-field { display: flex; align-items: center; gap: 8px; font-size: var(--film-text-sm); }.inspector-actions { display: flex; flex-wrap: wrap; gap: 6px; }.inspector-empty { display: grid; place-items: center; align-content: center; min-height: 290px; padding: 26px; text-align: center; }.inspector-empty > span { font-size: var(--film-text-3xl); color: var(--dq-text-tertiary); }.inspector-empty h3 { margin: 10px 0 0; font-size: var(--film-text); }.inspector-empty p { color: var(--dq-text-secondary); font-size: var(--film-text-sm); line-height: 1.6; }.icon-button { border: 0; background: none; color: var(--dq-text-secondary); font-size: var(--film-text-xl); cursor: pointer; }.inspector-heading { justify-content: space-between; }.muted { color: var(--dq-text-secondary); font-size: var(--film-text-sm); line-height: 1.6; }.small { font-size: var(--film-text-sm); }.output-specs { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; margin: 0; }.output-specs div { display: grid; gap: 4px; padding: 8px; background: var(--dq-bg-inset); border-radius: var(--film-radius-xs); }.output-specs dt { font-size: var(--film-text-sm); color: var(--dq-text-tertiary); }.output-specs dd { margin: 0; font: var(--film-text-xs) var(--dq-font-mono); }.render-state { display: grid; gap: 5px; padding: 10px; border-left: 2px solid var(--dq-success); background: var(--dq-success-bg); font-size: var(--film-text-sm); }.render-state.stale { border-color: var(--dq-warning); background: var(--dq-warning-bg); }.render-state span { color: var(--dq-text-secondary); word-break: break-all; }.output-panel hr { width: 100%; border: 0; border-top: 1px solid var(--cut-border); }.stale-warning { padding: 8px; background: var(--dq-warning-bg); color: var(--dq-warning); font-size: var(--film-text-sm); }
.timeline-heading { justify-content: space-between; padding: 10px 14px; }.timeline-heading > div:first-child { display: flex; gap: 10px; align-items: center; }.timeline-heading strong { font-size: var(--film-text-sm); }.timeline-tools { display: flex; align-items: center; gap: 8px; font-size: var(--film-text-sm); color: var(--dq-text-secondary); }.timeline-tools input { width: 90px; }.timeline-scroll { max-width: 100%; overflow: auto; border-top: 1px solid var(--cut-border); border-bottom: 1px solid var(--cut-border); background: var(--dq-bg-inset); }.timeline-canvas { position: relative; min-width: 100%; padding-bottom: 8px; }.timeline-ruler-row, .timeline-track { display: flex; }.track-label { position: sticky; left: 0; z-index: 4; flex: 0 0 168px; width: 168px; box-sizing: border-box; padding: 7px 10px; border-right: 1px solid var(--cut-border); border-bottom: 1px solid var(--cut-border); background: var(--dq-surface); }.track-label strong { display: block; font-size: var(--film-text-sm); }.track-label small { color: var(--dq-text-tertiary); font-size: var(--film-text-sm); }.ruler-label { height: 28px; padding-top: 8px; color: var(--dq-text-tertiary); font: var(--film-text-xs) var(--dq-font-mono); }.timeline-ruler { position: relative; height: 28px; border-bottom: 1px solid var(--cut-border); cursor: crosshair; }.ruler-tick { position: absolute; top: 0; bottom: 0; padding: 5px 0 0 5px; border-left: 1px solid var(--dq-border); color: var(--dq-text-tertiary); font: var(--film-text-xs) var(--dq-font-mono); }.track-lane { position: relative; flex: 0 0 auto; border-bottom: 1px solid var(--cut-border); background-image: repeating-linear-gradient(90deg, transparent, transparent calc(v-bind(zoom) * 1px - 1px), color-mix(in srgb, var(--dq-border) 45%, transparent) calc(v-bind(zoom) * 1px)); }.track-add, .track-mute { position: absolute; right: 8px; top: 5px; width: 19px; height: 18px; padding: 0; border: 1px solid var(--dq-border); border-radius: var(--film-radius-xs); background: var(--dq-bg); color: var(--dq-text-secondary); font-size: var(--film-text-sm); cursor: pointer; }.track-mute { top: 25px; }.track-mute.muted { color: var(--dq-danger); border-color: var(--dq-danger); }.timeline-clip { position: absolute; top: 5px; bottom: 5px; min-width: 8px; display: flex; padding: 0; border: 1px solid color-mix(in srgb, var(--dq-accent) 65%, var(--dq-border)); border-radius: var(--film-radius-xs); background: color-mix(in srgb, var(--dq-accent) 17%, var(--dq-surface)); color: var(--dq-text); overflow: hidden; cursor: grab; text-align: left; }.timeline-clip.selected { border-color: var(--dq-accent); box-shadow: 0 0 0 2px color-mix(in srgb, var(--dq-accent) 35%, transparent); z-index: 2; }.timeline-clip.muted { opacity: .5; }.clip--video { top: 5px; background: color-mix(in srgb, #577ba7 27%, var(--dq-surface)); }.clip--dialogue { background: color-mix(in srgb, #779b76 25%, var(--dq-surface)); }.clip--voiceover { background: color-mix(in srgb, #9d7d54 25%, var(--dq-surface)); }.clip--ambience { background: color-mix(in srgb, #588f91 22%, var(--dq-surface)); }.clip--music { background: color-mix(in srgb, #8b709d 23%, var(--dq-surface)); }.clip-content { display: grid; align-content: center; gap: 3px; min-width: 0; padding: 4px 9px; pointer-events: none; }.clip-content strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--film-text-sm); }.clip-content span, .clip-content i { color: var(--dq-text-secondary); font: var(--film-text-xs) var(--dq-font-mono); white-space: nowrap; }.clip-handle { flex: 0 0 5px; align-self: stretch; padding: 0; border: 0; background: color-mix(in srgb, var(--dq-accent) 50%, transparent); cursor: ew-resize; opacity: .35; }.timeline-clip:hover .clip-handle, .timeline-clip.selected .clip-handle { opacity: 1; }.cue-clip { display: block; padding: 5px 8px; border-color: #a38c50; background: color-mix(in srgb, #c5a75a 22%, var(--dq-surface)); cursor: pointer; }.cue-clip span { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--film-text-sm); }.timeline-playhead { position: absolute; z-index: 5; top: 0; bottom: 0; width: 1px; background: var(--dq-danger); pointer-events: none; }.timeline-playhead > span { position: absolute; top: 2px; left: -25px; width: 54px; padding: 2px; text-align: center; background: var(--dq-danger); color: var(--film-on-accent); font: var(--film-text-xs) var(--dq-font-mono); }.timeline-footer { display: flex; justify-content: space-between; padding: 8px 12px; color: var(--dq-text-tertiary); font-size: var(--film-text-sm); }
.asset-modal-backdrop { position: fixed; z-index: 100; inset: 0; display: grid; place-items: center; padding: 24px; background: #0008; }.asset-modal { width: min(850px, 100%); max-height: 90vh; overflow: auto; border: 1px solid var(--dq-border); border-radius: var(--film-radius-md); background: var(--dq-surface); box-shadow: var(--dq-shadow-lg); }.asset-modal > header { justify-content: space-between; padding: 18px; border-bottom: 1px solid var(--cut-border); }.asset-modal h3 { margin: 4px 0 0; }.asset-search { display: flex; gap: 10px; padding: 12px 18px; }.asset-search input { flex: 1; }.asset-picker-body { display: grid; grid-template-columns: 1fr 1fr; gap: 18px; padding: 0 18px 18px; }.asset-list { display: grid; gap: 5px; max-height: 400px; overflow: auto; }.asset-list button { display: grid; gap: 4px; padding: 10px; border: 1px solid var(--cut-border); border-radius: var(--film-radius-xs); background: transparent; color: var(--dq-text); text-align: left; cursor: pointer; }.asset-list button.active { border-color: var(--dq-accent); background: var(--dq-accent-soft); }.asset-list strong { font-size: var(--film-text-sm); }.asset-list span, .asset-list small { color: var(--dq-text-tertiary); font-size: var(--film-text-sm); word-break: break-all; }.asset-settings { display: grid; align-content: start; gap: 14px; padding: 14px; background: var(--dq-bg-inset); border-radius: var(--film-radius-xs); }.asset-settings audio { width: 100%; }
.bgm-panel { display: grid; gap: 8px; padding: 12px 16px; border: 1px solid var(--cut-border); border-radius: var(--film-radius-sm); background: var(--dq-surface); }
.bgm-panel__head { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.bgm-panel__head strong { font-size: var(--film-text-sm); }
.bgm-panel__current { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; font-size: var(--film-text-sm); color: var(--dq-text-secondary); }
.bgm-panel__current code { font-size: var(--film-text-sm); word-break: break-all; }
.bgm-panel__current audio { height: 32px; max-width: 320px; }
.bgm-panel__notes summary { cursor: pointer; font-size: var(--film-text-sm); color: var(--dq-text-secondary); }
.bgm-panel__notes p { margin: 6px 0 0; font-size: var(--film-text-sm); line-height: 1.6; color: var(--dq-text-secondary); }
.bgm-panel__notes strong { margin-right: 6px; color: var(--dq-text); }
@media (max-width: 1050px) { .cut-workspace { grid-template-columns: minmax(0, 1fr) 280px; }.cut-version { display: none; }.transport-hint { display: none; } }
@media (max-width: 760px) { .cut-workspace { grid-template-columns: 1fr; }.cut-inspector { max-height: none; }.clip-inspector, .output-panel { max-height: none; }.cut-toolbar { align-items: flex-start; }.cut-title .cut-kicker { position: static; transform: none; }.cut-title { flex-wrap: wrap; }.cut-actions { width: 100%; }.cut-actions :deep(.dq-btn) { flex: 1; }.timeline-heading { align-items: flex-start; flex-direction: column; }.timeline-tools { flex-wrap: wrap; }.asset-picker-body { grid-template-columns: 1fr; }.timeline-footer { gap: 8px; flex-direction: column; }.track-label { flex-basis: 112px; width: 112px; }.timeline-playhead { margin-left: -56px; }.preview-notice { display: none; } }
@media (prefers-reduced-motion: reduce) { * { scroll-behavior: auto !important; } }
</style>
