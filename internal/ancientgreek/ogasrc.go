package ancientgreek

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// sourceDocument is the parsed oga_src CoNLL-U file, before the citation cut.
type sourceDocument struct {
	sentences []sourceSentence
	// latin marks a document read from Opera Latina Adnotata. It selects the
	// Latin lemma, feature, spacing and part-of-speech rules; the zero value is
	// the Greek oga_src dialect.
	latin bool
}

// sourceSentence is one sentence with its source header and tokens.
type sourceSentence struct {
	source string
	sentID string
	tokens []sourceToken
}

// sourceToken is one source word or ellipsis token.
type sourceToken struct {
	id       int
	surface  string
	lemma    string
	pos      string
	postag   string
	relation string
	head     int
	citation string
	// ref is the token's own MISC reference (t_<n> for a word).
	ref string
}

// parseOgaSrc parses the single-file CoNLL-U packaging of oga_src: the three
// sentence headers (source, text, sent_id) and ten-tab token lines. It is
// strict: an unexpected comment, a token line outside a sentence, a malformed
// column count, a missing citation reference or a non-nine-character postag
// stops the import with source_malformed.
func parseOgaSrc(data []byte) (*sourceDocument, error) {
	parser := ogaSrcParser{doc: &sourceDocument{}}
	for index, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if err := parser.acceptLine(line, index+1); err != nil {
			return nil, err
		}
	}
	return parser.finish()
}

// ogaSrcParser is the line-by-line state machine of parseOgaSrc.
type ogaSrcParser struct {
	doc     *sourceDocument
	current *sourceSentence
	header  int // 0 source, 1 text, 2 sent_id, 3 tokens
}

// acceptLine feeds one line to the state machine.
func (p *ogaSrcParser) acceptLine(line string, lineNo int) error {
	if line == "" {
		return p.endSentence(lineNo)
	}
	if body, ok := strings.CutPrefix(line, "#"); ok {
		return p.acceptHeader(body, lineNo)
	}
	return p.acceptToken(line, lineNo)
}

// endSentence closes the current sentence, if any.
func (p *ogaSrcParser) endSentence(lineNo int) error {
	if p.current != nil {
		if p.header < 3 {
			return malformed(lineNo, "incomplete sentence header")
		}
		p.doc.sentences = append(p.doc.sentences, *p.current)
		p.current = nil
	}
	p.header = 0
	return nil
}

// acceptHeader advances the sentence header state. A repeated source header is
// accepted only when it is identical to the sentence's first one; the observed
// OGA dialect repeats a source on every sentence in some files.
func (p *ogaSrcParser) acceptHeader(body string, lineNo int) error {
	name, value, _ := strings.Cut(body, " = ")
	name = strings.TrimSpace(name)
	value = strings.TrimSpace(value)
	switch {
	case p.header == 0 && name == "source":
		if !recoverableSource(value) {
			return malformed(lineNo, "source header is not recoverable")
		}
		p.current = &sourceSentence{source: value}
		p.header = 1
	case p.header >= 1 && p.header <= 3 && name == "source" && p.current != nil && value == p.current.source:
	case p.header == 1 && name == "text" && value != "":
		p.header = 2
	case p.header == 2 && name == "sent_id" && value != "":
		p.current.sentID = value
		p.header = 3
	default:
		return malformed(lineNo, "unexpected comment line")
	}
	return nil
}

// recoverableSource reports whether a source header carries the author or work
// label and a citation or citation range the adapter can parse. It never
// guesses a missing one.
func recoverableSource(value string) bool {
	label, citation, ok := strings.CutLast(value, "_")
	if !ok || strings.TrimSpace(label) == "" {
		return false
	}
	return recoverableCitation(citation)
}

// recoverableCitation accepts one citation or a start-end range, the two
// header shapes the pinned oga_src dialect uses.
func recoverableCitation(value string) bool {
	start, end, isRange := strings.Cut(value, "-")
	if !isRange {
		_, ok := parseCitation(value)
		return ok
	}
	_, startOK := parseCitation(start)
	_, endOK := parseCitation(end)
	return startOK && endOK
}

// acceptToken appends one token to the current sentence.
func (p *ogaSrcParser) acceptToken(line string, lineNo int) error {
	if p.header != 3 || p.current == nil {
		return malformed(lineNo, "token line outside a sentence")
	}
	token, err := parseTokenLine(line, lineNo)
	if err != nil {
		return err
	}
	p.current.tokens = append(p.current.tokens, token)
	return nil
}

// finish closes the final sentence and returns the document.
func (p *ogaSrcParser) finish() (*sourceDocument, error) {
	if p.current != nil {
		if p.header < 3 {
			return nil, malformed(0, "incomplete sentence header")
		}
		p.doc.sentences = append(p.doc.sentences, *p.current)
	}
	if len(p.doc.sentences) == 0 {
		return nil, malformed(0, "no sentences")
	}
	return p.doc, nil
}

