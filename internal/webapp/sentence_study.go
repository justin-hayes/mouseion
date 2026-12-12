package webapp

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/syntax"
	"github.com/justin-hayes/mouseion/internal/syntax/agdt"
)

// sentenceStudyLine is one sentence's source-word-aligned morphology line. The
// reader validates the sentence against its authoritative source slice and
// aligns an analyzed word only when the word's stored span is safe, following
// the accepted source-token evidence contract (§6). It never reconstructs the
// sentence from word surfaces.
type sentenceStudyLine struct {
	Segments []sentenceStudySegment
	// WholeLineFallback reports that the sentence bounds could not be trusted,
	// so no word is aligned: the line is withheld and its explanation says why.
	WholeLineFallback bool
	// Degraded reports that at least one analyzed word could not be aligned
	// locally; its source region is shown unannotated.
	Degraded bool
	// DegradedRegions lists the distinct source regions of words that degraded
	// locally, so the note can point the learner at them.
	DegradedRegions []string
	// HasAlternatives reports that at least one label joins analyzer-supplied
	// alternatives with a slash.
	HasAlternatives bool
	// HasUnannotated reports that at least one aligned word carried no core
	// grammatical features.
	HasUnannotated bool
}

// sentenceStudySegment is one run of the morphology line: either an aligned
// analyzed word, or an unaligned run of the exact source text.
type sentenceStudySegment struct {
	// Word is set for a run covered by one safely aligned analyzed word.
	Word *sentenceStudyWord
	// Multiword is set for a run covered by one Multiword token: its written form
	// shown once, with its words beneath.
	Multiword *sentenceStudyMultiword
	// Text is the exact source slice for an unaligned run.
	Text string
}

// sentenceStudyMultiword is one written token (zum) with the words it expands
// to (zu, dem), each with its own labels.
type sentenceStudyMultiword struct {
	Text   string
	Target bool
	Words  []sentenceStudyWord
}

// sentenceStudyGroup is a Multiword token whose written form verifies against
// the source slice at its span, with the indexes of its words.
type sentenceStudyGroup struct {
	start, end int64
	text       string
	members    []int
}

// sentenceStudyWord is a single aligned source word with the labels stacked
// beneath it.
type sentenceStudyWord struct {
	Text   string
	Target bool
	Labels []sentenceStudyLabel
}

// sentenceStudyLabel is one position of a word's label sequence. Its
// alternatives are joined with a slash, each with its own abbreviation and
// plain-English expansion; the line never chooses between them.
type sentenceStudyLabel struct {
	Parts []sentenceStudyLabelPart
}

type sentenceStudyLabelPart struct {
	Abbreviation, Expansion string
}

// sentenceStudySource is the validated authoritative slice of the immutable
// unit text that one sentence occupies, in half-open Unicode code points.
type sentenceStudySource struct {
	runes      []rune
	start, end int64
}

// trusts reports whether the stored sentence bounds are a valid range into the
// immutable unit text whose slice exactly equals the stored sentence.
func (source sentenceStudySource) trusts(sentenceText string) bool {
	return source.start >= 0 && source.end >= source.start && source.end <= int64(len(source.runes)) &&
		source.slice(source.start, source.end) == sentenceText
}

// contains reports whether [start, end) is a valid non-empty range inside this
// source slice.
func (source sentenceStudySource) contains(start, end int64) bool {
	return start >= source.start && end <= source.end && end > start
}

func (source sentenceStudySource) slice(start, end int64) string {
	return string(source.runes[start:end])
}

// alignSentenceStudy validates the sentence against its authoritative source
// slice and aligns each safely attributable word. A sentence whose bounds do
// not match the immutable unit text degrades to whole-line fallback; a word
// whose span is invalid, overlaps a sibling, or disagrees with the source slice
// degrades locally while its neighbours stay annotated.
func alignSentenceStudy(study domain.SentenceStudy) sentenceStudyLine {
	source := sentenceStudySource{runes: []rune(study.UnitText), start: study.SentenceStartOffset, end: study.SentenceEndOffset}
	if !source.trusts(study.SentenceText) {
		return sentenceStudyLine{WholeLineFallback: true}
	}

	alignments := sentenceStudyAlignments(study.Tokens, source)
	groups := sentenceStudyMultiwordGroups(study, source, alignments)
	line := sentenceStudyLine{Segments: sentenceStudySegments(study, source, alignments, groups)}
	sentenceStudyFlags(&line, study.Tokens, alignments, source)
	return line
}

// sentenceStudyAlignment is one token's decided alignment: the source sub-span
// it may claim as an aligned word unit, and whether it may be aligned at all.
type sentenceStudyAlignment struct {
	start, end int64
	safe       bool
	// grouped reports that the token is a word of a verified Multiword token,
	// which shows it instead; it neither aligns alone nor degrades.
	grouped bool
}

