//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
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
	// Not parallel: classicalAddHarness replaces the process-wide http.DefaultTransport.
	ctx, store, pool, h, _ := classicalAddHarness(t)
	learner := createAccount(t, ctx, store, "catalog-loop-learner", "learner-password")
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")

	// 1. One search finds the classical entry; the Catalog has no other source.
	search := perform(t, h, http.MethodGet, "/catalogs?q=Homer", nil, cookies)
	require.Equal(t, http.StatusOK, search.Code, search.Body.String())
	assert.Contains(t, search.Body.String(), "Iliad", "one search finds the classical entry")
	assert.NotContains(t, search.Body.String(), "/catalogs/sources", "the Catalog offers no source management")

	// The Classical section is an ordinary card section with Title plates for
	// Ancient Greek, hidden for German, and the retired index URL redirects.
	grcCatalog := perform(t, h, http.MethodGet, "/catalogs?language=grc", nil, cookies)
	require.Equal(t, http.StatusOK, grcCatalog.Code, grcCatalog.Body.String())
	assert.Contains(t, grcCatalog.Body.String(), `id="catalog-source-classical"`, "Ancient Greek shows the Classical section")
	assert.Contains(t, grcCatalog.Body.String(), "title-plate__title", "Classical cards show Title plates")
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
	assert.Equal(t, domain.BookDispositionToRead, classicalBook.Disposition)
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
	assert.Equal(t, domain.BookDispositionToRead, restored.Disposition, "Add restores the same Book as To Read")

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
	assert.Contains(t, grcRead.Body.String(), "Read (1)")
	grcToRead := perform(t, h, http.MethodGet, "/reading?disposition=to_read", nil, cookies)
	require.Equal(t, http.StatusOK, grcToRead.Code, grcToRead.Body.String())
	assert.NotContains(t, grcToRead.Body.String(), "Iliad", "the classical Book is absent from the To Read tab")

	// 5. Reading exposes exactly the two tabs, and the retired scopes stay
	// unreachable.
	library := perform(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, library.Code, library.Body.String())
	body := library.Body.String()
	tabs := catalogLoopTabLinks(t, body)
	require.Len(t, tabs, 2, "Reading has exactly the To Read and Read tabs")
	assert.Equal(t, "/grc/reading?disposition=to_read", tabs[0][0])
	assert.True(t, strings.HasPrefix(tabs[0][1], "To Read ("), "first tab label is %q", tabs[0][1])
	assert.Equal(t, "/grc/reading?history=read", tabs[1][0])
	assert.True(t, strings.HasPrefix(tabs[1][1], "Read ("), "second tab label is %q", tabs[1][1])
	assert.NotContains(t, body, "disposition=inbox", "no Inbox filter survives")
	assert.NotContains(t, body, "needs-language", "no needs-language strip survives")
	retired := perform(t, h, http.MethodGet, "/reading?needs-language", nil, cookies)
	assert.Equal(t, http.StatusNotFound, retired.Code)
	inbox := perform(t, h, http.MethodGet, "/reading?disposition=inbox", nil, cookies)
	assert.Equal(t, http.StatusNotFound, inbox.Code)
}

// catalogLoopTabNavPattern isolates the Reading tabs nav, whose two <a> links
// are the tab surface the two-tab model must keep exact.
var (
	catalogLoopTabNavPattern  = regexp.MustCompile(`(?s)<nav class="library-filters"[^>]*>(.*?)</nav>`)
	catalogLoopTabLinkPattern = regexp.MustCompile(`<a[^>]*href="([^"]+)"[^>]*>([^<]+)</a>`)
)

// catalogLoopTabLinks returns each tab link's href and label from the page.
func catalogLoopTabLinks(t *testing.T, body string) [][2]string {
	t.Helper()
	nav := catalogLoopTabNavPattern.FindStringSubmatch(body)
	if nav == nil {
		t.Fatalf("no Reading tabs nav in body:\n%s", body)
	}
	matches := catalogLoopTabLinkPattern.FindAllStringSubmatch(nav[1], -1)
	tabs := make([][2]string, 0, len(matches))
	for _, match := range matches {
		tabs = append(tabs, [2]string{match[1], match[2]})
	}
	return tabs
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
