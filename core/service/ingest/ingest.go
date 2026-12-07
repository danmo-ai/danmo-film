package ingest

import (
	"context"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/assemble"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

var singleAssetKeys = []string{
	"source_asset_id", "control_asset_id", "mask_asset_id",
	"start_asset_id", "end_asset_id", "tail_asset_id",
	"last_frame_asset_id", "end_frame_asset_id",
	"keyframe_asset_id", "segment_asset_id", "reference_asset_id",
	"source_video_asset_id", "video_asset_id",
	"grounding_panorama_asset_id", "grounding_depth_asset_id", "final_asset_id",
}

var listAssetKeys = []string{
	"reference_asset_ids",
	"reference_video_asset_ids",
	"reference_images",
	"reference_videos",
}

func isSingleAssetKey(key string) bool {
	for _, k := range singleAssetKeys {
		if k == key {
			return true
		}
	}
	return strings.HasSuffix(key, "_asset_id")
}

func isListAssetKey(key string) bool {
	for _, k := range listAssetKeys {
		if k == key {
			return true
		}
	}
	return false
}

func GuessKind(mimeType, fallback string) string {
	mt := strings.ToLower(mimeType)
	switch {
	case strings.HasPrefix(mt, "image/"):
		return "image"
	case strings.HasPrefix(mt, "audio/"):
		return "audio"
	case strings.HasPrefix(mt, "video/"):
		return "video"
	default:
		if fallback == "" {
			return "video"
		}
		return fallback
	}
}

func IngestProviderAsset(ctx context.Context, gen port.GenerationProvider, store port.AssetStore, providerAssetID, kind, mimeType, sourceTaskID string, metadata map[string]any) (*port.FilmAsset, error) {
	ref := strings.TrimSpace(providerAssetID)
	if ref == "" {
		return nil, fmt.Errorf("provider_asset_id is required")
	}
	if sqlite.IsFilmAssetID(ref) {
		existing, err := store.Get(ref)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			return nil, fmt.Errorf("Film asset not found: %s", ref)
		}
		return existing, nil
	}
	cached, err := store.FindByProviderRef(gen.ID(), ref)
	if err != nil {
		return nil, err
	}
	if cached != nil {
		return cached, nil
	}
	// The same finished task can arrive twice at once (SSE result event and a
	// poll/refresh). Serialize ingest per provider ref so the second caller sees
	// the first row instead of writing a duplicate file.
	unlock := lockProviderRef(gen.ID(), ref)
	defer unlock()
	cached, err = store.FindByProviderRef(gen.ID(), ref)
	if err != nil {
		return nil, err
	}
	if cached != nil {
		return cached, nil
	}
	suffix := ".mp4"
	switch kind {
	case "image":
		suffix = ".png"
	case "audio":
		suffix = ".wav"
	}
	tmp, err := os.CreateTemp("", "film_ingest_*"+suffix)
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := gen.DownloadResult(ctx, ref, tmp.Name()); err != nil {
		return nil, err
	}
	mt := mimeType
	if mt == "" {
		mt = mime.TypeByExtension(filepath.Ext(tmp.Name()))
	}
	if mt == "" {
		switch kind {
		case "image":
			mt = "image/png"
		case "audio":
			mt = "audio/wav"
		default:
			mt = "video/mp4"
		}
	}
	// Probe real duration so media QA judges against measured bytes, not
	// provider claims. A missing probe leaves QA pending (human), never fake.
	if (kind == "video" || kind == "audio") && metadata["duration_sec"] == nil {
		if d, probeErr := assemble.ProbeMediaDuration(tmp.Name()); probeErr == nil && d > 0 {
			if metadata == nil {
				metadata = map[string]any{}
			}
			metadata["duration_sec"] = d
		}
	}
	return store.CreateFromFile(tmp.Name(), port.CreateAssetOpts{
		Kind: kind, MimeType: mt, SourceProvider: gen.ID(), ProviderRef: ref,
		SourceTaskID: sourceTaskID, Metadata: metadata,
	})
}

