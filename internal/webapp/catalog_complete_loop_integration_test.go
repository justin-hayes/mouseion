//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCatalogCompleteLoop covers the shipped loop over the Classical catalog
// with no NLP service: one search finds a classical entry, Add queues its
// durable preparation, Remove and Add restore the same Book, "I've read this"
// moves it to the Read tab, and Reading exposes exactly the To Read and Read
// tabs.
func TestCatalogCompleteLoop(t *testing.T) {
	t.Parallel()
	ctx, store, pool, h, _ := classicalAddHarness(t)
	learner := createAccount(t, ctx, store, "catalog-loop-learner", "learner-password")
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")

	// 1. One search finds the classical entry; the Catalog has no other source.
	search := perform(t, h, http.MethodGet, "/catalogs?q=Homer", nil, cookies)
	require.Equal(t, http.StatusOK, search.Code, search.Body.String())
	assert.Contains(t, search.Body.String(), "Iliad", "one search finds the classical entry")
	assert.NotContains(t, search.Body.String(), "/catalogs/sources", "the Catalog offers no source management")

	// The Classical section is an ordinary card section with generated covers for
	// Ancient Greek, hidden for German, and the retired index URL redirects.
	grcCatalog := perform(t, h, http.MethodGet, "/catalogs?language=grc", nil, cookies)
	require.Equal(t, http.StatusOK, grcCatalog.Code, grcCatalog.Body.String())
	assert.Contains(t, grcCatalog.Body.String(), `id="catalog-source-classical"`, "Ancient Greek shows the Classical section")
	assert.Contains(t, grcCatalog.Body.String(), "generated-cover__title", "Classical cards show generated covers")
	assert.Contains(t, grcCatalog.Body.String(), "I've read this", "Classical cards offer I've read this")
	deCatalog := perform(t, h, http.MethodGet, "/catalogs?language=de", nil, cookies)
	require.Equal(t, http.StatusOK, deCatalog.Code, deCatalog.Body.String())
	assert.NotContains(t, deCatalog.Body.String(), `id="catalog-source-classical"`, "German hides the Classical section")
	assert.Contains(t, deCatalog.Body.String(), "Calibre library settings", "an empty Catalog points to Calibre")
	oldIndex := perform(t, h, http.MethodGet, "/catalogs/classical", nil, cookies)
	assert.Equal(t, http.StatusMovedPermanently, oldIndex.Code)
	assert.Equal(t, "/catalogs?language=grc", oldIndex.Header().Get("Location"))

	// 2. Add the classical entry; it queues one preparation.
	addedClassical := perform(t, h, http.MethodPost, "/catalogs/classical/units/homer-iliad/add", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, addedClassical.Code, addedClassical.Body.String())
	classicalBook, err := store.GetBookDetail(ctx, learner.ID, booksByUnitKey(t, ctx, store, learner.ID, "homer-iliad"))
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketToRead, classicalBook.WorkflowBucket())
	assert.Equal(t, 1, countRows(t, pool, `SELECT count(*) FROM river_job WHERE kind=$1 AND args->>'book_id'=$2`,
		analysis.ClassicalPreparationQueue, classicalBook.Book.ID), "classical Add queues its preparation")

	// 3. Remove ends membership only; Add restores the same Book ID.
	removed := perform(t, h, http.MethodPost, "/library/books/"+classicalBook.Book.ID+"/remove", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, removed.Code, removed.Body.String())
	_, err = store.GetBookDetail(ctx, learner.ID, classicalBook.Book.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	readded := perform(t, h, http.MethodPost, "/catalogs/classical/units/homer-iliad/add", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, readded.Code, readded.Body.String())
	restored, err := store.GetBookDetail(ctx, learner.ID, classicalBook.Book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketToRead, restored.WorkflowBucket(), "Add restores the same Book as To Read")

	// 4. "I've read this" records Read without acquiring anything.
	previouslyRead := perform(t, h, http.MethodPost, "/catalogs/classical/units/homer-iliad/previously-read", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, previouslyRead.Code, previouslyRead.Body.String())
	readBook, err := store.GetBookDetail(ctx, learner.ID, classicalBook.Book.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketRead, readBook.WorkflowBucket())

	require.NoError(t, store.SetActiveStudyLanguage(ctx, learner.ID, classical.Language))
	grcRead := perform(t, h, http.MethodGet, "/reading?history=read", nil, cookies)
	require.Equal(t, http.StatusOK, grcRead.Code, grcRead.Body.String())
	assert.Contains(t, grcRead.Body.String(), "Iliad", "the classical Book is listed on the Read tab")
	assert.Contains(t, grcRead.Body.String(), "Read before Mouseion", "the Read tab shows the Previously read completion")
	// The preparation queued when it was added is still live, so the Read Book
	// is listed under Preparing until that job settles.
	assert.Contains(t, grcRead.Body.String(), `>Preparing <span aria-hidden="true">·</span> <span class="numeric">1</span></h2>`)
	// 5. Reading lists the Book by its state, and the retired tabs are gone.
	library := perform(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, library.Code, library.Body.String())
	body := library.Body.String()
	assert.Contains(t, body, `id="reading-preparing"`)
	assert.Contains(t, body, `>Preparing <span aria-hidden="true">·</span> <span class="numeric">1</span></h2>`)
	assert.NotContains(t, body, `class="library-filters"`, "the retired tabs are gone")
	assert.NotContains(t, body, "disposition=inbox", "no Inbox filter survives")
	assert.NotContains(t, body, "needs-language", "no needs-language strip survives")
	retired := perform(t, h, http.MethodGet, "/reading?needs-language", nil, cookies)
	assert.Equal(t, http.StatusOK, retired.Code, "the retired scope is ignored, not refused")
	inbox := perform(t, h, http.MethodGet, "/reading?disposition=inbox", nil, cookies)
	assert.Equal(t, http.StatusOK, inbox.Code, "the retired filter is ignored, not refused")
}

func booksByUnitKey(t *testing.T, ctx context.Context, store myBooksBrowser, owner, unitKey string) string {
	t.Helper()
	all, err := store.ListMyBooksBrowse(ctx, owner, "", "", "", false, 0, 100)
	require.NoError(t, err)
	for _, book := range all.Items {
		if book.ReadingUnit != nil && book.ReadingUnit.ReadingUnitKey == unitKey {
			return book.Book.ID
		}
	}
	t.Fatalf("no Book for Reading unit %q", unitKey)
	return ""
}

type myBooksBrowser interface {
	ListMyBooksBrowse(context.Context, string, string, string, string, bool, int, int) (domain.MyBooksBrowseResult, error)
}
