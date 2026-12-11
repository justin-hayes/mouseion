package classicalepub

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"
)

var updateGolden = flag.Bool("update-classical-epub-golden", false, "rewrite testdata/golden.epub from the current generator")

// TestGeneratedEPUBReadsBackAsThePublishedSentences proves the tracer's body
// contract: the text, read in spine order, equals the cut's published sentences
// after NFC and whitespace collapsing, with one file per constituent book.
func TestGeneratedEPUBReadsBackAsThePublishedSentences(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	document := generate(t, input)

	container := readContainer(t, document)
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])

	require.Len(t, packageDocument.Metadata.Titles, 1)
	assert.Equal(t, "Anabasis", packageDocument.Metadata.Titles[0])
	assert.Equal(t, []string{"Xenophon"}, packageDocument.Metadata.Creators)
	assert.Equal(t, []string{"grc"}, packageDocument.Metadata.Languages)
	require.Len(t, packageDocument.Metadata.Identifiers, 1)
	assert.Equal(t, "urn:mouseion:classical:xen-anab", packageDocument.Metadata.Identifiers[0].Value)
	assert.Equal(t, "pub-id", packageDocument.Metadata.Identifiers[0].ID)
	assert.Equal(t, "en", packageDocument.Language)
	assert.Empty(t, packageDocument.Metadata.Publishers)
	require.Len(t, packageDocument.Metadata.Rights, 1)
	assert.Equal(t, "This ebook is licensed under CC BY-SA 4.0 (https://creativecommons.org/licenses/by-sa/4.0/).", packageDocument.Metadata.Rights[0])
	// The two source URIs are the Perseus CTS edition and the release's DOI.
	assert.Equal(t, []string{
		"urn:cts:greekLit:tlg0032.tlg006.perseus-grc2",
		"https://doi.org/10.5281/zenodo.15199546",
	}, packageDocument.Metadata.Sources)
	assert.Empty(t, packageDocument.Spine.TOC, "no NCX")
	assert.False(t, hasNCX(packageDocument), "no NCX manifest item")
	modified := parseMeta(packageDocument, "dcterms:modified")
	require.NotNil(t, modified, "the generator version declares its modified date")
	assert.Equal(t, modifiedDate, *modified)

	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 2, "one spine file per constituent book")
	for _, entry := range spine {
		assert.NotContains(t, string(container[entry]), "xml:lang", "body XHTML carries no language")
	}
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])+" "+bodyText(t, container[spine[1]])))
}

// TestGeneratedEPUBMimetypeCarriesNoExtraField proves the mimetype entry is a
// bare stored entry, as the OCF container requires; EPUBCheck rejects a ZIP
// extra field on it.
func TestGeneratedEPUBMimetypeCarriesNoExtraField(t *testing.T) {
	t.Parallel()
	data := generate(t, greekInput(t))
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	require.NotEmpty(t, reader.File)
	mimetype := reader.File[0]
	require.Equal(t, "mimetype", mimetype.Name)
	assert.Equal(t, zip.Store, mimetype.Method)
	assert.Empty(t, mimetype.Extra, "OCF forbids extra fields on mimetype")
}

// TestGeneratedEPUBBreaksASpineFileInsideAFusedSentence proves the book boundary
// is the first token of the next constituent book, even when the sentence still
// runs.
func TestGeneratedEPUBBreaksASpineFileInsideAFusedSentence(t *testing.T) {
	t.Parallel()
	input := fusedSentenceInput(t)
	document := generate(t, input)
	container := readContainer(t, document)
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 2)
	assert.Equal(t, "λέγει", strings.TrimSpace(bodyText(t, container[spine[0]])))
	assert.Equal(t, "λέγει", strings.TrimSpace(bodyText(t, container[spine[1]])))
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])+" "+bodyText(t, container[spine[1]])))
}

// TestGeneratedEPUBReportsEachTextSpineFilesRange proves every text spine file
// declares the unit rune span it holds, keyed by its actual spine index after
// the front matter. The ranges are contiguous and together cover the unit, and
// the split is the next Constituent book's first token.
func TestGeneratedEPUBReportsEachTextSpineFilesRange(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	data, ranges := generateWithRanges(t, input)
	container := readContainer(t, data)
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := spineEntries(t, container, packageDocument)
	require.Len(t, ranges, 2)

	indexes := textSpineIndexes(spine)
	require.Equal(t, []int{2, 3}, indexes, "the text files follow the title page and imprint")
	assert.Equal(t, indexes[0], ranges[0].SpineIndex)
	assert.Equal(t, indexes[1], ranges[1].SpineIndex)
	assert.Equal(t, uint64(0), ranges[0].StartOffset)
	assert.Equal(t, ranges[0].EndOffset, ranges[1].StartOffset, "the ranges are contiguous")
	assert.Equal(t, inputTextEnd(input), ranges[1].EndOffset, "the last range ends with the unit's text")
	assert.Equal(t, firstTokenOffsetOfBook(t, input, "2"), ranges[1].StartOffset, "the split is the next book's first token")
}

// TestGeneratedEPUBRangeSplitsInsideAFusedSentence proves a book boundary that
// starts mid-sentence splits the range at that book's first token, not at the
// sentence start.
func TestGeneratedEPUBRangeSplitsInsideAFusedSentence(t *testing.T) {
	t.Parallel()
	input := fusedSentenceInput(t)
	_, ranges := generateWithRanges(t, input)
	require.Len(t, ranges, 2)
	assert.Equal(t, uint64(0), ranges[0].StartOffset)
	assert.Equal(t, ranges[0].EndOffset, ranges[1].StartOffset, "the ranges are contiguous")
	assert.Equal(t, firstTokenOffsetOfBook(t, input, "2"), ranges[1].StartOffset, "the split is the next book's first token")
	assert.Equal(t, inputTextEnd(input), ranges[1].EndOffset)
}

// TestGeneratedEPUBRangeSplitsAtASentenceStart proves a book that starts at a
// sentence boundary splits at that sentence's start, so the range matches the
// file's content even when the sentence carries text before its first token.
func TestGeneratedEPUBRangeSplitsAtASentenceStart(t *testing.T) {
	t.Parallel()
	input := latinInput(t)
	first := "Gallia est."
	second := " Omnis diuisa."
	sentenceStart := len([]rune(first)) + 1
	input.Unit = ancientgreek.PreparedUnit{
		Result: analyzer.Result{Sentences: []analyzer.Sentence{
			manualSentence(first, []string{"Gallia", "est", "."}, 0),
			manualSentence(second, []string{"Omnis", "diuisa", "."}, sentenceStart),
		}},
		TokenCitations: [][]string{
			{"1.1", "1.1", "1.1"},
			{"2.1", "2.1", "2.1"},
		},
	}
	input.ConstituentBooks = 2

	_, ranges := generateWithRanges(t, input)
	require.Len(t, ranges, 2)
	assert.Equal(t, uint64(sentenceStart), ranges[1].StartOffset,
		"the split is the sentence start, where the new file's content begins")
	assert.Equal(t, ranges[0].EndOffset, ranges[1].StartOffset)
}