// malformed builds a source_malformed refusal.
func malformed(lineNo int, detail string) error {
	return &ImportError{Code: CodeMalformed, Line: lineNo, Detail: detail}
}

// parseTokenLine reads one ten-column token line.
func parseTokenLine(line string, lineNo int) (sourceToken, error) {
	columns := strings.Split(line, "\t")
	if len(columns) != 10 {
		return sourceToken{}, malformed(lineNo, "token line does not have ten columns")
	}
	id, err := strconv.Atoi(columns[0])
	if err != nil {
		return sourceToken{}, malformed(lineNo, "token id is not a number")
	}
	if columns[1] == "" {
		return sourceToken{}, malformed(lineNo, "empty surface")
	}
	if len(columns[4]) != 9 {
		return sourceToken{}, malformed(lineNo, "postag is not nine characters")
	}
	head, err := strconv.Atoi(columns[6])
	if err != nil || head < 0 {
		return sourceToken{}, malformed(lineNo, "head is not a non-negative number")
	}
	citation, ok := citationFromMisc(columns[9])
	if !ok {
		return sourceToken{}, malformed(lineNo, "missing citation reference")
	}
	return sourceToken{
		id:       id,
		surface:  columns[1],
		lemma:    columns[2],
		pos:      columns[3],
		postag:   columns[4],
		relation: columns[7],
		head:     head,
		citation: citation,
		ref:      strings.SplitN(columns[9], "|", 2)[0],
	}, nil
}

// citationFromMisc extracts the citation from an oga_src MISC field. The
// observed dialect is "<token reference>|<head reference>|ref=<abbreviation>_<citation>";
// a token whose references or citation cannot be recovered is refused rather
// than read as a different word.
func citationFromMisc(misc string) (string, bool) {
	prefix, ref, ok := strings.Cut(misc, "|ref=")
	if !ok || ref == "" || strings.Contains(ref, "|") {
		return "", false
	}
	references := strings.Split(prefix, "|")
	if len(references) != 2 || !numberedReference(references[0]) || (references[1] != "0" && !numberedReference(references[1])) {
		return "", false
	}
	_, citation, ok := strings.CutLast(ref, "_")
	if !ok || citation == "" {
		return "", false
	}
	return citation, true
}

