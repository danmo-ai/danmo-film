/**
 * Episode parse attach: link parse characters/scenes to episode masters,
 * rules-based look selection, no auto-promote to series.
 */

import type {
  EpisodeCastMember,
  EpisodeSceneMember,
  LongVideoCharacter,
  LongVideoCharacterLook,
  LongVideoScene,
  LongVideoSceneLook,
  LongVideoShotCastLook,
  LongVideoShotState,
} from '@/types';
import { newStableId } from './longVideoSeries';

export type CharacterLinkMap = Record<string, string>;
export type SceneLinkMap = Record<string, string>;

export type CharacterLinkResult = {
  characterId: string;
  /** Parse key used for the link map (name or incoming id). */
  linkKey: string;
  matched: boolean;
  ambiguous: boolean;
  /** Soft/exact multi-hit candidates awaiting human confirm. */
  candidateIds?: string[];
  candidateNames?: string[];
  seriesCharacter?: LongVideoCharacter;
};

export type SceneLinkResult = {
  sceneId: string;
  linkKey: string;
  matched: boolean;
  ambiguous: boolean;
  candidateIds?: string[];
  candidateNames?: string[];
  seriesScene?: LongVideoScene;
};

export type EntityAmbiguity = {
  kind: 'character' | 'scene';
  incoming_id: string;
  incoming_name: string;
  candidate_ids: string[];
  candidate_names: string[];
};

export type LookSelectResult = {
  lookId: string;
  /** Episode-only look stub to merge into variants (unmatched wardrobe cue). */
  episodeLookStub?: LongVideoCharacterLook;
  createdStub: boolean;
};

export type SceneLookSelectResult = {
  lookId: string;
  episodeLookStub?: LongVideoSceneLook;
  createdStub: boolean;
};

export type AttachParseRosterResult = {
  /** Ordered cast after attach (series refs + episode-owned). */
  cast: EpisodeCastMember[];
  /** Episode-owned character bodies only. */
  characters: LongVideoCharacter[];
  /** Ordered scene roster after attach. */
  scene_cast: EpisodeSceneMember[];
  /** Episode-owned scene bodies only. */
  scenes: LongVideoScene[];
  characterLinks: CharacterLinkMap;
  sceneLinks: SceneLinkMap;
  /** Effective default look id per character after rules select. */
  characterDefaultLooks: Record<string, string>;
  sceneDefaultLooks: Record<string, string>;
  reusedNames: string[];
  newEpisodeNames: string[];
  /** Soft multi-matches that stayed episode-owned pending blueprint confirm. */
  ambiguities: EntityAmbiguity[];
};

function normKey(s: string): string {
  return s.trim().toLowerCase();
}

function minSoftLen(s: string): boolean {
  const t = s.replace(/\s/g, '');
  return t.length >= 2;
}

/** All names a character can be referred to by (display + aliases). */
export function characterNameKeys(ch: LongVideoCharacter): string[] {
  const keys = [ch.name, ...(ch.aliases ?? [])]
    .map((n) => normKey(n || ''))
    .filter(Boolean);
  return [...new Set(keys)];
}

function softContainMatch(a: string, b: string): boolean {
  if (!minSoftLen(a) || !minSoftLen(b)) return false;
  const na = normKey(a);
  const nb = normKey(b);
  if (na === nb) return true;
  const short = na.length <= nb.length ? na : nb;
  const long = na.length <= nb.length ? nb : na;
  return short.length >= 2 && long.includes(short);
}

/**
 * Resolve parse character to episode master or mark as new.
 * Match order: id → exact name → alias → soft containment (ambiguous if >1).
 */
export type ParseBindFlags = {
  episode_only?: boolean;
  decision?: string;
  scope?: string;
};

