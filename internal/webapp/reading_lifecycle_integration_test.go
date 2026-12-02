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
	owner := createAccount(t, ctx, store, "reading-lifecycle", "learner-password")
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
	return book
}

// post submits the form with no commitment fields: the retired lifecycle
// actions took only the CSRF token.
func (s *readingLifecycleHarness) post(path string) *httptest.ResponseRecorder {
	s.t.Helper()
	return perform(s.t, s.h, http.MethodPost, path, url.Values{"csrf_token": {s.csrf}}, s.cookies)
}

// current reads the projection's Current reading, which the hero presents.
func (s *readingLifecycleHarness) current() domain.CurrentReading {
	s.t.Helper()
	current, err := s.store.GetCurrentReading(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	return current
}

// seedRole records the stored facts that make the Book the Current reading, so
// a removed lifecycle route has a reading it must leave alone.
func (s *readingLifecycleHarness) seedRole(bookID string) {
	s.t.Helper()
	seedProjectionCurrent(s.t, s.ctx, s.store, s.owner.ID, bookID)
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

func TestFinishRouteIsNotFoundAndRecordsNothing(t *testing.T) {
	t.Parallel()
	s := newReadingLifecycleHarness(t)
	book := s.toReadBook("finish")
	s.seedRole(book.ID)
	before := s.current()

	response := s.post("/reading/finish")
	assert.Equal(t, http.StatusNotFound, response.Code, "a removed Finish route is an ordinary not-found")
	assert.Equal(t, before, s.current(), "a removed Finish route records no Current reading role")
	assert.Zero(t, s.count(`SELECT count(*) FROM reading_history WHERE owner_id=$1`, s.owner.ID), "a removed Finish route records no completion")
	detail, err := s.store.GetBookDetail(s.ctx, s.owner.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketStarted, detail.WorkflowBucket(), "a removed Finish route keeps the seeded Reading state")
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
	assert.Equal(t, domain.MyBookBucketStarted, detail.WorkflowBucket(), "a removed End route keeps the seeded Reading state")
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
