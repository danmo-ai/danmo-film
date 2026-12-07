package scriptparse

// Product-facing workflow is organized by reviewable artifacts. Internal story
// and direction locks remain safety mechanisms, not separate user-facing gates.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

type ArtifactLifecycle string

const (
	ArtifactDraft            ArtifactLifecycle = "draft"
	ArtifactValidating       ArtifactLifecycle = "validating"
	ArtifactReviewing        ArtifactLifecycle = "reviewing"
	ArtifactRepairing        ArtifactLifecycle = "repairing"
	ArtifactReadyForReview   ArtifactLifecycle = "ready_for_review"
	ArtifactAccepted         ArtifactLifecycle = "accepted"
	ArtifactDecisionRequired ArtifactLifecycle = "decision_required"
	ArtifactNeedsHuman       ArtifactLifecycle = "needs_human"
	ArtifactChangeRequested  ArtifactLifecycle = "change_requested"
	ArtifactStale            ArtifactLifecycle = "stale"
	ArtifactFailed           ArtifactLifecycle = "failed"
)

// FieldConsumerKind makes a field's real downstream effect auditable.
type FieldConsumerKind string

const (
	ConsumerStoryReview FieldConsumerKind = "story_review"
	ConsumerContinuity  FieldConsumerKind = "continuity"
	ConsumerDirection   FieldConsumerKind = "direction"
	ConsumerExecutionIR FieldConsumerKind = "execution_ir"
	ConsumerCompiler    FieldConsumerKind = "compiler"
	ConsumerAudio       FieldConsumerKind = "audio"
	ConsumerEDL         FieldConsumerKind = "edl"
	ConsumerReview      FieldConsumerKind = "review_only"
	ConsumerDisplay     FieldConsumerKind = "display_only"
)

type FieldConsumer struct {
	Artifact string            `json:"artifact"`
	Field    string            `json:"field"`
	Kind     FieldConsumerKind `json:"kind"`
	Consumer string            `json:"consumer"`
	UIPath   string            `json:"ui_path"`
	// Expansion is the direction layer's licence to write this field:
	//   A = production craft, freely expanded without approval;
	//   B = visible detail the script does not state, allowed but declared in
	//       shot proposals and reviewable one field at a time;
	//   C = story canon or canon-bound references, never expanded by direction.
	Expansion string `json:"expansion,omitempty"`
}

