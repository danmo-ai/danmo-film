package scriptparse

import (
	"fmt"
	"strings"
)

// Shot-level continuity model.
//
// Three layers are kept apart on purpose:
//   - story canon (events, dialogue, relationships, knowledge) is owned by the
//     story layer and can never be written by the direction layer;
//   - shot transients (screen side, facing, gaze, hand props, axis) are owned
//     by the direction layer and are structured so adjacent shots can be
//     checked deterministically instead of trusted to prose;
//   - pixel continuity (a real tail frame / tail clip from the previous group)
//     is the exception, used only for seams that genuinely need it.
//
// The model is editorial, not provider syntax: control modes and provider
// request fields are derived from it by the group compiler.

// Seam continuity levels.
const (
	SeamNarrative  = "narrative"   // text/state continuity only; no upstream media dependency
	SeamPixelFrame = "pixel_frame" // previous group's real tail frame becomes this shot's first frame
	SeamPixelVideo = "pixel_video" // previous group's real tail clip is extended
)

// Editorial transition kinds. They describe the cut, never the provider call.
const (
	TransitionHardCut     = "hard_cut"
	TransitionCutOnAction = "cut_on_action"
	TransitionMatchCut    = "match_cut"
	TransitionInsert      = "insert"
	TransitionDissolve    = "dissolve"
	TransitionFade        = "fade"
	TransitionSoundBridge = "sound_bridge"
)

// Group merge policies for a seam. Empty means auto: derived from the kind.
const (
	GroupMergeAuto   = ""
	GroupMergeAllow  = "allow"
	GroupMergeForbid = "forbid"
)

// ShotTransition describes how this shot joins the PREVIOUS shot in narrative
// order. It is nil on the first shot of an episode.
type ShotTransition struct {
	Kind       string `json:"kind,omitempty"`
	Continuity string `json:"continuity,omitempty"`
	// Motivation is required for pixel continuity and for deliberate
	// discontinuity (axis crossing, jump cut, state jump). It answers "why is
	// this cut here", and it is what a reviewer vetoes.
	Motivation string `json:"motivation,omitempty"`
	// GroupMerge overrides the default merge policy derived from Kind.
	GroupMerge string `json:"group_merge,omitempty"`
	// Handoff is the human-readable hand-off contract: what the previous shot
	// leaves behind and this shot must pick up (blocking, props, light, sound).
	Handoff string `json:"handoff,omitempty"`
}

// IsPixel reports whether the seam needs real upstream media.
func (t *ShotTransition) IsPixel() bool {
	if t == nil {
		return false
	}
	return t.Continuity == SeamPixelFrame || t.Continuity == SeamPixelVideo
}

// IsCriticalCut reports a shot whose cut point or framing IS the narrative:
// match cuts, inserts, dissolves, fades and pixel-continuity seams. Such shots
// are always their own generation group, with a barrier on BOTH sides, so they
// stay individually reviewable and re-runnable.
func (t *ShotTransition) IsCriticalCut() bool {
	if t == nil {
		return false
	}
	if t.IsPixel() {
		return true
	}
	switch t.Kind {
	case TransitionMatchCut, TransitionInsert, TransitionDissolve, TransitionFade:
		return true
	default:
		return false
	}
}

// MayMerge reports whether the shot may share one generated group with its
// predecessor. Cuts whose timing or framing IS the narrative never merge.
func (t *ShotTransition) MayMerge() bool {
	if t == nil {
		return true
	}
	if t.IsPixel() {
		return false
	}
	switch t.GroupMerge {
	case GroupMergeAllow:
		return true
	case GroupMergeForbid:
		return false
	}
	switch t.Kind {
	case TransitionMatchCut, TransitionInsert, TransitionDissolve, TransitionFade:
		return false
	default:
		return true
	}
}

