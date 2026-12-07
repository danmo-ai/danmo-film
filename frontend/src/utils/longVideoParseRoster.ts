/**
 * Text-only series-level roster catalog for script-parse Story Map
 * (reuse|create decisions against episode characters / scenes / looks).
 */
import type { LongVideoCharacter, LongVideoScene } from '@/types';

export type ExistingParseLook = {
  id: string;
  label: string;
  body: string;
};

export type ExistingParseCharacter = {
  id: string;
  name: string;
  aliases?: string[];
  visual_identity?: string;
  identity_baseline?: string;
  looks: ExistingParseLook[];
};

export type ExistingParseScene = {
  id: string;
  name: string;
  looks: ExistingParseLook[];
};

export type ExistingParseRoster = {
  characters: ExistingParseCharacter[];
  scenes: ExistingParseScene[];
};

function lookBodyFromSceneLook(lk: {
  body?: string;
  vision_description?: string;
}): string {
  // Only the human scene description is parse input. Prompt boilerplate never
  // belongs in the next parse or downstream video prompts.
  return lk.vision_description?.trim() || lk.body?.trim() || '';
}

/** Prefer series catalog; fall back to episode-local lists when not in a series. */
export function buildExistingRosterForParse(
  characters: LongVideoCharacter[],
  scenes: LongVideoScene[],
): ExistingParseRoster {
  return {
    characters: characters
      .filter((ch) => ch.id && ch.name?.trim())
      .map((ch) => ({
        id: ch.id,
        name: ch.name.trim(),
        aliases: (ch.aliases ?? []).map((a) => a.trim()).filter(Boolean),
        visual_identity: ch.visual_identity?.trim() || undefined,
        identity_baseline: ch.identity_baseline?.trim() || undefined,
        looks: (ch.looks ?? [])
          .filter((lk) => lk.id)
          .map((lk) => ({
            id: lk.id,
            label: lk.label?.trim() || '默认',
            body: lk.body?.trim() || '',
          })),
      })),
    scenes: scenes
      .filter((sc) => sc.id && sc.name?.trim())
      .map((sc) => ({
        id: sc.id,
        name: sc.name.trim(),
        looks: (sc.looks ?? [])
          .filter((lk) => lk.id)
          .map((lk) => ({
            id: lk.id,
            label: lk.label?.trim() || '默认',
            body: lookBodyFromSceneLook(lk),
          })),
      })),
  };
}

/** Series-first roster for parse submit / preview. */
export function buildSeriesRosterForParse(
  seriesCharacters: LongVideoCharacter[] | null | undefined,
  seriesScenes: LongVideoScene[] | null | undefined,
  fallbackCharacters: LongVideoCharacter[] = [],
  fallbackScenes: LongVideoScene[] = [],
): ExistingParseRoster {
  const characters = (seriesCharacters?.length ? seriesCharacters : fallbackCharacters) ?? [];
  const scenes = (seriesScenes?.length ? seriesScenes : fallbackScenes) ?? [];
  return buildExistingRosterForParse(characters, scenes);
}
