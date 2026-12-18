package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// A Book's cover lives on the Book in book_covers (ADR 0144): the image a push
// gave it, or the image migration 124 copied from the Catalog entry it selected
// before OPDS catalog connections were retired (ADR 0130, ADR 0147). The image
// bytes live only in the shared object store under covers/<sha256>, referenced
// by bytes_object_key (ADR 0199). A push without a cover leaves the row in
// place.

// GetBookCover returns only byte-free metadata for a collection projection.
func (s *PostgresStore) GetBookCover(ctx context.Context, owner, bookID string) (domain.BookCover, error) {
	row, err := s.queries().GetBookCover(ctx, sqlcgen.GetBookCoverParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BookCover{}, ErrNotFound
	}
	if err != nil {
		return domain.BookCover{}, err
	}
	state, err := domain.ParseBookCoverState(row.State)
	if err != nil {
		return domain.BookCover{}, err
	}
	return domain.BookCover{State: state, Width: row.Width, Height: row.Height}, nil
}

// GetBookCoverResource reads retained bytes for internal persistence checks.
func (s *PostgresStore) GetBookCoverResource(ctx context.Context, owner, bookID string) (domain.BookCoverResource, error) {
	row, err := s.queries().GetBookCoverResource(ctx, sqlcgen.GetBookCoverResourceParams{Owner: owner, Book: bookID})
	if err != nil {
		return missingCover(err)
	}
	return s.resolveBookCoverResource(ctx, row.OwnerID, row.BookID, row.MediaType, row.ContentHash, row.Width, row.Height, row.BytesObjectKey)
}

// GetActiveBookCoverResource is the authenticated image endpoint read. The
// ownership predicate is part of the same query as the bytes, so another
// learner cannot read a retained cover.
func (s *PostgresStore) GetActiveBookCoverResource(ctx context.Context, owner, bookID string) (domain.BookCoverResource, error) {
	row, err := s.queries().GetActiveBookCoverResource(ctx, sqlcgen.GetActiveBookCoverResourceParams{Owner: owner, Book: bookID})
	if err != nil {
		return missingCover(err)
	}
	return s.resolveBookCoverResource(ctx, row.OwnerID, row.BookID, row.MediaType, row.ContentHash, row.Width, row.Height, row.BytesObjectKey)
}

// missingCover maps only a missing row to ErrNotFound. Storage failures and
// query errors stay ordinary errors so the handlers answer them with 503.
func missingCover(err error) (domain.BookCoverResource, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BookCoverResource{}, ErrNotFound
	}
	return domain.BookCoverResource{}, err
}

// resolveBookCoverResource returns the cover row with its image bytes read
// from the referenced object. A referenced object that cannot be read is an
// ordinary error, never ErrNotFound, so no handler mistakes it for a Book
// without a cover; an empty object is ErrNotFound, as an empty cover always
// was, so it is never served as an empty image.
func (s *PostgresStore) resolveBookCoverResource(ctx context.Context, ownerID, bookID, mediaType, contentHash string, width, height int, objectKey string) (domain.BookCoverResource, error) {
	image, err := getObject(ctx, s.objects, objectKey)
	if errors.Is(err, errEmptyObject) {
		return domain.BookCoverResource{}, ErrNotFound
	}
	if err != nil {
		return domain.BookCoverResource{}, fmt.Errorf("persistence: cover %s/%s: %w", ownerID, bookID, err)
	}
	return domain.BookCoverResource{
		OwnerID: ownerID, BookID: bookID, MediaType: mediaType, ContentHash: contentHash,
		Bytes: image, Width: width, Height: height,
	}, nil
}

// savePushedCover stores the Book's pushed cover inside the push transaction,
// replacing an earlier one. The object is written to the shared bucket before
// the row that references it can commit (ADR 0199 §5); a transaction rollback
// leaves no reference, only an orphan object for the sweep. A push that
// carries no usable cover passes nil and the Book keeps the cover it has.
func savePushedCover(ctx context.Context, objects objectstore.Store, q *sqlcgen.Queries, owner, bookID string, cover *domain.PushedCover) error {
	if cover == nil {
		return nil
	}
	if len(cover.Bytes) == 0 || cover.MediaType == "" || cover.ContentHash == "" {
		return errors.New("persistence: pushed cover is incomplete")
	}
	key := coverObjectKey(cover.Bytes)
	if err := putObject(ctx, objects, key, cover.Bytes); err != nil {
		return err
	}
	return q.UpsertBookPushedCover(ctx, sqlcgen.UpsertBookPushedCoverParams{
		Owner: owner, Book: bookID, MediaType: cover.MediaType, Width: cover.Width,
		Height: cover.Height, ContentHash: cover.ContentHash, BytesObjectKey: key,
	})
}
