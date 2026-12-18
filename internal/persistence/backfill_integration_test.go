//go:build integration

package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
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

// countingObjects records how many objects were written through it.
type countingObjects struct {
	objectstore.Store
	puts int
}

func (c *countingObjects) Put(ctx context.Context, key string, data []byte) error {
	c.puts++
	return c.Store.Put(ctx, key, data)
}

// failingPuts fails every Put after the first allowed writes.
type failingPuts struct {
	objectstore.Store
	allowed int
	puts    int
	err     error
}

func (f *failingPuts) Put(ctx context.Context, key string, data []byte) error {
	f.puts++
	if f.puts > f.allowed {
		return f.err
	}
	return f.Store.Put(ctx, key, data)
}

func seedLibraryVolume(t *testing.T, root string, contents ...string) []string {
	t.Helper()
	shas := make([]string, 0, len(contents))
	for _, content := range contents {
		sum := sha256.Sum256([]byte(content))
		sha := hex.EncodeToString(sum[:])
		path := filepath.Join(root, sha[:2], sha+".epub")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		shas = append(shas, sha)
	}
	return shas
}

func libraryObjects(t *testing.T, ctx context.Context, objects objectstore.Store) []objectstore.Object {
	t.Helper()
	page, err := objects.List(ctx, objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	return page.Objects
}

func TestBackfillObjectsCopiesLibraryFilesAndIsIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	objects := testutil.Garage(t, ctx).Store(t)
	root := t.TempDir()
	shas := seedLibraryVolume(t, root, "first epub", "second epub")
	counter := &countingObjects{Store: objects}

	require.NoError(t, BackfillObjects(ctx, counter, root))

	assert.Equal(t, 2, counter.puts)
	for i, content := range []string{"first epub", "second epub"} {
		got, err := objects.Get(ctx, objectstore.PrefixLibraryFiles+shas[i])
		require.NoError(t, err)
		assert.Equal(t, content, string(got))
		_, err = os.Stat(filepath.Join(root, shas[i][:2], shas[i]+".epub"))
		require.NoError(t, err, "the volume file is left untouched")
	}
	before := libraryObjects(t, ctx, objects)
	require.Len(t, before, 2)

	require.NoError(t, BackfillObjects(ctx, counter, root))

	assert.Equal(t, 2, counter.puts, "a second run writes nothing")
	assert.Equal(t, before, libraryObjects(t, ctx, objects), "a second run changes nothing")
}

func TestBackfillObjectsResumesAfterAnInterruptedRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	objects := testutil.Garage(t, ctx).Store(t)
	root := t.TempDir()
	shas := seedLibraryVolume(t, root, "first epub", "second epub")
	storeDown := errors.New("object store unavailable")
	interrupted := &failingPuts{Store: objects, allowed: 1, err: storeDown}

	err := BackfillObjects(ctx, interrupted, root)
	require.ErrorContains(t, err, "backfill Library files")
	require.ErrorIs(t, err, storeDown)
	copied := libraryObjects(t, ctx, objects)
	require.Len(t, copied, 1, "the object copied before the failure stays")

	require.NoError(t, BackfillObjects(ctx, objects, root), "the next run finishes the remaining file")

	after := libraryObjects(t, ctx, objects)
	require.Len(t, after, 2)
	for i, content := range []string{"first epub", "second epub"} {
		got, err := objects.Get(ctx, objectstore.PrefixLibraryFiles+shas[i])
		require.NoError(t, err)
		assert.Equal(t, content, string(got))
	}
}

func TestBackfillObjectsFailsClearlyWhenTheVolumeCannotBeRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	objects := testutil.Garage(t, ctx).Store(t)

	err := BackfillObjects(ctx, objects, filepath.Join(t.TempDir(), "absent"))

	require.ErrorContains(t, err, "backfill Library files")
}
