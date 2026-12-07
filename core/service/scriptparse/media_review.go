package scriptparse

// Batch media semantic review: one contact sheet per ShotGroup, one independent
// multimodal LLM call judging every take against the IR acceptance clauses, at
// most one semantic repair round, then automatic adoption of eligible B/C takes.
// A-tier takes always stay human. Technical retries are counted separately.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/danmo-ai/danmo-film/core/domain/jsonout"
	"github.com/danmo-ai/danmo-film/core/port"
)

const (
	sheetCellWidth  = 320
	sheetCellHeight = 180
	sheetCols       = 3
	sheetMaxCells   = 12
)

type sheetCell struct {
	label string
	path  string
}

// buildContactSheet composites uniformly scaled cells into one PNG. ffmpeg
// produces the 320x180 cells; the grid order is the prompt legend order.
func buildContactSheet(cells []sheetCell) (string, []string, error) {
	if len(cells) == 0 {
		return "", nil, fmt.Errorf("contact sheet has no cells")
	}
	if len(cells) > sheetMaxCells {
		return "", nil, fmt.Errorf("contact sheet supports at most %d cells (got %d); reduce takes per group or review manually", sheetMaxCells, len(cells))
	}
	rows := (len(cells) + sheetCols - 1) / sheetCols
	sheet := image.NewRGBA(image.Rect(0, 0, sheetCols*sheetCellWidth, rows*sheetCellHeight))
	legend := make([]string, 0, len(cells))
	for i, cell := range cells {
		raw, err := os.ReadFile(cell.path)
		if err != nil {
			return "", nil, fmt.Errorf("contact sheet cell %d: %w", i+1, err)
		}
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return "", nil, fmt.Errorf("contact sheet cell %d decode: %w", i+1, err)
		}
		x := (i % sheetCols) * sheetCellWidth
		y := (i / sheetCols) * sheetCellHeight
		draw.Draw(sheet, image.Rect(x, y, x+sheetCellWidth, y+sheetCellHeight), img, img.Bounds().Min, draw.Src)
		legend = append(legend, fmt.Sprintf("cell %d (row %d, col %d): %s", i+1, i/sheetCols+1, i%sheetCols+1, cell.label))
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, sheet); err != nil {
		return "", nil, err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), legend, nil
}

// extractReviewFrame grabs one scaled frame from a video at an exact second.
func extractReviewFrame(dir, videoPath string, sec float64, name string) (string, error) {
	out := filepath.Join(dir, name)
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-ss", fmt.Sprintf("%.3f", sec), "-i", videoPath, "-frames:v", "1",
		"-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2", sheetCellWidth, sheetCellHeight, sheetCellWidth, sheetCellHeight),
		out)
	if raw, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("review frame extraction: %v: %s", err, jsonout.Snippet(string(raw), 300))
	}
	return out, nil
}

func scaleReviewImage(dir, imagePath, name string) (string, error) {
	out := filepath.Join(dir, name)
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-i", imagePath, "-frames:v", "1",
		"-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2", sheetCellWidth, sheetCellHeight, sheetCellWidth, sheetCellHeight),
		out)
	if raw, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("review image scale: %v: %s", err, jsonout.Snippet(string(raw), 300))
	}
	return out, nil
}

type mediaReviewVerdict struct {
	TakeID        string `json:"take_id"`
	ContentStatus string `json:"content_status"`
	Findings      []struct {
		Severity string `json:"severity"`
		Problem  string `json:"problem"`
		Clause   string `json:"clause"`
	} `json:"findings"`
}

const mediaReviewSystem = `You are an independent media reviewer for a film production pipeline. Judge each take ONLY against observable evidence in the contact sheet frames and the supplied acceptance clauses, dialogue and continuity constraints. Return JSON {"takes":[{"take_id":"","content_status":"passed|failed","findings":[{"severity":"blocker|major|minor","problem":"","clause":""}]}]} with exactly one row per supplied take. A take fails when a blocker or major clause violation is visible; minor notes alone pass. Never invent defects that the frames do not show, and never pass a take whose acceptance clause is visibly violated. Emit only these keys.`

