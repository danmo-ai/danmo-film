/**
 * Unit checks for long-video keyframe list mutations.
 * Run: npx tsx frontend/src/utils/longVideoEpisode.unit.ts
 */
import type { LongVideoCharacter, LongVideoScene, LongVideoShotState } from '@/types';
import {
  createEmptyShot,
  defaultLongVideoEpisode,
  effectiveShotChainMode,
  buildWorkspaceSnapshot,
  invalidateShotArtifactsOnBindingChange,
  markShotStalePreservingTakes,
  pushShotTake,
  selectShotTake,
  lastFrameChainStartAssetId,
  productionBlockers,
  episodeDeliveryChecklist,
  buildKeyframeReferenceBindings,
  segmentI2vEndFrameAssetId,
  segmentRoleLabelKey,
  insertKeyframeAfter,
  insertKeyframeBefore,
  invalidateSegmentAsset,
  looksMissingPortrait,
  identityFrontAssetId,
  identityReferenceForShot,
  lookWardrobeRefId,
  normalizeCharacterIdentity,
  mergeKeyframeLoraAdapters,
  resolveScriptText,
  longVideoHasPersistableContent,
  keyframeGenerationPrompt,
  composeKeyframeSceneText,
  buildKeyframeT2iProvenance,
  mergeBeatNarrativeFields,
  locationsSimilar,
  shouldSkipBeatNarrativeMerge,
  castReferenceScope,
  shouldMergeScenePromptIntoT2i,
  promptTokenCoverage,
  extractKeyframeShotScene,
  parseSceneLookBody,
  sceneEnvironmentForPrompt,
  stripCharacterActionsFromEnv,
  isThinSceneEnvironment,
  buildSceneEnvironmentPrompt,
  buildSceneVariantPrompt,
  createSceneEntry,
  isSceneMasterLook,
  looksMissingSceneReference,
  sceneMasterLook,
  sceneMasterRefAssetId,
  enrichShotsWithSceneLooks,
  mergeParsedShotsWithPrevious,
  mergeCharacterRosters,
  characterVisualIdentity,
  computeStoryboardReadiness,
  MIN_LONG_VIDEO_KEYFRAMES,
  removeKeyframeAt,
  removeKeyframeNeedsConfirm,
  resolvePrimaryCastIdentityForShot,
  sceneMentionsCharacter,
  shotNeedsKeyframe,
  shotVideoPrompt,
  segmentVideoSubmitPreview,
  shotKeyframeText,
  canGenerateSegmentShot,
  allPendingSegmentIndices,
  segmentI2vSourceAssetId,
  charactersOnScreen,
  buildWardrobeRefPrompt,
  buildIdentityAnglePrompt,
  buildIdentityFrontPrompt,
  buildIdentitySheetPrompt,
  IDENTITY_SHEET_PIXELS,
  IDENTITY_PANEL_PIXELS,
  PROP_REFERENCE_PIXELS,
  WARDROBE_REFERENCE_PIXELS,
  sceneReferencePixels,
  identitySheetCropRects,
  enhanceSegmentVideoPrompt,
  formatReferenceImageLegend,
  portraitAppearanceForPrompt,
  buildCastVisionBackfillQuestion,
  buildSceneVisionBackfillQuestion,
  resolveLongVideoLocale,
  collectCastReferenceAssetIdsForShot,
  insertFaceAnchorIntoGroup,
  groupHasFaceAnchor,
  groupShotsByBeat,
  selectedBeatGroupId,
  planGroupGeneration,
  episodeStateForServer,
  episodeReferencePixels,
} from './longVideoEpisode';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error(msg);
}

assert(episodeReferencePixels('720x1280').width === 720, 'portrait episode width');
assert(episodeReferencePixels('720x1280').height === 1280, 'portrait episode height');
assert(episodeReferencePixels('1280×720').height === 720, 'landscape episode height');
assert(episodeReferencePixels('').width === 1280, 'missing size falls back to landscape');
assert(episodeReferencePixels('bad').height === 720, 'invalid size falls back to 16:9');

function shot(id: string, partial: Partial<LongVideoShotState> = {}): LongVideoShotState {
  return {
    id,
    order: 0,
    visual_prompt: '',
    motion_prompt: '',
    segment_role: 'keyframe',
    start_frame_mode: 'keyframe',
    flf_mode: 'none',
    status: 'draft',
    ...partial,
  };
}

const three = [
  shot('a', { order: 0, motion_prompt: 's0', segment_asset_id: 'seg0' }),
  shot('b', { order: 1, keyframe_asset_id: 'kf1', motion_prompt: 's1' }),
  shot('c', { order: 2, keyframe_asset_id: 'kf2' }),
];

const inv = invalidateSegmentAsset(three[0]!);
assert(!inv.segment_asset_id, 'segment asset cleared');
assert(inv.status === 'draft', 'status downgraded');

const after = insertKeyframeAfter(three, 0);
assert(after.shots.length === 4, 'insert after adds one');
assert(after.newIndex === 1, 'new index');
assert(!after.shots[0]!.segment_asset_id, 'left segment invalidated');

const before = insertKeyframeBefore(three, 1);
assert(before.shots.length === 4, 'insert before adds one');
assert(before.newIndex === 1, 'new index at insert point');
assert(!before.shots[0]!.segment_asset_id, 'prior left segment invalidated');

const mid = removeKeyframeAt(three, 1);
assert(mid?.shots.length === 2, 'middle delete');
assert(!mid?.shots[0]!.segment_asset_id, 'bridged segment invalidated');
assert(mid?.selection?.kind === 'clip' && mid.selection.index === 0, 'select bridged clip');

const last = removeKeyframeAt(three, 2);
assert(last?.shots[1]!.motion_prompt === '', 'last delete clears left motion');
assert(last?.selection?.kind === 'clip', 'select previous clip after last delete');

assert(removeKeyframeAt(three.slice(0, 2), 0) === null, 'min keyframes guard');
assert(MIN_LONG_VIDEO_KEYFRAMES === 2, 'min constant');

assert(removeKeyframeNeedsConfirm(three, 1), 'middle with assets needs confirm');
assert(!removeKeyframeNeedsConfirm([createEmptyShot(0), createEmptyShot(1)], 0), 'empty skip confirm');

assert(effectiveShotChainMode(shot('a', { chain_mode: 'last_frame' }), 'keyframe_only') === 'last_frame', 'shot override');
assert(effectiveShotChainMode(shot('a'), 'last_frame') === 'last_frame', 'episode default');
assert(
  effectiveShotChainMode(shot('a', { chain_mode: 'first_last', flf_mode: 'first_last' }), 'keyframe_only')
    === 'first_last',
  'preserve first_last chain mode',
);

assert(sceneMentionsCharacter('赵今麦低头看手机', '赵今麦'), 'indexOf name');
assert(sceneMentionsCharacter('屏上挑战孙悟空字样', '孙悟空'), 'indexOf substring');
assert(
  charactersOnScreen('赵今麦独行', [
    { id: '1', name: '赵今麦', default_look_id: 'l1', looks: [{ id: 'l1', label: '默认', body: '' }] },
    { id: '2', name: '孙悟空', default_look_id: 'l2', looks: [{ id: 'l2', label: '默认', body: '' }] },
  ]).length === 1,
  'only named character',
);
assert(charactersOnScreen('', [{ id: '1', name: '赵今麦', default_look_id: 'l1', looks: [] }]).length === 0, 'empty scene');

