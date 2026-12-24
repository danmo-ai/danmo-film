import axios from 'axios';
import type {
  AssetRow,
  CanvasSessionDetail,
  CanvasSessionState,
  CanvasSessionSummary,
  GalleryGroup,
  GalleryItem,
  ModelConfig,
  LongVideoEpisodeDetail,
  LongVideoEpisodeState,
  LongVideoEpisodeSummary,
  LongVideoSeriesDetail,
  LongVideoSeriesEpisodeSummary,
  LongVideoSeriesState,
  LongVideoSeriesSummary,
  PrevizWorldSummary,
  WorldProposalItem,
  WorldSet,
  LongVideoShotState,
  NovelAuditResult,
  NovelBibleResult,
  NovelCandidateResult,
  NovelChapterBoundary,
  NovelImportResult,
  NovelLockResult,
  NovelPlanConfig,
  NovelPlanResult,
  NovelSelectionEntry,
  NovelWriteEpisode,
  ProductionRunOptions,
  ProductionJobStart,
  ProductionSnapshot,
  ProductionEntityInput,
  ProductionReferenceBinding,
  ShotProductionEditPayload,
  ArtifactRef,
  ArtifactInventoryInput,
  ProductionReviewPacket,
  DialogueAudioResult,
  ImpactReport,
  MediaReviewResult,
  VoiceItem,
  VoicePreset,
  VisualStyle,
  ProductionRecord,
  ScriptDialogueLine,
  Job,
  RegistryData,
  SettingsData,
  ScriptPipeline,
  SystemInfo,
} from '@/types';
import { DQ_STORAGE, getItem } from '@/utils/storage';
import { ScriptParseError, type ScriptParseQualityIssue } from '@/utils/scriptParseError';
import type { MediaGroupView, MediaGroupPreview, GroupMediaBoard, EdlTimeline, OmniGenerationSemantic, PrevizHandoff } from '@/utils/omniRequestCompile';

export type { ProductionRunOptions, ArtifactInventoryInput, ProductionReviewPacket } from '@/types';

/** Terminal payload emitted by a job stream. */
export interface JobDonePayload {
  job_id: string;
  status: string;
  error?: string;
  asset_ids: string[];
  result?: Record<string, unknown>;
}

export type FilmLlmModelParams = {
  context_window?: number;
  max_output_tokens?: number;
  temperature?: number;
  top_p?: number;
  /** Reasoning level value: off|low|medium|high|max (dialect only encodes it). */
  thinking_mode?: string;
  thinking_budget?: number;
};

/** Per-model video capability (providers.video_model_params), keyed by bare model id. */
/** Verified omni capability catalog entry (providers.video_model_params).
 * Capabilities are config-owned facts. */
export type FilmVideoModelParams = {
  omni_multishot?: boolean;
  reference_group?: boolean;
  audio_driven?: boolean;
  native_audio?: boolean;
  reference_image?: boolean;
  reference_video?: boolean;
  reference_audio?: boolean;
  keyframed_shot?: boolean;
  first_frame?: boolean;
  last_frame?: boolean;
  video_extend?: boolean;
  max_group_duration?: number;
  min_group_duration?: number;
  max_references?: number;
  supported_resolutions?: string[];
  /** Vendor price tiers expanded to landscape (16:9) and portrait (9:16) sizes. */
  resolution_presets?: Array<{ tier: string; landscape: string; portrait: string }>;
  fps?: number[];
};

/** Per-model image capability (providers.image_model_params). */
export type FilmImageModelParams = {
  modes?: string[];
  protocol?: string;
  max_reference_images?: number;
};

export type FilmEnabledLlmModel = {
  /** Create-page value: provider_id/model_id */
  ref: string;
  /** Bare model id (upstream + llm_model_params key) */
  id: string;
  label: string;
  provider_id: string;
  provider_label: string;
  protocol: string;
  reasoning_dialect?: string;
  context_window?: number;
  max_output_tokens?: number;
  temperature?: number;
  top_p?: number;
  thinking_mode?: string;
  thinking_budget?: number;
};

export type FilmCatalogProvider = {
  id: string;
  name: string;
  types?: string[];
  model_count?: number;
};

export type FilmCatalogModel = {
  id: string;
  name: string;
  type: string;
  family?: string;
  status?: string;
  release_date?: string;
  modalities?: unknown;
  capabilities?: unknown;
  limit?: unknown;
};

export type FilmVendorMap = {
  catalog_provider_id: string;
  film_vendor: string;
  media: string;
  plan: boolean;
  supported: boolean;
  base_url: string;
  note: string;
};

export type FilmModelType = 'chat' | 'image' | 'video' | 'speech';

export type FilmProviderModelMetadata = {
  provider: {
    id: string;
    name?: string;
    api?: string | null;
    env?: string[];
  };
  model: {
    id: string;
    name?: string;
    release_date?: string;
    modalities?: { input?: string[]; output?: string[] };
    capabilities?: Record<string, unknown>;
    limit?: Record<string, unknown>;
    extra?: Record<string, unknown>;
  };
};

export type FilmModelSetting = {
  enabled: boolean;
  type: FilmModelType | string;
  metadata?: FilmProviderModelMetadata | null;
};

export type FilmProviderSettings = {
  name: string;
  catalog_provider_id: string;
  base_url: string;
  media_base_url?: string;
  api_key?: string;
  protocol?: string;
  auth_style?: string;
  dialect?: string;
  env?: string[];
  film_vendor?: string;
  enabled?: boolean;
  models: Record<string, FilmModelSetting>;
};

export type FilmSettingsPayload = {
  version?: number;
  defaults: {
    chat?: string;
    image?: string;
    video?: string;
    speech?: string;
    story_llm?: string;
    direction_llm?: string;
    review_llm?: string;
    blueprint_intent_review?: boolean;
    blueprint_review?: boolean;
    blueprint_thinking?: boolean;
  };
  providers: Record<string, FilmProviderSettings>;
  model_params?: {
    llm?: Record<string, FilmLlmModelParams>;
    video?: Record<string, FilmVideoModelParams>;
    image?: Record<string, FilmImageModelParams>;
  };
};

export type FilmSettingsResponse = FilmSettingsPayload & {
  paths?: Record<string, string>;
};

export function providerModelLabel(modelId: string, model?: FilmModelSetting): string {
  return String(model?.metadata?.model?.name || modelId);
}

const API_BASE = '';

/** Default REST timeout; generation/training use task SSE — not this client. */
const DEFAULT_REQUEST_TIMEOUT_MS = 30_000;
/** Dataset auto-caption (vision LLM per image) and bulk uploads can run many minutes. */
// Matches the backend's productionRunTimeout: a full blueprint run with the
// auto-repair loop can legitimately take many minutes on a real provider.
const LONG_REQUEST_TIMEOUT_MS = 1_200_000;
/** Single-round local LLM (prompt enhance, lyrics, vision caption) — includes cold model load. */
const LLM_REQUEST_TIMEOUT_MS = 180_000;
/** Multi-round LLM (Plan → Expand batches → Continuity), e.g. long-video storyboard. */
const LLM_MULTI_ROUND_TIMEOUT_MS = 300_000;

/** OpenAI chat.completion response. */
export type ChatCompletionResult = {
  id: string;
  object: string;
  created: number;
  model: string;
  choices: Array<{ message: { role: string; content: string } }>;
  usage?: Record<string, unknown>;
};

export function completionText(res: ChatCompletionResult): string {
  return (res.choices?.[0]?.message?.content ?? '').trim();
}

export type LongVideoChapterAnalyzeShot = Partial<LongVideoShotState> & {
  id?: string;
  order?: number;
  duration_sec?: number;
  dialogue_lines?: ScriptDialogueLine[];
};

export type ScriptParsePipelineCharacter = {
  id: string;
  name: string;
  default_look_id: string;
  looks: Array<{
    id: string;
    label: string;
    body: string;
    decision?: string;
    scope?: string;
    episode_only?: boolean;
  }>;
  decision?: string;
  scope?: string;
  episode_only?: boolean;
  visual_identity?: string;
  identity_baseline?: string;
  role?: string;
  aliases?: string[];
  age_range?: string;
  gender_presentation?: string;
  voice_manner?: string;
  voice_preset_id?: string;
  voice_description?: string;
  performance_notes?: string;
};

export type ScriptParsePipelineScene = {
  id: string;
  name: string;
  default_look_id: string;
  looks: Array<{
    id: string;
    label: string;
    body: string;
    decision?: string;
    scope?: string;
    episode_only?: boolean;
  }>;
  decision?: string;
  scope?: string;
  episode_only?: boolean;
  spatial_layout_json?: Record<string, unknown>;
};

export type ScriptParsePipelineResult = {
  script_pipeline: ScriptPipeline;
  characters?: ScriptParsePipelineCharacter[];
  scenes?: ScriptParsePipelineScene[];
  scene_beats?: Array<{ order: number; title?: string; beat: string }>;
  shots?: LongVideoChapterAnalyzeShot[];
  synopsis?: string;
  mood?: string;
  style_anchor?: string;
  llm_calls?: number;
  parse_run_id?: string;
  episode_id?: string;
  /** Server-persisted episode state; use it instead of a racing client merge. */
  episode_state?: LongVideoEpisodeState;
};

export type LongVideoEpisodeActivityItem = {
  id: string;
  episode_id: string;
  category: string;
  event_type: string;
  phase?: string;
  status?: string;
  summary?: string;
  task_id?: string | null;
  parse_run_id?: string | null;
  shot_id?: string;
  detail?: Record<string, unknown>;
  created_at: string;
};

export type LongVideoParseRunDetail = {
  parse_run_id: string;
  episode_id: string;
  status: string;
  started_at?: string;
  completed_at?: string;
  summary?: string;
  detail?: Record<string, unknown>;
  phases?: Array<{ phase?: string; message?: string; at?: string }>;
  events?: LongVideoEpisodeActivityItem[];
};

