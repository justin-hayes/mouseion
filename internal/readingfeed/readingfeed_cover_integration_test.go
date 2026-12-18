//go:build integration

package readingfeed_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/webauth"
)

func coverObjectKey(data []byte) string {
	sum := sha256.Sum256(data)
	return objectstore.PrefixCovers + hex.EncodeToString(sum[:])
}

func (f *fixture) pushCover(bookID, mediaType, hash string, bytes []byte) {
	f.t.Helper()
	key := coverObjectKey(bytes)
	require.NoError(f.t, f.objects.Put(f.ctx, key, bytes))
	_, err := f.store.Pool().Exec(f.ctx, `INSERT INTO book_covers (owner_id, book_id, media_type, width, height, content_hash, bytes_object_key)
		VALUES ($1, $2, $3, 40, 60, $4, $5)
		ON CONFLICT (owner_id, book_id) DO UPDATE SET media_type = EXCLUDED.media_type, content_hash = EXCLUDED.content_hash,
			bytes_object_key = EXCLUDED.bytes_object_key, bytes = NULL`,
		f.ownerOf(bookID), bookID, mediaType, hash, key)
	require.NoError(f.t, err)
}

func (f *fixture) ownerOf(bookID string) string {
	f.t.Helper()
	var owner string
	require.NoError(f.t, f.store.Pool().QueryRow(f.ctx, `SELECT owner_id::text FROM books WHERE id = $1`, bookID).Scan(&owner))
	return owner
}

func TestEntriesLinkACoverOnlyWhenTheBookHasOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	withCover, _ := f.seed(f.owner, bookSpec{title: "With cover", language: "de", file: "current"})
	f.seed(f.owner, bookSpec{title: "Without cover", language: "de", file: "current"})
	f.pushCover(withCover, "image/png", "v1", []byte("cover bytes"))

	feed := f.feed("/opds")

	require.Len(t, feed.Entries, 2)
	rels := func(i int) map[string]string {
		m := map[string]string{}
		for _, l := range feed.Entries[i].Links {
			m[l.Rel] = l.Href
		}
		return m
	}
	with, without := 0, 1
	if feed.Entries[0].Title != "With cover" {
		with, without = 1, 0
	}
	t.Run("a Book with a cover links the image", func(t *testing.T) {
		require.Equal(t, "/opds/books/"+withCover+"/cover", rels(with)["http://opds-spec.org/image"])
	})
	t.Run("a Book with a cover links the thumbnail", func(t *testing.T) {
		require.Equal(t, "/opds/books/"+withCover+"/cover", rels(with)["http://opds-spec.org/image/thumbnail"])
	})
	t.Run("a Book without a cover links no image", func(t *testing.T) {
		require.NotContains(t, rels(without), "http://opds-spec.org/image")
	})
	t.Run("a Book without a cover links no thumbnail", func(t *testing.T) {
		require.NotContains(t, rels(without), "http://opds-spec.org/image/thumbnail")
	})
	t.Run("both Books are listed", func(t *testing.T) {
		require.ElementsMatch(t, []string{"With cover", "Without cover"}, feed.titles())
	})
}

func TestCoverRouteServesTheBookCover(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Covered", language: "de", file: "current"})
	f.pushCover(id, "image/jpeg", "pushed", []byte("pushed cover"))

	w := f.as("/opds/books/" + id + "/cover")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []byte("pushed cover"), w.Body.Bytes())
	assert.Equal(t, "image/jpeg", w.Header().Get("Content-Type"))
	assert.Equal(t, `"pushed"`, w.Header().Get("ETag"))
	assert.Equal(t, "private, no-cache", w.Header().Get("Cache-Control"))

	r := httptest.NewRequestWithContext(f.ctx, http.MethodGet, "/opds/books/"+id+"/cover", nil)
	r.SetBasicAuth(f.device.Device.Username, f.device.Password)
	r.Header.Set("If-None-Match", `"pushed"`)
	revalidated := httptest.NewRecorder()
	f.handler.ServeHTTP(revalidated, r)
	assert.Equal(t, http.StatusNotModified, revalidated.Code)
}

func TestCoverRouteAnswers503WhenTheCoverObjectIsMissing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Missing object", language: "de", file: "current"})
	body := []byte("cover whose object goes missing")
	f.pushCover(id, "image/png", "missing", body)
	require.NoError(t, f.objects.Delete(f.ctx, coverObjectKey(body)))

	w := f.as("/opds/books/" + id + "/cover")

	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.NotEmpty(t, w.Body.Bytes())
	assert.Contains(t, w.Body.String(), "service unavailable")
}

func TestCoverRouteAnswers404OutsideTheFeedAndForABookWithoutACover(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	other, err := f.store.CreateUser(f.ctx, "feed-bob")
	require.NoError(t, err)
	hidden := map[string]string{}
	hidden["no cover"], _ = f.seed(f.owner, bookSpec{title: "No cover", language: "de", file: "current"})
	hidden["classical"], _ = f.seed(f.owner, bookSpec{title: "Classical", language: "grc", file: "current", classical: true})
	hidden["no file"], _ = f.seed(f.owner, bookSpec{title: "No file", language: "de"})
	hidden["pending only"], _ = f.seed(f.owner, bookSpec{title: "Pending", language: "de", file: "pending"})
	hidden["another learner"], _ = f.seed(other.ID, bookSpec{title: "Bob's", language: "de", file: "current"})
	for name, id := range hidden {
		if name != "no cover" {
			f.pushCover(id, "image/png", "v", []byte("cover"))
		}
	}

	for name, id := range hidden {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, http.StatusNotFound, f.as("/opds/books/"+id+"/cover").Code)
		})
	}
	assert.Equal(t, http.StatusNotFound, f.as("/opds/books/not-a-uuid/cover").Code)
}

func TestCoverRouteWantsADeviceCredential(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Covered", language: "de", file: "current"})
	f.pushCover(id, "image/png", "v", []byte("cover"))
	path := "/opds/books/" + id + "/cover"

	session := httptest.NewRequestWithContext(f.ctx, http.MethodGet, path, nil)
	session.AddCookie(&http.Cookie{Name: webauth.CookieName, Value: "any-session"}) //nolint:gosec // a request cookie, as a browser sends it
	sessionResponse := httptest.NewRecorder()
	f.handler.ServeHTTP(sessionResponse, session)

	for name, w := range map[string]*httptest.ResponseRecorder{
		"no credentials":     f.get(path, "", ""),
		"wrong password":     f.get(path, f.device.Device.Username, "wrong"),
		"calibre credential": f.get(path, f.library.Library.Username, f.library.Password),
		"session cookie":     sessionResponse,
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, http.StatusUnauthorized, w.Code)
			require.Equal(t, `Basic realm="Mouseion"`, w.Header().Get("WWW-Authenticate"))
		})
	}
}
