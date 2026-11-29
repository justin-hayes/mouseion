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
		// Lock before reading the link that decides the write. A link made
		// concurrently cannot see this batch's uncommitted visits, so it must
		// wait for the batch's commit and then find the day reports written
		// here. Writers of a link all take the Document row first, so locking
		// it, and then the Book of the link read under it, keeps the link
		// still while the reports are written. An unlinked digest locks only
		// its Document row.
		if err := lockDocumentAndBook(ctx, q, owner, touched.Digest, "", false); err != nil {
			return err
		}
		bookID, err := q.GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: touched.Digest})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err := lockBookForUpdate(ctx, q, owner, bookID); err != nil {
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
		visits = append(visits, storedPageVisit(digest, row.DeviceID, row.Page, row.TotalPages, row.StartedAt, row.DurationSeconds))
	}
	positions := domain.StatisticsPositions(visits)
	if len(positions) != 1 {
		return errors.New("statistics position: the Reading day has no stored visit")
	}
	return writeStatisticsPosition(ctx, q, owner, digest, bookID, positions[0])
}

// addStatisticsReports records one statistics report of the Book for each
// Reading day the owner's stored visits of the digest span, as a fresh link
// needs. No stored visits add nothing. Callers hold the digest's Document row lock.
func addStatisticsReports(ctx context.Context, q *sqlcgen.Queries, owner, digest, bookID string) error {
	rows, err := q.ListDigestPageVisits(ctx, sqlcgen.ListDigestPageVisitsParams{Owner: owner, Document: digest})
	if err != nil {
		return err
	}
	visits := make([]domain.PageVisit, 0, len(rows))
	for _, row := range rows {
		visits = append(visits, storedPageVisit(digest, row.DeviceID, row.Page, row.TotalPages, row.StartedAt, row.DurationSeconds))
	}
	for _, p := range domain.StatisticsPositions(visits) {
		if err := writeStatisticsPosition(ctx, q, owner, digest, bookID, p); err != nil {
			return err
		}
	}
	return nil
}

// writeStatisticsPosition replaces the Book's statistics report of the digest
// for the position's Reading day with the position.
func writeStatisticsPosition(ctx context.Context, q *sqlcgen.Queries, owner, digest, bookID string, p domain.StatisticsPosition) error {
	date, err := time.Parse(time.DateOnly, p.Day)
	if err != nil {
		return err
	}
	readingDay := pgtype.Date{Time: date, Valid: true}
	document := pgtype.Text{String: digest, Valid: true}
	if err := q.DeleteStatisticsPositionReport(ctx, sqlcgen.DeleteStatisticsPositionReportParams{
		Owner: owner, Book: bookID, Document: document, ReadingDay: readingDay,
	}); err != nil {
		return err
	}
	return q.InsertStatisticsPositionReport(ctx, sqlcgen.InsertStatisticsPositionReportParams{
		Owner: owner, Book: bookID, Fraction: p.Fraction, RecordedAt: p.RecordedAt, Device: p.DeviceID, Document: document, ReadingDay: readingDay,
	})
}

// storedPageVisit maps a stored visit row, from either listing query, to the
// domain visit.
func storedPageVisit(digest, deviceID string, page, totalPages int, start time.Time, duration int) domain.PageVisit {
	return domain.PageVisit{Digest: digest, DeviceID: deviceID, Page: page, TotalPages: totalPages, Start: start, Duration: duration}
}
