package persistence

import (
	"context"
	"errors"
	"slices"
	"strings"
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
// status records nothing. A Book whose status goes back to reading and is
// finished again records a second completion.
//
// A later live Reading or On hold report withdraws that Device's most recent
// completion for the Book, returning the Book to To Read when none remain; the
// Current reading role is not restored.
//
// A backfill Finished report follows the same effects but is dated noon UTC on
// its status date, and records only when the Book has no completion on or after
// that date; the batch's received backfill reports are applied after it is
// stored, oldest status date first. A backfill report of another status, an
// unlinked digest and a Book outside Reading record nothing here; a report
// stored while its digest was unlinked is applied when the digest links.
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
	receipt, receivedBackfill, err := storeBookStatusBatch(ctx, q, ownerID, deviceID, batch, at)
	if err != nil {
		return domain.BookStatusReceipt{}, err
	}
	// Apply only the backfill reports this batch received, once they are all
	// stored, oldest status date first rather than in the order the plugin
	// listed them. A report held while its Book was outside Reading stays held.
	slices.SortFunc(receivedBackfill, compareReceivedBackfillReports)
	for _, report := range receivedBackfill {
		if err := applyBackfillBookStatusCompletion(ctx, q, ownerID, report.device, report.digest, report.reportID, report.statusDate); err != nil {
			return domain.BookStatusReceipt{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.BookStatusReceipt{}, err
	}
	return receipt, nil
}

// receivedBackfillReport identifies one backfill Finished report the batch just
// stored, to apply once the batch is stored.
type receivedBackfillReport struct {
	device, digest, reportID string
	statusDate, observedAt   time.Time
}

// compareReceivedBackfillReports orders reports as the link query does: oldest
// status date first, then when the plugin saw the change, then the report ID.
func compareReceivedBackfillReports(left, right receivedBackfillReport) int {
	if !left.statusDate.Equal(right.statusDate) {
		if left.statusDate.Before(right.statusDate) {
			return -1
		}
		return 1
	}
	if !left.observedAt.Equal(right.observedAt) {
		if left.observedAt.Before(right.observedAt) {
			return -1
		}
		return 1
	}
	return strings.Compare(left.reportID, right.reportID)
}

// storeBookStatusBatch stores the batch's reports and returns its receipt with
// the backfill Finished reports it stored, to apply once the batch is stored.
func storeBookStatusBatch(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID string, batch domain.BookStatusBatch, at time.Time) (domain.BookStatusReceipt, []receivedBackfillReport, error) {
	var receipt domain.BookStatusReceipt
	var received []receivedBackfillReport
	for _, report := range batch.Statuses {
		statusDate, err := time.Parse(time.DateOnly, report.StatusDate)
		if err != nil {
			return domain.BookStatusReceipt{}, nil, err
		}
		stored, err := recordBookStatus(ctx, q, ownerID, deviceID, report, statusDate, at)
		if err != nil {
			return domain.BookStatusReceipt{}, nil, err
		}
		if !stored {
			receipt.Duplicates++
			continue
		}
		receipt.Accepted++
		if !report.Backfill || report.Status != domain.BookStatusComplete {
			continue
		}
		reportID, err := q.GetBookStatusReportID(ctx, sqlcgen.GetBookStatusReportIDParams{
			Owner: ownerID, Device: deviceID, Document: report.Digest, Status: string(report.Status),
			StatusDate: pgtype.Date{Time: statusDate, Valid: true}, ObservedAt: report.ObservedAt,
		})
		if err != nil {
			return domain.BookStatusReceipt{}, nil, err
		}
		received = append(received, receivedBackfillReport{
			device: deviceID, digest: report.Digest, reportID: reportID,
			statusDate: statusDate, observedAt: report.ObservedAt,
		})
	}
	return receipt, received, nil
}

// recordBookStatus stores one report and, when it applies to the Book its digest
// is linked to, applies it: a new live Finished report records a completion, and
// a new live Reading or On hold report takes one back. A backfill report is
// only stored: the transaction applies the batch's received backfill reports
// once it is stored. It reports whether the report was stored or was a
// duplicate.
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
	if report.Backfill {
		// A backfill report is only stored here: the transaction applies the
		// batch's received backfill reports once it is stored.
		return true, nil
	}
	return true, applyBookStatusReport(ctx, q, ownerID, deviceID, report, statusDate)
}

// applyBookStatusReport applies one stored report to the Book its digest is
// linked to: a live Finished report records a Device completion, a live Reading
// or On hold report withdraws that Device's most recent one, and a backfill
// Finished report records a completion dated noon UTC on its status date unless
// the Book already has a completion on or after it. Live recording and a link
// that applies the digest's stored reports both go through it, so the
// withdrawal and backfill rules apply whichever stored the report.
func applyBookStatusReport(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID string, report domain.BookStatusReport, statusDate time.Time) error {
	switch {
	case report.Backfill:
		if report.Status != domain.BookStatusComplete {
			return nil
		}
		reportID, err := q.GetBookStatusReportID(ctx, sqlcgen.GetBookStatusReportIDParams{
			Owner: ownerID, Device: deviceID, Document: report.Digest, Status: string(report.Status),
			StatusDate: pgtype.Date{Time: statusDate, Valid: true}, ObservedAt: report.ObservedAt,
		})
		if err != nil {
			return err
		}
		return applyBackfillBookStatusCompletion(ctx, q, ownerID, deviceID, report.Digest, reportID, statusDate)
	case report.Status == domain.BookStatusComplete:
		return recordDeviceCompletion(ctx, q, ownerID, deviceID, report, statusDate)
	case report.Status == domain.BookStatusReading || report.Status == domain.BookStatusAbandoned:
		return withdrawDeviceCompletion(ctx, q, ownerID, deviceID, report.Digest)
	default:
		return nil
	}
}

// applyStoredBookStatuses applies the owner's stored Book status reports of the
// digest to the Book a new link just joined, oldest first, so a status the
// plugin reported before the link takes effect when the learner links it. Each
// live report goes through the same rule as a newly arrived one; the digest's
// stored backfill Finished reports are then applied oldest status date first. A
// Book outside Reading records nothing. Callers hold the digest's Document row
// and the Book row.
func applyStoredBookStatuses(ctx context.Context, q *sqlcgen.Queries, owner, digest string) error {
	rows, err := q.ListDigestLiveBookStatusReports(ctx, sqlcgen.ListDigestLiveBookStatusReportsParams{Owner: owner, Document: digest})
	if err != nil {
		return err
	}
	for _, row := range rows {
		report := domain.BookStatusReport{
			Digest: digest, DeviceID: row.DeviceID, Status: domain.BookStatus(row.Status), ObservedAt: row.ObservedAt,
		}
		if err := applyBookStatusReport(ctx, q, owner, row.DeviceID, report, row.StatusDate.Time); err != nil {
			return err
		}
	}
	return applyStoredBackfillBookStatuses(ctx, q, owner, digest)
}

// applyStoredBackfillBookStatuses applies the owner's digest's stored backfill
// Finished reports that no Device completion names yet, oldest status date
// first. It runs when the digest links, so reports stored while the digest was
// unlinked finish the Book then; one a completion names is never applied twice.
func applyStoredBackfillBookStatuses(ctx context.Context, q *sqlcgen.Queries, ownerID, digest string) error {
	reports, err := q.ListUnappliedBackfillBookStatusReportsForDigest(ctx, sqlcgen.ListUnappliedBackfillBookStatusReportsForDigestParams{
		Owner: ownerID, Document: digest,
	})
	if err != nil {
		return err
	}
	for _, report := range reports {
		stored := domain.BookStatusReport{
			Digest: report.Document, DeviceID: report.Device, Status: domain.BookStatusComplete,
			ObservedAt: report.ObservedAt, Backfill: true,
		}
		if err := applyBookStatusReport(ctx, q, ownerID, report.Device, stored, report.StatusDate.Time); err != nil {
			return err
		}
	}
	return nil
}

// applyBackfillBookStatusCompletion records the completion one stored backfill
// Finished report produces: noon UTC on its status date, with Finish's effects.
// It records nothing when the digest is not linked to a Book in Reading, the
// Book has no Book language, or the Book already has a completion on or after
// the status date (compared by UTC calendar day).
func applyBackfillBookStatusCompletion(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID, digest, reportID string, statusDate time.Time) error {
	book, err := q.GetBookInReadingForDocument(ctx, sqlcgen.GetBookInReadingForDocumentParams{Owner: ownerID, Document: digest})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if book.Language == "" {
		return nil
	}
	hasLaterCompletion, err := q.BookHasCompletionOnOrAfterDate(ctx, sqlcgen.BookHasCompletionOnOrAfterDateParams{
		Owner: ownerID, Book: book.BookID, StatusDate: pgtype.Date{Time: statusDate, Valid: true},
	})
	if err != nil {
		return err
	}
	if hasLaterCompletion {
		return nil
	}
	return applyDeviceCompletion(ctx, q, ownerID, book.BookID, book.Language, deviceID, digest, reportID, domain.BookStatusBackfillCompletionTime(statusDate))
}

// applyDeviceCompletion records a Reading completion a stored report produced
// and applies Finish's effects: the disposition becomes Inbox and the Book's
// Current reading role ends. A report a completion already names inserts
// nothing.
func applyDeviceCompletion(ctx context.Context, q *sqlcgen.Queries, ownerID, bookID, language, deviceID, digest, reportID string, completedAt time.Time) error {
	inserted, err := q.InsertDeviceReadingCompletion(ctx, sqlcgen.InsertDeviceReadingCompletionParams{
		Owner: ownerID, Language: language, Book: bookID, CompletedAt: completedAt,
		Device: deviceID, Document: digest, StatusReport: reportID,
	})
	if err != nil {
		return err
	}
	if inserted == 0 {
		return nil
	}
	if err := upsertBookDisposition(ctx, q, ownerID, bookID, domain.BookDispositionInbox); err != nil {
		return err
	}
	current, err := q.GetCurrentReadingBookID(ctx, sqlcgen.GetCurrentReadingBookIDParams{Owner: ownerID, Language: language})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if current != bookID {
		return nil
	}
	return q.DeleteCurrentReading(ctx, sqlcgen.DeleteCurrentReadingParams{Owner: ownerID, Language: language})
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
	return applyDeviceCompletion(ctx, q, ownerID, book.BookID, book.Language, deviceID, report.Digest, reportID, domain.BookStatusCompletionTime(statusDate, report.ObservedAt))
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
