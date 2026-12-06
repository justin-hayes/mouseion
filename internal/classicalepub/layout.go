package classicalepub

import (
	"errors"
	"fmt"
	"strings"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/classical"
	"golang.org/x/text/unicode/norm"
)

// navItem is one entry of the navigation document below a Constituent book, or
// the whole flat navigation of a Work without constituent books.
type navItem struct {
	Label string
	Href  string
}

// spineDocument is one XHTML file of the body: one Constituent book, or the
// whole Work when it has none. Body holds the rendered content inside the
// file's section wrapper.
type spineDocument struct {
	// Book is the outermost citation component, empty when the Work has no
	// constituent books.
	Book string
	// Label names the file in the navigation.
	Label string
	// startOffset is the absolute unit rune offset where the file's content
	// starts: the split token's start inside a sentence, or the sentence start
	// when the Book starts between sentences.
	startOffset uint64
	// Body is the rendered XHTML inside <body>.
	Body strings.Builder
	// Nav lists the document's navigation entries in document order.
	Nav []navItem

	paragraphOpen bool
}

// buildSpine walks every printed token in published order and lays out the
// edition: a file per Constituent book, Book and Chapter headings at sentence
// boundaries, one paragraph per citation section, and margin-number anchors.
func buildSpine(in Input) ([]*spineDocument, error) {
	layout := &layout{input: in, multiBook: in.ConstituentBooks > 1}
	for index, sentence := range in.Unit.Result.Sentences {
		if err := layout.addSentence(index, sentence); err != nil {
			return nil, err
		}
	}
	for _, document := range layout.documents {
		document.closeParagraph()
	}
	if len(layout.documents) == 0 {
		return nil, errors.New("classicalepub: the cut has no body")
	}
	return layout.documents, nil
}

// layout accumulates the spine as the tokens are walked.
type layout struct {
	input     Input
	multiBook bool
	documents []*spineDocument
	current   *spineDocument
	previous  []string
}

// addSentence lays out one published sentence. Citations decide the divisions;
// sentence boundaries decide where a heading may go.
func (l *layout) addSentence(index int, sentence analyzer.Sentence) error {
	// Generate validates the cut shape once before buildSpine runs.
	citations := l.input.Unit.TokenCitations[index]
	runes := []rune(sentence.Text)
	paragraphStart := 0
	for tokenIndex := range sentence.Tokens {
		components, start, err := tokenDivision(sentence, tokenIndex, citations[tokenIndex], len(runes))
		if err != nil {
			return err
		}
		paragraphStart = l.placeToken(tokenIndex, components, paragraphStart, start, runes,
			sentence.Location.StartOffset, sentence.Tokens[tokenIndex].Location.StartOffset)
		l.previous = components
	}
	l.writeSentenceRest(index, string(runes[paragraphStart:]))
	return nil
}

// tokenDivision parses one token's citation and finds its rune offset.
func tokenDivision(sentence analyzer.Sentence, tokenIndex int, citation string, sentenceLength int) ([]string, int, error) {
	components, ok := citationComponents(citation)
	if !ok {
		return nil, 0, fmt.Errorf("classicalepub: token %d citation %q is not a citation", tokenIndex, citation)
	}
	start, err := tokenStart(sentence, tokenIndex, sentenceLength)
	if err != nil {
		return nil, 0, err
	}
	return components, start, nil
}

// placeToken lays out one token's division and returns the start offset of the
// text still to be written after it.
func (l *layout) placeToken(tokenIndex int, components []string, paragraphStart, start int, runes []rune, sentenceStart, tokenStart uint64) int {
	changed := l.changedLevel(components)
	switch {
	case changed < 0:
		if tokenIndex == 0 {
			l.betweenSentences()
		}
		return paragraphStart
	case tokenIndex == 0:
		l.divisionAtSentenceStart(components, changed, sentenceStart)
		return paragraphStart
	case l.multiBook && changed == 0:
		l.writeText(string(runes[paragraphStart:start]))
		l.current.closeParagraph()
		l.startBook(components, tokenStart)
		l.writeFirstChapter(components)
		l.openSection(components, false)
		return start
	default:
		l.writeText(string(runes[paragraphStart:start]))
		l.divisionInsideSentence(components, changed)
		return start
	}
}

// writeSentenceRest writes the remainder of a sentence, styling a recognised
// dialogue speaker label without changing its text.
func (l *layout) writeSentenceRest(index int, text string) {
	if index < len(l.input.Unit.SpeakerLabels) && l.input.Unit.SpeakerLabels[index] {
		l.current.writeMarkupf(`<span class="speaker">%s</span>`, xmlText(norm.NFC.String(text)))
		return
	}
	l.writeText(text)
}

// divisionAtSentenceStart starts a division where the citation changes between
// sentences: a Book change starts its file, and Chapter changes get headings.
func (l *layout) divisionAtSentenceStart(components []string, changed int, sentenceStart uint64) {
	last := len(components) - 1
	if l.multiBook && changed == 0 {
		if l.current != nil {
			l.current.closeParagraph()
		}
		l.startBook(components, sentenceStart)
		l.writeFirstChapter(components)
		l.openSection(components, false)
		return
	}
	if l.current == nil {
		l.startWork()
	}
	l.current.closeParagraph()
	for level := changed; level < last; level++ {
		l.writeChapterHeading(components, level)
	}
	l.openSection(components, false)
}

