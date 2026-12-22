/**
 * models_registry.json parameters — inference and utilities for typed model parameters.
 */

export type InferredParamType = 'int' | 'float' | 'enum' | 'bool' | 'object' | 'skip';

export type RawParamSpec = Record<string, unknown>;

export type NormalizedParamSpec = RawParamSpec & { type: InferredParamType };

export function inferType(spec: unknown, key?: string): InferredParamType {
  if (!spec || typeof spec !== 'object') return 'skip';
  if (key === 'resolution_presets') return 'skip';
  const s = spec as RawParamSpec;
  if (typeof s.type === 'string') return s.type as InferredParamType;
  if (typeof s.default === 'boolean' || (key && String(key).endsWith('_support'))) {
    return 'bool';
  }
  if (Array.isArray(s.options)) return 'enum';
  if (typeof s.min === 'number' && typeof s.max === 'number') {
    const d = s.default;
    return Number.isInteger(d) && typeof d !== 'boolean' ? 'int' : 'float';
  }
  return 'object';
}

export function normalizeParamsDef(parameters: Record<string, unknown> | undefined | null): Record<string, NormalizedParamSpec> {
  const out: Record<string, NormalizedParamSpec> = {};
  for (const [key, spec] of Object.entries(parameters || {})) {
    const t = inferType(spec, key);
    if (t === 'skip') continue;
    out[key] = { ...(spec as RawParamSpec), type: t };
  }
  return out;
}

export function isCapabilityOnly(key: string, spec: NormalizedParamSpec): boolean {
  return spec.type === 'bool' && String(key).endsWith('_support');
}

export function isRenderableScalar(key: string, spec: NormalizedParamSpec): boolean {
  if (isCapabilityOnly(key, spec)) return false;
  if (spec.type === 'object') return false;
  return spec.type === 'int' || spec.type === 'float' || spec.type === 'enum';
}

const PREFERRED_ORDER = [
  'steps',
  'guidance',
  'scheduler',
  'scheduler_sigma_schedule',
  'enable_cfg_renorm',
  'cfg_renorm_min',
  'strength',
  'controlnet_strength',
  'redux_strength',
];

export function sortParamKeys(keys: string[]): string[] {
  return [...keys].sort((a, b) => {
    const ia = PREFERRED_ORDER.indexOf(a);
    const ib = PREFERRED_ORDER.indexOf(b);
    if (ia === -1 && ib === -1) return a.localeCompare(b);
    if (ia === -1) return 1;
    if (ib === -1) return -1;
    return ia - ib;
  });
}

export function resolutionPair(
  normalized: Record<string, NormalizedParamSpec>
): { width: NormalizedParamSpec; height: NormalizedParamSpec } | null {
  const w = normalized.width;
  const h = normalized.height;
  if (w && h && w.type === 'enum' && h.type === 'enum') {
    return { width: w, height: h };
  }
  return null;
}

export type ResolutionSizeOption = {
  label: string;
  value: string;
  pixelLabel?: string;
  /** Aspect label used by the provider (16:9 / 9:16 / 1:1 ...). */
  aspect?: string;
  /** Vendor price tier (480P / 768P / 1080P / 2K / 4K), when the option came from a tiered model capability. */
  tier?: string;
  /** Registry ``resolution_presets.default`` or width×height default. */
  isDefault?: boolean;
};

/** One vendor-priced resolution tier with its horizontal and vertical sizes. */
export type CloudResolutionTier = {
  tier: string;
  landscape: [number, number];
  portrait: [number, number];
};

/** A model capability row's resolution presets (providers.video_model_params). */
export type ResolutionCapability = {
  resolution_presets?: Array<{ tier?: string; landscape?: string; portrait?: string }>;
  supported_resolutions?: string[];
};