export function resolveCharacterLink(
  incoming: Pick<LongVideoCharacter, 'id' | 'name' | 'aliases'> & ParseBindFlags,
  seriesChars: LongVideoCharacter[],
  priorLinks?: CharacterLinkMap,
): CharacterLinkResult {
  const nameKey = normKey(incoming.name || '');
  const linkKey = nameKey || incoming.id || newStableId('chk_');

  // Explicit episode-only flag — do not soft-match series names.
  // decision=create alone is not enough: models often create despite a series hit;
  // name/id matching below still links to episode masters.
  if (incoming.episode_only) {
    return {
      characterId: incoming.id || newStableId('cep_'),
      linkKey,
      matched: false,
      ambiguous: false,
    };
  }

  if (priorLinks?.[linkKey]) {
    const id = priorLinks[linkKey];
    const seriesCharacter = seriesChars.find((c) => c.id === id);
    if (seriesCharacter) {
      return { characterId: id, linkKey, matched: true, ambiguous: false, seriesCharacter };
    }
  }
  if (priorLinks?.[incoming.id]) {
    const id = priorLinks[incoming.id];
    const seriesCharacter = seriesChars.find((c) => c.id === id);
    if (seriesCharacter) {
      return {
        characterId: id,
        linkKey: incoming.id,
        matched: true,
        ambiguous: false,
        seriesCharacter,
      };
    }
  }

  const byId = seriesChars.find((c) => c.id === incoming.id);
  if (byId) {
    return {
      characterId: byId.id,
      linkKey,
      matched: true,
      ambiguous: false,
      seriesCharacter: byId,
    };
  }

  const incomingKeys = [
    incoming.name,
    ...(incoming.aliases ?? []),
  ]
    .map((n) => normKey(n || ''))
    .filter(Boolean);

  const exactHits = seriesChars.filter((ch) => {
    const keys = characterNameKeys(ch);
    return incomingKeys.some((k) => keys.includes(k));
  });
  if (exactHits.length === 1) {
    return {
      characterId: exactHits[0].id,
      linkKey,
      matched: true,
      ambiguous: false,
      seriesCharacter: exactHits[0],
    };
  }
  if (exactHits.length > 1) {
    return {
      characterId: incoming.id || newStableId('cep_'),
      linkKey,
      matched: false,
      ambiguous: true,
      candidateIds: exactHits.map((h) => h.id),
      candidateNames: exactHits.map((h) => h.name),
    };
  }

  const softHits = seriesChars.filter((ch) => {
    const keys = characterNameKeys(ch);
    return incomingKeys.some((ik) => keys.some((pk) => softContainMatch(ik, pk)));
  });
  if (softHits.length === 1) {
    return {
      characterId: softHits[0].id,
      linkKey,
      matched: true,
      ambiguous: false,
      seriesCharacter: softHits[0],
    };
  }
  if (softHits.length > 1) {
    return {
      characterId: incoming.id || newStableId('cep_'),
      linkKey,
      matched: false,
      ambiguous: true,
      candidateIds: softHits.map((h) => h.id),
      candidateNames: softHits.map((h) => h.name),
    };
  }

  return {
    characterId: incoming.id || newStableId('cep_'),
    linkKey,
    matched: false,
    ambiguous: false,
  };
}

export function resolveSceneLink(
  incoming: Pick<LongVideoScene, 'id' | 'name'> & ParseBindFlags,
  seriesScenes: LongVideoScene[],
  priorLinks?: SceneLinkMap,
): SceneLinkResult {
  const nameKey = normKey(incoming.name || '');
  const linkKey = nameKey || incoming.id || newStableId('ssk_');

  if (incoming.episode_only) {
    return {
      sceneId: incoming.id || newStableId('sep_'),
      linkKey,
      matched: false,
      ambiguous: false,
    };
  }

  if (priorLinks?.[linkKey]) {
    const id = priorLinks[linkKey];
    const seriesScene = seriesScenes.find((s) => s.id === id);
    if (seriesScene) {
      return { sceneId: id, linkKey, matched: true, ambiguous: false, seriesScene };
    }
  }

  const byId = seriesScenes.find((s) => s.id === incoming.id);
  if (byId) {
    return {
      sceneId: byId.id,
      linkKey,
      matched: true,
      ambiguous: false,
      seriesScene: byId,
    };
  }

  const exact = seriesScenes.filter((s) => normKey(s.name) === nameKey && nameKey);
  if (exact.length === 1) {
    return {
      sceneId: exact[0].id,
      linkKey,
      matched: true,
      ambiguous: false,
      seriesScene: exact[0],
    };
  }
  if (exact.length > 1) {
    return {
      sceneId: incoming.id || newStableId('sep_'),
      linkKey,
      matched: false,
      ambiguous: true,
      candidateIds: exact.map((h) => h.id),
      candidateNames: exact.map((h) => h.name),
    };
  }

  const soft = seriesScenes.filter(
    (s) => nameKey && softContainMatch(incoming.name || '', s.name),
  );
  if (soft.length === 1) {
    return {
      sceneId: soft[0].id,
      linkKey,
      matched: true,
      ambiguous: false,
      seriesScene: soft[0],
    };
  }
  if (soft.length > 1) {
    return {
      sceneId: incoming.id || newStableId('sep_'),
      linkKey,
      matched: false,
      ambiguous: true,
      candidateIds: soft.map((h) => h.id),
      candidateNames: soft.map((h) => h.name),
    };
  }

  return {
    sceneId: incoming.id || newStableId('sep_'),
    linkKey,
    matched: false,
    ambiguous: false,
  };
}

