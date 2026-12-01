//go:build integration

package calibrepush_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/calibrepush"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	uuidOne = "11111111-2222-3333-4444-555555555555"
	uuidTwo = "66666666-7777-8888-9999-000000000000"
)

// recordedPreparation stands in for the River-backed submission: a recorded
// but not run job, as the reading-intent seam sees it.
type recordedPreparation struct{ submitted [][2]string }

func (r *recordedPreparation) SubmitEPUBAcquisition(_ context.Context, owner, bookID string) (analysis.EPUBAcquisitionHandle, error) {
	r.submitted = append(r.submitted, [2]string{owner, bookID})
	return analysis.EPUBAcquisitionHandle{JobID: int64(len(r.submitted))}, nil
}

type unusedPreparation struct{}

func (unusedPreparation) SubmitClassicalPreparation(context.Context, string, string) (analysis.ClassicalPreparationHandle, error) {
	panic("a pushed EPUB is not classical")
}

func (unusedPreparation) SubmitToReadBookAnalysis(context.Context, string, string, string) (analysis.Handle, error) {
	panic("a pushed Book has no source to analyse yet")
}

type pushFixture struct {
	store       *persistence.PostgresStore
	handler     http.Handler
	jobs        *recordedPreparation
	libraryDir  string
	tempDir     string
	service     *calibrepush.Service
	epub        []byte
	alice, bob  domain.User
	aliceShelf  auth.CalibreCredential
	bobShelf    auth.CalibreCredential
	libraryAuth *auth.CalibreService
}

func newPushFixture(t *testing.T, capabilities analyzer.CapabilityProvider) *pushFixture {
	t.Helper()
	t.Setenv("MOUSEION_SECRET", "calibre-push-integration-secret-0123456789")
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	alice, err := store.CreateUser(ctx, "push-alice", false)
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "push-bob", false)
	require.NoError(t, err)
	libraries := auth.NewCalibreService(store)
	aliceShelf, err := libraries.IssueCalibreLibrary(ctx, alice.ID, "Alice shelf")
	require.NoError(t, err)
	bobShelf, err := libraries.IssueCalibreLibrary(ctx, bob.ID, "Bob shelf")
	require.NoError(t, err)
	jobs := &recordedPreparation{}
	preparation, err := readingintent.NewPreparation(readingintent.PreparationConfig{Classical: unusedPreparation{}, Analysis: unusedPreparation{}, EPUBAcquisition: jobs})
	require.NoError(t, err)
	libraryDir, tempDir := t.TempDir(), t.TempDir()
	push := &calibrepush.Service{
		Store: store, Preparation: preparation, Capabilities: capabilities,
		Files: libraryfile.NewDir(libraryDir), TempDir: tempDir,
	}
	return &pushFixture{
		store: store, handler: webauth.NewCalibre(libraries, push), jobs: jobs, libraryDir: libraryDir, tempDir: tempDir, service: push,
		epub:  testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt")),
		alice: alice, bob: bob, aliceShelf: aliceShelf, bobShelf: bobShelf, libraryAuth: libraries,
	}
}

type pushRequest struct {
	metadata any
	epub     []byte
	cover    []byte
	// epubFirst writes the EPUB part before the metadata part.
	epubFirst bool
}

func (f *pushFixture) push(t *testing.T, credential auth.CalibreCredential, request pushRequest) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	writeMetadata := func() {
		header := textproto.MIMEHeader{"Content-Disposition": {`form-data; name="metadata"`}, "Content-Type": {"application/json"}}
		part, err := writer.CreatePart(header)
		require.NoError(t, err)
		require.NoError(t, json.NewEncoder(part).Encode(request.metadata))
	}
	writeEPUB := func() {
		if request.epub == nil {
			return
		}
		part, err := writer.CreateFormFile("epub", "book.epub")
		require.NoError(t, err)
		_, err = part.Write(request.epub)
		require.NoError(t, err)
	}
	if request.epubFirst {
		writeEPUB()
		writeMetadata()
	} else {
		writeMetadata()
		writeEPUB()
	}
	if request.cover != nil {
		part, err := writer.CreateFormFile("cover", "cover.jpg")
		require.NoError(t, err)
		_, err = part.Write(request.cover)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, webauth.CalibrePrefix+"/books", &body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	r.Header.Set("X-Auth-User", credential.Library.Username)
	r.Header.Set("X-Auth-Key", credential.Password)
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	return w
}

func goodMetadata(uuid string) map[string]any {
	return map[string]any{
		"uuid": uuid, "title": "Faust", "authors": []string{"Johann Wolfgang von Goethe", "A. Translator"},
		"languages": []string{"deu"}, "as_read": false, "plugin_version": webauth.CalibrePluginVersion,
	}
}

type pushAnswer struct {
	Result string `json:"result"`
	BookID string `json:"book_id"`
	Reason string `json:"reason"`
}

func decode(t *testing.T, w *httptest.ResponseRecorder) pushAnswer {
	t.Helper()
	var answer pushAnswer
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &answer))
	return answer
}

