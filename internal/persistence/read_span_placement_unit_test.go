package persistence

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

const readSpanUnitTestDigest = "0123456789abcdef0123456789abcdef"

func testReadSpanPlacing(place ReadSpanPlacer, units ...readSpanUnit) *readSpanPlacing {
	placing := &readSpanPlacing{
		owner: "owner",
		current: sqlcgen.GetBookCurrentAnalysisForLookupsRow{
			AnalysisRunID: "11111111-1111-1111-1111-111111111111",
			CorpusID:      "22222222-2222-2222-2222-222222222222",
		},
		source:  sqlcgen.GetBookPositionAnchorSourceRow{SchemaVersion: 1},
		content: []byte("content"),
		digests: map[string]bool{readSpanUnitTestDigest: true},
		units:   units,
		bySpine: make(map[int64]int, len(units)),
		locators: ReadSpanPlacementLocators{
			Place: place,
		},
	}
	for i, unit := range units {
		placing.bySpine[unit.SpineIndex] = i
	}
	return placing
}

func testReadSpanRow(start, end string) sqlcgen.ListBookReadSpansToPlaceRow {
	return sqlcgen.ListBookReadSpansToPlaceRow{
		ID: "span", DocumentDigest: readSpanUnitTestDigest, StartXpointer: start, EndXpointer: end,
	}
}

func exactPlacer(offsets ...int) ReadSpanPlacer {
	call := 0
	return func([]byte, uint64, string, int, domain.MatchedConvention, string) (int, domain.PositionPrecision, error) {
		offset := offsets[call]
		call++
		return offset, domain.PositionPrecisionExact, nil
	}
}

func classicalExactPlacer(offsets ...int) ClassicalReadSpanPlacer {
	call := 0
	return func([]byte, uint64, string, string) (int, domain.PositionPrecision, error) {
		offset := offsets[call]
		call++
		return offset, domain.PositionPrecisionExact, nil
	}
}

func TestReadSpanPlacingPassesTheSnapshotsMatchedConvention(t *testing.T) {
	unit := readSpanUnit{UnitID: "unit", SpineIndex: 0, Selected: true, Text: "text"}
	cases := []struct {
		name string
		row  sqlcgen.GetBookPositionAnchorSourceRow
		want domain.MatchedConvention
	}{
		{"a base snapshot", sqlcgen.GetBookPositionAnchorSourceRow{SchemaVersion: 2}, domain.MatchedConvention{}},
		{"a recorded producer convention", sqlcgen.GetBookPositionAnchorSourceRow{SchemaVersion: 2, MatchedConventionIdentity: "reclam", MatchedConventionVersion: 1}, domain.MatchedConvention{Identity: "reclam", Version: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got domain.MatchedConvention
			placing := testReadSpanPlacing(func(_ []byte, _ uint64, _ string, _ int, matched domain.MatchedConvention, _ string) (int, domain.PositionPrecision, error) {
				got = matched
				return 1, domain.PositionPrecisionExact, nil
			}, unit)
			placing.source = tc.row

			_, err := placing.placeSpan(t.Context(), testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "/body/DocFragment[1]/body/p[1]/text().1"))
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestReadSpanPlacingReportsAnUnparseableEnd(t *testing.T) {
	placing := testReadSpanPlacing(exactPlacer(0, 1), readSpanUnit{UnitID: "unit", SpineIndex: 0, Selected: true, Text: "text"})

	t.Run("start", func(t *testing.T) {
		_, err := placing.placeSpan(t.Context(), testReadSpanRow("bad", "/body/DocFragment[1]/body/p[1]/text().1"))
		require.Error(t, err)
	})
	t.Run("end", func(t *testing.T) {
		_, err := placing.placeSpan(t.Context(), testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "bad"))
		require.Error(t, err)
	})
}

func TestReadSpanPlacingPropagatesALocatorError(t *testing.T) {
	unit := readSpanUnit{UnitID: "unit", SpineIndex: 0, Selected: true, Text: "text"}
	failing := func() ReadSpanPlacer {
		return func([]byte, uint64, string, int, domain.MatchedConvention, string) (int, domain.PositionPrecision, error) {
			return 0, "", errors.New("cannot locate")
		}
	}

	t.Run("at the start of a one-unit span", func(t *testing.T) {
		_, err := testReadSpanPlacing(failing(), unit).spanPieces(testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "/body/DocFragment[1]/body/p[1]/text().1"), 0, 0)
		require.Error(t, err)
	})
	t.Run("at the end of a one-unit span", func(t *testing.T) {
		call := 0
		placing := testReadSpanPlacing(func([]byte, uint64, string, int, domain.MatchedConvention, string) (int, domain.PositionPrecision, error) {
			call++
			if call == 1 {
				return 0, domain.PositionPrecisionExact, nil
			}
			return 0, "", errors.New("cannot locate")
		}, unit)
		_, err := placing.spanPieces(testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "/body/DocFragment[1]/body/p[1]/text().1"), 0, 0)
		require.Error(t, err)
	})
	t.Run("when the start is in a spine item with no unit", func(t *testing.T) {
		placed := readSpanUnit{UnitID: "unit", SpineIndex: 1, Selected: true, Text: "text"}
		_, err := testReadSpanPlacing(failing(), placed).missingEndPieces(
			testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "/body/DocFragment[2]/body/p[1]/text().1"), 0, 1, 0, 0, false, true)
		require.Error(t, err)
	})
	t.Run("when the end is in a spine item with no unit", func(t *testing.T) {
		placed := readSpanUnit{UnitID: "unit", SpineIndex: 0, Selected: true, Text: "text"}
		_, err := testReadSpanPlacing(failing(), placed).missingEndPieces(
			testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "/body/DocFragment[2]/body/p[1]/text().1"), 0, 1, 0, 0, true, false)
		require.Error(t, err)
	})
}