func IngestTaskAssetIDs(ctx context.Context, gen port.GenerationProvider, store port.AssetStore, task map[string]any, defaultKind string) map[string]any {
	out := cloneMap(task)
	status := strings.ToLower(str(out["status"]))
	rawIDs, _ := out["asset_ids"].([]any)
	if len(rawIDs) == 0 {
		if ss, ok := out["asset_ids"].([]string); ok {
			for _, s := range ss {
				rawIDs = append(rawIDs, s)
			}
		}
	}
	if len(rawIDs) == 0 {
		return out
	}
	switch status {
	case "queued", "pending", "running", "cancelled", "canceled", "failed", "error":
		return out
	}
	kind := TaskMediaKind(out, defaultKind)
	tid := str(out["id"])
	if tid == "" {
		tid = str(out["task_id"])
	}
	meta := lineageMetadataFromTask(out)
	var filmIDs []string
	var providerIDs []string
	for _, rid := range rawIDs {
		aid := strings.TrimSpace(fmt.Sprint(rid))
		if aid == "" {
			continue
		}
		row, err := IngestProviderAsset(ctx, gen, store, aid, kind, "", tid, meta)
		if err != nil {
			out["ingest_error"] = err.Error()
			return out
		}
		filmIDs = append(filmIDs, row.ID)
		providerIDs = append(providerIDs, aid)
	}
	ids := make([]any, len(filmIDs))
	for i, id := range filmIDs {
		ids[i] = id
	}
	out["asset_ids"] = ids
	out["provider_asset_ids"] = providerIDs
	return out
}

func StageFilmAsset(ctx context.Context, gen port.GenerationProvider, store port.AssetStore, filmAssetID string) (string, error) {
	path, err := store.ResolvePath(filmAssetID)
	if err != nil {
		return "", err
	}
	row, err := store.Get(filmAssetID)
	if err != nil {
		return "", err
	}
	mimeType := "application/octet-stream"
	if row != nil && row.MimeType != "" {
		mimeType = row.MimeType
	}
	staged, err := gen.StageInput(ctx, path, mimeType)
	if err != nil {
		return "", err
	}
	pid := str(staged["id"])
	if pid == "" {
		pid = str(staged["asset_id"])
	}
	if pid == "" {
		return "", fmt.Errorf("provider stage_input_file returned no id: %v", staged)
	}
	return pid, nil
}

func RewriteBodyAssetRefs(ctx context.Context, body map[string]any, gen port.GenerationProvider, store port.AssetStore) (map[string]any, error) {
	out := cloneMap(body)
	staged, err := stageAssetRefsDeep(ctx, out, gen, store)
	if err != nil {
		return nil, err
	}
	return staged.(map[string]any), nil
}

func stageAssetRefsDeep(ctx context.Context, v any, gen port.GenerationProvider, store port.AssetStore) (any, error) {
	switch x := v.(type) {
	case map[string]any:
		out := cloneMap(x)
		for key, val := range out {
			if isSingleAssetKey(key) {
				s := strings.TrimSpace(fmt.Sprint(val))
				if sqlite.IsFilmAssetID(s) {
					pid, err := StageFilmAsset(ctx, gen, store, s)
					if err != nil {
						return nil, err
					}
					out[key] = pid
					continue
				}
			}
			if isListAssetKey(key) {
				if rewritten, err := stageReferenceAssetIDs(ctx, val, gen, store); err != nil {
					return nil, err
				} else {
					out[key] = rewritten
					continue
				}
			}
			next, err := stageAssetRefsDeep(ctx, val, gen, store)
			if err != nil {
				return nil, err
			}
			out[key] = next
		}
		return out, nil
	case []any:
		arr := make([]any, len(x))
		for i, item := range x {
			next, err := stageAssetRefsDeep(ctx, item, gen, store)
			if err != nil {
				return nil, err
			}
			arr[i] = next
		}
		return arr, nil
	default:
		return v, nil
	}
}

