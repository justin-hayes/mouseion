package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyPlanningEnqueuer queues Study planning for one language in the caller's
// transaction. study.EnqueueCoalescedPlanningTx is the production one.
type StudyPlanningEnqueuer func(ctx context.Context, tx pgx.Tx, owner, language string) error

// SetStudyPlanningEnqueuer makes a Device report that moves a Started Book's
// reading position or records Lookups for a Book queue Study planning in the
// same transaction, so a crash never leaves the signal stored with no plan.
func (s *PostgresStore) SetStudyPlanningEnqueuer(enqueue StudyPlanningEnqueuer) {
	s.enqueueStudyPlanning = enqueue
}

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

// queuePushedBookStudyPlanning queues, in the caller's transaction, planning for
// the language of the Book a moved push reached when that Book is Started. An
// unlinked digest, a Book outside Reading and a Book in another bucket queue
// nothing.
func (s *PostgresStore) queuePushedBookStudyPlanning(ctx context.Context, tx pgx.Tx, owner, digest string) error {
	if s.enqueueStudyPlanning == nil {
		return nil
	}
	bookID, err := sqlcgen.New(tx).GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: digest})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find the Book of a pushed document: %w", err)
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
			return s.enqueueStudyPlanning(ctx, tx, owner, book.Language)
		}
		return nil
	}
	return nil
}

// queueLookupStudyPlanning queues, in the caller's transaction, planning once
// for each distinct study language among the Books the batch's digests are
// linked to. An unlinked digest and a Book with no chosen language queue
// nothing.
func (s *PostgresStore) queueLookupStudyPlanning(ctx context.Context, tx pgx.Tx, owner string, digests []string) error {
	if s.enqueueStudyPlanning == nil {
		return nil
	}
	q := sqlcgen.New(tx)
	seenDigest := make(map[string]bool, len(digests))
	queued := map[string]bool{}
	for _, digest := range digests {
		if seenDigest[digest] {
			continue
		}
		seenDigest[digest] = true
		language, linked, err := lookupBookLanguage(ctx, q, owner, digest)
		if err != nil {
			return err
		}
		if !linked || queued[language] {
			continue
		}
		queued[language] = true
		if err := s.enqueueStudyPlanning(ctx, tx, owner, language); err != nil {
			return err
		}
	}
	return nil
}

// lookupBookLanguage is the chosen study language of the Book a digest is
// linked to. It reports false when the digest is unlinked or the Book has no
// chosen language.
func lookupBookLanguage(ctx context.Context, q *sqlcgen.Queries, owner, digest string) (string, bool, error) {
	bookID, err := q.GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: digest})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("find the Book of a looked-up document: %w", err)
	}
	metadata, err := q.GetBookMetadata(ctx, sqlcgen.GetBookMetadataParams{OwnerID: owner, ID: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read the language of a looked-up document's Book: %w", err)
	}
	if metadata.LanguageState != domain.LanguageChosen || metadata.LanguageTag == "" {
		return "", false, nil
	}
	return metadata.LanguageTag, true, nil
}
