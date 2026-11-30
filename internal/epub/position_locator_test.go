package epub

import (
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
	location, err := LocatePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV2, unit.Text)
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
			assert.GreaterOrEqual(t, end.Offset, start.Offset)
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

func TestLocatePositionWithoutAnExactCharacterKeepsTheUnit(t *testing.T) {
	units, data := probeUnits(t)
	unit := units[2]
	for name, xpointer := range map[string]string{
		"an element only":                "/body/DocFragment[2]/body/p[3]",
		"an element with an offset":      "/body/DocFragment[2]/body/p[3].0",
		"the fragment only":              "/body/DocFragment[2]",
		"a path the document lacks":      "/body/DocFragment[2]/body/p[9]/text().0",
		"an omitted index among several": "/body/DocFragment[2]/body/p/text().0",
		"a text index past the nodes":    "/body/DocFragment[2]/body/p[1]/text()[9].0",
		"an offset past the node":        "/body/DocFragment[2]/body/h1/text().99",
		"a whitespace-only node":         "/body/DocFragment[2]/body/ul/text().0",
		"another fragment":               "/body/DocFragment[1]/body/p[2]/text().0",
		"a page number":                  "42",
		"unbalanced brackets":            "/body/DocFragment[2]/body/p[1/text().0",
		"a zero index":                   "/body/DocFragment[2]/body/p[0]/text().0",
		"an unknown step":                "/body/DocFragment[2]/body/p[1]/!!/text().0",
		"a text step with no offset":     "/body/DocFragment[2]/body/h1/text()",
		"a step after the text":          "/body/DocFragment[2]/body/h1/text()/b.0",
	} {
		t.Run(name, func(t *testing.T) {
			location, err := LocatePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV2, unit.Text)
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
		location, err := LocatePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV1, unit.Text)
		require.NoError(t, err)
		assert.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("a stored text the re-walk does not reproduce", func(t *testing.T) {
		location, err := LocatePosition(data, unit.SpineIndex, xpointer, domain.ExtractedUnitsSchemaVersionV2, unit.Text+" drift")
		require.NoError(t, err)
		assert.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("a non-linear spine item has no unit", func(t *testing.T) {
		location, err := LocatePosition(data, 2, "/body/DocFragment[3]/body/h2/text().0", domain.ExtractedUnitsSchemaVersionV2, "")
		require.NoError(t, err)
		assert.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("a spine position past the end", func(t *testing.T) {
		location, err := LocatePosition(data, 9, "/body/DocFragment[10]/body/h2/text().0", domain.ExtractedUnitsSchemaVersionV2, "")
		require.NoError(t, err)
		assert.Equal(t, domain.PositionPrecisionUnit, location.Precision)
	})
	t.Run("bytes that are not an EPUB are an error", func(t *testing.T) {
		_, err := LocatePosition([]byte("nope"), 1, xpointer, domain.ExtractedUnitsSchemaVersionV2, "")
		require.ErrorIs(t, err, ErrInvalidEPUB)
	})
}