// TestGeneratedEPUBReportsOneRangeForAWorkWithoutConstituentBooks proves the
// single text spine file covers the whole unit and the front and back matter
// carry no range.
func TestGeneratedEPUBReportsOneRangeForAWorkWithoutConstituentBooks(t *testing.T) {
	t.Parallel()
	input := latinInput(t)
	data, ranges := generateWithRanges(t, input)
	container := readContainer(t, data)
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := spineEntries(t, container, packageDocument)
	require.Len(t, ranges, 1)
	assert.Equal(t, []int{ranges[0].SpineIndex}, textSpineIndexes(spine))
	assert.Equal(t, 2, ranges[0].SpineIndex, "the text file follows the title page and imprint")
	assert.Equal(t, uint64(0), ranges[0].StartOffset)
	assert.Equal(t, inputTextEnd(input), ranges[0].EndOffset)
}

// TestGeneratedEPUBLaysOutBooksChaptersAndSections proves the edition layout:
// a Book h2 and Chapter h3 at a file start, one paragraph per citation section,
// and an empty margin-number anchor at each section start.
func TestGeneratedEPUBLaysOutBooksChaptersAndSections(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	container := readContainer(t, generate(t, input))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 2)

	first := parseXHTML(t, container[spine[0]])
	books := first.find("section")
	require.Len(t, books, 1)
	assert.Equal(t, "book-1", books[0].Attrs["id"])
	headings := books[0].find("h2")
	require.Len(t, headings, 1)
	assert.Equal(t, "Book 1", headings[0].text())
	chapters := books[0].find("h3")
	require.Len(t, chapters, 1)
	assert.Equal(t, "Chapter 1", chapters[0].text())
	assert.Equal(t, "c-1-1", chapters[0].Attrs["id"])

	paragraphs := books[0].find("p")
	require.Len(t, paragraphs, 2, "one paragraph per citation section")
	assertSectionAnchor(t, paragraphs[0], "s-1-1-1", "1")
	assertSectionAnchor(t, paragraphs[1], "s-1-1-2", "2")

	second := parseXHTML(t, container[spine[1]])
	secondBook := second.find("section")
	require.Len(t, secondBook, 1)
	assert.Equal(t, "book-2", secondBook[0].Attrs["id"])
	assert.Equal(t, "Book 2", secondBook[0].find("h2")[0].text())
	secondChapters := secondBook[0].find("h3")
	require.Len(t, secondChapters, 1)
	assert.Equal(t, "Chapter 1", secondChapters[0].text())
	assert.Equal(t, "c-2-1", secondChapters[0].Attrs["id"])
	secondParagraphs := secondBook[0].find("p")
	require.Len(t, secondParagraphs, 1)
	assertSectionAnchor(t, secondParagraphs[0], "s-2-1-1", "1")
}

// TestGeneratedEPUBAnchorsADivisionThatStartsMidSentence proves a Chapter that
// begins inside a sentence gets a margin-number anchor and nav target, never a
// heading or a paragraph break.
func TestGeneratedEPUBAnchorsADivisionThatStartsMidSentence(t *testing.T) {
	t.Parallel()
	text := "Gallia est omnis diuisa."
	input := Input{
		Unit: ancientgreek.PreparedUnit{
			Result: analyzer.Result{
				Language:  classical.LanguageLatin,
				Sentences: []analyzer.Sentence{manualSentence(text, []string{"Gallia", "est", "omnis", "diuisa", "."}, 0)},
			},
			TokenCitations: [][]string{{"1.1.1", "1.1.1", "1.2.1", "1.2.1", "1.2.1"}},
		},
		Key: "caes-gal", Language: classical.LanguageLatin,
		WorkTitle: "The Gallic War", WorkAuthor: "Caesar",
		OriginalTitle: "De Bello Gallico", EditionLabel: "Holmes 1914",
		SourceFileName:   "conllu/sentence-seg.ola.phi0448.phi001.perseus-lat2.tok01_sentence-seg01.predicted.conllu",
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "ola/1",
		Credit:           latinCredit(),
		ConstituentBooks: 2,
	}
	container := readContainer(t, generate(t, input))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 1)

	body := parseXHTML(t, container[spine[0]])
	paragraphs := body.find("p")
	require.Len(t, paragraphs, 1, "a mid-sentence division never breaks the paragraph")
	chapters := body.find("h3")
	require.Len(t, chapters, 1, "only the Chapter at the file start has a heading")
	assert.Equal(t, "c-1-1", chapters[0].Attrs["id"])
	assertSectionAnchor(t, paragraphs[0], "s-1-1-1", "1")

	mid := paragraphs[0].findClass("span", "mid")
	require.Len(t, mid, 2, "the mid-sentence Chapter and its first section both get an anchor")
	assert.Equal(t, "c-1-2", mid[0].Attrs["id"])
	assert.Equal(t, "2", mid[0].Attrs["data-n"])
	assert.Equal(t, "cite mid", mid[0].Attrs["class"])
	assert.Equal(t, "s-1-2-1", mid[1].Attrs["id"], "the Chapter's first lower-level section is anchored too")
	assert.Equal(t, "1", mid[1].Attrs["data-n"])
	assert.Equal(t, "cite mid", mid[1].Attrs["class"])
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])))

	nav := parseXHTML(t, container["OEBPS/nav.xhtml"])
	links := nav.find("a")
	require.Len(t, links, 4, "Book, two Chapters, and the landmark")
	assert.Equal(t, "text/book-1.xhtml#c-1-2", links[2].Attrs["href"])
}

// TestGeneratedEPUBMarksSpeakerLabels proves a dialogue speaker label keeps its
// text and carries the visible speaker class.
func TestGeneratedEPUBMarksSpeakerLabels(t *testing.T) {
	t.Parallel()
	input := dialogueInput(t)
	container := readContainer(t, generate(t, input))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 1)

	body := parseXHTML(t, container[spine[0]])
	speakers := body.findClass("span", "speaker")
	require.Len(t, speakers, 1)
	assert.Equal(t, "ΣΩ.", speakers[0].text())
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])))
}

