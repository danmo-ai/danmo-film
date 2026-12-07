package port

// ProductionRecord is one workflow record. It is a plain local JSON file; State
// holds workflow pointers and query fields, never a second content copy.
type ProductionRecord struct {
	Kind      string         `json:"kind"`
	ID        string         `json:"id"`
	SeriesID  string         `json:"series_id,omitempty"`
	EpisodeID string         `json:"episode_id,omitempty"`
	Status    string         `json:"status"`
	State     map[string]any `json:"state"`
	CreatedAt string         `json:"created_at"`
	UpdatedAt string         `json:"updated_at"`
}

// Record kinds. Each kind is one row family with its own state machine.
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

// RecordKinds enumerates every registered aggregate kind.
var RecordKinds = []string{
	AggNovelSource, AggSourceBible, AggAdaptationPlan, AggEpisodeOutline,
	AggScriptCandidate, AggScriptSelection, AggLockedScript,
	AggProductionPipeline, AggStoryArtifact, AggSceneArtifact,
	AggShotArtifact, AggShotGroup, AggEntityRegistry, AggAssetBinding,
	AggMediaTake, AggEpisodeTimeline, AggRenderManifest, AggFinalReview,
}

// Shared candidate lifecycle (plan §二). Other kinds use their own subsets via
// RecordStatuses; unknown statuses are rejected at the store boundary.
var commonRecordStatuses = []string{"draft", "active", "superseded", "rejected", "stale"}

var recordStatuses = map[string][]string{
	AggNovelSource:        {"imported", "chaptered", "extracted", "superseded"},
	AggSourceBible:        {"draft", "reviewed", "approved", "needs_revision", "superseded"},
	AggAdaptationPlan:     {"draft", "reviewed", "approved", "needs_revision", "superseded"},
	AggEpisodeOutline:     {"draft", "reviewed", "approved", "needs_revision", "superseded"},
	AggScriptCandidate:    {"draft", "reviewed", "candidate", "selected", "locked", "in_production", "completed", "rejected", "superseded", "needs_revision", "stale"},
	AggScriptSelection:    {"draft", "confirmed", "superseded"},
	AggLockedScript:       {"locked", "in_production", "completed", "superseded", "stale"},
	AggProductionPipeline: {"created", "story_running", "direction_running", "awaiting_blueprint", "blueprint_approved", "media_running", "editing", "rendering", "rendered", "awaiting_final_review", "final_approved", "completed", "failed", "stale"},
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

// RecordStatuses returns the allowed status machine for an aggregate kind.
func RecordStatuses(kind string) []string {
	if s, ok := recordStatuses[kind]; ok {
		return append([]string{}, s...)
	}
	return append([]string{}, commonRecordStatuses...)
}

// ValidRecordStatus checks a status against the kind's state machine.
func ValidRecordStatus(kind, status string) bool {
	for _, s := range RecordStatuses(kind) {
		if s == status {
			return true
		}
	}
	return false
}

// KnownRecordKind reports whether kind is a registered aggregate.
func KnownRecordKind(kind string) bool {
	for _, k := range RecordKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// Approval kinds — exactly five; no animatic or draft-model gates.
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

var approvalKinds = []string{
	ApprovalScriptLock, ApprovalStoryLock, ApprovalDirectionLock,
	ApprovalMediaAcceptance, ApprovalFinalApproval, ApprovalOutlineAcceptance,
}

func ValidApprovalKind(kind string) bool {
	for _, k := range approvalKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// Approval is one human decision bound to a workflow record.
type Approval struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	SeriesID      string `json:"series_id,omitempty"`
	EpisodeID     string `json:"episode_id,omitempty"`
	AggregateKind string `json:"aggregate_kind"`
	AggregateID   string `json:"aggregate_id"`
	Decision      string `json:"decision"` // approved | rejected
	ApprovedBy    string `json:"approved_by"`
	Note          string `json:"note,omitempty"`
	CreatedAt     string `json:"created_at"`
}

// LineageEdge is a many-to-many provenance relation between local records.
type LineageEdge struct {
	ID        string `json:"id"`
	SeriesID  string `json:"series_id"`
	FromKind  string `json:"from_kind"`
	FromID    string `json:"from_id"`
	ToKind    string `json:"to_kind"`
	ToID      string `json:"to_id"`
	Relation  string `json:"relation"`
	CreatedAt string `json:"created_at"`
}

// ProductionStore owns workflow records, approvals and lineage.
type ProductionStore interface {
	CreateAggregate(agg ProductionRecord) (*ProductionRecord, error)
	GetAggregate(kind, id string) (*ProductionRecord, error)
	ListAggregates(kind, seriesID, episodeID string, limit int) ([]ProductionRecord, error)
	UpdateAggregate(kind, id, status string, state map[string]any) (*ProductionRecord, error)
	DeleteAggregate(kind, id string) (bool, error)

	AppendApproval(a Approval) (*Approval, error)
	ListApprovals(aggregateKind, aggregateID string) ([]Approval, error)

	AppendLineage(edges []LineageEdge) error
	ListLineageFrom(seriesID, fromKind, fromID string) ([]LineageEdge, error)
	ListLineageTo(seriesID, toKind, toID string) ([]LineageEdge, error)
}
