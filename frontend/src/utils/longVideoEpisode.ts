import type {
  CharacterIdentityAngle,
  CharacterIdentitySheet,
  CharacterIdentityView,
  KeyframeT2iProvenance,
  KeyframeT2iProvenanceSkipReason,
  LongVideoBeatGroup,
  LongVideoChainMode,
  LongVideoCharacter,
  LongVideoCharacterLook,
  LongVideoChapterAnalysis,
  LongVideoFlfMode,
  LongVideoEpisodeState,
  LongVideoProp,
  LongVideoScene,
  LongVideoSceneLook,
  LongVideoSegmentRole,
  LongVideoSelection,
  LongVideoSeriesState,
  LongVideoGenerationTake,
  LongVideoShotCastLook,
  LongVideoShotSceneLook,
  LongVideoShotState,
  ScriptShotListItem,
} from '@/types';
import { effectiveEpisodeRoster, workspaceRosterRevisions } from '@/utils/longVideoSeries';
import { parseCharacterLookBody, parseSceneBeat } from '@/utils/longVideoSceneBeat';

export function resolveLongVideoLocale(locale: string): 'zh' | 'en' {
  return locale.startsWith('zh') ? 'zh' : 'en';
}

export function buildCastVisionBackfillQuestion(
  ch: LongVideoCharacter,
  otherCharacterNames: string[],
  locale: 'zh' | 'en',
): string {
  const others = otherCharacterNames.map((n) => n.trim()).filter(Boolean);
  if (locale === 'zh') {
    return (
      `只描述角色「${ch.name}」的外貌与服饰（发型、脸型、服装、体型），忽略图片中的其他人物。` +
      `不要写剧情或背景故事。用 2-3 句简体中文回答。` +
      (others.length ? `不要描述：${others.join('、')}。` : '')
    );
  }
  return (
    `Describe ONLY the character "${ch.name}" appearance and outfit (hair, face, clothes, body). ` +
    `Ignore other people in the image. No plot. Answer in 2-3 sentences in English.` +
    (others.length ? ` Do not describe: ${others.join(', ')}.` : '')
  );
}

export function buildSceneVisionBackfillQuestion(
  sc: LongVideoScene,
  look: LongVideoSceneLook,
  locale: 'zh' | 'en',
): string {
  if (locale === 'zh') {
    return (
      `只描述环境与置景：空间结构、光线、天气、非人物陈设与色调。` +
      `若画面有人，完全忽略人物及其服装、随身物品、动作，不要用「人物」「角色」「衣服」等词复述；只写无人空镜可见的环境。` +
      `用 2-4 句简体中文回答。场景：（${look.label}）`
    );
  }
  return (
    `Describe ONLY the environment/set: spatial layout, lighting, weather, fixed props, and palette. ` +
    `If any person appears, completely omit them and their clothes, handheld props, and actions. Do not restate people or clothing in a negative sentence; describe only the empty set. ` +
    `Answer in 2-4 sentences in English. Location: ${sc.name} (${look.label})`
  );
}

export function buildKeyframeConsistencyQuestion(locale: 'zh' | 'en'): string {
  if (locale === 'zh') {
    return (
      '对比身份参考图与分镜图：角色面部、发型、服饰是否一致？' +
      '若明显不一致，用一句简体中文说明差异；若基本一致，只回复「一致」。'
    );
  }
  return (
    'Compare the portrait reference and storyboard frame: face, hair, outfit consistency. ' +
    'If mismatch, one sentence in English on the gap; if OK, reply "consistent" only.'
  );
}

/** Episode-driven cast / scene image size (`output_size`). */
export function episodeReferencePixels(outputSize?: string | null): { width: number; height: number } {
  const m = /(\d+)\s*[x×]\s*(\d+)/i.exec((outputSize || '').trim());
  const width = Number(m?.[1]);
  const height = Number(m?.[2]);
  if (width > 0 && height > 0) return { width, height };
  return { width: 1280, height: 720 };
}

/** High-resolution identity assets are fixed, independent of episode output size. */
export const IDENTITY_SHEET_PIXELS = { width: 2880, height: 1440 };
export const IDENTITY_PANEL_PIXELS = { width: 960, height: 1440 };
export const WARDROBE_REFERENCE_PIXELS = { width: 1024, height: 1536 };
export const PROP_REFERENCE_PIXELS = { width: 1024, height: 1024 };
export const IDENTITY_SHEET_PANEL_ANGLES: CharacterIdentityAngle[] = ['front', 'three_quarter', 'profile'];

/** Scene plates keep the project frame ratio, upscaled to a 4MP-class reference. */
export function sceneReferencePixels(outputSize?: string | null): { width: number; height: number } {
  const base = episodeReferencePixels(outputSize);
  const maxPixels = 2048 * 2048;
  const edgeScale = 2560 / Math.max(base.width, base.height);
  const pixelScale = Math.sqrt(maxPixels / (base.width * base.height));
  const scale = Math.min(edgeScale, pixelScale);
  const round8 = (value: number) => Math.max(8, Math.round(value / 8) * 8);
  return { width: round8(base.width * scale), height: round8(base.height * scale) };
}

export function identitySheetCropRects(width = IDENTITY_SHEET_PIXELS.width, height = IDENTITY_SHEET_PIXELS.height) {
  const panelWidth = Math.floor(width / 3);
  const rect = (index: number) => ({ x: index * panelWidth, y: 0, width: panelWidth, height });
  return {
    front: rect(0),
    three_quarter: rect(1),
    profile: rect(2),
    face: { x: 0, y: 0, width: panelWidth, height: Math.min(panelWidth, height) },
  };
}

/** All identity-sheet angles (front is master). */
export const CHARACTER_IDENTITY_ANGLES: CharacterIdentityAngle[] = [
  'front',
  'three_quarter',
  'profile',
  'back',
  'full_body',
];

/** Core angles required for a strong identity pack. */
export const CHARACTER_IDENTITY_CORE_ANGLES: CharacterIdentityAngle[] = [
  'front',
  'three_quarter',
  'profile',
];

export function emptyIdentitySheet(): CharacterIdentitySheet {
  return {
    master_angle: 'front',
    views: CHARACTER_IDENTITY_ANGLES.map((angle) => ({ angle })),
  };
}

export function lookWardrobeRefId(lk: LongVideoCharacterLook | undefined | null): string | undefined {
  if (!lk) return undefined;
  const id = lk.wardrobe_ref_asset_id?.trim();
  return id || undefined;
}

export function identityViewOf(
  sheet: CharacterIdentitySheet | undefined | null,
  angle: CharacterIdentityAngle,
): CharacterIdentityView | undefined {
  return sheet?.views.find((v) => v.angle === angle);
}

export function identityViewAssetId(
  ch: LongVideoCharacter | undefined | null,
  angle: CharacterIdentityAngle,
): string | undefined {
  const id = identityViewOf(ch?.identity_sheet, angle)?.asset_id?.trim();
  return id || undefined;
}

export function identityFrontAssetId(ch: LongVideoCharacter | undefined | null): string | undefined {
  return identityViewAssetId(ch, 'front');
}

export function identityFaceAssetId(ch: LongVideoCharacter | undefined | null): string | undefined {
  const id = ch?.identity_sheet?.face_asset_id?.trim();
  return id || undefined;
}

/** Pick the identity crop that matches the shot, not every available angle. */
export function identityReferenceForShot(
  ch: LongVideoCharacter,
  opts?: { shotSize?: string; visibility?: string; preferFace?: boolean },
): { assetId?: string; angle?: CharacterIdentityAngle } | undefined {
  const size = (opts?.shotSize ?? '').toLowerCase();
  const visibility = (opts?.visibility ?? '').toLowerCase();
  const face = identityFaceAssetId(ch);
  const pick = (angle: CharacterIdentityAngle) => {
    const id = identityViewAssetId(ch, angle);
    return id ? { assetId: id, angle } : undefined;
  };
  if (visibility === 'silhouette') {
    return pick('back') ?? pick('full_body') ?? (face ? { assetId: face } : undefined);
  }
  if (/extreme_close|close|特写|近景/.test(size) || opts?.preferFace) {
    return face ? { assetId: face } : pick('front');
  }
  if (/wide|full|全景|远景/.test(size)) {
    return pick('full_body') ?? pick('front') ?? (face ? { assetId: face } : undefined);
  }
  if (/medium|中景/.test(size)) {
    return pick('three_quarter') ?? pick('front') ?? (face ? { assetId: face } : undefined);
  }
  return face ? { assetId: face } : pick('front');
}

/** Prefer front, then three_quarter, profile — for generation / bindings. */
export function collectIdentityAssetIds(
  ch: LongVideoCharacter,
  order: CharacterIdentityAngle[] = CHARACTER_IDENTITY_CORE_ANGLES,
): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  const face = identityFaceAssetId(ch);
  if (face) {
    seen.add(face);
    out.push(face);
  }
  for (const angle of order) {
    const id = identityViewAssetId(ch, angle);
    if (!id || seen.has(id)) continue;
    seen.add(id);
    out.push(id);
  }
  return out;
}

/** Normalize identity angle slots without changing authored asset bindings. */
export function normalizeCharacterIdentity(ch: LongVideoCharacter): LongVideoCharacter {
  const byAngle = new Map<CharacterIdentityAngle, CharacterIdentityView>();
  for (const v of ch.identity_sheet?.views ?? []) {
    byAngle.set(v.angle, { ...v });
  }
  const looks: LongVideoCharacterLook[] = [];
  const seenLookIds = new Set<string>();
  for (const lk of ch.looks ?? []) {
    if (!lk?.id || seenLookIds.has(lk.id)) continue;
    seenLookIds.add(lk.id);
    looks.push(lk);
  }
  const default_look_id =
    (ch.default_look_id && looks.some((lk) => lk.id === ch.default_look_id) && ch.default_look_id)
    || looks[0]?.id
    || ch.default_look_id
    || '';
  return {
    ...ch,
    looks,
    default_look_id,
    identity_sheet: {
      master_angle: 'front',
      views: CHARACTER_IDENTITY_ANGLES.map((angle) => byAngle.get(angle) ?? { angle }),
      ...(ch.identity_sheet?.sheet_asset_id ? { sheet_asset_id: ch.identity_sheet.sheet_asset_id } : {}),
      ...(ch.identity_sheet?.face_asset_id ? { face_asset_id: ch.identity_sheet.face_asset_id } : {}),
      ...(ch.identity_sheet?.sheet_prompt ? { sheet_prompt: ch.identity_sheet.sheet_prompt } : {}),
    },
  };
}

export function normalizeCharacterRoster(characters: LongVideoCharacter[]): LongVideoCharacter[] {
  return characters.map(normalizeCharacterIdentity);
}

export function patchIdentityView(
  ch: LongVideoCharacter,
  angle: CharacterIdentityAngle,
  patch: {
    asset_id?: string | null;
    prompt?: string | null;
    source?: CharacterIdentityView['source'] | null;
  },
): LongVideoCharacter {
  const base = normalizeCharacterIdentity(ch);
  const frontChanged = angle === 'front' && 'asset_id' in patch
    && (patch.asset_id ?? '') !== (identityViewOf(base.identity_sheet, 'front')?.asset_id ?? '');
  const views = base.identity_sheet!.views.map((v) => {
    // Descendant views and wardrobe refs inherit pixels from the front master.
    // Never leave those stale references marked ready after replacing/clearing it.
    if (frontChanged && v.angle !== 'front') return { angle: v.angle };
    if (v.angle !== angle) return v;
    const next: CharacterIdentityView = { ...v };
    if (patch.asset_id === null) {
      delete next.asset_id;
      delete next.crop;
    } else if (patch.asset_id !== undefined) {
      next.asset_id = patch.asset_id;
      delete next.crop;
    }
    if (patch.prompt === null) delete next.prompt;
    else if (patch.prompt !== undefined) next.prompt = patch.prompt;
    if (patch.source === null) delete next.source;
    else if (patch.source !== undefined) next.source = patch.source;
    return next;
  });
  const looks = frontChanged
    ? base.looks.map((lk) => {
        const next = { ...lk };
        delete next.wardrobe_ref_asset_id;
        delete next.vision_description;
        return next;
      })
    : base.looks;
  const sheet = { ...base.identity_sheet!, master_angle: 'front' as const, views };
  if (frontChanged) {
    delete sheet.sheet_asset_id;
    delete sheet.face_asset_id;
    delete sheet.sheet_prompt;
  }
  return { ...base, looks, identity_sheet: sheet };
}

/** Replace the identity pack from one generated sheet: core views are crops,
 * face is a 1:1 crop, and previously-derived back/full-body/wardrobe refs are
 * invalidated because the identity itself changed. */
export function patchIdentitySheetPack(
  ch: LongVideoCharacter,
  pack: {
    sheetAssetId: string;
    faceAssetId: string;
    sheetPrompt: string;
    views: Partial<Record<CharacterIdentityAngle, { asset_id: string; crop: { x: number; y: number; width: number; height: number } }>>;
  },
): LongVideoCharacter {
  const base = normalizeCharacterIdentity(ch);
  const views = base.identity_sheet!.views.map((view) => {
    const crop = pack.views[view.angle];
    if (crop) {
      return { angle: view.angle, asset_id: crop.asset_id, source: 'sheet' as const, crop: crop.crop };
    }
    if (view.angle === 'back' || view.angle === 'full_body') return { angle: view.angle };
    return view;
  });
  const looks = base.looks.map((look) => {
    const next = { ...look };
    delete next.wardrobe_ref_asset_id;
    delete next.vision_description;
    return next;
  });
  return {
    ...base,
    looks,
    identity_sheet: {
      master_angle: 'front',
      views,
      sheet_asset_id: pack.sheetAssetId,
      face_asset_id: pack.faceAssetId,
      sheet_prompt: pack.sheetPrompt,
    },
  };
}

export const SCENE_ENV_NEGATIVE_ZH =
  '人物, 任何人, 人群, 人潮, 人流, 人头, 路人, 行人, 顾客, 观众, 游客, 群众, 保安, 警察, 人脸, 人体, 人影, 背影, 剪影, 肖像, 大头照, 服装模特, 手持道具, 招牌文字, 横幅文字, 文字, 水印, 畸形, 低质量';
export const SCENE_ENV_NEGATIVE_EN =
  'people, person, human, crowd, crowds, shoppers, bystanders, pedestrians, visitors, spectators, audience, security guards, police, face, human body, human silhouette, back view of a person, portrait, headshot, clothing model, handheld props, signage text, banner text, text, watermark, deformed, low quality';

/** Strong positive exclusion for scene refs; storyboard cast prompts remain separate. */
function emptyScenePromptDirective(locale: 'zh' | 'en'): string {
  return locale === 'zh'
    ? '纯无人空镜，画面中绝对不要出现任何人物、人脸、人体、人影、背影或人物穿着的服饰；服装、手持物仅可作为无人陈设展示。'
    : 'Completely unpopulated environment only. Absolutely no people, faces, bodies, human silhouettes, back views, or clothing worn by a person. Clothing and handheld items may appear only as unowned set dressing.';
}

export const PORTRAIT_NEGATIVE_PROMPT_ZH =
  '剧情场景，环境叙事，额外人物，额外角色，多余人物，背景人物，与人物设定无关的环境、陈设、道具、标识和可读内容';
export const PORTRAIT_NEGATIVE_PROMPT_EN =
  'narrative scene, environmental storytelling, extra people, background people, environment, set dressing, props, insignia or readable content unrelated to this character reference';

/** Artifact-type constraints, not content blacklists. The story registry owns the subject. */
function portraitStudioPromptDirective(locale: 'zh' | 'en', scope: 'identity' | 'wardrobe'): string {
  if (locale === 'zh') {
    return scope === 'identity'
      ? '这是跨场景复用的人物身份设定，不是剧情画面。只呈现一名人物的稳定外观，采用无叙事信息的纯净背景；不承载任何场景、动作、剧情状态或临时装扮信息。'
      : '这是指定装扮的人物设定，不是剧情画面。采用无叙事信息的纯净背景，只呈现该人物与结构化装扮字段明确描述的外观，不补充场景、动作、剧情状态或无关陈设。';
  }
  return scope === 'identity'
    ? 'This is a reusable character identity sheet, not a narrative frame. Show one person with stable appearance against a clean non-narrative background; no scene, action, story state or temporary-look information.'
    : 'This is a specified-look character sheet, not a narrative frame. Use a clean non-narrative background and show only the person and appearance explicitly described by the structured look fields; no added scene, action, story state or unrelated set dressing.';
}

/** Minimum keyframes required to form at least one I2V segment. */
export const MIN_LONG_VIDEO_KEYFRAMES = 2;

/** Default I2V segment length when a shot has no ``duration_sec``. */
export const DEFAULT_SHOT_DURATION_SEC = 5;

/** Soft max per-shot I2V duration (sec) for planning / UI options. */
export const MAX_SHOT_DURATION_SEC = 15;

/** Preset choices for default segment duration. */
export const SEGMENT_DURATION_CHOICES = [4, 5, 8, 10, 12, 15] as const;

export interface StoryboardReadiness {
  total: number;
  keyframeCount: number;
  motionCount: number;
  motionTotal: number;
  segmentCount: number;
  mergeReady: boolean;
}

export function computeStoryboardReadiness(shots: LongVideoShotState[]): StoryboardReadiness {
  const total = shots.length;
  const keyframeCount = shots.filter((s) => Boolean(s.keyframe_asset_id)).length;
  const motionCount = shots.filter((s) => Boolean(s.motion_prompt?.trim())).length;
  const segmentCount = shots.filter(
    (s) => Boolean(s.segment_asset_id) && s.status === 'segment_ready',
  ).length;
  const mergeReady =
    total > 0 && shots.every((s) => s.status === 'segment_ready' && Boolean(s.segment_asset_id));
  return { total, keyframeCount, motionCount, motionTotal: total, segmentCount, mergeReady };
}

const SHOT_SIZE_LABELS: Record<string, { zh: string; en: string }> = {
  wide: { zh: '全景', en: 'Wide' },
  full: { zh: '全景', en: 'Full shot' },
  full_shot: { zh: '全景', en: 'Full shot' },
  medium_wide: { zh: '中全景', en: 'Medium wide' },
  medium: { zh: '中景', en: 'Medium' },
  medium_close: { zh: '中近景', en: 'Medium close-up' },
  close: { zh: '近景', en: 'Close-up' },
  close_up: { zh: '近景', en: 'Close-up' },
  extreme_close: { zh: '特写', en: 'Extreme close-up' },
  extreme_close_up: { zh: '特写', en: 'Extreme close-up' },
};

/** Localized display label for the parser's shot_size enum. */
export function shotSizeDisplayLabel(value: string | undefined | null, locale: 'zh' | 'en'): string {
  const raw = (value ?? '').trim();
  if (!raw) return '';
  const key = raw.toLowerCase().replace(/[\s-]+/g, '_');
  const row = SHOT_SIZE_LABELS[key];
  if (row) return row[locale];
  // Parsed data may already carry a localized label.
  return raw;
}

export function shotDurationLabel(seconds: number, locale: 'zh' | 'en'): string {
  const n = Number.isFinite(seconds) ? Math.round(seconds * 10) / 10 : 0;
  return locale === 'zh' ? `${n} 秒` : `${n}s`;
}

export function shotDurationSec(shot: LongVideoShotState | undefined, fallback = DEFAULT_SHOT_DURATION_SEC): number {
  const sec = shot?.duration_sec;
  return typeof sec === 'number' && sec > 0 ? sec : fallback;
}

const ACTION_BEAT_RE = /追逐|大战|决斗|战斗|打斗|交锋|对决|厮杀|爆炸|chase|fight|battle|duel|combat|explosion/i;
const ESTABLISHING_BEAT_RE = /远景|全景|建立|航拍|俯瞰|空镜|establishing|wide shot|aerial/i;

function beatDurationWeight(beat: string): number {
  const text = beat.trim();
  let weight = Math.max(1, text.length ** 0.45);
  if (ACTION_BEAT_RE.test(text)) weight *= 1.35;
  if (ESTABLISHING_BEAT_RE.test(text)) weight *= 0.85;
  return weight;
}

/** Soft-budget per-shot I2V durations (sec). Sum may differ from target. */
export function allocateShotDurations(options: {
  sceneCount: number;
  targetDurationSec: number;
  defaultSegmentSec?: number;
  beatTexts?: string[];
  minSec?: number;
  maxSec?: number;
}): number[] {
  const count = Math.max(1, options.sceneCount);
  const lo = Math.max(0.5, options.minSec ?? 2);
  const hi = Math.max(lo, options.maxSec ?? MAX_SHOT_DURATION_SEC);
  const defaultSeg = Math.max(lo, Math.min(hi, options.defaultSegmentSec ?? DEFAULT_SHOT_DURATION_SEC));
  const target = Math.max(defaultSeg, options.targetDurationSec);
  const beatTexts = options.beatTexts ?? [];
  const weights = Array.from({ length: count }, (_, i) =>
    beatTexts[i] ? beatDurationWeight(beatTexts[i]) : 1,
  );
  const totalWeight = weights.reduce((sum, w) => sum + w, 0) || count;
  return weights.map((w) => {
    const raw = target * (w / totalWeight);
    const rounded = Math.max(lo, Math.min(hi, Math.round(raw)));
    return rounded >= 1 ? rounded : Math.round(raw * 2) / 2;
  });
}

export function totalShotDurationSec(shots: LongVideoShotState[], fallback = DEFAULT_SHOT_DURATION_SEC): number {
  if (!shots.length) return 0;
  return shots.reduce((sum, shot) => sum + shotDurationSec(shot, fallback), 0);
}

export function effectiveShotChainMode(
  shot: LongVideoShotState | undefined,
  defaultMode: LongVideoChainMode,
): LongVideoChainMode {
  const mode = shot?.chain_mode;
  if (mode === 'first_last' || shot?.flf_mode === 'first_last') {
    return 'first_last';
  }
  if (mode === 'keyframe_only' || mode === 'last_frame' || mode === 'reference_r2v') {
    return mode;
  }
  if (shot?.start_frame_mode === 'prev_segment_tail' || shot?.flf_mode === 'continuation') {
    return 'last_frame';
  }
  return defaultMode;
}

export function findFaceAnchorShot(
  shots: LongVideoShotState[],
  shot: LongVideoShotState | undefined,
): LongVideoShotState | undefined {
  if (!shot) return undefined;
  if (shot.segment_role === 'face_anchor') return shot;
  const anchorId = shot.face_anchor_shot_id?.trim();
  if (anchorId) {
    const byId = shots.find((s) => s.id === anchorId);
    if (byId) return byId;
  }
  const groupId = shot.segment_group_id;
  if (groupId) {
    return shots.find((s) => s.segment_group_id === groupId && s.segment_role === 'face_anchor');
  }
  return undefined;
}

