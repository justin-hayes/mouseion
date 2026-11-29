package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// DocumentUnlinkStore is the confirmed Document link surface under test:
// listing the learner's confirmed links and unlinking one.
type DocumentUnlinkStore interface {
	// ListConfirmedDocumentLinks lists the owner's confirmed Document links,
	// oldest link first.
	ListConfirmedDocumentLinks(owner string) ([]domain.ConfirmedDocumentLink, error)
	// UnlinkDocument deletes the owner's confirmed link of the digest to the
	// Book and every progress_sync and statistics report of that Book for the digest. An
	// automatic link, an unknown link, a link of another Book and another
	// owner's link are domain.ErrNotFound and change nothing.
	UnlinkDocument(owner, bookID, digest string) error
}

// confirmDocumentLink pushes the digest and links it to the Book as a
// confirmed link, which records the push as a report of the Book.
func confirmDocumentLink(t *testing.T, h Harness, owner, device, bookID, digest string, percentage float64, at time.Time) {
	t.Helper()
	pushDigest(t, h, owner, device, digest, percentage, domain.KosyncMetadata{}, at)
	require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, digest, bookID))
}

// documentUnlinkScenarios pin unlinking a confirmed Document link: only that
// link's device reports go, and the digest is Unlinked again.
func documentUnlinkScenarios() []Scenario {
	return []Scenario{{
		Name: "unlinking a confirmed link deletes its device reports only and the digest is Unlinked again",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.2), positionEpoch))
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.6, positionEpoch.Add(time.Hour))
			requireDevicePosition(t, h, bookID, 0.6, positionEpoch.Add(time.Hour))
			assert.Empty(t, unlinkedDigests(t, h, owner))

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest))

			assert.Empty(t, documentLinks(t, h, owner, bookID))
			requirePosition(t, h, bookID, 0.2)
			assert.Equal(t, []string{kosyncDigest}, unlinkedDigests(t, h, owner))
			links, err := h.Unlinks().ListConfirmedDocumentLinks(owner)
			require.NoError(t, err)
			assert.Empty(t, links)
		},
	}, {
		Name: "unlinking deletes the digest's statistics reports and the Reading position falls back",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.2), positionEpoch.AddDate(0, 0, -30)))
			recordVisits(t, h, owner, device, visitAt(40, 60, berlinTime(t, time.November, 20, 20, 0)))
			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))
			requireStatisticsPosition(t, h, bookID, 0.4, berlinTime(t, time.November, 20, 20, 0).Add(time.Minute))

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest))

			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID), "the manual report only")
			requirePosition(t, h, bookID, 0.2)
		},
	}, {
		Name: "relinking the digest creates the statistics reports again, on the Book it is relinked to",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := linkedStatisticsBook(t, h, owner, device)
			otherBook := seedBook(t, h, BookSeed{})
			at := berlinTime(t, time.November, 20, 20, 0)
			recordVisits(t, h, owner, device, visitAt(40, 60, at))
			require.NoError(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest))
			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, bookID))

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, otherBook))

			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, otherBook))
			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, bookID))
			requireStatisticsPosition(t, h, otherBook, 0.4, at.Add(time.Minute))

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, otherBook, kosyncDigest))
			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))
			requireStatisticsPosition(t, h, bookID, 0.4, at.Add(time.Minute))
		},
	}, {
		Name: "unlinking leaves the Book's other digests and their reports",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, otherKosyncDigest, 0.3, positionEpoch)
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.8, positionEpoch.Add(time.Hour))

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest))

			links := documentLinks(t, h, owner, bookID)
			require.Len(t, links, 1)
			assert.Equal(t, otherKosyncDigest, links[0].Digest)
			requireDevicePosition(t, h, bookID, 0.3, positionEpoch)
		},
	}, {
		Name: "the confirmed links list names the Book and the Device of each link",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			at := positionEpoch.Add(time.Hour)
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.6, at)
			links, err := h.Unlinks().ListConfirmedDocumentLinks(owner)
			require.NoError(t, err)
			require.Len(t, links, 1)
			assert.Equal(t, kosyncDigest, links[0].Digest)
			assert.Equal(t, bookID, links[0].BookID)
			assert.Equal(t, requireDetail(t, h, owner, bookID).Book.Title, links[0].BookTitle)
			assert.Equal(t, kosyncDeviceName, links[0].DeviceName)
			assert.True(t, links[0].LastPushAt.Equal(at))
		},
	}, {
		Name: "an automatic link is refused, listed nowhere as confirmed, and keeps its reports",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			pushDocument(t, h, owner, device, "p", 0.4, positionEpoch)
			require.ErrorIs(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest), domain.ErrNotFound)
			require.Len(t, documentLinks(t, h, owner, bookID), 1)
			requireDevicePosition(t, h, bookID, 0.4, positionEpoch)
			links, err := h.Unlinks().ListConfirmedDocumentLinks(owner)
			require.NoError(t, err)
			assert.Empty(t, links)
		},
	}, {
		Name: "another owner's link and a digest linked to another Book are not found",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			otherBook := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.6, positionEpoch)
			require.ErrorIs(t, h.Unlinks().UnlinkDocument(other, bookID, kosyncDigest), domain.ErrNotFound)
			require.ErrorIs(t, h.Unlinks().UnlinkDocument(owner, otherBook, kosyncDigest), domain.ErrNotFound)
			require.ErrorIs(t, h.Unlinks().UnlinkDocument(owner, bookID, otherKosyncDigest), domain.ErrNotFound)
			require.Len(t, documentLinks(t, h, owner, bookID), 1)
			requireDevicePosition(t, h, bookID, 0.6, positionEpoch)
			links, err := h.Unlinks().ListConfirmedDocumentLinks(other)
			require.NoError(t, err)
			assert.Empty(t, links)
		},
	}}
}
