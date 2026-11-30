package calibrepush_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/calibrepush"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/readingintent"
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
	result                         domain.CalibrePushResult
	pushErr, detailErr             error
	referencedErr                  error
	pushes                         []domain.CalibrePushBook
	detail                         domain.MyBook
	referencedCalls, detailedCalls int
}

func (s *fakeStore) PushCalibreBook(_ context.Context, push domain.CalibrePushBook) (domain.CalibrePushResult, error) {
	s.pushes = append(s.pushes, push)
	return s.result, s.pushErr
}

func (s *fakeStore) GetBookDetail(context.Context, string, string) (domain.MyBook, error) {
	s.detailedCalls++
	return s.detail, s.detailErr
}

func (s *fakeStore) LibraryFileReferenced(context.Context, string) (bool, error) {
	s.referencedCalls++
	return false, s.referencedErr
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
	files    string
}

func newUnitFixture(t *testing.T) *unitFixture {
	t.Helper()
	store := &fakeStore{result: domain.CalibrePushResult{BookID: "book", Outcome: domain.CalibrePushAdded}}
	preparer := &fakePreparer{kind: readingintent.SubmissionQueued}
	files := t.TempDir()
	return &unitFixture{store: store, preparer: preparer, files: files, service: &calibrepush.Service{
		Store: store, Preparation: preparer, Capabilities: analyzertest.ReadyDepparseCapabilityProvider(),
		Files: libraryfile.NewDir(files), TempDir: t.TempDir(),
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
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, p := range parts {
		w, err := writer.CreateFormFile(p.name, p.name)
		require.NoError(t, err)
		_, err = w.Write(p.body)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, webauth.CalibrePrefix+"/books", &body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	return f.serve(r)
}

func (f *unitFixture) serve(r *http.Request) *httptest.ResponseRecorder {
	r.Header.Set("X-Auth-User", "shelf")
	r.Header.Set("X-Auth-Key", "secret")
	w := httptest.NewRecorder()
	webauth.NewCalibre(oneLibrary{}, f.service).ServeHTTP(w, r)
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

	t.Run("no temporary directory", func(t *testing.T) {
		f := newUnitFixture(t)
		f.service.TempDir = filepath.Join(t.TempDir(), "missing")

		assert.Equal(t, http.StatusBadRequest, f.send(t, metadataPart(t, nil), epub).Code)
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

func TestAPushWhoseMimetypeEntryIsNotFirstIsAccepted(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range [][2]string{{"META-INF/container.xml", "<container/>"}, {"mimetype", " application/epub+zip\n"}} {
		w, err := zw.Create(entry[0])
		require.NoError(t, err)
		_, err = w.Write([]byte(entry[1]))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	f := newUnitFixture(t)

	w := f.send(t, metadataPart(t, nil), part{"epub", buf.Bytes()})

	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestAPushAnswersServerErrorsWithoutLeavingItsFile(t *testing.T) {
	epub := part{"epub", unitEPUB(t, "mimetype")}

	t.Run("language readiness", func(t *testing.T) {
		f := newUnitFixture(t)
		f.service.Capabilities = analyzertest.CapabilityProvider{Err: errors.New("nlp down")}

		assert.Equal(t, http.StatusInternalServerError, f.send(t, metadataPart(t, nil), epub).Code)
		assert.Empty(t, f.store.pushes)
	})

	t.Run("keeping the file", func(t *testing.T) {
		f := newUnitFixture(t)
		blocked := filepath.Join(t.TempDir(), "a-file")
		require.NoError(t, os.WriteFile(blocked, nil, 0o600))
		f.service.Files = libraryfile.NewDir(blocked)

		assert.Equal(t, http.StatusInternalServerError, f.send(t, metadataPart(t, nil), epub).Code)
		assert.Empty(t, f.store.pushes)
	})

	t.Run("recording the push", func(t *testing.T) {
		f := newUnitFixture(t)
		f.store.pushErr = errors.New("db down")

		assert.Equal(t, http.StatusInternalServerError, f.send(t, metadataPart(t, nil), epub).Code)
		assert.Equal(t, 1, f.store.referencedCalls, "the unreferenced file is discarded")
		assert.Empty(t, keptFiles(t, f.files))
	})

	t.Run("an ambiguous Book", func(t *testing.T) {
		f := newUnitFixture(t)
		f.store.pushErr = domain.ErrCalibreBookAmbiguous

		w := f.send(t, metadataPart(t, nil), epub)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		assert.Equal(t, "ambiguous_book", decodeAnswer(t, w)["reason"])
	})

	t.Run("a language change of a Current reading", func(t *testing.T) {
		f := newUnitFixture(t)
		f.store.pushErr = domain.ErrCalibreLanguageChangedCurrent

		w := f.send(t, metadataPart(t, nil), epub)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		assert.Equal(t, "language_changed_current", decodeAnswer(t, w)["reason"])
		assert.Zero(t, f.preparer.prepared)
		assert.Empty(t, keptFiles(t, f.files))
	})
}

func keptFiles(t *testing.T, root string) []string {
	t.Helper()
	var kept []string
	require.NoError(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			kept = append(kept, path)
		}
		return err
	}))
	return kept
}

func TestAnAcceptedPushSurvivesFailuresAfterItIsRecorded(t *testing.T) {
	epub := part{"epub", unitEPUB(t, "mimetype")}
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

	t.Run("discarding a superseded file", func(t *testing.T) {
		f := newUnitFixture(t)
		f.store.result = domain.CalibrePushResult{BookID: "book", Outcome: domain.CalibrePushNewFile, SupersededSHA256: strings.Repeat("a", 64)}
		f.store.referencedErr = errors.New("db down")

		assert.Equal(t, http.StatusOK, f.send(t, metadataPart(t, nil), epub).Code)
		assert.Equal(t, 1, f.store.referencedCalls)
	})

	t.Run("an unusable cover is dropped", func(t *testing.T) {
		f := newUnitFixture(t)

		assert.Equal(t, http.StatusOK, f.send(t, metadataPart(t, nil), epub, part{"cover", []byte("not an image")}).Code)
		require.Len(t, f.store.pushes, 1)
		assert.Nil(t, f.store.pushes[0].Cover)
	})
}