// TestGeneratedEPUBOneLevelWorkHasAFlatNavigation proves a Work cited by one
// component (a Stephanus page or section) lists its divisions flat.
func TestGeneratedEPUBOneLevelWorkHasAFlatNavigation(t *testing.T) {
	t.Parallel()
	input := oneLevelInput(t)
	container := readContainer(t, generate(t, input))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 1)

	body := parseXHTML(t, container[spine[0]])
	assert.Empty(t, body.find("h2"), "a one-level Work has no Book heading")
	assert.Empty(t, body.find("h3"), "a one-level Work has no Chapter heading")
	assert.Len(t, body.find("p"), 2, "one paragraph per one-level section")

	nav := parseXHTML(t, container["OEBPS/nav.xhtml"])
	toc := nav.findNav("toc")
	require.NotNil(t, toc)
	tops := toc.direct("ol")
	require.Len(t, tops, 1)
	items := tops[0].direct("li")
	require.Len(t, items, 2)
	assert.Empty(t, toc.find("ol")[0].direct("ol"), "the one-level navigation does not nest")
	assert.Equal(t, "43", items[0].direct("a")[0].text())
	assert.Equal(t, "text/book-1.xhtml#s-43", items[0].direct("a")[0].Attrs["href"])
	assert.Equal(t, "44", items[1].direct("a")[0].text())
}

// TestGeneratedEPUBNestsTheNavigationByBookAndChapter proves the ToC nests each
// file's Chapters under its Book and keeps a landmarks nav.
func TestGeneratedEPUBNestsTheNavigationByBookAndChapter(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	container := readContainer(t, generate(t, input))
	nav := parseXHTML(t, container["OEBPS/nav.xhtml"])
	toc := nav.findNav("toc")
	require.NotNil(t, toc)
	tops := toc.direct("ol")
	require.Len(t, tops, 1)

	books := tops[0].direct("li")
	require.Len(t, books, 2)
	assert.Equal(t, "Book 1", books[0].direct("a")[0].text())
	chapters := books[0].direct("ol")[0].direct("li")
	require.Len(t, chapters, 1)
	assert.Equal(t, "Chapter 1", chapters[0].direct("a")[0].text())
	assert.Equal(t, "text/book-1.xhtml#c-1-1", chapters[0].direct("a")[0].Attrs["href"])

	assert.Equal(t, "Book 2", books[1].direct("a")[0].text())
	secondChapters := books[1].direct("ol")[0].direct("li")
	require.Len(t, secondChapters, 1)
	assert.Equal(t, "text/book-2.xhtml#c-2-1", secondChapters[0].direct("a")[0].Attrs["href"])

	landmarks := nav.findNav("landmarks")
	require.NotNil(t, landmarks)
	assert.Equal(t, "text/book-1.xhtml", landmarks.direct("ol")[0].direct("li")[0].direct("a")[0].Attrs["href"])
}

// TestGeneratedEPUBStyleSheetSelectsByClass proves the stylesheet draws citation
// numbers from data-n and never selects on namespaced epub|type semantics.
func TestGeneratedEPUBStyleSheetSelectsByClass(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	container := readContainer(t, generate(t, input))
	css, ok := container["OEBPS/css/core.css"]
	require.True(t, ok, "the container carries the stylesheet")
	assert.NotContains(t, string(css), "epub|")
	assert.Contains(t, string(css), "content: attr(data-n)")
	assert.Contains(t, string(css), ".cite::before")
	assert.Contains(t, string(css), ".speaker")
	for line := range strings.SplitSeq(string(css), "\n") {
		line = strings.TrimSpace(line)
		open := strings.Index(line, "{")
		if open < 0 {
			continue
		}
		for selector := range strings.SplitSeq(line[:open], ",") {
			assert.True(t, strings.HasPrefix(strings.TrimSpace(selector), "."),
				"selector %q is not a class selector", strings.TrimSpace(selector))
		}
	}

	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	var mediaType string
	for _, item := range packageDocument.Manifest.Items {
		if item.ID == "css" {
			mediaType = item.MediaType
		}
	}
	assert.Equal(t, "text/css", mediaType, "the manifest describes the stylesheet")

	body := string(container[spineEntries(t, container, packageDocument)[0]])
	assert.Contains(t, body, `href="../css/core.css"`)
}

// TestGeneratedEPUBBreaksALatinBookBoundaryInsideASentence proves the Caesar
// IV→V shape: Latin tokens crossing a book boundary start the next spine file
// mid-sentence.
func TestGeneratedEPUBBreaksALatinBookBoundaryInsideASentence(t *testing.T) {
	t.Parallel()
	text := "Gallia est omnis diuisa."
	unit := ancientgreek.PreparedUnit{
		UnitKey: "caes-gal",
		Result: analyzer.Result{
			Language:  classical.LanguageLatin,
			Sentences: []analyzer.Sentence{manualSentence(text, []string{"Gallia", "est", "omnis", "diuisa", "."}, 0)},
		},
		TokenCitations: [][]string{{"4.1.1", "4.1.1", "5.1.1", "5.1.1", "5.1.1"}},
	}
	input := Input{
		Unit: unit, Key: "caes-gal", Language: classical.LanguageLatin,
		WorkTitle: "The Gallic War", WorkAuthor: "Caesar",
		OriginalTitle: "De Bello Gallico", EditionLabel: "Holmes 1914",
		SourceFileName:   "conllu/sentence-seg.ola.phi0448.phi001.perseus-lat2.tok01_sentence-seg01.predicted.conllu",
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "ola/1",
		Credit: latinCredit(), ConstituentBooks: 2,
	}
	container := readContainer(t, generate(t, input))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 2)
	assert.Equal(t, "Gallia est", strings.TrimSpace(bodyText(t, container[spine[0]])))
	assert.Equal(t, "omnis diuisa.", strings.TrimSpace(bodyText(t, container[spine[1]])))
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])+" "+bodyText(t, container[spine[1]])))

	first := parseXHTML(t, container[spine[0]])
	second := parseXHTML(t, container[spine[1]])
	assert.Equal(t, "Book 4", first.find("h2")[0].text())
	assert.Equal(t, "Chapter 1", first.find("h3")[0].text())
	assert.Equal(t, "Book 5", second.find("h2")[0].text())
	assert.Equal(t, "Chapter 1", second.find("h3")[0].text())
}