// ProductionFieldConsumers is the canonical field ownership matrix. A field
// marked execution_ir/compiler/audio/edl must have a contract test proving its
// effect; display_only fields must never be described as generation controls.
var ProductionFieldConsumers = []FieldConsumer{
	{Artifact: "episode_story", Field: "global_beats", Kind: ConsumerStoryReview, Consumer: "event coverage and scene skeleton", UIPath: "script.overview"},
	{Artifact: "episode_story", Field: "hypotheses", Kind: ConsumerReview, Consumer: "uncertainty review; never story canon", UIPath: "script.overview"},
	{Artifact: "episode_story", Field: "open_questions", Kind: ConsumerReview, Consumer: "human fact decision", UIPath: "script.overview"},
	{Artifact: "entity_registry", Field: "characters.identity_baseline", Kind: ConsumerDirection, Consumer: "identity/relationship direction; not portrait prompt", UIPath: "cast.facts"},
	{Artifact: "entity_registry", Field: "characters.visual_identity", Kind: ConsumerExecutionIR, Consumer: "identity reference and visual continuity", UIPath: "cast.identity"},
	{Artifact: "entity_registry", Field: "characters.looks", Kind: ConsumerExecutionIR, Consumer: "wardrobe reference and cast binding", UIPath: "cast.looks"},
	{Artifact: "entity_registry", Field: "characters.voice_id", Kind: ConsumerAudio, Consumer: "TTS voice selection", UIPath: "cast.voice"},
	{Artifact: "entity_registry", Field: "locations.looks", Kind: ConsumerExecutionIR, Consumer: "unpopulated location reference", UIPath: "scenes.references"},
	{Artifact: "scene_story", Field: "cast_present_ids", Kind: ConsumerDirection, Consumer: "shot cast; names are display projection", UIPath: "script.scenes"},
	{Artifact: "scene_story", Field: "dialogue_occurrences", Kind: ConsumerAudio, Consumer: "TTS, native audio, subtitles and ASR", UIPath: "script.dialogue"},
	{Artifact: "scene_story", Field: "action_occurrences", Kind: ConsumerDirection, Consumer: "beats, shot action and media review", UIPath: "script.scenes"},
	{Artifact: "scene_story", Field: "beats", Kind: ConsumerDirection, Consumer: "shot coverage", UIPath: "script.beats"},
	{Artifact: "scene_story", Field: "state_deltas", Kind: ConsumerContinuity, Consumer: "scene and episode continuity", UIPath: "script.continuity"},
	{Artifact: "shot_task", Field: "source_beat_ids", Kind: ConsumerDirection, Consumer: "narrative coverage and lineage", UIPath: "storyboard.task", Expansion: "C"},
	{Artifact: "shot_task", Field: "composition", Kind: ConsumerExecutionIR, Consumer: "visual plan and compiled request", UIPath: "storyboard.task", Expansion: "A"},
	{Artifact: "shot_task", Field: "camera_move", Kind: ConsumerExecutionIR, Consumer: "timed camera intent and compiled request", UIPath: "storyboard.execution", Expansion: "A"},
	{Artifact: "shot_task", Field: "performance_plans", Kind: ConsumerExecutionIR, Consumer: "timed performance and media acceptance", UIPath: "storyboard.execution", Expansion: "A"},
	{Artifact: "shot_task", Field: "lighting", Kind: ConsumerExecutionIR, Consumer: "visual plan and compiled request", UIPath: "storyboard.execution", Expansion: "A"},
	{Artifact: "shot_task", Field: "start_state", Kind: ConsumerExecutionIR, Consumer: "entry continuity and visual plan", UIPath: "storyboard.execution", Expansion: "A"},
	{Artifact: "shot_task", Field: "end_state", Kind: ConsumerExecutionIR, Consumer: "exit continuity and tail-frame intent", UIPath: "storyboard.execution", Expansion: "A"},
	{Artifact: "shot_task", Field: "continuity_notes", Kind: ConsumerExecutionIR, Consumer: "invariant constraints and media review", UIPath: "storyboard.execution", Expansion: "A"},
	{Artifact: "shot_task", Field: "prop_ids", Kind: ConsumerExecutionIR, Consumer: "prop binding and visual plan", UIPath: "storyboard.assets", Expansion: "C"},
	{Artifact: "shot_execution", Field: "preview_frame", Kind: ConsumerReview, Consumer: "storyboard preview and animatic", UIPath: "storyboard.preview"},
	{Artifact: "shot_execution", Field: "start_frame_asset_ref", Kind: ConsumerCompiler, Consumer: "keyframed_shot first-frame condition", UIPath: "storyboard.execution", Expansion: "A"},
	{Artifact: "shot_execution", Field: "end_frame_asset_ref", Kind: ConsumerCompiler, Consumer: "keyframed_shot tail-frame condition", UIPath: "storyboard.execution", Expansion: "A"},
	{Artifact: "shot_execution", Field: "acceptance", Kind: ConsumerReview, Consumer: "media QA semantic acceptance clauses", UIPath: "storyboard.takes"},
	{Artifact: "shot_task", Field: "audio_plan.ambience_asset_ref", Kind: ConsumerEDL, Consumer: "animatic and EDL ambience bed from a bound Film asset", UIPath: "delivery.timeline"},
	{Artifact: "shot_task", Field: "audio_plan.music_note", Kind: ConsumerReview, Consumer: "BGM selection guidance; the bed itself is a bound episode asset", UIPath: "delivery.music"},
	{Artifact: "shot_task", Field: "blocking", Kind: ConsumerExecutionIR, Consumer: "deterministic seam checks and compiled spatial constraints", UIPath: "storyboard.blocking", Expansion: "A"},
	{Artifact: "shot_task", Field: "transition_in", Kind: ConsumerCompiler, Consumer: "seam semantics, grouping barriers and pixel-continuity dependency", UIPath: "storyboard.transition", Expansion: "A"},
	{Artifact: "shot_task", Field: "proposals", Kind: ConsumerReview, Consumer: "declared level-B expansions, vetoed one field at a time", UIPath: "storyboard.proposals", Expansion: "B"}, {Artifact: "shot_group", Field: "shot_specs", Kind: ConsumerCompiler, Consumer: "typed provider request", UIPath: "storyboard.request"},
	{Artifact: "media_take", Field: "qa_card", Kind: ConsumerReview, Consumer: "automatic or human take acceptance", UIPath: "storyboard.takes"},
	{Artifact: "episode_edl", Field: "tracks", Kind: ConsumerEDL, Consumer: "deterministic ffmpeg render", UIPath: "delivery.timeline"},
	{Artifact: "render_manifest", Field: "timeline_hash", Kind: ConsumerEDL, Consumer: "immutable render and final approval", UIPath: "delivery.render"},
}

