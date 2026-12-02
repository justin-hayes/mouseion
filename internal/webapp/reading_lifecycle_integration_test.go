//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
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

// readingLifecycleHarness is a Postgres-backed Handler with a signed-in learner who
// owns analysed German Books.
type readingLifecycleHarness struct {
	t       *testing.T
	ctx     context.Context
	store   *persistence.PostgresStore
	h       http.Handler
	owner   domain.User
	cookies []*http.Cookie
	csrf    string
}

func newReadingLifecycleHarness(t *testing.T) *readingLifecycleHarness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	owner := createAccount(t, ctx, store, "reading-read-next", "learner-password")
	authService := auth.New(store, time.Hour)
	h := New(Services{
		Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store),
		Analysis: analysis.NewService(store.Pool(), nil), AnalysisInsights: analysisinsights.NewService(store), SessionLifetime: time.Hour,
	})
	cookies, csrf := loginCookies(t, h, owner.Username, "learner-password")
	return &readingLifecycleHarness{t: t, ctx: ctx, store: store, h: h, owner: owner, cookies: cookies, csrf: csrf}
}

// toReadBook seeds an analysed German To Read Book.
func (s *readingLifecycleHarness) toReadBook(suffix string) domain.Book {
	s.t.Helper()
	book, _, _ := seedMigrationAnalyzedBook(s.t, s.ctx, s.store, s.owner.ID, suffix, "Projection "+suffix, []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 3}})
	require.NoError(s.t, s.store.SetBookDisposition(s.ctx, s.owner.ID, book.ID, domain.BookDispositionToRead))
	return book
}

// post submits the form with no commitment fields: Finish takes only the CSRF
// token.
func (s *readingLifecycleHarness) post(path string) *httptest.ResponseRecorder {
	s.t.Helper()
	return perform(s.t, s.h, http.MethodPost, path, url.Values{"csrf_token": {s.csrf}}, s.cookies)
}

// current reads the retired Current reading role directly. The projection
// returns the hero.
func (s *readingLifecycleHarness) current() domain.CurrentReading {
	s.t.Helper()
	var book string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT COALESCE((SELECT book_id::text FROM primary_goals WHERE owner_id=$1 AND language='de'),'')`, s.owner.ID).Scan(&book))
	return domain.CurrentReading{OwnerID: s.owner.ID, Language: "de", BookID: book}
}

// seedRole records the retired Current reading role for the Book, so Finish has
// a reading to act on until its own ticket.
func (s *readingLifecycleHarness) seedRole(bookID string) {
	s.t.Helper()
	seedCurrentReadingRole(s.t, s.ctx, s.store, s.owner.ID, "de", bookID)
}

func (s *readingLifecycleHarness) count(query string, args ...any) int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, query, args...).Scan(&n))
	return n
}

func TestReadNextRoutesAreNotFoundAndRecordNoRole(t *testing.T) {
	t.Parallel()
	s := newReadingLifecycleHarness(t)
	book := s.toReadBook("removed")
	before := s.current()

	for _, action := range []string{"start", "switch"} {
		t.Run(action, func(t *testing.T) {
			response := s.post("/reading/books/" + book.ID + "/" + action)
			assert.Equal(t, http.StatusNotFound, response.Code)
		})
	}
	assert.Equal(t, before, s.current(), "a removed Read next route records no Current reading role")
}

func TestFinishAppendsACompletionAndClearsTheRoleWithNoVocabularyEffect(t *testing.T) {
	t.Parallel()
	s := newReadingLifecycleHarness(t)
	book := s.toReadBook("finish")

	noReading := s.post("/reading/finish")
	require.Equal(t, http.StatusSeeOther, noReading.Code)
	assert.Contains(t, noReading.Header().Get("Location"), "error=", "Finish with nothing to finish says so")
	assert.Zero(t, s.count(`SELECT count(*) FROM reading_history WHERE owner_id=$1`, s.owner.ID))

	s.seedRole(book.ID)
	finished := s.post("/reading/finish")
	require.Equal(t, http.StatusOK, finished.Code, finished.Body.String())
	assert.Contains(t, finished.Body.String(), "Reading finished for")
	assert.NotContains(t, finished.Body.String(), "Known", "Finish reports no vocabulary effect")
	assert.False(t, s.current().IsActive())
	detail, err := s.store.GetBookDetail(s.ctx, s.owner.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionInbox, detail.Disposition, "Finish clears To Read")
	assert.Equal(t, 1, detail.CompletionCount)
	assert.Zero(t, s.count(`SELECT count(*) FROM study_progress WHERE owner_id=$1`, s.owner.ID), "Finish changes no Study progress")

	again := s.post("/reading/finish")
	assert.Contains(t, again.Header().Get("Location"), "error=")
	assert.Equal(t, 1, s.count(`SELECT count(*) FROM reading_history WHERE owner_id=$1`, s.owner.ID), "a second Finish appends nothing")
}

func TestEndRouteIsNotFoundAndRecordsNothing(t *testing.T) {
	t.Parallel()
	s := newReadingLifecycleHarness(t)
	book := s.toReadBook("end")
	s.seedRole(book.ID)
	before := s.current()

	response := s.post("/reading/end")
	assert.Equal(t, http.StatusNotFound, response.Code, "a removed End route is an ordinary not-found")
	assert.Equal(t, before, s.current(), "a removed End route records no Current reading role")
	assert.Zero(t, s.count(`SELECT count(*) FROM reading_history WHERE owner_id=$1`, s.owner.ID), "a removed End route records no completion")
	detail, err := s.store.GetBookDetail(s.ctx, s.owner.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, detail.Disposition, "a removed End route keeps the Book To Read")
}

func TestReadingHeroFollowsTheProjection(t *testing.T) {
	t.Parallel()
	s := newReadingLifecycleHarness(t)
	first := s.toReadBook("first")

	page := perform(t, s.h, http.MethodGet, "/de/reading", nil, s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.NotContains(t, page.Body.String(), `class="current-hero"`, "no Current reading, no hero")

	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, first.ID)
	page = perform(t, s.h, http.MethodGet, "/de/reading", nil, s.cookies)
	body := page.Body.String()
	assert.Contains(t, body, `class="current-hero__title"><a href="`+bookDetailURL(first.ID)+`">Projection first</a>`)
	assert.Contains(t, body, ">Open Book</a>")
	assert.NotContains(t, body, "current-hero__status", "an analysed Book needs no action")
}
