package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// linkedBookWithDevice is a Book whose digest the first push links, and the
// owner's Device that pushes.
func linkedBookWithDevice(t *testing.T, h Harness, owner string) (bookID, device string) {
	t.Helper()
	device = h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	bookID = seedBook(t, h, BookSeed{})
	h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
	return bookID, device
}

// positionThinningScenarios pin thinning: a Device's pushes within five minutes
// of its last report leave one report holding the last push.
func positionThinningScenarios() []Scenario {
	return []Scenario{{
		Name: "pushes within five minutes of each other leave one report holding the last",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedBookWithDevice(t, h, owner)
			pushDocument(t, h, owner, device, "a", 0.1, positionEpoch)
			pushDocument(t, h, owner, device, "b", 0.2, positionEpoch.Add(2*time.Minute))
			last := positionEpoch.Add(4 * time.Minute)
			pushDocument(t, h, owner, device, "c", 0.3, last)
			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID))
			requireDevicePosition(t, h, bookID, 0.3, last)
		},
	}, {
		Name: "a push five minutes after the last report adds a second",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedBookWithDevice(t, h, owner)
			pushDocument(t, h, owner, device, "a", 0.1, positionEpoch)
			later := positionEpoch.Add(domain.PushThinningWindow)
			pushDocument(t, h, owner, device, "b", 0.2, later)
			assert.Equal(t, 2, h.Kosync().PositionReportCount(t, owner, bookID))
			requireDevicePosition(t, h, bookID, 0.2, later)
		},
	}, {
		Name: "a window measured from the replaced report's last push keeps sliding",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedBookWithDevice(t, h, owner)
			for i, minutes := range []int{0, 4, 8, 12} {
				pushDocument(t, h, owner, device, "p", 0.1*float64(i+1), positionEpoch.Add(time.Duration(minutes)*time.Minute))
			}
			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID))
			requireDevicePosition(t, h, bookID, 0.4, positionEpoch.Add(12*time.Minute))
		},
	}, {
		Name: "a manual latest report is not replaced by a push",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedBookWithDevice(t, h, owner)
			pushDocument(t, h, owner, device, "a", 0.1, positionEpoch)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), positionEpoch.Add(time.Minute)))
			later := positionEpoch.Add(2 * time.Minute)
			pushDocument(t, h, owner, device, "b", 0.6, later)
			assert.Equal(t, 3, h.Kosync().PositionReportCount(t, owner, bookID))
			requireDevicePosition(t, h, bookID, 0.6, later)
		},
	}, {
		Name: "another Device's latest report is not replaced by a push",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedBookWithDevice(t, h, owner)
			other := h.Kosync().SeedDevice(t, owner, "Phone")
			pushDocument(t, h, owner, other, "a", 0.1, positionEpoch)
			later := positionEpoch.Add(time.Minute)
			pushDocument(t, h, owner, device, "b", 0.2, later)
			assert.Equal(t, 2, h.Kosync().PositionReportCount(t, owner, bookID))
			requireDevicePosition(t, h, bookID, 0.2, later)
		},
	}, {
		Name: "an automatically linking push also replaces the Device's recent report",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedBookWithDevice(t, h, owner)
			const otherDigest = "fedcba9876543210fedcba9876543210"
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, otherDigest)
			pushDocument(t, h, owner, device, "a", 0.1, positionEpoch)
			other := kosyncPush("b", 0.2)
			other.Document = otherDigest
			later := positionEpoch.Add(time.Minute)
			require.NoError(t, h.Kosync().RecordKosyncPush(owner, device, other, later))
			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID))
			requireDevicePosition(t, h, bookID, 0.2, later)
		},
	}, {
		Name: "thinning leaves the last push readable for KOReader",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			_, device := linkedBookWithDevice(t, h, owner)
			pushDocument(t, h, owner, device, "a", 0.1, positionEpoch)
			pushDocument(t, h, owner, device, "b", 0.2, positionEpoch.Add(time.Minute))
			got, err := h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.NoError(t, err)
			assert.Equal(t, "b", got.Progress)
		},
	}}
}
