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
	"github.com/justin-hayes/mouseion/internal/domain"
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
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	owner, err := store.CreateUser(ctx, "feed-alice")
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
	file                    string // "current", "pending", "both" or ""
	classical, removed      bool
	// generated marks a classical Book whose current file the generator made.
	generated bool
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
		if spec.generated {
			exec(`INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, provenance, generator_version, content_revision_id)
				VALUES ($1, $2, $3, $4, $5, $6, 'generated', 'test-generator', `+revision+`)`, owner, id, state, sha, download.PartialMD5Of(content), len(content))
			continue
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
	t.Parallel()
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
	t.Parallel()
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Faust", author: "Goethe", language: "de", file: "current"})
	for _, path := range []string{"/opds", "/opds/"} {
		t.Run(path, func(t *testing.T) {
			w := f.as(path)
			require.Equal(t, http.StatusOK, w.Code)
			var feed atomFeed
			require.NoError(t, xml.Unmarshal(w.Body.Bytes(), &feed))
			require.Len(t, feed.Entries, 1)
			t.Run("is an acquisition feed", func(t *testing.T) {
				require.Equal(t, "application/atom+xml;profile=opds-catalog;kind=acquisition", w.Header().Get("Content-Type"))
			})
			t.Run("links itself and the start to the root", func(t *testing.T) {
				require.Equal(t, "/opds", feed.link("self"))
				require.Equal(t, "/opds", feed.link("start"))
			})
			t.Run("lists the Book with no subsection links", func(t *testing.T) {
				require.Equal(t, "Faust", feed.Entries[0].Title)
				for _, l := range feed.Entries[0].Links {
					require.NotEqual(t, "subsection", l.Rel)
				}
			})
			t.Run("links the Book's file first", func(t *testing.T) {
				require.Contains(t, feed.Entries[0].Links[0].Href, id)
			})
		})
	}
	t.Run("an unknown path is not found", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, f.as("/opds/nowhere").Code)
	})
}

func TestRootListsEveryBookInReadingWithACurrentFileAcrossLanguages(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	other, err := f.store.CreateUser(f.ctx, "feed-carol")
	require.NoError(t, err)
	f.seed(f.owner, bookSpec{title: "To Read DE", language: "de", file: "current"})
	started, _ := f.seed(f.owner, bookSpec{title: "Started DE", language: "de", file: "current"})
	f.report(f.owner, started, string(domain.BookStatusReading), "2026-05-01")
	current, _ := f.seed(f.owner, bookSpec{title: "Current IT", language: "it", file: "current"})
	f.report(f.owner, current, string(domain.BookStatusReading), "2026-05-01")
	f.readingDay(f.owner, current, "2026-05-01")
	onHold, _ := f.seed(f.owner, bookSpec{title: "On hold EL", language: "el", file: "current"})
	f.report(f.owner, onHold, string(domain.BookStatusAbandoned), "2026-05-02")
	read, _ := f.seed(f.owner, bookSpec{title: "Read DE", language: "de", file: "current"})
	f.finished(f.owner, read, "de")
	f.seed(f.owner, bookSpec{title: "No file", language: "de"})
	f.seed(f.owner, bookSpec{title: "Pending only", language: "de", file: "pending"})
	f.seed(f.owner, bookSpec{title: "Classical", language: "el", file: "current", classical: true})
	f.seed(f.owner, bookSpec{title: "Removed", language: "de", file: "current", removed: true})
	f.seed(other.ID, bookSpec{title: "Someone else", language: "de", file: "current"})

	require.ElementsMatch(t, []string{"To Read DE", "Started DE", "Current IT", "On hold EL", "Read DE"}, f.feed("/opds").titles())
}

