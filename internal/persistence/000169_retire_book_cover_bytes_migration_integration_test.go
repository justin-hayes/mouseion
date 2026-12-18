//go:build integration

package persistence

import (
	"context"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// retireBookCoverBytesMigration drops book_covers.bytes and requires every
// cover row to reference its object-store key (ADR 0199 §9, ticket #4218).
const retireBookCoverBytesMigration uint = 169

func seedCoverMigrationBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, title string) string {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de",
	})
	require.NoError(t, err)
	return book.ID
}

func TestRetireBookCoverBytesMigrationRefusesACoverWithoutObjectKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, retireBookCoverBytesMigration)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "retire-cover-bytes-guard-owner")
	require.NoError(t, err)

	missing := seedCoverMigrationBook(t, ctx, store, owner.ID, "Missing key")
	backfilled := seedCoverMigrationBook(t, ctx, store, owner.ID, "Backfilled")
	key := "covers/" + strings.Repeat("a", 64)
	_, err = pool.Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
		VALUES ($1, $2, 'image/png', 4, 6, 'missing-hash', $3)`, owner.ID, missing, []byte("image"))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes, bytes_object_key)
		VALUES ($1, $2, 'image/png', 4, 6, 'backfilled-hash', $3, $4)`, owner.ID, backfilled, []byte("image"), key)
	require.NoError(t, err)

	err = migrateApplicationTo(databaseURL, retireBookCoverBytesMigration)
	require.Error(t, err, "the migration must refuse a cover row with no object key")
	require.ErrorContains(t, err, "book_covers")
	require.ErrorContains(t, err, "book_covers has 1 row(s)")
	require.ErrorContains(t, err, "previous release")

	t.Run("the guard leaves the schema and rows unchanged", func(t *testing.T) {
		var bytesPresent, keyPresent bool
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM information_schema.columns
			                WHERE table_schema = 'public' AND table_name = 'book_covers' AND column_name = 'bytes'),
			       EXISTS (SELECT 1 FROM information_schema.columns
			                WHERE table_schema = 'public' AND table_name = 'book_covers' AND column_name = 'bytes_object_key')`).
			Scan(&bytesPresent, &keyPresent))
		assert.True(t, bytesPresent, "book_covers.bytes must survive a refused migration")
		assert.True(t, keyPresent)

		var keyNullable string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT is_nullable FROM information_schema.columns
			 WHERE table_schema = 'public' AND table_name = 'book_covers' AND column_name = 'bytes_object_key'`).Scan(&keyNullable))
		assert.Equal(t, "YES", keyNullable)

		var rows, missingRows int
		var storedBytes []byte
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*), count(*) FILTER (WHERE bytes_object_key IS NULL),
			       max(bytes) FILTER (WHERE book_id = $2)
			  FROM book_covers WHERE owner_id = $1`, owner.ID, missing).Scan(&rows, &missingRows, &storedBytes))
		assert.Equal(t, 2, rows)
		assert.Equal(t, 1, missingRows)
		assert.Equal(t, "image", string(storedBytes))
	})
}

func TestRetireBookCoverBytesMigrationDropsBytesAndRestoresNullableDown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, retireBookCoverBytesMigration)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "retire-cover-bytes-owner")
	require.NoError(t, err)

	firstKey := "covers/" + strings.Repeat("a", 64)
	secondKey := "covers/" + strings.Repeat("b", 64)
	bookBoth := seedCoverMigrationBook(t, ctx, store, owner.ID, "Both")
	bookReferenceOnly := seedCoverMigrationBook(t, ctx, store, owner.ID, "Reference only")
	_, err = pool.Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes, bytes_object_key)
		VALUES ($1, $2, 'image/png', 4, 6, 'both-hash', $3, $4),
		       ($1, $5, 'image/jpeg', 8, 9, 'reference-hash', NULL, $6)`,
		owner.ID, bookBoth, []byte("image"), firstKey, bookReferenceOnly, secondKey)
	require.NoError(t, err)

	books := map[string]string{}
	for _, title := range []string{"Keyless", "Bad key", "Blank media type", "Valid", "Bytes only", "Both null", "Invalid key"} {
		books[title] = seedCoverMigrationBook(t, ctx, store, owner.ID, title)
	}

	moveApplicationMigrationsTo(t, databaseURL, retireBookCoverBytesMigration)

	t.Run("the bytes column is dropped and the reference is required", func(t *testing.T) {
		var bytesPresent bool
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM information_schema.columns
			                WHERE table_schema = 'public' AND table_name = 'book_covers' AND column_name = 'bytes')`).Scan(&bytesPresent))
		assert.False(t, bytesPresent, "book_covers.bytes must be dropped")

		var keyNullable string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT is_nullable FROM information_schema.columns
			 WHERE table_schema = 'public' AND table_name = 'book_covers' AND column_name = 'bytes_object_key'`).Scan(&keyNullable))
		assert.Equal(t, "NO", keyNullable)

		var rows int
		var firstStored, secondStored string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*), max(bytes_object_key) FILTER (WHERE book_id = $2),
			       max(bytes_object_key) FILTER (WHERE book_id = $3)
			  FROM book_covers WHERE owner_id = $1`, owner.ID, bookBoth, bookReferenceOnly).Scan(&rows, &firstStored, &secondStored))
		assert.Equal(t, 2, rows, "existing cover rows survive")
		assert.Equal(t, firstKey, firstStored)
		assert.Equal(t, secondKey, secondStored)
	})

	t.Run("the new checks require a well-formed reference and non-blank metadata", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
			INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes_object_key)
			VALUES ($1, $2, 'image/png', 4, 6, 'hash', NULL)`, owner.ID, books["Keyless"])
		require.ErrorContains(t, err, "bytes_object_key")

		_, err = pool.Exec(ctx, `
			INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes_object_key)
			VALUES ($1, $2, 'image/png', 4, 6, 'hash', 'not-a-cover-key')`, owner.ID, books["Bad key"])
		require.ErrorContains(t, err, "book_covers_bytes_object_key_check")

		_, err = pool.Exec(ctx, `
			INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes_object_key)
			VALUES ($1, $2, '   ', 4, 6, 'hash', $3)`, owner.ID, books["Blank media type"], firstKey)
		require.ErrorContains(t, err, "book_covers_data_check")

		_, err = pool.Exec(ctx, `
			INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes_object_key)
			VALUES ($1, $2, 'image/png', 4, 6, 'valid-hash', $3)`, owner.ID, books["Valid"], firstKey)
		require.NoError(t, err)
	})

	t.Run("the down migration restores nullable columns and the 000166 checks without the bytes", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, previousApplicationMigration(t, retireBookCoverBytesMigration))

		var bytesNullable, keyNullable string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT (SELECT is_nullable FROM information_schema.columns
			         WHERE table_schema = 'public' AND table_name = 'book_covers' AND column_name = 'bytes'),
			       (SELECT is_nullable FROM information_schema.columns
			         WHERE table_schema = 'public' AND table_name = 'book_covers' AND column_name = 'bytes_object_key')`).
			Scan(&bytesNullable, &keyNullable))
		assert.Equal(t, "YES", bytesNullable)
		assert.Equal(t, "YES", keyNullable)

		var bytesNull bool
		var storedKey string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT bytes IS NULL, bytes_object_key FROM book_covers
			 WHERE owner_id = $1 AND book_id = $2`, owner.ID, bookBoth).Scan(&bytesNull, &storedKey))
		assert.True(t, bytesNull, "the down migration cannot restore dropped bytes")
		assert.Equal(t, firstKey, storedKey)

		_, err := pool.Exec(ctx, `
			INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
			VALUES ($1, $2, 'image/png', 4, 6, 'bytes-only-hash', $3)`, owner.ID, books["Bytes only"], []byte("bytes only"))
		require.NoError(t, err, "the restored data check accepts inline bytes again")

		_, err = pool.Exec(ctx, `
			INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash)
			VALUES ($1, $2, 'image/png', 4, 6, 'null-hash')`, owner.ID, books["Both null"])
		require.ErrorContains(t, err, "book_covers_data_check")

		_, err = pool.Exec(ctx, `
			INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes, bytes_object_key)
			VALUES ($1, $2, 'image/png', 4, 6, 'invalid-hash', $3, 'not-a-cover-key')`, owner.ID, books["Invalid key"], []byte("image"))
		require.ErrorContains(t, err, "book_covers_bytes_object_key_check")
	})
}

// previousApplicationMigration returns the embedded migration just below
// version, which is the target that reverses version's down script without
// assuming migration numbers are contiguous.
func previousApplicationMigration(t *testing.T, version uint) uint {
	t.Helper()
	source, err := iofs.New(migrations.FS, ".")
	require.NoError(t, err)
	previous, err := source.Prev(version)
	require.NoError(t, err)
	require.NoError(t, source.Close())
	return previous
}
