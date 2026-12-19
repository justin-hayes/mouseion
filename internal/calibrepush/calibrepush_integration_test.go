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
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/calibrepush"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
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

func (r *recordedPreparation) SubmitEPUBAcquisition(_ context.Context, owner, bookID string) (domain.EPUBAcquisitionHandle, error) {
	r.submitted = append(r.submitted, [2]string{owner, bookID})
	return domain.EPUBAcquisitionHandle{JobID: int64(len(r.submitted))}, nil
}

type unusedPreparation struct{}

func (unusedPreparation) SubmitClassicalPreparation(context.Context, string, string) (domain.ClassicalPreparationHandle, error) {
	panic("a pushed EPUB is not classical")
}

func (unusedPreparation) SubmitReadingBookAnalysis(context.Context, string, string, string) (domain.AnalysisJobHandle, error) {
	panic("a pushed Book has no source to analyse yet")
}

type pushFixture struct {
	store       *persistence.PostgresStore
	handler     http.Handler
	jobs        *recordedPreparation
	files       libraryfile.Store
	objects     *objectstoretest.Fake
	service     *calibrepush.Service
	epub        []byte
	alice, bob  domain.User
	aliceShelf  auth.CalibreCredential
	bobShelf    auth.CalibreCredential
	libraryAuth *auth.CalibreService
}

func newPushFixture(t *testing.T, capabilities analyzer.CapabilityProvider) *pushFixture {
	t.Helper()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	alice, err := store.CreateUser(ctx, "push-alice")
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "push-bob")
	require.NoError(t, err)
	libraries := auth.NewCalibreService(store, time.Now)
	aliceShelf, err := libraries.IssueCalibreLibrary(ctx, alice.ID, "Alice shelf")
	require.NoError(t, err)
	bobShelf, err := libraries.IssueCalibreLibrary(ctx, bob.ID, "Bob shelf")
	require.NoError(t, err)
	jobs := &recordedPreparation{}
	preparation, err := readingintent.NewPreparation(readingintent.PreparationConfig{Classical: unusedPreparation{}, Analysis: unusedPreparation{}, EPUBAcquisition: jobs})
	require.NoError(t, err)
	objects := objectstoretest.NewFake(time.Now)
	files := libraryfile.NewStore(objects)
	push := &calibrepush.Service{
		Store: store, Preparation: preparation, Capabilities: capabilities,
		Files: files, Clock: time.Now,
	}
	return &pushFixture{
		store: store, handler: webauth.NewCalibre(libraries, push, http.HandlerFunc(push.ServeCheck)), jobs: jobs, files: files, objects: objects, service: push,
		epub:  decidedEPUB(t),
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
	return f.post(t, webauth.CalibrePrefix+"/books", credential, request)
}

func (f *pushFixture) check(t *testing.T, credential auth.CalibreCredential, request pushRequest) *httptest.ResponseRecorder {
	t.Helper()
	return f.post(t, webauth.CalibrePrefix+"/books/check", credential, request)
}