function tokenizeCue(text: string): string[] {
  const raw = text.trim().toLowerCase();
  if (!raw) return [];
  const parts = raw.split(/[\s,，、|;；/\\|｜\-—–·.。:：]+/).filter(Boolean);
  const cjk = raw.replace(/[^\u4e00-\u9fff]/g, '');
  const grams: string[] = [];
  for (let i = 0; i < cjk.length - 1; i += 1) {
    grams.push(cjk.slice(i, i + 2));
  }
  return [...new Set([...parts, ...grams])];
}

/** Score wardrobe/environment cue against look label+body. Higher is better. */
export function scoreLookAgainstCue(look: { label: string; body: string }, cue: string): number {
  const cueTokens = tokenizeCue(cue);
  if (!cueTokens.length) return 0;
  const hay = `${look.label} ${look.body}`.toLowerCase();
  if (!hay.trim()) return 0;
  let hits = 0;
  for (const t of cueTokens) {
    if (t.length >= 2 && hay.includes(t)) hits += 1;
  }
  return hits / cueTokens.length;
}

const LOOK_MATCH_THRESHOLD = 0.28;

export function selectCharacterLookByRules(
  seriesChar: LongVideoCharacter,
  cue: string,
): LookSelectResult {
  const defaultId = seriesChar.default_look_id || seriesChar.looks[0]?.id || '';
  const trimmed = cue.trim();
  if (!trimmed) {
    return { lookId: defaultId, createdStub: false };
  }
  let best: { id: string; score: number } | null = null;
  for (const lk of seriesChar.looks) {
    const score = scoreLookAgainstCue(lk, trimmed);
    if (!best || score > best.score) best = { id: lk.id, score };
  }
  if (best && best.score >= LOOK_MATCH_THRESHOLD) {
    return { lookId: best.id, createdStub: false };
  }
  const stubId = newStableId('elk_');
  const label = trimmed.slice(0, 24) || '本集装扮';
  return {
    lookId: stubId,
    createdStub: true,
    episodeLookStub: {
      id: stubId,
      label,
      body: trimmed,
    },
  };
}

export function selectSceneLookByRules(
  seriesScene: LongVideoScene,
  cue: string,
): SceneLookSelectResult {
  const defaultId = seriesScene.default_look_id || seriesScene.looks[0]?.id || '';
  const trimmed = cue.trim();
  if (!trimmed) {
    return { lookId: defaultId, createdStub: false };
  }
  let best: { id: string; score: number } | null = null;
  for (const lk of seriesScene.looks) {
    const score = scoreLookAgainstCue(lk, trimmed);
    if (!best || score > best.score) best = { id: lk.id, score };
  }
  if (best && best.score >= LOOK_MATCH_THRESHOLD) {
    return { lookId: best.id, createdStub: false };
  }
  const stubId = newStableId('esk_');
  const label = trimmed.slice(0, 24) || '本集变体';
  return {
    lookId: stubId,
    createdStub: true,
    episodeLookStub: {
      id: stubId,
      label,
      body: trimmed,
    },
  };
}

function wardrobeCueFromIncoming(ch: LongVideoCharacter): string {
  const parts = ch.looks.map((lk) => [lk.label, lk.body].filter(Boolean).join(' ')).filter(Boolean);
  return parts.join('；');
}

function sceneCueFromIncoming(sc: LongVideoScene): string {
  const parts = sc.looks.map((lk) => [lk.label, lk.body].filter(Boolean).join(' ')).filter(Boolean);
  return parts.join('；');
}

function cloneLook(look: LongVideoCharacterLook): LongVideoCharacterLook {
  return { ...look, id: look.id || newStableId('elk_') };
}

