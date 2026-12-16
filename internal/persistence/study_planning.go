package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyPlanningEnqueuer queues a Study job for one learner and language in the
// caller's transaction: planning (study.EnqueueCoalescedPlanningTx) or the
// check of withdrawn words (study.EnqueueWithdrawnReviewTx).
type StudyPlanningEnqueuer func(ctx context.Context, tx pgx.Tx, owner, language string) error

// pushMovesPosition reports whether push differs from the owner's last stored
// push for its digest. A digest with no stored push moves the position from
// nothing.
func pushMovesPosition(ctx context.Context, q *sqlcgen.Queries, owner string, push domain.KosyncPush) (bool, error) {
	previous, err := q.GetKosyncDocument(ctx, sqlcgen.GetKosyncDocumentParams{Owner: owner, Document: push.Document})
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the last push of a document: %w", err)
	}
	return previous.Progress != push.Progress || previous.Percentage != push.Percentage, nil
}

// queueStartedBookStudyPlanningTx queues, in the caller's transaction, planning
// for the language of the Book when that Book is Started. A Book outside
// Reading and a Book in another bucket queue nothing.
func queueStartedBookStudyPlanningTx(ctx context.Context, tx pgx.Tx, owner, bookID string, enqueue StudyPlanningEnqueuer) error {
	if enqueue == nil {
		return nil
	}
	projection, err := loadReadingProjection(ctx, sqlcgen.New(tx), owner)
	if err != nil {
		return err
	}
	for _, book := range projection.Books {
		if book.BookID != bookID {
			continue
		}
		if book.Bucket == domain.ReadingBucketStarted && book.Language != "" {
			return enqueue(ctx, tx, owner, book.Language)
		}
		return nil
	}
	return nil
}

// queueBookStudyPlanningTx queues, in the caller's transaction, planning for the
// chosen language of the Book, whatever its reading bucket (ADR 0156 §6,
// unchanged by ADR 0194 §6). Resolving Lookups still queues planning, though
// the plan no longer depends on them (ADR 0194 §1). A Book whose language is
// empty queues nothing.
func queueBookStudyPlanningTx(ctx context.Context, tx pgx.Tx, owner, bookID string, enqueue StudyPlanningEnqueuer) error {
	if enqueue == nil {
		return nil
	}
	metadata, err := sqlcgen.New(tx).GetBookMetadata(ctx, sqlcgen.GetBookMetadataParams{OwnerID: owner, ID: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the language of a reported document's Book: %w", err)
	}
	if metadata.LanguageTag == "" {
		return nil
	}
	return enqueue(ctx, tx, owner, metadata.LanguageTag)
}
