package libraryfile

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	epubBytes    = "epub bytes"
	epubBytesSHA = "227dae38658f29c3a8494e65302e70b406162c2f581845339dfa19cbfad839d4"
)

// failingStore fails the selected object-store operation and delegates the rest.
type failingStore struct {
	objectstore.Store
	headErr, getErr, putErr error
}

func (f failingStore) Head(ctx context.Context, key string) (objectstore.Object, error) {
	if f.headErr != nil {
		return objectstore.Object{}, f.headErr
	}
	return f.Store.Head(ctx, key)
}

func (f failingStore) Get(ctx context.Context, key string) ([]byte, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.Store.Get(ctx, key)
}

func (f failingStore) Put(ctx context.Context, key string, data []byte) error {
	if f.putErr != nil {
		return f.putErr
	}
	return f.Store.Put(ctx, key, data)
}

func TestPutReturnsTheSHA256AndStoresTheBytesUnderThePrefix(t *testing.T) {
	objects := objectstoretest.NewFake(time.Now)
	store := NewStore(objects)

	sha, err := store.Put(t.Context(), []byte(epubBytes))

	require.NoError(t, err)
	assert.Equal(t, epubBytesSHA, sha)
	got, err := objects.Get(t.Context(), "library-files/"+epubBytesSHA)
	require.NoError(t, err)
	assert.Equal(t, epubBytes, string(got))
	has, err := store.Has(t.Context(), sha)
	require.NoError(t, err)
	assert.True(t, has)
}

// putCountingStore counts Put calls, so a test can prove a re-put reaches the
// object store instead of stopping at a Head check.
type putCountingStore struct {
	objectstore.Store
	puts int
}

func (s *putCountingStore) Put(ctx context.Context, key string, data []byte) error {
	s.puts++
	return s.Store.Put(ctx, key, data)
}

func TestPutAlwaysWritesAnExistingKey(t *testing.T) {
	objects := &putCountingStore{Store: objectstoretest.NewFake(time.Now)}
	store := NewStore(objects)

	first, err := store.Put(t.Context(), []byte(epubBytes))
	require.NoError(t, err)
	second, err := store.Put(t.Context(), []byte(epubBytes))

	require.NoError(t, err)
	assert.Equal(t, epubBytesSHA, first)
	assert.Equal(t, first, second)
	assert.Equal(t, 2, objects.puts, "a put of an existing key still goes through the object store")
	kept, err := store.Read(t.Context(), second)
	require.NoError(t, err)
	assert.Equal(t, epubBytes, string(kept))
}

func TestPutRefreshesAnExistingObjectsLastModified(t *testing.T) {
	written := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	now := written
	objects := objectstoretest.NewFake(func() time.Time { return now })
	store := NewStore(objects)
	sha, err := store.Put(t.Context(), []byte(epubBytes))
	require.NoError(t, err)
	before, err := objects.Head(t.Context(), "library-files/"+sha)
	require.NoError(t, err)

	now = written.Add(time.Hour)
	_, err = store.Put(t.Context(), []byte(epubBytes))
	require.NoError(t, err)
	after, err := objects.Head(t.Context(), "library-files/"+sha)
	require.NoError(t, err)
	assert.Equal(t, now, after.LastModified)
	assert.True(t, after.LastModified.After(before.LastModified), "a re-put refreshes LastModified")
}

func TestReadReturnsTheKeptBytesAndFailsOnAnAbsentObject(t *testing.T) {
	store := NewStore(objectstoretest.NewFake(time.Now))
	sha, err := store.Put(t.Context(), []byte(epubBytes))
	require.NoError(t, err)

	t.Run("the kept bytes", func(t *testing.T) {
		got, err := store.Read(t.Context(), sha)
		require.NoError(t, err)
		assert.Equal(t, epubBytes, string(got))
	})
	t.Run("an absent object is not found", func(t *testing.T) {
		_, err := store.Read(t.Context(), strings.Repeat("c", 64))
		require.ErrorIs(t, err, objectstore.ErrNotFound)
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("a name that is not a SHA-256", func(t *testing.T) {
		_, err := store.Read(t.Context(), "not-hex")
		require.ErrorContains(t, err, "not a lower-case hex SHA-256")
	})
}

func TestHasReportsAbsenceAndRefusesAMalformedSHA256(t *testing.T) {
	store := NewStore(objectstoretest.NewFake(time.Now))

	has, err := store.Has(t.Context(), strings.Repeat("c", 64))
	require.NoError(t, err)
	assert.False(t, has)
	_, err = store.Has(t.Context(), "not-hex")
	require.ErrorContains(t, err, "not a lower-case hex SHA-256")
}

func TestStorePropagatesObjectStoreFailures(t *testing.T) {
	storeDown := errors.New("store unreachable")
	objects := objectstoretest.NewFake(time.Now)
	sha, err := NewStore(objects).Put(t.Context(), []byte(epubBytes))
	require.NoError(t, err)

	t.Run("head", func(t *testing.T) {
		store := NewStore(failingStore{Store: objects, headErr: storeDown})
		_, err := store.Has(t.Context(), sha)
		require.ErrorIs(t, err, storeDown)
	})
	t.Run("get", func(t *testing.T) {
		store := NewStore(failingStore{Store: objects, getErr: storeDown})
		_, err := store.Read(t.Context(), sha)
		require.ErrorIs(t, err, storeDown)
		require.NotErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("put", func(t *testing.T) {
		store := NewStore(failingStore{Store: objects, putErr: storeDown})
		_, err := store.Put(t.Context(), []byte("new bytes"))
		require.ErrorIs(t, err, storeDown)
	})
}

func TestCheckUsable(t *testing.T) {
	require.NoError(t, CheckUsable(t.TempDir()))
	require.Error(t, CheckUsable(filepath.Join(t.TempDir(), "absent")))
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	assert.ErrorContains(t, CheckUsable(file), "not a directory")
}

func TestCheckUsableAcceptsAReadOnlyDirectory(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o500))                       //nolint:gosec // a test directory.
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o700)) }) //nolint:gosec // restore for cleanup.

	assert.NoError(t, CheckUsable(dir), "the startup backfill only reads the volume")
}

func TestCheckUsableRefusesADirectoryItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads unreadable directories")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o000))
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o700)) }) //nolint:gosec // restore for cleanup.

	assert.ErrorContains(t, CheckUsable(dir), "not readable")
}

// seedVolume writes content as the old volume layout left it.
func seedVolume(t *testing.T, root string, content []byte) string {
	t.Helper()
	sha := sha256HexOf(content)
	path := filepath.Join(root, sha[:2], sha+".epub")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, content, 0o600))
	return path
}

func TestBackfillVolumeCopiesEveryFileWithNoObjectAndIsIdempotent(t *testing.T) {
	root := t.TempDir()
	first := seedVolume(t, root, []byte("first epub"))
	second := seedVolume(t, root, []byte("second epub"))
	partialDir := filepath.Join(root, "ab")
	require.NoError(t, os.MkdirAll(partialDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(partialDir, ".incoming-partial"), []byte("partial"), 0o600))
	objects := objectstoretest.NewFake(time.Now)
	store := NewStore(objects)

	result, err := BackfillVolume(t.Context(), store, root)

	require.NoError(t, err)
	assert.Equal(t, BackfillResult{Copied: 2}, result)
	for _, path := range []string{first, second} {
		data, err := os.ReadFile(path) //nolint:gosec // a test path.
		require.NoError(t, err)
		sha := sha256HexOf(data)
		got, err := objects.Get(t.Context(), "library-files/"+sha)
		require.NoError(t, err)
		assert.Equal(t, data, got)
		assert.FileExists(t, path, "the volume is left untouched")
	}
	listed, err := objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	assert.Len(t, listed.Objects, 2, "the temporary file is skipped")
}

func TestBackfillVolumeCopiesNothingOnASecondRun(t *testing.T) {
	root := t.TempDir()
	seedVolume(t, root, []byte("first epub"))
	objects := objectstoretest.NewFake(time.Now)
	store := NewStore(objects)
	first, err := BackfillVolume(t.Context(), store, root)
	require.NoError(t, err)
	require.Equal(t, BackfillResult{Copied: 1}, first)
	before, err := objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)

	second, err := BackfillVolume(t.Context(), store, root)

	require.NoError(t, err)
	assert.Equal(t, BackfillResult{Skipped: 1}, second)
	after, err := objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	assert.Equal(t, before, after, "a second run changes nothing")
}

// failAfterPuts fails every Put after the first allowed writes.
type failAfterPuts struct {
	objectstore.Store
	allowed int
	puts    int
	err     error
}

func (f *failAfterPuts) Put(ctx context.Context, key string, data []byte) error {
	f.puts++
	if f.puts > f.allowed {
		return f.err
	}
	return f.Store.Put(ctx, key, data)
}

func TestBackfillVolumeResumesAfterAnInterruptedRun(t *testing.T) {
	root := t.TempDir()
	seedVolume(t, root, []byte("first epub"))
	seedVolume(t, root, []byte("second epub"))
	objects := objectstoretest.NewFake(time.Now)
	storeDown := errors.New("store unreachable")
	interrupted := &failAfterPuts{Store: objects, allowed: 1, err: storeDown}

	_, err := BackfillVolume(t.Context(), NewStore(interrupted), root)
	require.ErrorIs(t, err, storeDown)

	copied, err := objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	require.Len(t, copied.Objects, 1, "the file copied before the failure stays")
	result, err := BackfillVolume(t.Context(), NewStore(objects), root)
	require.NoError(t, err)
	assert.Equal(t, BackfillResult{Copied: 1, Skipped: 1}, result, "the next run finishes the remaining file")
	after, err := objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	assert.Len(t, after.Objects, 2)
}

func TestBackfillVolumeStopsWhenCancelledAndReportsWalkErrors(t *testing.T) {
	root := t.TempDir()
	seedVolume(t, root, []byte("first epub"))
	objects := objectstoretest.NewFake(time.Now)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := BackfillVolume(ctx, NewStore(objects), root)

	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, BackfillResult{}, result)

	_, err = BackfillVolume(t.Context(), NewStore(objects), filepath.Join(t.TempDir(), "absent"))
	require.Error(t, err)
}