function cloneSceneLook(look: LongVideoSceneLook): LongVideoSceneLook {
  return { ...look, id: look.id || newStableId('esk_') };
}

/**
 * Attach parse roster to episode: link to series masters or create episode-owned.
 * Does not mutate series state.
 */
export function attachParseRosterToEpisode(opts: {
  incomingCharacters: Array<LongVideoCharacter & ParseBindFlags>;
  incomingScenes: Array<LongVideoScene & ParseBindFlags>;
  seriesCharacters: LongVideoCharacter[];
  seriesScenes: LongVideoScene[];
  priorCharacterLinks?: CharacterLinkMap;
  priorSceneLinks?: SceneLinkMap;
  priorCast?: EpisodeCastMember[];
  priorEpisodeCharacters?: LongVideoCharacter[];
  priorSceneCast?: EpisodeSceneMember[];
  priorEpisodeScenes?: LongVideoScene[];
}): AttachParseRosterResult {
  const characterLinks: CharacterLinkMap = { ...(opts.priorCharacterLinks ?? {}) };
  const sceneLinks: SceneLinkMap = { ...(opts.priorSceneLinks ?? {}) };
  const castById = new Map((opts.priorCast ?? []).map((m) => [m.character_id, { ...m }]));
  const episodeCharsById = new Map(
    (opts.priorEpisodeCharacters ?? []).map((c) => [c.id, { ...c, looks: c.looks.map((lk) => ({ ...lk })) }]),
  );
  const sceneCastById = new Map((opts.priorSceneCast ?? []).map((m) => [m.scene_id, { ...m }]));
  const episodeScenesById = new Map(
    (opts.priorEpisodeScenes ?? []).map((s) => [s.id, { ...s, looks: s.looks.map((lk) => ({ ...lk })) }]),
  );
  const characterDefaultLooks: Record<string, string> = {};
  const sceneDefaultLooks: Record<string, string> = {};
  const reusedNames: string[] = [];
  const newEpisodeNames: string[] = [];
  const ambiguities: EntityAmbiguity[] = [];
  const castOrder: string[] = [];
  const sceneOrder: string[] = [];

  const touchCastOrder = (id: string) => {
    if (!castOrder.includes(id)) castOrder.push(id);
  };
  const touchSceneOrder = (id: string) => {
    if (!sceneOrder.includes(id)) sceneOrder.push(id);
  };

  const upsertSeriesRef = (
    characterId: string,
    patch: { episodeLooks?: LongVideoCharacterLook[]; defaultLookId?: string },
  ) => {
    const prev = castById.get(characterId);
    const episodeLooks = [...(prev?.episode_looks ?? [])];
    for (const lk of patch.episodeLooks ?? []) {
      if (!episodeLooks.some((x) => x.id === lk.id)) episodeLooks.push(cloneLook(lk));
    }
    castById.set(characterId, {
      character_id: characterId,
      source: 'series',
      episode_looks: episodeLooks.length ? episodeLooks : undefined,
      default_look_id: patch.defaultLookId || prev?.default_look_id,
    });
    episodeCharsById.delete(characterId);
    touchCastOrder(characterId);
  };

  for (const inc of opts.incomingCharacters) {
    const link = resolveCharacterLink(inc, opts.seriesCharacters, characterLinks);
    characterLinks[link.linkKey] = link.characterId;
    if (inc.id) characterLinks[inc.id] = link.characterId;
    if (normKey(inc.name)) characterLinks[normKey(inc.name)] = link.characterId;
    if (link.ambiguous) {
      ambiguities.push({
        kind: 'character',
        incoming_id: inc.id || link.characterId,
        incoming_name: inc.name || link.linkKey,
        candidate_ids: link.candidateIds ?? [],
        candidate_names: link.candidateNames ?? [],
      });
    }

    if (link.matched && link.seriesCharacter) {
      reusedNames.push(link.seriesCharacter.name);
      const seriesLookIds = new Set(link.seriesCharacter.looks.map((l) => l.id));
      const preferredReuseLookId =
        inc.default_look_id && seriesLookIds.has(inc.default_look_id) ? inc.default_look_id : '';
      const episodeLookCreates = (inc.looks ?? []).filter((lk) => {
        const flags = lk as LongVideoCharacterLook & ParseBindFlags;
        if (flags.decision === 'reuse' || seriesLookIds.has(lk.id)) return false;
        return Boolean(flags.episode_only || flags.decision === 'create' || !seriesLookIds.has(lk.id));
      });

      if (preferredReuseLookId || episodeLookCreates.length) {
        const defaultLook =
          preferredReuseLookId
          || (episodeLookCreates.find((l) => l.id === inc.default_look_id)?.id)
          || episodeLookCreates[0]?.id
          || link.seriesCharacter.default_look_id;
        characterDefaultLooks[link.characterId] = defaultLook;
        upsertSeriesRef(link.characterId, {
          episodeLooks: episodeLookCreates.map(cloneLook),
          defaultLookId: defaultLook,
        });
        continue;
      }

      const cue = wardrobeCueFromIncoming(inc);
      const sel = selectCharacterLookByRules(link.seriesCharacter, cue);
      characterDefaultLooks[link.characterId] = sel.lookId || link.seriesCharacter.default_look_id;

      if (sel.createdStub && sel.episodeLookStub) {
        upsertSeriesRef(link.characterId, {
          episodeLooks: [cloneLook(sel.episodeLookStub)],
          defaultLookId: sel.lookId,
        });
      } else {
        upsertSeriesRef(link.characterId, {
          defaultLookId:
            sel.lookId && sel.lookId !== link.seriesCharacter.default_look_id
              ? sel.lookId
              : undefined,
        });
      }
      continue;
    }

    // New / ambiguous → episode-owned
    newEpisodeNames.push(inc.name || link.characterId);
    const looks =
      inc.looks.length > 0
        ? inc.looks.map((lk) => cloneLook(lk))
        : [{ id: newStableId('elk_'), label: '默认', body: '' }];
    const defaultLookId = looks.find((l) => l.id === inc.default_look_id)?.id ?? looks[0].id;
    characterDefaultLooks[link.characterId] = defaultLookId;
    episodeCharsById.set(link.characterId, {
      id: link.characterId,
      name: inc.name,
      role: inc.role,
      aliases: inc.aliases,
      age_range: inc.age_range,
      gender_presentation: inc.gender_presentation,
      identity_baseline: inc.identity_baseline,
      visual_identity: inc.visual_identity,
      voice_manner: inc.voice_manner,
      voice_preset_id: inc.voice_preset_id,
      voice_description: inc.voice_description,
      performance_notes: inc.performance_notes,
      identity_sheet: inc.identity_sheet,
      default_look_id: defaultLookId,
      looks,
    });
    castById.set(link.characterId, {
      character_id: link.characterId,
      source: 'episode',
      default_look_id: defaultLookId,
    });
    touchCastOrder(link.characterId);
  }

  const upsertSeriesSceneRef = (
    sceneId: string,
    patch: { episodeLooks?: LongVideoSceneLook[]; defaultLookId?: string },
  ) => {
    const prev = sceneCastById.get(sceneId);
    const episodeLooks = [...(prev?.episode_looks ?? [])];
    for (const lk of patch.episodeLooks ?? []) {
      if (!episodeLooks.some((x) => x.id === lk.id)) episodeLooks.push(cloneSceneLook(lk));
    }
    sceneCastById.set(sceneId, {
      scene_id: sceneId,
      source: 'series',
      episode_looks: episodeLooks.length ? episodeLooks : undefined,
      default_look_id: patch.defaultLookId || prev?.default_look_id,
    });
    episodeScenesById.delete(sceneId);
    touchSceneOrder(sceneId);
  };

  for (const inc of opts.incomingScenes) {
    const link = resolveSceneLink(inc, opts.seriesScenes, sceneLinks);
    sceneLinks[link.linkKey] = link.sceneId;
    if (inc.id) sceneLinks[inc.id] = link.sceneId;
    if (normKey(inc.name)) sceneLinks[normKey(inc.name)] = link.sceneId;
    if (link.ambiguous) {
      ambiguities.push({
        kind: 'scene',
        incoming_id: inc.id || link.sceneId,
        incoming_name: inc.name || link.linkKey,
        candidate_ids: link.candidateIds ?? [],
        candidate_names: link.candidateNames ?? [],
      });
    }

    if (link.matched && link.seriesScene) {
      const seriesLookIds = new Set(link.seriesScene.looks.map((l) => l.id));
      const preferredReuseLookId =
        inc.default_look_id && seriesLookIds.has(inc.default_look_id) ? inc.default_look_id : '';
      const episodeLookCreates = (inc.looks ?? []).filter((lk) => {
        const flags = lk as LongVideoSceneLook & ParseBindFlags;
        if (flags.decision === 'reuse' || seriesLookIds.has(lk.id)) return false;
        return Boolean(flags.episode_only || flags.decision === 'create' || !seriesLookIds.has(lk.id));
      });

      if (preferredReuseLookId || episodeLookCreates.length) {
        const defaultLook =
          preferredReuseLookId
          || (episodeLookCreates.find((l) => l.id === inc.default_look_id)?.id)
          || episodeLookCreates[0]?.id
          || link.seriesScene.default_look_id;
        sceneDefaultLooks[link.sceneId] = defaultLook;
        upsertSeriesSceneRef(link.sceneId, {
          episodeLooks: episodeLookCreates.map(cloneSceneLook),
          defaultLookId: defaultLook,
        });
        continue;
      }

      const cue = sceneCueFromIncoming(inc);
      const sel = selectSceneLookByRules(link.seriesScene, cue);
      sceneDefaultLooks[link.sceneId] = sel.lookId || link.seriesScene.default_look_id;

      if (sel.createdStub && sel.episodeLookStub) {
        upsertSeriesSceneRef(link.sceneId, {
          episodeLooks: [cloneSceneLook(sel.episodeLookStub)],
          defaultLookId: sel.lookId,
        });
      } else {
        upsertSeriesSceneRef(link.sceneId, {
          defaultLookId:
            sel.lookId && sel.lookId !== link.seriesScene.default_look_id
              ? sel.lookId
              : undefined,
        });
      }
      continue;
    }

    const looks =
      inc.looks.length > 0
        ? inc.looks.map((lk) => cloneSceneLook(lk))
        : [{ id: newStableId('esk_'), label: 'default', body: '' }];
    const defaultLookId = looks.find((l) => l.id === inc.default_look_id)?.id ?? looks[0].id;
    sceneDefaultLooks[link.sceneId] = defaultLookId;
    episodeScenesById.set(link.sceneId, {
      id: link.sceneId,
      name: inc.name,
      default_look_id: defaultLookId,
      looks,
      spatial_layout_json: inc.spatial_layout_json,
      grounding_panorama_asset_id: inc.grounding_panorama_asset_id,
      grounding_depth_asset_id: inc.grounding_depth_asset_id,
      time_of_day: inc.time_of_day,
      weather: inc.weather,
    });
    sceneCastById.set(link.sceneId, {
      scene_id: link.sceneId,
      source: 'episode',
      default_look_id: defaultLookId,
    });
    touchSceneOrder(link.sceneId);
  }

  for (const id of castById.keys()) {
    if (!castOrder.includes(id)) castOrder.push(id);
  }
  const cast: EpisodeCastMember[] = [];
  for (const id of castOrder) {
    const m = castById.get(id);
    if (m) cast.push(m);
  }
  const characters = cast
    .filter((m) => m.source === 'episode')
    .map((m) => episodeCharsById.get(m.character_id))
    .filter((c): c is LongVideoCharacter => Boolean(c));

  for (const id of sceneCastById.keys()) {
    if (!sceneOrder.includes(id)) sceneOrder.push(id);
  }
  const scene_cast: EpisodeSceneMember[] = [];
  for (const id of sceneOrder) {
    const m = sceneCastById.get(id);
    if (m) scene_cast.push(m);
  }
  const scenes = scene_cast
    .filter((m) => m.source === 'episode')
    .map((m) => episodeScenesById.get(m.scene_id))
    .filter((s): s is LongVideoScene => Boolean(s));

  return {
    cast,
    characters,
    scene_cast,
    scenes,
    characterLinks,
    sceneLinks,
    characterDefaultLooks,
    sceneDefaultLooks,
    reusedNames: [...new Set(reusedNames)],
    newEpisodeNames: [...new Set(newEpisodeNames)],
    ambiguities,
  };
}

