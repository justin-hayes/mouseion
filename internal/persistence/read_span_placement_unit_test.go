package persistence

import (
	"errors"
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
		source:  sqlcgen.GetBookPositionAnchorSourceRow{Content: []byte("content"), SchemaVersion: 1},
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
	return func([]byte, uint64, string, int, string) (int, domain.PositionPrecision, error) {
		offset := offsets[call]
		call++
		return offset, domain.PositionPrecisionExact, nil
	}
}

func TestReadSpanPlacingReportsAnUnparseableEnd(t *testing.T) {
	placing := testReadSpanPlacing(exactPlacer(0, 1), readSpanUnit{UnitID: "unit", SpineIndex: 0, Selected: true, Text: "text"})

	t.Run("start", func(t *testing.T) {
		_, err := placing.placeSpan(testReadSpanRow("bad", "/body/DocFragment[1]/body/p[1]/text().1"))
		require.Error(t, err)
	})
	t.Run("end", func(t *testing.T) {
		_, err := placing.placeSpan(testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "bad"))
		require.Error(t, err)
	})
}

func TestReadSpanPlacingPropagatesALocatorError(t *testing.T) {
	unit := readSpanUnit{UnitID: "unit", SpineIndex: 0, Selected: true, Text: "text"}
	failing := func() ReadSpanPlacer {
		return func([]byte, uint64, string, int, string) (int, domain.PositionPrecision, error) {
			return 0, "", errors.New("cannot locate")
		}
	}

	t.Run("at the start of a one-unit span", func(t *testing.T) {
		_, err := testReadSpanPlacing(failing(), unit).spanPieces(testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().0", "/body/DocFragment[1]/body/p[1]/text().1"), 0, 0)
		require.Error(t, err)
	})
	t.Run("at the end of a one-unit span", func(t *testing.T) {
		call := 0
		placing := testReadSpanPlacing(func([]byte, uint64, string, int, string) (int, domain.PositionPrecision, error) {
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

	result, err := placing.placeSpan(testReadSpanRow("/body/DocFragment[1]/body/p[1]/text().3", "/body/DocFragment[2]/body/p[1]/text().0"))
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
