package persistence

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// LockStudyPlannerTriggerTx serializes the triggers of one Study job kind for a
// learner and language with a transaction-scoped advisory lock on the caller's
// transaction, so a waiting job absorbs a trigger atomically with the signal it
// must read (ADR 0010). A running job never does, since it may already have read
// what the trigger changed.
func (s *PostgresStore) LockStudyPlannerTriggerTx(ctx context.Context, tx pgx.Tx, kind, lockKey string) error {
	if err := sqlcgen.New(tx).LockStudyPlannerTrigger(ctx, lockKey); err != nil {
		return fmt.Errorf("serialize %s trigger: %w", kind, err)
	}
	return nil
}

// WaitingStudyJobTx reports whether a Study job of the kind that has not
// started is already waiting for the learner and language, so it may absorb the
// trigger. River owns river_job's schema, so the migration files sqlc reads do
// not contain the table and this statement is hand-written; ADR 0185 §1 exempts
// statements on River-owned tables, and sqlc cannot check it.
func (s *PostgresStore) WaitingStudyJobTx(ctx context.Context, tx pgx.Tx, kind string, waitingStates []string, owner, language string) (bool, error) {
	var waiting bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM river_job
		 WHERE kind = $1 AND state::text = ANY($2::text[])
		   AND args->>'owner_id' = $3 AND args->>'language' = $4)`,
		kind, waitingStates, owner, language).Scan(&waiting); err != nil {
		return false, fmt.Errorf("check for a waiting %s job: %w", kind, err)
	}
	return waiting, nil
}