export function groupShotsByBeat(shots: LongVideoShotState[]): LongVideoBeatGroup[] {
  const order: string[] = [];
  const map = new Map<string, LongVideoBeatGroup>();
  shots.forEach((shot, index) => {
    const groupId = shot.segment_group_id || `shot_${index}`;
    let group = map.get(groupId);
    if (!group) {
      group = {
        groupId,
        beatIndex:
          typeof shot.narrative_beat_index === 'number' && shot.narrative_beat_index >= 0
            ? shot.narrative_beat_index
            : order.length,
        displayIndex: order.length,
        title: (shot.scene_prompt || shot.visual_prompt || '').trim().slice(0, 40) || groupId,
        shotIndices: [],
      };
      map.set(groupId, group);
      order.push(groupId);
    }
    group.shotIndices.push(index);
  });
  return order.map((id) => map.get(id)!);
}

/** Storyboard groups must mirror the server's compiled ShotGroups, not the
 * per-shot beat hints. Preview order is the authoritative rail order. */
export function groupShotsByPreview(
  shots: LongVideoShotState[],
  previews: Array<{ group_id: string; shot_ids: string[] }> | null | undefined,
): LongVideoBeatGroup[] {
  if (!previews?.length) return groupShotsByBeat(shots);
  const indexById = new Map(shots.map((shot, index) => [shot.id, index]));
  return previews
    .map((preview, index) => {
      const shotIndices = preview.shot_ids
        .map((id) => indexById.get(id))
        .filter((idx): idx is number => typeof idx === 'number');
      const first = shots[shotIndices[0] ?? -1];
      return {
        groupId: preview.group_id,
        beatIndex: index,
        displayIndex: index,
        title: (first?.scene_prompt || preview.group_id).trim(),
        shotIndices,
      };
    })
    .filter((group) => group.shotIndices.length > 0);
}

export function beatGroupProgress(
  shots: LongVideoShotState[],
  group: LongVideoBeatGroup,
): 'needs_anchor' | 'anchor_ready' | 'group_ready' {
  const groupShots = group.shotIndices.map((i) => shots[i]).filter(Boolean);
  const anchor = groupShots.find((s) => s.segment_role === 'face_anchor');
  if (anchor && !anchor.keyframe_asset_id) return 'needs_anchor';
  const needsKeyframe = groupShots.filter(
    (s) =>
      s.segment_role !== 'tail_continuation' &&
      s.start_frame_mode !== 'anchor_link' &&
      s.segment_role !== 'face_anchor',
  );
  if (needsKeyframe.some((s) => !s.keyframe_asset_id && s.segment_role !== 'post_anchor')) {
    if (anchor && anchor.keyframe_asset_id) return 'anchor_ready';
    return 'needs_anchor';
  }
  if (groupShots.some((s) => !s.segment_asset_id && shotVideoPrompt(s))) return 'anchor_ready';
  return 'group_ready';
}

export interface GroupGenerationPlan {
  keyframeIndices: number[];
  segmentIndices: number[];
}

/** DAG plan for one beat group: keyframes first, then segments in timeline order. */
export function planGroupGeneration(
  lv: { shots: LongVideoShotState[]; chain_mode?: LongVideoChainMode; characters?: import('@/types').LongVideoCharacter[]; script_pipeline?: { workflow?: { status?: string } } },
  group: LongVideoBeatGroup,
): GroupGenerationPlan {
  const keyframeIndices: number[] = [];
  const segmentIndices: number[] = [];
  const omni = lv.script_pipeline?.workflow?.status === 'completed';
  for (const idx of group.shotIndices) {
    const shot = lv.shots[idx];
    if (!shot) continue;
    if (!omni && shotNeedsKeyframe(shot) && !shot.keyframe_asset_id) {
      keyframeIndices.push(idx);
    }
  }
  for (const idx of group.shotIndices) {
    const shot = lv.shots[idx];
    if (!shot || !shotVideoPrompt(shot) || shot.segment_asset_id) continue;
    if (canGenerateSegmentShot(lv, idx)) segmentIndices.push(idx);
  }
  return { keyframeIndices, segmentIndices };
}

export function allPendingAnchorKeyframeIndices(shots: LongVideoShotState[]): number[] {
  return shots
    .map((s, i) => (s.segment_role === 'face_anchor' && !s.keyframe_asset_id ? i : -1))
    .filter((i) => i >= 0);
}

export function allPendingSegmentIndices(
  lv: { shots: LongVideoShotState[]; chain_mode?: LongVideoChainMode; characters?: LongVideoCharacter[]; script_pipeline?: { workflow?: { status?: string } } },
): number[] {
  const groups = groupShotsByBeat(lv.shots);
  const omni = lv.script_pipeline?.workflow?.status === 'completed';
  const out: number[] = [];
  for (const group of groups) {
    const st = beatGroupProgress(lv.shots, group);
    if (!omni && st === 'needs_anchor') continue;
    for (const idx of group.shotIndices) {
      const shot = lv.shots[idx];
      if (!shot || !shotVideoPrompt(shot) || shot.segment_asset_id) continue;
      if (canGenerateSegmentShot(lv, idx)) out.push(idx);
    }
  }
  return out.sort((a, b) => a - b);
}

export function groupHasFaceAnchor(shots: LongVideoShotState[], groupId: string): boolean {
  return shots.some((s) => s.segment_group_id === groupId && s.segment_role === 'face_anchor');
}

function isWideShotSize(shotSize: string): boolean {
  const s = shotSize.toLowerCase();
  return /远景|广角|wide|full|establishing|long/.test(s) || s.includes('远');
}

function anchorShotIdForGroup(groupId: string): string {
  const slug = groupId.replace(/[^a-zA-Z0-9_]/g, '_');
  return `anchor_${slug}_face`;
}

/** Rule-based pre / face_anchor / post split (mirrors backend _rule_split_beat). */
export function buildAnchorSplitShotsFromSource(
  source: LongVideoShotState,
  opts: { groupId: string; beatIndex: number; reachability?: 'identity_critical' | 'action_wide' },
): LongVideoShotState[] {
  const beatDur = shotDurationSec(source);
  const visual = (source.start_visual_prompt || source.visual_prompt || '').trim();
  const shotSize = /远景|广角|wide/i.test(visual) ? '远景' : '中景';
  const reach = opts.reachability ?? 'identity_critical';
  const groupId = opts.groupId;
  const anchorId = anchorShotIdForGroup(groupId);

  const anchorDur = Math.min(3, Math.max(1.5, beatDur * 0.25));
  const remain = Math.max(2, beatDur - anchorDur);
  const preDur =
    isWideShotSize(shotSize) || reach === 'action_wide'
      ? Math.round(remain * 0.45 * 10) / 10
      : 0;
  const postDur = Math.round((remain - preDur) * 10) / 10;

  const shared = {
    scene_prompt: source.scene_prompt,
    cast_looks: source.cast_looks ? [...source.cast_looks] : undefined,
    scene_look: source.scene_look,
    video_prompt: source.video_prompt,
    motion_prompt: source.motion_prompt,
  };

  const parts: LongVideoShotState[] = [];
  let partIdx = 0;

  if (preDur >= 2) {
    parts.push({
      ...createEmptyShot(partIdx, `${groupId}_pre`),
      ...shared,
      segment_role: 'pre_anchor',
      segment_group_id: groupId,
      segment_group_index: partIdx++,
      face_anchor_shot_id: anchorId,
      flf_mode: 'none',
      duration_sec: preDur,
      visual_prompt: visual,
      start_visual_prompt: visual,
      end_visual_prompt: source.end_visual_prompt || '',
    });
  }

  parts.push({
    ...createEmptyShot(partIdx, anchorId),
    ...shared,
    segment_role: 'face_anchor',
    segment_group_id: groupId,
    segment_group_index: partIdx++,
    face_anchor_shot_id: anchorId,
    flf_mode: 'none',
    duration_sec: anchorDur,
    visual_prompt: source.anchor_visual_prompt || visual,
    anchor_visual_prompt: source.anchor_visual_prompt || `【特写】${visual}`,
    start_visual_prompt: source.anchor_visual_prompt || `【特写】${visual}`,
  });

  if (postDur >= 2) {
    parts.push({
      ...createEmptyShot(partIdx, `${groupId}_post`),
      ...shared,
      segment_role: 'post_anchor',
      segment_group_id: groupId,
      segment_group_index: partIdx++,
      face_anchor_shot_id: anchorId,
      start_frame_mode: 'anchor_link',
      flf_mode: 'none',
      chain_mode: 'keyframe_only',
      duration_sec: postDur,
      visual_prompt: visual,
      start_visual_prompt: visual,
    });
  }

  if (!parts.length) {
    parts.push({
      ...createEmptyShot(0, anchorId),
      ...shared,
      segment_role: 'face_anchor',
      segment_group_id: groupId,
      segment_group_index: 0,
      face_anchor_shot_id: anchorId,
      duration_sec: beatDur,
      visual_prompt: visual,
      anchor_visual_prompt: `【特写】${visual}`,
    });
  }

  return parts;
}

/** Insert face_anchor sub-segments into a group that has none (establishing / keyframe). */
export function insertFaceAnchorIntoGroup(
  shots: LongVideoShotState[],
  groupId: string,
): LongVideoShotState[] {
  if (groupHasFaceAnchor(shots, groupId)) return shots;
  const groups = groupShotsByBeat(shots);
  const group = groups.find((g) => g.groupId === groupId);
  if (!group?.shotIndices.length) return shots;

  const groupShots = group.shotIndices.map((i) => shots[i]!);
  const combinedDur = groupShots.reduce((sum, s) => sum + shotDurationSec(s), 0);
  const template: LongVideoShotState = {
    ...groupShots[0]!,
    duration_sec: combinedDur,
    keyframe_asset_id: undefined,
    segment_asset_id: undefined,
    end_frame_asset_id: undefined,
    status: 'draft',
  };
  const newParts = buildAnchorSplitShotsFromSource(template, {
    groupId,
    beatIndex: group.beatIndex,
  });
  const next = [...shots];
  next.splice(group.shotIndices[0]!, group.shotIndices.length, ...newParts);
  return next.map((s, i) => ({ ...s, order: i }));
}

/** Rule resplit: replace an entire beat group with fresh anchor-aware segments. */
export function resplitBeatGroupRule(
  shots: LongVideoShotState[],
  groupId: string,
): LongVideoShotState[] {
  const groups = groupShotsByBeat(shots);
  const group = groups.find((g) => g.groupId === groupId);
  if (!group?.shotIndices.length) return shots;

  const groupShots = group.shotIndices.map((i) => shots[i]!);
  const combinedDur = groupShots.reduce((sum, s) => sum + shotDurationSec(s), 0);
  const template: LongVideoShotState = {
    ...groupShots[0]!,
    duration_sec: combinedDur,
    keyframe_asset_id: undefined,
    segment_asset_id: undefined,
    end_frame_asset_id: undefined,
    status: 'draft',
  };
  const newParts = buildAnchorSplitShotsFromSource(template, {
    groupId,
    beatIndex: group.beatIndex,
  });
  const next = [...shots];
  next.splice(group.shotIndices[0]!, group.shotIndices.length, ...newParts);
  return next.map((s, i) => ({ ...s, order: i }));
}

export function selectedBeatGroupId(
  shots: LongVideoShotState[],
  selection: LongVideoSelection | null | undefined,
): string | null {
  if (!selection) return null;
  if (selection.kind === 'beat_group') return selection.groupId;
  if (selection.kind === 'segment' || selection.kind === 'clip') {
    const shot = shots[selection.index];
    if (!shot) return null;
    // groupShotsByBeat assigns a stable fallback id to ungrouped shots; the
    // toolbar must resolve the same id or "current group" points at nothing.
    return shot.segment_group_id?.trim() || `shot_${selection.index}`;
  }
  return null;
}

export function segmentRoleLabelKey(role: LongVideoSegmentRole | null | undefined): string {
  return `video.longVideoRole${String(role || 'keyframe')
    .split('_')
    .filter(Boolean)
    .map((p) => p.charAt(0).toUpperCase() + p.slice(1))
    .join('')}`;
}

/** T2I source text by segment role. */
export function shotKeyframeText(shot: LongVideoShotState | undefined): string {
  if (!shot) return '';
  if (shot.segment_role === 'face_anchor') {
    return (shot.anchor_visual_prompt || shot.start_visual_prompt || shot.visual_prompt || '').trim();
  }
  return (shot.start_visual_prompt || shot.visual_prompt || '').trim();
}

export function shotEndFrameText(shot: LongVideoShotState | undefined): string {
  if (!shot) return '';
  return (shot.end_visual_prompt || '').trim();
}

/** I2V clip prompt (video-first pipeline). */
export function shotVideoPrompt(shot: LongVideoShotState | undefined): string {
  if (!shot) return '';
  const video = (shot.video_prompt || '').trim();
  const motion = (shot.motion_prompt || '').trim();
  if (video && motion && video !== motion) return motion;
  return video || motion || (shot.visual_prompt || '').trim();
}

/** Human-readable I2V submit summary for inspector preview. */
export function segmentVideoSubmitPreview(
  shot: LongVideoShotState,
  shots: LongVideoShotState[],
  opts: {
    chainMode?: LongVideoChainMode;
    locale?: 'zh' | 'en';
    shotIndex?: number;
    characters?: LongVideoCharacter[];
  },
): string {
  const locale = opts.locale ?? (/[\u4e00-\u9fff]/.test(shotVideoPrompt(shot)) ? 'zh' : 'en');
  const idx = opts.shotIndex ?? shots.findIndex((s) => s.id === shot.id);
  const srcId =
    idx >= 0
      ? segmentI2vSourceAssetId({ shots, chain_mode: opts.chainMode }, idx)
      : shot.keyframe_asset_id;
  const chain = effectiveShotChainMode(shot, opts.chainMode ?? 'keyframe_only');
  const rawMotion = shotVideoPrompt(shot);
  const refBindings =
    idx >= 0
      ? buildSegmentReferenceBindings(
          { shots, chain_mode: opts.chainMode, characters: opts.characters },
          idx,
          opts.characters ?? [],
        ).filter((b) => b.purpose === 'identity')
      : [];
  const prompt = rawMotion
    ? enhanceSegmentVideoPrompt(rawMotion, {
        locale,
        chainMode: chain,
        referenceBindings: refBindings,
      })
    : '';
  const lines: string[] = [];
  if (prompt) {
    const heading = locale === 'zh' ? '## 片段运动' : '## Clip motion';
    lines.push(`${heading}\n\n${prompt}`);
  }
  const meta: string[] = [];
  const chainLabel =
    locale === 'zh'
      ? { keyframe_only: '分镜图衔接', last_frame: '尾帧衔接', reference_r2v: '角色参考 R2V', first_last: '首尾帧' }[
          chain
        ] ?? chain
      : chain;
  meta.push(locale === 'zh' ? `衔接：${chainLabel}` : `Chain: ${chainLabel}`);
  if (srcId) {
    meta.push(locale === 'zh' ? `首帧源：asset:${srcId}` : `Start frame: asset:${srcId}`);
  } else if (shot.start_frame_mode === 'anchor_link') {
    meta.push(locale === 'zh' ? '首帧源：组内人脸锚点' : 'Start frame: face anchor in group');
  }
  if (meta.length) {
    const note = locale === 'zh' ? '## 提交说明' : '## Submit notes';
    lines.push(`${note}\n\n${meta.map((m) => `- ${m}`).join('\n')}`);
  }
  return lines.join('\n\n').trim();
}

export function shotNeedsKeyframe(shot: LongVideoShotState | undefined): boolean {
  if (!shot) return true;
  if (shot.segment_role === 'tail_continuation') return false;
  if (shot.start_frame_mode === 'prev_segment_tail') return false;
  if (shot.start_frame_mode === 'anchor_link') return false;
  return true;
}

export function shotNeedsStartFrame(shot: LongVideoShotState | undefined): boolean {
  if (!shot) return false;
  return shot.segment_role === 'pre_anchor' || shot.segment_role === 'establishing' || shot.segment_role === 'keyframe';
}

export function shotNeedsEndFrame(shot: LongVideoShotState | undefined): boolean {
  if (!shot) return false;
  return shot.segment_role === 'pre_anchor' && shot.flf_mode === 'first_last';
}

/** Resolved tail-frame asset for last_frame chain (no keyframe fallback). */
export function lastFrameChainStartAssetId(
  shot: LongVideoShotState,
  prevShot: LongVideoShotState | undefined,
): string | undefined {
  const fromShot = (shot.start_frame_asset_id ?? shot.prev_tail_frame_asset_id ?? '').trim();
  if (fromShot) return fromShot;
  const fromPrev = (prevShot?.end_frame_asset_id ?? '').trim();
  return fromPrev || undefined;
}

/** I2V submit: last_frame uses extracted tail frame only (not prior keyframes). */
export function segmentI2vSourceAssetId(
  lv: { shots: LongVideoShotState[]; chain_mode?: LongVideoChainMode },
  index: number,
): string | undefined {
  const shot = lv.shots[index];
  if (!shot) return undefined;
  const chainMode = effectiveShotChainMode(shot, lv.chain_mode ?? 'keyframe_only');
  if (chainMode === 'last_frame' && index > 0) {
    const prev = lv.shots[index - 1];
    if (!prev?.segment_asset_id) return undefined;
    return lastFrameChainStartAssetId(shot, prev);
  }
  if (shot.start_frame_mode === 'anchor_link') {
    const anchor = findFaceAnchorShot(lv.shots, shot);
    return anchor?.keyframe_asset_id || shot.keyframe_asset_id;
  }
  return shot.keyframe_asset_id;
}

export function segmentI2vEndFrameAssetId(
  lv: { shots: LongVideoShotState[] },
  index: number,
): string | undefined {
  const shot = lv.shots[index];
  if (!shot) return undefined;
  if (effectiveShotChainMode(shot, 'keyframe_only') !== 'first_last') return undefined;
  if (shot.end_frame_sync_anchor) {
    return findFaceAnchorShot(lv.shots, shot)?.keyframe_asset_id;
  }
  return shot.end_frame_asset_id;
}

export function canGenerateSegmentShot(
  lv: { shots: LongVideoShotState[]; chain_mode?: LongVideoChainMode; characters?: LongVideoCharacter[]; script_pipeline?: { workflow?: { status?: string } } },
  index: number,
): boolean {
  const shot = lv.shots[index];
  if (!shot || !shotVideoPrompt(shot)) return false;
  // omni groups: no per-shot keyframe / chain prerequisites. The locked
  // direction + group references are the only inputs; the server recompiles.
  if (lv.script_pipeline?.workflow?.status === 'completed') return true;
  const chainMode = effectiveShotChainMode(shot, lv.chain_mode ?? 'keyframe_only');
  if (chainMode === 'last_frame' && index > 0) {
    const prev = lv.shots[index - 1];
    if (!prev?.segment_asset_id) return false;
    return Boolean(lastFrameChainStartAssetId(shot, prev));
  }
  if (shot.start_frame_mode === 'anchor_link') {
    return Boolean(findFaceAnchorShot(lv.shots, shot)?.keyframe_asset_id);
  }
  if (chainMode === 'first_last') {
    if (!shot.keyframe_asset_id) return false;
    return Boolean(segmentI2vEndFrameAssetId(lv, index) ?? shot.end_frame_asset_id);
  }
  if (chainMode === 'reference_r2v') {
    if (!shot.keyframe_asset_id) return false;
    const refs = collectCastReferenceAssetIdsForShot(
      lv.characters ?? [],
      shot.cast_looks ?? [],
      shotCastMatchText(shot),
    );
    return refs.length > 0;
  }
  return Boolean(shot.keyframe_asset_id);
}

export type ProductionBlockerCode =
  | 'missing_cast_reference'
  | 'missing_wardrobe_reference'
  | 'missing_keyframe'
  | 'segment_failed'
  | 'last_frame_missing_tail'
  | 'first_last_missing_end_frame'
  | 'reference_r2v_missing_refs';

export function productionBlockers(
  lv: { shots: LongVideoShotState[]; chain_mode?: LongVideoChainMode; characters?: LongVideoCharacter[]; scenes?: LongVideoScene[]; script_pipeline?: { workflow?: { status?: string } } },
  roster: { characters: LongVideoCharacter[]; scenes: LongVideoScene[] },
): ProductionBlockerCode[] {
  const codes = new Set<ProductionBlockerCode>();
  let chars = normalizeCharacterRoster(roster.characters);
  let scenes = roster.scenes;

  // omni production: only looks bound into the locked shots are generation
  // inputs. Unused episode/series roster entries must not block this episode.
  if (lv.script_pipeline?.workflow?.status === 'completed') {
    const castKeys = new Set(lv.shots.flatMap((shot) =>
      (shot.cast_looks ?? []).map((look) => `${look.character_id}:${look.look_id}`),
    ));
    const sceneKeys = new Set(lv.shots.flatMap((shot) =>
      shot.scene_look?.scene_id ? [`${shot.scene_look.scene_id}:${shot.scene_look.look_id}`] : [],
    ));
    chars = chars.filter((ch) => [...castKeys].some((key) => key.startsWith(`${ch.id}:`))).map((ch) => ({
      ...ch,
      looks: ch.looks.filter((look) => castKeys.has(`${ch.id}:${look.id}`)),
    }));
    scenes = scenes.filter((sc) => [...sceneKeys].some((key) => key.startsWith(`${sc.id}:`))).map((sc) => ({
      ...sc,
      looks: sc.looks.filter((look) => sceneKeys.has(`${sc.id}:${look.id}`)),
    }));
  }

  for (const ch of chars) {
    if ((ch.name.trim() || ch.visual_identity?.trim()) && !identityFrontAssetId(ch)) {
      codes.add('missing_cast_reference');
    }
    for (const lk of ch.looks) {
      if ((lk.body.trim() || ch.name.trim()) && !lookWardrobeRefId(lk)) {
        codes.add('missing_wardrobe_reference');
        break;
      }
    }
  }
  // Scene/prop image references are optional. Text-only entities are valid
  // production inputs and must never become a generation blocker.

  // Legacy per-shot keyframe/chain requirements do not apply to locked groups.
  if (lv.script_pipeline?.workflow?.status === 'completed') {
    lv.shots.forEach((shot) => {
      if (shot.status === 'failed') codes.add('segment_failed');
    });
    return [...codes];
  }

  lv.shots.forEach((shot, index) => {
    if (shot.status === 'failed') codes.add('segment_failed');
    const chainMode = effectiveShotChainMode(shot, lv.chain_mode ?? 'keyframe_only');
    if (shotNeedsKeyframe(shot) && !shot.keyframe_asset_id && shotVideoPrompt(shot)) {
      codes.add('missing_keyframe');
    }
    if (chainMode === 'last_frame' && index > 0 && shotVideoPrompt(shot)) {
      const prev = lv.shots[index - 1];
      if (!prev?.segment_asset_id || !lastFrameChainStartAssetId(shot, prev)) {
        codes.add('last_frame_missing_tail');
      }
    }
    if (chainMode === 'first_last' && shotVideoPrompt(shot)) {
      if (!shot.keyframe_asset_id) codes.add('missing_keyframe');
      if (!segmentI2vEndFrameAssetId(lv, index) && !shot.end_frame_asset_id) {
        codes.add('first_last_missing_end_frame');
      }
    }
    if (chainMode === 'reference_r2v' && shotVideoPrompt(shot)) {
      if (!shot.keyframe_asset_id) codes.add('missing_keyframe');
      const refs = collectCastReferenceAssetIdsForShot(
        lv.characters ?? chars,
        shot.cast_looks ?? [],
        shotCastMatchText(shot),
      );
      if (!refs.length) codes.add('reference_r2v_missing_refs');
    }
  });

  return [...codes];
}

