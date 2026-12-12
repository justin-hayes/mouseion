package persistence

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// classicalPreparationLockSalt namespaces the per-owner/Book advisory lock a
// Classical preparation submission takes. It is retained from the retired
// inline statement so a submission that started before the move still excludes
// one that starts after it.
const classicalPreparationLockSalt = 471

// classicalGenerationLockSalt namespaces the per-owner/Book advisory lock a
// Classical generation submission takes. It is retained from the retired inline
// statement for the same reason.
const classicalGenerationLockSalt = 472

// LockClassicalPreparationTx serializes one learner's Classical preparation
// submission for a Book on the caller's transaction, so two To Read requests
// cannot both pass the ensure-once check and enqueue (ADR 0010). The key text
// and salt are unchanged from the retired inline statement.
func (s *PostgresStore) LockClassicalPreparationTx(ctx context.Context, tx pgx.Tx, owner, book string) error {
	if err := sqlcgen.New(tx).LockClassicalPreparation(ctx, sqlcgen.LockClassicalPreparationParams{
		LockKey: owner + ":" + book, Salt: classicalPreparationLockSalt,
	}); err != nil {
		return fmt.Errorf("lock classical preparation submission: %w", err)
	}
	return nil
}

// LockClassicalGenerationTx serializes one learner's Classical generation
// submission for a Book on the caller's transaction, so two submissions cannot
// both pass the ensure-once check and enqueue. The key text and salt are
// unchanged from the retired inline statement.
func (s *PostgresStore) LockClassicalGenerationTx(ctx context.Context, tx pgx.Tx, owner, book string) error {
	if err := sqlcgen.New(tx).LockClassicalGeneration(ctx, sqlcgen.LockClassicalGenerationParams{
		LockKey: owner + ":" + book, Salt: classicalGenerationLockSalt,
	}); err != nil {
		return fmt.Errorf("lock classical generation submission: %w", err)
	}
	return nil
}

// ClassicalGenerationBookHasReadingUnitTx reports whether the Book has a
// Reading unit, and so a cut a device file can be generated from. Publication
// queues generation only for one that does, in the same transaction.
func (s *PostgresStore) ClassicalGenerationBookHasReadingUnitTx(ctx context.Context, tx pgx.Tx, owner, book string) (bool, error) {
	hasUnit, err := sqlcgen.New(tx).ClassicalGenerationBookHasReadingUnit(ctx, sqlcgen.ClassicalGenerationBookHasReadingUnitParams{
		OwnerID: owner, BookID: book,
	})
	if err != nil {
		return false, fmt.Errorf("check Book has a Reading unit for classical generation: %w", err)
	}
	return hasUnit, nil
}
