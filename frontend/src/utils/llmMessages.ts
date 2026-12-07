import { api, completionText } from '@/utils/api';
import {
  buildCastVisionBackfillQuestion,
  buildKeyframeConsistencyQuestion,
  buildSceneVisionBackfillQuestion,
} from '@/utils/longVideoEpisode';
import type { LongVideoCharacter, LongVideoScene, LongVideoSceneLook } from '@/types';

export type ChatContentPart =
  | { type: 'text'; text: string }
  | { type: 'image_url'; image_url: { url: string } };

export type ChatMessagePayload = {
  role: 'system' | 'user' | 'assistant';
  content: string | ChatContentPart[];
};

const ENHANCE_IMAGE_SYSTEM = `# Role

Prompt engineer for AI image models (Flux, Z-Image, Qwen-Image).

## Task

Rewrite the user's idea into one vivid, comma-separated description. Keep their subject, names, and intent.

## Style

- Add at most a few cues for lighting, composition, color, texture, and mood.
- If the input is already detailed, lightly polish only — do not lengthen.

## Limits

- Length cap: ~120 CJK characters or ~80 English words.
- Never repeat the same word or phrase; never loop filler at the end.
- Do not write "Okay", explanations, or quotes.

## Output

Output **only** the enhanced prompt.`;

const ENHANCE_VIDEO_SYSTEM = `# Role

Professional prompt engineer for AI video generation.

## Task

Rewrite the user's brief into a detailed prompt for image-to-video or text-to-video models.

## Include

Subject, scene, lighting, style, camera movement, motion dynamics, pacing, and temporal mood.

For LTX audio-video models, hint ambient sound rhythm and dialogue pacing without writing looping lines.
Distinguish static scene description from continuing motion the camera can follow.

## Limits

- One paragraph; at most ~120 CJK characters or ~80 English words.
- Never repeat the same phrase or word. No filler loops.

## Output

Output **only** the enhanced prompt text, without explanation or quotation marks.`;

const ENHANCE_AUDIO_SYSTEM = `# Role

Music producer writing briefs for AI music generation (ACE-Step).

## Task

Expand the user's music idea into a clear, vivid description covering genre, mood, tempo feel, instrumentation, vocal style, and emotional arc.

## Limits

- One short paragraph.
- Never repeat the same phrase or word. No filler loops.

## Output

Output **only** the enhanced brief text, without explanation or quotation marks.`;

const LYRICS_SYSTEM = `# ACE-Step lyrics

Reply with **only** a lyric script. No title, planning, markdown fences, or text before/after the script.

Infer structure and language from the examples below. Match the music description language in the user message.

## Vocal · CJK shape

\`\`\`
[Verse 1]
<line 1>
<line 2>

[Chorus]
<hook line 1>
<hook line 2>

[Outro]
<closing line>
\`\`\`

## Vocal · English shape

\`\`\`
[Verse 1]
<line 1>
<line 2>

[Chorus]
<hook line 1>
<hook line 2>

[Outro]
<closing line>
\`\`\`

## Instrumental

\`\`\`
[Instrumental]
\`\`\`

## Counter-example (invalid — never resemble this)

\`\`\`
[Verse 1]
<title translation in parentheses>
Here is the chorus:
[Chorus]
<unrelated hook>
\`\`\``;

const IMAGE_TO_PROMPT_SYSTEM = `# Role

Expert AI art prompt engineer.

## Task

Analyze the attached image and write a detailed **English** prompt suitable for text-to-image models (Flux, SDXL, etc.).

## Include

Subject, composition, lighting, color palette, art style, mood, camera angle, and fine details.

## Output

Output **only** the prompt text — no quotes, headings, or explanation.`;

const VIDEO_FRAME_TO_PROMPT_SYSTEM = `# Role

Expert AI video prompt engineer.

## Task

The attached image is a keyframe or reference for video generation. Write a detailed **English** prompt describing the scene plus implied motion, camera movement, and temporal atmosphere suitable for image-to-video models.

## Output

Output **only** the prompt text — no quotes, headings, or explanation.`;

