package persistence

import (
	"context"
	"errors"
	"slices"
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
// A backfill Finished report follows the same effects but is dated noon UTC on
// its status date, and records only when the Book has no completion on or after
// that date; the reports are applied after the batch is stored, oldest status
// date first. A backfill report of another status, an unlinked digest and a Book
// outside Reading record nothing here; an unlinked digest's backfill reports are
// applied when it links, and any stored without a completion are applied by
// ApplyBackfillBookStatuses at startup.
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
	receipt, backfillDigests, err := storeBookStatusBatch(ctx, q, ownerID, deviceID, batch, at)
	if err != nil {
		return domain.BookStatusReceipt{}, err
	}
	// Apply the batch's backfill reports once they are all stored, so several
	// reports for one digest are applied oldest status date first rather than in
	// the order the plugin listed them.
	for _, digest := range backfillDigests {
		if err := applyStoredBackfillBookStatuses(ctx, q, ownerID, digest); err != nil {
			return domain.BookStatusReceipt{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.BookStatusReceipt{}, err
	}
	return receipt, nil
}

// storeBookStatusBatch stores the batch's reports and returns its receipt with
// the digests of the backfill Finished reports to apply once the batch is
// stored.
func storeBookStatusBatch(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID string, batch domain.BookStatusBatch, at time.Time) (domain.BookStatusReceipt, []string, error) {
	var receipt domain.BookStatusReceipt
	var backfillDigests []string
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
		if report.Backfill && report.Status == domain.BookStatusComplete && !slices.Contains(backfillDigests, report.Digest) {
			backfillDigests = append(backfillDigests, report.Digest)
		}
	}
	return receipt, backfillDigests, nil
}

// recordBookStatus stores one report and, when it is a new live Finished
// report, applies it to the Book its digest is linked to. A backfill report is
// only stored: the transaction applies the digest's backfill reports once the
// batch is stored. It reports whether the report was stored or was a duplicate.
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
	if report.Backfill || report.Status != domain.BookStatusComplete {
		return true, nil
	}
	return true, recordDeviceCompletion(ctx, q, ownerID, deviceID, report, statusDate)
}

// applyStoredBackfillBookStatuses applies each of the owner's digest's stored
// backfill Finished reports that no Device completion names yet, oldest status
// date first. The reports are read again on every call, so a report left
// unapplied (an unlinked digest, a Book outside Reading, a completion on or
// after its date) is retried when those conditions change, and one a completion
// names is never applied twice.
func applyStoredBackfillBookStatuses(ctx context.Context, q *sqlcgen.Queries, ownerID, digest string) error {
	reports, err := q.ListUnappliedBackfillBookStatusReportsForDigest(ctx, sqlcgen.ListUnappliedBackfillBookStatusReportsForDigestParams{
		Owner: ownerID, Document: digest,
	})
	if err != nil {
		return err
	}
	for _, report := range reports {
		if _, err := applyBackfillBookStatusCompletion(ctx, q, ownerID, report.Device, report.Document, report.ID, report.StatusDate.Time); err != nil {
			return err
		}
	}
	return nil
}

// applyBackfillBookStatusCompletion records the completion one stored backfill
// Finished report produces: noon UTC on its status date, with Finish's effects.
// It records nothing when the digest is not linked to a Book in Reading, the
// Book has no Book language, or the Book already has a completion on or after
// the status date (compared by UTC calendar day). It reports whether it inserted
// a completion.
func applyBackfillBookStatusCompletion(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID, digest, reportID string, statusDate time.Time) (bool, error) {
	book, err := q.GetBookInReadingForDocument(ctx, sqlcgen.GetBookInReadingForDocumentParams{Owner: ownerID, Document: digest})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if book.Language == "" {
		return false, nil
	}
	hasLaterCompletion, err := q.BookHasCompletionOnOrAfterDate(ctx, sqlcgen.BookHasCompletionOnOrAfterDateParams{
		Owner: ownerID, Book: book.BookID, StatusDate: pgtype.Date{Time: statusDate, Valid: true},
	})
	if err != nil {
		return false, err
	}
	if hasLaterCompletion {
		return false, nil
	}
	return applyDeviceCompletion(ctx, q, ownerID, book.BookID, book.Language, deviceID, digest, reportID, domain.BookStatusBackfillCompletionTime(statusDate))
}

// ApplyBackfillBookStatuses applies the backfill Finished reports stored before
// the backfill rule existed: every such report that no Device completion names,
// oldest status date first, under the rule a new backfill report follows. It
// runs at startup and is idempotent: a completion names the report that
// produced it, so a second run finds nothing and records nothing. A report left
// unapplied is retried on a later run. It returns how many completions it
// recorded.
func (s *PostgresStore) ApplyBackfillBookStatuses(ctx context.Context) (applied int, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	reports, err := q.ListUnappliedBackfillBookStatusReports(ctx)
	if err != nil {
		return 0, err
	}
	lastOwner := ""
	for _, report := range reports {
		if report.Owner != lastOwner {
			// The reports are ordered by owner, so each learner's state is
			// locked once, as the recording path locks it.
			if err := lockLemmaReviewLearnerState(ctx, tx, report.Owner); err != nil {
				return 0, err
			}
			lastOwner = report.Owner
		}
		inserted, err := applyBackfillBookStatusCompletion(ctx, q, report.Owner, report.Device, report.Document, report.ID, report.StatusDate.Time)
		if err != nil {
			return 0, err
		}
		if inserted {
			applied++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return applied, nil
}

// applyDeviceCompletion records a Reading completion a stored report produced
// and applies Finish's effects: the disposition becomes Inbox and the Book's
// Current reading role ends. It reports whether it inserted the completion; a
// report a completion already names inserts nothing.
func applyDeviceCompletion(ctx context.Context, q *sqlcgen.Queries, ownerID, bookID, language, deviceID, digest, reportID string, completedAt time.Time) (bool, error) {
	inserted, err := q.InsertDeviceReadingCompletion(ctx, sqlcgen.InsertDeviceReadingCompletionParams{
		Owner: ownerID, Language: language, Book: bookID, CompletedAt: completedAt,
		Device: deviceID, Document: digest, StatusReport: reportID,
	})
	if err != nil {
		return false, err
	}
	if inserted == 0 {
		return false, nil
	}
	if err := upsertBookDisposition(ctx, q, ownerID, bookID, domain.BookDispositionInbox); err != nil {
		return false, err
	}
	current, err := q.GetCurrentReadingBookID(ctx, sqlcgen.GetCurrentReadingBookIDParams{Owner: ownerID, Language: language})
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if current != bookID {
		return true, nil
	}
	return true, q.DeleteCurrentReading(ctx, sqlcgen.DeleteCurrentReadingParams{Owner: ownerID, Language: language})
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
	_, err = applyDeviceCompletion(ctx, q, ownerID, book.BookID, book.Language, deviceID, report.Digest, reportID, domain.BookStatusCompletionTime(statusDate, report.ObservedAt))
	return err
}
