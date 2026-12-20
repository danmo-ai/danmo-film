package scriptparse

// Shared, metric scene geometry. Text prompts are projections of these facts;
// they are never the source of camera side, screen direction or spatial state.

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

var spatialAnchorTokenRE = regexp.MustCompile(`anchor:([A-Za-z0-9_\-]+)`)

type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

func (v Vec3) Add(o Vec3) Vec3      { return Vec3{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }
func (v Vec3) Sub(o Vec3) Vec3      { return Vec3{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }
func (v Vec3) Scale(k float64) Vec3 { return Vec3{v.X * k, v.Y * k, v.Z * k} }
func (v Vec3) Dot(o Vec3) float64   { return v.X*o.X + v.Y*o.Y + v.Z*o.Z }
func (v Vec3) Cross(o Vec3) Vec3 {
	return Vec3{X: v.Y*o.Z - v.Z*o.Y, Y: v.Z*o.X - v.X*o.Z, Z: v.X*o.Y - v.Y*o.X}
}
func (v Vec3) Length() float64 { return math.Sqrt(v.Dot(v)) }
func (v Vec3) Normalize() Vec3 {
	if v.Length() < 1e-9 {
		return Vec3{}
	}
	return v.Scale(1 / v.Length())
}
func crossZ(a, b Vec3) float64 { return a.X*b.Y - a.Y*b.X }

type SpaceEntity struct {
	EntityID string `json:"entity_id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // wall|door|window|furniture|vehicle|prop_proxy|camera_station
	// Shape is the blockout primitive. box is solid; room_shell builds a floor
	// and four thin walls so a camera and characters can be inside it; plane is
	// a single flat surface. Empty infers from kind/dimensions.
	Shape      string  `json:"shape,omitempty"`
	Position   Vec3    `json:"position"`
	Dimensions Vec3    `json:"dimensions"`
	YawDeg     float64 `json:"yaw_deg,omitempty"`
	ParentID   string  `json:"parent_id,omitempty"` // local frames for vehicles and other moving sets
	Walkable   bool    `json:"walkable,omitempty"`
}

// NormalizedShape returns the explicit shape or a safe inference. A solid wall
// must never swallow the room it is supposed to enclose.
func (e SpaceEntity) NormalizedShape() string {
	switch strings.ToLower(strings.TrimSpace(e.Shape)) {
	case "box", "room_shell", "plane", "cylinder":
		return strings.ToLower(strings.TrimSpace(e.Shape))
	}
	if strings.EqualFold(e.Kind, "wall") || strings.EqualFold(e.Kind, "room") {
		return "room_shell"
	}
	if e.Dimensions.Z < 0.02 {
		return "plane"
	}
	return "box"
}

type SpaceAnchor struct {
	AnchorID    string `json:"anchor_id"`
	EntityID    string `json:"entity_id,omitempty"`
	Name        string `json:"name"`
	Position    Vec3   `json:"position,omitempty"`
	LocalOffset Vec3   `json:"local_offset,omitempty"`
}

type SceneSpace struct {
	SpaceID    string        `json:"space_id"`
	LocationID string        `json:"location_id"`
	Name       string        `json:"name"`
	Units      string        `json:"units"`   // m only
	UpAxis     string        `json:"up_axis"` // z only
	Entities   []SpaceEntity `json:"entities,omitempty"`
	Anchors    []SpaceAnchor `json:"anchors"`
}

type CharacterMarkIntent struct {
	CharacterID string   `json:"character_id"`
	AnchorID    string   `json:"anchor_id"`
	GazeRef     string   `json:"gaze_ref,omitempty"` // anchor id or character:<id>
	HandProps   []string `json:"hand_props,omitempty"`
}

// ShotSpatialIntent is the director's selectable intent. It contains no free
// camera-side prose: all positions and directions come from the shared space.
type ShotSpatialIntent struct {
	SpaceID            string                `json:"space_id"`
	CameraStationID    string                `json:"camera_station_id"`
	CameraTargetID     string                `json:"camera_target_id"`
	CameraEndStationID string                `json:"camera_end_station_id,omitempty"`
	LensMM             float64               `json:"lens_mm,omitempty"`
	AspectRatio        float64               `json:"aspect_ratio,omitempty"` // width / height, defaults to 16:9
	AxisFromRef        string                `json:"axis_from_ref,omitempty"`
	AxisToRef          string                `json:"axis_to_ref,omitempty"`
	EntryMarks         []CharacterMarkIntent `json:"entry_marks,omitempty"`
	ExitMarks          []CharacterMarkIntent `json:"exit_marks,omitempty"`
	Enters             []string              `json:"enters,omitempty"`
	Exits              []string              `json:"exits,omitempty"`
}

type CameraPose struct {
	Position      Vec3    `json:"position"`
	Target        Vec3    `json:"target"`
	LensMM        float64 `json:"lens_mm"`
	SensorWidthMM float64 `json:"sensor_width_mm"`
}

type CameraSetup struct {
	CameraID           string     `json:"camera_id"`
	SpaceID            string     `json:"space_id"`
	StationAnchorID    string     `json:"station_anchor_id"`
	TargetAnchorID     string     `json:"target_anchor_id"`
	StationName        string     `json:"station_name,omitempty"`
	TargetName         string     `json:"target_name,omitempty"`
	EndStationAnchorID string     `json:"end_station_anchor_id,omitempty"`
	Start              CameraPose `json:"start"`
	End                CameraPose `json:"end"`
	Movement           string     `json:"movement"`
	FrameAspect        float64    `json:"frame_aspect"`
	AutoFramed         bool       `json:"auto_framed,omitempty"` // target corrected to keep cast head visible
}

type AxisDefinition struct {
	AxisID         string  `json:"axis_id"`
	FromRef        string  `json:"from_ref"`
	ToRef          string  `json:"to_ref"`
	FromName       string  `json:"from_name,omitempty"`
	ToName         string  `json:"to_name,omitempty"`
	Side           string  `json:"side"` // A|B|on_axis
	SignedDistance float64 `json:"signed_distance"`
	Source         string  `json:"source,omitempty"`
}

type CharacterSpatialState struct {
	CharacterID string   `json:"character_id"`
	AnchorID    string   `json:"anchor_id"`
	Position    Vec3     `json:"position"`
	GazeRef     string   `json:"gaze_ref,omitempty"`
	GazeName    string   `json:"gaze_name,omitempty"`
	GazePoint   Vec3     `json:"gaze_point,omitempty"`
	HandProps   []string `json:"hand_props,omitempty"`
}

type ShotSpatialPlan struct {
	SpaceID string                  `json:"space_id"`
	Camera  CameraSetup             `json:"camera"`
	Axis    *AxisDefinition         `json:"axis,omitempty"`
	Entry   []CharacterSpatialState `json:"entry,omitempty"`
	Exit    []CharacterSpatialState `json:"exit,omitempty"`
}

func spaceByID(pipe *ScriptPipeline, id string) *SceneSpace {
	if pipe == nil {
		return nil
	}
	for i := range pipe.SceneSpaces {
		if pipe.SceneSpaces[i].SpaceID == id {
			return &pipe.SceneSpaces[i]
		}
	}
	return nil
}

func spaceForShot(pipe *ScriptPipeline, sh ShotListItem) *SceneSpace {
	if sh.SpatialIntent != nil && strings.TrimSpace(sh.SpatialIntent.SpaceID) != "" {
		return spaceByID(pipe, sh.SpatialIntent.SpaceID)
	}
	for i := range pipe.SceneSpaces {
		if pipe.SceneSpaces[i].LocationID == sh.LocationID {
			return &pipe.SceneSpaces[i]
		}
	}
	return nil
}

func anchorByID(space *SceneSpace, id string) *SpaceAnchor {
	if space == nil {
		return nil
	}
	id = normalizeSpatialRefID(id)
	for i := range space.Anchors {
		if space.Anchors[i].AnchorID == id {
			return &space.Anchors[i]
		}
	}
	var byName *SpaceAnchor
	for i := range space.Anchors {
		if space.Anchors[i].Name == id {
			if byName != nil {
				return nil
			} // ambiguous names are not resolved
			byName = &space.Anchors[i]
		}
	}
	return byName
}

func rotateZ(v Vec3, degrees float64) Vec3 {
	a := degrees * math.Pi / 180
	return Vec3{X: v.X*math.Cos(a) - v.Y*math.Sin(a), Y: v.X*math.Sin(a) + v.Y*math.Cos(a), Z: v.Z}
}

func anchorPosition(space *SceneSpace, anchor SpaceAnchor) Vec3 {
	if anchor.EntityID == "" {
		return anchor.Position
	}
	position, yaw, ok := entityWorldTransform(space, anchor.EntityID, map[string]bool{})
	if !ok {
		return anchor.Position
	}
	return position.Add(rotateZ(anchor.LocalOffset, yaw))
}

func entityWorldTransform(space *SceneSpace, id string, visiting map[string]bool) (Vec3, float64, bool) {
	if visiting[id] {
		return Vec3{}, 0, false
	}
	for _, entity := range space.Entities {
		if entity.EntityID != id {
			continue
		}
		if entity.ParentID == "" {
			return entity.Position, entity.YawDeg, true
		}
		visiting[id] = true
		parentPos, parentYaw, ok := entityWorldTransform(space, entity.ParentID, visiting)
		delete(visiting, id)
		if !ok {
			return Vec3{}, 0, false
		}
		return parentPos.Add(rotateZ(entity.Position, parentYaw)), entity.YawDeg + parentYaw, true
	}
	return Vec3{}, 0, false
}

func markByCharacter(marks []CharacterSpatialState, id string) *CharacterSpatialState {
	for i := range marks {
		if marks[i].CharacterID == id {
			return &marks[i]
		}
	}
	return nil
}

func normalizeSpatialRefID(ref string) string {
	ref = strings.TrimSpace(ref)
	for _, prefix := range []string{"anchor:", "anchor_id:", "character:", "char:"} {
		if strings.HasPrefix(ref, prefix) {
			if strings.HasPrefix(prefix, "character") || prefix == "char:" {
				return ref
			}
			return strings.TrimSpace(strings.TrimPrefix(ref, prefix))
		}
	}
	return ref
}

func resolveSpatialRef(pipe *ScriptPipeline, space *SceneSpace, marks []CharacterSpatialState, ref string) (Vec3, string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Vec3{}, "", fmt.Errorf("empty spatial reference")
	}
	characterID := ""
	if strings.HasPrefix(ref, "character:") || strings.HasPrefix(ref, "char:") {
		characterID = strings.TrimPrefix(strings.TrimPrefix(ref, "character:"), "char:")
	} else if characterByID(pipe, ref) != nil {
		characterID = ref
	} else if character := characterByName(pipe, ref); character != nil {
		characterID = character.CharacterID
	}
	if characterID != "" {
		if mark := markByCharacter(marks, characterID); mark != nil {
			return mark.Position, characterName(pipe, characterID), nil
		}
		// Axis endpoints may name an off-screen scene character. Use their fixed
		// SceneSpace mark for the relationship line without adding them to cast.
		if anchor := characterMarkAnchor(space, characterID, characterName(pipe, characterID)); anchor != nil {
			return anchorPosition(space, *anchor), characterName(pipe, characterID), nil
		}
		return Vec3{}, "", fmt.Errorf("character %s has no scene-space mark for this relationship axis", characterID)
	}
	if anchor := anchorByID(space, ref); anchor != nil {
		return anchorPosition(space, *anchor), anchor.Name, nil
	}
	if point, name, ok := entityPointByRef(space, normalizeSpatialRefID(ref)); ok {
		return point, name, nil
	}
	return Vec3{}, "", fmt.Errorf("unknown spatial anchor/entity %q", ref)
}

// spatialRefDisplayText replaces internal SceneSpace ids in free prose with the
// names a director should read. It never invents a position; unknown tokens are
// left untouched.
func spatialRefDisplayText(space *SceneSpace, text string) string {
	if space == nil || strings.TrimSpace(text) == "" {
		return text
	}
	text = spatialAnchorTokenRE.ReplaceAllStringFunc(text, func(token string) string {
		ref := strings.TrimPrefix(token, "anchor:")
		if anchor := anchorByID(space, ref); anchor != nil {
			return anchor.Name
		}
		if _, name, ok := entityPointByRef(space, ref); ok {
			return name
		}
		return token
	})
	entities := append([]SpaceEntity(nil), space.Entities...)
	sort.Slice(entities, func(i, j int) bool { return len(entities[i].EntityID) > len(entities[j].EntityID) })
	for _, entity := range entities {
		text = strings.ReplaceAll(text, entity.EntityID, entity.Name)
	}
	anchors := append([]SpaceAnchor(nil), space.Anchors...)
	sort.Slice(anchors, func(i, j int) bool { return len(anchors[i].AnchorID) > len(anchors[j].AnchorID) })
	for _, anchor := range anchors {
		text = strings.ReplaceAll(text, anchor.AnchorID, anchor.Name)
	}
	return strings.TrimSpace(text)
}

func entityPointByRef(space *SceneSpace, ref string) (Vec3, string, bool) {
	lower := strings.ToLower(ref)
	var match *SpaceEntity
	for i := range space.Entities {
		entity := &space.Entities[i]
		if strings.EqualFold(entity.EntityID, ref) || strings.EqualFold(entity.Name, ref) {
			return entity.Position, entity.Name, true
		}
		if lower != "" && (strings.Contains(strings.ToLower(entity.EntityID), lower) || strings.Contains(strings.ToLower(entity.Name), lower)) {
			if match != nil && match.EntityID != entity.EntityID {
				return Vec3{}, "", false
			}
			match = entity
		}
	}
	if match == nil {
		return Vec3{}, "", false
	}
	return match.Position, match.Name, true
}

func compileMarks(pipe *ScriptPipeline, space *SceneSpace, intents []CharacterMarkIntent) ([]CharacterSpatialState, error) {
	out := make([]CharacterSpatialState, 0, len(intents))
	seen := map[string]bool{}
	for _, in := range intents {
		if !shotHasCast(ShotListItem{CastBindings: castBindingsFromMarks(intents)}, in.CharacterID) && characterByID(pipe, in.CharacterID) == nil {
			return nil, fmt.Errorf("unknown spatial character %q", in.CharacterID)
		}
		if seen[in.CharacterID] {
			return nil, fmt.Errorf("character %s has duplicate spatial marks", in.CharacterID)
		}
		seen[in.CharacterID] = true
		in.AnchorID = normalizeSpatialRefID(in.AnchorID)
		anchor := anchorByID(space, in.AnchorID)
		if anchor == nil {
			return nil, fmt.Errorf("character %s references unknown anchor %q", in.CharacterID, in.AnchorID)
		}
		out = append(out, CharacterSpatialState{CharacterID: in.CharacterID, AnchorID: in.AnchorID, Position: anchorPosition(space, *anchor), GazeRef: strings.TrimSpace(in.GazeRef), HandProps: dedupeStrings(in.HandProps)})
	}
	for i := range out {
		if out[i].GazeRef == "" {
			continue
		}
		point, name, err := resolveSpatialRef(pipe, space, out, out[i].GazeRef)
		if err != nil {
			return nil, fmt.Errorf("character %s gaze: %w", out[i].CharacterID, err)
		}
		out[i].GazePoint, out[i].GazeName = point, name
	}
	return out, nil
}

func castBindingsFromMarks(marks []CharacterMarkIntent) []ShotCastBinding {
	out := make([]ShotCastBinding, 0, len(marks))
	for _, mark := range marks {
		out = append(out, ShotCastBinding{CharacterID: mark.CharacterID})
	}
	return out
}

func cameraMovement(start, end CameraPose) string {
	delta := end.Position.Sub(start.Position)
	if delta.Length() < 0.01 && end.Target.Sub(start.Target).Length() < 0.01 && math.Abs(end.LensMM-start.LensMM) < 0.01 {
		return "static"
	}
	startDistance := start.Target.Sub(start.Position).Length()
	endDistance := end.Target.Sub(end.Position).Length()
	if endDistance < startDistance-0.05 {
		return "dolly_in"
	}
	if endDistance > startDistance+0.05 {
		return "dolly_out"
	}
	if math.Abs(delta.Z) > 0.05 && math.Abs(delta.X)+math.Abs(delta.Y) < 0.05 {
		return "pedestal"
	}
	return "linear_camera_path"
}

// CompileShotSpatial converts selectable director intent into actual geometry,
// then derives the legacy-looking blocking view used by seam checks and prompts.
func CompileShotSpatial(pipe *ScriptPipeline, sh *ShotListItem) error {
	if sh == nil || sh.SpatialIntent == nil {
		return nil
	}
	intent := sh.SpatialIntent
	space := spaceForShot(pipe, *sh)
	if space == nil {
		return fmt.Errorf("shot %s has no SceneSpace for location %s", sh.ShotID, sh.LocationID)
	}
	if err := ValidateSceneSpace(*space); err != nil {
		return fmt.Errorf("shot %s space: %w", sh.ShotID, err)
	}
	station := anchorByID(space, intent.CameraStationID)
	target := anchorByID(space, intent.CameraTargetID)
	if station == nil || target == nil {
		return fmt.Errorf("shot %s requires valid camera_station_id and camera_target_id", sh.ShotID)
	}
	enrichSpatialCharacterMarks(pipe, space, sh, intent)
	entry, err := compileMarks(pipe, space, intent.EntryMarks)
	if err != nil {
		return fmt.Errorf("shot %s entry: %w", sh.ShotID, err)
	}
	for _, mark := range entry {
		if !shotHasCast(*sh, mark.CharacterID) {
			return fmt.Errorf("shot %s spatial character %s is not in cast_bindings", sh.ShotID, mark.CharacterID)
		}
	}
	exitIntents := intent.ExitMarks
	if len(exitIntents) == 0 {
		for _, mark := range intent.EntryMarks {
			exitIntents = append(exitIntents, mark)
		}
	}
	exit, err := compileMarks(pipe, space, exitIntents)
	if err != nil {
		return fmt.Errorf("shot %s exit: %w", sh.ShotID, err)
	}
	lens := intent.LensMM
	if lens <= 0 {
		lens = 35
	}
	aspect := intent.AspectRatio
	if aspect <= 0 {
		aspect = 9.0 / 16.0
	}
	stationPosition, targetPosition, targetName := anchorPosition(space, *station), anchorPosition(space, *target), target.Name
	autoFramed := false
	probe := CameraPose{Position: stationPosition, Target: targetPosition, LensMM: lens, SensorWidthMM: 36}
	if len(entry) > 0 && visibleHeads(probe, entry, aspect) == 0 {
		targetPosition = entry[0].Position.Add(Vec3{Z: 1.55})
		name := firstNonEmpty(characterName(pipe, entry[0].CharacterID), entry[0].CharacterID)
		if hasHanText(name) {
			targetName = name + "（自动对准）"
		} else {
			targetName = name + " (auto-aim)"
		}
		autoFramed = true
	}
	start := CameraPose{Position: stationPosition, Target: targetPosition, LensMM: lens, SensorWidthMM: 36}
	end := start
	if intent.CameraEndStationID != "" {
		endStation := anchorByID(space, intent.CameraEndStationID)
		if endStation == nil {
			return fmt.Errorf("shot %s has unknown camera_end_station_id %q", sh.ShotID, intent.CameraEndStationID)
		}
		end.Position = anchorPosition(space, *endStation)
	}
	if len(exit) > 0 && visibleHeads(end, exit, aspect) == 0 {
		targetPosition = exit[0].Position.Add(Vec3{Z: 1.55})
		end.Target = targetPosition
		autoFramed = true
	}
	// If the end station still frames no head while the start does, hold the
	// start framing (static finish) instead of shipping an empty end frame.
	if len(exit) > 0 && visibleHeads(end, exit, aspect) == 0 && len(entry) > 0 && visibleHeads(start, entry, aspect) > 0 {
		end = start
		autoFramed = true
	}
	// Wide shots must frame EVERY cast head (industry: visibility as a hard
	// constraint). When the authored station/lens drops heads, solve lens then
	// pull-back distance instead of aborting; only infeasible cases stay findings.
	if wideShotSize(sh.ShotSize) && len(entry) > 0 &&
		(visibleHeads(start, entry, aspect) < len(entry) || (len(exit) > 0 && visibleHeads(end, exit, aspect) < len(exit))) {
		if solveWideFraming(&start, &end, entry, exit, aspect) {
			autoFramed = true
		}
	}
	stationLabel := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(station.Name, "A侧", ""), "B侧", ""))
	if stationLabel == "" {
		stationLabel = station.AnchorID
	}
	camera := CameraSetup{CameraID: "CAM_" + sh.ShotID, SpaceID: space.SpaceID, StationAnchorID: station.AnchorID, TargetAnchorID: target.AnchorID, StationName: stationLabel, TargetName: targetName, EndStationAnchorID: intent.CameraEndStationID, Start: start, End: end, FrameAspect: aspect, AutoFramed: autoFramed}
	camera.Movement = cameraMovement(start, end)
	plan := &ShotSpatialPlan{SpaceID: space.SpaceID, Camera: camera, Entry: entry, Exit: exit}
	if intent.AxisFromRef != "" || intent.AxisToRef != "" {
		// A relationship axis is defined by two on-screen characters. With
		// fewer than two subjects there is nothing to preserve, so drop it
		// instead of manufacturing an axis from unrelated anchors.
		if len(entry) < 2 {
			plan.Axis = nil
			return finalizeShotSpatial(pipe, space, sh, plan, stationLabel, intent)
		}
		from, fromName, err := resolveSpatialRef(pipe, space, entry, intent.AxisFromRef)
		if err != nil {
			return fmt.Errorf("shot %s axis from: %w", sh.ShotID, err)
		}
		to, toName, err := resolveSpatialRef(pipe, space, entry, intent.AxisToRef)
		if err != nil {
			return fmt.Errorf("shot %s axis to: %w", sh.ShotID, err)
		}
		direction := to.Sub(from)
		axisSource := "intent"
		// Anchors may be used as stand-ins by the model. The axis is only valid
		// when both endpoints are characters actually present in this shot;
		// otherwise derive it from their locked entry marks below.
		if !axisRefsAreEntryCharacters(intent.AxisFromRef, intent.AxisToRef, entry) {
			direction = Vec3{}
		}
		if math.Hypot(direction.X, direction.Y) < 1e-6 {
			// The model sometimes names the same mark twice. Deriving an ordered
			// axis from two distinct locked character marks is deterministic and
			// does not invent space. With fewer than two subjects there is no
			// relationship axis to preserve, so the axis is dropped.
			distinct := -1
			for i := 1; i < len(entry); i++ {
				if entry[i].Position.Sub(entry[0].Position).Length() > 1e-6 {
					distinct = i
					break
				}
			}
			if len(entry) >= 2 && distinct > 0 {
				from, to = entry[0].Position, entry[distinct].Position
				fromName, toName = characterName(pipe, entry[0].CharacterID), characterName(pipe, entry[distinct].CharacterID)
				intent.AxisFromRef, intent.AxisToRef = "character:"+entry[0].CharacterID, "character:"+entry[distinct].CharacterID
				direction, axisSource = to.Sub(from), "derived_from_entry_marks"
			} else if len(entry) <= 1 {
				plan.Axis = nil
				return finalizeShotSpatial(pipe, space, sh, plan, stationLabel, intent)
			} else {
				return fmt.Errorf("shot %s places %d characters on the same SceneSpace mark and the scene has no two distinct character marks; remove those characters from this shot, choose distinct anchors, or split the source scene", sh.ShotID, len(entry))
			}
		}
		mid := from.Add(to).Scale(0.5)
		signed := crossZ(direction, start.Position.Sub(mid))
		side := "on_axis"
		if math.Abs(signed) > 1e-6 {
			if signed > 0 {
				side = "A"
			} else {
				side = "B"
			}
		}
		fromName = spatialRefDisplayName(pipe, intent.AxisFromRef, fromName)
		toName = spatialRefDisplayName(pipe, intent.AxisToRef, toName)
		plan.Axis = &AxisDefinition{AxisID: "AX_" + fromName + "__" + toName, FromRef: intent.AxisFromRef, ToRef: intent.AxisToRef, FromName: fromName, ToName: toName, Side: side, SignedDistance: signed / direction.Length(), Source: axisSource}
	}
	return finalizeShotSpatial(pipe, space, sh, plan, stationLabel, intent)
}

// finalizeShotSpatial projects the compiled geometry into prompt-facing fields.
// It runs for every shot, including single-subject shots that have no
// relationship axis to preserve.
func finalizeShotSpatial(pipe *ScriptPipeline, space *SceneSpace, sh *ShotListItem, plan *ShotSpatialPlan, stationLabel string, intent *ShotSpatialIntent) error {
	sh.CameraAngle = fmt.Sprintf("摄影机位于%s，朝%s拍摄", stationLabel, plan.Camera.TargetName)
	for i := range sh.PerformancePlans {
		sh.PerformancePlans[i].GazeTarget = spatialRefDisplayText(space, sh.PerformancePlans[i].GazeTarget)
	}
	sh.Blocking = derivedBlocking(pipe, space, *plan, planAxisFromName(plan), planAxisToName(plan))
	if intent != nil {
		sh.Blocking.Enters = dedupeStrings(intent.Enters)
		sh.Blocking.Exits = dedupeStrings(intent.Exits)
	}
	if err := validateSpatialFraming(plan, sh.ShotSize); err != nil {
		return fmt.Errorf("shot %s framing: %w", sh.ShotID, err)
	}
	sh.Spatial = plan
	sh.CameraMovement = plan.Camera.Movement
	return nil
}

func axisRefsAreEntryCharacters(fromRef, toRef string, entry []CharacterSpatialState) bool {
	if !strings.HasPrefix(fromRef, "character:") || !strings.HasPrefix(toRef, "character:") {
		return false
	}
	fromID := strings.TrimPrefix(fromRef, "character:")
	toID := strings.TrimPrefix(toRef, "character:")
	seenFrom, seenTo := false, false
	for _, state := range entry {
		if state.CharacterID == fromID {
			seenFrom = true
		}
		if state.CharacterID == toID {
			seenTo = true
		}
	}
	return seenFrom && seenTo
}

func spatialRefDisplayName(pipe *ScriptPipeline, ref, fallback string) string {
	if strings.HasPrefix(ref, "character:") {
		if name := characterName(pipe, strings.TrimPrefix(ref, "character:")); name != "" {
			return name
		}
	}
	return fallback
}

func planAxisFromName(plan *ShotSpatialPlan) string {
	if plan.Axis == nil {
		return ""
	}
	return plan.Axis.FromName
}
func planAxisToName(plan *ShotSpatialPlan) string {
	if plan.Axis == nil {
		return ""
	}
	return plan.Axis.ToName
}

func derivedBlocking(pipe *ScriptPipeline, space *SceneSpace, plan ShotSpatialPlan, fromName, toName string) *ShotBlocking {
	camera := plan.Camera.Start
	forward := camera.Target.Sub(camera.Position).Normalize()
	right := Vec3{X: forward.Y, Y: -forward.X}.Normalize()
	endForward := plan.Camera.End.Target.Sub(plan.Camera.End.Position).Normalize()
	endRight := Vec3{X: endForward.Y, Y: -endForward.X}.Normalize()
	blocking := &ShotBlocking{}
	for _, state := range plan.Entry {
		subject := SubjectBlocking{CharacterID: state.CharacterID, ScreenSide: projectedScreenSide(state.Position, camera, right), Facing: projectedFacing(state, camera, forward, right), GazeRef: firstNonEmpty(state.GazeName, state.GazeRef), HandProps: state.HandProps}
		if exit := markByCharacter(plan.Exit, state.CharacterID); exit != nil {
			subject.ExitScreenSide = projectedScreenSide(exit.Position, plan.Camera.End, endRight)
			subject.ExitFacing = projectedFacing(*exit, plan.Camera.End, endForward, endRight)
			subject.ExitHandProps = exit.HandProps
		}
		blocking.Subjects = append(blocking.Subjects, subject)
	}
	for _, state := range plan.Entry {
		if state.AnchorID != "" {
			name := state.AnchorID
			if anchor := anchorByID(space, state.AnchorID); anchor != nil {
				name = anchor.Name
			}
			blocking.Anchors = append(blocking.Anchors, name)
		}
	}
	blocking.Anchors = dedupeStrings(blocking.Anchors)
	if plan.Axis != nil {
		blocking.AxisID = plan.Axis.AxisID
		blocking.AxisSide = plan.Axis.Side
		blocking.AxisDescription = fmt.Sprintf("以 %s → %s 的有序连线为关系轴；A侧定义为从%s看向%s时的左手侧。摄影机位于%s，朝%s拍摄；经坐标计算本镜为%s侧", fromName, toName, fromName, toName, plan.Camera.StationName, plan.Camera.TargetName, plan.Axis.Side)
	}
	return blocking
}

func projectedScreenSide(point Vec3, camera CameraPose, right Vec3) string {
	relative := point.Sub(camera.Position)
	forward := camera.Target.Sub(camera.Position).Normalize()
	depth := relative.Dot(forward)
	if depth <= 0 {
		return "center"
	}
	x := relative.Dot(right)
	halfWidth := depth * camera.SensorWidthMM / (2 * camera.LensMM)
	if math.Abs(x) <= halfWidth*0.2 {
		return "center"
	}
	if x < 0 {
		return "left"
	}
	return "right"
}

func projectedFacing(state CharacterSpatialState, camera CameraPose, forward, right Vec3) string {
	gaze := state.GazePoint.Sub(state.Position)
	if gaze.Length() < 1e-6 {
		return ""
	}
	gaze = gaze.Normalize()
	if gaze.Dot(forward) < -0.55 {
		return "toward"
	}
	if gaze.Dot(forward) > 0.55 {
		return "away"
	}
	if gaze.Dot(right) < 0 {
		return "camera_left"
	}
	return "camera_right"
}

func ValidateSceneSpace(space SceneSpace) error {
	if strings.TrimSpace(space.SpaceID) == "" || strings.TrimSpace(space.LocationID) == "" {
		return fmt.Errorf("space_id and location_id are required")
	}
	if space.Units != "m" || strings.ToLower(space.UpAxis) != "z" {
		return fmt.Errorf("SceneSpace must use metric units=m and up_axis=z")
	}
	seenEntities, seenAnchors := map[string]bool{}, map[string]bool{}
	for _, entity := range space.Entities {
		if entity.EntityID == "" || seenEntities[entity.EntityID] {
			return fmt.Errorf("space entity ids must be non-empty and unique")
		}
		seenEntities[entity.EntityID] = true
		for _, v := range []float64{entity.Position.X, entity.Position.Y, entity.Position.Z, entity.Dimensions.X, entity.Dimensions.Y, entity.Dimensions.Z} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("space entity %s has non-finite geometry", entity.EntityID)
			}
		}
		switch strings.ToLower(strings.TrimSpace(entity.Shape)) {
		case "", "box", "room_shell", "plane", "cylinder":
		default:
			return fmt.Errorf("space entity %s has unknown shape %q", entity.EntityID, entity.Shape)
		}
	}
	for _, anchor := range space.Anchors {
		if anchor.AnchorID == "" || anchor.Name == "" || seenAnchors[anchor.AnchorID] {
			return fmt.Errorf("space anchors require unique ids and names")
		}
		if anchor.EntityID != "" && !seenEntities[anchor.EntityID] {
			return fmt.Errorf("anchor %s references unknown entity %s", anchor.AnchorID, anchor.EntityID)
		}
	}
	for _, entity := range space.Entities {
		if entity.ParentID != "" && !seenEntities[entity.ParentID] {
			return fmt.Errorf("entity %s references unknown parent %s", entity.EntityID, entity.ParentID)
		}
		if _, _, ok := entityWorldTransform(&space, entity.EntityID, map[string]bool{}); !ok {
			return fmt.Errorf("entity %s has a cyclic or unresolved parent frame", entity.EntityID)
		}
	}
	if anchorByID(&space, "ground_origin") == nil {
		return fmt.Errorf("SceneSpace requires a ground_origin anchor")
	}
	return nil
}

func shotRequiresSpatial(sh ShotListItem) bool {
	if sh.SpatialIntent != nil || sh.Spatial != nil || len(sh.CastBindings) > 1 || sh.ShotFunction == "action" {
		return true
	}
	text := sh.VisualAction + " " + sh.CameraMovement + " " + sh.Composition
	for _, token := range []string{"走", "跑", "跟随", "穿过", "出门", "入场", "离场", "逼近", "驾驶", "行驶", "停车", "下车", "上车", "环绕", "跟拍"} {
		if strings.Contains(text, token) {
			return true
		}
	}
	return false
}

func validateSpatialFraming(plan *ShotSpatialPlan, shotSize string) error {
	if plan == nil {
		return fmt.Errorf("missing spatial plan")
	}
	aspect := plan.Camera.FrameAspect
	if aspect <= 0 {
		aspect = 9.0 / 16.0 // short-drama default; explicit intent wins
	}
	requireAll := wideShotSize(shotSize)
	// Start frames the entry cast; end frames the exit cast. Characters who
	// enter later or leave earlier are legitimately off-frame at the opposite
	// end, so cross-end visibility is not required (industry enters/exits).
	startEntry := visibleHeads(plan.Camera.Start, plan.Entry, aspect)
	if len(plan.Entry) > 0 && startEntry == 0 {
		return fmt.Errorf("start camera has no character head inside the frame")
	}
	if requireAll && len(plan.Entry) > 0 && startEntry < len(plan.Entry) {
		return fmt.Errorf("start wide camera excludes %d of %d cast heads; move the station back or pick a wider lens", len(plan.Entry)-startEntry, len(plan.Entry))
	}
	endExit := visibleHeads(plan.Camera.End, plan.Exit, aspect)
	if len(plan.Exit) > 0 && endExit == 0 {
		return fmt.Errorf("end camera has no character head inside the frame at exit")
	}
	if requireAll && len(plan.Exit) > 0 && endExit < len(plan.Exit) {
		return fmt.Errorf("end wide camera excludes %d of %d cast heads at exit; move the station back or pick a wider lens", len(plan.Exit)-endExit, len(plan.Exit))
	}
	return nil
}

func wideShotSize(size string) bool {
	switch strings.ToLower(strings.TrimSpace(size)) {
	case "wide", "full", "establishing", "全景", "远景":
		return true
	}
	return false
}

func visibleHeads(camera CameraPose, marks []CharacterSpatialState, aspect float64) int {
	count := 0
	for _, mark := range marks {
		if cameraHeadVisible(camera, mark.Position, aspect) == nil {
			count++
		}
	}
	return count
}
func cameraHeadVisible(camera CameraPose, root Vec3, aspect float64) error {
	// Character roots are at the feet; validate the head/upper body, not only
	// the root mark. This catches targets that put every subject off frame.
	head := root.Add(Vec3{Z: 1.55})
	relative := head.Sub(camera.Position)
	forward := camera.Target.Sub(camera.Position).Normalize()
	depth := relative.Dot(forward)
	if depth <= 0.01 {
		return fmt.Errorf("head is behind the camera")
	}
	right := Vec3{X: forward.Y, Y: -forward.X}.Normalize()
	up := right.Cross(forward).Normalize()
	halfWidth := depth * camera.SensorWidthMM / (2 * camera.LensMM)
	halfHeight := halfWidth / aspect
	x := 0.5 + relative.Dot(right)/(2*halfWidth)
	y := 0.5 + relative.Dot(up)/(2*halfHeight)
	if x < 0.02 || x > 0.98 || y < 0.02 || y > 0.98 {
		return fmt.Errorf("head projects outside the frame (x=%.3f,y=%.3f)", x, y)
	}
	return nil
}

func enrichSpatialCharacterMarks(pipe *ScriptPipeline, space *SceneSpace, sh *ShotListItem, intent *ShotSpatialIntent) {
	if sh == nil || intent == nil {
		return
	}
	present := map[string]bool{}
	for _, mark := range intent.EntryMarks {
		present[mark.CharacterID] = true
	}
	for _, binding := range sh.CastBindings {
		if present[binding.CharacterID] {
			continue
		}
		anchor := characterMarkAnchor(space, binding.CharacterID, characterName(pipe, binding.CharacterID))
		if anchor == nil {
			continue
		}
		intent.EntryMarks = append(intent.EntryMarks, CharacterMarkIntent{CharacterID: binding.CharacterID, AnchorID: anchor.AnchorID, GazeRef: intent.CameraTargetID})
		present[binding.CharacterID] = true
	}
}

func characterMarkAnchor(space *SceneSpace, characterID, name string) *SpaceAnchor {
	tokens := []string{strings.ToLower(strings.TrimPrefix(characterID, "char_")), strings.ToLower(strings.TrimSpace(name))}
	for _, token := range tokens {
		if token == "" {
			continue
		}
		var found *SpaceAnchor
		for i := range space.Anchors {
			anchor := &space.Anchors[i]
			hay := strings.ToLower(anchor.AnchorID + " " + anchor.Name)
			if strings.Contains(hay, token) && !strings.Contains(hay, "camera") && !strings.Contains(hay, "target") {
				if found != nil && found.AnchorID != anchor.AnchorID {
					return nil
				}
				found = anchor
			}
		}
		if found != nil {
			return found
		}
	}
	return nil
}

// solveWideFraming searches lens then camera pull-back distance so every entry
// and exit head projects inside the frame with margin. It mutates the poses only
// when a satisfying combination exists; otherwise returns false (infeasible).
func solveWideFraming(start, end *CameraPose, entry, exit []CharacterSpatialState, aspect float64) bool {
	allVisible := func() bool {
		if visibleHeads(*start, entry, aspect) < len(entry) {
			return false
		}
		if len(exit) > 0 && visibleHeads(*end, exit, aspect) < len(exit) {
			return false
		}
		return true
	}
	baseLens := start.LensMM
	for _, lens := range []float64{baseLens, 32, 28, 24, 21, 18, 16, 14, 12} {
		if lens <= 0 || lens > baseLens {
			continue
		}
		start.LensMM, end.LensMM = lens, lens
		if allVisible() {
			return true
		}
	}
	start.LensMM, end.LensMM = 14, 14
	baseStart, baseEnd := start.Position, end.Position
	for _, k := range []float64{1.25, 1.5, 2, 2.5, 3, 4} {
		start.Position = start.Target.Add(baseStart.Sub(start.Target).Scale(k))
		end.Position = end.Target.Add(baseEnd.Sub(end.Target).Scale(k))
		if allVisible() {
			return true
		}
	}
	start.Position, end.Position = baseStart, baseEnd
	start.LensMM, end.LensMM = baseLens, baseLens
	return false
}