func (f *pushFixture) post(t *testing.T, target string, credential auth.CalibreCredential, request pushRequest) *httptest.ResponseRecorder {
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
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, &body)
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
		"languages": []string{"deu"}, "plugin_version": webauth.CalibrePluginVersion,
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
	t.Parallel()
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
	assert.Equal(t, domain.MyBookBucketToRead, book.WorkflowBucket())
	assert.Equal(t, domain.MetadataProvenanceCalibrePush, book.Book.MetadataProvenance)
	assert.Nil(t, book.Acquired, "preparation is submitted, not run")

	t.Run("submits preparation once through the reading-intent seam", func(t *testing.T) {
		assert.Equal(t, [][2]string{{f.alice.ID, answer.BookID}}, f.jobs.submitted)
	})

	t.Run("keeps the Library file byte for byte under its SHA-256", func(t *testing.T) {
		pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, answer.BookID)
		require.NoError(t, err)
		kept, err := f.files.Read(ctx, pending.SHA256)
		require.NoError(t, err)
		assert.Equal(t, f.epub, kept)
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

	t.Run("names the Book by a Calibre-book alias", func(t *testing.T) {
		var aliasType, value string
		require.NoError(t, f.store.Pool().QueryRow(ctx,
			`SELECT alias_type, value FROM book_aliases WHERE owner_id = $1 AND book_id = $2`, f.alice.ID, answer.BookID).Scan(&aliasType, &value))
		assert.Equal(t, domain.AliasCalibreBook, aliasType)
		assert.Equal(t, uuidOne, value)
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
	t.Parallel()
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
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	devices := auth.NewDeviceService(f.store, time.Now)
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

func TestCheckEndpointWritesNothing(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	declared := testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-main-text"))

	response := f.check(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: declared, cover: []byte("not an image")})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	assert.Equal(t, "application/json", response.Header().Get("Content-Type"))
	var report epub.PushCheck
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &report))
	assert.Equal(t, epub.PushCheck{
		EPUBVersion:      "3.0",
		Extractable:      true,
		MainTextDecision: "declared",
		MainTextSource:   "landmarks",
		Units: []epub.PushCheckUnit{
			{Title: "Vorwort", Characters: 26, MainText: false},
			{Title: "Kapitel eins", Characters: 38, MainText: true},
			{Title: "Kapitel zwei", Characters: 38, MainText: true},
			{Title: "Bibliographie", Characters: 35, MainText: false},
		},
	}, report)

	books, err := f.store.ListMyBooks(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Empty(t, books, "a check creates no Book")
	assert.Empty(t, f.jobs.submitted, "a check enqueues no job")
	assert.Empty(t, f.storedFiles(t), "a check keeps no file or cover")
	assert.Equal(t, map[string]int{"books": 0, "book_aliases": 0, "library_files": 0, "book_push_provenance": 0},
		f.rowCounts(t, "books", "book_aliases", "library_files", "book_push_provenance"))
	libraries, err := f.store.ListCalibreLibraries(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Nil(t, libraries[0].LastPushAt)
}

func TestCheckReportsTheCurrentLibraryFilesBytesWithoutWrites(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	confirmed := goodMetadata(uuidOne)
	confirmed["main_text_confirmed"] = true
	pushed := f.push(t, f.aliceShelf, pushRequest{metadata: confirmed, epub: undecidedEPUB(t)})
	require.Equal(t, http.StatusOK, pushed.Code, pushed.Body.String())
	bookID := decode(t, pushed).BookID
	f.prepare(t, bookID)
	beforeFiles := f.libraryFiles(t, bookID)
	beforeObjects := f.storedFiles(t)
	beforeJobs := len(f.jobs.submitted)

	response := f.check(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: undecidedEPUB(t)})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var report epub.PushCheck
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &report))
	assert.True(t, report.SameAsCurrentLibraryFile)
	assert.Equal(t, "none", report.MainTextDecision)
	assert.Equal(t, "epub2", report.UndeclaredReason)
	assert.Equal(t, beforeFiles, f.libraryFiles(t, bookID), "the check changes no Library file")
	assert.Equal(t, beforeObjects, f.storedFiles(t))
	assert.Len(t, f.jobs.submitted, beforeJobs)
}

func TestRefusedAndMalformedPushesCreateNothing(t *testing.T) {
	t.Parallel()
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
	assert.Empty(t, f.storedFiles(t), "a refused push keeps no file")
	libraries, err := f.store.ListCalibreLibraries(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Nil(t, libraries[0].LastPushAt)
	assert.Equal(t, map[string]int{"books": 0, "book_aliases": 0, "library_files": 0, "book_push_provenance": 0},
		f.rowCounts(t, "books", "book_aliases", "library_files", "book_push_provenance"))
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

func TestAnEPUBOverTheSizeLimitIsRefusedAndCreatesNothing(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	f.service.MaxEPUBBytes = int64(len(f.epub)) - 1

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})

	assert.Equal(t, http.StatusRequestEntityTooLarge, response.Code, response.Body.String())
	assert.Equal(t, "file_too_large", decode(t, response).Reason)
	books, err := f.store.ListMyBooks(context.Background(), f.alice.ID)
	require.NoError(t, err)
	assert.Empty(t, books)
	assert.Empty(t, f.storedFiles(t))
}

func TestAnEPUBWhoseMimetypeEntryIsNotFirstIsAccepted(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	late := decidedEPUBWithMimetypeLast(t)

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: late})

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Len(t, f.storedFiles(t), 1, "the file is kept as pushed")
}

func TestThePushLimitIsTheRetainedEPUBLimit(t *testing.T) {
	t.Parallel()
	assert.Equal(t, calibrepush.MaxEPUBBytes, int64(100<<20))
	assert.Equal(t, calibrepush.MaxEPUBBytes, epub.DefaultRetainedLimit)
}

