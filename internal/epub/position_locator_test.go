package epub

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// probeUnits is the probe fixture's units by DocFragment number, with the EPUB
// bytes the locator reads.
func probeUnits(t *testing.T) (map[int]ExtractedUnit, []byte) {
	t.Helper()
	data := fixtureDirectory(t, koreaderProbeFixture)
	book, err := extractBook(data)
	require.NoError(t, err)
	units := map[int]ExtractedUnit{}
	for _, unit := range book.ExtractedUnits.Units {
		units[int(unit.SpineIndex)+1] = unit //nolint:gosec // a fixture's small spine index
	}
	return units, data
}

func locateProbe(t *testing.T, data []byte, unit ExtractedUnit, xpointer string) PositionLocation {
	t.Helper()
	return locateProbeUnder(t, data, unit, domain.MatchedConvention{}, xpointer)
}

func locateProbeUnder(t *testing.T, data []byte, unit ExtractedUnit, matched domain.MatchedConvention, xpointer string) PositionLocation {
	t.Helper()
	location, err := LocatePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV2, matched, unit.Text)
	require.NoError(t, err)
	return location
}

// runeIndex is the code-point offset of the first occurrence of needle in text,
// or -1.
func runeIndex(text, needle string) int {
	before, _, found := strings.Cut(text, needle)
	if !found {
		return -1
	}
	return len([]rune(before))
}

// Expected offsets here are worked out by hand from the fixture's unit text, in
// code points, and checked against the capture's own words: the character the
// device reports at an xpointer must be the character of the unit text at the
// offset. Each case names the xpointer the device produced.
func TestLocatePositionHandCheckedOffsets(t *testing.T) {
	units, data := probeUnits(t)
	title := units[1].Text // "Erlkönig\n\nJohann Wolfgang von Goethe\n\n[P0] Prüfstück ..."
	require.Equal(t, 8+2+26+2, runeIndex(title, "[P0]"), "hand count: Erlkönig(8) + break(2) + name(26) + break(2)")
	cases := []struct {
		name     string
		fragment int
		xpointer string
		offset   int
	}{
		{"h1 start", 1, "/body/DocFragment[1]/body/h1/text().0", 0},
		{"the [P0] marker starts the third paragraph", 1, "/body/DocFragment[1]/body/p[2]/text().0", 38},
		{"Prüfstück, five characters into that paragraph", 1, "/body/DocFragment[1]/body/p[2]/text().5", 43},
		{"[P1] starts the first paragraph after the heading", 2, "/body/DocFragment[2]/body/p[1]/text()[1].0", len([]rune("Erster Teil")) + 2},
		{"a span's text", 2, "/body/DocFragment[2]/body/p[1]/span[1]/text().0", runeIndex(units[2].Text, "spät")},
		{"the nested span's text", 2, "/body/DocFragment[2]/body/p[1]/span[2]/span/text().0", runeIndex(units[2].Text, "Nacht")},
		{"the line after a <br/>", 2, "/body/DocFragment[2]/body/p[1]/text()[4].0", runeIndex(units[2].Text, "Es ist der Vater")},
		{"[P12] after a collapsed leading space", 2, "/body/DocFragment[2]/body/div/text()[2].1", runeIndex(units[2].Text, "[P12]")},
		{"a table cell", 2, "/body/DocFragment[2]/body/table/tr[2]/td[1]/text().0", runeIndex(units[2].Text, "[P6]")},
		{"the stop's last_xpointer, on the t of Töchter", 2, "/body/DocFragment[2]/body/p[3]/text()[1].15", runeIndex(units[2].Text, "[P7]") + 15},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			unit := units[tc.fragment]
			location := locateProbe(t, data, unit, tc.xpointer)
			require.Equal(t, domain.PositionPrecisionExact, location.Precision)
			assert.Equal(t, tc.offset, location.Offset)
		})
	}
	t.Run("the stop lands on the t of Töchter: T is 11 characters into the paragraph, so 15 is its fifth letter", func(t *testing.T) {
		unit := units[2]
		location := locateProbe(t, data, unit, "/body/DocFragment[2]/body/p[3]/text()[1].15")
		assert.Equal(t, "t", string([]rune(unit.Text)[location.Offset:location.Offset+1]))
	})
}

// Every character the device visited resolves, and resolves to that character.
func TestLocatePositionAgainstCapturedCharacters(t *testing.T) {
	units, data := probeUnits(t)
	capture := loadKoreaderCapture(t)
	resolved := 0
	for _, character := range capture.Characters {
		if character.Char == nil || strings.TrimSpace(*character.Char) == "" {
			continue // whitespace crengine counts may be collapsed away by the extractor
		}
		unit, hasUnit := units[docFragmentOf(t, character.XPointer)]
		if !hasUnit {
			continue // the non-linear item is no unit; TestLocatePositionKeepsTheUnit covers it
		}
		location := locateProbe(t, data, unit, character.XPointer)
		require.Equal(t, domain.PositionPrecisionExact, location.Precision, character.XPointer)
		require.Less(t, location.Offset, len([]rune(unit.Text)), character.XPointer)
		require.Equal(t, *character.Char, string([]rune(unit.Text)[location.Offset]), character.XPointer)
		resolved++
	}
	assert.Greater(t, resolved, 1000)
}