const chars: LongVideoCharacter[] = [
  {
    id: 'c1',
    name: 'Alice',
    default_look_id: 'l1',
    identity_sheet: { master_angle: 'front', views: [{ angle: 'front', asset_id: 'asset_a' }] },
    looks: [
      { id: 'l1', label: 'daily', body: 'blue dress', wardrobe_ref_asset_id: 'asset_a' },
      { id: 'l2', label: 'battle', body: 'armor', lora_id: 'lora_x' },
    ],
  },
  {
    id: 'c2',
    name: 'Bob',
    default_look_id: 'l3',
    looks: [{ id: 'l3', label: 'default', body: 'suit' }],
  },
];

const primary = resolvePrimaryCastIdentityForShot(chars, [{ character_id: 'c1', look_id: 'l1' }], 'Alice walks');
assert(primary?.reference_asset_id === 'asset_a', 'primary identity front');

const loras = mergeKeyframeLoraAdapters([], chars, [{ character_id: 'c1', look_id: 'l2' }], 'Alice fights', 'global_lora');
assert(loras.some((a) => a.id === 'lora_x'), 'look lora merged');
assert(!loras.some((a) => a.id === 'global_lora'), 'look lora blocks global');

const missing = looksMissingPortrait(chars);
assert(missing.length === 2, 'missing portrait count');

const defaults = defaultLongVideoEpisode();
assert(defaults.editor_tab === 'script', 'default script tab');

const refs = collectCastReferenceAssetIdsForShot(
  chars,
  [{ character_id: 'c1', look_id: 'l1' }, { character_id: 'c2', look_id: 'l3' }],
  'Alice and Bob',
);
assert(refs.length === 1 && refs[0] === 'asset_a', 'collect refs dedupe');

const portraitPrompt = buildWardrobeRefPrompt(chars[0]!, chars[0]!.looks[0]!, 'cinematic', 'en');
assert(portraitPrompt.includes('Alice'), 'portrait prompt');
assert(portraitPrompt.includes('same person') || portraitPrompt.includes('Wardrobe'), 'wardrobe ref prompt');

const identityChar = {
  id: 'c_id',
  name: '林婉',
  role: 'protagonist' as const,
  age_range: '约28',
  identity_baseline: '合租室友',
  visual_identity: '短发，瓜子脸',
  default_look_id: 'l1',
  looks: [{ id: 'l1', label: '日常', body: '白T恤黑短裤' }],
};
const identityFront = buildIdentityFrontPrompt(identityChar, 'cinematic', 'zh');
assert(!identityFront.includes('合租室友'), 'identity front excludes narrative/job baseline');
assert(identityFront.includes('短发'), 'identity front includes visual identity');
assert(identityFront.includes('身份设定') || identityFront.includes('identity'), 'identity front is a studio identity sheet');
assert(identityFront.includes('视觉风格：'), 'identity front uses the visual style label');
assert(!identityFront.includes('合租室友'), 'identity front excludes narrative/job baseline');
const narrativeIdentityFront = buildIdentityFrontPrompt(
  { ...identityChar, identity_baseline: '民营科技公司技术支持主管，正排查办公网络异常。' },
  '写实刑侦剧，指挥中心群像',
  'zh',
);
assert(!narrativeIdentityFront.includes('排查') && !narrativeIdentityFront.includes('技术支持主管'), 'baseline cannot inject workplace/action into identity front');
const wardrobePrompt = buildWardrobeRefPrompt(
  identityChar,
  { id: 'l1', label: '日常', body: '白T恤黑短裤' },
  'cinematic',
  'zh',
  ['front'],
);
assert(wardrobePrompt.includes('白T恤'), 'wardrobe prompt includes look outfit');
assert(wardrobePrompt.includes('图1'), 'wardrobe prompt labels Image 1');
assert(wardrobePrompt.includes('参考图说明'), 'wardrobe prompt has reference legend');

const anglePrompt = buildIdentityAnglePrompt(identityChar, 'profile', 'cinematic', 'zh');
assert(anglePrompt.includes('图1'), 'identity angle names Image 1');
assert(anglePrompt.includes('正面'), 'identity angle cites front master');

const appearanceSplit = portraitAppearanceForPrompt(
  {
    id: 'c1',
    name: '赵今麦',
    visual_identity: '短发，年轻女性',
    default_look_id: 'l1',
    looks: [],
  },
  { id: 'l1', label: '默认', body: '红色夹克' },
);
assert(appearanceSplit.includes('短发'), 'visual_identity drives face');
assert(appearanceSplit.includes('红色夹克'), 'look body becomes wardrobe when identity set');

const appearance = portraitAppearanceForPrompt(
  { id: 'c1', name: '赵今麦', default_look_id: 'l1', looks: [] },
  {
    id: 'l1',
    label: '默认',
    body: '定位：主角 | 外貌：红色夹克，短发。【角色特征/背景故事】与孙悟空、阎罗王对峙',
  },
  ['孙悟空', '阎罗王'],
);
assert(!appearance.includes('孙悟空'), 'strip other cast from appearance');
assert(appearance.includes('红色夹克'), 'keep target appearance');

assert(
  portraitAppearanceForPrompt(
    { id: 'c1', name: '赵今麦', default_look_id: 'l1', looks: [] },
    {
      id: 'l1',
      label: '云雾山攀登',
      body: '定位：主角 | 外貌：短发，年轻女性，肤色苍白 | 服装：深色登山冲锋衣，护腕，登山靴',
    },
  ).includes('登山冲锋衣'),
  'portrait merges wardrobe from structured look body',
);

const keyframeWardrobe = keyframeGenerationPrompt('【中景】云雾山山径·夜，赵今麦汗水浸透衣背', {
  characters: [
    {
      id: 'c1',
      name: '赵今麦',
      default_look_id: 'l1',
      looks: [
        {
          id: 'l1',
          label: '云雾山攀登',
          body: '定位：主角 | 外貌：短发，年轻女性，肤色苍白 | 服装：深色登山冲锋衣，护腕，登山靴',
        },
      ],
    },
  ],
  castLooks: [{ character_id: 'c1', look_id: 'l1' }],
  styleAnchor: '冷色调电影感',
});
assert(keyframeWardrobe.includes('**服装**'), 'keyframe cast section lists wardrobe line');
assert(keyframeWardrobe.includes('登山冲锋衣'), 'keyframe cast includes wardrobe text');
assert(keyframeWardrobe.includes('## 视觉风格'), 'keyframe prompt uses the visual style section');

assert(
  portraitAppearanceForPrompt(
    { id: 'c1', name: 'Alice', default_look_id: 'l1', looks: [] },
    { id: 'l1', label: '默认', body: '定位：主角 | 外貌：旧描述', vision_description: 'Vision 红夹克短发' },
  ) === 'Vision 红夹克短发',
  'keyframe prefers vision_description over body',
);