func TestAnEPUBAtTheSizeLimitIsAccepted(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	f.service.MaxEPUBBytes = int64(len(f.epub))

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func TestAnUnavailableCapabilityProviderFailsThePushWithoutCreatingAnything(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.CapabilityProvider{Err: errors.New("nlp down")})

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})

	assert.Equal(t, http.StatusInternalServerError, response.Code)
	books, err := f.store.ListMyBooks(context.Background(), f.alice.ID)
	require.NoError(t, err)
	assert.Empty(t, books)
	assert.Empty(t, f.storedFiles(t))
}

func TestALanguageTheNLPServiceListsAsNotReadyIsRefused(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.CapabilityProvider{Value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{
		{Language: "de", Ready: false},
	}}})

	response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})

	assert.Equal(t, http.StatusUnprocessableEntity, response.Code)
	assert.Equal(t, "language_not_ready", decode(t, response).Reason)
}

func TestRevokingACalibreLibraryStopsItsPushesButKeepsItsBooksAndFiles(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	pushed := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})
	require.Equal(t, http.StatusOK, pushed.Code)
	bookID := decode(t, pushed).BookID
	pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, bookID)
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
	keptBytes, err := f.files.Read(ctx, pending.SHA256)
	require.NoError(t, err, "revoking keeps the Library file in the object store")
	assert.Equal(t, f.epub, keptBytes)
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

func (f *pushFixture) hasObject(t *testing.T, content []byte) bool {
	t.Helper()
	has, err := f.files.Has(t.Context(), sha256Hex(content))
	require.NoError(t, err)
	return has
}

// storedFiles lists the Library file object keys in the fake store.
func (f *pushFixture) storedFiles(t *testing.T) []string {
	t.Helper()
	page, err := f.objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	keys := make([]string, len(page.Objects))
	for i, object := range page.Objects {
		keys[i] = object.Key
	}
	return keys
}

// prepare imports the Book's pending Library file, as the acquisition worker
// does, so the Book is in Reading with a current Library file.
func (f *pushFixture) prepare(t *testing.T, bookID string) {
	t.Helper()
	pending, err := f.store.GetPendingLibraryFile(context.Background(), f.alice.ID, bookID)
	require.NoError(t, err)
	f.complete(t, bookID, pending)
}

// importLibraryFile imports file as the acquisition worker does and returns
// the content revision it created, without touching the Library file row.
func (f *pushFixture) importLibraryFile(t *testing.T, bookID string, file domain.LibraryFile) string {
	t.Helper()
	ctx := context.Background()
	content, err := f.files.Read(ctx, file.SHA256)
	require.NoError(t, err)
	imported, err := epub.ImportBytes(ctx, epub.NewService(f.store, time.Now), f.alice.ID, "de", bookID, epub.LocalFile{
		Content: content, Size: file.Size, Digest: "sha256:" + file.SHA256, DocumentDigest: file.DocumentDigest, DocumentDigestOrigin: domain.DocumentDigestOriginLibraryFile,
	})
	require.NoError(t, err)
	return imported.Source.ContentRevisionID
}

// complete imports file and makes it the Book's current Library file.
func (f *pushFixture) complete(t *testing.T, bookID string, file domain.LibraryFile) {
	t.Helper()
	revisionID := f.importLibraryFile(t, bookID, file)
	_, err := f.store.CompleteLibraryFile(context.Background(), f.alice.ID, bookID, file, revisionID)
	require.NoError(t, err)
}

// mainTextConfirmedAt reads the recorded Main text confirmation time of the
// Book's Library file in the given state, or nil when the column is NULL.
func (f *pushFixture) mainTextConfirmedAt(t *testing.T, bookID, state string) *time.Time {
	t.Helper()
	var at *time.Time
	require.NoError(t, f.store.Pool().QueryRow(context.Background(),
		`SELECT main_text_confirmed_at FROM library_files WHERE owner_id = $1 AND book_id = $2 AND state = $3`,
		f.alice.ID, bookID, state).Scan(&at))
	return at
}

func TestAPushOfNewBytesForAKnownBookIsItsPendingFileAndPreparesIt(t *testing.T) {
	t.Parallel()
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
	assert.True(t, f.hasObject(t, f.epub))
	assert.True(t, f.hasObject(t, other))
	assert.Len(t, f.jobs.submitted, 2, "the new file's preparation is submitted for a Book already in Reading")
}

func TestASecondNewFileReplacesThePendingOneAndLeavesItsObjectForTheSweep(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	f.prepare(t, first.BookID)
	second := f.otherEPUB(t, "epub3-main-text")
	third := f.otherEPUB(t, "epub3-gutenberg")
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: second}).Code)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: third})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	assert.Equal(t, "new_file", decode(t, again).Result)
	assert.Equal(t, map[string]string{"current": sha256Hex(f.epub), "pending": sha256Hex(third)}, f.libraryFiles(t, first.BookID))
	assert.True(t, f.hasObject(t, second), "the replaced pending file's object stays until the sweep")
	assert.True(t, f.hasObject(t, third))
	assert.True(t, f.hasObject(t, f.epub))
}

