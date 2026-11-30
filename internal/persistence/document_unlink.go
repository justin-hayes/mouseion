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
// and the Book's progress_sync and statistics reports of that digest, and returns the digest's
// Lookups and Highlights to unresolved; it changes nothing else. An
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
	// Document row first, then the Book, as every link writer does: a push
	// that read the link before this unlink commits first, and its report is
	// deleted below.
	if err := lockDocumentAndBook(ctx, q, owner, digest, bookID, false); err != nil {
		return err
	}
	// A resolution job running for the digest holds its Highlights: wait for it,
	// before the link goes, so what it stores cannot overwrite the clear below.
	if err := q.LockDocumentHighlights(ctx, sqlcgen.LockDocumentHighlightsParams{Owner: owner, Document: digest}); err != nil {
		return err
	}
	deleted, err := q.DeleteConfirmedDocumentLink(ctx, sqlcgen.DeleteConfirmedDocumentLinkParams{Owner: owner, Book: bookID, Document: digest})
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	if _, err := q.DeleteDevicePositionReportsForDocument(ctx, sqlcgen.DeleteDevicePositionReportsForDocumentParams{Owner: owner, Book: bookID, Document: digest}); err != nil {
		return err
	}
	// The Lookups stay under the digest, but no longer resolve against this
	// Book: clearing them with the link leaves no window where a mark shows.
	if err := q.ClearDocumentLookupResolutions(ctx, sqlcgen.ClearDocumentLookupResolutionsParams{Owner: owner, Document: digest}); err != nil {
		return err
	}
	// The same for the digest's Highlights and the sentences they cover.
	if err := q.ClearDocumentHighlightResolutions(ctx, sqlcgen.ClearDocumentHighlightResolutionsParams{Owner: owner, Document: digest}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