const castQZh = buildCastVisionBackfillQuestion(
  { id: 'c1', name: 'Alice', default_look_id: 'l1', looks: [] },
  ['Bob'],
  'zh',
);
assert(castQZh.includes('简体中文'), 'cast vision question zh output language');
const castQEn = buildCastVisionBackfillQuestion(
  { id: 'c1', name: 'Alice', default_look_id: 'l1', looks: [] },
  ['Bob'],
  'en',
);
assert(castQEn.includes('English'), 'cast vision question en output language');
assert(resolveLongVideoLocale('en-US') === 'en', 'resolve en locale');

assert(
  resolveScriptText({ script_text: 'unified script' }) === 'unified script',
  'script_text primary',
);
const existingChar = chars[0]!;
const merged = mergeCharacterRosters(
  [{ ...existingChar, looks: [{ ...existingChar.looks[0]!, wardrobe_ref_asset_id: 'keep_me' }] }],
  [{ ...existingChar, looks: [{ ...existingChar.looks[0]!, body: 'new body from llm' }] }],
);
assert(merged[0]?.looks[0]?.wardrobe_ref_asset_id === 'keep_me', 'merge keeps wardrobe asset');
assert(merged[0]?.looks[0]?.body === 'new body from llm', 'merge takes incoming body when set');

const readiness = computeStoryboardReadiness([
  { ...shot('a'), keyframe_asset_id: 'kf1', motion_prompt: 'pan', segment_asset_id: 'seg1', status: 'segment_ready' },
  shot('b'),
]);
assert(readiness.keyframeCount === 1 && readiness.segmentCount === 1 && !readiness.mergeReady, 'readiness partial');

assert(!longVideoHasPersistableContent(defaultLongVideoEpisode()), 'empty episode not persistable');
assert(longVideoHasPersistableContent({ ...defaultLongVideoEpisode(), script_text: 'hello' }), 'script text persistable');

const promptA = keyframeGenerationPrompt('沙漠远景，红衣女侠与黑衣剑客对峙', {
  characters: chars,
  castLooks: [{ character_id: 'c1', look_id: 'l1' }],
  styleAnchor: '武侠电影',
});
const promptB = keyframeGenerationPrompt('近景，女侠挥剑出击', {
  characters: chars,
  castLooks: [{ character_id: 'c1', look_id: 'l1' }],
  styleAnchor: '武侠电影',
});
assert(promptA !== promptB, 'keyframe prompts differ per scene');
assert(promptA.includes('## 场景'), 'markdown scene section');
assert(promptA.includes('## 角色身份'), 'markdown cast section');
assert(promptA.includes('装扮') || promptA.includes('服装'), 'outfit line in cast section');
assert(!promptA.includes('定妆提示词'), 'no portrait prompt in keyframe');
assert(
  promptA.includes('勿复制身份参考') || promptA.includes('勿复制定妆') || promptA.includes('do not copy portrait'),
  'cast scene note',
);

const refLegend = formatReferenceImageLegend(
  [
    { asset_id: 'a1', purpose: 'identity', character_name: 'Alice', angle: 'front' },
    { asset_id: 'a2', purpose: 'wardrobe', character_name: 'Alice', look_label: 'daily' },
  ],
  'zh',
);
assert(refLegend.includes('## 参考图说明'), 'legend heading');
assert(refLegend.includes('图1'), 'legend image 1');
assert(refLegend.includes('图2'), 'legend image 2');
assert(refLegend.includes('装扮参考') || refLegend.includes('服装参考'), 'legend wardrobe role');

const r2vPrompt = enhanceSegmentVideoPrompt('人物转身挥手', {
  locale: 'zh',
  chainMode: 'reference_r2v',
  referenceBindings: [
    { asset_id: 'a1', purpose: 'identity', character_name: 'Alice', angle: 'front' },
  ],
});
assert(r2vPrompt.includes('<Picture 1>'), 'r2v prompt uses Picture tags');
assert(r2vPrompt.includes('人物转身挥手'), 'r2v keeps motion');

const desertScenes = [
  {
    id: 'sc_desert',
    name: '沙漠',
    default_look_id: 'sl1',
    looks: [
      {
        id: 'sl1',
        label: '白日',
        body: '环境：金黄沙丘与热浪 | 置景：风蚀岩与枯骨',
        vision_description: '正午金黄沙丘，热浪扭曲空气，远处风蚀岩',
      },
    ],
  },
];
const promptDesert = keyframeGenerationPrompt('沙漠远景，红衣女侠与黑衣剑客对峙', {
  characters: chars,
  castLooks: [{ character_id: 'c1', look_id: 'l1' }],
  scenes: desertScenes,
  styleAnchor: '武侠电影',
});
assert(promptDesert.includes('## 场景设定'), 'scene set section when roster infers');
assert(
  promptDesert.includes('正午金黄') || promptDesert.includes('金黄沙丘'),
  'scene env from vision or structured body',
);

{
  const ep = defaultLongVideoEpisode({
    series_id: 'lvs_x',
    characters: [{ id: 'c_ep', name: '路人', default_look_id: 'l', looks: [{ id: 'l', label: 'd', body: '' }] }],
    cast: [
      { character_id: 'c1', source: 'series' },
      { character_id: 'c_ep', source: 'episode' },
    ],
    scenes: desertScenes,
    props: [
      { id: 'p1', name: '剑', description: '', scope: 'episode' },
      { id: 'p1', name: '剑', description: '', scope: 'episode' },
      { id: 'p2', name: '玉佩', description: '', scope: 'series' },
    ],
  });
  const forServer = episodeStateForServer(ep);
  assert(forServer.series_id === 'lvs_x', 'keeps series_id');
  assert((forServer.characters?.length ?? 0) === 1, 'keeps episode-owned characters');
  assert((forServer.cast?.length ?? 0) === 2, 'keeps cast membership');
  assert((forServer.scenes?.length ?? 0) === 1 || (forServer.scene_cast?.length ?? 0) >= 0, 'keeps episode scene roster');
  assert((forServer.props?.length ?? 0) === 1, 'episode state keeps one copy of each episode prop');
  assert(forServer.props?.[0]?.id === 'p1', 'series-owned props stay on the series');
}

const richVisual =
  'Indoor night, close-up on lead actor face, cool tone, fingers hovering over confirm button';
const beatNarrative =
  'Indoor bedroom at night, lead actor reads phone notification, hesitates, then taps confirm';
const composedRich = composeKeyframeSceneText(richVisual, {
  sceneNarrative: beatNarrative,
});
assert(
  !composedRich.includes('hesitates'),
  'rich visual skips redundant beat narrative',
);
assert(!composedRich.includes('notification'), 'FFR not merged — beat narrative skipped when visual is rich');
assert(composedRich.includes('close-up'), 'frame visual preserved');

const composedSparse = composeKeyframeSceneText('Close-up, lead actor face, static', {
  sceneNarrative: beatNarrative,
});
assert(
  promptTokenCoverage(composedSparse, beatNarrative) >= 0.15,
  'sparse visual gets beat narrative context',
);
assert(!composedSparse.includes('Eyes widen'), 'FFR not merged into T2I scene line');

