package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// RecordBookStatuses stores the batch's Book status reports under the owner's
// Document digests on behalf of the Device, in one transaction. A report with
// the same digest, status, status date and observed time as one already stored
// from the Device is a duplicate and stores nothing. The batch's documents are
// registered first, as for Lookups, so a document seen only through its status
// is listed as Unlinked. Reports need no Document link: they follow the digest,
// so unlinking moves no data, and they are kept indefinitely.
//
// A live Finished report for a digest linked to a Book in Reading records a
// Reading completion with the effects Finish has today: the disposition becomes
// Inbox and the Book's Current reading role ends. It records nothing when the
// Device's latest report for the digest was already Finished, so a re-sent
// status records nothing. A later Reading or On hold report withdraws that
// Device's most recent completion for the Book, returning the Book to To Read
// when none remain; the Current reading role is not restored. A backfill
// report, an unlinked digest and a Book outside Reading record nothing (later
// tickets apply those).
func (s *PostgresStore) RecordBookStatuses(ctx context.Context, ownerID, deviceID string, batch domain.BookStatusBatch, at time.Time) (receipt domain.BookStatusReceipt, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.BookStatusReceipt{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	// A completion changes the same learner state Finish and Read next do, so
	// take the same first lock and serialize with them.
	if err := lockLemmaReviewLearnerState(ctx, tx, ownerID); err != nil {
		return domain.BookStatusReceipt{}, err
	}
	if err := s.registerAndAnchorPluginDocuments(ctx, tx, ownerID, deviceID, batch.PluginDocuments()); err != nil {
		return domain.BookStatusReceipt{}, err
	}
	q := sqlcgen.New(tx)
	for _, report := range batch.Statuses {
		statusDate, err := time.Parse(time.DateOnly, report.StatusDate)
		if err != nil {
			return domain.BookStatusReceipt{}, err
		}
		stored, err := recordBookStatus(ctx, q, ownerID, deviceID, report, statusDate, at)
		if err != nil {
			return domain.BookStatusReceipt{}, err
		}
		if stored {
			receipt.Accepted++
		} else {
			receipt.Duplicates++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.BookStatusReceipt{}, err
	}
	return receipt, nil
}

// recordBookStatus stores one report and, when it applies to the Book its digest
// is linked to, applies it: a new live Finished report records a completion, and
// a new Reading or On hold report takes one back. It reports whether the report
// was stored or was a duplicate.
func recordBookStatus(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID string, report domain.BookStatusReport, statusDate, at time.Time) (bool, error) {
	inserted, err := q.InsertBookStatusReport(ctx, sqlcgen.InsertBookStatusReportParams{
		Owner: ownerID, Device: deviceID, Document: report.Digest, Status: string(report.Status),
		StatusDate: pgtype.Date{Time: statusDate, Valid: true},
		ObservedAt: report.ObservedAt, Backfill: report.Backfill, ReceivedAt: at,
	})
	if err != nil {
		return false, err
	}
	if inserted == 0 {
		return false, nil
	}
	switch {
	case report.Status == domain.BookStatusComplete && !report.Backfill:
		return true, recordDeviceCompletion(ctx, q, ownerID, deviceID, report, statusDate)
	case report.Status == domain.BookStatusReading || report.Status == domain.BookStatusAbandoned:
		return true, withdrawDeviceCompletion(ctx, q, ownerID, deviceID, report.Digest)
	default:
		return true, nil
	}
}

// recordDeviceCompletion applies a live Finished report to the Book its digest
// is linked to, when that Book is in Reading and the Device has not already
// reported Finished as its latest status.
func recordDeviceCompletion(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID string, report domain.BookStatusReport, statusDate time.Time) error {
	book, err := q.GetBookInReadingForDocument(ctx, sqlcgen.GetBookInReadingForDocumentParams{Owner: ownerID, Document: report.Digest})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if book.Language == "" {
		// A Book in Reading without a Book language has no study language to
		// record a completion in.
		return nil
	}
	alreadyComplete, err := q.DeviceReportedBookCompleteBefore(ctx, sqlcgen.DeviceReportedBookCompleteBeforeParams{
		Owner: ownerID, Device: deviceID, Document: report.Digest, ObservedAt: report.ObservedAt,
	})
	if err != nil {
		return err
	}
	if alreadyComplete {
		return nil
	}
	reportID, err := q.GetBookStatusReportID(ctx, sqlcgen.GetBookStatusReportIDParams{
		Owner: ownerID, Device: deviceID, Document: report.Digest, Status: string(report.Status),
		StatusDate: pgtype.Date{Time: statusDate, Valid: true}, ObservedAt: report.ObservedAt,
	})
	if err != nil {
		return err
	}
	inserted, err := q.InsertDeviceReadingCompletion(ctx, sqlcgen.InsertDeviceReadingCompletionParams{
		Owner: ownerID, Language: book.Language, Book: book.BookID,
		CompletedAt: domain.BookStatusCompletionTime(statusDate, report.ObservedAt),
		Device:      deviceID, Document: report.Digest, StatusReport: reportID,
	})
	if err != nil {
		return err
	}
	if inserted == 0 {
		return nil
	}
	if err := upsertBookDisposition(ctx, q, ownerID, book.BookID, domain.BookDispositionInbox); err != nil {
		return err
	}
	current, err := q.GetCurrentReadingBookID(ctx, sqlcgen.GetCurrentReadingBookIDParams{Owner: ownerID, Language: book.Language})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if current != book.BookID {
		return nil
	}
	return q.DeleteCurrentReading(ctx, sqlcgen.DeleteCurrentReadingParams{Owner: ownerID, Language: book.Language})
}

// withdrawDeviceCompletion takes back the completion a Finished Book status
// recorded: a later Reading or On hold report from the same Device for the same
// digest withdraws that Device's most recent completion for the Book its digest
// is linked to. Only the Device's own Device completions can match, so a manual
// completion, a Previously read completion and another Device's completion
// stay. A Book left with no completion returns to To Read, since the store
// refuses a stored Inbox without history; the Current reading role is not
// restored.
func withdrawDeviceCompletion(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID, digest string) error {
	bookID, err := q.GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: ownerID, Document: digest})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	completionID, err := q.GetLatestDeviceCompletion(ctx, sqlcgen.GetLatestDeviceCompletionParams{
		Owner: ownerID, Book: bookID, Device: deviceID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	withdrawn, err := q.DeleteDeviceReadingCompletion(ctx, sqlcgen.DeleteDeviceReadingCompletionParams{
		Completion: completionID, Owner: ownerID, Book: bookID, Device: deviceID,
	})
	if err != nil || withdrawn == 0 {
		return err
	}
	remaining, err := q.CountBookCompletions(ctx, sqlcgen.CountBookCompletionsParams{Owner: ownerID, Book: bookID})
	if err != nil {
		return err
	}
	if remaining > 0 {
		return nil
	}
	return upsertBookDisposition(ctx, q, ownerID, bookID, domain.BookDispositionToRead)
}