func TestPushCreatesAToReadBookKeepsTheFileAndPreparesOnce(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub, cover: []byte("not an image")})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	answer := decode(t, response)
	assert.Equal(t, "added", answer.Result)
	require.NotEmpty(t, answer.BookID)

	book, err := f.store.GetBookDetail(ctx, f.alice.ID, answer.BookID)
	require.NoError(t, err)
	assert.Equal(t, "Faust", book.Book.Title)
	assert.Equal(t, "Johann Wolfgang von Goethe & A. Translator", book.Book.Author)
	assert.Equal(t, "de", book.Book.LanguageTag)
	assert.Equal(t, domain.BookDispositionToRead, book.Disposition)
	assert.Equal(t, domain.MetadataProvenanceCalibrePush, book.Book.MetadataProvenance)
	assert.Nil(t, book.Acquired, "preparation is submitted, not run")

	t.Run("submits preparation once through the reading-intent seam", func(t *testing.T) {
		assert.Equal(t, [][2]string{{f.alice.ID, answer.BookID}}, f.jobs.submitted)
	})

	t.Run("keeps the Library file byte for byte under its SHA-256", func(t *testing.T) {
		pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, answer.BookID)
		require.NoError(t, err)
		path, err := libraryfile.NewDir(f.libraryDir).Path(pending.SHA256)
		require.NoError(t, err)
		kept, err := os.ReadFile(path) //nolint:gosec // a test path.
		require.NoError(t, err)
		assert.Equal(t, f.epub, kept)
		assert.Equal(t, filepath.Join(f.libraryDir, pending.SHA256[:2], pending.SHA256+".epub"), path)
		assert.Equal(t, download.PartialMD5Of(f.epub), pending.DocumentDigest)
		assert.Equal(t, int64(len(f.epub)), pending.Size)
		assert.Equal(t, f.aliceShelf.Library.ID, pending.CalibreLibraryID)
	})

	t.Run("records provenance and the library's last push", func(t *testing.T) {
		libraries, err := f.store.ListCalibreLibraries(ctx, f.alice.ID)
		require.NoError(t, err)
		require.Len(t, libraries, 1)
		require.NotNil(t, libraries[0].LastPushAt)
		var libraryID string
		require.NoError(t, f.store.Pool().QueryRow(ctx,
			`SELECT calibre_library_id::text FROM book_push_provenance WHERE owner_id = $1 AND book_id = $2`, f.alice.ID, answer.BookID).Scan(&libraryID))
		assert.Equal(t, f.aliceShelf.Library.ID, libraryID)
	})

	t.Run("names the Book by a Calibre-book alias with no connection", func(t *testing.T) {
		var aliasType, value string
		var connection *string
		require.NoError(t, f.store.Pool().QueryRow(ctx,
			`SELECT alias_type, value, connection_id::text FROM book_aliases WHERE owner_id = $1 AND book_id = $2`, f.alice.ID, answer.BookID).Scan(&aliasType, &value, &connection))
		assert.Equal(t, domain.AliasCalibreBook, aliasType)
		assert.Equal(t, uuidOne, value)
		assert.Nil(t, connection)
	})

	t.Run("a second push of the same Calibre book and file is the same Book, not a duplicate", func(t *testing.T) {
		again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})
		require.Equal(t, http.StatusOK, again.Code, again.Body.String())
		assert.Equal(t, answer.BookID, decode(t, again).BookID)
		assert.Len(t, f.jobs.submitted, 1)
		books, err := f.store.ListMyBooks(ctx, f.alice.ID)
		require.NoError(t, err)
		assert.Len(t, books, 1)
	})
}

func TestPushIsPrivateToTheOwner(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()

	alice := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})
	bob := f.push(t, f.bobShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})

	require.Equal(t, http.StatusOK, alice.Code)
	require.Equal(t, http.StatusOK, bob.Code, "another learner's push of the same UUID is a separate Book")
	assert.NotEqual(t, decode(t, alice).BookID, decode(t, bob).BookID)
	for owner, want := range map[string]string{f.alice.ID: decode(t, alice).BookID, f.bob.ID: decode(t, bob).BookID} {
		books, err := f.store.ListMyBooks(ctx, owner)
		require.NoError(t, err)
		require.Len(t, books, 1)
		assert.Equal(t, want, books[0].ID)
	}
	bobLibraries, err := f.store.ListCalibreLibraries(ctx, f.bob.ID)
	require.NoError(t, err)
	require.NotNil(t, bobLibraries[0].LastPushAt)
	aliceLibraries, err := f.store.ListCalibreLibraries(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Equal(t, f.aliceShelf.Library.ID, aliceLibraries[0].ID)
	assert.WithinDuration(t, time.Now(), *aliceLibraries[0].LastPushAt, time.Minute)
}

func TestPushAuthentication(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	devices := auth.NewDeviceService(f.store)
	device, err := devices.IssueDevice(ctx, f.alice.ID, "Palma")
	require.NoError(t, err)
	revoked, err := f.libraryAuth.IssueCalibreLibrary(ctx, f.alice.ID, "Old laptop")
	require.NoError(t, err)
	require.NoError(t, f.libraryAuth.RevokeCalibreLibrary(ctx, f.alice.ID, revoked.Library.ID))
	wrong := f.aliceShelf
	wrong.Password = "xxxx-xxxx-xxxx-xxxx"
	deviceCredential := auth.CalibreCredential{Library: domain.CalibreLibrary{Username: device.Device.Username}, Password: device.Password}

	for name, credential := range map[string]auth.CalibreCredential{"wrong key": wrong, "revoked library": revoked, "Device credential": deviceCredential} {
		t.Run(name, func(t *testing.T) {
			response := f.push(t, credential, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})

			assert.Equal(t, http.StatusUnauthorized, response.Code)
		})
	}
	assert.Empty(t, f.jobs.submitted)
	books, err := f.store.ListMyBooks(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Empty(t, books)
}

