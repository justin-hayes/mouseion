package persistence

import (
	"context"
	"errors"
	"time"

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
func (s *PostgresStore) RecordBookStatuses(ctx context.Context, ownerID, deviceID string, batch domain.BookStatusBatch, at time.Time) (receipt domain.BookStatusReceipt, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.BookStatusReceipt{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if err := s.registerAndAnchorPluginDocuments(ctx, tx, ownerID, deviceID, batch.PluginDocuments()); err != nil {
		return domain.BookStatusReceipt{}, err
	}
	q := sqlcgen.New(tx)
	for _, report := range batch.Statuses {
		statusDate, err := time.Parse(time.DateOnly, report.StatusDate)
		if err != nil {
			return domain.BookStatusReceipt{}, err
		}
		inserted, err := q.InsertBookStatusReport(ctx, sqlcgen.InsertBookStatusReportParams{
			Owner: ownerID, Device: deviceID, Document: report.Digest, Status: string(report.Status),
			StatusDate: pgtype.Date{Time: statusDate, Valid: true},
			ObservedAt: report.ObservedAt, Backfill: report.Backfill, ReceivedAt: at,
		})
		if err != nil {
			return domain.BookStatusReceipt{}, err
		}
		if inserted == 0 {
			receipt.Duplicates++
		} else {
			receipt.Accepted++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.BookStatusReceipt{}, err
	}
	return receipt, nil
}
