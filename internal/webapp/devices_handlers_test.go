package webapp

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errDeviceStoreDown = errors.New("device store unavailable")

// failingDeviceStore is the fixture Device store with chosen operations failing
// as a database outage would.
type failingDeviceStore struct {
	*fixtures.DeviceStore
	failCreate, failList, failRevoke bool
}

func (s *failingDeviceStore) CreateDevice(ctx context.Context, ownerID, name, username, keyHash string) (domain.Device, error) {
	if s.failCreate {
		return domain.Device{}, errDeviceStoreDown
	}
	return s.DeviceStore.CreateDevice(ctx, ownerID, name, username, keyHash)
}

func (s *failingDeviceStore) ListDevices(ctx context.Context, ownerID string) ([]domain.Device, error) {
	if s.failList {
		return nil, errDeviceStoreDown
	}
	return s.DeviceStore.ListDevices(ctx, ownerID)
}

func (s *failingDeviceStore) RevokeDevice(ctx context.Context, ownerID, deviceID string, at time.Time) error {
	if s.failRevoke {
		return errDeviceStoreDown
	}
	return s.DeviceStore.RevokeDevice(ctx, ownerID, deviceID, at)
}

// failingDeviceReadSpanStore fails the advisory Read span check.
type failingDeviceReadSpanStore struct{ err error }

func (s failingDeviceReadSpanStore) DevicesWithoutReadSpans(context.Context, string, time.Time) ([]string, error) {
	return nil, s.err
}

func devicesFixtureSession(t *testing.T, store auth.DeviceStore) (http.Handler, []*http.Cookie, string) {
	t.Helper()
	return devicesFixtureSessionWithPublicURL(t, store, "")
}

func devicesFixtureSessionWithPublicURL(t *testing.T, store auth.DeviceStore, publicURL string) (http.Handler, []*http.Cookie, string) {
	t.Helper()
	publicAddress, err := webauth.ParsePublicAddress(publicURL)
	require.NoError(t, err)
	h, cookies, csrf, _ := readingFixtureSessionWith(t, func(s *Services) {
		s.Store.Devices = auth.NewDeviceService(store, time.Now)
		s.Store.CalibreLibraries = auth.NewCalibreService(fixtures.NewCalibreLibraryStore(), time.Now)
		s.PublicAddress = publicAddress
	})
	return h, cookies, csrf
}

func TestDevicesAddOverTLSShowsHTTPSKosyncAddress(t *testing.T) {
	t.Parallel()
	h, cookies, csrf := devicesFixtureSession(t, fixtures.NewDeviceStore())
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://mouseion.example/devices", strings.NewReader(url.Values{"csrf_token": {csrf}, "name": {"Palma"}}.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.TLS = &tls.ConnectionState{}
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), "https://mouseion.example/kosync")
}

func TestDevicesAddOverPlainHTTPShowsHTTPKosyncAddress(t *testing.T) {
	t.Parallel()
	h, cookies, csrf := devicesFixtureSession(t, fixtures.NewDeviceStore())
	response := performReadingRequest(t, h, http.MethodPost, "/devices", url.Values{"csrf_token": {csrf}, "name": {"Palma"}}, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), "http://example.com/kosync")
}

func TestDevicesRevokeRedirectsWithNoticeAndRefusesARepeat(t *testing.T) {
	t.Parallel()
	h, cookies, csrf := devicesFixtureSession(t, fixtures.NewDeviceStore())
	added := performReadingRequest(t, h, http.MethodPost, "/devices", url.Values{"csrf_token": {csrf}, "name": {"Palma"}}, cookies)
	require.Equal(t, http.StatusOK, added.Code)
	username := regexp.MustCompile(`id="device-username">([^<]+)<`).FindStringSubmatch(added.Body.String())[1]

	// The fixture Device's ID is its username.
	revoked := performReadingRequest(t, h, http.MethodPost, "/devices/"+username+"/revoke", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, revoked.Code)
	assert.Equal(t, "/devices?notice=revoked", revoked.Header().Get("Location"))

	page := performReadingRequest(t, h, http.MethodGet, "/devices?notice=revoked", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), deviceRevokedNotice)

	again := performReadingRequest(t, h, http.MethodPost, "/devices/"+username+"/revoke", url.Values{"csrf_token": {csrf}}, cookies)
	assert.Equal(t, http.StatusNotFound, again.Code)
}

func TestDevicesStoreFailuresAreServerErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		store        *failingDeviceStore
		method, path string
		form         bool
	}{
		"listing fails":  {store: &failingDeviceStore{failList: true}, method: http.MethodGet, path: "/devices"},
		"adding fails":   {store: &failingDeviceStore{failCreate: true}, method: http.MethodPost, path: "/devices", form: true},
		"revoking fails": {store: &failingDeviceStore{failRevoke: true}, method: http.MethodPost, path: "/devices/any/revoke", form: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tc.store.DeviceStore = fixtures.NewDeviceStore()
			h, cookies, csrf := devicesFixtureSession(t, tc.store)
			var form url.Values
			if tc.form {
				form = url.Values{"csrf_token": {csrf}, "name": {"Palma"}}
			}
			response := performReadingRequest(t, h, tc.method, tc.path, form, cookies)
			assert.Equal(t, http.StatusInternalServerError, response.Code)
			assert.NotContains(t, response.Body.String(), "will not be shown again")
		})
	}
}

func TestDevicesPageStillRendersWhenTheReadSpanCheckFails(t *testing.T) {
	t.Parallel()
	h, cookies, _ := devicesFixtureSession(t, fixtures.NewDeviceStore())
	requireHandler(t, h).services.Store.DeviceReadSpans = failingDeviceReadSpanStore{err: errDeviceStoreDown}

	page := performReadingRequest(t, h, http.MethodGet, "/devices", nil, cookies)
	body := page.Body.String()

	t.Run("renders the page", func(t *testing.T) {
		require.Equal(t, http.StatusOK, page.Code)
		require.Contains(t, body, `id="connect-ereader"`)
	})
	t.Run("shows no update notice", func(t *testing.T) {
		require.NotContains(t, body, "Update the Mouseion plugin")
	})
}

func TestCalibrePluginZipDownloadNeedsASession(t *testing.T) {
	t.Parallel()
	h, cookies, _ := devicesFixtureSession(t, fixtures.NewDeviceStore())

	anonymous := performReadingRequest(t, h, http.MethodGet, "/devices/calibre-plugin.zip", nil, nil)
	assert.NotEqual(t, http.StatusOK, anonymous.Code)
	assert.NotContains(t, anonymous.Header().Get("Content-Type"), "zip")

	response := performReadingRequest(t, h, http.MethodGet, "/devices/calibre-plugin.zip", nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, "application/zip", response.Header().Get("Content-Type"))
	assert.Contains(t, response.Header().Get("Content-Disposition"), "mouseion-calibre-plugin.zip")
	body := response.Body.Bytes()
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	names := make([]string, 0, len(archive.File))
	for _, f := range archive.File {
		names = append(names, f.Name)
	}
	assert.Contains(t, names, "__init__.py")
	assert.Contains(t, names, "plugin-import-name-mouseion_push.txt")
}

func TestDevicesPageLinksTheCalibrePluginAndItsVersion(t *testing.T) {
	t.Parallel()
	h, cookies, _ := devicesFixtureSession(t, fixtures.NewDeviceStore())

	page := performReadingRequest(t, h, http.MethodGet, "/devices", nil, cookies)

	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `href="/devices/calibre-plugin.zip"`)
	assert.Contains(t, page.Body.String(), "v"+webauth.CalibrePluginVersion)
}

func TestDevicesPageShowsThePreparingEpubsGuideAndCalibreLinksToIt(t *testing.T) {
	t.Parallel()
	h, cookies, _ := devicesFixtureSession(t, fixtures.NewDeviceStore())

	page := performReadingRequest(t, h, http.MethodGet, "/devices", nil, cookies)

	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	t.Run("shows the Preparing EPUBs guide card", func(t *testing.T) {
		require.Contains(t, body, `id="preparing-epubs"`)
		require.Contains(t, body, `aria-labelledby="preparing-epubs-heading"`)
		require.Contains(t, body, `<h3 id="preparing-epubs-heading">Preparing EPUBs</h3>`)
	})
	t.Run("the Calibre plugin card links to the guide", func(t *testing.T) {
		start := strings.Index(body, `<article id="calibre-plugin"`)
		require.NotEqual(t, -1, start, "the Calibre plugin card is on the page")
		end := strings.Index(body[start:], `</article>`)
		require.NotEqual(t, -1, end, "the Calibre plugin card closes")
		require.Contains(t, body[start:start+end], `href="#preparing-epubs"`)
	})
}

