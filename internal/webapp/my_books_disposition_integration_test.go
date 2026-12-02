//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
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

func TestAuthenticatedMyBooksSectionsAndTransitions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	authService := auth.New(store, time.Hour)
	alice := createAccount(t, ctx, store, "alice", "alice-password")
	h := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour})

	create := func(title string) domain.Book {
		book, createErr := store.CreateBook(ctx, domain.Book{OwnerID: alice.ID, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
		require.NoError(t, createErr)
		require.NoError(t, store.SetBookDisposition(ctx, alice.ID, book.ID, domain.BookDispositionToRead))
		return book
	}
	toReadBook := create("To Read book")
	readBook := create("Finished book")
	require.NoError(t, store.MarkBookPreviouslyRead(ctx, alice.ID, readBook.ID))
	expectedRevision := func(bookID string) string {
		detail, detailErr := store.GetBookDetail(ctx, alice.ID, bookID)
		require.NoError(t, detailErr)
		return strconv.FormatInt(detail.DispositionRevision, 10)
	}

	cookies, csrf := loginCookies(t, h, "alice", "alice-password")
	retiredInbox := perform(t, h, http.MethodGet, "/reading?disposition=inbox", nil, cookies)
	assert.Equal(t, http.StatusOK, retiredInbox.Code, "the retired Inbox filter is ignored")

	page := perform(t, h, http.MethodGet, "/reading", nil, cookies)
	assert.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `id="reading-to-read"`)
	assert.Contains(t, body, "To Read book")
	assert.Contains(t, body, `id="reading-read"`)
	assert.Contains(t, body, "Finished book")
	assert.NotContains(t, body, "Set Aside", "the retired Set Aside filter is not rendered")

	// A Read Book is a candidate again through Read again, but the completion
	// keeps its bucket Read.
	again := perform(t, h, http.MethodPost, "/library/books/"+readBook.ID+"/read-again", url.Values{
		"csrf_token": {csrf}, "expected_revision": {expectedRevision(readBook.ID)},
	}, cookies)
	assert.Equal(t, http.StatusSeeOther, again.Code)
	actualDisposition, err := store.GetBookDisposition(ctx, alice.ID, readBook.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, actualDisposition)
	detail, err := store.GetBookDetail(ctx, alice.ID, readBook.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket(), "the completion keeps the Book Read")

	// The retired Set Aside mutation is an unknown route and changes nothing.
	retiredSetAside := perform(t, h, http.MethodPost, "/library/books/"+toReadBook.ID+"/set-aside", url.Values{
		"csrf_token": {csrf}, "expected_revision": {expectedRevision(toReadBook.ID)},
	}, cookies)
	assert.Equal(t, http.StatusNotFound, retiredSetAside.Code, "retired Set Aside route is not served")

	removedBook := create("Removed from Reading")
	removedRevision := expectedRevision(removedBook.ID)
	require.NoError(t, store.RemoveBookFromMyBooks(ctx, alice.ID, removedBook.ID))
	staleMove := perform(t, h, http.MethodPost, "/library/books/"+removedBook.ID+"/to-read", url.Values{
		"csrf_token": {csrf}, "expected_revision": {removedRevision},
	}, cookies)
	assert.Equal(t, http.StatusNotFound, staleMove.Code, "a stale form must not restore removed Reading membership")
}

func TestAuthenticatedMyBooksStaleDispositionFormsConflictAcrossTabs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	authService := auth.New(store, time.Hour)
	alice := createAccount(t, ctx, store, "stale-alice", "alice-password")
	bob := createAccount(t, ctx, store, "stale-bob", "bob-password")
	assert.NotEqual(t, alice.ID, bob.ID)
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: alice.ID, Title: "Concurrent decisions", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	require.NoError(t, store.SetBookDisposition(ctx, alice.ID, book.ID, domain.BookDispositionToRead))
	require.NoError(t, store.MarkBookPreviouslyRead(ctx, alice.ID, book.ID))
	h := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour})
	aliceCookies, aliceCSRF := loginCookies(t, h, "stale-alice", "alice-password")
	bobCookies, bobCSRF := loginCookies(t, h, "stale-bob", "bob-password")
	initial, err := store.GetBookDetail(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	form := func(csrf string, revision int64) url.Values {
		return url.Values{"csrf_token": {csrf}, "expected_revision": {strconv.FormatInt(revision, 10)}}
	}

	first := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/to-read", form(aliceCSRF, initial.DispositionRevision), aliceCookies)
	assert.Equal(t, http.StatusSeeOther, first.Code)
	replayed := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/to-read", form(aliceCSRF, initial.DispositionRevision), aliceCookies)
	assert.NotContains(t, replayed.Header().Get("Location"), "error=", "retrying the accepted form remains safe")
	afterFirst, err := store.GetBookDetail(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	require.Equal(t, initial.DispositionRevision+1, afterFirst.DispositionRevision)

	// Reading has no Inbox control, so the competing decision comes from the store.
	applied, err := store.TransitionBookDisposition(ctx, alice.ID, book.ID, afterFirst.DispositionRevision, domain.BookDispositionInbox)
	require.NoError(t, err)
	require.True(t, applied)
	afterInbox, err := store.GetBookDetail(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	returned := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/to-read", form(aliceCSRF, afterInbox.DispositionRevision), aliceCookies)
	assert.NotContains(t, returned.Header().Get("Location"), "error=")

	stale := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/to-read", form(aliceCSRF, initial.DispositionRevision), aliceCookies)
	assert.Contains(t, stale.Header().Get("Location"), "error=")
	assert.Contains(t, stale.Header().Get("Location"), "changed+in+another+tab")
	staleErrorPage := perform(t, h, http.MethodGet, stale.Header().Get("Location"), nil, aliceCookies)
	assert.Equal(t, http.StatusOK, staleErrorPage.Code)
	assert.Contains(t, staleErrorPage.Body.String(), `role="alert"`)
	assert.Contains(t, staleErrorPage.Body.String(), "changed in another tab")
	final, err := store.GetBookDetail(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, final.Disposition, "the stale decision must not overwrite the later To Read decision")
	assert.Equal(t, afterInbox.DispositionRevision+1, final.DispositionRevision)

	foreign := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/to-read", form(bobCSRF, final.DispositionRevision), bobCookies)
	assert.Equal(t, http.StatusNotFound, foreign.Code, "a revision token does not cross owner boundaries")
	for _, path := range []string{
		"/reading/books/" + book.ID + "/to-read",
		"/reading/books/" + book.ID + "/set-aside",
		"/library/books/" + book.ID + "/set-aside",
	} {
		retired := perform(t, h, http.MethodPost, path, url.Values{"csrf_token": {bobCSRF}}, bobCookies)
		assert.Equalf(t, http.StatusNotFound, retired.Code, "retired disposition route is unavailable to another owner: %s", path)
	}
	var historyRows int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&historyRows))
	assert.Equal(t, 1, historyRows, "the seeded Read state keeps its completion")
}

