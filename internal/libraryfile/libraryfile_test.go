package libraryfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

func TestHasAndRemoveFollowTheKeptFile(t *testing.T) {
	dir := NewDir(t.TempDir())
	source := filepath.Join(t.TempDir(), "in.epub")
	require.NoError(t, os.WriteFile(source, []byte("epub"), 0o600))
	assert.False(t, dir.Has(digest))

	require.NoError(t, dir.Keep(source, digest))
	assert.True(t, dir.Has(digest))

	require.NoError(t, dir.Remove(digest))
	assert.False(t, dir.Has(digest))
	require.NoError(t, dir.Remove(digest), "removing a file already gone is not an error")
}