export function buildWorkspaceSnapshot(
  episode: LongVideoEpisodeState,
  series: LongVideoSeriesState | null | undefined,
): {
  episode: LongVideoEpisodeState;
  series: LongVideoSeriesState | null;
  characters: LongVideoCharacter[];
  scenes: LongVideoScene[];
  style_anchor: string;
  revisions: Record<string, number>;
} {
  const roster = effectiveEpisodeRoster(episode, series ?? null);
  return {
    episode,
    series: series ?? null,
    characters: normalizeCharacterRoster(roster.characters),
    scenes: roster.scenes,
    style_anchor: (series?.style_anchor ?? episode.style_anchor ?? '').trim(),
    revisions: workspaceRosterRevisions(episode, series ?? null),
  };
}

export function collectKeyframeReferenceBindings(
  characters: LongVideoCharacter[],
  castLooks: LongVideoShotCastLook[],
  matchText: string,
  scope: CastReferenceScope = 'face',
): { identity: string[]; wardrobe: string[]; style?: string } {
  const identity: string[] = [];
  const wardrobe: string[] = [];
  const seenIdentity = new Set<string>();
  const seenWardrobe = new Set<string>();
  if (scope === 'none') return { identity, wardrobe };

  const roster = normalizeCharacterRoster(characters);
  for (const cl of resolveShotCastLooks(roster, castLooks, matchText)) {
    const ch = roster.find((c) => c.id === cl.character_id);
    if (!ch) continue;
    // Identity sheet views (front first, then core angles).
    for (const id of collectIdentityAssetIds(ch)) {
      if (seenIdentity.has(id)) continue;
      seenIdentity.add(id);
      identity.push(id);
    }
    // Wardrobe ref for the bound look (face and wardrobe scopes both take outfit lock).
    const look = ch.looks.find((l) => l.id === cl.look_id);
    const wId = lookWardrobeRefId(look);
    if (wId && !seenWardrobe.has(wId) && !seenIdentity.has(wId)) {
      seenWardrobe.add(wId);
      wardrobe.push(wId);
    }
  }
  return { identity, wardrobe };
}

export type LongVideoReferencePurpose =
  | 'identity'
  | 'wardrobe'
  | 'scene_layout'
  | 'prop'
  | 'style'
  | 'start_frame'
  | 'end_frame';

export interface LongVideoReferenceBinding {
  asset_id: string;
  purpose: LongVideoReferencePurpose;
  /** Character display name when purpose is identity/wardrobe. */
  character_name?: string;
  /** Look label when purpose is wardrobe. */
  look_label?: string;
  /** Identity sheet angle when purpose is identity. */
  angle?: CharacterIdentityAngle;
  scene_name?: string;
  scene_look_label?: string;
  prop_name?: string;
}

export function identityAngleDisplayName(
  angle: CharacterIdentityAngle,
  locale: 'zh' | 'en',
): string {
  return locale === 'zh' ? IDENTITY_ANGLE_PROMPT_ZH[angle] : IDENTITY_ANGLE_PROMPT_EN[angle];
}

export function referenceBindingRoleText(
  b: LongVideoReferenceBinding,
  locale: 'zh' | 'en',
): string {
  const name = (b.character_name || '').trim();
  switch (b.purpose) {
    case 'identity': {
      const angle = b.angle ? identityAngleDisplayName(b.angle, locale) : '';
      if (locale === 'zh') {
        return (
          `角色「${name || '未知'}」身份` +
          (angle ? `·${angle}` : '') +
          '（锁面部、发型与体型；勿复制其构图/纯色背景到成片）'
        );
      }
      return (
        `character "${name || 'unknown'}" identity` +
        (angle ? ` (${angle})` : '') +
        ' — lock face/hair/build; do not copy portrait framing or plain backdrop'
      );
    }
    case 'wardrobe': {
      const look = (b.look_label || '').trim();
      return locale === 'zh'
        ? `角色「${name || '未知'}」装扮参考${look ? `「${look}」` : ''}——锁服饰剪影与配色；细节以「角色身份」章节为准`
        : `character "${name || 'unknown'}" wardrobe${look ? ` (${look})` : ''} — lock silhouette/palette; details follow “Character identity”`;
    }
    case 'scene_layout': {
      const sc = (b.scene_name || '').trim();
      const lk = (b.scene_look_label || '').trim();
      return locale === 'zh'
        ? `场景设定${sc ? `「${sc}」` : ''}${lk ? `·${lk}` : ''}——锁空间结构与环境色调；细节以「场景设定」章节为准`
        : `set reference${sc ? ` "${sc}"` : ''}${lk ? ` / ${lk}` : ''} — lock space/palette; details follow “Set reference”`;
    }
    case 'prop':
      return locale === 'zh'
        ? `道具「${b.prop_name || '未命名'}」外观参考——锁造型、材质与关键标识；动作以分镜为准`
        : `prop "${b.prop_name || 'unnamed'}" appearance — lock form/material/marks; action follows the shot`;
    case 'style':
      return locale === 'zh' ? '视觉风格参考' : 'visual style reference';
    case 'start_frame':
      return locale === 'zh' ? '视频首帧 / 起始画面' : 'video start / first frame';
    case 'end_frame':
      return locale === 'zh' ? '视频尾帧 / 结束画面' : 'video end / last frame';
    default:
      return locale === 'zh' ? '参考素材' : 'reference';
  }
}

/** Markdown legend: 图N / Image N / `<Picture N>` ↔ binding role (order = API order). */
export function formatReferenceImageLegend(
  bindings: LongVideoReferenceBinding[],
  locale: 'zh' | 'en',
  opts?: { forVideo?: boolean },
): string {
  if (!bindings.length) return '';
  const lines = bindings.map((b, i) => {
    const n = i + 1;
    const role = referenceBindingRoleText(b, locale);
    if (opts?.forVideo) {
      return locale === 'zh'
        ? `- 图${n} / <Picture ${n}>：${role}`
        : `- Image ${n} / <Picture ${n}>: ${role}`;
    }
    return locale === 'zh' ? `- 图${n}：${role}` : `- Image ${n}: ${role}`;
  });
  const heading = locale === 'zh' ? '## 参考图说明' : '## Reference images';
  const note = opts?.forVideo
    ? locale === 'zh'
      ? '编号与提交的参考图顺序一致（图与视频分别计数）。提示词里用「图N」或 `<Picture N>` 指代其作用。'
      : 'Indices match submitted reference order (images counted separately from videos). Use “Image N” or `<Picture N>`.'
    : locale === 'zh'
      ? '编号与提交的参考图顺序一致。提示词里用「图N」说明每张图的作用。'
      : 'Indices match submitted reference order. Use “Image N” for each role.';
  return `${heading}\n\n> ${note}\n\n${lines.join('\n')}`;
}

export function appendReferenceImageLegend(
  prompt: string,
  bindings: LongVideoReferenceBinding[],
  locale: 'zh' | 'en',
  opts?: { forVideo?: boolean },
): string {
  const legend = formatReferenceImageLegend(bindings, locale, opts);
  if (!legend) return prompt.trim();
  const base = prompt.trim();
  return base ? `${base}\n\n${legend}` : legend;
}

/** Reorder/filter bindings to match the asset id list actually sent to the provider. */
export function orderBindingsByAssetIds(
  bindings: LongVideoReferenceBinding[],
  assetIds: string[],
): LongVideoReferenceBinding[] {
  const byId = new Map<string, LongVideoReferenceBinding>();
  for (const b of bindings) {
    const id = b.asset_id.trim();
    if (id && !byId.has(id)) byId.set(id, b);
  }
  const out: LongVideoReferenceBinding[] = [];
  for (const raw of assetIds) {
    const id = raw.trim();
    if (!id) continue;
    out.push(byId.get(id) ?? { asset_id: id, purpose: 'identity' });
  }
  return out;
}

/** Prefaces + optional 图N legend for segment video prompts. */
export function enhanceSegmentVideoPrompt(
  motion: string,
  opts: {
    locale: 'zh' | 'en';
    chainMode: LongVideoChainMode;
    referenceBindings?: LongVideoReferenceBinding[];
  },
): string {
  const locale = opts.locale;
  const motionBody = motion.trim();
  if (!motionBody) return '';
  let preface = '';
  switch (opts.chainMode) {
    case 'reference_r2v':
      preface =
        locale === 'zh'
          ? '【参考生视频】按下方「参考图说明」中的图N / <Picture N> 理解每张参考图；生成与参考一致的角色外观，并完成下列运动与镜头。'
          : '[Reference-to-video] Use Image N / <Picture N> in the legend below for each reference; keep cast appearance locked and perform the motion.';
      break;
    case 'first_last':
      preface =
        locale === 'zh'
          ? '【首尾帧】以提交的首帧为起点、尾帧为终点；若有参考图，按「参考图说明」锁角色外观，中间过渡完成下列运动。'
          : '[First–last] Start/end on the submitted frames; if references are attached, lock appearance via the legend and bridge with the motion below.';
      break;
    case 'last_frame':
      preface =
        locale === 'zh'
          ? '【尾帧衔接】以提交的源图像作为本镜起始帧，按下列运动继续表演与运镜。'
          : '[Tail chain] Use the submitted source image as this clip’s first frame; continue with the motion below.';
      break;
    default:
      preface =
        locale === 'zh'
          ? '【分镜视频】以提交的源图像（分镜图）作为视频首帧，按下列运动与镜头生成片段。'
          : '[Shot video] Use the submitted source image (keyframe) as the first frame; generate the clip from the motion below.';
  }
  const withPreface = `${preface}\n\n${motionBody}`;
  const refBindings = (opts.referenceBindings ?? []).filter(
    (b) => b.purpose === 'identity' || b.purpose === 'wardrobe' || b.purpose === 'scene_layout' || b.purpose === 'prop' || b.purpose === 'style',
  );
  return appendReferenceImageLegend(withPreface, refBindings, locale, { forVideo: true });
}

/**
 * Keyframe T2I refs: selected look wardrobe + selected scene variant.
 * Do not dump multi-angle identity sheets into the prompt legend —
 * those lock face plates, not this shot's wardrobe/set.
 * Face-scope fallback: front identity only when wardrobe ref is missing.
 */
export function buildKeyframeReferenceBindings(
  characters: LongVideoCharacter[],
  castLooks: LongVideoShotCastLook[],
  matchText: string,
  scope: CastReferenceScope = 'face',
  sceneLook?: LongVideoShotSceneLook,
  scenes?: LongVideoScene[],
  props?: LongVideoProp[],
  shotPropIds?: string[],
  opts?: { shotSize?: string; visibility?: string },
): LongVideoReferenceBinding[] {
  const out: LongVideoReferenceBinding[] = [];
  const seen = new Set<string>();
  if (scope !== 'none') {
    const roster = normalizeCharacterRoster(characters);
    for (const cl of resolveShotCastLooks(roster, castLooks, matchText)) {
      const ch = roster.find((c) => c.id === cl.character_id);
      if (!ch) continue;
      const look = ch.looks.find((l) => l.id === cl.look_id);
      // Match the identity crop to the shot size / visibility. Text-only scene
      // and prop refs stay optional, but identity must not be dropped just
      // because a wardrobe image exists.
      if (scope === 'face' || opts?.visibility === 'silhouette') {
        const identity = identityReferenceForShot(ch, {
          shotSize: opts?.shotSize,
          visibility: opts?.visibility,
        });
        if (identity?.assetId && !seen.has(identity.assetId)) {
          seen.add(identity.assetId);
          out.push({
            asset_id: identity.assetId,
            purpose: 'identity',
            character_name: ch.name,
            angle: identity.angle,
          });
        }
      }
      const wId = lookWardrobeRefId(look);
      if (wId && !seen.has(wId)) {
        seen.add(wId);
        out.push({
          asset_id: wId,
          purpose: 'wardrobe',
          character_name: ch.name,
          look_label: look?.label,
        });
      }
    }
  }
  if (sceneLook?.scene_id && scenes?.length) {
    const sc = scenes.find((s) => s.id === sceneLook.scene_id);
    const lk = sc?.looks.find((l) => l.id === sceneLook.look_id);
    const envRef = lk?.reference_asset_id?.trim();
    if (envRef && !seen.has(envRef)) {
      seen.add(envRef);
      out.push({
        asset_id: envRef,
        purpose: 'scene_layout',
        scene_name: sc?.name,
        scene_look_label: lk?.label,
      });
    }
  }
  for (const id of shotPropIds ?? []) {
    const prop = props?.find((item) => item.id === id);
    const ref = prop?.reference_asset_id?.trim();
    if (prop && ref && !seen.has(ref)) {
      seen.add(ref);
      out.push({ asset_id: ref, purpose: 'prop', prop_name: prop.name });
    }
  }
  return out;
}

export function referenceBindingsToAssetIds(bindings: LongVideoReferenceBinding[]): string[] {
  const ids: string[] = [];
  const seen = new Set<string>();
  for (const b of bindings) {
    const id = b.asset_id.trim();
    if (!id || seen.has(id)) continue;
    seen.add(id);
    ids.push(id);
  }
  return ids;
}

export function serializeReferenceBindings(bindings: LongVideoReferenceBinding[]): string {
  return JSON.stringify(bindings);
}

export function buildKeyframeGenerationRefs(
  characters: LongVideoCharacter[],
  castLooks: LongVideoShotCastLook[],
  matchText: string,
  scope: CastReferenceScope = 'face',
  sceneLook?: LongVideoShotSceneLook,
  scenes?: LongVideoScene[],
): string[] {
  return referenceBindingsToAssetIds(
    buildKeyframeReferenceBindings(characters, castLooks, matchText, scope, sceneLook, scenes),
  );
}

export function buildSegmentReferenceBindings(
  lv: { shots: LongVideoShotState[]; chain_mode?: LongVideoChainMode; characters?: LongVideoCharacter[] },
  index: number,
  characters: LongVideoCharacter[],
  scenes?: LongVideoScene[],
  props?: LongVideoProp[],
): LongVideoReferenceBinding[] {
  const shot = lv.shots[index];
  if (!shot) return [];
  const chainMode = effectiveShotChainMode(shot, lv.chain_mode ?? 'keyframe_only');
  const out: LongVideoReferenceBinding[] = [];
  const seen = new Set<string>();

  const push = (binding: LongVideoReferenceBinding) => {
    const id = binding.asset_id?.trim();
    if (!id || seen.has(id)) return;
    seen.add(id);
    out.push({ ...binding, asset_id: id });
  };

  const sourceId = segmentI2vSourceAssetId(lv, index);
  if (sourceId) push({ asset_id: sourceId, purpose: 'start_frame' });

  const endId = segmentI2vEndFrameAssetId(lv, index) ?? shot.end_frame_asset_id;
  if (chainMode === 'first_last' && endId) {
    push({ asset_id: endId, purpose: 'end_frame' });
  }

  if (chainMode === 'reference_r2v' || chainMode === 'first_last') {
    const roster = normalizeCharacterRoster(characters.length ? characters : lv.characters ?? []);
    for (const cl of resolveShotCastLooks(roster, shot.cast_looks ?? [], shotCastMatchText(shot))) {
      const ch = roster.find((c) => c.id === cl.character_id);
      if (!ch) continue;
      const identity = identityReferenceForShot(ch, {
        shotSize: shot.shot_size,
        visibility: shot.first_frame_visibility,
      });
      if (identity?.assetId) {
        push({
          asset_id: identity.assetId,
          purpose: 'identity',
          character_name: ch.name,
          angle: identity.angle,
        });
      }
      const look = ch.looks.find((l) => l.id === cl.look_id);
      const wId = lookWardrobeRefId(look);
      if (wId) {
        push({
          asset_id: wId,
          purpose: 'wardrobe',
          character_name: ch.name,
          look_label: look?.label,
        });
      }
    }
  }
  const sc = scenes?.find((item) => item.id === shot.scene_look?.scene_id);
  const lk = sc?.looks.find((item) => item.id === shot.scene_look?.look_id);
  if (lk?.reference_asset_id) {
    push({ asset_id: lk.reference_asset_id, purpose: 'scene_layout', scene_name: sc?.name, scene_look_label: lk.label });
  }
  for (const id of shot.prop_ids ?? []) {
    const prop = props?.find((item) => item.id === id);
    if (prop?.reference_asset_id) {
      push({ asset_id: prop.reference_asset_id, purpose: 'prop', prop_name: prop.name });
    }
  }
  return out;
}

export const PRODUCTION_BLOCKER_LABEL_KEYS: Record<ProductionBlockerCode, string> = {
  missing_cast_reference: 'video.longVideoBlockerMissingCastRef',
  missing_wardrobe_reference: 'video.longVideoBlockerMissingWardrobeRef',
  missing_keyframe: 'video.longVideoBlockerMissingKeyframe',
  segment_failed: 'video.longVideoBlockerSegmentFailed',
  last_frame_missing_tail: 'video.longVideoBlockerLastFrameTail',
  first_last_missing_end_frame: 'video.longVideoBlockerFirstLastEnd',
  reference_r2v_missing_refs: 'video.longVideoBlockerR2vRefs',
};

export function productionBlockerI18nKey(code: ProductionBlockerCode): string {
  return PRODUCTION_BLOCKER_LABEL_KEYS[code];
}

export interface EpisodeDeliveryChecklistItem {
  id: string;
  ok: boolean;
  labelKey: string;
}

export function episodeDeliveryChecklist(
  lv: LongVideoEpisodeState,
  roster: { characters: LongVideoCharacter[]; scenes: LongVideoScene[] },
): { ready: boolean; items: EpisodeDeliveryChecklistItem[] } {
  const pipe = lv.script_pipeline;
  const scriptParsed = Boolean(pipe);
  const blueprintApproved = pipe?.workflow?.status === 'completed';
  const auditClean = !(pipe?.audit_report?.issues ?? []).some(
    (i) => i.severity === 'blocker' && i.status !== 'resolved' && i.status !== 'accepted',
  );

  const castLookIds = new Set<string>();
  for (const shot of lv.shots) {
    for (const cl of shot.cast_looks ?? []) {
      castLookIds.add(`${cl.character_id}:${cl.look_id}`);
    }
  }
  let castRefsOk = true;
  const normChars = normalizeCharacterRoster(roster.characters);
  for (const clKey of castLookIds) {
    const [cid, lid] = clKey.split(':');
    const ch = normChars.find((c) => c.id === cid);
    if (!ch) continue;
    const lk = ch.looks.find((l) => l.id === lid);
    if (!identityFrontAssetId(ch)) {
      castRefsOk = false;
      break;
    }
    if (lk && (lk.body.trim() || ch.name.trim()) && !lookWardrobeRefId(lk)) {
      castRefsOk = false;
      break;
    }
  }

  const scenesBound =
    lv.shots.length === 0 ||
    // : the locked shot manifest owns scene binding; workbench scene_look
    // mirrors are optional previews, not a delivery prerequisite.
    blueprintApproved ||
    lv.shots.every((s) => !shotVideoPrompt(s) || Boolean(s.scene_look?.scene_id));

  const keyframesOk = lv.shots.every(
    (s) => !shotNeedsKeyframe(s) || !shotVideoPrompt(s) || Boolean(s.keyframe_asset_id),
  );

  const segmentsOk = lv.shots.every(
    (s) => !shotVideoPrompt(s) || (Boolean(s.segment_asset_id) && s.status === 'segment_ready'),
  );

  const noFailed = !lv.shots.some((s) => s.status === 'failed');

  // omni delivery: an approved blueprint + one ingested group take per shot
  // is the whole contract. No per-shot keyframes, no tail/FLF/R2V chain modes.
  if (blueprintApproved) {
    const takesOk = lv.shots.length > 0 && lv.shots.every((s) => Boolean(s.segment_asset_id));
    const items: EpisodeDeliveryChecklistItem[] = [
      { id: 'script_parsed', ok: scriptParsed, labelKey: 'video.deliveryChecklistScript' },
      { id: 'blueprint_approved', ok: blueprintApproved, labelKey: 'video.deliveryChecklistBlueprint' },
      { id: 'blueprint_audit', ok: auditClean, labelKey: 'video.deliveryChecklistAudit' },
      { id: 'cast_refs', ok: castRefsOk, labelKey: 'video.deliveryChecklistCastRefs' },
      { id: 'scenes_bound', ok: scenesBound, labelKey: 'video.deliveryChecklistScenes' },
      { id: 'group_takes', ok: takesOk, labelKey: 'video.deliveryChecklistGroupTakes' },
      { id: 'no_failed', ok: noFailed, labelKey: 'video.deliveryChecklistNoFailed' },
    ];
    return { ready: items.every((i) => i.ok), items: items };
  }

  const chainResolved = !productionBlockers(lv, roster).some((c) =>
    [
      'last_frame_missing_tail',
      'first_last_missing_end_frame',
      'reference_r2v_missing_refs',
    ].includes(c),
  );

  const items: EpisodeDeliveryChecklistItem[] = [
    { id: 'script_parsed', ok: scriptParsed, labelKey: 'video.deliveryChecklistScript' },
    { id: 'blueprint_approved', ok: blueprintApproved, labelKey: 'video.deliveryChecklistBlueprint' },
    { id: 'blueprint_audit', ok: blueprintApproved && auditClean, labelKey: 'video.deliveryChecklistAudit' },
    { id: 'cast_refs', ok: castRefsOk, labelKey: 'video.deliveryChecklistCastRefs' },
    { id: 'scenes_bound', ok: scenesBound, labelKey: 'video.deliveryChecklistScenes' },
    { id: 'keyframes', ok: keyframesOk, labelKey: 'video.deliveryChecklistKeyframes' },
    { id: 'segments', ok: segmentsOk, labelKey: 'video.deliveryChecklistSegments' },
    { id: 'no_failed', ok: noFailed, labelKey: 'video.deliveryChecklistNoFailed' },
    { id: 'chain_resolved', ok: chainResolved, labelKey: 'video.deliveryChecklistChain' },
  ];
  return { ready: items.every((i) => i.ok), items };
}