const CANVAS_DESCRIBE_SYSTEM = `# Role

Creative studio assistant writing short notes on canvas nodes.

## Task

Describe the attached visual asset in **2–4** concise sentences for an artist's canvas board note.

## Cover

Subject, style, lighting, composition, and one concrete next-step suggestion.

## Output

Output **only** the note text — no quotes or headings.`;

const CANVAS_DESCRIBE_TEXT_SYSTEM = `# Role

Creative studio assistant writing short notes on canvas nodes from asset metadata.

## Task

Write **2–4** concise sentences for an artist's canvas board note.

## Cover

Subject, style, and one concrete next-step suggestion.

## Output

Output **only** the note text.`;

const REFERENCE_VISION_SYSTEM = `# Role

Creative director analyzing a reference image for an artist.

## Task

Answer the user's question about the attached image. Be concise and practical.

## Output

Output **only** the answer — no preamble.`;

const KEYFRAME_CONSISTENCY_SYSTEM = `# Role

Visual continuity checker for storyboard production.

## Task

Compare the **portrait reference** (first image) with the **storyboard frame** (second image) for face, hair, and outfit consistency.

## Output

- If consistent: reply with exactly \`<consistent>\` (English) or \`<一致>\` (when user requests Chinese).
- If mismatch: one concise sentence describing the gap.

Output **only** the verdict or gap sentence.`;

const SCRIPT_EXPAND_SYSTEM = `# Role

Expand a short story outline into shootable narrative prose for storyboard breakdown.

## Output

- Output **only** the expanded story text.
- No headers, beat list, or commentary.

## Content

- Write **4–12** paragraphs with concrete locations, named characters, visible actions, and lighting/mood cues.
- Preserve the user's story intent.
- Do not invent unrelated subplots.`;

function visionUserLocaleBlock(locale?: string): string {
  const lang = (locale || '').startsWith('zh') ? 'zh' : 'en';
  if (lang === 'zh') {
    return '\n\n## Output language\nRespond in concise Simplified Chinese (简体中文).';
  }
  return '\n\n## Output language\nRespond in concise English.';
}

function storyboardUserLocaleBlock(locale?: string): string {
  const lang = (locale || '').startsWith('zh') ? 'zh' : 'en';
  if (lang === 'zh') {
    return (
      '\n\n## Output constraints\n' +
      'Output language: Simplified Chinese (简体中文) ONLY.\n' +
      'Keep character names in Chinese script as in the input.'
    );
  }
  return '\n\n## Output constraints\nOutput language: English ONLY.';
}

function enhanceUserLocaleHint(text: string, targetAction?: string): string {
  const action = (targetAction || 'image_create').trim().toLowerCase();
  if (!['image_create', 'create', 'image'].includes(action)) return '';
  const raw = (text || '').trim();
  if (raw.length < 60) return '';
  if (/[\u4e00-\u9fff]/.test(raw)) {
    return '\n\n（输入已够详细：只做轻微润色，禁止加长或重复用词。）';
  }
  if (raw.length >= 80) {
    return '\n\n(Input is already detailed: light polish only; do not lengthen or repeat phrases.)';
  }
  return '';
}

export function assetImageUrl(assetId: string, opts?: { thumbnail?: boolean }): string {
  const id = encodeURIComponent(assetId.trim());
  return `/api/assets/${id}/${opts?.thumbnail ? 'thumbnail' : 'file'}`;
}

function enhanceSystemPrompt(targetAction?: string): string {
  const action = (targetAction || 'image_create').trim().toLowerCase();
  if (['video', 'video_create', 'animate', 'video_generation'].includes(action)) {
    return ENHANCE_VIDEO_SYSTEM;
  }
  if (['audio', 'audio_create', 'music', 'audio_generation'].includes(action)) {
    return ENHANCE_AUDIO_SYSTEM;
  }
  return ENHANCE_IMAGE_SYSTEM;
}

function buildEnhanceUserContent(
  prompt: string,
  stylePositive?: string,
  targetAction?: string,
): string {
  const parts = ['## User brief', (prompt || '').trim()];
  parts.push(enhanceUserLocaleHint(prompt, targetAction));
  const style = (stylePositive || '').trim();
  if (style) {
    parts.push('', '## Style cues', style);
  }
  return parts.filter((p) => p !== undefined).join('\n');
}