// RunMediaSemanticReview judges every take of one group in a single multimodal
// call and writes the verdicts into the take QA cards. It never regenerates.
func (s *ProductionService) RunMediaSemanticReview(ctx context.Context, llm port.LLMProvider, episodeID, groupID, model string) (*ReviewPacket, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return nil, fmt.Errorf("shot group %s not found", groupID)
	}
	if s.Assets == nil {
		return nil, fmt.Errorf("Film asset store required")
	}
	cards := groupQACards(row)
	if len(cards) == 0 {
		return nil, fmt.Errorf("group %s has no ingested takes to review", groupID)
	}
	dir, err := os.MkdirTemp("", "film_media_review_*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	var cells []sheetCell
	var clauses []string
	guideID := stateText(row.State["guide_video_asset_ref"])
	var guidePath string
	if guideID != "" {
		guide, err := s.Assets.Get(guideID)
		if err != nil || guide == nil || guide.Kind != "video" {
			return nil, fmt.Errorf("guide video %s is missing or not video", guideID)
		}
		guidePath, err = s.Assets.ResolvePath(guideID)
		if err != nil {
			return nil, err
		}
	}
	for _, card := range cards {
		clauses = append(clauses, card.AcceptanceCriteria...)
		takeID := card.TakeID
		assetID := card.AssetID
		if assetID == "" {
			if takeAgg, getErr := s.Records.GetAggregate(port.AggMediaTake, takeID); getErr == nil && takeAgg != nil {
				assetID = stateText(takeAgg.State["asset_id"])
			}
		}
		asset, err := s.Assets.Get(assetID)
		if err != nil || asset == nil {
			return nil, fmt.Errorf("take %s asset %s missing", takeID, assetID)
		}
		path, err := s.Assets.ResolvePath(assetID)
		if err != nil {
			return nil, err
		}
		if asset.Kind == "video" {
			duration := stateFloat(asset.Metadata["duration_sec"])
			if duration <= 0 {
				duration = stateFloat(row.State["duration_sec"])
			}
			if duration <= 0 {
				return nil, fmt.Errorf("take %s has no probeable duration", takeID)
			}
			for _, frac := range []float64{0.02, 0.5, 0.8} {
				sec := duration * frac
				frame, err := extractReviewFrame(dir, path, sec, fmt.Sprintf("%s_%.0f.png", takeID, frac*100))
				if err != nil {
					return nil, err
				}
				cells = append(cells, sheetCell{label: fmt.Sprintf("take %s frame @%.2fs (%.0f%%)", takeID, sec, frac*100), path: frame})
				if guidePath != "" {
					guideFrame, err := extractReviewFrame(dir, guidePath, sec, fmt.Sprintf("%s_guide_%.0f.png", takeID, frac*100))
					if err != nil {
						return nil, err
					}
					cells = append(cells, sheetCell{label: fmt.Sprintf("guide reference @%.2fs (%.0f%%)", sec, frac*100), path: guideFrame})
				}
			}
		} else {
			cell, err := scaleReviewImage(dir, path, takeID+".png")
			if err != nil {
				return nil, err
			}
			cells = append(cells, sheetCell{label: "take " + takeID + " (storyboard frame)", path: cell})
		}
	}
	// Shot-level acceptance and continuity context from the locked direction.
	var dialogue []string
	for _, shotID := range stateStrings(row.State["shot_ids"]) {
		if sh := shotByID(pipe, shotID); sh != nil {
			if sh.Spatial != nil {
				clauses = append(clauses, fmt.Sprintf("spatial: SceneSpace %s, camera %s at %s looking at %s; compare subject positions, facing, camera path and entry/exit against the guide at matching times", sh.Spatial.SpaceID, sh.Spatial.Camera.CameraID, sh.Spatial.Camera.StationName, sh.Spatial.Camera.TargetName))
			}
			if sh.Blocking != nil && sh.Blocking.AxisDescription != "" {
				clauses = append(clauses, "axis: "+sh.Blocking.AxisDescription)
			}
			if sh.ExecutionIR != nil {
				clauses = append(clauses, sh.ExecutionIR.Acceptance...)
				if sh.ExecutionIR.ContinuityNotes != "" {
					clauses = append(clauses, "continuity: "+sh.ExecutionIR.ContinuityNotes)
				}
			}
			for _, line := range sh.DialogueLines {
				dialogue = append(dialogue, line.SpeakerName+": "+line.Text)
			}
		}
	}
	clauses = dedupeStrings(clauses)

	sheet, legend, err := buildContactSheet(cells)
	if err != nil {
		return nil, err
	}
	var prompt strings.Builder
	prompt.WriteString("Contact sheet legend (grid order is authoritative):\n" + strings.Join(legend, "\n"))
	prompt.WriteString("\n\nAcceptance clauses:\n")
	if len(clauses) == 0 {
		prompt.WriteString("- (none declared; judge narrative plausibility and technical coherence only)")
	} else {
		for _, clause := range clauses {
			prompt.WriteString("- " + clause + "\n")
		}
	}
	if len(dialogue) > 0 {
		prompt.WriteString("\nDialogue that must be represented:\n" + strings.Join(dialogue, "\n"))
	}
	prompt.WriteString("\n\nTakes to judge: ")
	for i, card := range cards {
		if i > 0 {
			prompt.WriteString(", ")
		}
		prompt.WriteString(card.TakeID)
	}
	resp, err := llm.Chat(ctx, port.LLMChatRequest{
		Model: model,
		Messages: []port.ChatMessage{
			{Role: "system", Content: mediaReviewSystem},
			{Role: "user", Parts: []port.ChatContentPart{
				{Type: "text", Text: prompt.String()},
				{Type: "image", MimeType: "image/png", Data: sheet},
			}},
		},
		GenParams: &port.ModelGenParams{MaxTokens: 4000},
	})
	if err != nil {
		return nil, fmt.Errorf("media semantic review call: %w", err)
	}
	data, err := jsonout.ExtractObject(resp.Content)
	if err != nil {
		return nil, fmt.Errorf("media review response: %w", err)
	}
	var verdicts struct {
		Takes []mediaReviewVerdict `json:"takes"`
	}
	raw, _ := json.Marshal(data)
	if err := json.Unmarshal(raw, &verdicts); err != nil {
		return nil, fmt.Errorf("media review contract: %w", err)
	}
	byTake := map[string]mediaReviewVerdict{}
	for _, v := range verdicts.Takes {
		byTake[v.TakeID] = v
	}
	var findings []RepairTarget
	updatedCards := make([]map[string]any, 0, len(cards))
	for _, card := range cards {
		verdict, ok := byTake[card.TakeID]
		if !ok {
			return nil, fmt.Errorf("media review omitted take %s", card.TakeID)
		}
		if verdict.ContentStatus != "passed" && verdict.ContentStatus != "failed" {
			return nil, fmt.Errorf("media review take %s has invalid content_status %q", card.TakeID, verdict.ContentStatus)
		}
		card.ContentStatus = verdict.ContentStatus
		hasBlocker := false
		for i, f := range verdict.Findings {
			if f.Severity == "blocker" || f.Severity == "major" {
				hasBlocker = true
			}
			findings = append(findings, RepairTarget{
				FindingID: fmt.Sprintf("MEDIA_%s_%02d", card.TakeID, i+1), Source: "media_review",
				Severity: f.Severity, ArtifactID: card.TakeID, Problem: f.Problem,
				RepairInstruction: f.Clause, Action: ActionFixValue,
			})
		}
		for i := range card.Checks {
			check := &card.Checks[i]
			if check.Kind == "semantic_acceptance" || check.Kind == "semantic_acceptance_clause" || check.Kind == "spatial_continuity" {
				check.Status = verdict.ContentStatus
				if verdict.ContentStatus == "failed" {
					check.Detail = firstNonEmpty(check.Detail, "semantic review failed")
				}
			}
		}
		technicalOK := card.TechnicalStatus == "passed"
		for _, check := range card.Checks {
			if check.Kind == "duration" && check.Status != "passed" {
				technicalOK = false
			}
		}
		spatialPassed := false
		for _, check := range card.Checks {
			if check.Kind == "spatial_continuity" && check.Status == "passed" {
				spatialPassed = true
			}
		}
		card.NeedsHuman = hasBlocker || strings.EqualFold(card.QualityTier, "A") || !technicalOK || !spatialPassed
		card.AutoAcceptEligible = technicalOK && spatialPassed && card.ContentStatus == "passed" && !strings.EqualFold(card.QualityTier, "A")
		rawCard, _ := json.Marshal(card)
		var value map[string]any
		_ = json.Unmarshal(rawCard, &value)
		updatedCards = append(updatedCards, value)
		if takeAgg, getErr := s.Records.GetAggregate(port.AggMediaTake, card.TakeID); getErr == nil && takeAgg != nil {
			takeState := cloneState(takeAgg.State)
			takeState["qa_card"] = value
			if _, updateErr := s.Records.UpdateAggregate(port.AggMediaTake, takeAgg.ID, "", takeState); updateErr != nil {
				return nil, updateErr
			}
		}
	}
	packet := buildMediaReviewPacket(groupID, pipe.VersionID, updatedCards, findings, stateInt(row.State["repair_round"]))
	fresh, err := s.Records.GetAggregate(port.AggShotGroup, row.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("shot group aggregate lost")
	}
	state := cloneState(fresh.State)
	state["qa_cards"] = updatedCards
	state["media_review"] = packet
	if _, err := s.Records.UpdateAggregate(port.AggShotGroup, fresh.ID, "", state); err != nil {
		return nil, err
	}
	return packet, nil
}

