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
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/calibrepush"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const unitUUID = "11111111-2222-3333-4444-555555555555"

// oneLibrary verifies the one Calibre library credential "shelf"/"secret".
type oneLibrary struct{}

func (oneLibrary) AuthenticateCalibreLibrary(_ context.Context, username, key string) (auth.CalibreIdentity, error) {
	if username != "shelf" || key != "secret" {
		return auth.CalibreIdentity{}, auth.ErrInvalidCalibreCredential
	}
	return auth.CalibreIdentity{OwnerID: "owner", Library: domain.CalibreLibrary{ID: "library"}}, nil
}

// fakeStore records pushes and fails where told.
type fakeStore struct {
	result             domain.CalibrePushResult
	pushErr, detailErr error
	pushes             []domain.CalibrePushBook
	detail             domain.MyBook
	detailedCalls      int
	currentSHA         string
	currentFound       bool
	currentSHAErr      error
	currentOwner       string
	currentUUID        string
	// exemptionChanged makes a push that requires the current Library file
	// fail the way the store does when preparation promoted another file.
	exemptionChanged bool
}

func (s *fakeStore) PushCalibreBook(_ context.Context, push domain.CalibrePushBook) (domain.CalibrePushResult, error) {
	if push.RequireCurrentLibraryFile && s.exemptionChanged {
		return domain.CalibrePushResult{}, domain.ErrCurrentLibraryFileChanged
	}
	s.pushes = append(s.pushes, push)
	return s.result, s.pushErr
}

func (s *fakeStore) GetBookDetail(context.Context, string, string) (domain.MyBook, error) {
	s.detailedCalls++
	return s.detail, s.detailErr
}

func (s *fakeStore) CurrentPushedLibraryFileSHA256(_ context.Context, owner, uuid string) (string, bool, error) {
	s.currentOwner, s.currentUUID = owner, uuid
	return s.currentSHA, s.currentFound, s.currentSHAErr
}

// failingObjects fails every Put and delegates the rest.
type failingObjects struct {
	objectstore.Store
	putErr error
}

func (f failingObjects) Put(ctx context.Context, key string, data []byte) error {
	if f.putErr != nil {
		return f.putErr
	}
	return f.Store.Put(ctx, key, data)
}

type fakePreparer struct {
	kind     readingintent.SubmissionKind
	prepared int
}

func (p *fakePreparer) Prepare(context.Context, string, domain.MyBook) readingintent.Submission {
	p.prepared++
	return readingintent.Submission{Kind: p.kind}
}

type unitFixture struct {
	store    *fakeStore
	preparer *fakePreparer
	service  *calibrepush.Service
	objects  *objectstoretest.Fake
}

func newUnitFixture(t *testing.T) *unitFixture {
	t.Helper()
	store := &fakeStore{result: domain.CalibrePushResult{BookID: "book", Outcome: domain.CalibrePushAdded}}
	preparer := &fakePreparer{kind: readingintent.SubmissionQueued}
	objects := objectstoretest.NewFake(time.Now)
	return &unitFixture{store: store, preparer: preparer, objects: objects, service: &calibrepush.Service{
		Store: store, Preparation: preparer, Capabilities: analyzertest.ReadyDepparseCapabilityProvider(),
		Files: libraryfile.NewStore(objects), Clock: time.Now,
	}}
}

// part is one multipart part: its form name and body.
type part struct {
	name string
	body []byte
}

func metadataPart(t *testing.T, fields map[string]any) part {
	t.Helper()
	meta := map[string]any{"uuid": unitUUID, "title": "Faust", "authors": []string{"Goethe"}, "languages": []string{"deu"}}
	maps.Copy(meta, fields)
	body, err := json.Marshal(meta)
	require.NoError(t, err)
	return part{"metadata", body}
}