// TestRootServesAGeneratedClassicalBookAndKeepsOtherClassicalBooksOut proves a
// classical Book is listed only when its current file is generated, and that
// leaving Reading removes it while keeping the file for its return.
func TestRootServesAGeneratedClassicalBookAndKeepsOtherClassicalBooksOut(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	generated, content := f.seed(f.owner, bookSpec{title: "Anabasis", author: "Xenophon", language: "grc", file: "current", classical: true, generated: true})
	f.seed(f.owner, bookSpec{title: "Pushed classical", language: "grc", file: "current", classical: true})

	feed := f.feed("/opds")
	require.Equal(t, []string{"Anabasis"}, feed.titles())
	entry := feed.Entries[0]
	assert.Equal(t, "Xenophon", entry.Author)
	assert.Equal(t, "grc", entry.Language)
	for _, link := range entry.Links {
		assert.NotEqual(t, "http://opds-spec.org/image", link.Rel, "a generated classical Book has no cover link")
		assert.NotEqual(t, "http://opds-spec.org/image/thumbnail", link.Rel)
	}

	file := f.as("/opds/books/" + generated + "/file")
	require.Equal(t, http.StatusOK, file.Code)
	assert.Equal(t, content, file.Body.Bytes())
	assert.Equal(t, `attachment; filename="Xenophon - Anabasis.epub"`, file.Header().Get("Content-Disposition"))

	_, err := f.store.Pool().Exec(f.ctx, `UPDATE book_membership SET state = 'removed', removed_at = now(), activated_at = NULL
		WHERE owner_id = $1 AND book_id = $2`, f.owner, generated)
	require.NoError(t, err)
	assert.Empty(t, f.feed("/opds").Entries)

	_, err = f.store.Pool().Exec(f.ctx, `UPDATE book_membership SET state = 'active', removed_at = NULL, activated_at = now()
		WHERE owner_id = $1 AND book_id = $2`, f.owner, generated)
	require.NoError(t, err)
	require.Equal(t, []string{"Anabasis"}, f.feed("/opds").titles())
	var sha string
	require.NoError(t, f.store.Pool().QueryRow(f.ctx, `SELECT sha256 FROM library_files
		WHERE owner_id = $1 AND book_id = $2 AND state = 'current'`, f.owner, generated).Scan(&sha))
	sum := sha256.Sum256(content)
	assert.Equal(t, hex.EncodeToString(sum[:]), sha, "the same file rejoins the feed")
}

func TestRootOrdersByJoinTimeNewestFirstAndStampsEntriesWithIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	set := func(id, activated, received string) {
		f.t.Helper()
		_, err := f.store.Pool().Exec(f.ctx, `UPDATE book_membership SET activated_at = $3::timestamptz WHERE owner_id = $1 AND book_id = $2`, f.owner, id, activated)
		require.NoError(t, err)
		_, err = f.store.Pool().Exec(f.ctx, `UPDATE library_files SET received_at = $3::timestamptz WHERE owner_id = $1 AND book_id = $2`, f.owner, id, received)
		require.NoError(t, err)
	}
	spec := func(title string) bookSpec {
		return bookSpec{title: title, language: "de", file: "current"}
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
	var updated []string
	for _, e := range feed.Entries {
		updated = append(updated, e.Updated)
	}
	first, second := "Tie A", "Tie B"
	if tieB > tieA {
		first, second = second, first
	}
	t.Run("lists the Books newest join first", func(t *testing.T) {
		require.Equal(t, []string{"Late member", "Oldest", first, second, "Late file"}, feed.titles())
	})
	t.Run("stamps each entry with when it joined", func(t *testing.T) {
		require.Equal(t, []string{
			"2026-03-10T00:00:00Z", "2026-02-20T00:00:00Z", "2026-02-15T00:00:00Z", "2026-02-15T00:00:00Z", "2026-02-01T00:00:00Z",
		}, updated)
	})
	t.Run("stamps the feed with the newest join", func(t *testing.T) {
		require.Equal(t, "2026-03-10T00:00:00Z", feed.Updated)
	})
}

func TestRootPagesAcrossMoreThanFiftyBooks(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for i := range 51 {
		f.seed(f.owner, bookSpec{title: fmt.Sprintf("Book %02d", i), language: "de", file: "current"})
	}
	first := f.feed("/opds")
	second := f.feed("/opds?page=2")
	t.Run("the first page holds fifty and links the next", func(t *testing.T) {
		require.Len(t, first.Entries, 50)
		require.Equal(t, "/opds?page=2", first.link("next"))
	})
	t.Run("the second page holds the earliest join and links back", func(t *testing.T) {
		require.Equal(t, []string{"Book 00"}, second.titles())
		require.Equal(t, "/opds", second.link("previous"))
		require.Empty(t, second.link("next"))
	})
	for _, page := range []string{"3", "x", "50000000"} {
		t.Run("page "+page+" is not found", func(t *testing.T) {
			require.Equal(t, http.StatusNotFound, f.as("/opds?page="+page).Code)
		})
	}
}

func TestRootEntryDescribesTheBookAndItsFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id, content := f.seed(f.owner, bookSpec{title: "Faust", author: "Goethe", language: "de", file: "current"})

	feed := f.feed("/opds")

	require.Len(t, feed.Entries, 1)
	entry := feed.Entries[0]
	require.Len(t, entry.Links, 1)
	link := entry.Links[0]
	t.Run("identifies the Book", func(t *testing.T) {
		require.Equal(t, "urn:uuid:"+id, entry.ID)
		require.Equal(t, "Goethe", entry.Author)
		require.Equal(t, "de", entry.Language)
		require.NotEmpty(t, entry.Updated)
	})
	t.Run("links the file as an EPUB acquisition", func(t *testing.T) {
		require.Equal(t, "http://opds-spec.org/acquisition", link.Rel)
		require.Equal(t, "application/epub+zip", link.Type)
		require.Equal(t, strconv.Itoa(len(content)), link.Length)
		require.Equal(t, "/opds/books/"+id+"/file", link.Href)
	})
	t.Run("serves the feed as acquisition Atom", func(t *testing.T) {
		require.Equal(t, "application/atom+xml;profile=opds-catalog;kind=acquisition", f.as("/opds").Header().Get("Content-Type"))
	})
}

func TestOnlyReadingBooksWithACurrentFileAreListedAndServed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	other, err := f.store.CreateUser(f.ctx, "feed-bob")
	require.NoError(t, err)
	listed := map[string]string{}
	listed["to read"], _ = f.seed(f.owner, bookSpec{title: "To Read", language: "de", file: "both"})
	listed["started"], _ = f.seed(f.owner, bookSpec{title: "Started", language: "de", file: "current"})
	f.report(f.owner, listed["started"], string(domain.BookStatusReading), "2026-05-01")
	listed["read"], _ = f.seed(f.owner, bookSpec{title: "Read", language: "de", file: "current"})
	f.finished(f.owner, listed["read"], "de")
	hidden := map[string]string{}
	hidden["no file"], _ = f.seed(f.owner, bookSpec{title: "No file", language: "de"})
	hidden["pending only"], _ = f.seed(f.owner, bookSpec{title: "Pending only", language: "de", file: "pending"})
	hidden["classical"], _ = f.seed(f.owner, bookSpec{title: "Classical", language: "grc", file: "current", classical: true})
	hidden["removed"], _ = f.seed(f.owner, bookSpec{title: "Removed", language: "de", file: "current", removed: true})
	hidden["read without a current file"], _ = f.seed(f.owner, bookSpec{title: "Read no file", language: "de"})
	f.finished(f.owner, hidden["read without a current file"], "de")
	hidden["classical read"], _ = f.seed(f.owner, bookSpec{title: "Classical read", language: "grc", file: "current", classical: true})
	f.finished(f.owner, hidden["classical read"], "grc")
	hidden["removed read"], _ = f.seed(f.owner, bookSpec{title: "Removed read", language: "de", file: "current", removed: true})
	f.finished(f.owner, hidden["removed read"], "de")
	hidden["another learner"], _ = f.seed(other.ID, bookSpec{title: "Bob's", language: "de", file: "current"})

	t.Run("lists every Reading Book with a current file", func(t *testing.T) {
		require.ElementsMatch(t, []string{"To Read", "Started", "Read"}, f.feed("/opds").titles())
	})
	for name, id := range listed {
		t.Run("serves the "+name+" Book's file", func(t *testing.T) {
			require.Equal(t, http.StatusOK, f.as("/opds/books/"+id+"/file").Code)
		})
	}
	for name, id := range hidden {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, http.StatusNotFound, f.as("/opds/books/"+id+"/file").Code)
		})
	}
	t.Run("a malformed Book id is not found", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, f.as("/opds/books/not-a-uuid/file").Code)
	})
	post := httptest.NewRequestWithContext(f.ctx, http.MethodPost, "/opds/to-read", nil)
	post.SetBasicAuth(f.device.Device.Username, f.device.Password)
	postResponse := httptest.NewRecorder()
	f.handler.ServeHTTP(postResponse, post)
	t.Run("a POST to a retired section is not found", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, postResponse.Code)
	})
}

func TestFileDownloadStreamsTheCurrentFileUnchanged(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id, content := f.seed(f.owner, bookSpec{title: `Faust: Part/1 "Der Tragödie"`, author: "Johann Wolfgang von Goethe", language: "de", file: "both"})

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
	t.Parallel()
	f := newFixture(t)
	id, content := f.seed(f.owner, bookSpec{title: "Gone", language: "de", file: "current"})
	sum := sha256.Sum256(content)
	path, err := f.files.Path(hex.EncodeToString(sum[:]))
	require.NoError(t, err)
	require.NoError(t, os.Remove(path))

	assert.Equal(t, http.StatusNotFound, f.as("/opds/books/"+id+"/file").Code)
	assert.Equal(t, []string{"Gone"}, f.feed("/opds").titles())
}

