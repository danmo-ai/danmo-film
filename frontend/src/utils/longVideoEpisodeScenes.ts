/**
 * Episode scene roster: series refs (read-only identity + series looks) plus
 * episode-owned scenes / episode-only looks. No scene_variants.
 */
import type {
  EpisodeSceneMember,
  EpisodeSceneSource,
  LongVideoScene,
  LongVideoSceneLook,
  LongVideoSeriesState,
} from '@/types';
import { createSceneEntry, createSceneLookEntry } from '@/utils/longVideoProject';

export interface EffectiveEpisodeScene extends LongVideoScene {
  source: EpisodeSceneSource;
  /** Project-master look ids — read-only on the episode UI. */
  series_look_ids: string[];
}

export function isSeriesSceneLook(sc: EffectiveEpisodeScene, lookId: string): boolean {
  return sc.series_look_ids.includes(lookId);
}

function dedupeLooksById(looks: LongVideoSceneLook[]): LongVideoSceneLook[] {
  const out: LongVideoSceneLook[] = [];
  const seen = new Set<string>();
  for (const lk of looks) {
    if (!lk?.id || seen.has(lk.id)) continue;
    seen.add(lk.id);
    out.push({ ...lk });
  }
  return out;
}

function normalizeScenes(scenes: LongVideoScene[]): LongVideoScene[] {
  return scenes.map((sc) => ({
    ...sc,
    looks: dedupeLooksById(sc.looks ?? []),
    default_look_id:
      (sc.default_look_id && (sc.looks ?? []).some((lk) => lk.id === sc.default_look_id) && sc.default_look_id)
      || sc.looks?.[0]?.id
      || sc.default_look_id
      || '',
  }));
}

export function materializeEpisodeScenes(
  sceneCast: EpisodeSceneMember[] | undefined,
  episodeScenes: LongVideoScene[] | undefined,
  seriesScenes: LongVideoScene[] | undefined,
): EffectiveEpisodeScene[] {
  const seriesById = new Map((seriesScenes ?? []).map((s) => [s.id, s]));
  const episodeById = new Map(normalizeScenes(episodeScenes ?? []).map((s) => [s.id, s]));
  const members = sceneCast?.length
    ? sceneCast
    : [
        ...[...(seriesScenes ?? [])].map(
          (s): EpisodeSceneMember => ({ scene_id: s.id, source: 'series' }),
        ),
        ...[...(episodeScenes ?? [])].map(
          (s): EpisodeSceneMember => ({ scene_id: s.id, source: 'episode' }),
        ),
      ];

  const out: EffectiveEpisodeScene[] = [];
  const seen = new Set<string>();
  for (const m of members) {
    if (!m.scene_id || seen.has(m.scene_id)) continue;
    seen.add(m.scene_id);
    if (m.source === 'series') {
      const master = seriesById.get(m.scene_id);
      if (!master) continue;
      const seriesLooks = dedupeLooksById(master.looks);
      const seriesLookIds = new Set(seriesLooks.map((lk) => lk.id));
      const episodeLooks = dedupeLooksById(m.episode_looks ?? []).filter(
        (lk) => !seriesLookIds.has(lk.id),
      );
      const looks = [...seriesLooks, ...episodeLooks];
      const defaultLookId =
        (m.default_look_id && looks.find((lk) => lk.id === m.default_look_id)?.id)
        || looks.find((lk) => lk.id === master.default_look_id)?.id
        || looks[0]?.id
        || master.default_look_id;
      out.push({
        ...master,
        looks,
        default_look_id: defaultLookId,
        source: 'series',
        series_look_ids: seriesLooks.map((lk) => lk.id),
      });
      continue;
    }
    const owned = episodeById.get(m.scene_id);
    if (!owned) continue;
    const looks = dedupeLooksById([
      ...owned.looks,
      ...(m.episode_looks ?? []),
    ]);
    out.push({
      ...owned,
      looks,
      default_look_id:
        m.default_look_id
        || owned.default_look_id
        || looks[0]?.id
        || '',
      source: 'episode',
      series_look_ids: [],
    });
  }
  return out;
}

export function persistEpisodeSceneEdits(
  effective: LongVideoScene[],
  prevCast: EpisodeSceneMember[] | undefined,
  seriesScenes: LongVideoScene[],
): { scene_cast: EpisodeSceneMember[]; scenes: LongVideoScene[] } {
  const prevById = new Map((prevCast ?? []).map((m) => [m.scene_id, m]));
  const seriesIds = new Set(seriesScenes.map((s) => s.id));
  const scene_cast: EpisodeSceneMember[] = [];
  const scenes: LongVideoScene[] = [];

  for (const sc of normalizeScenes(effective)) {
    const prev = prevById.get(sc.id);
    const source: EpisodeSceneSource =
      prev?.source ?? (seriesIds.has(sc.id) ? 'series' : 'episode');

    if (source === 'series') {
      const master = seriesScenes.find((s) => s.id === sc.id);
      const seriesLookIds = new Set((master?.looks ?? []).map((lk) => lk.id));
      const episodeLooks = dedupeLooksById(
        sc.looks.filter((lk) => !seriesLookIds.has(lk.id)),
      );
      const defaultLookId =
        (sc.default_look_id
          && (seriesLookIds.has(sc.default_look_id) || episodeLooks.some((lk) => lk.id === sc.default_look_id)))
          ? sc.default_look_id
          : undefined;
      scene_cast.push({
        scene_id: sc.id,
        source: 'series',
        episode_looks: episodeLooks.length ? episodeLooks : undefined,
        default_look_id: defaultLookId,
      });
      continue;
    }

    scenes.push({
      ...sc,
      looks: dedupeLooksById(sc.looks),
    });
    scene_cast.push({
      scene_id: sc.id,
      source: 'episode',
      default_look_id: sc.default_look_id || undefined,
    });
  }

  return { scene_cast, scenes };
}