func TestRefusedAndMalformedPushesCreateNothing(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	with := func(languages ...string) map[string]any {
		metadata := goodMetadata(uuidTwo)
		metadata["languages"] = languages
		return metadata
	}
	notZip := []byte("this is not a zip file")
	zipWithout := zipOf(t, [][2]string{{"readme.txt", "x"}})
	zipOther := zipOf(t, [][2]string{{"mimetype", "text/plain"}})
	zipJunk := zipOf(t, [][2]string{{"mimetype", "application/epub+zipX"}})
	oversized := goodMetadata(uuidTwo)
	oversized["title"] = strings.Repeat("x", 2<<20)
	tests := []struct {
		name    string
		request pushRequest
		status  int
		reason  string
	}{
		{"no language", pushRequest{metadata: with(), epub: f.epub}, http.StatusUnprocessableEntity, "language_missing"},
		{"several languages", pushRequest{metadata: with("deu", "ita"), epub: f.epub}, http.StatusUnprocessableEntity, "language_multiple"},
		{"English", pushRequest{metadata: with("eng"), epub: f.epub}, http.StatusUnprocessableEntity, "language_english"},
		{"a language not ready", pushRequest{metadata: with("fra"), epub: f.epub}, http.StatusUnprocessableEntity, "language_not_ready"},
		{"a terminology code of a language not ready", pushRequest{metadata: with("fre"), epub: f.epub}, http.StatusUnprocessableEntity, "language_not_ready"},
		{"an unknown code", pushRequest{metadata: with("zzz"), epub: f.epub}, http.StatusUnprocessableEntity, "language_unknown"},
		{"not an EPUB", pushRequest{metadata: goodMetadata(uuidTwo), epub: notZip}, http.StatusUnprocessableEntity, "not_epub"},
		{"an oversized metadata part", pushRequest{metadata: oversized, epub: f.epub}, http.StatusBadRequest, ""},
		{"a ZIP with no mimetype entry", pushRequest{metadata: goodMetadata(uuidTwo), epub: zipWithout}, http.StatusUnprocessableEntity, "not_epub"},
		{"a mimetype of another type", pushRequest{metadata: goodMetadata(uuidTwo), epub: zipOther}, http.StatusUnprocessableEntity, "not_epub"},
		{"a mimetype with trailing content", pushRequest{metadata: goodMetadata(uuidTwo), epub: zipJunk}, http.StatusUnprocessableEntity, "not_epub"},
		{"no EPUB part", pushRequest{metadata: goodMetadata(uuidTwo)}, http.StatusBadRequest, ""},
		{"EPUB before metadata", pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub, epubFirst: true}, http.StatusBadRequest, ""},
		{"no UUID", pushRequest{metadata: map[string]any{"title": "x", "languages": []string{"deu"}}, epub: f.epub}, http.StatusBadRequest, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			response := f.push(t, f.aliceShelf, tc.request)

			assert.Equal(t, tc.status, response.Code, response.Body.String())
			assert.Equal(t, tc.reason, decode(t, response).Reason)
		})
	}

	books, err := f.store.ListMyBooks(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Empty(t, books)
	assert.Empty(t, f.jobs.submitted)
	var files int
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM library_files`).Scan(&files))
	assert.Zero(t, files)
	entries, err := os.ReadDir(f.libraryDir)
	require.NoError(t, err)
	assert.Empty(t, entries, "a refused push keeps no file")
	libraries, err := f.store.ListCalibreLibraries(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Nil(t, libraries[0].LastPushAt)
	for _, table := range []string{"books", "book_aliases", "library_files", "book_push_provenance"} {
		var rows int
		require.NoError(t, f.store.Pool().QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&rows), table)
		assert.Zero(t, rows, table)
	}
	assert.Empty(t, f.tempFiles(t), "a refused push leaves no temporary file")
}

func zipOf(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, entry := range entries {
		part, err := writer.Create(entry[0])
		require.NoError(t, err)
		_, err = part.Write([]byte(entry[1]))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return out.Bytes()
}

func (f *pushFixture) tempFiles(t *testing.T) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(f.tempDir)
	require.NoError(t, err)
	return entries
}

func TestAnEPUBOverTheSizeLimitIsRefusedWhileStreamingAndCreatesNothing(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	f.service.MaxEPUBBytes = int64(len(f.epub)) - 1

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})

	assert.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
	assert.Equal(t, "file_too_large", decode(t, response).Reason)
	books, err := f.store.ListMyBooks(context.Background(), f.alice.ID)
	require.NoError(t, err)
	assert.Empty(t, books)
	assert.Empty(t, f.tempFiles(t))
	assert.Empty(t, libraryFilesOnDisk(t, f.libraryDir))
}

func TestAnEPUBWhoseMimetypeEntryIsNotFirstIsAccepted(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	late := zipOf(t, [][2]string{{"META-INF/container.xml", "<container/>"}, {"mimetype", "application/epub+zip\n"}})

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: late})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Len(t, libraryFilesOnDisk(t, f.libraryDir), 1, "the file is kept as pushed")
}

func TestAnEPUBAtTheSizeLimitIsAccepted(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	f.service.MaxEPUBBytes = int64(len(f.epub))

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func TestAnUnavailableCapabilityProviderFailsThePushWithoutCreatingAnything(t *testing.T) {
	f := newPushFixture(t, analyzertest.CapabilityProvider{Err: errors.New("nlp down")})

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})

	assert.Equal(t, http.StatusInternalServerError, response.Code)
	books, err := f.store.ListMyBooks(context.Background(), f.alice.ID)
	require.NoError(t, err)
	assert.Empty(t, books)
	assert.Empty(t, libraryFilesOnDisk(t, f.libraryDir))
}

func TestALanguageTheNLPServiceListsAsNotReadyIsRefused(t *testing.T) {
	f := newPushFixture(t, analyzertest.CapabilityProvider{Value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{
		{Language: "de", Ready: false},
	}}})

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})

	assert.Equal(t, http.StatusUnprocessableEntity, response.Code)
	assert.Equal(t, "language_not_ready", decode(t, response).Reason)
}

func TestRevokingACalibreLibraryStopsItsPushesButKeepsItsBooksAndFiles(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	pushed := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})
	require.Equal(t, http.StatusOK, pushed.Code)
	bookID := decode(t, pushed).BookID
	pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	path, err := libraryfile.NewDir(f.libraryDir).Path(pending.SHA256)
	require.NoError(t, err)

	require.NoError(t, f.libraryAuth.RevokeCalibreLibrary(ctx, f.alice.ID, f.aliceShelf.Library.ID))

	refused := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})
	assert.Equal(t, http.StatusUnauthorized, refused.Code, "a revoked library can no longer push")
	books, err := f.store.ListMyBooks(ctx, f.alice.ID)
	require.NoError(t, err)
	require.Len(t, books, 1, "revoking keeps the Book the library pushed, and the refused push added none")
	assert.Equal(t, bookID, books[0].ID)
	kept, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, bookID)
	require.NoError(t, err, "revoking keeps the Library file's record")
	assert.Equal(t, pending.ID, kept.ID)
	assert.Equal(t, f.aliceShelf.Library.ID, kept.CalibreLibraryID)
	onDisk, err := os.ReadFile(path) //nolint:gosec // a test path.
	require.NoError(t, err, "revoking keeps the Library file on disk")
	assert.Equal(t, f.epub, onDisk)
	assert.Len(t, f.jobs.submitted, 1)
}

func (f *pushFixture) otherEPUB(t *testing.T, directory string) []byte {
	t.Helper()
	content := testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", directory))
	require.NotEqual(t, f.epub, content)
	return content
}

func (f *pushFixture) libraryFiles(t *testing.T, bookID string) map[string]string {
	t.Helper()
	rows, err := f.store.Pool().Query(context.Background(), `SELECT state, sha256 FROM library_files WHERE book_id = $1`, bookID)
	require.NoError(t, err)
	defer rows.Close()
	states := map[string]string{}
	for rows.Next() {
		var state, sha string
		require.NoError(t, rows.Scan(&state, &sha))
		states[state] = sha
	}
	require.NoError(t, rows.Err())
	return states
}

func sha256Hex(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func (f *pushFixture) onDisk(t *testing.T, content []byte) bool {
	t.Helper()
	return libraryfile.NewDir(f.libraryDir).Has(sha256Hex(content))
}

// prepare imports the Book's pending Library file, as the acquisition worker
// does, so the Book is in Reading with a current Library file.
func (f *pushFixture) prepare(t *testing.T, bookID string) {
	t.Helper()
	ctx := context.Background()
	pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	path, err := libraryfile.NewDir(f.libraryDir).Path(pending.SHA256)
	require.NoError(t, err)
	imported, err := epub.ImportLocalFile(ctx, epub.NewService(f.store), f.alice.ID, "de", bookID, epub.LocalFile{
		Path: path, Size: pending.Size, Digest: "sha256:" + pending.SHA256, DocumentDigest: pending.DocumentDigest, DocumentDigestOrigin: domain.DocumentDigestOriginLibraryFile,
	})
	require.NoError(t, err)
	_, err = f.store.CompleteLibraryFile(ctx, f.alice.ID, bookID, pending, imported.Source.ContentRevisionID)
	require.NoError(t, err)
}

func TestAPushOfNewBytesForAKnownBookIsItsPendingFileAndPreparesIt(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	f.prepare(t, first.BookID)
	other := f.otherEPUB(t, "epub3-main-text")

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: other})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	answer := decode(t, again)
	assert.Equal(t, "new_file", answer.Result)
	assert.Equal(t, first.BookID, answer.BookID)
	assert.Equal(t, map[string]string{"current": sha256Hex(f.epub), "pending": sha256Hex(other)}, f.libraryFiles(t, first.BookID),
		"the current file keeps serving until the import succeeds")
	assert.True(t, f.onDisk(t, f.epub))
	assert.True(t, f.onDisk(t, other))
	assert.Len(t, f.jobs.submitted, 2, "the new file's preparation is submitted for a Book already in Reading")
}

func TestASecondNewFileReplacesThePendingOneAndDeletesItsBytes(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	f.prepare(t, first.BookID)
	second := f.otherEPUB(t, "epub3-main-text")
	third := f.otherEPUB(t, "epub3-reimport")
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: second}).Code)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: third})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	assert.Equal(t, "new_file", decode(t, again).Result)
	assert.Equal(t, map[string]string{"current": sha256Hex(f.epub), "pending": sha256Hex(third)}, f.libraryFiles(t, first.BookID))
	assert.False(t, f.onDisk(t, second), "the replaced pending file is deleted")
	assert.True(t, f.onDisk(t, third))
	assert.True(t, f.onDisk(t, f.epub))
}

func TestAReplacedPendingFileAnotherLearnerReferencesStaysOnTheVolume(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	shared := f.otherEPUB(t, "epub3-main-text")
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: shared}).Code)
	require.Equal(t, http.StatusOK, f.push(t, f.bobShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: shared}).Code)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.otherEPUB(t, "epub3-reimport")})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	assert.Equal(t, "new_file", decode(t, again).Result)
	assert.True(t, f.onDisk(t, shared), "Bob's Book still names the file")
}

func TestPushingBackTheCurrentFileCancelsThePendingOneAndDeletesItsBytes(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	f.prepare(t, first.BookID)
	other := f.otherEPUB(t, "epub3-main-text")
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: other}).Code)
	jobs := len(f.jobs.submitted)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	assert.Equal(t, "updated", decode(t, again).Result)
	assert.Equal(t, map[string]string{"current": sha256Hex(f.epub)}, f.libraryFiles(t, first.BookID), "the pending file is cancelled")
	assert.False(t, f.onDisk(t, other), "the cancelled file's bytes are deleted")
	assert.True(t, f.onDisk(t, f.epub))
	assert.Len(t, f.jobs.submitted, jobs, "the current file needs no preparation")
}

func TestACancelledPendingFileAnotherLearnerReferencesStaysOnTheVolume(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	f.prepare(t, first.BookID)
	shared := f.otherEPUB(t, "epub3-main-text")
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: shared}).Code)
	require.Equal(t, http.StatusOK, f.push(t, f.bobShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: shared}).Code)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	assert.Equal(t, "updated", decode(t, again).Result)
	assert.True(t, f.onDisk(t, shared), "Bob's Book still names the file")
}

func TestARestoredBookPushedWithNewBytesIsRestoredWithItsNewFilePending(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	f.prepare(t, first.BookID)
	require.NoError(t, f.store.RemoveBookFromMyBooks(ctx, f.alice.ID, first.BookID))
	other := f.otherEPUB(t, "epub3-main-text")
	jobs := len(f.jobs.submitted)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: other})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	answer := decode(t, again)
	assert.Equal(t, "restored", answer.Result)
	assert.Equal(t, first.BookID, answer.BookID)
	book, err := f.store.GetBookDetail(ctx, f.alice.ID, first.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, book.Disposition)
	assert.True(t, book.HasPendingLibraryFile)
	assert.Equal(t, map[string]string{"current": sha256Hex(f.epub), "pending": sha256Hex(other)}, f.libraryFiles(t, first.BookID))
	assert.True(t, f.onDisk(t, f.epub))
	assert.True(t, f.onDisk(t, other))
	assert.Len(t, f.jobs.submitted, jobs+1, "the restored Book's new file is prepared")
}

func TestARefusedPushWithNewBytesLeavesTheLibraryFileDirectoryUnchanged(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub}).Code)
	before := libraryFilesOnDisk(t, f.libraryDir)
	require.Len(t, before, 1)

	german := goodMetadata(uuidOne)
	german["languages"] = []string{"eng"}
	again := f.push(t, f.aliceShelf, pushRequest{metadata: german, epub: f.otherEPUB(t, "epub3-main-text")})

	require.Equal(t, http.StatusUnprocessableEntity, again.Code)
	assert.Equal(t, before, libraryFilesOnDisk(t, f.libraryDir), "a refused push keeps no file")
}

func TestARepeatPushOfTheSameFileKeepsTheLibraryFileDirectoryUnchanged(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub}).Code)
	before := libraryFilesOnDisk(t, f.libraryDir)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})

	require.Equal(t, http.StatusOK, again.Code)
	assert.Equal(t, before, libraryFilesOnDisk(t, f.libraryDir), "the file stays for the Book that references it")
}

func libraryFilesOnDisk(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files = append(files, path)
		}
		return err
	}))
	return files
}

func pushCoverImage(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for x := range width {
		for y := range height {
			img.Set(x, y, color.RGBA{R: 200, G: 30, B: 30, A: 255})
		}
	}
	var out bytes.Buffer
	require.NoError(t, png.Encode(&out, img))
	return out.Bytes()
}

func TestPushStoresTheCoverNormalizedAndKeepsItWhenALaterPushHasNone(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub, cover: pushCoverImage(t, 1200, 1800)})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	bookID := decode(t, response).BookID

	stored, err := f.store.GetBookCoverResource(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, "image/png", stored.MediaType)
	assert.Equal(t, 600, stored.Width, "the cover is bounded like a Catalog cover")
	assert.Equal(t, 900, stored.Height)
	detail, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookCover{State: domain.BookCoverAvailable, Width: 600, Height: 900}, detail.Cover)

	// A repeat push of the same Calibre book without a cover leaves it.
	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})
	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	kept, err := f.store.GetBookCoverResource(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, stored.ContentHash, kept.ContentHash)

	// A later push with a new cover replaces it.
	replacement := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub, cover: pushCoverImage(t, 300, 300)})
	require.Equal(t, http.StatusOK, replacement.Code, replacement.Body.String())
	replaced, err := f.store.GetBookCoverResource(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.NotEqual(t, stored.ContentHash, replaced.ContentHash)
	assert.Equal(t, 300, replaced.Width)

	// An unusable cover in a later push leaves the replacement in place.
	unusable := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub, cover: []byte("junk")})
	require.Equal(t, http.StatusOK, unusable.Code, unusable.Body.String())
	still, err := f.store.GetBookCoverResource(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, replaced.ContentHash, still.ContentHash)
}

func TestAnUnusableCoverIsDroppedAndThePushStillSucceeds(t *testing.T) {
	large := make([]byte, 8<<20+1)
	for name, cover := range map[string][]byte{
		"undecodable": []byte("definitely not an image"),
		"oversize":    large,
		"over 40 MP":  pushCoverImage(t, 7000, 6000),
		"empty bytes": {},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
			response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub, cover: cover})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			bookID := decode(t, response).BookID
			_, err := f.store.GetBookCoverResource(context.Background(), f.alice.ID, bookID)
			require.ErrorIs(t, err, persistence.ErrNotFound)
			detail, err := f.store.GetBookDetail(context.Background(), f.alice.ID, bookID)
			require.NoError(t, err)
			assert.Equal(t, domain.BookCover{State: domain.BookCoverNone}, detail.Cover, "the Book keeps its Title plate")
		})
	}
}

func (f *pushFixture) pushOK(t *testing.T, credential auth.CalibreCredential, metadata map[string]any) pushAnswer {
	t.Helper()
	response := f.push(t, credential, pushRequest{metadata: metadata, epub: f.epub})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	return decode(t, response)
}

func (f *pushFixture) counts(t *testing.T) (revisions, files int) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM source_content_revisions`).Scan(&revisions))
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM library_files`).Scan(&files))
	return revisions, files
}

func TestARepeatPushUpdatesMetadataFromCalibreWithoutARevisionOrAJob(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	revisions, files := f.counts(t)

	changed := goodMetadata(uuidOne)
	changed["title"] = "Faust: Der Tragödie erster Teil"
	changed["authors"] = []string{"J. W. Goethe"}
	second := f.pushOK(t, f.aliceShelf, changed)

	assert.Equal(t, "updated", second.Result)
	assert.Equal(t, first.BookID, second.BookID)
	book, err := f.store.GetBookDetail(ctx, f.alice.ID, first.BookID)
	require.NoError(t, err)
	assert.Equal(t, "Faust: Der Tragödie erster Teil", book.Book.Title)
	assert.Equal(t, "J. W. Goethe", book.Book.Author)
	assert.Equal(t, domain.BookDispositionToRead, book.Disposition)
	assert.Len(t, f.jobs.submitted, 1, "no new preparation job")
	gotRevisions, gotFiles := f.counts(t)
	assert.Equal(t, revisions, gotRevisions, "no content revision")
	assert.Equal(t, files, gotFiles, "no new Library file")

	t.Run("repeating exactly the same push answers unchanged and changes nothing", func(t *testing.T) {
		var before, after time.Time
		require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT updated_at FROM books WHERE id = $1`, first.BookID).Scan(&before))

		third := f.pushOK(t, f.aliceShelf, changed)

		assert.Equal(t, "unchanged", third.Result)
		assert.Equal(t, first.BookID, third.BookID)
		require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT updated_at FROM books WHERE id = $1`, first.BookID).Scan(&after))
		assert.Equal(t, before, after)
		assert.Len(t, f.jobs.submitted, 1)
	})

	t.Run("a language change updates the Book language", func(t *testing.T) {
		italian := goodMetadata(uuidOne)
		italian["languages"] = []string{"ita"}

		answer := f.pushOK(t, f.aliceShelf, italian)

		assert.Equal(t, "updated", answer.Result)
		book, err := f.store.GetBookDetail(ctx, f.alice.ID, first.BookID)
		require.NoError(t, err)
		assert.Equal(t, "it", book.Book.LanguageTag)
	})
}

func TestARepeatPushLeavesABookInReadingWhereItIs(t *testing.T) {
	for name, markRead := range map[string]bool{"To Read": false, "Read": true} {
		t.Run(name, func(t *testing.T) {
			f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
			ctx := context.Background()
			first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
			if markRead {
				require.NoError(t, f.store.MarkBookPreviouslyRead(ctx, f.alice.ID, first.BookID))
			}
			before, err := f.store.GetBookDisposition(ctx, f.alice.ID, first.BookID)
			require.NoError(t, err)
			changed := goodMetadata(uuidOne)
			changed["title"] = "Faust, corrected"

			second := f.pushOK(t, f.aliceShelf, changed)

			assert.Equal(t, "updated", second.Result)
			after, err := f.store.GetBookDisposition(ctx, f.alice.ID, first.BookID)
			require.NoError(t, err)
			assert.Equal(t, before, after)
			var completions int
			require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE book_id = $1`, first.BookID).Scan(&completions))
			assert.Equal(t, map[bool]int{false: 0, true: 1}[markRead], completions)
		})
	}

	t.Run("the Current reading", func(t *testing.T) {
		f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
		ctx := context.Background()
		first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
		_, err := f.store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, f.alice.ID, first.BookID)
		require.NoError(t, err)
		changed := goodMetadata(uuidOne)
		changed["title"] = "Faust, corrected"

		second := f.pushOK(t, f.aliceShelf, changed)

		assert.Equal(t, "updated", second.Result)
		goal, err := f.store.GetCurrentReading(ctx, f.alice.ID, "de")
		require.NoError(t, err)
		assert.Equal(t, first.BookID, goal.BookID)
	})
}

