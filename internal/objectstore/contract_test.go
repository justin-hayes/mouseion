package objectstore_test

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runContract runs the shared object-store contract against a store from
// newStore. Each scenario gets its own store, so the fake starts empty and an
// integration test can isolate each scenario under its own key prefix.
func runContract(t *testing.T, newStore func(t *testing.T) objectstore.Store) {
	t.Helper()
	t.Run("put then get round-trips whole bytes", func(t *testing.T) {
		t.Parallel()
		store := newStore(t)
		for _, tc := range []struct {
			key  string
			data []byte
		}{
			{key: "sources/alpha", data: []byte("whole bytes\x00with binary")},
			{key: "sources/empty", data: []byte{}},
		} {
			require.NoError(t, store.Put(t.Context(), tc.key, tc.data))
			got, err := store.Get(t.Context(), tc.key)
			require.NoError(t, err)
			assert.Equal(t, tc.data, got)
		}
	})

	t.Run("head reports presence and absence", func(t *testing.T) {
		t.Parallel()
		store := newStore(t)
		before := time.Now().Add(-time.Minute)
		data := []byte("present")
		require.NoError(t, store.Put(t.Context(), "covers/present", data))
		after := time.Now().Add(time.Minute)

		object, err := store.Head(t.Context(), "covers/present")
		require.NoError(t, err)
		assert.Equal(t, "covers/present", object.Key)
		assert.Equal(t, int64(len(data)), object.Size)
		assert.False(t, object.LastModified.Before(before), "last-modified is not in the past")
		assert.False(t, object.LastModified.After(after), "last-modified is not in the future")

		_, err = store.Head(t.Context(), "covers/absent")
		require.Error(t, err)
		assert.ErrorIs(t, err, objectstore.ErrNotFound)
	})

	t.Run("put of an existing key refreshes last-modified", func(t *testing.T) {
		t.Parallel()
		store := newStore(t)
		key := "covers/re-put"
		data := []byte("same bytes")
		require.NoError(t, store.Put(t.Context(), key, data))
		first, err := store.Head(t.Context(), key)
		require.NoError(t, err)
		time.Sleep(1100 * time.Millisecond)
		require.NoError(t, store.Put(t.Context(), key, data))
		second, err := store.Head(t.Context(), key)
		require.NoError(t, err)
		assert.True(t, second.LastModified.After(first.LastModified), "a later put of the same key refreshes last-modified")
	})

	t.Run("get of a missing key is a distinguishable not-found", func(t *testing.T) {
		t.Parallel()
		store := newStore(t)
		data, err := store.Get(t.Context(), "library-files/missing")
		require.ErrorIs(t, err, objectstore.ErrNotFound)
		assert.Empty(t, data, "a missing key is never empty bytes")
	})

	t.Run("delete is idempotent", func(t *testing.T) {
		t.Parallel()
		store := newStore(t)
		require.NoError(t, store.Put(t.Context(), "covers/delete", []byte("gone")))
		require.NoError(t, store.Delete(t.Context(), "covers/delete"))
		_, err := store.Get(t.Context(), "covers/delete")
		require.ErrorIs(t, err, objectstore.ErrNotFound)
		require.NoError(t, store.Delete(t.Context(), "covers/delete"), "deleting an absent key succeeds")
		_, err = store.Head(t.Context(), "covers/delete")
		require.ErrorIs(t, err, objectstore.ErrNotFound)
	})

	t.Run("list by prefix pages correctly and reports last-modified", func(t *testing.T) {
		t.Parallel()
		store := newStore(t)
		before := time.Now().Add(-time.Minute)
		want := map[string]int64{}
		for _, key := range []string{"covers/one", "covers/two", "covers/three", "covers/four", "covers/five"} {
			data := []byte("bytes of " + key)
			require.NoError(t, store.Put(t.Context(), key, data))
			want[key] = int64(len(data))
		}
		require.NoError(t, store.Put(t.Context(), "sources/elsewhere", []byte("outside prefix")))
		after := time.Now().Add(time.Minute)

		var got []objectstore.Object
		cursor := ""
		pages := 0
		for {
			pages++
			require.LessOrEqual(t, pages, 10, "paging must terminate")
			page, err := store.List(t.Context(), objectstore.ListRequest{
				Prefix: "covers/",
				Limit:  2,
				Cursor: cursor,
			})
			require.NoError(t, err)
			assert.LessOrEqual(t, len(page.Objects), 2, "page obeys the requested limit")
			got = append(got, page.Objects...)
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		assert.GreaterOrEqual(t, pages, 3, "five objects at limit two need three pages")
		keys := make([]string, 0, len(got))
		for _, object := range got {
			keys = append(keys, object.Key)
			assert.Equal(t, want[object.Key], object.Size, "size of %s", object.Key)
			assert.False(t, object.LastModified.Before(before), "last-modified of %s is not in the past", object.Key)
			assert.False(t, object.LastModified.After(after), "last-modified of %s is not in the future", object.Key)
		}
		assert.Equal(t, []string{"covers/five", "covers/four", "covers/one", "covers/three", "covers/two"}, keys,
			"all objects under the prefix, in lexicographic key order, without duplicates")

		empty, err := store.List(t.Context(), objectstore.ListRequest{Prefix: "missing/"})
		require.NoError(t, err)
		assert.Empty(t, empty.Objects)
		assert.Empty(t, empty.NextCursor)
	})

	t.Run("check bucket succeeds", func(t *testing.T) {
		t.Parallel()
		store := newStore(t)
		require.NoError(t, store.CheckBucket(t.Context()))
	})
}