// sentenceStudyFlags records the subtle states the view reacts to: unannotated
// words, slash alternatives, and which words degraded locally.
func sentenceStudyFlags(line *sentenceStudyLine, tokens []domain.SentenceStudyToken, alignments []sentenceStudyAlignment, source sentenceStudySource) {
	sentenceStudyWordFlags(line)
	sentenceStudyDegraded(line, tokens, alignments, source)
}

func sentenceStudyWordFlags(line *sentenceStudyLine) {
	for _, segment := range line.Segments {
		for _, word := range segment.words() {
			if len(word.Labels) == 0 {
				line.HasUnannotated = true
			}
			for _, label := range word.Labels {
				if len(label.Parts) > 1 {
					line.HasAlternatives = true
				}
			}
		}
	}
}

// words lists the aligned words a segment carries: its one word, or the words
// of its Multiword token.
func (segment sentenceStudySegment) words() []sentenceStudyWord {
	switch {
	case segment.Word != nil:
		return []sentenceStudyWord{*segment.Word}
	case segment.Multiword != nil:
		return segment.Multiword.Words
	}
	return nil
}

func sentenceStudyDegraded(line *sentenceStudyLine, tokens []domain.SentenceStudyToken, alignments []sentenceStudyAlignment, source sentenceStudySource) {
	seen := make(map[string]struct{})
	for index, alignment := range alignments {
		if alignment.safe || alignment.grouped || !sentenceStudyTokenIsWord(tokens[index]) {
			continue
		}
		line.Degraded = true
		if region := sentenceStudyDegradedRegion(tokens[index], source); region != "" {
			if _, ok := seen[region]; !ok {
				seen[region] = struct{}{}
				line.DegradedRegions = append(line.DegradedRegions, region)
			}
		}
	}
}

// sentenceStudyAlignments decides every token's alignment (see
// sentenceStudyTokenAlignment), then clears any safe token whose stored span
// overlaps an in-bounds sibling. The overlap test considers every in-bounds
// sibling, safe or not, on the stored spans, so a shared legacy span (a
// contraction and its words) never lets one word claim the region while the
// other silently disappears.
func sentenceStudyAlignments(tokens []domain.SentenceStudyToken, source sentenceStudySource) []sentenceStudyAlignment {
	alignments := make([]sentenceStudyAlignment, len(tokens))
	for index, token := range tokens {
		alignments[index] = sentenceStudyTokenAlignment(token, source)
	}
	for index := range alignments {
		if !alignments[index].safe {
			continue
		}
		for other := range tokens {
			if index == other || !source.contains(tokens[other].StartOffset, tokens[other].EndOffset) {
				continue
			}
			if sentenceStudySpansOverlap(tokens[index], tokens[other]) {
				alignments[index].safe = false
				break
			}
		}
	}
	return alignments
}

// sentenceStudySegments walks the trusted source range, emitting an aligned word
// for every safe span and the exact source text for everything else, so the
// sentence is never reconstructed from word surfaces. A word whose span covers
// stripped edge decoration emits the trimmed word unit and the stripped edges as
// plain source text.
func sentenceStudySegments(study domain.SentenceStudy, source sentenceStudySource, alignments []sentenceStudyAlignment, groups []sentenceStudyGroup) []sentenceStudySegment {
	// A unit is one safe word (group < 0) or one verified Multiword token.
	type unit struct {
		start, end int64
		index      int
		group      int
	}
	units := make([]unit, 0, len(study.Tokens))
	for index := range alignments {
		if alignments[index].safe {
			units = append(units, unit{alignments[index].start, alignments[index].end, index, -1})
		}
	}
	for group := range groups {
		units = append(units, unit{groups[group].start, groups[group].end, 0, group})
	}
	slices.SortStableFunc(units, func(a, b unit) int { return int(a.start - b.start) })

	segments := make([]sentenceStudySegment, 0, 2*len(units)+1)
	cursor := source.start
	for _, u := range units {
		if u.start < cursor {
			continue // Defensive: a safe span never reorders the source.
		}
		if u.start > cursor {
			segments = append(segments, sentenceStudySegment{Text: source.slice(cursor, u.start)})
		}
		if u.group >= 0 {
			segments = append(segments, sentenceStudyMultiwordSegment(study, groups[u.group]))
		} else {
			segments = append(segments, sentenceStudyWordSegment(study, study.Tokens[u.index], alignments[u.index], source))
		}
		cursor = u.end
	}
	if cursor < source.end {
		segments = append(segments, sentenceStudySegment{Text: source.slice(cursor, source.end)})
	}
	return segments
}