// Each captured search hit starts where its words start in the unit text.
func TestLocatePositionAgainstCapturedHits(t *testing.T) {
	units, data := probeUnits(t)
	capture := loadKoreaderCapture(t)
	hits := map[string]captureHit{}
	for marker, found := range capture.Markers {
		hits[marker] = found[0]
	}
	for name, phrase := range capture.Phrases {
		hits[name] = phrase.Hits[0]
	}
	names := make([]string, 0, len(hits))
	for name := range hits {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		hit := hits[name]
		t.Run(name, func(t *testing.T) {
			unit, hasUnit := units[docFragmentOf(t, hit.Pos0)]
			if !hasUnit {
				t.Skip("the non-linear item is no unit; TestLocatePositionKeepsTheUnit covers it")
			}
			start := locateProbe(t, data, unit, hit.Pos0)
			require.Equal(t, domain.PositionPrecisionExact, start.Precision)
			words := []rune(unit.Text)[start.Offset:]
			first := []rune(hit.MatchedText)[0]
			assert.Equal(t, first, words[0], "the unit text starts the hit's words at the located offset")
			end := locateProbe(t, data, unit, hit.Pos1)
			assert.Equal(t, domain.PositionPrecisionExact, end.Precision)
			assert.Equal(t, endOfMatch(unit.Text, start.Offset, hit.MatchedText), end.Offset, "pos1 is where the hit's words end")
		})
	}
}

func TestLocatePositionSoftHyphenAndNoBreakSpaceCountAsCharacters(t *testing.T) {
	units, data := probeUnits(t)
	unit := units[2]
	text := []rune(unit.Text)
	hyphen := runeIndex(unit.Text, "war\u00ad")
	require.Positive(t, hyphen)
	// "[P7] Meine Töchter sollen dich war" is 34 characters; the soft hyphen is the 35th.
	location := locateProbe(t, data, unit, "/body/DocFragment[2]/body/p[3]/text()[1].34")
	assert.Equal(t, hyphen+3, location.Offset)
	assert.Equal(t, '­', text[location.Offset])
	after := locateProbe(t, data, unit, "/body/DocFragment[2]/body/p[3]/text()[1].35")
	assert.Equal(t, 't', text[after.Offset])
}

func TestLocatePositionWithoutAnyElementKeepsTheUnit(t *testing.T) {
	units, data := probeUnits(t)
	unit := units[2]
	for name, xpointer := range map[string]string{
		"the fragment only":   "/body/DocFragment[2]",
		"another fragment":    "/body/DocFragment[1]/body/p[2]/text().0",
		"a page number":       "42",
		"unbalanced brackets": "/body/DocFragment[2]/body/p[1/text().0",
		"a zero index":        "/body/DocFragment[2]/body/p[0]/text().0",
		"an unknown step":     "/body/DocFragment[2]/body/p[1]/!!/text().0",
	} {
		t.Run(name, func(t *testing.T) {
			location, err := LocatePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{}, unit.Text)
			require.NoError(t, err)
			assert.Equal(t, domain.PositionPrecisionUnit, location.Precision)
			assert.Zero(t, location.Offset)
		})
	}
}

