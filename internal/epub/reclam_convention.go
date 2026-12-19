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
// edition's stylesheet and content documents; version 2 declares the title,
// copyright, contents and edition-note classes Ancillary text (ADR 0203 §5);
// version 3 resolves a parenthesised italic stage direction, and a speaker
// label containing one, the same whether it fits on one source line or runs
// over consecutive lines of the same line group. The tables below are fixed in
// code and CSS is never read at runtime (ADR 0200 §6).
var reclamConventionIdentity = MarkupConventionIdentity{Identity: "reclam", Version: 3}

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

// reclamAncillaryClasses are the paragraph classes that declare an Ancillary
// unit under the Reclam convention (ADR 0203 §2). Their block behaviour in
// reclamParagraphClasses is unchanged.
var reclamAncillaryClasses = map[string]bool{
	"b2_Autor":        true, //nolint:misspell // Reclam stylesheet class name
	"b2_Titel":        true,
	"b2_Untertitel":   true,
	"b2_Verlagszeile": true,
	"copyright":       true,
	"copyright1":      true,
	"b2_toc":          true,
	"b2_toc1":         true,
	"b2_tocx":         true,
	"b2_tocxh":        true,
	"b1_noindent1":    true,
	"b1_noindent2":    true,
	"b2_noindent1":    true,
	"b2_noindent2":    true,
}

// reclamMarkupConvention is the registered producer convention for the Reclam
// Faust I and II markup.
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

// AncillaryClass marks exactly the Reclam paragraph classes that declare
// title, copyright, contents and edition-note matter Ancillary text.
func (reclamMarkupConvention) AncillaryClass(class string) bool {
	return reclamAncillaryClasses[class]
}

