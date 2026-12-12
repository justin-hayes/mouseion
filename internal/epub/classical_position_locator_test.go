package epub

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestClassicalTraceAcceptsTheEndOfItsSlice covers a Read span end xpointer at
// the last character's end: the trace offset one past the last character is the
// slice's exclusive end, not a miss.
func TestClassicalTraceAcceptsTheEndOfItsSlice(t *testing.T) {
	t.Parallel()
	trace := classicalTrace{
		groups: []classicalGroup{{start: 0, leading: 0, length: 3}},
		slice:  []int{0, 1, 2},
		end:    3,
	}
	mark := textMark{group: 0, offset: 3}

	traced, ok := trace.textOffset(mark)
	require.True(t, ok, "a mark just past the last character is in the trace")
	offset, ok := trace.sliceOffset(traced)
	require.True(t, ok, "the end of the trace maps to the slice's end")
	require.Equal(t, 3, offset, "the end of the last group is the slice's exclusive end")
}

// TestNFCUnitOffsetsMapANonComposingSegmentToItsSourceRunes covers a Greek
// vowel with an accent that has no precomposed form: the segment keeps two
// runes, and each maps to its own source rune rather than both to the vowel's.
func TestNFCUnitOffsetsMapANonComposingSegmentToItsSourceRunes(t *testing.T) {
	t.Parallel()
	text := "α\u0330"

	normalized, offsets := nfcRuneOffsets(text)

	require.Equal(t, text, normalized, "the accent has no precomposed form")
	assert.Equal(t, []int{0, 1}, offsets)
}

// TestNFCUnitOffsetsComposeASegmentIntoOneRune covers the other shape: two
// source runes that NFC composes into one, which maps to the first.
func TestNFCUnitOffsetsComposeASegmentIntoOneRune(t *testing.T) {
	t.Parallel()
	normalized, offsets := nfcRuneOffsets("e\u0301")

	require.Equal(t, "é", normalized)
	assert.Equal(t, []int{0}, offsets)
}

// classicalTestEPUB builds a one-spine-item EPUB whose only document is the
// XHTML given, as the generator lays a classical Book's spine file out.
func classicalTestEPUB(t *testing.T, xhtml string) []byte {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"mimetype": "application/epub+zip",
		"META-INF/container.xml": `<?xml version="1.0" encoding="UTF-8"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
  <rootfiles><rootfile full-path="OEBPS/package.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`,
		"OEBPS/package.opf": `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="book-id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="book-id">urn:mouseion:classical-locator-test</dc:identifier><dc:title>Test</dc:title>
  </metadata>
  <manifest><item id="chapter" href="chapter.xhtml" media-type="application/xhtml+xml"/></manifest>
  <spine><itemref idref="chapter"/></spine>
</package>`,
		"OEBPS/chapter.xhtml": xhtml,
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	return testutil.ZipDirectory(t, root)
}

func TestClassicalTraceRejectsAMarkOutsideItsGroups(t *testing.T) {
	t.Parallel()
	trace := classicalTrace{
		groups: []classicalGroup{{start: 0, leading: 0, length: 3}},
		slice:  []int{0, 1, 2},
	}

	cases := []struct {
		name string
		mark textMark
	}{
		{"before the first group", textMark{group: -1}},
		{"past the last group", textMark{group: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, ok := trace.textOffset(tc.mark)
			require.False(t, ok, "a mark outside the groups is not traced text")
		})
	}
}

func TestClassicalTraceRejectsAMarkPastItsSlice(t *testing.T) {
	t.Parallel()
	trace := classicalTrace{
		groups: []classicalGroup{{start: 0, leading: 0, length: 5}},
		slice:  []int{0, 1, 2},
	}

	_, ok := trace.textOffset(textMark{group: 0, offset: 5})
	require.False(t, ok, "a trace that runs past its slice is not a position")
}

func TestClassicalTraceRejectsAnOffsetOutsideItsSlice(t *testing.T) {
	t.Parallel()
	trace := classicalTrace{slice: []int{0, 1, 2}, end: 3}

	cases := []struct {
		name   string
		offset int
	}{
		{"a negative offset", -1},
		{"an offset past the exclusive end", 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, ok := trace.sliceOffset(tc.offset)
			require.False(t, ok, "only offsets inside the slice, and its end, map")
		})
	}
}

