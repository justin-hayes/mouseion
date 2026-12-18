//go:build integration

package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
