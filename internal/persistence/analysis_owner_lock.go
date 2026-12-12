package persistence

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// LockOwnerAnalysisTx takes the owner-scoped analysis lock on the caller's
// transaction, so every analysis workflow of one learner that decides from the
// same current state serializes: submission, source structure adoption,
// analysis update and publication (ADR 0010, ADR 0103). The lock releases when
// the transaction ends.
func (s *PostgresStore) LockOwnerAnalysisTx(ctx context.Context, tx pgx.Tx, owner string) error {
	if err := sqlcgen.New(tx).LockOwnerAnalysis(ctx, owner); err != nil {
		return fmt.Errorf("lock owner analysis: %w", err)
	}
	return nil
}