// sentenceStudyMultiwordGroups finds the Multiword tokens that can be shown as
// one unit: the written form equals the source slice at its span, the words are
// stored tokens of the sentence, and neither another group nor a word outside
// the group overlaps the span. It marks their words grouped in alignments. Any
// other Multiword token is ignored, so its words degrade as before.
func sentenceStudyMultiwordGroups(study domain.SentenceStudy, source sentenceStudySource, alignments []sentenceStudyAlignment) []sentenceStudyGroup {
	var groups []sentenceStudyGroup
	for _, multiword := range study.MultiwordTokens {
		if !source.contains(multiword.StartOffset, multiword.EndOffset) || source.slice(multiword.StartOffset, multiword.EndOffset) != multiword.WrittenForm {
			continue
		}
		var members []int
		for index, token := range study.Tokens {
			if token.Ordinal >= multiword.FirstWord && token.Ordinal <= multiword.LastWord {
				members = append(members, index)
			}
		}
		if len(members) == 0 || sentenceStudyGroupConflicts(study, members, multiword, groups) {
			continue
		}
		for _, index := range members {
			alignments[index].grouped = true
			alignments[index].safe = false
		}
		groups = append(groups, sentenceStudyGroup{start: multiword.StartOffset, end: multiword.EndOffset, text: multiword.WrittenForm, members: members})
	}
	return groups
}

// sentenceStudyGroupConflicts reports whether a Multiword token's span is taken
// by an earlier group or by a stored word that is not one of its own.
func sentenceStudyGroupConflicts(study domain.SentenceStudy, members []int, multiword domain.SentenceStudyMultiwordToken, groups []sentenceStudyGroup) bool {
	for _, group := range groups {
		if multiword.StartOffset < group.end && group.start < multiword.EndOffset {
			return true
		}
	}
	for index, token := range study.Tokens {
		if slices.Contains(members, index) {
			continue
		}
		if token.StartOffset < multiword.EndOffset && multiword.StartOffset < token.EndOffset {
			return true
		}
	}
	return false
}

// sentenceStudyMultiwordSegment shows a Multiword token's written form once,
// with each of its words, and their own labels, beneath it.
func sentenceStudyMultiwordSegment(study domain.SentenceStudy, group sentenceStudyGroup) sentenceStudySegment {
	multiword := &sentenceStudyMultiword{Text: group.text}
	for _, index := range group.members {
		token := study.Tokens[index]
		target := sentenceStudyEmphasised(study, token.Ordinal)
		multiword.Target = multiword.Target || target
		multiword.Words = append(multiword.Words, sentenceStudyWord{
			Text: token.Surface, Target: target, Labels: sentenceStudyCoreLabels(token.Morphology),
		})
	}
	return sentenceStudySegment{Multiword: multiword}
}

// sentenceStudyLineRow is one authorial source line of the morphology line.
// Every row is rendered at every width; a row that wraps on a narrow viewport
// hangs indented so a soft wrap never looks like a source break.
type sentenceStudyLineRow struct {
	Segments []sentenceStudySegment
}

// sentenceStudyRows splits the aligned morphology line into authorial source
// line rows. A plain source run may carry a break; an aligned word never spans
// one. Empty rows are retained so a gap between lines is never repaired away.
func sentenceStudyRows(line sentenceStudyLine) []sentenceStudyLineRow {
	rows := []sentenceStudyLineRow{{}}
	for _, segment := range line.Segments {
		if segment.Word != nil || segment.Multiword != nil {
			rows[len(rows)-1].Segments = append(rows[len(rows)-1].Segments, segment)
			continue
		}
		parts := strings.Split(segment.Text, "\n")
		for index, part := range parts {
			if index > 0 {
				rows = append(rows, sentenceStudyLineRow{})
			}
			if part == "" {
				continue
			}
			rows[len(rows)-1].Segments = append(rows[len(rows)-1].Segments, sentenceStudySegment{Text: part})
		}
	}
	return rows
}

// sentenceStudyLineEndOrdinals names the analyzed tokens that end a source line
// while the sentence continues. The complete text alternative notes the break
// after that token, so it never invents a word for an unaligned gap. A
// whole-line fallback has no trustworthy source bounds and returns no notes.
func sentenceStudyLineEndOrdinals(study domain.SentenceStudy, line sentenceStudyLine) map[int64]bool {
	if line.WholeLineFallback || len(study.Tokens) == 0 || !strings.Contains(study.SentenceText, "\n") {
		return nil
	}
	runes := []rune(study.UnitText)
	ends := make(map[int64]bool)
	var lastWord int64
	hasWord := false
	for index, token := range study.Tokens {
		if !sentenceStudyTokenInUnit(token, len(runes)) {
			continue
		}
		if sentenceStudyTokenIsWord(token) {
			lastWord, hasWord = token.Ordinal, true
		}
		if sentenceStudyBreakFollows(study, runes, index) {
			if hasWord {
				ends[lastWord] = true
			}
			hasWord = false
		}
	}
	if len(ends) == 0 {
		return nil
	}
	return ends
}

