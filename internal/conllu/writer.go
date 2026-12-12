// Package conllu writes a Book's published analysis as CoNLL-U
// (https://universaldependencies.org/format.html). The Writer is a
// domain.AnalysisExportSink, so a store streams sentences straight into it.
package conllu

import (
	"bufio"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// Writer writes the export to an io.Writer one sentence at a time. Comment
// lines of the file header lead the first sentence's block, so the file is one
// run of well-formed sentence blocks. Call Close after the last sentence.
type Writer struct {
	out      *bufio.Writer
	header   []string
	syntax   string
	tagset   string
	unit     string
	sentence int
}

var _ domain.AnalysisExportSink = (*Writer)(nil)

// NewWriter returns a Writer that writes to w.
func NewWriter(w io.Writer) *Writer {
	return &Writer{out: bufio.NewWriter(w)}
}

// Header records the file header comments, written ahead of the first sentence.
func (w *Writer) Header(h domain.AnalysisExportHeader) error {
	w.syntax, w.tagset = h.SyntaxState, h.NativeTagScheme
	w.header = []string{
		"# generator = mouseion",
		comment("language", h.Language),
		comment("analyzer", strings.TrimSpace(h.AnalyzerName+" "+h.AnalyzerVersion)),
		comment("config_identity", h.ConfigIdentity),
		comment("normalization", strings.TrimSpace(h.NormalizationProfile+" "+h.NormalizationVersion)),
		comment("syntax", h.SyntaxState),
	}
	// A run names the tagset its Native tags belong to only when it records
	// one; a language without Native tags names none.
	if h.NativeTagScheme != "" {
		w.header = append(w.header, comment("tagset", h.NativeTagScheme))
	}
	// Only an imported analysis carries the source's text and annotation, so
	// only it keeps their share-alike notice; an NLP-service analysis of a
	// classical Book is Mouseion's own output.
	if notice := cardpolicy.For(h.Language).SourceNotice; notice != "" && h.AnalyzerName == ancientgreek.ImportAnalyzerName {
		w.header = append(w.header, comment("notice", notice))
	}
	return nil
}

// Sentence writes one sentence block: its comments, a range line per Multiword
// token, a line per printed token, an empty-node line per unprinted syntax
// node, and a closing blank line.
func (w *Writer) Sentence(s domain.AnalysisExportSentence) error {
	for _, line := range w.header {
		w.line(line)
	}
	w.header = nil
	if w.sentence == 0 || s.UnitID != w.unit {
		w.line(comment("newdoc id", s.UnitID))
		w.unit = s.UnitID
	}
	w.sentence++
	w.line(comment("sent_id", "s"+strconv.FormatInt(s.Ordinal, 10)))
	w.line(comment("source_range", strconv.FormatInt(s.StartOffset, 10)+":"+strconv.FormatInt(s.EndOffset, 10)))
	w.line(comment("text", s.Text))
	text := []rune(s.Text)
	if w.syntax != "native_agdt" {
		// Only AGDT syntax has an enhanced graph; ud and absent runs keep DEPS _.
		s.UnprintedNodes = nil
	}
	graph := newEnhancedGraph(s)
	textStart := sentenceTextStart(s)
	entityTags := namedEntityTags(s.NamedEntities)
	nextRange := 0
	rangeEnd := int64(-1)
	emitted := 0
	for index, token := range s.Tokens {
		// An empty node placed after `index` words belongs before the next
		// word, so it precedes a range line that starts there.
		for ; emitted < len(graph.nodes) && graph.nodes[emitted].after <= index; emitted++ {
			w.line(graph.nodeLine(emitted))
		}
		for ; nextRange < len(s.MultiwordTokens) && s.MultiwordTokens[nextRange].FirstWord == int64(index); nextRange++ {
			multiwordToken := s.MultiwordTokens[nextRange]
			// A token the analyzer expanded to one word keeps its range line:
			// the written form would otherwise be lost. The UD validator accepts
			// equal endpoints (N-N).
			rangeEnd = multiwordToken.LastWord
			w.line(w.rangeLine(text, textStart, multiwordToken))
		}
		w.line(strings.Join(w.tokenColumns(text, textStart, index, token, graph, int64(index) <= rangeEnd, entityTags[int64(index)]), "\t"))
	}
	for ; emitted < len(graph.nodes); emitted++ {
		w.line(graph.nodeLine(emitted))
	}
	w.line("")
	return w.out.Flush()
}

// Close flushes. A header no sentence carried is dropped, so a file is never
// a header alone.
func (w *Writer) Close() error {
	return w.out.Flush()
}

func (w *Writer) line(text string) {
	// A failed write surfaces from the Flush that follows each sentence.
	_, _ = w.out.WriteString(text + "\n") //nolint:errcheck // bufio.Writer remembers the first error and Flush returns it
}

// rangeLine is the CoNLL-U line of a Multiword token: its word range and
// written form, empty for every other column, with the spacing of its span.
func (w *Writer) rangeLine(text []rune, textStart int64, multiwordToken domain.AnalysisExportMultiwordToken) string {
	misc := "_"
	if spaceAfterNo(text, textStart, multiwordToken.EndOffset) {
		misc = "SpaceAfter=No"
	}
	return strings.Join([]string{
		strconv.FormatInt(multiwordToken.FirstWord+1, 10) + "-" + strconv.FormatInt(multiwordToken.LastWord+1, 10),
		field(multiwordToken.WrittenForm), "_", "_", "_", "_", "_", "_", "_", misc,
	}, "\t")
}

func (w *Writer) tokenColumns(text []rune, textStart int64, index int, token domain.AnalysisExportToken, graph *enhancedGraph, coveredByMultiword bool, namedEntityTag string) []string {
	// A root is its own head in the stored analysis and 0 in CoNLL-U.
	head := token.Head + 1
	if token.Head == int64(index) {
		head = 0
	}
	if token.HeadUnprintedNode != "" {
		// The head is an empty node, which HEAD cannot name: the nearest printed
		// ancestor stands in, and DEPS carries the real head.
		head = graph.printedAncestor(token.HeadUnprintedNode)
	}
	headColumn, deprel := strconv.FormatInt(head, 10), spaceFree(token.Dependency)
	if w.syntax == "absent" {
		// A run with no syntax never invents a head or a relation.
		headColumn, deprel = "_", "_"
	}
	misc := []string{}
	if !coveredByMultiword && spaceAfterNo(text, textStart, token.EndOffset) {
		misc = append(misc, "SpaceAfter=No")
	}
	misc = append(misc,
		"TokenRange="+strconv.FormatInt(token.StartOffset, 10)+":"+strconv.FormatInt(token.EndOffset, 10),
		"CanonicalLemma="+field(token.CanonicalLemma),
	)
	// Only an imported classical analysis has a headword or a discriminator.
	if token.Headword != "" {
		misc = append(misc, "Headword="+field(token.Headword))
	}
	if token.LexicalDiscriminator != "" {
		misc = append(misc, "LexicalDiscriminator="+field(token.LexicalDiscriminator))
	}
	// LEMMA is the analyzer's raw lemma, its primary alternative when it lists
	// several; a learner decision sits beside it.
	if token.CorrectedLemma != "" && !token.Excluded {
		misc = append(misc, "EffectiveLemma="+field(token.CorrectedLemma))
	}
	if token.Excluded {
		misc = append(misc, "Excluded=Yes")
	}
	// NE is the MISC convention for a Named entity's type: B- on the first
	// word of the span and I- on the rest.
	if namedEntityTag != "" {
		misc = append(misc, "NE="+namedEntityTag)
	}
	// XPOS is the Native tag of a run that names its tagset; a run without one
	// never presents a bare tag.
	xpos := "_"
	if w.tagset != "" {
		xpos = spaceFree(token.NativeTag)
	}
	return []string{
		strconv.Itoa(index + 1), field(token.Surface), field(canonicalization.PrimaryAnalyzerLemma(token.RawLemma)), spaceFree(string(token.UPOS)), xpos,
		feats(token.Morphology), headColumn, deprel, graph.wordDeps(token, index), strings.Join(misc, "|"),
	}
}

// namedEntityTags maps a sentence's word ordinals to their NE value: B-<type>
// on the first word of a Named entity and I-<type> on the rest. The entities
// arrive in first-word order; a span that overlaps an earlier one is left out
// entirely, so no I- lacks its B-. An entity with an unusable type leaves no
// tag.
func namedEntityTags(entities []domain.AnalysisExportNamedEntity) map[int64]string {
	tags := map[int64]string{}
	lastEnd := int64(-1)
	for _, entity := range entities {
		entityType := spaceFree(string(entity.Type))
		if entityType == "_" || entity.FirstWord > entity.LastWord || entity.FirstWord <= lastEnd {
			continue
		}
		for index := entity.FirstWord; index <= entity.LastWord; index++ {
			prefix := "I-"
			if index == entity.FirstWord {
				prefix = "B-"
			}
			tags[index] = prefix + entityType
		}
		lastEnd = entity.LastWord
	}
	return tags
}

// sentenceTextStart is the source offset of the first rune of the sentence
// text. The persisted sentence start is its first emitted word, which can
// follow a leading word the analyzer rejected; the text keeps that word, so
// the offsets are anchored by where the first emitted token appears in it.
func sentenceTextStart(s domain.AnalysisExportSentence) int64 {
	if len(s.Tokens) == 0 {
		return s.StartOffset
	}
	first := s.Tokens[0]
	anchor := first.Surface
	if len(s.MultiwordTokens) > 0 && s.MultiwordTokens[0].FirstWord == 0 {
		// The first word of a Multiword token shares the written form's span,
		// so its surface may not appear in the text on its own.
		anchor = s.MultiwordTokens[0].WrittenForm
	}
	index := strings.Index(s.Text, anchor)
	if index < 0 {
		return first.StartOffset
	}
	return first.StartOffset - int64(utf8.RuneCountInString(s.Text[:index]))
}

// spaceAfterNo reports whether text continues straight after the span ending
// at endOffset, with no whitespace between them. The end of the sentence
// carries no marker.
func spaceAfterNo(text []rune, textStart, endOffset int64) bool {
	next := endOffset - textStart
	if next < 0 || next >= int64(len(text)) {
		return false
	}
	return !unicode.IsSpace(text[next])
}

// feats renders the FEATS column: attributes sorted by name without regard to
// case, the values of one attribute sorted, and _ when there are none.
func feats(morphology map[string]string) string {
	names := make([]string, 0, len(morphology))
	for name, value := range morphology {
		if name != "" && value != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "_"
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := strings.ToLower(names[i]), strings.ToLower(names[j])
		if a != b {
			return a < b
		}
		return names[i] < names[j]
	})
	pairs := make([]string, len(names))
	for i, name := range names {
		values := strings.Split(morphology[name], ",")
		sort.Strings(values)
		pairs[i] = spaceFree(name) + "=" + spaceFree(strings.Join(values, ","))
	}
	return strings.Join(pairs, "|")
}

// comment is a "# key = value" line whose value is one line.
func comment(key, value string) string {
	return "# " + key + " = " + oneLine(value)
}

// field is a value in a column that allows spaces: whitespace controls become
// spaces, so a value never breaks the tab-separated layout, and an empty value
// is _.
func field(value string) string {
	value = oneLine(value)
	if value == "" {
		return "_"
	}
	return value
}

// spaceFree is a column CoNLL-U forbids spaces in. A stored value that
// contains whitespace is malformed, so the export leaves it out as _ rather
// than altering it; an empty value is _ too.
func spaceFree(value string) string {
	if value == "" || strings.IndexFunc(value, unicode.IsSpace) >= 0 {
		return "_"
	}
	return value
}

// oneLine replaces each tab and line break with a space, rune for rune, so
// offsets into the text still hold.
func oneLine(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f' || r == ' ' || r == ' ' || r == '\u0085' {
			return ' '
		}
		return r
	}, value)
}
