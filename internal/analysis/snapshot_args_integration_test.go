//go:build integration

package analysis

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// snapshotArgsTx loads the River arguments of an existing run for a worker the
// test drives directly, through the service's own store mapping so a submission
// and a hand-run worker always agree.
func snapshotArgsTx(ctx context.Context, pool *pgxpool.Pool, owner, runID string) (JobArgs, error) {
	service := NewService(pool, nil)
	tx, err := service.store.Begin(ctx)
	if err != nil {
		return JobArgs{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }() //nolint:errcheck // a read-only probe transaction ends with the helper
	return service.snapshotArgsTx(ctx, tx, owner, runID)
}
