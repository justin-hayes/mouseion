package epub

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// testMarkupConvention is a test-only producer convention. It joins
// convention-line paragraphs into one line group, so a Book extracted under it
// differs from the base convention, and its fingerprint result is fixed by the
// test.
type testMarkupConvention struct {
	identity    MarkupConventionIdentity
	fingerprint FingerprintResult
	seen        *[][]ConventionDocument
}

func (c testMarkupConvention) Identity() MarkupConventionIdentity {
	return c.identity
}

func (c testMarkupConvention) Fingerprint(documents []ConventionDocument) FingerprintResult {
	if c.seen != nil {
		*c.seen = append(*c.seen, documents)
	}
	return c.fingerprint
}

func (c testMarkupConvention) Apparatus(element ConventionElement) bool {
	return baseMarkupConvention{}.Apparatus(element)
}

func (c testMarkupConvention) Block(element ConventionElement) (BlockDecision, bool) {
	if element.Tag == "p" && hasClass(element.Classes, "convention-line") {
		return BlockDecision{Boundary: BoundaryLineContinuation}, true
	}
	return baseMarkupConvention{}.Block(element)
}

func (c testMarkupConvention) Inline(element ConventionElement) domain.SourceStructureRole {
	return baseMarkupConvention{}.Inline(element)
}

func (c testMarkupConvention) InlineStyle(element ConventionElement) ConventionInlineStyle {
	return baseMarkupConvention{}.InlineStyle(element)
}

func (c testMarkupConvention) ResolveBlock(block ConventionBlock) BlockResolution {
	return baseMarkupConvention{}.ResolveBlock(block)
}

func (c testMarkupConvention) AncillaryClass(class string) bool {
	return baseMarkupConvention{}.AncillaryClass(class)
}

