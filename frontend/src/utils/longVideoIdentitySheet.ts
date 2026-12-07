import type { CharacterIdentityAngle } from '@/types';
import { api } from '@/utils/api';
import { IDENTITY_SHEET_PIXELS, identitySheetCropRects } from '@/utils/longVideoEpisode';

export type IdentitySheetCrop = {
  sheetAssetId: string;
  faceAssetId: string;
  views: Partial<Record<CharacterIdentityAngle, { asset_id: string; crop: { x: number; y: number; width: number; height: number } }>>;
};

/** Slice the generated 2:1 sheet into model-sized 2:3 views plus a 1:1 face crop. */
export async function cropIdentitySheet(sheetAssetId: string): Promise<IdentitySheetCrop> {
  const rects = identitySheetCropRects(IDENTITY_SHEET_PIXELS.width, IDENTITY_SHEET_PIXELS.height);
  const [front, threeQuarter, profile, face] = await Promise.all([
    api.gen.cropAsset(sheetAssetId, rects.front),
    api.gen.cropAsset(sheetAssetId, rects.three_quarter),
    api.gen.cropAsset(sheetAssetId, rects.profile),
    api.gen.cropAsset(sheetAssetId, rects.face),
  ]);
  return {
    sheetAssetId,
    faceAssetId: face.id,
    views: {
      front: { asset_id: front.id, crop: rects.front },
      three_quarter: { asset_id: threeQuarter.id, crop: rects.three_quarter },
      profile: { asset_id: profile.id, crop: rects.profile },
    },
  };
}
