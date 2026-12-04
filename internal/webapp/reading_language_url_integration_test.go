//go:build integration

package webapp

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadingAddressesResolveTheLanguageThenServeOrRedirectToReading(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, owner, _ := languageContextHandler(t)
	ctx := context.Background()

	german := getAs(t, h, "/de/reading", cookies)
	require.Equal(t, http.StatusOK, german.Code)
	assert.Contains(t, german.Body.String(), `<option value="de" selected>`)
	assert.Contains(t, german.Body.String(), `href="/de/reading"`, "Reading is the first shell destination")

	italian := getAs(t, h, "/it/reading", cookies)
	require.Equal(t, http.StatusOK, italian.Code)
	assert.Contains(t, italian.Body.String(), `<option value="it" selected>`)
	stored, err := store.GetStoredActiveStudyLanguage(ctx, owner.ID)
	require.NoError(t, err)
	assert.Equal(t, "it", stored, "a prefixed view records the Last study language")

	// Reading at /reading serves the cross-language page directly. It neither
	// follows nor records the Last study language, and leaves ?language= to the
	// language filter (ADR 0155 §1).
	for _, path := range []string{"/reading", "/reading?language=de", "/reading?language=fr&q=haus"} {
		cross := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusOK, cross.Code, path)
		assert.NotContains(t, cross.Body.String(), `id="active-study-language"`, "%s shows the picker", path)
	}
	stored, err = store.GetStoredActiveStudyLanguage(ctx, owner.ID)
	require.NoError(t, err)
	assert.Equal(t, "it", stored, "the cross-language page does not record the Last study language")

	// The retired Switch and library addresses still redirect to Reading in
	// the same language (ADR 0131).
	redirects := []struct{ name, path, want string }{
		{"switch", "/reading/switch", "/it/reading/switch"},
		{"switch with a valid language", "/reading/switch?language=de", "/de/reading/switch"},
		{"upper-case prefix", "/DE/reading", "/de/reading"},
		{"library", "/library", "/it/reading"},
		{"library with a query", "/library?q=haus&language=de", "/de/reading?q=haus"},
		{"German library", "/de/library", "/de/reading"},
		{"Italian library with a query", "/it/library?needs=action&sort=readable", "/it/reading?needs=action&sort=readable"},
		{"German switch", "/de/reading/switch", "/de/reading"},
		{"Italian switch", "/it/reading/switch", "/it/reading"},
	}
	for _, tc := range redirects {
		t.Run(tc.name, func(t *testing.T) {
			response := getAs(t, h, tc.path, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, tc.want, response.Header().Get("Location"))
		})
	}

	// The picker still resolves the retired kinds, and they land on Reading.
	reading := getAs(t, h, "/study-language?to=reading&lang=de&q=haus", cookies)
	assert.Equal(t, "/de/reading", reading.Header().Get("Location"))
	followed := getAs(t, h, reading.Header().Get("Location"), cookies)
	assert.Equal(t, http.StatusOK, followed.Code)
}

func TestReadingAddressNamingABookMovesToItsDetailPageInEveryLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _, book := languageContextHandler(t)

	origin := "?reading=" + book.ID
	for _, address := range []string{"/de/reading" + origin, "/it/reading" + origin} {
		moved := getAs(t, h, address, cookies)
		require.Equal(t, http.StatusSeeOther, moved.Code, address)
		assert.Equal(t, bookDetailURL(book.ID), moved.Header().Get("Location"), address)
	}
	detail := getAs(t, h, bookDetailURL(book.ID), cookies)
	assert.Equal(t, http.StatusOK, detail.Code)
}