// TestGeneratedEPUBWritesAChapterHeadingBetweenSentences proves a Chapter that
// begins at a sentence boundary inside a file gets its own h3 and nav entry.
func TestGeneratedEPUBWritesAChapterHeadingBetweenSentences(t *testing.T) {
	t.Parallel()
	first := "Gallia est."
	second := "Omnis diuisa."
	input := Input{
		Unit: ancientgreek.PreparedUnit{
			Result: analyzer.Result{
				Language: classical.LanguageLatin,
				Sentences: []analyzer.Sentence{
					manualSentence(first, []string{"Gallia", "est", "."}, 0),
					manualSentence(second, []string{"Omnis", "diuisa", "."}, len([]rune(first))+1),
				},
			},
			TokenCitations: [][]string{
				{"1.1.1", "1.1.1", "1.1.1"},
				{"1.2.1", "1.2.1", "1.2.1"},
			},
		},
		Key: "caes-gal", Language: classical.LanguageLatin,
		WorkTitle: "The Gallic War", WorkAuthor: "Caesar",
		OriginalTitle: "De Bello Gallico", EditionLabel: "Holmes 1914",
		SourceFileName:   "conllu/sentence-seg.ola.phi0448.phi001.perseus-lat2.tok01_sentence-seg01.predicted.conllu",
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "ola/1",
		Credit:           latinCredit(),
		ConstituentBooks: 2,
	}
	container := readContainer(t, generate(t, input))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 1)

	body := parseXHTML(t, container[spine[0]])
	chapters := body.find("h3")
	require.Len(t, chapters, 2, "the second Chapter begins between sentences")
	assert.Equal(t, "c-1-1", chapters[0].Attrs["id"])
	assert.Equal(t, "Chapter 1", chapters[0].text())
	assert.Equal(t, "c-1-2", chapters[1].Attrs["id"])
	assert.Equal(t, "Chapter 2", chapters[1].text())
	assert.Len(t, body.find("p"), 2, "one paragraph per citation section")

	nav := parseXHTML(t, container["OEBPS/nav.xhtml"])
	toc := nav.findNav("toc")
	require.NotNil(t, toc)
	children := toc.direct("ol")[0].direct("li")[0].direct("ol")[0].direct("li")
	require.Len(t, children, 2)
	assert.Equal(t, "text/book-1.xhtml#c-1-1", children[0].direct("a")[0].Attrs["href"])
	assert.Equal(t, "text/book-1.xhtml#c-1-2", children[1].direct("a")[0].Attrs["href"])
}

// TestGeneratedEPUBAppliesNFCToThePublishedText proves the edition normalises
// the body text with NFC only, so Device text and the analysis agree.
func TestGeneratedEPUBAppliesNFCToThePublishedText(t *testing.T) {
	t.Parallel()
	decomposed := "λε\u0301γει"
	input := Input{
		Unit: ancientgreek.PreparedUnit{
			Result: analyzer.Result{
				Language:  classical.Language,
				Sentences: []analyzer.Sentence{manualSentence(decomposed, []string{decomposed}, 0)},
			},
			TokenCitations: [][]string{{"1"}},
		},
		Key: "xen-anab", Language: classical.Language,
		WorkTitle: "Anabasis", WorkAuthor: "Xenophon",
		OriginalTitle: "Ἀνάβασις", EditionLabel: "Marchant 1904",
		SourceFileName:   "tlg0032.tlg006.perseus-grc2_oga020_src.conllu",
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "oga/1",
		Credit: greekCredit(), ConstituentBooks: 1,
	}
	container := readContainer(t, generate(t, input))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	assert.Equal(t, norm.NFC.String(decomposed), strings.TrimSpace(bodyText(t, container[spine[0]])))
}

// TestGeneratedEPUBPackagesACoverImageOutsideTheSpine proves the cover is one
// deterministic SVG in the manifest, marked as the cover image and never read in
// the spine.
func TestGeneratedEPUBPackagesACoverImageOutsideTheSpine(t *testing.T) {
	t.Parallel()
	container := readContainer(t, generate(t, greekInput(t)))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])

	covers := 0
	for _, item := range packageDocument.Manifest.Items {
		if item.Properties != "cover-image" {
			continue
		}
		covers++
		assert.Equal(t, "cover-image", item.ID)
		assert.Equal(t, "cover.svg", item.Href)
		assert.Equal(t, "image/svg+xml", item.MediaType)
	}
	require.Equal(t, 1, covers, "exactly one cover-image item")
	_, ok := container["OEBPS/cover.svg"]
	require.True(t, ok, "the manifest references a cover file in the container")

	for _, entry := range spineEntries(t, container, packageDocument) {
		assert.NotEqual(t, "OEBPS/cover.svg", entry, "the cover is not in the spine")
	}
}

// TestGeneratedEPUBCoverMirrorsTheGeneratedCover proves the SVG carries the
// same values and title sizing steps as the web GeneratedCover.
func TestGeneratedEPUBCoverMirrorsTheGeneratedCover(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, language, title, original, author string
		wantLabel, wantTitle, wantLang          string
		wantFontSize                            int
	}{
		{"Greek original title", "grc", "Anabasis", "Ἀνάβασις", "Xenophon", "Greek", "Ἀνάβασις", "grc", 42},
		{"Latin original title", "la", "On Old Age", "Cato Maior De Senectute", "Cicero", "Latin", "Cato Maior De Senectute", "la", 34},
		{"repeated original title shows the English title once", "la", "Germania", "germania", "Tacitus", "Latin", "Germania", "en", 42},
		{"no original title shows the English title", "la", "Aeneid", "", "Virgil", "Latin", "Aeneid", "en", 42},
		{"long Greek title is set smaller", "grc", "Apology", "Ἀπολογία Σωκράτους πρὸς τοὺς δικαστὰς καὶ τὴν πόλιν", "Plato", "Greek", "Ἀπολογία Σωκράτους πρὸς τοὺς δικαστὰς καὶ τὴν πόλιν", "grc", 28},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input := latinInput(t)
			input.Language = tt.language
			input.WorkTitle = tt.title
			input.OriginalTitle = tt.original
			input.WorkAuthor = tt.author
			document := parseCover(t, readContainer(t, generate(t, input))["OEBPS/cover.svg"])

			var labels, titles, authors []string
			for _, text := range document.Texts {
				switch text.Class {
				case "cover__language":
					labels = append(labels, text.Value)
				case "cover__title":
					titles = append(titles, text.Value)
					assert.Equal(t, tt.wantFontSize, text.FontSize, "title sizing step")
					assert.Equal(t, tt.wantLang, text.Lang, "title language")
				case "cover__author":
					authors = append(authors, text.Value)
				}
			}
			assert.Equal(t, []string{tt.wantLabel}, labels)
			assert.Equal(t, tt.wantTitle, strings.Join(titles, " "))
			assert.Equal(t, []string{tt.author}, authors)
		})
	}
}

