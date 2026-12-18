//go:build integration

package webapp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookDetailNamesTheCalibreLibraryThatPushedTheBook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	authService := auth.New(store, time.Hour, time.Now)
	owner := createAccount(t, ctx, store, "pushed-provenance-owner", "owner-password")
	deps := storeDependencies(store)
	deps.PushProvenance = store
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: deps,
		Analysis: &recordingAnalysis{}, Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	cookies, _ := loginCookies(t, h, owner.Username, "owner-password")
	bookID, err := store.ResolveOrCreateBookForAcquisition(ctx, owner.ID, "pushed-provenance-source", "de", "Add Entry")
	require.NoError(t, err)

	unpushed := perform(t, h, http.MethodGet, bookDetailURL(bookID), nil, cookies)
	require.Equal(t, http.StatusOK, unpushed.Code, unpushed.Body.String())
	assert.NotContains(t, unpushed.Body.String(), "Pushed from")

	created, err := store.CreateCalibreLibrary(ctx, owner.ID, "Study Calibre", "calibre-"+bookID[:8], "key-hash")
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `UPDATE books SET title=$3, author=$4 WHERE owner_id=$1 AND id=$2`, owner.ID, bookID, "Pushed Title", "Pushed Author")
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO book_push_provenance(owner_id, book_id, calibre_library_id, pushed_at) VALUES ($1,$2,$3,'2026-03-04T10:00:00Z')`, owner.ID, bookID, created.ID)
	require.NoError(t, err)
	pushed := perform(t, h, http.MethodGet, bookDetailURL(bookID), nil, cookies)
	require.Equal(t, http.StatusOK, pushed.Code, pushed.Body.String())
	assert.Contains(t, pushed.Body.String(), "Pushed from Study Calibre on <time datetime=\"2026-03-04\">March 4, 2026</time>")
}
