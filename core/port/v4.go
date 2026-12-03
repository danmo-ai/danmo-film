package port

import "fmt"

// V4SchemaVersion marks authoritative project/series state documents. Legacy
// documents (version 1/2 or missing) are hard-cutover: readable as incompatible
// summaries only, never usable as v4 production inputs.
const V4SchemaVersion = 3

// ErrIncompatibleLegacy is the hard-cutover error for pre-v4 records.
var ErrIncompatibleLegacy = fmt.Errorf("该记录为旧版数据，与 v4 不兼容：请新建剧集/项目；已有 fas_* 资产与供应商设置仍可复用")

// IncompatibleError identifies which legacy record was rejected.
type IncompatibleError struct {
	ResourceKind string
	ResourceID   string
}

func (e *IncompatibleError) Error() string {
	return fmt.Sprintf("%s %s: %s", e.ResourceKind, e.ResourceID, ErrIncompatibleLegacy.Error())
}

func (e *IncompatibleError) Unwrap() error { return ErrIncompatibleLegacy }

func NewIncompatibleError(kind, id string) *IncompatibleError {
	return &IncompatibleError{ResourceKind: kind, ResourceID: id}
}

// IsV4State reports whether a state document carries the v4 schema marker.
func IsV4State(state map[string]any) bool {
	if state == nil {
		return false
	}
	switch v := state["version"].(type) {
	case int:
		return v == V4SchemaVersion
	case int64:
		return v == V4SchemaVersion
	case float64:
		return v == V4SchemaVersion
	default:
		return false
	}
}