func TestKoreaderPluginZipDownloadNeedsASession(t *testing.T) {
	t.Parallel()
	h, cookies, _ := devicesFixtureSession(t, fixtures.NewDeviceStore())

	anonymous := performReadingRequest(t, h, http.MethodGet, "/devices/koreader-plugin.zip", nil, nil)
	assert.NotEqual(t, http.StatusOK, anonymous.Code)
	assert.NotContains(t, anonymous.Header().Get("Content-Type"), "zip")

	response := performReadingRequest(t, h, http.MethodGet, "/devices/koreader-plugin.zip", nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, "application/zip", response.Header().Get("Content-Type"))
	assert.Contains(t, response.Header().Get("Content-Disposition"), "mouseion-koreader-plugin.zip")
	body := response.Body.Bytes()
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	names := make([]string, 0, len(archive.File))
	for _, f := range archive.File {
		names = append(names, f.Name)
	}
	assert.Contains(t, names, "mouseion.koplugin/_meta.lua")
	assert.Contains(t, names, "mouseion.koplugin/main.lua")
	for _, name := range names {
		assert.True(t, strings.HasPrefix(name, "mouseion.koplugin/"), "entry %s is outside the plugin folder", name)
	}
}

func TestDevicesPageLinksTheKoreaderPluginAndItsVersion(t *testing.T) {
	t.Parallel()
	h, cookies, _ := devicesFixtureSession(t, fixtures.NewDeviceStore())

	page := performReadingRequest(t, h, http.MethodGet, "/devices", nil, cookies)

	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `id="koreader-plugin"`)
	assert.Contains(t, page.Body.String(), `href="/devices/koreader-plugin.zip"`)
	assert.Contains(t, page.Body.String(), "v"+webauth.KoreaderPluginVersion)
	assert.Contains(t, page.Body.String(), "koreader/plugins/")
}

func TestDevicesPageShowsTheReadingFeedAddressAndKOReaderSteps(t *testing.T) {
	t.Parallel()
	h, cookies, _ := devicesFixtureSession(t, fixtures.NewDeviceStore())

	page := performReadingRequest(t, h, http.MethodGet, "/devices", nil, cookies)

	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	for name, want := range map[string]string{
		"names the Reading feed section":      "Reading feed",
		"shows the feed address":              `id="reading-feed-address" class="input" readonly value="http://example.com/opds"`,
		"tells KOReader's OPDS catalog step":  "OPDS catalog",
		"describes Books with a Library file": "the Books in Reading that have a Library file in Mouseion",
		"says Books download when you Sync":   "when you choose Sync",
		"mentions the Sync catalog setting":   "Sync catalog",
		"mentions the sync folder":            "sync folder",
		"mentions raising max files":          "max files",
		"mentions Force sync":                 "Force sync",
	} {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, body, want)
		})
	}
	t.Run("does not send the reader to the retired sections", func(t *testing.T) {
		require.NotContains(t, body, "choose To Read or Read")
	})
	t.Run("does not suggest the file is already on the e-reader", func(t *testing.T) {
		require.NotContains(t, body, "have a file on a KOReader")
	})
}

func TestDevicesPageShowsAnHTTPSReadingFeedAddressOverTLS(t *testing.T) {
	t.Parallel()
	h, cookies, _ := devicesFixtureSession(t, fixtures.NewDeviceStore())
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://mouseion.example/devices", nil)
	request.TLS = &tls.ConnectionState{}
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), "https://mouseion.example/opds")
}

