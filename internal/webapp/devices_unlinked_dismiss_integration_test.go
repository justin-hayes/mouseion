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
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDismissingAnUnlinkedDocumentHidesItAndKeepsKOReaderSyncing dismisses an
// Unlinked document and checks KOReader's own requests still work: a later
// push is accepted, reads back, and neither links nor reports.
func TestDismissingAnUnlinkedDocumentHidesItAndKeepsKOReaderSyncing(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	authService := auth.New(store, time.Hour, time.Now)
	devices := auth.NewDeviceService(store, time.Now)
	alice := createAccount(t, ctx, store, "dismiss-alice", "alice-password")
	bob := createAccount(t, ctx, store, "dismiss-bob", "bob-password")
	lemmas := []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}}
	book, source, _ := seedAnalyzedBookIn(t, ctx, store, "de", alice.ID, "dismiss-alice-book", "Alices Buch", lemmas)
	deps := storeDependencies(store)
	deps.Devices = devices
	deps.CalibreLibraries = auth.NewCalibreService(store, time.Now)
	web := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: deps, SessionLifetime: time.Hour})
	h := http.NewServeMux()
	h.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(devices, store, time.Now))
	h.Handle("/", web)
	aliceCookies, aliceCSRF := loginCookies(t, h, alice.Username, "alice-password")
	bobCookies, bobCSRF := loginCookies(t, h, bob.Username, "bob-password")

	credential, err := devices.IssueDevice(ctx, alice.ID, "Palma")
	require.NoError(t, err)
	user, key := credential.Device.Username, auth.DeviceKey(credential.Password)
	push := func(progress, percentage string) {
		t.Helper()
		response := kosyncRequest(t, h, http.MethodPut, "/kosync/syncs/progress", user, key, kosyncPushBody(progress, percentage, "PocketBook", "PB-1"))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	}
	dismiss := func(csrf string, cookies []*http.Cookie) int {
		form := url.Values{}
		if csrf != "" {
			form.Set("csrf_token", csrf)
		}
		return perform(t, h, http.MethodPost, "/devices/documents/"+kosyncDocument+"/dismiss", form, cookies).Code
	}
	push("/body/p.0", "0.3")
	require.Contains(t, getAs(t, h, "/devices", aliceCookies).Body.String(), `data-unlinked-document="`+kosyncDocument+`"`)

	assert.Equal(t, http.StatusForbidden, dismiss("", aliceCookies), "no CSRF token")
	assert.Equal(t, http.StatusNotFound, dismiss(bobCSRF, bobCookies), "another learner's document")
	require.Contains(t, getAs(t, h, "/devices", aliceCookies).Body.String(), `data-unlinked-document="`+kosyncDocument+`"`, "refusals dismiss nothing")

	response := perform(t, h, http.MethodPost, "/devices/documents/"+kosyncDocument+"/dismiss",
		url.Values{"csrf_token": {aliceCSRF}, "documents": {documentsTabUnlinked}}, aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	assert.Equal(t, "/devices?documents=unlinked&notice="+documentDismissedNoticeKey, response.Header().Get("Location"))
	page := getAs(t, h, response.Header().Get("Location"), aliceCookies).Body.String()
	assert.Contains(t, page, documentDismissedNotice)
	assert.NotContains(t, page, `data-unlinked-document=`)
	assert.Equal(t, http.StatusNotFound, dismiss(aliceCSRF, aliceCookies), "a dismissed document is not dismissed again")

	// The Book comes to carry the digest; KOReader keeps pushing and pulling.
	require.NoError(t, store.FillContentRevisionDocumentDigest(ctx, alice.ID, source.ContentRevisionID, kosyncDocument, domain.DocumentDigestOriginCatalogFile))
	push("/body/p.9", "0.8")
	pulled := kosyncRequest(t, h, http.MethodGet, "/kosync/syncs/progress/"+kosyncDocument, user, key, "")
	require.Equal(t, http.StatusOK, pulled.Code)
	assert.Contains(t, pulled.Body.String(), `"percentage":0.8`)
	assert.Contains(t, pulled.Body.String(), `"progress":"/body/p.9"`)

	var reports, links int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_position_reports WHERE owner_id=$1`, alice.ID).Scan(&reports))
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM document_links WHERE owner_id=$1`, alice.ID).Scan(&links))
	assert.Zero(t, reports, "a dismissed document reports no position")
	assert.Zero(t, links, "a dismissed document is never linked")
	assert.Contains(t, getAs(t, h, bookDetailURL(book.ID), aliceCookies).Body.String(), "No position yet")
}
