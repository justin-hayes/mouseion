//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/cataloguesync"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/opds"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/testwrite"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// catalogRequestLog records every path a fake Catalog server served.
type catalogRequestLog struct {
	mu    sync.Mutex
	paths []string
}

func (l *catalogRequestLog) record(path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.paths = append(l.paths, path)
}

func (l *catalogRequestLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.paths...)
}

// recordingEPUBAcquisition records the acquisition submission Add makes.
type recordingEPUBAcquisition struct {
	calls   int
	bookIDs []string
}

func (r *recordingEPUBAcquisition) SubmitEPUBAcquisition(_ context.Context, _, bookID string) (analysis.EPUBAcquisitionHandle, error) {
	r.calls++
	r.bookIDs = append(r.bookIDs, bookID)
	return analysis.EPUBAcquisitionHandle{JobID: int64(r.calls)}, nil
}

// catalogueAddServer serves only the EPUB the Catalog index advertises. Add
// must never walk a feed to acquire it.
func catalogueAddServer(t *testing.T, requests *catalogRequestLog, fail bool) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.record(r.URL.Path)
		if r.URL.Path != "/book.epub" {
			http.NotFound(w, r)
			return
		}
		if fail {
			http.Error(w, "catalog unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", opds.EPUBMediaType)
		testwrite.Bytes(t, w, testEPUBVariant(t, "add-entry", "Add Entry", "Hallo Welt."))
	}))
	t.Cleanup(server.Close)
	return server
}

type catalogueAddFixture struct {
	store       *persistence.PostgresStore
	handler     http.Handler
	owner       domain.User
	cookies     []*http.Cookie
	csrf        string
	connection  domain.OpdsConnection
	analysis    *recordingAnalysis
	acquisition *recordingEPUBAcquisition
	requests    *catalogRequestLog
}

