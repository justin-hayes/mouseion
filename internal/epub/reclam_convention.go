package epub

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// reclamConventionIdentity names the Reclam producer Markup convention. Version
// 1 is the class vocabulary derived once from the Reclam Faust I and II
// edition's stylesheet and content documents; the tables below are fixed in
// code and CSS is never read at runtime (ADR 0200 §6).
var reclamConventionIdentity = MarkupConventionIdentity{Identity: "reclam", Version: 1}

// reclamClassKind is what one paragraph class declares inside the Reclam
// convention.
type reclamClassKind int

const (
	// reclamApparatusClass marks a printed verse number: no text, digits
	// optionally followed by one lowercase letter.
	reclamApparatusClass reclamClassKind = iota + 1
	// reclamVerseLineClass joins the previous verse line by one line break.
	reclamVerseLineClass
	// reclamGroupStartVerseClass starts a line group and joins following lines.
	reclamGroupStartVerseClass
	// reclamSeparateGroupClass is a line group of its own: prose, scripture
	// references, headings and front/back matter.
	reclamSeparateGroupClass
	// reclamDirectionParagraphClass is a whole-paragraph stage direction:
	// scene settings and entrance lists.
	reclamDirectionParagraphClass
)

// reclamParagraphClasses is the Reclam edition's paragraph class vocabulary,
// with the decision each class declares. The fingerprint rejects any paragraph
// class outside this table (ADR 0200 §3).
var reclamParagraphClasses = map[string]reclamClassKind{
	// Apparatus: printed verse numbers, contributing no text.
	"b1_poemrs":  reclamApparatusClass,
	"b1_poemrst": reclamApparatusClass,
	"b2_poemrs":  reclamApparatusClass,
	"b2_poemrst": reclamApparatusClass,

	// Verse lines joined to the previous verse line by \n.
	"b1_poem":         reclamVerseLineClass,
	"b1_poem1":        reclamVerseLineClass,
	"b1_poem1n":       reclamVerseLineClass,
	"b1_poemx":        reclamVerseLineClass,
	"b1_poemx1":       reclamVerseLineClass,
	"b1_poemx10":      reclamVerseLineClass,
	"b1_poemx11":      reclamVerseLineClass,
	"b1_poemx12":      reclamVerseLineClass,
	"b1_poemx13":      reclamVerseLineClass,
	"b1_poemx14":      reclamVerseLineClass,
	"b1_poemx2":       reclamVerseLineClass,
	"b1_poemx2indent": reclamVerseLineClass,
	"b1_poemx3":       reclamVerseLineClass,
	"b1_poemx4":       reclamVerseLineClass,
	"b1_poemx5":       reclamVerseLineClass,
	"b1_poemx6":       reclamVerseLineClass,
	"b1_poemx7":       reclamVerseLineClass,
	"b1_poemx8":       reclamVerseLineClass,
	"b1_poemx9":       reclamVerseLineClass,
	"b1_poemz":        reclamVerseLineClass,
	"b2_poem":         reclamVerseLineClass,
	"b2_poem1":        reclamVerseLineClass,
	"b2_poem4":        reclamVerseLineClass,
	"b2_poem5":        reclamVerseLineClass,
	"b2_poemv":        reclamVerseLineClass,
	"b2_poemv5":       reclamVerseLineClass,

	// Verse lines whose stylesheet top margin starts a line group.
	"b1_poem1t":   reclamGroupStartVerseClass,
	"b1_poem1t1":  reclamGroupStartVerseClass,
	"b1_poema":    reclamGroupStartVerseClass,
	"b1_poemt":    reclamGroupStartVerseClass,
	"b1_poemt1":   reclamGroupStartVerseClass,
	"b1_poemx11t": reclamGroupStartVerseClass,
	"b1_poemx2t":  reclamGroupStartVerseClass,
	"b1_poemx3t":  reclamGroupStartVerseClass,
	"b1_poemx4t":  reclamGroupStartVerseClass,
	"b1_poemx6t":  reclamGroupStartVerseClass,
	"b1_poemx9t":  reclamGroupStartVerseClass,
	"b1_poemzt":   reclamGroupStartVerseClass,
	"b2_poem4t":   reclamGroupStartVerseClass,
	"b2_poem5t":   reclamGroupStartVerseClass,
	"b2_poemt":    reclamGroupStartVerseClass,
	"b2_poemt1":   reclamGroupStartVerseClass,
	"b2_poemv5t":  reclamGroupStartVerseClass,
	"b2_poemvt":   reclamGroupStartVerseClass,

	// Whole-paragraph stage directions: scene settings and entrance lists.
	"b1_Teil1": reclamDirectionParagraphClass,
	"b1_Teil2": reclamDirectionParagraphClass,
	"b2_Teil1": reclamDirectionParagraphClass,
	"b2_Teil2": reclamDirectionParagraphClass,

	// Separate groups: prose, scripture references, headings, and title,
	// contents, copyright and edition-note classes.
	"b1_noindent1":        reclamSeparateGroupClass,
	"b1_noindent2":        reclamSeparateGroupClass,
	"b1_noindenthanging":  reclamSeparateGroupClass,
	"b1_noindenthangingt": reclamSeparateGroupClass,
	"b2_Autor":            reclamSeparateGroupClass, //nolint:misspell // Reclam stylesheet class name
	"b2_Titel":            reclamSeparateGroupClass,
	"b2_Untertitel":       reclamSeparateGroupClass,
	"b2_Verlagszeile":     reclamSeparateGroupClass,
	"b2_h3y":              reclamSeparateGroupClass,
	"b2_noindent1":        reclamSeparateGroupClass,
	"b2_noindent2":        reclamSeparateGroupClass,
	"b2_poemright":        reclamSeparateGroupClass,
	"b2_poemrightp":       reclamSeparateGroupClass,
	"b2_toc":              reclamSeparateGroupClass,
	"b2_toc1":             reclamSeparateGroupClass,
	"b2_tocx":             reclamSeparateGroupClass,
	"b2_tocxh":            reclamSeparateGroupClass,
	"copyright":           reclamSeparateGroupClass,
	"copyright1":          reclamSeparateGroupClass,
}

