//go:build integration

package readingfeed_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/readingfeed"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
)

// atomFeed is what an OPDS client reads from the feed.
type atomFeed struct {
	ID      string `xml:"id"`
	Title   string `xml:"title"`
	Updated string `xml:"updated"`
	Links   []struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
		Type string `xml:"type,attr"`
	} `xml:"link"`
	Entries []struct {
		ID       string `xml:"id"`
		Title    string `xml:"title"`
		Updated  string `xml:"updated"`
		Author   string `xml:"author>name"`
		Language string `xml:"http://purl.org/dc/terms/ language"`
		Content  string `xml:"content"`
		Links    []struct {
			Rel    string `xml:"rel,attr"`
			Href   string `xml:"href,attr"`
			Type   string `xml:"type,attr"`
			Length string `xml:"length,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

func (f atomFeed) link(rel string) string {
	for _, l := range f.Links {
		if l.Rel == rel {
			return l.Href
		}
	}
	return ""
}

func (f atomFeed) titles() []string {
	var titles []string
	for _, e := range f.Entries {
		titles = append(titles, e.Title)
	}
	return titles
}

type fixture struct {
	t       *testing.T
	ctx     context.Context
	store   *persistence.PostgresStore
	files   libraryfile.Dir
	handler http.Handler
	devices *auth.DeviceService
	library auth.CalibreCredential
	libs    map[string]string
	owner   string
	device  auth.DeviceCredential
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("MOUSEION_SECRET", "reading-feed-integration-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	owner, err := store.CreateUser(ctx, "feed-alice", false)
	require.NoError(t, err)
	devices := auth.NewDeviceService(store)
	device, err := devices.IssueDevice(ctx, owner.ID, "Palma")
	require.NoError(t, err)
	library, err := auth.NewCalibreService(store).IssueCalibreLibrary(ctx, owner.ID, "Shelf")
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `ALTER TABLE library_files DROP CONSTRAINT library_files_revision_fkey`)
	require.NoError(t, err)
	files := libraryfile.NewDir(t.TempDir())
	return &fixture{
		t: t, ctx: ctx, store: store, files: files, devices: devices, library: library, owner: owner.ID, device: device,
		handler: webauth.RequireDeviceBasic(devices, readingfeed.New(store, files)),
		libs:    map[string]string{owner.ID: library.Library.ID},
	}
}

type bookSpec struct {
	title, author, language string
	disposition             string // "to_read", "inbox", or "" for none
	current                 string // language it is the Current reading of, or ""
	file                    string // "current", "pending", "both" or ""
	classical, removed      bool
}

func (f *fixture) libraryOf(owner string) string {
	if id, ok := f.libs[owner]; ok {
		return id
	}
	credential, err := auth.NewCalibreService(f.store).IssueCalibreLibrary(f.ctx, owner, "Other shelf")
	require.NoError(f.t, err)
	f.libs[owner] = credential.Library.ID
	return credential.Library.ID
}

// seed inserts a Book and, as asked, its Library files, returning its id and
// the content of its current file.
func (f *fixture) seed(owner string, spec bookSpec) (string, []byte) {
	f.t.Helper()
	exec := func(sql string, args ...any) {
		_, err := f.store.Pool().Exec(f.ctx, sql, args...)
		require.NoError(f.t, err, sql)
	}
	var id string
	require.NoError(f.t, f.store.Pool().QueryRow(f.ctx, `INSERT INTO books(owner_id, title, author, metadata_provenance, language_state, language_tag)
		VALUES ($1, $2, $3, 'catalog_sync', 'chosen', $4) RETURNING id::text`, owner, spec.title, spec.author, spec.language).Scan(&id))
	if spec.removed {
		exec(`INSERT INTO book_membership(owner_id, book_id, state, removed_at) VALUES ($1, $2, 'removed', now())`, owner, id)
	} else {
		exec(`INSERT INTO book_membership(owner_id, book_id, state, activated_at) VALUES ($1, $2, 'active', now())`, owner, id)
	}
	if spec.disposition != "" {
		exec(`INSERT INTO book_dispositions(owner_id, book_id, disposition) VALUES ($1, $2, $3)`, owner, id, spec.disposition)
	}
	if spec.current != "" {
		exec(`INSERT INTO primary_goals(owner_id, book_id, language) VALUES ($1, $2, $3)`, owner, id, spec.current)
	}
	if spec.classical {
		exec(`ALTER TABLE book_reading_units DROP CONSTRAINT IF EXISTS book_reading_units_reading_unit_id_fkey`)
		exec(`INSERT INTO book_reading_units(owner_id, book_id, reading_unit_id) VALUES ($1, $2, gen_random_uuid())`, owner, id)
	}
	var current []byte
	for _, state := range map[string][]string{"current": {"current"}, "pending": {"pending"}, "both": {"pending", "current"}}[spec.file] {
		content := []byte(fmt.Sprintf("epub bytes of %s %s %s", spec.title, state, id))
		sum := sha256.Sum256(content)
		sha := hex.EncodeToString(sum[:])
		source := f.t.TempDir() + "/source.epub"
		require.NoError(f.t, os.WriteFile(source, content, 0o600))
		require.NoError(f.t, f.files.Keep(source, sha))
		revision := "NULL"
		if state == "current" {
			revision = "gen_random_uuid()"
			current = content
		}
		exec(`INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, calibre_library_id, content_revision_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, `+revision+`)`, owner, id, state, sha, download.PartialMD5Of(content), len(content), f.libraryOf(owner))
	}
	return id, current
}

func (f *fixture) get(path, user, password string) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequestWithContext(f.ctx, http.MethodGet, path, nil)
	if user != "" {
		r.SetBasicAuth(user, password)
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	return w
}

func (f *fixture) as(path string) *httptest.ResponseRecorder {
	return f.get(path, f.device.Device.Username, f.device.Password)
}

func (f *fixture) feed(path string) atomFeed {
	f.t.Helper()
	w := f.as(path)
	require.Equal(f.t, http.StatusOK, w.Code, path)
	var feed atomFeed
	require.NoError(f.t, xml.Unmarshal(w.Body.Bytes(), &feed))
	return feed
}

func TestDeviceCredentialsAuthenticateAndEverythingElseGetsAChallenge(t *testing.T) {
	f := newFixture(t)
	assert.Equal(t, http.StatusOK, f.as("/opds").Code)
	device, err := f.store.DeviceByUsername(f.ctx, f.device.Device.Username)
	require.NoError(t, err)
	require.NotNil(t, device.Device.LastSeenAt, "last seen is recorded")

	session := httptest.NewRequestWithContext(f.ctx, http.MethodGet, "/opds", nil)
	session.AddCookie(&http.Cookie{Name: webauth.CookieName, Value: "any-session"}) //nolint:gosec // a request cookie, as a browser sends it
	sessionResponse := httptest.NewRecorder()
	f.handler.ServeHTTP(sessionResponse, session)

	require.NoError(t, f.devices.RevokeDevice(f.ctx, f.owner, f.device.Device.ID))
	for name, w := range map[string]*httptest.ResponseRecorder{
		"wrong password":      f.get("/opds", f.device.Device.Username, "wrong"),
		"revoked":             f.as("/opds"),
		"calibre credential":  f.get("/opds", f.library.Library.Username, f.library.Password),
		"session cookie only": sessionResponse,
		"no credentials":      f.get("/opds", "", ""),
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, http.StatusUnauthorized, w.Code)
			require.Equal(t, `Basic realm="Mouseion"`, w.Header().Get("WWW-Authenticate"))
		})
	}
}

func TestRootServesAtBothPathsAsOneAcquisitionFeed(t *testing.T) {
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Faust", author: "Goethe", language: "de", disposition: "to_read", file: "current"})
	for _, path := range []string{"/opds", "/opds/"} {
		w := f.as(path)
		require.Equal(t, http.StatusOK, w.Code, path)
		assert.Equal(t, "application/atom+xml;profile=opds-catalog;kind=acquisition", w.Header().Get("Content-Type"))
		var feed atomFeed
		require.NoError(t, xml.Unmarshal(w.Body.Bytes(), &feed))
		assert.Equal(t, "/opds", feed.link("self"))
		assert.Equal(t, "/opds", feed.link("start"))
		require.Len(t, feed.Entries, 1)
		assert.Equal(t, "Faust", feed.Entries[0].Title)
		for _, l := range feed.Entries[0].Links {
			assert.NotEqual(t, "subsection", l.Rel)
		}
		assert.Contains(t, feed.Entries[0].Links[0].Href, id)
	}
	assert.Equal(t, http.StatusNotFound, f.as("/opds/nowhere").Code)
}

func TestRootListsToReadCurrentlyReadingAndReadBooksAcrossLanguages(t *testing.T) {
	f := newFixture(t)
	other, err := f.store.CreateUser(f.ctx, "feed-carol", false)
	require.NoError(t, err)
	f.seed(f.owner, bookSpec{title: "To Read DE", language: "de", disposition: "to_read", file: "current"})
	f.seed(f.owner, bookSpec{title: "Current IT", language: "it", disposition: "inbox", current: "it", file: "current"})
	read, _ := f.seed(f.owner, bookSpec{title: "Read EL", language: "el", disposition: "inbox", file: "current"})
	f.finished(f.owner, read, "el")
	f.seed(f.owner, bookSpec{title: "Inbox", language: "de", disposition: "inbox", file: "current"})
	f.seed(f.owner, bookSpec{title: "No disposition", language: "de", file: "current"})
	f.seed(f.owner, bookSpec{title: "No file", language: "de", disposition: "to_read"})
	f.seed(f.owner, bookSpec{title: "Pending only", language: "de", disposition: "to_read", file: "pending"})
	f.seed(f.owner, bookSpec{title: "Classical", language: "el", disposition: "to_read", file: "current", classical: true})
	f.seed(f.owner, bookSpec{title: "Removed", language: "de", disposition: "to_read", file: "current", removed: true})
	f.seed(other.ID, bookSpec{title: "Someone else", language: "de", disposition: "to_read", file: "current"})

	var titles []string
	for _, e := range f.feed("/opds").Entries {
		titles = append(titles, e.Title)
	}
	assert.ElementsMatch(t, []string{"To Read DE", "Current IT", "Read EL"}, titles)
}

func TestRootOrdersByJoinTimeNewestFirstAndStampsEntriesWithIt(t *testing.T) {
	f := newFixture(t)
	set := func(id, activated, received string) {
		f.t.Helper()
		_, err := f.store.Pool().Exec(f.ctx, `UPDATE book_membership SET activated_at = $3::timestamptz WHERE owner_id = $1 AND book_id = $2`, f.owner, id, activated)
		require.NoError(t, err)
		_, err = f.store.Pool().Exec(f.ctx, `UPDATE library_files SET received_at = $3::timestamptz WHERE owner_id = $1 AND book_id = $2`, f.owner, id, received)
		require.NoError(t, err)
	}
	spec := func(title string) bookSpec {
		return bookSpec{title: title, language: "de", disposition: "to_read", file: "current"}
	}
	// Joined when the later of membership and file arrived.
	oldFileLateMember, _ := f.seed(f.owner, spec("Late member"))
	set(oldFileLateMember, "2026-03-10T00:00:00Z", "2026-01-01T00:00:00Z")
	lateFileOldMember, _ := f.seed(f.owner, spec("Late file"))
	set(lateFileOldMember, "2026-01-01T00:00:00Z", "2026-02-01T00:00:00Z")
	oldest, _ := f.seed(f.owner, spec("Oldest"))
	set(oldest, "2026-01-05T00:00:00Z", "2026-01-06T00:00:00Z")
	// Equal join times fall back to Book id, newest first.
	tieA, _ := f.seed(f.owner, spec("Tie A"))
	set(tieA, "2026-02-15T00:00:00Z", "2026-02-15T00:00:00Z")
	tieB, _ := f.seed(f.owner, spec("Tie B"))
	set(tieB, "2026-02-15T00:00:00Z", "2026-02-15T00:00:00Z")
	// A membership with no activation time falls back to its creation time.
	_, err := f.store.Pool().Exec(f.ctx, `UPDATE book_membership SET activated_at = NULL, created_at = '2026-02-20T00:00:00Z' WHERE owner_id = $1 AND book_id = $2`, f.owner, oldest)
	require.NoError(t, err)
	_, err = f.store.Pool().Exec(f.ctx, `UPDATE library_files SET received_at = '2026-01-01T00:00:00Z' WHERE owner_id = $1 AND book_id = $2`, f.owner, oldest)
	require.NoError(t, err)

	feed := f.feed("/opds")
	var titles, updated []string
	for _, e := range feed.Entries {
		titles = append(titles, e.Title)
		updated = append(updated, e.Updated)
	}
	first, second := "Tie A", "Tie B"
	if tieB > tieA {
		first, second = second, first
	}
	assert.Equal(t, []string{"Late member", "Oldest", first, second, "Late file"}, titles)
	assert.Equal(t, []string{
		"2026-03-10T00:00:00Z", "2026-02-20T00:00:00Z", "2026-02-15T00:00:00Z", "2026-02-15T00:00:00Z", "2026-02-01T00:00:00Z",
	}, updated)
	assert.Equal(t, "2026-03-10T00:00:00Z", feed.Updated)
}

func TestRootPagesAcrossMoreThanFiftyBooks(t *testing.T) {
	f := newFixture(t)
	for i := range 51 {
		f.seed(f.owner, bookSpec{title: fmt.Sprintf("Book %02d", i), language: "de", disposition: "to_read", file: "current"})
	}
	first := f.feed("/opds")
	assert.Len(t, first.Entries, 50)
	assert.Equal(t, "/opds?page=2", first.link("next"))
	second := f.feed("/opds?page=2")
	require.Len(t, second.Entries, 1)
	assert.Equal(t, "Book 00", second.Entries[0].Title, "the earliest join is last")
	assert.Equal(t, "/opds", second.link("previous"))
	assert.Empty(t, second.link("next"))
	assert.Equal(t, http.StatusNotFound, f.as("/opds?page=3").Code)
}

func TestToReadListsCurrentReadingsByLanguageThenTitleOrder(t *testing.T) {
	f := newFixture(t)
	f.seed(f.owner, bookSpec{title: "Zebra", language: "de", disposition: "to_read", file: "current"})
	f.seed(f.owner, bookSpec{title: "apple", language: "de", disposition: "to_read", file: "current"})
	f.seed(f.owner, bookSpec{title: "Mango Italiano", language: "it", disposition: "to_read", current: "it", file: "current"})
	f.seed(f.owner, bookSpec{title: "Zeit", language: "de", disposition: "inbox", current: "de", file: "current"})
	f.seed(f.owner, bookSpec{title: "Banana", language: "it", disposition: "to_read", file: "current"})

	feed := f.feed("/opds/to-read")

	assert.Equal(t, []string{"Zeit", "Mango Italiano", "apple", "Banana", "Zebra"}, feed.titles())
	assert.Equal(t, "/opds", feed.link("up"))
	assert.Empty(t, feed.link("next"))
}

func TestToReadEntryDescribesTheBookAndItsFile(t *testing.T) {
	f := newFixture(t)
	id, content := f.seed(f.owner, bookSpec{title: "Faust", author: "Goethe", language: "de", disposition: "to_read", file: "current"})

	feed := f.feed("/opds/to-read")

	require.Len(t, feed.Entries, 1)
	entry := feed.Entries[0]
	assert.Equal(t, "urn:uuid:"+id, entry.ID)
	assert.Equal(t, "Goethe", entry.Author)
	assert.Equal(t, "de", entry.Language)
	assert.NotEmpty(t, entry.Updated)
	require.Len(t, entry.Links, 1)
	assert.Equal(t, "http://opds-spec.org/acquisition", entry.Links[0].Rel)
	assert.Equal(t, "application/epub+zip", entry.Links[0].Type)
	assert.Equal(t, strconv.Itoa(len(content)), entry.Links[0].Length)
	assert.Equal(t, "/opds/books/"+id+"/file", entry.Links[0].Href)
	assert.Equal(t, "application/atom+xml;profile=opds-catalog;kind=acquisition", f.as("/opds/to-read").Header().Get("Content-Type"))
}

func TestToReadPagesAcrossMoreThanFiftyBooks(t *testing.T) {
	f := newFixture(t)
	for i := range 60 {
		f.seed(f.owner, bookSpec{title: fmt.Sprintf("Book %02d", i), language: "de", disposition: "to_read", file: "current"})
	}

	first := f.feed("/opds/to-read")
	require.Len(t, first.Entries, 50)
	assert.Empty(t, first.link("previous"))
	require.NotEmpty(t, first.link("next"))
	second := f.feed(first.link("next"))

	require.Len(t, second.Entries, 10)
	assert.Equal(t, "Book 50", second.Entries[0].Title)
	assert.Equal(t, "/opds/to-read", second.link("previous"))
	assert.Empty(t, second.link("next"))
	assert.Equal(t, http.StatusNotFound, f.as("/opds/to-read?page=3").Code)
	assert.Equal(t, http.StatusNotFound, f.as("/opds/to-read?page=x").Code)
	assert.Equal(t, http.StatusNotFound, f.as("/opds/to-read?page=50000000").Code)
}

func TestOnlyReadingBooksWithACurrentFileAreListedAndServed(t *testing.T) {
	f := newFixture(t)
	other, err := f.store.CreateUser(f.ctx, "feed-bob", false)
	require.NoError(t, err)
	listed, _ := f.seed(f.owner, bookSpec{title: "Listed", language: "de", disposition: "to_read", file: "both"})
	hidden := map[string]string{}
	hidden["no file"], _ = f.seed(f.owner, bookSpec{title: "No file", language: "de", disposition: "to_read"})
	hidden["pending only"], _ = f.seed(f.owner, bookSpec{title: "Pending only", language: "de", disposition: "to_read", file: "pending"})
	hidden["classical"], _ = f.seed(f.owner, bookSpec{title: "Classical", language: "grc", disposition: "to_read", file: "current", classical: true})
	hidden["read"], _ = f.seed(f.owner, bookSpec{title: "Read", language: "de", disposition: "inbox", file: "current"})
	hidden["removed"], _ = f.seed(f.owner, bookSpec{title: "Removed", language: "de", disposition: "to_read", file: "current", removed: true})
	hidden["another learner"], _ = f.seed(other.ID, bookSpec{title: "Bob's", language: "de", disposition: "to_read", file: "current"})

	assert.Equal(t, []string{"Listed"}, f.feed("/opds/to-read").titles())
	assert.Equal(t, http.StatusOK, f.as("/opds/books/"+listed+"/file").Code)
	for name, id := range hidden {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, http.StatusNotFound, f.as("/opds/books/"+id+"/file").Code)
		})
	}
	assert.Equal(t, http.StatusNotFound, f.as("/opds/books/not-a-uuid/file").Code)
	post := httptest.NewRequestWithContext(f.ctx, http.MethodPost, "/opds/to-read", nil)
	post.SetBasicAuth(f.device.Device.Username, f.device.Password)
	postResponse := httptest.NewRecorder()
	f.handler.ServeHTTP(postResponse, post)
	assert.Equal(t, http.StatusNotFound, postResponse.Code)
}

func TestFileDownloadStreamsTheCurrentFileUnchanged(t *testing.T) {
	f := newFixture(t)
	id, content := f.seed(f.owner, bookSpec{title: `Faust: Part/1 "Der Tragödie"`, author: "Johann Wolfgang von Goethe", language: "de", disposition: "to_read", file: "both"})

	w := f.as("/opds/books/" + id + "/file")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, content, w.Body.Bytes(), "the current file, not the pending one")
	var digest string
	require.NoError(t, f.store.Pool().QueryRow(f.ctx, `SELECT document_digest FROM library_files WHERE book_id = $1 AND state = 'current'`, id).Scan(&digest))
	assert.Equal(t, digest, download.PartialMD5Of(w.Body.Bytes()))
	sum := sha256.Sum256(content)
	assert.Equal(t, `"`+hex.EncodeToString(sum[:])+`"`, w.Header().Get("ETag"))
	assert.Equal(t, "application/epub+zip", w.Header().Get("Content-Type"))
	assert.Equal(t, strconv.Itoa(len(content)), w.Header().Get("Content-Length"))
	disposition := w.Header().Get("Content-Disposition")
	assert.Equal(t, `attachment; filename="Johann Wolfgang von Goethe - Faust Part 1 Der Trag_die.epub"; filename*=UTF-8''Johann%20Wolfgang%20von%20Goethe%20-%20Faust%20Part%201%20Der%20Trag%C3%B6die.epub`, disposition)
}

func TestFileRouteAnswers404WhenTheFileIsMissingFromTheVolume(t *testing.T) {
	f := newFixture(t)
	id, content := f.seed(f.owner, bookSpec{title: "Gone", language: "de", disposition: "to_read", file: "current"})
	sum := sha256.Sum256(content)
	path, err := f.files.Path(hex.EncodeToString(sum[:]))
	require.NoError(t, err)
	require.NoError(t, os.Remove(path))

	assert.Equal(t, http.StatusNotFound, f.as("/opds/books/"+id+"/file").Code)
	assert.Equal(t, []string{"Gone"}, f.feed("/opds/to-read").titles())
}

// finished records a Reading completion for the Book, as finishing it does.
func (f *fixture) finished(owner, id, language string) {
	f.t.Helper()
	_, err := f.store.Pool().Exec(f.ctx, `INSERT INTO reading_history(owner_id, language, book_id, completed_at) VALUES ($1, $2, $3, now())`, owner, language, id)
	require.NoError(f.t, err)
}

func TestReadListsReadBooksInTitleOrderAndExcludesTheRest(t *testing.T) {
	f := newFixture(t)
	other, err := f.store.CreateUser(f.ctx, "feed-bob", false)
	require.NoError(t, err)
	for _, title := range []string{"Zebra", "apple", "Mango"} {
		id, _ := f.seed(f.owner, bookSpec{title: title, language: "de", disposition: "inbox", file: "current"})
		f.finished(f.owner, id, "de")
	}
	hidden := map[string]string{}
	f.seed(f.owner, bookSpec{title: "To read", language: "de", disposition: "to_read", file: "current"})
	again, _ := f.seed(f.owner, bookSpec{title: "Read again", language: "de", disposition: "to_read", file: "current"})
	f.finished(f.owner, again, "de")
	hidden["not finished"], _ = f.seed(f.owner, bookSpec{title: "Not finished", language: "de", disposition: "inbox", file: "current"})
	current, _ := f.seed(f.owner, bookSpec{title: "Current", language: "de", disposition: "inbox", current: "de", file: "current"})
	f.finished(f.owner, current, "de")
	hidden["no file"], _ = f.seed(f.owner, bookSpec{title: "No file", language: "de", disposition: "inbox"})
	f.finished(f.owner, hidden["no file"], "de")
	hidden["pending only"], _ = f.seed(f.owner, bookSpec{title: "Pending", language: "de", disposition: "inbox", file: "pending"})
	f.finished(f.owner, hidden["pending only"], "de")
	hidden["classical"], _ = f.seed(f.owner, bookSpec{title: "Classical", language: "grc", disposition: "inbox", file: "current", classical: true})
	f.finished(f.owner, hidden["classical"], "grc")
	hidden["removed"], _ = f.seed(f.owner, bookSpec{title: "Removed", language: "de", disposition: "inbox", file: "current", removed: true})
	f.finished(f.owner, hidden["removed"], "de")
	hidden["another learner"], _ = f.seed(other.ID, bookSpec{title: "Bob's", language: "de", disposition: "inbox", file: "current"})
	f.finished(other.ID, hidden["another learner"], "de")

	feed := f.feed("/opds/read")

	assert.Equal(t, []string{"apple", "Mango", "Zebra"}, feed.titles())
	assert.Equal(t, "/opds/read", feed.link("self"))
	assert.Equal(t, "/opds", feed.link("up"))
	assert.Equal(t, "application/atom+xml;profile=opds-catalog;kind=acquisition", f.as("/opds/read").Header().Get("Content-Type"))
	assert.Equal(t, []string{"Current", "Read again", "To read"}, f.feed("/opds/to-read").titles())
	for name, id := range hidden {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, http.StatusNotFound, f.as("/opds/books/"+id+"/file").Code)
		})
	}
}

func TestABookWithNoDispositionIsInNeitherFeedAndItsRoutesAnswer404(t *testing.T) {
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Undisposed", language: "de", file: "current"})
	f.finished(f.owner, id, "de")
	f.pushCover(id, "image/png", "v", []byte("cover"))

	require.Empty(t, f.feed("/opds/to-read").titles())
	require.Empty(t, f.feed("/opds/read").titles())
	for _, route := range []string{"file", "cover"} {
		t.Run(route, func(t *testing.T) {
			require.Equal(t, http.StatusNotFound, f.as("/opds/books/"+id+"/"+route).Code)
		})
	}
}

func TestReadBooksAreDownloadable(t *testing.T) {
	f := newFixture(t)
	id, content := f.seed(f.owner, bookSpec{title: "Done", language: "de", disposition: "inbox", file: "current"})
	f.finished(f.owner, id, "de")

	w := f.as("/opds/books/" + id + "/file")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, content, w.Body.Bytes())
}

func TestFinishingABookMovesItIntoTheReadFeed(t *testing.T) {
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Moving", language: "de", disposition: "to_read", current: "de", file: "current"})
	require.Equal(t, []string{"Moving"}, f.feed("/opds/to-read").titles())
	require.Empty(t, f.feed("/opds/read").titles())

	_, err := f.store.FinishCurrentReading(f.ctx, f.owner, "de")
	require.NoError(t, err)

	assert.Empty(t, f.feed("/opds/to-read").titles())
	assert.Equal(t, []string{"Moving"}, f.feed("/opds/read").titles())
	assert.Equal(t, http.StatusOK, f.as("/opds/books/"+id+"/file").Code)
}

func TestReadPagesAcrossMoreThanFiftyBooks(t *testing.T) {
	f := newFixture(t)
	for i := range 60 {
		id, _ := f.seed(f.owner, bookSpec{title: fmt.Sprintf("Book %02d", i), language: "de", disposition: "inbox", file: "current"})
		f.finished(f.owner, id, "de")
	}

	first := f.feed("/opds/read")
	require.Len(t, first.Entries, 50)
	assert.Empty(t, first.link("previous"))
	require.Equal(t, "/opds/read?page=2", first.link("next"))
	second := f.feed(first.link("next"))

	require.Len(t, second.Entries, 10)
	assert.Equal(t, "Book 50", second.Entries[0].Title)
	assert.Equal(t, "/opds/read", second.link("previous"))
	assert.Empty(t, second.link("next"))
	assert.Equal(t, http.StatusNotFound, f.as("/opds/read?page=3").Code)
}

func TestReadBooksListAndServeTheirPushedCover(t *testing.T) {
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Done", language: "de", disposition: "inbox", file: "current"})
	f.finished(f.owner, id, "de")
	f.pushCover(id, "image/png", "v1", []byte("cover bytes"))

	feed := f.feed("/opds/read")

	require.Len(t, feed.Entries, 1)
	var images []string
	for _, l := range feed.Entries[0].Links {
		if l.Rel == "http://opds-spec.org/image" {
			images = append(images, l.Href)
		}
	}
	assert.Equal(t, []string{"/opds/books/" + id + "/cover"}, images)
	w := f.as("/opds/books/" + id + "/cover")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []byte("cover bytes"), w.Body.Bytes())
}

func TestRootOrderIsUnchangedWhenABookIsFinished(t *testing.T) {
	f := newFixture(t)
	older, _ := f.seed(f.owner, bookSpec{title: "Older", language: "de", disposition: "to_read", file: "current"})
	f.seed(f.owner, bookSpec{title: "Newer", language: "de", disposition: "to_read", file: "current"})
	titles := func() []string {
		var out []string
		for _, e := range f.feed("/opds").Entries {
			out = append(out, e.Title)
		}
		return out
	}
	require.Equal(t, []string{"Newer", "Older"}, titles())
	f.finished(f.owner, older, "de")
	assert.Equal(t, []string{"Newer", "Older"}, titles())
}

func TestEntriesSayCurrentlyReadingToReadOrRead(t *testing.T) {
	f := newFixture(t)
	f.seed(f.owner, bookSpec{title: "Current DE", language: "de", disposition: "to_read", current: "de", file: "current"})
	f.seed(f.owner, bookSpec{title: "Current IT", language: "it", disposition: "inbox", current: "it", file: "current"})
	f.seed(f.owner, bookSpec{title: "Queued", language: "de", disposition: "to_read", file: "current"})
	read, _ := f.seed(f.owner, bookSpec{title: "Done", language: "el", disposition: "inbox", file: "current"})
	f.finished(f.owner, read, "el")
	again, _ := f.seed(f.owner, bookSpec{title: "Again", language: "de", disposition: "to_read", file: "current"})
	f.finished(f.owner, again, "de")

	labels := map[string]string{}
	for _, e := range f.feed("/opds").Entries {
		labels[e.Title] = e.Content
	}
	assert.Equal(t, map[string]string{
		"Current DE": "Currently reading", "Current IT": "Currently reading",
		"Queued": "To Read", "Done": "Read", "Again": "To Read",
	}, labels)
}