export function shotBindingFingerprint(shot: LongVideoShotState): string {
  return JSON.stringify({
    cast: shot.cast_looks ?? [],
    scene: shot.scene_look ?? null,
    revision: shot.asset_revision ?? null,
  });
}

export function invalidateShotArtifactsOnBindingChange(
  prevShot: LongVideoShotState | undefined,
  nextShot: LongVideoShotState,
): LongVideoShotState {
  if (!prevShot) return nextShot;
  if (shotBindingFingerprint(prevShot) === shotBindingFingerprint(nextShot)) {
    return nextShot;
  }
  return {
    ...nextShot,
    compiled_plan_id: undefined,
    request_hash: undefined,
    execution_plans: undefined,
    keyframe_asset_id: undefined,
    segment_asset_id: undefined,
    end_frame_asset_id: undefined,
    start_frame_asset_id: undefined,
    prev_tail_frame_asset_id: undefined,
    selected_keyframe_take_id: undefined,
    selected_segment_take_id: undefined,
    status: 'draft',
    error: undefined,
    stale: true,
  };
}

/** A production edit must re-enter blueprint review; old execution hashes never authorize it. */
export function invalidateStructuredShotForReview(
  shot: LongVideoShotState,
  source: ScriptShotListItem | undefined,
  patch: Partial<LongVideoShotState> & Partial<Pick<ScriptShotListItem, 'visual_action' | 'dialogue' | 'dialogue_lines' | 'performance_plans' | 'lighting' | 'audio_plan'>>,
): LongVideoShotState {
  const next = {
    ...shot,
    ...patch,
    stale: true,
    input_manifest_hash: undefined,
    compiled_plan_id: undefined,
    request_hash: undefined,
    execution_plans: undefined,
    render_plan: undefined,
  };
  if (!source || !shot.input_manifest_hash) return next;
  // A changed production input cannot keep the previously approved manifest.
  // The server recompiles and rejects it until the blueprint is re-approved.
  return { ...next, input_manifest_hash: `${shot.input_manifest_hash ?? 'edited'}:pending-review` };
}

/** Mark shot stale after prompt/duration edits without wiping take history. */
export function markShotStalePreservingTakes(shot: LongVideoShotState): LongVideoShotState {
  return {
    ...shot,
    stale: true,
    compiled_plan_id: undefined,
    request_hash: undefined,
    execution_plans: undefined,
    status: shot.keyframe_asset_id || shot.segment_asset_id ? shot.status : 'draft',
  };
}

export function pushShotTake(
  shot: LongVideoShotState,
  take: Omit<LongVideoGenerationTake, 'take_id' | 'created_at' | 'selected'> & {
    take_id?: string;
    created_at?: string;
  },
): LongVideoShotState {
  const takeId = take.take_id || `take_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 7)}`;
  const row = {
    ...take,
    take_id: takeId,
    created_at: take.created_at || new Date().toISOString(),
    selected: true,
  };
  if (take.kind === 'keyframe') {
    const prev = (shot.keyframe_takes ?? []).map((t) => ({ ...t, selected: false }));
    return {
      ...shot,
      keyframe_takes: [...prev, row].slice(-12),
      selected_keyframe_take_id: takeId,
      keyframe_asset_id: row.asset_id,
      stale: false,
      status: shot.segment_asset_id ? 'segment_ready' : 'keyframe_ready',
      error: undefined,
      generation_model: row.model ?? shot.generation_model,
      generation_seed: row.seed ?? shot.generation_seed,
    };
  }
  const prev = (shot.segment_takes ?? []).map((t) => ({ ...t, selected: false }));
  return {
    ...shot,
    segment_takes: [...prev, row].slice(-12),
    selected_segment_take_id: takeId,
    segment_asset_id: row.asset_id,
    stale: false,
    status: 'segment_ready',
    error: undefined,
    generation_model: row.model ?? shot.generation_model,
    generation_seed: row.seed ?? shot.generation_seed,
  };
}

export function selectShotTake(
  shot: LongVideoShotState,
  takeId: string,
  kind: 'keyframe' | 'segment',
): LongVideoShotState {
  if (kind === 'keyframe') {
    const takes = (shot.keyframe_takes ?? []).map((t) => ({ ...t, selected: t.take_id === takeId }));
    const sel = takes.find((t) => t.take_id === takeId);
    if (!sel) return shot;
    return {
      ...shot,
      keyframe_takes: takes,
      selected_keyframe_take_id: takeId,
      keyframe_asset_id: sel.asset_id,
      stale: false,
      status: shot.segment_asset_id ? 'segment_ready' : 'keyframe_ready',
    };
  }
  const takes = (shot.segment_takes ?? []).map((t) => ({ ...t, selected: t.take_id === takeId }));
  const sel = takes.find((t) => t.take_id === takeId);
  if (!sel) return shot;
  return {
    ...shot,
    segment_takes: takes,
    selected_segment_take_id: takeId,
    segment_asset_id: sel.asset_id,
    stale: false,
    status: 'segment_ready',
  };
}

const APPEARANCE_STOP = new Set([
  '近景', '远景', '广角', '中景', '特写', '镜头', '固定', '推近', '跟拍', '手持', '缓慢', '侧移', '环绕', '快切',
  'background', 'lighting', 'medium', 'close', 'wide', 'dolly', 'camera', 'shot', 'frame', 'motion', 'slow',
]);

function appearanceKeywords(text: string): Set<string> {
  const tokens = new Set<string>();
  for (const m of text.matchAll(/[\u4e00-\u9fff]{2,6}/g)) {
    if (!APPEARANCE_STOP.has(m[0])) tokens.add(m[0]);
  }
  for (const m of text.matchAll(/[a-zA-Z]{4,}/g)) {
    const w = m[0].toLowerCase();
    if (!APPEARANCE_STOP.has(w)) tokens.add(w);
  }
  return tokens;
}

export const KEYFRAME_REF_DIVIDER = '---';

/** Markdown section headings for T2I keyframe prompts (generation-time only). */
export const KEYFRAME_MD_SCENE_ZH = '场景';
export const KEYFRAME_MD_SCENE_EN = 'Scene';
export const KEYFRAME_MD_CAST_ZH = '角色身份';
export const KEYFRAME_MD_CAST_EN = 'Character identity';
export const KEYFRAME_MD_SCENE_SET_ZH = '场景设定';
export const KEYFRAME_MD_SCENE_SET_EN = 'Set reference';
export const KEYFRAME_MD_STYLE_ZH = '视觉风格';
export const KEYFRAME_MD_STYLE_EN = 'Visual style';

const KEYFRAME_MD_SCENE_HEADINGS = [KEYFRAME_MD_SCENE_ZH, KEYFRAME_MD_SCENE_EN];
const KEYFRAME_MD_CAST_HEADINGS = [
  KEYFRAME_MD_CAST_ZH,
  KEYFRAME_MD_CAST_EN,
  '角色定妆',
  'Cast reference',
];
const KEYFRAME_MD_STYLE_HEADINGS = [KEYFRAME_MD_STYLE_ZH, KEYFRAME_MD_STYLE_EN];

function extractMarkdownSection(text: string, headings: string[]): string {
  const lines = text.split('\n');
  let inSection = false;
  const buf: string[] = [];
  for (const line of lines) {
    const h2 = line.match(/^##\s+(.+?)\s*$/);
    if (h2) {
      const title = h2[1].trim();
      if (inSection) break;
      if (headings.some((h) => title === h || title.startsWith(h))) {
        inSection = true;
        continue;
      }
    }
    if (inSection) buf.push(line);
  }
  return buf.join('\n').trim();
}

function stripMarkdownQuoteBlock(text: string): string {
  return text
    .split('\n')
    .filter((line) => !line.trim().startsWith('>'))
    .join('\n')
    .trim();
}

function normalizeSceneLine(rawScene: string, locale: 'zh' | 'en'): string {
  const s = rawScene.trim();
  if (!s) return s;
  const shotLabel = locale === 'zh' ? '【本帧】' : '[Shot] ';
  if (s.startsWith('【本帧】') || /^\[Shot\]/i.test(s)) return s;
  if (/^【(?:特写|近景|远景|全景|中景|大特写)/.test(s)) return s;
  return `${shotLabel}${s}`;
}

function keyframeSceneComposeNote(locale: 'zh' | 'en', scope: CastReferenceScope): string {
  if (scope === 'wardrobe') {
    return locale === 'zh'
      ? '短剧静帧：景别、站位与可见动作优先；仅服饰/配色与身份参考一致，本帧不要求清晰面部。少写氛围形容词。'
      : 'Short-drama still: prioritize shot size, blocking, and visible action; match outfit palette only—no readable face. Avoid mood fluff.';
  }
  if (scope === 'none') {
    return locale === 'zh'
      ? '短剧静帧：景别与环境可见物优先；无人物或人物不可见。少写氛围形容词。'
      : 'Short-drama still: prioritize shot size and visible props; no characters. Avoid mood fluff.';
  }
  return locale === 'zh'
    ? '短剧静帧：景别、站位与可见动作优先，环境背景完整；仅面部/服饰与身份参考一致，勿复制身份参考构图或纯色背景。少写「电影感/氛围感」。'
    : 'Short-drama still: prioritize shot size, blocking, and visible action with full environment; match cast face/outfit only—no portrait framing or plain backdrop. Avoid cinematic/atmosphere filler.';
}

function keyframeCastSectionNote(locale: 'zh' | 'en', scope: CastReferenceScope = 'face'): string {
  if (scope === 'wardrobe') {
    return locale === 'zh'
      ? '仅约束服饰与配色；构图、可见身体部位与环境以「场景」章节为准，勿添加清晰五官。'
      : 'Outfit and palette only—visible body parts and environment follow the Scene section; no added facial detail.';
  }
  return locale === 'zh'
    ? '仅约束角色外貌与服饰；场景构图、景别、环境与其他人物以「场景」章节为准。'
    : 'Outfit and appearance only—scene framing, environment, and other characters follow the Scene section.';
}

function citeRefImage(text: string, imageN: number | undefined, locale: 'zh' | 'en'): string {
  if (!imageN || !text.trim()) return text;
  const needle = locale === 'zh' ? `图${imageN}` : `Image ${imageN}`;
  if (text.includes(needle)) return text;
  return locale === 'zh' ? `${text}（与图${imageN}一致）` : `${text} (match Image ${imageN})`;
}

function castRefImageIndex(
  bindings: LongVideoReferenceBinding[] | undefined,
  characterName: string,
): number | undefined {
  if (!bindings?.length) return undefined;
  const name = characterName.trim();
  const named = (purpose: LongVideoReferencePurpose) =>
    bindings.findIndex(
      (b) => b.purpose === purpose && (b.character_name || '').trim() === name,
    );
  // Outfit prose cites the wardrobe image; identity-only face shots cite face.
  const wardrobe = named('wardrobe');
  const i = wardrobe >= 0 ? wardrobe : named('identity');
  return i >= 0 ? i + 1 : undefined;
}

function sceneRefImageIndex(
  bindings: LongVideoReferenceBinding[] | undefined,
  sceneName: string,
): number | undefined {
  if (!bindings?.length) return undefined;
  const name = sceneName.trim();
  const i = bindings.findIndex(
    (b) => b.purpose === 'scene_layout' && (!name || (b.scene_name || '').trim() === name),
  );
  return i >= 0 ? i + 1 : undefined;
}

function buildKeyframeMarkdownCastSection(
  characters: LongVideoCharacter[],
  castLooks: LongVideoShotCastLook[],
  sceneText: string,
  _styleAnchor: string,
  locale: 'zh' | 'en',
  scope: CastReferenceScope = 'face',
  referenceBindings?: LongVideoReferenceBinding[],
): string {
  if (scope === 'none') return '';
  const castChars = charactersForShotCast(characters, castLooks, sceneText);
  if (!castChars.length) return '';

  const otherNames = castChars.map((c) => c.name.trim()).filter(Boolean);
  const castMap = new Map(castLooks.map((c) => [c.character_id, c.look_id]));
  const blocks: string[] = [];

  for (const ch of castChars) {
    const lookId = castMap.get(ch.id) || ch.default_look_id;
    const lk = ch.looks.find((l) => l.id === lookId) || ch.looks[0];
    if (!lk) continue;
    const outfitParts = characterLookOutfitParts(
      ch,
      lk,
      otherNames.filter((n) => n !== ch.name.trim()),
    );
    const imageN = castRefImageIndex(referenceBindings, ch.name);
    const heading = locale === 'zh' ? `### ${ch.name} · ${lk.label}` : `### ${ch.name} · ${lk.label}`;
    blocks.push(
      `${heading}\n\n${formatCastOutfitMarkdown(outfitParts, locale, scope, imageN)}`,
    );
  }

  const castHeading = locale === 'zh' ? KEYFRAME_MD_CAST_ZH : KEYFRAME_MD_CAST_EN;
  return `## ${castHeading}\n\n> ${keyframeCastSectionNote(locale, scope)}\n\n${blocks.join('\n\n')}`;
}

function buildKeyframeMarkdownFromAnchorBlocks(
  blocks: AnchorBlock[],
  locale: 'zh' | 'en',
): string {
  const castLines: string[] = [];
  let styleBody = '';
  for (const b of blocks) {
    if (b.kind === 'style') {
      styleBody = b.body.trim();
      continue;
    }
    if (b.kind === 'character' && b.name) {
      const heading = locale === 'zh' ? `### ${b.name}` : `### ${b.name}`;
      const outfitLabel = locale === 'zh' ? '装扮' : 'Outfit';
      castLines.push(`${heading}\n\n- **${outfitLabel}**：${b.body.trim()}`);
    } else if (b.body.trim()) {
      castLines.push(`- ${b.body.trim()}`);
    }
  }
  const parts: string[] = [];
  if (castLines.length) {
    const castHeading = locale === 'zh' ? KEYFRAME_MD_CAST_ZH : KEYFRAME_MD_CAST_EN;
    parts.push(`## ${castHeading}\n\n> ${keyframeCastSectionNote(locale)}\n\n${castLines.join('\n\n')}`);
  }
  if (styleBody) {
    const styleHeading = locale === 'zh' ? KEYFRAME_MD_STYLE_ZH : KEYFRAME_MD_STYLE_EN;
    parts.push(`## ${styleHeading}\n\n${styleBody}`);
  }
  return parts.join('\n\n');
}

function keyframeSceneSetSectionNote(locale: 'zh' | 'en'): string {
  return locale === 'zh'
    ? '环境与置景参考（可见物优先）；人物站位与动作以「场景」章节为准。'
    : 'Environment and lighting reference (visible props first)—character blocking follows the Scene section.';
}

function buildKeyframeMarkdownSceneSetSection(
  scenes: LongVideoScene[],
  sceneLook: LongVideoShotSceneLook | undefined,
  beatText: string,
  locale: 'zh' | 'en',
  referenceBindings?: LongVideoReferenceBinding[],
): string {
  if (!scenes.length) return '';
  const binding = resolveShotSceneLook(scenes, sceneLook, beatText);
  if (!binding?.scene_id) return '';
  const sc = scenes.find((s) => s.id === binding.scene_id);
  if (!sc) return '';
  const lk =
    sc.looks.find((l) => l.id === binding.look_id) ||
    sc.looks.find((l) => l.id === sc.default_look_id) ||
    sc.looks[0];
  if (!lk) return '';
  const body = sceneEnvironmentForPrompt(lk);
  if (!body.trim()) return '';
  if (textAlreadyCovered(beatText, body)) return '';
  const imageN = sceneRefImageIndex(referenceBindings, sc.name);
  const envText = citeRefImage(body, imageN, locale);
  const heading = locale === 'zh' ? `### ${sc.name} · ${lk.label}` : `### ${sc.name} · ${lk.label}`;
  const envLabel = locale === 'zh' ? '环境' : 'Environment';
  const setHeading = locale === 'zh' ? KEYFRAME_MD_SCENE_SET_ZH : KEYFRAME_MD_SCENE_SET_EN;
  return `## ${setHeading}\n\n> ${keyframeSceneSetSectionNote(locale)}\n\n${heading}\n\n- **${envLabel}**：${envText}`;
}

function buildKeyframePropSection(
  props: LongVideoProp[],
  ids: string[],
  locale: 'zh' | 'en',
  bindings?: LongVideoReferenceBinding[],
  characters?: LongVideoCharacter[],
): string {
  const lines: string[] = [];
  for (const id of ids) {
    const prop = props.find((item) => item.id === id);
    if (!prop) continue;
    const name = prop.name.trim();
    const desc = prop.description?.trim() || '';
    if (!name && !desc) continue;
    const holder = prop.holder_character_id
      ? characters?.find((ch) => ch.id === prop.holder_character_id)?.name.trim()
      : '';
    const holderNote = holder
      ? (locale === 'zh' ? `；随身角色：${holder}` : `; carried by ${holder}`)
      : '';
    const imageIndex = bindings?.findIndex((b) => b.purpose === 'prop' && b.asset_id === prop.reference_asset_id) ?? -1;
    const ref = imageIndex >= 0
      ? (locale === 'zh' ? `（外观参考：图${imageIndex + 1}）` : ` (appearance: Image ${imageIndex + 1})`)
      : '';
    lines.push(`- **${name || (locale === 'zh' ? '道具' : 'Prop')}**：${desc}${holderNote}${ref}`);
  }
  if (!lines.length) return '';
  return `## ${locale === 'zh' ? '道具' : 'Props'}\n\n${lines.join('\n')}`;
}

function assembleKeyframeMarkdownPrompt(
  sceneBlock: string,
  sceneSetSection: string,
  castSection: string,
  styleAnchor: string,
  locale: 'zh' | 'en',
  propSection = '',
): string {
  const parts: string[] = [];
  const sceneHeading = locale === 'zh' ? KEYFRAME_MD_SCENE_ZH : KEYFRAME_MD_SCENE_EN;
  if (sceneBlock.trim()) {
    parts.push(`## ${sceneHeading}\n\n${sceneBlock.trim()}`);
  }
  if (sceneSetSection.trim()) {
    parts.push(sceneSetSection.trim());
  }
  if (castSection.trim()) {
    parts.push(castSection.trim());
  }
  if (propSection.trim()) {
    parts.push(propSection.trim());
  }
  const style = styleAnchor.trim();
  const styleHeadingKey = locale === 'zh' ? KEYFRAME_MD_STYLE_ZH : KEYFRAME_MD_STYLE_EN;
  const hasStyleInSections = [sceneSetSection, castSection].some((s) =>
    s.includes(`## ${styleHeadingKey}`),
  );
  if (style && !hasStyleInSections) {
    parts.push(`## ${styleHeadingKey}\n\n${style}`);
  }
  return parts.join('\n\n').trim();
}

const STYLE_LABELS = new Set(['视觉风格', 'visual style']);

type AnchorBlock = { kind: 'character' | 'style' | 'other'; name: string; body: string };

function splitAnchorRawBlocks(anchor: string): string[] {
  const text = anchor.trim();
  if (!text) return [];
  if (text.includes(KEYFRAME_REF_DIVIDER)) {
    const parts = text.split(/\n\s*---\s*\n/).map((p) => p.trim()).filter(Boolean);
    if (parts.length) return parts;
  }
  const lines: string[] = [];
  let buf: string[] = [];
  for (const line of text.split('\n')) {
    if (line.trim() === KEYFRAME_REF_DIVIDER) {
      if (buf.length) lines.push(buf.join('\n').trim());
      buf = [];
      continue;
    }
    buf.push(line);
  }
  if (buf.length) lines.push(buf.join('\n').trim());
  if (lines.length > 1) return lines;
  const parts = text.split(/[。\n；;]+/).map((p) => p.trim()).filter(Boolean);
  return parts.length ? parts : [text];
}

function parseAnchorBlocks(anchor: string): AnchorBlock[] {
  const blocks: AnchorBlock[] = [];
  for (const raw of splitAnchorRawBlocks(anchor)) {
    let m = raw.match(/^【角色·([^】]+)】\s*(.+)/s);
    if (m) {
      blocks.push({ kind: 'character', name: m[1].trim(), body: m[2].trim() });
      continue;
    }
    m = raw.match(/^\[Character:\s*([^\]]+)\]\s*(.+)/is);
    if (m) {
      blocks.push({ kind: 'character', name: m[1].trim(), body: m[2].trim() });
      continue;
    }
    m = raw.match(/^【([^】]+)】\s*(.+)/s);
    if (m) {
      const label = m[1].trim();
      const body = m[2].trim();
      if (label.startsWith('角色·')) {
        blocks.push({ kind: 'character', name: label.slice(3).trim(), body });
      } else if (STYLE_LABELS.has(label.toLowerCase())) {
        blocks.push({ kind: 'style', name: label, body });
      } else {
        blocks.push({ kind: 'character', name: label, body });
      }
      continue;
    }
    m = raw.match(/^\[Visual style\]\s*(.+)/is);
    if (m) {
      blocks.push({ kind: 'style', name: m[1].trim(), body: m[2].trim() });
      continue;
    }
    m = raw.match(/^([^，,：:]{1,16})[，,：:]\s*(.+)/s);
    if (m) {
      const name = m[1].trim();
      const body = m[2].trim();
      if (STYLE_LABELS.has(name.toLowerCase())) {
        blocks.push({ kind: 'style', name, body });
      } else {
        blocks.push({ kind: 'character', name, body });
      }
      continue;
    }
    blocks.push({ kind: 'other', name: '', body: raw });
  }
  return blocks;
}

