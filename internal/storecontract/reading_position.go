package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var positionEpoch = time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC)

// requireDevicePosition asserts the Book's Reading position is a report a
// Device pushed, with the fraction, the Device's name (kosyncDeviceName) and
// the push time.
func requireDevicePosition(t *testing.T, h Harness, bookID string, fraction float64, at time.Time) {
	t.Helper()
	detail := requireDetail(t, h, h.Seeds().Owner(), bookID)
	require.NotNil(t, detail.ReadingPosition, "the Book has a Reading position")
	assert.InDelta(t, fraction, detail.ReadingPosition.Fraction, 1e-9)
	assert.Equal(t, domain.PositionSourceProgressSync, detail.ReadingPosition.Source)
	assert.Equal(t, kosyncDeviceName, detail.ReadingPosition.DeviceName)
	assert.Nil(t, detail.ReadingPosition.Place)
	assert.True(t, detail.ReadingPosition.RecordedAt.Equal(at), "recorded at %v, want %v", detail.ReadingPosition.RecordedAt, at)
}

// readingPositionScenarios pin that a Book has no Reading position until a
// report reaches it.
func readingPositionScenarios() []Scenario {
	return []Scenario{{
		Name: "a Book with no Position report has no Reading position",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{})
			assert.Nil(t, requireDetail(t, h, h.Seeds().Owner(), bookID).ReadingPosition)
		},
	}}
}
