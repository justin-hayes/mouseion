//go:build integration

package webapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/require"
)

// seedWebappToReadBook seeds one chosen To Read Book.
func seedWebappToReadBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, title, author, language string) domain.Book {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: title, Author: author, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageTag: language,
	})
	require.NoError(t, err)
	return book
}

// putCoverObject stores a cover image at its content-addressed key
// covers/<sha256> and returns the key, as the cover writers do (ADR 0199 §4).
func putCoverObject(t *testing.T, ctx context.Context, objects objectstore.Store, body []byte) string {
	t.Helper()
	key := objectstore.PrefixCovers + hexSHA256(body)
	require.NoError(t, objects.Put(ctx, key, body))
	return key
}

// hexSHA256 returns the lower-case hex SHA-256 of data.
func hexSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// seedWebappCover seeds a To Read Book with its own cover: the image migration
// 124 copied from the Catalog entry it selected, or one a push wrote (ADR
// 0147). The image goes into the object store under covers/<sha256>, as new
// writes store it (ADR 0199), and the row references it. An empty body seeds a
// Book with no cover.
func seedWebappCover(t *testing.T, ctx context.Context, store *persistence.PostgresStore, objects objectstore.Store, owner, title, contentHash string, body []byte) domain.Book {
	t.Helper()
	book := seedWebappToReadBook(t, ctx, store, owner, title, "", "de")
	if len(body) == 0 {
		return book
	}
	key := putCoverObject(t, ctx, objects, body)
	_, err := store.Pool().Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes_object_key)
		VALUES($1, $2, 'image/png', 2, 3, $3, $4)`, owner, book.ID, contentHash, key)
	require.NoError(t, err)
	return book
}