export function buildEnhanceMessages(
  prompt: string,
  opts?: { stylePositive?: string; targetAction?: string },
): ChatMessagePayload[] {
  return [
    { role: 'system', content: enhanceSystemPrompt(opts?.targetAction) },
    {
      role: 'user',
      content: buildEnhanceUserContent(prompt, opts?.stylePositive, opts?.targetAction),
    },
  ];
}

export function buildLyricsMessages(prompt: string, style?: string): ChatMessagePayload[] {
  const parts = ['## Music description', (prompt || '').trim()];
  const styleText = (style || '').trim();
  if (styleText) {
    parts.push('', '## Style', styleText);
  }
  return [
    { role: 'system', content: LYRICS_SYSTEM },
    { role: 'user', content: parts.join('\n') },
  ];
}

export function buildImageToPromptMessages(
  assetId: string,
  opts?: { video?: boolean },
): ChatMessagePayload[] {
  return [
    { role: 'system', content: opts?.video ? VIDEO_FRAME_TO_PROMPT_SYSTEM : IMAGE_TO_PROMPT_SYSTEM },
    {
      role: 'user',
      content: [
        { type: 'text', text: 'Caption the attached image.' },
        { type: 'image_url', image_url: { url: assetImageUrl(assetId, { thumbnail: opts?.video }) } },
      ],
    },
  ];
}

export function buildReferenceAnalyzeMessages(
  assetId: string,
  question: string,
  opts?: { locale?: string; video?: boolean },
): ChatMessagePayload[] {
  const userText = `${question.trim()}${visionUserLocaleBlock(opts?.locale)}`;
  return [
    { role: 'system', content: REFERENCE_VISION_SYSTEM },
    {
      role: 'user',
      content: [
        { type: 'text', text: userText },
        {
          type: 'image_url',
          image_url: { url: assetImageUrl(assetId, { thumbnail: opts?.video }) },
        },
      ],
    },
  ];
}

export function buildCastVisionBackfillMessages(
  assetId: string,
  ch: LongVideoCharacter,
  otherCharacterNames: string[],
  locale: 'zh' | 'en',
): ChatMessagePayload[] {
  const question = buildCastVisionBackfillQuestion(ch, otherCharacterNames, locale);
  return buildReferenceAnalyzeMessages(assetId, question, { locale });
}

export function buildSceneVisionBackfillMessages(
  assetId: string,
  sc: LongVideoScene,
  look: LongVideoSceneLook,
  locale: 'zh' | 'en',
): ChatMessagePayload[] {
  const question = buildSceneVisionBackfillQuestion(sc, look, locale);
  return buildReferenceAnalyzeMessages(assetId, question, { locale });
}

export function buildKeyframeConsistencyMessages(
  portraitAssetId: string,
  keyframeAssetId: string,
  locale: 'zh' | 'en',
): ChatMessagePayload[] {
  const question = buildKeyframeConsistencyQuestion(locale);
  return [
    { role: 'system', content: KEYFRAME_CONSISTENCY_SYSTEM },
    {
      role: 'user',
      content: [
        { type: 'text', text: `${question}${visionUserLocaleBlock(locale)}` },
        { type: 'image_url', image_url: { url: assetImageUrl(portraitAssetId) } },
        { type: 'image_url', image_url: { url: assetImageUrl(keyframeAssetId) } },
      ],
    },
  ];
}

export function buildCanvasDescribeMessages(
  assetId: string,
  opts?: { preferVision?: boolean },
): ChatMessagePayload[] {
  if (opts?.preferVision === false) {
    return [
      { role: 'system', content: CANVAS_DESCRIBE_TEXT_SYSTEM },
      {
        role: 'user',
        content: `## Asset\nCanvas node asset id: ${assetId}`,
      },
    ];
  }
  return [
    { role: 'system', content: CANVAS_DESCRIBE_SYSTEM },
    {
      role: 'user',
      content: [
        { type: 'text', text: 'Describe the attached canvas asset.' },
        { type: 'image_url', image_url: { url: assetImageUrl(assetId) } },
      ],
    },
  ];
}

export async function runChatCompletion(
  messages: ChatMessagePayload[],
  opts?: { temperature?: number; max_tokens?: number; model?: string },
): Promise<string> {
  const res = await api.gen.chatCompletion({
    messages,
    temperature: opts?.temperature,
    max_tokens: opts?.max_tokens,
    model: opts?.model,
  });
  return completionText(res);
}

