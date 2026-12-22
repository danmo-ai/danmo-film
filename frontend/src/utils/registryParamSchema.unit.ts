/**
 * Lightweight unit checks for cloud price-tier resolution presets.
 * Run: npx tsx src/utils/registryParamSchema.unit.ts
 */

import {
  buildResolutionSizeOptions,
  formatResolutionOptionLabel,
  imageSizeForTarget,
  pickResolutionForModel,
  type ResolutionCapability,
} from './registryParamSchema';

function assert(cond: unknown, msg: string): asserts cond {
  if (!cond) throw new Error(msg);
}

const seedanceTiers: ResolutionCapability = {
  supported_resolutions: ['480P', '720P', '1080P'],
  resolution_presets: [
    { tier: '480P', landscape: '864x480', portrait: '480x864' },
    { tier: '720P', landscape: '1248x704', portrait: '704x1248' },
    { tier: '1080P', landscape: '1920x1088', portrait: '1088x1920' },
  ],
};

const seedance = buildResolutionSizeOptions(undefined, seedanceTiers);
assert(seedance.length === 6, 'three tiers expand to landscape + portrait');
assert(seedance[0]?.value === '1248x704', '720P landscape is the default pick');
assert(seedance[0]?.tier === '720P', 'default option keeps its price tier');
assert(seedance.some((o) => o.value === '480x864' && o.tier === '480P'), 'portrait option keeps tier');
assert(seedance.some((o) => o.value === '1088x1920' && o.tier === '1080P'), '1080P portrait is present');
assert(
  formatResolutionOptionLabel(seedance[0]!) === '720P · 1248×704 (16:9)',
  'label shows price tier and pixels',
);

const miniMaxTiers: ResolutionCapability = {
  supported_resolutions: ['768P', '2K'],
  resolution_presets: [
    { tier: '480P', landscape: '864x480', portrait: '480x864' },
    { tier: '768P', landscape: '1344x768', portrait: '768x1344' },
    { tier: '2K', landscape: '2560x1440', portrait: '1440x2560' },
  ],
};
const miniMax = buildResolutionSizeOptions(undefined, miniMaxTiers);
assert(miniMax.length === 4, 'only supported tiers are offered');
assert(!miniMax.some((o) => o.tier === '480P'), 'unsupported 480P preset is filtered out');
assert(miniMax[0]?.value === '1344x768', '768P landscape default for H3');

const ltxExplicit: ResolutionCapability = {
  supported_resolutions: ['1280x720', '720x1280', '1920x1080', '1080x1920'],
  resolution_presets: [
    { tier: '720P', landscape: '1280x720', portrait: '720x1280' },
    { tier: '1080P', landscape: '1920x1080', portrait: '1080x1920' },
  ],
};
const ltx = buildResolutionSizeOptions(undefined, ltxExplicit);
assert(ltx.length === 4, 'explicit WxH capability shrinks to its supported pairs');
assert(ltx[0]?.value === '1280x720', 'explicit 720P landscape default');

const labelsOnly: ResolutionCapability = { supported_resolutions: ['480P', '768P', '2K'] };
const expanded = buildResolutionSizeOptions(undefined, labelsOnly);
assert(expanded.length === 6, 'built-in tier table expands labels without presets');
assert(expanded.some((o) => o.value === '854x480'), 'generic 480P landscape');
assert(expanded.some((o) => o.value === '768x1344'), 'generic 768P portrait');
assert(expanded.some((o) => o.value === '2560x1440'), 'generic 2K landscape');

const registryPresets = {
  resolution_presets: { options: ['1024x1024', '768x768'], default: '768x768' },
};
const registry = buildResolutionSizeOptions(registryPresets, seedanceTiers);
assert(registry.length === 2, 'registry size schema wins over cloud tiers');
assert(registry[0]?.value === '768x768', 'registry default is honored');

assert(pickResolutionForModel(undefined, null, seedanceTiers) === '1248x704', 'default pick is 720P landscape');
assert(pickResolutionForModel(undefined, '1088x1920', seedanceTiers) === '1088x1920', 'saved portrait is kept');
assert(
  pickResolutionForModel(undefined, '720x1280', seedanceTiers) === '704x1248',
  'a vertical series stays vertical on the model tier',
);
assert(
  pickResolutionForModel(undefined, '1280x704', seedanceTiers) === '1248x704',
  'unsupported saved size falls back to the verified tier default',
);
assert(
  pickResolutionForModel(undefined, '1280x704', {}) === '1280x704',
  'custom size stays selectable when the model has no size schema',
);

const imageSchema = {
  width: { type: 'enum', options: [512, 1024], default: 1024 },
  height: { type: 'enum', options: [512, 1024], default: 1024 },
};
assert(
  imageSizeForTarget(imageSchema, { width: 1280, height: 720 }) === '1024x512',
  'image model target maps onto its own size enum',
);
assert(
  imageSizeForTarget(undefined, { width: 1248, height: 704 }) === '1248x704',
  'image model without a size schema keeps the series target',
);

const fallback = buildResolutionSizeOptions(undefined, {});
assert(fallback[0]?.value === '1280x720', 'unknown cloud model falls back to 720P landscape');

console.log('registryParamSchema.unit: ok');