func TestReadSpanPlacingRecordsASpanWithNoCharactersAsOutside(t *testing.T) {
	placing := testReadSpanPlacing(exactPlacer(3, 0),
		readSpanUnit{UnitID: "first", SpineIndex: 0, Selected: true, Text: "abc"},
		readSpanUnit{UnitID: "second", SpineIndex: 1, Selected: true, Text: "def"},
	)

	result, err := placing.placeSpan(t.Context(), testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().3", "/body/DocFragment[2]/body/p[1]/text().0"))
	require.NoError(t, err)

	require.Len(t, result.puts, 1, "a span that covers no characters is not left pending")
	require.Equal(t, string(domain.ReadSpanOutsideAnalysedText), result.puts[0].Reason.String)
	require.True(t, result.puts[0].Corpus.Valid, "outside carries the corpus")
	require.False(t, result.puts[0].Unit.Valid, "no unit has text to name")
}

func TestAddWholePieceSkipsAnEmptyUnit(t *testing.T) {
	plan := readSpanPieces{}

	addWholePiece(&plan, readSpanUnit{UnitID: "empty", Selected: true})

	require.Empty(t, plan.pieces)
	require.Nil(t, plan.outside)
}

// classicalReadSpanPlacing is a placing over one unit sliced into two spine
// files: runes 0-4 are spine 0's slice and 5-9 are spine 1's.
func classicalReadSpanPlacing(placeClassical ClassicalReadSpanPlacer, read LibraryFileReader) *readSpanPlacing {
	placing := testReadSpanPlacing(nil, readSpanUnit{UnitID: "unit", SpineIndex: 0, Selected: true, Text: "abcdefghij"})
	placing.spine = spineMapping{
		digest: readSpanUnitTestDigest,
		sha256: "sha",
		slices: map[int]domain.LibraryFileTextRange{
			0: {SpineIndex: 0, StartOffset: 0, EndOffset: 5},
			1: {SpineIndex: 1, StartOffset: 5, EndOffset: 10},
		},
	}
	placing.locators.PlaceClassical = placeClassical
	placing.locators.ReadLibraryFile = read
	placing.generatedFile = generatedFileCache{sha256: "sha", reader: read}
	return placing
}

func readClassicalSpanRow() sqlcgen.ListBookReadSpansToPlaceRow {
	return testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "/body/DocFragment[2]/body/p[1]/text().1")
}

func TestReadSpanPlacingPlacesAClassicalSpanAcrossTwoSlices(t *testing.T) {
	placing := classicalReadSpanPlacing(classicalExactPlacer(2, 1, 2, 1), func(context.Context, string) ([]byte, error) { return []byte("epub"), nil })

	result, err := placing.placeSpan(t.Context(), readClassicalSpanRow())
	require.NoError(t, err)
	require.Len(t, result.puts, 1, "both ends are pieces of the one unit")
	put := result.puts[0]
	require.False(t, put.Reason.Valid)
	require.Equal(t, "unit", put.Unit.String)
	require.Equal(t, int64(2), put.SpanStart.Int64, "spine 0's slice starts at the unit's first rune")
	require.Equal(t, int64(6), put.SpanEnd.Int64, "spine 1's slice starts at rune 5")
	require.Equal(t, string(domain.PositionPrecisionExact), put.StartPrecision.String)
	require.Equal(t, string(domain.PositionPrecisionExact), put.EndPrecision.String)
}

func TestReadSpanPlacingLeavesAnUnalignableClassicalSpanUnplaced(t *testing.T) {
	exact := func([]byte, uint64, string, string) (int, domain.PositionPrecision, error) {
		return 0, domain.PositionPrecisionExact, nil
	}
	unitPrecision := func([]byte, uint64, string, string) (int, domain.PositionPrecision, error) {
		return 0, domain.PositionPrecisionUnit, nil
	}
	keptFile := func(context.Context, string) ([]byte, error) { return []byte("epub"), nil }
	goneFile := func(context.Context, string) ([]byte, error) { return nil, fs.ErrNotExist }

	cases := []struct {
		name    string
		placing *readSpanPlacing
	}{
		{"an end placed only to its slice", classicalReadSpanPlacing(unitPrecision, keptFile)},
		{"a generated file the object store no longer holds", classicalReadSpanPlacing(exact, goneFile)},
		{"no classical locator", classicalReadSpanPlacing(nil, keptFile)},
		{"no Library file store", classicalReadSpanPlacing(exact, nil)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := tc.placing.placeSpan(t.Context(), readClassicalSpanRow())
			require.NoError(t, err)
			require.Len(t, result.puts, 1)
			require.Equal(t, string(domain.ReadSpanClassicalFile), result.puts[0].Reason.String)
			require.False(t, result.puts[0].Unit.Valid, "a classical file's span names no unit")
		})
	}
}

