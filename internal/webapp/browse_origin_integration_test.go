//go:build integration

package webapp

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	originBackPattern   = regexp.MustCompile(`id="concordance-origin-return" href="([^"]+)"`)
	originStudyPattern  = regexp.MustCompile(`class="concordance-study-link"[^>]* href="([^"]+)"`)
	originReturnPattern = regexp.MustCompile(`<a href="([^"]+)">Return to Concordance results</a>`)
)

// TestBrowseConcordanceStudyRoundTripRestoresOrExplainsOverHTTP walks a Reading
// Browse excursion through exact Concordance lookup, a new search, Study, and
// back, then shows each way the origin can stop being valid.
func TestBrowseConcordanceStudyRoundTripRestoresOrExplainsOverHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	alice := createAccount(t, ctx, store, "origin-alice", "alice-password")
	bob := createAccount(t, ctx, store, "origin-bob", "bob-password")
	lemmas := make([]string, 30)
	for i := range lemmas {
		lemmas[i] = fmt.Sprintf("wort%02d", i)
	}
	seed := func(owner, key, title string) (domain.Book, domain.SourceMaterial, domain.Corpus) {
		book, source, corpus := seedMigrationAnalyzedBook(t, ctx, store, owner, key, title, []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "wort00", UPOS: "NOUN", OccurrenceCount: 1}})
		seedBrowseEvidenceTokens(t, ctx, store, source, corpus, lemmas)
		return book, source, corpus
	}
	first, _, _ := seed(alice.ID, "origin-first", "Erstes Buch")
	second, _, _ := seed(alice.ID, "origin-second", "Zweites Buch")
	bobBook, _, _ := seed(bob.ID, "origin-bob", "Bobs Buch")
	for _, book := range []domain.Book{first, second} {
		buildBrowseProjection(t, ctx, store, book.ID)
	}
	buildBrowseProjection(t, ctx, store, bobBook.ID)
	// A second study language makes a deliberate switch possible.
	seedWebappToReadBook(t, ctx, store, alice.ID, "Un libro", "Autrice", "it")
	require.NoError(t, store.SetActiveStudyLanguage(ctx, alice.ID, "de"))
	seedProjectionCurrent(t, ctx, store, alice.ID, first.ID)

	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour})
	cookies, _ := loginCookies(t, h, "origin-alice", "alice-password")
	bobCookies, _ := loginCookies(t, h, "origin-bob", "bob-password")
	get := func(path string) *httptest.ResponseRecorder { return perform(t, h, http.MethodGet, path, nil, cookies) }
	link := func(pattern *regexp.Regexp, body string) string {
		t.Helper()
		match := pattern.FindStringSubmatch(body)
		require.NotNil(t, match, "no link matching %s", pattern)
		return html.UnescapeString(match[1])
	}

	// The retired Book list address moves to Vocabulary, while a Book origin
	// address still names its Book's former list until #4393 retires it.
	retired := get(bookDetailURL(first.ID) + "?page=2")
	require.Equal(t, http.StatusSeeOther, retired.Code)
	assert.Equal(t, vocabularyURL("de", vocabularyAddress{Books: []string{first.ID}}), retired.Header().Get("Location"))
	page, err := store.ListVocabularyBrowsePage(ctx, alice.ID, "de", domain.VocabularyBrowseQuery{CurrentBookID: first.ID, Sort: "occurrences", Page: 2})
	require.NoError(t, err)
	concordanceHref := browseOrigin{
		BookID: first.ID, Page: 2, Revision: page.CorpusRevision, Row: "NOUN:wort26",
	}.Apply(vocabularyConcordanceURL("de", "wort26", "NOUN"))
	parsed, err := url.Parse(concordanceHref)
	require.NoError(t, err)
	assert.Equal(t, "lemma", parsed.Query().Get("as"))
	assert.Equal(t, "NOUN", parsed.Query().Get("upos"))
	assert.Equal(t, first.ID, parsed.Query().Get(originKeyBook))
	assert.Equal(t, "2", parsed.Query().Get(originKeyPage))
	assert.Equal(t, "NOUN:wort26", parsed.Query().Get(originKeyRow))
	assert.NotEmpty(t, parsed.Query().Get(originKeyRevision))
	assert.Empty(t, parsed.Query().Get("priority"), "the origin never supplies the captured priority")

	exact := get(concordanceHref)
	require.Equal(t, http.StatusOK, exact.Code)
	assert.Equal(t, "Forms of wort26 · noun", concordanceHeadingText(exact.Body.String()))
	back := link(originBackPattern, exact.Body.String())
	assert.Contains(t, exact.Body.String(), "Back to book vocabulary")
	backURL, err := url.Parse(back)
	require.NoError(t, err)
	assert.Equal(t, bookDetailURL(first.ID), backURL.Path)
	assert.Equal(t, "2", backURL.Query().Get("page"))
	assert.Equal(t, "NOUN:wort26", backURL.Query().Get("row"))

	t.Run("a new independent search keeps the origin but not the exact identity", func(t *testing.T) {
		search := url.Values{"term": {"wort27"}}
		for key, value := range parsed.Query() {
			if _, ok := map[string]bool{originKeyBook: true, originKeyPage: true, originKeyRow: true, originKeyRevision: true}[key]; ok {
				search[key] = value
			}
		}
		response := get("/de/corpus/concordance?" + search.Encode())
		require.Equal(t, http.StatusOK, response.Code)
		assert.Equal(t, back, link(originBackPattern, response.Body.String()))
		assert.Contains(t, response.Body.String(), `name="from_book" value="`+first.ID+`"`, "the search form carries the origin separately from the typed term")
	})

	t.Run("Study returns to the applied Concordance state and Back leads to Vocabulary", func(t *testing.T) {
		study := get(link(originStudyPattern, exact.Body.String()))
		require.Equal(t, http.StatusOK, study.Code)
		returned := link(originReturnPattern, study.Body.String())
		assert.Contains(t, returned, "from_book="+first.ID)
		assert.Contains(t, returned, "focus=occurrence-")
		// A browser never sends the fragment; it only positions the page.
		again := get(strings.SplitN(returned, "#", 2)[0])
		require.Equal(t, http.StatusOK, again.Code)
		assert.NotContains(t, again.Body.String(), "concordance-focus-missing")
		assert.Equal(t, back, link(originBackPattern, again.Body.String()))

		moved := get(back)
		require.Equal(t, http.StatusSeeOther, moved.Code)
		assert.Equal(t, vocabularyURL("de", vocabularyAddress{Books: []string{first.ID}}), moved.Header().Get("Location"))
	})

	t.Run("invalid or foreign origins are dropped and expose nothing", func(t *testing.T) {
		for name, mutate := range map[string]func(url.Values){
			"page zero":       func(v url.Values) { v.Set(originKeyPage, "0") },
			"missing book":    func(v url.Values) { v.Del(originKeyBook) },
			"oversized value": func(v url.Values) { v.Set(originKeyPrefix, string(make([]byte, maxOriginValueLength+1))) },
		} {
			values := parsed.Query()
			mutate(values)
			response := get("/de/corpus/concordance?" + values.Encode())
			assert.Equal(t, http.StatusOK, response.Code, name)
			assert.NotContains(t, response.Body.String(), "Back to book vocabulary", name)
		}
		// Another owner copying the results sees the lookup but no origin.
		copied := perform(t, h, http.MethodGet, concordanceHref, nil, bobCookies)
		assert.Equal(t, http.StatusOK, copied.Code)
		assert.NotContains(t, copied.Body.String(), "Back to book vocabulary")
		assert.NotContains(t, copied.Body.String(), first.ID)
		// A return pointer at another owner's Book is not found, never opened.
		foreign := perform(t, h, http.MethodGet, back, nil, bobCookies)
		assert.Equal(t, http.StatusNotFound, foreign.Code)
		assert.NotContains(t, foreign.Body.String(), "Erstes Buch")
		assert.NotContains(t, foreign.Body.String(), `id="vocabulary-workflow"`)
	})
}

func returnWithParam(t *testing.T, raw, key, value string) string {
	t.Helper()
	parsed, err := url.Parse(raw)
	require.NoError(t, err)
	query := parsed.Query()
	query.Set(key, value)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}