// TestGeneratedEPUBCoverEmbedsNoFont proves the cover uses generic font
// families and no font file or web font reference.
func TestGeneratedEPUBCoverEmbedsNoFont(t *testing.T) {
	t.Parallel()
	svg := string(readContainer(t, generate(t, greekInput(t)))["OEBPS/cover.svg"])
	assert.NotContains(t, svg, "@font-face")
	assert.NotContains(t, svg, "url(")
	document := parseCover(t, []byte(svg))
	require.NotEmpty(t, document.Texts)
	for _, text := range document.Texts {
		assert.Contains(t, []string{"serif", "sans-serif"}, text.FontFamily)
	}
}

// coverText is the parsed text element of the generated cover.
type coverText struct {
	Class      string `xml:"class,attr"`
	Lang       string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	FontFamily string `xml:"font-family,attr"`
	FontSize   int    `xml:"font-size,attr"`
	Value      string `xml:",chardata"`
}

type coverDocument struct {
	Texts []coverText `xml:"text"`
}

func parseCover(t *testing.T, data []byte) coverDocument {
	t.Helper()
	var document coverDocument
	require.NoError(t, xml.Unmarshal(data, &document))
	return document
}

// TestGeneratedEPUBReadsLatinMetadata proves the OPF carries the bare Latin tag
// and the Work's identifier without a revision.
func TestGeneratedEPUBReadsLatinMetadata(t *testing.T) {
	t.Parallel()
	input := latinInput(t)
	document := generate(t, input)
	container := readContainer(t, document)
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	assert.Equal(t, []string{"la"}, packageDocument.Metadata.Languages)
	assert.Equal(t, []string{"Caesar"}, packageDocument.Metadata.Creators)
	assert.Equal(t, "urn:mouseion:classical:caes-gal", packageDocument.Metadata.Identifiers[0].Value)
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 1, "a Work without constituent books is one file")
	assert.NotContains(t, string(container[spine[0]]), "xml:lang")
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])))
}

// TestGeneratedEPUBRunsTitlePageImprintAndColophon proves the spine visits the
// title page, the imprint, every constituent book and the colophon, and that
// each matter page carries exactly the values the edition declares.
func TestGeneratedEPUBRunsTitlePageImprintAndColophon(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	container := readContainer(t, generate(t, input))
	document := parsePackage(t, container["OEBPS/package.opf"])

	t.Run("spine order", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"OEBPS/text/titlepage.xhtml",
			"OEBPS/text/imprint.xhtml",
			"OEBPS/text/book-1.xhtml",
			"OEBPS/text/book-2.xhtml",
			"OEBPS/text/colophon.xhtml",
		}, spineEntries(t, container, document))
	})

	t.Run("title page", func(t *testing.T) {
		t.Parallel()
		titlePage := string(container["OEBPS/text/titlepage.xhtml"])
		for _, want := range []string{"Anabasis", "Xenophon", "Ἀνάβασις", `lang="grc"`, `xml:lang="grc"`} {
			require.Contains(t, titlePage, want)
		}
	})

	t.Run("imprint", func(t *testing.T) {
		t.Parallel()
		imprint := collapsed(bodyText(t, container["OEBPS/text/imprint.xhtml"]))
		for _, want := range []string{
			"Marchant 1904",
			"Perseus Digital Library",
			"Opera Graeca Adnotata (OGA) v0.2.0",
			"10.5281/zenodo.15199546",
			"https://github.com/mgbilby/oga_src",
			"lemmas and other annotations of the OGA release are not included",
			"normalised the text's Unicode and spacing",
			"ano teleia",
			"words and their order are unchanged",
		} {
			require.Contains(t, imprint, want)
		}
		require.NotContains(t, imprint, "question mark", "the Greek spacing rule joins no question mark")
	})

	t.Run("licence", func(t *testing.T) {
		t.Parallel()
		imprintFile := string(container["OEBPS/text/imprint.xhtml"])
		require.Contains(t, imprintFile, `href="https://creativecommons.org/licenses/by-sa/4.0/"`, "the imprint links the licence deed")
	})

	t.Run("colophon", func(t *testing.T) {
		t.Parallel()
		colophon := collapsed(bodyText(t, container["OEBPS/text/colophon.xhtml"]))
		require.Equal(t, collapsed(
			"Reading unit: xen-anab",
			"Source file: tlg0032.tlg006.perseus-grc2_oga020_src.conllu",
			"Source file SHA-256: "+input.SourceFileSHA256,
			"Interpretation version: oga/1",
			"Generator: classical-epub/1"), colophon)
	})

	// Nothing learner-, Book-, revision- or deployment-specific may appear
	// anywhere in the file, including the OPF and the matter pages. The
	// package's dcterms:modified is the generator version's declared date, not
	// the clock, so it is the one permitted date; the colophon's exact
	// equality above already shows it carries none.
	t.Run("portable bytes", func(t *testing.T) {
		t.Parallel()
		uuid := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
		for name, content := range container {
			text := string(content)
			for _, absent := range []string{"Revision", "revision", "owner", "Book id", "deployment"} {
				require.NotContains(t, text, absent, name)
			}
			require.NotRegexp(t, uuid, text, name)
		}
	})
}

// TestGeneratedEPUBReadsLatinMatter proves the Latin fixture sets the original
// title in Latin and credits the OLA release.
func TestGeneratedEPUBReadsLatinMatter(t *testing.T) {
	t.Parallel()
	input := latinInput(t)
	container := readContainer(t, generate(t, input))
	document := parsePackage(t, container["OEBPS/package.opf"])

	t.Run("title page", func(t *testing.T) {
		t.Parallel()
		titlePage := string(container["OEBPS/text/titlepage.xhtml"])
		for _, want := range []string{"The Gallic War", "Caesar", "De Bello Gallico", `lang="la"`, `xml:lang="la"`} {
			require.Contains(t, titlePage, want)
		}
	})

	t.Run("imprint", func(t *testing.T) {
		t.Parallel()
		imprint := collapsed(bodyText(t, container["OEBPS/text/imprint.xhtml"]))
		for _, want := range []string{
			"Holmes 1914",
			"Opera Latina Adnotata (OLA) v0.2.0",
			"10.5281/zenodo.15183688",
			"https://github.com/OperaLatinaAdnotata/OLA",
			"question mark",
			"words and their order are unchanged",
		} {
			require.Contains(t, imprint, want)
		}
		require.NotContains(t, imprint, "ano teleia", "the Latin spacing rule is stated in its own terms")
	})

	t.Run("package sources", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{
			"urn:cts:latinLit:phi0448.phi001.perseus-lat2",
			"https://doi.org/10.5281/zenodo.15183688",
		}, document.Metadata.Sources)
		require.Equal(t, []string{"la"}, document.Metadata.Languages)
	})
}