// reclamMarkupConvention is the producer convention for the Reclam Faust I and
// II markup. It is not registered for production recognition yet.
type reclamMarkupConvention struct{}

func (reclamMarkupConvention) Identity() MarkupConventionIdentity {
	return reclamConventionIdentity
}

// Fingerprint matches the whole Book only when every paragraph class is in
// the Reclam vocabulary, every apparatus paragraph holds a printed verse number
// (digits optionally followed by one lowercase letter), and at least one
// apparatus paragraph exists (ADR 0200 §3).
func (reclamMarkupConvention) Fingerprint(documents []ConventionDocument) FingerprintResult {
	seenKnown := false
	unknownClass := false
	badApparatus := false
	apparatusCount := 0
	parseFailed := false
	for _, document := range documents {
		scan := scanReclamDocument(document.Content)
		if scan.seenKnown {
			seenKnown = true
		}
		if scan.unknownClass {
			unknownClass = true
		}
		if scan.badApparatus {
			badApparatus = true
		}
		if scan.parseFailed {
			parseFailed = true
		}
		apparatusCount += scan.apparatusCount
	}
	if !seenKnown {
		return FingerprintNoMatch
	}
	if parseFailed || unknownClass || badApparatus || apparatusCount == 0 {
		return FingerprintPartialMatch
	}
	return FingerprintMatch
}

// reclamDocumentScan is what the fingerprint observes in one content document.
type reclamDocumentScan struct {
	seenKnown      bool
	unknownClass   bool
	badApparatus   bool
	apparatusCount int
	parseFailed    bool
}

