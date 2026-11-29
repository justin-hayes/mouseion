//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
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

const (
	unlinkedTitledDigest   = "0123456789abcdef0123456789abcdef"
	unlinkedUntitledDigest = "fedcba9876543210fedcba9876543210"
)

// unlinkedSetup is a server with two learners, each with a Device and a Book.
type unlinkedSetup struct {
	h                        http.Handler
	store                    *persistence.PostgresStore
	aliceCookies, bobCookies []*http.Cookie
	aliceCSRF, bobCSRF       string
	alice, bob               domain.User
	aliceBook, bobBook       domain.Book
	aliceDevice              string
	resolver                 *recordingLookupResolution
}

// recordingLookupResolution records the digests whose Lookups were queued.
type recordingLookupResolution struct{ digests []string }

func (r *recordingLookupResolution) EnqueueLookupResolution(_ context.Context, _ string, digests []string) error {
	r.digests = append(r.digests, digests...)
	return nil
}

func newUnlinkedSetup(t *testing.T) *unlinkedSetup {
	t.Helper()
	t.Setenv("MOUSEION_SECRET", "unlinked-integration-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	s := &unlinkedSetup{store: store, resolver: &recordingLookupResolution{}}
	s.alice = createAccount(t, ctx, store, "unlinked-alice", "alice-password")
	s.bob = createAccount(t, ctx, store, "unlinked-bob", "bob-password")
	lemmas := []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}}
	s.aliceBook, _, _ = seedMigrationAnalyzedBook(t, ctx, store, s.alice.ID, "unlinked-alice", "Alices Buch", lemmas)
	s.bobBook, _, _ = seedMigrationAnalyzedBook(t, ctx, store, s.bob.ID, "unlinked-bob", "Bobs Buch", lemmas)
	device, err := store.CreateDevice(ctx, s.alice.ID, "Kobo", "kobo-unlinked", "key-hash")
	require.NoError(t, err)
	s.aliceDevice = device.ID

	authService := auth.New(store, time.Hour)
	deps := storeDependencies(store)
	deps.Devices = auth.NewDeviceService(store)
	deps.CalibreLibraries = auth.NewCalibreService(store)
	s.h = New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps, CatalogueSync: fixtures.NewCatalogueSync(fixtures.NewStore()), SessionLifetime: time.Hour, LookupResolution: s.resolver})
	s.aliceCookies, s.aliceCSRF = loginCookies(t, s.h, "unlinked-alice", "alice-password")
	s.bobCookies, s.bobCSRF = loginCookies(t, s.h, "unlinked-bob", "bob-password")
	return s
}

func (s *unlinkedSetup) push(t *testing.T, digest string, percentage float64, metadata domain.KosyncMetadata) {
	t.Helper()
	push := domain.KosyncPush{Document: digest, Progress: "p", Percentage: percentage, Device: "Kobo Libra", DeviceID: "kobo-1", Metadata: metadata}
	require.NoError(t, s.store.RecordKosyncPush(t.Context(), s.alice.ID, s.aliceDevice, push, time.Now().Add(-2*time.Hour)))
}

// linkTitled posts the form that links the titled document to the Book.
func (s *unlinkedSetup) linkTitled(t *testing.T, bookID, csrf string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"book_id": {bookID}}
	if csrf != "" {
		form.Set("csrf_token", csrf)
	}
	return perform(t, s.h, http.MethodPost, "/devices/documents/"+unlinkedTitledDigest+"/link", form, cookies)
}