// numberedReference reports whether value is t_<number> or e_<number>, where
// the number may use underscore-separated groups. The pinned dialect numbers
// tokens from 1; the synthesized fixtures also use 0 and grouped numbers.
func numberedReference(value string) bool {
	prefix, number, ok := strings.Cut(value, "_")
	if !ok || (prefix != "t" && prefix != "e") || number == "" {
		return false
	}
	for group := range strings.SplitSeq(number, "_") {
		if group == "" {
			return false
		}
		for _, r := range group {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

// interpretation is one versioned reading of a source document: the
// reconstructed full text, the source-neutral analyzer result and the report
// counts.
type interpretation struct {
	FullText string
	Result   analyzer.Result
	Report   ImportReport
	Sources  []SentenceSource
	// TokenCitations carries, for each sentence in Result.Sentences, every
	// kept token's own full citation in token order.
	TokenCitations [][]string
	// SpeakerLabels marks, for each sentence in Result.Sentences, whether the
	// source sentence is only a dialogue speaker's abbreviation. The Opening
	// skips them.
	SpeakerLabels []bool
}

// opening is the reconstructed text of the first sentence the unit owns that is
// not a speaker label. It reads the reconstruction interpret already produced,
// so a straight quotation in the Opening is spaced with the unit's quote parity.
// It is empty when every sentence is a speaker label or reconstructs to nothing.
func (i interpretation) opening() string {
	for index, sentence := range i.Result.Sentences {
		if index < len(i.SpeakerLabels) && i.SpeakerLabels[index] {
			continue
		}
		if strings.TrimSpace(sentence.Text) != "" {
			return sentence.Text
		}
	}
	return ""
}

// interpret cuts the source to the definition's citation range and turns it into
// one source-neutral candidate. The proper-name rule is computed per lemma over
// the whole parsed document; every other rule applies to the included tokens.
func interpret(doc *sourceDocument, definition domain.ReadingUnitDefinition, unitID string) (interpretation, error) {
	profile, err := canonicalization.For(definition.Language)
	if err != nil || doc.latin != (definition.Language == classical.LanguageLatin) {
		return interpretation{}, &ImportError{Code: CodeUnknownInterpret, Detail: "no canonicalization profile"}
	}
	start, ok := parseCitation(definition.CitationStart)
	if !ok {
		return interpretation{}, &ImportError{Code: CodeUnknownInterpret, Detail: "citation start is not a citation"}
	}
	end, ok := parseCitation(definition.CitationEnd)
	if !ok {
		return interpretation{}, &ImportError{Code: CodeUnknownInterpret, Detail: "citation end is not a citation"}
	}
	if err := validateNativePOS(doc); err != nil {
		return interpretation{}, err
	}
	names := properNameStats(doc, profile)
	state := newInterpretState(definition, unitID, doc.latin, profile)
	included, err := selectSentences(doc, start, end)
	if err != nil {
		return interpretation{}, err
	}
	spacing := measureSpacing(included)
	for index, selected := range included {
		if err := state.addSentence(index, selected, spacing, profile, names); err != nil {
			return interpretation{}, err
		}
	}
	return state.interpretation(), nil
}

// includedSentence is a parsed sentence that belongs to the unit, with the
// crossing flag the citation cut reported for it.
type includedSentence struct {
	sentence sourceSentence
	crossing bool
}

// selectSentences applies the citation cut once to the whole parsed document,
// before any sentence is rebuilt, so the unit-wide spacing pass sees exactly
// the sentences the unit will contain. It keeps the document's sentence order.
func selectSentences(doc *sourceDocument, start, end classical.Citation) ([]includedSentence, error) {
	included := make([]includedSentence, 0, len(doc.sentences))
	for _, sentence := range doc.sentences {
		if len(sentence.tokens) == 0 {
			continue
		}
		located, crossing, err := sentenceLocation(sentence, start, end)
		if err != nil {
			return nil, err
		}
		if located == locationOutside {
			continue
		}
		included = append(included, includedSentence{sentence: sentence, crossing: crossing})
	}
	return included, nil
}

// interpretState accumulates the cut, rebuilt sentences and report counts.
type interpretState struct {
	unitID         string
	dialect        sourceDialect
	full           []rune
	result         analyzer.Result
	report         ImportReport
	unmapped       map[FeatureValueCount]int
	numbered       map[string]struct{}
	hasBare        map[string]struct{}
	hasNumbered    map[string]struct{}
	sources        []SentenceSource
	tokenCitations [][]string
	// speakerLabels marks, for each appended sentence, whether it is a dialogue
	// speaker's abbreviation.
	speakerLabels []bool
}

func newInterpretState(definition domain.ReadingUnitDefinition, unitID string, latin bool, profile canonicalization.Profile) *interpretState {
	normalization := analyzer.NormalizationProfile{Name: "ancient-greek", Version: "1"}
	if latin {
		// Latin records the active profile it normalized with, so the stored
		// canonical lemma and its profile identity always agree.
		normalization = analyzer.NormalizationProfile{Name: profile.Name(), Version: profile.Version()}
	}
	return &interpretState{
		unitID:  unitID,
		dialect: dialectFor(latin),
		result: analyzer.Result{
			SchemaVersion: "1",
			Language:      definition.Language,
			Analysis: analyzer.AnalysisProvenance{
				AnalyzerName:    ImportAnalyzerName,
				AnalyzerVersion: InterpretationVersion(definition),
			},
			NormalizationProfile: normalization,
		},
		unmapped:    map[FeatureValueCount]int{},
		numbered:    map[string]struct{}{},
		hasBare:     map[string]struct{}{},
		hasNumbered: map[string]struct{}{},
	}
}

// addSentence rebuilds one sentence selected for the unit. Inclusion was
// already decided by selectSentences, before the unit-wide spacing pass ran.
// sentenceIndex is the sentence's position in the unit, which indexes the
// spacing facts measureSpacing gathered.
func (s *interpretState) addSentence(sentenceIndex int, selected includedSentence, spacing unitSpacing, profile canonicalization.Profile, names map[string]nameStat) error {
	sentence := selected.sentence
	if selected.crossing {
		s.report.Crossings = append(s.report.Crossings, SentenceCrossing{UnitKey: s.unitID, Citations: sentenceCitations(sentence)})
	}
	relative := reconstructFor(sentence, sentenceIndex, s.dialect, spacing)
	if len(s.full) > 0 {
		s.full = append(s.full, '\n')
	}
	sentenceStart := len(s.full)
	s.full = append(s.full, []rune(relative.text)...)
	syntax := newSentenceSyntax(sentence)
	unprinted, err := syntax.unprintedNodes(sentence)
	if err != nil {
		return err
	}
	tokens := make([]analyzer.Token, 0, len(relative.kept))
	properNames := 0
	for index, token := range relative.kept {
		built, mappedUPOS, err := s.buildToken(token, profile, names)
		if err != nil {
			return err
		}
		built.Head, built.HeadUnprintedNode, err = syntax.storedHead(token, uint32(index))
		if err != nil {
			return err
		}
		if mappedUPOS == domain.UPOSProperNoun {
			properNames++
		}
		//nolint:gosec // sentenceStart and the relative spans are non-negative by construction.
		built.Location = analyzer.SourceLocation{SourceDocumentID: s.unitID, StartOffset: uint64(sentenceStart + relative.spans[index][0]), EndOffset: uint64(sentenceStart + relative.spans[index][1])}
		tokens = append(tokens, built)
	}
	source := SentenceSource{SentID: sentence.sentID, TokenRefs: make([]string, len(relative.kept))}
	tokenCitations := make([]string, len(relative.kept))
	for index, token := range relative.kept {
		source.TokenRefs[index] = token.ref
		tokenCitations[index] = token.citation
	}
	s.sources = append(s.sources, source)
	s.tokenCitations = append(s.tokenCitations, tokenCitations)
	s.speakerLabels = append(s.speakerLabels, isSpeakerLabel(sentence))
	sentenceEnd := uint64(sentenceStart + len([]rune(relative.text)))
	s.result.Sentences = append(s.result.Sentences, analyzer.Sentence{
		Text:     relative.text,
		Tokens:   tokens,
		Location: analyzer.SourceLocation{SourceDocumentID: s.unitID, StartOffset: uint64(sentenceStart), EndOffset: sentenceEnd},
		// The unprinted nodes are the parse's ellipsis nodes: no text, no
		// lemma, no occurrence, only their relation and head.
		UnprintedNodes: unprinted,
		// The passage context of ADR 0101 needs every section the sentence
		// touches, so a sentence crossing 1.2.17-18 carries both.
		Citations: sentenceCitations(sentence),
	})
	s.report.Sentences++
	s.report.Tokens += len(tokens)
	s.report.EllipsisTokensSkipped += relative.ellipsis
	s.report.ProperNamesDerived += properNames
	return nil
}

// buildToken maps one source token to a source-neutral token and records its
// lemma-identity statistics.
func (s *interpretState) buildToken(token sourceToken, profile canonicalization.Profile, names map[string]nameStat) (analyzer.Token, domain.UPOS, error) {
	headword, discriminator := s.dialect.decodeLemma(token.lemma)
	canonical := profile.Canonical(headword)
	key := canonical + "\x00" + discriminator
	upos, err := mapUPOS(token.pos, token.relation, names[key].isProperName())
	if err != nil {
		return analyzer.Token{}, "", err
	}
	morphology, skipped := s.dialect.mapFeatures(token.postag)
	for _, count := range skipped {
		s.unmapped[count]++
	}
	if discriminator == "" {
		s.hasBare[canonical] = struct{}{}
	} else {
		s.numbered[key] = struct{}{}
		s.hasNumbered[canonical] = struct{}{}
	}
	return analyzer.Token{
		Surface:        token.surface,
		RawLemma:       token.lemma,
		CanonicalLemma: canonical,
		UPOS:           string(upos),
		// The source relation is stored verbatim; the run's syntax state
		// (native_agdt) says it is AGDT, never UD. buildToken's caller sets
		// the head, which needs the whole sentence.
		Dependency:           repairRelation(token.relation),
		Morphology:           morphology,
		Headword:             headword,
		LexicalDiscriminator: discriminator,
		// The source postag is stored verbatim as the token's Native tag; the
		// run's scheme (agdt) says which tagset it belongs to.
		NativeTag: token.postag,
		// The form search key is the profile key of the surface form: NFC,
		// simple lowercase, final sigma to sigma, NFC. Concordance form search
		// matches this stored key for grc, never SQL lower(), so NFD, case and
		// final-sigma variants unify while accents stay significant.
		SearchKey: profile.Canonical(token.surface),
	}, upos, nil
}

// interpretation finishes the accumulated report counts.
func (s *interpretState) interpretation() interpretation {
	s.report.NumberedLemmaTypes = len(s.numbered)
	for canonical := range s.hasBare {
		if _, ok := s.hasNumbered[canonical]; ok {
			s.report.BareLemmasWithNumberedSibling++
		}
	}
	s.report.UnmappedFeatureValues = sortedFeatureCounts(s.unmapped)
	return interpretation{
		FullText:       string(s.full),
		Result:         s.result,
		Report:         s.report,
		Sources:        s.sources,
		TokenCitations: s.tokenCitations,
		SpeakerLabels:  s.speakerLabels,
	}
}

// locationDecision is the citation-cut decision for one sentence.
type locationDecision int

const (
	locationInside locationDecision = iota
	locationOutside
)

// sentenceLocation decides whether a sentence belongs to the citation range.
// The unit that holds the sentence's first printed token owns the whole
// sentence; the returned crossing flag reports that a later token leaves the
// range. The citation of every token is still checked, so an unrecoverable
// citation can never pass unnoticed.
func sentenceLocation(sentence sourceSentence, start, end classical.Citation) (locationDecision, bool, error) {
	first := true
	insideFirst := false
	crossing := false
	for _, token := range sentence.tokens {
		citation, ok := parseCitation(token.citation)
		if !ok {
			return locationOutside, false, malformed(0, "token citation is not a citation")
		}
		inside := citationWithinRange(citation, start, end)
		if isEllipsis(token.pos) {
			continue
		}
		if first {
			first = false
			insideFirst = inside
		}
		if insideFirst && !inside {
			crossing = true
		}
	}
	if first {
		return locationOutside, false, nil
	}
	if !insideFirst {
		return locationOutside, false, nil
	}
	return locationInside, crossing, nil
}

// unitSpacing is the Reading-unit-wide spacing state: the facts the spacing
// decision needs beyond the two neighbouring tokens, gathered in one pass over
// the included sentences before any of them is rebuilt. Today it numbers and
// counts the straight ASCII quote tokens, which the Latin quote rule reads. A
// unit without straight quotes carries empty facts.
type unitSpacing struct {
	// quoteOrdinals holds, for each included sentence in unit order, the
	// 1-based ordinal of every printed token whose surface is exactly one
	// straight quote character (' or "); zero means not a straight quote. It is
	// indexed by the sentence's position in the unit and then by the token's
	// position, so numbering never depends on a source reference being unique.
	quoteOrdinals [][]int
	// quoteTotals counts each straight quote character over the whole unit.
	quoteTotals map[byte]int
	// previousQuote and nextQuote are the ordinals of the two tokens the
	// current decision is made for. reconstructFor sets them per boundary; a
	// zero ordinal means the token is not a straight quote, so a rule never
	// mistakes an untracked token for a closing quote.
	previousQuote, nextQuote int
}

// withBoundaryQuoteOrdinals returns the unit spacing with the ordinals of one
// token boundary set, so a dialect decision can pair straight quotes without
// seeing token positions.
func (s unitSpacing) withBoundaryQuoteOrdinals(previous, next int) unitSpacing {
	s.previousQuote, s.nextQuote = previous, next
	return s
}

// measureSpacing makes the one unit-wide pass: it walks the sentences the unit
// includes, in order, and records what a decision cannot learn from a pair of
// tokens alone. Ellipsis tokens are not printed and are not counted.
func measureSpacing(sentences []includedSentence) unitSpacing {
	spacing := unitSpacing{quoteOrdinals: make([][]int, len(sentences)), quoteTotals: map[byte]int{}}
	for sentenceIndex, included := range sentences {
		ordinals := make([]int, len(included.sentence.tokens))
		for tokenIndex, token := range included.sentence.tokens {
			character, ok := straightQuote(token)
			if !ok {
				continue
			}
			spacing.quoteTotals[character]++
			ordinals[tokenIndex] = spacing.quoteTotals[character]
		}
		spacing.quoteOrdinals[sentenceIndex] = ordinals
	}
	return spacing
}

// straightQuote returns the straight ASCII quote character a printed token's
// whole surface is, if any.
func straightQuote(token sourceToken) (byte, bool) {
	if isEllipsis(token.pos) || len(token.surface) != 1 {
		return 0, false
	}
	switch token.surface[0] {
	case '\'', '"':
		return token.surface[0], true
	default:
		return 0, false
	}
}

// reconstructed is one sentence's reconstructed text and the spans of its
// printed tokens, relative to that text.
type reconstructed struct {
	text     string
	kept     []sourceToken
	spans    [][2]int
	ellipsis int
}

// reconstructFor joins a sentence's printed tokens with single spaces, dropping
// ellipsis tokens and leaving out a space wherever the dialect's decision for
// the previous and next token says so. Rebuilding a whole unit passes the facts
// measureSpacing gathered and the sentence's position in that unit; a
// single-sentence caller passes the zero value and a sentence index outside the
// measured unit.
func reconstructFor(sentence sourceSentence, sentenceIndex int, dialect sourceDialect, spacing unitSpacing) reconstructed {
	kept := make([]sourceToken, 0, len(sentence.tokens))
	ordinals := make([]int, 0, len(sentence.tokens))
	ellipsis := 0
	var sentenceQuotes []int
	if sentenceIndex >= 0 && sentenceIndex < len(spacing.quoteOrdinals) {
		sentenceQuotes = spacing.quoteOrdinals[sentenceIndex]
	}
	for tokenIndex, token := range sentence.tokens {
		if isEllipsis(token.pos) {
			ellipsis++
			continue
		}
		kept = append(kept, token)
		ordinal := 0
		if tokenIndex < len(sentenceQuotes) {
			ordinal = sentenceQuotes[tokenIndex]
		}
		ordinals = append(ordinals, ordinal)
	}
	var text []rune
	spans := make([][2]int, len(kept))
	for index, token := range kept {
		if index > 0 && dialect.spaceBetween(kept[index-1], token, spacing.withBoundaryQuoteOrdinals(ordinals[index-1], ordinals[index])) {
			text = append(text, ' ')
		}
		spans[index][0] = len(text)
		text = append(text, []rune(token.surface)...)
		spans[index][1] = len(text)
	}
	return reconstructed{text: string(text), kept: kept, spans: spans, ellipsis: ellipsis}
}

// nativePOSValues are the native AGDT parts of speech oga-agdt-upos/5 maps.
// Every token in the whole parsed document is checked, including tokens outside
// the imported citation range, so an unknown value can never pass unnoticed.
var nativePOSValues = map[string]struct{}{
	"n": {}, "v": {}, "a": {}, "d": {}, "l": {}, "g": {},
	"c": {}, "r": {}, "p": {}, "m": {}, "i": {}, "u": {}, "x": {},
}

// validateNativePOS refuses the whole document when any token carries a native
// part of speech the mapping does not list.
func validateNativePOS(doc *sourceDocument) error {
	for _, sentence := range doc.sentences {
		for _, token := range sentence.tokens {
			if isEllipsis(token.pos) {
				continue
			}
			if _, ok := nativePOSValues[token.pos]; !ok && (!doc.latin || token.pos != "e") {
				return &ImportError{Code: CodeUnknownPOS, Detail: asciiValue(token.pos)}
			}
		}
	}
	return nil
}

// mapUPOS applies oga-agdt-upos/5: the native AGDT part of speech becomes a
// typed UD part of speech. An unlisted native value stops the import.
func mapUPOS(pos, relation string, properName bool) (domain.UPOS, error) {
	switch pos {
	case "n":
		if properName {
			return domain.UPOSProperNoun, nil
		}
		return domain.UPOSNoun, nil
	case "v":
		return domain.UPOSVerb, nil
	case "a":
		return domain.UPOSAdjective, nil
	case "d":
		return domain.UPOSAdverb, nil
	case "l":
		return domain.UPOSDeterminer, nil
	case "g":
		return domain.UPOSParticle, nil
	case "c":
		if relation == "AuxC" {
			return domain.UPOSSubordinatingConjunction, nil
		}
		return domain.UPOSCoordinatingConjunction, nil
	case "r":
		return domain.UPOSAdposition, nil
	case "p":
		return domain.UPOSPronoun, nil
	case "m":
		return domain.UPOSNumeral, nil
	case "i":
		return domain.UPOSInterjection, nil
	case "u":
		return domain.UPOSPunctuation, nil
	case "e":
		// Latin AGDT marks an exclamation with e.
		return domain.UPOSInterjection, nil
	case "x":
		// x marks a real token (for example a numeral), not an ellipsis; it is
		// kept and maps to UD X, which the eligible-POS set excludes.
		return domain.UPOSOther, nil
	default:
		return "", &ImportError{Code: CodeUnknownPOS, Detail: asciiValue(pos)}
	}
}

// featureSlots maps the AGDT postag positions to UD feature names. A derived
// slot reads a position another slot already reads: it adds a second UD feature
// for the same letter and never reports an unmapped value, the primary slot
// does.
var featureSlots = []struct {
	feature string
	index   int
	derived bool
}{
	{"Person", 1, false},
	{"Number", 2, false},
	{"Tense", 3, false},
	{"Aspect", 3, true},
	{"Mood", 4, false},
	{"VerbForm", 4, true},
	{"Voice", 5, false},
	{"Gender", 6, false},
	{"Case", 7, false},
	{"Degree", 8, false},
}

// featureMappings is oga-agdt-feats/2: the AGDT letter-coded value of each
// feature becomes its UD value, following the UD Ancient Greek Perseus r2.19
// feature documentation. A value with no UD counterpart is omitted and counted;
// a "-" means the category does not apply and is neither. An empty mapped value
// is deliberate: the letter is understood and carries no value for that feature
// (for example no Mood on an infinitive or participle, no Aspect on a present).
//
// The perfect (r) is Tense=Past with Aspect=Perf and the future perfect (t) is
// Tense=Fut with Aspect=Perf, as Perseus annotates them; the imperfect keeps its
// Tense and adds Aspect=Imp.
var featureMappings = map[string]map[byte]string{
	"Person":   {'1': "1", '2': "2", '3': "3"},
	"Number":   {'s': "Sing", 'p': "Plur", 'd': "Dual"},
	"Tense":    {'p': "Pres", 'i': "Imp", 'f': "Fut", 'l': "Pqp", 'a': "Past", 'r': "Past", 't': "Fut"},
	"Aspect":   {'p': "", 'i': "Imp", 'f': "", 'l': "", 'a': "", 'r': "Perf", 't': "Perf"},
	"Mood":     {'i': "Ind", 's': "Sub", 'o': "Opt", 'm': "Imp", 'n': "", 'p': ""},
	"VerbForm": {'i': "Fin", 's': "Fin", 'o': "Fin", 'm': "Fin", 'n': "Inf", 'p': "Part"},
	"Voice":    {'a': "Act", 'p': "Pass", 'm': "Mid", 'e': "Mid"},
	"Gender":   {'m': "Masc", 'f': "Fem", 'n': "Neut", 'c': "Fem,Masc"},
	"Case":     {'n': "Nom", 'g': "Gen", 'd': "Dat", 'a': "Acc", 'v': "Voc", 'l': "Loc"},
	"Degree":   {'c': "Cmp", 's': "Sup"},
}

// mapFeatures maps one token's postag to UD FEATS and reports every value the
// mapping leaves out.
func mapFeatures(postag string) (map[string]string, []FeatureValueCount) {
	return mapFeaturesWith(postag, featureMappings)
}

// mapFeaturesWith is mapFeatures over an explicit value mapping.
func mapFeaturesWith(postag string, mappings map[string]map[byte]string) (map[string]string, []FeatureValueCount) {
	morphology := map[string]string{}
	var unmapped []FeatureValueCount
	for _, slot := range featureSlots {
		value := postag[slot.index]
		if value == '-' {
			continue
		}
		mapped, ok := mappings[slot.feature][value]
		switch {
		case ok && mapped != "":
			morphology[slot.feature] = mapped
		case ok || slot.derived:
		default:
			unmapped = append(unmapped, FeatureValueCount{Feature: slot.feature, Value: asciiValue(string(value))})
		}
	}
	return morphology, unmapped
}

// decodeLemma splits a trailing homograph number off a source lemma. The
// headword keeps the diacritics; the number becomes the morpheus discriminator.
func decodeLemma(lemma string) (headword, discriminator string) {
	index := len(lemma)
	for index > 0 && lemma[index-1] >= '0' && lemma[index-1] <= '9' {
		index--
	}
	if index == len(lemma) || index == 0 {
		return lemma, ""
	}
	return lemma[:index], "morpheus:" + lemma[index:]
}

// isEllipsis reports whether a native part of speech marks an elliptical node.
// The OGA dialect uses "-" for an elliptical node; native POS "x" is a real
// token and must never be dropped as ellipsis.
func isEllipsis(pos string) bool {
	return pos == "-"
}

// greekSpaceBetween keeps the Greek punctuation rule: no space before a mark
// the source writes attached to the preceding word, no space inside a bracket
// or curly quote, and no space after the split first letter of a crasis. The
// unit-wide spacing facts are not read by a Greek rule.
func greekSpaceBetween(previous, next sourceToken, _ unitSpacing) bool {
	if splitCrasis(previous) {
		return false
	}
	if closesUp(previous, next) {
		return false
	}
	return !noSpaceBefore(next.surface)
}

// splitCrasis reports whether a printed token's whole surface is the first
// letter of a Greek crasis, which the pinned source splits from the rest of the
// word and leaves without its coronis. The token keeps its own lemma and span;
// only the space after it goes (#3401). A sentence never crosses this rule,
// because reconstructFor rebuilds one sentence at a time.
func splitCrasis(token sourceToken) bool {
	return token.surface == "τ" || token.surface == "κ"
}

// closesUp reports whether the rebuilt sentence puts no space between the
// previous and next printed token because a bracket or curly quote closes up
// against its neighbour: no space after an opening mark and no space before a
// closing one. Both classical dialects share the rule (#3393). A token's whole
// surface is not required: a mark attached to a word is still a boundary.
func closesUp(previous, next sourceToken) bool {
	last, _ := utf8.DecodeLastRuneInString(previous.surface)
	if strings.ContainsRune("([‘“", last) {
		return true
	}
	first, _ := utf8.DecodeRuneInString(next.surface)
	return strings.ContainsRune(")]’”", first)
}

// noSpaceBefore reports whether a token whose surface starts with rune must not
// be preceded by a space in the reconstructed sentence text.
func noSpaceBefore(surface string) bool {
	first, _ := utf8.DecodeRuneInString(surface)
	switch first {
	case ',', '.', ';', '\u00b7', '\u037e', '\u0387':
		return true
	default:
		return false
	}
}

// capitalized reports whether a surface begins with an uppercase letter.
func capitalized(surface string) bool {
	first, _ := utf8.DecodeRuneInString(surface)
	return unicode.IsUpper(first)
}

// nameStat records one lemma identity's capitalization over the whole document.
type nameStat struct {
	total, initial, initialCap, nonInitial, nonInitialCap int
}

// isProperName applies the proper-name rule, which errs toward PROPN.
func (s nameStat) isProperName() bool {
	if s.nonInitial > 0 && s.nonInitialCap*2 >= s.nonInitial {
		return true
	}
	return s.total > 0 && s.initial == s.total && s.initialCap == s.total
}

// properNameStats computes, per canonical lemma identity, the capitalization a
// noun shows over the whole document, whether or not the token is in the
// imported range.
func properNameStats(doc *sourceDocument, profile canonicalization.Profile) map[string]nameStat {
	stats := map[string]nameStat{}
	for _, sentence := range doc.sentences {
		first := firstKeptIndex(sentence)
		for index, token := range sentence.tokens {
			if token.pos != "n" {
				continue
			}
			headword, discriminator := dialectFor(doc.latin).decodeLemma(token.lemma)
			key := profile.Canonical(headword) + "\x00" + discriminator
			recordName(stats, key, index == first, capitalized(token.surface))
		}
	}
	return stats
}

// firstKeptIndex is the index of a sentence's first printed token, or -1.
func firstKeptIndex(sentence sourceSentence) int {
	for index, token := range sentence.tokens {
		if !isEllipsis(token.pos) {
			return index
		}
	}
	return -1
}

// recordName counts one noun occurrence toward its identity's name statistics.
func recordName(stats map[string]nameStat, key string, sentenceInitial, capitalized bool) {
	stat := stats[key]
	stat.total++
	if sentenceInitial {
		stat.initial++
		if capitalized {
			stat.initialCap++
		}
	} else {
		stat.nonInitial++
		if capitalized {
			stat.nonInitialCap++
		}
	}
	stats[key] = stat
}

// sentenceCitations returns every distinct cited section a source sentence
// touches, in citation order. A sentence crossing 1.2.17-18 carries both.
func sentenceCitations(sentence sourceSentence) []string {
	seen := make(map[string]struct{}, len(sentence.tokens))
	citations := make([]string, 0, len(sentence.tokens))
	for _, token := range sentence.tokens {
		if token.citation == "" {
			continue
		}
		if _, duplicate := seen[token.citation]; duplicate {
			continue
		}
		seen[token.citation] = struct{}{}
		citations = append(citations, token.citation)
	}
	sort.SliceStable(citations, func(i, j int) bool {
		left, leftOK := parseCitation(citations[i])
		right, rightOK := parseCitation(citations[j])
		if !leftOK || !rightOK {
			return citations[i] < citations[j]
		}
		return compareCitation(left, right) < 0
	})
	return citations
}

// parseCitation parses a Citation with the shared classical grammar.
func parseCitation(value string) (classical.Citation, bool) { return classical.ParseCitation(value) }

// citationWithinRange reports whether citation lies inside an inclusive
// citation range.
func citationWithinRange(citation, start, end classical.Citation) bool {
	return citation.Within(start, end)
}

// compareCitation compares two Citations component-wise.
func compareCitation(a, b classical.Citation) int { return a.Compare(b) }

// sortedFeatureCounts turns the unmapped-value tally into a sorted slice.
func sortedFeatureCounts(counts map[FeatureValueCount]int) []FeatureValueCount {
	out := make([]FeatureValueCount, 0, len(counts))
	for item, count := range counts {
		item.Count = count
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Feature != out[j].Feature {
			return out[i].Feature < out[j].Feature
		}
		return out[i].Value < out[j].Value
	})
	return out
}

// asciiValue keeps only an ASCII value, so no source text can reach a report or
// a log through an error detail.
func asciiValue(value string) string {
	if value == "" {
		return "empty"
	}
	for _, r := range value {
		if r > unicode.MaxASCII || !unicode.IsGraphic(r) {
			return "non-ascii"
		}
	}
	return value
}

// validate checks that the interpretation is self-consistent: sentence bounds
// slice the full text exactly, token spans sit inside their sentence, and no two
// tokens share a span.
func (i interpretation) validate() error {
	runes := []rune(i.FullText)
	for index, sentence := range i.Result.Sentences {
		if err := validateSentence(index, sentence, runes); err != nil {
			return err
		}
	}
	return nil
}

// validateSentence checks one sentence's span and each of its tokens.
func validateSentence(index int, sentence analyzer.Sentence, runes []rune) error {
	//nolint:gosec // offsets are small and non-negative; the bounds check below rejects the rest.
	start, end := int(sentence.Location.StartOffset), int(sentence.Location.EndOffset)
	if start < 0 || end < start || end > len(runes) {
		return fmt.Errorf("ancientgreek: import produced an invalid sentence span %d", index)
	}
	if string(runes[start:end]) != sentence.Text {
		return fmt.Errorf("ancientgreek: import sentence %d does not match its span", index)
	}
	last := start
	for _, token := range sentence.Tokens {
		//nolint:gosec // offsets are small and non-negative; the bounds check below rejects the rest.
		tokenStart, tokenEnd := int(token.Location.StartOffset), int(token.Location.EndOffset)
		if tokenStart < start || tokenEnd <= tokenStart || tokenEnd > end {
			return fmt.Errorf("ancientgreek: import token span leaves its sentence %d", index)
		}
		if string(runes[tokenStart:tokenEnd]) != token.Surface {
			return fmt.Errorf("ancientgreek: import token surface disagrees with its span %d", index)
		}
		if tokenStart < last {
			return fmt.Errorf("ancientgreek: import tokens share a span %d", index)
		}
		last = tokenEnd
	}
	return nil
}