// Apparatus marks the base skipped elements and Reclam's printed verse numbers
// in paragraphs; neither contributes text.
func (reclamMarkupConvention) Apparatus(element ConventionElement) bool {
	if isSkippedElement(element.Tag) {
		return true
	}
	if element.Tag != "p" {
		return false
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
		if len(element.Classes) == 0 {
			return BlockDecision{Boundary: BoundaryTransparent}, true
		}
		return BlockDecision{Boundary: BoundaryStandaloneGroup}, true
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

// Inline establishes no role; stage directions and speaker labels are
// content-dependent and resolved in ResolveBlock.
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
// paragraph or a passage spanning consecutive line-continuation paragraphs of
// one line group. A parenthesised passage set in italics is a stage direction,
// wherever it sits in the line, and may run over a source line break; italics
// without parentheses carry no role, and small-caps names inside a direction
// are part of it. A speaker label is the small-caps name opening a speech
// paragraph, from an optional opening '[' to the closing period, including an
// intervening parenthesised italic direction; a paragraph that opens with a
// label starts a line group, and the whitespace after the label is left as it
// is. A paragraph that is only a stage direction is a line group of its own. An
// unclosed parenthesis reports Continues so the extractor waits for a later
// line of the group; if the group ends first it gets no role.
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
	continues := reclamHasOpenParenthesis(block.Text)
	if !hasLabel && len(directions) == 0 && !continues {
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
		Continues:  continues,
	}
}

// reclamLabelToken is the last label-notation token reclamSpeakerLabel read.
type reclamLabelToken int

const (
	reclamLabelNone reclamLabelToken = iota
	reclamLabelName
	reclamLabelNumber
	reclamLabelDirection
	reclamLabelConnector
	reclamLabelTerminalConnector
)

// reclamSpeakerLabel matches a speaker label opening a speech paragraph: an
// optional opening '[' and small-caps name, then connector words, commas,
// numerals or parenthesised directions through the closing period. A period
// inside the closing parenthesis also ends the label at that parenthesis.
// Small caps elsewhere, text before the opening and a paragraph not closed by a
// period never form a label.
func reclamSpeakerLabel(text []rune, styles []ConventionInlineStyle) (ConventionRoleSpan, bool) {
	nameStart := 0
	if len(text) > 0 && text[0] == '[' {
		nameStart = 1
	}
	if !reclamSmallCapsLetter(text, styles, nameStart) {
		return ConventionRoleSpan{}, false
	}
	scanner := reclamLabelScanner{text: text, styles: styles, cursor: nameStart}
	end, ok := scanner.scan()
	if !ok {
		return ConventionRoleSpan{}, false
	}
	return ConventionRoleSpan{
		Role:  domain.SourceStructureRoleSpeaker,
		Start: 0,
		End:   end,
	}, true
}

// reclamSmallCapsLetter reports whether the rune at index is a letter in the
// small-caps style.
func reclamSmallCapsLetter(text []rune, styles []ConventionInlineStyle, index int) bool {
	return index < len(text) && index < len(styles) &&
		styles[index]&ConventionStyleSmallCaps != 0 && unicode.IsLetter(text[index])
}

// reclamLabelScanner walks a speaker label's tokens from its opening name.
type reclamLabelScanner struct {
	text   []rune
	styles []ConventionInlineStyle
	cursor int
	last   reclamLabelToken
}

// scan consumes tokens until the closing period or closing parenthesis, returning
// the label's end offset.
func (s *reclamLabelScanner) scan() (int, bool) {
	for {
		if s.hasSmallCaps() {
			consumed, ok := s.scanSmallCaps()
			if !ok {
				return 0, false
			}
			if consumed {
				continue
			}
		}
		end, ok := s.scanSymbol()
		if end > 0 {
			return end, true
		}
		if !ok {
			return 0, false
		}
	}
}

func (s *reclamLabelScanner) hasSmallCaps() bool {
	return s.cursor < len(s.text) && s.cursor < len(s.styles) &&
		s.styles[s.cursor]&ConventionStyleSmallCaps != 0
}

// scanSmallCaps consumes one small-caps run. It reports consumed=false without
// failure when the styled rune is a delimiter the symbol scanner handles.
func (s *reclamLabelScanner) scanSmallCaps() (bool, bool) {
	start := s.cursor
	hasLetter := false
	for s.cursor < len(s.text) && s.cursor < len(s.styles) &&
		s.styles[s.cursor]&ConventionStyleSmallCaps != 0 {
		r := s.text[s.cursor]
		if r == '.' || r == '(' || r == ')' || r == '!' || r == '?' || r == ';' || r == ':' || r == '\n' {
			break
		}
		if unicode.IsLetter(r) {
			hasLetter = true
		}
		s.cursor++
	}
	if s.cursor == start {
		return false, true
	}
	if !hasLetter {
		return false, false
	}
	s.last = reclamLabelName
	return true, true
}

// scanSymbol consumes one non-small-caps token: whitespace, a comma, a numeral,
// a connector word, a parenthesised direction, or the closing period. It returns
// a positive end offset when the label closes.
func (s *reclamLabelScanner) scanSymbol() (int, bool) {
	if s.cursor >= len(s.text) {
		return 0, false
	}
	r := s.text[s.cursor]
	switch {
	case r == '\n':
		return 0, false
	case unicode.IsSpace(r):
		s.cursor++
		return 0, true
	case r == '.':
		if s.last != reclamLabelName && s.last != reclamLabelNumber &&
			s.last != reclamLabelDirection && s.last != reclamLabelTerminalConnector {
			return 0, false
		}
		return s.cursor + 1, true
	case r == ',':
		s.last = reclamLabelConnector
		s.cursor++
		return 0, true
	case r >= '0' && r <= '9':
		s.scanNumber()
		return 0, true
	case r == '(':
		return s.scanParenthesis()
	case unicode.IsLower(r):
		if !s.scanConnector() {
			return 0, false
		}
		return 0, true
	default:
		return 0, false
	}
}

func (s *reclamLabelScanner) scanNumber() {
	for s.cursor < len(s.text) && s.text[s.cursor] >= '0' && s.text[s.cursor] <= '9' {
		s.cursor++
	}
	s.last = reclamLabelNumber
}

// scanParenthesis consumes a balanced parenthesised italic direction. A period
// at the end of the passage ends the label at the closing parenthesis. It
// returns a positive end offset when that closes the label.
func (s *reclamLabelScanner) scanParenthesis() (int, bool) {
	closeParen := reclamMatchingParenthesis(s.text, s.cursor)
	if closeParen < 0 || closeParen >= len(s.styles) {
		return 0, false
	}
	if !reclamItalicParenthesis(s.text[s.cursor:closeParen+1], s.styles[s.cursor:closeParen+1]) {
		return 0, false
	}
	innerPeriod := closeParen > s.cursor+1 && s.text[closeParen-1] == '.'
	s.cursor = closeParen + 1
	if innerPeriod {
		next := s.cursor
		for next < len(s.text) && unicode.IsSpace(s.text[next]) && s.text[next] != '\n' {
			next++
		}
		if next < len(s.text) && s.text[next] == '.' {
			s.cursor = next + 1
		}
		return s.cursor, true
	}
	s.last = reclamLabelDirection
	return 0, true
}

func (s *reclamLabelScanner) scanConnector() bool {
	start := s.cursor
	for s.cursor < len(s.text) && unicode.IsLower(s.text[s.cursor]) {
		s.cursor++
	}
	switch string(s.text[start:s.cursor]) {
	case "und", "sonst":
		s.last = reclamLabelConnector
		return true
	case "genannt":
		s.last = reclamLabelTerminalConnector
		return true
	default:
		return false
	}
}

// reclamMatchingParenthesis returns the index of the parenthesis closing the
// one at open, or -1 when the passage is unclosed. A passage may span source
// line breaks in the same line group.
func reclamMatchingParenthesis(text []rune, open int) int {
	depth := 0
	for index := open; index < len(text); index++ {
		switch text[index] {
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

// reclamHasOpenParenthesis reports whether text ends with a parenthesis still
// open, so a passage may continue on the next source line.
func reclamHasOpenParenthesis(text []rune) bool {
	depth := 0
	for _, r := range text {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
	}
	return depth > 0
}

// reclamDirectionSpans returns each balanced parenthesised passage whose
// letters are italic or small-caps and include at least one italic rune.
// Parentheses may open outside the italic element and a passage may cross
// source line breaks. An unclosed parenthesis carries no role and scanning
// continues after it.
func reclamDirectionSpans(text []rune, styles []ConventionInlineStyle) []ConventionRoleSpan {
	var spans []ConventionRoleSpan
	for index := 0; index < len(text); {
		if text[index] != '(' {
			index++
			continue
		}
		closeParen := reclamMatchingParenthesis(text, index)
		if closeParen < 0 {
			index++
			continue
		}
		if reclamItalicParenthesis(text[index:closeParen+1], styles[index:closeParen+1]) {
			spans = append(spans, ConventionRoleSpan{
				Role:  domain.SourceStructureRoleDirection,
				Start: index,
				End:   closeParen + 1,
			})
		}
		index = closeParen + 1
	}
	return spans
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
