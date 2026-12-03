package noveladapt

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

var chapterHeadingRe = regexp.MustCompile(`^\s*(第\s*[0-9一二三四五六七八九十百千零两]+\s*[章回节卷]|Chapter\s+\d+|CHAPTER\s+\d+)[^\n]*$`)

// ChapterBoundary is one deterministic split result; users may correct
// boundaries/order before extraction, producing a new source version.
type ChapterBoundary struct {
	Order     int    `json:"order"`
	Title     string `json:"title"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Text      string `json:"text"`
}

// SplitChapters deterministically splits UTF-8 novel text on chapter headings.
// Text without headings becomes a single chapter. No LLM involvement.
func SplitChapters(text string) ([]ChapterBoundary, error) {
	if !utf8.ValidString(text) {
		return nil, fmt.Errorf("novel text must be valid UTF-8")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSpace(text)
	if len([]rune(text)) < 50 {
		return nil, fmt.Errorf("novel text too short (min 50 chars)")
	}
	lines := strings.Split(text, "\n")
	type marker struct {
		line  int
		title string
	}
	var markers []marker
	for i, ln := range lines {
		if chapterHeadingRe.MatchString(strings.TrimSpace(ln)) {
			markers = append(markers, marker{line: i, title: strings.TrimSpace(ln)})
		}
	}
	var out []ChapterBoundary
	if len(markers) == 0 {
		out = append(out, ChapterBoundary{Order: 1, Title: "全文", StartLine: 1, EndLine: len(lines), Text: text})
		return out, nil
	}
	// Preamble before the first heading is kept as chapter 0 content appended
	// to the first chapter so no source text is silently dropped.
	for i, m := range markers {
		end := len(lines)
		if i+1 < len(markers) {
			end = markers[i+1].line
		}
		start := m.line
		if i == 0 {
			start = 0
		}
		body := strings.TrimSpace(strings.Join(lines[start:end], "\n"))
		if body == "" {
			continue
		}
		out = append(out, ChapterBoundary{
			Order: len(out) + 1, Title: m.title,
			StartLine: start + 1, EndLine: end, Text: body,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no chapter content found")
	}
	return out, nil
}

func hashText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func stableID(prefix, hash string) string {
	h := strings.TrimPrefix(hash, "sha256:")
	if len(h) > 16 {
		h = h[:16]
	}
	return prefix + h
}

// ImportResult reports the created source aggregate and chapter refs.
type ImportResult struct {
	SourceID    string            `json:"source_id"`
	SourceRef   artifacts.Ref     `json:"source_ref"`
	ChapterRefs []artifacts.Ref   `json:"chapter_refs"`
	Chapters    []ChapterBoundary `json:"chapters"`
}

// ImportSource stores immutable source/chapter/paragraph files (0A step 1).
// boundaries may be nil (deterministic split) or a user-corrected ordering.
func (s *Service) ImportSource(seriesID, title, text, importKind, locale string, boundaries []ChapterBoundary) (*ImportResult, error) {
	if s.V4 == nil || s.Files == nil {
		return nil, fmt.Errorf("noveladapt service not wired")
	}
	if err := s.requireV4Series(seriesID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(title) == "" {
		title = "未命名小说"
	}
	if importKind == "" {
		importKind = "paste"
	}
	if importKind != "paste" && importKind != "txt" && importKind != "md" {
		return nil, fmt.Errorf("import_kind must be paste|txt|md")
	}
	var chapters []ChapterBoundary
	if len(boundaries) > 0 {
		chapters = boundaries
		for i := range chapters {
			chapters[i].Order = i + 1
			if strings.TrimSpace(chapters[i].Text) == "" {
				return nil, fmt.Errorf("chapter %d has empty text", i+1)
			}
		}
	} else {
		var err error
		chapters, err = SplitChapters(text)
		if err != nil {
			return nil, err
		}
	}
	textHash := hashText(strings.TrimSpace(text))
	sourceID := stableID("nsrc_", textHash)
	// Idempotent import: identical content returns the existing source.
	if existing, _ := s.V4.GetAggregate(port.AggNovelSource, sourceID); existing != nil {
		refMapV, _ := existing.State["source_ref"].(map[string]any)
		ref, err := refFromMap(refMapV)
		if err != nil {
			return nil, err
		}
		body, err := s.loadBody(ref)
		if err != nil {
			return nil, err
		}
		var chRefs []artifacts.Ref
		for _, cm := range asMaps(body["chapter_refs"]) {
			r, err := refFromMap(cm)
			if err != nil {
				return nil, err
			}
			chRefs = append(chRefs, r)
		}
		return &ImportResult{SourceID: sourceID, SourceRef: ref, ChapterRefs: chRefs, Chapters: chapters}, nil
	}

	// Chapters and paragraphs first (source references them).
	var chapterRefs []artifacts.Ref
	for _, ch := range chapters {
		chID := stableID(fmt.Sprintf("nch_%02d_", ch.Order), hashText(ch.Text))
		chVersion, err := s.nextVersion(seriesID, "novel.chapter", chID)
		if err != nil {
			return nil, err
		}
		var paraRefs []artifacts.Ref
		var paraRefMaps []any
		paras := splitParagraphs(ch.Text)
		for pi, para := range paras {
			pID := stableID(fmt.Sprintf("npara_%02d_%04d_", ch.Order, pi+1), hashText(para))
			pVersion, err := s.nextVersion(seriesID, "novel.paragraph", pID)
			if err != nil {
				return nil, err
			}
			// Paragraph bodies are pure text units; the chapter owns the
			// ordered paragraph_refs, so no circular hash dependency exists.
			pe, err := artifacts.NewEnvelope("novel.paragraph", pID, pVersion, map[string]any{
				"index": pi + 1, "text": para,
			}, nil, nil, artifacts.Producer{})
			if err != nil {
				return nil, err
			}
			pRef, err := s.publishArtifact(seriesID, pe)
			if err != nil {
				return nil, err
			}
			paraRefs = append(paraRefs, pRef)
			paraRefMaps = append(paraRefMaps, refMap(pRef))
		}
		_ = paraRefs
		ce, err := artifacts.NewEnvelope("novel.chapter", chID, chVersion, map[string]any{
			"order": ch.Order, "title": ch.Title, "text_hash": hashText(ch.Text),
			"char_count": len([]rune(ch.Text)), "paragraph_refs": paraRefMaps,
		}, nil, nil, artifacts.Producer{})
		if err != nil {
			return nil, err
		}
		cRef, err := s.publishArtifact(seriesID, ce)
		if err != nil {
			return nil, err
		}
		chapterRefs = append(chapterRefs, cRef)
		// Immutable chapter source text.
		if _, err := s.Files.WriteSeriesFile(seriesID,
			fmt.Sprintf("adaptations/source/%s/chapters/%s/source.txt", sourceID, chID), []byte(ch.Text)); err != nil {
			return nil, err
		}
	}
	chRefMaps := make([]any, 0, len(chapterRefs))
	order := make([]any, 0, len(chapters))
	for i, r := range chapterRefs {
		chRefMaps = append(chRefMaps, refMap(r))
		order = append(order, chapters[i].Title)
	}
	sVersion, err := s.nextVersion(seriesID, "novel.source", sourceID)
	if err != nil {
		return nil, err
	}
	se, err := artifacts.NewEnvelope("novel.source", sourceID, sVersion, map[string]any{
		"title": title, "text_hash": textHash, "chapter_order": order,
		"chapter_refs": chRefMaps, "import_kind": importKind, "locale": locale,
	}, nil, nil, artifacts.Producer{})
	if err != nil {
		return nil, err
	}
	sRef, err := s.publishArtifact(seriesID, se)
	if err != nil {
		return nil, err
	}
	if _, err := s.V4.CreateAggregate(port.V4Aggregate{
		Kind: port.AggNovelSource, ID: sourceID, SeriesID: seriesID, Status: "chaptered",
		ActiveVersion: sRef.Version, ActiveHash: sRef.Hash,
		State: map[string]any{"source_ref": refMap(sRef), "chapter_count": len(chapters), "title": title},
	}); err != nil {
		return nil, err
	}
	return &ImportResult{SourceID: sourceID, SourceRef: sRef, ChapterRefs: chapterRefs, Chapters: chapters}, nil
}

func splitParagraphs(text string) []string {
	var out []string
	for _, p := range strings.Split(text, "\n") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		out = []string{text}
	}
	return out
}

func (s *Service) requireV4Series(seriesID string) error {
	if s.Series == nil {
		return fmt.Errorf("series store required")
	}
	row, err := s.Series.Get(seriesID)
	if err != nil {
		return err
	}
	if row == nil {
		return fmt.Errorf("series %s not found", seriesID)
	}
	if row.Incompatible {
		return port.NewIncompatibleError("series", seriesID)
	}
	return nil
}
