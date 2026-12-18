package persistence

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeneratedFileCacheReadsItsFileOnce(t *testing.T) {
	t.Parallel()
	reads := 0
	cache := generatedFileCache{sha256: "sha", reader: func(context.Context, string) ([]byte, error) {
		reads++
		return []byte("epub"), nil
	}}

	first, err := cache.bytes(t.Context())
	require.NoError(t, err)
	require.Equal(t, "epub", string(first))

	second, err := cache.bytes(t.Context())
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Equal(t, 1, reads, "the bytes are read at most once per job")
}

func TestGeneratedFileCacheReadsNothingWithoutAFileOrReader(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		cache generatedFileCache
	}{
		{"no SHA-256", generatedFileCache{reader: func(context.Context, string) ([]byte, error) { return []byte("epub"), nil }}},
		{"no reader", generatedFileCache{sha256: "sha"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data, err := tc.cache.bytes(t.Context())
			require.NoError(t, err)
			require.Nil(t, data)
		})
	}
}

func TestGeneratedFileCacheTreatsAMissingFileAsNoBytes(t *testing.T) {
	t.Parallel()
	cache := generatedFileCache{sha256: "sha", reader: func(context.Context, string) ([]byte, error) {
		return nil, fs.ErrNotExist
	}}

	data, err := cache.bytes(t.Context())

	require.NoError(t, err)
	require.Nil(t, data)
}

func TestGeneratedFileCacheReturnsAReadFailure(t *testing.T) {
	t.Parallel()
	cache := generatedFileCache{sha256: "sha", reader: func(context.Context, string) ([]byte, error) {
		return nil, errors.New("disk on fire")
	}}

	data, err := cache.bytes(t.Context())
	require.ErrorContains(t, err, "read generated Library file sha")
	require.ErrorContains(t, err, "disk on fire")
	require.Nil(t, data)

	t.Run("the failure is kept for later calls", func(t *testing.T) {
		t.Parallel()
		data, again := cache.bytes(t.Context())
		require.ErrorContains(t, again, "disk on fire")
		require.Nil(t, data)
	})
}
