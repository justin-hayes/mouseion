//go:build integration

//nolint:dupl // the Read span integration tests mirror the Book status ones: each endpoint has its own route and store.
package webauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const readSpansDigest = "0123456789abcdef0123456789abcdef"

// readSpansSetup mounts the plugin surface against Postgres with one learner
// and one Device, as cmd/server does.
type readSpansSetup struct {
	h             http.Handler
	store         *persistence.PostgresStore
	owner, device string
	user, key     string
}

func newReadSpansSetup(t *testing.T) *readSpansSetup {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	hash := testutil.PasswordHash("read-spans-password")
	user, err := store.CreateUserWithPassword(ctx, "read-spans-alice", hash)
	require.NoError(t, err)
	const key = "read-spans-device-key"
	device, err := store.CreateDevice(ctx, user.ID, "Palma", "palma-read-spans", auth.DeviceKeyHash(key))
	require.NoError(t, err)

	return &readSpansSetup{
		h:     NewKoreader(auth.NewDeviceService(store, time.Now), store, store, store, store, store, time.Now),
		store: store, owner: user.ID, device: device.ID, user: "palma-read-spans", key: key,
	}
}

func postReadSpansAs(h http.Handler, user, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, KoreaderPrefix+"/read-spans", strings.NewReader(body))
	r.Header.Set("X-Auth-User", user)
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func (s *readSpansSetup) post(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	return postReadSpansAs(s.h, s.user, s.key, body)
}

func (s *readSpansSetup) stored(t *testing.T) int {
	t.Helper()
	var count int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM read_spans WHERE owner_id = $1`, s.owner).Scan(&count))
	return count
}

func TestKoreaderReadSpanContractFixturesReplayAsThePluginSendsThem(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"live", "several_titles", "cap", "redraw", "sub_second", "duplicate", "malformed"} {
		t.Run(name, func(t *testing.T) {
			fixture := loadReadSpanContractCase(t, name)
			s := newReadSpansSetup(t)
			for _, earlier := range fixture.Setup {
				w := s.post(t, string(earlier))
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			}

			w := s.post(t, string(fixture.Request))
			var request struct {
				Spans []json.RawMessage `json:"spans"`
			}
			require.NoError(t, json.Unmarshal(fixture.Request, &request))
			want := len(request.Spans)
			if fixture.Status != http.StatusOK {
				want = 0
			}

			t.Run("answers", func(t *testing.T) {
				require.Equal(t, fixture.Status, w.Code, w.Body.String())
				require.JSONEq(t, string(fixture.Answer), w.Body.String())
			})
			t.Run("stores", func(t *testing.T) {
				require.Equal(t, want, s.stored(t))
			})
		})
	}
}

func TestKoreaderReadSpansOfARevokedDeviceAreKept(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	live := loadReadSpanContractCase(t, "live")
	w := s.post(t, string(live.Request))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, 3, s.stored(t))

	require.NoError(t, s.store.RevokeDevice(t.Context(), s.owner, s.device, time.Now()))

	w = s.post(t, string(live.Request))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, 3, s.stored(t), "a revoked Device's Read spans stay")
}

func TestKoreaderReadSpansNeedADeviceCredentialAgainstPostgres(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	live := loadReadSpanContractCase(t, "live")
	cases := map[string]struct{ user, key string }{
		"no credential": {"", ""},
		"wrong key":     {s.user, "wrong"},
	}
	for name, credentials := range cases {
		t.Run(name, func(t *testing.T) {
			w := postReadSpansAs(s.h, credentials.user, credentials.key, string(live.Request))

			assert.Equal(t, http.StatusUnauthorized, w.Code)
			assert.JSONEq(t, `{"code":2001,"message":"Unauthorized"}`, w.Body.String())
		})
	}
	assert.Zero(t, s.stored(t))
}

func TestKoreaderReadSpansRegisterTheirDocumentsAsUnlinked(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	live := loadReadSpanContractCase(t, "live")
	w := s.post(t, string(live.Request))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	documents, err := s.store.ListUnlinkedDocuments(t.Context(), s.owner)
	require.NoError(t, err)
	index := -1
	for i := range documents {
		if documents[i].Digest == readSpansDigest {
			index = i
		}
	}
	require.NotEqual(t, -1, index, "the batch's document is not registered")
	assert.Equal(t, "Faust", documents[index].Title)
	assert.Equal(t, "Johann Wolfgang von Goethe", documents[index].Authors)
	assert.Equal(t, "Palma", documents[index].DeviceName)
	assert.False(t, documents[index].HasPosition)
}