func TestReadSpanPlacingLeavesAClassicalSpanUnplacedWhenItCannotSlice(t *testing.T) {
	t.Parallel()
	placer := classicalExactPlacer(5, 0)
	kept := func(context.Context, string) ([]byte, error) { return []byte("epub"), nil }
	cases := []struct {
		name   string
		mutate func(*readSpanPlacing)
		row    sqlcgen.ListBookReadSpansToPlaceRow
	}{
		{
			"the analysis is not one unit",
			func(p *readSpanPlacing) {
				p.units = append(p.units, readSpanUnit{UnitID: "other", SpineIndex: 2, Selected: true, Text: "xyz"})
			},
			readClassicalSpanRow(),
		},
		{"a unit that is not selected", func(p *readSpanPlacing) { p.units[0].Selected = false }, readClassicalSpanRow()},
		{"an unparseable start", func(*readSpanPlacing) {}, testReadSpanRow("bad", "/body/DocFragment[2]/body/p[1]/text().1")},
		{"an unparseable end", func(*readSpanPlacing) {}, testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "bad")},
		{
			"a stored range outside its slice",
			func(p *readSpanPlacing) {
				p.spine.slices[0] = domain.LibraryFileTextRange{SpineIndex: 0, StartOffset: 0, EndOffset: 100}
			},
			readClassicalSpanRow(),
		},
		{"the ends meet", func(*readSpanPlacing) {}, readClassicalSpanRow()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			placing := classicalReadSpanPlacing(placer, kept)
			tc.mutate(placing)

			result, err := placing.placeSpan(t.Context(), tc.row)

			require.NoError(t, err)
			require.Len(t, result.puts, 1)
			require.Equal(t, string(domain.ReadSpanClassicalFile), result.puts[0].Reason.String)
		})
	}
}

func TestReadSpanPlacingReportsAClassicalFileReadFailure(t *testing.T) {
	t.Parallel()
	exact := func([]byte, uint64, string, string) (int, domain.PositionPrecision, error) {
		return 0, domain.PositionPrecisionExact, nil
	}
	placing := classicalReadSpanPlacing(exact, func(context.Context, string) ([]byte, error) { return nil, errors.New("disk on fire") })

	_, err := placing.placeSpan(t.Context(), readClassicalSpanRow())

	require.ErrorContains(t, err, "read generated Library file sha")
	require.ErrorContains(t, err, "disk on fire")
}

func TestReadSpanPlacingReportsAClassicalLocatorFailure(t *testing.T) {
	t.Parallel()
	kept := func(context.Context, string) ([]byte, error) { return []byte("epub"), nil }
	t.Run("at the start", func(t *testing.T) {
		t.Parallel()
		placing := classicalReadSpanPlacing(func([]byte, uint64, string, string) (int, domain.PositionPrecision, error) {
			return 0, "", errors.New("cannot locate")
		}, kept)

		_, err := placing.placeSpan(t.Context(), readClassicalSpanRow())

		require.ErrorContains(t, err, "locate the start of Read span span")
	})
	t.Run("at the end", func(t *testing.T) {
		t.Parallel()
		call := 0
		placing := classicalReadSpanPlacing(func([]byte, uint64, string, string) (int, domain.PositionPrecision, error) {
			call++
			if call == 1 {
				return 0, domain.PositionPrecisionExact, nil
			}
			return 0, "", errors.New("cannot locate")
		}, kept)

		_, err := placing.placeSpan(t.Context(), readClassicalSpanRow())

		require.ErrorContains(t, err, "locate the end of Read span span")
	})
}

func TestReadSpanPlacingReadsAUnitsTextOnceForManySpans(t *testing.T) {
	t.Parallel()
	placing := classicalReadSpanPlacing(classicalExactPlacer(2, 1, 2, 1), func(context.Context, string) ([]byte, error) { return []byte("epub"), nil })

	first, err := placing.placeSpan(t.Context(), readClassicalSpanRow())
	require.NoError(t, err)
	secondRow := readClassicalSpanRow()
	secondRow.ID = "span-2"
	second, err := placing.placeSpan(t.Context(), secondRow)
	require.NoError(t, err)

	require.Len(t, first.puts, 1)
	require.Len(t, second.puts, 1)
	require.Equal(t, first.puts[0].SpanStart, second.puts[0].SpanStart)
	require.Equal(t, first.puts[0].SpanEnd, second.puts[0].SpanEnd)
}