export type ModelCallLog = {
  id: string;
  kind: 'llm' | 'image' | 'video' | 'audio' | string;
  operation: string;
  provider: string;
  model: string;
  series_id?: string;
  episode_id?: string;
  episode_title?: string;
  series_title?: string;
  task_id?: string;
  job_id?: string;
  run_id?: string;
  step?: string;
  attempt?: number;
  status: string;
  duration_ms: number;
  input_tokens?: number;
  output_tokens?: number;
  cache_read_tokens?: number;
  cache_creation_tokens?: number;
  error?: string;
  request?: Record<string, unknown>;
  response?: Record<string, unknown>;
  created_at: string;
  updated_at: string;
};

export type ModelCallRunStep = {
  name: string;
  calls: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens?: number;
  duration_ms: number;
  status: string;
  error?: string;
};

export type ModelCallRun = {
  id: string;
  inferred: boolean;
  operation: string;
  episode_id?: string;
  episode_title?: string;
  series_id?: string;
  series_title?: string;
  models: string[];
  status: string;
  started_at: string;
  finished_at: string;
  duration_ms: number;
  call_count: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_creation_tokens: number;
  error?: string;
  steps: ModelCallRunStep[];
  calls: ModelCallLog[];
};

const client = axios.create({
  baseURL: API_BASE,
  timeout: DEFAULT_REQUEST_TIMEOUT_MS,
  paramsSerializer: (params) => {
    const searchParams = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) {
      if (value === undefined || value === null) continue;
      if (Array.isArray(value)) {
        value.forEach((v) => searchParams.append(key, String(v)));
      } else {
        searchParams.append(key, String(value));
      }
    }
    return searchParams.toString();
  },
});

/**
 * Film / cloud providers may return `models` as an array
 * (`[{ id, label, media, modes }]`); the UI expects a Make-style
 * `models: Record<id, config>` with `actions.create|animate`.
 */
export function normalizeGenerationRegistry(raw: unknown): RegistryData {
  if (!raw || typeof raw !== 'object') return { models: {} };
  const data = raw as Record<string, unknown>;
  const modelsField = data.models;
  if (modelsField && !Array.isArray(modelsField) && typeof modelsField === 'object') {
    return data as RegistryData;
  }
  const list = Array.isArray(modelsField)
    ? modelsField
    : Array.isArray(data.items)
      ? data.items
      : [];
  const models: Record<string, ModelConfig> = {};
  for (const row of list) {
    if (!row || typeof row !== 'object') continue;
    const m = row as Record<string, unknown>;
    const id = String(m.id || '').trim();
    if (!id) continue;
    const modes = Array.isArray(m.modes) ? m.modes.map(String) : [];
    const mediaRaw = String(m.media || '').toLowerCase();
    const media =
      mediaRaw === 'image' || mediaRaw === 'video'
        ? mediaRaw
        : modes.some((x) => x === 't2i' || x === 'i2i')
          ? 'image'
          : 'video';
    const label = (m.label as string | undefined) || (m.name as string | undefined) || id;
    models[id] = {
      ...(m as ModelConfig),
      name: label,
      media,
      actions: {
        create: media === 'image' || modes.includes('t2i'),
        animate: media === 'video' || modes.includes('i2v') || modes.includes('t2v') || modes.includes('flf'),
        edit: modes.includes('i2i') || modes.includes('img2img'),
      },
      parameters: (m.parameters as Record<string, unknown>) || {},
    };
  }
  return { ...data, models };
}

client.interceptors.request.use((config) => {
  const lang = getItem(DQ_STORAGE.LANG) || 'zh';
  config.headers = config.headers ?? {};
  config.headers['Accept-Language'] = lang;
  const apiKey = (getItem(DQ_STORAGE.HTTP_API_KEY) || '').trim();
  if (apiKey && !config.headers.Authorization && !config.headers['X-API-Key']) {
    config.headers.Authorization = `Bearer ${apiKey}`;
  }
  return config;
});

client.interceptors.response.use(
  (res) => res,
  (error) => {
    const detail = error?.response?.data?.detail;
    if (typeof detail === 'string' && detail.trim()) {
      error.message = detail.trim();
    }
    return Promise.reject(error);
  },
);

/** Append ``api_key`` for EventSource (cannot set Authorization headers). */
export function withAccessApiKey(url: string): string {
  const apiKey = (getItem(DQ_STORAGE.HTTP_API_KEY) || '').trim();
  if (!apiKey) return url;
  const sep = url.includes('?') ? '&' : '?';
  return `${url}${sep}api_key=${encodeURIComponent(apiKey)}`;
}

/**
 * Async handle from a media submit body. Film always returns `job_id`; the
 * provider task id is kept as a fallback for older responses and direct
 * provider calls. Poll/wait through `api.jobs.*` when a job id is present.
 */
export function jobIdFromSubmitResponse(res: unknown): string {
  if (res == null || typeof res !== 'object') return '';
  const id = (res as Record<string, unknown>).job_id;
  if (id == null) return '';
  const text = String(id).trim();
  return text === '<nil>' ? '' : text;
}

export function taskIdFromSubmitResponse(res: unknown): string {
  if (res == null || typeof res !== 'object') return '';
  const top = res as Record<string, unknown>;
  const jobId = jobIdFromSubmitResponse(res);
  if (jobId) return jobId;
  const candidates: string[] = [];
  const direct = top.id;
  if (direct != null && String(direct).trim() !== '' && String(direct) !== '<nil>') {
    candidates.push(String(direct).trim());
  }
  const task = top.task;
  if (task != null && typeof task === 'object') {
    const nested = (task as Record<string, unknown>).id;
    if (nested != null && String(nested).trim() !== '' && String(nested) !== '<nil>') {
      candidates.push(String(nested).trim());
    }
  }
  // Prefer routable profile_id:native_id when both forms are present.
  const prefixed = candidates.find((id) => id.includes(':'));
  if (prefixed) return prefixed;
  return candidates[0] || '';
}


async function parseScriptParseStream<T>(
  path: string,
  body: Record<string, unknown>,
  onProgress?: (phase: string, message: string) => void,
  onCheckpoint?: (data: T) => void,
): Promise<T> {
  const lang = getItem(DQ_STORAGE.LANG) || 'zh';
  const res = await fetch(path, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'Accept-Language': lang,
    },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    let detail = res.statusText;
    try {
      const errBody = (await res.json()) as { detail?: string };
      if (errBody.detail) detail = String(errBody.detail);
    } catch {
      /* ignore */
    }
    throw new Error(detail);
  }
  if (!res.body) {
    throw new Error('empty stream body');
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let finalResult: T | null = null;
  let latestCheckpoint: T | null = null;
  let lastStage = '';

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const chunks = buffer.split('\n\n');
    buffer = chunks.pop() ?? '';
    for (const chunk of chunks) {
      const lines = chunk.split('\n');
      const eventLine = lines.find((l) => l.startsWith('event: '));
      const dataLine = lines.find((l) => l.startsWith('data: '));
      if (!dataLine) continue;
      const sseEvent = eventLine ? eventLine.slice(7).trim() : '';
      const payload = JSON.parse(dataLine.slice(6)) as {
        event?: string;
        stage?: string;
        phase?: string;
        scene_id?: string;
        message?: string;
        pass?: string;
        detail?: string;
        error?: string;
        quality_issues?: ScriptParseQualityIssue[];
        script_pipeline?: import('@/types').ScriptPipeline;
        data?: T;
      } & T;
      const ev = sseEvent || payload.event || '';
      if (ev === 'progress') {
        const phase = payload.stage || payload.phase || 'progress';
        const msg = payload.message ?? phase;
        lastStage = payload.stage || lastStage;
        onProgress?.(phase, payload.scene_id ? `${payload.scene_id}: ${msg}` : msg);
      } else if (ev === 'checkpoint') {
        latestCheckpoint = (payload.data ?? payload) as T;
        onCheckpoint?.(latestCheckpoint);
      } else if (ev === 'review_retry') {
        onProgress?.('review_retry', payload.pass ?? payload.message ?? 'review_retry');
      } else if (ev === 'result') {
        finalResult = (payload.data ?? payload) as T;
      } else if (ev === 'error') {
        throw new ScriptParseError(
          payload.error || payload.detail || 'script parse failed',
          payload.quality_issues ?? [],
          {
            stage: payload.stage,
            scriptPipeline: payload.script_pipeline,
          },
        );
      }
    }
  }
  if (!finalResult) {
    throw new ScriptParseError(
      `script parse stream ended without result${lastStage ? ` at ${lastStage}` : ''}`,
      [],
      {
        stage: lastStage || undefined,
        scriptPipeline: (latestCheckpoint as { script_pipeline?: import('@/types').ScriptPipeline } | null)?.script_pipeline,
      },
    );
  }
  return finalResult;
}

function assetRowToGalleryItem(a: AssetRow): GalleryItem {
  const aid = a.id;
  const meta = { ...(a.metadata || {}) };
  const rawPath = String(a.path || '');
  const base = rawPath.split(/[/\\]/).filter(Boolean).pop() || aid;
  const thumb = a.thumbnail_url || `${API_BASE}/api/assets/${aid}/thumbnail`;
  const durRaw = a.duration_seconds != null ? a.duration_seconds : (meta.duration_seconds as number | undefined);
  const duration_seconds =
    durRaw != null && Number.isFinite(Number(durRaw)) ? Number(durRaw) : null;
  return {
    path: `asset:${aid}`,
    name: base,
    width: Number(a.width || meta.width || 0),
    height: Number(a.height || meta.height || 0),
    duration_seconds,
    created_at: String(a.created_at || ''),
    title: String(meta.title || ''),
    prompt: String(meta.prompt || ''),
    model: String(meta.model || ''),
    thumbnail: thumb,
    source_task_id: String(a.source_task_id || meta.source_task_id || ''),
    source_action: a.source_action ?? (meta.source_action as string | null | undefined) ?? null,
    metadata: {
      ...meta,
      ...(duration_seconds != null ? { duration_seconds } : {}),
      asset_kind:
        a.kind != null && String(a.kind).trim() !== '' ? String(a.kind) : 'image',
      ...(a.parent_asset_id ? { parent_asset_id: a.parent_asset_id } : {}),
      ...(a.relation_type ? { relation_type: a.relation_type } : {}),
    },
  };
}

