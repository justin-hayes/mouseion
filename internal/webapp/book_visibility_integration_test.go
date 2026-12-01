//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analysisinsights"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func retiredVisibilityHandler(store *persistence.PostgresStore) http.Handler {
	authService := auth.New(store, time.Hour)
	return New(Services{
		Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store),
		Analysis: analysis.NewService(store.Pool(), nil), AnalysisInsights: analysisinsights.NewService(store), SessionLifetime: time.Hour,
	})
}

// seedRetiredVisibilityToReadBook creates an analyzed German To Read Book that
// the Reading chooser can assess and start.
func seedRetiredVisibilityToReadBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, suffix, title, lemma string) domain.Book {
	t.Helper()
	counts := []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: lemma, UPOS: "NOUN", OccurrenceCount: 3}}
	book, _, corpus := seedMigrationAnalyzedBook(t, ctx, store, owner, suffix, title, counts)
	publishProjectedCounts(t, ctx, store, owner, book.ID, counts)
	testutil.SeedCorpusWords(t, ctx, store.Pool(), owner, corpus.ID, "de", testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 3})
	require.NoError(t, store.SetBookDisposition(ctx, owner, book.ID, domain.BookDispositionToRead))
	return book
}

// TestRetiredHiddenBookAppearsAsAnOrdinaryToReadBook holds the retirement: a
// book_visibility row no longer hides a Book anywhere, and Hide, Unhide and the
// Work-level actions are unsupported routes.
func TestRetiredHiddenBookAppearsAsAnOrdinaryToReadBook(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "retired-hidden-book-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store := openWebappIntegrationStore(t, ctx)
	owner := createAccount(t, ctx, store, "retired-hidden", "learner-password")
	book := seedRetiredVisibilityToReadBook(t, ctx, store, owner.ID, "retired-hidden", "Previously hidden", "haus")
	_, err := store.Pool().Exec(ctx, `INSERT INTO book_visibility(owner_id, book_id, hidden, revision) VALUES ($1, $2, true, 1)`, owner.ID, book.ID)
	require.NoError(t, err)
	h := retiredVisibilityHandler(store)
	cookies, csrf := loginCookies(t, h, owner.Username, "learner-password")
	startPath := "/reading/books/" + book.ID + "/start"

	chooser := perform(t, h, http.MethodGet, "/de/reading?disposition=to_read", nil, cookies)
	require.Equal(t, http.StatusOK, chooser.Code)
	assert.Contains(t, chooser.Body.String(), startPath, "a previously hidden To Read Book is an ordinary candidate")
	assert.Contains(t, chooser.Body.String(), book.Title)

	library := perform(t, h, http.MethodGet, "/reading?disposition=to_read", nil, cookies)
	require.Equal(t, http.StatusOK, library.Code)
	assert.Contains(t, library.Body.String(), book.Title, "a previously hidden Book is listed as an ordinary Book")
	assert.NotContains(t, library.Body.String(), "Show hidden books")
	assert.NotContains(t, library.Body.String(), "hidden book is not shown")

	for _, path := range []string{
		"/library/books/" + book.ID + "/hide",
		"/library/books/" + book.ID + "/unhide",
		"/reading/works/any-work/hide",
		"/reading/works/any-work/unhide",
	} {
		response := perform(t, h, http.MethodPost, path, url.Values{"csrf_token": {csrf}}, cookies)
		assert.Equal(t, http.StatusNotFound, response.Code, "retired route %s is unsupported", path)
	}

	var hidden bool
	var revision int64
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT hidden, revision FROM book_visibility WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&hidden, &revision))
	assert.True(t, hidden, "the retired row is left in place")
	assert.EqualValues(t, 1, revision)
}
