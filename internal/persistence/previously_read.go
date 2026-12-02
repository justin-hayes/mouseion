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

// MarkBookPreviouslyRead records a To Read Book as read outside Mouseion in
// one transaction. It refuses the Current reading and any Book that is not To
// Read, because marking a started or finished Book would rewrite a reading the
// learner already recorded.
func (s *PostgresStore) MarkBookPreviouslyRead(ctx context.Context, owner, bookID string) (err error) {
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
	recorded, err := insertPreviouslyReadTx(ctx, q, owner, bookID)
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
// rewritten.
func previouslyReadDecisionTx(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) error {
	projection, err := loadReadingProjection(ctx, q, owner)
	if err != nil {
		return err
	}
	if readingCurrentBookIDs(projection)[bookID] {
		return domain.ErrBookIsCurrentReading
	}
	if readingBucket(projection, bookID) != domain.ReadingBucketToRead {
		return domain.ErrPreviouslyReadIneligible
	}
	return nil
}

// restoreReadBookMembershipTx locks an existing Book, refuses the Current
// reading and reactivates membership. It reports whether membership changed.
func restoreReadBookMembershipTx(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) (bool, error) {
	if err := lockBookForUpdate(ctx, q, owner, bookID); err != nil {
		return false, err
	}
	projection, err := loadReadingProjection(ctx, q, owner)
	if err != nil {
		return false, err
	}
	if readingCurrentBookIDs(projection)[bookID] {
		return false, domain.ErrBookIsCurrentReading
	}
	changed, err := membershipChanged(ctx, q, owner, bookID)
	if err != nil {
		return false, err
	}
	if err := q.ActivateBookMembership(ctx, sqlcgen.ActivateBookMembershipParams{OwnerID: owner, BookID: bookID}); err != nil {
		return false, err
	}
	return changed, nil
}

// membershipChanged reports whether reactivation would change an existing Book.
func membershipChanged(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) (bool, error) {
	membership, err := q.GetBookMembershipForUpdate(ctx, sqlcgen.GetBookMembershipForUpdateParams{Owner: owner, Book: bookID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return true, nil
	case err != nil:
		return false, err
	}
	return membership != "active", nil
}

// insertPreviouslyReadTx records one Previously read assertion for an active,
// chosen-language Book without history. A Book that already has history, or is
// the Current reading, keeps it: the assertion is idempotent.
func insertPreviouslyReadTx(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) (bool, error) {
	_, err := q.InsertPreviouslyReadImport(ctx, sqlcgen.InsertPreviouslyReadImportParams{
		Owner: owner, Book: bookID, CompletedAt: time.Now().UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
