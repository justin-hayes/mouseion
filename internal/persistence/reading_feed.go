package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListReadingFeedBooks returns one page of the owner's Reading feed: every owned
// Book with a current Library file, across study languages, newest join first.
// A Classical Book is listed only when its current Library file is generated
// (spec #3392). The feed labels each Book from the reading state projection.
func (s *PostgresStore) ListReadingFeedBooks(ctx context.Context, owner string, offset, limit int) ([]domain.ReadingFeedBook, error) {
	rows, err := s.queries().ListReadingFeedBooks(ctx, sqlcgen.ListReadingFeedBooksParams{
		Owner: owner, Offset: int32(offset), Limit: int32(limit), //nolint:gosec // bounded page window
	})
	if err != nil {
		return nil, err
	}
	books := make([]domain.ReadingFeedBook, 0, len(rows))
	for _, row := range rows {
		books = append(books, domain.ReadingFeedBook{
			ID: row.BookID, Title: row.Title, Author: row.Author, Language: row.LanguageTag,
			UpdatedAt: row.JoinedAt, Size: row.SizeBytes, HasCover: row.HasCover,
		})
	}
	return books, nil
}

// GetCurrentLibraryFile returns the current Library file of the owner's Book,
// or ErrNotFound when the Book has none, belongs to another learner, or the id
// is not a UUID. A Classical Book's file is returned only when it is generated
// (spec #3392).
func (s *PostgresStore) GetCurrentLibraryFile(ctx context.Context, owner, bookID string) (domain.ReadingFeedFile, error) {
	row, err := s.queries().GetCurrentLibraryFile(ctx, sqlcgen.GetCurrentLibraryFileParams{Owner: owner, Book: bookID})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "22P02" { // invalid_text_representation: not a uuid, so no such Book
		return domain.ReadingFeedFile{}, ErrNotFound
	}
	if err != nil {
		return domain.ReadingFeedFile{}, missing(err)
	}
	return domain.ReadingFeedFile{
		SHA256: row.Sha256, Title: row.Title, Author: row.Author,
	}, nil
}
