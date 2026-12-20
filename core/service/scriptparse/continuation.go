package scriptparse

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/assemble"
)

// prepareGroupControls resolves frame- and clip-based control modes before a
// group is compiled or previewed. It never invents a first frame for a
// reference group, and it never silently downgrades a control mode to
// references. Missing inputs mark the group pending.
func (s *ProductionService) prepareGroupControls(agg *port.ProductionRecord, pipe *ScriptPipeline, groups []ShotGroupPlan, extract bool) ([]ShotGroupPlan, error) {
	out := append([]ShotGroupPlan(nil), groups...)
	for i := range out {
		g := &out[i]
		// An operator-bound guide video is a group-level motion reference, not a
		// control-mode choice. Apply it after the deterministic grouping.
		if row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+g.GroupID); err == nil && row != nil {
			if guideID := stateText(row.State["guide_video_asset_ref"]); guideID != "" {
				g.GuideVideoAssetRef = guideID
			}
		}
		switch g.ControlMode {
		case ControlModeReference:
			// Explicit legacy bindings may still carry a frame; the compiler
			// handles them as keyframed_shot. Nothing to resolve here.
		case ControlModeKeyframe:
			sh := firstGroupShot(pipe, *g)
			if sh == nil {
				g.PendingReason = "首帧条件缺少镜头"
				break
			}
			startFrame := sh.StartFrameAssetRef
			if sh.ExecutionIR != nil {
				startFrame = firstNonEmpty(sh.ExecutionIR.StartFrameAssetRef, startFrame)
			}
			if strings.TrimSpace(startFrame) == "" {
				g.PendingReason = "首帧尚未生成：先生成本组首帧静帧并绑定为开始帧"
				break
			}
			g.ControlSemantic = string(port.SemanticKeyframedShot)
		case ControlModeContinueTail, ControlModeExtendTail:
			// The dependency is the declared pixel seam, not the array position:
			// only this group waits on upstream media, everything else parallelises.
			upstreamID := g.DependsOnGroupID
			if upstreamID == "" {
				if i > 0 {
					upstreamID = out[i-1].GroupID
				}
			}
			if upstreamID == "" {
				if g.ControlMode == ControlModeExtendTail {
					g.PendingReason = "尾段视频延展需要上一镜头组，但本组是第一个镜头组"
				} else {
					g.PendingReason = "延续尾帧需要上一镜头组，但本组是第一个镜头组"
				}
				break
			}
			takeID, assetID, err := s.latestGroupTake(agg, upstreamID)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(takeID) == "" || strings.TrimSpace(assetID) == "" {
				if g.ControlMode == ControlModeExtendTail {
					g.PendingReason = fmt.Sprintf("等待上一镜头组 %s 生成完成，才能截取尾段视频", upstreamID)
				} else {
					g.PendingReason = fmt.Sprintf("等待上一镜头组 %s 生成完成，才能提取尾帧", upstreamID)
				}
				break
			}
			g.ContinuationSourceTakeID = takeID
			if g.ControlMode == ControlModeExtendTail {
				clipID, err := s.continuationClip(takeID, assetID, extract)
				if err != nil {
					return nil, err
				}
				if strings.TrimSpace(clipID) == "" {
					// Preview does not create assets. The group is still ready:
					// compile/submit will cut the clip before it locks the request.
					break
				}
				g.ContinuationVideoAssetRef = clipID
				g.ControlSemantic = string(port.SemanticVideoExtend)
				break
			}
			frameID, err := s.continuationFrame(takeID, assetID, extract)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(frameID) == "" {
				// Preview does not create assets. The group is still ready:
				// compile/submit will extract the frame before locking.
				break
			}
			g.ContinuationFrameAssetRef = frameID
			g.ControlSemantic = string(port.SemanticKeyframedShot)
		default:
			return nil, fmt.Errorf("group %s has unsupported control mode %q", g.GroupID, g.ControlMode)
		}
		if strings.TrimSpace(g.PendingReason) == "" {
			hash, err := shotGroupManifestHash(*g)
			if err != nil {
				return nil, err
			}
			g.InputManifestHash = hash
		}
	}
	return out, nil
}