func unitEPUB(t *testing.T, firstEntry string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(firstEntry)
	require.NoError(t, err)
	_, err = w.Write([]byte("application/epub+zip"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// decidedEPUB packages the declared epub3-edge-cases fixture.
func decidedEPUB(t *testing.T) []byte {
	t.Helper()
	return testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-edge-cases"))
}

// decidedEPUBWithMimetypeLast packages the same declared fixture with its
// mimetype entry written last, which the container check allows.
func decidedEPUBWithMimetypeLast(t *testing.T) []byte {
	t.Helper()
	original := decidedEPUB(t)
	reader, err := zip.NewReader(bytes.NewReader(original), int64(len(original)))
	require.NoError(t, err)
	var mimetype []byte
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for _, file := range reader.File {
		rc, err := file.Open()
		require.NoError(t, err)
		testutil.Cleanup(t, "close "+file.Name, rc.Close)
		data, err := io.ReadAll(rc)
		require.NoError(t, err)
		if file.Name == "mimetype" {
			mimetype = data
			continue
		}
		w, err := writer.Create(file.Name)
		require.NoError(t, err)
		_, err = w.Write(data)
		require.NoError(t, err)
	}
	w, err := writer.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	require.NoError(t, err)
	_, err = w.Write(mimetype)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return buf.Bytes()
}

// undecidedEPUB packages the EPUB 2 faust-excerpt fixture, which has no Main
// text decision (ADR 0205 §1).
func undecidedEPUB(t *testing.T) []byte {
	t.Helper()
	return testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
}

func emptyZIP(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, zip.NewWriter(&buf).Close())
	return buf.Bytes()
}

func unitCover(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 60))
	for x := range 40 {
		for y := range 60 {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func (f *unitFixture) send(t *testing.T, parts ...part) *httptest.ResponseRecorder {
	t.Helper()
	return f.sendTo(t, webauth.CalibrePrefix+"/books", parts...)
}

func (f *unitFixture) check(t *testing.T, parts ...part) *httptest.ResponseRecorder {
	t.Helper()
	return f.sendTo(t, webauth.CalibrePrefix+"/books/check", parts...)
}

func (f *unitFixture) sendTo(t *testing.T, target string, parts ...part) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, p := range parts {
		w, err := writer.CreateFormFile(p.name, p.name)
		require.NoError(t, err)
		_, err = w.Write(p.body)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, &body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	return f.serve(r)
}

func (f *unitFixture) serve(r *http.Request) *httptest.ResponseRecorder {
	r.Header.Set("X-Auth-User", "shelf")
	r.Header.Set("X-Auth-Key", "secret")
	w := httptest.NewRecorder()
	webauth.NewCalibre(oneLibrary{}, f.service, http.HandlerFunc(f.service.ServeCheck)).ServeHTTP(w, r)
	return w
}

func decodeAnswer(t *testing.T, w *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	var answer map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &answer))
	return answer
}

func TestAPushWithoutAVerifiedLibraryIsUnauthorized(t *testing.T) {
	f := newUnitFixture(t)
	w := httptest.NewRecorder()

	f.service.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/books", nil))

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, f.store.pushes)
}

func TestMalformedPushesAreBadRequestsAndCreateNothing(t *testing.T) {
	epub := part{"epub", unitEPUB(t, "mimetype")}
	meta := metadataPart(t, nil)
	for name, parts := range map[string][]part{
		"invalid metadata JSON": {{"metadata", []byte("{")}, epub},
		"no Calibre UUID":       {metadataPart(t, map[string]any{"uuid": "x"}), epub},
		"a blank title":         {metadataPart(t, map[string]any{"title": " "}), epub},
		"repeated metadata":     {meta, meta, epub},
		"the EPUB first":        {epub, meta},
		"two EPUBs":             {meta, epub, epub},
		"no EPUB":               {meta},
	} {
		t.Run(name, func(t *testing.T) {
			f := newUnitFixture(t)

			w := f.send(t, parts...)

			assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.Empty(t, f.store.pushes)
		})
	}

	t.Run("not multipart", func(t *testing.T) {
		f := newUnitFixture(t)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, webauth.CalibrePrefix+"/books", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")

		assert.Equal(t, http.StatusBadRequest, f.serve(r).Code)
	})
}