/**
 * Confirm an ambiguous parse entity by linking to a chosen series master,
 * then remap shot cast/scene bindings through the updated link map.
 */
export function confirmEntityLink(opts: {
  ambiguity: EntityAmbiguity;
  chosenId: string;
  characterLinks: CharacterLinkMap;
  sceneLinks: SceneLinkMap;
  shots: LongVideoShotState[];
  characters: LongVideoCharacter[];
  defaultLooks?: Record<string, string>;
}): {
  characterLinks: CharacterLinkMap;
  sceneLinks: SceneLinkMap;
  shots: LongVideoShotState[];
} {
  const characterLinks = { ...opts.characterLinks };
  const sceneLinks = { ...opts.sceneLinks };
  const key = normKey(opts.ambiguity.incoming_name) || opts.ambiguity.incoming_id;
  if (opts.ambiguity.kind === 'character') {
    characterLinks[key] = opts.chosenId;
    characterLinks[opts.ambiguity.incoming_id] = opts.chosenId;
    return {
      characterLinks,
      sceneLinks,
      shots: remapShotsThroughCharacterLinks(
        opts.shots,
        characterLinks,
        opts.characters,
        opts.defaultLooks,
      ),
    };
  }
  sceneLinks[key] = opts.chosenId;
  sceneLinks[opts.ambiguity.incoming_id] = opts.chosenId;
  const shots = opts.shots.map((s) => {
    if (!s.scene_look) return s;
    const sid = s.scene_look.scene_id;
    if (sid === opts.ambiguity.incoming_id || normKey(sid) === key) {
      return {
        ...s,
        scene_look: { ...s.scene_look, scene_id: opts.chosenId },
      };
    }
    return s;
  });
  return { characterLinks, sceneLinks, shots };
}