// scanReclamDocument reads one content document's paragraphs without
// extracting text. Every paragraph class must be known, and each apparatus
// paragraph must hold a printed verse number.
func scanReclamDocument(content []byte) reclamDocumentScan {
	var scan reclamDocumentScan
	decoder := xml.NewDecoder(strings.NewReader(xhtmlEntityReplacer.Replace(string(content))))
	state := reclamScanState{scan: &scan}
	for {
		tok, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return scan
		}
		if err != nil {
			scan.parseFailed = true
			return scan
		}
		state.visit(tok)
	}
}

// reclamScanState walks one document's XML tokens while tracking open
// paragraphs.
type reclamScanState struct {
	scan  *reclamDocumentScan
	open  []reclamOpenParagraph
	depth int
}

func (s *reclamScanState) visit(tok xml.Token) {
	switch value := tok.(type) {
	case xml.StartElement:
		s.start(value)
	case xml.CharData:
		s.text(value)
	case xml.EndElement:
		s.end()
	}
}

func (s *reclamScanState) start(element xml.StartElement) {
	s.depth++
	if strings.ToLower(element.Name.Local) != "p" {
		return
	}
	classes := classNames(element.Attr)
	kind, known := reclamParagraphKind(classes)
	if known {
		s.scan.seenKnown = true
	} else {
		s.scan.unknownClass = true
		if hasReclamClass(classes) {
			s.scan.seenKnown = true
		}
	}
	s.open = append(s.open, reclamOpenParagraph{depth: s.depth, apparatus: kind == reclamApparatusClass})
}

// hasReclamClass reports whether any class belongs to the Reclam paragraph
// vocabulary, even when the paragraph also carries an unknown or contradictory
// class.
func hasReclamClass(classes []string) bool {
	for _, class := range classes {
		if _, ok := reclamParagraphClasses[class]; ok {
			return true
		}
	}
	return false
}

func (s *reclamScanState) text(data xml.CharData) {
	if len(s.open) == 0 || !s.open[len(s.open)-1].apparatus {
		return
	}
	s.open[len(s.open)-1].text.WriteString(string(data))
}

func (s *reclamScanState) end() {
	if len(s.open) > 0 && s.open[len(s.open)-1].depth == s.depth {
		s.closeParagraph()
	}
	s.depth--
}

func (s *reclamScanState) closeParagraph() {
	paragraph := s.open[len(s.open)-1]
	s.open = s.open[:len(s.open)-1]
	if !paragraph.apparatus {
		return
	}
	s.scan.apparatusCount++
	if !reclamApparatusNumber(paragraph.text.String()) {
		s.scan.badApparatus = true
	}
}

// reclamOpenParagraph collects one open paragraph's depth and apparatus text.
type reclamOpenParagraph struct {
	depth     int
	apparatus bool
	text      strings.Builder
}

// reclamParagraphKind resolves one paragraph's classes. A paragraph with no
// class, an unknown class or contradictory known classes is not in the
// convention's vocabulary.
func reclamParagraphKind(classes []string) (reclamClassKind, bool) {
	if len(classes) == 0 {
		return 0, false
	}
	var kind reclamClassKind
	for index, class := range classes {
		found, ok := reclamParagraphClasses[class]
		if !ok {
			return 0, false
		}
		if index > 0 && found != kind {
			return 0, false
		}
		kind = found
	}
	return kind, true
}

// reclamApparatusNumber reports whether an apparatus paragraph holds a
// printed verse number: digits optionally followed by one lowercase letter.
func reclamApparatusNumber(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	runes := []rune(text)
	for index, r := range runes {
		if r >= '0' && r <= '9' {
			continue
		}
		if r >= 'a' && r <= 'z' && index == len(runes)-1 && index > 0 {
			return true
		}
		return false
	}
	return true
}

