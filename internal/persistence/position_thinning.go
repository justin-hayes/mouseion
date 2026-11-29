package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// addThinnedPushReport records the owner's stored push for the digest as a
// report of the Book at the push's server time, replacing the Book's latest report when the same Device
// reported it less than five minutes earlier (domain.PushReplacesLatestReport).
// A replacement deletes the old report before inserting the new one. The latest
// report is locked, so concurrent pushes cannot replace the same one. Callers
// run it in the push's transaction.
func addThinnedPushReport(ctx context.Context, q *sqlcgen.Queries, owner, digest, bookID, deviceID string, at time.Time) error {
	if err := thinLatestReport(ctx, q, owner, bookID, deviceID, at); err != nil {
		return err
	}
	return addPushReport(ctx, q, owner, digest, bookID)
}

// thinLatestReport deletes the Book's latest report when a push from the
// Device at the server time replaces it, and does nothing otherwise.
func thinLatestReport(ctx context.Context, q *sqlcgen.Queries, owner, bookID, deviceID string, at time.Time) error {
	latest, err := q.LockLatestPositionReport(ctx, sqlcgen.LockLatestPositionReportParams{Owner: owner, Book: bookID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && domain.PushReplacesLatestReport(domain.LatestPositionReport{
		Source: domain.PositionSource(latest.Source), DeviceID: latest.DeviceID, RecordedAt: latest.RecordedAt,
	}, deviceID, at) {
		if _, err := q.DeletePositionReport(ctx, sqlcgen.DeletePositionReportParams{ID: latest.ID, Owner: owner, Book: bookID}); err != nil {
			return err
		}
	}
	return nil
}