func TestAReplacedPendingFileAnotherLearnerReferencesStaysInTheBucket(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	shared := f.otherEPUB(t, "epub3-main-text")
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: shared}).Code)
	require.Equal(t, http.StatusOK, f.push(t, f.bobShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: shared}).Code)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.otherEPUB(t, "epub3-gutenberg")})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	assert.Equal(t, "new_file", decode(t, again).Result)
	assert.True(t, f.hasObject(t, shared), "Bob's Book still names the file")
}

func TestPushingBackTheCurrentFileCancelsThePendingOneAndLeavesItsObjectForTheSweep(t *testing.T) {
	t.Parallel()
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
	assert.True(t, f.hasObject(t, other), "the cancelled file's object stays until the sweep")
	assert.True(t, f.hasObject(t, f.epub))
	assert.Len(t, f.jobs.submitted, jobs, "the current file needs no preparation")
}

func TestACancelledPendingFileAnotherLearnerReferencesStaysInTheBucket(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	f.prepare(t, first.BookID)
	shared := f.otherEPUB(t, "epub3-main-text")
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: shared}).Code)
	require.Equal(t, http.StatusOK, f.push(t, f.bobShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: shared}).Code)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	assert.Equal(t, "updated", decode(t, again).Result)
	assert.True(t, f.hasObject(t, shared), "Bob's Book still names the file")
}

func TestARefusedPushWithNewBytesLeavesStoredObjectsUnchanged(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub}).Code)
	before := f.storedFiles(t)
	require.Len(t, before, 1)

	german := goodMetadata(uuidOne)
	german["languages"] = []string{"eng"}
	again := f.push(t, f.aliceShelf, pushRequest{metadata: german, epub: f.otherEPUB(t, "epub3-main-text")})

	require.Equal(t, http.StatusUnprocessableEntity, again.Code)
	assert.Equal(t, before, f.storedFiles(t), "a refused push keeps no file")
}

func TestARepeatPushOfTheSameFileLeavesStoredObjectsUnchanged(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	require.Equal(t, http.StatusOK, f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub}).Code)
	before := f.storedFiles(t)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})

	require.Equal(t, http.StatusOK, again.Code)
	assert.Equal(t, before, f.storedFiles(t), "the file stays for the Book that references it")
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
	t.Parallel()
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
	t.Parallel()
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

// rowCounts returns the row count of each named table.
func (f *pushFixture) rowCounts(t *testing.T, tables ...string) map[string]int {
	t.Helper()
	counts := make(map[string]int, len(tables))
	for _, table := range tables {
		var rows int
		require.NoError(t, f.store.Pool().QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&rows), table)
		counts[table] = rows
	}
	return counts
}

