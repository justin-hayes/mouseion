package persistence

import (
	"context"
	"errors"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// ListConfirmedDocumentLinks lists the owner's confirmed Document links,
// oldest link first.
func (s *PostgresStore) ListConfirmedDocumentLinks(ctx context.Context, owner string) ([]domain.ConfirmedDocumentLink, error) {
	rows, err := s.queries().ListConfirmedDocumentLinks(ctx, owner)
	if err != nil {
		return nil, err
	}
	links := make([]domain.ConfirmedDocumentLink, len(rows))
	for i, row := range rows {
		links[i] = domain.ConfirmedDocumentLink{Digest: row.DocumentDigest, BookID: row.BookID, BookTitle: row.BookTitle, DeviceName: row.DeviceName.String}
		if row.LastPushAt.Valid {
			links[i].LastPushAt = row.LastPushAt.Time
		}
	}
	return links, nil
}

// UnlinkDocument deletes the owner's confirmed link of the digest to the Book
// and the Book's progress_sync reports of that digest, and nothing else. An
// automatic link, an unknown link and another owner's link are ErrNotFound.
func (s *PostgresStore) UnlinkDocument(ctx context.Context, owner, bookID, digest string) (err error) {
	if !validUUID(bookID) {
		return ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// The Book lock comes before any report delete, as in the withdraw path.
	// A push takes only its Document row, so that is locked next (the order a
	// manual link uses): a push that read the link before this unlink commits
	// first, and its report is deleted below.
	if err := lockBookForUpdate(ctx, q, owner, bookID); err != nil {
		return err
	}
	if _, err := q.LockKosyncDocuments(ctx, sqlcgen.LockKosyncDocumentsParams{Owner: owner, Document: digest}); err != nil {
		return err
	}
	deleted, err := q.DeleteConfirmedDocumentLink(ctx, sqlcgen.DeleteConfirmedDocumentLinkParams{Owner: owner, Book: bookID, Document: digest})
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	if _, err := q.DeleteProgressSyncReportsForDocument(ctx, sqlcgen.DeleteProgressSyncReportsForDocumentParams{Owner: owner, Book: bookID, Document: digest}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