func TestAPushThatIsNotAnEPUBIsRefused(t *testing.T) {
	for name, body := range map[string][]byte{
		"not a ZIP":         []byte("plain text"),
		"no mimetype entry": unitEPUB(t, "content.opf"),
		"an empty ZIP":      emptyZIP(t),
		"a wrong mimetype entry": func() []byte {
			return bytes.Replace(unitEPUB(t, "mimetype"), []byte("epub+zip"), []byte("epub+zap"), 1)
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			f := newUnitFixture(t)

			w := f.send(t, metadataPart(t, nil), part{"epub", body})

			assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
			assert.Equal(t, "not_epub", decodeAnswer(t, w)["reason"])
		})
	}
}

func TestACheckWithoutAVerifiedLibraryIsUnauthorized(t *testing.T) {
	f := newUnitFixture(t)
	w := httptest.NewRecorder()

	f.service.ServeCheck(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/books/check", nil))

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, f.store.pushes)
}

func TestACheckReportsTheMainTextDecisionAndWritesNothing(t *testing.T) {
	f := newUnitFixture(t)
	declared := testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-main-text"))

	w := f.check(t, metadataPart(t, nil), part{"epub", declared}, part{"cover", unitCover(t)})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	var report map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &report))
	assert.Equal(t, map[string]any{
		"epub_version":                 "3.0",
		"extractable":                  true,
		"main_text_decision":           "declared",
		"main_text_source":             "landmarks",
		"same_as_current_library_file": false,
		"units": []any{
			map[string]any{"title": "Vorwort", "characters": float64(26), "main_text": false},
			map[string]any{"title": "Kapitel eins", "characters": float64(38), "main_text": true},
			map[string]any{"title": "Kapitel zwei", "characters": float64(38), "main_text": true},
			map[string]any{"title": "Bibliographie", "characters": float64(35), "main_text": false},
		},
	}, report)
	assert.Empty(t, f.store.pushes)
	assert.Zero(t, f.preparer.prepared)
	assert.Zero(t, f.store.detailedCalls)
	listed, err := f.objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	assert.Empty(t, listed.Objects, "a check keeps no file and no cover")
}

func TestACheckReportsWhenTheBytesAreTheCurrentLibraryFile(t *testing.T) {
	f := newUnitFixture(t)
	epub := undecidedEPUB(t)
	sum := sha256.Sum256(epub)
	f.store.currentSHA = hex.EncodeToString(sum[:])
	f.store.currentFound = true

	w := f.check(t, metadataPart(t, nil), part{"epub", epub})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var report map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &report))
	assert.Equal(t, true, report["same_as_current_library_file"], "the same bytes need no decision, without claiming one")
	assert.Equal(t, "none", report["main_text_decision"])
	assert.Equal(t, "epub2", report["undeclared_reason"])
	assert.Empty(t, f.store.pushes)
	assert.Zero(t, f.preparer.prepared)
}

func TestACheckAnswersServerErrorWhenTheCurrentFileLookupFails(t *testing.T) {
	f := newUnitFixture(t)
	f.store.currentSHAErr = errors.New("db down")

	w := f.check(t, metadataPart(t, nil), part{"epub", undecidedEPUB(t)})

	assert.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	assert.Empty(t, f.store.pushes)
}