// sentenceStudyTokenInUnit reports whether a stored token span is a valid,
// non-empty range inside the unit text.
func sentenceStudyTokenInUnit(token domain.SentenceStudyToken, length int) bool {
	return token.StartOffset >= 0 && token.EndOffset > token.StartOffset && token.EndOffset <= int64(length)
}

// sentenceStudyBreakFollows reports whether a source line break separates the
// token from the next token or the end of the sentence.
func sentenceStudyBreakFollows(study domain.SentenceStudy, runes []rune, index int) bool {
	token := study.Tokens[index]
	next := study.SentenceEndOffset
	if index+1 < len(study.Tokens) {
		next = study.Tokens[index+1].StartOffset
	}
	if next <= token.EndOffset || next > int64(len(runes)) {
		return false
	}
	return strings.Contains(string(runes[token.EndOffset:next]), "\n")
}

// sentenceStudyWordSegment builds one aligned unit over its decided sub-span.
// Punctuation and symbols cover source text but carry no grammatical features,
// so they stay plain.
func sentenceStudyWordSegment(study domain.SentenceStudy, token domain.SentenceStudyToken, alignment sentenceStudyAlignment, source sentenceStudySource) sentenceStudySegment {
	text := source.slice(alignment.start, alignment.end)
	if !sentenceStudyTokenIsWord(token) {
		return sentenceStudySegment{Text: text}
	}
	return sentenceStudySegment{Word: &sentenceStudyWord{
		Text:   text,
		Target: sentenceStudyEmphasised(study, token.Ordinal),
		Labels: sentenceStudyCoreLabels(token.Morphology),
	}}
}

// sentenceStudyDegradedRegion names the source region of a word that degraded
// locally, preferring its exact source text.
func sentenceStudyDegradedRegion(token domain.SentenceStudyToken, source sentenceStudySource) string {
	if source.contains(token.StartOffset, token.EndOffset) {
		return source.slice(token.StartOffset, token.EndOffset)
	}
	return token.Surface
}

// sentenceStudyDegradedNote points the learner at the words that could not be
// aligned and at the disclosure that lists them separately.
func sentenceStudyDegradedNote(line sentenceStudyLine) string {
	note := "Some words could not be aligned safely to their source text"
	if sample := sentenceStudyDegradedExample(line.DegradedRegions); sample != "" {
		note += " (" + sample + ")"
	}
	return note + " and are shown without labels here; their analyzer evidence is listed in the complete text alternative."
}

func sentenceStudyDegradedExample(regions []string) string {
	if len(regions) > 3 {
		regions = regions[:3]
	}
	return strings.Join(regions, ", ")
}

// sentenceStudyTokenAlignment decides the source sub-span a token may claim as
// an aligned unit, and whether it may be aligned at all. A token is safe when
// its stored span is a valid, non-empty, in-bounds range whose source slice
// matches the stored surface. A word is also safe when the slice differs from
// the surface only by leading and/or trailing edge decorations that the
// producer strips from the persisted surface (see _clean_surface in
// nlp/src/mouseion_nlp/producer.py); its sub-span is then narrowed to the
// trimmed slice that equals the surface. Punctuation and symbol tokens keep
// exact-match only, so their plain source runs are unchanged. Any other
// disagreement is unsafe.
func sentenceStudyTokenAlignment(token domain.SentenceStudyToken, source sentenceStudySource) sentenceStudyAlignment {
	start, end := token.StartOffset, token.EndOffset
	if !source.contains(start, end) {
		return sentenceStudyAlignment{}
	}
	if source.slice(start, end) != token.Surface {
		if !sentenceStudyTokenIsWord(token) {
			return sentenceStudyAlignment{}
		}
		start, end = sentenceStudyTrimEdgeDecorations(start, end, source)
	}
	if start < end && source.slice(start, end) == token.Surface {
		return sentenceStudyAlignment{start: start, end: end, safe: true}
	}
	return sentenceStudyAlignment{}
}

// sentenceStudyTrimEdgeDecorations narrows a span past the leading and trailing
// edge decorations the producer strips from a persisted surface. It mirrors
// _clean_surface in nlp/src/mouseion_nlp/producer.py: Unicode punctuation (P*)
// and symbols (S*) are decorations, except the apostrophes ' (U+0027) and
// ’ (U+2019), which are lexical in elided forms such as Italian dell'.
func sentenceStudyTrimEdgeDecorations(start, end int64, source sentenceStudySource) (int64, int64) {
	for start < end && sentenceStudyEdgeDecoration(source.runes[start]) {
		start++
	}
	for end > start && sentenceStudyEdgeDecoration(source.runes[end-1]) {
		end--
	}
	return start, end
}

