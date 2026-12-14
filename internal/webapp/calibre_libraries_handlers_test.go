package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errCalibreStoreDown = errors.New("calibre store unavailable")

type failingCalibreStore struct {
	*fixtures.CalibreLibraryStore
	failCreate, failList, failRevoke bool
}

func (s *failingCalibreStore) CreateCalibreLibrary(ctx context.Context, ownerID, name, username, keyHash string) (domain.CalibreLibrary, error) {
	if s.failCreate {
		return domain.CalibreLibrary{}, errCalibreStoreDown
	}
	return s.CalibreLibraryStore.CreateCalibreLibrary(ctx, ownerID, name, username, keyHash)
}

func (s *failingCalibreStore) ListCalibreLibraries(ctx context.Context, ownerID string) ([]domain.CalibreLibrary, error) {
	if s.failList {
		return nil, errCalibreStoreDown
	}
	return s.CalibreLibraryStore.ListCalibreLibraries(ctx, ownerID)
}

func (s *failingCalibreStore) RevokeCalibreLibrary(ctx context.Context, ownerID, id string, at time.Time) error {
	if s.failRevoke {
		return errCalibreStoreDown
	}
	return s.CalibreLibraryStore.RevokeCalibreLibrary(ctx, ownerID, id, at)
}

func calibreFixtureSession(t *testing.T, store auth.CalibreLibraryStore) (http.Handler, []*http.Cookie, string) {
	t.Helper()
	h, cookies, csrf, _ := readingFixtureSessionWith(t, func(s *Services) {
		s.Store.CalibreLibraries = auth.NewCalibreService(store, time.Now)
		s.Store.Devices = auth.NewDeviceService(fixtures.NewDeviceStore(), time.Now)
	})
	return h, cookies, csrf
}

func TestCalibreLibraryAddShowsTheCredentialOnceAndNeverRedirects(t *testing.T) {
	t.Parallel()
	h, cookies, csrf := calibreFixtureSession(t, fixtures.NewCalibreLibraryStore())
	empty := performReadingRequest(t, h, http.MethodGet, "/devices", nil, cookies)
	assert.Contains(t, empty.Body.String(), "No e-reader connected")

	added := performReadingRequest(t, h, http.MethodPost, "/devices/calibre-libraries", url.Values{"csrf_token": {csrf}, "name": {"  Latin Shelf "}}, cookies)
	require.Equal(t, http.StatusOK, added.Code)
	assert.Equal(t, "no-store", added.Header().Get("Cache-Control"))
	assert.Empty(t, added.Header().Get("Location"))
	body := added.Body.String()
	assert.Contains(t, body, "This password will not be shown again")
	assert.Contains(t, body, `id="calibre-credential"`)
	assert.Contains(t, body, `id="calibre-address">http://example.com<`)
	username := regexp.MustCompile(`id="calibre-username">([^<]+)<`).FindStringSubmatch(body)[1]
	password := regexp.MustCompile(`id="calibre-password">([^<]+)<`).FindStringSubmatch(body)[1]
	assert.True(t, strings.HasPrefix(username, "latin-shelf-"), username)
	assert.Regexp(t, `^[2-9a-hjkmnp-z]{4}(-[2-9a-hjkmnp-z]{4}){3}$`, password)

	later := performReadingRequest(t, h, http.MethodGet, "/devices", nil, cookies)
	assert.Equal(t, "no-store", later.Header().Get("Cache-Control"))
	assert.Contains(t, later.Body.String(), username)
	assert.Contains(t, later.Body.String(), `Last push</dt><dd class="device-card__last">Never</dd>`)
	assert.Contains(t, later.Body.String(), "Active")
	assert.NotContains(t, later.Body.String(), password)
	assert.NotContains(t, later.Body.String(), "will not be shown again")
}