// Apparatus marks the base skipped elements and Reclam's printed verse
// numbers; neither contributes text.
func (reclamMarkupConvention) Apparatus(element ConventionElement) bool {
	if isSkippedElement(element.Tag) {
		return true
	}
	kind, _ := reclamParagraphKind(element.Classes)
	return kind == reclamApparatusClass
}

// Block resolves one Reclam block element: the unclassed verse-number wrapper
// is transparent, verse lines continue with a line break unless their class
// starts a line group, and every other block is a separate group.
func (reclamMarkupConvention) Block(element ConventionElement) (BlockDecision, bool) {
	switch element.Tag {
	case "div":
		return BlockDecision{Boundary: BoundaryTransparent}, true
	case "p":
		kind, _ := reclamParagraphKind(element.Classes)
		switch kind {
		case reclamGroupStartVerseClass:
			return BlockDecision{Boundary: BoundaryGroupStart}, true
		case reclamVerseLineClass:
			return BlockDecision{Boundary: BoundaryLineContinuation}, true
		case reclamDirectionParagraphClass:
			return BlockDecision{Boundary: BoundaryStandaloneGroup, Role: domain.SourceStructureRoleDirection}, true
		case reclamApparatusClass, reclamSeparateGroupClass:
			return BlockDecision{Boundary: BoundaryStandaloneGroup}, true
		}
		return BlockDecision{Boundary: BoundaryStandaloneGroup}, true
	}
	if isBlock(element.Tag) {
		return BlockDecision{Boundary: BoundaryStandaloneGroup}, true
	}
	return BlockDecision{}, false
}

// Inline establishes no role; speaker labels follow in the next Reclam
// convention ticket.
func (reclamMarkupConvention) Inline(ConventionElement) domain.SourceStructureRole {
	return ""
}

// InlineStyle reads Reclam's two typographic inline markers: italics (em) and
// small caps (small).
func (reclamMarkupConvention) InlineStyle(element ConventionElement) ConventionInlineStyle {
	switch element.Tag {
	case "em":
		return ConventionStyleItalic
	case "small":
		return ConventionStyleSmallCaps
	}
	return 0
}

// ResolveBlock finds Reclam's stage directions and speaker labels inside one
// paragraph. A parenthesised passage set in italics is a stage direction,
// wherever it sits in the line; italics without parentheses carry no role, and
// small-caps names inside a direction are part of it. A speaker label is the
// small-caps name opening a speech paragraph, from an optional opening '[' to
// the closing period, including an intervening parenthesised italic direction;
// a paragraph that opens with a label starts a line group, and the whitespace
// after the label is left as it is. A paragraph that is only a stage direction
// is a line group of its own.
func (reclamMarkupConvention) ResolveBlock(block ConventionBlock) BlockResolution {
	if block.Element.Tag != "p" {
		return BlockResolution{}
	}
	kind, _ := reclamParagraphKind(block.Element.Classes)
	if kind == reclamDirectionParagraphClass {
		return BlockResolution{}
	}
	directions := reclamDirectionSpans(block.Text, block.Styles)
	label, hasLabel := reclamSpeakerLabel(block.Text, block.Styles)
	if !hasLabel && len(directions) == 0 {
		return BlockResolution{}
	}
	spans := directions
	if hasLabel {
		spans = append([]ConventionRoleSpan{label}, directions...)
	}
	return BlockResolution{
		RoleSpans:  spans,
		GroupStart: hasLabel,
		Standalone: len(directions) > 0 && reclamOnlyDirections(block.Text, directions),
	}
}