export const api = {
  gallery: {
    async listImages(limit = 40, offset = 0, options: Record<string, unknown> = {}): Promise<GalleryItem[]> {
      const lim = Number(limit) || 40;
      const off = Number(offset) || 0;
      const params = { limit: lim, offset: off, exclude_upload_refs: true, ...options };
      const data = await api.gen.listAssets(null, lim, off, params);
      const rows = (data.items || []).map(assetRowToGalleryItem);
      return rows;
    },

    getImageUrl(path: string): string {
      if (!path.startsWith('asset:')) {
        throw new Error('expected asset:id');
      }
      const id = path.slice('asset:'.length);
      return `${API_BASE}/api/assets/${id}/file`;
    },

    async deleteImage(path: string): Promise<unknown> {
      if (!path.startsWith('asset:')) {
        throw new Error('expected asset:id');
      }
      const id = path.slice('asset:'.length);
      return api.gen.deleteAsset(id);
    },

    async batchDeleteImages(paths: string[]): Promise<unknown> {
      const ids = paths
        .filter((p) => p.startsWith('asset:'))
        .map((p) => p.slice('asset:'.length));
      return api.gen.batchDeleteAssets(ids);
    },

    async uploadImage(file: File): Promise<unknown> {
      const formData = new FormData();
      formData.append('file', file);
      const response = await client.post('/api/gallery/upload', formData, {
        headers: { 'Content-Type': 'multipart/form-data' },
      });
      return response.data;
    },

    async listGroups(
      kind: 'image' | 'video' | 'audio' | null = null,
      limit = 100,
      offset = 0,
    ): Promise<GalleryGroup[]> {
      const params: Record<string, unknown> = { limit, offset };
      if (kind) params.kind = kind;
      const response = await client.get('/api/assets/groups', { params });
      const rows = (response.data.items || []).map((g: Record<string, unknown>) => ({
        id: String(g.id || ''),
        title: String(g.title || ''),
        kind: String(g.kind || 'mixed'),
        asset_count: Number(g.asset_count || 0),
        preview_assets: ((g.preview_assets as unknown[]) || []).map((a) => assetRowToGalleryItem(a as AssetRow)),
        created_at: String(g.created_at || ''),
        updated_at: String(g.updated_at || ''),
        metadata: (g.metadata as Record<string, unknown>) || {},
      }));
      return rows;
    },

    groupFileUrl(groupId: string): string {
      return `${API_BASE}/api/assets/groups/${encodeURIComponent(groupId)}`;
    },
  },

  adapters: {
    async list(forModel?: string): Promise<unknown> {
      const params = forModel ? { for_model: forModel } : {};
      const response = await client.get('/api/adapters', { params });
      return response.data;
    },
  },

  models: {
    async list(params: Record<string, unknown> = {}): Promise<unknown> {
      const response = await client.get('/api/models', { params });
      return response.data;
    },

    async install(modelId: string, body: Record<string, unknown> = {}): Promise<unknown> {
      const response = await client.post(
        `/api/models/${encodeURIComponent(modelId)}/install`,
        body
      );
      return response.data;
    },

    async deleteVersion(modelId: string, versionKey: string): Promise<unknown> {
      const response = await client.delete(
        `/api/models/${encodeURIComponent(modelId)}/versions/${encodeURIComponent(versionKey)}`
      );
      return response.data;
    },

    async installBatch(
      modelIds: string[],
      items?: Array<{ model_id: string; version_key?: string }>,
    ): Promise<unknown> {
      const body = items && items.length > 0
        ? { items: items.map((row) => ({ model_id: row.model_id, version: row.version_key })) }
        : { model_ids: modelIds };
      const response = await client.post('/api/models/install-batch', body);
      return response.data;
    },
  },

  setup: {
    async getRecommendations(): Promise<unknown> {
      const response = await client.get('/api/setup/recommendations');
      return response.data;
    },
  },

  download: {
    async startDownload(url: string, targetName: string, type = 'model'): Promise<unknown> {
      const response = await client.post('/api/download/start', {
        url,
        target_name: targetName,
        type,
      });
      return response.data;
    },

    async listDownloads(): Promise<unknown> {
      const response = await client.get('/api/download/tasks');
      return response.data;
    },

    async cancel(taskId: string): Promise<void> {
      await client.post(`/api/download/cancel/${encodeURIComponent(taskId)}`);
    },

    async delete(taskId: string): Promise<void> {
      await client.delete(`/api/download/tasks/${encodeURIComponent(taskId)}`);
    },

    async resume(taskId: string): Promise<unknown> {
      const response = await client.post(
        `/api/download/resume/${encodeURIComponent(taskId)}`
      );
      return response.data;
    },

    async searchLoras(params: Record<string, unknown>): Promise<unknown> {
      const response = await client.get('/api/download/lora/search', { params });
      return response.data;
    },

    async listLoraBaseModels(): Promise<unknown> {
      const response = await client.get('/api/download/lora/base-models');
      return response.data;
    },

    async startLoraHubDownload(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/download/lora/hub', body);
      return response.data;
    },

    async startLoraDownload(url: string, filename: string): Promise<unknown> {
      const response = await client.post('/api/download/lora', { url, filename });
      return response.data;
    },

    installProgressStreamUrl(taskId: string): string {
      return withAccessApiKey(
        `${API_BASE}/api/download/progress/${encodeURIComponent(taskId)}/stream`,
      );
    },

    async startConvert(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/download/convert', body);
      return response.data;
    },

    convertProgressStreamUrl(taskId: string): string {
      return withAccessApiKey(
        `${API_BASE}/api/download/convert/${encodeURIComponent(taskId)}/stream`,
      );
    },

    async cancelConversion(taskId: string): Promise<void> {
      await client.post(`/api/download/convert/${encodeURIComponent(taskId)}/cancel`);
    },
  },

  /**
   * Film async jobs — the single source of truth for what is running and what
   * happened. Model calls are audit rows attached to a job, never the task list.
   */
  jobs: {
    logStreamUrl(jobId: string): string {
      return withAccessApiKey(`${API_BASE}/api/jobs/${encodeURIComponent(jobId)}/stream`);
    },

    async list(params: {
      series_id?: string;
      episode_id?: string;
      kind?: string;
      status?: string;
      phase?: string;
      shot_id?: string;
      /** Exact job target matches, e.g. { cast_character_id: 'chr_hero' }. */
      target?: Record<string, string>;
      limit?: number;
      offset?: number;
    } = {}): Promise<{ jobs: Job[] }> {
      const query = new URLSearchParams();
      Object.entries(params).forEach(([key, value]) => {
        if (key === 'target' || value == null || value === '') return;
        query.set(key, String(value));
      });
      Object.entries(params.target ?? {}).forEach(([key, value]) => {
        if (key && value) query.set(`target.${key}`, String(value));
      });
      const suffix = query.toString() ? `?${query.toString()}` : '';
      const response = await client.get(`/api/jobs${suffix}`);
      return response.data;
    },

    async get(jobId: string): Promise<Job> {
      const response = await client.get(`/api/jobs/${encodeURIComponent(jobId)}`);
      return response.data;
    },

    async cancel(jobId: string): Promise<{ ok?: boolean; status?: string }> {
      const response = await client.delete(`/api/jobs/${encodeURIComponent(jobId)}`);
      return response.data;
    },

    async retry(jobId: string): Promise<unknown> {
      const response = await client.post(`/api/jobs/${encodeURIComponent(jobId)}/retry`);
      return response.data;
    },

    /** Wait on a job. `done` only fires after the server reconciler终态. */
    stream(
      jobId: string,
      callbacks: {
        onStatus?: (job: Job) => void;
        onProgress?: (job: Job) => void;
        onDone?: (done: JobDonePayload) => void;
        onError?: (event: Event) => void;
      },
    ): EventSource {
      const eventSource = new EventSource(api.jobs.logStreamUrl(jobId));
      eventSource.addEventListener('status', (event) => {
        callbacks.onStatus?.(JSON.parse(event.data) as Job);
      });
      eventSource.addEventListener('progress', (event) => {
        callbacks.onProgress?.(JSON.parse(event.data) as Job);
      });
      eventSource.addEventListener('done', (event) => {
        callbacks.onDone?.(JSON.parse(event.data) as JobDonePayload);
        eventSource.close();
      });
      eventSource.addEventListener('error', (event) => {
        callbacks.onError?.(event);
        eventSource.close();
      });
      return eventSource;
    },
  },

  settings: {
    async getFilmSettings(): Promise<FilmSettingsResponse> {
      const response = await client.get('/api/settings');
      return response.data;
    },

    async updateFilmSettings(settings: FilmSettingsPayload): Promise<{
      success?: boolean;
      restart_required?: boolean;
    }> {
      const response = await client.put('/api/settings', settings);
      return response.data;
    },

    async providerStatus(): Promise<unknown> {
      const response = await client.get('/api/providers/status');
      return response.data;
    },

    async listLlmModels(): Promise<{
      items: FilmEnabledLlmModel[];
      default_model: string;
    }> {
      const response = await client.get('/api/settings/llm/models');
      return response.data;
    },

    async getSettings(): Promise<SettingsData> {
      const response = await client.get('/api/settings');
      return response.data;
    },

    async updateSettings(settings: SettingsData): Promise<{ success?: boolean; restart_required?: boolean }> {
      const response = await client.put('/api/settings', settings);
      return response.data;
    },

    async createAccessKey(kind: 'http' | 'mcp'): Promise<{
      success: boolean;
      kind: string;
      key: string;
      hint: string;
      message?: string;
    }> {
      const response = await client.post('/api/settings/access-keys', { kind });
      return response.data;
    },

    async revokeAccessKey(kind: 'http' | 'mcp'): Promise<{ success: boolean; kind: string }> {
      const response = await client.delete(`/api/settings/access-keys/${kind}`);
      return response.data;
    },

    async getWorkspacePaths(): Promise<Record<string, string>> {
      const response = await client.get('/api/settings/workspace-paths');
      return response.data;
    },

    async getWorkspaceStatus(): Promise<{
      configured: boolean;
      effective_root: string;
      bootstrap_root: string;
      control_plane?: string;
    }> {
      const response = await client.get('/api/settings/workspace-status');
      return response.data;
    },

    async applyWorkspace(path: string): Promise<{
      success: boolean;
      restart_required: boolean;
      workspace?: string;
    }> {
      const response = await client.post('/api/settings/apply-workspace', { path });
      return response.data;
    },

    async pickWorkspaceDirectory(): Promise<{ path: string }> {
      const response = await client.post('/api/settings/pick-workspace-directory');
      return response.data;
    },

    async listCatalogProviders(type: string, refresh = false): Promise<{
      source: string;
      providers: FilmCatalogProvider[];
    }> {
      const response = await client.get('/api/model-catalog/providers', {
        params: { type, refresh },
      });
      return response.data;
    },

    async listCatalogModels(providerId: string, type: string, refresh = false): Promise<{
      provider_id: string;
      models: FilmCatalogModel[];
      note?: string;
      live_refresh_required?: boolean;
    }> {
      const response = await client.get(`/api/model-catalog/providers/${encodeURIComponent(providerId)}/models`, {
        params: { type, refresh },
      });
      return response.data;
    },

    async catalogFilmMap(providerId: string, media: string): Promise<FilmVendorMap> {
      const response = await client.get(`/api/model-catalog/film-map/${encodeURIComponent(providerId)}`, {
        params: { media },
      });
      return response.data;
    },

    async refreshProviderModels(body: {
      provider_id?: string;
      media: string;
      base_url?: string;
      media_base_url?: string;
      api_key?: string;
      film_vendor?: string;
    }): Promise<{ items: Array<{ id: string; label: string }> }> {
      const response = await client.post('/api/settings/refresh-models', body);
      return response.data;
    },

    async restoreConfigDefaults(files?: string[]): Promise<{
      success: boolean;
      restored: string[];
      restart_required: boolean;
    }> {
      const body = files && files.length > 0 ? { files } : {};
      const response = await client.post('/api/settings/restore-config-defaults', body);
      return response.data;
    },

    async listModels(): Promise<unknown> {
      const response = await client.get('/api/settings/models');
      return response.data;
    },

    async listLoras(): Promise<unknown> {
      const response = await client.get('/api/settings/loras');
      return response.data;
    },

    async refreshModels(): Promise<unknown> {
      const response = await client.post('/api/settings/refresh');
      return response.data;
    },

    async getSystemInfo(): Promise<SystemInfo> {
      const response = await client.get('/api/settings/system');
      return response.data;
    },

    async installEnvironment(): Promise<unknown> {
      const response = await client.post('/api/settings/install');
      return response.data;
    },

    async getModelRegistry(): Promise<unknown> {
      const response = await client.get('/api/settings/registry');
      return response.data;
    },

    async getModelsStatus(): Promise<unknown> {
      const response = await client.get('/api/settings/models/status');
      return response.data;
    },

    async getModelsDetailedStatus(): Promise<unknown> {
      const response = await client.get('/api/settings/models/status/detailed');
      return response.data;
    },

    async getDiskSpace(): Promise<unknown> {
      const response = await client.get('/api/settings/disk-space');
      return response.data;
    },

    async getCompatibleLoras(modelName: string): Promise<unknown> {
      const response = await client.get(`/api/settings/loras/compatible/${modelName}`);
      return response.data;
    },

    async getCompatibleControlNets(
      modelName: string,
      scope?: 'create' | 'retouch' | 'extend',
    ): Promise<unknown> {
      const response = await client.get(`/api/settings/controlnets/compatible/${modelName}`, {
        params: scope ? { scope } : undefined,
      });
      return response.data;
    },

    async updateModelParameters(modelName: string, parameters: Record<string, unknown>): Promise<unknown> {
      const response = await client.post(`/api/settings/models/${modelName}/parameters`, parameters);
      return response.data;
    },

    async getSystemMonitor(): Promise<unknown> {
      const response = await client.get('/api/settings/system/monitor');
      return response.data;
    },

    async getPresets(): Promise<unknown> {
      const response = await client.get('/api/settings/presets');
      return response.data;
    },

    async savePreset(name: string, preset: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/settings/presets', { name, preset });
      return response.data;
    },

    async deletePreset(name: string): Promise<unknown> {
      const response = await client.delete(`/api/settings/presets/${encodeURIComponent(name)}`);
      return response.data;
    },
  },

  gen: {
    async uploadAsset(file: File, metadata?: Record<string, unknown>): Promise<unknown> {
      const fd = new FormData();
      fd.append('file', file);
      if (metadata) fd.append('metadata', JSON.stringify(metadata));
      const response = await client.post('/api/assets', fd, {
        headers: { 'Content-Type': 'multipart/form-data' },
      });
      return response.data;
    },

    async listAssets(
      kind: string | null,
      limit = 100,
      offset = 0,
      options: Record<string, unknown> = {}
    ): Promise<{ items: AssetRow[]; total?: number }> {
      const params: Record<string, unknown> = { limit, offset, ...options };
      if (kind != null && kind !== '') params.kind = kind;
      const response = await client.get('/api/assets', { params });
      return response.data;
    },

    async deleteAsset(assetId: string): Promise<unknown> {
      const response = await client.delete(`/api/assets/${encodeURIComponent(assetId)}`);
      return response.data;
    },

    async batchDeleteAssets(assetIds: string[]): Promise<unknown> {
      const response = await client.post('/api/assets/batch-delete', {
        asset_ids: assetIds,
      });
      return response.data;
    },

    async reconcileAssets(dryRun = true): Promise<unknown> {
      const response = await client.post('/api/assets/reconcile', {
        dry_run: dryRun,
      });
      return response.data;
    },

    async urlToBlob(url: string): Promise<Blob> {
      if (!url.trim()) {
        throw new Error('urlToBlob: expected non-empty string');
      }
      const u = url.trim();
      if (u.startsWith('blob:') || u.startsWith('data:')) {
        const r = await fetch(u);
        return r.blob();
      }
      const response = await client.get(u, { responseType: 'blob' });
      return response.data as Blob;
    },

    async getAssetLineage(assetId: string): Promise<unknown> {
      const response = await client.get(`/api/assets/${encodeURIComponent(assetId)}/lineage`);
      return response.data;
    },

    async extractLastFrame(assetId: string): Promise<AssetRow> {
      const response = await client.post(
        `/api/assets/${encodeURIComponent(assetId)}/extract-last-frame`,
      );
      return response.data as AssetRow;
    },

    async cropAsset(
      assetId: string,
      rect: { x: number; y: number; width: number; height: number },
    ): Promise<AssetRow> {
      const response = await client.post(
        `/api/assets/${encodeURIComponent(assetId)}/crop`,
        rect,
      );
      return response.data as AssetRow;
    },

    async createImageGeneration(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/images/generations', body);
      return response.data;
    },

    async createImageEdit(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/images/edits', body);
      return response.data;
    },

    async createImageUpscale(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/images/upscales', body);
      return response.data;
    },

    async createVideoGeneration(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/videos/generations', body);
      return response.data;
    },

    async createVideoEdit(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/videos/edits', body);
      return response.data;
    },

    async createVideoAvatar(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/videos/avatars', body);
      return response.data;
    },

    async createVideoAvatarScript(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/videos/avatars/script', body);
      return response.data;
    },

    async createVideoUpscale(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/videos/upscales', body);
      return response.data;
    },

    async enhancePrompt(body: {
      prompt: string;
      style_positive?: string;
      style_negative?: string;
      target_action?: string;
      model_id?: string;
    }): Promise<{ enhanced_prompt: string }> {
      const response = await client.post('/api/chat/enhance-prompt', body, {
        timeout: LLM_REQUEST_TIMEOUT_MS,
      });
      return response.data;
    },

    async chatCompletion(body: {
      model?: string;
      messages: Array<{
        role: string;
        content:
          | string
          | Array<
              | { type: 'text'; text: string }
              | { type: 'image_url'; image_url: { url: string } }
            >;
      }>;
      temperature?: number;
      max_tokens?: number;
      stream?: boolean;
      top_p?: number;
    }): Promise<ChatCompletionResult> {
      const response = await client.post('/v1/chat/completions', body, {
        timeout: body.messages.some(
          (m) =>
            Array.isArray(m.content) &&
            m.content.some((p) => p.type === 'image_url'),
        )
          ? LLM_REQUEST_TIMEOUT_MS
          : DEFAULT_REQUEST_TIMEOUT_MS,
      });
      return response.data;
    },

    async scriptParsePreview(body: {
      script_text: string;
      title?: string;
      locale?: string;
      model?: string;
      existing_pipeline?: ScriptPipeline;
      existing_roster?: import('@/utils/longVideoParseRoster').ExistingParseRoster;
      rerun_stage?: string;
    }): Promise<import('@/types').ScriptRunPreview> {
      const res = await client.post('/api/script-parse/preview', body);
      return res.data as import('@/types').ScriptRunPreview;
    },

    /** Existing-script normalization: scene splitting by reference or an instructed rewrite. */
    async scriptParseNormalize(body: {
      script_text: string;
      title?: string;
      instruction?: string;
      locale?: string;
      model?: string;
    }): Promise<import('@/types').ScriptNormalizeResult> {
      const res = await client.post('/api/script-parse/normalize', body);
      return res.data as import('@/types').ScriptNormalizeResult;
    },

    async scriptParseDirectorProfiles(): Promise<{ profiles: import('@/types').DirectorProfile[] }> {
      const res = await client.get('/api/script-parse/director-profiles');
      return res.data as { profiles: import('@/types').DirectorProfile[] };
    },

    async scriptParseProcessStream(
      body: {
        script_text: string;
        title?: string;
        locale?: string;
        model?: string;
        long_video_episode_id?: string;
        existing_pipeline?: ScriptPipeline;
        existing_roster?: import('@/utils/longVideoParseRoster').ExistingParseRoster;
        continuity_bridge?: import('@/types').EpisodeContinuityBridge;
        rerun_stage?: string;
        target_duration_sec?: number;
        segment_duration_sec?: number;
        max_clip_sec?: number;
        only_scene_ids?: string[];
        only_shot_ids?: string[];
        instruction?: string;
      },
      onProgress?: (phase: string, message: string) => void,
      onCheckpoint?: (data: ScriptParsePipelineResult) => void,
    ): Promise<ScriptParsePipelineResult> {
      return parseScriptParseStream<ScriptParsePipelineResult>(
        '/api/script-parse/process/stream',
        body,
        onProgress,
        onCheckpoint,
      );
    },

    async scriptParseRepairRequestPreview(body: {
      episode_id: string;
      finding_ids: string[];
      user_note?: string;
    }): Promise<import('@/types').ScriptRunPreview> {
      const res = await client.post('/api/script-parse/repair-request-preview', body);
      return res.data as import('@/types').ScriptRunPreview;
    },

    async scriptParseGetPipeline(episode_id: string): Promise<ScriptParsePipelineResult> {
      const res = await client.get('/api/script-parse/pipeline', { params: { episode_id } });
      return res.data as ScriptParsePipelineResult;
    },

    async scriptParseRepairPreview(body: {
      episode_id: string;
      finding_ids: string[];
      user_note?: string;
      model?: string;
    }): Promise<ScriptParsePipelineResult & { patches?: import('@/types').ScriptRepairPatch[]; llm_calls?: number }> {
      const res = await client.post('/api/script-parse/repair-preview', body);
      return res.data as ScriptParsePipelineResult & {
        patches?: import('@/types').ScriptRepairPatch[];
        llm_calls?: number;
      };
    },

    async scriptParseApplyPatches(episode_id: string, repair_run_id: string): Promise<ScriptParsePipelineResult> {
      const res = await client.post('/api/script-parse/apply-patches', { episode_id, repair_run_id });
      return res.data as ScriptParsePipelineResult;
    },

    async scriptParseEditShot(episode_id: string, shot_id: string, edit: import('@/types').ShotProductionEditPayload): Promise<ScriptParsePipelineResult> {
      const res = await client.post(`/api/script-parse/shots/${encodeURIComponent(shot_id)}/edit`, { episode_id, edit });
      return res.data as ScriptParsePipelineResult;
    },

    async scriptParseRerun(
      stage: string,
      body: {
        continuity_bridge?: import('@/types').EpisodeContinuityBridge;
        model?: string;
        locale?: string;
        long_video_episode_id?: string;
        only_scene_ids?: string[];
        only_shot_ids?: string[];
        target_duration_sec?: number;
        segment_duration_sec?: number;
        max_clip_sec?: number;
        instruction?: string;
      },
    ): Promise<ScriptParsePipelineResult> {
      const res = await client.post(`/api/script-parse/rerun/${encodeURIComponent(stage)}`, body);
      return res.data as ScriptParsePipelineResult;
    },

    async getLlmModelInfo(): Promise<{
      model_id: string;
      name: string | { zh?: string; en?: string };
      available: boolean;
    }> {
      const response = await client.get('/v1/llm/model');
      return response.data;
    },

    async getVisionModelInfo(): Promise<{
      model_id: string;
      name: string | { zh?: string; en?: string };
      available: boolean;
      mlx_vlm_installed?: boolean;
    }> {
      const response = await client.get('/v1/vision/model');
      return response.data;
    },

    async *chatCompletionStream(body: {
      model?: string;
      messages: Array<{
        role: string;
        content:
          | string
          | Array<
              | { type: 'text'; text: string }
              | { type: 'image_url'; image_url: { url: string } }
            >;
      }>;
      temperature?: number;
      max_tokens?: number;
      top_p?: number;
    }): AsyncGenerator<string, void, unknown> {
      const response = await fetch('/v1/chat/completions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...body, stream: true }),
      });
      if (!response.body) return;
      const reader = response.body.getReader();
      const decoder = new TextDecoder();
      let buffer = '';
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n');
        buffer = lines.pop() || '';
        for (const line of lines) {
          const trimmed = line.trim();
          if (!trimmed.startsWith('data: ')) continue;
          const data = trimmed.slice(6);
          if (data === '[DONE]') return;
          try {
            const parsed = JSON.parse(data);
            const content = parsed.choices?.[0]?.delta?.content;
            if (content) yield content;
          } catch {
            // ignore malformed JSON
          }
        }
      }
    },
  },

  registry: {
    async getFull(): Promise<RegistryData> {
      const response = await client.get('/api/registry');
      return normalizeGenerationRegistry(response.data);
    },
  },

  system: {
    async health(): Promise<unknown> {
      const response = await client.get('/api/system/health');
      return response.data;
    },

    async metrics(): Promise<unknown> {
      const response = await client.get('/api/system/metrics');
      return response.data;
    },

    async getCacheStatus(): Promise<unknown> {
      const response = await client.get('/api/system/cache');
      return response.data;
    },
  },

  canvas: {
    async listSessions(media = 'image', limit = 50): Promise<CanvasSessionSummary[]> {
      const response = await client.get('/api/canvas/sessions', { params: { media, limit } });
      return (response.data?.items || []) as CanvasSessionSummary[];
    },

    async getSession(sessionId: string): Promise<CanvasSessionDetail> {
      const response = await client.get(`/api/canvas/sessions/${encodeURIComponent(sessionId)}`);
      return response.data as CanvasSessionDetail;
    },

    async createSession(
      payload: { media?: string; title?: string; state?: CanvasSessionState } = {}
    ): Promise<CanvasSessionDetail> {
      const response = await client.post('/api/canvas/sessions', payload);
      return response.data as CanvasSessionDetail;
    },

    async updateSession(
      sessionId: string,
      payload: { title?: string; state?: CanvasSessionState }
    ): Promise<CanvasSessionDetail> {
      const response = await client.put(
        `/api/canvas/sessions/${encodeURIComponent(sessionId)}`,
        payload
      );
      return response.data as CanvasSessionDetail;
    },

    async deleteSession(sessionId: string): Promise<void> {
      await client.delete(`/api/canvas/sessions/${encodeURIComponent(sessionId)}`);
    },
  },

  longVideo: {
    async assembleSegments(body: {
      segment_asset_ids: string[];
      overlap_frames?: number;
      fps?: number;
      title?: string;
    }): Promise<{ asset_id: string; title?: string; segment_count?: number }> {
      const response = await client.post('/api/long-video/assemble', body, {
        timeout: 600_000,
      });
      return response.data;
    },
    async listEpisodes(limit = 100): Promise<LongVideoEpisodeSummary[]> {
      const response = await client.get('/api/long-video/episodes', { params: { limit } });
      return (response.data?.items || []) as LongVideoEpisodeSummary[];
    },

    async getEpisode(episodeId: string): Promise<LongVideoEpisodeDetail> {
      const response = await client.get(`/api/long-video/episodes/${encodeURIComponent(episodeId)}`);
      return response.data as LongVideoEpisodeDetail;
    },

    async createEpisode(body: {
      title?: string;
      state?: Partial<LongVideoEpisodeState>;
    }): Promise<LongVideoEpisodeDetail> {
      const response = await client.post('/api/long-video/episodes', body);
      return response.data as LongVideoEpisodeDetail;
    },

    async updateEpisode(
      episodeId: string,
      body: { title?: string; state?: Partial<LongVideoEpisodeState> },
    ): Promise<LongVideoEpisodeDetail> {
      const response = await client.put(
        `/api/long-video/episodes/${encodeURIComponent(episodeId)}`,
        body,
      );
      return response.data as LongVideoEpisodeDetail;
    },

    async deleteEpisode(episodeId: string): Promise<void> {
      await client.delete(`/api/long-video/episodes/${encodeURIComponent(episodeId)}`);
    },

    async listPrevizWorlds(): Promise<PrevizWorldSummary[]> {
      const response = await client.get('/api/long-video/worlds');
      return (response.data?.items || []) as PrevizWorldSummary[];
    },

    async listWorldSets(worldId: string): Promise<WorldSet[]> {
      const response = await client.get(`/api/long-video/worlds/${encodeURIComponent(worldId)}/sets`);
      return (response.data?.sets || []) as WorldSet[];
    },

    async getWorldProposal(episodeId: string): Promise<{ sets: WorldSet[]; items: WorldProposalItem[] }> {
      const response = await client.get(
        `/api/long-video/episodes/${encodeURIComponent(episodeId)}/world-proposal`,
      );
      return response.data as { sets: WorldSet[]; items: WorldProposalItem[] };
    },

    async confirmWorldProposal(
      episodeId: string,
      items: Array<Record<string, unknown>>,
    ): Promise<{ new_sets: number; new_fixtures: number }> {
      const response = await client.post(
        `/api/long-video/episodes/${encodeURIComponent(episodeId)}/world-proposal`,
        { items },
      );
      return response.data as { new_sets: number; new_fixtures: number };
    },

    async createPrevizWorld(worldId: string): Promise<PrevizWorldSummary> {
      const response = await client.post('/api/long-video/worlds', { world_id: worldId });
      return response.data as PrevizWorldSummary;
    },

    async bindSeriesPrevizWorld(seriesId: string, worldId: string): Promise<unknown> {
      const response = await client.put(
        `/api/long-video/series/${encodeURIComponent(seriesId)}/previz-world`,
        { world_id: worldId },
      );
      return response.data;
    },

    async listSeries(limit = 100): Promise<LongVideoSeriesSummary[]> {
      const response = await client.get('/api/long-video/series', { params: { limit } });
      return (response.data?.items || []) as LongVideoSeriesSummary[];
    },

    async getSeries(seriesId: string): Promise<LongVideoSeriesDetail> {
      const response = await client.get(
        `/api/long-video/series/${encodeURIComponent(seriesId)}`,
      );
      return response.data as LongVideoSeriesDetail;
    },

    async createSeries(body: {
      title?: string;
      state?: Partial<LongVideoSeriesState>;
    }): Promise<LongVideoSeriesDetail> {
      const response = await client.post('/api/long-video/series', body);
      return response.data as LongVideoSeriesDetail;
    },

    async updateSeries(
      seriesId: string,
      body: {
        title?: string;
        state?: Partial<LongVideoSeriesState>;
      },
    ): Promise<LongVideoSeriesDetail> {
      const response = await client.put(
        `/api/long-video/series/${encodeURIComponent(seriesId)}`,
        body,
      );
      return response.data as LongVideoSeriesDetail;
    },

    async promoteEpisodeEntity(
      episodeId: string,
      body: {
        kind: 'character' | 'scene' | 'prop';
        entity_id: string;
        entity: unknown;
        look_id?: string;
        look?: unknown;
      },
    ): Promise<{ series: LongVideoSeriesDetail; episode: unknown }> {
      const response = await client.post(
        `/api/long-video/episodes/${encodeURIComponent(episodeId)}/entities/promote`,
        body,
      );
      return response.data as { series: LongVideoSeriesDetail; episode: unknown };
    },

    async deleteSeries(seriesId: string): Promise<void> {
      await client.delete(`/api/long-video/series/${encodeURIComponent(seriesId)}`);
    },

    async deleteSeriesEntity(
      seriesId: string,
      body: { kind: 'character' | 'scene' | 'prop'; id: string; confirm_name: string },
    ): Promise<{ ok: boolean; backup: string }> {
      const response = await client.post(
        `/api/long-video/series/${encodeURIComponent(seriesId)}/entities/delete`,
        body,
      );
      return response.data as { ok: boolean; backup: string };
    },

    async listSeriesEpisodes(seriesId: string): Promise<LongVideoSeriesEpisodeSummary[]> {
      const response = await client.get(
        `/api/long-video/series/${encodeURIComponent(seriesId)}/episodes`,
      );
      return (response.data?.items || []) as LongVideoSeriesEpisodeSummary[];
    },

    async createSeriesEpisode(
      seriesId: string,
      body?: {
        title?: string;
        season_number?: number;
        episode_number?: number;
        state?: Partial<LongVideoEpisodeState>;
      },
    ): Promise<{
      membership: LongVideoSeriesEpisodeSummary;
      episode: LongVideoEpisodeDetail;
    }> {
      const response = await client.post(
        `/api/long-video/series/${encodeURIComponent(seriesId)}/episodes`,
        body ?? {},
      );
      return response.data;
    },

    async updateSeriesEpisode(
      seriesId: string,
      episodeId: string,
      body: { title?: string; episode_number?: number },
    ): Promise<LongVideoSeriesEpisodeSummary> {
      const response = await client.put(
        `/api/long-video/series/${encodeURIComponent(seriesId)}/episodes/${encodeURIComponent(episodeId)}`,
        body,
      );
      return response.data as LongVideoSeriesEpisodeSummary;
    },

    async convertEpisodeToSeries(
      episodeId: string,
      body?: { title?: string },
    ): Promise<{
      series: LongVideoSeriesDetail;
      membership: LongVideoSeriesEpisodeSummary;
      episode: LongVideoEpisodeDetail;
    }> {
      const response = await client.post(
        `/api/long-video/series/from-episode/${encodeURIComponent(episodeId)}`,
        body ?? {},
      );
      return response.data;
    },

    async listEpisodeActivity(
      episodeId: string,
      params?: {
        limit?: number;
        offset?: number;
        category?: string;
        phase?: string;
        event_type?: string;
        parse_run_id?: string;
        task_id?: string;
        shot_id?: string;
      },
    ): Promise<{ items: LongVideoEpisodeActivityItem[]; total: number }> {
      const response = await client.get(
        `/api/long-video/episodes/${encodeURIComponent(episodeId)}/activity`,
        { params },
      );
      return response.data as { items: LongVideoEpisodeActivityItem[]; total: number };
    },

    async getParseRun(
      episodeId: string,
      parseRunId: string,
    ): Promise<LongVideoParseRunDetail> {
      const response = await client.get(
        `/api/long-video/episodes/${encodeURIComponent(episodeId)}/activity/parse-runs/${encodeURIComponent(parseRunId)}`,
      );
      return response.data as LongVideoParseRunDetail;
    },

    async sceneGroundingDepthFromAsset(body: {
      source_asset_id: string;
      width?: number;
      height?: number;
    }): Promise<{ depth_asset_id: string; panorama_asset_id: string }> {
      const response = await client.post('/api/long-video/scene-grounding/depth-from-asset', body);
      return response.data as { depth_asset_id: string; panorama_asset_id: string };
    },
  },

  modelLogs: {
    async list(params?: { limit?: number; kind?: string; model?: string; status?: string; job_id?: string }): Promise<ModelCallLog[]> {
      const response = await client.get('/api/model-logs', { params: { limit: 300, ...params } });
      return (response.data?.items ?? []) as ModelCallLog[];
    },
    async get(id: string): Promise<ModelCallLog> {
      const response = await client.get(`/api/model-logs/${encodeURIComponent(id)}`);
      return response.data as ModelCallLog;
    },
    async runs(params?: { limit?: number; job_id?: string }): Promise<ModelCallRun[]> {
      const response = await client.get('/api/model-logs/runs', { params: { limit: 300, ...params } });
      return (response.data?.runs ?? []) as ModelCallRun[];
    },
  },

  loras: {
    async listDatasets(): Promise<unknown> {
      const response = await client.get('/api/loras/datasets');
      return response.data;
    },

    async createDataset(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/loras/datasets', body);
      return response.data;
    },

    async getDataset(id: string): Promise<unknown> {
      const response = await client.get(`/api/loras/datasets/${encodeURIComponent(id)}`);
      return response.data;
    },

    async datasetHealth(id: string): Promise<unknown> {
      const response = await client.get(`/api/loras/datasets/${encodeURIComponent(id)}/health`);
      return response.data;
    },

    async datasetHealthVlm(
      id: string,
      opts?: { maxSamples?: number; auditKind?: 'concept' | 'style' }
    ): Promise<unknown> {
      const response = await client.post(
        `/api/loras/datasets/${encodeURIComponent(id)}/health/vlm`,
        {
          max_samples: opts?.maxSamples ?? 0,
          audit_kind: opts?.auditKind,
        },
        { timeout: LONG_REQUEST_TIMEOUT_MS }
      );
      return response.data;
    },

    async patchDataset(id: string, body: Record<string, unknown>): Promise<unknown> {
      const response = await client.patch(`/api/loras/datasets/${encodeURIComponent(id)}`, body);
      return response.data;
    },

    async deleteDataset(id: string): Promise<void> {
      await client.delete(`/api/loras/datasets/${encodeURIComponent(id)}`);
    },

    async uploadImages(datasetId: string, files: File[], defaultPrompt?: string): Promise<unknown> {
      const form = new FormData();
      for (const f of files) form.append('files', f);
      if (defaultPrompt) form.append('default_prompt', defaultPrompt);
      const response = await client.post(
        `/api/loras/datasets/${encodeURIComponent(datasetId)}/images`,
        form,
        {
          headers: { 'Content-Type': 'multipart/form-data' },
          timeout: LONG_REQUEST_TIMEOUT_MS,
        }
      );
      return response.data;
    },

    async updateCaptions(datasetId: string, captions: Array<{ file: string; prompt: string }>): Promise<unknown> {
      const response = await client.patch(
        `/api/loras/datasets/${encodeURIComponent(datasetId)}/captions`,
        { captions }
      );
      return response.data;
    },

    async deleteDatasetImage(datasetId: string, file: string): Promise<unknown> {
      const response = await client.delete(
        `/api/loras/datasets/${encodeURIComponent(datasetId)}/images/${encodeURIComponent(file)}`
      );
      return response.data;
    },

    async importDog6(): Promise<unknown> {
      const response = await client.post('/api/loras/datasets/import-dog6', undefined, {
        timeout: LONG_REQUEST_TIMEOUT_MS,
      });
      return response.data;
    },

    async importAssets(
      datasetId: string,
      assetIds: string[],
      defaultPrompt?: string,
      captions?: Record<string, string>
    ): Promise<unknown> {
      const response = await client.post(
        `/api/loras/datasets/${encodeURIComponent(datasetId)}/import-assets`,
        { asset_ids: assetIds, default_prompt: defaultPrompt || '', captions: captions || {} }
      );
      return response.data;
    },

    async autoCaption(datasetId: string, files?: string[]): Promise<unknown> {
      const response = await client.post(
        `/api/loras/datasets/${encodeURIComponent(datasetId)}/auto-caption`,
        { files: files || [] },
        { timeout: LONG_REQUEST_TIMEOUT_MS }
      );
      return response.data;
    },

    async listUserAdapters(): Promise<unknown> {
      const response = await client.get('/api/loras/user-adapters');
      return response.data;
    },

    async listDownloadedAdapters(): Promise<unknown> {
      const response = await client.get('/api/loras/downloaded-adapters');
      return response.data;
    },

    async deleteUserAdapter(loraId: string, removeFiles = false): Promise<unknown> {
      const response = await client.delete(
        `/api/loras/user-adapters/${encodeURIComponent(loraId)}`,
        { params: { remove_files: removeFiles } }
      );
      return response.data;
    },

    async registerCheckpoint(
      taskId: string,
      body: { checkpoint: string; name?: string }
    ): Promise<unknown> {
      const response = await client.post(
        `/api/loras/trainings/${encodeURIComponent(taskId)}/register`,
        body
      );
      return response.data;
    },

    datasetImageUrl(datasetId: string, file: string): string {
      return `${API_BASE}/api/loras/datasets/${encodeURIComponent(datasetId)}/file/${encodeURIComponent(file)}`;
    },

    async trainableModels(): Promise<unknown> {
      const response = await client.get('/api/loras/trainable-models');
      return response.data;
    },

    async trainingRequirements(baseModel?: string, qloraBits?: number | null): Promise<unknown> {
      const params: Record<string, string | number> = {};
      if (baseModel) params.base_model = baseModel;
      if (qloraBits === 4 || qloraBits === 8) params.qlora_bits = qloraBits;
      const response = await client.get('/api/loras/training/requirements', {
        params: Object.keys(params).length ? params : undefined,
      });
      return response.data;
    },

    async submitTraining(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/loras/trainings', body);
      return response.data;
    },

    async trainingArtifacts(taskId: string): Promise<unknown> {
      const response = await client.get(`/api/loras/trainings/${encodeURIComponent(taskId)}/artifacts`);
      return response.data;
    },

    async trainingQualityVlm(taskId: string): Promise<unknown> {
      const response = await client.post(
        `/api/loras/trainings/${encodeURIComponent(taskId)}/quality/vlm`,
        undefined,
        { timeout: LONG_REQUEST_TIMEOUT_MS }
      );
      return response.data;
    },

    artifactFileUrl(taskId: string, filename: string): string {
      return `${API_BASE}/api/loras/trainings/${encodeURIComponent(taskId)}/artifacts/file/${encodeURIComponent(filename)}`;
    },
  },

  tools: {
    async submitZImageMerge(body: Record<string, unknown>): Promise<unknown> {
      const response = await client.post('/api/tools/z-image/merge', body);
      return response.data;
    },

    async listZImageMergeModels(): Promise<{ models: Array<{ id: string; name: unknown }>; mlx_available: boolean }> {
      const response = await client.get('/api/tools/z-image/merge/models');
      return response.data;
    },

    async listUserMergedZImageModels(): Promise<{
      items: Array<{
        id: string;
        name: string;
        local_path: string;
        template_model?: string;
        created_at?: string;
      }>;
    }> {
      const response = await client.get('/api/tools/z-image/merge/merged');
      return response.data;
    },
  },

  audios: {
    async listGenerations(): Promise<unknown> {
      const response = await client.get('/api/audios/generations');
      return response.data;
    },

    async createGeneration(body: Record<string, unknown> = {}): Promise<unknown> {
      const response = await client.post('/api/audios/generations', body);
      return response.data;
    },

    async createEdit(body: Record<string, unknown> = {}): Promise<unknown> {
      const response = await client.post('/api/audios/edits', body);
      return response.data;
    },

    async createDub(body: Record<string, unknown> = {}): Promise<unknown> {
      const response = await client.post('/api/audios/dubs', body);
      return response.data;
    },
  },

  novel: {
    async importSource(body: {
      series_id: string;
      title?: string;
      text: string;
      import_kind?: 'paste' | 'txt' | 'md';
      locale?: string;
      chapters?: NovelChapterBoundary[];
    }): Promise<NovelImportResult> {
      const response = await client.post('/api/novel-adaptations/import', body);
      return response.data as NovelImportResult;
    },

    async listSources(seriesId: string): Promise<ProductionRecord[]> {
      const response = await client.get(
        `/api/novel-adaptations/series/${encodeURIComponent(seriesId)}/sources`,
      );
      return (response.data?.items || []) as ProductionRecord[];
    },

    async extractBible(body: {
      series_id: string;
      source_id: string;
      model?: string;
    }): Promise<NovelBibleResult> {
      const response = await client.post('/api/novel-adaptations/bible', body);
      return response.data as NovelBibleResult;
    },

    async buildPlan(body: {
      series_id: string;
      bible_id: string;
      model?: string;
      config: NovelPlanConfig;
    }): Promise<NovelPlanResult> {
      const response = await client.post('/api/novel-adaptations/plan', body);
      return response.data as NovelPlanResult;
    },

    async approvePlan(body: {
      series_id: string;
      plan_id: string;
      approved_by?: string;
      note?: string;
    }): Promise<unknown> {
      const response = await client.post('/api/novel-adaptations/plan/approve', body);
      return response.data;
    },

    async generateCandidate(body: {
      series_id: string;
      plan_id: string;
      episode_number: number;
      model?: string;
      route?: string;
    }): Promise<NovelCandidateResult> {
      const response = await client.post('/api/novel-adaptations/candidate', body);
      return response.data as NovelCandidateResult;
    },

    async candidateScript(candidateId: string): Promise<string> {
      const response = await client.get(
        `/api/novel-adaptations/candidates/${encodeURIComponent(candidateId)}/script`,
      );
      return String(response.data?.script_md || '');
    },

    async auditCandidate(body: {
      series_id: string;
      candidate_id: string;
      model?: string;
    }): Promise<NovelAuditResult> {
      const response = await client.post('/api/novel-adaptations/candidate/audit', body);
      return response.data as NovelAuditResult;
    },

    async crossAudit(body: {
      series_id: string;
      plan_id: string;
      model?: string;
    }): Promise<NovelAuditResult> {
      const response = await client.post('/api/novel-adaptations/cross-audit', body);
      return response.data as NovelAuditResult;
    },

    async repairCandidate(body: {
      series_id: string;
      candidate_id: string;
      model?: string;
      audit_run_id: string;
      finding_ids?: string[];
      user_note?: string;
    }): Promise<NovelCandidateResult> {
      const response = await client.post('/api/novel-adaptations/candidate/repair', body);
      return response.data as NovelCandidateResult;
    },

    async selectAndLock(body: {
      series_id: string;
      plan_id: string;
      entries: NovelSelectionEntry[];
      locked_by?: string;
    }): Promise<{ locks: NovelLockResult[] }> {
      const response = await client.post('/api/novel-adaptations/lock', body);
      return response.data as { locks: NovelLockResult[] };
    },

    async writeSeason(body: {
      series_id: string;
      season_number: number;
      writes: NovelWriteEpisode[];
      confirm_replace?: boolean;
    }): Promise<{ episodes: LongVideoSeriesEpisodeSummary[] }> {
      const response = await client.post('/api/novel-adaptations/write-season', body);
      return response.data as { episodes: LongVideoSeriesEpisodeSummary[] };
    },

    async listAggregates(
      seriesId: string,
      kind: string,
      episodeId?: string,
    ): Promise<ProductionRecord[]> {
      const response = await client.get(
        `/api/novel-adaptations/series/${encodeURIComponent(seriesId)}/aggregates/${encodeURIComponent(kind)}`,
        { params: episodeId ? { episode_id: episodeId } : {} },
      );
      return (response.data?.items || []) as ProductionRecord[];
    },
  },

  production: {
    async start(episodeId: string): Promise<ProductionSnapshot> {
      const response = await client.post('/api/productions/start', { episode_id: episodeId });
      return response.data as ProductionSnapshot;
    },

    async get(episodeId: string): Promise<ProductionSnapshot> {
      const response = await client.get(
        `/api/productions/episode/${encodeURIComponent(episodeId)}`,
      );
      return response.data as ProductionSnapshot;
    },

    async reparse(episodeId: string, body: import('@/types').ProductionRunOptions & {
      preserve_script: boolean;
      preserve_characters: boolean;
      preserve_scenes: boolean;
      preserve_props: boolean;
    }): Promise<import('@/types').ProductionJobStart> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/reparse`,
        body,
        { timeout: LONG_REQUEST_TIMEOUT_MS },
      );
      return response.data as ProductionJobStart;
    },

    async runBlueprint(episodeId: string, options: ProductionRunOptions = {}): Promise<ProductionJobStart> {
      const response = await client.post(`/api/productions/episode/${encodeURIComponent(episodeId)}/blueprint/run`, options);
      return response.data as ProductionJobStart;
    },

    async saveSceneStaging(episodeId: string, sceneId: string, staging: import('@/types').SceneStaging): Promise<unknown> {
      const response = await client.put(`/api/productions/episode/${encodeURIComponent(episodeId)}/scenes/${encodeURIComponent(sceneId)}/staging`, staging);
      return response.data;
    },

    async listSceneSpaces(episodeId: string): Promise<{ spaces: import('@/types').SceneSpace[]; schema_version: string }> {
      const response = await client.get(`/api/productions/episode/${encodeURIComponent(episodeId)}/spaces`);
      return response.data;
    },

    async saveSceneSpace(episodeId: string, locationId: string, space: import('@/types').SceneSpace): Promise<unknown> {
      const response = await client.put(`/api/productions/episode/${encodeURIComponent(episodeId)}/spaces/${encodeURIComponent(locationId)}`, space);
      return response.data;
    },

    async runGroupPreviz(episodeId: string, groupId: string, outputSize = ''): Promise<ProductionJobStart> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/groups/${encodeURIComponent(groupId)}/previz/run`,
        { output_size: outputSize },
      );
      return response.data as ProductionJobStart;
    },

    /** Bind an uploaded video asset as the group's motion/layout guide. */
    async bindGroupGuideVideo(episodeId: string, groupId: string, assetId: string): Promise<unknown> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/groups/${encodeURIComponent(groupId)}/guide-video`,
        { asset_id: assetId },
      );
      return response.data;
    },

    /** Remove the group's blockout guide binding; the asset stays in the gallery. */
    async unbindGroupGuideVideo(episodeId: string, groupId: string): Promise<unknown> {
      const response = await client.delete(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/groups/${encodeURIComponent(groupId)}/guide-video`,
      );
      return response.data;
    },

    async blueprintReview(episodeId: string): Promise<ProductionReviewPacket> {
      const response = await client.get(`/api/productions/episode/${encodeURIComponent(episodeId)}/blueprint/review`);
      return response.data as ProductionReviewPacket;
    },

    async approveBlueprint(episodeId: string, body: { approved_by?: string; note?: string } = {}): Promise<ProductionSnapshot> {
      const response = await client.post(`/api/productions/episode/${encodeURIComponent(episodeId)}/blueprint/approve`, body);
      return response.data as ProductionSnapshot;
    },

    /** Generates the group's still; `asset_id` binds an existing image instead. */
    async createStill(episodeId: string, groupId: string, body: { asset_id?: string; output_size?: string; style_anchor?: string }): Promise<{ group_id: string; asset_id: string; approved: boolean }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/groups/${encodeURIComponent(groupId)}/still`,
        body,
        { timeout: LONG_REQUEST_TIMEOUT_MS },
      );
      return response.data as { group_id: string; asset_id: string; approved: boolean };
    },

    async approveStills(episodeId: string, body: { group_ids?: string[]; approved?: boolean }): Promise<{ group_ids: string[]; approved: boolean }> {
      const response = await client.post(`/api/productions/episode/${encodeURIComponent(episodeId)}/media/stills/approve`, body);
      return response.data as { group_ids: string[]; approved: boolean };
    },

    async renderAnimatic(episodeId: string): Promise<{ asset_id: string; file_url: string; timeline_hash: string; status: string; warnings: string[] }> {
      const response = await client.post(`/api/productions/episode/${encodeURIComponent(episodeId)}/animatic/render`, {}, { timeout: LONG_REQUEST_TIMEOUT_MS });
      return response.data as { asset_id: string; file_url: string; timeline_hash: string; status: string; warnings: string[] };
    },

    async editShot(episodeId: string, shotId: string, edit: ShotProductionEditPayload): Promise<ProductionSnapshot> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/shots/${encodeURIComponent(shotId)}/edit`,
        edit,
      );
      return response.data as ProductionSnapshot;
    },

    async bindReference(episodeId: string, binding: ProductionReferenceBinding): Promise<{ reference: ArtifactRef }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/references`,
        binding,
      );
      return response.data as { reference: ArtifactRef };
    },

    async bindEntityInput(episodeId: string, input: ProductionEntityInput): Promise<{ binding: ArtifactRef }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/entity-inputs`,
        input,
      );
      return response.data as { binding: ArtifactRef };
    },

    async artifactInventory(episodeId: string): Promise<ArtifactInventoryInput> {
      const response = await client.get(`/api/productions/episode/${encodeURIComponent(episodeId)}/artifact-inventory`);
      return response.data as ArtifactInventoryInput;
    },

    async loadArtifact(ref: ArtifactRef): Promise<Record<string, unknown>> {
      const response = await client.get('/api/productions/artifacts', {
        params: {
          kind: ref.kind,
          series_id: ref.series_id,
          artifact_id: ref.artifact_id,
        },
      });
      return response.data as Record<string, unknown>;
    },

    async impactReport(episodeId: string): Promise<{ impact_ref?: ArtifactRef; impact: ImpactReport }> {
      const response = await client.get(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/impact-report`,
      );
      return response.data as { impact_ref?: ArtifactRef; impact: ImpactReport };
    },

    // ---- media phase: ShotGroup compile → submit → ingest → accept → EDL → render ----

    async mediaCompile(episodeId: string, body: {
      model_profile: string;
      generation_semantic?: OmniGenerationSemantic | '';
      style_anchor?: string;
      resolution?: string;
      aspect_ratio?: string;
      output_size?: string;
      audio_tracks?: Record<string, { asset_ref: string; duration_sec: number }>;
    }): Promise<{ groups: MediaGroupView[] }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/compile`,
        body,
      );
      return response.data as { groups: MediaGroupView[] };
    },

    async mediaPreview(episodeId: string, body: {
      model_profile: string;
      generation_semantic?: OmniGenerationSemantic | '';
      style_anchor?: string;
      resolution?: string;
      aspect_ratio?: string;
      output_size?: string;
      audio_tracks?: Record<string, { asset_ref: string; duration_sec: number }>;
    }): Promise<{ groups: MediaGroupPreview[] }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/preview`,
        body,
      );
      return response.data as { groups: MediaGroupPreview[] };
    },

    async mediaSubmitGroup(episodeId: string, groupId: string, body: {
      model_profile: string;
      generation_semantic?: OmniGenerationSemantic | '';
      style_anchor?: string;
      resolution?: string;
      aspect_ratio?: string;
      output_size?: string;
      audio_tracks?: Record<string, { asset_ref: string; duration_sec: number }>;
    }): Promise<{ id?: string; status?: string; error?: string }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/groups/${encodeURIComponent(groupId)}/submit`,
        body,
      );
      return response.data as { id?: string; status?: string; error?: string };
    },

    async mediaIngestGroup(episodeId: string, groupId: string): Promise<{
      id?: string; status?: string; error?: string; asset_ids?: string[];
    }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/groups/${encodeURIComponent(groupId)}/ingest`,
        {},
      );
      return response.data as { id?: string; status?: string; error?: string; asset_ids?: string[] };
    },

    async previzHandoff(episodeId: string, params?: { model_profile?: string; output_size?: string }): Promise<PrevizHandoff> {
      const response = await client.get(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/previz/handoff`,
        { params },
      );
      return response.data as PrevizHandoff;
    },

    async mediaCandidates(episodeId: string): Promise<{ groups: GroupMediaBoard[]; candidates: GroupMediaBoard[] }> {
      const response = await client.get(`/api/productions/episode/${encodeURIComponent(episodeId)}/media/candidates`);
      return response.data as { groups: GroupMediaBoard[]; candidates: GroupMediaBoard[] };
    },

    async mediaAcceptGroup(episodeId: string, groupId: string, body: { take_id: string; approved_by?: string; note?: string }): Promise<{ status: string }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/groups/${encodeURIComponent(groupId)}/accept`,
        body,
      );
      return response.data as { status: string };
    },

    /** Batch semantic review + at most one repair round + B/C auto-adoption. */
    async mediaReviewGroup(episodeId: string, groupId: string, body: {
      model_profile: string;
      generation_semantic?: OmniGenerationSemantic | '';
      resolution?: string;
      aspect_ratio?: string;
      output_size?: string;
      audio_tracks?: Record<string, { asset_ref: string; duration_sec: number }>;
      review_model?: string;
    }): Promise<MediaReviewResult> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/media/groups/${encodeURIComponent(groupId)}/review`,
        body,
        { timeout: LONG_REQUEST_TIMEOUT_MS },
      );
      return response.data as MediaReviewResult;
    },

    // ---- Voice / music production path ----

    /** Live vendor voice catalog of one audio profile (no local curated list). */
    async listVisualStyles(): Promise<{ items: VisualStyle[] }> {
      const response = await client.get('/api/productions/visual-styles');
      return response.data as { items: VisualStyle[] };
    },

    async listVoicePresets(): Promise<{ items: VoicePreset[] }> {
      const response = await client.get('/api/productions/voice-presets');
      return response.data as { items: VoicePreset[] };
    },

    async listVoices(profileId: string): Promise<{ items: VoiceItem[] }> {
      const response = await client.get('/api/productions/voices', {
        params: { profile_id: profileId },
      });
      return response.data as { items: VoiceItem[] };
    },

    async bindVoice(episodeId: string, body: {
      character_id: string;
      model_ref: string;
      vendor_voice_id: string;
      timbre?: string;
    }): Promise<{ voice_ref: ArtifactRef }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/voices/bind`,
        body,
      );
      return response.data as { voice_ref: ArtifactRef };
    },

    /** Deterministic TTS for every unbound dialogue line; may poll for minutes. */
    async generateDialogueAudio(episodeId: string): Promise<DialogueAudioResult> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/dialogue-audio/generate`,
        {},
        { timeout: LONG_REQUEST_TIMEOUT_MS },
      );
      return response.data as DialogueAudioResult;
    },

    async bindMusicBed(episodeId: string, body: { asset_id: string; gain: number }): Promise<{ status: string }> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/music-bed`,
        body,
      );
      return response.data as { status: string };
    },

    async compileEdl(episodeId: string, options: {
      fps?: number;
      width?: number;
      height?: number;
      audio_beds?: Array<{ asset_ref: string; kind: string; loop_to_end?: boolean; gain?: number }>;
      replace_confirmed?: boolean;
    } = {}): Promise<EdlTimeline> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/edl/compile`,
        options,
      );
      return response.data as EdlTimeline;
    },

    async getEdl(episodeId: string): Promise<(import('@/composables/useLongVideoTimelineEditor').TimelineResponse & Record<string, unknown>) | null> {
      try {
        const response = await client.get(`/api/productions/episode/${encodeURIComponent(episodeId)}/edl`);
        return response.data as import('@/composables/useLongVideoTimelineEditor').TimelineResponse & Record<string, unknown>;
      } catch (error: unknown) {
        if (axios.isAxiosError(error) && error.response?.status === 404) return null;
        throw error;
      }
    },

    async saveEdl(episodeId: string, body: { timeline: EdlTimeline; base_hash: string; base_ref?: ArtifactRef; note?: string }): Promise<Record<string, unknown>> {
      const response = await client.post(`/api/productions/episode/${encodeURIComponent(episodeId)}/edl/save`, body);
      return response.data as Record<string, unknown>;
    },
    async getEdlStatus(episodeId: string): Promise<Record<string, unknown> | null> {
      try {
        const response = await client.get(`/api/productions/episode/${encodeURIComponent(episodeId)}/edl/status`);
        return response.data as Record<string, unknown>;
      } catch (error: unknown) {
        if (axios.isAxiosError(error) && error.response?.status === 404) return null;
        throw error;
      }
    },

    async renderEpisode(episodeId: string): Promise<Record<string, unknown>> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/edl/render`,
        {},
      );
      return response.data as Record<string, unknown>;
    },

    async finalReview(episodeId: string, body: { approved_by?: string; note?: string } = {}): Promise<ProductionSnapshot> {
      const response = await client.post(
        `/api/productions/episode/${encodeURIComponent(episodeId)}/edl/review`,
        body,
      );
      return response.data as ProductionSnapshot;
    },
  },
};

export default api;