func TestUnlinkedDocumentsListLinkAndRefuse(t *testing.T) {
	s := newUnlinkedSetup(t)
	s.push(t, unlinkedTitledDigest, 0.42, domain.KosyncMetadata{Title: "Eine Geschichte", Authors: "Anna Autorin", Filename: "geschichte.epub"})
	s.push(t, unlinkedUntitledDigest, 0.07, domain.KosyncMetadata{})

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.Contains(t, page, "Unlinked documents")
	assert.Contains(t, page, "Eine Geschichte")
	assert.Contains(t, page, "Anna Autorin")
	assert.Contains(t, page, "Untitled document")
	assert.Contains(t, page, "<code>fedcba98</code>")
	assert.Contains(t, page, "42% from Kobo")
	assert.Contains(t, page, "2 hours ago")
	assert.Contains(t, page, `value="`+s.aliceBook.ID+`"`)
	assert.NotContains(t, page, s.bobBook.ID)

	bobPage := getAs(t, s.h, "/devices", s.bobCookies).Body.String()
	assert.NotContains(t, bobPage, "Unlinked documents", "another learner's documents are not listed")
	assert.NotContains(t, bobPage, "Eine Geschichte")

	// Another learner cannot link, and a Book of another learner is refused.
	assert.Equal(t, http.StatusNotFound, s.linkTitled(t, s.bobBook.ID, s.bobCSRF, s.bobCookies).Code)
	assert.Equal(t, http.StatusNotFound, s.linkTitled(t, s.bobBook.ID, s.aliceCSRF, s.aliceCookies).Code)
	assert.Equal(t, http.StatusForbidden, s.linkTitled(t, s.aliceBook.ID, "", s.aliceCookies).Code, "no CSRF token")
	noBook := s.linkTitled(t, "", s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, noBook.Code)
	assert.Contains(t, getAs(t, s.h, noBook.Header().Get("Location"), s.aliceCookies).Body.String(), documentNoBookChosen)
	assert.Contains(t, getAs(t, s.h, "/devices", s.aliceCookies).Body.String(), "Eine Geschichte", "refusals link nothing")

	assert.Empty(t, s.resolver.digests, "a refused link queues no resolution")
	response := s.linkTitled(t, s.aliceBook.ID, s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	assert.Equal(t, []string{unlinkedTitledDigest}, s.resolver.digests, "linking queues the resolution of the document's Lookups")
	page = getAs(t, s.h, response.Header().Get("Location"), s.aliceCookies).Body.String()
	assert.Contains(t, page, documentLinkedNotice)
	assert.NotContains(t, page, "Eine Geschichte")
	assert.Contains(t, page, "Untitled document")
	detail := getAs(t, s.h, bookDetailURL(s.aliceBook.ID), s.aliceCookies).Body.String()
	assert.Contains(t, detail, "<strong>42%</strong>")
	assert.Contains(t, detail, "from Kobo")

	// A linked digest is refused, whichever Book is chosen.
	again := s.linkTitled(t, s.aliceBook.ID, s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Contains(t, getAs(t, s.h, again.Header().Get("Location"), s.aliceCookies).Body.String(), documentAlreadyLinked)
}

func TestLinkingAPreviouslyReadBookKeepsItPreviouslyRead(t *testing.T) {
	s := newUnlinkedSetup(t)
	_, err := s.store.ImportPreviouslyRead(t.Context(), s.alice.ID, s.aliceBook.ID)
	require.NoError(t, err)
	before, err := s.store.GetBookDetail(t.Context(), s.alice.ID, s.aliceBook.ID)
	require.NoError(t, err)
	s.push(t, unlinkedTitledDigest, 0.9, domain.KosyncMetadata{})

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.Contains(t, page, `value="`+s.aliceBook.ID+`"`, "a Previously read Book is offered")
	require.Equal(t, http.StatusSeeOther, s.linkTitled(t, s.aliceBook.ID, s.aliceCSRF, s.aliceCookies).Code)

	after, err := s.store.GetBookDetail(t.Context(), s.alice.ID, s.aliceBook.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, after.CompletionCount)
	assert.Equal(t, before.CompletionCount, after.CompletionCount)
	assert.Equal(t, before.Disposition, after.Disposition)
	assert.False(t, after.IsCurrentReading)
	require.NotNil(t, after.ReadingPosition)
}
