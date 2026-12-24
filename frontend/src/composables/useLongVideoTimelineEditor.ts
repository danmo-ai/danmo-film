import { computed, ref, watch, type Ref } from 'vue';
import { api } from '@/utils/api';
import type { ProductionSnapshot } from '@/types';
import type { EdlTimeline } from '@/utils/omniRequestCompile';
import {
  cloneTimeline,
  normalizeTimeline,
  type EditableTimeline,
} from '@/utils/longVideoTimelineEdit';

export type TimelineEditorOperation =
  | 'idle'
  | 'loading'
  | 'saving'
  | 'compiling'
  | 'rendering'
  | 'reviewing';

export type TimelineEditorErrorKind = 'load' | 'edit' | 'save' | 'compile' | 'render' | 'review';

export interface TimelineVersionFields {
  timeline_ref?: Record<string, unknown> | null;
  timeline_ref_hash?: string;
  timeline_hash?: string;
  render_status?: string;
  render_dirty?: boolean;
  final_review_invalid?: boolean;
  render_manifest_ref?: Record<string, unknown>;
  render_asset_id?: string;
  final_review_ref?: Record<string, unknown>;
}

export interface TimelineResponse extends TimelineVersionFields {
  timeline: EdlTimeline;
}

export interface TimelineSaveResult extends TimelineVersionFields {
  timeline: EdlTimeline;
  timeline_ref: Record<string, unknown>;
  timeline_ref_hash: string;
  timeline_hash: string;
  render_status: string;
  render_dirty: boolean;
  final_review_invalid: boolean;
}

export interface TimelineEditorCallbacks {
  onToast?: (message: string, kind?: 'success' | 'info' | 'error') => void;
  onError?: (message: string, error: unknown, kind?: TimelineEditorErrorKind) => void;
  /** Optional event hook; it does not approve or trigger any downstream action. */
  onChanged?: () => void;
}

export interface TimelineCompileOptions {
  fps?: number;
  width?: number;
  height?: number;
  dialogue_assets?: Record<string, string>;
  /** Required by the server when compiling a new EDL or replacing an existing one. */
  confirmed?: boolean;
  /** Replace a timeline that still has unsaved edits; the confirmation must say so. */
  discardEdits?: boolean;
}

export interface TimelineReviewOptions {
  approved_by?: string;
  note?: string;
  /** Final approval must be an explicit user decision, never an edit side effect. */
  confirmed?: boolean;
}

export interface TimelineEditorOptions extends TimelineEditorCallbacks {
  /** An explicit compile confirmation supplied by the integrating UI. */
  confirmCompile?: () => boolean | Promise<boolean>;
  /** An explicit final-review confirmation supplied by the integrating UI. */
  confirmFinalReview?: () => boolean | Promise<boolean>;
  /** Dependency injection seam for unit tests and non-Axios hosts. */
  client?: TimelineProductionClient;
}

export interface TimelineProductionClient {
  getEdl(episodeId: string): Promise<TimelineResponse | null>;
  /** Optional when getEdl itself includes timeline_ref/timeline_hash. */
  getEdlStatus?(episodeId: string): Promise<TimelineVersionFields | null>;
  saveEdl(episodeId: string, body: {
    timeline: EdlTimeline;
    base_hash: string;
    base_ref: Record<string, unknown>;
    note?: string;
  }): Promise<TimelineSaveResult>;
  compileEdl(episodeId: string, options: Record<string, unknown>): Promise<EdlTimeline | TimelineSaveResult>;
  renderEpisode(episodeId: string): Promise<Record<string, unknown>>;
  finalReview(episodeId: string, body: { approved_by?: string; note?: string }): Promise<ProductionSnapshot | unknown>;
}

function errorMessage(error: unknown): string {
  if (error && typeof error === 'object') {
    const response = (error as { response?: { data?: { detail?: unknown; error?: unknown } } }).response;
    const detail = response?.data?.detail ?? response?.data?.error;
    if (typeof detail === 'string' && detail.trim()) return detail;
  }
  return error instanceof Error ? error.message : String(error);
}

function productionClient(): TimelineProductionClient {
  return api.production as unknown as TimelineProductionClient;
}

