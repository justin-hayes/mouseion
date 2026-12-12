package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// A Book's cover lives on the Book in book_covers (ADR 0144): the image a push
// gave it, or the image migration 124 copied from the Catalog entry it selected
// before OPDS catalog connections were retired (ADR 0130, ADR 0147). A push
// without a cover leaves the row in place.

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
	return bookCoverResource(err, row.OwnerID, row.BookID, row.MediaType, row.ContentHash, row.Width, row.Height, row.Bytes)
}

// GetActiveBookCoverResource is the authenticated image endpoint read. The
// ownership predicate is part of the same query as the bytes, so another
// learner cannot read a retained cover.
func (s *PostgresStore) GetActiveBookCoverResource(ctx context.Context, owner, bookID string) (domain.BookCoverResource, error) {
	row, err := s.queries().GetActiveBookCoverResource(ctx, sqlcgen.GetActiveBookCoverResourceParams{Owner: owner, Book: bookID})
	return bookCoverResource(err, row.OwnerID, row.BookID, row.MediaType, row.ContentHash, row.Width, row.Height, row.Bytes)
}

func bookCoverResource(err error, ownerID, bookID, mediaType, contentHash string, width, height int, bytes []byte) (domain.BookCoverResource, error) {
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.BookCoverResource{}, ErrNotFound
		}
		return domain.BookCoverResource{}, err
	}
	if len(bytes) == 0 {
		return domain.BookCoverResource{}, ErrNotFound
	}
	return domain.BookCoverResource{
		OwnerID: ownerID, BookID: bookID, MediaType: mediaType, ContentHash: contentHash,
		Bytes: bytes, Width: width, Height: height,
	}, nil
}

// savePushedCover stores the Book's pushed cover inside the push transaction,
// replacing an earlier one. A push that carries no usable cover passes nil and
// the Book keeps the cover it has.
func savePushedCover(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, cover *domain.PushedCover) error {
	if cover == nil {
		return nil
	}
	if len(cover.Bytes) == 0 || cover.MediaType == "" || cover.ContentHash == "" {
		return errors.New("persistence: pushed cover is incomplete")
	}
	return q.UpsertBookPushedCover(ctx, sqlcgen.UpsertBookPushedCoverParams{
		Owner: owner, Book: bookID, MediaType: cover.MediaType, Width: cover.Width,
		Height: cover.Height, ContentHash: cover.ContentHash, Bytes: cover.Bytes,
	})
}
