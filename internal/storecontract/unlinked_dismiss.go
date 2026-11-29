package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unlinkedDismissScenarios pin dismissing an Unlinked document: it leaves the
// list for good, is refused for what is not the learner's or is linked, and
// later pushes still update the progress without linking or reporting.
func unlinkedDismissScenarios() []Scenario {
	return []Scenario{{
		Name: "dismissing an Unlinked document removes it from the list and only once",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch)
			pushDigest(t, h, owner, device, otherKosyncDigest, 0.2, domain.KosyncMetadata{}, positionEpoch.Add(-time.Hour))
			require.NoError(t, h.Unlinked().DismissUnlinkedDocument(owner, kosyncDigest, positionEpoch))
			assert.Equal(t, []string{otherKosyncDigest}, unlinkedDigests(t, h, owner))
			require.ErrorIs(t, h.Unlinked().DismissUnlinkedDocument(owner, kosyncDigest, positionEpoch), domain.ErrNotFound)
		},
	}, {
		Name: "dismissing refuses a digest nobody pushed, another owner's and a linked one",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			require.ErrorIs(t, h.Unlinked().DismissUnlinkedDocument(owner, kosyncDigest, positionEpoch), domain.ErrNotFound)

			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch)
			require.ErrorIs(t, h.Unlinked().DismissUnlinkedDocument(other, kosyncDigest, positionEpoch), domain.ErrNotFound)
			assert.Equal(t, []string{kosyncDigest}, unlinkedDigests(t, h, owner), "another owner's dismissal changed nothing")

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))
			require.ErrorIs(t, h.Unlinked().DismissUnlinkedDocument(owner, kosyncDigest, positionEpoch), domain.ErrNotFound)
			assert.Len(t, documentLinks(t, h, owner, bookID), 1)
		},
	}, {
		Name: "a push to a dismissed document updates the progress and adds no Position report",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			pushDigest(t, h, owner, device, kosyncDigest, 0.2, domain.KosyncMetadata{}, positionEpoch)
			require.NoError(t, h.Unlinked().DismissUnlinkedDocument(owner, kosyncDigest, positionEpoch))
			// A Book that carries the digest later is still not linked by a push.
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			later := positionEpoch.Add(time.Hour)
			pushDigest(t, h, owner, device, kosyncDigest, 0.7, domain.KosyncMetadata{}, later)

			got, err := h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.NoError(t, err)
			assert.InDelta(t, 0.7, got.Percentage, 1e-9)
			assert.True(t, got.PushedAt.Equal(later))
			assert.Empty(t, documentLinks(t, h, owner, bookID))
			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, bookID))
			assert.Nil(t, requireDetail(t, h, owner, bookID).ReadingPosition)
			assert.Empty(t, unlinkedDigests(t, h, owner), "the push does not bring it back")
		},
	}}
}