const CURATED_RESOLUTION_PAIRS: Array<[number, number]> = [
  [512, 512],
  [768, 768],
  [1024, 1024],
  [1280, 1280],
  [1536, 1536],
  [1920, 1920],
  [512, 768],
  [768, 512],
  [768, 1024],
  [1024, 768],
  [768, 1280],
  [1280, 768],
  [1024, 1280],
  [1280, 1024],
  [1024, 1536],
  [1536, 1024],
  [1280, 1536],
  [1536, 1280],
  [1920, 1280],
  [1280, 1920],
  [1920, 1536],
  [1536, 1920],
  [1920, 1024],
  [1024, 1920],
  // Mainstream 16:9 / 9:16 (cloud video vendors)
  [854, 480],
  [480, 854],
  [1280, 720],
  [720, 1280],
  [1920, 1080],
  [1080, 1920],
];

/**
 * Built-in cloud price tiers. Vendor capability rows carry their own exact
 * presets; this table is the fallback for user-added rows that only declare
 * ``supported_resolutions`` labels.
 * Landscape 16:9 + portrait 9:16 at common vendor-billed tiers.
 */
export const CLOUD_RESOLUTION_TIERS: CloudResolutionTier[] = [
  { tier: '480P', landscape: [854, 480], portrait: [480, 854] },
  { tier: '720P', landscape: [1280, 720], portrait: [720, 1280] },
  { tier: '768P', landscape: [1344, 768], portrait: [768, 1344] },
  { tier: '1080P', landscape: [1920, 1080], portrait: [1080, 1920] },
  { tier: '2K', landscape: [2560, 1440], portrait: [1440, 2560] },
  { tier: '4K', landscape: [3840, 2160], portrait: [2160, 3840] },
];

/** Price tiers in default-pick order; 720P/768P are the mainstream draft tier. */
const DEFAULT_CLOUD_TIER_ORDER = ['720P', '768P', '1080P', '480P', '2K', '4K'];

/**
 * Fallback sizes when the model has neither registry resolution_presets nor a
 * verified capability row (cloud Video Providers: 火山引擎 / 阿里云 / MiniMax).
 * Landscape 16:9 + portrait 9:16 at common 480p / 720p / 1080p tiers.
 */
export const MAINSTREAM_16_9_RESOLUTIONS: Array<[number, number]> = [
  [854, 480],
  [1280, 720],
  [1920, 1080],
  [480, 854],
  [720, 1280],
  [1080, 1920],
];

export const DEFAULT_OUTPUT_SIZE = '1280x720';
/** Short dramas are delivered vertical unless the series says otherwise. */
export const LONG_VIDEO_DEFAULT_OUTPUT_SIZE = '720x1280';

function gcd(a: number, b: number): number {
  let x = Math.abs(a);
  let y = Math.abs(b);
  while (y) {
    [x, y] = [y, x % y];
  }
  return x || 1;
}

function aspectRatioLabel(width: number, height: number): string {
  if (width === height) return '1:1';
  const g = gcd(width, height);
  return `${width / g}:${height / g}`;
}

export function parseSizeValue(value: string): { width: number; height: number } | null {
  const [w, h] = String(value || '').toLowerCase().split('x').map(Number);
  if (!Number.isFinite(w) || !Number.isFinite(h) || w <= 0 || h <= 0) return null;
  return { width: w, height: h };
}

export function formatSizeValue(width: number, height: number): string {
  return `${width}x${height}`;
}

function resolutionPresetStrings(raw: Record<string, unknown>): string[] | null {
  const presets = raw.resolution_presets;
  if (!presets || typeof presets !== 'object') return null;
  const spec = presets as RawParamSpec;
  if (!Array.isArray(spec.options)) return null;
  return spec.options.map(String);
}

function resolutionPresetDefault(raw: Record<string, unknown>): string | null {
  const presets = raw.resolution_presets;
  if (!presets || typeof presets !== 'object') return null;
  const def = (presets as RawParamSpec).default;
  return typeof def === 'string' ? def : null;
}

function toResolutionSizeOption(value: string, isDefault = false): ResolutionSizeOption {
  const parsed = parseSizeValue(value);
  if (!parsed) return { label: value, value, isDefault };
  const pixelLabel = `${parsed.width}×${parsed.height}`;
  const aspect =
    parsed.width === parsed.height ? '1:1' : aspectRatioLabel(parsed.width, parsed.height);
  return { label: aspect, value, pixelLabel, aspect, isDefault };
}