func TestARepeatPushRestoresARemovedBookAsToReadWithItsHistory(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	require.NoError(t, f.store.MarkBookPreviouslyRead(ctx, f.alice.ID, first.BookID))
	require.NoError(t, f.store.RemoveBookFromMyBooks(ctx, f.alice.ID, first.BookID))
	pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, first.BookID)
	require.NoError(t, err)

	second := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "updated", second.Result, "the Book already holds the file, so restoring it is an update")
	assert.Equal(t, first.BookID, second.BookID)
	book, err := f.store.GetBookDetail(ctx, f.alice.ID, first.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, book.Disposition)
	books, err := f.store.ListMyBooks(ctx, f.alice.ID)
	require.NoError(t, err)
	require.Len(t, books, 1)
	assert.Equal(t, first.BookID, books[0].ID)
	kept, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, first.BookID)
	require.NoError(t, err)
	assert.Equal(t, pending.ID, kept.ID, "the Library file is untouched")
	assert.Len(t, f.jobs.submitted, 2, "a restored Book that was never prepared is prepared again")
	var history int
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE book_id = $1`, first.BookID).Scan(&history))
	assert.Equal(t, 1, history, "reading history survives")
}

func TestASecondCalibreLibraryOfTheSameLearnerReachesTheSameBook(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	laptop, err := f.libraryAuth.IssueCalibreLibrary(ctx, f.alice.ID, "Laptop")
	require.NoError(t, err)
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	second := f.pushOK(t, laptop, goodMetadata(uuidOne))

	assert.Equal(t, "updated", second.Result, "the provenance changed")
	assert.Equal(t, first.BookID, second.BookID)
	var libraryID string
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT calibre_library_id::text FROM book_push_provenance WHERE owner_id = $1 AND book_id = $2`, f.alice.ID, first.BookID).Scan(&libraryID))
	assert.Equal(t, laptop.Library.ID, libraryID)
	books, err := f.store.ListMyBooks(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Len(t, books, 1)
	libraries, err := f.store.ListCalibreLibraries(ctx, f.alice.ID)
	require.NoError(t, err)
	for _, library := range libraries {
		assert.NotNil(t, library.LastPushAt, library.Name)
	}
	assert.Len(t, f.jobs.submitted, 1)
}

