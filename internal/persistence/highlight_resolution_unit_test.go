package persistence

import (
	"testing"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

const highlightUnitTestDigest = "0123456789abcdef0123456789abcdef"

func testHighlightResolver(units []sqlcgen.ListSnapshotUnitsForHighlightsRow, textRange domain.LibraryFileTextRange) *highlightResolver {
	return &highlightResolver{
		owner:     "owner",
		current:   sqlcgen.GetBookCurrentAnalysisForLookupsRow{AnalysisRunID: "11111111-1111-1111-1111-111111111111", CorpusID: "22222222-2222-2222-2222-222222222222"},
		units:     units,
		generated: map[string]bool{},
		spine: spineMapping{
			digest: highlightUnitTestDigest,
			slices: map[int]domain.LibraryFileTextRange{0: textRange},
		},
		runes:     map[string][]rune{},
		sentences: map[string][]domain.HighlightSentenceSpan{},
	}
}

func highlightTestRow(pos0, pos1 string) sqlcgen.ListBookHighlightsToResolveRow {
	return sqlcgen.ListBookHighlightsToResolveRow{
		ID: "highlight", DocumentDigest: highlightUnitTestDigest, Pos0: pos0, Pos1: pos1,
	}
}

func TestHighlightResolutionKeepsAClassicalHighlightUnresolvedWhenItCannotSlice(t *testing.T) {
	t.Parallel()
	selected := []sqlcgen.ListSnapshotUnitsForHighlightsRow{{UnitID: "unit", SpineIndex: 0, Selected: true, Text: "abcdefghij"}}
	validRange := domain.LibraryFileTextRange{SpineIndex: 0, StartOffset: 0, EndOffset: 5}
	cases := []struct {
		name      string
		units     []sqlcgen.ListSnapshotUnitsForHighlightsRow
		textRange domain.LibraryFileTextRange
		pos0      string
		pos1      string
		want      domain.HighlightUnresolvedReason
	}{
		{
			"an xpointer that names no spine file", selected, validRange, "42", "42",
			domain.HighlightNotFound,
		},
		{
			"no unit of the analysis", nil, validRange, "/body/DocFragment[1]/body/p[1]", "/body/DocFragment[1]/body/p[1]",
			domain.HighlightOutsideAnalysedText,
		},
		{
			"a unit that is not selected",
			[]sqlcgen.ListSnapshotUnitsForHighlightsRow{{UnitID: "unit", Selected: false}},
			validRange,
			"/body/DocFragment[1]/body/p[1]", "/body/DocFragment[1]/body/p[1]",
			domain.HighlightOutsideAnalysedText,
		},
		{
			"a spine file that holds no unit text", selected, validRange,
			"/body/DocFragment[2]/body/p[1]", "/body/DocFragment[2]/body/p[1]",
			domain.HighlightNotFound,
		},
		{
			"a stored range outside the unit text", selected,
			domain.LibraryFileTextRange{SpineIndex: 0, StartOffset: 0, EndOffset: 100},
			"/body/DocFragment[1]/body/p[1]", "/body/DocFragment[1]/body/p[1]",
			domain.HighlightNotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resolver := testHighlightResolver(tc.units, tc.textRange)

			result, err := resolver.resolveInSpineSlice(t.Context(), highlightTestRow(tc.pos0, tc.pos1))

			require.NoError(t, err)
			require.True(t, result.put.Reason.Valid)
			require.Equal(t, string(tc.want), result.put.Reason.String)
		})
	}
}