func TestMapSliceOffsetsRejectsTextThatDoesNotReproduceTheSlice(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		traced string
		slice  string
		source []int
	}{
		{"a space where the slice has a character", "a b", "ab", []int{0, 1}},
		{"a character that differs", "ac", "ab", []int{0, 1}},
		{"a character left after the trace ends", "a", "ab", []int{0, 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			offsets, ok := mapSliceOffsets([]rune(tc.traced), []rune(tc.slice), tc.source)
			require.False(t, ok)
			require.Nil(t, offsets)
		})
	}
}

func TestOnlySpaceDistinguishesWhitespaceFromWords(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"whitespace alone", " \t\n", true},
		{"a word", " a ", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, onlySpace([]rune(tc.text)))
		})
	}
}

func TestClassicalFirstCharacterSkipsWhatTheSliceDoesNotHold(t *testing.T) {
	t.Parallel()
	marked := &domNode{name: "", token: 1, text: []rune("x")}
	walk := spineWalk{trace: &textTrace{marks: map[int][]textMark{1: {{group: 0, offset: 0}}}}}
	trace := classicalTrace{groups: []classicalGroup{{start: 0, leading: 0, length: 1}}, slice: []int{0}}

	cases := []struct {
		name string
		node *domNode
	}{
		{"a whitespace-only text node", &domNode{name: "p", children: []*domNode{{name: "", text: []rune("  ")}, marked}}},
		{"a text node the extractor skipped", &domNode{name: "p", children: []*domNode{{name: "", token: 2, text: []rune("x")}, marked}}},
		{"text below a child element", &domNode{name: "p", children: []*domNode{{name: "span", children: []*domNode{marked}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			traced, ok := walk.firstClassicalCharacter(tc.node, trace)
			require.True(t, ok)
			require.Equal(t, 0, traced, "the first character the slice holds")
		})
	}
	t.Run("no sentence text below the node", func(t *testing.T) {
		t.Parallel()
		_, ok := walk.firstClassicalCharacter(&domNode{name: "p"}, trace)
		require.False(t, ok)
	})
}

func TestClassicalFirstCharacterAfterAHeadingFallsToWhatFollows(t *testing.T) {
	t.Parallel()
	marked := &domNode{name: "", token: 1, text: []rune("x")}
	walk := spineWalk{trace: &textTrace{marks: map[int][]textMark{1: {{group: 0, offset: 0}}}}}
	trace := classicalTrace{groups: []classicalGroup{{start: 0, leading: 0, length: 1}}, slice: []int{0}}

	t.Run("the text after the heading", func(t *testing.T) {
		t.Parallel()
		root := &domNode{name: "html"}
		body := &domNode{name: "body", parent: root}
		root.children = []*domNode{body}
		heading := &domNode{name: "h2", parent: body}
		body.children = []*domNode{heading, {name: "p", parent: body, children: []*domNode{marked}}}

		traced, ok := walk.firstClassicalCharacterAfter(heading, trace)
		require.True(t, ok)
		require.Equal(t, 0, traced)
	})
	t.Run("no text after the heading", func(t *testing.T) {
		t.Parallel()
		root := &domNode{name: "html"}
		body := &domNode{name: "body", parent: root}
		root.children = []*domNode{body}
		heading := &domNode{name: "h2", parent: body}
		body.children = []*domNode{heading, {name: "p", parent: body}}

		_, ok := walk.firstClassicalCharacterAfter(heading, trace)
		require.False(t, ok)
	})
	t.Run("a node its parent does not hold", func(t *testing.T) {
		t.Parallel()
		node := &domNode{name: "h2", parent: &domNode{name: "body"}}

		_, ok := walk.firstClassicalCharacterAfter(node, trace)
		require.False(t, ok)
	})
}

// TestClassicalElementPlacementAtAnEmptyElementUsesTheSliceEnd covers the new
// rule at the classical locator: an element the path names with no slice text
// and no text after it places at the slice's end, not the unit.
func TestClassicalElementPlacementAtAnEmptyElementUsesTheSliceEnd(t *testing.T) {
	t.Parallel()
	document := &domNode{}
	html := &domNode{name: "html", parent: document}
	body := &domNode{name: "body", parent: html}
	div := &domNode{name: "div", parent: body}
	document.children = []*domNode{html}
	html.children = []*domNode{body}
	body.children = []*domNode{div}
	walk := spineWalk{root: document}

	location := walk.locateClassicalElement([]xpointerStep{{name: "body"}, {name: "div"}}, classicalTrace{end: 7})
	require.Equal(t, domain.PositionPrecisionElement, location.Precision)
	require.Equal(t, 7, location.Offset)
}

func TestIndexOfReportsANodeItsParentDoesNotHold(t *testing.T) {
	t.Parallel()
	require.Equal(t, -1, indexOf([]*domNode{{name: "a"}}, &domNode{name: "b"}))
}

func TestLocateClassicalPositionKeepsTheUnitForAnUnparseableXPointer(t *testing.T) {
	t.Parallel()
	location, err := LocateClassicalPosition(nil, 0, "42", "text")

	require.NoError(t, err)
	require.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	require.Zero(t, location.Offset)
}

func TestLocateClassicalPositionReportsBytesThatAreNotAnEPUB(t *testing.T) {
	t.Parallel()
	_, err := LocateClassicalPosition([]byte("not an epub"), 0, "/body/DocFragment[1]/body/p[1]/text().0", "")

	require.ErrorIs(t, err, ErrInvalidEPUB)
}

func TestLocateClassicalPositionReportsMalformedXHTML(t *testing.T) {
	t.Parallel()
	data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>abc</body></html>`)

	_, err := LocateClassicalPosition(data, 0, "/body/DocFragment[1]/body/p[1]/text().0", "abc")
	require.ErrorContains(t, err, "malformed XHTML")
}

func TestLocateClassicalPositionMapsACharacterIntoItsSlice(t *testing.T) {
	t.Parallel()
	data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>abc</p></body></html>`)

	location, err := LocateClassicalPosition(data, 0, "/body/DocFragment[1]/body/p[1]/text().1", "abc")
	require.NoError(t, err)
	require.Equal(t, domain.PositionPrecisionExact, location.Precision)
	require.Equal(t, 1, location.Offset)
}

func TestLocateClassicalPositionPlacesAHeadingAtTheTextThatFollows(t *testing.T) {
	t.Parallel()
	data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><h2>Heading</h2><p>abc</p></body></html>`)

	location, err := LocateClassicalPosition(data, 0, "/body/DocFragment[1]/body/h2/text().0", "abc")
	require.NoError(t, err)
	require.Equal(t, domain.PositionPrecisionElement, location.Precision)
	require.Equal(t, 0, location.Offset, "the heading holds no slice text, so the paragraph starts the text")
}

func TestLocateClassicalPositionPlacesAnEmptyElementAtTheNextSliceText(t *testing.T) {
	t.Parallel()
	data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body>`+
		`<p>Erster Absatz.</p><p/><p>Zweiter Absatz.</p><p/></body></html>`)
	const sliceText = "Erster Absatz.\n\nZweiter Absatz."

	t.Run("an empty element mid-slice places where the next text begins", func(t *testing.T) {
		t.Parallel()
		location, err := LocateClassicalPosition(data, 0, "/body/DocFragment[1]/body/p[2]", sliceText)
		require.NoError(t, err)
		require.Equal(t, domain.PositionPrecisionElement, location.Precision)
		require.Equal(t, len([]rune("Erster Absatz.\n\n")), location.Offset)
	})
	t.Run("a trailing empty element places at the slice end", func(t *testing.T) {
		t.Parallel()
		location, err := LocateClassicalPosition(data, 0, "/body/DocFragment[1]/body/p[4]", sliceText)
		require.NoError(t, err)
		require.Equal(t, domain.PositionPrecisionElement, location.Precision)
		require.Equal(t, len([]rune(sliceText)), location.Offset)
	})
}

