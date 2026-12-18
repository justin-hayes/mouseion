//go:build integration

package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingStore wraps an object-store fake, counts successful puts and can
// fail a chosen put, to observe the startup backfill's work and interruption.
type recordingStore struct {
	mu     sync.Mutex
	inner  objectstore.Store
	puts   int
	failAt int
}

func (s *recordingStore) Put(ctx context.Context, key string, data []byte) error {
	s.mu.Lock()
	next := s.puts + 1
	if s.failAt > 0 && next >= s.failAt {
		s.mu.Unlock()
		return errors.New("injected object store put failure")
	}
	s.mu.Unlock()
	if err := s.inner.Put(ctx, key, data); err != nil {
		return err
	}
	s.mu.Lock()
	s.puts++
	s.mu.Unlock()
	return nil
}

func (s *recordingStore) Get(ctx context.Context, key string) ([]byte, error) {
	return s.inner.Get(ctx, key)
}

func (s *recordingStore) Head(ctx context.Context, key string) (objectstore.Object, error) {
	return s.inner.Head(ctx, key)
}

func (s *recordingStore) Delete(ctx context.Context, key string) error {
	return s.inner.Delete(ctx, key)
}

func (s *recordingStore) List(ctx context.Context, request objectstore.ListRequest) (objectstore.ListPage, error) {
	return s.inner.List(ctx, request)
}

func (s *recordingStore) CheckBucket(ctx context.Context) error {
	return s.inner.CheckBucket(ctx)
}

func (s *recordingStore) putCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.puts
}

func (s *recordingStore) setFailAt(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failAt = n
}

func openBackfillStore(t *testing.T, ctx context.Context, objects objectstore.Store) *PostgresStore {
	t.Helper()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store, err := Open(ctx, databaseURL, WithObjectStore(objects))
	require.NoError(t, err)
	testutil.Cleanup(t, "backfill store", store.Close)
	return store
}

// seedCoverWithInlineBytes inserts a cover row the old way: bytes present, no
// object reference.
func seedCoverWithInlineBytes(t *testing.T, ctx context.Context, store *PostgresStore, owner, title string, body []byte) (string, string) {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de",
	})
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
		VALUES($1, $2, 'image/png', 4, 6, $3, $4)`, owner, book.ID, "hash-"+title, body)
	require.NoError(t, err)
	return book.ID, "hash-" + title
}

func TestBackfillCopiesCoverBytesIntoObjectsAndIsIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	recorder := &recordingStore{inner: objectstoretest.NewFake(time.Now)}
	store := openBackfillStore(t, ctx, recorder)
	owner, err := store.CreateUser(ctx, "backfill-covers-owner")
	require.NoError(t, err)

	firstBody := []byte("first cover image")
	secondBody := []byte("second cover image")
	firstBook, firstHash := seedCoverWithInlineBytes(t, ctx, store, owner.ID, "First", firstBody)
	secondBook, secondHash := seedCoverWithInlineBytes(t, ctx, store, owner.ID, "Second", secondBody)

	report, err := store.BackfillObjects(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, report.CoversCopied)
	assert.Equal(t, 2, recorder.putCount())

	for bookID, tc := range map[string]struct {
		body []byte
		hash string
	}{
		firstBook:  {body: firstBody, hash: firstHash},
		secondBook: {body: secondBody, hash: secondHash},
	} {
		sum := sha256.Sum256(tc.body)
		key := objectstore.PrefixCovers + hex.EncodeToString(sum[:])
		stored, err := recorder.Get(ctx, key)
		require.NoError(t, err)
		assert.Equal(t, tc.body, stored, "the object holds the exact image bytes")

		var bytes []byte
		var objectKey, contentHash string
		require.NoError(t, store.Pool().QueryRow(ctx, `
			SELECT bytes, bytes_object_key, content_hash FROM book_covers
			WHERE owner_id = $1 AND book_id = $2`, owner.ID, bookID).Scan(&bytes, &objectKey, &contentHash))
		assert.Equal(t, key, objectKey)
		assert.Equal(t, tc.body, bytes, "the inline bytes are left untouched")
		assert.Equal(t, tc.hash, contentHash)
	}

	// A second run finds no missing references and writes nothing.
	again, err := store.BackfillObjects(ctx)
	require.NoError(t, err)
	assert.Zero(t, again.CoversCopied)
	assert.Equal(t, 2, recorder.putCount(), "a second run makes no object puts")
}

func TestBackfillResumesAfterAnInterruptedRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	recorder := &recordingStore{inner: objectstoretest.NewFake(time.Now), failAt: 2}
	store := openBackfillStore(t, ctx, recorder)
	owner, err := store.CreateUser(ctx, "backfill-resume-owner")
	require.NoError(t, err)
	firstBook, _ := seedCoverWithInlineBytes(t, ctx, store, owner.ID, "First", []byte("first resume cover"))
	seedCoverWithInlineBytes(t, ctx, store, owner.ID, "Second", []byte("second resume cover"))

	_, err = store.BackfillObjects(ctx)
	require.Error(t, err, "the injected failure stops the backfill")
	assert.Equal(t, 1, recorder.putCount(), "the first row was copied before the failure")

	// Exactly one row was updated, with the matching object, and its inline
	// bytes remain; the other row still waits with no reference.
	var updated, waiting int
	require.NoError(t, store.Pool().QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE bytes_object_key IS NOT NULL),
		       count(*) FILTER (WHERE bytes_object_key IS NULL)
		FROM book_covers WHERE owner_id = $1`, owner.ID).Scan(&updated, &waiting))
	assert.Equal(t, 1, updated)
	assert.Equal(t, 1, waiting)
	var firstKey string
	require.NoError(t, store.Pool().QueryRow(ctx, `
		SELECT COALESCE(bytes_object_key, '') FROM book_covers WHERE owner_id = $1 AND book_id = $2`, owner.ID, firstBook).Scan(&firstKey))
	if firstKey != "" {
		assert.Equal(t, coverObjectKey([]byte("first resume cover")), firstKey)
	}

	// Clearing the fault lets the next startup finish the remaining rows.
	recorder.setFailAt(0)
	report, err := store.BackfillObjects(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, report.CoversCopied)
	assert.Equal(t, 2, recorder.putCount())

	var missing int
	require.NoError(t, store.Pool().QueryRow(ctx, `
		SELECT count(*) FROM book_covers WHERE owner_id = $1 AND bytes_object_key IS NULL`, owner.ID).Scan(&missing))
	assert.Zero(t, missing)
}

func TestBackfillRejectsACoverWithNeitherBytesNorReference(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	recorder := &recordingStore{inner: objectstoretest.NewFake(time.Now)}
	store := openBackfillStore(t, ctx, recorder)
	owner, err := store.CreateUser(ctx, "backfill-invalid-owner")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "No bytes", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de",
	})
	require.NoError(t, err)
	// Bypass the data check, which forbids this row, to prove the backfill
	// reports it instead of silently skipping it.
	_, err = store.Pool().Exec(ctx, `ALTER TABLE book_covers DROP CONSTRAINT book_covers_data_check`)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes, bytes_object_key)
		VALUES($1, $2, 'image/png', 4, 6, 'hash', NULL, NULL)`, owner.ID, book.ID)
	require.NoError(t, err)

	_, err = store.BackfillObjects(ctx)
	require.Error(t, err)
	require.ErrorContains(t, err, "neither bytes nor an object reference")
}