// conventionFixture is a Book with two readable spine documents whose verses
// are convention-line paragraphs, plus a non-linear document recognition must
// not read.
func conventionFixture(t *testing.T) []byte {
	t.Helper()
	return epubFixture(t,
		validPackage(
			`<item id="one" href="one.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="two" href="two.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="extra" href="extra.xhtml" media-type="application/xhtml+xml"/>`,
			`<itemref idref="one"/><itemref idref="two"/><itemref idref="extra" linear="no"/>`,
		),
		fixtureFile{"OPS/one.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><p class="convention-line">eins</p><p class="convention-line">zwei</p></body></html>`},
		fixtureFile{"OPS/two.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><p class="convention-line">drei</p><p class="convention-line">vier</p></body></html>`},
		fixtureFile{"OPS/extra.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><p class="convention-line">fünf</p></body></html>`},
	)
}

func TestExtractV2BaseConventionReportsNoMatchedConvention(t *testing.T) {
	directories := []string{
		"testfixtures/faust-excerpt",
		"testdata",
		"testfixtures/epub2-clean",
		"testfixtures/epub3-edge-cases",
		"testfixtures/epub3-main-text",
		"testfixtures/epub3-reimport",
	}
	for _, directory := range directories {
		t.Run(directory, func(t *testing.T) {
			extraction, err := ExtractV2(fixtureDirectory(t, directory))
			require.NoError(t, err)
			require.Equal(t, MarkupConventionIdentity{}, extraction.MatchedConvention, "no producer convention matches these fixtures, so base applies")
			require.True(t, extraction.Structure.Recorded)
		})
	}
}

func TestExtractV2AppliesTheBaseConventionWhenNoConventionMatches(t *testing.T) {
	extraction, err := ExtractV2(conventionFixture(t))
	require.NoError(t, err)
	require.Equal(t, MarkupConventionIdentity{}, extraction.MatchedConvention)
	require.Equal(t, "eins\n\nzwei", unitByManifest(t, extraction.Book, "one").Text)
}

func TestRecognitionSelectsTheSingleMatchingConventionOrBase(t *testing.T) {
	line := testMarkupConvention{identity: MarkupConventionIdentity{Identity: "test-line", Version: 2}}
	match := line
	match.fingerprint = FingerprintMatch
	partial := line
	partial.fingerprint = FingerprintPartialMatch
	noMatch := line
	noMatch.fingerprint = FingerprintNoMatch
	other := testMarkupConvention{
		identity:    MarkupConventionIdentity{Identity: "test-other", Version: 1},
		fingerprint: FingerprintMatch,
	}
	tests := []struct {
		name        string
		conventions []MarkupConvention
		wantMatched MarkupConventionIdentity
		wantFirst   string
	}{
		{
			name:        "a single match selects it",
			conventions: []MarkupConvention{match},
			wantMatched: line.identity,
			wantFirst:   "eins\nzwei",
		},
		{
			name:        "a partial match selects base",
			conventions: []MarkupConvention{partial},
			wantMatched: MarkupConventionIdentity{},
			wantFirst:   "eins\n\nzwei",
		},
		{
			name:        "no match selects base",
			conventions: []MarkupConvention{noMatch},
			wantMatched: MarkupConventionIdentity{},
			wantFirst:   "eins\n\nzwei",
		},
		{
			name:        "two matches select base",
			conventions: []MarkupConvention{match, other},
			wantMatched: MarkupConventionIdentity{},
			wantFirst:   "eins\n\nzwei",
		},
		{
			name:        "a match alongside a partial match selects base",
			conventions: []MarkupConvention{match, partial},
			wantMatched: MarkupConventionIdentity{},
			wantFirst:   "eins\n\nzwei",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extraction, err := extractContractWithConventions(conventionFixture(t), domain.ExtractedUnitsSchemaVersionV2, tt.conventions)
			require.NoError(t, err)
			require.Equal(t, tt.wantMatched, extraction.MatchedConvention)
			require.Equal(t, tt.wantFirst, unitByManifest(t, extraction.Book, "one").Text)
		})
	}
}

func TestRecognitionFingerprintsEveryReadableSpineDocumentOnce(t *testing.T) {
	var seen [][]ConventionDocument
	convention := testMarkupConvention{
		identity:    MarkupConventionIdentity{Identity: "test-line", Version: 1},
		fingerprint: FingerprintMatch,
		seen:        &seen,
	}
	extraction, err := extractContractWithConventions(conventionFixture(t), domain.ExtractedUnitsSchemaVersionV2, []MarkupConvention{convention})
	require.NoError(t, err)

	t.Run("recognition runs once for the Book", func(t *testing.T) {
		require.Len(t, seen, 1)
	})
	t.Run("the fingerprint sees every readable spine document in order", func(t *testing.T) {
		require.Len(t, seen[0], 2)
		require.Equal(t, "OPS/one.xhtml", seen[0][0].Path)
		require.Equal(t, "OPS/two.xhtml", seen[0][1].Path)
	})
	t.Run("the matched convention drives every unit", func(t *testing.T) {
		require.Equal(t, convention.identity, extraction.MatchedConvention)
		require.Equal(t, "eins\nzwei", unitByManifest(t, extraction.Book, "one").Text)
		require.Equal(t, "drei\nvier", unitByManifest(t, extraction.Book, "two").Text)
	})
}

func TestSplitTextAtPartitionsSpans(t *testing.T) {
	extractor := newXHTMLV2ExtractorWithConvention(baseMarkupConvention{})
	extractor.text = []rune("abc\ndef")
	extractor.styles = make([]ConventionInlineStyle, len(extractor.text))
	extractor.spans = []relativeRoleSpan{
		{role: domain.SourceStructureRoleSpeaker, start: 0, end: 2},
		{role: domain.SourceStructureRoleDirection, start: 4, end: 7},
	}
	split := extractor.splitTextAt(4)
	require.Equal(t, "abc", string(split.previousText))
	require.Equal(t, "def", string(split.currentText))
	require.Equal(t, []relativeRoleSpan{
		{role: domain.SourceStructureRoleSpeaker, start: 0, end: 2},
	}, split.previousSpans)
	require.Equal(t, []relativeRoleSpan{
		{role: domain.SourceStructureRoleDirection, start: 0, end: 3},
	}, split.currentSpans)
}

func TestBaseConventionReWalkReproducesStoredUnitText(t *testing.T) {
	data := fixtureDirectory(t, "testfixtures/faust-excerpt")
	extraction, err := ExtractV2(data)
	require.NoError(t, err)
	require.Equal(t, MarkupConventionIdentity{}, extraction.MatchedConvention)
	for _, unit := range extraction.Book.ExtractedUnits.Units {
		t.Run(unit.ManifestID, func(t *testing.T) {
			document, err := readSpineDocument(data, unit.SpineIndex)
			require.NoError(t, err)
			require.NotNil(t, document)
			walk, err := walkSpineDocument(document, baseMarkupConvention{})
			require.NoError(t, err)
			require.Equal(t, unit.Text, documentText(walk.groups))
		})
	}
}
