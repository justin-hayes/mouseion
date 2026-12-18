package objectstore_test

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFakeContract(t *testing.T) {
	t.Parallel()
	runContract(t, func(*testing.T) objectstore.Store {
		return objectstoretest.NewFake(time.Now)
	})
}

func TestFakePutCopiesBytesAndUpdatesLastModified(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := objectstoretest.NewFake(func() time.Time { return now })
	data := []byte("original")
	require.NoError(t, fake.Put(t.Context(), "covers/key", data))

	data[0] = 'X'
	got, err := fake.Get(t.Context(), "covers/key")
	require.NoError(t, err)
	assert.Equal(t, []byte("original"), got, "Put copies its input")

	got[0] = 'Y'
	again, err := fake.Get(t.Context(), "covers/key")
	require.NoError(t, err)
	assert.Equal(t, []byte("original"), again, "Get returns a copy")

	first, err := fake.Head(t.Context(), "covers/key")
	require.NoError(t, err)
	assert.Equal(t, now, first.LastModified)

	now = now.Add(time.Hour)
	require.NoError(t, fake.Put(t.Context(), "covers/key", []byte("original")))
	second, err := fake.Head(t.Context(), "covers/key")
	require.NoError(t, err)
	assert.Equal(t, now, second.LastModified, "a later put refreshes last-modified")
}

func TestFakeListPagesWithDefaultLimit(t *testing.T) {
	t.Parallel()
	fake := objectstoretest.NewFake(time.Now)
	ctx := t.Context()
	require.NoError(t, fake.Put(ctx, "covers/a", []byte("a")))
	require.NoError(t, fake.Put(ctx, "covers/b", []byte("b")))

	page, err := fake.List(ctx, objectstore.ListRequest{Prefix: "covers/"})
	require.NoError(t, err)
	require.Len(t, page.Objects, 2)
	assert.Empty(t, page.NextCursor)
}