func FieldConsumerFor(artifact, field string) (FieldConsumer, bool) {
	for _, row := range ProductionFieldConsumers {
		if row.Artifact == artifact && row.Field == field {
			return row, true
		}
	}
	return FieldConsumer{}, false
}

// ReviewPacket is the only user-facing checkpoint contract. It always describes
// the revalidated candidate, never an unapplied repair preview.
type ReviewPacket struct {
	PacketID         string            `json:"packet_id"`
	ArtifactKind     string            `json:"artifact_kind"`
	ArtifactID       string            `json:"artifact_id"`
	Version          string            `json:"version"`
	ContentHash      string            `json:"content_hash"`
	Status           ArtifactLifecycle `json:"status"`
	Reviewed         bool              `json:"reviewed"`
	RepairRound      int               `json:"repair_round"`
	TechnicalRetries int               `json:"technical_retries,omitempty"`
	Findings         []RepairTarget    `json:"findings,omitempty"`
	Patches          []RepairPatch     `json:"patches,omitempty"`
	Warnings         []string          `json:"warnings,omitempty"`
	Decisions        []string          `json:"decisions,omitempty"`
	AffectedRefs     []string          `json:"affected_refs,omitempty"`
	AllowedActions   []string          `json:"allowed_actions,omitempty"`
	ReviewedHash     string            `json:"reviewed_hash,omitempty"`
}

func BuildReviewPacket(pipe *ScriptPipeline, kind, id string) (*ReviewPacket, error) {
	if pipe == nil {
		return nil, fmt.Errorf("pipeline required")
	}
	body, err := artifactBodyForReview(pipe, kind)
	if err != nil {
		return nil, err
	}
	hash, err := hashReviewContent(body)
	if err != nil {
		return nil, err
	}
	packet := &ReviewPacket{
		PacketID:     "review_" + kind + "_" + pipe.VersionID,
		ArtifactKind: kind, ArtifactID: id, Version: pipe.VersionID,
		ContentHash: hash, Status: ArtifactDraft, Findings: CollectRepairTargets(pipe), Patches: pipe.ReviewPatches,
	}
	if hasOpenReviewBlockers(pipe) {
		packet.Status = ArtifactNeedsHuman
	}
	if pipe.Workflow.AwaitingReview != "blueprint" {
		for _, finding := range packet.Findings {
			if finding.Severity == "blocker" {
				packet.Status = ArtifactNeedsHuman
			}
			if finding.Severity == "major" && strings.TrimSpace(finding.FieldPath) == "" {
				packet.Decisions = append(packet.Decisions, finding.Problem)
			}
		}
	}
	packet.Reviewed = pipe.StoryReview != nil && pipe.StoryReview.Reviewed
	if kind == "production_blueprint" {
		packet.Reviewed = packet.Reviewed && pipe.AuditReport != nil
	}
	revalidated := map[string]bool{}
	for _, bundle := range pipe.BundleRecords {
		for _, batch := range bundle.Batches {
			reviewKind := "episode_story"
			if bundle.Kind == "direction" {
				reviewKind = "production_blueprint"
			}
			bundleBody, bodyErr := artifactBodyForReview(pipe, reviewKind)
			if bodyErr != nil {
				return nil, bodyErr
			}
			bundleHash, hashErr := hashReviewContent(bundleBody)
			if hashErr != nil {
				return nil, hashErr
			}
			revalidated[bundle.Kind] = revalidated[bundle.Kind] || batch.ReviewedHash == bundleHash
			if batch.RepairRound > packet.RepairRound {
				packet.RepairRound = batch.RepairRound
			}
		}
	}
	packet.ReviewedHash = ""
	if revalidated["story"] {
		packet.ReviewedHash = hash
	}
	if kind == "production_blueprint" {
		packet.ReviewedHash = ""
		packet.Reviewed = packet.Reviewed && revalidated["story"] && revalidated["direction"]
		if packet.Reviewed {
			packet.ReviewedHash = hash
		}
	}
	if len(packet.Decisions) > 0 {
		packet.Status = ArtifactDecisionRequired
	}
	if pipe.Workflow.Status == "failed" {
		packet.Status = ArtifactFailed
	}
	if packet.Status == ArtifactDraft && packet.Reviewed {
		packet.Status = ArtifactReadyForReview
	}
	packet.AllowedActions = []string{"request_changes"}
	if packet.Status == ArtifactReadyForReview {
		packet.AllowedActions = append(packet.AllowedActions, "accept")
	}
	if packet.Status == ArtifactDecisionRequired {
		packet.AllowedActions = append(packet.AllowedActions, "decide_fact")
	}
	return packet, nil
}