func TestDevicesAddressesUseAnHTTPSPublicURLRegardlessOfRequestHost(t *testing.T) {
	t.Parallel()
	for _, publicURL := range []string{"https://mouseion.example.ts.net", "https://mouseion.example.ts.net/"} {
		t.Run(publicURL, func(t *testing.T) {
			h, cookies, csrf := devicesFixtureSessionWithPublicURL(t, fixtures.NewDeviceStore(), publicURL)

			add := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://other.example/devices", strings.NewReader(url.Values{"csrf_token": {csrf}, "name": {"Palma"}}.Encode()))
			add.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			for _, cookie := range cookies {
				add.AddCookie(cookie)
			}
			added := httptest.NewRecorder()
			h.ServeHTTP(added, add)

			require.Equal(t, http.StatusOK, added.Code)
			body := added.Body.String()
			assert.Contains(t, body, `<code id="device-mouseion-address">https://mouseion.example.ts.net</code>`)
			assert.Contains(t, body, `<code id="device-address">https://mouseion.example.ts.net/kosync</code>`)
			assert.NotContains(t, body, "other.example")
			assert.NotContains(t, body, "//kosync")

			page := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://other.example/devices", nil)
			for _, cookie := range cookies {
				page.AddCookie(cookie)
			}
			listed := httptest.NewRecorder()
			h.ServeHTTP(listed, page)

			require.Equal(t, http.StatusOK, listed.Code)
			assert.Contains(t, listed.Body.String(), `value="https://mouseion.example.ts.net/opds"`)
			assert.NotContains(t, listed.Body.String(), "other.example")
			assert.NotContains(t, listed.Body.String(), "//opds")
		})
	}
}

func TestDevicesAddressesFallBackToTheRequestWhenPublicURLIsHTTP(t *testing.T) {
	t.Parallel()
	h, cookies, csrf := devicesFixtureSessionWithPublicURL(t, fixtures.NewDeviceStore(), "http://mouseion.example.ts.net")

	add := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://other.example/devices", strings.NewReader(url.Values{"csrf_token": {csrf}, "name": {"Palma"}}.Encode()))
	add.TLS = &tls.ConnectionState{}
	add.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, cookie := range cookies {
		add.AddCookie(cookie)
	}
	added := httptest.NewRecorder()
	h.ServeHTTP(added, add)

	require.Equal(t, http.StatusOK, added.Code)
	assert.Contains(t, added.Body.String(), `<code id="device-mouseion-address">https://other.example</code>`)
	assert.Contains(t, added.Body.String(), `<code id="device-address">https://other.example/kosync</code>`)
	assert.NotContains(t, added.Body.String(), "mouseion.example.ts.net")

	page := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://other.example/devices", nil)
	for _, cookie := range cookies {
		page.AddCookie(cookie)
	}
	listed := httptest.NewRecorder()
	h.ServeHTTP(listed, page)

	require.Equal(t, http.StatusOK, listed.Code)
	assert.Contains(t, listed.Body.String(), `value="http://other.example/opds"`)
	assert.NotContains(t, listed.Body.String(), "mouseion.example.ts.net")
}

func TestDevicesAddressesIgnoreForwardedHeaders(t *testing.T) {
	t.Parallel()
	h, cookies, csrf := devicesFixtureSession(t, fixtures.NewDeviceStore())

	add := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://other.example/devices", strings.NewReader(url.Values{"csrf_token": {csrf}, "name": {"Palma"}}.Encode()))
	add.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	add.Header.Set("X-Forwarded-Host", "spoofed.example")
	add.Header.Set("X-Forwarded-Proto", "https")
	for _, cookie := range cookies {
		add.AddCookie(cookie)
	}
	added := httptest.NewRecorder()
	h.ServeHTTP(added, add)

	require.Equal(t, http.StatusOK, added.Code)
	assert.Contains(t, added.Body.String(), `<code id="device-mouseion-address">http://other.example</code>`)
	assert.Contains(t, added.Body.String(), `<code id="device-address">http://other.example/kosync</code>`)
	assert.NotContains(t, added.Body.String(), "spoofed.example")

	page := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://other.example/devices", nil)
	page.Header.Set("X-Forwarded-Host", "spoofed.example")
	page.Header.Set("X-Forwarded-Proto", "https")
	for _, cookie := range cookies {
		page.AddCookie(cookie)
	}
	listed := httptest.NewRecorder()
	h.ServeHTTP(listed, page)

	require.Equal(t, http.StatusOK, listed.Code)
	assert.Contains(t, listed.Body.String(), `value="http://other.example/opds"`)
	assert.NotContains(t, listed.Body.String(), "spoofed.example")
}
