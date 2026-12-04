package persistence

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// ListUnlinkedDocuments lists the owner's undismissed pushed Documents that no
// Document link joins to a Book, that at most one of the owner's Books carries
// and that statistics do not report under several titles, newest push first.
func (s *PostgresStore) ListUnlinkedDocuments(ctx context.Context, owner string) ([]domain.UnlinkedDocument, error) {
	documents, ambiguous, err := unlinkedDocumentsAndTitles(ctx, s.queries(), owner)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(documents, func(document domain.UnlinkedDocument) bool {
		_, titleAmbiguous := ambiguous[document.Digest]
		return titleAmbiguous
	}), nil
}

// unlinkedDocumentsAndTitles reads the Unlinked document rows, including those
// statistics report under several titles, with the map titleAmbiguousDigests
// builds so the caller can split them.
func unlinkedDocumentsAndTitles(ctx context.Context, q *sqlcgen.Queries, owner string) ([]domain.UnlinkedDocument, map[string][]string, error) {
	rows, err := q.ListUnlinkedDocuments(ctx, owner)
	if err != nil {
		return nil, nil, err
	}
	documents := make([]domain.UnlinkedDocument, len(rows))
	for i, row := range rows {
		documents[i] = domain.UnlinkedDocument{
			Digest: row.DocumentDigest, Title: row.Title, Authors: row.Authors, Filename: row.Filename,
			Percentage: row.Percentage, Device: row.Device, DeviceName: row.DeviceName,
			LastPushedAt: row.PushedAt.Time, HasPosition: row.HasPosition, CarryingBooks: row.CarryingBooks,
		}
	}
	titles, err := titleAmbiguousDigests(ctx, q, owner)
	if err != nil {
		return nil, nil, err
	}
	return documents, titles, nil
}

// LinkUnlinkedDocument links the owner's pushed Document to a Book in their
// Reading as a confirmed link and records the stored push as the Book's report.
// A digest nothing was pushed for, a dismissed one, a Book outside the owner's
// Reading and another owner's Book are ErrNotFound; a digest that is already
// linked is domain.ErrDocumentAlreadyLinked and keeps its link.
func (s *PostgresStore) LinkUnlinkedDocument(ctx context.Context, owner, digest, bookID string) (err error) {
	if !validUUID(bookID) {
		return ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// Linking applies the digest's stored Book statuses to learner state, so
	// take the same first learner-state lock before the Document row.
	if err := lockLemmaReviewLearnerState(ctx, tx, owner); err != nil {
		return err
	}
	// The Document row lock serializes this link with a push and with another
	// link of the same digest, so the checks below describe one state.
	if err := lockDocumentAndBook(ctx, q, owner, digest, bookID, true); err != nil {
		return err
	}
	inReading, err := q.BookInOwnersReading(ctx, sqlcgen.BookInOwnersReadingParams{Owner: owner, Book: bookID})
	if err != nil {
		return err
	}
	if !inReading {
		return ErrNotFound
	}
	if _, err := q.GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: digest}); err == nil {
		return domain.ErrDocumentAlreadyLinked
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	// A digest several Books carry, or statistics report under several titles,
	// is ambiguous and is resolved, not linked.
	carrying, err := q.CountDigestCarryingBooks(ctx, sqlcgen.CountDigestCarryingBooksParams{Owner: owner, Document: digest, Book: bookID})
	if err != nil {
		return err
	}
	if carrying.CarryingBooks >= 2 {
		return ErrNotFound
	}
	if titleAmbiguous, err := digestTitleAmbiguous(ctx, q, owner, digest); err != nil {
		return err
	} else if titleAmbiguous {
		return ErrNotFound
	}
	if err := linkDocument(ctx, q, owner, digest, bookID, domain.LinkConfirmed); err != nil {
		return err
	}
	if err := s.queueDigestWork(ctx, tx, owner, digest, true); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DismissUnlinkedDocument hides the owner's Unlinked document for good: later
// pushes still update the stored progress but never link it or report a
// position. A digest nothing was pushed for, another owner's, a linked one and
// one already dismissed are ErrNotFound.
func (s *PostgresStore) DismissUnlinkedDocument(ctx context.Context, owner, digest string, at time.Time) (err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// The Document row lock waits for a push or link in flight, so the link
	// check and the update describe one state.
	if err := lockDocumentAndBook(ctx, q, owner, digest, "", true); err != nil {
		return err
	}
	affected, err := q.DismissKosyncDocument(ctx, sqlcgen.DismissKosyncDocumentParams{
		At: pgtype.Timestamptz{Time: at, Valid: true}, Owner: owner, Document: digest,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}
