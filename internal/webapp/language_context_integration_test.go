//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// languageContextHandler builds a learner with a German Book and an Italian
// Catalog Book, so two study languages exist, and logs them in.
func languageContextHandler(t *testing.T) (*Handler, []*http.Cookie, string, *persistence.PostgresStore, domain.User, domain.Book) { //nolint:gocritic // tooManyResultsChecker: the harness hands back independent handles; grouping them would churn every caller
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	owner := createAccount(t, ctx, store, "language-context", "learner-password")
	book, _, _ := seedMigrationAnalyzedBook(t, ctx, store, owner.ID, "language-context", "Language context", []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 3}})
	seedWebappToReadBook(t, ctx, store, owner.ID, "Un libro", "Autrice", "it")
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))

	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store), Analysis: analysis.NewService(store.Pool(), nil), SessionLifetime: time.Hour})
	cookies, csrf := loginCookies(t, h, owner.Username, "learner-password")
	return h, cookies, csrf, store, owner, book
}

func TestReadingAddressesUseTheOnePage(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, owner, _ := languageContextHandler(t)
	ctx := context.Background()
	stored := func() string {
		t.Helper()
		language, err := store.GetStoredActiveStudyLanguage(ctx, owner.ID)
		require.NoError(t, err)
		return language
	}

	german := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, german.Code)
	assert.Contains(t, german.Body.String(), "Language context")
	assert.NotContains(t, german.Body.String(), `id="active-study-language"`, "Reading has no study-language picker")
	assert.NotContains(t, german.Body.String(), `href="/de/reading`, "no learner-visible address uses a language prefix")
	assert.NotContains(t, german.Body.String(), `href="/it/reading`, "no learner-visible address uses a language prefix")
	assert.Equal(t, "de", stored(), "Reading does not record the Last study language")

	// The language filter narrows the one page; the old prefix becomes it.
	italian := getAs(t, h, "/reading?language=it", cookies)
	require.Equal(t, http.StatusOK, italian.Code)
	assert.Contains(t, italian.Body.String(), "Un libro")
	assert.NotContains(t, italian.Body.String(), "Language context")

	// A retired prefixed address is a permanent redirect that keeps its prefix
	// as the language filter, canonicalized and merged into the query.
	redirects := []struct{ name, path, want string }{
		{"a different case is canonical", "/DE/reading", "/reading?language=de"},
		{"a locale suffix de-DE", "/de-DE/reading?q=haus", "/reading?language=de&q=haus"},
		{"a locale suffix de_DE", "/de_DE/reading?q=haus", "/reading?language=de&q=haus"},
		{"a locale suffix DE-de", "/DE-de/reading?q=haus", "/reading?language=de&q=haus"},
	}
	for _, tc := range redirects {
		t.Run(tc.name, func(t *testing.T) {
			response := getAs(t, h, tc.path, cookies)
			require.Equal(t, http.StatusMovedPermanently, response.Code)
			require.Equal(t, tc.want, response.Header().Get("Location"))
		})
	}
	assert.Equal(t, "de", stored(), "a redirect alone never switches the language")

	// The picker still resolves a retired kind, and it lands on the one page.
	switched := getAs(t, h, "/study-language?to=my-books&lang=it&q=haus&page=2", cookies)
	assert.Equal(t, http.StatusSeeOther, switched.Code)
	assert.Equal(t, "/reading", switched.Header().Get("Location"))
	invalid := getAs(t, h, "/study-language?to=my-books&lang=fr", cookies)
	assert.Equal(t, http.StatusBadRequest, invalid.Code)
}

func TestBookActionsReturnToTheOneReadingPage(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, owner, book := languageContextHandler(t)
	ctx := context.Background()
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "it"))
	response := readingTestRequest(t, h, "/library/books/"+book.ID+"/previously-read", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "/reading")
	assert.NotContains(t, response.Header().Get("Location"), "/de/reading")
}

func TestMyBooksWithoutAStudyLanguageIsTheUnprefixedEmptyState(t *testing.T) {
	t.Parallel()
	h, _, _, store, _, _ := languageContextHandler(t)
	ctx := context.Background()
	empty := createAccount(t, ctx, store, "no-language", "empty-learner-password")
	cookies, _ := loginCookies(t, h, empty.Username, "empty-learner-password")

	page := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "Browse the Catalog")
	assert.Contains(t, page.Body.String(), `id="onboarding-title"`, "a learner with no Book and no language gets the new-user checklist")
	assert.NotContains(t, page.Body.String(), `id="active-study-language"`)

	prefixed := getAs(t, h, "/de/reading", cookies)
	assert.Equal(t, http.StatusMovedPermanently, prefixed.Code)
	assert.Equal(t, "/reading?language=de", prefixed.Header().Get("Location"))
}

func TestPerLanguageSurfacesWithoutAStudyLanguageRedirectToReading(t *testing.T) {
	t.Parallel()
	h, _, _, store, _, _ := languageContextHandler(t)
	ctx := context.Background()
	empty := createAccount(t, ctx, store, "no-language-surfaces", "empty-learner-password")
	cookies, _ := loginCookies(t, h, empty.Username, "empty-learner-password")

	for path, wantStatus := range map[string]int{
		"/library":                          http.StatusMovedPermanently,
		"/reading/switch":                   http.StatusSeeOther,
		"/corpus":                           http.StatusSeeOther,
		"/corpus/concordance?term=haus":     http.StatusSeeOther,
		"/vocabulary":                       http.StatusSeeOther,
		"/vocabulary?term=haus":             http.StatusSeeOther,
		"/vocabulary/concordance?term=haus": http.StatusSeeOther,
	} {
		t.Run(path, func(t *testing.T) {
			response := getAs(t, h, path, cookies)
			require.Equal(t, wantStatus, response.Code)
			require.Equal(t, "/reading", response.Header().Get("Location"))
		})
	}
	myBooks := getAs(t, h, "/reading", cookies)
	assert.Equal(t, http.StatusOK, myBooks.Code)
}
