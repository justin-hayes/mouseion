//go:build integration

//nolint:dupl // the Book status integration tests mirror the Read span ones: each endpoint has its own route and store.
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

const bookStatusesDigest = "0123456789abcdef0123456789abcdef"

// bookStatusesSetup mounts the plugin surface against Postgres with one learner
// and one Device, as cmd/server does.
type bookStatusesSetup struct {
	h             http.Handler
	store         *persistence.PostgresStore
	owner, device string
	user, key     string
}

func newBookStatusesSetup(t *testing.T) *bookStatusesSetup {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	hash := testutil.PasswordHash("book-statuses-password")
	user, err := store.CreateUserWithPassword(ctx, "book-statuses-alice", hash)
	require.NoError(t, err)
	const key = "book-statuses-device-key"
	device, err := store.CreateDevice(ctx, user.ID, "Palma", "palma-book-statuses", auth.DeviceKeyHash(key))
	require.NoError(t, err)

	return &bookStatusesSetup{
		h:     NewKoreader(auth.NewDeviceService(store, time.Now), store, store, store, store, store, time.Now),
		store: store, owner: user.ID, device: device.ID, user: "palma-book-statuses", key: key,
	}
}

func postBookStatusesAs(h http.Handler, user, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, KoreaderPrefix+"/book-statuses", strings.NewReader(body))
	r.Header.Set("X-Auth-User", user)
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func (s *bookStatusesSetup) post(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	return postBookStatusesAs(s.h, s.user, s.key, body)
}

func (s *bookStatusesSetup) stored(t *testing.T) int {
	t.Helper()
	var count int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM book_status_reports WHERE owner_id = $1`, s.owner).Scan(&count))
	return count
}

func TestKoreaderBookStatusContractFixturesReplayAsThePluginSendsThem(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"single", "multi_document", "backfill", "duplicate", "malformed"} {
		t.Run(name, func(t *testing.T) {
			fixture := loadBookStatusContractCase(t, name)
			s := newBookStatusesSetup(t)
			for _, earlier := range fixture.Setup {
				w := s.post(t, string(earlier))
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			}

			w := s.post(t, string(fixture.Request))
			var request struct {
				Statuses []json.RawMessage `json:"statuses"`
			}
			require.NoError(t, json.Unmarshal(fixture.Request, &request))
			want := len(request.Statuses)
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

func TestKoreaderBookStatusesStoreTheReportAsSent(t *testing.T) {
	t.Parallel()
	s := newBookStatusesSetup(t)
	single := loadBookStatusContractCase(t, "single")
	w := s.post(t, string(single.Request))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var status string
	var statusDate, observedAt time.Time
	var backfill bool
	require.NoError(t, s.store.Pool().QueryRow(t.Context(),
		`SELECT status, status_date, observed_at, backfill FROM book_status_reports WHERE owner_id = $1`,
		s.owner).Scan(&status, &statusDate, &observedAt, &backfill))
	t.Run("stores the report as sent", func(t *testing.T) {
		require.Equal(t, "complete", status)
		require.Equal(t, "2026-09-20", statusDate.Format(time.DateOnly))
		require.True(t, observedAt.Equal(time.Unix(1790000000, 0)))
		require.False(t, backfill)
	})
}

func TestKoreaderBookStatusesOfARevokedDeviceAreKept(t *testing.T) {
	t.Parallel()
	s := newBookStatusesSetup(t)
	single := loadBookStatusContractCase(t, "single")
	w := s.post(t, string(single.Request))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, 1, s.stored(t))

	require.NoError(t, s.store.RevokeDevice(t.Context(), s.owner, s.device, time.Now()))

	w = s.post(t, string(single.Request))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, 1, s.stored(t), "a revoked Device's Book status reports stay")
}

func TestKoreaderBookStatusesNeedADeviceCredentialAgainstPostgres(t *testing.T) {
	t.Parallel()
	s := newBookStatusesSetup(t)
	single := loadBookStatusContractCase(t, "single")
	cases := map[string]struct{ user, key string }{
		"no credential": {"", ""},
		"wrong key":     {s.user, "wrong"},
	}
	for name, credentials := range cases {
		t.Run(name, func(t *testing.T) {
			w := postBookStatusesAs(s.h, credentials.user, credentials.key, string(single.Request))

			assert.Equal(t, http.StatusUnauthorized, w.Code)
			assert.JSONEq(t, `{"code":2001,"message":"Unauthorized"}`, w.Body.String())
		})
	}
	assert.Zero(t, s.stored(t))
}

func TestKoreaderBookStatusesRegisterTheirDocumentsAsUnlinked(t *testing.T) {
	t.Parallel()
	s := newBookStatusesSetup(t)
	single := loadBookStatusContractCase(t, "single")
	w := s.post(t, string(single.Request))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	documents, err := s.store.ListUnlinkedDocuments(t.Context(), s.owner)
	require.NoError(t, err)
	index := -1
	for i := range documents {
		if documents[i].Digest == bookStatusesDigest {
			index = i
		}
	}
	require.NotEqual(t, -1, index, "the batch's document is not registered")
	t.Run("keeps the batch's document details and Device", func(t *testing.T) {
		require.Equal(t, "Faust", documents[index].Title)
		require.Equal(t, "Johann Wolfgang von Goethe", documents[index].Authors)
		require.Equal(t, "Palma", documents[index].DeviceName)
		require.False(t, documents[index].HasPosition)
	})
}