func asReadMetadata() map[string]any {
	metadata := goodMetadata(uuidOne)
	metadata["as_read"] = true
	return metadata
}

func (f *pushFixture) previouslyRead(t *testing.T, bookID string) int {
	t.Helper()
	var records int
	require.NoError(t, f.store.Pool().QueryRow(context.Background(),
		`SELECT count(*) FROM reading_history WHERE book_id = $1 AND completion_source = 'previously_read_import'`, bookID).Scan(&records))
	return records
}

func TestANewBookPushedAsReadIsReadWithOnePreviouslyReadRecordAndIsPrepared(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())

	answer := f.pushOK(t, f.aliceShelf, asReadMetadata())

	assert.Equal(t, "added", answer.Result)
	book, err := f.store.GetBookDetail(context.Background(), f.alice.ID, answer.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketRead, book.WorkflowBucket())
	assert.Equal(t, 1, f.previouslyRead(t, answer.BookID))
	assert.Equal(t, [][2]string{{f.alice.ID, answer.BookID}}, f.jobs.submitted)
}

func TestARemovedBookPushedAsReadIsRestoredAsRead(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	require.NoError(t, f.store.RemoveBookFromMyBooks(ctx, f.alice.ID, first.BookID))

	second := f.pushOK(t, f.aliceShelf, asReadMetadata())

	assert.Equal(t, "updated", second.Result, "the Book already holds the file")
	assert.Equal(t, first.BookID, second.BookID)
	book, err := f.store.GetBookDetail(ctx, f.alice.ID, first.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketRead, book.WorkflowBucket())
	assert.Equal(t, 1, f.previouslyRead(t, first.BookID))
	assert.Len(t, f.jobs.submitted, 2, "a restored Book that was never prepared is prepared")
}