function extractKeyframeShotScene(visual: string): string {
  const v = visual.trim();
  if (!v) return '';

  const mdScene = extractMarkdownSection(v, KEYFRAME_MD_SCENE_HEADINGS);
  if (mdScene) {
    const stripped = stripMarkdownQuoteBlock(mdScene);
    const withoutLabel = stripped
      .replace(/^【本帧】\s*/s, '')
      .replace(/^\[Shot\]\s*/is, '')
      .trim();
    return withoutLabel || stripped;
  }

  const headZh = v.match(/^【本帧】\s*(.+)/s);
  const headEn = v.match(/^\[Shot\]\s*(.+)/is);
  const head = headZh ?? headEn;
  if (head) {
    let part = head[1].trim();
    if (part.includes(KEYFRAME_REF_DIVIDER)) {
      part = part.split(KEYFRAME_REF_DIVIDER)[0].trim();
    }
    return part;
  }
  if (v.includes(KEYFRAME_REF_DIVIDER)) {
    const tail = v.split(KEYFRAME_REF_DIVIDER).pop()?.trim() ?? '';
    const m = tail.match(/【本帧】\s*(.+)/s) ?? tail.match(/\[Shot\]\s*(.+)/is);
    if (m) return m[1].trim();
    if (!/【角色·|\[Character:/i.test(tail)) return tail;
  }
  return v;
}

function anchorBlocksForVisual(scene: string, anchor: string): AnchorBlock[] {
  const blocks = parseAnchorBlocks(anchor);
  if (!blocks.length) return [];
  if (!scene.trim()) return blocks;
  const matched: AnchorBlock[] = [];
  const styleBlocks: AnchorBlock[] = [];
  const other: AnchorBlock[] = [];
  for (const b of blocks) {
    if (b.kind === 'style') styleBlocks.push(b);
    else if (b.kind === 'character' && b.name && scene.includes(b.name)) matched.push(b);
    else if (b.kind === 'other') other.push(b);
  }
  if (matched.length) return [...matched, ...styleBlocks, ...other];
  const chars = blocks.filter((b) => b.kind === 'character');
  if (chars.length) return [...chars, ...styleBlocks, ...other];
  return blocks;
}

function isStructuredKeyframeVisual(visual: string): boolean {
  const v = visual.trim();
  if (!v) return false;
  if (/^##\s+(场景|Scene|角色身份|角色定妆|Character identity|Cast reference)/m.test(v)) return true;
  return v.includes(KEYFRAME_REF_DIVIDER) && (/【本帧】/.test(v) || /\[Shot\]/i.test(v));
}

function visualIncludesAnchorAppearance(visual: string, anchor: string, minRatio = 0.35): boolean {
  const v = visual.trim();
  const a = anchor.trim();
  if (!v || !a) return Boolean(v);
  const blocks = anchorBlocksForVisual(extractKeyframeShotScene(v) || v, a);
  const bodies = blocks.map((b) => b.body).join(' ');
  const anchorKw = appearanceKeywords(bodies || a);
  if (!anchorKw.size) return true;
  let overlap = 0;
  const visualKw = appearanceKeywords(v);
  for (const t of anchorKw) {
    if (visualKw.has(t)) overlap += 1;
  }
  return overlap / anchorKw.size >= minRatio;
}

export function shortCharacterName(name: string): string {
  const n = name.trim();
  if (!n) return '';
  return n.split(/[，,、\s]|穿着|身着|身穿/u)[0]?.trim() ?? n;
}

export function sceneMentionsCharacter(scene: string, name: string): boolean {
  const text = scene.trim();
  const n = name.trim();
  return text.length > 0 && n.length > 0 && text.indexOf(n) >= 0;
}

export function charactersOnScreen(scene: string, characters: LongVideoCharacter[]): LongVideoCharacter[] {
  const text = scene.trim();
  if (!text) return [];
  return characters.filter((ch) => {
    const names = [ch.name, ...(ch.aliases ?? [])]
      .map((n) => (n || '').trim())
      .filter(Boolean);
    return names.some((n) => text.indexOf(n) >= 0);
  });
}

/** Text for per-shot cast name match — visual + explicit on-screen only (not beat scene_prompt). */
export function shotCastMatchText(shot: LongVideoShotState): string {
  const roleVisual =
    shot.segment_role === 'face_anchor'
      ? shot.anchor_visual_prompt || shot.start_visual_prompt || shot.visual_prompt
      : shot.start_visual_prompt || shot.visual_prompt;
  const visual = (
    extractKeyframeShotScene(roleVisual) || roleVisual || ''
  ).trim();
  const explicit = (shot.characters_on_screen ?? [])
    .map((n) => n.trim())
    .filter(Boolean)
    .join(' ');
  return [visual, explicit].filter(Boolean).join('\n');
}

/** Per-shot cast: explicit cast_looks wins; else infer from shotCastMatchText only. */
export function resolveShotCastLooks(
  characters: LongVideoCharacter[],
  castLooks: LongVideoShotCastLook[],
  sceneText: string,
): LongVideoShotCastLook[] {
  if (castLooks.length) {
    return castLooks.filter((c) => {
      const ch = characters.find((x) => x.id === c.character_id);
      return Boolean(ch && c.look_id);
    });
  }
  const fromScene = charactersOnScreen(sceneText, characters)
    .map((ch) => ({
      character_id: ch.id,
      look_id: ch.default_look_id || ch.looks[0]?.id || '',
    }))
    .filter((c) => c.look_id);
  return fromScene;
}

export function charactersForShotCast(
  characters: LongVideoCharacter[],
  castLooks: LongVideoShotCastLook[],
  sceneText: string,
): LongVideoCharacter[] {
  const resolved = resolveShotCastLooks(characters, castLooks, sceneText);
  const ids = resolved.map((c) => c.character_id);
  return ids
    .map((id) => characters.find((ch) => ch.id === id))
    .filter((ch): ch is LongVideoCharacter => Boolean(ch));
}

export type CastReferenceScope = 'none' | 'wardrobe' | 'face';

export type KeyframePromptContext = {
  characterAnchor?: string;
  characters?: LongVideoCharacter[];
  scenes?: LongVideoScene[];
  props?: LongVideoProp[];
  shotPropIds?: string[];
  styleAnchor?: string;
  castLooks?: LongVideoShotCastLook[];
  sceneLook?: LongVideoShotSceneLook;
  /** Visual + characters_on_screen; overrides visual-only match for cast binding. */
  castMatchText?: string;
  /** Beat environment text (five_aspect.scene) — I2V / scene-look binding, not T2I merge when start_visual exists. */
  sceneNarrative?: string;
  /** Hard first-frame constraint from parse — inspector / strategy only, not T2I scene merge. */
  firstFrameRequirement?: string;
  segmentRole?: LongVideoShotState['segment_role'];
  /** From beat plan Pass 2 — drives cast scope and T2I merge policy. */
  firstFrameVisibility?: LongVideoShotState['first_frame_visibility'];
  isEstablishingEmpty?: boolean;
  shotSize?: string;
  locationMerge?: 'none' | 'prepended' | 'scene_only';
  beatLocation?: string;
  beatScenePrompt?: string;
};

/** Cast T2I reference depth from parse visibility contract (not free-text shot_size). */
export function castReferenceScope(
  visibility: LongVideoShotState['first_frame_visibility'] | undefined,
  segmentRole: LongVideoShotState['segment_role'] | undefined,
  isEstablishingEmpty?: boolean,
): CastReferenceScope {
  const vis = visibility ?? 'full_face';
  if (isEstablishingEmpty || vis === 'invisible') return 'none';
  if (segmentRole === 'face_anchor') return 'face';
  if (vis === 'full_face') return 'face';
  return 'wardrobe';
}

/** Structured script_parse shots carry start_visual; scene_prompt is not merged into T2I. */
export function shouldMergeScenePromptIntoT2i(startVisual: string, scenePrompt = ''): boolean {
  if (startVisual.trim()) return false;
  return Boolean(scenePrompt.trim());
}

/** Max chars when merging beat narrative into T2I scene line. */
const SCENE_NARRATIVE_MERGE_MAX_CHARS = 120;
/** Skip beat narrative merge when this fraction of its tokens already appear in the visual. */
const NARRATIVE_MERGE_COVERAGE_THRESHOLD = 0.38;

/** Skip beat narrative when start_visual is available or the frame has a visibility rule. */
export function shouldSkipBeatNarrativeMerge(
  ctx: Pick<
    KeyframePromptContext,
    'segmentRole' | 'firstFrameVisibility' | 'isEstablishingEmpty'
  > & { startVisual?: string },
): boolean {
  if ((ctx.startVisual ?? '').trim()) return true;
  if (ctx.isEstablishingEmpty || ctx.segmentRole === 'face_anchor') return true;
  const vis = ctx.firstFrameVisibility ?? 'full_face';
  return vis === 'full_face' || vis === 'partial' || vis === 'silhouette';
}

function provenancePreview(text: string, max = 72): string {
  const t = text.trim();
  if (t.length <= max) return t;
  return `${t.slice(0, max).trim()}…`;
}

const PROMPT_TOKEN_RE = /[\u4e00-\u9fff]{2,}|[A-Za-z]{3,}/g;

/** Fold framing labels and near-duplicate wording before token overlap checks. */
export function normalizePromptForComparison(text: string): string {
  return text
    .replace(/【[^】]*】/g, ' ')
    .replace(/\[[^\]]*\]/g, ' ')
    .replace(/映照脸庞/g, '映照')
    .replace(/脸部特写/g, '面部特写')
    .replace(/脸部/g, '面部')
    .replace(/脸庞/g, '面部')
    .replace(/[·•]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

function promptTokenSet(text: string): Set<string> {
  const out = new Set<string>();
  for (const m of normalizePromptForComparison(text).matchAll(PROMPT_TOKEN_RE)) {
    const t = m[0];
    if (t.length < 2) continue;
    out.add(/^[A-Za-z]/.test(t) ? t.toLowerCase() : t);
  }
  return out;
}

export function promptTokenCoverage(haystack: string, needle: string): number {
  const needleTokens = promptTokenSet(needle);
  if (!needleTokens.size) return 1;
  const hayTokens = promptTokenSet(haystack);
  if (!hayTokens.size) return 0;
  let hit = 0;
  for (const t of needleTokens) if (hayTokens.has(t)) hit += 1;
  return hit / needleTokens.size;
}

function textAlreadyCovered(haystack: string, needle: string): boolean {
  const h = normalizePromptForComparison(haystack.trim());
  const n = normalizePromptForComparison(needle.trim());
  if (!h || !n) return false;
  if (h.includes(n) || n.includes(h)) return true;
  return promptTokenCoverage(h, n) >= 0.72;
}

function narrativeAddsContext(visual: string, narrative: string): boolean {
  const v = visual.trim();
  const n = narrative.trim();
  if (!n || textAlreadyCovered(v, n)) return false;
  return promptTokenCoverage(v, n) < NARRATIVE_MERGE_COVERAGE_THRESHOLD;
}

/**
 * T2I scene line: beat narrative (when sparse) + frame visual only.
 * first_frame_requirement is inspector/strategy metadata — never merged here.
 */
export function composeKeyframeSceneText(
  visualPrompt: string,
  ctx: Pick<
    KeyframePromptContext,
    'sceneNarrative' | 'segmentRole' | 'firstFrameVisibility' | 'isEstablishingEmpty'
  >,
): string {
  const visualScene = extractKeyframeShotScene(visualPrompt).trim() || visualPrompt.trim();
  if (visualScene) return visualScene;
  const narrative = (ctx.sceneNarrative ?? '').trim();
  const parts: string[] = [];
  if (
    narrative
    && !shouldSkipBeatNarrativeMerge({ ...ctx, startVisual: visualScene })
    && narrativeAddsContext(visualScene, narrative)
  ) {
    const hint =
      narrative.length > SCENE_NARRATIVE_MERGE_MAX_CHARS
        ? `${narrative.slice(0, SCENE_NARRATIVE_MERGE_MAX_CHARS).trim()}…`
        : narrative;
    parts.push(hint);
  }
  if (visualScene) parts.push(visualScene);
  return parts.filter(Boolean).join('；');
}

/** Explain how the T2I scene line was assembled (for parse provenance + Inspector). */
export function buildKeyframeT2iProvenance(
  visualPrompt: string,
  ctx: KeyframePromptContext,
): KeyframeT2iProvenance {
  const visualScene = extractKeyframeShotScene(visualPrompt).trim() || visualPrompt.trim();
  const narrative = (ctx.sceneNarrative ?? '').trim();
  const requirement = (ctx.firstFrameRequirement ?? '').trim();

  let narrative_skip_reason: KeyframeT2iProvenanceSkipReason | undefined;
  let narrative_merged = false;
  let narrative_token_coverage: number | undefined;

  if (!narrative) {
    narrative_skip_reason = 'empty_narrative';
  } else if (shouldSkipBeatNarrativeMerge({ ...ctx, startVisual: visualScene })) {
    narrative_skip_reason =
      ctx.segmentRole === 'face_anchor'
        ? 'face_anchor'
        : visualScene
          ? 'token_coverage_sufficient'
          : ctx.firstFrameVisibility === 'partial' || ctx.firstFrameVisibility === 'silhouette'
            ? 'close_up'
            : 'token_coverage_sufficient';
  } else if (textAlreadyCovered(visualScene, narrative)) {
    narrative_skip_reason = 'narrative_already_covered';
  } else {
    narrative_token_coverage = promptTokenCoverage(visualScene, narrative);
    if (narrative_token_coverage >= NARRATIVE_MERGE_COVERAGE_THRESHOLD) {
      narrative_skip_reason = 'token_coverage_sufficient';
    } else {
      narrative_merged = true;
    }
  }

  const scene_parts: KeyframeT2iProvenance['scene_parts'] = [];
  if (ctx.locationMerge === 'prepended' && (ctx.beatLocation ?? '').trim()) {
    scene_parts.push({
      source: 'location',
      text_preview: provenancePreview(ctx.beatLocation ?? ''),
    });
  }
  if (narrative_merged) {
    const mergedNarrative =
      narrative.length > SCENE_NARRATIVE_MERGE_MAX_CHARS
        ? `${narrative.slice(0, SCENE_NARRATIVE_MERGE_MAX_CHARS).trim()}…`
        : narrative;
    scene_parts.push({ source: 'beat_narrative', text_preview: provenancePreview(mergedNarrative) });
  }
  if (visualScene) {
    scene_parts.push({ source: 'visual_prompt', text_preview: provenancePreview(visualScene) });
  }

  const ffr_skip_reason: KeyframeT2iProvenance['ffr_skip_reason'] = requirement
    ? 'inspector_only'
    : 'empty_ffr';

  return {
    narrative_merged,
    narrative_skip_reason,
    narrative_token_coverage,
    location_merge: ctx.locationMerge ?? 'none',
    first_frame_requirement_merged: false,
    ffr_skip_reason,
    scene_parts,
    composed_scene_line: composeKeyframeSceneText(visualPrompt, ctx),
  };
}

export function keyframePromptContextForShot(
  shot: LongVideoShotState,
  episode: Pick<LongVideoEpisodeState, 'character_anchor' | 'characters' | 'scenes' | 'props' | 'style_anchor'>,
): KeyframePromptContext {
  const beatScenePrompt = (shot.scene_prompt ?? '').trim();
  const beatLocation = (shot.location ?? '').trim();
  const visualHint = extractKeyframeShotScene(shot.visual_prompt).trim();
  const { text: sceneNarrative, locationMerge } = mergeBeatNarrativeFields({
    location: beatLocation,
    scenePrompt: beatScenePrompt,
    visualHint,
  });
  return {
    characterAnchor: episode.character_anchor ?? '',
    characters: episode.characters,
    scenes: episode.scenes,
    props: episode.props,
    shotPropIds: shot.prop_ids ?? [],
    styleAnchor: episode.style_anchor,
    castLooks: shot.cast_looks,
    sceneLook: shot.scene_look,
    castMatchText: shotCastMatchText(shot),
    sceneNarrative,
    firstFrameRequirement: shot.first_frame_requirement,
    segmentRole: shot.segment_role,
    firstFrameVisibility: shot.first_frame_visibility,
    isEstablishingEmpty: shot.is_establishing_empty,
    locationMerge,
    beatLocation,
    beatScenePrompt,
  };
}

/** T2I prompt: Markdown sections — scene, set reference, cast, style (+ optional 图N legend). */
export function keyframeGenerationPrompt(
  visualPrompt: string,
  ctxOrAnchor: KeyframePromptContext | string,
  opts?: {
    referenceBindings?: LongVideoReferenceBinding[];
    /** Default true when bindings are provided. */
    appendLegend?: boolean;
  },
): string {
  const ctx: KeyframePromptContext =
    typeof ctxOrAnchor === 'string' ? { characterAnchor: ctxOrAnchor } : ctxOrAnchor;
  const refBindings = opts?.referenceBindings ?? [];
  const scene = composeKeyframeSceneText(visualPrompt, ctx);
  const anchor = (ctx.characterAnchor ?? '').trim();
  const characters = ctx.characters ?? [];
  const scenes = ctx.scenes ?? [];
  const styleAnchor = (ctx.styleAnchor ?? '').trim();
  const castLooks = ctx.castLooks ?? [];
  const castMatchText = (ctx.castMatchText ?? scene).trim();
  const castScope = castReferenceScope(
    ctx.firstFrameVisibility,
    ctx.segmentRole,
    ctx.isEstablishingEmpty,
  );
  const locale: 'zh' | 'en' = /[\u4e00-\u9fff]/.test(scene || anchor) ? 'zh' : 'en';
  const sceneSetSection = buildKeyframeMarkdownSceneSetSection(
    scenes,
    ctx.sceneLook,
    scene,
    locale,
    refBindings,
  );
  const sceneLine = normalizeSceneLine(scene, locale);
  const sceneBlock = sceneSetSection || characters.length
    ? `> ${keyframeSceneComposeNote(locale, castScope)}\n\n${sceneLine}`
    : sceneLine;

  let assembled = '';
  if (characters.length) {
    const resolvedCast = resolveShotCastLooks(characters, castLooks, castMatchText);
    if (resolvedCast.length) {
      const castSection = buildKeyframeMarkdownCastSection(
        characters,
        resolvedCast,
        castMatchText,
        styleAnchor,
        locale,
        castScope,
        refBindings,
      );
      assembled = assembleKeyframeMarkdownPrompt(
        sceneBlock,
        sceneSetSection,
        castSection,
        styleAnchor,
        locale,
      );
    }
  }

  if (!assembled) {
    if (!scene && !anchor && !sceneSetSection) {
      assembled = '';
    } else if (!anchor) {
      assembled = assembleKeyframeMarkdownPrompt(sceneBlock, sceneSetSection, '', styleAnchor, locale);
    } else {
      const blocks = anchorBlocksForVisual(scene || visualPrompt, anchor);
      const castSection = buildKeyframeMarkdownFromAnchorBlocks(
        blocks.length ? blocks : parseAnchorBlocks(anchor),
        locale,
      );
      const hasCast = Boolean(castSection.trim());
      const finalSceneBlock = hasCast || sceneSetSection
        ? `> ${keyframeSceneComposeNote(locale, castScope)}\n\n${sceneLine}`
        : sceneLine;
      assembled = assembleKeyframeMarkdownPrompt(
        finalSceneBlock,
        sceneSetSection,
        castSection,
        styleAnchor,
        locale,
      );
    }
  }

  const propSection = buildKeyframePropSection(ctx.props ?? [], ctx.shotPropIds ?? [], locale, refBindings, ctx.characters);
  if (propSection) {
    assembled = `${assembled}${assembled ? '\n\n' : ''}${propSection}`;
  }
  const shouldLegend = Boolean(refBindings.length) && opts?.appendLegend !== false;
  return shouldLegend ? appendReferenceImageLegend(assembled, refBindings, locale) : assembled;
}

export const KEYFRAME_CAST_NEGATIVE_ZH =
  '单人肖像, 大头照, 证件照, 纯色背景, 站桩, 复制身份参考构图';
export const KEYFRAME_CAST_NEGATIVE_EN =
  'solo portrait, headshot, id photo, plain background, bust only, copy portrait framing';

/** Stable face/body text for prompts. */
export function characterVisualIdentity(ch: LongVideoCharacter): string {
  return ch.visual_identity?.trim() || '';
}

function characterIdentityPrefix(ch: LongVideoCharacter, locale: 'zh' | 'en'): string {
  const bits: string[] = [];
  const baseline = (ch.identity_baseline || '').trim();
  const visual = characterVisualIdentity(ch);
  const age = (ch.age_range || '').trim();
  const gender = (ch.gender_presentation || '').trim();
  if (baseline) bits.push(baseline);
  if (age) bits.push(locale === 'zh' ? `年龄${age}` : `age ${age}`);
  if (gender) bits.push(gender);
  if (visual) bits.push(visual);
  return bits.join(locale === 'zh' ? '；' : '; ');
}

export function syncRosterToCharacterAnchor(
  characters: LongVideoCharacter[],
  styleAnchor: string,
): string {
  const locale: 'zh' | 'en' = characters.some((c) => /[\u4e00-\u9fff]/.test(c.name)) ? 'zh' : 'en';
  const lines: string[] = [];
  for (const ch of characters) {
    const identity = characterIdentityPrefix(ch, locale);
    for (const lk of ch.looks) {
      if (!lk.body.trim() && !lk.label.trim() && !identity) continue;
      const body = [identity, lk.body.trim()].filter(Boolean).join(locale === 'zh' ? '。' : '. ');
      lines.push(
        locale === 'zh'
          ? `【角色·${ch.name}·${lk.label}】${body}`
          : `[Character: ${ch.name} | ${lk.label}] ${body}`,
      );
    }
  }
  if (styleAnchor.trim()) {
    lines.push(locale === 'zh' ? `【视觉风格】${styleAnchor.trim()}` : `[Visual style] ${styleAnchor.trim()}`);
  }
  return lines.join(`\n${KEYFRAME_REF_DIVIDER}\n`);
}

export function parseCharacterRosterFromAnchor(
  characterAnchor: string,
  locale: 'zh' | 'en' = 'zh',
): { characters: LongVideoCharacter[]; styleAnchor: string } {
  const anchor = characterAnchor.trim();
  if (!anchor) return { characters: [], styleAnchor: '' };

  const defaultLabel = locale === 'zh' ? '默认' : 'default';
  let styleAnchor = '';
  const byName = new Map<string, LongVideoCharacterLook[]>();

  function addLook(name: string, lookLabel: string, body: string) {
    const n = name.trim();
    if (!n) return;
    const rawLabel = lookLabel.trim();
    const lbl = isPlaceholderLookLabel(rawLabel) ? defaultLabel : rawLabel || defaultLabel;
    const looks = byName.get(n) ?? [];
    const existing = looks.find((lk) => lk.label === lbl);
    const trimmedBody = body.trim();
    if (existing) {
      if (trimmedBody) existing.body = trimmedBody;
      byName.set(n, looks);
      return;
    }
    looks.push({
      id: makeCastStableId('look', `${n}|${lbl}`),
      label: lbl,
      body: trimmedBody,
    });
    byName.set(n, looks);
  }

  for (const raw of splitAnchorRawBlocks(anchor)) {
    const block = raw.trim();
    if (!block) continue;

    let m = block.match(/^【角色·([^·】]+)·([^】]+)】\s*(.+)/s);
    if (m) {
      addLook(m[1], m[2], m[3]);
      continue;
    }
    m = block.match(/^\[Character:\s*([^|]+)\|\s*([^\]]+)\]\s*(.+)/is);
    if (m) {
      addLook(m[1], m[2], m[3]);
      continue;
    }
    m = block.match(/^【角色·([^】]+)】\s*(.+)/s);
    if (m) {
      const rest = m[1].trim();
      const body = m[2].trim();
      if (rest.includes('·')) {
        const dot = rest.indexOf('·');
        addLook(rest.slice(0, dot), rest.slice(dot + 1), body);
      } else {
        addLook(rest, defaultLabel, body);
      }
      continue;
    }
    m = block.match(/^\[Character:\s*([^\]]+)\]\s*(.+)/is);
    if (m) {
      addLook(m[1], defaultLabel, m[2]);
      continue;
    }
    m = block.match(/^【([^】]+)】\s*(.+)/s);
    if (m) {
      const label = m[1].trim();
      const body = m[2].trim();
      if (label.startsWith('角色·')) {
        const rest = label.slice(3);
        if (rest.includes('·')) {
          const dot = rest.indexOf('·');
          addLook(rest.slice(0, dot), rest.slice(dot + 1), body);
        } else {
          addLook(rest, defaultLabel, body);
        }
        continue;
      }
      if (STYLE_LABELS.has(label.toLowerCase())) {
        styleAnchor = body;
        continue;
      }
      addLook(label, defaultLabel, body);
      continue;
    }
    m = block.match(/^\[Visual style\]\s*(.+)/is);
    if (m) {
      styleAnchor = m[2].trim();
      continue;
    }
    m = block.match(/^([^，,：:]{1,16})[，,：:]\s*(.+)/s);
    if (m) {
      const name = m[1].trim();
      const body = m[2].trim();
      if (STYLE_LABELS.has(name.toLowerCase())) {
        styleAnchor = body;
      } else {
        addLook(name, defaultLabel, body);
      }
    }
  }

  const characters: LongVideoCharacter[] = [];
  for (const [name, looks] of byName) {
    const resolvedLooks =
      looks.length > 0
        ? looks
        : [{ id: makeCastStableId('look', `${name}|${defaultLabel}`), label: defaultLabel, body: '' }];
    const id = makeCastStableId('char', name);
    characters.push({
      id,
      name,
      looks: resolvedLooks,
      default_look_id: resolvedLooks[0].id,
    });
  }
  return { characters, styleAnchor };
}

const PLACEHOLDER_LOOK_LABELS = new Set([
  '',
  '无标签',
  '（无标签）',
  '(无标签)',
  '无',
  '未命名',
  '（未命名）',
  '(未命名)',
  'untagged',
  'untitled',
  'default',
  'none',
  'n/a',
  'na',
  '-',
  '—',
]);

export function isPlaceholderLookLabel(label: string): boolean {
  const raw = label.trim();
  if (!raw) return true;
  if (PLACEHOLDER_LOOK_LABELS.has(raw)) return true;
  if (PLACEHOLDER_LOOK_LABELS.has(raw.toLowerCase())) return true;
  if (raw.startsWith('<') && raw.endsWith('>')) return true;
  return raw.includes('无标签') || raw.toLowerCase().includes('untagged');
}

function inferLookLabelsFromBeats(name: string, beatTexts: string[]): string[] {
  const labels: string[] = [];
  const seen = new Set<string>();
  const re = /([^（(]+)[（(]([^）)]+)[）)]/g;
  for (const beat of beatTexts) {
    let m: RegExpExecArray | null;
    re.lastIndex = 0;
    while ((m = re.exec(beat)) !== null) {
      if (m[1].trim() !== name) continue;
      const lbl = m[2].trim();
      if (!lbl || seen.has(lbl) || isPlaceholderLookLabel(lbl)) continue;
      seen.add(lbl);
      labels.push(lbl);
    }
  }
  return labels;
}

function wardrobeSlug(wardrobe: string, maxLen = 8): string {
  const w = wardrobe.replace(/\s+/g, '').trim();
  if (!w) return '';
  return w.length <= maxLen ? w : w.slice(0, maxLen);
}

export function normalizeLookLabel(
  label: string,
  locale: 'zh' | 'en',
  opts: {
    name?: string;
    wardrobe?: string;
    beatTexts?: string[];
    lookIndex?: number;
  } = {},
): string {
  const raw = label.trim();
  if (!isPlaceholderLookLabel(raw)) return raw;
  const fromBeats = inferLookLabelsFromBeats(opts.name ?? '', opts.beatTexts ?? []);
  if (fromBeats.length) {
    const idx = Math.min(Math.max(opts.lookIndex ?? 0, 0), fromBeats.length - 1);
    return fromBeats[idx]!;
  }
  const slug = wardrobeSlug(opts.wardrobe ?? '');
  if (slug) return slug;
  return locale === 'zh' ? '默认' : 'default';
}

export function normalizeCharacterLookLabels(
  characters: LongVideoCharacter[],
  locale: 'zh' | 'en',
  beatTexts: string[] = [],
): LongVideoCharacter[] {
  return characters.map((ch) => ({
    ...ch,
    looks: ch.looks.map((lk, lookIndex) => {
      const parsed = parseCharacterLookBody(lk.body);
      const label = normalizeLookLabel(lk.label, locale, {
        name: ch.name,
        wardrobe: parsed.wardrobe,
        beatTexts,
        lookIndex,
      });
      return label === lk.label.trim() ? lk : { ...lk, label };
    }),
  }));
}

export function hydrateCharacterRoster<
  T extends Pick<LongVideoEpisodeState, 'characters' | 'character_anchor' | 'style_anchor'>,
>(state: T, locale: 'zh' | 'en' = 'zh'): T {
  if ((state.characters?.length ?? 0) > 0) return state;
  const anchor = (state.character_anchor ?? '').trim();
  if (!anchor) return state;
  const parsed = parseCharacterRosterFromAnchor(anchor, locale);
  if (!parsed.characters.length) return state;
  const style = (state.style_anchor ?? '').trim() || parsed.styleAnchor;
  return {
    ...state,
    characters: parsed.characters,
    style_anchor: style,
    character_anchor: syncRosterToCharacterAnchor(parsed.characters, style),
  };
}

export function makeCastStableId(prefix: string, key: string): string {
  let h = 0;
  for (let i = 0; i < key.length; i += 1) {
    h = (Math.imul(31, h) + key.charCodeAt(i)) | 0;
  }
  return `${prefix}_${Math.abs(h).toString(16).padStart(8, '0')}`;
}

export function createCharacterEntry(name: string, locale: 'zh' | 'en' = 'zh'): LongVideoCharacter {
  const trimmed = name.trim();
  const id = makeCastStableId('char', trimmed);
  const label = locale === 'zh' ? '默认' : 'default';
  const lookId = makeCastStableId('look', `${trimmed}|${label}`);
  return normalizeCharacterIdentity({
    id,
    name: trimmed,
    role: 'supporting',
    default_look_id: lookId,
    looks: [{ id: lookId, label, body: '' }],
    identity_sheet: emptyIdentitySheet(),
  });
}

export function createLookEntry(
  characterName: string,
  label: string,
  locale: 'zh' | 'en' = 'zh',
): LongVideoCharacterLook {
  const lbl = label.trim() || (locale === 'zh' ? '默认' : 'default');
  // Unique per call — stable name|label hashes collide when adding multiple "新装扮".
  const uniq =
    typeof crypto !== 'undefined' && 'randomUUID' in crypto
      ? crypto.randomUUID().replace(/-/g, '').slice(0, 10)
      : `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`;
  return {
    id: makeCastStableId('look', `${characterName}|${lbl}|${uniq}`),
    label: lbl,
    body: '',
  };
}

export function createSceneEntry(name: string, locale: 'zh' | 'en' = 'zh'): LongVideoScene {
  const trimmed = name.trim();
  const id = makeCastStableId('scene', trimmed);
  const label = locale === 'zh' ? '主视图' : 'master';
  const lookId = makeCastStableId('slook', `${trimmed}|${label}`);
  return {
    id,
    name: trimmed,
    default_look_id: lookId,
    looks: [{ id: lookId, label, body: '' }],
  };
}

export function createSceneLookEntry(
  sceneName: string,
  label: string,
  locale: 'zh' | 'en' = 'zh',
): LongVideoSceneLook {
  const lbl = label.trim() || (locale === 'zh' ? '变体' : 'variant');
  const uniq =
    typeof crypto !== 'undefined' && 'randomUUID' in crypto
      ? crypto.randomUUID().replace(/-/g, '').slice(0, 10)
      : `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`;
  return {
    id: makeCastStableId('slook', `${sceneName}|${lbl}|${uniq}`),
    label: lbl,
    body: '',
  };
}

/** Default look slot = scene master establishing view. */
export function sceneMasterLook(sc: LongVideoScene | undefined | null): LongVideoSceneLook | undefined {
  if (!sc?.looks?.length) return undefined;
  return sc.looks.find((lk) => lk.id === sc.default_look_id) || sc.looks[0];
}

export function sceneMasterRefAssetId(sc: LongVideoScene | undefined | null): string | undefined {
  const id = sceneMasterLook(sc)?.reference_asset_id?.trim();
  return id || undefined;
}

export function isSceneMasterLook(sc: LongVideoScene, lookId: string): boolean {
  const master = sceneMasterLook(sc);
  return Boolean(master && master.id === lookId);
}

export function resolveScriptText(
  lv: Pick<LongVideoEpisodeState, 'script_text'>,
): string {
  return (lv.script_text ?? '').trim();
}

/** True when the episode has user content worth persisting to the server. */
export function longVideoHasPersistableContent(
  lv: Pick<
    LongVideoEpisodeState,
    'script_text' | 'chapter_analysis' | 'characters' | 'shots' | 'final_asset_id'
  >,
): boolean {
  if (resolveScriptText(lv).trim()) return true;
  if ((lv.chapter_analysis?.scene_beats?.length ?? 0) > 0) return true;
  if ((lv.characters?.length ?? 0) > 0) return true;
  if ((lv.shots?.length ?? 0) > 0) return true;
  if (lv.final_asset_id) return true;
  return false;
}

function sanitizeCharacterAppearanceText(
  appearance: string,
  ch: LongVideoCharacter,
  otherCharacterNames: string[],
): string {
  let text = appearance.trim();
  text = text.replace(/【[^】]*(?:背景|特征|故事)[^】]*】[\s\S]*/g, '').trim();
  text = text.replace(/\[Character[^\]]*\][\s\S]*/gi, '').trim();
  for (const name of otherCharacterNames) {
    const n = name.trim();
    if (!n || n === ch.name.trim()) continue;
    text = text.split(n).join('');
  }
  return text.replace(/[，,；;|｜]{2,}/g, '，').replace(/\s{2,}/g, ' ').trim();
}

