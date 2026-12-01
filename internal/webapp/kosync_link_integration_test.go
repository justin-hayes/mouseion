//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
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

// TestAKosyncPushLinksItsDocumentToTheBookAndShowsTheDevicePosition runs
// KOReader's own requests against a real server and database: a push for a
// digest one of the learner's Books carries links it and the Book shows where
// the Device left off.
func TestAKosyncPushLinksItsDocumentToTheBookAndShowsTheDevicePosition(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "kosync-link-secret-0123456789abcdef")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	authService := auth.New(store, time.Hour)
	devices := auth.NewDeviceService(store)
	alice := createAccount(t, ctx, store, "link-alice", "alice-password")
	bob := createAccount(t, ctx, store, "link-bob", "bob-password")
	deps := storeDependencies(store)
	deps.Devices = devices
	deps.CalibreLibraries = auth.NewCalibreService(store)
	web := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps, CatalogueSync: fixtures.NewCatalogueSync(fixtures.NewStore()), SessionLifetime: time.Hour})
	h := http.NewServeMux()
	h.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(devices, store))
	h.Handle("/", web)
	aliceCookies, aliceCSRF := loginCookies(t, h, alice.Username, "alice-password")

	seed := func(owner, key string) domain.Book {
		t.Helper()
		book, source, _ := seedAnalyzedBookIn(t, ctx, store, "de", owner, key, "Link "+key, []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 3}})
		require.NoError(t, store.SetBookDisposition(ctx, owner, book.ID, domain.BookDispositionToRead))
		require.NoError(t, store.FillContentRevisionDocumentDigest(ctx, owner, source.ContentRevisionID, kosyncDocument, domain.DocumentDigestOriginCatalogFile))
		return book
	}
	book := seed(alice.ID, "alice-book")
	bobBook := seed(bob.ID, "bob-book")

	body := perform(t, h, http.MethodPost, "/devices", url.Values{"csrf_token": {aliceCSRF}, "name": {"Palma"}}, aliceCookies).Body.String()
	username := regexp.MustCompile(`id="device-username">([^<]+)<`).FindStringSubmatch(body)[1]
	key := auth.DeviceKey(regexp.MustCompile(`id="device-password">([^<]+)<`).FindStringSubmatch(body)[1])
	push := func(progress, percentage string) {
		t.Helper()
		response := kosyncRequest(t, h, http.MethodPut, "/kosync/syncs/progress", username, key, kosyncPushBody(progress, percentage, "PocketBook", "PB-1"))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	}

	before := getAs(t, h, bookDetailURL(book.ID), aliceCookies).Body.String()
	require.Contains(t, before, "No position yet")
	assert.NotContains(t, before, "Document links")

	push("/body/DocFragment[3]/body/p.0", "0.4")

	t.Run("the Book shows the Device position and its Document link", func(t *testing.T) {
		page := getAs(t, h, bookDetailURL(book.ID), aliceCookies).Body.String()
		assert.Contains(t, page, "<strong>40%</strong>")
		assert.Regexp(t, `from Palma, <time datetime="[^"]+" title="[^"]+">just now</time>`, page)
		assert.NotContains(t, page, "entered by you")
		assert.NotContains(t, page, "Undo last entry", "a device report cannot be undone")
		assert.Contains(t, page, "Document links")
		assert.Contains(t, page, `data-document-link="`+kosyncDocument+`"`)
		assert.Contains(t, page, "linked automatically")
		assert.NotContains(t, page, "linked by you")
	})

	t.Run("a later push within the window replaces the report and the learner's own entry keeps its Undo", func(t *testing.T) {
		push("/body/DocFragment[5]/body/p.0", "0.6")
		assert.Contains(t, getAs(t, h, bookDetailURL(book.ID), aliceCookies).Body.String(), "<strong>60%</strong>")
		reports := func() int {
			var n int
			require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2 AND source='progress_sync'`, alice.ID, book.ID).Scan(&n))
			return n
		}
		assert.Equal(t, 1, reports(), "the second push thinned the first away")
		var stored []string
		rows, err := store.Pool().Query(ctx, `SELECT progress FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2 AND source='progress_sync' ORDER BY id`, alice.ID, book.ID)
		require.NoError(t, err)
		for rows.Next() {
			var progress string
			require.NoError(t, rows.Scan(&progress))
			stored = append(stored, progress)
		}
		require.NoError(t, rows.Err())
		assert.Equal(t, []string{"/body/DocFragment[5]/body/p.0"}, stored, "the report keeps KOReader's progress string")

		form := url.Values{"csrf_token": {aliceCSRF}, "return_to": {bookDetailURL(book.ID)}, "percent": {"10"}}
		require.Equal(t, http.StatusSeeOther, perform(t, h, http.MethodPost, readingPositionURL(book.ID), form, aliceCookies).Code)
		page := getAs(t, h, bookDetailURL(book.ID), aliceCookies).Body.String()
		assert.Contains(t, page, "entered by you")
		assert.Contains(t, page, "Undo last entry")
		pulled := kosyncRequest(t, h, http.MethodGet, "/kosync/syncs/progress/"+kosyncDocument, username, key, "")
		require.Equal(t, http.StatusOK, pulled.Code)
		assert.JSONEq(t, `{"document":"`+kosyncDocument+`","percentage":0.6,"progress":"/body/DocFragment[5]/body/p.0","device":"PocketBook","device_id":"PB-1","timestamp":`+strconv.FormatInt(lastPushUnix(t, ctx, store, alice.ID), 10)+`}`, pulled.Body.String(), "GET returns the push, never the newer manual entry")
		require.Equal(t, http.StatusSeeOther, perform(t, h, http.MethodPost, withdrawReadingPositionURL(book.ID), url.Values{"csrf_token": {aliceCSRF}}, aliceCookies).Code)
		assert.Contains(t, getAs(t, h, bookDetailURL(book.ID), aliceCookies).Body.String(), "from Palma", "undoing the entry returns to the device report")
		assert.Equal(t, 1, reports(), "undo deleted only the manual entry")
	})

	t.Run("removing the Book keeps its links and reports, and later pushes still reach it", func(t *testing.T) {
		removed := perform(t, h, http.MethodPost, "/library/books/"+book.ID+"/remove", url.Values{"csrf_token": {aliceCSRF}}, aliceCookies)
		require.Equal(t, http.StatusSeeOther, removed.Code)
		push("/body/DocFragment[7]/body/p.0", "0.7")
		var links, reports int
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM document_links WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&links))
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&reports))
		assert.Equal(t, 1, links)
		assert.Equal(t, 1, reports, "the push replaced the Device's report")
		var progress string
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT progress FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2`, alice.ID, book.ID).Scan(&progress))
		assert.Equal(t, "/body/DocFragment[7]/body/p.0", progress, "the push reached the removed Book")
	})

	t.Run("a digest only the revision's set accepts links its Book automatically", func(t *testing.T) {
		const setOnly = "fedcba9876543210fedcba9876543210"
		setBook, setSource, _ := seedAnalyzedBookIn(t, ctx, store, "de", alice.ID, "alice-set-book", "Link set", []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 3}})
		_, err := store.Pool().Exec(ctx, `INSERT INTO source_content_revision_document_digests (owner_id, revision_id, document_digest, origin) VALUES ($1, $2, $3, 'library_file')`, alice.ID, setSource.ContentRevisionID, setOnly)
		require.NoError(t, err)
		var column *string
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT document_digest FROM source_content_revisions WHERE owner_id=$1 AND revision_id=$2`, alice.ID, setSource.ContentRevisionID).Scan(&column))
		require.Nil(t, column, "the revision's own column stays empty")

		body := `{"document":"` + setOnly + `","progress":"/body/DocFragment[2]/body/p.0","percentage":0.2,"device":"PocketBook","device_id":"PB-1"}`
		require.Equal(t, http.StatusOK, kosyncRequest(t, h, http.MethodPut, "/kosync/syncs/progress", username, key, body).Code)
		var linked int
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM document_links WHERE owner_id=$1 AND book_id=$2 AND document_digest=$3`, alice.ID, setBook.ID, setOnly).Scan(&linked))
		assert.Equal(t, 1, linked)
	})

	t.Run("another learner's Book and links are untouched", func(t *testing.T) {
		var links, reports int
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM document_links WHERE owner_id=$1`, bob.ID).Scan(&links))
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2`, bob.ID, bobBook.ID).Scan(&reports))
		assert.Zero(t, links)
		assert.Zero(t, reports)
	})
}

func lastPushUnix(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner string) int64 {
	t.Helper()
	var at time.Time
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT pushed_at FROM kosync_documents WHERE owner_id=$1 AND document_digest=$2`, owner, kosyncDocument).Scan(&at))
	return at.Unix()
}

func TestPositionAgeReadsAsTimeSinceTheReport(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		ago  time.Duration
		want string
	}{
		{30 * time.Second, "just now"}, {-time.Minute, "just now"}, {time.Minute, "1 minute ago"}, {59 * time.Minute, "59 minutes ago"},
		{time.Hour, "1 hour ago"}, {5 * time.Hour, "5 hours ago"}, {24 * time.Hour, "1 day ago"}, {6 * 24 * time.Hour, "6 days ago"},
		{8 * 24 * time.Hour, "November 21, 2026"},
	} {
		assert.Equal(t, tc.want, positionAge(now.Add(-tc.ago), now), tc.ago.String())
	}
}
