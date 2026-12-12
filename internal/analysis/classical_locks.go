package analysis

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// classicalSubmissionLockStore is the persistence the Classical preparation and
// generation submissions take their advisory locks through. Each lock must run
// on the submission's transaction, so the check it guards and the job insert
// commit or roll back together (ADR 0010).
type classicalSubmissionLockStore interface {
	LockClassicalPreparationTx(ctx context.Context, tx pgx.Tx, owner, book string) error
	LockClassicalGenerationTx(ctx context.Context, tx pgx.Tx, owner, book string) error
}