func TestARepeatPushUpdatesMetadataFromCalibreWithoutARevisionOrAJob(t *testing.T) {
	t.Parallel()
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
	assert.Equal(t, domain.MyBookBucketToRead, book.WorkflowBucket())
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
	t.Parallel()
	for name, markRead := range map[string]bool{"To Read": false, "Read": true} {
		t.Run(name, func(t *testing.T) {
			f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
			ctx := context.Background()
			first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
			if markRead {
				require.NoError(t, f.store.MarkBookPreviouslyRead(ctx, f.alice.ID, first.BookID, time.Now()))
			}
			before, err := f.store.GetBookDetail(ctx, f.alice.ID, first.BookID)
			require.NoError(t, err)
			changed := goodMetadata(uuidOne)
			changed["title"] = "Faust, corrected"

			second := f.pushOK(t, f.aliceShelf, changed)

			assert.Equal(t, "updated", second.Result)
			after, err := f.store.GetBookDetail(ctx, f.alice.ID, first.BookID)
			require.NoError(t, err)
			assert.Equal(t, before.WorkflowBucket(), after.WorkflowBucket())
			var completions int
			require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE book_id = $1`, first.BookID).Scan(&completions))
			assert.Equal(t, map[bool]int{false: 0, true: 1}[markRead], completions)
		})
	}

	t.Run("the Current reading", func(t *testing.T) {
		f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
		ctx := context.Background()
		first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
		seedProjectionCurrent(t, ctx, f.store, f.alice.ID, first.BookID)
		changed := goodMetadata(uuidOne)
		changed["title"] = "Faust, corrected"

		second := f.pushOK(t, f.aliceShelf, changed)

		assert.Equal(t, "updated", second.Result)
		goal, err := f.store.GetCurrentReadingAcrossLanguages(ctx, f.alice.ID)
		require.NoError(t, err)
		assert.Equal(t, first.BookID, goal.BookID)
	})
}

func TestASecondCalibreLibraryOfTheSameLearnerReachesTheSameBook(t *testing.T) {
	t.Parallel()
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

// oldPluginAsReadMetadata is what a plugin from before Send as read was
// removed sends for Send as read (#3139).
func oldPluginAsReadMetadata() map[string]any {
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

func TestANewBookSentAsReadByAnOldPluginIsToReadWithNoRecord(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())

	answer := f.pushOK(t, f.aliceShelf, oldPluginAsReadMetadata())

	assert.Equal(t, "added", answer.Result)
	book, err := f.store.GetBookDetail(context.Background(), f.alice.ID, answer.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketToRead, book.WorkflowBucket())
	assert.Zero(t, f.previouslyRead(t, answer.BookID))
	assert.Equal(t, [][2]string{{f.alice.ID, answer.BookID}}, f.jobs.submitted)
}

// addAliasedBook seeds the owner's To Read Book with the Calibre book alias a
// push records (ADR 0144): alias_type 'calibre_book', namespace
// 'calibre_uuid', no connection. The rows are written directly because the
// push writes the alias itself only for a Book it creates.
func (f *pushFixture) addAliasedBook(t *testing.T, owner string) string {
	t.Helper()
	ctx := context.Background()
	book, err := f.store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: "Old title", Author: "Old author", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageTag: "de",
	})
	require.NoError(t, err)
	_, err = f.store.Pool().Exec(ctx,
		`INSERT INTO book_aliases(owner_id, book_id, alias_type, namespace, value) VALUES ($1, $2, 'calibre_book', 'calibre_uuid', $3)`,
		owner, book.ID, uuidOne)
	require.NoError(t, err)
	return book.ID
}

func (f *pushFixture) aliasCount(t *testing.T) (calibre, books int) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM book_aliases WHERE alias_type = 'calibre_book'`).Scan(&calibre))
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*) FROM books`).Scan(&books))
	return calibre, books
}

func TestAPushReachesTheBookThatAlreadyCarriesItsCalibreBookAlias(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	bookID := f.addAliasedBook(t, f.alice.ID)
	require.NoError(t, f.store.MarkBookPreviouslyRead(ctx, f.alice.ID, bookID, time.Now()))
	before, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
	require.NoError(t, err)

	answer := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "new_file", answer.Result)
	assert.Equal(t, bookID, answer.BookID)
	calibre, books := f.aliasCount(t)
	assert.Equal(t, 1, calibre, "the seed alias is the only one")
	assert.Equal(t, 1, books, "no second Book")
	pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.NotEmpty(t, pending.ID)
	after, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, before.WorkflowBucket(), after.WorkflowBucket())
	assert.Equal(t, "Faust", after.Book.Title, "Calibre's metadata is the Book's")
	provenance, pushed, err := f.store.BookPushProvenance(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	require.True(t, pushed, "the push records provenance")
	assert.NotEmpty(t, provenance.LibraryName)

	again := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	assert.Equal(t, "unchanged", again.Result, "the next push finds the Calibre-book alias")
	assert.Equal(t, bookID, again.BookID)
}

func TestAnotherLearnersCalibreBookIsNeverFound(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	bobBook := f.addAliasedBook(t, f.bob.ID)

	answer := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "added", answer.Result)
	assert.NotEqual(t, bobBook, answer.BookID)
	_, err := f.store.GetPendingLibraryFile(context.Background(), f.bob.ID, bobBook)
	require.ErrorIs(t, err, domain.ErrNotFound, "the other learner's Book is untouched")
}

func TestAPushForAnAliasedBookInReadingKeepsItsCurrentReadingAndPreparesIt(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	bookID := f.addAliasedBook(t, f.alice.ID)
	seedProjectionCurrent(t, ctx, f.store, f.alice.ID, bookID)

	answer := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))

	assert.Equal(t, "new_file", answer.Result)
	goal, err := f.store.GetCurrentReadingAcrossLanguages(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Equal(t, bookID, goal.BookID)
	assert.Len(t, f.jobs.submitted, 1)
}

func TestAPushThatChangesTheLanguageOfTheCurrentReadingIsAcceptedAndTheProjectionFollows(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.pushOK(t, f.aliceShelf, goodMetadata(uuidOne))
	bookID := first.BookID
	f.prepare(t, bookID)
	seedProjectionCurrent(t, ctx, f.store, f.alice.ID, bookID)
	current, err := f.store.GetCurrentReadingAcrossLanguages(ctx, f.alice.ID)
	require.NoError(t, err)
	require.Equal(t, bookID, current.BookID)
	changed := goodMetadata(uuidOne)
	changed["languages"] = []string{"ita"}
	changed["title"] = "Faust, tradotto"
	other := f.otherEPUB(t, "epub3-main-text")

	response := f.push(t, f.aliceShelf, pushRequest{metadata: changed, epub: other})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, "new_file", decode(t, response).Result)
	book, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, "Faust, tradotto", book.Book.Title)
	assert.Equal(t, "it", book.Book.LanguageTag)
	assert.True(t, book.HasPendingLibraryFile, "the changed file is kept as pending")
	moved, err := f.store.GetCurrentReadingAcrossLanguages(ctx, f.alice.ID)
	require.NoError(t, err)
	assert.Equal(t, bookID, moved.BookID, "the Current reading follows the Book's new language")
}

func TestARefusedFileTooLargeIsAnsweredToAClientStillSendingIt(t *testing.T) {
	t.Parallel()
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
	require.Equal(t, http.StatusRequestEntityTooLarge, response.StatusCode)
	var answer pushAnswer
	require.NoError(t, json.NewDecoder(response.Body).Decode(&answer))
	assert.Equal(t, "file_too_large", answer.Reason)
}

func TestPushRefusesAnUnextractableNewFile(t *testing.T) {
	t.Parallel()
	for name, confirmed := range map[string]bool{"without confirmation": false, "with confirmation": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
			ctx := context.Background()
			metadata := goodMetadata(uuidTwo)
			if confirmed {
				metadata["main_text_confirmed"] = true
			}

			response := f.push(t, f.aliceShelf, pushRequest{metadata: metadata, epub: f.contractEPUB(t, "no_identifier")})

			assert.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
			assert.Equal(t, "not_extractable", decode(t, response).Reason)
			books, err := f.store.ListMyBooks(ctx, f.alice.ID)
			require.NoError(t, err)
			assert.Empty(t, books)
			assert.Equal(t, map[string]int{"book_aliases": 0, "library_files": 0},
				f.rowCounts(t, "book_aliases", "library_files"))
			assert.Empty(t, f.storedFiles(t), "a refused push keeps no file")
			assert.Empty(t, f.jobs.submitted, "a refused push submits no preparation")
			libraries, err := f.store.ListCalibreLibraries(ctx, f.alice.ID)
			require.NoError(t, err)
			assert.Nil(t, libraries[0].LastPushAt)
		})
	}

	t.Run("an existing Book's different file", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
		ctx := context.Background()
		first := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})
		require.Equal(t, http.StatusOK, first.Code, first.Body.String())
		bookID := decode(t, first).BookID
		f.prepare(t, bookID)
		beforeFiles := f.libraryFiles(t, bookID)
		beforeBook, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
		require.NoError(t, err)
		beforeObjects := f.storedFiles(t)
		beforeJobs := len(f.jobs.submitted)
		changed := goodMetadata(uuidOne)
		changed["title"] = "Faust, altered"
		changed["main_text_confirmed"] = true

		response := f.push(t, f.aliceShelf, pushRequest{metadata: changed, epub: f.contractEPUB(t, "no_identifier")})

		assert.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
		assert.Equal(t, "not_extractable", decode(t, response).Reason)
		assert.Equal(t, beforeFiles, f.libraryFiles(t, bookID), "the current file is unchanged and no pending file is added")
		afterBook, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
		require.NoError(t, err)
		assert.Equal(t, beforeBook.Book.Title, afterBook.Book.Title)
		assert.Equal(t, beforeObjects, f.storedFiles(t))
		assert.Len(t, f.jobs.submitted, beforeJobs)
	})
}

func TestPushRefusesAnUndecidedNewFile(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()

	t.Run("a new Book", func(t *testing.T) {
		response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: undecidedEPUB(t)})

		assert.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
		assert.Equal(t, "main_text_undeclared", decode(t, response).Reason)
		books, err := f.store.ListMyBooks(ctx, f.alice.ID)
		require.NoError(t, err)
		assert.Empty(t, books)
		assert.Equal(t, map[string]int{"book_aliases": 0, "library_files": 0},
			f.rowCounts(t, "book_aliases", "library_files"))
		assert.Empty(t, f.storedFiles(t), "a refused push keeps no file")
		assert.Empty(t, f.jobs.submitted, "a refused push submits no preparation")
		libraries, err := f.store.ListCalibreLibraries(ctx, f.alice.ID)
		require.NoError(t, err)
		assert.Nil(t, libraries[0].LastPushAt)
	})

	t.Run("an existing Book's different file", func(t *testing.T) {
		first := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub, cover: pushCoverImage(t, 1200, 1800)})
		require.Equal(t, http.StatusOK, first.Code, first.Body.String())
		bookID := decode(t, first).BookID
		f.prepare(t, bookID)
		beforeFiles := f.libraryFiles(t, bookID)
		beforeBook, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
		require.NoError(t, err)
		beforeCover, err := f.store.GetBookCoverResource(ctx, f.alice.ID, bookID)
		require.NoError(t, err)
		beforeObjects := f.storedFiles(t)
		beforeJobs := len(f.jobs.submitted)
		changed := goodMetadata(uuidOne)
		changed["title"] = "Faust, altered"
		changed["authors"] = []string{"Someone Else"}

		response := f.push(t, f.aliceShelf, pushRequest{metadata: changed, epub: undecidedEPUB(t), cover: pushCoverImage(t, 300, 300)})

		assert.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
		assert.Equal(t, "main_text_undeclared", decode(t, response).Reason)
		assert.Equal(t, beforeFiles, f.libraryFiles(t, bookID), "the current file is unchanged and no pending file is added")
		afterBook, err := f.store.GetBookDetail(ctx, f.alice.ID, bookID)
		require.NoError(t, err)
		assert.Equal(t, beforeBook.Book.Title, afterBook.Book.Title)
		assert.Equal(t, beforeBook.Book.Author, afterBook.Book.Author)
		afterCover, err := f.store.GetBookCoverResource(ctx, f.alice.ID, bookID)
		require.NoError(t, err)
		assert.Equal(t, beforeCover.ContentHash, afterCover.ContentHash)
		assert.Equal(t, beforeObjects, f.storedFiles(t))
		assert.Len(t, f.jobs.submitted, beforeJobs)
	})
}

func TestPushAcceptsAConfirmedFileAndRecordsIt(t *testing.T) {
	t.Parallel()
	t.Run("the pending file keeps the confirmation when it becomes current", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
		ctx := context.Background()
		confirmed := goodMetadata(uuidOne)
		confirmed["main_text_confirmed"] = true
		response := f.push(t, f.aliceShelf, pushRequest{metadata: confirmed, epub: undecidedEPUB(t)})
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		answer := decode(t, response)
		assert.Equal(t, "added", answer.Result)
		pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, answer.BookID)
		require.NoError(t, err)
		require.NotNil(t, pending.MainTextConfirmedAt)
		recorded := *pending.MainTextConfirmedAt
		assert.WithinDuration(t, time.Now(), recorded, time.Minute)
		pendingAt := f.mainTextConfirmedAt(t, answer.BookID, "pending")
		require.NotNil(t, pendingAt)
		assert.True(t, pendingAt.Equal(recorded))

		f.prepare(t, answer.BookID)

		currentAt := f.mainTextConfirmedAt(t, answer.BookID, "current")
		require.NotNil(t, currentAt)
		assert.True(t, currentAt.Equal(recorded), "the promoted current row keeps the confirmation")
	})

	t.Run("the fallback current insert keeps the confirmation when a newer push replaced the pending row", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
		ctx := context.Background()
		secondConfirmed := goodMetadata(uuidTwo)
		secondConfirmed["main_text_confirmed"] = true
		response := f.push(t, f.aliceShelf, pushRequest{metadata: secondConfirmed, epub: undecidedEPUB(t)})
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		bookID := decode(t, response).BookID
		firstPending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, bookID)
		require.NoError(t, err)
		require.NotNil(t, firstPending.MainTextConfirmedAt)
		recorded := *firstPending.MainTextConfirmedAt
		replacement := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidTwo), epub: f.epub})
		require.Equal(t, http.StatusOK, replacement.Code, replacement.Body.String())

		revisionID := f.importLibraryFile(t, bookID, firstPending)
		_, err = f.store.CompleteLibraryFile(ctx, f.alice.ID, bookID, firstPending, revisionID)
		require.NoError(t, err)

		currentAt := f.mainTextConfirmedAt(t, bookID, "current")
		require.NotNil(t, currentAt)
		assert.True(t, currentAt.Equal(recorded), "the directly inserted current row keeps the confirmation")
	})
}

func TestPushOfTheCurrentBytesNeedsNoDecision(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	confirmed := goodMetadata(uuidOne)
	confirmed["main_text_confirmed"] = true
	first := f.push(t, f.aliceShelf, pushRequest{metadata: confirmed, epub: undecidedEPUB(t)})
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	bookID := decode(t, first).BookID
	f.prepare(t, bookID)
	revisions, files := f.counts(t)
	beforeFiles := f.libraryFiles(t, bookID)
	beforeConfirmed := f.mainTextConfirmedAt(t, bookID, "current")
	require.NotNil(t, beforeConfirmed)
	beforeObjects := f.storedFiles(t)
	beforeJobs := len(f.jobs.submitted)

	again := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: undecidedEPUB(t)})

	require.Equal(t, http.StatusOK, again.Code, again.Body.String())
	assert.Equal(t, "unchanged", decode(t, again).Result)
	afterRevisions, afterFiles := f.counts(t)
	assert.Equal(t, revisions, afterRevisions, "no new content revision")
	assert.Equal(t, files, afterFiles, "no new Library file")
	assert.Equal(t, beforeFiles, f.libraryFiles(t, bookID))
	afterConfirmed := f.mainTextConfirmedAt(t, bookID, "current")
	require.NotNil(t, afterConfirmed)
	assert.True(t, afterConfirmed.Equal(*beforeConfirmed), "the recorded confirmation is unchanged")
	assert.Equal(t, beforeObjects, f.storedFiles(t))
	assert.Len(t, f.jobs.submitted, beforeJobs)
}

func TestAPushRelyingOnTheSameBytesExemptionIsRevalidatedUnderTheWriteLock(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
	ctx := context.Background()
	first := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(uuidOne), epub: f.epub})
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	bookID := decode(t, first).BookID
	f.prepare(t, bookID)
	beforeFiles := f.libraryFiles(t, bookID)
	beforeObjects := f.storedFiles(t)
	other := f.otherEPUB(t, "epub3-gutenberg")
	push := domain.CalibrePushBook{
		OwnerID: f.alice.ID, CalibreLibraryID: f.aliceShelf.Library.ID, CalibreUUID: uuidOne,
		Title: "Faust", Author: "Johann Wolfgang von Goethe & A. Translator", Language: "de",
		File: domain.LibraryFile{
			SHA256: sha256Hex(other), DocumentDigest: download.PartialMD5Of(other), Size: int64(len(other)),
		},
		RequireCurrentLibraryFile: true,
	}

	t.Run("a different current file refuses the exemption", func(t *testing.T) {
		_, err := f.store.PushCalibreBook(ctx, push)

		require.ErrorIs(t, err, domain.ErrCurrentLibraryFileChanged)
		assert.Equal(t, beforeFiles, f.libraryFiles(t, bookID))
		assert.Equal(t, beforeObjects, f.storedFiles(t))
		assert.Equal(t, map[string]int{"book_aliases": 1, "library_files": 1},
			f.rowCounts(t, "book_aliases", "library_files"))
	})

	t.Run("the same current file still accepts the exemption", func(t *testing.T) {
		push.File.SHA256 = sha256Hex(f.epub)
		push.File.DocumentDigest = download.PartialMD5Of(f.epub)
		push.File.Size = int64(len(f.epub))

		result, err := f.store.PushCalibreBook(ctx, push)

		require.NoError(t, err)
		assert.Equal(t, domain.CalibrePushUnchanged, result.Outcome)
		assert.Equal(t, beforeFiles, f.libraryFiles(t, bookID))
	})
}

func TestPushAcceptsDeclaredAndRecognisedFilesWithoutConfirmation(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fixture string
		uuid    string
	}{
		"declared":   {fixture: "epub3-edge-cases", uuid: uuidOne},
		"recognised": {fixture: "epub3-gutenberg", uuid: uuidTwo},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
			ctx := context.Background()
			content := testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", tc.fixture))

			response := f.push(t, f.aliceShelf, pushRequest{metadata: goodMetadata(tc.uuid), epub: content})

			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			answer := decode(t, response)
			assert.Equal(t, "added", answer.Result)
			pending, err := f.store.GetPendingLibraryFile(ctx, f.alice.ID, answer.BookID)
			require.NoError(t, err)
			assert.Nil(t, pending.MainTextConfirmedAt)
			assert.Nil(t, f.mainTextConfirmedAt(t, answer.BookID, "pending"))
		})
	}
}
