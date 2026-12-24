import { api } from '@/utils/api';
import type { AssetRow } from '@/types';
import { assetUrl } from './cutModel';

export async function listAudioAssets(): Promise<AssetRow[]> {
  const result = await api.gen.listAssets('audio', 200, 0);
  return result.items ?? [];
}

export function audioAssetName(asset: AssetRow): string {
  return String(asset.metadata?.title || asset.metadata?.name || asset.path?.split('/').pop() || asset.id);
}

/** Length of an audio asset as the browser reads it. */
export function audioSeconds(assetId: string): Promise<number> {
  return new Promise((resolve, reject) => {
    const audio = new Audio();
    audio.preload = 'metadata';
    audio.onloadedmetadata = () => resolve(audio.duration);
    audio.onerror = () => reject(new Error(`cannot read audio ${assetId}`));
    audio.src = assetUrl(assetId);
  });
}