// divisionInsideSentence records a division that starts mid-sentence: it gets
// an anchor and a margin number, never a heading or a paragraph break.
func (l *layout) divisionInsideSentence(components []string, changed int) {
	last := len(components) - 1
	if changed == last {
		l.openSection(components, true)
		return
	}
	l.writeAnchor(chapterID(components, changed), components[changed], true)
	l.addChapterNav(components, changed)
	// The same token also starts the Chapter's first lower-level section
	// division, which gets the anchor and margin number a mid-sentence division
	// always carries. Without this, its first section would have no anchor.
	l.openSection(components, true)
}

// startWork opens the single file of a Work without constituent books.
func (l *layout) startWork() {
	l.current = &spineDocument{Label: l.input.WorkTitle}
	l.documents = append(l.documents, l.current)
}

// startBook opens a Constituent book's file with its Book heading.
func (l *layout) startBook(components []string, tokenStart uint64) {
	l.current = &spineDocument{Book: components[0], Label: bookLabel(components[0]), startOffset: tokenStart}
	l.documents = append(l.documents, l.current)
	l.current.writeMarkupf(`<section id="%s" class="book" epub:type="part">`+"\n", xmlText(bookID(components[0])))
	l.current.writeMarkupf("<h2 class=\"book-title\">%s</h2>\n", xmlText(l.current.Label))
}

// writeFirstChapter writes the Chapter heading a spine file always opens with,
// even when its division starts mid-sentence.
func (l *layout) writeFirstChapter(components []string) {
	if len(components) < 3 {
		return
	}
	l.writeChapterHeading(components, 1)
}

// writeChapterHeading writes an h3 between sentences and records its nav entry.
func (l *layout) writeChapterHeading(components []string, level int) {
	id := chapterID(components, level)
	label := "Chapter " + components[level]
	l.current.writeMarkupf("<h3 id=\"%s\" class=\"chapter-title\">%s</h3>\n", xmlText(id), xmlText(label))
	l.addNav(l.current, navItem{Label: label, Href: id})
}

// openSection starts the finest citation division. At a sentence start it opens
// a new paragraph; mid-sentence it only adds the anchor. A Work whose nav is a
// single level records the section as a nav entry.
func (l *layout) openSection(components []string, midSentence bool) {
	last := len(components) - 1
	if !midSentence {
		l.current.openParagraph()
	}
	l.writeAnchor(sectionID(components), components[last], midSentence)
	if l.multiBook && last > 1 {
		return
	}
	if !l.multiBook && last > 0 {
		return
	}
	l.addNav(l.current, navItem{
		Label: strings.Join(components, "."),
		Href:  sectionID(components),
	})
}

// betweenSentences joins a sentence to the open paragraph, starting one when
// the file has none yet.
func (l *layout) betweenSentences() {
	if l.current == nil {
		l.startWork()
	}
	if l.current.paragraphOpen {
		l.current.writeMarkupf(" ")
		return
	}
	l.current.openParagraph()
}

// changedLevel is the coarsest citation level that changed since the previous
// token, or -1 when the citation is unchanged.
func (l *layout) changedLevel(components []string) int {
	if l.previous == nil {
		return 0
	}
	for index := range components {
		if index >= len(l.previous) || components[index] != l.previous[index] {
			return index
		}
	}
	return -1
}

// writeText writes published text as NFC-escaped XHTML inside the open
// paragraph. NFC is the only normalisation the edition applies to the analysis
// text.
func (l *layout) writeText(text string) {
	l.current.writeMarkupf("%s", xmlText(norm.NFC.String(text)))
}

// writeAnchor writes the empty citation span whose number CSS draws from
// data-n, so the number never enters the selectable text.
func (l *layout) writeAnchor(id, number string, midSentence bool) {
	class := "cite"
	if midSentence {
		class = "cite mid"
	}
	l.current.writeMarkupf(`<span id="%s" class="%s" data-n="%s"></span>`, xmlText(id), class, xmlText(number))
}

// addChapterNav records a Chapter division's navigation entry.
func (l *layout) addChapterNav(components []string, level int) {
	l.addNav(l.current, navItem{Label: "Chapter " + components[level], Href: chapterID(components, level)})
}

// addNav appends a navigation entry; entries are already in document order
// below a Constituent book.
func (l *layout) addNav(document *spineDocument, item navItem) {
	document.Nav = append(document.Nav, item)
}

func (d *spineDocument) openParagraph() {
	d.writeMarkupf("<p class=\"prose\">")
	d.paragraphOpen = true
}

func (d *spineDocument) closeParagraph() {
	if !d.paragraphOpen {
		return
	}
	d.writeMarkupf("</p>\n")
	d.paragraphOpen = false
}

func (d *spineDocument) writeMarkupf(format string, values ...any) {
	fmt.Fprintf(&d.Body, format, values...)
}

// citationComponents parses a citation into its written components.
func citationComponents(value string) ([]string, bool) {
	parsed, ok := classical.ParseCitation(value)
	if !ok || len(parsed) == 0 {
		return nil, false
	}
	components := make([]string, len(parsed))
	for index, component := range parsed {
		components[index] = component.String()
	}
	return components, true
}

// sectionID is the stable anchor id of the finest citation division.
func sectionID(components []string) string {
	return "s-" + strings.Join(components, "-")
}

// chapterID is the stable id of the citation division at the given level.
func chapterID(components []string, level int) string {
	return "c-" + strings.Join(components[:level+1], "-")
}

// bookID is the stable id of a Constituent book's section.
func bookID(book string) string {
	return "book-" + book
}

// bookLabel names a constituent book in the navigation.
func bookLabel(book string) string {
	return "Book " + book
}