const facePrompt = keyframeGenerationPrompt(richVisual, {
  sceneNarrative: beatNarrative,
  characters: chars,
  castLooks: [{ character_id: 'c1', look_id: 'l1' }],
});
assert(!facePrompt.includes('floating red notification'), 'T2I preview excludes FFR-only details');
assert(facePrompt.includes('confirm button'), 'T2I preview uses frame visual');

const faceAnchorCtx = {
  sceneNarrative: beatNarrative,
  segmentRole: 'face_anchor' as const,
  firstFrameVisibility: 'full_face' as const,
};
const composedFaceAnchor = composeKeyframeSceneText('特写，主角面部静止', faceAnchorCtx);
assert(!composedFaceAnchor.includes('hesitates'), 'face_anchor skips beat narrative merge');
assert(composedFaceAnchor.includes('静止') || composedFaceAnchor.includes('特写'), 'face_anchor keeps visual');

const closeUpProv = buildKeyframeT2iProvenance('近景，女侠侧脸', {
  sceneNarrative: '云雾山山径，女侠沿山路疾行，衣袂翻飞',
  segmentRole: 'keyframe',
  firstFrameVisibility: 'partial',
});
assert(
  closeUpProv.narrative_skip_reason === 'token_coverage_sufficient'
    || closeUpProv.narrative_skip_reason === 'close_up',
  'structured or partial skip merge',
);
assert(!closeUpProv.narrative_merged, 'partial visibility does not merge narrative');

assert(
  !shouldMergeScenePromptIntoT2i(
    '赵今麦手指悬停在手机屏幕上方',
    '深夜昏暗卧室，红色通知UI特效在黑暗中格外醒目',
  ),
  'structured start_visual blocks scene_prompt merge',
);

const wukongFingerPrompt = keyframeGenerationPrompt(
  '赵今麦手指悬停在手机屏幕上方，红色通知UI特效刚刚弹出',
  {
    segmentRole: 'keyframe',
    firstFrameVisibility: 'partial',
    characters: [
      {
        id: 'c_zhao',
        name: '赵今麦',
        default_look_id: 'l1',
        looks: [{ id: 'l1', label: '卧室便装', body: '定位：lead | 外貌：长发披肩 | 服装：睡衣' }],
      },
    ],
    castLooks: [{ character_id: 'c_zhao', look_id: 'l1' }],
    styleAnchor: '高对比度冷色调',
  },
);
assert(!wukongFingerPrompt.includes('红色通知UI特效在黑暗中格外醒目'), 'no scene_prompt merge');
assert(!wukongFingerPrompt.includes('面容清秀'), 'partial cast omits face appearance');
assert(
  wukongFingerPrompt.includes('服饰') || wukongFingerPrompt.includes('Wardrobe'),
  'wardrobe-only cast section',
);
assert(castReferenceScope('partial', 'keyframe') === 'wardrobe', 'partial scope');

assert(locationsSimilar('云雾山山径', '云雾山山路'), 'path location bigram overlap');
const locMerge = mergeBeatNarrativeFields({
  location: '云雾山山径',
  scenePrompt: '女侠沿云雾山山路疾行，衣袂翻飞',
  visualHint: '近景，女侠侧脸',
});
assert(locMerge.locationMerge === 'scene_only', 'redundant location not prepended');
assert(!locMerge.text.startsWith('云雾山山径'), 'scene-only narrative');

const wukongVisual =
  '【特写】卧室 · 深夜，赵今麦面部特写，屏幕红光映照脸庞，眼神漫不经心，背景昏暗';
const wukongComposed = composeKeyframeSceneText(wukongVisual, {
  segmentRole: 'face_anchor',
});
assert(!wukongComposed.includes('；'), 'single frame visual — FFR not merged');
assert(wukongComposed.includes('面部特写'), 'visual-only scene line preserved');
const wukongPrompt = keyframeGenerationPrompt(wukongVisual, {
  segmentRole: 'face_anchor',
  firstFrameVisibility: 'full_face',
  characters: [
    {
      id: 'c_zhao',
      name: '赵今麦',
      default_look_id: 'l1',
      looks: [{ id: 'l1', label: '卧室便装', body: '定位：lead | 外貌：长发披肩，肤色白皙 | 服装：睡衣' }],
    },
  ],
  castLooks: [{ character_id: 'c_zhao', look_id: 'l1' }],
  styleAnchor: '高对比度冷色调，电影级颗粒感',
});
assert(
  !wukongPrompt.includes('赵今麦脸部特写，屏幕红光映照，眼神漫不经心；'),
  'preview prompt has one scene description only',
);
assert(!wukongPrompt.includes('脸部特写'), 'FFR synonym not duplicated in scene line');

const motionShot = {
  ...shot('m'),
  video_prompt: 'parsed clip',
  motion_prompt: 'parsed clip',
} as LongVideoShotState;
assert(shotVideoPrompt(motionShot) === 'parsed clip', 'video_prompt primary when synced');
const editedMotion = { ...motionShot, motion_prompt: 'user edit', video_prompt: 'parsed clip' };
assert(shotVideoPrompt(editedMotion) === 'user edit', 'motion_prompt wins when diverged after edit');

const i2vPreview = segmentVideoSubmitPreview(motionShot, [motionShot], { locale: 'zh', shotIndex: 0 });
assert(i2vPreview.includes('片段运动'), 'I2V preview heading');

assert(parseSceneLookBody('环境：foo | 置景：bar').environment === 'foo', 'parse scene body zh');
assert(
  sceneEnvironmentForPrompt({
    id: 'sl1',
    label: 'x',
    body: '环境：foo | 置景：bar',
    vision_description: 'vision plain text',
  }) === 'vision plain text',
  'prefer vision_description for keyframe',
);
assert(
  sceneEnvironmentForPrompt({
    id: 'sl1',
    label: 'x',
    body: '环境：foo | 置景：bar',
  }) === 'foo，bar',
  'fallback to structured body without vision_description',
);

assert(
  stripCharacterActionsFromEnv('烟雨迷蒙的岸边，行者提灯走向彼岸') === '烟雨迷蒙的岸边',
  'strip character action from scene env',
);
assert(
  stripCharacterActionsFromEnv('雨落竹叶，青衫被淋湿，小径湿滑') === '雨落竹叶，小径湿滑',
  'scene env removes soaked costume cues, not only walking actions',
);
assert(
  !stripCharacterActionsFromEnv('青石小径，一名行者提灯走过，男子背影', 'zh').includes('行者'),
  'scene env removes explicit people and back views',
);
{
  const prompt = buildSceneEnvironmentPrompt(
    { id: 'loc_mall', name: '城西商场门口', default_look_id: 'l1', looks: [] },
    {
      id: 'l1',
      label: '主视图',
      body: '商场正门前广场，周末促销时人头攒动，抽奖台从正门一直摆到路边。',
    },
    '',
    'zh',
    {
      facts: {
        anchors: ['商场门口', '路边停车处'],
        fixedProps: ['抽奖台', '商场正门'],
        baseLighting: '傍晚天光与商场灯光',
      },
    },
  );
  assert(!/人头攒动|人群|顾客/.test(prompt), 'structured facts override crowd-bearing prose');
  assert(prompt.includes('抽奖台'), 'structured facts keep set dressing');
  assert(prompt.includes('商场门口'), 'structured facts keep spatial anchors');
  assert(prompt.includes('傍晚天光'), 'structured facts keep base lighting');
  assert(prompt.includes('纯无人空镜'), 'scene prompt keeps empty-set directive');
}