// ShotBlocking is the structured, checkable transient state of one shot.
// Entry values describe the first frame; Exit values describe the last frame
// and default to the entry values when the subject does not change.
type ShotBlocking struct {
	Subjects []SubjectBlocking `json:"subjects,omitempty"`
	// AxisID names the scene's relationship axis; AxisSide is the camera side
	// for this shot. Two adjacent shots on opposite sides cross the axis.
	AxisID   string `json:"axis_id,omitempty"`
	AxisSide string `json:"axis_side,omitempty"` // A|B|on_axis
	// AxisDescription defines the axis and camera side in physical space. Raw
	// A/B labels are internal continuity tokens, never sufficient model input.
	AxisDescription string `json:"axis_description,omitempty"`
	// Anchors are the location look's spatial anchors actually used in frame.
	Anchors []string `json:"anchors,omitempty"`
	// Enters lists characters who arrive on screen in this shot; Exits lists
	// those who leave it and must not silently reappear in the next one.
	Enters []string `json:"enters,omitempty"`
	Exits  []string `json:"exits,omitempty"`
}

// SubjectBlocking is one on-screen character's transient arrangement.
type SubjectBlocking struct {
	CharacterID string   `json:"character_id"`
	ScreenSide  string   `json:"screen_side,omitempty"` // left|center|right
	Depth       string   `json:"depth,omitempty"`       // fg|mg|bg
	Facing      string   `json:"facing,omitempty"`      // toward|away|camera_left|camera_right|profile
	GazeRef     string   `json:"gaze_ref,omitempty"`    // character/prop/anchor id or offscreen
	HandProps   []string `json:"hand_props,omitempty"`  // prop_id:left|right|both
	// Exit values are optional; empty means "unchanged from entry".
	ExitScreenSide string   `json:"exit_screen_side,omitempty"`
	ExitFacing     string   `json:"exit_facing,omitempty"`
	ExitHandProps  []string `json:"exit_hand_props,omitempty"`
}

// ExitSide is the subject's screen side at the cut point.
func (s SubjectBlocking) ExitSide() string { return firstNonEmpty(s.ExitScreenSide, s.ScreenSide) }

// ExitFace is the subject's facing at the cut point.
func (s SubjectBlocking) ExitFace() string { return firstNonEmpty(s.ExitFacing, s.Facing) }

// ExitProps is the subject's hand-prop set at the cut point.
func (s SubjectBlocking) ExitProps() []string {
	if len(s.ExitHandProps) > 0 {
		return s.ExitHandProps
	}
	return s.HandProps
}

// ShotProposal is one declared direction-layer expansion. Level A expansions
// are pure production craft and need no approval; level B expansions add
// visible detail the script does not state and must be reviewable. Story canon
// is never a proposal: it is rejected by the story-invariant check.
type ShotProposal struct {
	FieldPath string `json:"field_path"`
	Value     string `json:"value,omitempty"`
	Level     string `json:"level"` // A|B
	Reason    string `json:"reason,omitempty"`
}

var shotTransitionKinds = map[string]string{
	"":              TransitionHardCut,
	"hard_cut":      TransitionHardCut,
	"cut":           TransitionHardCut,
	"straight_cut":  TransitionHardCut,
	"jump_cut":      TransitionHardCut,
	"reaction_cut":  TransitionHardCut,
	"shot_reverse":  TransitionHardCut,
	"cut_on_action": TransitionCutOnAction,
	"action_cut":    TransitionCutOnAction,
	"oner_split":    TransitionCutOnAction,
	"continuous":    TransitionCutOnAction,
	"match_cut":     TransitionMatchCut,
	"insert":        TransitionInsert,
	"cutaway":       TransitionInsert,
	"dissolve":      TransitionDissolve,
	"fade":          TransitionFade,
	"fade_out":      TransitionFade,
	"sound_bridge":  TransitionSoundBridge,
	"audio_bridge":  TransitionSoundBridge,
	"硬切":            TransitionHardCut,
	"动作接续":          TransitionCutOnAction,
	"匹配剪辑":          TransitionMatchCut,
	"插入":            TransitionInsert,
	"叠化":            TransitionDissolve,
	"淡入淡出":          TransitionFade,
	"声音桥":           TransitionSoundBridge,
}

var seamContinuities = map[string]string{
	"":            SeamNarrative,
	"narrative":   SeamNarrative,
	"text":        SeamNarrative,
	"state":       SeamNarrative,
	"pixel_frame": SeamPixelFrame,
	"tail_frame":  SeamPixelFrame,
	"frame":       SeamPixelFrame,
	"pixel_video": SeamPixelVideo,
	"tail_video":  SeamPixelVideo,
	"extend":      SeamPixelVideo,
	"video":       SeamPixelVideo,
}