func TestLocateClassicalPositionPlacesAnEmptyInlineElementAtTheTextAfterIt(t *testing.T) {
	t.Parallel()
	data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body>`+
		`<p>Vor <span/>nach dem Absatz.</p></body></html>`)
	const sliceText = "Vor nach dem Absatz."

	location, err := LocateClassicalPosition(data, 0, "/body/DocFragment[1]/body/p[1]/span", sliceText)
	require.NoError(t, err)
	require.Equal(t, domain.PositionPrecisionElement, location.Precision)
	require.Equal(t, len([]rune("Vor ")), location.Offset)
}

func TestLocateClassicalPositionPlacesATrailingEmptyHeadingAtTheSliceEnd(t *testing.T) {
	t.Parallel()
	data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>abc</p><h2/></body></html>`)

	location, err := LocateClassicalPosition(data, 0, "/body/DocFragment[1]/body/h2", "abc")
	require.NoError(t, err)
	require.Equal(t, domain.PositionPrecisionElement, location.Precision)
	require.Equal(t, 3, location.Offset)
}

func TestLocateClassicalPositionKeepsAWholeTrailingHeadingOutOfTheSliceEndRule(t *testing.T) {
	t.Parallel()
	data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>abc</p><h2>Appendix</h2></body></html>`)

	location, err := LocateClassicalPosition(data, 0, "/body/DocFragment[1]/body/h2", "abc")
	require.NoError(t, err)
	require.Equal(t, domain.PositionPrecisionUnit, location.Precision, "the heading has text, so it is no empty element")
}

func TestLocateClassicalPositionSkipsATrimmedNoBreakSpaceBeforeTheNextText(t *testing.T) {
	t.Parallel()
	data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body>`+
		`<p>abc<img/>&#160;</p><p>def</p></body></html>`)
	const sliceText = "abc\n\ndef"

	location, err := LocateClassicalPosition(data, 0, "/body/DocFragment[1]/body/p[1]/img", sliceText)
	require.NoError(t, err)
	require.Equal(t, domain.PositionPrecisionElement, location.Precision)
	require.Equal(t, len([]rune("abc\n\n")), location.Offset, "the trimmed no-break space is no text of the slice")
}

