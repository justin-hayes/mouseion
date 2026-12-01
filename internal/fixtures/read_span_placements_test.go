package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

const readSpanPlacementDigest = "22222222222222222222222222222222"

func fixturePlacedSpan(minute int) domain.ReadSpan {
	return domain.ReadSpan{
		StartXPointer: "/body/DocFragment[2]/body/p[1]/text().0",
		EndXPointer:   "/body/DocFragment[2]/body/p[1]/text().40",
		Start:         time.Unix(1790000000, 0).Add(time.Duration(minute) * time.Minute),
		Duration:      30,
	}
}

func TestFixtureBookReadSpansCountsOnlySpansWithNoPlacedPiece(t *testing.T) {
	store := NewStore()
	store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, readSpanPlacementDigest, "Boox", []SeededReadSpan{
		{Span: fixturePlacedSpan(0), Reason: domain.ReadSpanAnotherFile},
		{Span: fixturePlacedSpan(1), Reason: domain.ReadSpanOutsideAnalysedText},
		{Span: fixturePlacedSpan(2)},
		{Span: fixturePlacedSpan(3), Pending: true},
	})
	store.readSpanPlacements = append(store.readSpanPlacements, fixtureReadSpanPlacement{
		spanID: "missing", analysis: store.readSpanPlacements[0].analysis, reason: domain.ReadSpanAnotherFile,
	})

	spans, err := store.BookReadSpans(t.Context(), OwnerID, LemmaFlagBookID)
	require.NoError(t, err)
	require.Equal(t, []domain.ReadSpanUnplacedCount{
		{Reason: domain.ReadSpanAnotherFile, Count: 1},
		{Reason: domain.ReadSpanOutsideAnalysedText, Count: 1},
	}, spans.Unplaced)
}

func TestFixtureBookReadSpansDoesNotCountAPartlyPlacedSpan(t *testing.T) {
	store := NewStore()
	store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, readSpanPlacementDigest, "Boox", []SeededReadSpan{
		{Span: fixturePlacedSpan(0), Reason: domain.ReadSpanOutsideAnalysedText},
	})
	store.readSpanPlacements = append(store.readSpanPlacements, fixtureReadSpanPlacement{
		spanID:   store.readSpans[len(store.readSpans)-1].id,
		analysis: store.readSpanPlacements[len(store.readSpanPlacements)-1].analysis,
		reason:   "",
	})

	spans, err := store.BookReadSpans(t.Context(), OwnerID, LemmaFlagBookID)
	require.NoError(t, err)
	require.Empty(t, spans.Unplaced, "a span with a placed piece is not unplaced")
}

func TestFixtureBookReadSpansShowsNoAnalysisWhenTheBookHasNone(t *testing.T) {
	const unanalysedBook = "fixture-no-analysis-book"
	store := NewStore()
	store.SeedBookReadSpans(OwnerID, unanalysedBook, readSpanPlacementDigest, "Boox", []SeededReadSpan{
		{Span: fixturePlacedSpan(0), Reason: domain.ReadSpanNoAnalysis},
		{Span: fixturePlacedSpan(1), Reason: domain.ReadSpanAnotherFile},
	})

	spans, err := store.BookReadSpans(t.Context(), OwnerID, unanalysedBook)
	require.NoError(t, err)
	require.Equal(t, []domain.ReadSpanUnplacedCount{
		{Reason: domain.ReadSpanNoAnalysis, Count: 1},
	}, spans.Unplaced, "another file waits for an analysis, so it is not current")
}