func firstGroupShot(pipe *ScriptPipeline, g ShotGroupPlan) *ShotListItem {
	if len(g.ShotIDs) == 0 {
		return nil
	}
	return shotByID(pipe, g.ShotIDs[0])
}

// latestGroupTake returns the take that represents the group's current media:
// an accepted take always wins; otherwise the newest take whose input manifest
// still matches the locked group. Stale takes never produce a tail frame.
func (s *ProductionService) latestGroupTake(agg *port.ProductionRecord, groupID string) (string, string, error) {
	row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil {
		return "", "", err
	}
	if row == nil {
		return "", "", nil
	}
	currentHash := stateText(row.State["input_manifest_hash"])
	var acceptedID, acceptedAsset, latestID, latestAsset, latestAt string
	for _, raw := range stateMaps(row.State["take_refs"]) {
		ref, err := refFromMap(raw)
		if err != nil {
			continue
		}
		take, err := s.Records.GetAggregate(port.AggMediaTake, ref.ArtifactID)
		if err != nil || take == nil {
			continue
		}
		assetID := stateText(take.State["asset_id"])
		if assetID == "" {
			continue
		}
		takeHash := stateText(take.State["input_manifest_hash"])
		if takeHash == "" {
			if tr, err := refFromMap(stateMap(take.State["take_ref"])); err == nil {
				if env, err := s.Files.Load(tr); err == nil {
					body := map[string]any{}
					if json.Unmarshal(env.Body, &body) == nil {
						takeHash = stateText(body["input_manifest_hash"])
					}
				}
			}
		}
		if currentHash != "" && takeHash != "" && takeHash != currentHash {
			continue
		}
		if take.Status == "accepted" {
			acceptedID, acceptedAsset = take.ID, assetID
		}
		if at := stateText(take.CreatedAt); latestID == "" || at > latestAt {
			latestID, latestAsset, latestAt = take.ID, assetID, at
		}
	}
	if acceptedID != "" {
		return acceptedID, acceptedAsset, nil
	}
	return latestID, latestAsset, nil
}

// continuationClip cuts a short real tail segment for extend_tail groups.
// Reuse is keyed by the source take, so recompiling the same group never
// creates a new clip or changes the locked request hash.
func (s *ProductionService) continuationClip(takeID, videoAssetID string, extract bool) (string, error) {
	if s.Assets == nil {
		if !extract {
			return "", nil
		}
		return "", fmt.Errorf("Film asset store required for extend_tail groups")
	}
	const provider = "film-continuation-clip"
	const ref = "tailclip:"
	existing, err := s.Assets.FindByProviderRef(provider, ref+takeID)
	if err != nil {
		return "", err
	}
	if existing != nil {
		return existing.ID, nil
	}
	if !extract {
		return "", nil
	}
	row, err := s.Assets.Get(videoAssetID)
	if err != nil {
		return "", err
	}
	if row == nil || row.Kind != "video" {
		return "", fmt.Errorf("extend_tail source %s is not a video asset", videoAssetID)
	}
	videoPath, err := s.Assets.ResolvePath(videoAssetID)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", "film_tailclip_*.mp4")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)
	if err := assemble.ExtractTailClip(videoPath, tmpPath, continuationClipSeconds); err != nil {
		return "", err
	}
	out, err := s.Assets.CreateFromFile(tmpPath, port.CreateAssetOpts{
		Kind: "video", MimeType: "video/mp4", SourceProvider: provider, ProviderRef: ref + takeID,
		Metadata: map[string]any{"source_video_asset_id": videoAssetID, "source_take_id": takeID, "tail_seconds": continuationClipSeconds},
	})
	if err != nil {
		return "", err
	}
	return out.ID, nil
}

const continuationClipSeconds = 2.0

