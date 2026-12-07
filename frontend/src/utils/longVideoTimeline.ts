/**
 * Build edit timeline + render manifests from selected shot takes.
 */

import type {
  EpisodeContinuityBridge,
  EpisodeExitState,
  LongVideoGenerationAttempt,
  LongVideoEpisodeState,
  LongVideoRenderManifest,
  LongVideoTimeline,
  LongVideoTimelineClip,
  LongVideoTimelineTrack,
} from '@/types';

function newId(prefix: string): string {
  return `${prefix}${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 7)}`;
}

/** Build a video track from shot order using selected (or latest) segment takes. */
export function buildTimelineFromShots(
  episode: Pick<LongVideoEpisodeState, 'shots' | 'timeline'>,
): LongVideoTimeline {
  const clips: LongVideoTimelineClip[] = [];
  for (let i = 0; i < (episode.shots ?? []).length; i++) {
    const shot = episode.shots[i]!;
    const selectedTake =
      (shot.segment_takes ?? []).find((t) => t.take_id === shot.selected_segment_take_id)
      || (shot.segment_takes ?? []).find((t) => t.selected)
      || (shot.segment_takes ?? [])[Math.max(0, (shot.segment_takes ?? []).length - 1)];
    const assetId = selectedTake?.asset_id || shot.segment_asset_id;
    if (!assetId) continue;
    clips.push({
      clip_id: newId('clip_'),
      shot_id: shot.id,
      take_id: selectedTake?.take_id,
      asset_id: assetId,
      order: clips.length,
      trim_in_sec: 0,
      volume: 1,
    });
  }
  const video: LongVideoTimelineTrack = {
    track_id: 'video_main',
    kind: 'video',
    clips,
  };
  const dialogue: LongVideoTimelineTrack = {
    track_id: 'dialogue_main',
    kind: 'dialogue',
    clips: [],
  };
  const music: LongVideoTimelineTrack = {
    track_id: 'music_main',
    kind: 'music',
    clips: [],
  };
  const subtitle: LongVideoTimelineTrack = {
    track_id: 'subtitle_main',
    kind: 'subtitle',
    clips: [],
  };
  return {
    tracks: [video, dialogue, music, subtitle],
    fps: 24,
    revised_at: new Date().toISOString(),
  };
}

/** After reorder/trim, recompute neighbor first/last frame dependencies on shots. */
export function recomputeNeighborFrameDeps(
  episode: LongVideoEpisodeState,
  timeline: LongVideoTimeline,
): LongVideoEpisodeState {
  const video = timeline.tracks.find((t) => t.kind === 'video');
  if (!video?.clips.length) return { ...episode, timeline };
  const byId = new Map(episode.shots.map((s) => [s.id, { ...s }]));
  const ordered = [...video.clips].sort((a, b) => a.order - b.order);
  for (let i = 0; i < ordered.length; i++) {
    const cur = byId.get(ordered[i]!.shot_id);
    if (!cur) continue;
    const prev = i > 0 ? byId.get(ordered[i - 1]!.shot_id) : undefined;
    if (prev?.end_frame_asset_id) {
      cur.prev_tail_frame_asset_id = prev.end_frame_asset_id;
      if (cur.start_frame_mode === 'prev_segment_tail' || cur.chain_mode === 'last_frame') {
        cur.start_frame_asset_id = prev.end_frame_asset_id;
      }
    }
    byId.set(cur.id, cur);
  }
  return {
    ...episode,
    timeline,
    shots: episode.shots.map((s) => byId.get(s.id) ?? s),
  };
}

export function buildRenderManifest(opts: {
  episode: LongVideoEpisodeState;
  kind: 'animatic' | 'final';
  resolution?: string;
  fps?: number;
  locked?: boolean;
  outputAssetId?: string;
}): LongVideoRenderManifest {
  const shotTakes: Record<string, string> = {};
  for (const s of opts.episode.shots ?? []) {
    const tid =
      opts.kind === 'animatic'
        ? s.selected_keyframe_take_id || s.selected_segment_take_id
        : s.selected_segment_take_id;
    if (tid) shotTakes[s.id] = tid;
  }
  return {
    manifest_id: newId('rm_'),
    created_at: new Date().toISOString(),
    kind: opts.kind,
    resolution: opts.resolution || opts.episode.output_size || '1280x720',
    fps: opts.fps ?? opts.episode.timeline?.fps ?? 24,
    codec: opts.kind === 'animatic' ? 'h264_draft' : 'h264',
    loudness_lufs: -14,
    include_native_audio: true,
    timeline_revision: opts.episode.timeline?.revised_at,
    shot_take_ids: shotTakes,
    output_asset_id: opts.outputAssetId,
    locked: opts.locked ?? opts.kind === 'final',
  };
}

export function recordGenerationAttempt(
  episode: LongVideoEpisodeState,
  attempt: Omit<LongVideoGenerationAttempt, 'attempt_id' | 'created_at'> & {
    attempt_id?: string;
    created_at?: string;
  },
): LongVideoEpisodeState {
  const row: LongVideoGenerationAttempt = {
    ...attempt,
    attempt_id: attempt.attempt_id || newId('ga_'),
    created_at: attempt.created_at || new Date().toISOString(),
  };
  return {
    ...episode,
    generation_attempts: [...(episode.generation_attempts ?? []), row].slice(-200),
  };
}

export function approvedEpisodeExit(
  episode: Pick<LongVideoEpisodeState, 'script_pipeline'>,
): EpisodeExitState | undefined {
  return episode.script_pipeline?.workflow?.status === 'completed'
    ? episode.script_pipeline.episode_exit
    : undefined;
}

export function continuityBridgeForParse(
  episode: Pick<LongVideoEpisodeState, 'episode_id' | 'continuity_bridge'>,
): EpisodeContinuityBridge | undefined {
  const bridge = episode.continuity_bridge;
  if (!bridge) return undefined;
  return { ...bridge, current_episode_id: episode.episode_id };
}

/** Carry an approved exit state, not the previous script or generated prompt text. */
export function continuityBridgeFromPreviousEpisode(prev: LongVideoEpisodeState): {
  opening_from_prev: string;
  continuity_notes: string;
  continuity_bridge?: EpisodeContinuityBridge;
  cast: LongVideoEpisodeState['cast'];
  characters: LongVideoEpisodeState['characters'];
  scene_cast: LongVideoEpisodeState['scene_cast'];
  scenes: LongVideoEpisodeState['scenes'];
  character_links: LongVideoEpisodeState['character_links'];
  scene_links: LongVideoEpisodeState['scene_links'];
  style_anchor?: string;
} {
  const exit = approvedEpisodeExit(prev);
  const opening = exit?.ending_summary.trim() ?? '';
  const continuityBridge = exit
    ? {
        previous_episode_id: prev.episode_id,
        previous_episode_version: exit.source_version_id,
        previous_ending_summary: opening,
        exit_state: {
          ...exit,
          source_episode_id: prev.episode_id,
        },
      }
    : undefined;
  return {
    opening_from_prev: opening,
    continuity_notes: opening
      ? `Continue from approved previous episode ending: ${opening}`
      : 'Previous episode has no approved exit state; do not infer one from prompts.',
    continuity_bridge: continuityBridge,
    cast: [...(prev.cast ?? [])],
    characters: [...(prev.characters ?? [])],
    scene_cast: [...(prev.scene_cast ?? [])],
    scenes: [...(prev.scenes ?? [])],
    character_links: { ...(prev.character_links ?? {}) },
    scene_links: { ...(prev.scene_links ?? {}) },
    style_anchor: prev.style_anchor,
  };
}
