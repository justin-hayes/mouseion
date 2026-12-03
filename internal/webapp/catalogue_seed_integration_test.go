//go:build integration

package webapp

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/require"
)

// seedWebappToReadBook seeds one chosen To Read Book.
func seedWebappToReadBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, title, author, language string) domain.Book {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: title, Author: author, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: language,
	})
	require.NoError(t, err)
	return book
}

// seedWebappCover seeds a To Read Book with its own cover: the image migration
// 124 copied from the Catalog entry it selected, or one a push wrote (ADR 0147).
// An empty body seeds a Book with no cover.
func seedWebappCover(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, title, contentHash string, body []byte) domain.Book {
	t.Helper()
	book := seedWebappToReadBook(t, ctx, store, owner, title, "", "de")
	if len(body) == 0 {
		return book
	}
	_, err := store.Pool().Exec(ctx, `
		INSERT INTO book_pushed_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
		VALUES($1, $2, 'image/png', 2, 3, $3, $4)`, owner, book.ID, contentHash, body)
	require.NoError(t, err)
	return book
}