// sentenceStudyEdgeDecoration reports whether a rune is stripped from a surface
// edge by the producer's edge-cleaning rule. Go's unicode.IsPunct and
// unicode.IsSymbol correspond to the Unicode P and S general categories the
// producer tests; the apostrophes are the deliberate lexical exception.
func sentenceStudyEdgeDecoration(r rune) bool {
	return r != '\'' && r != '\u2019' && (unicode.IsPunct(r) || unicode.IsSymbol(r))
}

func sentenceStudySpansOverlap(a, b domain.SentenceStudyToken) bool {
	return a.StartOffset < b.EndOffset && b.StartOffset < a.EndOffset
}

// sentenceStudyNativeTag is the quiet secondary detail shown beside UPOS: the
// analyzer's Native tag with the run's tagset name in capitals, so a learner
// can look it up. It is empty when the run recorded no scheme or the token
// carries no tag, so a run without a tagset shows nothing.
func sentenceStudyNativeTag(scheme, tag string) string {
	if scheme == "" || tag == "" {
		return ""
	}
	return tag + " (" + strings.ToUpper(scheme) + ")"
}

// sentenceStudyImportedRun reports whether the analysis run was imported from a
// source's own annotations rather than analyzed: its stored dependency is the
// source's AGDT relation or a non-committal skeleton, never UD. Its tokens show
// imported evidence (citation headword, morphology) and no UD relation or head.
// An empty state is an ordinary run for callers that construct a study without
// a run.
func sentenceStudyImportedRun(study domain.SentenceStudy) bool {
	return study.SyntaxState == "native_agdt" || study.SyntaxState == "absent"
}

// sentenceStudySyntaxUnavailable reports whether the analysis run recorded no
// syntax at all: an imported run whose state is absent. A native_agdt run has
// syntax, shown as Word relations; its stored relations are never read as UD.
func sentenceStudySyntaxUnavailable(study domain.SentenceStudy) bool {
	return study.SyntaxState == "absent"
}

// Word relations wording that is not a relation name.
const (
	sentenceStudyUnprintedWord = "‹an unprinted word›"
	sentenceStudyTopOfSentence = "— (top of the sentence)"
)

// sentenceStudyRelationRow is one row of the Word relations table.
type sentenceStudyRelationRow struct {
	// Number is the word's position in the complete text alternative.
	Number    int64
	Word      string
	Target    bool
	Relation  string
	DependsOn string
}

// sentenceStudyRelations is the Word relations table of a native_agdt run.
type sentenceStudyRelations struct {
	Rows []sentenceStudyRelationRow
	// UnprintedNote reports that a row uses the unprinted-word wording, so the
	// one explanatory note is shown.
	UnprintedNote bool
}

// sentenceStudyShowsRelations reports whether Word relations is shown: only a
// native_agdt run with tokens, never a UD or absent run.
func sentenceStudyShowsRelations(study domain.SentenceStudy) bool {
	return study.SyntaxState == "native_agdt" && len(study.Tokens) > 0
}

// sentenceStudyWordRelations builds the Word relations table from the stored
// syntax through the AGDT adapter. "Depends on" is the stored head, never the
// coordination look-through. Punctuation has no row and is never named as a
// head. A cycle or dangling reference is the top of the sentence.
func sentenceStudyWordRelations(study domain.SentenceStudy) sentenceStudyRelations {
	tokens := make([]agdt.Token, len(study.Tokens))
	for i, token := range study.Tokens {
		tokens[i] = agdt.Token{
			Ordinal: token.Ordinal, Surface: token.Surface, Lemma: token.RawLemma, UPOS: token.UPOS,
			Morphology: token.Morphology, Relation: token.Dependency, Head: token.HeadOrdinal,
			HeadUnprintedNode: token.HeadUnprintedNode,
		}
	}
	nodes := make([]agdt.UnprintedNode, len(study.UnprintedNodes))
	for i, node := range study.UnprintedNodes {
		nodes[i] = agdt.UnprintedNode{SourceID: node.SourceID, Relation: node.Dependency, HeadUnprintedNode: node.HeadUnprintedNode}
		if node.HasHeadToken {
			ordinal := node.HeadTokenOrdinal
			nodes[i].HeadToken = &ordinal
		}
	}
	adapt := agdt.Adapt
	if study.Language == classical.LanguageLatin {
		adapt = agdt.AdaptLatin
	}
	tree := adapt(tokens, nodes)

	var relations sentenceStudyRelations
	for index, node := range tree.Nodes {
		if !node.Printed || node.Category == syntax.CategoryPunctuation {
			continue
		}
		row := sentenceStudyRelationRow{
			Number: node.Ordinal + 1, Word: node.Surface, Target: sentenceStudyEmphasised(study, node.Ordinal),
			Relation: agdt.RelationName(node.Category),
		}
		head := node.Head
		switch {
		case head == syntax.Root:
			row.DependsOn = sentenceStudyTopOfSentence
		case tree.Nodes[head].Printed && tree.Nodes[head].Category != syntax.CategoryPunctuation:
			row.DependsOn = sentenceStudyWordReference(tree.Nodes[head])
		case tree.Nodes[head].Printed:
			row.DependsOn = sentenceStudyNearestWord(tree, head, index)
		default:
			relations.UnprintedNote = true
			row.DependsOn = sentenceStudyUnprintedHead(tree, head)
		}
		relations.Rows = append(relations.Rows, row)
	}
	return relations
}