export function createEpisodeOwnedScene(
  name: string,
  locale: 'zh' | 'en' = 'zh',
): { scene: LongVideoScene; member: EpisodeSceneMember } {
  const scene = createSceneEntry(
    name.trim() || (locale === 'zh' ? '新场景' : 'New scene'),
    locale,
  );
  return {
    scene,
    member: {
      scene_id: scene.id,
      source: 'episode',
      default_look_id: scene.default_look_id,
    },
  };
}

export function createEpisodeLookForScene(
  sceneName: string,
  label: string,
  locale: 'zh' | 'en' = 'zh',
): LongVideoSceneLook {
  return createSceneLookEntry(
    sceneName,
    label || (locale === 'zh' ? '本集变体' : 'episode variant'),
    locale,
  );
}

export function promoteSceneToSeries(
  series: LongVideoSeriesState,
  effective: EffectiveEpisodeScene,
  sceneCast: EpisodeSceneMember[] | undefined,
  episodeScenes: LongVideoScene[] | undefined,
): {
  series: LongVideoSeriesState;
  scene_cast: EpisodeSceneMember[];
  scenes: LongVideoScene[];
} {
  if (effective.source !== 'episode') {
    return {
      series,
      scene_cast: sceneCast ?? [],
      scenes: episodeScenes ?? [],
    };
  }
  const list = [...(series.scenes ?? [])];
  const idx = list.findIndex((s) => s.id === effective.id);
  const nextScene: LongVideoScene = {
    id: effective.id,
    name: effective.name,
    looks: effective.looks.map((lk) => ({ ...lk })),
    default_look_id: effective.default_look_id,
    spatial_layout_json: effective.spatial_layout_json,
    grounding_panorama_asset_id: effective.grounding_panorama_asset_id,
    grounding_depth_asset_id: effective.grounding_depth_asset_id,
    time_of_day: effective.time_of_day,
    weather: effective.weather,
  };
  if (idx >= 0) list[idx] = nextScene;
  else list.push(nextScene);

  const nextCast = (sceneCast ?? []).map((m) =>
    m.scene_id === effective.id
      ? { scene_id: effective.id, source: 'series' as const, default_look_id: effective.default_look_id }
      : m,
  );
  if (!nextCast.some((m) => m.scene_id === effective.id)) {
    nextCast.push({
      scene_id: effective.id,
      source: 'series',
      default_look_id: effective.default_look_id,
    });
  }

  return {
    series: { ...series, scenes: list },
    scene_cast: nextCast,
    scenes: (episodeScenes ?? []).filter((s) => s.id !== effective.id),
  };
}

export function promoteSceneLookToSeries(
  series: LongVideoSeriesState,
  sceneId: string,
  look: LongVideoSceneLook,
  sceneCast: EpisodeSceneMember[] | undefined,
): {
  series: LongVideoSeriesState;
  scene_cast: EpisodeSceneMember[];
} {
  const scenes = (series.scenes ?? []).map((sc) => {
    if (sc.id !== sceneId) return sc;
    if (sc.looks.some((lk) => lk.id === look.id)) {
      return {
        ...sc,
        looks: sc.looks.map((lk) => (lk.id === look.id ? { ...look } : lk)),
      };
    }
    return { ...sc, looks: [...sc.looks, { ...look }] };
  });
  const nextCast = (sceneCast ?? []).map((m) => {
    if (m.scene_id !== sceneId || m.source !== 'series') return m;
    const episodeLooks = (m.episode_looks ?? []).filter((lk) => lk.id !== look.id);
    return {
      ...m,
      episode_looks: episodeLooks.length ? episodeLooks : undefined,
    };
  });
  return {
    series: { ...series, scenes },
    scene_cast: nextCast,
  };
}

export function clearEpisodeLooksForSeriesSceneRef(
  sceneCast: EpisodeSceneMember[] | undefined,
  sceneId: string,
): EpisodeSceneMember[] {
  return (sceneCast ?? []).map((m) => {
    if (m.scene_id !== sceneId || m.source !== 'series') return m;
    const { episode_looks: _drop, ...rest } = m;
    void _drop;
    return { ...rest, default_look_id: undefined };
  });
}