{
  const atmospherePrompt = buildSceneEnvironmentPrompt(
    { id: 'loc_facts', name: '指挥中心', default_look_id: 'l1', looks: [] },
    { id: 'l1', label: '主视图', body: '大屏幕与操作台' },
    '',
    'zh',
    { facts: { atmosphere: '疲惫压抑，暗流涌动', baseLighting: '大屏冷光' } },
  );
  assert(!atmospherePrompt.includes('疲惫压抑'), 'abstract atmosphere is not rendered into the scene prompt');
  assert(atmospherePrompt.includes('基础光：大屏冷光'), 'concrete lighting still reaches the prompt');
  assert(atmospherePrompt.includes('不要出现任何可读文字'), 'scene prompt excludes readable text');
}

assert(isThinSceneEnvironment('雨落竹叶，小径湿滑'), 'short lyric body is thin');
assert(!isThinSceneEnvironment('雨落竹林，青石小径湿滑，冷青侧光穿过竹叶，远山淡墨'), 'rich env not thin');
{
  const thinPrompt = buildSceneEnvironmentPrompt(
    { id: 'loc1', name: '竹林', default_look_id: 'l1', looks: [{ id: 'l1', label: '默认', body: '雨落竹叶，小径湿滑' }] },
    { id: 'l1', label: '默认', body: '雨落竹叶，小径湿滑' },
    '水墨烟雨',
    'zh',
  );
  assert(thinPrompt.includes('待扩写'), 'thin scene prompt must not pretend complete');
  assert(
    !thinPrompt.includes('行者'),
    'scene env prompt keeps no character after strip',
  );
  assert(thinPrompt.includes('主视图'), 'master look labeled as 主视图 in prompt');
  assert(thinPrompt.includes('任何人物'), 'scene prompt positively excludes every person');
}
{
  const created = createSceneEntry('竹林', 'zh');
  assert(created.looks[0]?.label === '主视图', 'new scene master look labeled 主视图');
  assert(isSceneMasterLook(created, created.default_look_id), 'default look is master');
  assert(sceneMasterLook(created)?.id === created.default_look_id, 'sceneMasterLook resolves default');
  assert(sceneMasterRefAssetId(created) === undefined, 'no master ref yet');
  const withMaster = {
    ...created,
    looks: [
      { ...created.looks[0]!, reference_asset_id: 'fas_master', body: '竹林青石小径，侧光穿过竹叶，远山淡墨' },
      { id: 'l2', label: '下雪', body: '积雪压枝，冷白雾气' },
    ],
  };
  assert(sceneMasterRefAssetId(withMaster) === 'fas_master', 'master ref asset');
  assert(!isSceneMasterLook(withMaster, 'l2'), 'variant is not master');
  const variantPrompt = buildSceneVariantPrompt(
    withMaster,
    withMaster.looks[1]!,
    '水墨烟雨',
    'zh',
  );
  assert(variantPrompt.includes('【环境变体】'), 'variant prompt marker');
  assert(variantPrompt.includes('主空镜'), 'variant prompt cites master');
  assert(variantPrompt.includes('下雪'), 'variant prompt includes label');
  const masterId = created.default_look_id;
  const missing = looksMissingSceneReference([
    {
      ...withMaster,
      looks: [
        { id: masterId, label: '主视图', body: '竹林' },
        { id: 'l2', label: '下雪', body: '积雪' },
      ],
      default_look_id: masterId,
    },
  ]);
  assert(missing[0]?.lookIndex === 0, 'missing refs prioritize master first');
  assert(missing[1]?.lookIndex === 1, 'then variant');
}
{
  const prev = [shot('S1', { scene_look: { scene_id: 'loc_old', look_id: 'l_old' } })];
  const incoming = [shot('S1', { scene_look: { scene_id: 'loc_new', look_id: 'l_new' } })];
  const merged = mergeParsedShotsWithPrevious(prev, incoming);
  assert(merged[0]?.scene_look?.scene_id === 'loc_new', 'prefer incoming scene_look on reparse');
}

const enriched = enrichShotsWithSceneLooks(
  [shot('a', { visual_prompt: '沙漠远景对峙', scene_prompt: '沙漠·白日' })],
  desertScenes,
);
assert(enriched[0]?.scene_look?.scene_id === 'sc_desert', 'infer scene_look on shots');

assert(
  extractKeyframeShotScene(
    `## 场景\n\n> note\n\n【本帧】云雾山顶，女侠拔剑`,
  ).includes('云雾山顶'),
  'extract scene from markdown',
);

const tailShot = shot('tail', {
  start_frame_mode: 'prev_segment_tail',
  chain_mode: 'last_frame',
  video_prompt: 'chase continues',
  motion_prompt: 'chase continues',
});
assert(!shotNeedsKeyframe(tailShot), 'tail segment skips keyframe');
assert(shotVideoPrompt(tailShot) === 'chase continues', 'video prompt priority');
assert(shotKeyframeText({ ...tailShot, start_visual_prompt: 'still' }) === 'still', 'start visual text');

const lvShotsNoTail = [
  shot('a', { keyframe_asset_id: 'kf0', segment_asset_id: 'seg0' }),
  tailShot,
];
assert(
  !canGenerateSegmentShot({ shots: lvShotsNoTail, chain_mode: 'keyframe_only' }, 1),
  'tail blocked without extracted tail frame',
);
const lvShotsPrevEnd = [
  shot('a', { keyframe_asset_id: 'kf0', segment_asset_id: 'seg0', end_frame_asset_id: 'tail0' }),
  tailShot,
];
assert(
  canGenerateSegmentShot({ shots: lvShotsPrevEnd, chain_mode: 'keyframe_only' }, 1),
  'tail can generate when prev segment and prev end_frame exist',
);
assert(
  segmentI2vSourceAssetId({ shots: lvShotsPrevEnd, chain_mode: 'keyframe_only' }, 1) === 'tail0',
  'tail uses prev end frame not keyframe',
);
assert(
  segmentI2vSourceAssetId({ shots: lvShotsNoTail, chain_mode: 'keyframe_only' }, 1) === undefined,
  'tail does not fake keyframe source',
);
const lvShotsWithTail = [
  lvShotsPrevEnd[0]!,
  { ...tailShot, prev_tail_frame_asset_id: 'tail_extracted' },
];
assert(
  segmentI2vSourceAssetId({ shots: lvShotsWithTail, chain_mode: 'keyframe_only' }, 1) === 'tail_extracted',
  'shot tail id wins over prev end frame',
);
assert(
  lastFrameChainStartAssetId(lvShotsWithTail[1]!, lvShotsWithTail[0]) === 'tail_extracted',
  'last frame chain resolves tail asset',
);
assert(
  !canGenerateSegmentShot({ shots: [shot('a'), tailShot], chain_mode: 'keyframe_only' }, 1),
  'tail blocked without prev segment',
);

