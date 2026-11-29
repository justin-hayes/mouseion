//go:build integration

package webapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const kosyncDocument = "0123456789abcdef0123456789abcdef"

func kosyncPushBody(progress string, percentage, device, deviceID string) string {
	return `{"document":"` + kosyncDocument + `","progress":"` + progress + `","percentage":` + percentage + `,"device":"` + device + `","device_id":"` + deviceID + `"}`
}

func TestKosyncProgressAgainstPostgres(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "kosync-progress-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	authService := auth.New(store, time.Hour)
	devices := auth.NewDeviceService(store)
	alice := createAccount(t, ctx, store, "progress-alice", "alice-password")
	bob := createAccount(t, ctx, store, "progress-bob", "bob-password")
	deps := storeDependencies(store)
	deps.Devices = devices
	deps.CalibreLibraries = auth.NewCalibreService(store)
	web := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps, CatalogueSync: fixtures.NewCatalogueSync(fixtures.NewStore()), SessionLifetime: time.Hour})
	h := http.NewServeMux()
	h.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(devices, store))
	h.Handle("/", web)

	aliceCookies, aliceCSRF := loginCookies(t, h, alice.Username, "alice-password")
	add := func(name string) (id, username, key string) {
		t.Helper()
		body := perform(t, h, http.MethodPost, "/devices", url.Values{"csrf_token": {aliceCSRF}, "name": {name}}, aliceCookies).Body.String()
		username = regexp.MustCompile(`id="device-username">([^<]+)<`).FindStringSubmatch(body)[1]
		password := regexp.MustCompile(`id="device-password">([^<]+)<`).FindStringSubmatch(body)[1]
		id = deviceIDOf(t, perform(t, h, http.MethodGet, "/devices", nil, aliceCookies).Body.String(), username)
		return id, username, auth.DeviceKey(password)
	}
	palmaID, palma, palmaKey := add("Palma")
	_, kobo, koboKey := add("Kobo")
	bobCredential, err := devices.IssueDevice(ctx, bob.ID, "Bob's Kindle")
	require.NoError(t, err)
	bobUser, bobKey := bobCredential.Device.Username, auth.DeviceKey(bobCredential.Password)

	put := func(user, key, body string) *httptest.ResponseRecorder {
		return kosyncRequest(t, h, http.MethodPut, "/kosync/syncs/progress", user, key, body)
	}
	get := func(user, key, document string) *httptest.ResponseRecorder {
		return kosyncRequest(t, h, http.MethodGet, "/kosync/syncs/progress/"+document, user, key, "")
	}

	t.Run("nothing pushed reads as an empty object", func(t *testing.T) {
		response := get(palma, palmaKey, kosyncDocument)
		assert.Equal(t, http.StatusOK, response.Code)
		assert.JSONEq(t, `{}`, response.Body.String())
	})

	t.Run("a push reads back on another Device of the owner", func(t *testing.T) {
		before := time.Now().Unix()
		pushed := put(palma, palmaKey, kosyncPushBody("/body/DocFragment[3]/body/p.0", "0.4", "PocketBook", "PB-1"))
		require.Equal(t, http.StatusOK, pushed.Code)
		var ack struct {
			Document  string `json:"document"`
			Timestamp int64  `json:"timestamp"`
		}
		require.NoError(t, json.Unmarshal(pushed.Body.Bytes(), &ack))
		assert.Equal(t, kosyncDocument, ack.Document)
		assert.GreaterOrEqual(t, ack.Timestamp, before)
		assert.LessOrEqual(t, ack.Timestamp, time.Now().Unix())

		pulled := get(kobo, koboKey, kosyncDocument)
		require.Equal(t, http.StatusOK, pulled.Code)
		var got struct {
			Document   string  `json:"document"`
			Percentage float64 `json:"percentage"`
			Progress   string  `json:"progress"`
			Device     string  `json:"device"`
			DeviceID   string  `json:"device_id"`
			Timestamp  int64   `json:"timestamp"`
		}
		require.NoError(t, json.Unmarshal(pulled.Body.Bytes(), &got))
		assert.Equal(t, kosyncDocument, got.Document)
		assert.InDelta(t, 0.4, got.Percentage, 1e-9)
		assert.Equal(t, "/body/DocFragment[3]/body/p.0", got.Progress)
		assert.Equal(t, "PocketBook", got.Device)
		assert.Equal(t, "PB-1", got.DeviceID)
		assert.Equal(t, ack.Timestamp, got.Timestamp)
		assert.Equal(t, "no-store", pulled.Header().Get("Cache-Control"))
	})

	t.Run("the last push wins", func(t *testing.T) {
		require.Equal(t, http.StatusOK, put(kobo, koboKey, kosyncPushBody("later", "0.1", "Kobo", "KB-1")).Code)
		var got struct {
			Progress   string  `json:"progress"`
			Percentage float64 `json:"percentage"`
			Device     string  `json:"device"`
		}
		require.NoError(t, json.Unmarshal(get(palma, palmaKey, kosyncDocument).Body.Bytes(), &got))
		assert.Equal(t, "later", got.Progress)
		assert.InDelta(t, 0.1, got.Percentage, 1e-9)
		assert.Equal(t, "Kobo", got.Device)
	})

	t.Run("a push with empty or no metadata keeps the stored metadata", func(t *testing.T) {
		withMetadata := strings.TrimSuffix(kosyncPushBody("m", "0.2", "Kobo", "KB-1"), "}") + `,"metadata":{"title":"Faust","authors":"Goethe","filename":"faust.epub"}}`
		require.Equal(t, http.StatusOK, put(kobo, koboKey, withMetadata).Code)
		require.Equal(t, http.StatusOK, put(kobo, koboKey, strings.TrimSuffix(kosyncPushBody("n", "0.3", "Kobo", "KB-1"), "}")+`,"metadata":{"title":"","filename":"other.epub"}}`).Code)
		require.Equal(t, http.StatusOK, put(kobo, koboKey, kosyncPushBody("o", "0.35", "Kobo", "KB-1")).Code)
		var title, authors, filename string
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT title, authors, filename FROM kosync_documents WHERE document_digest = $1`, kosyncDocument).Scan(&title, &authors, &filename))
		assert.Equal(t, "Faust", title)
		assert.Equal(t, "Goethe", authors)
		assert.Equal(t, "other.epub", filename)
	})

	t.Run("bad fields are refused with 403 and the reference bodies", func(t *testing.T) {
		cases := map[string]struct{ body, want string }{
			"no document":             {`{"progress":"p","percentage":0.5,"device":"d","device_id":"i"}`, `{"code":2004,"message":"Field 'document' not provided."}`},
			"colon":                   {`{"document":"a:b","progress":"p","percentage":0.5,"device":"d","device_id":"i"}`, `{"code":2004,"message":"Field 'document' not provided."}`},
			"unservable":              {`{"document":"a/b","progress":"p","percentage":0.5,"device":"d","device_id":"i"}`, `{"code":2007,"message":"Field 'document' contains characters the read route cannot serve."}`},
			"no progress":             {`{"document":"abc","percentage":0.5,"device":"d","device_id":"i"}`, `{"code":2003,"message":"Invalid request"}`},
			"no percentage":           {`{"document":"abc","progress":"p","device":"d","device_id":"i"}`, `{"code":2003,"message":"Invalid request"}`},
			"no device":               {`{"document":"abc","progress":"p","percentage":0.5,"device_id":"i"}`, `{"code":2003,"message":"Invalid request"}`},
			"no device_id":            {`{"document":"abc","progress":"p","percentage":0.5,"device":"d"}`, `{"code":2003,"message":"Invalid request"}`},
			"percentage out of range": {`{"document":"abc","progress":"p","percentage":1.5,"device":"d","device_id":"i"}`, `{"code":2003,"message":"Invalid request"}`},
			"oversized progress":      {`{"document":"abc","progress":"` + strings.Repeat("x", 5000) + `","percentage":0.5,"device":"d","device_id":"i"}`, `{"code":2003,"message":"Invalid request"}`},
			"body over the cap":       {`{"document":"abc","progress":"` + strings.Repeat("x", 20<<10) + `"}`, `{"code":2003,"message":"Invalid request"}`},
			"not JSON":                {`nope`, `{"code":2003,"message":"Invalid request"}`},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				response := put(palma, palmaKey, c.body)
				assert.Equal(t, http.StatusForbidden, response.Code)
				assert.JSONEq(t, c.want, response.Body.String())
			})
		}
	})

	t.Run("a missing or wrong credential is refused", func(t *testing.T) {
		for name, creds := range map[string][2]string{"none": {"", ""}, "wrong key": {palma, auth.DeviceKey("wrong")}, "account password": {alice.Username, auth.DeviceKey("alice-password")}} {
			t.Run(name, func(t *testing.T) {
				for _, response := range []*httptest.ResponseRecorder{put(creds[0], creds[1], kosyncPushBody("x", "0.5", "d", "i")), get(creds[0], creds[1], kosyncDocument)} {
					assert.Equal(t, http.StatusUnauthorized, response.Code)
					assert.JSONEq(t, kosyncUnauthorized, response.Body.String())
				}
			})
		}
		session := kosyncRequest(t, h, http.MethodGet, "/kosync/syncs/progress/"+kosyncDocument, "", "", "", aliceCookies...)
		assert.Equal(t, http.StatusUnauthorized, session.Code)
	})

	t.Run("each owner has their own progress", func(t *testing.T) {
		assert.JSONEq(t, `{}`, get(bobUser, bobKey, kosyncDocument).Body.String())
		require.Equal(t, http.StatusOK, put(bobUser, bobKey, kosyncPushBody("bobs", "0.9", "Kindle", "BK-1")).Code)
		var got struct {
			Progress string `json:"progress"`
		}
		require.NoError(t, json.Unmarshal(get(palma, palmaKey, kosyncDocument).Body.Bytes(), &got))
		assert.NotEqual(t, "bobs", got.Progress)
		require.NoError(t, json.Unmarshal(get(bobUser, bobKey, kosyncDocument).Body.Bytes(), &got))
		assert.Equal(t, "bobs", got.Progress)
	})

	t.Run("a push survives revoking the Device that sent it", func(t *testing.T) {
		require.Equal(t, http.StatusOK, put(palma, palmaKey, kosyncPushBody("from-palma", "0.6", "PocketBook", "PB-1")).Code)
		revoked := perform(t, h, http.MethodPost, "/devices/"+palmaID+"/revoke", url.Values{"csrf_token": {aliceCSRF}}, aliceCookies)
		require.Equal(t, http.StatusSeeOther, revoked.Code)
		assert.Equal(t, http.StatusUnauthorized, get(palma, palmaKey, kosyncDocument).Code)
		pulled := get(kobo, koboKey, kosyncDocument)
		require.Equal(t, http.StatusOK, pulled.Code)
		assert.Contains(t, pulled.Body.String(), `"progress":"from-palma"`)
		var ref string
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT device_ref::text FROM kosync_documents WHERE owner_id = $1`, alice.ID).Scan(&ref))
		assert.Equal(t, palmaID, ref)
	})
}