func TestRemoveEndsMembershipAndPreservesBookEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	alice := createAccount(t, ctx, store, "remove-preservation-owner", "owner-password")
	book, _, _ := seedMigrationAnalyzedBook(t, ctx, store, alice.ID, "remove-preservation", "Retained book", []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}})
	_, err = store.ImportPreviouslyRead(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	authService := auth.New(store, time.Hour)
	h := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour})
	cookies, csrf := loginCookies(t, h, "remove-preservation-owner", "owner-password")

	response := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/remove", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	assert.Contains(t, response.Header().Get("Location"), url.QueryEscape("Removed from Reading."))
	_, err = store.GetBookDetail(ctx, alice.ID, book.ID)
	require.ErrorIs(t, err, domain.ErrNotFound, "Remove ends Reading membership")

	retained, err := store.GetBook(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, "Retained book", retained.Title)
	disposition, err := store.GetBookDisposition(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, disposition, "Remove changes no reading intent")
	sources, err := store.ListSourceMaterials(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, sources, 1)
	assert.Equal(t, book.ID, sources[0].BookID)
	var analyses, histories int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&analyses))
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&histories))
	assert.Equal(t, 1, analyses)
	assert.Equal(t, 1, histories)
	readPage := perform(t, h, http.MethodGet, "/reading?history=read", nil, cookies)
	assert.NotContains(t, readPage.Body.String(), "Retained book", "the removed Book leaves Reading")
}

func TestAuthenticatedPreviouslyReadHistoryAndRereading(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	authService := auth.New(store, time.Hour)
	alice := createAccount(t, ctx, store, "previously-read-alice", "alice-password")
	h := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour})
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: alice.ID, Title: "Previously read book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	cookies, csrf := loginCookies(t, h, "previously-read-alice", "alice-password")
	initialPage := perform(t, h, http.MethodGet, "/reading", nil, cookies)
	assert.Contains(t, initialPage.Body.String(), "Mark as previously read")

	mark := url.Values{"csrf_token": {csrf}}
	first := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/previously-read", mark, cookies)
	assert.Equal(t, http.StatusSeeOther, first.Code)
	assert.Contains(t, first.Header().Get("Location"), "#reading-read", "the redirect follows the new Read bucket")
	assert.Contains(t, first.Header().Get("Location"), "Previously+read+history+recorded")
	redirected := perform(t, h, http.MethodGet, first.Header().Get("Location"), nil, cookies)
	assert.Equal(t, http.StatusOK, redirected.Code)
	assert.Contains(t, redirected.Body.String(), "Previously read book")
	assert.Contains(t, redirected.Body.String(), "Read before Mouseion")
	assert.Contains(t, redirected.Body.String(), "1 completion")
	assert.Contains(t, redirected.Body.String(), "Read again")
	assert.NotContains(t, redirected.Body.String(), "Mark as previously read", "a Read Book does not offer the assertion")

	var historyCount, snapshotCount, eligibleCount int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*), max(snapshot_vocabulary_count), max(eligible_vocabulary_count) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&historyCount, &snapshotCount, &eligibleCount))
	assert.Equal(t, 1, historyCount)
	assert.Zero(t, snapshotCount)
	assert.Zero(t, eligibleCount)

	detail, err := store.GetBookDetail(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionInbox, detail.Disposition)
	reread := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/read-again", url.Values{
		"csrf_token": {csrf}, "expected_revision": {strconv.FormatInt(detail.DispositionRevision, 10)},
	}, cookies)
	assert.Equal(t, http.StatusSeeOther, reread.Code)
	readDisposition, err := store.GetBookDisposition(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, readDisposition)
	detail, err = store.GetBookDetail(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket(), "the completion still decides the bucket")

	// Marking a Read Book previously read is refused; the history stays one row.
	refused := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/previously-read", mark, cookies)
	assert.Equal(t, http.StatusSeeOther, refused.Code)
	assert.Contains(t, refused.Header().Get("Location"), "error=")
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&historyCount))
	assert.Equal(t, 1, historyCount)
}
