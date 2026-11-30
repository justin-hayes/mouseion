package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// requireStatisticsPosition asserts the Book's Reading position is a statistics
// report with the fraction, the Device's name (kosyncDeviceName) and the time
// the day's last visit ended.
func requireStatisticsPosition(t *testing.T, h Harness, bookID string, fraction float64, at time.Time) {
	t.Helper()
	detail := requireDetail(t, h, h.Seeds().Owner(), bookID)
	require.NotNil(t, detail.ReadingPosition, "the Book has a Reading position")
	assert.InDelta(t, fraction, detail.ReadingPosition.Fraction, 1e-9)
	assert.Equal(t, domain.PositionSourceStatistics, detail.ReadingPosition.Source)
	assert.Equal(t, kosyncDeviceName, detail.ReadingPosition.DeviceName)
	assert.Nil(t, detail.ReadingPosition.Place)
	assert.True(t, detail.ReadingPosition.RecordedAt.Equal(at), "recorded at %v, want %v", detail.ReadingPosition.RecordedAt, at)
}

// linkedStatisticsBook is a Book the owner's digest is linked to, with no push:
// the plugin registered the digest, and the owner linked it.
func linkedStatisticsBook(t *testing.T, h Harness, owner, device string) string {
	t.Helper()
	bookID := seedBook(t, h, BookSeed{})
	recordVisits(t, h, owner, device)
	require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))
	return bookID
}

// statisticsPositionScenarios pin the statistics Position reports: one per
// Book, digest and Reading day, computed over every stored visit of the day.
func statisticsPositionScenarios() []Scenario {
	day := func(t *testing.T, hour, minute int) time.Time {
		t.Helper()
		return berlinTime(t, time.November, 20, hour, minute)
	}
	return []Scenario{{
		Name: "visits of a linked digest give the Book a statistics position at the end of the day's last visit",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := linkedStatisticsBook(t, h, owner, device)

			recordVisits(t, h, owner, device, visitAt(10, 30, day(t, 9, 0)), visitAt(40, 60, day(t, 20, 0)), visitAt(25, 30, day(t, 12, 0)))

			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID))
			requireStatisticsPosition(t, h, bookID, 0.4, day(t, 20, 0).Add(time.Minute))
		},
	}, {
		Name: "a later batch of the same day replaces the day's report",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := linkedStatisticsBook(t, h, owner, device)

			recordVisits(t, h, owner, device, visitAt(10, 30, day(t, 9, 0)))
			recordVisits(t, h, owner, device, visitAt(12, 30, day(t, 9, 10)))

			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID))
			requireStatisticsPosition(t, h, bookID, 0.12, day(t, 9, 10).Add(30*time.Second))
		},
	}, {
		Name: "a late upload of an earlier visit does not displace the day's later visit",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := linkedStatisticsBook(t, h, owner, device)

			recordVisits(t, h, owner, device, visitAt(80, 30, day(t, 20, 0)))
			recordVisits(t, h, owner, device, visitAt(10, 30, day(t, 9, 0)))

			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID))
			requireStatisticsPosition(t, h, bookID, 0.8, day(t, 20, 0).Add(30*time.Second))
		},
	}, {
		Name: "resending a stored visit changes nothing",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := linkedStatisticsBook(t, h, owner, device)

			recordVisits(t, h, owner, device, visitAt(30, 30, day(t, 9, 0)))
			recordVisits(t, h, owner, device, visitAt(30, 30, day(t, 9, 0)))

			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID))
			requireStatisticsPosition(t, h, bookID, 0.3, day(t, 9, 0).Add(30*time.Second))
		},
	}, {
		Name: "each Reading day keeps its own report and the latest one is the position",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := linkedStatisticsBook(t, h, owner, device)

			recordVisits(t, h, owner, device, visitAt(20, 30, day(t, 9, 0)), visitAt(2, 30, day(t, 3, 0)))

			assert.Equal(t, 2, h.Kosync().PositionReportCount(t, owner, bookID), "03:00 on the 20th is still the 19th")
			requireStatisticsPosition(t, h, bookID, 0.2, day(t, 9, 0).Add(30*time.Second))
		},
	}, {
		Name: "a visit of a digest linked to no Book gives no position",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})

			recordVisits(t, h, owner, device, visitAt(20, 30, day(t, 9, 0)))

			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, bookID))
			assert.Nil(t, requireDetail(t, h, owner, bookID).ReadingPosition)
		},
	}, {
		Name: "another owner's visits of the same digest give this owner's Book no position",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := linkedStatisticsBook(t, h, owner, device)
			other := h.Seeds().OtherOwner()
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)

			recordVisits(t, h, other, otherDevice, visitAt(20, 30, day(t, 9, 0)))

			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, bookID))
		},
	}, {
		Name: "a newer manual entry is the position and a later statistics day beats an older manual entry",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := linkedStatisticsBook(t, h, owner, device)
			recordVisits(t, h, owner, device, visitAt(20, 30, day(t, 9, 0)))

			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), day(t, 12, 0)))
			requirePosition(t, h, bookID, 0.5)

			recordVisits(t, h, owner, device, visitAt(60, 30, berlinTime(t, time.November, 21, 9, 0)))
			requireStatisticsPosition(t, h, bookID, 0.6, berlinTime(t, time.November, 21, 9, 0).Add(30*time.Second))
		},
	}, {
		Name: "withdrawing a manual entry leaves the statistics report, and a statistics latest cannot be withdrawn",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := linkedStatisticsBook(t, h, owner, device)
			recordVisits(t, h, owner, device, visitAt(20, 30, day(t, 9, 0)))
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), day(t, 12, 0)))

			require.NoError(t, h.Positions().WithdrawManualPosition(owner, bookID))

			requireStatisticsPosition(t, h, bookID, 0.2, day(t, 9, 0).Add(30*time.Second))
			require.ErrorIs(t, h.Positions().WithdrawManualPosition(owner, bookID), domain.ErrLatestPositionNotManual)
			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID))
		},
	}}
}