/** Single-line label for Composer ``DqOption`` (avoids duplicate value + slot text). */
export function formatResolutionOptionLabel(opt: ResolutionSizeOption): string {
  const px = opt.pixelLabel || opt.value.replace(/x/i, '×');
  // Price-tier options read as "720P · 1248×704 (16:9)" in both orientations.
  if (opt.tier) {
    const aspect = opt.aspect || opt.label;
    return aspect ? `${opt.tier} · ${px} (${aspect})` : `${opt.tier} · ${px}`;
  }
  if (!opt.label || opt.label === '1:1' || opt.label === px) return px;
  return `${px} (${opt.label})`;
}

function orderResolutionOptions<T extends ResolutionSizeOption>(options: T[], preferred?: string | null): T[] {
  if (!preferred) return options;
  const idx = options.findIndex((o) => o.value === preferred);
  if (idx <= 0) return options;
  return [options[idx]!, ...options.slice(0, idx), ...options.slice(idx + 1)];
}

function mainstream16x9Options(preferred?: string | null): Array<ResolutionSizeOption & { pixelLabel: string; isDefault: boolean }> {
  const defaultValue = preferred && parseSizeValue(preferred) ? preferred : DEFAULT_OUTPUT_SIZE;
  const options = MAINSTREAM_16_9_RESOLUTIONS.map(([w, h]) => {
    const value = formatSizeValue(w, h);
    return {
      label: aspectRatioLabel(w, h),
      value,
      pixelLabel: `${w}×${h}`,
      aspect: aspectRatioLabel(w, h),
      isDefault: value === defaultValue,
    };
  });
  // Keep a saved non-standard size selectable (e.g. legacy 1280x704).
  if (preferred && parseSizeValue(preferred) && !options.some((o) => o.value === preferred)) {
    const fallback = toResolutionSizeOption(preferred);
    options.unshift({
      ...fallback,
      pixelLabel: fallback.pixelLabel ?? preferred.replace(/x/i, '×'),
      aspect: fallback.aspect ?? fallback.label,
      isDefault: true,
    });
  }
  return orderResolutionOptions(options, defaultValue);
}

function normalizeTierLabel(value: string): string {
  return String(value || '').trim().toUpperCase().replace(/\s+/g, '');
}

function isWideSize(value: string): boolean {
  const parsed = parseSizeValue(value);
  return Boolean(parsed && parsed.width >= parsed.height);
}

function isPortraitSize(value: string): boolean {
  const parsed = parseSizeValue(value);
  return Boolean(parsed && parsed.height > parsed.width);
}

function sizeOption(value: string, tier?: string, aspectOverride?: string): ResolutionSizeOption | null {
  const parsed = parseSizeValue(value);
  if (!parsed) return null;
  const aspect = aspectOverride
    || (parsed.width === parsed.height ? '1:1' : aspectRatioLabel(parsed.width, parsed.height));
  return {
    label: aspect,
    value: formatSizeValue(parsed.width, parsed.height),
    pixelLabel: `${parsed.width}×${parsed.height}`,
    aspect,
    ...(tier ? { tier } : {}),
  };
}

/**
 * Expand a verified capability row into Composer options: each vendor price
 * tier contributes its landscape and portrait sizes. Presets are filtered by
 * ``supported_resolutions`` so a hand-edited row cannot offer a size the
 * model does not bill at. Rows that only carry tier labels fall back to the
 * built-in table.
 */
