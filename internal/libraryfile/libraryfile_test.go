package libraryfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const digest = "ab12000000000000000000000000000000000000000000000000000000000000"

func TestPathShardsBySHA256Prefix(t *testing.T) {
	path, err := NewDir("/lib").Path(digest)

	require.NoError(t, err)
	assert.Equal(t, "/lib/ab/"+digest+".epub", path)
}

func TestPathRejectsAnythingButLowerCaseHex(t *testing.T) {
	for _, bad := range []string{"", "../../etc/passwd", strings.ToUpper(digest), digest[:63]} {
		_, err := NewDir("/lib").Path(bad)
		assert.Error(t, err, bad)
	}
}

func TestKeepWritesTheBytesUnderTheirNameAndLeavesNoTemporaryFile(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(t.TempDir(), "pushed.epub")
	require.NoError(t, os.WriteFile(source, []byte("epub bytes"), 0o600))
	dir := NewDir(root)

	require.NoError(t, dir.Keep(source, digest))

	path, err := dir.Path(digest)
	require.NoError(t, err)
	got, err := os.ReadFile(path) //nolint:gosec // a test path.
	require.NoError(t, err)
	assert.Equal(t, "epub bytes", string(got))
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

func TestKeepLeavesAnExistingFileAlone(t *testing.T) {
	root := t.TempDir()
	dir := NewDir(root)
	path, err := dir.Path(digest)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte("first"), 0o600))

	require.NoError(t, dir.Keep(filepath.Join(t.TempDir(), "missing"), digest))

	got, err := os.ReadFile(path) //nolint:gosec // a test path.
	require.NoError(t, err)
	assert.Equal(t, "first", string(got))
}

func TestReadReturnsTheKeptBytesAndFailsOnAnAbsentFile(t *testing.T) {
	dir := NewDir(t.TempDir())
	require.NoError(t, dir.KeepBytes([]byte("epub bytes"), digest))

	t.Run("the kept bytes", func(t *testing.T) {
		got, err := dir.Read(digest)
		require.NoError(t, err)
		require.Equal(t, "epub bytes", string(got))
	})
	t.Run("an absent file", func(t *testing.T) {
		_, err := dir.Read(strings.Repeat("c", 64))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("a name that is not a SHA-256", func(t *testing.T) {
		_, err := dir.Read("not-hex")
		require.ErrorContains(t, err, "not a lower-case hex SHA-256")
	})
}

func TestCheckUsable(t *testing.T) {
	require.NoError(t, CheckUsable(t.TempDir()))
	require.Error(t, CheckUsable(filepath.Join(t.TempDir(), "absent")))
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	assert.ErrorContains(t, CheckUsable(file), "not a directory")
}

func TestCheckUsableRefusesAReadOnlyDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to read-only directories")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o500))                       //nolint:gosec // a test directory.
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o700)) }) //nolint:gosec // restore for cleanup.

	assert.ErrorContains(t, CheckUsable(dir), "not writable")
}

func keptFile(t *testing.T) Dir {
	t.Helper()
	dir := NewDir(t.TempDir())
	source := filepath.Join(t.TempDir(), "in.epub")
	require.NoError(t, os.WriteFile(source, []byte("epub"), 0o600))
	assert.False(t, dir.Has(digest))
	require.NoError(t, dir.Keep(source, digest))
	assert.True(t, dir.Has(digest))
	return dir
}

func referenced(answer bool) func(context.Context, string) (bool, error) {
	return func(context.Context, string) (bool, error) { return answer, nil }
}

func TestRemoveUnreferencedRemovesAnUnreferencedFileAndToleratesAGoneOne(t *testing.T) {
	dir := keptFile(t)

	require.NoError(t, dir.RemoveUnreferenced(t.Context(), digest, referenced(false)))
	assert.False(t, dir.Has(digest))
	require.NoError(t, dir.RemoveUnreferenced(t.Context(), digest, referenced(false)), "removing a file already gone is not an error")
}

func TestRemoveUnreferencedKeepsAReferencedFile(t *testing.T) {
	dir := keptFile(t)

	require.NoError(t, dir.RemoveUnreferenced(t.Context(), digest, referenced(true)))
	assert.True(t, dir.Has(digest), "another Library file row, of any owner, still names it")
}

func TestRemoveUnreferencedKeepsTheFileWhenReferencesCannotBeChecked(t *testing.T) {
	dir := keptFile(t)

	err := dir.RemoveUnreferenced(t.Context(), digest, func(context.Context, string) (bool, error) { return false, errors.New("database down") })
	require.Error(t, err)
	assert.True(t, dir.Has(digest))
}

func TestRemoveUnreferencedWaitsForAPushInFlight(t *testing.T) {
	dir := keptFile(t)
	release := dir.HoldForPush()
	checked := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- dir.RemoveUnreferenced(t.Context(), digest, func(context.Context, string) (bool, error) {
			close(checked)
			return true, nil
		})
	}()
	select {
	case <-checked:
		t.Fatal("the references were checked while a push was in flight")
	case <-time.After(50 * time.Millisecond):
	}

	release()

	require.NoError(t, <-done)
	assert.True(t, dir.Has(digest))
}

func TestAMalformedSHA256NamesNoFile(t *testing.T) {
	dir := NewDir(t.TempDir())

	assert.False(t, dir.Has("not-hex"))
	require.Error(t, dir.Keep(filepath.Join(t.TempDir(), "pushed.epub"), "not-hex"))
	require.Error(t, dir.RemoveUnreferenced(t.Context(), "not-hex", referenced(false)))
}

func TestKeepReportsFilesystemFailures(t *testing.T) {
	source := filepath.Join(t.TempDir(), "pushed.epub")
	require.NoError(t, os.WriteFile(source, []byte("epub bytes"), 0o600))

	t.Run("the shard cannot be created", func(t *testing.T) {
		blocked := filepath.Join(t.TempDir(), "a-file")
		require.NoError(t, os.WriteFile(blocked, nil, 0o600))

		require.ErrorContains(t, NewDir(blocked).Keep(source, digest), "create shard")
	})

	t.Run("the pushed file is gone", func(t *testing.T) {
		require.ErrorContains(t, NewDir(t.TempDir()).Keep(filepath.Join(t.TempDir(), "missing"), digest), "open pushed file")
	})

	t.Run("the shard is not writable", func(t *testing.T) {
		root := t.TempDir()
		shard := filepath.Join(root, digest[:shardLength])
		require.NoError(t, os.MkdirAll(shard, 0o500))
		t.Cleanup(func() { assert.NoError(t, os.Chmod(shard, 0o700)) }) //nolint:gosec // restores a test directory for cleanup.
		if probe, err := os.CreateTemp(shard, "probe-*"); err == nil {
			require.NoError(t, probe.Close())
			t.Skip("the test runs with permission to write a read-only directory")
		}

		require.ErrorContains(t, NewDir(root).Keep(source, digest), "create temporary file")
	})

}

func TestRemoveUnreferencedReportsAFileItCannotRemove(t *testing.T) {
	root := t.TempDir()
	dir := NewDir(root)
	path, err := dir.Path(digest)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(path, "occupied"), 0o750))

	require.ErrorContains(t, dir.RemoveUnreferenced(t.Context(), digest, referenced(false)), "remove file")
}