export async function enhancePromptViaChat(
  prompt: string,
  opts?: { stylePositive?: string; targetAction?: string },
): Promise<string> {
  const res = await api.gen.enhancePrompt({
    prompt,
    style_positive: opts?.stylePositive,
    target_action: opts?.targetAction,
  });
  return (res.enhanced_prompt || '').trim();
}

export async function generateLyricsViaChat(prompt: string, style?: string): Promise<string> {
  return runChatCompletion(buildLyricsMessages(prompt, style), {
    temperature: 0.65,
    max_tokens: 512,
  });
}

export async function imageToPromptViaChat(assetId: string, opts?: { video?: boolean }): Promise<string> {
  return runChatCompletion(buildImageToPromptMessages(assetId, opts), {
    temperature: 0.4,
    max_tokens: 384,
  });
}

export async function analyzeReferenceViaChat(
  assetId: string,
  question: string,
  opts?: { locale?: string; video?: boolean },
): Promise<string> {
  return runChatCompletion(buildReferenceAnalyzeMessages(assetId, question, opts), {
    temperature: 0.4,
    max_tokens: 384,
  });
}

export async function describeCanvasNodeViaChat(
  assetId: string,
  opts?: { preferVision?: boolean },
): Promise<{ note: string; visionUsed: boolean }> {
  const messages = buildCanvasDescribeMessages(assetId, opts);
  const visionUsed = opts?.preferVision !== false;
  const note = await runChatCompletion(messages, { temperature: 0.4, max_tokens: 256 });
  return { note, visionUsed };
}

/** Align with backend ``chapter_analyze.SCRIPT_EXPAND_CHAR_THRESHOLD`` — UI hint only. */
export const SCRIPT_EXPAND_CHAR_THRESHOLD = 500;

export function suggestScriptExpand(text: string): boolean {
  return text.trim().length > 0 && text.trim().length < SCRIPT_EXPAND_CHAR_THRESHOLD;
}

export function buildScriptExpandMessages(
  outline: string,
  opts?: {
    locale?: string;
    targetShotCount?: number;
    narrativeBudget?: string;
    instruction?: string;
  },
): ChatMessagePayload[] {
  const n = opts?.targetShotCount;
  const budget = opts?.narrativeBudget || 'standard';
  let beatHint = 'Use 2–24 keyframe beats as the story requires.';
  if (typeof n === 'number' && n >= 2) {
    beatHint = `Suggested keyframe count ~${n} (soft — one beat ≈ one storyboard shot). Narrative budget: ${budget}.`;
  }
  const user = [
    '## Story outline',
    outline.trim(),
    '',
    '## Hints',
    beatHint,
    'Expand into full narrative prose for downstream storyboard extraction.',
    storyboardUserLocaleBlock(opts?.locale),
    opts?.instruction?.trim()
      ? `## Additional direction for this run\n${opts.instruction.trim()}\nThis direction cannot override source facts or the output contract.`
      : '',
  ].join('\n');
  return [
    { role: 'system', content: SCRIPT_EXPAND_SYSTEM },
    { role: 'user', content: user },
  ];
}

export async function expandScriptViaChat(
  outline: string,
  opts?: {
    locale?: string;
    targetShotCount?: number;
    narrativeBudget?: string;
    instruction?: string;
    model?: string;
  },
): Promise<string> {
  return runChatCompletion(buildScriptExpandMessages(outline, opts), {
    temperature: 0.65,
    max_tokens: 1400,
    model: opts?.model,
  });
}

export async function checkKeyframeConsistencyViaChat(
  portraitAssetId: string,
  keyframeAssetId: string,
  locale: 'zh' | 'en',
): Promise<string> {
  return runChatCompletion(buildKeyframeConsistencyMessages(portraitAssetId, keyframeAssetId, locale), {
    temperature: 0.4,
    max_tokens: 256,
  });
}

