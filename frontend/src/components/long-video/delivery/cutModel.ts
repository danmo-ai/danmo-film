import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { EditableClip, EditableTimeline } from '@/utils/longVideoTimelineEdit';

/** What one shot group is about, for labelling its footage. */
export interface CutGroupInfo {
  title: string;
  scene: string;
  stillAssetId?: string;
}

export interface CutClipView {
  clip: EditableClip;
  index: number;
  groupId: string;
  title: string;
  scene: string;
  stillAssetId: string;
  lines: number;
}

export function useCopy() {
  const { locale } = useI18n();
  const zh = computed(() => locale.value.startsWith('zh'));
  return (cn: string, en: string) => (zh.value ? cn : en);
}

export const assetUrl = (id: string) => `/api/assets/${encodeURIComponent(id)}/file`;

export function timecode(seconds: number): string {
  const safe = Math.max(0, Number(seconds) || 0);
  const minutes = Math.floor(safe / 60);
  return `${String(minutes).padStart(2, '0')}:${(safe % 60).toFixed(1).padStart(4, '0')}`;
}

export const clipEnd = (clip: EditableClip) => clip.timeline_start_sec + clip.duration_sec;

export const groupIdOf = (clip: EditableClip) => clip.group_id || clip.clip_id.replace(/^clip_/, '');

/** 0..1 envelope from a clip's fades at `sec` on the episode clock. */
export function fadeAt(clip: EditableClip, sec: number): number {
  const into = sec - clip.timeline_start_sec;
  const left = clipEnd(clip) - sec;
  const fadeIn = clip.fade_in_sec ? into / clip.fade_in_sec : 1;
  const fadeOut = clip.fade_out_sec ? left / clip.fade_out_sec : 1;
  return Math.max(0, Math.min(1, fadeIn, fadeOut));
}

export function videoViews(
  timeline: EditableTimeline,
  groups: Record<string, CutGroupInfo>,
): CutClipView[] {
  const clips = timeline.tracks.find((track) => track.kind === 'video')?.clips ?? [];
  const cues = timeline.tracks.find((track) => track.kind === 'subtitle')?.cues ?? [];
  return clips.map((clip, index) => {
    const groupId = groupIdOf(clip);
    const info = groups[groupId];
    return {
      clip,
      index,
      groupId,
      title: info?.title || groupId,
      scene: info?.scene || '',
      stillAssetId: info?.stillAssetId || '',
      lines: cues.filter((cue) => cue.start_sec >= clip.timeline_start_sec && cue.start_sec < clipEnd(clip)).length,
    };
  });
}