/** Remap shot cast bindings through character link map (parse name → stable id). */
export function remapShotsThroughCharacterLinks(
  shots: LongVideoShotState[],
  characterLinks: CharacterLinkMap,
  characters: LongVideoCharacter[],
  defaultLooks?: Record<string, string>,
): LongVideoShotState[] {
  const byId = new Map(characters.map((c) => [c.id, c]));
  const resolveId = (raw: string): string | undefined => {
    const t = raw.trim();
    if (!t) return undefined;
    if (byId.has(t)) return t;
    const linked = characterLinks[t] || characterLinks[normKey(t)];
    if (linked && byId.has(linked)) return linked;
    for (const ch of characters) {
      if (characterNameKeys(ch).includes(normKey(t))) return ch.id;
    }
    return undefined;
  };

  return shots.map((shot) => {
    const onScreen = (shot.characters_on_screen ?? [])
      .map((n) => {
        const id = resolveId(n);
        if (!id) return n;
        return byId.get(id)?.name ?? n;
      })
      .filter(Boolean);

    let castLooks: LongVideoShotCastLook[] = (shot.cast_looks ?? [])
      .map((cl) => {
        const id = resolveId(cl.character_id) ?? cl.character_id;
        const ch = byId.get(id);
        const lookId =
          cl.look_id
          || defaultLooks?.[id]
          || ch?.default_look_id
          || ch?.looks[0]?.id
          || '';
        return { character_id: id, look_id: lookId };
      })
      .filter((c) => c.look_id);

    if (!castLooks.length && onScreen.length) {
      castLooks = onScreen
        .map((name) => {
          const id = resolveId(name);
          if (!id) return null;
          const ch = byId.get(id);
          const lookId =
            defaultLooks?.[id] || ch?.default_look_id || ch?.looks[0]?.id || '';
          return lookId ? { character_id: id, look_id: lookId } : null;
        })
        .filter((c): c is LongVideoShotCastLook => Boolean(c));
    }

    return {
      ...shot,
      characters_on_screen: onScreen.length ? onScreen : shot.characters_on_screen,
      cast_looks: castLooks.length ? castLooks : shot.cast_looks,
    };
  });
}

/**
 * Remap all shot cast_looks from old character id to new (manual relink).
 */
export function remapCharacterIdInShots(
  shots: LongVideoShotState[],
  fromId: string,
  toId: string,
  toDefaultLookId: string,
): LongVideoShotState[] {
  return shots.map((shot) => {
    const cast = (shot.cast_looks ?? []).map((cl) =>
      cl.character_id === fromId
        ? { character_id: toId, look_id: cl.look_id || toDefaultLookId }
        : cl,
    );
    return { ...shot, cast_looks: cast.length ? cast : shot.cast_looks };
  });
}