func TestACheckAppliesThePushMalformedAndRefusalRules(t *testing.T) {
	declared := testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-main-text"))
	epub := part{"epub", declared}
	meta := metadataPart(t, nil)
	withLanguages := func(languages ...string) part {
		return metadataPart(t, map[string]any{"languages": languages})
	}
	notZip := part{"epub", []byte("plain text")}
	for name, parts := range map[string][]part{
		"invalid metadata JSON": {{"metadata", []byte("{")}, epub},
		"no Calibre UUID":       {metadataPart(t, map[string]any{"uuid": "x"}), epub},
		"a blank title":         {metadataPart(t, map[string]any{"title": " "}), epub},
		"repeated metadata":     {meta, meta, epub},
		"the EPUB first":        {epub, meta},
		"two EPUBs":             {meta, epub, epub},
		"no EPUB":               {meta},
	} {
		t.Run(name, func(t *testing.T) {
			f := newUnitFixture(t)

			w := f.check(t, parts...)

			assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.Empty(t, f.store.pushes)
		})
	}

	t.Run("not multipart", func(t *testing.T) {
		f := newUnitFixture(t)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, webauth.CalibrePrefix+"/books/check", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")

		w := f.serve(r)

		assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Empty(t, f.store.pushes)
	})

	tests := []struct {
		name    string
		parts   []part
		status  int
		reason  string
		maxSize int64
	}{
		{"not an EPUB", []part{meta, notZip}, http.StatusUnprocessableEntity, "not_epub", 0},
		{"no language", []part{withLanguages(), epub}, http.StatusUnprocessableEntity, "language_missing", 0},
		{"several languages", []part{withLanguages("deu", "ita"), epub}, http.StatusUnprocessableEntity, "language_multiple", 0},
		{"English", []part{withLanguages("eng"), epub}, http.StatusUnprocessableEntity, "language_english", 0},
		{"a language not ready", []part{withLanguages("fra"), epub}, http.StatusUnprocessableEntity, "language_not_ready", 0},
		{"an unknown code", []part{withLanguages("zzz"), epub}, http.StatusUnprocessableEntity, "language_unknown", 0},
		{"over the size limit", []part{meta, epub}, http.StatusRequestEntityTooLarge, "file_too_large", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newUnitFixture(t)
			f.service.MaxEPUBBytes = tc.maxSize
			w := f.check(t, tc.parts...)
			assert.Equal(t, tc.status, w.Code, w.Body.String())
			assert.Equal(t, tc.reason, decodeAnswer(t, w)["reason"])
			assert.Empty(t, f.store.pushes)
			assert.Zero(t, f.preparer.prepared)
		})
	}

	t.Run("language readiness failure", func(t *testing.T) {
		f := newUnitFixture(t)
		f.service.Capabilities = analyzertest.CapabilityProvider{Err: errors.New("nlp down")}
		w := f.check(t, meta, epub)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.Empty(t, f.store.pushes)
	})
}

func TestAPushRefusesAnUndecidedFileWithoutConfirmation(t *testing.T) {
	f := newUnitFixture(t)

	w := f.send(t, metadataPart(t, nil), part{"epub", undecidedEPUB(t)})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Equal(t, "main_text_undeclared", decodeAnswer(t, w)["reason"])
	assert.Empty(t, f.store.pushes)
	assert.Zero(t, f.preparer.prepared)
	listed, err := f.objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	assert.Empty(t, listed.Objects, "a refused push keeps no file")
}

func TestAPushAcceptsAConfirmedFileAndRecordsTheConfirmation(t *testing.T) {
	f := newUnitFixture(t)
	pushedAt := time.Date(2026, time.December, 19, 12, 0, 0, 0, time.UTC)
	f.service.Clock = func() time.Time { return pushedAt }

	w := f.send(t, metadataPart(t, map[string]any{"main_text_confirmed": true}), part{"epub", undecidedEPUB(t)})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, f.store.pushes, 1)
	confirmed := f.store.pushes[0].File.MainTextConfirmedAt
	require.NotNil(t, confirmed)
	assert.Equal(t, pushedAt, *confirmed)
}

func TestAPushOfADeclaredFileNeedsNoConfirmationAndRecordsNone(t *testing.T) {
	f := newUnitFixture(t)

	w := f.send(t, metadataPart(t, nil), part{"epub", decidedEPUB(t)})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, f.store.pushes, 1)
	assert.Nil(t, f.store.pushes[0].File.MainTextConfirmedAt)
}

