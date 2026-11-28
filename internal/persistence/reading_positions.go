package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// RecordManualPosition records the learner's own Position report for a Book in
// their Reading. The Book's Reading position is its latest report by recorded
// time, with insertion order breaking ties. A Book outside the owner's Reading,
// or another owner's, is ErrNotFound. Recording changes no disposition and no
// Current reading.
func (s *PostgresStore) RecordManualPosition(ctx context.Context, owner, bookID string, entry domain.PositionEntry, recordedAt time.Time) error {
	if owner == "" || bookID == "" {
		return errors.New("persistence: reading position identity is incomplete")
	}
	params := sqlcgen.InsertManualPositionReportParams{
		Fraction: entry.Fraction, RecordedAt: recordedAt, Owner: owner, Book: bookID,
	}
	if entry.Place != nil {
		params.Page, params.PageCount = int4Arg(entry.Place.Page), int4Arg(entry.Place.Count)
	}
	inserted, err := s.queries().InsertManualPositionReport(ctx, params)
	if err != nil {
		return err
	}
	if inserted == 0 {
		return ErrNotFound
	}
	return nil
}

// readingPosition is the Book's latest Position report; ok is false when it
// has none.
func (s *PostgresStore) readingPosition(ctx context.Context, owner, bookID string) (position domain.ReadingPosition, ok bool, err error) {
	row, err := s.queries().GetLatestPositionReport(ctx, sqlcgen.GetLatestPositionReportParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ReadingPosition{}, false, nil
	}
	if err != nil {
		return domain.ReadingPosition{}, false, err
	}
	position = domain.ReadingPosition{Fraction: row.Fraction, Source: domain.PositionSource(row.Source), RecordedAt: row.RecordedAt}
	if row.Page.Valid && row.PageCount.Valid {
		position.Place = &domain.PagePlace{Page: int(row.Page.Int32), Count: int(row.PageCount.Int32)}
	}
	return position, true, nil
}

// rememberedPageCount is the page count of the Book's latest manual report that
// has one, or zero when none does.
func (s *PostgresStore) rememberedPageCount(ctx context.Context, owner, bookID string) (int, error) {
	count, err := s.queries().GetRememberedPageCount(ctx, sqlcgen.GetRememberedPageCountParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return count, err
}

// attachReadingPosition sets the Book's Reading position when it has one, and
// the page count remembered for the next entry.
func (s *PostgresStore) attachReadingPosition(ctx context.Context, owner string, book *domain.MyBook) error {
	position, ok, err := s.readingPosition(ctx, owner, book.Book.ID)
	if err != nil {
		return err
	}
	if ok {
		book.ReadingPosition = &position
	}
	book.RememberedPageCount, err = s.rememberedPageCount(ctx, owner, book.Book.ID)
	return err
}