// reclamSpeakerLabel matches a speaker label opening a speech paragraph: an
// optional opening '[' and small-caps name, an optional intervening balanced
// parenthesised direction, and the closing period. Anything before the opening
// or small caps elsewhere in the paragraph never form a label.
func reclamSpeakerLabel(text []rune, styles []ConventionInlineStyle) (ConventionRoleSpan, bool) {
	nameStart := 0
	if len(text) > 0 && text[0] == '[' {
		nameStart = 1
	}
	if nameStart >= len(text) || nameStart >= len(styles) ||
		styles[nameStart]&ConventionStyleSmallCaps == 0 || !unicode.IsLetter(text[nameStart]) {
		return ConventionRoleSpan{}, false
	}
	end := nameStart
	for end < len(text) && end < len(styles) && styles[end]&ConventionStyleSmallCaps != 0 {
		end++
	}
	cursor := reclamSkipSpaces(text, end)
	if cursor < len(text) && text[cursor] == '(' {
		closeParen := reclamMatchingParenthesis(text, cursor)
		if closeParen < 0 {
			return ConventionRoleSpan{}, false
		}
		cursor = reclamSkipSpaces(text, closeParen+1)
	}
	if cursor >= len(text) || text[cursor] != '.' {
		return ConventionRoleSpan{}, false
	}
	return ConventionRoleSpan{
		Role:  domain.SourceStructureRoleSpeaker,
		Start: 0,
		End:   cursor + 1,
	}, true
}

// reclamSkipSpaces returns the first index at or after start that is not a
// source space.
func reclamSkipSpaces(text []rune, start int) int {
	for start < len(text) && unicode.IsSpace(text[start]) {
		start++
	}
	return start
}

// reclamMatchingParenthesis returns the index of the parenthesis closing the
// one at open, or -1 when the passage is unclosed or crosses a line break.
func reclamMatchingParenthesis(text []rune, open int) int {
	depth := 0
	for index := open; index < len(text); index++ {
		switch text[index] {
		case '\n':
			return -1
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return index
			}
		}
	}
	return -1
}

// reclamDirectionSpans returns each balanced parenthesised passage whose
// letters are italic or small-caps and include at least one italic rune.
// Parentheses may open outside the italic element and a passage never crosses a
// line break.
func reclamDirectionSpans(text []rune, styles []ConventionInlineStyle) []ConventionRoleSpan {
	var spans []ConventionRoleSpan
	open := -1
	depth := 0
	for index, r := range text {
		if r == '\n' {
			open, depth = -1, 0
			continue
		}
		if r == '(' {
			if depth == 0 {
				open = index
			}
			depth++
			continue
		}
		if r == ')' && depth > 0 {
			depth--
			spans = reclamClosedDirection(spans, text, styles, open, depth, index)
			if depth == 0 {
				open = -1
			}
		}
	}
	return spans
}

// reclamClosedDirection appends a direction span when a closing parenthesis
// ends an outermost parenthesised passage set in italics.
func reclamClosedDirection(spans []ConventionRoleSpan, text []rune, styles []ConventionInlineStyle, open, depth, index int) []ConventionRoleSpan {
	if depth != 0 || open < 0 {
		return spans
	}
	if !reclamItalicParenthesis(text[open:index+1], styles[open:index+1]) {
		return spans
	}
	return append(spans, ConventionRoleSpan{
		Role:  domain.SourceStructureRoleDirection,
		Start: open,
		End:   index + 1,
	})
}

// reclamItalicParenthesis reports whether a parenthesised passage is set in
// italics: every letter or digit in it is italic or small-caps, and at least
// one is italic.
func reclamItalicParenthesis(passage []rune, styles []ConventionInlineStyle) bool {
	italic := false
	for index, r := range passage {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		if styles[index]&ConventionStyleItalic != 0 {
			italic = true
			continue
		}
		if styles[index]&ConventionStyleSmallCaps != 0 {
			continue
		}
		return false
	}
	return italic
}

// reclamOnlyDirections reports whether every letter or digit in a paragraph
// lies inside a direction span, so the paragraph is only a stage direction.
func reclamOnlyDirections(text []rune, spans []ConventionRoleSpan) bool {
	for index, r := range text {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		covered := false
		for _, span := range spans {
			if index >= span.Start && index < span.End {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}