func TestABookInReadingPushedAsReadKeepsItsPlaceAndGainsNoRecord(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	_, err := f.store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, f.alice.ID, first.BookID)
	require.NoError(t, err)
	before, err := f.store.GetBookDisposition(ctx, f.alice.ID, first.BookID)
	require.NoError(t, err)

	second := f.pushOK(t, f.aliceShelf, asReadMetadata())

	assert.Equal(t, "unchanged", second.Result)
	after, err := f.store.GetBookDisposition(ctx, f.alice.ID, first.BookID)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assert.Zero(t, f.previouslyRead(t, first.BookID))
	goal, err := f.store.GetCurrentReading(ctx, f.alice.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, first.BookID, goal.BookID)
	assert.Len(t, f.jobs.submitted, 1)
}

func TestARepeatPushAsReadOfAReadBookAddsNoSecondRecordAndNoPreparation(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	first := f.pushOK(t, f.aliceShelf, asReadMetadata())

	second := f.pushOK(t, f.aliceShelf, asReadMetadata())

	assert.Equal(t, "unchanged", second.Result)
	assert.Equal(t, 1, f.previouslyRead(t, first.BookID))
	assert.Len(t, f.jobs.submitted, 1, "unchanged bytes submit no preparation")
}

// addCatalogueBook adds the owner's To Read Book from a Catalog entry whose
// identifier is entryID, on a new connection.
func (f *pushFixture) addCatalogueBook(t *testing.T, owner, name, entryID string) string {
	t.Helper()
	ctx := context.Background()
	connection, err := f.store.CreateOpdsConnection(ctx, owner, domain.OpdsConnection{Name: name, URL: "https://" + name + ".example/opds"})
	require.NoError(t, err)
	entry := domain.CatalogueIndexEntry{
		ConnectionID: connection.ID, EntryIdentifier: entryID, Title: "Old title", Author: "Old author",
		LanguageTag: "de", EPUBHref: "https://" + name + ".example/book.epub",
	}
	require.NoError(t, f.store.ReconcileCatalogueIndex(ctx, owner, connection.ID, []domain.CatalogueIndexEntry{entry}, time.Now()))
	added, err := f.store.AddCatalogueEntry(ctx, owner, connection.ID, entryID)
	require.NoError(t, err)
	return added.Book.ID
}

func (f *pushFixture) aliasCount(t *testing.T) (calibre, books int) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM book_aliases WHERE alias_type = 'calibre_book'`).Scan(&calibre))
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM books`).Scan(&books))
	return calibre, books
}

