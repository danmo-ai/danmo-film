/**
 * Episode cast roster: series refs (read-only identity + series looks) plus
 * episode-owned characters / episode-only looks. No character_variants.
 */
import type {
  EpisodeCastMember,
  EpisodeCastSource,
  LongVideoCharacter,
  LongVideoCharacterLook,
  LongVideoSeriesState,
} from '@/types';
import { createCharacterEntry, createLookEntry, normalizeCharacterRoster } from '@/utils/longVideoEpisode';

export interface EffectiveEpisodeCharacter extends LongVideoCharacter {
  source: EpisodeCastSource;
  /** Episode-master look ids — read-only on the episode UI. */
  series_look_ids: string[];
}

export function isSeriesLook(ch: EffectiveEpisodeCharacter, lookId: string): boolean {
  return ch.series_look_ids.includes(lookId);
}

function dedupeLooksById(looks: LongVideoCharacterLook[]): LongVideoCharacterLook[] {
  const out: LongVideoCharacterLook[] = [];
  const seen = new Set<string>();
  for (const lk of looks) {
    if (!lk?.id || seen.has(lk.id)) continue;
    seen.add(lk.id);
    out.push({ ...lk });
  }
  return out;
}

export function materializeEpisodeCast(
  cast: EpisodeCastMember[] | undefined,
  episodeCharacters: LongVideoCharacter[] | undefined,
  seriesCharacters: LongVideoCharacter[] | undefined,
): EffectiveEpisodeCharacter[] {
  const seriesById = new Map((seriesCharacters ?? []).map((c) => [c.id, c]));
  const episodeById = new Map(
    normalizeCharacterRoster(episodeCharacters ?? []).map((c) => [c.id, c]),
  );
  const members = cast?.length
    ? cast
    : [
        ...[...(seriesCharacters ?? [])].map(
          (c): EpisodeCastMember => ({ character_id: c.id, source: 'series' }),
        ),
        ...[...(episodeCharacters ?? [])].map(
          (c): EpisodeCastMember => ({ character_id: c.id, source: 'episode' }),
        ),
      ];

  const out: EffectiveEpisodeCharacter[] = [];
  const seen = new Set<string>();
  for (const m of members) {
    if (!m.character_id || seen.has(m.character_id)) continue;
    seen.add(m.character_id);
    if (m.source === 'series') {
      const master = seriesById.get(m.character_id);
      if (!master) continue;
      const seriesLooks = dedupeLooksById(master.looks);
      const seriesLookIds = new Set(seriesLooks.map((lk) => lk.id));
      // Drop episode_looks that collide with episode look ids (stale copies).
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
    const owned = episodeById.get(m.character_id);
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

/**
 * Persist UI edits back into episode cast + episode-owned characters.
 * Series identity / series looks are never written from the episode.
 */
export function persistEpisodeCastEdits(
  effective: LongVideoCharacter[],
  prevCast: EpisodeCastMember[] | undefined,
  seriesCharacters: LongVideoCharacter[],
): { cast: EpisodeCastMember[]; characters: LongVideoCharacter[] } {
  const prevById = new Map((prevCast ?? []).map((m) => [m.character_id, m]));
  const seriesIds = new Set(seriesCharacters.map((c) => c.id));
  const cast: EpisodeCastMember[] = [];
  const characters: LongVideoCharacter[] = [];

  for (const ch of normalizeCharacterRoster(effective)) {
    const prev = prevById.get(ch.id);
    const source: EpisodeCastSource =
      prev?.source ?? (seriesIds.has(ch.id) ? 'series' : 'episode');

    if (source === 'series') {
      const master = seriesCharacters.find((c) => c.id === ch.id);
      const seriesLookIds = new Set((master?.looks ?? []).map((lk) => lk.id));
      const episodeLooks = dedupeLooksById(
        ch.looks.filter((lk) => !seriesLookIds.has(lk.id)),
      );
      const defaultLookId =
        (ch.default_look_id && (seriesLookIds.has(ch.default_look_id) || episodeLooks.some((lk) => lk.id === ch.default_look_id)))
          ? ch.default_look_id
          : undefined;
      cast.push({
        character_id: ch.id,
        source: 'series',
        episode_looks: episodeLooks.length ? episodeLooks : undefined,
        default_look_id: defaultLookId,
      });
      continue;
    }

    characters.push({
      ...ch,
      looks: dedupeLooksById(ch.looks),
    });
    cast.push({
      character_id: ch.id,
      source: 'episode',
      default_look_id: ch.default_look_id || undefined,
    });
  }

  return { cast, characters };
}

export function createEpisodeOwnedCharacter(
  name: string,
  locale: 'zh' | 'en' = 'zh',
): { character: LongVideoCharacter; member: EpisodeCastMember } {
  const character = createCharacterEntry(
    name.trim() || (locale === 'zh' ? '新角色' : 'New character'),
    locale,
  );
  return {
    character,
    member: {
      character_id: character.id,
      source: 'episode',
      default_look_id: character.default_look_id,
    },
  };
}

export function createEpisodeLookForCharacter(
  characterName: string,
  label: string,
  locale: 'zh' | 'en' = 'zh',
): LongVideoCharacterLook {
  return createLookEntry(characterName, label || (locale === 'zh' ? '本集装扮' : 'episode look'), locale);
}

/** Promote an episode-owned character into the series roster; episode becomes a series ref. */
export function promoteCastCharacterToSeries(
  series: LongVideoSeriesState,
  effective: EffectiveEpisodeCharacter,
  cast: EpisodeCastMember[] | undefined,
  episodeCharacters: LongVideoCharacter[] | undefined,
): {
  series: LongVideoSeriesState;
  cast: EpisodeCastMember[];
  characters: LongVideoCharacter[];
} {
  if (effective.source !== 'episode') {
    return {
      series,
      cast: cast ?? [],
      characters: episodeCharacters ?? [],
    };
  }
  const chars = [...(series.characters ?? [])];
  const idx = chars.findIndex((c) => c.id === effective.id);
  const nextChar: LongVideoCharacter = {
    id: effective.id,
    name: effective.name,
    role: effective.role,
    aliases: effective.aliases,
    age_range: effective.age_range,
    gender_presentation: effective.gender_presentation,
    identity_baseline: effective.identity_baseline,
    visual_identity: effective.visual_identity,
    voice_manner: effective.voice_manner,
    voice_preset_id: effective.voice_preset_id,
    voice_description: effective.voice_description,
    performance_notes: effective.performance_notes,
    identity_sheet: effective.identity_sheet,
    looks: effective.looks.map((lk) => ({ ...lk })),
    default_look_id: effective.default_look_id,
  };
  if (idx >= 0) chars[idx] = nextChar;
  else chars.push(nextChar);

  const nextCast = (cast ?? []).map((m) =>
    m.character_id === effective.id
      ? { character_id: effective.id, source: 'series' as const, default_look_id: effective.default_look_id }
      : m,
  );
  if (!nextCast.some((m) => m.character_id === effective.id)) {
    nextCast.push({
      character_id: effective.id,
      source: 'series',
      default_look_id: effective.default_look_id,
    });
  }

  return {
    series: { ...series, characters: chars },
    cast: nextCast,
    characters: (episodeCharacters ?? []).filter((c) => c.id !== effective.id),
  };
}

/** Promote one episode look on a series-ref character into the series master. */
export function promoteCastLookToSeries(
  series: LongVideoSeriesState,
  characterId: string,
  look: LongVideoCharacterLook,
  cast: EpisodeCastMember[] | undefined,
): {
  series: LongVideoSeriesState;
  cast: EpisodeCastMember[];
} {
  const chars = (series.characters ?? []).map((ch) => {
    if (ch.id !== characterId) return ch;
    if (ch.looks.some((lk) => lk.id === look.id)) {
      return {
        ...ch,
        looks: ch.looks.map((lk) => (lk.id === look.id ? { ...look } : lk)),
      };
    }
    return { ...ch, looks: [...ch.looks, { ...look }] };
  });
  const nextCast = (cast ?? []).map((m) => {
    if (m.character_id !== characterId || m.source !== 'series') return m;
    const episodeLooks = (m.episode_looks ?? []).filter((lk) => lk.id !== look.id);
    return {
      ...m,
      episode_looks: episodeLooks.length ? episodeLooks : undefined,
    };
  });
  return {
    series: { ...series, characters: chars },
    cast: nextCast,
  };
}

/** Drop episode-only looks for a series ref (keep the episode master as-is). */
export function clearEpisodeLooksForSeriesRef(
  cast: EpisodeCastMember[] | undefined,
  characterId: string,
): EpisodeCastMember[] {
  return (cast ?? []).map((m) => {
    if (m.character_id !== characterId || m.source !== 'series') return m;
    const { episode_looks: _drop, ...rest } = m;
    void _drop;
    return { ...rest, default_look_id: undefined };
  });
}
