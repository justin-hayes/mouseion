package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListReadingFeedBooks returns one page of the owner's Reading feed: every Book
// in Reading with a current Library file that is To Read, a Current reading or
// Read, across study languages, newest join first. Classical Books are not
// listed.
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
			UpdatedAt: row.JoinedAt, Status: row.Status, Size: row.SizeBytes, HasCover: row.HasCover,
		})
	}
	return books, nil
}

// ListToReadFeedBooks returns one page of the owner's To Read Books that have a
// current Library file: each Current reading first, ordered by language, then
// the rest in Reading's title order. Classical Books are not listed.
func (s *PostgresStore) ListToReadFeedBooks(ctx context.Context, owner string, offset, limit int) ([]domain.ReadingFeedBook, error) {
	rows, err := s.queries().ListToReadFeedBooks(ctx, sqlcgen.ListToReadFeedBooksParams{
		Owner: owner, Offset: int32(offset), Limit: int32(limit), //nolint:gosec // bounded page window
	})
	if err != nil {
		return nil, err
	}
	books := make([]domain.ReadingFeedBook, 0, len(rows))
	for _, row := range rows {
		books = append(books, domain.ReadingFeedBook{
			ID: row.BookID, Title: row.Title, Author: row.Author, Language: row.LanguageTag,
			UpdatedAt: row.ReceivedAt, Size: row.SizeBytes, HasCover: row.HasCover,
		})
	}
	return books, nil
}

// ListReadFeedBooks returns one page of the owner's Read Books that have a
// current Library file, in Reading's title order. Current readings, To Read
// Books and Classical Books are not listed.
func (s *PostgresStore) ListReadFeedBooks(ctx context.Context, owner string, offset, limit int) ([]domain.ReadingFeedBook, error) {
	rows, err := s.queries().ListReadFeedBooks(ctx, sqlcgen.ListReadFeedBooksParams{
		Owner: owner, Offset: int32(offset), Limit: int32(limit), //nolint:gosec // bounded page window
	})
	if err != nil {
		return nil, err
	}
	books := make([]domain.ReadingFeedBook, 0, len(rows))
	for _, row := range rows {
		books = append(books, domain.ReadingFeedBook{
			ID: row.BookID, Title: row.Title, Author: row.Author, Language: row.LanguageTag,
			UpdatedAt: row.ReceivedAt, Size: row.SizeBytes, HasCover: row.HasCover,
		})
	}
	return books, nil
}

// GetCurrentLibraryFile returns the current Library file of the owner's
// To Read or Read, non-Classical Book, or ErrNotFound when the Book has none, is not in
// Reading, belongs to another learner, or the id is not a UUID.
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