func TestAPushReachesTheBookAddedFromACalibreWebCatalogEntryByUUID(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	bookID := f.addCatalogueBook(t, f.alice.ID, "calibre-web", "urn:uuid:"+uuidOne)
	require.NoError(t, f.store.MarkBookPreviouslyRead(ctx, f.alice.ID, bookID))
	before, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
	require.NoError(t, err)

	answer := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "new_file", answer.Result)
	assert.Equal(t, bookID, answer.BookID)
	calibre, books := f.aliasCount(t)
	assert.Equal(t, 1, calibre, "the Calibre-book alias is added to the matched Book")
	assert.Equal(t, 1, books, "no second Book")
	pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.NotEmpty(t, pending.ID)
	after, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, before.Disposition, after.Disposition)
	assert.Equal(t, "Faust", after.Book.Title, "Calibre's metadata is the Book's")

	again := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	assert.Equal(t, "unchanged", again.Result, "the next push finds the Calibre-book alias")
	assert.Equal(t, bookID, again.BookID)
}

func TestTheCatalogEntryUUIDMatchIsCaseInsensitive(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	bookID := f.addCatalogueBook(t, f.alice.ID, "calibre-web", "urn:uuid:"+strings.ToUpper(uuidOne))

	assert.Equal(t, bookID, f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne)).BookID)
}

func TestAUUIDOnTwoBooksThroughDifferentConnectionsIsAmbiguousAndChangesNothing(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	f.addCatalogueBook(t, f.alice.ID, "first", "urn:uuid:"+uuidOne)
	f.addCatalogueBook(t, f.alice.ID, "second", "urn:uuid:"+uuidOne)
	_, booksBefore := f.aliasCount(t)

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})

	require.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
	assert.Equal(t, "ambiguous_book", decode(t, response).Reason)
	calibre, books := f.aliasCount(t)
	assert.Zero(t, calibre)
	assert.Equal(t, booksBefore, books)
	revisions, files := f.counts(t)
	assert.Zero(t, revisions)
	assert.Zero(t, files)
	assert.Empty(t, libraryFilesOnDisk(t, f.libraryDir), "the refused file is not kept")
}

func TestAConnectionThatSeesTheSameBookTwiceIsNotAmbiguous(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	bookID := f.addCatalogueBook(t, f.alice.ID, "first", "urn:uuid:"+uuidOne)
	second, err := f.store.CreateOpdsConnection(ctx, f.alice.ID, domain.OpdsConnection{Name: "second", URL: "https://second.example/opds"})
	require.NoError(t, err)
	_, err = f.store.Pool().Exec(ctx,
		`INSERT INTO book_aliases(owner_id, book_id, connection_id, alias_type, namespace, value) VALUES ($1, $2, $3, 'catalog_entry', 'source_identifier', $4)`,
		f.alice.ID, bookID, second.ID, "urn:uuid:"+uuidOne)
	require.NoError(t, err)

	assert.Equal(t, bookID, f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne)).BookID)
}

func TestAnotherLearnersCatalogBookIsNeverFoundByUUID(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	bobBook := f.addCatalogueBook(t, f.bob.ID, "calibre-web", "urn:uuid:"+uuidOne)

	answer := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "added", answer.Result)
	assert.NotEqual(t, bobBook, answer.BookID)
	_, err := f.store.GetPendingLibraryFile(context.Background(), f.bob.ID, bobBook)
	require.ErrorIs(t, err, domain.ErrNotFound, "the other learner's Book is untouched")
}

func TestAPushForARemovedCalibreWebBookRestoresItAndKeepsTheFile(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	bookID := f.addCatalogueBook(t, f.alice.ID, "calibre-web", "urn:uuid:"+uuidOne)
	require.NoError(t, f.store.RemoveBookFromMyBooks(ctx, f.alice.ID, bookID))

	answer := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "restored", answer.Result)
	assert.Equal(t, bookID, answer.BookID)
	_, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Len(t, f.jobs.submitted, 1, "preparation is submitted")
}

func TestAPushForACalibreWebBookInReadingKeepsItsCurrentReadingAndPreparesIt(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	bookID := f.addCatalogueBook(t, f.alice.ID, "calibre-web", "urn:uuid:"+uuidOne)
	_, err := f.store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, f.alice.ID, bookID)
	require.NoError(t, err)

	answer := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "new_file", answer.Result)
	goal, err := f.store.GetCurrentReading(ctx, f.alice.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, bookID, goal.BookID)
	assert.Len(t, f.jobs.submitted, 1)
}

func TestAddingACatalogEntryForAPushedCalibreBookReachesThatBook(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	pushed := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	require.NoError(t, f.store.RemoveBookFromMyBooks(ctx, f.alice.ID, pushed.BookID))

	added := f.addCatalogueBook(t, f.alice.ID, "calibre-web", "urn:uuid:"+strings.ToUpper(uuidOne))

	assert.Equal(t, pushed.BookID, added, "Add reaches the pushed Book")
	_, books := f.aliasCount(t)
	assert.Equal(t, 1, books, "no second Book")
	book, err := f.store.GetBookDetail(ctx, f.alice.ID, pushed.BookID)
	require.NoError(t, err)
	assert.Equal(t, "Faust", book.Book.Title, "pushes keep owning the title")
	again := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	assert.Equal(t, pushed.BookID, again.BookID)
}

func TestRestoringAPreparedBookWithItsOwnFileIsUpdatedAndStartsNoJob(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	f.prepare(t, first.BookID)
	require.NoError(t, f.store.RemoveBookFromMyBooks(ctx, f.alice.ID, first.BookID))
	jobs := len(f.jobs.submitted)

	again := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "updated", again.Result)
	assert.Len(t, f.jobs.submitted, jobs, "an already-prepared Book gets no job")
	book, err := f.store.GetBookDetail(ctx, f.alice.ID, first.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, book.Disposition, "the Book is restored")

	retry := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	assert.Equal(t, "unchanged", retry.Result, "a retry with nothing changed")
}

func TestARemovedNeverPreparedBookPushedWithItsOwnFileIsStillPrepared(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	require.NoError(t, f.store.RemoveBookFromMyBooks(ctx, f.alice.ID, first.BookID))
	jobs := len(f.jobs.submitted)

	again := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "updated", again.Result)
	assert.Len(t, f.jobs.submitted, jobs+1, "a never-prepared Book is not stranded")
}