// newCatalogueAddFixture seeds one synced connection and one unowned index
// entry, then composes the real reading-intent, OPDS, and Catalogue sync
// services over the fake catalog server.
func newCatalogueAddFixture(t *testing.T) catalogueAddFixture {
	t.Helper()
	t.Setenv("MOUSEION_SECRET", "catalog-add-integration-secret-0123456789")
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	authService := auth.New(store, time.Hour)
	owner := createAccount(t, ctx, store, "catalog-add-owner", "owner-password")
	requests := &catalogRequestLog{}
	catalog := catalogueAddServer(t, requests, false)
	connection, err := store.CreateOpdsConnection(ctx, owner.ID, domain.OpdsConnection{Name: "Add catalog", URL: catalog.URL + "/opds"})
	require.NoError(t, err)
	require.NoError(t, store.ReconcileCatalogueIndex(ctx, owner.ID, connection.ID, []domain.CatalogueIndexEntry{{
		ConnectionID:    connection.ID,
		EntryIdentifier: "add-entry",
		Title:           "Add Entry",
		Author:          "Add Author",
		LanguageTag:     "de",
		EPUBHref:        catalog.URL + "/book.epub",
	}}, time.Now()))
	opdsService := opds.NewService(store, epub.NewService(store), catalog.Client())
	syncService := cataloguesync.NewService(cataloguesync.StoreDependencies{Connections: store, Catalogue: store, Statuses: store}, nil, opdsService, readyGerman())
	recorder := &recordingAnalysis{}
	acquisition := &recordingEPUBAcquisition{}
	deps := storeDependencies(store)
	deps.PushProvenance = store
	h := New(Services{
		Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps,
		OPDS: opdsService, Analysis: recorder, EPUBAcquisition: acquisition, CatalogueSync: syncService,
		Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	cookies, csrf := loginCookies(t, h, owner.Username, "owner-password")
	return catalogueAddFixture{
		store: store, handler: h, owner: owner, cookies: cookies, csrf: csrf,
		connection: connection, analysis: recorder, acquisition: acquisition, requests: requests,
	}
}

func (f catalogueAddFixture) add(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	return perform(t, f.handler, http.MethodPost, "/catalogs/sources/"+f.connection.ID+"/add", url.Values{
		"csrf_token":       {f.csrf},
		"entry_identifier": {"add-entry"},
	}, f.cookies)
}

func (f catalogueAddFixture) ownedBook(t *testing.T) domain.CatalogueEntry {
	t.Helper()
	page, err := f.store.BrowseCatalogueEntries(context.Background(), f.owner.ID, f.connection.ID, domain.CatalogueQuery{})
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
	require.NotEmpty(t, page.Entries[0].BookID, "the added entry has no Book")
	return page.Entries[0]
}

func TestCatalogueAddCreatesToReadBookAndPreparesOnce(t *testing.T) {
	fixture := newCatalogueAddFixture(t)

	added := fixture.add(t)
	require.Equal(t, http.StatusSeeOther, added.Code, added.Body.String())
	location, err := url.Parse(added.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/catalogs", location.Path)
	message := location.Query().Get("message")
	assert.Contains(t, message, "Added “Add Entry” to Reading.")
	assert.Contains(t, message, "Downloading and analyzing the text.")
	assert.Equal(t, "add-entry", location.Query().Get("added_entry"))
	assert.Equal(t, fixture.connection.ID, location.Query().Get("added_connection"))
	assert.Empty(t, fixture.requests.snapshot(), "Add enqueues acquisition without contacting the catalog")
	assert.Equal(t, 1, fixture.acquisition.calls, "Add enqueues one acquisition")

	entry := fixture.ownedBook(t)
	detail, err := fixture.store.GetBookDetail(context.Background(), fixture.owner.ID, entry.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, detail.Disposition)
	assert.Equal(t, "de", detail.Book.LanguageTag)
	assert.Nil(t, detail.Acquired, "the EPUB is acquired by the worker, not Add")
	assert.Zero(t, fixture.analysis.calls, "Add does not submit analysis before the EPUB exists")

	languages, err := fixture.store.ListStudyLanguages(context.Background(), fixture.owner.ID)
	require.NoError(t, err)
	assert.Contains(t, languageTags(languages), "de", "the first Book in a language makes it a study language")

	// The confirmation names the Book, links to Reading, and receives focus
	// after the ordinary POST redirect.
	page := perform(t, fixture.handler, http.MethodGet, added.Header().Get("Location"), nil, fixture.cookies)
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	body := page.Body.String()
	assert.Contains(t, body, `id="catalog-add-confirmation"`)
	assert.Contains(t, body, `autofocus`)
	assert.Contains(t, body, `href="/catalogs/books/`+entry.BookID+`/in-my-books">View in Reading</a>`)
	assert.Contains(t, body, `href="/catalogs/books/`+entry.BookID+`/in-my-books">In Reading</a>`)

	// Replaying Add changes nothing and starts no second job.
	replayed := fixture.add(t)
	require.Equal(t, http.StatusSeeOther, replayed.Code, replayed.Body.String())
	assert.Contains(t, replayed.Header().Get("Location"), url.QueryEscape("“Add Entry” is already in Reading."))
	assert.Equal(t, 1, fixture.acquisition.calls, "a replayed Add starts no duplicate job")
	again := fixture.ownedBook(t)
	assert.Equal(t, entry.BookID, again.BookID, "a replayed Add creates no duplicate Book")

	// Removing the Book, then adding the entry again, restores the same Book as
	// To Read.
	removed := perform(t, fixture.handler, http.MethodPost, "/library/books/"+entry.BookID+"/remove", url.Values{
		"csrf_token": {fixture.csrf},
	}, fixture.cookies)
	require.Equal(t, http.StatusSeeOther, removed.Code, removed.Body.String())
	require.Contains(t, removed.Header().Get("Location"), url.QueryEscape("Removed from Reading."))
	restored := fixture.add(t)
	require.Equal(t, http.StatusSeeOther, restored.Code, restored.Body.String())
	restoredEntry := fixture.ownedBook(t)
	assert.Equal(t, entry.BookID, restoredEntry.BookID, "Add restores the same Book ID")
	restoredDetail, err := fixture.store.GetBookDetail(context.Background(), fixture.owner.ID, entry.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, restoredDetail.Disposition)
	assert.Nil(t, restoredDetail.Acquired, "the restored Book still needs its EPUB")

}

func languageTags(languages []domain.StudyLanguage) []string {
	tags := make([]string, 0, len(languages))
	for _, language := range languages {
		tags = append(tags, language.Language)
	}
	return tags
}

func TestCatalogueAddNeverChangesTheStoredStudyLanguage(t *testing.T) {
	fixture := newCatalogueAddFixture(t)
	ctx := context.Background()
	require.NoError(t, fixture.store.SetActiveStudyLanguage(ctx, fixture.owner.ID, "it"))

	added := fixture.add(t)
	require.Equal(t, http.StatusSeeOther, added.Code, added.Body.String())
	fixture.ownedBook(t)

	stored, err := fixture.store.GetStoredActiveStudyLanguage(ctx, fixture.owner.ID)
	require.NoError(t, err)
	assert.Equal(t, "it", stored, "adding a German Book leaves the study-language context alone (ADR 0129)")
}

// markPushed makes the Book a pushed one with the given title and author, as a
// push from the named Calibre library does.
func (f catalogueAddFixture) markPushed(t *testing.T, bookID, library, title, author string) {
	t.Helper()
	ctx := context.Background()
	created, err := f.store.CreateCalibreLibrary(ctx, f.owner.ID, library, "calibre-"+bookID[:8], "key-hash")
	require.NoError(t, err)
	_, err = f.store.Pool().Exec(ctx, `UPDATE books SET title=$3, author=$4 WHERE owner_id=$1 AND id=$2`, f.owner.ID, bookID, title, author)
	require.NoError(t, err)
	_, err = f.store.Pool().Exec(ctx, `INSERT INTO book_push_provenance(owner_id, book_id, calibre_library_id, pushed_at) VALUES ($1,$2,$3,'2026-03-04T10:00:00Z')`, f.owner.ID, bookID, created.ID)
	require.NoError(t, err)
}

func (f catalogueAddFixture) removeBook(t *testing.T, bookID string) {
	t.Helper()
	require.NoError(t, f.store.RemoveBookFromMyBooks(context.Background(), f.owner.ID, bookID))
}

func TestCatalogueAddKeepsAPushedBooksTitleAndAuthor(t *testing.T) {
	fixture := newCatalogueAddFixture(t)
	ctx := context.Background()
	added, err := fixture.store.AddCatalogueEntry(ctx, fixture.owner.ID, fixture.connection.ID, "add-entry")
	require.NoError(t, err)
	fixture.markPushed(t, added.Book.ID, "Study Calibre", "Pushed Title", "Pushed Author")
	fixture.removeBook(t, added.Book.ID)

	restored := fixture.add(t)
	require.Equal(t, http.StatusSeeOther, restored.Code, restored.Body.String())

	detail, err := fixture.store.GetBookDetail(ctx, fixture.owner.ID, added.Book.ID)
	require.NoError(t, err)
	assert.Equal(t, "Pushed Title", detail.Book.Title)
	assert.Equal(t, "Pushed Author", detail.Book.Author)
	assert.Equal(t, domain.BookDispositionToRead, detail.Disposition, "Add still restores the To Read intent")
}

func TestBookDetailNamesTheCalibreLibraryThatPushedTheBook(t *testing.T) {
	fixture := newCatalogueAddFixture(t)
	ctx := context.Background()
	added, err := fixture.store.AddCatalogueEntry(ctx, fixture.owner.ID, fixture.connection.ID, "add-entry")
	require.NoError(t, err)

	unpushed := perform(t, fixture.handler, http.MethodGet, bookDetailURL(added.Book.ID), nil, fixture.cookies)
	require.Equal(t, http.StatusOK, unpushed.Code, unpushed.Body.String())
	assert.NotContains(t, unpushed.Body.String(), "Pushed from")

	fixture.markPushed(t, added.Book.ID, "Study Calibre", "Pushed Title", "Pushed Author")
	pushed := perform(t, fixture.handler, http.MethodGet, bookDetailURL(added.Book.ID), nil, fixture.cookies)
	require.Equal(t, http.StatusOK, pushed.Code, pushed.Body.String())
	assert.Contains(t, pushed.Body.String(), "<strong>Pushed from</strong> Study Calibre, <time datetime=\"2026-03-04\">March 4, 2026</time>")
}
