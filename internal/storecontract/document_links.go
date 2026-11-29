package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// kosyncDeviceName names the Device the link scenarios push from.
const kosyncDeviceName = "Kobo"

// pushDocument pushes progress for kosyncDigest as the Device.
func pushDocument(t *testing.T, h Harness, owner, device string, progress string, percentage float64, at time.Time) {
	t.Helper()
	require.NoError(t, h.Kosync().RecordKosyncPush(owner, device, kosyncPush(progress, percentage), at))
}

// documentLinks is the Book's Document links as the learner sees them.
func documentLinks(t *testing.T, h Harness, owner, bookID string) []domain.BookDocumentLink {
	t.Helper()
	return requireDetail(t, h, owner, bookID).DocumentLinks
}

// documentLinkScenarios pin automatic linking: a push for an unlinked digest
// links it to the one Book that carries it, and every push for a linked digest
// is a Position report of that Book.
func documentLinkScenarios() []Scenario {
	return []Scenario{{
		Name: "a push links its digest to the one Book that carries it and shows the Device's position",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			assert.Empty(t, documentLinks(t, h, owner, bookID))

			at := positionEpoch.Add(time.Minute)
			pushDocument(t, h, owner, device, "/body/DocFragment[3]", 0.4, at)

			links := documentLinks(t, h, owner, bookID)
			require.Len(t, links, 1)
			assert.Equal(t, kosyncDigest, links[0].Digest)
			assert.Equal(t, domain.LinkAutomatic, links[0].How)
			assert.Equal(t, kosyncDeviceName, links[0].DeviceName)
			assert.True(t, links[0].LastPushAt.Equal(at))
			requireDevicePosition(t, h, bookID, 0.4, at)
			// Nothing else about the Book changed.
			detail := requireDetail(t, h, owner, bookID)
			assert.False(t, detail.IsCurrentReading)
			assert.Zero(t, detail.CompletionCount)
		},
	}, {
		Name: "a later push to a linked digest adds a report and the latest one is the position",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			pushDocument(t, h, owner, device, "first", 0.4, positionEpoch)
			later := positionEpoch.Add(time.Hour)
			pushDocument(t, h, owner, device, "second", 0.1, later)
			requireDevicePosition(t, h, bookID, 0.1, later)
			assert.Len(t, documentLinks(t, h, owner, bookID), 1)
		},
	}, {
		Name: "two Books carrying the digest are ambiguous and nothing is linked",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, second := seedBook(t, h, BookSeed{}), seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, first, kosyncDigest)
			h.Seeds().SeedBookDocumentDigest(t, owner, second, kosyncDigest)
			pushDocument(t, h, owner, device, "p", 0.5, positionEpoch)
			for _, bookID := range []string{first, second} {
				assert.Empty(t, documentLinks(t, h, owner, bookID))
				assert.Nil(t, requireDetail(t, h, owner, bookID).ReadingPosition)
			}
			// The push is still stored for a Device to read back.
			got, err := h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.NoError(t, err)
			assert.Equal(t, "p", got.Progress)
		},
	}, {
		Name: "a digest no Book carries stays unlinked and a Book acquired later links on the next push",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, "ffffffffffffffffffffffffffffffff")
			pushDocument(t, h, owner, device, "early", 0.2, positionEpoch)
			assert.Empty(t, documentLinks(t, h, owner, bookID))
			assert.Nil(t, requireDetail(t, h, owner, bookID).ReadingPosition)

			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			at := positionEpoch.Add(time.Hour)
			pushDocument(t, h, owner, device, "late", 0.3, at)
			require.Len(t, documentLinks(t, h, owner, bookID), 1)
			requireDevicePosition(t, h, bookID, 0.3, at)
		},
	}, {
		Name: "another owner's Book never matches a digest",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			theirs := h.Seeds().SeedBook(t, other, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, other, theirs, kosyncDigest)
			pushDocument(t, h, owner, device, "p", 0.5, positionEpoch)
			assert.Empty(t, documentLinks(t, h, other, theirs))
			assert.Nil(t, requireDetail(t, h, other, theirs).ReadingPosition)
		},
	}, {
		Name: "a linked digest stays with its Book when another Book carries it later",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, second := seedBook(t, h, BookSeed{}), seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, first, kosyncDigest)
			pushDocument(t, h, owner, device, "one", 0.2, positionEpoch)
			h.Seeds().SeedBookDocumentDigest(t, owner, second, kosyncDigest)
			at := positionEpoch.Add(time.Hour)
			pushDocument(t, h, owner, device, "two", 0.6, at)
			requireDevicePosition(t, h, first, 0.6, at)
			assert.Empty(t, documentLinks(t, h, owner, second))
			assert.Nil(t, requireDetail(t, h, owner, second).ReadingPosition)
		},
	}, {
		Name: "the latest report wins between a manual entry and a device push, insertion order breaking a tie",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			pushDocument(t, h, owner, device, "p1", 0.3, positionEpoch)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), positionEpoch.Add(time.Hour)))
			requirePosition(t, h, bookID, 0.5)
			// A push stamped before the manual entry does not overtake it.
			pushDocument(t, h, owner, device, "p2", 0.7, positionEpoch.Add(time.Minute))
			requirePosition(t, h, bookID, 0.5)
			// A push at the same instant was inserted later and wins.
			pushDocument(t, h, owner, device, "p3", 0.8, positionEpoch.Add(time.Hour))
			requireDevicePosition(t, h, bookID, 0.8, positionEpoch.Add(time.Hour))
			// The manual entry made after it wins again.
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.9), positionEpoch.Add(2*time.Hour)))
			requirePosition(t, h, bookID, 0.9)
		},
	}, {
		Name: "undoing refuses a device report and keeps it",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.2), positionEpoch))
			pushDocument(t, h, owner, device, "p", 0.6, positionEpoch.Add(time.Hour))
			require.ErrorIs(t, h.Positions().WithdrawManualPosition(owner, bookID), domain.ErrLatestPositionNotManual)
			requireDevicePosition(t, h, bookID, 0.6, positionEpoch.Add(time.Hour))
		},
	}, {
		Name: "a device report never sets the remembered page count",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, pageEntry(t, 10, 200), positionEpoch))
			pushDocument(t, h, owner, device, "p", 0.6, positionEpoch.Add(time.Hour))
			assert.Equal(t, 200, requireDetail(t, h, owner, bookID).RememberedPageCount)
		},
	}, {
		Name: "removing a Book and adding it back keeps its links and reports, and a push meanwhile still reaches it",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{SourceIdentifier: "removable-source"})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			pushDocument(t, h, owner, device, "first", 0.2, positionEpoch)
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))
			later := positionEpoch.Add(time.Hour)
			pushDocument(t, h, owner, device, "second", 0.5, later)
			restored, err := h.BookState().ResolveOrCreateBookForAcquisition(owner, "removable-source", Language, "Contract Book")
			require.NoError(t, err)
			require.Equal(t, bookID, restored)
			require.Len(t, documentLinks(t, h, owner, bookID), 1)
			requireDevicePosition(t, h, bookID, 0.5, later)
		},
	}, {
		Name: "a Book out of Reading is linked by a push",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{SourceIdentifier: "removed-first"})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))
			pushDocument(t, h, owner, device, "p", 0.3, positionEpoch)
			_, err := h.BookState().ResolveOrCreateBookForAcquisition(owner, "removed-first", Language, "Contract Book")
			require.NoError(t, err)
			require.Len(t, documentLinks(t, h, owner, bookID), 1)
			requireDevicePosition(t, h, bookID, 0.3, positionEpoch)
		},
	}, {
		Name: "a dismissed document is not linked by a push",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			pushDocument(t, h, owner, device, "early", 0.2, positionEpoch)
			h.Seeds().SeedDismissedDocument(t, owner, kosyncDigest)
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			pushDocument(t, h, owner, device, "late", 0.4, positionEpoch.Add(time.Hour))
			assert.Empty(t, documentLinks(t, h, owner, bookID))
			assert.Nil(t, requireDetail(t, h, owner, bookID).ReadingPosition)
		},
	}}
}