// continuationFrame reuses the extracted tail frame for a take, or extracts a
// new PNG asset when extract is true (compile/submit). Preview calls only reuse
// a previously extracted frame and never create assets or spend.
func (s *ProductionService) continuationFrame(takeID, videoAssetID string, extract bool) (string, error) {
	if s.Assets == nil {
		if !extract {
			return "", nil
		}
		return "", fmt.Errorf("Film asset store required for continue_tail groups")
	}
	const provider = "film-continuation-frame"
	// v2: extraction steps back from the last frame and is quality-checked.
	const ref = "tail:v2:"
	existing, err := s.Assets.FindByProviderRef(provider, ref+takeID)
	if err != nil {
		return "", err
	}
	if existing != nil {
		return existing.ID, nil
	}
	if !extract {
		return "", nil
	}
	row, err := s.Assets.Get(videoAssetID)
	if err != nil {
		return "", err
	}
	if row == nil || row.Kind != "video" {
		return "", fmt.Errorf("continue_tail source %s is not a video asset", videoAssetID)
	}
	videoPath, err := s.Assets.ResolvePath(videoAssetID)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", "film_tail_*.png")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)
	frameAt, err := extractContinuationFrame(videoPath, tmpPath)
	if err != nil {
		return "", err
	}
	if err := assemble.CheckFrameUsable(tmpPath); err != nil {
		return "", err
	}
	out, err := s.Assets.CreateFromFile(tmpPath, port.CreateAssetOpts{
		Kind: "image", MimeType: "image/png", SourceProvider: provider, ProviderRef: ref + takeID,
		Metadata: map[string]any{"source_video_asset_id": videoAssetID, "source_take_id": takeID, "frame_at_sec": frameAt},
	})
	if err != nil {
		return "", err
	}
	return out.ID, nil
}

// continuationFrameBackoffSec steps the continuation frame back from the very
// last frame: the final frame of a generated clip is often a motion-blurred or
// half-faded one, and it is the worst possible first frame for the next shot.
const continuationFrameBackoffSec = 1.0 / 12.0

// extractContinuationFrame picks the frame the next group should open on and
// returns its position in seconds.
func extractContinuationFrame(videoPath, outPath string) (float64, error) {
	duration, err := assemble.ProbeMediaDuration(videoPath)
	if err != nil || duration <= 2*continuationFrameBackoffSec {
		return 0, assemble.ExtractLastFrame(videoPath, outPath)
	}
	at := duration - continuationFrameBackoffSec
	if err := assemble.ExtractFrameAt(videoPath, outPath, at); err != nil {
		return 0, err
	}
	return at, nil
}

// invalidatePixelDependents marks groups whose continuation input was extracted
// from a DIFFERENT take of this group as stale: their locked request still
// points at a tail frame/clip that no longer represents the accepted picture.
// Groups without media yet are untouched — they extract from the newly accepted
// take at compile time. Recompiling a stale group re-extracts and re-locks it.
func (s *ProductionService) invalidatePixelDependents(agg *port.ProductionRecord, groupID, acceptedTakeID string) error {
	rows, err := s.Records.ListAggregates(port.AggShotGroup, agg.SeriesID, agg.EpisodeID, 500)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if stateText(row.State["production_id"]) != agg.ID {
			continue
		}
		if stateText(row.State["depends_on_group_id"]) != groupID {
			continue
		}
		source := stateText(row.State["continuation_source_take_id"])
		if source == "" || source == acceptedTakeID {
			continue
		}
		if len(stateMaps(row.State["take_refs"])) == 0 {
			continue
		}
		if row.Status == "stale" || row.Status == "superseded" {
			continue
		}
		state := cloneState(row.State)
		state["stale_reason"] = fmt.Sprintf("上游镜头组 %s 采用了新 take %s，需要重新提取尾帧/尾段并重编译", groupID, acceptedTakeID)
		if _, err := s.Records.UpdateAggregate(port.AggShotGroup, row.ID, "stale", state); err != nil {
			return err
		}
	}
	return nil
}