func TestPlaceClassicalPositionKeepsTheUnitWhenItCannotPlace(t *testing.T) {
	t.Parallel()

	t.Run("bytes that are not an EPUB", func(t *testing.T) {
		t.Parallel()
		place, err := PlaceClassicalPosition([]byte("not an epub"), 0, "/body/DocFragment[1]/body/p[1]/text().0", "abc", 0, nil)
		require.NoError(t, err)
		require.Equal(t, domain.PositionPrecisionUnit, place.Precision)
	})
	t.Run("a document that cannot be walked", func(t *testing.T) {
		t.Parallel()
		data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>abc</body></html>`)
		_, err := PlaceClassicalPosition(data, 0, "/body/DocFragment[1]/body/p[1]/text().0", "abc", 0, nil)
		require.ErrorContains(t, err, "malformed XHTML")
	})
	t.Run("a unit with no sentence at the character", func(t *testing.T) {
		t.Parallel()
		data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>abc</p></body></html>`)
		place, err := PlaceClassicalPosition(data, 0, "/body/DocFragment[1]/body/p[1]/text().1", "abc", 0, nil)
		require.NoError(t, err)
		require.Equal(t, domain.PositionPrecisionUnit, place.Precision)
	})
	t.Run("a character inside a sentence", func(t *testing.T) {
		t.Parallel()
		data := classicalTestEPUB(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>abc</p></body></html>`)
		sentences := []domain.SentenceSpan{{Ordinal: 1, Text: "abc", Start: 10, End: 13}}
		place, err := PlaceClassicalPosition(data, 0, "/body/DocFragment[1]/body/p[1]/text().1", "abc", 10, sentences)
		require.NoError(t, err)
		require.Equal(t, domain.PositionPrecisionExact, place.Precision)
		require.Equal(t, int64(11), place.Offset)
		require.Equal(t, int64(1), place.Ordinal)
	})
}

func TestLocatorKeepsTheUnitForATraceThatNeverFinalizedItsGroup(t *testing.T) {
	t.Parallel()
	text := &domNode{name: "", token: 1, text: []rune("x")}
	paragraph := &domNode{name: "p", children: []*domNode{text}}
	body := &domNode{name: "body", children: []*domNode{paragraph}}
	html := &domNode{name: "html", children: []*domNode{body}}
	document := &domNode{children: []*domNode{html}}
	text.parent, paragraph.parent, body.parent, html.parent = paragraph, body, html, document
	walk := spineWalk{
		root:  document,
		trace: &textTrace{marks: map[int][]textMark{1: {{group: 5, offset: 0}}}},
	}

	t.Run("a character step whose group never finalized", func(t *testing.T) {
		t.Parallel()
		steps := []xpointerStep{{name: "body"}, {name: "p"}, {name: "text()"}}
		location := walk.locateSteps(steps, 0)
		require.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("a character in a text node the extractor skipped", func(t *testing.T) {
		t.Parallel()
		location := walk.locateCharacter(text)
		require.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("a text node with no marks", func(t *testing.T) {
		t.Parallel()
		skipped := &domNode{token: 2, text: []rune("x")}
		_, ok := walk.characterMark(skipped, 0)
		require.False(t, ok)
		location := walk.locateCharacter(skipped)
		require.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
}