// TestPerseusCTSURN proves the CTS URN is derived from the pinned file name's
// work and edition token, not from splitting on a separator.
func TestPerseusCTSURN(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, want string
	}{
		{"tlg0032.tlg006.perseus-grc2_oga020_src.conllu", "urn:cts:greekLit:tlg0032.tlg006.perseus-grc2"},
		{"tlg0059.tlg003.perseus-grc2_oga020_src.conllu", "urn:cts:greekLit:tlg0059.tlg003.perseus-grc2"},
		{"conllu/sentence-seg.ola.phi0448.phi001.perseus-lat2.tok01_sentence-seg01.predicted.conllu", "urn:cts:latinLit:phi0448.phi001.perseus-lat2"},
		{"xen-anab.conllu", ""},
		{"tlg0032.tlg006.perseus-grc2x.conllu", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, ok := perseusCTSURN(test.name)
			assert.Equal(t, test.want != "", ok)
			assert.Equal(t, test.want, got)
		})
	}
}

// TestGeneratedEPUBRefusesAMissingCredit proves a source file name without a
// Perseus CTS edition and an incomplete credit are refused before any bytes are
// made.
func TestGeneratedEPUBRefusesAMissingCredit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*Input)
		want   string
	}{
		{"credit", func(in *Input) { in.Credit = classical.TextCredit{} }, "source layer credit is required"},
		{"edition", func(in *Input) { in.EditionLabel = "" }, "Edition label is required"},
		{"source file", func(in *Input) { in.SourceFileName = "" }, "source file name is required"},
		{"cts", func(in *Input) { in.SourceFileName = "xen-anab.conllu" }, "names no Perseus CTS edition"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			input := greekInput(t)
			test.mutate(&input)
			_, _, err := Generate(input)
			require.ErrorContains(t, err, test.want)
		})
	}
}

// TestGeneratedEPUBIsDeterministic proves two runs give identical bytes. The
// Definition revision and Book identity cannot change the bytes because Input
// carries neither: they are structural non-inputs, not test cases.
func TestGeneratedEPUBIsDeterministic(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	first := generate(t, input)
	second := generate(t, input)
	require.Equal(t, first, second, "two runs differ")
}

// TestGoldenFixture pins the fixture EPUB's bytes, SHA-256 and Document digest
// to the generator version. A byte change without updating the fixture and
// version fails. Run with -update-classical-epub-golden to rewrite the fixture.
func TestGoldenFixture(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	got := generate(t, input)
	fixturePath := filepath.Join("testdata", "golden.epub")
	if *updateGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(fixturePath), 0o750))
		require.NoError(t, os.WriteFile(fixturePath, got, 0o600))
	}
	want, err := os.ReadFile(fixturePath) //nolint:gosec // fixed testdata path
	require.NoError(t, err, "run the test with -update-classical-epub-golden to create the fixture")
	require.Equal(t, want, got, "the generated bytes changed; update the fixture and goldens, and bump the version off the shared branch")

	assert.Equal(t, "classical-epub/1", GeneratorVersion, "golden values belong to the generator version")
	assert.Equal(t, "sha256:93b7a7058cbf8499f5046ee5a818a10d060c11df690a3e7021c98b59d85ecce4", domain.EPUBContentDigest(got))
	assert.Equal(t, "f3c89590878ddbb9152beb56c3007145", download.PartialMD5Of(got))
}

// greekInput builds the golden cut from the Anabasis fixture, whose sentences
// span two constituent books.
func greekInput(t *testing.T) Input {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	return ogaInput(t, data, "xen-anab", "Anabasis", "1.1.1", "2.1.1", 2)
}

// dialogueInput builds a cut whose first sentence is an all-capital dialogue
// speaker label followed by the Anabasis fixture's running text.
func dialogueInput(t *testing.T) Input {
	t.Helper()
	running, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	data := append(speakerLabelSource(), running...)
	return ogaInput(t, data, "xen-dialogue", "Anabasis", "1.1.1", "1.1.2", 2)
}

// ogaInput cuts an OGA source into the input fixture.
func ogaInput(t *testing.T, data []byte, key, title, start, end string, constituentBooks int) Input {
	t.Helper()
	sum := sha256.Sum256(data)
	definition := domain.ReadingUnitDefinition{
		Key: key, Language: classical.Language, WorkTitle: title, WorkAuthor: "Xenophon",
		OriginalTitle: "Ἀνάβασις", EditionLabel: "Marchant 1904", CitationStart: start, CitationEnd: end,
		SourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)
	return Input{
		Unit: unit, Key: definition.Key, Language: definition.Language,
		WorkTitle: definition.WorkTitle, WorkAuthor: definition.WorkAuthor,
		OriginalTitle: definition.OriginalTitle, EditionLabel: definition.EditionLabel,
		SourceFileName:   definition.SourceFileName,
		SourceFileSHA256: definition.SourceFileSHA256, InterpretationVersion: definition.InterpretationVersion,
		Credit: greekCredit(), ConstituentBooks: constituentBooks,
	}
}

// speakerLabelSource renders one all-capital dialogue speaker label the existing
// detection recognises.
func speakerLabelSource() []byte {
	return []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.1.1",
		"# text = ΣΩ .",
		"# sent_id = label",
		"1\tΣΩ\tσω\tn\tn-s---mv-\tCase=v|Gender=m|Number=s\t0\tExD\t_\tt_101|0|ref=Xen. Anab._1.1.1",
		"2\t.\t.\tu\tu--------\t_\t1\tAuxK\t_\tt_102|t_101|ref=Xen. Anab._1.1.1",
		"",
		"",
	}, "\n"))
}

// oneLevelInput builds a Work cited by a single component, such as a Stephanus
// page or a section.
func oneLevelInput(t *testing.T) Input {
	t.Helper()
	first := "Gallia est."
	second := "Omnis diuisa."
	unit := ancientgreek.PreparedUnit{
		Result: analyzer.Result{
			Language: classical.LanguageLatin,
			Sentences: []analyzer.Sentence{
				manualSentence(first, []string{"Gallia", "est", "."}, 0),
				manualSentence(second, []string{"Omnis", "diuisa", "."}, len([]rune(first))+1),
			},
		},
		TokenCitations: [][]string{
			{"43", "43", "43"},
			{"44", "44", "44"},
		},
	}
	return Input{
		Unit: unit, Key: "plato-crito", Language: classical.LanguageLatin,
		WorkTitle: "Crito", WorkAuthor: "Plato",
		EditionLabel:     "Holmes 1914",
		SourceFileName:   "conllu/sentence-seg.ola.phi0448.phi001.perseus-lat2.tok01_sentence-seg01.predicted.conllu",
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "ola/1",
		Credit: latinCredit(), ConstituentBooks: 1,
	}
}

