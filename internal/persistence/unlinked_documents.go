package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// ListUnlinkedDocuments lists the owner's undismissed pushed Documents that no
// Document link joins to a Book and that at most one of the owner's Books
// carries, newest push first.
func (s *PostgresStore) ListUnlinkedDocuments(ctx context.Context, owner string) ([]domain.UnlinkedDocument, error) {
	rows, err := s.queries().ListUnlinkedDocuments(ctx, owner)
	if err != nil {
		return nil, err
	}
	documents := make([]domain.UnlinkedDocument, len(rows))
	for i, row := range rows {
		documents[i] = domain.UnlinkedDocument{
			Digest: row.DocumentDigest, Title: row.Title, Authors: row.Authors, Filename: row.Filename,
			Percentage: row.Percentage, Device: row.Device, DeviceName: row.DeviceName,
			LastPushedAt: row.PushedAt, CarryingBooks: row.CarryingBooks,
		}
	}
	return documents, nil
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
	// The Document row lock serializes this link with a push and with another
	// link of the same digest, so the checks below describe one state.
	if _, err := q.LockUndismissedKosyncDocument(ctx, sqlcgen.LockUndismissedKosyncDocumentParams{Owner: owner, Document: digest}); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if err := lockBookForUpdate(ctx, q, owner, bookID); err != nil {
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
	// A digest several Books carry is ambiguous and is resolved, not linked.
	carrying, err := q.CountDigestCarryingBooks(ctx, sqlcgen.CountDigestCarryingBooksParams{Owner: owner, Document: digest, Book: bookID})
	if err != nil {
		return err
	}
	if carrying.CarryingBooks >= 2 {
		return ErrNotFound
	}
	if err := linkDocument(ctx, q, owner, digest, bookID, domain.LinkConfirmed); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