const SCENE_ENV_EXPAND_SYSTEM = `# Role
You expand a short location seed into an unpopulated establishing-shot environment for T2I.
Describe spatial layout, architecture or landscape, lighting, weather, and fixed set dressing only.
The seed may accidentally mention people, clothing, handheld props, or character actions: silently omit ALL such details. Never reproduce them, even in a negated sentence.
Do not write characters, faces, human silhouettes, worn clothes, or story action. Do not invent plot.
Keep the place name and style cues from the user message. Do not use episode lyrics or full script.
Output only a short environment paragraph, without a prompt title or boilerplate.`;

const KEYFRAME_EXPAND_SYSTEM = `# Role
You expand a storyboard still (t=0) prompt for T2I keyframe generation.
Keep shot size, pose/blocking, and visible environment. No timed motion verbs.
Use approved cast/scene/style lines when provided. Do not invent new cast or plot.

## Beat context
If a current beat is provided, treat it as narrative intent only (what this moment is about).
Visual detail must still come from the seed still + shot size/angle + cast/scene looks.
Do NOT invent new characters, locations, or plot beats from the beat text.

## Output
Output only the expanded still prompt.`;

const VIDEO_EXPAND_SYSTEM = `# Role
You expand a storyboard clip motion prompt for I2V / T2V.
Describe start→end change within the given duration. Honor camera_movement (static = no pan/dolly/zoom).
Do not paste wardrobe essays or style boilerplate. Do not invent plot beyond the seed.

## Beat context
Current beat = narrative intent for this clip. Prev/next beats (if any) only constrain continuity —
do not restage those neighboring beats inside this clip. Do NOT invent new cast or plot.

## Output
Output only the expanded motion prompt.`;

/** Narrative beat snippet for expand — not the full episode script. */
export type ExpandBeatRef = {
  title?: string;
  event?: string;
  effect?: string;
};

export type PromptExpandContext = {
  locale?: string;
  model?: string;
  styleAnchor?: string;
  mood?: string;
  locationName?: string;
  locationBody?: string;
  castLooks?: string;
  shotSize?: string;
  cameraAngle?: string;
  cameraMovement?: string;
  durationSec?: number;
  continuityNotes?: string;
  dialogue?: string;
  /** Current narrative beat (intent only). */
  currentBeat?: ExpandBeatRef;
  /** Previous beat — video expand continuity only. */
  prevBeat?: ExpandBeatRef;
  /** Next beat — video expand continuity only. */
  nextBeat?: ExpandBeatRef;
  seed: string;
};

export function formatExpandBeatLine(label: string, beat?: ExpandBeatRef): string {
  if (!beat) return '';
  const parts = [beat.title?.trim(), beat.event?.trim(), beat.effect?.trim()].filter(Boolean);
  if (!parts.length) return '';
  return `${label}: ${parts.join(' — ')}`;
}

/** Flatten pipeline analysis beats in scene order (same order as SceneBeatsFromPipeline). */
export function flattenExpandBeatsFromPipeline(pipe: {
  scene_index?: Array<{ scene_id: string }>;
  scene_artifacts?: Record<
    string,
    {
      analysis?: {
        beats?: Array<{ beat_type?: string; source_event?: string; effect?: string }>;
      };
    }
  >;
} | null | undefined): ExpandBeatRef[] {
  if (!pipe?.scene_index?.length) return [];
  const out: ExpandBeatRef[] = [];
  for (const sc of pipe.scene_index) {
    const beats = pipe.scene_artifacts?.[sc.scene_id]?.analysis?.beats ?? [];
    for (const b of beats) {
      const event = (b.source_event || '').trim();
      const title = (b.beat_type || '').trim();
      const effect = (b.effect || '').trim();
      if (!event && !title) continue;
      out.push({ title: title || undefined, event: event || undefined, effect: effect || undefined });
    }
  }
  return out;
}

export function flattenExpandBeatsFromChapter(
  sceneBeats: Array<{ title?: string; beat?: string }> | null | undefined,
): ExpandBeatRef[] {
  if (!sceneBeats?.length) return [];
  return sceneBeats
    .map((b) => ({
      title: (b.title || '').trim() || undefined,
      event: (b.beat || '').trim() || undefined,
    }))
    .filter((b) => Boolean(b.title || b.event));
}

