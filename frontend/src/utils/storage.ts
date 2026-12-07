/**
 * Client-side persistent storage keys
 */
export const DQ_STORAGE = Object.freeze({
  LANG: 'dq-studio.lang',
  THEME: 'dq-studio.theme',
  ACTIVE_PAGE: 'dq-studio.activePage',
  SETTINGS_TAB: 'dq-studio.settingsTab',
  IMG2IMG_REF: 'dq-studio.img2imgRef',
  IMPORTED_MODELS: 'dq-studio.importedModels',
  IMAGE_CREATE_PROMPT_DRAFT: 'dq-studio.imageCreatePromptDraft',
  VIDEO_CREATE_PROMPT_DRAFT: 'dq-studio.videoCreatePromptDraft',
  AUDIO_CREATE_PROMPT_DRAFT: 'dq-studio.audioCreatePromptDraft',
  AUDIO_CREATE_LYRICS_DRAFT: 'dq-studio.audioCreateLyricsDraft',
  COPILOT_HANDOFF: 'dq-studio.copilotHandoff',
  COPILOT_NAV: 'dq-studio.copilotNav',
  COPILOT_CARDS_COLLAPSED: 'dq-studio.copilotCardsCollapsed',
  MODELS_CATEGORY: 'dq-studio.modelsCategory',
  MODEL_FILTER_INSTALLED: 'dq-studio.modelFilterInstalled',
  MODEL_FILTER_COMMERCIAL: 'dq-studio.modelFilterCommercial',
  MODEL_FILTER_CURRENT_ONLY: 'dq-studio.modelFilterCurrentOnly',
  IMAGE_LAST_SIZE: 'dq-studio.imageLastSize',
  /** Per image model id → ``WxH`` (bump suffix when preset schema changes). */
  IMAGE_SIZE_BY_MODEL: 'dq-studio.imageSizeByModel.v5',
  VIDEO_LAST_SIZE: 'dq-studio.videoLastSize',
  /** Per video model id → ``WxH`` (bump suffix when preset schema changes). */
  VIDEO_SIZE_BY_MODEL: 'dq-studio.videoSizeByModel.v5',
  // Per-mode model cache
  IMAGE_MODEL_TEXT2IMG: 'dq-studio.imageModel.text2img',
  IMAGE_MODEL_IMG2IMG: 'dq-studio.imageModel.img2img',
  IMAGE_MODEL_RETOUCH: 'dq-studio.imageModel.retouch',
  IMAGE_MODEL_EXTEND: 'dq-studio.imageModel.extend',
  IMAGE_MODEL_UPSCALE: 'dq-studio.imageModel.upscale',
  VIDEO_MODEL_CREATE: 'dq-studio.videoModel.create',
  VIDEO_MODEL_ANIMATE: 'dq-studio.videoModel.animate',
  VIDEO_MODEL_EDIT: 'dq-studio.videoModel.edit',
  VIDEO_MODEL_UPSCALE: 'dq-studio.videoModel.upscale',
  AUDIO_MODEL_CREATE: 'dq-studio.audioModel.create',
  AUDIO_MODEL_COVER: 'dq-studio.audioModel.cover',
  CANVAS_IMAGE: 'dq-studio.canvas.image',
  CANVAS_VIDEO: 'dq-studio.canvas.video',
  CANVAS_AUDIO: 'dq-studio.canvas.audio',
  CANVAS_ACTIVE_SESSION: 'dq-studio.canvas.activeSession.image',
  CANVAS_ACTIVE_SESSION_VIDEO: 'dq-studio.canvas.activeSession.video',
  CANVAS_ACTIVE_SESSION_AUDIO: 'dq-studio.canvas.activeSession.audio',
  CANVAS_AUTO_ADD: 'dq-studio.canvas.autoAddResults',
  CANVAS_AUTO_ADD_VIDEO: 'dq-studio.canvas.autoAddResults.video',
  CANVAS_AUTO_ADD_AUDIO: 'dq-studio.canvas.autoAddResults.audio',
  IMAGE_VIEW_MODE: 'dq-studio.imageViewMode',
  VIDEO_VIEW_MODE: 'dq-studio.videoViewMode',
  AUDIO_VIEW_MODE: 'dq-studio.audioViewMode',
  CANVAS_PNG_EXPORT_OPTS: 'dq-studio.canvas.pngExportOpts',
  CANVAS_COMPOSER_COLLAPSED_IMAGE: 'dq-studio.canvas.composerCollapsed.image',
  CANVAS_COMPOSER_COLLAPSED_VIDEO: 'dq-studio.canvas.composerCollapsed.video',
  CANVAS_COMPOSER_COLLAPSED_AUDIO: 'dq-studio.canvas.composerCollapsed.audio',
  COMPOSER_DRAWER_IMAGE: 'dq-studio.composerDrawer.image',
  COMPOSER_DRAWER_VIDEO: 'dq-studio.composerDrawer.video',
  COMPOSER_DRAWER_AUDIO: 'dq-studio.composerDrawer.audio',
  COMPOSER_DRAWER_AVATAR: 'dq-studio.composerDrawer.avatar',
  CANVAS_WORKSPACE_HINT: 'dq-studio.canvas.workspaceHint',
  CANVAS_REGION_GUIDES: 'dq-studio.canvas.regionGuides',
  LORA_TRAIN_DRAFT: 'dq-studio.lora-train-draft',
  SETUP_HINT_DISMISSED: 'dq-studio.setupHintDismissed',
  LONG_VIDEO_EPISODE: 'dq-studio.longVideo.episode',
  LONG_VIDEO_SERIES_ID: 'dq-studio.longVideo.seriesId.v1',
  /** Browser copy of server ``http_api_key`` for non-loopback /api (and SSE query). */
  HTTP_API_KEY: 'dq-studio.httpApiKey',
} as const);

export type StorageKey = (typeof DQ_STORAGE)[keyof typeof DQ_STORAGE];

export function getItem(key: StorageKey): string | null {
  return localStorage.getItem(key);
}

export function setItem(key: StorageKey, value: string): void {
  localStorage.setItem(key, value);
}

export function removeItem(key: StorageKey): void {
  localStorage.removeItem(key);
}

/** Read-once draft handoff (e.g. Assistant → create views). */
export function consumeStringDraft(key: StorageKey): string | null {
  try {
    const raw = localStorage.getItem(key);
    if (!raw) return null;
    localStorage.removeItem(key);
    return raw;
  } catch {
    return null;
  }
}