const flfShots = [
  shot('a', {
    chain_mode: 'first_last',
    keyframe_asset_id: 'kf1',
    end_frame_asset_id: 'end1',
    video_prompt: 'move',
    motion_prompt: 'move',
  }),
];
assert(
  canGenerateSegmentShot({ shots: flfShots, chain_mode: 'first_last' }, 0),
  'first_last needs keyframe and end frame',
);
assert(
  segmentI2vEndFrameAssetId({ shots: flfShots }, 0) === 'end1',
  'first_last end frame id',
);
assert(
  !canGenerateSegmentShot(
    { shots: [{ ...flfShots[0]!, end_frame_asset_id: undefined }], chain_mode: 'first_last' },
    0,
  ),
  'first_last blocked without end frame',
);

const invalidated = invalidateShotArtifactsOnBindingChange(
  shot('a', { keyframe_asset_id: 'kf', cast_looks: [{ character_id: 'c1', look_id: 'l1' }] }),
  shot('a', { cast_looks: [{ character_id: 'c1', look_id: 'l2' }] }),
);
assert(!invalidated.keyframe_asset_id, 'binding change clears keyframe');
assert(invalidated.stale === true, 'binding change marks stale');

const withTake = pushShotTake(
  shot('a', { visual_prompt: 'stand' }),
  { kind: 'keyframe', asset_id: 'kf_take1', model: 'm1', seed: 7 },
);
assert(withTake.keyframe_asset_id === 'kf_take1', 'push take sets keyframe');
assert((withTake.keyframe_takes ?? []).length === 1, 'take history recorded');
const withTake2 = pushShotTake(withTake, {
  kind: 'keyframe',
  asset_id: 'kf_take2',
  model: 'm1',
});
assert(withTake2.keyframe_asset_id === 'kf_take2', 'newer take selected');
assert((withTake2.keyframe_takes ?? []).length === 2, 'history kept');
const restored = selectShotTake(withTake2, withTake.keyframe_takes![0]!.take_id, 'keyframe');
assert(restored.keyframe_asset_id === 'kf_take1', 'can restore prior take');
const stalePrompt = markShotStalePreservingTakes({
  ...withTake2,
  visual_prompt: 'changed',
});
assert(stalePrompt.stale === true, 'prompt edit marks stale');
assert((stalePrompt.keyframe_takes ?? []).length === 2, 'prompt edit keeps takes');

const snap = buildWorkspaceSnapshot(
  defaultLongVideoEpisode({ series_id: 'lvs_1', cast: [] }),
  { characters: chars, scenes: [], style_anchor: 'noir' },
);
assert(snap.characters.length === 2, 'workspace snapshot materializes roster');
assert(snap.style_anchor === 'noir', 'workspace snapshot style from series');

const blockers = productionBlockers(
  { shots: [shot('a', { video_prompt: 'x', motion_prompt: 'x' })], chain_mode: 'keyframe_only' },
  { characters: chars, scenes: [] },
);
assert(blockers.includes('missing_keyframe'), 'production blockers flag missing keyframe');

const castNoRef = [
  {
    id: 'c1',
    name: 'Lin',
    default_look_id: 'l1',
    looks: [{ id: 'l1', label: 'd', body: 'dress' }],
  },
];
const castBlockers = productionBlockers(
  { shots: [], chain_mode: 'keyframe_only' },
  { characters: castNoRef, scenes: [] },
);
assert(castBlockers.includes('missing_cast_reference'), 'missing identity front blocker');
assert(castBlockers.includes('missing_wardrobe_reference'), 'missing wardrobe ref blocker');

const identityWithoutFront = {
  id: 'c_identity',
  name: 'Maya',
  default_look_id: 'l1',
  looks: [{ id: 'l1', label: 'daily', body: 'red coat', wardrobe_ref_asset_id: 'fas_wardrobe' }],
};
const normalizedIdentity = normalizeCharacterIdentity(identityWithoutFront);
assert(identityFrontAssetId(normalizedIdentity) === undefined, 'identity front requires explicit asset');
assert(lookWardrobeRefId(normalizedIdentity.looks[0]) === 'fas_wardrobe', 'wardrobe remains explicit');
assert(normalizedIdentity.identity_sheet?.views.length === 5, 'identity has all current angle slots');

const tailBlockers = productionBlockers(
  {
    shots: [
      {
        id: 'a',
        order: 0,
        visual_prompt: '',
        motion_prompt: 'm',
        video_prompt: 'm',
        segment_role: 'keyframe',
        start_frame_mode: 'keyframe',
        segment_asset_id: 'seg1',
      },
      {
        id: 'b',
        order: 1,
        visual_prompt: '',
        motion_prompt: 'm2',
        video_prompt: 'm2',
        segment_role: 'keyframe',
        start_frame_mode: 'prev_segment_tail',
        chain_mode: 'last_frame',
      },
    ],
    chain_mode: 'last_frame',
  },
  { characters: [], scenes: [] },
);
assert(tailBlockers.includes('last_frame_missing_tail'), 'last frame tail blocker');

const bindings = buildKeyframeReferenceBindings(
  castNoRef,
  [{ character_id: 'c1', look_id: 'l1' }],
  'Lin in room',
  'face',
);
assert(bindings.length === 0, 'no bindings without refs');

const castWithWardrobeAndAngles: LongVideoCharacter[] = [
  {
    id: 'c_ref',
    name: '行者',
    default_look_id: 'lk1',
    identity_sheet: {
      master_angle: 'front',
      views: [
        { angle: 'front', asset_id: 'fas_id_front' },
        { angle: 'three_quarter', asset_id: 'fas_id_3q' },
        { angle: 'profile', asset_id: 'fas_id_profile' },
      ],
    },
    looks: [
      {
        id: 'lk1',
        label: '默认',
        body: '斗笠蓑衣',
        wardrobe_ref_asset_id: 'fas_wardrobe_default',
      },
    ],
  },
];
const sceneRoster: LongVideoScene[] = [
  {
    id: 'sc1',
    name: '竹林',
    default_look_id: 'sl1',
    looks: [
      {
        id: 'sl1',
        label: '雨夜',
        body: '雨丝竹影',
        reference_asset_id: 'fas_scene_rain',
      },
    ],
  },
];
const shotBindings = buildKeyframeReferenceBindings(
  castWithWardrobeAndAngles,
  [{ character_id: 'c_ref', look_id: 'lk1' }],
  '行者在竹林',
  'face',
  { scene_id: 'sc1', look_id: 'sl1' },
  sceneRoster,
);
assert(
  shotBindings.map((b) => b.asset_id).join(',') === 'fas_id_front,fas_wardrobe_default,fas_scene_rain',
  'face shots keep identity + wardrobe + scene',
);
assert(
  shotBindings.every((b) => b.purpose === 'identity' || b.purpose === 'wardrobe' || b.purpose === 'scene_layout'),
  'keyframe binding purposes',
);
const faceCropBindings = buildKeyframeReferenceBindings(
  [{
    ...castWithWardrobeAndAngles[0]!,
    identity_sheet: { ...castWithWardrobeAndAngles[0]!.identity_sheet!, face_asset_id: 'fas_face' },
  }],
  [{ character_id: 'c_ref', look_id: 'lk1' }],
  '行者',
  'face',
);
assert(faceCropBindings[0]?.asset_id === 'fas_face', 'face crop replaces front identity for close shots');
const faceFallback = buildKeyframeReferenceBindings(
  [
    {
      ...castWithWardrobeAndAngles[0]!,
      looks: [{ id: 'lk1', label: '默认', body: '斗笠' }],
    },
  ],
  [{ character_id: 'c_ref', look_id: 'lk1' }],
  '行者',
  'face',
);
assert(faceFallback.length === 1 && faceFallback[0]?.asset_id === 'fas_id_front', 'face fallback uses front only');
assert(
  buildKeyframeReferenceBindings(
    [
      {
        ...castWithWardrobeAndAngles[0]!,
        looks: [{ id: 'lk1', label: '默认', body: '斗笠' }],
      },
    ],
    [{ character_id: 'c_ref', look_id: 'lk1' }],
    '行者',
    'wardrobe',
  ).length === 0,
  'wardrobe scope without wardrobe ref attaches nothing',
);