/**
 * Local EDL editor. It never accepts media, compiles, saves, renders, or gives
 * final approval automatically: every authority-changing action is a method.
 */
export function useLongVideoTimelineEditor(  episodeId: Ref<string>,
  width: Ref<number>,
  height: Ref<number>,
  options: TimelineEditorOptions = {},
) {
  const timeline = ref<EditableTimeline | null>(null) as Ref<EditableTimeline | null>;
  const currentRef = ref<Record<string, unknown> | null>(null);
  const currentHash = ref('');
  const savedTimeline = ref<EditableTimeline | null>(null) as Ref<EditableTimeline | null>;
  const operation = ref<TimelineEditorOperation>('idle');
  const status = ref('idle');
  const error = ref('');
  const renderStatus = ref('');
  const renderDirty = ref(true);
  const finalReviewInvalid = ref(false);
  const finalReviewRef = ref<Record<string, unknown> | null>(null);
  const renderResult = ref<Record<string, unknown> | null>(null);
  const reviewResult = ref<unknown>(null);
  const selectedClip = ref<{ kind: EditableTimeline['tracks'][number]['kind']; clipId: string } | null>(null);
  const currentTime = ref(0);
  const canUndo = ref(false);
  const canRedo = ref(false);
  const loadedEpisodeId = ref('');

  const undoStack: EditableTimeline[] = [];
  const redoStack: EditableTimeline[] = [];
  let requestSequence = 0;
  let actionSequence = 0;
  let savePromise: Promise<TimelineSaveResult | null> | null = null;
  let compilePromise: Promise<EditableTimeline | TimelineSaveResult | null> | null = null;
  let renderPromise: Promise<Record<string, unknown> | null> | null = null;
  let reviewPromise: Promise<unknown> | null = null;

  const dirty = computed(() => (
    timeline.value != null
    && JSON.stringify(timeline.value) !== JSON.stringify(savedTimeline.value)
  ));

  const busy = computed(() => operation.value !== 'idle');

  function reportError(kind: TimelineEditorErrorKind, cause: unknown): void {
    const message = errorMessage(cause);
    error.value = message;
    status.value = `${kind}_failed`;
    options.onError?.(message, cause, kind);
    options.onToast?.(message, 'error');
  }

  function requireEpisode(): string {
    const id = episodeId.value.trim();
    if (!id) throw new Error('episode id is required');
    return id;
  }

  function requireTimeline(): EditableTimeline {
    if (!timeline.value) throw new Error('no current EDL timeline; compile one explicitly first');
    return timeline.value;
  }

  function clearHistory(): void {
    savedRender = null;
    undoStack.splice(0);
    redoStack.splice(0);
    canUndo.value = false;
    canRedo.value = false;
  }

  function syncHistoryFlags(): void {
    canUndo.value = undoStack.length > 0;
    canRedo.value = redoStack.length > 0;
  }

  function resetForEpisode(id: string): void {
    actionSequence += 1;
    requestSequence += 1;
    savePromise = null;
    compilePromise = null;
    renderPromise = null;
    reviewPromise = null;
    timeline.value = null;
    savedTimeline.value = null;
    currentRef.value = null;
    currentHash.value = '';
    loadedEpisodeId.value = '';
    operation.value = 'idle';
    status.value = id ? 'unloaded' : 'idle';
    error.value = '';
    renderStatus.value = '';
    renderDirty.value = true;
    finalReviewInvalid.value = false;
    finalReviewRef.value = null;
    renderResult.value = null;
    reviewResult.value = null;
    selectedClip.value = null;
    currentTime.value = 0;
    clearHistory();
  }

  function acceptServerTimeline(raw: EdlTimeline): EditableTimeline {
    const next = normalizeTimeline(raw);
    timeline.value = next;
    savedTimeline.value = cloneTimeline(next);
    return next;
  }

  function updateVersion(view: {
    timeline_ref?: Record<string, unknown> | null;
    timeline_ref_hash?: string;
    timeline_hash?: string;
    render_status?: string;
    render_dirty?: boolean;
    final_review_invalid?: boolean;
    final_review_ref?: Record<string, unknown> | null;
  }): void {
    if (view.timeline_ref) currentRef.value = cloneTimeline(view.timeline_ref);
    const refHash = view.timeline_ref_hash || String(view.timeline_hash || '');
    if (refHash) currentHash.value = refHash;
    if (view.render_status != null) renderStatus.value = view.render_status;
    if (view.render_dirty != null) renderDirty.value = view.render_dirty;
    if (view.final_review_invalid != null) finalReviewInvalid.value = view.final_review_invalid;
    if ('final_review_ref' in view) finalReviewRef.value = cloneTimeline(view.final_review_ref ?? {});
  }

  /** Render state of the saved timeline, kept while there are local edits. */
  let savedRender: { status: string; dirty: boolean; invalid: boolean; ref: Record<string, unknown> | null } | null = null;

  /** Undoing back to the saved timeline brings its render and approval back. */
  function syncRenderState(): void {
    if (dirty.value || !savedRender) {
      markLocalRenderStale();
      return;
    }
    renderStatus.value = savedRender.status;
    renderDirty.value = savedRender.dirty;
    finalReviewInvalid.value = savedRender.invalid;
    finalReviewRef.value = savedRender.ref;
  }

  function markLocalRenderStale(): void {
    if (renderStatus.value === 'rendered') renderStatus.value = 'pending';
    renderDirty.value = true;
    finalReviewInvalid.value = true;
    finalReviewRef.value = null;
  }

  async function load(): Promise<EditableTimeline | null> {
    const id = requireEpisode();
    const request = ++requestSequence;
    const action = ++actionSequence;
    operation.value = 'loading';
    status.value = 'loading';
    error.value = '';
    try {
      // The new API maps a missing current EDL (404) to null.
      const client = options.client ?? productionClient();
      const raw = await client.getEdl(id);
      if (request !== requestSequence || id !== episodeId.value.trim()) return null;
      if (!raw) {
        resetForEpisode(id);
        status.value = 'no_current_timeline';
        return null;
      }
      let version: TimelineVersionFields = raw;
      if (!raw.timeline_ref || !(raw.timeline_ref_hash || raw.timeline_hash)) {
        // Version metadata may live in a sibling status endpoint; never guess
        // a save base when neither response supplies it.
        version = await client.getEdlStatus?.(id) ?? raw;
      }
      if (request !== requestSequence || id !== episodeId.value.trim()) return null;
      clearHistory();
      acceptServerTimeline(raw.timeline);
      loadedEpisodeId.value = id;
      updateVersion(version);
      const renderAssetID = String(version.render_asset_id || '');
      if (renderAssetID) renderResult.value = { render_asset_id: renderAssetID, status: renderStatus.value };
      status.value = !finalReviewInvalid.value && version.final_review_ref ? 'final_approved' : 'loaded';
      return timeline.value;
    } catch (cause) {
      if (action === actionSequence && request === requestSequence) reportError('load', cause);
      return null;
    } finally {
      if (action === actionSequence && request === requestSequence && operation.value === 'loading') {
        operation.value = 'idle';
      }
    }
  }

  /** Apply only a pure local edit. No API call or implicit save occurs. */
  function applyEdit(edit: (current: EditableTimeline) => EdlTimeline): boolean {
    if (!timeline.value) {
      reportError('edit', new Error('no current EDL timeline; compile one explicitly first'));
      return false;
    }
    const current = timeline.value;
    if (operation.value !== 'idle') {
      const cause = new Error(`cannot edit while timeline operation is ${operation.value}`);
      reportError('edit', cause);
      return false;
    }
    try {
      const next = normalizeTimeline(edit(cloneTimeline(current)));
      if (JSON.stringify(next) === JSON.stringify(current)) return false;
      if (!dirty.value) {
        savedRender = {
          status: renderStatus.value, dirty: renderDirty.value,
          invalid: finalReviewInvalid.value, ref: finalReviewRef.value,
        };
      }
      undoStack.push(cloneTimeline(current));
      redoStack.splice(0);
      timeline.value = next;
      selectedClip.value = null;
      currentTime.value = Math.min(currentTime.value, next.duration_sec);
      markLocalRenderStale();
      status.value = 'edited';
      error.value = '';
      syncHistoryFlags();
      return true;
    } catch (cause) {
      reportError('edit', cause);
      return false;
    }
  }

  function undo(): boolean {
    const previous = undoStack.pop();
    if (!previous || !timeline.value || operation.value !== 'idle') {
      syncHistoryFlags();
      return false;
    }
    redoStack.push(cloneTimeline(timeline.value));
    timeline.value = cloneTimeline(previous);
    selectedClip.value = null;
    currentTime.value = Math.min(currentTime.value, timeline.value.duration_sec);
    syncRenderState();
    status.value = dirty.value ? 'edited' : finalReviewRef.value && !finalReviewInvalid.value ? 'final_approved' : 'loaded';
    syncHistoryFlags();
    return true;
  }

  function redo(): boolean {
    const next = redoStack.pop();
    if (!next || !timeline.value || operation.value !== 'idle') {
      syncHistoryFlags();
      return false;
    }
    undoStack.push(cloneTimeline(timeline.value));
    timeline.value = cloneTimeline(next);
    selectedClip.value = null;
    currentTime.value = Math.min(currentTime.value, timeline.value.duration_sec);
    syncRenderState();
    status.value = dirty.value ? 'edited' : finalReviewRef.value && !finalReviewInvalid.value ? 'final_approved' : 'loaded';
    syncHistoryFlags();
    return true;
  }

  function save(note = ''): Promise<TimelineSaveResult | null> {
    if (savePromise) return savePromise;
    savePromise = performSave(note).finally(() => {
      savePromise = null;
    });
    return savePromise;
  }

  async function performSave(note: string): Promise<TimelineSaveResult | null> {
    const id = requireEpisode();
    const local = requireTimeline();
    if (!dirty.value) return null;
    if (!currentHash.value || !currentRef.value || (loadedEpisodeId.value && loadedEpisodeId.value !== id) || operation.value !== 'idle') {
      reportError('save', new Error(
        !currentHash.value || !currentRef.value
          ? 'load the current timeline hash before saving'
          : loadedEpisodeId.value !== id
            ? 'episode changed; load its timeline before saving'
            : `cannot save while timeline operation is ${operation.value}`,
      ));
      return null;
    }
    const action = ++actionSequence;
    const snapshot = cloneTimeline(local);
    const baseHash = currentHash.value;
    const baseRef = cloneTimeline(currentRef.value);
    operation.value = 'saving';
    status.value = 'saving';
    error.value = '';
    try {
      const result = await (options.client ?? productionClient()).saveEdl(id, {
        timeline: snapshot,
        base_hash: baseHash,
        base_ref: baseRef,
        note,
      });
      if (action !== actionSequence || id !== episodeId.value.trim()) return null;
      const saved = normalizeTimeline(result.timeline);
      savedTimeline.value = cloneTimeline(saved);
      currentRef.value = cloneTimeline(result.timeline_ref);
      currentHash.value = result.timeline_ref_hash || String(result.timeline_hash || '');
      if (!currentHash.value) throw new Error('saved EDL is missing its immutable ref hash');
      renderStatus.value = result.render_status;
      renderDirty.value = result.render_dirty;
      finalReviewInvalid.value = result.final_review_invalid;
      // Preserve another local edit made after the request if an integrator
      // intentionally allows it; the normal applyEdit guard blocks this case.
      if (JSON.stringify(timeline.value) === JSON.stringify(snapshot)) {
        timeline.value = cloneTimeline(saved);
        clearHistory();
      }
      loadedEpisodeId.value = id;
      status.value = 'saved';
      options.onToast?.('Timeline saved', 'success');
      options.onChanged?.();
      return result;
    } catch (cause) {
      if (action === actionSequence) reportError('save', cause);
      return null;
    } finally {
      if (action === actionSequence && operation.value === 'saving') operation.value = 'idle';
    }
  }

  /** Explicit compile only. Recompile requires confirmed=true or a confirmation hook. */
  function compile(compileOptions: TimelineCompileOptions = {}): Promise<EditableTimeline | TimelineSaveResult | null> {
    if (compilePromise) return compilePromise;
    compilePromise = performCompile(compileOptions).finally(() => {
      compilePromise = null;
    });
    return compilePromise;
  }

  async function performCompile(compileOptions: TimelineCompileOptions): Promise<EditableTimeline | TimelineSaveResult | null> {
    const id = requireEpisode();
    if (operation.value !== 'idle') throw new Error(`cannot compile while timeline operation is ${operation.value}`);
    const replacing = timeline.value != null;
    let confirmed: boolean;
    try {
      confirmed = compileOptions.confirmed
        ?? (options.confirmCompile == null ? false : await options.confirmCompile());
    } catch (cause) {
      reportError('compile', cause);
      return null;
    }
    if (id !== episodeId.value.trim()) return null;
    if (!confirmed) {
      // Declining the dialog is a normal cancel, not a failure.
      if (compileOptions.confirmed === undefined && options.confirmCompile) return null;
      const cause = new Error('explicit confirmation is required before compiling or replacing an EDL');
      reportError('compile', cause);
      return null;
    }
    if (replacing && dirty.value && !compileOptions.discardEdits) {
      reportError('compile', new Error('save or discard local edits before replacing the EDL'));
      return null;
    }
    const action = ++actionSequence;
    operation.value = 'compiling';
    status.value = 'compiling';
    error.value = '';
    try {
      const body: Record<string, unknown> = {
        fps: compileOptions.fps,
        width: compileOptions.width ?? width.value,
        height: compileOptions.height ?? height.value,
        dialogue_assets: compileOptions.dialogue_assets,
        replace_confirmed: replacing,
      };
      const result = await (options.client ?? productionClient()).compileEdl(id, body);
      if (action !== actionSequence || id !== episodeId.value.trim()) return null;
      const raw = 'timeline' in result ? result.timeline : result;
      let envelope = (('timeline' in result ? result : raw) as unknown) as TimelineVersionFields;
      if ((!envelope.timeline_ref || !(envelope.timeline_ref_hash || envelope.timeline_hash))
        && (options.client ?? productionClient()).getEdlStatus) {
        envelope = await (options.client ?? productionClient()).getEdlStatus!(id) ?? envelope;
        if (action !== actionSequence || id !== episodeId.value.trim()) return null;
      }
      acceptServerTimeline(raw);
      updateVersion(envelope);
      if (!envelope.timeline_ref || !(envelope.timeline_ref_hash || envelope.timeline_hash)) {
        throw new Error('compiled EDL is missing its content hash; refresh from the server');
      }
      clearHistory();
      loadedEpisodeId.value = id;
      renderStatus.value = String(envelope.render_status || 'pending');
      renderDirty.value = envelope.render_dirty !== false;
      finalReviewInvalid.value = true;
      selectedClip.value = null;
      currentTime.value = 0;
      status.value = 'compiled';
      options.onToast?.('Timeline compiled', 'success');
      options.onChanged?.();
      if ('timeline' in result) return { ...result, timeline: cloneTimeline(timeline.value!) };
      return timeline.value;
    } catch (cause) {
      if (action === actionSequence) reportError('compile', cause);
      return null;
    } finally {
      if (action === actionSequence && operation.value === 'compiling') operation.value = 'idle';
    }
  }

  function render(): Promise<Record<string, unknown> | null> {
    if (renderPromise) return renderPromise;
    renderPromise = performRender().finally(() => {
      renderPromise = null;
    });
    return renderPromise;
  }

  async function performRender(): Promise<Record<string, unknown> | null> {
    const id = requireEpisode();
    requireTimeline();
    if (dirty.value) {
      reportError('render', new Error('save timeline edits before rendering'));
      return null;
    }
    if (operation.value !== 'idle') throw new Error(`cannot render while timeline operation is ${operation.value}`);
    const action = ++actionSequence;
    operation.value = 'rendering';
    status.value = 'rendering';
    error.value = '';
    try {
      const result = await (options.client ?? productionClient()).renderEpisode(id);
      if (action !== actionSequence || id !== episodeId.value.trim()) return null;
      renderResult.value = result;
      renderStatus.value = String(result.status || 'rendered');
      renderDirty.value = false;
      status.value = 'rendered';
      options.onToast?.('Episode rendered', 'success');
      options.onChanged?.();
      return result;
    } catch (cause) {
      if (action === actionSequence) reportError('render', cause);
      return null;
    } finally {
      if (action === actionSequence && operation.value === 'rendering') operation.value = 'idle';
    }
  }

  /** Explicit final approval only; this does not render or save implicitly. */
  function finalReview(reviewOptions: TimelineReviewOptions = {}): Promise<unknown> {
    if (reviewPromise) return reviewPromise;
    reviewPromise = performFinalReview(reviewOptions).finally(() => {
      reviewPromise = null;
    });
    return reviewPromise;
  }

  async function performFinalReview(reviewOptions: TimelineReviewOptions): Promise<unknown> {
    const id = requireEpisode();
    requireTimeline();
    let confirmed: boolean;
    try {
      confirmed = reviewOptions.confirmed
        ?? (options.confirmFinalReview == null ? false : await options.confirmFinalReview());
    } catch (cause) {
      reportError('review', cause);
      return null;
    }
    if (id !== episodeId.value.trim()) return null;
    if (!confirmed) {
      reportError('review', new Error('explicit confirmation is required for final review'));
      return null;
    }
    if (dirty.value || renderDirty.value || renderStatus.value !== 'rendered') {
      reportError('review', new Error('save and render the current timeline before final review'));
      return null;
    }
    if (operation.value !== 'idle') throw new Error(`cannot review while timeline operation is ${operation.value}`);
    const action = ++actionSequence;
    operation.value = 'reviewing';
    status.value = 'reviewing';
    error.value = '';
    try {
      const result = await (options.client ?? productionClient()).finalReview(id, {
        approved_by: reviewOptions.approved_by,
        note: reviewOptions.note,
      });
      if (action !== actionSequence || id !== episodeId.value.trim()) return null;
      reviewResult.value = result;
      const snapshot = result && typeof result === 'object' ? result as Record<string, unknown> : {};
      let ref = snapshot.final_review_ref
        ?? (snapshot.state && typeof snapshot.state === 'object' ? (snapshot.state as Record<string, unknown>).final_review_ref : undefined);
      if ((!ref || typeof ref !== 'object' || Array.isArray(ref)) && options.client?.getEdlStatus) {
        const statusResult = await options.client.getEdlStatus(id);
        if (action !== actionSequence || id !== episodeId.value.trim()) return null;
        ref = statusResult?.final_review_ref;
      }
      if (!ref || typeof ref !== 'object' || Array.isArray(ref)) {
        throw new Error('final review succeeded but no immutable final_review_ref was returned; reload before delivery');
      }
      finalReviewInvalid.value = false;
      finalReviewRef.value = cloneTimeline(ref as Record<string, unknown>);
      status.value = 'final_approved';
      options.onToast?.('Final review approved', 'success');
      options.onChanged?.();
      return result;
    } catch (cause) {
      if (action === actionSequence) reportError('review', cause);
      return null;
    } finally {
      if (action === actionSequence && operation.value === 'reviewing') operation.value = 'idle';
    }
  }

  watch(episodeId, () => {
    // Cancel state ownership, not network work; stale responses are discarded.
    resetForEpisode(episodeId.value.trim());
  });

  function setSelectedClip(kind: EditableTimeline['tracks'][number]['kind'], clipId: string | null): void {
    selectedClip.value = clipId ? { kind, clipId } : null;
  }

  return {
    timeline,
    currentRef,
    currentHash,
    savedTimeline,
    dirty,
    operation,
    busy,
    status,
    error,
    renderStatus,
    renderDirty,
    finalReviewInvalid,
    finalReviewRef,
    renderResult,
    reviewResult,
    selectedClip,
    currentTime,
    canUndo,
    canRedo,
    loadedEpisodeId,
    load,
    applyEdit,
    undo,
    redo,
    save,
    compile,
    compileEdl: compile,
    render,
    renderEpisode: render,
    finalReview,
    approveFinal: finalReview,
    setSelectedClip,
    setCurrentTime(value: number) { currentTime.value = Math.max(0, value); },
  };
}