func TestAPushThatChangesTheLanguageOfTheCurrentReadingIsRefusedAndChangesNothing(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub, cover: pushCoverImage(t, 300, 300)})
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	bookID := decode(t, first).BookID
	f.prepare(t, bookID)
	_, err := f.store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, f.alice.ID, bookID)
	require.NoError(t, err)
	coverBefore, err := f.store.GetBookCoverResource(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	changed := goodMetadata(uuidOne)
	changed["languages"] = []string{"ita"}
	changed["title"] = "Faust, tradotto"
	other := f.otherEPUB(t, "epub3-main-text")
	filesBefore := libraryFilesOnDisk(t, f.libraryDir)

	response := f.push(t, f.aliceShelf, pushRequest{metadata: changed, epub: other, cover: pushCoverImage(t, 100, 100)})

	require.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
	assert.Equal(t, "language_changed_current", decode(t, response).Reason)
	goal, err := f.store.GetCurrentReading(ctx, f.alice.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, bookID, goal.BookID, "the Current reading stays")
	book, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, "Faust", book.Book.Title)
	assert.Equal(t, "de", book.Book.LanguageTag)
	assert.False(t, book.HasPendingLibraryFile, "the new file is not kept as pending")
	assert.Equal(t, filesBefore, libraryFilesOnDisk(t, f.libraryDir), "the refused file is not kept")
	coverAfter, err := f.store.GetBookCoverResource(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, coverBefore.ContentHash, coverAfter.ContentHash, "a refused push changes no cover")

	// The same language still applies, and a Book that is not the Current
	// reading takes the language change.
	_, err = f.store.Pool().Exec(ctx, `DELETE FROM primary_goals WHERE owner_id = $1`, f.alice.ID)
	require.NoError(t, err)
	applied := f.push(t, f.aliceShelf, pushRequest{metadata: changed, epub: f.epub})
	require.Equal(t, http.StatusOK, applied.Code, applied.Body.String())
}

func TestARefusedFileTooLargeIsAnsweredToAClientStillSendingIt(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	f.service.MaxEPUBBytes = int64(len(f.epub)) - 1
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	metadata, err := writer.CreatePart(textproto.MIMEHeader{"Content-Disposition": {`form-data; name="metadata"`}, "Content-Type": {"application/json"}})
	require.NoError(t, err)
	require.NoError(t, json.NewEncoder(metadata).Encode(goodMetadata(uuidTwo)))
	part, err := writer.CreateFormFile("epub", "book.epub")
	require.NoError(t, err)
	_, err = part.Write(f.epub)
	require.NoError(t, err)
	_, err = part.Write(bytes.Repeat([]byte{0}, 4<<20)) // well past the limit, still within the body bound
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+webauth.CalibrePrefix+"/books", &body)
	require.NoError(t, err)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("X-Auth-User", f.aliceShelf.Library.Username)
	request.Header.Set("X-Auth-Key", f.aliceShelf.Password)

	response, err := server.Client().Do(request)

	require.NoError(t, err, "the client reads the answer instead of a reset")
	defer func() { require.NoError(t, response.Body.Close()) }()
	require.Equal(t, http.StatusUnprocessableEntity, response.StatusCode)
	var answer pushAnswer
	require.NoError(t, json.NewDecoder(response.Body).Decode(&answer))
	assert.Equal(t, "file_too_large", answer.Reason)
}

// A Book added from a Calibre-Web entry before the Calibre book aliases
// existed is converted by migration 105; the next push reaches it, takes over
// its metadata and records provenance, and creates no second Book.
func TestAPushReachesABookConvertedByTheCalibreAliasMigration(t *testing.T) {
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	bookID := f.addCatalogueBook(t, f.alice.ID, "calibre-web", "urn:uuid:"+uuidOne)
	script, err := migrations.FS.ReadFile("000105_calibre_book_aliases_from_catalogue_uuids.up.sql")
	require.NoError(t, err)
	_, err = f.store.Pool().Exec(ctx, string(script))
	require.NoError(t, err)
	calibre, books := f.aliasCount(t)
	require.Equal(t, 1, calibre, "the migration added the alias")
	_, pushed, err := f.store.BookPushProvenance(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	require.False(t, pushed, "the converted Book is not marked pushed")

	// Before a push, catalog sync still gives the converted Book its cover.
	var connectionID string
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT connection_id::text FROM book_aliases WHERE book_id = $1 AND alias_type = 'catalog_entry'`, bookID).Scan(&connectionID))
	observed := time.Now()
	require.NoError(t, f.store.ReconcileCatalogueIndex(ctx, f.alice.ID, connectionID, []domain.CatalogueIndexEntry{{
		ConnectionID: connectionID, EntryIdentifier: "urn:uuid:" + uuidOne, Title: "Old title", Author: "Old author", LanguageTag: "de",
		EPUBHref: "https://calibre-web.example/book.epub", CoverHref: "https://calibre-web.example/cover.png", CoverMediaType: "image/png",
	}}, observed))
	require.NoError(t, f.store.SaveCatalogEntryCover(ctx, domain.CatalogEntryKey{OwnerID: f.alice.ID, ConnectionID: connectionID, EntryIdentifier: "urn:uuid:" + uuidOne},
		observed.Truncate(persistence.CatalogEntryCoverFence), "image/png", 4, 6, "hash-cover", []byte("cover")))
	var selected string
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT COALESCE(max(selected_source_identifier), '') FROM book_covers WHERE owner_id = $1 AND book_id = $2`, f.alice.ID, bookID).Scan(&selected))
	require.Equal(t, "urn:uuid:"+uuidOne, selected, "the converted Book's cover follows catalog sync")

	answer := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	t.Run("the push reaches the converted Book and creates no second one", func(t *testing.T) {
		require.Equal(t, bookID, answer.BookID)
		calibre, booksAfter := f.aliasCount(t)
		require.Equal(t, 1, calibre)
		require.Equal(t, books, booksAfter)
	})
	t.Run("the push records provenance", func(t *testing.T) {
		provenance, pushed, err := f.store.BookPushProvenance(ctx, f.alice.ID, bookID)
		require.NoError(t, err)
		require.True(t, pushed)
		require.NotEmpty(t, provenance.LibraryName)
	})
	t.Run("Calibre's metadata becomes the Book's", func(t *testing.T) {
		book, err := f.store.GetBook(ctx, f.alice.ID, bookID)
		require.NoError(t, err)
		require.Equal(t, "Faust", book.Title)
	})
}