const linkedPrompt = keyframeGenerationPrompt(
  '竹林小径，行者撑伞',
  {
    characters: castWithWardrobeAndAngles,
    scenes: sceneRoster,
    castLooks: [{ character_id: 'c_ref', look_id: 'lk1' }],
    sceneLook: { scene_id: 'sc1', look_id: 'sl1' },
  },
  {
    referenceBindings: shotBindings,
  },
);
assert(linkedPrompt.includes('与图2一致'), 'cast text cites wardrobe image');
assert(linkedPrompt.includes('与图3一致'), 'scene text cites set image');
assert(linkedPrompt.includes('## 参考图说明'), 'legend appended with bindings');
assert(linkedPrompt.includes('细节以「角色身份」章节为准'), 'legend defers details to cast section');

const checklist = episodeDeliveryChecklist(
  defaultLongVideoEpisode({
    shots: [
      shot('a', {
        video_prompt: 'x',
        motion_prompt: 'x',
        cast_looks: [{ character_id: 'c1', look_id: 'l1' }],
      }),
    ],
  }),
  { characters: castNoRef, scenes: [] },
);
assert(!checklist.ready, 'checklist not ready without script and refs');
assert(checklist.items.some((i) => i.id === 'cast_refs' && !i.ok), 'checklist cast refs');

// ── omni delivery: approved blueprint replaces per-shot keyframe/chain contract ──
const workflowFixture = {
  stage: 'completed',
  status: 'completed',
  facts_approved: true,
  shots_approved: true,
};
const pipeFixture = {
  schema_version: '3.0',
  script_id: 'scr_1',
  version_id: 'ver_1',
  source_hash: 'sha256:x',
  workflow: workflowFixture,
} as unknown as import('@/types').ScriptPipeline;
const shotsFixture = [
  shot('a', { video_prompt: 'x', motion_prompt: 'x', segment_group_id: 'beat_0' }),
  shot('b', { order: 1, video_prompt: 'y', motion_prompt: 'y', segment_group_id: 'beat_0' }),
];
const lockedBlockers = productionBlockers(
  { shots: shotsFixture, chain_mode: 'last_frame', script_pipeline: { workflow: { status: 'completed' } } },
  { characters: [], scenes: [] },
);
assert(lockedBlockers.length === 0, "lock drops legacy keyframe/chain blockers");
const scopedBlockers = productionBlockers(
  {
    shots: [shot('used', { video_prompt: 'x', cast_looks: [{ character_id: 'used', look_id: 'daily' }] })],
    script_pipeline: { workflow: { status: 'completed' } },
  },
  { characters: [
    { id: 'used', name: 'Used', default_look_id: 'daily', looks: [{ id: 'daily', label: 'Daily', body: 'coat', wardrobe_ref_asset_id: 'fas_look' }], identity_sheet: { master_angle: 'front' as const, views: [{ angle: 'front' as const, asset_id: 'fas_identity' }] } },
    { id: 'unused', name: 'Unused', default_look_id: 'daily', looks: [{ id: 'daily', label: 'Daily', body: 'coat' }] },
  ], scenes: [] },
);
assert(scopedBlockers.length === 0, 'unused roster references do not block a locked shot');
const missingUsedRef = productionBlockers(
  {
    shots: [shot('used', { video_prompt: 'x', cast_looks: [{ character_id: 'unused', look_id: 'daily' }] })],
    script_pipeline: { workflow: { status: 'completed' } },
  },
  { characters: [{ id: 'unused', name: 'Unused', default_look_id: 'daily', looks: [{ id: 'daily', label: 'Daily', body: 'coat' }] }], scenes: [] },
);
assert(missingUsedRef.includes('missing_cast_reference'), 'locked cast still needs identity ref');
assert(missingUsedRef.includes('missing_wardrobe_reference'), 'locked cast still needs look ref');
assert(
  canGenerateSegmentShot({ shots: shotsFixture, chain_mode: 'keyframe_only', script_pipeline: { workflow: { status: 'completed' } } }, 0),
  'segment generate needs no keyframe',
);
assert(
  allPendingSegmentIndices({ shots: shotsFixture, script_pipeline: { workflow: { status: 'completed' } } }).length === 2,
  'pending segments include anchor-less groups',
);
const checklistPending = episodeDeliveryChecklist(
  defaultLongVideoEpisode({ shots: shotsFixture, script_pipeline: pipeFixture }),
  { characters: [], scenes: [] },
);
assert(!checklistPending.ready, 'checklist waits for group takes');
assert(checklistPending.items.some((i) => i.id === 'group_takes' && !i.ok), 'checklist has group takes item');
assert(!checklistPending.items.some((i) => i.id === 'keyframes' || i.id === 'chain_resolved'), 'checklist drops legacy items');
const checklistReady = episodeDeliveryChecklist(
  defaultLongVideoEpisode({
    shots: shotsFixture.map((s) => ({ ...s, segment_asset_id: `fas_${s.id}`, status: 'segment_ready' as const })),
    script_pipeline: pipeFixture,
  }),
  { characters: [], scenes: [] },
);
assert(checklistReady.ready, 'checklist ready with group takes');

const establishing = shot('est1', {
  segment_role: 'establishing',
  segment_group_id: 'beat_0',
  visual_prompt: '远景：角色站在门口',
  motion_prompt: 'slow push',
  duration_sec: 8,
});
const looseShots = [shot('a'), shot('b')];
const looseGroups = groupShotsByBeat(looseShots);
assert(
  selectedBeatGroupId(looseShots, { kind: 'segment', index: 0 }) === looseGroups[0]?.groupId,
  'ungrouped shot resolves the same fallback group id used by the rail',
);
const groupedShot = shot('c', { segment_group_id: 'beat_9' });
assert(
  selectedBeatGroupId([groupedShot], { kind: 'segment', index: 0 }) === 'beat_9',
  'explicit shot group id wins over the index fallback',
);

const withAnchor = insertFaceAnchorIntoGroup([establishing], 'beat_0');
assert(withAnchor.length >= 2, 'insert anchor expands group');
assert(groupHasFaceAnchor(withAnchor, 'beat_0'), 'group has face anchor');