func TestAPushOfTheCurrentBytesSkipsTheMainTextGuard(t *testing.T) {
	f := newUnitFixture(t)
	epub := undecidedEPUB(t)
	sum := sha256.Sum256(epub)
	f.store.currentSHA = hex.EncodeToString(sum[:])
	f.store.currentFound = true

	w := f.send(t, metadataPart(t, map[string]any{"uuid": strings.ToUpper(unitUUID), "main_text_confirmed": true}), part{"epub", epub})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, f.store.pushes, 1)
	assert.Nil(t, f.store.pushes[0].File.MainTextConfirmedAt, "the same bytes need no decision and record nothing new")
	assert.True(t, f.store.pushes[0].RequireCurrentLibraryFile, "the store revalidates the exemption under its write lock")
	assert.Equal(t, unitUUID, f.store.currentUUID, "the guard looks up the Book by the lower-case Calibre UUID")
	listed, err := f.objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	assert.Empty(t, listed.Objects, "an exempt push needs no new object copy")
}

func TestAPushOfTheCurrentUnextractableBytesIsExempt(t *testing.T) {
	f := newUnitFixture(t)
	epub := unitEPUB(t, "mimetype")
	sum := sha256.Sum256(epub)
	f.store.currentSHA = hex.EncodeToString(sum[:])
	f.store.currentFound = true

	w := f.send(t, metadataPart(t, nil), part{"epub", epub})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, f.store.pushes, 1)
	assert.Nil(t, f.store.pushes[0].File.MainTextConfirmedAt)
	assert.True(t, f.store.pushes[0].RequireCurrentLibraryFile)
}

func TestAStaleSameBytesExemptionIsRefusedIfTheFileIsStillUndecided(t *testing.T) {
	f := newUnitFixture(t)
	epub := undecidedEPUB(t)
	sum := sha256.Sum256(epub)
	f.store.currentSHA = hex.EncodeToString(sum[:])
	f.store.currentFound = true
	f.store.exemptionChanged = true

	w := f.send(t, metadataPart(t, nil), part{"epub", epub})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Equal(t, "main_text_undeclared", decodeAnswer(t, w)["reason"])
	assert.Empty(t, f.store.pushes)
	listed, err := f.objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	assert.Empty(t, listed.Objects, "a refused push keeps no file")
}

func TestAStaleSameBytesExemptionProceedsWhenTheFileHasADecision(t *testing.T) {
	f := newUnitFixture(t)
	epub := decidedEPUB(t)
	sum := sha256.Sum256(epub)
	f.store.currentSHA = hex.EncodeToString(sum[:])
	f.store.currentFound = true
	f.store.exemptionChanged = true

	w := f.send(t, metadataPart(t, nil), part{"epub", epub})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, f.store.pushes, 1)
	assert.False(t, f.store.pushes[0].RequireCurrentLibraryFile, "the retry is decided as a new file")
}

func TestAPushAnswersServerErrorWhenTheCurrentFileLookupFails(t *testing.T) {
	f := newUnitFixture(t)
	f.store.currentSHAErr = errors.New("db down")

	w := f.send(t, metadataPart(t, nil), part{"epub", decidedEPUB(t)})

	assert.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	assert.Empty(t, f.store.pushes)
	listed, err := f.objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
	require.NoError(t, err)
	assert.Empty(t, listed.Objects)
}

func TestAConfirmedPushWithoutAClockAnswersServerError(t *testing.T) {
	f := newUnitFixture(t)
	f.service.Clock = nil

	w := f.send(t, metadataPart(t, map[string]any{"main_text_confirmed": true}), part{"epub", undecidedEPUB(t)})

	assert.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	assert.Empty(t, f.store.pushes)
}