func sentenceStudyWordReference(node syntax.Node) string {
	return fmt.Sprintf("%s (word %d)", node.Surface, node.Ordinal+1)
}

// sentenceStudyNearestWord walks up from start, through punctuation and
// unprinted nodes, to the first printed non-punctuation node. It returns the
// top-of-sentence text when the walk reaches the root or a cycle.
func sentenceStudyNearestWord(tree syntax.Tree, start, origin int) string {
	if at, ok := sentenceStudyNearestPrinted(tree, start, origin); ok {
		return sentenceStudyWordReference(tree.Nodes[at])
	}
	return sentenceStudyTopOfSentence
}

func sentenceStudyNearestPrinted(tree syntax.Tree, start, origin int) (int, bool) {
	seen := map[int]bool{origin: true}
	for at := start; at != syntax.Root; at = tree.Nodes[at].Head {
		if seen[at] {
			return 0, false
		}
		seen[at] = true
		if tree.Nodes[at].Printed && tree.Nodes[at].Category != syntax.CategoryPunctuation {
			return at, true
		}
	}
	return 0, false
}

// sentenceStudyUnprintedHead words a dependency on an unprinted node by that
// node's role and the nearest printed word it hangs from.
func sentenceStudyUnprintedHead(tree syntax.Tree, unprinted int) string {
	at, ok := sentenceStudyNearestPrinted(tree, tree.Nodes[unprinted].Head, unprinted)
	if !ok {
		return sentenceStudyUnprintedWord + " (top of the sentence)"
	}
	return fmt.Sprintf("%s, which is %s %s", sentenceStudyUnprintedWord,
		agdt.RolePhrase(tree.Nodes[unprinted].Category), sentenceStudyWordReference(tree.Nodes[at]))
}

// dedicatedProfileLanguage reports whether language resolves through its own
// normalization profile rather than the language-neutral fallback. Such a
// language's canonical lemma is a stored key, so learner-facing views show
// citation forms instead.
func dedicatedProfileLanguage(language string) bool {
	return canonicalization.DedicatedProfileLanguage(language)
}

// sentenceStudyDisplayLemma names the learner-facing lemma for one analyzed
// word of a sentence in language, so a folded lemma key never reaches rendered
// text. An imported token shows its citation headword; a confirmed correction
// shows the citation form stored for its corrected key. Otherwise the effective
// lemma is shown through sentenceStudyKeyDisplay. The boolean reports whether
// the value is a citation headword.
func sentenceStudyDisplayLemma(language string, token domain.SentenceStudyToken) (string, bool) {
	headword := token.Headword
	if token.Corrected {
		headword = token.CorrectedHeadword
	}
	if headword != "" {
		return headword, true
	}
	return sentenceStudyKeyDisplay(language, token.EffectiveLemma), false
}

// sentenceStudyKeyDisplay is the learner-facing form of a lemma key with no
// known citation form. A dedicated-profile language's key is folded, so its
// word-final sigma is unfolded; any other language's key is shown unchanged.
func sentenceStudyKeyDisplay(language, key string) string {
	if dedicatedProfileLanguage(language) {
		return canonicalization.AncientGreekDisplayForm(key)
	}
	return key
}

// sentenceStudyLemmaEvidence is the lemma part of one word's evidence line in
// the complete text alternative: its separator, which names the kind of lemma,
// and the learner-facing lemma itself.
func sentenceStudyLemmaEvidence(language string, token domain.SentenceStudyToken) (string, string) {
	lemma, headword := sentenceStudyDisplayLemma(language, token)
	if headword {
		return ", citation headword ", lemma
	}
	return ", effective lemma ", lemma
}

// sentenceStudyTokenIsWord reports whether an analyzed token should appear as a
// labelled interlinear unit. Punctuation and symbols stay as source text.
func sentenceStudyTokenIsWord(token domain.SentenceStudyToken) bool {
	upos, _ := domain.ParseUPOS(token.UPOS)
	switch upos {
	case domain.UPOSPunctuation, domain.UPOSSymbol:
		return false
	case domain.UPOSAdjective, domain.UPOSAdposition, domain.UPOSAdverb, domain.UPOSAuxiliaryVerb,
		domain.UPOSCoordinatingConjunction, domain.UPOSDeterminer, domain.UPOSInterjection,
		domain.UPOSNoun, domain.UPOSNumeral, domain.UPOSParticle, domain.UPOSPronoun,
		domain.UPOSProperNoun, domain.UPOSSubordinatingConjunction, domain.UPOSVerb, domain.UPOSOther:
		return true
	}
	// An empty tag and an out-of-set tag keep today's exact-match rule: neither
	// is PUNCT or SYM, so both stay a word.
	return true
}