function capabilityResolutionOptions(
  capability?: ResolutionCapability | null,
): ResolutionSizeOption[] {
  const supported = (capability?.supported_resolutions ?? [])
    .map((value) => String(value ?? '').trim())
    .filter(Boolean);
  const supportedSizes = new Set(
    supported
      .map((value) => parseSizeValue(value))
      .filter((size): size is { width: number; height: number } => Boolean(size))
      .map((size) => formatSizeValue(size.width, size.height)),
  );
  const supportedTiers = new Set(
    supported.filter((value) => !parseSizeValue(value)).map(normalizeTierLabel),
  );

  const options: ResolutionSizeOption[] = [];
  const seen = new Set<string>();
  const add = (value: string, tier?: string, aspect?: string) => {
    const option = sizeOption(value, tier, aspect);
    if (!option || seen.has(option.value)) return;
    seen.add(option.value);
    options.push(option);
  };

  const isSupportedSize = (value: string): boolean => {
    const parsed = parseSizeValue(value);
    return Boolean(parsed && supportedSizes.has(formatSizeValue(parsed.width, parsed.height)));
  };

  const presets = capability?.resolution_presets ?? [];
  for (const preset of presets) {
    const tier = String(preset.tier ?? '').trim();
    const landscape = String(preset.landscape ?? '').trim();
    const portrait = String(preset.portrait ?? '').trim();
    if (!tier || !landscape || !portrait) continue;
    const tierSupported = !supported.length || supportedTiers.has(normalizeTierLabel(tier));
    const sizesSupported = isSupportedSize(landscape) && isSupportedSize(portrait);
    if (!tierSupported && !sizesSupported) continue;
    add(landscape, tier, '16:9');
    add(portrait, tier, '9:16');
  }

  if (!presets.length) {
    for (const entry of supported) {
      if (parseSizeValue(entry)) {
        add(entry);
        continue;
      }
      const tier = CLOUD_RESOLUTION_TIERS.find(
        (row) => normalizeTierLabel(row.tier) === normalizeTierLabel(entry),
      );
      if (!tier) continue;
      add(formatSizeValue(...tier.landscape), tier.tier, '16:9');
      add(formatSizeValue(...tier.portrait), tier.tier, '9:16');
    }
  }

  if (!options.length) return [];

  const defaultOption =
    DEFAULT_CLOUD_TIER_ORDER
      .map((tier) =>
        options.find(
          (option) =>
            normalizeTierLabel(option.tier ?? '') === normalizeTierLabel(tier)
            && isWideSize(option.value),
        ),
      )
      .find((option): option is ResolutionSizeOption => Boolean(option))
    || options.find((option) => option.value === DEFAULT_OUTPUT_SIZE)
    || options[0]!;
  for (const option of options) option.isDefault = option === defaultOption;
  return orderResolutionOptions(options, defaultOption.value);
}

/** Build Composer resolution dropdown from registry ``parameters`` (presets or width/height enums). */
export function buildResolutionSizeOptions(
  parameters: Record<string, unknown> | undefined | null,
  capability?: ResolutionCapability | null,
): ResolutionSizeOption[] {
  const raw = parameters || {};
  const presetValues = resolutionPresetStrings(raw);
  if (presetValues?.length) {
    const unique = [...new Set(presetValues)];
    const presetDefault = resolutionPresetDefault(raw);
    const options = unique.map((value) =>
      toResolutionSizeOption(value, value === presetDefault),
    );
    return orderResolutionOptions(options, presetDefault);
  }

  const normalized = normalizeParamsDef(raw);
  const pair = resolutionPair(normalized);
  if (!pair) {
    // Cloud Video Providers / models without registry size schema.
    const cloud = capabilityResolutionOptions(capability);
    if (cloud.length) return cloud;
    return mainstream16x9Options(null);
  }

  const wOpts = (pair.width.options as number[] | undefined) ?? [Number(pair.width.default) || 1024];
  const hOpts = (pair.height.options as number[] | undefined) ?? [Number(pair.height.default) || 1024];
  const wSet = new Set(wOpts);
  const hSet = new Set(hOpts);
  const wDef = Number(pair.width.default) || wOpts[0] || 1024;
  const hDef = Number(pair.height.default) || hOpts[0] || 1024;

  const seen = new Map<string, [number, number]>();
  const addPair = (w: number, h: number) => {
    if (!wSet.has(w) || !hSet.has(h)) return;
    seen.set(formatSizeValue(w, h), [w, h]);
  };

  addPair(wDef, hDef);
  for (const [w, h] of CURATED_RESOLUTION_PAIRS) addPair(w, h);

  if (seen.size < 4) {
    for (const w of wOpts) {
      for (const h of hOpts) addPair(w, h);
    }
  }

  const defaultValue = formatSizeValue(wDef, hDef);
  const entries = [...seen.entries()].sort(([a], [b]) => {
    if (a === defaultValue) return -1;
    if (b === defaultValue) return 1;
    const pa = parseSizeValue(a);
    const pb = parseSizeValue(b);
    if (!pa || !pb) return a.localeCompare(b);
    return pa.width * pa.height - pb.width * pb.height;
  });

  const options = entries.map(([value, [w, h]]) => ({
    label: w === h ? '1:1' : aspectRatioLabel(w, h),
    value,
    pixelLabel: `${w}×${h}`,
    aspect: w === h ? '1:1' : aspectRatioLabel(w, h),
    isDefault: value === defaultValue,
  }));
  return orderResolutionOptions(options, defaultValue);
}