func TestAPushWhoseMimetypeEntryIsNotFirstIsAccepted(t *testing.T) {
	f := newUnitFixture(t)

	w := f.send(t, metadataPart(t, nil), part{"epub", decidedEPUBWithMimetypeLast(t)})

	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestAPushAnswersServerErrorsAndRecordsNoBook(t *testing.T) {
	epub := part{"epub", decidedEPUB(t)}

	t.Run("language readiness", func(t *testing.T) {
		f := newUnitFixture(t)
		f.service.Capabilities = analyzertest.CapabilityProvider{Err: errors.New("nlp down")}

		assert.Equal(t, http.StatusInternalServerError, f.send(t, metadataPart(t, nil), epub).Code)
		assert.Empty(t, f.store.pushes)
	})

	t.Run("keeping the file", func(t *testing.T) {
		f := newUnitFixture(t)
		f.service.Files = libraryfile.NewStore(failingObjects{Store: f.objects, putErr: errors.New("store down")})

		assert.Equal(t, http.StatusInternalServerError, f.send(t, metadataPart(t, nil), epub).Code)
		assert.Empty(t, f.store.pushes)
	})

	t.Run("recording the push", func(t *testing.T) {
		f := newUnitFixture(t)
		f.store.pushErr = errors.New("db down")

		assert.Equal(t, http.StatusInternalServerError, f.send(t, metadataPart(t, nil), epub).Code)
		listed, err := f.objects.List(t.Context(), objectstore.ListRequest{Prefix: objectstore.PrefixLibraryFiles})
		require.NoError(t, err)
		assert.Len(t, listed.Objects, 1, "the uploaded object stays until the sweep removes the orphan")
	})
}

func TestAnAcceptedPushSurvivesFailuresAfterItIsRecorded(t *testing.T) {
	epub := part{"epub", decidedEPUB(t)}
	cover := part{"cover", unitCover(t)}

	t.Run("the Book and the preparation", func(t *testing.T) {
		f := newUnitFixture(t)
		f.store.detailErr = errors.New("detail down")

		w := f.send(t, metadataPart(t, nil), epub, cover, part{"cover", []byte("ignored repeat")}, part{"note", []byte("ignored")})

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "added", decodeAnswer(t, w)["result"])
		require.Len(t, f.store.pushes, 1)
		assert.NotNil(t, f.store.pushes[0].Cover, "the first cover part is kept")
		assert.Equal(t, 1, f.store.detailedCalls)
		assert.Zero(t, f.preparer.prepared)
	})

	t.Run("a preparation that does not queue", func(t *testing.T) {
		f := newUnitFixture(t)
		f.preparer.kind = readingintent.SubmissionRefused

		assert.Equal(t, http.StatusOK, f.send(t, metadataPart(t, nil), epub).Code)
		assert.Equal(t, 1, f.preparer.prepared)
	})

	t.Run("a superseded file's object is left for the sweep", func(t *testing.T) {
		f := newUnitFixture(t)
		old := []byte("old epub bytes")
		oldSHA, err := f.service.Files.Put(t.Context(), old)
		require.NoError(t, err)
		f.store.result = domain.CalibrePushResult{BookID: "book", Outcome: domain.CalibrePushNewFile, SupersededSHA256: oldSHA}

		assert.Equal(t, http.StatusOK, f.send(t, metadataPart(t, nil), epub).Code)
		kept, err := libraryfile.NewStore(f.objects).Read(t.Context(), oldSHA)
		require.NoError(t, err)
		assert.Equal(t, old, kept, "an inline push never deletes a Library file object")
	})

	t.Run("an unusable cover is dropped", func(t *testing.T) {
		f := newUnitFixture(t)

		assert.Equal(t, http.StatusOK, f.send(t, metadataPart(t, nil), epub, part{"cover", []byte("not an image")}).Code)
		require.Len(t, f.store.pushes, 1)
		assert.Nil(t, f.store.pushes[0].Cover)
	})
}