export function characterLookOutfitParts(
  ch: LongVideoCharacter,
  look: LongVideoCharacterLook,
  otherCharacterNames: string[] = [],
): { appearance: string; wardrobe: string } {
  const vision = look.vision_description?.trim();
  if (vision) return { appearance: vision, wardrobe: '' };

  const visualId = characterVisualIdentity(ch);
  const parsed = parseCharacterLookBody(look.body);
  if (visualId) {
    const appearance = sanitizeCharacterAppearanceText(visualId, ch, otherCharacterNames);
    let wardrobe = sanitizeCharacterAppearanceText(
      parsed.wardrobe || parsed.appearance || look.body || '',
      ch,
      otherCharacterNames,
    );
    if (wardrobe && textAlreadyCovered(appearance, wardrobe)) wardrobe = '';
    return {
      appearance: appearance || ch.name.trim(),
      wardrobe,
    };
  }

  const appearance = sanitizeCharacterAppearanceText(
    parsed.appearance || look.body || '',
    ch,
    otherCharacterNames,
  );
  let wardrobe = sanitizeCharacterAppearanceText(parsed.wardrobe, ch, otherCharacterNames);
  if (wardrobe && textAlreadyCovered(appearance, wardrobe)) wardrobe = '';
  return {
    appearance: appearance || ch.name.trim(),
    wardrobe,
  };
}

function formatCastOutfitMarkdown(
  parts: { appearance: string; wardrobe: string },
  locale: 'zh' | 'en',
  scope: CastReferenceScope = 'face',
  imageN?: number,
): string {
  if (scope === 'wardrobe') {
    const wardrobeLabel = locale === 'zh' ? '服饰' : 'Wardrobe';
    if (parts.wardrobe) {
      return `- **${wardrobeLabel}**：${citeRefImage(parts.wardrobe, imageN, locale)}`;
    }
    const fallback = locale === 'zh'
      ? '与装扮参考一致（本帧不可见面部，勿绘制清晰五官）'
      : 'match cast outfit (no readable face in this frame)';
    return `- **${wardrobeLabel}**：${citeRefImage(fallback, imageN, locale)}`;
  }
  if (parts.wardrobe) {
    const appLabel = locale === 'zh' ? '外貌' : 'Appearance';
    const wardLabel = locale === 'zh' ? '服装' : 'Wardrobe';
    return (
      `- **${appLabel}**：${parts.appearance}\n\n` +
      `- **${wardLabel}**：${citeRefImage(parts.wardrobe, imageN, locale)}`
    );
  }
  const outfitLabel = locale === 'zh' ? '装扮' : 'Outfit';
  return `- **${outfitLabel}**：${citeRefImage(parts.appearance, imageN, locale)}`;
}

export function portraitAppearanceForPrompt(
  ch: LongVideoCharacter,
  look: LongVideoCharacterLook,
  otherCharacterNames: string[] = [],
): string {
  const { appearance, wardrobe } = characterLookOutfitParts(ch, look, otherCharacterNames);
  if (wardrobe) return `${appearance}，${wardrobe}`;
  return appearance;
}

// identity_baseline is narrative/job context, not portrait appearance. Sending
// it to an image model invites workplaces, uniforms, badges and narrative props.
function identityTextBits(ch: LongVideoCharacter, locale: 'zh' | 'en'): string {
  const age = (ch.age_range || '').trim();
  const gender = (ch.gender_presentation || '').trim();
  const visual = ch.visual_identity?.trim() || '';
  return [age, gender, visual].filter(Boolean).join(locale === 'zh' ? '，' : ', ');
}

// Do not dump global narrative/style prose into an entity reference. Its
// meaning may include location, cast and action unrelated to this artifact.
// Reference-specific visual treatment is supplied by the artifact directive.
/** Master front identity view — face/build only, no episode wardrobe. */
/** Entity refs inherit only visual rendering, never scene/cast content from style prose.
 * Keep the first clause as a compact style anchor and let artifact ownership
 * constraints handle environment/character isolation semantically. */
function referenceStyleAnchor(styleAnchor: string): string {
  return styleAnchor.trim().slice(0, 120);
}

/** One high-resolution sheet; the three core views are deterministic crops. */
export function buildIdentitySheetPrompt(
  ch: LongVideoCharacter,
  styleAnchor: string,
  locale: 'zh' | 'en',
): string {
  const style = referenceStyleAnchor(styleAnchor);
  const bits = identityTextBits(ch, locale);
  if (locale === 'zh') {
    return (
      `【身份设定表】同一角色的三视图，横向三等分：左格正面朝向镜头，中格四分之三侧面（约45度），右格正侧面（约90度）。` +
      `每一格为 2:3 竖幅，人物头肩至腰部，同一中性表情、同一发型、同一体型、同一件无文字无标志的素色中性上衣、同一光线和纯净背景，三格比例一致。` +
      `三格必须是同一个人，不是三个人；不要文字、标签、边框、道具、场景或剧情动作。` +
      `角色：${ch.name}` +
      (bits ? `，${bits}` : '') +
      `。` +
      (style ? `视觉风格：${style}。` : '')
    );
  }
  return (
    `[Identity sheet] Three views of the same character, split into three equal vertical panels: front view, three-quarter view (about 45 degrees), hard profile (about 90 degrees). ` +
    `Each panel is a 2:3 portrait from head to waist with the same neutral expression, hair, build, plain unbranded neutral top, lighting and clean background. ` +
    `All three panels must show the same person, not three different people. No text, labels, borders, props, scene or story action. ` +
    `Character: ${ch.name}` +
    (bits ? `, ${bits}` : '') +
    `.` +
    (style ? ` Visual style: ${style}.` : '')
  );
}

export function buildIdentityFrontPrompt(
  ch: LongVideoCharacter,
  styleAnchor: string,
  locale: 'zh' | 'en',
): string {
  const style = referenceStyleAnchor(styleAnchor);
  const bits = identityTextBits(ch, locale);
  if (locale === 'zh') {
    return (
      `【身份主视图】单人角色身份参考，仅一名角色，正面朝向镜头，中性表情，头肩至半身，` +
      portraitStudioPromptDirective(locale, 'identity') +
      `清晰呈现面部、发型与体型，穿无文字无标志的素色中性上衣，不采用任何剧情服装，不含剧情动作。` +
      `角色：${ch.name}` +
      (bits ? `，${bits}` : '') +
      `。` +
      (style ? `视觉风格：${style}。` : '')
    );
  }
  return (
    `[Identity front] solo character identity reference, single person, facing camera, neutral expression, ` +
    `head-to-waist. ${portraitStudioPromptDirective(locale, 'identity')} ` +
    `Clear face, hair and build; plain neutral top without text or insignia, no episode wardrobe, no action. ` +
    `Character: ${ch.name}` +
    (bits ? `, ${bits}` : '') +
    `. ` +
    (style ? `Visual style: ${style}.` : '')
  );
}

const IDENTITY_ANGLE_PROMPT_ZH: Record<CharacterIdentityAngle, string> = {
  front: '正面朝向镜头',
  three_quarter: '四分之三侧面（约45度）',
  profile: '正侧面硬轮廓（约90度）',
  back: '背面，可见后脑与肩背',
  full_body: '全身站立正面，从头到脚',
};

const IDENTITY_ANGLE_PROMPT_EN: Record<CharacterIdentityAngle, string> = {
  front: 'front view facing camera',
  three_quarter: 'three-quarter view about 45 degrees',
  profile: 'hard profile about 90 degrees',
  back: 'rear view showing back of head and shoulders',
  full_body: 'full-body standing front view head to toe',
};

/** Other identity angles — conditioned on front reference image (图1). */
export function buildIdentityAnglePrompt(
  ch: LongVideoCharacter,
  angle: CharacterIdentityAngle,
  styleAnchor: string,
  locale: 'zh' | 'en',
): string {
  const style = referenceStyleAnchor(styleAnchor);
  const bits = identityTextBits(ch, locale);
  const angleLine = locale === 'zh' ? IDENTITY_ANGLE_PROMPT_ZH[angle] : IDENTITY_ANGLE_PROMPT_EN[angle];
  if (locale === 'zh') {
    return (
      `【参考图说明】图1：角色「${ch.name}」身份正面主视图（锁面部、发型与体型）。` +
      `【身份视图·${angle}】生成与图1同一人的新视角：${angleLine}，单人，中性表情，` +
      portraitStudioPromptDirective(locale, 'identity') +
      `仅继承图1的人物身份，不继承图1中的环境、屏幕、工牌或随身物；锁住面部发型体型，不要换脸或改发色，不含剧情动作。` +
      `角色：${ch.name}` +
      (bits ? `，${bits}` : '') +
      `。` +
      (style ? `视觉风格：${style}。` : '')
    );
  }
  return (
    `[Reference] Image 1: ${ch.name} identity front master (lock face/hair/build). ` +
    `[Identity ${angle}] same person as Image 1, ${angleLine}, solo, neutral expression. ` +
    `${portraitStudioPromptDirective(locale, 'identity')} ` +
    `Inherit only identity from Image 1, not its environment, screens, badge or accessories; lock face hair build, do not change identity, no action. ` +
    `Character: ${ch.name}` +
    (bits ? `, ${bits}` : '') +
    `. ` +
    (style ? `Visual style: ${style}.` : '')
  );
}

/**
 * Wardrobe reference for one look — same person as identity refs + outfit lock.
 * `identityAngles` must match reference_asset_ids order (default: front, three_quarter).
 */
export function buildWardrobeRefPrompt(
  ch: LongVideoCharacter,
  look: LongVideoCharacterLook,
  styleAnchor: string,
  locale: 'zh' | 'en',
  identityAngles: CharacterIdentityAngle[] = ['front', 'three_quarter'],
): string {
  const style = referenceStyleAnchor(styleAnchor);
  const { appearance, wardrobe } = characterLookOutfitParts(ch, look, []);
  const outfit = [wardrobe, look.body.trim()].filter(Boolean).join(locale === 'zh' ? '，' : ', ')
    || appearance;
  const angles = identityAngles.length ? identityAngles : (['front'] as CharacterIdentityAngle[]);
  const refLines = angles.map((a, i) => {
    const n = i + 1;
    const angleName = identityAngleDisplayName(a, locale);
    return locale === 'zh'
      ? `图${n}：角色「${ch.name}」身份·${angleName}（锁面部/发型/体型）`
      : `Image ${n}: ${ch.name} identity (${angleName}) — lock face/hair/build`;
  });
  if (locale === 'zh') {
    return (
      `【参考图说明】${refLines.join('；')}。` +
      `【服装参考】上述参考图是同一角色的不同角度，只生成一名人物；不要三视图、三连图、多个不同的人、背景人物或群像。全身服装设定，中性站姿，` +
      portraitStudioPromptDirective(locale, 'wardrobe') +
      `仅继承身份图的面部、发型和体型，忽略其中的环境与道具；清晰展示本套服装剪影与细节，不含剧情动作。` +
      `角色：${ch.name}（${look.label}）。服装：${outfit}。` +
      (style ? `视觉风格：${style}。` : '')
    );
  }
  return (
    `[Reference] ${refLines.join('; ')}. ` +
    `[Wardrobe reference] the reference images are different angles of the same character — generate exactly one person. No triptych, multi-panel, multiple different people, background people or crowd. Full-body costume lock, neutral stance. ` +
    `${portraitStudioPromptDirective(locale, 'wardrobe')} ` +
    `Inherit only face, hair and build; ignore identity-image environments and props. Clear outfit silhouette and detail, no action. ` +
    `Character: ${ch.name} (${look.label}). Outfit: ${outfit}. ` +
    (style ? `Visual style: ${style}.` : '')
  );
}

