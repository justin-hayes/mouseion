package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// replaceStatisticsPositions rewrites the statistics Position report of each
// Reading day a batch's stored visits touched, for every touched digest that is
// linked to a Book. Each report is computed over all the day's stored visits,
// not just the batch's, so a late upload cannot displace a later visit, and it
// replaces the day's earlier report. Each locks its Document row then its Book
// as every link writer does, in digest order. Callers run it in the
// batch's transaction, after the visits are stored.
func replaceStatisticsPositions(ctx context.Context, q *sqlcgen.Queries, owner string, stored []domain.PageVisit) error {
	for _, touched := range domain.TouchedReadingDays(stored) {
		bookID, err := q.GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: touched.Digest})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err := lockDocumentAndBook(ctx, q, owner, touched.Digest, bookID, false); err != nil {
			return err
		}
		if err := replaceStatisticsPosition(ctx, q, owner, touched.Digest, bookID, touched.Day); err != nil {
			return err
		}
	}
	return nil
}

// replaceStatisticsPosition deletes the Book's statistics report of the digest
// for the Reading day and records the one the day's stored visits make.
func replaceStatisticsPosition(ctx context.Context, q *sqlcgen.Queries, owner, digest, bookID, day string) error {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return err
	}
	readingDay := pgtype.Date{Time: date, Valid: true}
	rows, err := q.ListDigestDayPageVisits(ctx, sqlcgen.ListDigestDayPageVisitsParams{
		Owner: owner, Document: digest, Zone: domain.StudyTimeZone, StartHour: domain.StudyDayStartHour, ReadingDay: readingDay,
	})
	if err != nil {
		return err
	}
	visits := make([]domain.PageVisit, 0, len(rows))
	for _, row := range rows {
		visits = append(visits, domain.PageVisit{
			Digest: digest, DeviceID: row.DeviceID, Page: row.Page, TotalPages: row.TotalPages,
			Start: row.StartedAt, Duration: row.DurationSeconds,
		})
	}
	positions := domain.StatisticsPositions(visits)
	if len(positions) != 1 {
		return errors.New("statistics position: the Reading day has no stored visit")
	}
	if err := q.DeleteStatisticsPositionReport(ctx, sqlcgen.DeleteStatisticsPositionReportParams{
		Owner: owner, Book: bookID, Document: pgtype.Text{String: digest, Valid: true}, ReadingDay: readingDay,
	}); err != nil {
		return err
	}
	p := positions[0]
	return q.InsertStatisticsPositionReport(ctx, sqlcgen.InsertStatisticsPositionReportParams{
		Owner: owner, Book: bookID, Fraction: p.Fraction, RecordedAt: p.RecordedAt, Device: p.DeviceID, Document: pgtype.Text{String: digest, Valid: true}, ReadingDay: readingDay,
	})
}
