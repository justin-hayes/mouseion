//go:build integration

package webapp

import (
	"context"
	"net/http"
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

func TestAuthenticatedMyBooksSectionsAndRetiredRoutes(t *testing.T) {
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

	// The retired Set Aside mutation is an unknown route and changes nothing.
	retiredSetAside := perform(t, h, http.MethodPost, "/library/books/"+toReadBook.ID+"/set-aside", url.Values{
		"csrf_token": {csrf},
	}, cookies)
	assert.Equal(t, http.StatusNotFound, retiredSetAside.Code, "retired Set Aside route is not served")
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

func TestAuthenticatedPreviouslyReadHistory(t *testing.T) {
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
	assert.NotContains(t, redirected.Body.String(), "Mark as previously read", "a Read Book does not offer the assertion")

	var historyCount, snapshotCount, eligibleCount int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*), max(snapshot_vocabulary_count), max(eligible_vocabulary_count) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&historyCount, &snapshotCount, &eligibleCount))
	assert.Equal(t, 1, historyCount)
	assert.Zero(t, snapshotCount)
	assert.Zero(t, eligibleCount)

	detail, err := store.GetBookDetail(ctx, alice.ID, book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionInbox, detail.Disposition)
	assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket(), "the completion decides the bucket")

	// Marking a Read Book previously read is refused; the history stays one row.
	refused := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/previously-read", mark, cookies)
	assert.Equal(t, http.StatusSeeOther, refused.Code)
	assert.Contains(t, refused.Header().Get("Location"), "error=")
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&historyCount))
	assert.Equal(t, 1, historyCount)
}