// BindGroupGuideVideo binds an existing Film video asset as this group's motion
// reference (for example an uploaded white-model clip used to guide blocking and pacing).
// UnbindGroupGuideVideo removes the blockout guide from a group. The locked
// manifest changes with it, so the group must be recompiled before submit; the
// uploaded Film asset itself is left untouched in the gallery.
func (s *ProductionService) UnbindGroupGuideVideo(episodeID, groupID string) error {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return fmt.Errorf("episode %s has no production", episodeID)
	}
	row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return fmt.Errorf("shot group %s not compiled for episode %s", groupID, episodeID)
	}
	state := cloneState(row.State)
	delete(state, "guide_video_asset_ref")
	delete(state, "guide_video_duration_sec")
	delete(state, "guide_video_source_hash")
	if _, err := s.Records.UpdateAggregate(port.AggShotGroup, row.ID, "", state); err != nil {
		return err
	}
	return nil
}

func (s *ProductionService) BindGroupGuideVideo(episodeID, groupID, assetID string) error {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil || agg == nil {
		return fmt.Errorf("episode %s has no production", episodeID)
	}
	row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return fmt.Errorf("shot group %s not compiled for episode %s", groupID, episodeID)
	}
	assetID = strings.TrimSpace(assetID)
	if s.Assets == nil {
		return fmt.Errorf("Film asset store is required to validate a guide video")
	}
	asset, err := s.Assets.Get(assetID)
	if err != nil || asset == nil {
		return fmt.Errorf("guide video asset %s not found", assetID)
	}
	if asset.Kind != "video" {
		return fmt.Errorf("guide video asset %s is %s, not video", assetID, asset.Kind)
	}
	path, err := s.Assets.ResolvePath(assetID)
	if err != nil {
		return fmt.Errorf("guide video path: %w", err)
	}
	seriesDetail, err := s.Series.Get(agg.SeriesID)
	if err != nil {
		return fmt.Errorf("guide video series: %w", err)
	}
	world, err := PrevizWorldFromSeries(s.Workspace, seriesDetail, pipe.SceneSpaces)
	if err != nil {
		return fmt.Errorf("guide video world binding is invalid: %w", err)
	}
	guideSourceHash := ""
	if asset.Metadata != nil {
		if cut, ok := asset.Metadata["previz_cut_count"]; ok && stateInt(cut) != 1 {
			return fmt.Errorf("guide video must contain exactly one continuous camera take")
		}
		if source := stateText(asset.Metadata["previz_source_hash"]); source != "" {
			expected, hashErr := previzGroupSourceHash(pipe, stateStrings(row.State["shot_ids"]), stateFloat(row.State["duration_sec"]), world)
			if hashErr != nil {
				return fmt.Errorf("guide video source hash: %w", hashErr)
			}
			if source != expected {
				return fmt.Errorf("guide video was rendered from an outdated previz source hash")
			}
			guideSourceHash = expected
		}
	}
	duration, err := assemble.ProbeMediaDuration(path)
	if err != nil || duration <= 0 {
		return fmt.Errorf("guide video must be ffprobe-readable with positive duration: %v", err)
	}
	if asset.Metadata != nil {
		worldID := stateText(asset.Metadata["previz_world_id"])
		worldHash := stateText(asset.Metadata["previz_world_hash"])
		if worldID != "" || worldHash != "" {
			if world == nil {
				return fmt.Errorf("guide video declares a world but the series has no bound world")
			}
			if worldID != "" && worldID != world.WorldID {
				return fmt.Errorf("guide video world %s does not match bound world %s", worldID, world.WorldID)
			}
			if worldHash != "" && worldHash != world.ContentHash {
				return fmt.Errorf("guide video world hash is stale; rebuild the clip from the current world")
			}
		}
	}
	expected := stateFloat(row.State["duration_sec"])
	if expected > 0 && math.Abs(duration-expected) > 1.0/24.0+0.01 {
		return fmt.Errorf("guide video duration %.3fs does not match group %s duration %.3fs; export exactly one shot per clip", duration, groupID, expected)
	}
	state := cloneState(row.State)
	state["guide_video_asset_ref"] = assetID
	state["guide_video_duration_sec"] = duration
	// Record which cut this clip was rendered from so preview/handoff/submit can
	// flag it after a reparse instead of silently reusing another cut's guide.
	if guideSourceHash != "" {
		state["guide_video_source_hash"] = guideSourceHash
	}
	if _, err := s.Records.UpdateAggregate(port.AggShotGroup, row.ID, "", state); err != nil {
		return err
	}
	return nil
}
