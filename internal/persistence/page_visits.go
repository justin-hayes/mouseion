package persistence

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// RecordPageVisits stores the batch's Page visits under the owner's Document
// digests on behalf of the Device, in one transaction. A visit with the same
// digest, page and start as one already stored is a duplicate and stores
// nothing. Each document's statistics are kept first, so registering sees every
// title the batch names, and the batch's documents are then registered, as for
// Lookups, so a document seen only through statistics is listed as Unlinked. A
// digest the owner dismissed keeps no statistics document, and its visits are
// dropped and counted as accepted, so the plugin does not resend them. Visits need
// no Document link: they follow the digest, so unlinking moves no data. Once the
// visits are stored, each Reading day they touch of a linked digest gets its
// statistics Position report, replacing the day's earlier one.
func (s *PostgresStore) RecordPageVisits(ctx context.Context, ownerID, deviceID string, batch domain.PageVisitBatch, at time.Time) (receipt domain.PageVisitReceipt, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.PageVisitReceipt{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	dismissed := map[string]bool{}
	kept, err := undismissedDocuments(ctx, q, dismissed, ownerID, batch.Documents)
	if err != nil {
		return domain.PageVisitReceipt{}, err
	}
	if err := upsertStatisticsDocuments(ctx, q, ownerID, kept, at); err != nil {
		return domain.PageVisitReceipt{}, err
	}
	if err := s.registerAndAnchorPluginDocuments(ctx, tx, ownerID, deviceID, batch.LookupDocuments()); err != nil {
		return domain.PageVisitReceipt{}, err
	}
	digests := make([]string, 0, len(batch.Documents))
	for _, document := range batch.LookupDocuments() {
		digests = append(digests, document.Digest)
	}
	if err := s.queueDigestHighlightResolutions(ctx, tx, ownerID, digests...); err != nil {
		return domain.PageVisitReceipt{}, err // statistics may have linked a digest that has Highlights waiting
	}
	stored, err := storePageVisits(ctx, q, dismissed, ownerID, deviceID, batch.Visits, at, &receipt)
	if err != nil {
		return domain.PageVisitReceipt{}, err
	}
	if err := replaceStatisticsPositions(ctx, q, ownerID, stored); err != nil {
		return domain.PageVisitReceipt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.PageVisitReceipt{}, err
	}
	return receipt, nil
}

// BookReadingTime is the owner's Book's Reading time over its linked digests,
// and how many Page visits it sums.
func (s *PostgresStore) BookReadingTime(ctx context.Context, ownerID, bookID string) (domain.BookReadingTime, error) {
	row, err := s.queries().BookReadingSeconds(ctx, sqlcgen.BookReadingSecondsParams{Owner: ownerID, Book: bookID})
	if err != nil {
		return domain.BookReadingTime{}, err
	}
	return domain.BookReadingTime{Total: time.Duration(row.Seconds) * time.Second, Visits: int(row.Visits)}, nil
}

// BookReadingDays is the owner's Book's Reading days over its linked digests:
// limit days after skipping offset, newest first, with the day count and the
// last day. The days are summed in SQL.
func (s *PostgresStore) BookReadingDays(ctx context.Context, ownerID, bookID string, offset, limit int) (domain.BookReadingDays, error) {
	q := s.queries()
	summary, err := q.BookReadingDaySummary(ctx, sqlcgen.BookReadingDaySummaryParams{
		Zone: domain.StudyTimeZone, StartHour: domain.StudyDayStartHour, Owner: ownerID, Book: bookID,
	})
	if err != nil {
		return domain.BookReadingDays{}, err
	}
	days := domain.BookReadingDays{Count: int(summary.Days)}
	if summary.LastDay.Valid {
		days.Last = summary.LastDay.Time.Format(time.DateOnly)
	}
	rows, err := q.ListBookReadingDays(ctx, sqlcgen.ListBookReadingDaysParams{
		Zone: domain.StudyTimeZone, StartHour: domain.StudyDayStartHour, Owner: ownerID, Book: bookID, RowLimit: limit + 1, RowOffset: offset,
	})
	if err != nil {
		return domain.BookReadingDays{}, err
	}
	days.More = len(rows) > limit
	for _, row := range rows[:min(len(rows), limit)] {
		days.Days = append(days.Days, domain.ReadingDayTime{Day: row.Day.Time.Format(time.DateOnly), Total: time.Duration(row.Seconds) * time.Second})
	}
	return days, nil
}

// LanguageReadingDays is the owner's Reading time in the language, one entry per
// Reading day with Reading time, oldest first, for the Page visits that started
// in [since, until). It spans every Book of the language with a linked
// Document digest, removed Books included.
func (s *PostgresStore) LanguageReadingDays(ctx context.Context, ownerID, language string, since, until time.Time) ([]domain.ReadingDayTime, error) {
	rows, err := s.queries().ListLanguageReadingDays(ctx, sqlcgen.ListLanguageReadingDaysParams{
		Zone: domain.StudyTimeZone, StartHour: domain.StudyDayStartHour, Owner: ownerID, Language: language, Since: since, Until: until,
	})
	if err != nil {
		return nil, err
	}
	days := make([]domain.ReadingDayTime, 0, len(rows))
	for _, row := range rows {
		days = append(days, domain.ReadingDayTime{Day: row.Day.Time.Format(time.DateOnly), Total: time.Duration(row.Seconds) * time.Second})
	}
	return days, nil
}

// upsertStatisticsDocuments keeps what statistics know of each document, in
// digest order so two batches that overlap lock rows alike.
func upsertStatisticsDocuments(ctx context.Context, q *sqlcgen.Queries, owner string, documents []domain.PageVisitDocument, at time.Time) error {
	sorted := slices.SortedFunc(slices.Values(documents), func(a, b domain.PageVisitDocument) int {
		return strings.Compare(a.Digest, b.Digest)
	})
	for _, d := range sorted {
		if err := q.UpsertStatisticsDocument(ctx, sqlcgen.UpsertStatisticsDocumentParams{
			Owner: owner, Document: d.Digest, Title: d.Title, Authors: d.Authors, Language: d.Language, Pages: d.Pages, SeenAt: at,
		}); err != nil {
			return err
		}
	}
	return nil
}

// undismissedDocuments are the documents whose digest the owner has not
// dismissed: a dismissed digest keeps no new statistics document.
func undismissedDocuments(ctx context.Context, q *sqlcgen.Queries, dismissed map[string]bool, owner string, documents []domain.PageVisitDocument) ([]domain.PageVisitDocument, error) {
	var kept []domain.PageVisitDocument
	for _, d := range documents {
		drop, err := digestDismissed(ctx, q, dismissed, owner, d.Digest)
		if err != nil {
			return nil, err
		}
		if !drop {
			kept = append(kept, d)
		}
	}
	return kept, nil
}

// storePageVisits inserts the visits of digests the owner has not dismissed and
// counts them into the receipt. It returns the visits it stored, not the
// duplicates or the dropped.
func storePageVisits(ctx context.Context, q *sqlcgen.Queries, dismissed map[string]bool, owner, deviceID string, visits []domain.PageVisit, at time.Time, receipt *domain.PageVisitReceipt) ([]domain.PageVisit, error) {
	var stored []domain.PageVisit
	for _, v := range visits {
		drop, err := digestDismissed(ctx, q, dismissed, owner, v.Digest)
		if err != nil {
			return nil, err
		}
		if drop {
			receipt.Accepted++
			continue
		}
		inserted, err := q.InsertPageVisit(ctx, sqlcgen.InsertPageVisitParams{
			Owner: owner, Document: v.Digest, Device: deviceID, Page: v.Page, TotalPages: v.TotalPages,
			StartedAt: v.Start, DurationSeconds: v.Duration, ReceivedAt: at,
		})
		if err != nil {
			return nil, err
		}
		if inserted == 0 {
			receipt.Duplicates++
		} else {
			receipt.Accepted++
			stored = append(stored, v)
		}
	}
	return stored, nil
}