// fusedSentenceInput builds a cut whose single sentence has tokens in two books.
func fusedSentenceInput(t *testing.T) Input {
	t.Helper()
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.10.19",
		"# text = x",
		"# sent_id = 1",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.10.19",
		"2\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_2|0|ref=Xen. Anab._2.1.1",
		"",
	}, "\n"))
	sum := sha256.Sum256(data)
	definition := domain.ReadingUnitDefinition{
		Key: "xen-fused", Language: classical.Language, WorkTitle: "Anabasis", WorkAuthor: "Xenophon",
		OriginalTitle: "Ἀνάβασις", EditionLabel: "Marchant 1904", CitationStart: "1.10.19", CitationEnd: "2.1.1",
		SourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)
	return Input{
		Unit: unit, Key: definition.Key, Language: definition.Language,
		WorkTitle: definition.WorkTitle, WorkAuthor: definition.WorkAuthor,
		OriginalTitle: definition.OriginalTitle, EditionLabel: definition.EditionLabel,
		SourceFileName:   definition.SourceFileName,
		SourceFileSHA256: definition.SourceFileSHA256, InterpretationVersion: definition.InterpretationVersion,
		Credit: greekCredit(), ConstituentBooks: 2,
	}
}

// latinInput builds a one-book Latin cut without a constituent book boundary.
func latinInput(t *testing.T) Input {
	t.Helper()
	first := "Gallia est omnis diuisa."
	second := "Quarum unam incolunt Belgae, Aquitani?"
	unit := ancientgreek.PreparedUnit{
		UnitKey: "caes-gal",
		Result: analyzer.Result{
			Language: classical.LanguageLatin,
			Sentences: []analyzer.Sentence{
				manualSentence(first, []string{"Gallia", "est", "omnis", "diuisa", "."}, 0),
				manualSentence(second, []string{"Quarum", "unam", "incolunt", "Belgae", ",", "Aquitani", "?"}, len([]rune(first))+1),
			},
		},
		TokenCitations: [][]string{
			{"1.pr.1", "1.pr.1", "1.pr.1", "1.pr.1", "1.pr.1"},
			{"1.1a", "1.1a", "1.1a", "1.1a", "1.2", "1.2", "1.2"},
		},
	}
	return Input{
		Unit: unit, Key: "caes-gal", Language: classical.LanguageLatin,
		WorkTitle: "The Gallic War", WorkAuthor: "Caesar",
		OriginalTitle: "De Bello Gallico", EditionLabel: "Holmes 1914",
		SourceFileName:   "conllu/sentence-seg.ola.phi0448.phi001.perseus-lat2.tok01_sentence-seg01.predicted.conllu",
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "ola/1",
		Credit: latinCredit(), ConstituentBooks: 1,
	}
}

// greekCredit is the OGA text layer's imprint credit.
func greekCredit() classical.TextCredit {
	return classical.TextCredit{
		ReleaseName: "Opera Graeca Adnotata", Abbreviation: "OGA", Release: "v0.2.0",
		DOI: "10.5281/zenodo.15199546", RepositoryURL: "https://github.com/mgbilby/oga_src",
		Licence:    "CC BY-SA 4.0",
		LicenceURL: "https://creativecommons.org/licenses/by-sa/4.0/",
	}
}

// latinCredit is the OLA text layer's imprint credit.
func latinCredit() classical.TextCredit {
	return classical.TextCredit{
		ReleaseName: "Opera Latina Adnotata", Abbreviation: "OLA", Release: "v0.2.0",
		DOI: "10.5281/zenodo.15183688", RepositoryURL: "https://github.com/OperaLatinaAdnotata/OLA",
		Licence:    "CC BY-SA 4.0",
		LicenceURL: "https://creativecommons.org/licenses/by-sa/4.0/",
	}
}

// manualSentence locates each word's absolute rune offsets in text.
func manualSentence(text string, words []string, base int) analyzer.Sentence {
	baseOffset := uint64(base) //nolint:gosec // fixture offsets are small non-negative values
	sentence := analyzer.Sentence{Text: text, Location: analyzer.SourceLocation{StartOffset: baseOffset, EndOffset: baseOffset + uint64(len([]rune(text)))}}
	cursor := 0
	for _, word := range words {
		offset := strings.Index(text[cursor:], word)
		start := cursor + offset
		cursor = start + len(word)
		sentence.Tokens = append(sentence.Tokens, analyzer.Token{
			Surface:  word,
			Location: analyzer.SourceLocation{StartOffset: baseOffset + uint64(start), EndOffset: baseOffset + uint64(cursor)}, //nolint:gosec // fixture offsets are small non-negative values
		})
	}
	return sentence
}

func generate(t *testing.T, input Input) []byte {
	t.Helper()
	content, _ := generateWithRanges(t, input)
	return content
}

func generateWithRanges(t *testing.T, input Input) ([]byte, []TextRange) {
	t.Helper()
	content, ranges, err := Generate(input)
	require.NoError(t, err)
	return content, ranges
}