/** Pick saved size if valid, else registry default preset / width×height. */
export function pickResolutionForModel(
  parameters: Record<string, unknown> | undefined | null,
  savedSize: string | null | undefined,
  capability?: ResolutionCapability | null,
): string | null {
  const options = buildResolutionSizeOptions(parameters, capability);
  if (!options.length) return null;
  const saved = String(savedSize || '').trim();
  if (saved && options.some((o) => o.value === saved)) return saved;
  // Preserve a legacy / custom size (e.g. 1280x704) only when the model has no
  // size schema at all. A verified cloud tier row is authoritative: once the
  // model declares price tiers, an unsupported saved size falls back to the
  // tier default instead of offering a resolution the vendor does not bill.
  if (saved && parseSizeValue(saved) && !options.some((o) => o.value === saved)) {
    const hasRegistryPresets =
      Boolean(resolutionPresetStrings(parameters || {}))
      || Boolean(resolutionPair(normalizeParamsDef(parameters || {})));
    const hasCloudTiers =
      Boolean(capability?.resolution_presets?.length)
      || Boolean(capability?.supported_resolutions?.length);
    if (!hasRegistryPresets && !hasCloudTiers) {
      return saved;
    }
  }

  const presetDefault = resolutionPresetDefault(parameters || {});
  const normalized = normalizeParamsDef(parameters || {});
  const pair = resolutionPair(normalized);
  const pairDefault = pair
    ? formatSizeValue(Number(pair.width.default), Number(pair.height.default))
    : '';
  const fallback =
    options.find((o) => o.value === presetDefault)
    ?? options.find((o) => o.value === pairDefault)
    ?? options[0];
  // Never flip a vertical choice to landscape just because the exact pixels differ.
  if (isPortraitSize(saved) && fallback && !isPortraitSize(fallback.value)) {
    const portrait =
      options.find((o) => isPortraitSize(o.value) && o.tier === fallback.tier)
      ?? options.find((o) => isPortraitSize(o.value));
    if (portrait) return portrait.value;
  }
  return fallback?.value ?? null;
}

/** Match animate start-frame aspect ratio to the closest registry preset (by AR, then scale). */
export function pickClosestResolutionPreset(
  options: ResolutionSizeOption[],
  sourceWidth: number,
  sourceHeight: number,
): string | null {
  if (!options.length || sourceWidth <= 0 || sourceHeight <= 0) return null;
  const targetAr = sourceWidth / sourceHeight;
  let bestValue: string | null = null;
  let bestScore = Infinity;
  for (const opt of options) {
    const parsed = parseSizeValue(opt.value);
    if (!parsed) continue;
    const ar = parsed.width / parsed.height;
    const arDiff = Math.abs(Math.log(ar) - Math.log(targetAr));
    const scale = Math.max(
      parsed.width / sourceWidth,
      parsed.height / sourceHeight,
      sourceWidth / parsed.width,
      sourceHeight / parsed.height,
    );
    const score = arDiff * 2 + Math.log(Math.max(scale, 1));
    if (score < bestScore) {
      bestScore = score;
      bestValue = opt.value;
    }
  }
  return bestValue;
}

export function loadImageNaturalSize(url: string): Promise<{ width: number; height: number }> {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.onload = () => {
      resolve({ width: img.naturalWidth, height: img.naturalHeight });
    };
    img.onerror = () => reject(new Error('failed to load image dimensions'));
    img.src = url;
  });
}

