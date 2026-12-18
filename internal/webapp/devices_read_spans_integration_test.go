//go:build integration

package webapp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readSpanNotice is what a Device that reads without sending Read spans is told.
const readSpanNotice = "Update the Mouseion plugin on this Device to record what you read."

const readSpanNoticeDigest = "99999999999999999999999999999999"

// readSpanNoticeSetup is a server with one learner and a fixed clock, so the
// seven-day window is deterministic.
type readSpanNoticeSetup struct {
	h       http.Handler
	store   *persistence.PostgresStore
	alice   domain.User
	cookies []*http.Cookie
	now     time.Time
}

func newReadSpanNoticeSetup(t *testing.T) *readSpanNoticeSetup {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	alice := createAccount(t, ctx, store, "read-span-alice", "alice-password")
	authService := auth.New(store, time.Hour, time.Now)
	deps := storeDependencies(store)
	deps.Devices = auth.NewDeviceService(store, time.Now)
	deps.CalibreLibraries = auth.NewCalibreService(store, time.Now)
	now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	h := New(Services{
		Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour),
		Store: deps, SessionLifetime: time.Hour, Clock: func() time.Time { return now },
	})
	cookies, _ := loginCookies(t, h, "read-span-alice", "alice-password")
	return &readSpanNoticeSetup{h: h, store: store, alice: alice, cookies: cookies, now: now}
}

func (s *readSpanNoticeSetup) addDevice(t *testing.T) domain.Device {
	t.Helper()
	device, err := s.store.CreateDevice(t.Context(), s.alice.ID, "Kobo", "kobo-read-spans", "key-hash")
	require.NoError(t, err)
	return device
}

func (s *readSpanNoticeSetup) recordPageVisit(t *testing.T, deviceID string, start, received time.Time) {
	t.Helper()
	_, err := s.store.RecordPageVisits(t.Context(), s.alice.ID, deviceID, domain.PageVisitBatch{Visits: []domain.PageVisit{{
		Digest: readSpanNoticeDigest, Page: 1, TotalPages: 10, Start: start, Duration: 60,
	}}}, received)
	require.NoError(t, err)
}

func (s *readSpanNoticeSetup) recordReadSpan(t *testing.T, deviceID string, start, received time.Time) {
	t.Helper()
	_, err := s.store.RecordReadSpans(t.Context(), s.alice.ID, deviceID, domain.ReadSpanBatch{Spans: []domain.ReadSpan{{
		Digest: readSpanNoticeDigest, Start: start, Duration: 30,
		StartXPointer: "/body/DocFragment[1]/body/p[1]/text().0",
		EndXPointer:   "/body/DocFragment[1]/body/p[1]/text().10",
	}}}, received)
	require.NoError(t, err)
}

func (s *readSpanNoticeSetup) devicesPage(t *testing.T) string {
	t.Helper()
	return getAs(t, s.h, "/devices", s.cookies).Body.String()
}

func TestDevicesAsksToUpdateAPluginThatSendsNoReadSpans(t *testing.T) {
	t.Parallel()
	t.Run("a Device that sent recent Page visits and no Read span", func(t *testing.T) {
		s := newReadSpanNoticeSetup(t)
		device := s.addDevice(t)
		s.recordPageVisit(t, device.ID, s.now.Add(-2*24*time.Hour), s.now.Add(-2*24*time.Hour))

		page := s.devicesPage(t)
		assert.Contains(t, page, device.Name)
		assert.Contains(t, page, readSpanNotice)
	})

	t.Run("a backfill of old Page visits sent now", func(t *testing.T) {
		s := newReadSpanNoticeSetup(t)
		device := s.addDevice(t)
		s.recordPageVisit(t, device.ID, s.now.Add(-30*24*time.Hour), s.now.Add(-time.Hour))

		assert.Contains(t, s.devicesPage(t), readSpanNotice)
	})

	t.Run("absent once the Device sends a Read span", func(t *testing.T) {
		s := newReadSpanNoticeSetup(t)
		device := s.addDevice(t)
		s.recordPageVisit(t, device.ID, s.now.Add(-2*24*time.Hour), s.now.Add(-2*24*time.Hour))
		require.Contains(t, s.devicesPage(t), readSpanNotice)

		s.recordReadSpan(t, device.ID, s.now.Add(-time.Hour), s.now.Add(-time.Hour))

		page := s.devicesPage(t)
		assert.Contains(t, page, device.Name)
		assert.NotContains(t, page, readSpanNotice)
	})

	t.Run("absent when the Device sent no recent Page visit", func(t *testing.T) {
		s := newReadSpanNoticeSetup(t)
		device := s.addDevice(t)
		s.recordPageVisit(t, device.ID, s.now.Add(-2*24*time.Hour), s.now.Add(-8*24*time.Hour))

		page := s.devicesPage(t)
		assert.Contains(t, page, device.Name)
		assert.NotContains(t, page, readSpanNotice)
	})

	t.Run("absent on a revoked Device", func(t *testing.T) {
		s := newReadSpanNoticeSetup(t)
		device := s.addDevice(t)
		s.recordPageVisit(t, device.ID, s.now.Add(-2*24*time.Hour), s.now.Add(-2*24*time.Hour))
		require.NoError(t, s.store.RevokeDevice(t.Context(), s.alice.ID, device.ID, s.now))

		page := s.devicesPage(t)
		assert.Contains(t, page, device.Name)
		assert.NotContains(t, page, readSpanNotice, "a revoked Device is never asked to update its plugin")
	})
}