func TestCalibreLibraryAddRefusesBadInput(t *testing.T) {
	t.Parallel()
	h, cookies, csrf := calibreFixtureSession(t, fixtures.NewCalibreLibraryStore())
	for name, token := range map[string]string{"missing": "", "wrong": "wrong"} {
		response := performReadingRequest(t, h, http.MethodPost, "/devices/calibre-libraries", url.Values{"csrf_token": {token}, "name": {"Refused"}}, cookies)
		require.Equal(t, http.StatusForbidden, response.Code, name)
	}
	for label, name := range map[string]string{"blank": "   ", "too long": strings.Repeat("x", 61)} {
		response := performReadingRequest(t, h, http.MethodPost, "/devices/calibre-libraries", url.Values{"csrf_token": {csrf}, "name": {name}}, cookies)
		require.Equal(t, http.StatusUnprocessableEntity, response.Code, label)
		assert.Contains(t, response.Body.String(), calibreLibraryNameError)
		assert.NotContains(t, response.Body.String(), "will not be shown again")
	}
	devices := performReadingRequest(t, h, http.MethodGet, "/devices", nil, cookies).Body.String()
	assert.Contains(t, devices, "No e-reader connected")
	// Devices & sync is a sub-page of Reading: the compact header leads back there.
	assert.Contains(t, devices, `class="site-header__back"`)
	assert.Contains(t, devices, `aria-label="Back to Reading"`)
}

func TestCalibreLibraryStoreFailuresAreServerErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		store  *failingCalibreStore
		method string
		path   string
		form   bool
	}{
		"listing fails": {store: &failingCalibreStore{failList: true}, method: http.MethodGet, path: "/devices"},
		"adding fails":  {store: &failingCalibreStore{failCreate: true}, method: http.MethodPost, path: "/devices/calibre-libraries", form: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tc.store.CalibreLibraryStore = fixtures.NewCalibreLibraryStore()
			h, cookies, csrf := calibreFixtureSession(t, tc.store)
			var form url.Values
			if tc.form {
				form = url.Values{"csrf_token": {csrf}, "name": {"Shelf"}}
			}
			response := performReadingRequest(t, h, tc.method, tc.path, form, cookies)
			assert.Equal(t, http.StatusInternalServerError, response.Code)
			assert.NotContains(t, response.Body.String(), "will not be shown again")
		})
	}
}

func TestCalibreLibraryRevokeRedirectsWithNoticeAndRefusesARepeat(t *testing.T) {
	t.Parallel()
	store := fixtures.NewCalibreLibraryStore()
	h, cookies, csrf := calibreFixtureSession(t, store)
	added := performReadingRequest(t, h, http.MethodPost, "/devices/calibre-libraries", url.Values{"csrf_token": {csrf}, "name": {"Shelf"}}, cookies)
	require.Equal(t, http.StatusOK, added.Code)
	username := regexp.MustCompile(`id="calibre-username">([^<]+)<`).FindStringSubmatch(added.Body.String())[1]
	path := "/devices/calibre-libraries/" + username + "/revoke"

	assert.Equal(t, http.StatusForbidden, performReadingRequest(t, h, http.MethodPost, path, url.Values{"csrf_token": {"wrong"}}, cookies).Code)
	response := performReadingRequest(t, h, http.MethodPost, path, url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/devices?notice=calibre-revoked", response.Header().Get("Location"))

	page := performReadingRequest(t, h, http.MethodGet, "/devices?notice=calibre-revoked", nil, cookies).Body.String()
	assert.Contains(t, page, "Calibre library revoked.")
	assert.NotContains(t, page, path)
	assert.Equal(t, http.StatusNotFound, performReadingRequest(t, h, http.MethodPost, path, url.Values{"csrf_token": {csrf}}, cookies).Code)
	assert.Equal(t, http.StatusNotFound, performReadingRequest(t, h, http.MethodPost, "/devices/calibre-libraries/nope/revoke", url.Values{"csrf_token": {csrf}}, cookies).Code)
}

func TestCalibreLibraryRevokeStoreFailureIsAServerError(t *testing.T) {
	t.Parallel()
	store := &failingCalibreStore{CalibreLibraryStore: fixtures.NewCalibreLibraryStore(), failRevoke: true}
	h, cookies, csrf := calibreFixtureSession(t, store)
	response := performReadingRequest(t, h, http.MethodPost, "/devices/calibre-libraries/any/revoke", url.Values{"csrf_token": {csrf}}, cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}