/** True when the model declares a registry-owned width/height or preset schema. */
export function hasRegistrySizeSchema(
  parameters: Record<string, unknown> | undefined | null,
): boolean {
  return Boolean(resolutionPresetStrings(parameters || {}))
    || Boolean(resolutionPair(normalizeParamsDef(parameters || {})));
}

/**
 * Resolve one image-generation target (series output aspect/size) against the
 * image model's own size enum. Models without a size schema keep the target;
 * never force video-tier sizes onto a plain cloud image model.
 */
export function imageSizeForTarget(
  parameters: Record<string, unknown> | undefined | null,
  target: { width: number; height: number },
  fallbackSize?: string,
): string {
  const fallback = fallbackSize || formatSizeValue(target.width, target.height);
  if (!(target.width > 0) || !(target.height > 0)) return fallback;
  if (!hasRegistrySizeSchema(parameters)) return fallback;
  const options = buildResolutionSizeOptions(parameters);
  return pickClosestResolutionPreset(options, target.width, target.height) ?? fallback;
}

export function scalarKeysForForm(normalized: Record<string, NormalizedParamSpec>): string[] {
  const pair = resolutionPair(normalized);
  const skip = new Set<string>();
  if (pair) {
    skip.add('width');
    skip.add('height');
  }
  const keys = Object.keys(normalized).filter((k) => {
    if (skip.has(k)) return false;
    return isRenderableScalar(k, normalized[k]!);
  });
  return sortParamKeys(keys);
}

export function applyDefaults(parameters: Record<string, unknown> | undefined | null, target: Record<string, unknown>): void {
  const n = normalizeParamsDef(parameters || {});
  for (const [key, spec] of Object.entries(n)) {
    if (isCapabilityOnly(key, spec) || spec.type === 'object') continue;
    if ('default' in spec) {
      target[key] = spec.default;
    }
  }
  if (typeof target.seed !== 'undefined') target.seed = '';
  if (typeof target.lora !== 'undefined') target.lora = '';
  if (typeof target.controlnet !== 'undefined') {
    target.controlnet = '';
    target.controlnet_strength =
      n.controlnet_strength && 'default' in n.controlnet_strength
        ? (n.controlnet_strength as NormalizedParamSpec).default
        : 0.8;
  }
  const ls = n.lora_scale;
  if (typeof target.lora_scale !== 'undefined') {
    target.lora_scale = ls && 'default' in ls ? (ls as NormalizedParamSpec).default : 0.8;
  }
}

export function strengthDefaultFromRegistry(
  parameters: Record<string, unknown> | undefined | null,
): number {
  const spec = normalizeParamsDef(parameters || {}).strength;
  if (spec && typeof spec.default === 'number') return spec.default;
  return 0.4;
}

/** 图生图是否使用 ``source_fidelity``（标准 img2img 混合）；VL/concat 编辑模型忽略强度。 */
export function img2imgUsesStrength(parameters: Record<string, unknown> | undefined | null): boolean {
  const raw = parameters || {};
  if (raw.edit_use_vl_vision || raw.edit_conditioning_concat) return false;
  return 'strength' in normalizeParamsDef(raw);
}

/** UI 去噪强度 (strength) → edits API ``source_fidelity``（高 strength = 更多改动 = 低 fidelity）。 */
export function strengthToSourceFidelity(strength: unknown, fallback = 0.4): number {
  const s = Number(strength);
  const v = Number.isFinite(s) ? s : fallback;
  return Math.min(0.95, Math.max(0.05, 1 - v));
}

/** Enum inference options declared in models_registry (Composer advanced panel). */
export const COMPOSER_INFERENCE_ENUM_KEYS = ['teacache_mode', 'lemica_mode'] as const;

/** Video composer: TeaCache only (LeMiCa is image Z-Image specific). */
export const VIDEO_INFERENCE_ENUM_KEYS = ['teacache_mode'] as const;

export function hasRegistryParam(
  parameters: Record<string, unknown> | undefined | null,
  key: string,
): boolean {
  return Object.prototype.hasOwnProperty.call(normalizeParamsDef(parameters || {}), key);
}