// sentenceStudyCoreLabels renders the curated core features the analyzer
// supplied, in one consistent order: fused person+number, gender, case, degree,
// tense, aspect, mood, voice, verb form. A word with no core features has no
// labels.
func sentenceStudyCoreLabels(morphology map[string]string) []sentenceStudyLabel {
	var labels []sentenceStudyLabel
	person, number := morphology["Person"], morphology["Number"]
	if person != "" || number != "" {
		if fused, ok := sentenceStudyFusedPersonNumber(person, number); ok {
			labels = append(labels, fused)
		} else {
			labels = append(labels, sentenceStudyPersonNumberLabels(person, number)...)
		}
	}
	for _, feature := range []string{"Gender", "Case", "Degree", "Tense", "Aspect", "Mood", "Voice", "VerbForm"} {
		if label, ok := sentenceStudyFeatureLabel(feature, morphology[feature]); ok {
			labels = append(labels, label)
		}
	}
	return labels
}

// sentenceStudyPersonNumberLabels renders person and number separately when
// they cannot be fused into one label. An absent feature contributes no label.
func sentenceStudyPersonNumberLabels(person, number string) []sentenceStudyLabel {
	var labels []sentenceStudyLabel
	if label, ok := sentenceStudyFeatureLabel("Person", person); ok {
		labels = append(labels, label)
	}
	if label, ok := sentenceStudyFeatureLabel("Number", number); ok {
		labels = append(labels, label)
	}
	return labels
}

// sentenceStudyFusedPersonNumber fuses a single-valued person and number into
// one label (for example 3SG). Supplied alternatives are never guessed into a
// combination, so they fall back to separate labels instead.
func sentenceStudyFusedPersonNumber(person, number string) (sentenceStudyLabel, bool) {
	persons := sentenceStudyAlternatives(person)
	numbers := sentenceStudyAlternatives(number)
	if len(persons) != 1 || len(numbers) != 1 {
		return sentenceStudyLabel{}, false
	}
	personPart := sentenceStudyMapFeatureValue("Person", persons[0])
	numberPart := sentenceStudyMapFeatureValue("Number", numbers[0])
	return sentenceStudyLabel{Parts: []sentenceStudyLabelPart{{
		Abbreviation: personPart.Abbreviation + numberPart.Abbreviation,
		Expansion:    strings.TrimSpace(personPart.Expansion + " " + numberPart.Expansion),
	}}}, true
}

// sentenceStudyFeatureLabel maps one feature's supplied alternatives, joining
// them with a slash so the line never chooses between them.
func sentenceStudyFeatureLabel(feature, value string) (sentenceStudyLabel, bool) {
	alternatives := sentenceStudyAlternatives(value)
	if len(alternatives) == 0 {
		return sentenceStudyLabel{}, false
	}
	parts := make([]sentenceStudyLabelPart, 0, len(alternatives))
	for _, alternative := range alternatives {
		parts = append(parts, sentenceStudyMapFeatureValue(feature, alternative))
	}
	return sentenceStudyLabel{Parts: parts}, true
}

func sentenceStudyAlternatives(value string) []string {
	var alternatives []string
	for part := range strings.SplitSeq(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			alternatives = append(alternatives, trimmed)
		}
	}
	return alternatives
}

// sentenceStudyMapFeatureValue applies the Leipzig abbreviation table. Values
// with no abbreviation are spelled out; a core value absent from the table is
// shown as its raw analyzer value.
func sentenceStudyMapFeatureValue(feature, value string) sentenceStudyLabelPart {
	if table, ok := sentenceStudyAbbreviations[feature]; ok {
		if mapped, ok := table[value]; ok {
			return mapped
		}
	}
	return sentenceStudyLabelPart{Abbreviation: value, Expansion: "no standard abbreviation; shown as the analyzer's raw " + strings.ToLower(feature) + " value"}
}