// V4Aggregate is one independently versioned v4 domain aggregate persisted as
// an index row in SQLite. Content bodies live exclusively in artifacts/v4
// files; State holds only workflow pointers, revisions and query fields.
type V4Aggregate struct {
	Kind          string         `json:"kind"`
	ID            string         `json:"id"`
	SeriesID      string         `json:"series_id,omitempty"`
	EpisodeID     string         `json:"episode_id,omitempty"`
	Status        string         `json:"status"`
	Revision      int            `json:"revision"`
	ActiveVersion string         `json:"active_version,omitempty"`
	ActiveHash    string         `json:"active_hash,omitempty"`
	State         map[string]any `json:"state"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
}

// V4 aggregate kinds. Each kind is one row family with its own state machine.
const (
	AggNovelSource        = "novel_source"
	AggSourceBible        = "source_bible"
	AggAdaptationPlan     = "adaptation_plan"
	AggEpisodeOutline     = "episode_outline"
	AggScriptCandidate    = "script_candidate"
	AggScriptSelection    = "script_selection"
	AggLockedScript       = "locked_script"
	AggProductionPipeline = "production_pipeline"
	AggStoryArtifact      = "story_artifact"
	AggSceneArtifact      = "scene_artifact"
	AggShotArtifact       = "shot_artifact"
	AggShotGroup          = "shot_group"
	AggEntityRegistry     = "entity_registry"
	AggAssetBinding       = "asset_binding"
	AggMediaTake          = "media_take"
	AggEpisodeTimeline    = "episode_timeline"
	AggRenderManifest     = "render_manifest"
	AggFinalReview        = "final_review"
)

// V4AggregateKinds enumerates every registered aggregate kind.
var V4AggregateKinds = []string{
	AggNovelSource, AggSourceBible, AggAdaptationPlan, AggEpisodeOutline,
	AggScriptCandidate, AggScriptSelection, AggLockedScript,
	AggProductionPipeline, AggStoryArtifact, AggSceneArtifact,
	AggShotArtifact, AggShotGroup, AggEntityRegistry, AggAssetBinding,
	AggMediaTake, AggEpisodeTimeline, AggRenderManifest, AggFinalReview,
}

// Shared candidate lifecycle (plan §二). Other kinds use their own subsets via
// V4Statuses; unknown statuses are rejected at the store boundary.
var v4CommonStatuses = []string{"draft", "active", "superseded", "rejected", "stale"}

var v4Statuses = map[string][]string{
	AggNovelSource:        {"imported", "chaptered", "extracted", "superseded"},
	AggSourceBible:        {"draft", "reviewed", "approved", "needs_revision", "superseded"},
	AggAdaptationPlan:     {"draft", "reviewed", "approved", "needs_revision", "superseded"},
	AggEpisodeOutline:     {"draft", "reviewed", "approved", "needs_revision", "superseded"},
	AggScriptCandidate:    {"draft", "reviewed", "candidate", "selected", "locked", "in_production", "completed", "rejected", "superseded", "needs_revision", "stale"},
	AggScriptSelection:    {"draft", "confirmed", "superseded"},
	AggLockedScript:       {"locked", "in_production", "completed", "superseded", "stale"},
	AggProductionPipeline: {"created", "story_running", "awaiting_story_lock", "story_locked", "direction_running", "awaiting_direction_lock", "direction_locked", "media_running", "editing", "rendering", "rendered", "awaiting_final_review", "final_approved", "completed", "failed", "stale"},
	AggStoryArtifact:      {"draft", "reviewed", "locked", "needs_revision", "superseded", "stale"},
	AggSceneArtifact:      {"draft", "reviewed", "locked", "needs_revision", "superseded", "stale"},
	AggShotArtifact:       {"draft", "reviewed", "locked", "needs_revision", "superseded", "stale"},
	AggShotGroup:          {"draft", "reviewed", "locked", "generating", "media_ready", "accepted", "needs_revision", "superseded", "stale"},
	AggEntityRegistry:     {"draft", "active", "superseded"},
	AggAssetBinding:       {"draft", "bound", "superseded", "stale"},
	AggMediaTake:          {"probing", "candidate", "accepted", "rejected", "superseded"},
	AggEpisodeTimeline:    {"draft", "compiled", "reviewed", "locked", "rendered", "superseded", "stale"},
	AggRenderManifest:     {"rendering", "rendered", "failed", "superseded", "stale"},
	AggFinalReview:        {"pending", "findings", "approved", "rejected", "superseded"},
}

// V4Statuses returns the allowed status machine for an aggregate kind.
func V4Statuses(kind string) []string {
	if s, ok := v4Statuses[kind]; ok {
		return append([]string{}, s...)
	}
	return append([]string{}, v4CommonStatuses...)
}

// ValidV4Status checks a status against the kind's state machine.
func ValidV4Status(kind, status string) bool {
	for _, s := range V4Statuses(kind) {
		if s == status {
			return true
		}
	}
	return false
}

// KnownV4Kind reports whether kind is a registered aggregate.
func KnownV4Kind(kind string) bool {
	for _, k := range V4AggregateKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// V4 approval kinds — exactly five; no animatic or draft-model gates.
const (
	ApprovalScriptLock      = "script_lock"
	ApprovalStoryLock       = "story_lock"
	ApprovalDirectionLock   = "direction_lock"
	ApprovalMediaAcceptance = "media_acceptance"
	ApprovalFinalApproval   = "final_approval"
	// ApprovalOutlineAcceptance is the 0B human outline acceptance. It is a
	// workflow acceptance on the adaptation plan, not a production gate.
	ApprovalOutlineAcceptance = "outline_acceptance"
)

var v4ApprovalKinds = []string{
	ApprovalScriptLock, ApprovalStoryLock, ApprovalDirectionLock,
	ApprovalMediaAcceptance, ApprovalFinalApproval, ApprovalOutlineAcceptance,
}

func ValidV4ApprovalKind(kind string) bool {
	for _, k := range v4ApprovalKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// V4Approval is one human decision. Approvals never mutate artifact content or
// hashes; they bind an exact version+hash to a decision.
type V4Approval struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	SeriesID      string `json:"series_id,omitempty"`
	EpisodeID     string `json:"episode_id,omitempty"`
	AggregateKind string `json:"aggregate_kind"`
	AggregateID   string `json:"aggregate_id"`
	Version       string `json:"version"`
	Hash          string `json:"hash"`
	Decision      string `json:"decision"` // approved | rejected
	ApprovedBy    string `json:"approved_by"`
	Note          string `json:"note,omitempty"`
	CreatedAt     string `json:"created_at"`
}

// V4LineageEdge is a versioned many-to-many provenance relation:
// NovelEvent ↔ EpisodeAllocation ↔ ScriptScene/Dialogue/Action ↔ StoryBeat ↔
// Shot ↔ ShotGroup ↔ MediaTake ↔ EDLClip.
type V4LineageEdge struct {
	ID        string `json:"id"`
	SeriesID  string `json:"series_id"`
	FromKind  string `json:"from_kind"`
	FromID    string `json:"from_id"`
	FromVer   string `json:"from_version"`
	FromHash  string `json:"from_hash"`
	ToKind    string `json:"to_kind"`
	ToID      string `json:"to_id"`
	ToVer     string `json:"to_version"`
	ToHash    string `json:"to_hash"`
	Relation  string `json:"relation"`
	CreatedAt string `json:"created_at"`
}

// V4ArtifactIndex is the committed manifest row for one immutable artifact
// version. Files are content authority; this row is the queryable index and
// the recovery source for current pointers.
type V4ArtifactIndex struct {
	SeriesID     string `json:"series_id"`
	Kind         string `json:"kind"`
	ArtifactID   string `json:"artifact_id"`
	Version      string `json:"version"`
	Hash         string `json:"hash"`
	RelativePath string `json:"relative_path"`
	CreatedAt    string `json:"created_at"`
}

// V4Store is the v4 index/state authority. It never stores content bodies.
type V4Store interface {
	CreateAggregate(agg V4Aggregate) (*V4Aggregate, error)
	GetAggregate(kind, id string) (*V4Aggregate, error)
	ListAggregates(kind, seriesID, episodeID string, limit int) ([]V4Aggregate, error)
	// UpdateAggregate enforces optimistic revision and the kind state machine.
	UpdateAggregate(kind, id string, expectedRevision int, status string, state map[string]any, activeVersion, activeHash string) (*V4Aggregate, error)
	DeleteAggregate(kind, id string) (bool, error)

	AppendApproval(a V4Approval) (*V4Approval, error)
	ListApprovals(aggregateKind, aggregateID string) ([]V4Approval, error)

	AppendLineage(edges []V4LineageEdge) error
	ListLineageFrom(seriesID, fromKind, fromID, fromVersion string) ([]V4LineageEdge, error)
	ListLineageTo(seriesID, toKind, toID, toVersion string) ([]V4LineageEdge, error)

	IndexArtifact(entry V4ArtifactIndex) error
	SetArtifactCurrent(seriesID, kind, artifactID, version, hash string, expectedPreviousHash string) error
	ArtifactCurrent(seriesID, kind, artifactID string) (*V4ArtifactIndex, error)
	ListArtifactVersions(seriesID, kind, artifactID string) ([]V4ArtifactIndex, error)
	ArtifactReferenced(seriesID, kind, artifactID, version string) (bool, error)
	// RecoverCurrent revalidates committed manifests after restart.
	RecoverCurrent() (int, error)
}
