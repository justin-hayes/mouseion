package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// MarkBookPreviouslyRead records a To Read Book as read outside Mouseion at
// the caller's completion time in one transaction. It refuses any Book that is
// not To Read, because marking a started or finished Book would rewrite a
// reading the learner already recorded.
func (s *PostgresStore) MarkBookPreviouslyRead(ctx context.Context, owner, bookID string, at time.Time) (err error) {
	if owner == "" || bookID == "" {
		return errors.New("persistence: previously read identity is incomplete")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	if err := lockBookForUpdate(ctx, q, owner, bookID); err != nil {
		return err
	}
	if err := previouslyReadDecisionTx(ctx, q, owner, bookID); err != nil {
		return err
	}
	recorded, err := insertPreviouslyReadTx(ctx, q, owner, bookID, at)
	if err != nil {
		return err
	}
	if !recorded {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

// previouslyReadDecisionTx refuses a Book that is not To Read. Only a To Read
// Book qualifies; a Started, On hold or Read Book would have its reading
// rewritten. A To Read Book is never the Current reading, which is a Started
// Book.
func previouslyReadDecisionTx(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) error {
	projection, err := loadReadingProjection(ctx, q, owner)
	if err != nil {
		return err
	}
	if readingBucket(projection, bookID) != domain.ReadingBucketToRead {
		return domain.ErrPreviouslyReadIneligible
	}
	return nil
}

// insertPreviouslyReadTx records one Previously read assertion for an active,
// chosen-language Book without history at the caller's completion time. A Book
// that already has history keeps it: the assertion is idempotent.
func insertPreviouslyReadTx(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, at time.Time) (bool, error) {
	_, err := q.InsertPreviouslyReadImport(ctx, sqlcgen.InsertPreviouslyReadImportParams{
		Owner: owner, Book: bookID, CompletedAt: at.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
