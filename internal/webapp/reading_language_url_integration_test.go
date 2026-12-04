//go:build integration

package webapp

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRetiredReadingAddressesRedirectPermanentlyToTheOnePage(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, owner, _ := languageContextHandler(t)
	ctx := context.Background()

	// Reading at /reading serves the one cross-language page. It neither
	// follows nor records the Last study language, and leaves ?language= to the
	// language filter (ADR 0155 §1).
	for _, path := range []string{"/reading", "/reading?language=de", "/reading?language=fr&q=haus"} {
		cross := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusOK, cross.Code, path)
		assert.NotContains(t, cross.Body.String(), `id="active-study-language"`, "%s shows the picker", path)
	}
	stored, err := store.GetStoredActiveStudyLanguage(ctx, owner.ID)
	require.NoError(t, err)
	assert.Equal(t, "de", stored, "the cross-language page does not record the Last study language")

	// The retired prefixed Reading and library addresses redirect permanently.
	// The language prefix becomes the language filter, merged into the query.
	redirects := []struct{ name, path, want string }{
		{"upper-case prefix", "/DE/reading", "/reading?language=de"},
		{"German reading with a query", "/de/reading?filter=needs-action", "/reading?language=de&filter=needs-action"},
		{"library", "/library", "/reading"},
		{"library with a query", "/library?q=haus&language=de", "/reading?language=de&q=haus"},
		{"German library", "/de/library", "/reading?language=de"},
		{"Italian library with a query", "/it/library?needs=action&sort=readable", "/reading?language=it&needs=action&sort=readable"},
	}
	for _, tc := range redirects {
		t.Run(tc.name, func(t *testing.T) {
			response := getAs(t, h, tc.path, cookies)
			require.Equal(t, http.StatusMovedPermanently, response.Code)
			require.Equal(t, tc.want, response.Header().Get("Location"))
		})
	}

	// The retired Switch page still navigates to Reading.
	for _, path := range []string{"/reading/switch", "/reading/switch?language=de", "/de/reading/switch", "/it/reading/switch"} {
		response := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code, path)
		require.Equal(t, "/reading", response.Header().Get("Location"), path)
	}

	// The picker still resolves a retired kind, and it lands on Reading.
	reading := getAs(t, h, "/study-language?to=reading&lang=de&q=haus", cookies)
	assert.Equal(t, "/reading", reading.Header().Get("Location"))
	followed := getAs(t, h, reading.Header().Get("Location"), cookies)
	assert.Equal(t, http.StatusOK, followed.Code)
}

func TestReadingAddressNamingABookMovesToItsDetailPage(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _, book := languageContextHandler(t)

	origin := "?reading=" + book.ID
	moved := getAs(t, h, "/reading"+origin, cookies)
	require.Equal(t, http.StatusSeeOther, moved.Code)
	assert.Equal(t, bookDetailURL(book.ID), moved.Header().Get("Location"))

	// An old prefixed address first lands on the one Reading page.
	redirected := getAs(t, h, "/de/reading"+origin, cookies)
	require.Equal(t, http.StatusMovedPermanently, redirected.Code)
	assert.Equal(t, "/reading?language=de&reading="+book.ID, redirected.Header().Get("Location"))
	landed := getAs(t, h, redirected.Header().Get("Location"), cookies)
	require.Equal(t, http.StatusSeeOther, landed.Code)
	assert.Equal(t, bookDetailURL(book.ID), landed.Header().Get("Location"))

	detail := getAs(t, h, bookDetailURL(book.ID), cookies)
	assert.Equal(t, http.StatusOK, detail.Code)
}