export function enumParamOptions(spec: NormalizedParamSpec | undefined): string[] {
  if (!spec || !Array.isArray(spec.options)) return [];
  return spec.options.map(String);
}

/** Attach registry enum fields to create/edit API bodies (including explicit ``none``). */
export function appendActiveEnumFields(
  body: Record<string, unknown>,
  params: Record<string, unknown>,
  keys: readonly string[],
  parameters?: Record<string, unknown> | undefined | null,
): void {
  const schema = normalizeParamsDef(parameters || {});
  for (const key of keys) {
    const spec = schema[key];
    if (!spec) continue;
    const raw = params[key] ?? spec.default;
    if (raw === undefined || raw === null || raw === '') continue;
    const val = String(raw).trim().toLowerCase();
    body[key] = val === 'off' ? 'none' : val;
  }
}

/** Latent refine upscaler block when registry declares ``latent_refine_scale``. */
export function appendLatentRefineField(
  body: Record<string, unknown>,
  params: Record<string, unknown>,
  parameters?: Record<string, unknown> | undefined | null,
): void {
  if (!hasRegistryParam(parameters, 'latent_refine_scale')) return;
  const schema = normalizeParamsDef(parameters || {});
  const scaleSpec = schema.latent_refine_scale;
  const fallbackScale = typeof scaleSpec?.default === 'number' ? scaleSpec.default : 1.0;
  const refineScale = Number(params.latent_refine_scale ?? fallbackScale);
  if (!Number.isFinite(refineScale) || refineScale <= 1.0) return;
  const denoiseSpec = schema.latent_refine_denoise;
  const fallbackDenoise = typeof denoiseSpec?.default === 'number' ? denoiseSpec.default : 0.35;
  body.latent_refine = {
    scale: refineScale,
    denoise_strength: Number(params.latent_refine_denoise ?? fallbackDenoise) || fallbackDenoise,
    hires_steps: 0,
    interpolation: 'linear',
  };
}

/** Legacy i18n keys for enum option labels under ``create.*``. */
export function enumOptionI18nKey(paramKey: string, value: string): string | null {
  const map: Record<string, Record<string, string>> = {
    teacache_mode: {
      none: 'teacacheOff',
      auto: 'teacacheAuto',
      quality: 'teacacheQuality',
      medium: 'teacacheMedium',
      fast: 'teacacheFast',
    },
    lemica_mode: {
      none: 'lemicaOff',
      slow: 'lemicaSlow',
      medium: 'lemicaMedium',
      fast: 'lemicaFast',
    },
  };
  return map[paramKey]?.[value] ?? null;
}

export function composerParamLabelI18nKey(paramKey: string): string | null {
  const map: Record<string, string> = {
    teacache_mode: 'teacacheMode',
    lemica_mode: 'lemicaMode',
    latent_refine_scale: 'latentRefineScale',
    latent_refine_denoise: 'latentRefineDenoise',
  };
  return map[paramKey] ?? null;
}

export function composerParamHintI18nKey(paramKey: string): string | null {
  const map: Record<string, string> = {
    teacache_mode: 'teacacheHint',
    lemica_mode: 'lemicaHint',
  };
  return map[paramKey] ?? null;
}

export function hasDeviation(
  parameters: Record<string, unknown> | undefined | null,
  target: Record<string, unknown>,
  opts?: { ignoreKeys?: string[] }
): boolean {
  const ignore = new Set(opts?.ignoreKeys || ['strength', 'controlnet_strength']);
  const n = normalizeParamsDef(parameters || {});
  for (const [key, spec] of Object.entries(n)) {
    if (ignore.has(key)) continue;
    if (!isRenderableScalar(key, spec)) continue;
    const def = spec.default;
    if (def !== undefined && target[key] !== def) return true;
  }
  const pair = resolutionPair(n);
  if (pair) {
    if (target.width !== pair.width.default || target.height !== pair.height.default) {
      return true;
    }
  }
  if (target.lora) return true;
  if (target.seed != null && String(target.seed).trim() !== '') return true;
  return false;
}