// stableReviewContent removes the approval act itself from the fingerprint.
// Review status is workflow metadata, not story/space/camera content. Every real
// narrative, spatial, shot and execution field remains covered by the hash.
func stableReviewContent(pipe *ScriptPipeline) *ScriptPipeline {
	if pipe == nil {
		return nil
	}
	out := cloneJSONValue(*pipe, &ScriptPipeline{})
	if out == nil {
		return nil
	}
	if out.StoryMap != nil {
		out.StoryMap.ReviewStatus = ""
	}
	if out.Continuity != nil {
		out.Continuity.ReviewStatus = ""
	}
	if out.EntityRegistry != nil {
		for i := range out.EntityRegistry.Characters {
			out.EntityRegistry.Characters[i].ReviewStatus = ""
		}
		for i := range out.EntityRegistry.Locations {
			out.EntityRegistry.Locations[i].ReviewStatus = ""
		}
		for i := range out.EntityRegistry.Props {
			out.EntityRegistry.Props[i].ReviewStatus = ""
		}
	}
	for _, art := range out.SceneArtifacts {
		if art == nil {
			continue
		}
		art.ReviewStatus = ""
		if art.Breakdown != nil {
			art.Breakdown.ReviewStatus = ""
		}
		if art.Analysis != nil {
			art.Analysis.ReviewStatus = ""
		}
	}
	for i := range out.ShotList {
		out.ShotList[i].ReviewStatus = ""
	}
	for i := range out.VisualDesigns {
		out.VisualDesigns[i].ReviewStatus = ""
	}
	return out
}

func hashReviewContent(body any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(digest[:]), nil
}

func artifactBodyForReview(pipe *ScriptPipeline, kind string) (any, error) {
	pipe = stableReviewContent(pipe)
	switch kind {
	case "episode_story":
		return map[string]any{"story": pipe.StoryMap, "global_beats": pipe.GlobalBeats, "registry": pipe.EntityRegistry, "scenes": pipe.SceneArtifacts, "spaces": pipe.SceneSpaces, "continuity": pipe.Continuity}, nil
	case "production_blueprint":
		return map[string]any{"story": pipe.StoryMap, "global_beats": pipe.GlobalBeats, "registry": pipe.EntityRegistry, "scenes": pipe.SceneArtifacts, "spaces": pipe.SceneSpaces, "continuity": pipe.Continuity, "shots": pipe.ShotList, "visual_designs": pipe.VisualDesigns}, nil
	default:
		return nil, fmt.Errorf("unsupported review artifact kind %q", kind)
	}
}