// finished records a Reading completion for the Book, as finishing it does.
func (f *fixture) finished(owner, id, language string) {
	f.t.Helper()
	_, err := f.store.Pool().Exec(f.ctx, `INSERT INTO reading_history(owner_id, language, book_id, completed_at) VALUES ($1, $2, $3, now())`, owner, language, id)
	require.NoError(f.t, err)
}

// currentDigest returns the Document digest of the Book's current Library file
// and links it to the Book, so Device facts about the digest reach the Book.
func (f *fixture) currentDigest(owner, id string) string {
	f.t.Helper()
	var digest string
	require.NoError(f.t, f.store.Pool().QueryRow(f.ctx,
		`SELECT document_digest FROM library_files WHERE owner_id = $1 AND book_id = $2 AND state = 'current'`, owner, id).Scan(&digest))
	_, err := f.store.Pool().Exec(f.ctx,
		`INSERT INTO document_links(owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'automatic') ON CONFLICT (owner_id, document_digest) DO NOTHING`, owner, digest, id)
	require.NoError(f.t, err)
	return digest
}

// report records a Book status report on day for the Book's current Library
// file's Document digest, as a Device sends it.
func (f *fixture) report(owner, id, status, day string) {
	f.t.Helper()
	digest := f.currentDigest(owner, id)
	parsed, err := time.Parse(time.DateOnly, day)
	require.NoError(f.t, err)
	_, err = f.store.Pool().Exec(f.ctx,
		`INSERT INTO book_status_reports(owner_id, device_id, document_digest, status, status_date, observed_at)
		 VALUES ($1, $2, $3, $4, $5::date, $6)`,
		owner, f.device.Device.ID, digest, status, day, parsed.Add(12*time.Hour))
	require.NoError(f.t, err)
}

// readingDay records a qualifying Reading day on day for the Book's current
// Library file's Document digest.
func (f *fixture) readingDay(owner, id, day string) {
	f.t.Helper()
	f.readingVisit(owner, id, day, 600)
}

// readingVisit records a Page visit of seconds on day for the Book's current
// Library file's Document digest.
func (f *fixture) readingVisit(owner, id, day string, seconds int) {
	f.t.Helper()
	digest := f.currentDigest(owner, id)
	parsed, err := time.Parse(time.DateOnly, day)
	require.NoError(f.t, err)
	_, err = f.store.Pool().Exec(f.ctx,
		`INSERT INTO page_visits(owner_id, document_digest, device_id, page, total_pages, started_at, duration_seconds)
		 VALUES ($1, $2, $3, 1, 300, $4, $5)`,
		owner, digest, f.device.Device.ID, parsed.Add(12*time.Hour), seconds)
	require.NoError(f.t, err)
}

// makeCurrent records the Device facts that make the Book Started and its
// language's Current reading: a Reading Book status and a qualifying day.
func (f *fixture) makeCurrent(owner, id string) {
	f.t.Helper()
	f.report(owner, id, string(domain.BookStatusReading), "2026-05-01")
	f.readingDay(owner, id, "2026-05-01")
}

func TestABookOutsideReadingIsInNeitherFeedAndItsRoutesAnswer404(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Removed", language: "de", file: "current", removed: true})
	f.pushCover(id, "image/png", "v", []byte("cover"))

	require.Empty(t, f.feed("/opds").titles())
	for _, route := range []string{"file", "cover"} {
		t.Run(route, func(t *testing.T) {
			require.Equal(t, http.StatusNotFound, f.as("/opds/books/"+id+"/"+route).Code)
		})
	}
}

func TestReadBooksAreDownloadable(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id, content := f.seed(f.owner, bookSpec{title: "Done", language: "de", file: "current"})
	f.finished(f.owner, id, "de")

	w := f.as("/opds/books/" + id + "/file")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, content, w.Body.Bytes())
}

