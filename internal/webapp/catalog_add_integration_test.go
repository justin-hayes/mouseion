//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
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
