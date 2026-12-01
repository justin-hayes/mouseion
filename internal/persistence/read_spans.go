package persistence

import (
	"context"
	"errors"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// DevicesWithoutReadSpans lists the owner's Devices that sent Page visits in
// the window but no Read span in it, so the Devices page can ask the learner to
// update the plugin on them (ADR 0152). The window counts a Page visit and a
// Read span by when the server received it.
func (s *PostgresStore) DevicesWithoutReadSpans(ctx context.Context, ownerID string, since time.Time) ([]string, error) {
	return s.queries().DevicesWithPageVisitsWithoutReadSpans(ctx, sqlcgen.DevicesWithPageVisitsWithoutReadSpansParams{Owner: ownerID, Since: since})
}

// RecordReadSpans stores the batch's Read spans under the owner's Document
// digests on behalf of the Device, in one transaction. A span with the same
// digest, start time and start xpointer as one already stored is a duplicate
// and stores nothing. A span of a digest the owner dismissed is dropped and
// counted as accepted, as for Lookups. The batch's documents are registered
// first, as for Lookups, so a document seen only through the plugin is listed as
// Unlinked. Read spans need no Document link: they follow the digest, so
// unlinking moves no data, and they are kept indefinitely.
func (s *PostgresStore) RecordReadSpans(ctx context.Context, ownerID, deviceID string, batch domain.ReadSpanBatch, at time.Time) (receipt domain.ReadSpanReceipt, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.ReadSpanReceipt{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if err := s.registerAndAnchorPluginDocuments(ctx, tx, ownerID, deviceID, batch.PluginDocuments()); err != nil {
		return domain.ReadSpanReceipt{}, err
	}
	q := sqlcgen.New(tx)
	dismissed := map[string]bool{}
	digests := make([]string, 0, len(batch.Spans))
	for _, span := range batch.Spans {
		drop, err := digestDismissed(ctx, q, dismissed, ownerID, span.Digest)
		if err != nil {
			return domain.ReadSpanReceipt{}, err
		}
		if drop {
			receipt.Accepted++
			continue
		}
		inserted, err := q.InsertReadSpan(ctx, sqlcgen.InsertReadSpanParams{
			Owner: ownerID, Document: span.Digest, Device: deviceID,
			StartXpointer: span.StartXPointer, EndXpointer: span.EndXPointer,
			StartedAt: span.Start, DurationSeconds: span.Duration, ReceivedAt: at,
		})
		if err != nil {
			return domain.ReadSpanReceipt{}, err
		}
		digests = append(digests, span.Digest)
		if inserted == 0 {
			receipt.Duplicates++
		} else {
			receipt.Accepted++
		}
	}
	// The Books the batch's digests are linked to place their new spans in
	// their own durable job, queued in this transaction so a crash never leaves
	// a span stored with no job.
	if err := s.queueDigestReadSpanPlacements(ctx, tx, ownerID, digests...); err != nil {
		return domain.ReadSpanReceipt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ReadSpanReceipt{}, err
	}
	return receipt, nil
}