func TestLocatePositionKeepsTheUnitWhenTheContractOrTextDiffers(t *testing.T) {
	units, data := probeUnits(t)
	unit := units[2]
	xpointer := "/body/DocFragment[2]/body/h1/text().0"
	require.Equal(t, uint64(1), unit.SpineIndex)
	t.Run("a contract it cannot reproduce", func(t *testing.T) {
		location, err := LocatePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV1, domain.MatchedConvention{}, unit.Text)
		require.NoError(t, err)
		assert.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("a stored text the re-walk does not reproduce", func(t *testing.T) {
		location, err := LocatePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{}, unit.Text+" drift")
		require.NoError(t, err)
		assert.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("a non-linear spine item has no unit", func(t *testing.T) {
		location, err := LocatePosition(data, 2, "/body/DocFragment[3]/body/h2/text().0", domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{}, "")
		require.NoError(t, err)
		assert.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("a spine position past the end", func(t *testing.T) {
		location, err := LocatePosition(data, 9, "/body/DocFragment[10]/body/h2/text().0", domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{}, "")
		require.NoError(t, err)
		assert.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("bytes that are not an EPUB are an error", func(t *testing.T) {
		_, err := LocatePosition([]byte("nope"), 1, xpointer, domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{}, "")
		require.ErrorIs(t, err, ErrInvalidEPUB)
	})
}

// The capture is made with cre_dom_version 20240114, which adds no wrapper
// elements, so every character the device visited is an exact match, and the
// test records that precision for each of them.
func TestLocatePositionRecordsExactPrecisionForEveryCapturedXPointer(t *testing.T) {
	units, data := probeUnits(t)
	capture := loadKoreaderCapture(t)
	precisions := map[domain.PositionPrecision]int{}
	record := func(xpointer string) {
		unit, hasUnit := units[docFragmentOf(t, xpointer)]
		if !hasUnit {
			return
		}
		precisions[locateProbe(t, data, unit, xpointer).Precision]++
	}
	for _, character := range capture.Characters {
		if character.Char != nil && strings.TrimSpace(*character.Char) != "" {
			record(character.XPointer)
		}
	}
	for _, found := range capture.Markers {
		record(found[0].Pos0)
	}
	for _, phrase := range capture.Phrases {
		record(phrase.Hits[0].Pos0)
	}
	assert.Greater(t, precisions[domain.PositionPrecisionExact], 1000)
	assert.Len(t, precisions, 1, "no captured xpointer needs a fallback: %v", precisions)
}

// elementOffsets are the fallbacks the probe fixture's own markup gives. Each
// expected offset is where the named text starts in the unit text.
func TestLocatePositionFallsBackToTheNearestElement(t *testing.T) {
	units, data := probeUnits(t)
	text := units[2].Text
	cases := []struct {
		name     string
		xpointer string
		want     int
	}{
		{"an element only, at its text", "/body/DocFragment[2]/body/p[3]", runeIndex(text, "[P7]")},
		{"an element with an offset, still at its text", "/body/DocFragment[2]/body/p[3].7", runeIndex(text, "[P7]")},
		{"a text index past the nodes", "/body/DocFragment[2]/body/p[1]/text()[9].0", runeIndex(text, "[P1]")},
		{"an offset past the node", "/body/DocFragment[2]/body/p[3]/text()[1].999", runeIndex(text, "[P7]")},
		{"a renamed element: the paragraph is kept", "/body/DocFragment[2]/body/p[3]/blink/text().0", runeIndex(text, "[P7]")},
		{"a path past the end: the deepest element found", "/body/DocFragment[2]/body/p[1]/span[9]/text().0", runeIndex(text, "[P1]")},
		{"an element with no text of its own starts where its first child does", "/body/DocFragment[2]/body/ul", runeIndex(text, "[P5]")},
		{"a whitespace-only text node", "/body/DocFragment[2]/body/ul/text().0", runeIndex(text, "[P5]")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.GreaterOrEqual(t, tc.want, 0, "the fixture text has the expected words")
			location := locateProbe(t, data, units[2], tc.xpointer)
			assert.Equal(t, domain.PositionPrecisionElement, location.Precision)
			assert.Equal(t, tc.want, location.Offset)
		})
	}
	// Nothing below body matched: the start of the body is the chapter's first
	// sentence, which the position is not known to be in, so only the chapter is.
	for name, xpointer := range map[string]string{
		"a path with no element in the document":                       "/body/DocFragment[2]/svg/text().0",
		"the body alone":                                               "/body/DocFragment[2]/body",
		"a paragraph past the last":                                    "/body/DocFragment[2]/body/p[99]/text().0",
		"a wrong omitted index, where several siblings share the name": "/body/DocFragment[2]/body/p/text().0",
	} {
		t.Run(name+" keeps the unit", func(t *testing.T) {
			location := locateProbe(t, data, units[2], xpointer)
			assert.Equal(t, PositionLocation{Precision: domain.PositionPrecisionUnit}, location)
		})
	}
}

const wrapperChapter = `<html xmlns="http://www.w3.org/1999/xhtml"><body>` +
	`<div>Vor dem Absatz <p>Im Absatz.</p> Nach dem Absatz.</div>` +
	`<p>Zweiter Absatz.</p></body></html>`

func wrapperUnit(t *testing.T) (ExtractedUnit, []byte) {
	t.Helper()
	data := epubFixture(t,
		validPackage(`<item id="c" href="c.xhtml" media-type="application/xhtml+xml"/>`, `<itemref idref="c"/>`),
		fixtureFile{"OPS/c.xhtml", wrapperChapter},
	)
	book, err := extractBook(data)
	require.NoError(t, err)
	require.Len(t, book.ExtractedUnits.Units, 1)
	return book.ExtractedUnits.Units[0], data
}

// crengine versions before cre_dom_version 20240114 write autoBoxing and its
// siblings into the path; the capture has none, so these are written by hand.
func TestLocatePositionWithoutCrengineWrappersIsUnwrapped(t *testing.T) {
	unit, data := wrapperUnit(t)
	want := runeIndex(unit.Text, "Nach dem")
	for _, wrapper := range []string{"autoBoxing", "floatBox", "inlineBox", "rubyBox", "pseudoElem"} {
		t.Run(wrapper, func(t *testing.T) {
			xpointer := "/body/DocFragment[1]/body/div/" + wrapper + "/text().1"
			location := locateProbe(t, data, unit, xpointer)
			assert.Equal(t, domain.PositionPrecisionElement, location.Precision, "the wrapper's text() has no match inside the div's second text node alone")
		})
		t.Run(wrapper+" around the div's own text", func(t *testing.T) {
			xpointer := "/body/DocFragment[1]/body/div/" + wrapper + "[2]/text()[2].1"
			location := locateProbe(t, data, unit, xpointer)
			assert.Equal(t, domain.PositionPrecisionUnwrapped, location.Precision)
			assert.Equal(t, want, location.Offset, "the offset is mapped as for exact")
		})
	}
	t.Run("the same path without a wrapper is exact", func(t *testing.T) {
		location := locateProbe(t, data, unit, "/body/DocFragment[1]/body/div/text()[2].1")
		assert.Equal(t, domain.PositionPrecisionExact, location.Precision)
		assert.Equal(t, want, location.Offset)
	})
	t.Run("a wrapper in the middle of the path", func(t *testing.T) {
		location := locateProbe(t, data, unit, "/body/DocFragment[1]/body/autoBoxing/div/autoBoxing/p/text().3")
		assert.Equal(t, domain.PositionPrecisionUnwrapped, location.Precision)
		assert.Equal(t, runeIndex(unit.Text, "Im Absatz")+3, location.Offset)
	})
	t.Run("a wrapper under the last paragraph", func(t *testing.T) {
		location := locateProbe(t, data, unit, "/body/DocFragment[1]/body/p[1]/autoBoxing/text().0")
		assert.Equal(t, domain.PositionPrecisionUnwrapped, location.Precision)
		assert.Equal(t, runeIndex(unit.Text, "Zweiter"), location.Offset)
	})
}

// paddingChapter ends with empty padding paragraphs, as a Calibre-converted
// chapter does, and has one in the middle too.
const paddingChapter = `<html xmlns="http://www.w3.org/1999/xhtml"><body>` +
	`<p>Erster Absatz.</p><p class="calibre2"/>` +
	`<p>Zweiter Absatz.</p><div><p class="calibre2"/></div>` +
	`<p>Dritter Absatz.</p><p class="calibre2"/><p>&#160;</p></body></html>`

func paddingUnit(t *testing.T) (ExtractedUnit, []byte) {
	t.Helper()
	data := epubFixture(t,
		validPackage(`<item id="c" href="c.xhtml" media-type="application/xhtml+xml"/>`, `<itemref idref="c"/>`),
		fixtureFile{"OPS/c.xhtml", paddingChapter},
	)
	book, err := extractBook(data)
	require.NoError(t, err)
	require.Len(t, book.ExtractedUnits.Units, 1)
	return book.ExtractedUnits.Units[0], data
}

// An element the xpointer names that holds no text resolves to where the next
// text begins, or to the end of the unit when no text follows it (#3840).
func TestLocatePositionPlacesAnElementWithNoTextAtTheNextText(t *testing.T) {
	unit, data := paddingUnit(t)
	text := unit.Text
	second := runeIndex(text, "Zweiter Absatz.")
	third := runeIndex(text, "Dritter Absatz.")
	require.Positive(t, second)
	require.Positive(t, third)
	cases := []struct {
		name     string
		xpointer string
		want     int
	}{
		{"an empty paragraph mid-chapter places where the next text begins", "/body/DocFragment[1]/body/p[2]", second},
		{"an empty paragraph inside an empty div places after the div", "/body/DocFragment[1]/body/div/p[1]", third},
		{"an empty div places where the text after it begins", "/body/DocFragment[1]/body/div", third},
		{"a trailing empty paragraph places at the end of the unit", "/body/DocFragment[1]/body/p[5]", len([]rune(text))},
		{"an element that holds text is unchanged", "/body/DocFragment[1]/body/p[1]", 0},
		{"an element whose text follows inline is unchanged", "/body/DocFragment[1]/body/p[3]", second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			location := locateProbe(t, data, unit, tc.xpointer)
			require.Equal(t, domain.PositionPrecisionElement, location.Precision)
			require.Equal(t, tc.want, location.Offset)
		})
	}
	t.Run("a path that names a missing element keeps the unit", func(t *testing.T) {
		location := locateProbe(t, data, unit, "/body/DocFragment[1]/body/div/p[9]")
		require.Equal(t, PositionLocation{Precision: domain.PositionPrecisionUnit}, location)
	})
	t.Run("the character step into the empty element's paragraph is exact", func(t *testing.T) {
		location := locateProbe(t, data, unit, "/body/DocFragment[1]/body/p[3]/text().0")
		require.Equal(t, domain.PositionPrecisionExact, location.Precision)
		require.Equal(t, second, location.Offset)
	})
}

// An empty element followed by text in its own paragraph places at that text,
// not past it: the text node is the element's next sibling.
func TestLocatePositionPlacesAnEmptyInlineElementAtTheTextAfterIt(t *testing.T) {
	const inlineChapter = `<html xmlns="http://www.w3.org/1999/xhtml"><body>` +
		`<p>Vor <span/>nach dem Absatz.</p></body></html>`
	data := epubFixture(t,
		validPackage(`<item id="c" href="c.xhtml" media-type="application/xhtml+xml"/>`, `<itemref idref="c"/>`),
		fixtureFile{"OPS/c.xhtml", inlineChapter},
	)
	book, err := extractBook(data)
	require.NoError(t, err)
	require.Len(t, book.ExtractedUnits.Units, 1)
	unit := book.ExtractedUnits.Units[0]

	location := locateProbe(t, data, unit, "/body/DocFragment[1]/body/p[1]/span")
	require.Equal(t, domain.PositionPrecisionElement, location.Precision)
	require.Equal(t, runeIndex(unit.Text, "nach"), location.Offset)

	t.Run("a trimmed no-break space before the next paragraph does not hide its text", func(t *testing.T) {
		const chapter = `<html xmlns="http://www.w3.org/1999/xhtml"><body>` +
			`<p>abc<img/>&#160;</p><p>def</p></body></html>`
		data := epubFixture(t,
			validPackage(`<item id="c" href="c.xhtml" media-type="application/xhtml+xml"/>`, `<itemref idref="c"/>`),
			fixtureFile{"OPS/c.xhtml", chapter},
		)
		book, err := extractBook(data)
		require.NoError(t, err)
		require.Len(t, book.ExtractedUnits.Units, 1)
		unit := book.ExtractedUnits.Units[0]

		after := locateProbe(t, data, unit, "/body/DocFragment[1]/body/p[1]/img")
		require.Equal(t, domain.PositionPrecisionElement, after.Precision)
		require.Equal(t, runeIndex(unit.Text, "def"), after.Offset, "the trimmed no-break space is no text of the unit")
	})
}

// A reading position resolves through the same rule, so a Device report on an
// empty padding paragraph anchors to the chapter's last sentence (#3840).
func TestPlacePositionUsesTheEmptyElementRule(t *testing.T) {
	unit, data := paddingUnit(t)
	end := int64(len([]rune(unit.Text)))
	sentences := []domain.SentenceSpan{
		{Ordinal: 0, Start: 0, End: end - 1},
		{Ordinal: 1, Start: end - 1, End: end},
	}
	place, err := PlacePosition(data, unit.SpineIndex, "/body/DocFragment[1]/body/p[5]", domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{}, unit.Text, sentences)
	require.NoError(t, err)
	require.Equal(t, domain.PositionPlace{Precision: domain.PositionPrecisionElement, Offset: end, Ordinal: 1}, place)
}

// TestLocatePositionPlacesTheObservedTrailingPaddingSpan reproduces #3840's
// reported chapter: 159 text paragraphs followed by three empty padding ones,
// and a Read span from the 136th character of paragraph 149 to the second
// padding paragraph. The end has no text after it, so it is the end of the
// unit's text, and the span covers the chapter's last page.
func TestLocatePositionPlacesTheObservedTrailingPaddingSpan(t *testing.T) {
	var chapter strings.Builder
	chapter.WriteString(`<html xmlns="http://www.w3.org/1999/xhtml"><body>`)
	paragraphs := make([]string, 0, 159)
	for number := 1; number <= 159; number++ {
		paragraph := strings.TrimSpace(fmt.Sprintf("Paragraph %03d %s", number, strings.Repeat("wort ", 40)))
		paragraphs = append(paragraphs, paragraph)
		chapter.WriteString("<p>" + paragraph + "</p>")
	}
	chapter.WriteString(`<p class="calibre2"/><p class="calibre2"/><p class="calibre2"/></body></html>`)
	data := epubFixture(t,
		validPackage(`<item id="c" href="c.xhtml" media-type="application/xhtml+xml"/>`, `<itemref idref="c"/>`),
		fixtureFile{"OPS/c.xhtml", chapter.String()},
	)
	book, err := extractBook(data)
	require.NoError(t, err)
	require.Len(t, book.ExtractedUnits.Units, 1)
	unit := book.ExtractedUnits.Units[0]

	start := locateProbe(t, data, unit, "/body/DocFragment[1]/body/p[149]/text().135")
	require.Equal(t, domain.PositionPrecisionExact, start.Precision)
	require.Equal(t, runeIndex(unit.Text, paragraphs[148])+135, start.Offset)

	end := locateProbe(t, data, unit, "/body/DocFragment[1]/body/p[161].0")
	require.Equal(t, domain.PositionPrecisionElement, end.Precision)
	require.Equal(t, len([]rune(unit.Text)), end.Offset, "the last page reaches the end of the chapter")
	require.Greater(t, end.Offset, start.Offset)
}

func TestPlacePositionChoosesTheSentenceOfAFallback(t *testing.T) {
	units, data := probeUnits(t)
	unit := units[2]
	start := int64(runeIndex(unit.Text, "[P7]"))
	sentences := []domain.SentenceSpan{
		{Ordinal: 0, Start: 0, End: start},
		{Ordinal: 1, Start: start, End: int64(len([]rune(unit.Text)))},
	}
	place, err := PlacePosition(data, unit.SpineIndex, "/body/DocFragment[2]/body/p[3]/blink/text().0", domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{}, unit.Text, sentences)
	require.NoError(t, err)
	assert.Equal(t, domain.PositionPlace{Precision: domain.PositionPrecisionElement, Offset: start, Ordinal: 1}, place)
	place, err = PlacePosition(data, unit.SpineIndex, "/body/DocFragment[2]/svg", domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{}, unit.Text, sentences)
	require.NoError(t, err)
	assert.Equal(t, domain.PositionPlace{Precision: domain.PositionPrecisionUnit}, place)
}

// reclamPositionChapter is a synthetic Reclam-shaped verse passage whose
// apparatus paragraph holds a printed verse number between verse lines.
const reclamPositionChapter = `<p class="b1_poemt">Zeile eins der Rede</p>` +
	`<p class="b1_poem1">Zeile zwei der Rede</p>` +
	`<div><p class="b1_poemrs"><span>35</span></p><p class="b1_poem1n">Zeile drei der Rede</p></div>` +
	`<p class="b1_poem1">Zeile vier der Rede</p>`

// withRegisteredMarkupConventions replaces the build's registered producer
// conventions for one test, restoring them afterwards.
func withRegisteredMarkupConventions(t *testing.T, conventions ...MarkupConvention) {
	t.Helper()
	previous := registeredMarkupConventions
	registeredMarkupConventions = func() []MarkupConvention { return conventions }
	t.Cleanup(func() { registeredMarkupConventions = previous })
}

// reclamPositionUnit extracts one synthetic Reclam-shaped content document
// through the extraction seam with the Reclam convention injected as the only
// recognition candidate.
func reclamPositionUnit(t *testing.T) (ExtractedUnit, []byte) {
	t.Helper()
	data := epubFixture(t,
		validPackage(`<item id="c" href="c.xhtml" media-type="application/xhtml+xml"/>`, `<itemref idref="c"/>`),
		fixtureFile{"OPS/c.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body>` + reclamPositionChapter + `</body></html>`},
	)
	extraction, err := extractContractWithConventions(data, domain.ExtractedUnitsSchemaVersionV2, []MarkupConvention{reclamMarkupConvention{}})
	require.NoError(t, err)
	require.Equal(t, MarkupConventionIdentity{Identity: "reclam", Version: 3}, extraction.MatchedConvention)
	require.Len(t, extraction.Book.ExtractedUnits.Units, 1)
	return extraction.Book.ExtractedUnits.Units[0], data
}

// A position on a Reclam-shaped document re-walks under the recorded Reclam
// convention, so an xpointer after a dropped verse number resolves to the exact
// character of the stored text.
func TestLocatePositionFollowsTheRecordedMarkupConvention(t *testing.T) {
	withRegisteredMarkupConventions(t, reclamMarkupConvention{})
	unit, data := reclamPositionUnit(t)
	recorded := domain.MatchedConvention{Identity: "reclam", Version: 3}
	afterVerseNumber := runeIndex(unit.Text, "Zeile drei der Rede")
	require.Positive(t, afterVerseNumber)
	require.NotContains(t, unit.Text, "35", "the printed verse number contributes no text")
	cases := []struct {
		name     string
		xpointer string
		want     int
	}{
		{"the first character of the line after the dropped verse number", "/body/DocFragment[1]/body/div/p[2]/text().0", afterVerseNumber},
		{"a character a little after the dropped verse number", "/body/DocFragment[1]/body/div/p[2]/text().6", afterVerseNumber + 6},
		{"the next verse line after the dropped verse number", "/body/DocFragment[1]/body/p[3]/text().0", runeIndex(unit.Text, "Zeile vier der Rede")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			location := locateProbeUnder(t, data, unit, recorded, tc.xpointer)
			require.Equal(t, domain.PositionPrecisionExact, location.Precision)
			require.Equal(t, tc.want, location.Offset)
		})
	}
}

// A recorded convention this build does not implement falls back to unit
// precision rather than assuming base and resolving to a wrong offset.
func TestLocatePositionFallsBackToTheUnitForAnUnknownRecordedConvention(t *testing.T) {
	withRegisteredMarkupConventions(t, reclamMarkupConvention{})
	unit, data := reclamPositionUnit(t)
	xpointer := "/body/DocFragment[1]/body/div/p[2]/text().0"
	cases := []struct {
		name     string
		recorded domain.MatchedConvention
	}{
		{"an unknown producer", domain.MatchedConvention{Identity: "unknown-producer", Version: 1}},
		{"an unknown version of a known producer", domain.MatchedConvention{Identity: "reclam", Version: 4}},
		{"the previous version of a known producer", domain.MatchedConvention{Identity: "reclam", Version: 2}},
		{"a version with no identity", domain.MatchedConvention{Version: 1}},
		{"the base convention on a Reclam-shaped document", domain.MatchedConvention{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			location := locateProbeUnder(t, data, unit, tc.recorded, xpointer)
			require.Equal(t, PositionLocation{Precision: domain.PositionPrecisionUnit}, location)
		})
	}
}

// A Device position on a Reclam Book chooses the sentence at the exact
// character under the recorded convention and stays unit precision when the
// recorded convention is unknown.
func TestPlacePositionFollowsTheRecordedMarkupConvention(t *testing.T) {
	withRegisteredMarkupConventions(t, reclamMarkupConvention{})
	unit, data := reclamPositionUnit(t)
	offset := int64(runeIndex(unit.Text, "Zeile drei der Rede"))
	sentences := []domain.SentenceSpan{
		{Ordinal: 0, Start: 0, End: offset},
		{Ordinal: 1, Start: offset, End: int64(len([]rune(unit.Text)))},
	}
	xpointer := "/body/DocFragment[1]/body/div/p[2]/text().0"
	t.Run("the recorded convention places at the exact character", func(t *testing.T) {
		place, err := PlacePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{Identity: "reclam", Version: 3}, unit.Text, sentences)
		require.NoError(t, err)
		require.Equal(t, domain.PositionPlace{Precision: domain.PositionPrecisionExact, Offset: offset, Ordinal: 1}, place)
	})
	t.Run("an unknown recorded convention keeps unit precision", func(t *testing.T) {
		place, err := PlacePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV2, domain.MatchedConvention{Identity: "unknown-producer", Version: 1}, unit.Text, sentences)
		require.NoError(t, err)
		require.Equal(t, domain.PositionPlace{Precision: domain.PositionPrecisionUnit}, place)
	})
}

// reclamPositionBodyUnit extracts one synthetic Reclam-shaped document with
// the given body through the Reclam convention seam.
func reclamPositionBodyUnit(t *testing.T, body string) (ExtractedUnit, []byte) {
	t.Helper()
	data := epubFixture(t,
		validPackage(`<item id="c" href="c.xhtml" media-type="application/xhtml+xml"/>`, `<itemref idref="c"/>`),
		fixtureFile{"OPS/c.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body>` + body + `</body></html>`},
	)
	extraction, err := extractContractWithConventions(data, domain.ExtractedUnitsSchemaVersionV2, []MarkupConvention{reclamMarkupConvention{}})
	require.NoError(t, err)
	require.Equal(t, MarkupConventionIdentity{Identity: "reclam", Version: 3}, extraction.MatchedConvention)
	require.Len(t, extraction.Book.ExtractedUnits.Units, 1)
	return extraction.Book.ExtractedUnits.Units[0], data
}

// A line-continuation block that is a standalone direction or opens a labeled
// group splits the text the extractor has collected. The position locator's
// trace must follow the split, so characters in the new group resolve at their
// exact offsets under the recorded Reclam convention.
func TestLocatePositionReclamContinuationSplitsKeepExactOffsets(t *testing.T) {
	withRegisteredMarkupConventions(t, reclamMarkupConvention{})
	recorded := domain.MatchedConvention{Identity: "reclam", Version: 3}

	t.Run("a standalone direction splits its own group", func(t *testing.T) {
		unit, data := reclamPositionBodyUnit(t, `
			<p class="b1_poemt">Erster Vers</p>
			<p class="b1_poem1"><em>(Ein Zeichen erscheint.)</em></p>
			<p class="b1_poem1">Zweiter Vers</p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, []string{"Erster Vers", "(Ein Zeichen erscheint.)", "Zweiter Vers"}, strings.Split(unit.Text, "\n\n"))
		cases := []struct {
			name     string
			xpointer string
			want     int
		}{
			{"the standalone direction", "/body/DocFragment[1]/body/p[2]/em/text().0", runeIndex(unit.Text, "(Ein Zeichen erscheint.)")},
			{"a character inside the standalone direction", "/body/DocFragment[1]/body/p[2]/em/text().6", runeIndex(unit.Text, "(Ein Zeichen erscheint.)") + 6},
			{"the verse after the standalone direction", "/body/DocFragment[1]/body/p[3]/text().0", runeIndex(unit.Text, "Zweiter Vers")},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				location := locateProbeUnder(t, data, unit, recorded, tc.xpointer)
				require.Equal(t, domain.PositionPrecisionExact, location.Precision)
				require.Equal(t, tc.want, location.Offset)
			})
		}
	})

	t.Run("a speaker label opens its line group", func(t *testing.T) {
		unit, data := reclamPositionBodyUnit(t, `
			<p class="b1_poemt">Vorige Rede</p>
			<p class="b1_poem"><span><small>DIREKTOR</small>. Ihr beiden, die ihr mir so oft,</span></p>
			<p class="b1_poem1"><span>In Not und Trübsal beigestanden,</span></p>
			<p class="b1_poemrs">35</p>`)
		require.Equal(t, []string{
			"Vorige Rede",
			"DIREKTOR. Ihr beiden, die ihr mir so oft,\nIn Not und Trübsal beigestanden,",
		}, strings.Split(unit.Text, "\n\n"))
		cases := []struct {
			name     string
			xpointer string
			want     int
		}{
			{"the label's small-caps name", "/body/DocFragment[1]/body/p[2]/span/small/text().0", runeIndex(unit.Text, "DIREKTOR")},
			{"a character after the small-caps name", "/body/DocFragment[1]/body/p[2]/span/text().3", runeIndex(unit.Text, ". Ihr") + 3},
			{"the verse line in the label's group", "/body/DocFragment[1]/body/p[3]/span/text().0", runeIndex(unit.Text, "In Not")},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				location := locateProbeUnder(t, data, unit, recorded, tc.xpointer)
				require.Equal(t, domain.PositionPrecisionExact, location.Precision)
				require.Equal(t, tc.want, location.Offset)
			})
		}
	})

	t.Run("a multi-paragraph direction keeps exact offsets in its second line", func(t *testing.T) {
		unit, data := reclamPositionBodyUnit(t, `
			<p class="b2_poemt">Erste Rede</p>
			<p class="b2_poem"><em>(Es donnert</em></p>
			<p class="b2_poem"><em>sehr laut.)</em></p>
			<p class="b2_poem">Danach</p>
			<p class="b2_poemrs">2</p>`)
		require.Equal(t, []string{
			"Erste Rede",
			"(Es donnert\nsehr laut.)",
			"Danach",
		}, strings.Split(unit.Text, "\n\n"))
		xpointer := "/body/DocFragment[1]/body/p[3]/em/text().3"
		want := runeIndex(unit.Text, "sehr laut.") + 3
		location := locateProbeUnder(t, data, unit, recorded, xpointer)
		require.Equal(t, domain.PositionPrecisionExact, location.Precision)
		require.Equal(t, want, location.Offset)
	})

	t.Run("a standalone direction after an unclosed passage keeps later offsets exact", func(t *testing.T) {
		unit, data := reclamPositionBodyUnit(t, `
			<p class="b1_poemt">Anfang</p>
			<p class="b1_poem1"><em>(Offen</em></p>
			<p class="b1_poem1"><em>(Kurz.)</em></p>
			<p class="b1_poem1"><em>Vers)</em></p>
			<p class="b1_poemrs">7</p>`)
		require.Equal(t, []string{
			"Anfang\n(Offen",
			"(Kurz.)",
			"Vers)",
		}, strings.Split(unit.Text, "\n\n"))
		cases := []struct {
			name     string
			xpointer string
			want     int
		}{
			{"inside the standalone direction", "/body/DocFragment[1]/body/p[3]/em/text().1", runeIndex(unit.Text, "(Kurz.)") + 1},
			{"inside the line after it", "/body/DocFragment[1]/body/p[4]/em/text().3", runeIndex(unit.Text, "Vers)") + 3},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				location := locateProbeUnder(t, data, unit, recorded, tc.xpointer)
				require.Equal(t, domain.PositionPrecisionExact, location.Precision)
				require.Equal(t, tc.want, location.Offset)
			})
		}
	})

	t.Run("a held standalone passage before a standalone direction keeps later offsets exact", func(t *testing.T) {
		unit, data := reclamPositionBodyUnit(t, `
			<p class="b1_poemt">Anfang</p>
			<p class="b1_poem1"><em>(Ab.) (</em></p>
			<p class="b1_poem1"><em>(Kurz.)</em></p>
			<p class="b1_poem1"><em>Vers)</em></p>
			<p class="b1_poemrs">8</p>`)
		require.Equal(t, []string{
			"Anfang",
			"(Ab.) (",
			"(Kurz.)",
			"Vers)",
		}, strings.Split(unit.Text, "\n\n"))
		cases := []struct {
			name     string
			xpointer string
			want     int
		}{
			{"inside the leading standalone passage", "/body/DocFragment[1]/body/p[2]/em/text().1", runeIndex(unit.Text, "(Ab.) (") + 1},
			{"inside the standalone direction", "/body/DocFragment[1]/body/p[3]/em/text().1", runeIndex(unit.Text, "(Kurz.)") + 1},
			{"inside the line after it", "/body/DocFragment[1]/body/p[4]/em/text().3", runeIndex(unit.Text, "Vers)") + 3},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				location := locateProbeUnder(t, data, unit, recorded, tc.xpointer)
				require.Equal(t, domain.PositionPrecisionExact, location.Precision)
				require.Equal(t, tc.want, location.Offset)
			})
		}
	})
}

// endOfMatch is the offset after the matched text read from start in the unit
// text, which keeps the soft hyphens the device's match skips.
func endOfMatch(unitText string, start int, matched string) int {
	runes, offset := []rune(unitText), start
	for _, want := range matched {
		for runes[offset] == '\u00ad' && want != '\u00ad' {
			offset++
		}
		offset++
	}
	return offset
}
