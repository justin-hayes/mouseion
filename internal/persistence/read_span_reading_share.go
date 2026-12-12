package persistence

import (
	"context"
	"fmt"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookReadingShare is what Book detail's "What you've read" shows: for each
// selected unit of the Book's main text, in reading order, the share of its text
// covered by the union of the counting Read spans' placed pieces (with the
// whitespace-only gaps between them bridged, domain.CoveredShare) and when it was
// last read, plus the Book's total share over the selected units. A counting
// span is one placed against the Book's current analysis that held the screen
// for at least 5 seconds. The result is empty when no counting span is placed in
// that run, and it is signal only: it never changes Study.
func (s *PostgresStore) BookReadingShare(ctx context.Context, owner, bookID string) (domain.BookReadingShare, error) {
	return bookReadingShare(ctx, s.pool, owner, bookID)
}

// bookReadingShare reads the Book's current analysis, its placed pieces and its
// units once and works out each unit's share and last read time.
func bookReadingShare(ctx context.Context, db sqlcgen.DBTX, owner, bookID string) (domain.BookReadingShare, error) {
	q := sqlcgen.New(db)
	current, hasAnalysis, err := currentAnalysisForLookups(ctx, q, owner, bookID)
	if err != nil || !hasAnalysis {
		return domain.BookReadingShare{}, err
	}
	pieces, err := q.ListReadSpanEncounterPiecesForBooks(ctx, sqlcgen.ListReadSpanEncounterPiecesForBooksParams{Owner: owner, Books: []string{bookID}})
	if err != nil {
		return domain.BookReadingShare{}, fmt.Errorf("read the placed Read spans of Book %s: %w", bookID, err)
	}
	// A span shorter than the minimum counts nothing, and its piece must not
	// make the section appear either.
	counted := make(map[string][]domain.ReadingSharePiece)
	lastRead := make(map[string]time.Time)
	anyCounting := false
	minimum := int64(domain.MinEncounterSpanDuration / time.Second)
	for _, piece := range pieces {
		// A span with no placed piece here still lists its duration, but it
		// covers no text: only a placed piece counts.
		if !piece.Placed || piece.DurationSeconds < minimum {
			continue
		}
		anyCounting = true
		counted[piece.UnitID] = append(counted[piece.UnitID], domain.ReadingSharePiece{Start: piece.SpanStart, End: piece.SpanEnd})
		if piece.StartedAt.After(lastRead[piece.UnitID]) {
			lastRead[piece.UnitID] = piece.StartedAt
		}
	}
	if !anyCounting {
		return domain.BookReadingShare{}, nil
	}
	// The units carry their stored text, so they are read only once a counting
	// piece needs measuring.
	units, err := q.ListBookReadingShareUnits(ctx, sqlcgen.ListBookReadingShareUnitsParams{Owner: owner, Source: current.SourceMaterialID, Snapshot: current.SnapshotID})
	if err != nil {
		return domain.BookReadingShare{}, fmt.Errorf("read the units of analysis %s: %w", current.AnalysisRunID, err)
	}

	share := domain.BookReadingShare{}
	measured := make([]domain.ReadingShareUnit, 0, len(units))
	for _, unit := range units {
		measured = append(measured, domain.ReadingShareUnit{Text: unit.Text, Selected: unit.Selected, Pieces: counted[unit.UnitID]})
		if !unit.Selected {
			continue
		}
		share.Units = append(share.Units, domain.BookReadingShareUnit{
			UnitID:   unit.UnitID,
			Title:    domain.UnitDisplayTitle(unit.Title, unit.TitleSource, unit.ManifestID, int(unit.UnitOrder)+1),
			Share:    domain.CoveredShare(unit.Text, counted[unit.UnitID]),
			LastRead: lastRead[unit.UnitID],
		})
	}
	share.Total = domain.BookCoveredShare(measured)
	return share, nil
}
