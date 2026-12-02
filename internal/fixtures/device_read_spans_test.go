package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDevicesWithoutReadSpans covers the receive window on both a Page visit
// and a Read span, a backfill of old visits sent now, and another owner's
// Device.
func TestDevicesWithoutReadSpans(t *testing.T) {
	store := NewStore()
	now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	recordVisit := func(owner, device string, page int, start, received time.Time) {
		t.Helper()
		_, err := store.RecordPageVisits(t.Context(), owner, device, domain.PageVisitBatch{Visits: []domain.PageVisit{{
			Digest: "99999999999999999999999999999999", Page: page, TotalPages: 10, Start: start, Duration: 60,
		}}}, received)
		require.NoError(t, err)
	}
	recordSpan := func(owner, device string, start, received time.Time) {
		t.Helper()
		_, err := store.RecordReadSpans(t.Context(), owner, device, domain.ReadSpanBatch{Spans: []domain.ReadSpan{{
			Digest: "99999999999999999999999999999999", Start: start, Duration: 30,
			StartXPointer: "/body/DocFragment[1]/body/p[1]/text().0",
			EndXPointer:   "/body/DocFragment[1]/body/p[1]/text().10",
		}}}, received)
		require.NoError(t, err)
	}

	recordVisit(OwnerID, "reads-without-spans", 1, now.Add(-24*time.Hour), now.Add(-24*time.Hour))
	recordVisit(OwnerID, "backfilled", 2, now.Add(-30*24*time.Hour), now.Add(-30*time.Minute))
	recordVisit(OwnerID, "reads-with-spans", 3, now.Add(-24*time.Hour), now.Add(-24*time.Hour))
	recordSpan(OwnerID, "reads-with-spans", now.Add(-time.Hour), now.Add(-time.Hour))
	recordVisit(OwnerID, "read-long-ago", 4, now.Add(-8*24*time.Hour), now.Add(-8*24*time.Hour))
	recordSpan(OwnerID, "read-long-ago", now.Add(-8*24*time.Hour), now.Add(-8*24*time.Hour))
	recordVisit("another-owner", "another-device", 5, now.Add(-time.Hour), now.Add(-time.Hour))

	deviceIDs, err := store.DevicesWithoutReadSpans(t.Context(), OwnerID, now.Add(-7*24*time.Hour))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"reads-without-spans", "backfilled", "seeded-device-Fixture Boox"}, deviceIDs)
}