func groupQACards(row *port.ProductionRecord) []MediaQACard {
	rawCards, _ := row.State["qa_cards"].([]any)
	cards := make([]MediaQACard, 0, len(rawCards))
	for _, raw := range rawCards {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		rawCard, _ := json.Marshal(m)
		var card MediaQACard
		if err := json.Unmarshal(rawCard, &card); err == nil && card.TakeID != "" {
			cards = append(cards, card)
		}
	}
	return cards
}

func buildMediaReviewPacket(groupID, version string, cards []map[string]any, findings []RepairTarget, repairRound int) *ReviewPacket {
	body, _ := json.Marshal(map[string]any{"qa_cards": cards, "findings": findings})
	hash := sha256Text(string(body))
	packet := &ReviewPacket{
		PacketID: "review_media_" + groupID, ArtifactKind: "shot_group_media", ArtifactID: groupID,
		Version: version, ContentHash: hash, Reviewed: true, ReviewedHash: hash,
		RepairRound: repairRound, Findings: findings, Status: ArtifactReadyForReview,
		AllowedActions: []string{"request_changes", "accept"},
	}
	for _, f := range findings {
		if f.Severity == "blocker" || f.Severity == "major" {
			packet.Status = ArtifactNeedsHuman
			packet.AllowedActions = []string{"request_changes"}
			break
		}
	}
	return packet
}