/** Identity front reference for keyframe consistency checks. */
export function resolvePrimaryCastIdentityForShot(
  characters: LongVideoCharacter[],
  castLooks: LongVideoShotCastLook[],
  sceneText: string,
): { character_id: string; look_id: string; reference_asset_id: string } | null {
  const roster = normalizeCharacterRoster(characters);
  const resolved = resolveShotCastLooks(roster, castLooks, sceneText);
  const onScreen = charactersOnScreen(sceneText, roster);
  const ordered = onScreen.length
    ? onScreen
        .map((ch) => resolved.find((r) => r.character_id === ch.id))
        .filter((r): r is LongVideoShotCastLook => Boolean(r))
    : resolved;
  for (const cl of ordered) {
    const ch = roster.find((c) => c.id === cl.character_id);
    if (!ch) continue;
    const front = identityFrontAssetId(ch);
    if (front) {
      return {
        character_id: cl.character_id,
        look_id: cl.look_id,
        reference_asset_id: front,
      };
    }
  }
  return null;
}

export function collectCastReferenceAssetIdsForShot(
  characters: LongVideoCharacter[],
  castLooks: LongVideoShotCastLook[],
  sceneText: string,
): string[] {
  const ids: string[] = [];
  const seen = new Set<string>();
  const roster = normalizeCharacterRoster(characters);
  for (const cl of resolveShotCastLooks(roster, castLooks, sceneText)) {
    const ch = roster.find((c) => c.id === cl.character_id);
    if (!ch) continue;
    for (const id of collectIdentityAssetIds(ch)) {
      if (seen.has(id)) continue;
      seen.add(id);
      ids.push(id);
    }
    const wId = lookWardrobeRefId(ch.looks.find((l) => l.id === cl.look_id));
    if (wId && !seen.has(wId)) {
      seen.add(wId);
      ids.push(wId);
    }
  }
  return ids;
}

export function mergeKeyframeLoraAdapters(
  composeAdapters: Array<{ id: string; weight: number }>,
  characters: LongVideoCharacter[],
  castLooks: LongVideoShotCastLook[],
  sceneText: string,
  episodeLoraId?: string,
  defaultScale = 0.8,
): Array<{ id: string; weight: number }> {
  const merged = new Map<string, number>();
  for (const a of composeAdapters) {
    if (a.id) merged.set(a.id, a.weight);
  }
  for (const cl of resolveShotCastLooks(characters, castLooks, sceneText)) {
    const ch = characters.find((c) => c.id === cl.character_id);
    const look = ch?.looks.find((l) => l.id === cl.look_id);
    if (look?.lora_id) merged.set(look.lora_id, defaultScale);
  }
  if (!merged.size && episodeLoraId?.trim()) {
    merged.set(episodeLoraId.trim(), defaultScale);
  }
  return [...merged.entries()].map(([id, weight]) => ({ id, weight }));
}

/** Looks missing a wardrobe reference image. */
export function looksMissingPortrait(
  characters: LongVideoCharacter[],
): Array<{ characterIndex: number; lookIndex: number }> {
  const missing: Array<{ characterIndex: number; lookIndex: number }> = [];
  normalizeCharacterRoster(characters).forEach((ch, characterIndex) => {
    ch.looks.forEach((lk, lookIndex) => {
      if (!lookWardrobeRefId(lk) && (lk.body.trim() || ch.name.trim())) {
        missing.push({ characterIndex, lookIndex });
      }
    });
  });
  return missing;
}

/** Characters missing identity front view. */
export function charactersMissingIdentityFront(
  characters: LongVideoCharacter[],
): number[] {
  const missing: number[] = [];
  normalizeCharacterRoster(characters).forEach((ch, characterIndex) => {
    if ((ch.name.trim() || ch.visual_identity?.trim()) && !identityFrontAssetId(ch)) {
      missing.push(characterIndex);
    }
  });
  return missing;
}

function mergeCharacterLook(
  existing: LongVideoCharacterLook | undefined,
  incoming: LongVideoCharacterLook,
): LongVideoCharacterLook {
  if (!existing) return { ...incoming };
  const wardrobe = existing.wardrobe_ref_asset_id ?? incoming.wardrobe_ref_asset_id;
  return {
    ...incoming,
    wardrobe_ref_asset_id: wardrobe,
    lora_id: existing.lora_id ?? incoming.lora_id,
    vision_description: existing.vision_description ?? incoming.vision_description,
    body: incoming.body.trim() ? incoming.body : existing.body,
  };
}

function mergeIdentitySheet(
  existing: CharacterIdentitySheet | undefined,
  incoming: CharacterIdentitySheet | undefined,
): CharacterIdentitySheet | undefined {
  if (!existing && !incoming) return undefined;
  const a = existing ? normalizeCharacterIdentity({ id: '', name: '', looks: [], default_look_id: '', identity_sheet: existing }).identity_sheet : undefined;
  const b = incoming ? normalizeCharacterIdentity({ id: '', name: '', looks: [], default_look_id: '', identity_sheet: incoming }).identity_sheet : undefined;
  const byAngle = new Map<CharacterIdentityAngle, CharacterIdentityView>();
  for (const v of b?.views ?? []) byAngle.set(v.angle, { ...v });
  for (const v of a?.views ?? []) {
    const cur = byAngle.get(v.angle);
    if (!cur?.asset_id && v.asset_id) byAngle.set(v.angle, { ...cur, ...v, angle: v.angle });
    else if (!cur) byAngle.set(v.angle, { ...v });
  }
  return {
    master_angle: 'front',
    views: CHARACTER_IDENTITY_ANGLES.map((angle) => byAngle.get(angle) ?? { angle }),
    ...(b?.sheet_asset_id ?? a?.sheet_asset_id ? { sheet_asset_id: b?.sheet_asset_id ?? a?.sheet_asset_id } : {}),
    ...(b?.face_asset_id ?? a?.face_asset_id ? { face_asset_id: b?.face_asset_id ?? a?.face_asset_id } : {}),
    ...(b?.sheet_prompt ?? a?.sheet_prompt ? { sheet_prompt: b?.sheet_prompt ?? a?.sheet_prompt } : {}),
  };
}

/** Preserve user portraits and look edits when LLM re-parses or regenerates storyboard. */
export function mergeCharacterRosters(
  existing: LongVideoCharacter[],
  incoming: LongVideoCharacter[],
): LongVideoCharacter[] {
  if (!incoming.length) return existing;
  if (!existing.length) return incoming;

  const existingById = new Map(existing.map((ch) => [ch.id, ch]));
  const existingByName = new Map(
    existing.filter((ch) => ch.name.trim()).map((ch) => [ch.name.trim().toLowerCase(), ch]),
  );

  const merged = incoming.map((inc) => {
    const prev =
      existingById.get(inc.id) ??
      (inc.name.trim() ? existingByName.get(inc.name.trim().toLowerCase()) : undefined);
    if (!prev) return inc;

    const prevLooksById = new Map(prev.looks.map((lk) => [lk.id, lk]));
    const prevLooksByLabel = new Map(prev.looks.map((lk) => [lk.label.trim(), lk]));
    const looks = inc.looks.map((lk) => {
      const prevLook =
        prevLooksById.get(lk.id) ??
        (lk.label.trim() ? prevLooksByLabel.get(lk.label.trim()) : undefined);
      return mergeCharacterLook(prevLook, lk);
    });
    for (const prevLook of prev.looks) {
      if (!looks.some((lk) => lk.id === prevLook.id || lk.label === prevLook.label)) {
        looks.push(prevLook);
      }
    }
    const defaultLookId =
      looks.find((lk) => lk.id === prev.default_look_id)?.id ??
      looks.find((lk) => lk.id === inc.default_look_id)?.id ??
      looks[0]?.id ??
      inc.default_look_id;
    const pickStr = (incoming?: string, prior?: string) =>
      (incoming || '').trim() || (prior || '').trim() || undefined;
    const pickAliases = () => {
      if (inc.aliases?.length) return inc.aliases;
      if (prev.aliases?.length) return prev.aliases;
      return undefined;
    };
    return normalizeCharacterIdentity({
      ...inc,
      name: inc.name.trim() || prev.name,
      role: inc.role || prev.role,
      aliases: pickAliases(),
      age_range: pickStr(inc.age_range, prev.age_range),
      gender_presentation: pickStr(inc.gender_presentation, prev.gender_presentation),
      identity_baseline: pickStr(inc.identity_baseline, prev.identity_baseline),
      visual_identity: pickStr(inc.visual_identity, prev.visual_identity),
      voice_manner: pickStr(inc.voice_manner, prev.voice_manner),
      voice_id: pickStr(inc.voice_id, prev.voice_id),
      voice_model_ref: pickStr(inc.voice_model_ref, prev.voice_model_ref),
      voice_vendor_id: pickStr(inc.voice_vendor_id, prev.voice_vendor_id),
      voice_timbre: pickStr(inc.voice_timbre, prev.voice_timbre),
      voice_label: pickStr(inc.voice_label, prev.voice_label),
      voice_preset_id: pickStr(inc.voice_preset_id, prev.voice_preset_id),
      voice_description: pickStr(inc.voice_description, prev.voice_description),
      voice_sample_asset_id: pickStr(inc.voice_sample_asset_id, prev.voice_sample_asset_id),
      voice_sample_text: pickStr(inc.voice_sample_text, prev.voice_sample_text),
      voice_sample_duration_sec: inc.voice_sample_duration_sec ?? prev.voice_sample_duration_sec,
      performance_notes: pickStr(inc.performance_notes, prev.performance_notes),
      identity_sheet: mergeIdentitySheet(prev.identity_sheet, inc.identity_sheet),
      looks,
      default_look_id: defaultLookId,
    });
  });

  for (const ch of existing) {
    const key = ch.name.trim().toLowerCase();
    const matched = merged.some(
      (inc) => inc.id === ch.id || (key && inc.name.trim().toLowerCase() === key),
    );
    if (!matched) merged.push(normalizeCharacterIdentity(ch));
  }
  return normalizeCharacterRoster(merged);
}

function normalizeLocationKey(text: string): string {
  return text.trim().toLowerCase().replace(/[\s·/\\|｜\-—–]/g, '');
}

function cjkBigramSet(text: string): Set<string> {
  const t = text.replace(/[^\u4e00-\u9fffA-Za-z0-9]/g, '');
  const out = new Set<string>();
  if (t.length === 1) {
    out.add(t);
    return out;
  }
  for (let i = 0; i < t.length - 1; i += 1) {
    out.add(t.slice(i, i + 2));
  }
  return out;
}

function cjkBigramOverlapScore(a: string, b: string): number {
  const ba = cjkBigramSet(a);
  const bb = cjkBigramSet(b);
  if (!ba.size || !bb.size) return 0;
  let hit = 0;
  for (const g of ba) if (bb.has(g)) hit += 1;
  const union = ba.size + bb.size - hit;
  return union > 0 ? hit / union : 0;
}

/** Language-agnostic place/location string overlap (no synonym tables). */
export function locationsSimilar(a: string, b: string): boolean {
  const ka = normalizeLocationKey(a);
  const kb = normalizeLocationKey(b);
  if (!ka || !kb) return false;
  if (ka === kb) return true;
  const short = ka.length <= kb.length ? ka : kb;
  const long = ka.length <= kb.length ? kb : ka;
  if (short.length >= 4 && long.includes(short)) return true;
  if (promptTokenCoverage(a, b) >= 0.45 || promptTokenCoverage(b, a) >= 0.45) return true;
  return cjkBigramOverlapScore(a, b) >= 0.34;
}

function locationReferencedInText(loc: string, text: string): boolean {
  if (!loc.trim() || !text.trim()) return false;
  if (locationsSimilar(loc, text) || textAlreadyCovered(text, loc)) return true;
  const cjk = text.replace(/[^\u4e00-\u9fff]/g, '');
  const locCjk = loc.replace(/[^\u4e00-\u9fff]/g, '');
  if (!cjk || !locCjk) return promptTokenCoverage(text, loc) >= 0.45;
  const maxLen = Math.min(Math.max(locCjk.length + 2, 4), 12);
  for (let start = 0; start < cjk.length; start += 1) {
    for (let len = 2; len <= maxLen && start + len <= cjk.length; len += 1) {
      const slice = cjk.slice(start, start + len);
      if (locationsSimilar(locCjk, slice)) return true;
    }
  }
  return promptTokenCoverage(text, loc) >= 0.5;
}

const REQUIREMENT_CLAUSE_SPLIT = /[；;。\n]+/;

/** Merge beat location + scene_prompt without duplicating already-covered place tokens. */
export function mergeBeatNarrativeFields(fields: {
  location: string;
  scenePrompt: string;
  visualHint?: string;
}): { text: string; locationMerge: 'none' | 'prepended' | 'scene_only' } {
  const scene = fields.scenePrompt.trim();
  const loc = fields.location.trim();
  if (!loc) return { text: scene, locationMerge: 'none' };
  if (!scene) return { text: loc, locationMerge: 'prepended' };
  const visual = (fields.visualHint ?? '').trim();
  const locRedundant =
    locationReferencedInText(loc, scene)
    || (visual && locationReferencedInText(loc, visual))
    || promptTokenCoverage(scene, loc) >= 0.5;
  if (locRedundant) return { text: scene, locationMerge: 'scene_only' };
  return { text: `${loc}，${scene}`, locationMerge: 'prepended' };
}

/**
 * Scene refs describe only the set. Character names, pronouns, and costume/action
 * clauses belong to cast or storyboard prompts — never to an empty scene T2I.
 */
export function stripCharacterActionsFromEnv(env: string, locale: 'zh' | 'en' = 'zh'): string {
  const zhPerson = '人物|角色|主角|配角|人群|人潮|人流|人头攒动|人头|顾客|观众|群众|路人|行人|旅客|游客|市民|乘客|保安|警察|警员|工作人员|员工|行者|旅人|男子|女人|男性|女性|男人|少年|少女|老人|孩子|古装人|青衫|长衫|衣袍|裙摆|袖口|发丝|面容|脸庞';
  const zhClauses = String.raw`(?:穿着|身穿|身披|披着|身着|手持|手拿|提着|拄着|背着|[^，。；;、|｜]*(?:被)?淋湿|[^，。；;、|｜]*(?:走向|走过|踏过|站在|立于|独行|徐行|回望|背影))`;
  let text = (env || '').trim();
  if (!text) return '';
  // Remove old generated prompt scaffolding before filtering the environment clauses.
  text = text.replace(/^【场景参考】|^【环境变体】|^\[Set reference\]|^\[Environment variant\]/i, '');
  if (locale === 'zh') {
    text = text
      .replace(new RegExp(`[^，。；;、|｜]*(?:${zhPerson})[^，。；;、|｜]*`, 'g'), '')
      .replace(new RegExp(zhClauses, 'g'), '');
  } else {
    text = text
      .replace(/[^,;.!?|]*\b(?:people|person|human|man|woman|men|women|crowd|crowds|shopper|shoppers|customer|customers|audience|pedestrian|pedestrians|visitor|visitors|guard|guards|police|staff|traveler|wanderer|passerby|character|protagonist|he|she|his|her|robe|robes|garment|coat|sleeve|hair|face|silhouette)\b[^,;.!?|]*/gi, '')
      .replace(/\b(?:wearing|dressed in|holding|carrying|walking|standing|looking back)\b[^,;.!?|]*/gi, '');
  }
  return text
    .replace(/\s+/g, ' ')
    .replace(/[，,]{2,}/g, locale === 'zh' ? '，' : ',')
    .replace(/^[：:，,、\s]+|[：:，,、\s]+$/g, '')
    .replace(/[。；;]\s*[。；;]+/g, '。')
    .trim();
}

/** Short lyric fragments are drafts — not ready establishing-shot prose. */
export function isThinSceneEnvironment(env: string): boolean {
  const t = (env || '').trim();
  if (!t) return true;
  const runes = Array.from(t);
  if (runes.length < 18) return true;
  // Single short clause without spatial structure cues.
  if (!/[，,；;。]/.test(t) && runes.length < 28) return true;
  return false;
}

export function sceneEnvironmentForPrompt(look: LongVideoSceneLook, locale: 'zh' | 'en' = 'zh'): string {
  const visionDesc = look.vision_description?.trim();
  if (visionDesc) return stripCharacterActionsFromEnv(visionDesc, locale);

  const parsed = parseSceneLookBody(look.body);
  const parts = [parsed.environment, parsed.setDressing].filter(Boolean);
  let body = parts.length ? parts.join('，') : (look.body || '').trim();
  body = body.replace(/【[^】]*】[\s\S]*/g, '').trim();
  body = stripCharacterActionsFromEnv(body, locale);
  return body || look.label.trim();
}

export function parseSceneLookBody(body: string): { environment: string; setDressing: string } {
  const raw = (body || '').trim();
  if (!raw) return { environment: '', setDressing: '' };
  const zh = raw.match(/^环境[:：]\s*([^|｜]+?)\s*[|｜]\s*置景[:：]\s*([\s\S]+)$/);
  if (zh) {
    return { environment: zh[1].trim(), setDressing: zh[2].trim() };
  }
  const en = raw.match(/^Environment[:：]\s*([^|]+?)\s*\|\s*Set dressing[:：]\s*([\s\S]+)$/i);
  if (en) {
    return { environment: en[1].trim(), setDressing: en[2].trim() };
  }
  return { environment: raw, setDressing: '' };
}

/** Dropdown / list label: variant name + short environment cue when labels repeat or are vague. */
export function formatSceneLookOptionLabel(
  look: LongVideoSceneLook,
  locale: string = 'zh',
): string {
  const label = look.label.trim() || (locale.startsWith('zh') ? '默认' : 'default');
  const parsed = parseSceneLookBody(look.body);
  const hint = (parsed.environment || parsed.setDressing || '').trim();
  if (!hint) return label;
  const short = hint.length > 18 ? `${hint.slice(0, 18)}…` : hint;
  if (label.includes('·') || label.includes('—') || label.length >= 8) return label;
  return `${label} — ${short}`;
}

export function resolveShotSceneLook(
  scenes: LongVideoScene[],
  sceneLook: LongVideoShotSceneLook | undefined,
  beatText: string,
): LongVideoShotSceneLook | undefined {
  if (!scenes.length) return undefined;
  if (sceneLook?.scene_id) {
    const sc = scenes.find((s) => s.id === sceneLook.scene_id);
    if (sc) return sceneLook;
  }
  return inferShotSceneLookFromBeat(beatText, scenes);
}

/** Re-parse: keep user cast/scene picks and generated assets when shot id is stable. */
export function mergeParsedShotsWithPrevious(
  previous: LongVideoShotState[],
  incoming: LongVideoShotState[],
): LongVideoShotState[] {
  const prevById = new Map(previous.map((s) => [s.id, s]));
  return incoming.map((shot) => {
    const prev = prevById.get(shot.id);
    if (!prev) return shot;
    const merged: LongVideoShotState = {
      ...shot,
      cast_looks: prev.cast_looks?.length ? [...prev.cast_looks] : shot.cast_looks,
      // Prefer fresh parse location binding; keep previous only when incoming has none.
      scene_look: shot.scene_look?.scene_id ? shot.scene_look : prev.scene_look ?? shot.scene_look,
      asset_revision: prev.asset_revision ?? shot.asset_revision,
    };
    if (shotBindingFingerprint(prev) !== shotBindingFingerprint(merged)) {
      return invalidateShotArtifactsOnBindingChange(prev, merged);
    }
    return {
      ...merged,
      keyframe_asset_id: prev.keyframe_asset_id ?? merged.keyframe_asset_id,
      segment_asset_id: prev.segment_asset_id ?? merged.segment_asset_id,
      end_frame_asset_id: prev.end_frame_asset_id ?? merged.end_frame_asset_id,
      start_frame_asset_id: prev.start_frame_asset_id ?? merged.start_frame_asset_id,
      prev_tail_frame_asset_id: prev.prev_tail_frame_asset_id ?? merged.prev_tail_frame_asset_id,
      status: prev.status ?? merged.status,
    };
  });
}

export function enrichShotsWithSceneLooks(
  shots: LongVideoShotState[],
  scenes: LongVideoScene[],
): LongVideoShotState[] {
  if (!scenes.length) return shots;
  let prev: LongVideoShotSceneLook | undefined;
  return shots.map((s) => {
    const beat = (s.scene_prompt || s.visual_prompt || '').trim();
    const binding =
      s.scene_look ??
      inferShotSceneLookFromBeat(beat, scenes, prev);
    if (binding) prev = binding;
    if (binding && !s.scene_look) return { ...s, scene_look: binding };
    return s;
  });
}

/** Structured location facts are the source for reference plates; free text is the fallback. */
export interface ScenePromptFacts {
  layout?: string;
  atmosphere?: string;
  baseLighting?: string;
  fixedProps?: string[];
  anchors?: string[];
}

function trimPromptPeriod(text: string): string {
  return text.trim().replace(/[。；;.,]+$/, '');
}

function sceneFactsEnvironment(facts: ScenePromptFacts | undefined, locale: 'zh' | 'en'): string {
  if (!facts) return '';
  const anchors = (facts.anchors ?? []).map((value) => value.trim()).filter(Boolean);
  const fixedProps = (facts.fixedProps ?? []).map((value) => value.trim()).filter(Boolean);
  const layout = (facts.layout ?? '').trim();
  // Atmosphere is human guidance only. Abstract mood words get rendered as
  // literal screen text / set content by image models, so they stay out of T2I.
  const baseLighting = (facts.baseLighting ?? '').trim();
  const parts: string[] = [];
  if (locale === 'zh') {
    if (layout) parts.push(`空间布局：${layout}`);
    if (anchors.length) parts.push(`空间锚点：${anchors.join('、')}`);
    if (fixedProps.length) parts.push(`固定陈设：${fixedProps.join('、')}`);
    if (baseLighting) parts.push(`基础光：${baseLighting}`);
  } else {
    if (layout) parts.push(`Layout: ${layout}`);
    if (anchors.length) parts.push(`Spatial anchors: ${anchors.join(', ')}`);
    if (fixedProps.length) parts.push(`Fixed set dressing: ${fixedProps.join(', ')}`);
    if (baseLighting) parts.push(`Base lighting: ${baseLighting}`);
  }
  return parts.join(locale === 'zh' ? '。' : '. ');
}