func stageReferenceAssetIDs(ctx context.Context, val any, gen port.GenerationProvider, store port.AssetStore) ([]any, error) {
	raw, ok := val.([]any)
	if !ok {
		if ss, ok := val.([]string); ok {
			for _, s := range ss {
				raw = append(raw, s)
			}
		}
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var rewritten []any
	for _, item := range raw {
		s := strings.TrimSpace(fmt.Sprint(item))
		if s == "" {
			continue
		}
		if sqlite.IsFilmAssetID(s) {
			pid, err := StageFilmAsset(ctx, gen, store, s)
			if err != nil {
				return nil, err
			}
			rewritten = append(rewritten, pid)
		} else {
			rewritten = append(rewritten, s)
		}
	}
	return rewritten, nil
}

func MaterializeSegmentPath(ctx context.Context, assetID, dest string, gen port.GenerationProvider, store port.AssetStore) error {
	aid := strings.TrimSpace(assetID)
	if aid == "" {
		return fmt.Errorf("empty segment asset id")
	}
	if sqlite.IsFilmAssetID(aid) {
		src, err := store.ResolvePath(aid)
		if err != nil {
			return err
		}
		return copyFile(src, dest)
	}
	return gen.DownloadResult(ctx, aid, dest)
}

// lineageMetadataFromTask keeps request lineage on ingested Film assets so
// generation attempts remain replayable (profile/model/protocol/prompt/refs).
func lineageMetadataFromTask(task map[string]any) map[string]any {
	meta := map[string]any{}
	if raw, ok := task["metadata"].(map[string]any); ok {
		for k, v := range raw {
			meta[k] = v
		}
	}
	if req, ok := task["request"].(map[string]any); ok {
		meta["source_request"] = sanitizeRequestLineage(req)
	} else if req, ok := task["request_body"].(map[string]any); ok {
		meta["source_request"] = sanitizeRequestLineage(req)
	}
	for _, k := range []string{"model", "profile_id", "film_protocol", "mode", "prompt", "negative_prompt"} {
		if v, ok := task[k]; ok && str(v) != "" {
			if _, exists := meta[k]; !exists {
				meta[k] = v
			}
		}
	}
	if len(meta) == 0 {
		return nil
	}
	meta["generation_lineage"] = true
	return meta
}

func sanitizeRequestLineage(req map[string]any) map[string]any {
	out := map[string]any{}
	keep := []string{
		"model", "profile_id", "prompt", "negative_prompt", "duration", "size",
		"resolution", "ratio", "aspect_ratio", "fps", "num_frames", "seed",
		"generate_audio", "film_protocol", "mode", "chain_mode",
		"source_asset_id", "start_asset_id", "end_asset_id", "tail_asset_id",
		"reference_asset_ids", "reference_video_asset_ids", "reference_audio_asset_ids",
		"metadata",
	}
	for _, k := range keep {
		if v, ok := req[k]; ok {
			out[k] = v
		}
	}
	return out
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

var providerRefLocks = struct {
	sync.Mutex
	entries map[string]*providerRefLock
}{entries: map[string]*providerRefLock{}}

type providerRefLock struct {
	mu   sync.Mutex
	refs int
}

// lockProviderRef serializes ingest of one provider asset across concurrent
// result transports in this process. Entries are dropped when the last waiter
// leaves, so the map does not grow with asset count.
func lockProviderRef(provider, ref string) func() {
	key := provider + "\x00" + ref
	providerRefLocks.Lock()
	entry := providerRefLocks.entries[key]
	if entry == nil {
		entry = &providerRefLock{}
		providerRefLocks.entries[key] = entry
	}
	entry.refs++
	providerRefLocks.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		providerRefLocks.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(providerRefLocks.entries, key)
		}
		providerRefLocks.Unlock()
	}
}

// TaskMediaKind reads the asset kind a finished generation task produced. Task
// payloads differ per provider and per transport (poll response vs SSE result
// event), so infer from every neutral signal the contract may carry: an explicit
// `media` field, a task/action label (`image.generation`, `image.create`), the
// produced file extension, or an audio-format hint. Only then fall back.
func TaskMediaKind(task map[string]any, fallback string) string {
	switch media := strings.ToLower(strings.TrimSpace(str(task["media"]))); media {
	case "image", "video", "audio":
		return media
	}
	label := strings.ToLower(strings.Join([]string{
		str(task["kind"]), str(task["task_kind"]), str(task["action"]),
	}, " "))
	switch {
	case strings.Contains(label, "image"):
		return "image"
	case strings.Contains(label, "audio"):
		return "audio"
	case strings.Contains(label, "video"):
		return "video"
	}
	for _, path := range stringList(task["output_paths"]) {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".png", ".jpg", ".jpeg", ".webp":
			return "image"
		case ".wav", ".mp3", ".m4a", ".flac":
			return "audio"
		case ".mp4", ".mov", ".webm":
			return "video"
		}
	}
	if fallback != "" {
		return fallback
	}
	return "video"
}

func stringList(v any) []string {
	switch list := v.(type) {
	case []string:
		return list
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s := str(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
