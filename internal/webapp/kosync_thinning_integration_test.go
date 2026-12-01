//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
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

// TestKosyncPushesWithinFiveMinutesLeaveOneReport runs KOReader's own requests
// against a real server and database: a reading session's pushes leave one
// report holding the last, KOReader pulls the last push, and a push after the
// window adds a second report.
func TestKosyncPushesWithinFiveMinutesLeaveOneReport(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "kosync-thin-secret-0123456789abcdef")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	authService := auth.New(store, time.Hour)
	devices := auth.NewDeviceService(store)
	alice := createAccount(t, ctx, store, "thin-alice", "alice-password")
	deps := storeDependencies(store)
	deps.Devices = devices
	deps.CalibreLibraries = auth.NewCalibreService(store)
	web := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps, CatalogueSync: fixtures.NewCatalogueSync(fixtures.NewStore()), SessionLifetime: time.Hour})
	h := http.NewServeMux()
	h.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(devices, store))
	h.Handle("/", web)
	cookies, csrf := loginCookies(t, h, alice.Username, "alice-password")

	book, source, _ := seedAnalyzedBookIn(t, ctx, store, "de", alice.ID, "thin-book", "Thin", []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 3}})
	require.NoError(t, store.SetBookDisposition(ctx, alice.ID, book.ID, domain.BookDispositionToRead))
	require.NoError(t, store.FillContentRevisionDocumentDigest(ctx, alice.ID, source.ContentRevisionID, kosyncDocument, domain.DocumentDigestOriginCatalogFile))

	body := perform(t, h, http.MethodPost, "/devices", url.Values{"csrf_token": {csrf}, "name": {"Palma"}}, cookies).Body.String()
	username := regexp.MustCompile(`id="device-username">([^<]+)<`).FindStringSubmatch(body)[1]
	key := auth.DeviceKey(regexp.MustCompile(`id="device-password">([^<]+)<`).FindStringSubmatch(body)[1])
	push := func(progress, percentage string) {
		t.Helper()
		response := kosyncRequest(t, h, http.MethodPut, "/kosync/syncs/progress", username, key, kosyncPushBody(progress, percentage, "PocketBook", "PB-1"))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	}
	progresses := func() []string {
		t.Helper()
		rows, err := store.Pool().Query(ctx, `SELECT progress FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2 AND source='progress_sync' ORDER BY id`, alice.ID, book.ID)
		require.NoError(t, err)
		defer rows.Close()
		var stored []string
		for rows.Next() {
			var progress string
			require.NoError(t, rows.Scan(&progress))
			stored = append(stored, progress)
		}
		require.NoError(t, rows.Err())
		return stored
	}

	push("first", "0.1")
	push("second", "0.2")
	push("third", "0.3")
	assert.Equal(t, []string{"third"}, progresses(), "one report holds the last push")
	assert.Contains(t, getAs(t, h, bookDetailURL(book.ID), cookies).Body.String(), "<strong>30%</strong>")
	pulled := kosyncRequest(t, h, http.MethodGet, "/kosync/syncs/progress/"+kosyncDocument, username, key, "")
	require.Equal(t, http.StatusOK, pulled.Code)
	assert.Contains(t, pulled.Body.String(), `"progress":"third"`)

	// Six minutes pass: the stored push and its report age past the window.
	_, err = store.Pool().Exec(ctx, `UPDATE reading_position_reports SET recorded_at = recorded_at - interval '6 minutes' WHERE owner_id=$1`, alice.ID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `UPDATE kosync_documents SET pushed_at = pushed_at - interval '6 minutes' WHERE owner_id=$1`, alice.ID)
	require.NoError(t, err)
	push("fourth", "0.4")
	assert.Equal(t, []string{"third", "fourth"}, progresses(), "a push after the window adds a second report")
	assert.Contains(t, getAs(t, h, bookDetailURL(book.ID), cookies).Body.String(), "<strong>40%</strong>")
}
