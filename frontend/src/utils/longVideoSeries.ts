/**
 * Series ↔ episode asset inheritance.
 * Cast/scenes: EpisodeCastMember / EpisodeSceneMember (see episode cast & scenes helpers).
 */

import type {
  LongVideoCharacter,
  LongVideoProjectState,
  LongVideoScene,
  LongVideoSeason,
  LongVideoSeriesEpisodeSummary,
  LongVideoSeriesState,
} from '@/types';
import { materializeEpisodeCast } from '@/utils/longVideoEpisodeCast';
import { materializeEpisodeScenes } from '@/utils/longVideoEpisodeScenes';

export function newStableId(prefix: string): string {
  const rand =
    typeof crypto !== 'undefined' && 'randomUUID' in crypto
      ? crypto.randomUUID().replace(/-/g, '').slice(0, 12)
      : `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`;
  return `${prefix}${rand}`;
}

export function defaultSeason(seasonNumber = 1, title?: string): LongVideoSeason {
  const n = Math.max(1, Math.floor(seasonNumber) || 1);
  return {
    id: newStableId('seas_'),
    season_number: n,
    title: title?.trim() || `第 ${n} 季`,
  };
}

export function normalizeSeasons(
  seasons: LongVideoSeason[] | undefined | null,
): LongVideoSeason[] {
  const list = Array.isArray(seasons) ? seasons : [];
  const out: LongVideoSeason[] = [];
  const seen = new Set<number>();
  for (const raw of list) {
    const n = Math.floor(Number(raw?.season_number) || 0);
    if (n < 1 || seen.has(n)) continue;
    seen.add(n);
    out.push({
      id: String(raw.id || '').trim() || newStableId('seas_'),
      season_number: n,
      title: String(raw.title || '').trim() || `第 ${n} 季`,
    });
  }
  out.sort((a, b) => a.season_number - b.season_number);
  return out.length ? out : [defaultSeason(1)];
}

export function defaultSeriesState(
  partial: Partial<LongVideoSeriesState> = {},
): LongVideoSeriesState {
  // v4 hard cutover: series shells carry seasons/pointers only.
  return {
    ...partial,
    version: 3,
    seasons: normalizeSeasons(partial.seasons),
  };
}

export type SeasonEpisodeGroup = {
  season: LongVideoSeason;
  episodes: LongVideoSeriesEpisodeSummary[];
  readyCount: number;
};

/** Group episodes under series seasons (orphan season numbers get synthetic buckets). */
export function groupEpisodesBySeason(
  seasons: LongVideoSeason[] | undefined | null,
  episodes: LongVideoSeriesEpisodeSummary[],
): SeasonEpisodeGroup[] {
  const normalized = normalizeSeasons(seasons);
  const bySeason = new Map<number, LongVideoSeriesEpisodeSummary[]>();
  for (const ep of episodes) {
    const sn = Math.max(1, Math.floor(Number(ep.season_number) || 1));
    const list = bySeason.get(sn) ?? [];
    list.push(ep);
    bySeason.set(sn, list);
  }
  const groups: SeasonEpisodeGroup[] = normalized.map((season) => {
    const eps = (bySeason.get(season.season_number) ?? []).slice().sort(
      (a, b) => a.episode_number - b.episode_number,
    );
    bySeason.delete(season.season_number);
    return {
      season,
      episodes: eps,
      readyCount: eps.filter((ep) => ep.has_final).length,
    };
  });
  for (const [sn, eps] of [...bySeason.entries()].sort((a, b) => a[0] - b[0])) {
    const sorted = eps.slice().sort((a, b) => a.episode_number - b.episode_number);
    groups.push({
      season: defaultSeason(sn),
      episodes: sorted,
      readyCount: sorted.filter((ep) => ep.has_final).length,
    });
  }
  return groups;
}

export function nextSeasonNumber(seasons: LongVideoSeason[]): number {
  return normalizeSeasons(seasons).reduce((max, s) => Math.max(max, s.season_number), 0) + 1;
}


/** Effective cast/scene for the active episode (or standalone project roster). */
export function effectiveEpisodeRoster(
  episode: Pick<
    LongVideoProjectState,
    'characters' | 'cast' | 'scenes' | 'scene_cast' | 'series_id'
  >,
  series: LongVideoSeriesState | null | undefined,
): { characters: LongVideoCharacter[]; scenes: LongVideoScene[] } {
  if (episode.series_id && series) {
    return {
      characters: materializeEpisodeCast(
        episode.cast,
        episode.characters,
        series.characters ?? [],
      ),
      scenes: materializeEpisodeScenes(
        episode.scene_cast,
        episode.scenes,
        series.scenes ?? [],
      ),
    };
  }
  return {
    characters: episode.characters ?? [],
    scenes: episode.scenes ?? [],
  };
}

/** Provenance map: entity id → series revision. */
export function workspaceRosterRevisions(
  episode: Pick<LongVideoProjectState, 'cast' | 'scene_cast' | 'series_id' | 'revision'>,
  series: LongVideoSeriesState | null | undefined,
): Record<string, number> {
  void episode;
  const out: Record<string, number> = {};
  const baseRev = series?.revision ?? episode.revision ?? 0;
  for (const ch of series?.characters ?? []) {
    out[ch.id] = baseRev;
  }
  for (const sc of series?.scenes ?? []) {
    out[sc.id] = baseRev;
  }
  return out;
}

export function seriesStateFromProject(
  lv: LongVideoProjectState,
): LongVideoSeriesState {
  return defaultSeriesState({
    characters: lv.characters ?? [],
    scenes: lv.scenes ?? [],
    style_anchor: lv.style_anchor,
    keyframe_model: lv.keyframe_model,
    segment_video_model: lv.segment_video_model,
    segment_duration_sec: lv.segment_duration_sec,
    overlap_frames: lv.overlap_frames,
    chain_mode: lv.chain_mode,
    output_size: lv.output_size,
    target_duration_sec: lv.target_duration_sec,
    portrait_model: lv.portrait_model,
  });
}