/** Build scene T2I from structured facts first; cached prose is only a fallback. */
export function buildSceneEnvironmentPrompt(
  sc: LongVideoScene,
  look: LongVideoSceneLook,
  styleAnchor: string,
  locale: 'zh' | 'en',
  opts?: { facts?: ScenePromptFacts },
): string {
  const factsEnv = sceneFactsEnvironment(opts?.facts, locale);
  const bodyEnv = stripCharacterActionsFromEnv(sceneEnvironmentForPrompt(look, locale), locale);
  // Structured facts add atmosphere/lighting/anchors; the scene body keeps
  // story-specific set details (map, markers, consoles) that facts cannot know.
  const env = [factsEnv, bodyEnv].filter(Boolean).join(locale === 'zh' ? '。' : '. ');
  const style = referenceStyleAnchor(styleAnchor);
  const thin = !factsEnv && isThinSceneEnvironment(env);
  const master = isSceneMasterLook(sc, look.id);
  const emptySet = emptyScenePromptDirective(locale);
  const noText = locale === 'zh'
    ? '画面中不要出现任何可读文字、字幕、标题、标签、数字或水印；屏幕与标牌只显示抽象色块或图形。'
    : 'No readable text, subtitles, titles, labels, numbers or watermarks; screens and signs show abstract shapes only.';
  if (locale === 'zh') {
    return (
      `【场景参考】${emptySet}${noText}展示空间结构、主视角与典型光线。` +
      `场景：${sc.name}（${master ? '主视图' : look.label}）。` +
      (thin ? `环境草稿（待扩写）：${env || '（空）'}。` : `环境：${trimPromptPeriod(env)}。`) +
      (style ? `视觉风格：${style}。` : '')
    );
  }
  return (
    `[Set reference] ${emptySet} ${noText} Show spatial layout, primary camera angle, and typical lighting. ` +
    `Location: ${sc.name} (${master ? 'master' : look.label}). ` +
    (thin ? `Environment draft (pending expand): ${env || '(empty)'}. ` : `Environment: ${trimPromptPeriod(env)}. `) +
    (style ? `Visual style: ${style}.` : '')
  );
}

/**
 * I2I prompt for a non-master environment variant: keep spatial layout from the
 * master establishing shot; only change weather / time / mood deltas.
 */
export function buildSceneVariantPrompt(
  sc: LongVideoScene,
  look: LongVideoSceneLook,
  styleAnchor: string,
  locale: 'zh' | 'en',
): string {
  // Variants are always rebuilt from the variant body.
  const env = stripCharacterActionsFromEnv(sceneEnvironmentForPrompt(look, locale), locale);
  const style = referenceStyleAnchor(styleAnchor);
  const thin = isThinSceneEnvironment(env);
  const emptySet = emptyScenePromptDirective(locale);
  if (locale === 'zh') {
    return (
      `【参考图说明】图1：场景「${sc.name}」主空镜（锁空间结构、建筑/地貌布局、典型陈设与主视角）。` +
      `【环境变体】${emptySet}场景：${sc.name}。同一场景，保持空间结构与主视角一致，仅改变天气、时段或气氛。` +
      `变体：${look.label}。` +
      (thin ? `环境草稿（待扩写）：${env || '（空）'}。` : `环境差分：${env}。`) +
      (style ? `视觉风格：${style}。` : '')
    );
  }
  return (
    `[Reference] Image 1: scene "${sc.name}" master establishing shot — lock spatial layout, set dressing, and camera angle. ` +
    `[Environment variant] ${emptySet} Same location; keep layout and framing; change only weather, time of day, or mood. ` +
    `Variant: ${look.label}. ` +
    (thin ? `Environment draft (pending expand): ${env || '(empty)'}. ` : `Environment delta: ${env}. `) +
    (style ? `Visual style: ${style}.` : '')
  );
}

function mergeSceneLook(
  existing: LongVideoSceneLook | undefined,
  incoming: LongVideoSceneLook,
): LongVideoSceneLook {
  if (!existing) return { ...incoming };
  return {
    ...incoming,
    reference_asset_id: existing.reference_asset_id ?? incoming.reference_asset_id,
    vision_description: existing.vision_description ?? incoming.vision_description,
    body: incoming.body.trim() ? incoming.body : existing.body,
  };
}

/** Preserve user scene reference images when LLM re-parses. */
export function mergeSceneRosters(
  existing: LongVideoScene[],
  incoming: LongVideoScene[],
): LongVideoScene[] {
  if (!incoming.length) return existing;
  if (!existing.length) return incoming;

  const existingById = new Map(existing.map((sc) => [sc.id, sc]));
  const existingByName = new Map(
    existing.filter((sc) => sc.name.trim()).map((sc) => [sc.name.trim().toLowerCase(), sc]),
  );

  const merged = incoming.map((inc) => {
    const prev =
      existingById.get(inc.id) ??
      (inc.name.trim() ? existingByName.get(inc.name.trim().toLowerCase()) : undefined);
    if (!prev) return inc;

    const prevLooksById = new Map(prev.looks.map((lk) => [lk.id, lk]));
    const prevLooksByLabel = new Map(prev.looks.map((lk) => [lk.label.trim(), lk]));
    const looks = inc.looks.map((lk) => {
      const prevLook =
        prevLooksById.get(lk.id) ??
        (lk.label.trim() ? prevLooksByLabel.get(lk.label.trim()) : undefined);
      return mergeSceneLook(prevLook, lk);
    });
    for (const prevLook of prev.looks) {
      if (!looks.some((lk) => lk.id === prevLook.id || lk.label === prevLook.label)) {
        looks.push(prevLook);
      }
    }
    const defaultLookId =
      looks.find((lk) => lk.id === prev.default_look_id)?.id ??
      looks.find((lk) => lk.id === inc.default_look_id)?.id ??
      looks[0]?.id ??
      inc.default_look_id;
    return {
      ...inc,
      name: inc.name.trim() || prev.name,
      looks,
      default_look_id: defaultLookId,
    };
  });

  for (const sc of existing) {
    const key = sc.name.trim().toLowerCase();
    const matched = merged.some(
      (inc) => inc.id === sc.id || (key && inc.name.trim().toLowerCase() === key),
    );
    if (!matched) merged.push(sc);
  }
  return merged;
}

export function looksMissingSceneReference(
  scenes: LongVideoScene[],
): Array<{ sceneIndex: number; lookIndex: number }> {
  const masters: Array<{ sceneIndex: number; lookIndex: number }> = [];
  const variants: Array<{ sceneIndex: number; lookIndex: number }> = [];
  scenes.forEach((sc, sceneIndex) => {
    sc.looks.forEach((lk, lookIndex) => {
      if (lk.reference_asset_id || !(lk.body.trim() || sc.name.trim())) return;
      const row = { sceneIndex, lookIndex };
      if (isSceneMasterLook(sc, lk.id)) masters.push(row);
      else variants.push(row);
    });
  });
  // Master establishing shots first so variant I2I can use them.
  return [...masters, ...variants];
}

function findSceneMentionedInBeat(beat: string, scenes: LongVideoScene[]): LongVideoScene | undefined {
  const parsed = parseSceneBeat(beat);
  const hay = (parsed.visual || beat).trim();
  if (!hay) return undefined;
  let best: LongVideoScene | undefined;
  let bestLen = 0;
  for (const sc of scenes) {
    const name = sc.name.trim();
    if (!name || !hay.includes(name)) continue;
    if (name.length > bestLen) {
      best = sc;
      bestLen = name.length;
    }
  }
  if (best) return best;
  for (const sc of scenes) {
    for (const lk of sc.looks) {
      const phrase = `${sc.name}${lk.label}`.trim();
      if (phrase.length >= 2 && hay.includes(phrase)) return sc;
      const label = lk.label.trim();
      if (label.length >= 2 && hay.includes(label)) return sc;
    }
  }
  return undefined;
}

export function inferShotSceneLookFromBeat(
  beat: string,
  scenes: LongVideoScene[],
  prev?: LongVideoShotSceneLook,
): LongVideoShotSceneLook | undefined {
  const location = parseSceneBeat(beat).location.trim();
  let best: LongVideoScene | undefined;
  if (location) {
    for (const sc of scenes) {
      if (locationsSimilar(sc.name, location)) {
        best = sc;
        break;
      }
    }
    if (!best) {
      for (const sc of scenes) {
        for (const lk of sc.looks) {
          if (locationsSimilar(`${sc.name}${lk.label}`, location) || locationsSimilar(lk.label, location)) {
            best = sc;
            break;
          }
        }
        if (best) break;
      }
    }
  }
  if (!best) {
    best = findSceneMentionedInBeat(beat, scenes);
  }
  if (!best) return prev;
  let lookId = prev?.scene_id === best.id ? prev.look_id : best.default_look_id;
  const variantHint = location.startsWith(best.name)
    ? location.slice(best.name.length).replace(/^[·/\\|｜，,\s]+/, '')
    : location;
  if (variantHint) {
    const matched = best.looks.find(
      (lk) =>
        locationsSimilar(lk.label, variantHint)
        || locationsSimilar(`${best.name}${lk.label}`, location)
        || lk.label.includes(variantHint)
        || variantHint.includes(lk.label),
    );
    if (matched) lookId = matched.id;
  }
  if (!lookId && best.looks[0]) lookId = best.looks[0].id;
  if (!lookId) return prev;
  return { scene_id: best.id, look_id: lookId };
}

export function syncChapterAnalysisFields(
  analysis: LongVideoChapterAnalysis | undefined | null,
  fields: Pick<LongVideoChapterAnalysis, 'characters' | 'character_anchor' | 'style_anchor' | 'scenes'>,
): LongVideoChapterAnalysis | undefined {
  if (!analysis) return undefined;
  return {
    ...analysis,
    characters: fields.characters ?? analysis.characters,
    scenes: fields.scenes ?? analysis.scenes,
    character_anchor: fields.character_anchor ?? analysis.character_anchor,
    style_anchor: fields.style_anchor ?? analysis.style_anchor,
  };
}

/** Beat-level scene narrative — for scene-entity binding, not cast name match. */
export function shotSceneText(shot: LongVideoShotState): string {
  return (shot.scene_prompt || extractKeyframeShotScene(shot.visual_prompt)).trim();
}

export function resolveSceneForShot(
  lv: LongVideoEpisodeState,
  shot: LongVideoShotState,
  scenesOverride?: LongVideoScene[],
): LongVideoScene | undefined {
  const scenes = scenesOverride ?? lv.scenes ?? [];
  const sceneLook = shot.scene_look;
  if (sceneLook?.scene_id) {
    const byId = scenes.find((s) => s.id === sceneLook.scene_id);
    if (byId) return byId;
  }
  const text = shotSceneText(shot);
  if (!text) return undefined;
  return scenes.find((s) => s.name && text.includes(s.name));
}

type CameraZone = {
  id: string;
  azimuth?: number;
  elevation?: number;
  fov?: number;
  description?: string;
};

function cameraZonesFromLayout(layout: Record<string, unknown> | undefined): CameraZone[] {
  const raw = layout?.camera_zones;
  if (!Array.isArray(raw)) return [];
  return raw
    .filter((z): z is Record<string, unknown> => z != null && typeof z === 'object')
    .map((z, i) => ({
      id: String(z.id ?? `zone_${i}`),
      azimuth: typeof z.azimuth === 'number' ? z.azimuth : undefined,
      elevation: typeof z.elevation === 'number' ? z.elevation : undefined,
      fov: typeof z.fov === 'number' ? z.fov : undefined,
      description: typeof z.description === 'string' ? z.description : undefined,
    }));
}

function pickCameraZone(
  zones: CameraZone[],
  opts: { preferredZoneId?: string; visibility?: string },
): CameraZone {
  const preferred = (opts.preferredZoneId ?? '').trim();
  if (preferred) {
    const hit = zones.find((z) => z.id === preferred);
    if (hit) return hit;
  }
  const vis = opts.visibility ?? 'full_face';
  if (vis === 'invisible' || vis === 'silhouette') {
    const wide = zones.find((z) => {
      const d = (z.description ?? '').toLowerCase();
      return d.includes('wide') || d.includes('door') || d.includes('entry');
    });
    if (wide) return wide;
  }
  return zones[0] ?? { id: 'default_wide', description: 'wide establishing' };
}

export function visibilityShortLabel(visibility: string | undefined): string {
  const m: Record<string, string> = {
    invisible: 'Inv',
    silhouette: 'Sil',
    partial: 'Part',
    full_face: 'Face',
  };
  return m[String(visibility || 'invisible')] ?? 'Inv';
}

export function anchorLinkHintKey(shot: LongVideoShotState | undefined): string | null {
  if (!shot) return null;
  if (shot.start_frame_mode === 'anchor_link') return 'video.longVideoAnchorLinkHint';
  if (shot.segment_role === 'tail_continuation' || shot.start_frame_mode === 'prev_segment_tail') {
    return 'video.longVideoTailContinuationHint';
  }
  return null;
}

/** Metadata for keyframe generation when using scene grounding (G0–G2). */
export function buildKeyframeGroundingMetadata(
  shot: LongVideoShotState,
  scene: LongVideoScene | undefined,
): Record<string, string> {
  const layout =
    scene?.spatial_layout_json && typeof scene.spatial_layout_json === 'object'
      ? scene.spatial_layout_json
      : {};
  const zones = cameraZonesFromLayout(layout as Record<string, unknown>);
  const picked = pickCameraZone(zones, {
    preferredZoneId: shot.camera_zone_id,
    visibility: shot.first_frame_visibility,
  });
  const meta: Record<string, string> = {
    long_video_first_frame_strategy: shot.first_frame_strategy ?? 't2i_from_grounding',
    long_video_scene_grounding_camera_zone_id: picked.id,
  };
  if (scene?.grounding_panorama_asset_id) {
    meta.long_video_scene_grounding_panorama_asset_id = scene.grounding_panorama_asset_id;
  }
  if (scene?.grounding_depth_asset_id) {
    meta.long_video_scene_grounding_depth_asset_id = scene.grounding_depth_asset_id;
  }
  if (shot.first_frame_requirement?.trim()) {
    meta.long_video_first_frame_requirement = shot.first_frame_requirement.trim();
  }
  return meta;
}

export { extractKeyframeShotScene, isStructuredKeyframeVisual };

/**
 * Fill in defaults for shots that arrive from the server (e.g. pipeline
 * projection from the approved blueprint) so UI code can rely on the full LongVideoShotState
 * shape instead of `undefined` reads.
 */
export function normalizeShotState(
  shot: Partial<LongVideoShotState> | null | undefined,
  index: number,
): LongVideoShotState {
  const raw = shot ?? {};
  const visual = (raw.visual_prompt || raw.start_visual_prompt || '').trim();
  const motion = (raw.motion_prompt || raw.video_prompt || '').trim();
  return {
    ...(raw as LongVideoShotState),
    id: raw.id || `shot_${String(index).padStart(2, '0')}`,
    order: index,
    visual_prompt: visual,
    motion_prompt: motion,
    video_prompt: raw.video_prompt || motion || undefined,
    segment_role: raw.segment_role ?? 'keyframe',
    start_frame_mode: raw.start_frame_mode ?? 'keyframe',
    flf_mode: raw.flf_mode ?? 'none',
    status: raw.status ?? 'draft',
    cast_looks: raw.cast_looks ?? [],
    characters_on_screen: raw.characters_on_screen ?? [],
    duration_sec:
      typeof raw.duration_sec === 'number' && raw.duration_sec > 0 ? raw.duration_sec : undefined,
  };
}

export function normalizeShotStates(
  shots: Array<Partial<LongVideoShotState>> | null | undefined,
): LongVideoShotState[] {
  if (!Array.isArray(shots)) return [];
  return shots.map((s, i) => normalizeShotState(s, i));
}

export function defaultLongVideoEpisode(
  partial: Partial<LongVideoEpisodeState> = {},
): LongVideoEpisodeState {
  const merged: LongVideoEpisodeState = {
    strategy: 'segmented_i2v',
    editor_tab: 'script',
    title: '',
    script_text: '',
    character_anchor: '',
    characters: [],
    style_anchor: '',
    target_duration_sec: 60,
    keyframe_model: partial.keyframe_model || '',
    segment_video_model: partial.segment_video_model || '',
    segment_duration_sec: 5,
    chain_mode: 'keyframe_only',
    shots: [],
    selection: null,
    ...partial,
  };
  return { ...merged, shots: normalizeShotStates(merged.shots) };
}

export function applyStoryboardShots(
  state: LongVideoEpisodeState,
  shots: LongVideoShotState[],
): LongVideoEpisodeState {
  const ordered = shots.map((s, i) => ({ ...s, order: i }));
  return {
    ...state,
    shots: ordered,
    selection: ordered.length ? { kind: 'segment', index: 0 } : null,
  };
}

export function nextShotId(shots: LongVideoShotState[]): string {
  let max = -1;
  for (const s of shots) {
    const m = /^shot_(\d+)$/.exec(s.id);
    if (m) max = Math.max(max, parseInt(m[1], 10));
  }
  return `shot_${String(max + 1).padStart(2, '0')}`;
}

export function createEmptyShot(order: number, id?: string): LongVideoShotState {
  const shotId = id || `shot_${String(order).padStart(2, '0')}`;
  return {
    id: shotId,
    order,
    visual_prompt: '',
    motion_prompt: '',
    segment_role: 'keyframe',
    start_frame_mode: 'keyframe',
    flf_mode: 'none',
    status: 'draft',
  };
}

export function reorderShots(shots: LongVideoShotState[], fromIndex: number, toIndex: number): LongVideoShotState[] {
  if (fromIndex === toIndex || fromIndex < 0 || toIndex < 0) return shots;
  const next = [...shots];
  const [item] = next.splice(fromIndex, 1);
  next.splice(toIndex, 0, item);
  return next.map((s, i) => ({ ...s, order: i }));
}

/** Drop generated segment when edge params that affect I2V source change. */
export function invalidateSegmentAsset(shot: LongVideoShotState): LongVideoShotState {
  if (!shot.segment_asset_id && shot.status !== 'segment_ready') return shot;
  const next: LongVideoShotState = { ...shot, segment_asset_id: undefined };
  if (next.status === 'segment_ready') {
    next.status = next.keyframe_asset_id ? 'keyframe_ready' : 'draft';
  }
  return next;
}

export function insertKeyframeBefore(
  shots: LongVideoShotState[],
  index: number,
  id?: string,
): { shots: LongVideoShotState[]; newIndex: number } {
  if (index < 0 || index > shots.length) {
    throw new RangeError(`insertKeyframeBefore: index ${index} out of range`);
  }
  const newShot = createEmptyShot(index, id ?? nextShotId(shots));
  const next = [...shots];
  next.splice(index, 0, newShot);
  const reordered = next.map((s, i) => ({ ...s, order: i }));
  if (index > 0) {
    reordered[index - 1] = invalidateSegmentAsset(reordered[index - 1]);
  }
  return { shots: reordered, newIndex: index };
}

export function insertKeyframeAfter(
  shots: LongVideoShotState[],
  index: number,
  id?: string,
): { shots: LongVideoShotState[]; newIndex: number } {
  if (index < 0 || index >= shots.length) {
    throw new RangeError(`insertKeyframeAfter: index ${index} out of range`);
  }
  const insertAt = index + 1;
  const newShot = createEmptyShot(insertAt, id ?? nextShotId(shots));
  const next = [...shots];
  next.splice(insertAt, 0, newShot);
  const reordered = next.map((s, i) => ({ ...s, order: i }));
  reordered[index] = invalidateSegmentAsset(reordered[index]);
  return { shots: reordered, newIndex: insertAt };
}

export function removeKeyframeAt(
  shots: LongVideoShotState[],
  index: number,
): { shots: LongVideoShotState[]; selection: LongVideoSelection } | null {
  if (index < 0 || index >= shots.length) return null;
  if (shots.length <= MIN_LONG_VIDEO_KEYFRAMES) return null;

  const next = shots.filter((_, i) => i !== index).map((s, i) => ({ ...s, order: i }));

  if (index > 0 && index < shots.length - 1) {
    next[index - 1] = invalidateSegmentAsset(next[index - 1]!);
  } else if (index === shots.length - 1 && index > 0) {
    next[index - 1] = {
      ...invalidateSegmentAsset(next[index - 1]!),
      motion_prompt: '',
    };
  }

  let selection: LongVideoSelection;
  if (index > 0 && index < shots.length - 1) {
    selection = { kind: 'clip', index: index - 1 };
  } else if (index === 0) {
    selection = { kind: 'segment', index: 0 };
  } else {
    selection =
      next.length >= MIN_LONG_VIDEO_KEYFRAMES
        ? { kind: 'clip', index: next.length - 2 }
        : { kind: 'segment', index: Math.max(0, next.length - 1) };
  }

  return { shots: next, selection };
}

/** Whether deleting this keyframe should show a confirmation dialog. */
export function removeKeyframeNeedsConfirm(shots: LongVideoShotState[], index: number): boolean {
  const shot = shots[index];
  if (!shot) return false;
  if (shot.keyframe_asset_id) return true;
  if (shot.segment_asset_id || shot.motion_prompt?.trim()) return true;
  if (index > 0 && (shots[index - 1]?.segment_asset_id || shots[index - 1]?.motion_prompt?.trim())) {
    return true;
  }
  return false;
}

export function shotAssetPath(assetId: string | undefined): string {
  return assetId ? `asset:${assetId}` : '';
}

function alignNumFrames(frames: number, schema?: { min?: number; max?: number; step?: number }) {
  const min = schema?.min ?? 1;
  const max = schema?.max ?? 129;
  const step = schema?.step ?? 1;
  let n = Math.round(frames);
  if (step > 1) {
    n = Math.round((n - 1) / step) * step + 1;
  }
  return Math.min(max, Math.max(min, n));
}

/** Wan-style 4n+1 frame count from segment duration and model ``num_frames`` schema. */
export function numFramesForDurationSec(
  durationSec: number,
  fps: number,
  schema?: { min?: number; max?: number; step?: number },
): number {
  const rate = Math.max(1, Number(fps) || 1);
  const sec = Math.max(0, Number(durationSec) || 0);
  return alignNumFrames(sec * rate + 1, schema);
}

export function keyframeThumbnailUrl(assetId: string | undefined, getUrl: (path: string) => string): string {
  if (!assetId) return '';
  return getUrl(shotAssetPath(assetId));
}

/** Strip client-only fields before persisting to the long-video episode API. */
export function episodeStateForServer(
  lv: LongVideoEpisodeState,
): Omit<LongVideoEpisodeState, 'selection' | 'episode_id'> {
  const { selection, episode_id, ...rest } = lv;
  void selection;
  void episode_id;
  // Props are owned in exactly one place: series props live on the series
  // registry, so the episode only persists its own props (deduped by id).
  const seenProps = new Set<string>();
  const props = (rest.props ?? []).filter((prop) => {
    if (prop.scope === 'series' || seenProps.has(prop.id)) return false;
    seenProps.add(prop.id);
    return true;
  });
  // Episode under a series: shared cast/scenes live on series; episode keeps
  // membership + episode-owned bodies only.
  if (rest.series_id) {
    return {
      ...rest,
      props,
      characters: rest.characters ?? [],
      cast: rest.cast ?? [],
      scenes: rest.scenes ?? [],
      scene_cast: rest.scene_cast ?? [],
    };
  }
  return { ...rest, props };
}
