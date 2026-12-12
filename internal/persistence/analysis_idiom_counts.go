package persistence

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// IdiomCountRebuildTarget names one Book whose Idiom candidate counts are not
// ready for its current analysis at the builder and idiom index versions.
type IdiomCountRebuildTarget struct {
	OwnerID       string
	BookID        string
	AnalysisRunID string
}

// IdiomCountIdentityIsCurrentTx reports whether a Book's stored Idiom count
// readiness still names its current analysis. A rebuild publishes in the
// transaction that built the counts and rolls back when this is false, so a
// new analysis is never overwritten by a rebuild that raced it.
func (s *PostgresStore) IdiomCountIdentityIsCurrentTx(ctx context.Context, tx pgx.Tx, owner, book string) (bool, error) {
	current, err := sqlcgen.New(tx).IdiomCountIdentityIsCurrent(ctx, sqlcgen.IdiomCountIdentityIsCurrentParams{
		OwnerID: owner, BookID: book,
	})
	if err != nil {
		return false, fmt.Errorf("verify Idiom count identity: %w", err)
	}
	return current, nil
}

// ListIdiomCountRebuildTargetsTx lists the Books whose Idiom candidate counts
// are not ready for their current analysis at the builder and idiom index
// versions, so reconciliation queues one rebuild for each. A Book whose
// readiness names another analysis or versions is not ready.
func (s *PostgresStore) ListIdiomCountRebuildTargetsTx(ctx context.Context, tx pgx.Tx, builderVersion int, indexVersion string) ([]IdiomCountRebuildTarget, error) {
	rows, err := sqlcgen.New(tx).ListIdiomCountRebuildTargets(ctx, sqlcgen.ListIdiomCountRebuildTargetsParams{
		BuilderVersion: builderVersion, IndexVersion: indexVersion,
	})
	if err != nil {
		return nil, fmt.Errorf("find Books missing ready Idiom counts: %w", err)
	}
	targets := make([]IdiomCountRebuildTarget, len(rows))
	for i, row := range rows {
		targets[i] = IdiomCountRebuildTarget{OwnerID: row.OwnerID, BookID: row.BookID, AnalysisRunID: row.AnalysisRunID}
	}
	return targets, nil
}