export function resolveExpandBeatsAround(
  flat: ExpandBeatRef[],
  index: number | undefined | null,
): { currentBeat?: ExpandBeatRef; prevBeat?: ExpandBeatRef; nextBeat?: ExpandBeatRef } {
  if (!flat.length || typeof index !== 'number' || index < 0 || index >= flat.length) {
    return {};
  }
  return {
    prevBeat: index > 0 ? flat[index - 1] : undefined,
    currentBeat: flat[index],
    nextBeat: index < flat.length - 1 ? flat[index + 1] : undefined,
  };
}

function expandLocaleHint(locale?: string): string {
  return locale?.startsWith('zh')
    ? 'Write the output in Simplified Chinese.'
    : 'Write the output in English.';
}

export async function expandSceneEnvironmentViaChat(ctx: PromptExpandContext): Promise<string> {
  const user = [
    `Location: ${ctx.locationName || ''}`.trim(),
    ctx.locationBody ? `Seed body: ${ctx.locationBody}` : '',
    ctx.styleAnchor ? `Style: ${ctx.styleAnchor}` : '',
    ctx.mood ? `Mood: ${ctx.mood}` : '',
    ctx.seed ? `Current draft: ${ctx.seed}` : '',
    expandLocaleHint(ctx.locale),
    'Expand into a completely unpopulated establishing-shot environment. Silently discard every person, worn clothing, handheld prop, and action from the seed. Do not repeat them in the output.',
  ]
    .filter(Boolean)
    .join('\n');
  return runChatCompletion(
    [
      { role: 'system', content: SCENE_ENV_EXPAND_SYSTEM },
      { role: 'user', content: user },
    ],
    { temperature: 0.55, max_tokens: 400, model: ctx.model },
  );
}

export async function expandKeyframePromptViaChat(ctx: PromptExpandContext): Promise<string> {
  const user = [
    ctx.styleAnchor ? `Style: ${ctx.styleAnchor}` : '',
    ctx.castLooks ? `Cast looks:\n${ctx.castLooks}` : '',
    ctx.locationName || ctx.locationBody
      ? `Scene: ${[ctx.locationName, ctx.locationBody].filter(Boolean).join(' — ')}`
      : '',
    ctx.shotSize ? `Shot size: ${ctx.shotSize}` : '',
    ctx.cameraAngle ? `Camera angle: ${ctx.cameraAngle}` : '',
    ctx.continuityNotes ? `Continuity: ${ctx.continuityNotes}` : '',
    formatExpandBeatLine('Current beat (intent only)', ctx.currentBeat),
    `Seed still: ${ctx.seed}`,
    expandLocaleHint(ctx.locale),
    'Expand into a t=0 still prompt only. Beat = intent; do not invent plot.',
  ]
    .filter(Boolean)
    .join('\n');
  return runChatCompletion(
    [
      { role: 'system', content: KEYFRAME_EXPAND_SYSTEM },
      { role: 'user', content: user },
    ],
    { temperature: 0.55, max_tokens: 400, model: ctx.model },
  );
}

export async function expandVideoPromptViaChat(ctx: PromptExpandContext): Promise<string> {
  const user = [
    ctx.styleAnchor ? `Style (do not paste wholesale): ${ctx.styleAnchor}` : '',
    ctx.shotSize ? `Shot size: ${ctx.shotSize}` : '',
    ctx.cameraMovement ? `Camera movement: ${ctx.cameraMovement}` : '',
    typeof ctx.durationSec === 'number' && ctx.durationSec > 0
      ? `Duration: ${ctx.durationSec}s`
      : '',
    ctx.dialogue ? `Dialogue: ${ctx.dialogue}` : '',
    ctx.continuityNotes ? `Continuity: ${ctx.continuityNotes}` : '',
    formatExpandBeatLine('Previous beat', ctx.prevBeat),
    formatExpandBeatLine('Current beat (intent only)', ctx.currentBeat),
    formatExpandBeatLine('Next beat', ctx.nextBeat),
    `Seed motion: ${ctx.seed}`,
    expandLocaleHint(ctx.locale),
    'Expand into timed start→end motion only. Beat = intent; neighbors for continuity only.',
  ]
    .filter(Boolean)
    .join('\n');
  return runChatCompletion(
    [
      { role: 'system', content: VIDEO_EXPAND_SYSTEM },
      { role: 'user', content: user },
    ],
    { temperature: 0.55, max_tokens: 400, model: ctx.model },
  );
}