// ReviewAndSelectGroupMedia runs the semantic review, at most one semantic
// repair round (regenerate + re-review), then auto-adopts the first eligible
// B/C take. A-tier and still-failing groups stay human.
func (s *ProductionService) ReviewAndSelectGroupMedia(ctx context.Context, episodeID, groupID string, llm port.LLMProvider, gen port.GenerationProvider, opts MediaCompileOptions, model string) (map[string]any, error) {
	packet, err := s.RunMediaSemanticReview(ctx, llm, episodeID, groupID, model)
	if err != nil {
		return nil, err
	}
	repairRound := 0
	if packet.Status == ArtifactNeedsHuman {
		agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
		if err != nil || agg == nil {
			return nil, fmt.Errorf("episode %s has no production", episodeID)
		}
		row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
		if err != nil || row == nil {
			return nil, fmt.Errorf("shot group %s not found", groupID)
		}
		if stateInt(row.State["repair_round"]) == 0 && gen != nil {
			var notes []string
			for _, f := range packet.Findings {
				if f.Severity == "blocker" || f.Severity == "major" {
					notes = append(notes, f.Problem)
				}
			}
			repairOpts := opts
			repairOpts.RepairNotes = map[string]string{groupID: strings.Join(notes, "; ")}
			if _, err := s.CompileEpisodeGroups(episodeID, repairOpts); err != nil {
				return nil, fmt.Errorf("repair recompile: %w", err)
			}
			if _, err := s.SubmitGroupJob(ctx, episodeID, groupID, gen, repairOpts); err != nil {
				return nil, fmt.Errorf("repair resubmit: %w", err)
			}
			if _, err := s.IngestGroupTake(ctx, episodeID, groupID, gen, s.Assets); err != nil {
				return nil, fmt.Errorf("repair ingest: %w", err)
			}
			fresh, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
			if err != nil || fresh == nil {
				return nil, fmt.Errorf("shot group aggregate lost")
			}
			state := cloneState(fresh.State)
			state["repair_round"] = 1
			if _, err := s.Records.UpdateAggregate(port.AggShotGroup, fresh.ID, "", state); err != nil {
				return nil, err
			}
			repairRound = 1
			packet, err = s.RunMediaSemanticReview(ctx, llm, episodeID, groupID, model)
			if err != nil {
				return nil, err
			}
		}
	}
	// Automatic adoption: first eligible B/C take, idempotent on accepted groups.
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	row, err := s.Records.GetAggregate(port.AggShotGroup, agg.ID+"_group_"+groupID)
	if err != nil || row == nil {
		return nil, fmt.Errorf("shot group %s not found", groupID)
	}
	autoAccepted := ""
	if row.Status != "accepted" {
		for _, card := range groupQACards(row) {
			if card.AutoAcceptEligible {
				if err := s.AcceptGroupMedia(episodeID, groupID, card.TakeID, "auto_qa", "semantic QA passed; B/C auto-adoption"); err != nil {
					return nil, fmt.Errorf("auto adoption: %w", err)
				}
				autoAccepted = card.TakeID
				break
			}
		}
	}
	return map[string]any{
		"group_id": groupID, "status": string(packet.Status), "repair_round": repairRound,
		"auto_accepted_take_id": autoAccepted, "findings": packet.Findings, "packet": packet,
	}, nil
}
