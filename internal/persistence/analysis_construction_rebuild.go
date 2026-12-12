package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// ConstructionRebuildTarget names one completed native_agdt analysis run whose
// Construction occurrences are missing or older than the shipped detector
// version.
type ConstructionRebuildTarget struct {
	OwnerID string
	RunID   string
}

// ConstructionRebuildVersionTx locks a run row and reports whether it is a
// completed native_agdt run to rebuild, with its stored Construction marker
// version or zero when it has no marker yet. A run that is gone, unfinished,
// or stores no AGDT syntax is not eligible. The row lock serializes concurrent
// rebuilds of one run.
func (s *PostgresStore) ConstructionRebuildVersionTx(ctx context.Context, tx pgx.Tx, owner, run string) (version int, eligible bool, err error) {
	version, err = sqlcgen.New(tx).ConstructionRebuildTarget(ctx, sqlcgen.ConstructionRebuildTargetParams{
		OwnerID: owner, RunID: run,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("load run for Construction rebuild: %w", err)
	}
	return version, true, nil
}

// ListConstructionRebuildTargetsTx lists the completed native_agdt runs, of
// any owner and whether current, pinned or superseded, whose Construction
// marker is missing or older than the shipped detector version, so startup
// reconciliation queues one rebuild for each.
func (s *PostgresStore) ListConstructionRebuildTargetsTx(ctx context.Context, tx pgx.Tx, detectorVersion int) ([]ConstructionRebuildTarget, error) {
	rows, err := sqlcgen.New(tx).ListConstructionRebuildTargets(ctx, detectorVersion)
	if err != nil {
		return nil, fmt.Errorf("find runs missing current Construction occurrences: %w", err)
	}
	targets := make([]ConstructionRebuildTarget, len(rows))
	for i, row := range rows {
		targets[i] = ConstructionRebuildTarget{OwnerID: row.OwnerID, RunID: row.RunID}
	}
	return targets, nil
}