func TestReadBooksListAndServeTheirPushedCover(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id, _ := f.seed(f.owner, bookSpec{title: "Done", language: "de", file: "current"})
	f.finished(f.owner, id, "de")
	f.pushCover(id, "image/png", "v1", []byte("cover bytes"))

	feed := f.feed("/opds")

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

func TestRootOrderIsUnchangedWhenABooksReadingStateChanges(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(f *fixture, id string)
		label  string
	}{
		"finishing":                  {func(f *fixture, id string) { f.finished(f.owner, id, "de") }, "Read"},
		"reading again":              {func(f *fixture, id string) { f.finished(f.owner, id, "de"); f.finished(f.owner, id, "de") }, "Read"},
		"making it the Current read": {func(f *fixture, id string) { f.makeCurrent(f.owner, id) }, "Currently reading"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			older, _ := f.seed(f.owner, bookSpec{title: "Older", language: "de", file: "current"})
			f.seed(f.owner, bookSpec{title: "Newer", language: "de", file: "current"})
			require.Equal(t, []string{"Newer", "Older"}, f.feed("/opds").titles())

			test.change(f, older)

			feed := f.feed("/opds")
			require.Equal(t, []string{"Newer", "Older"}, feed.titles())
			for _, entry := range feed.Entries {
				if entry.Title == "Older" {
					require.Equal(t, test.label, entry.Content)
				}
			}
		})
	}
}

func TestOldSectionAddressesRedirectToTheRoot(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, path := range []string{"/opds/to-read", "/opds/read", "/opds/to-read?page=2", "/opds/read?page=2"} {
		t.Run(path, func(t *testing.T) {
			w := f.as(path)
			require.Equal(t, http.StatusMovedPermanently, w.Code)
			require.Equal(t, "/opds", w.Header().Get("Location"))
		})
	}
}

func TestOldSectionAddressesRefuseAnyCredentialButAnActiveDevice(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/opds/to-read", "/opds/read"} {
		t.Run(path, func(t *testing.T) {
			f := newFixture(t)
			wrong := f.get(path, f.device.Device.Username, "wrong")
			none := f.get(path, "", "")
			calibre := f.get(path, f.library.Library.Username, f.library.Password)
			require.NoError(t, f.devices.RevokeDevice(f.ctx, f.owner, f.device.Device.ID))
			revoked := f.as(path)
			for name, denied := range map[string]*httptest.ResponseRecorder{
				"wrong password":     wrong,
				"no credentials":     none,
				"calibre credential": calibre,
				"revoked Device":     revoked,
			} {
				t.Run(name, func(t *testing.T) {
					require.Equal(t, http.StatusUnauthorized, denied.Code)
					require.Equal(t, `Basic realm="Mouseion"`, denied.Header().Get("WWW-Authenticate"))
					require.Empty(t, denied.Header().Get("Location"))
				})
			}
		})
	}
}

func TestEntriesSayCurrentlyReadingStartedOnHoldToReadOrRead(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	current, _ := f.seed(f.owner, bookSpec{title: "Current DE", language: "de", file: "current"})
	f.report(f.owner, current, string(domain.BookStatusReading), "2026-05-01")
	f.readingDay(f.owner, current, "2026-05-01")
	started, _ := f.seed(f.owner, bookSpec{title: "Started DE", language: "de", file: "current"})
	f.report(f.owner, started, string(domain.BookStatusReading), "2026-05-02")
	onHold, _ := f.seed(f.owner, bookSpec{title: "On hold EL", language: "el", file: "current"})
	f.report(f.owner, onHold, string(domain.BookStatusAbandoned), "2026-05-03")
	f.seed(f.owner, bookSpec{title: "Queued", language: "de", file: "current"})
	read, _ := f.seed(f.owner, bookSpec{title: "Done", language: "el", file: "current"})
	f.finished(f.owner, read, "el")
	again, _ := f.seed(f.owner, bookSpec{title: "Again", language: "de", file: "current"})
	f.finished(f.owner, again, "de")

	labels := map[string]string{}
	for _, e := range f.feed("/opds").Entries {
		labels[e.Title] = e.Content
	}
	assert.Equal(t, map[string]string{
		"Current DE": "Currently reading", "Started DE": "Started",
		"On hold EL": "On hold", "Queued": "To Read",
		"Done": "Read", "Again": "Read",
	}, labels)
}

func TestAStandInBookIsLabelledCurrentlyReading(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	standIn, _ := f.seed(f.owner, bookSpec{title: "Stand-in EL", language: "el", file: "current"})
	f.report(f.owner, standIn, string(domain.BookStatusReading), "2026-05-01")
	f.readingVisit(f.owner, standIn, "2026-05-01", 60)

	labels := map[string]string{}
	for _, e := range f.feed("/opds").Entries {
		labels[e.Title] = e.Content
	}
	assert.Equal(t, "Currently reading", labels["Stand-in EL"])
}