func normalizeToken(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// NormalizeShotTransition validates and canonicalizes one declared seam.
func NormalizeShotTransition(raw *ShotTransition) (*ShotTransition, error) {
	if raw == nil {
		return nil, nil
	}
	out := *raw
	kind, ok := shotTransitionKinds[normalizeToken(out.Kind)]
	if !ok {
		return nil, fmt.Errorf("unsupported transition kind %q", out.Kind)
	}
	out.Kind = kind
	continuity, ok := seamContinuities[normalizeToken(out.Continuity)]
	if !ok {
		return nil, fmt.Errorf("unsupported transition continuity %q; expected narrative, pixel_frame or pixel_video", out.Continuity)
	}
	out.Continuity = continuity
	switch normalizeToken(out.GroupMerge) {
	case GroupMergeAuto, "auto", "default", "自动", "默认":
		// The contract documents "auto" as the default; accepting only the empty
		// string would reject exactly what the prompt asks the model to write.
		out.GroupMerge = GroupMergeAuto
	case "allow", "merge", "yes":
		out.GroupMerge = GroupMergeAllow
	case "forbid", "split", "no":
		out.GroupMerge = GroupMergeForbid
	default:
		return nil, fmt.Errorf("unsupported group_merge %q; expected allow or forbid", out.GroupMerge)
	}
	if out.IsPixel() {
		switch out.Kind {
		case TransitionCutOnAction, TransitionMatchCut, TransitionHardCut:
		default:
			return nil, fmt.Errorf("pixel continuity requires a continuous-action or match cut, got %s", out.Kind)
		}
		if strings.TrimSpace(out.Motivation) == "" {
			return nil, fmt.Errorf("pixel continuity requires a motivation: why must this cut share real frames")
		}
	}
	return &out, nil
}

// applyShotSeam reconciles the narrative seam with the group control mode.
// Pixel continuity is the only source of continue_tail/extend_tail groups, so
// the two fields can never disagree.
func applyShotSeam(sh *ShotListItem, hasPrevious bool) error {
	if sh == nil {
		return nil
	}
	transition, err := NormalizeShotTransition(sh.TransitionIn)
	if err != nil {
		return err
	}
	if transition == nil {
		// Older or terser direction output may only set control_mode. Derive a
		// canonical seam so the continuity model stays the single source of
		// truth; the missing motivation is reported by the seam lint rather
		// than invented here.
		switch sh.ControlMode {
		case ControlModeContinueTail:
			transition = &ShotTransition{Kind: TransitionCutOnAction, Continuity: SeamPixelFrame}
		case ControlModeExtendTail:
			transition = &ShotTransition{Kind: TransitionCutOnAction, Continuity: SeamPixelVideo}
		}
	}
	sh.TransitionIn = transition
	if transition == nil || !transition.IsPixel() {
		if sh.ControlMode == ControlModeContinueTail || sh.ControlMode == ControlModeExtendTail {
			return fmt.Errorf("control_mode %s requires transition_in.continuity pixel_frame/pixel_video", sh.ControlMode)
		}
		return nil
	}
	if !hasPrevious {
		return fmt.Errorf("the first shot of an episode cannot continue a previous tail")
	}
	if sh.ControlMode == ControlModeKeyframe {
		return fmt.Errorf("a pixel-continuity shot cannot also be keyframe-controlled")
	}
	if transition.Continuity == SeamPixelFrame {
		sh.ControlMode = ControlModeContinueTail
	} else {
		sh.ControlMode = ControlModeExtendTail
	}
	return nil
}

var screenSides = map[string]string{
	"": "", "left": "left", "center": "center", "centre": "center", "right": "right",
	"screen_left": "left", "screen_right": "right", "左": "left", "中": "center", "右": "right",
	"画面左": "left", "画面中": "center", "画面右": "right",
}

var facingDirections = map[string]string{
	"": "", "toward": "toward", "away": "away", "profile": "profile",
	"camera_left": "camera_left", "camera_right": "camera_right",
	"toward_camera": "toward", "away_from_camera": "away",
	"朝镜头": "toward", "背对": "away", "侧面": "profile", "朝左": "camera_left", "朝右": "camera_right",
}

var depthLayers = map[string]string{
	"": "", "fg": "fg", "mg": "mg", "bg": "bg",
	"foreground": "fg", "midground": "mg", "background": "bg",
	"前景": "fg", "中景层": "mg", "后景": "bg",
}

var axisSides = map[string]string{
	"": "", "a": "A", "b": "B", "on_axis": "on_axis", "onaxis": "on_axis", "on-axis": "on_axis",
	"轴上": "on_axis",
}

// normalizeShotBlocking canonicalizes the structured transients. Unknown enum
// values are rejected so the model repairs them instead of silently weakening
// every downstream seam check.
func normalizeShotBlocking(pipe *ScriptPipeline, sh *ShotListItem) error {
	if sh == nil || sh.Blocking == nil {
		return nil
	}
	b := *sh.Blocking
	b.AxisDescription = strings.TrimSpace(b.AxisDescription)
	side, ok := axisSides[normalizeToken(b.AxisSide)]
	if !ok {
		return fmt.Errorf("unsupported blocking.axis_side %q; expected A, B or on_axis", b.AxisSide)
	}
	b.AxisSide = side
	subjects := make([]SubjectBlocking, 0, len(b.Subjects))
	seen := map[string]bool{}
	for _, s := range b.Subjects {
		if strings.TrimSpace(s.CharacterID) == "" {
			return fmt.Errorf("blocking subject requires character_id")
		}
		if !shotHasCast(*sh, s.CharacterID) {
			return fmt.Errorf("blocking subject %s is not bound in cast_bindings", s.CharacterID)
		}
		if seen[s.CharacterID] {
			return fmt.Errorf("blocking subject %s is declared twice", s.CharacterID)
		}
		seen[s.CharacterID] = true
		var err error
		if s.ScreenSide, err = canonicalEnum(screenSides, s.ScreenSide, "screen_side"); err != nil {
			return err
		}
		if s.ExitScreenSide, err = canonicalEnum(screenSides, s.ExitScreenSide, "exit_screen_side"); err != nil {
			return err
		}
		if s.Facing, err = canonicalEnum(facingDirections, s.Facing, "facing"); err != nil {
			return err
		}
		if s.ExitFacing, err = canonicalEnum(facingDirections, s.ExitFacing, "exit_facing"); err != nil {
			return err
		}
		if s.Depth, err = canonicalEnum(depthLayers, s.Depth, "depth"); err != nil {
			return err
		}
		subjects = append(subjects, s)
	}
	b.Subjects = subjects
	sh.Blocking = &b
	return nil
}

func canonicalEnum(table map[string]string, raw, field string) (string, error) {
	value, ok := table[normalizeToken(raw)]
	if !ok {
		return "", fmt.Errorf("unsupported %s %q", field, raw)
	}
	return value, nil
}

// maxShotProposals bounds direction-layer expansion so a shot cannot grow an
// unbounded tail of invented detail.
const maxShotProposals = 8

func normalizeShotProposals(sh *ShotListItem) error {
	if sh == nil || len(sh.Proposals) == 0 {
		return nil
	}
	if len(sh.Proposals) > maxShotProposals {
		return fmt.Errorf("%d proposals exceed the per-shot expansion budget %d", len(sh.Proposals), maxShotProposals)
	}
	out := make([]ShotProposal, 0, len(sh.Proposals))
	for _, p := range sh.Proposals {
		p.FieldPath = strings.TrimSpace(p.FieldPath)
		if p.FieldPath == "" {
			return fmt.Errorf("proposal requires field_path")
		}
		p.Level = strings.ToUpper(strings.TrimSpace(p.Level))
		if p.Level == "" {
			p.Level = "A"
		}
		if p.Level != "A" && p.Level != "B" {
			return fmt.Errorf("proposal %s level must be A or B; story canon (C) cannot be expanded by the direction layer", p.FieldPath)
		}
		if p.Level == "B" && strings.TrimSpace(p.Reason) == "" {
			return fmt.Errorf("proposal %s adds unstated visible detail and needs a reason", p.FieldPath)
		}
		out = append(out, p)
	}
	sh.Proposals = out
	return nil
}