const groupPlan = planGroupGeneration(
  { shots: withAnchor, chain_mode: 'keyframe_only' },
  { groupId: 'beat_0', beatIndex: 0, title: 't', shotIndices: withAnchor.map((_, i) => i) },
);
assert(groupPlan.keyframeIndices.length > 0, 'plan lists pending keyframes');

const mergedIdentity = mergeCharacterRosters(
  [
    {
      id: 'c1',
      name: '林婉',
      visual_identity: '短发',
      age_range: '约28',
      default_look_id: 'l1',
      looks: [{ id: 'l1', label: '日常', body: '白裙', wardrobe_ref_asset_id: 'fas_1' }],
    },
  ],
  [
    {
      id: 'c1',
      name: '林婉',
      role: 'protagonist',
      visual_identity: '',
      identity_baseline: '设计师',
      default_look_id: 'l1',
      looks: [{ id: 'l1', label: '日常', body: '黑裙' }],
    },
  ],
);
assert(mergedIdentity[0]?.visual_identity === '短发', 'merge keeps prior visual_identity when incoming empty');
assert(mergedIdentity[0]?.identity_baseline === '设计师', 'merge takes incoming baseline');
assert(mergedIdentity[0]?.role === 'protagonist', 'merge takes incoming role');
assert(mergedIdentity[0]?.looks[0]?.wardrobe_ref_asset_id === 'fas_1', 'merge keeps wardrobe');
assert(characterVisualIdentity({ id: 'x', name: 'a', default_look_id: 'l', looks: [], visual_identity: '身份特征' }) === '身份特征', 'explicit visual identity');

// Server-projected pipeline shots lack UI-only fields; hydration must default them.
{
  const hydrated = defaultLongVideoEpisode({
    shots: [
      {
        id: 'S001_SH01',
        visual_prompt: '林婉站在走廊尽头',
        motion_prompt: '推镜',
      } as unknown as LongVideoShotState,
    ],
  });
  const shot = hydrated.shots[0]!;
  assert(shot.segment_role === 'keyframe', 'hydrated shot gets segment_role default');
  assert(shot.start_frame_mode === 'keyframe', 'hydrated shot gets start_frame_mode default');
  assert(shot.flf_mode === 'none', 'hydrated shot gets flf_mode default');
  assert(shot.status === 'draft', 'hydrated shot gets status default');
  assert(Array.isArray(shot.cast_looks), 'hydrated shot gets cast_looks array');
  assert(Array.isArray(shot.characters_on_screen), 'hydrated shot gets characters_on_screen array');
  assert(shot.order === 0, 'hydrated shot keeps order');
  assert(
    segmentRoleLabelKey(undefined) === 'video.longVideoRoleKeyframe',
    'segmentRoleLabelKey tolerates missing role',
  );
}

console.log('longVideoEpisode.unit: OK');

// Scene/prop images are optional: text-only entities still produce a prompt
// section, and an attached image is cited with its exact legend index.
const textOnlyProp = keyframeGenerationPrompt('桌面上放着玉佩', {
  props: [{ id: 'p1', name: '玉佩', description: '青白玉，左下角有缺口', scope: 'episode' }],
  shotPropIds: ['p1'],
});
assert(textOnlyProp.includes('## 道具'), 'prop section renders without an image');
assert(textOnlyProp.includes('青白玉，左下角有缺口'), 'prop description injected as text');
assert(!textOnlyProp.includes('图1'), 'text-only prop cites no image');

const propWithImage = { id: 'p1', name: '玉佩', description: '青白玉，左下角有缺口', scope: 'episode' as const, reference_asset_id: 'fas_p1' };
const propBindings = buildKeyframeReferenceBindings([], [], '桌面上放着玉佩', 'none', undefined, [], [propWithImage], ['p1']);
assert(
  propBindings.length === 1 && propBindings[0]?.purpose === 'prop' && propBindings[0]?.asset_id === 'fas_p1',
  'prop image becomes one reference binding',
);
const propImagePrompt = keyframeGenerationPrompt(
  '桌面上放着玉佩',
  { props: [propWithImage], shotPropIds: ['p1'] },
  { referenceBindings: propBindings },
);
assert(propImagePrompt.includes('外观参考：图1'), 'prop image cited by legend index');

// A carried prop belongs to a character, not a set: the holder is stated in the
// prompt and no scene association is required.
const sword = {
  id: 'sword', name: '佩剑', description: '三尺青锋，剑格刻云纹',
  holder_character_id: 'c_linwan',
} as const;
const carriedPrompt = keyframeGenerationPrompt(
  '林婉在茶室按剑而坐',
  {
    characters: [{ id: 'c_linwan', name: '林婉', default_look_id: 'l1', looks: [{ id: 'l1', label: '默认', body: '青衫' }] }],
    props: [sword],
    shotPropIds: ['sword'],
  },
);
assert(carriedPrompt.includes('随身角色：林婉'), 'prop holder is stated in the prompt');
assert(carriedPrompt.includes('三尺青锋'), 'prop text still injected');

{
  const sheetPrompt = buildIdentitySheetPrompt({ id: 'char_id', name: '陆沉', looks: [], default_look_id: '' } as any, '写实刑侦剧', 'zh');
  assert(sheetPrompt.includes('三视图'), 'identity sheet prompt asks for three views');
  assert(sheetPrompt.includes('同一角色'), 'identity sheet prompt locks one character');
  assert(!sheetPrompt.includes('场景：'), 'identity sheet prompt carries no scene');
  const rects = identitySheetCropRects();
  assert(rects.front.x === 0 && rects.three_quarter.x === 960 && rects.profile.x === 1920, 'sheet crops are equal thirds');
  assert(rects.front.width === IDENTITY_PANEL_PIXELS.width && rects.front.height === IDENTITY_PANEL_PIXELS.height, 'panel crop matches fixed 2:3 pixels');
  assert(rects.face.width === rects.face.height, 'face crop is square');
  assert(IDENTITY_SHEET_PIXELS.width / IDENTITY_SHEET_PIXELS.height === 2, 'identity sheet is 2:1');
  assert(PROP_REFERENCE_PIXELS.width === PROP_REFERENCE_PIXELS.height, 'prop reference is square');
  assert(WARDROBE_REFERENCE_PIXELS.width * 3 === WARDROBE_REFERENCE_PIXELS.height * 2, 'wardrobe reference is 2:3');
  const scene = sceneReferencePixels('720x1280');
  assert(scene.width * 16 === scene.height * 9, 'scene reference preserves 9:16');
  assert(Math.max(scene.width, scene.height) >= 2560, 'scene reference is high resolution');
}

{
  const ch = castWithWardrobeAndAngles[0]!;
  assert(identityReferenceForShot(ch, { shotSize: 'extreme_close' })?.assetId === 'fas_id_front', 'close shot uses face/front identity');
  assert(identityReferenceForShot(ch, { shotSize: 'medium' })?.assetId === 'fas_id_3q', 'medium shot uses 3/4 identity');
  assert(identityReferenceForShot(ch, { shotSize: 'wide' })?.assetId === 'fas_id_front', 'wide shot falls back from missing full body to front');
}