// textSpineIndexes returns the spine positions of the body text files.
func textSpineIndexes(spine []string) []int {
	var indexes []int
	for index, entry := range spine {
		if strings.HasPrefix(entry, "OEBPS/text/book-") {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

// firstTokenOffsetOfBook returns the absolute unit rune offset of the first
// printed token whose outermost citation component is book.
func firstTokenOffsetOfBook(t *testing.T, input Input, book string) uint64 {
	t.Helper()
	for sentenceIndex, sentence := range input.Unit.Result.Sentences {
		for tokenIndex, token := range sentence.Tokens {
			citation, ok := classical.ParseCitation(input.Unit.TokenCitations[sentenceIndex][tokenIndex])
			require.True(t, ok, "fixture citation %q is not a citation", input.Unit.TokenCitations[sentenceIndex][tokenIndex])
			if citation[0].String() == book {
				return token.Location.StartOffset
			}
		}
	}
	t.Fatalf("the cut has no token in book %s", book)
	return 0
}

// unitTextEnd is the end offset of the unit's text.
func inputTextEnd(input Input) uint64 {
	return input.Unit.Result.Sentences[len(input.Unit.Result.Sentences)-1].Location.EndOffset
}

func readContainer(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	files := make(map[string][]byte, len(reader.File))
	for _, entry := range reader.File {
		r, err := entry.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		files[entry.Name] = content
	}
	require.Equal(t, "application/epub+zip", string(files["mimetype"]))
	return files
}

type packageOPF struct {
	Language string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	Metadata struct {
		Identifiers []struct {
			ID    string `xml:"id,attr"`
			Value string `xml:",chardata"`
		} `xml:"http://purl.org/dc/elements/1.1/ identifier"`
		Titles     []string `xml:"http://purl.org/dc/elements/1.1/ title"`
		Creators   []string `xml:"http://purl.org/dc/elements/1.1/ creator"`
		Languages  []string `xml:"http://purl.org/dc/elements/1.1/ language"`
		Publishers []string `xml:"http://purl.org/dc/elements/1.1/ publisher"`
		Rights     []string `xml:"http://purl.org/dc/elements/1.1/ rights"`
		Sources    []string `xml:"http://purl.org/dc/elements/1.1/ source"`
		Metas      []struct {
			Property string `xml:"property,attr"`
			Value    string `xml:",chardata"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest struct {
		Items []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			MediaType  string `xml:"media-type,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		TOC      string `xml:"toc,attr"`
		ItemRefs []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func parsePackage(t *testing.T, data []byte) packageOPF {
	t.Helper()
	var document packageOPF
	require.NoError(t, xml.Unmarshal(data, &document))
	return document
}

func parseMeta(document packageOPF, property string) *string {
	for _, meta := range document.Metadata.Metas {
		if meta.Property == property {
			return &meta.Value
		}
	}
	return nil
}

func hasNCX(document packageOPF) bool {
	for _, item := range document.Manifest.Items {
		if item.MediaType == "application/x-dtbncx+xml" {
			return true
		}
	}
	return false
}

// bodyEntries resolves the spine's itemrefs to the body files, in spine order.
func bodyEntries(t *testing.T, container map[string][]byte, document packageOPF) []string {
	t.Helper()
	var entries []string
	for _, entry := range spineEntries(t, container, document) {
		if strings.HasPrefix(entry, "OEBPS/text/book-") {
			entries = append(entries, entry)
		}
	}
	return entries
}

// spineEntries resolves the spine's itemrefs to container entries.
func spineEntries(t *testing.T, container map[string][]byte, document packageOPF) []string {
	t.Helper()
	hrefs := make(map[string]string, len(document.Manifest.Items))
	for _, item := range document.Manifest.Items {
		hrefs[item.ID] = "OEBPS/" + item.Href
	}
	entries := make([]string, 0, len(document.Spine.ItemRefs))
	for _, itemRef := range document.Spine.ItemRefs {
		entry, ok := hrefs[itemRef.IDRef]
		require.True(t, ok, "spine names an unknown manifest item %s", itemRef.IDRef)
		require.Contains(t, container, entry)
		entries = append(entries, entry)
	}
	return entries
}

// bodyText returns the character data inside <body>, excluding head content and
// division headings. Headings are edition structure, not published text.
func bodyText(t *testing.T, data []byte) string {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var text strings.Builder
	inBody := false
	headingDepth := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "body":
				inBody = true
			case "h1", "h2", "h3":
				if inBody {
					headingDepth++
				}
			}
		case xml.EndElement:
			switch element.Name.Local {
			case "body":
				inBody = false
			case "h1", "h2", "h3":
				if headingDepth > 0 {
					headingDepth--
				}
			}
		case xml.CharData:
			if inBody && headingDepth == 0 {
				text.Write(element)
			}
		}
	}
	return text.String()
}

// sentenceTexts returns the cut's published sentences after NFC.
func sentenceTexts(input Input) []string {
	texts := make([]string, len(input.Unit.Result.Sentences))
	for i, sentence := range input.Unit.Result.Sentences {
		texts[i] = norm.NFC.String(sentence.Text)
	}
	return texts
}

func collapsed(parts ...string) string {
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

// xhtmlNode is one element of a parsed XHTML file with its character data.
type xhtmlNode struct {
	Name     string
	Attrs    map[string]string
	chars    strings.Builder
	children []*xhtmlNode
}

// parseXHTML reads an XHTML file into an element tree. The fixtures are
// well-formed, so encoding/xml is enough and adds no dependency.
func parseXHTML(t *testing.T, data []byte) *xhtmlNode {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(data))
	root := &xhtmlNode{Name: "#document", Attrs: map[string]string{}}
	stack := []*xhtmlNode{root}
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		switch element := token.(type) {
		case xml.StartElement:
			node := &xhtmlNode{Name: element.Name.Local, Attrs: map[string]string{}}
			for _, attribute := range element.Attr {
				node.Attrs[attribute.Name.Local] = attribute.Value
			}
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, node)
			stack = append(stack, node)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			stack[len(stack)-1].chars.Write(element)
		}
	}
	return root
}

// find returns every descendant with the given element name.
func (n *xhtmlNode) find(name string) []*xhtmlNode {
	var found []*xhtmlNode
	for _, child := range n.children {
		if child.Name == name {
			found = append(found, child)
		}
		found = append(found, child.find(name)...)
	}
	return found
}

// findClass returns every descendant with the element name and CSS class.
func (n *xhtmlNode) findClass(name, class string) []*xhtmlNode {
	var found []*xhtmlNode
	for _, child := range n.children {
		if child.Name == name && child.hasClass(class) {
			found = append(found, child)
		}
		found = append(found, child.findClass(name, class)...)
	}
	return found
}

// findNav returns the nav element with the given epub:type.
func (n *xhtmlNode) findNav(navType string) *xhtmlNode {
	for _, child := range n.find("nav") {
		if child.Attrs["type"] == navType {
			return child
		}
	}
	return nil
}

// direct returns the direct children with the given element name.
func (n *xhtmlNode) direct(name string) []*xhtmlNode {
	var found []*xhtmlNode
	for _, child := range n.children {
		if child.Name == name {
			found = append(found, child)
		}
	}
	return found
}

func (n *xhtmlNode) hasClass(class string) bool {
	return slices.Contains(strings.Fields(n.Attrs["class"]), class)
}

// text returns all character data inside the element.
func (n *xhtmlNode) text() string {
	var text strings.Builder
	text.WriteString(n.chars.String())
	for _, child := range n.children {
		text.WriteString(child.text())
	}
	return text.String()
}

// assertSectionAnchor checks a paragraph's citation anchor.
func assertSectionAnchor(t *testing.T, paragraph *xhtmlNode, id, number string) {
	t.Helper()
	anchors := paragraph.find("span")
	require.NotEmpty(t, anchors)
	found := false
	for _, anchor := range anchors {
		if anchor.Attrs["id"] == id {
			found = true
			assert.Equal(t, number, anchor.Attrs["data-n"])
			assert.Equal(t, "cite", anchor.Attrs["class"])
		}
	}
	assert.True(t, found, "paragraph has no anchor %s", id)
}
