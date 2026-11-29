package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// KosyncProgressStore is the kosync progress surface under test: the last push
// per owner and Document digest, a signal only.
type KosyncProgressStore interface {
	// SeedDevice adds a Device with the name for the owner and returns its ID.
	SeedDevice(t *testing.T, owner, name string) string
	// RecordKosyncPush stores the push as the owner's progress for its Document
	// digest, on behalf of the Device. Last write wins.
	RecordKosyncPush(owner, deviceID string, push domain.KosyncPush, at time.Time) error
	// KosyncProgress returns the owner's last push for the Document digest, or
	// the adapter's not-found error (domain.ErrNotFound) when none was pushed.
	KosyncProgress(owner, document string) (domain.KosyncProgress, error)
	// PositionReportCount is the number of Position reports of the owner's Book,
	// counting the ones the Reading position hides.
	PositionReportCount(t *testing.T, owner, bookID string) int
}

const kosyncDigest = "0123456789abcdef0123456789abcdef"

func kosyncPush(progress string, percentage float64) domain.KosyncPush {
	return domain.KosyncPush{Document: kosyncDigest, Progress: progress, Percentage: percentage, Device: "PocketBook", DeviceID: "A1B2C3"}
}

// kosyncProgressScenarios pin the kosync progress: read back what was pushed,
// last write wins, and each owner has their own.
func kosyncProgressScenarios() []Scenario {
	return []Scenario{{
		Name: "kosync progress reads back what was pushed",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, "Contract device")
			at := positionEpoch.Add(time.Minute)
			require.NoError(t, h.Kosync().RecordKosyncPush(owner, device, kosyncPush("/body/DocFragment[2]/body/p[1]/text().0", 0.25), at))
			got, err := h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.NoError(t, err)
			assert.Equal(t, kosyncDigest, got.Document)
			assert.Equal(t, "/body/DocFragment[2]/body/p[1]/text().0", got.Progress)
			assert.InDelta(t, 0.25, got.Percentage, 1e-9)
			assert.Equal(t, "PocketBook", got.Device)
			assert.Equal(t, "A1B2C3", got.DeviceID)
			assert.True(t, got.PushedAt.Equal(at), "pushed at %v, want %v", got.PushedAt, at)
		},
	}, {
		Name: "the last kosync push wins, even when its percentage is lower",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, "Contract device")
			require.NoError(t, h.Kosync().RecordKosyncPush(owner, device, kosyncPush("first", 0.9), positionEpoch))
			second := kosyncPush("second", 0.1)
			second.Device, second.DeviceID = "Kobo", "ZZ9"
			require.NoError(t, h.Kosync().RecordKosyncPush(owner, device, second, positionEpoch.Add(time.Hour)))
			got, err := h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.NoError(t, err)
			assert.Equal(t, "second", got.Progress)
			assert.InDelta(t, 0.1, got.Percentage, 1e-9)
			assert.Equal(t, "Kobo", got.Device)
			assert.Equal(t, "ZZ9", got.DeviceID)
		},
	}, {
		Name: "kosync progress for a Document nobody pushed is not found",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, "Contract device")
			_, err := h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.ErrorIs(t, err, domain.ErrNotFound)
			require.NoError(t, h.Kosync().RecordKosyncPush(owner, device, kosyncPush("p", 0.5), positionEpoch))
			_, err = h.Kosync().KosyncProgress(owner, "ffffffffffffffffffffffffffffffff")
			require.ErrorIs(t, err, domain.ErrNotFound)
		},
	}, {
		Name: "kosync progress is the owner's own",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			ownerDevice := h.Kosync().SeedDevice(t, owner, "Contract device")
			otherDevice := h.Kosync().SeedDevice(t, other, "Contract device")
			require.NoError(t, h.Kosync().RecordKosyncPush(owner, ownerDevice, kosyncPush("mine", 0.3), positionEpoch))
			_, err := h.Kosync().KosyncProgress(other, kosyncDigest)
			require.ErrorIs(t, err, domain.ErrNotFound)
			require.NoError(t, h.Kosync().RecordKosyncPush(other, otherDevice, kosyncPush("theirs", 0.8), positionEpoch))
			mine, err := h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.NoError(t, err)
			assert.Equal(t, "mine", mine.Progress)
		},
	}}
}