// sentenceStudyAbbreviationTable records the curated core abbreviation data, one
// entry per line as "<Feature> <UD value> <abbreviation> <plain-English
// explanation>". The explanation says what the term means, not just its
// expanded name, because the notation key is where an unfamiliar term stops
// being the entry price. A value with no Leipzig abbreviation keeps its
// spelled-out word as the abbreviation. Italian Tense=Imp (imperfect) and Greek
// Aspect=Imp (imperfective) are deliberately distinct.
const sentenceStudyAbbreviationTable = `
Person 1 1 first person
Person 2 2 second person
Person 3 3 third person
Number Sing SG singular
Number Plur PL plural
Number Dual DU dual
Gender Masc M masculine
Gender Fem F feminine
Gender Neut N neuter
Case Nom NOM nominative case, the case of the subject
Case Acc ACC accusative case, the case of the direct object
Case Dat DAT dative case, the case of the indirect object or recipient
Case Gen GEN genitive case, the case of possession or belonging
Case Voc VOC vocative case, the case used when addressing someone
Case Loc LOC locative case, the case of a place where
Degree Cmp CMP comparative degree, more or -er
Degree Sup SUP superlative degree, most or -est
Tense Pres PRS present tense, for what happens now or is generally true
Tense Past PST past tense, for what happened before now
Tense Fut FUT future tense, for what has not happened yet
Tense Imp imperfect imperfect tense, an ongoing or repeated past situation
Tense Pqp pluperfect pluperfect tense, a past situation before another past situation
Aspect Imp IPFV imperfective aspect, an ongoing or repeated situation without a stated endpoint
Aspect Perf PFV perfective aspect, a situation viewed as a complete whole
Mood Ind IND indicative mood, stating what is the case
Mood Sub SBJV subjunctive mood, for possibility, wish or doubt
Mood Opt OPT optative mood, for a wish or a possibility
Mood Imp IMP imperative mood, giving a command or request
Mood Cnd COND conditional mood, for what depends on a condition
Voice Act active active voice, where the subject performs the action
Voice Pass PASS passive voice, where the subject is acted on
Voice Mid MID middle voice, where the subject acts on itself or for its own interest
VerbForm Fin finite finite verb form, carrying tense and agreeing with the subject
VerbForm Inf INF infinitive, the verb's dictionary form
VerbForm Part PTCP participle, a verb form used like an adjective or in compound tenses
VerbForm Ger gerund gerund, a verb form used like a noun
VerbForm Conv CVB converb, a verb form that links clauses
`

var sentenceStudyAbbreviations = sentenceStudyParseAbbreviations(sentenceStudyAbbreviationTable)

func sentenceStudyParseAbbreviations(data string) map[string]map[string]sentenceStudyLabelPart {
	table := make(map[string]map[string]sentenceStudyLabelPart)
	for line := range strings.SplitSeq(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if table[fields[0]] == nil {
			table[fields[0]] = make(map[string]sentenceStudyLabelPart)
		}
		table[fields[0]][fields[1]] = sentenceStudyLabelPart{
			Abbreviation: fields[2],
			Expansion:    strings.Join(fields[3:], " "),
		}
	}
	return table
}

// sentenceStudyWordLabels renders one word's stacked labels, one consistent
// order joined with a period and analyzer-supplied alternatives with a slash.
func sentenceStudyWordLabels(word sentenceStudyWord) string {
	rendered := make([]string, 0, len(word.Labels))
	for _, label := range word.Labels {
		alternatives := make([]string, 0, len(label.Parts))
		for _, part := range label.Parts {
			alternatives = append(alternatives, part.Abbreviation)
		}
		rendered = append(rendered, strings.Join(alternatives, "/"))
	}
	return strings.Join(rendered, ".")
}

// appendNewKeyParts appends the word's label parts not yet seen to entries.
func appendNewKeyParts(entries []sentenceStudyLabelPart, seen map[sentenceStudyLabelPart]struct{}, word sentenceStudyWord) []sentenceStudyLabelPart {
	for _, label := range word.Labels {
		for _, part := range label.Parts {
			if _, ok := seen[part]; ok {
				continue
			}
			seen[part] = struct{}{}
			entries = append(entries, part)
		}
	}
	return entries
}

// sentenceStudyKey lists only the abbreviations and spelled-out labels used in
// this line, sorted deterministically, each with a plain-English explanation of
// the term rather than just its expanded name.
func sentenceStudyKey(line sentenceStudyLine) []sentenceStudyLabelPart {
	seen := map[sentenceStudyLabelPart]struct{}{}
	entries := make([]sentenceStudyLabelPart, 0)
	for _, segment := range line.Segments {
		for _, word := range segment.words() {
			entries = appendNewKeyParts(entries, seen, word)
		}
	}
	slices.SortFunc(entries, func(a, b sentenceStudyLabelPart) int {
		if order := strings.Compare(a.Abbreviation, b.Abbreviation); order != 0 {
			return order
		}
		return strings.Compare(a.Expansion, b.Expansion)
	})
	return entries
}

// sentenceStudyEmphasised reports whether the word is emphasised as the target:
// the target itself, or a word from it through the last one a Highlight covers.
func sentenceStudyEmphasised(study domain.SentenceStudy, ordinal int64) bool {
	return ordinal == study.TargetOrdinal || (ordinal > study.TargetOrdinal && ordinal <= study.TargetThroughOrdinal)
}
