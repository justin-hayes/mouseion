package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// UnlinkedDocumentStore is the Unlinked documents surface under test: the
// pushed Documents no Document link joins to a Book, and linking one to a Book
// the learner chooses.
type UnlinkedDocumentStore interface {
	// ListUnlinkedDocuments lists the owner's undismissed pushed Documents with
	// no link that at most one of the owner's Books carries, newest push first.
	ListUnlinkedDocuments(owner string) ([]domain.UnlinkedDocument, error)
	// LinkUnlinkedDocument links the owner's pushed Document to a Book in their
	// Reading as a confirmed link. domain.ErrNotFound refuses a digest nothing
	// was pushed for, a dismissed one, and a Book outside the owner's Reading;
	// domain.ErrDocumentAlreadyLinked refuses a linked digest.
	LinkUnlinkedDocument(owner, digest, bookID string) error
	// DismissUnlinkedDocument hides the owner's Unlinked document for good.
	// domain.ErrNotFound refuses a digest nothing was pushed for, another
	// owner's, a linked one and one already dismissed.
	DismissUnlinkedDocument(owner, digest string, at time.Time) error
	// ListAmbiguousDocuments lists the owner's undismissed pushed Documents
	// with no link that several of the owner's Books carry, each with those
	// Books, newest push first.
	ListAmbiguousDocuments(owner string) ([]domain.AmbiguousDocument, error)
	// ResolveAmbiguousDocument links the ambiguous digest to the Book the
	// learner chose. domain.ErrNotFound refuses a digest nothing was pushed for,
	// a dismissed one, one fewer than two Books carry and a Book that does not
	// carry it; domain.ErrDocumentAlreadyLinked refuses a linked digest.
	ResolveAmbiguousDocument(owner, digest, bookID string) error
}

const otherKosyncDigest = "ffffffffffffffffffffffffffffffff"

// pushDigest pushes progress for the digest as the Device, with metadata.
func pushDigest(t *testing.T, h Harness, owner, device, digest string, percentage float64, metadata domain.KosyncMetadata, at time.Time) {
	t.Helper()
	push := kosyncPush("p", percentage)
	push.Document, push.Metadata = digest, metadata
	require.NoError(t, h.Kosync().RecordKosyncPush(owner, device, push, at))
}

// unlinkedDigests is the digests of the owner's Unlinked documents, in order.
func unlinkedDigests(t *testing.T, h Harness, owner string) []string {
	t.Helper()
	documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
	require.NoError(t, err)
	digests := make([]string, len(documents))
	for i, document := range documents {
		digests[i] = document.Digest
	}
	return digests
}

// unlinkedDocumentScenarios pin the Unlinked documents list and linking one to
// a Book the learner chooses.
func unlinkedDocumentScenarios() []Scenario {
	return []Scenario{{
		Name: "an Unlinked document lists its metadata, last push and Device, newest push first",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDigest(t, h, owner, device, kosyncDigest, 0.25, domain.KosyncMetadata{Title: "Der Titel", Authors: "A. Writer", Filename: "titel.epub"}, positionEpoch)
			pushDigest(t, h, owner, device, otherKosyncDigest, 0.75, domain.KosyncMetadata{}, positionEpoch.Add(time.Hour))
			documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 2)
			assert.Equal(t, otherKosyncDigest, documents[0].Digest)
			assert.Empty(t, documents[0].Title)
			assert.InDelta(t, 0.75, documents[0].Percentage, 1e-9)
			assert.True(t, documents[0].LastPushedAt.Equal(positionEpoch.Add(time.Hour)))
			assert.Equal(t, kosyncDeviceName, documents[0].DeviceName)
			assert.Equal(t, "PocketBook", documents[0].Device)
			assert.Equal(t, kosyncDigest, documents[1].Digest)
			assert.Equal(t, "Der Titel", documents[1].Title)
			assert.Equal(t, "A. Writer", documents[1].Authors)
			assert.Equal(t, "titel.epub", documents[1].Filename)
			assert.Zero(t, documents[1].CarryingBooks)
		},
	}, {
		Name: "a later push without metadata keeps the stored metadata and moves the last push",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDigest(t, h, owner, device, kosyncDigest, 0.25, domain.KosyncMetadata{Title: "Der Titel"}, positionEpoch)
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch.Add(time.Hour))
			documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 1)
			assert.Equal(t, "Der Titel", documents[0].Title)
			assert.InDelta(t, 0.5, documents[0].Percentage, 1e-9)
		},
	}, {
		Name: "linked, dismissed, ambiguous and other owners' documents are not listed",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			linked, first, second := seedBook(t, h, BookSeed{}), seedBook(t, h, BookSeed{}), seedBook(t, h, BookSeed{})
			const (
				dismissed = "11111111111111111111111111111111"
				ambiguous = "22222222222222222222222222222222"
				theirs    = "33333333333333333333333333333333"
				carried   = "44444444444444444444444444444444"
			)
			h.Seeds().SeedBookDocumentDigest(t, owner, linked, kosyncDigest)
			h.Seeds().SeedBookDocumentDigest(t, owner, first, ambiguous)
			h.Seeds().SeedBookDocumentDigest(t, owner, second, ambiguous)
			for _, digest := range []string{kosyncDigest, dismissed, ambiguous, otherKosyncDigest} {
				pushDigest(t, h, owner, device, digest, 0.1, domain.KosyncMetadata{}, positionEpoch)
			}
			pushDigest(t, h, other, otherDevice, theirs, 0.1, domain.KosyncMetadata{}, positionEpoch)
			h.Seeds().SeedDismissedDocument(t, owner, dismissed)

			assert.Equal(t, []string{otherKosyncDigest}, unlinkedDigests(t, h, owner))
			assert.Equal(t, []string{theirs}, unlinkedDigests(t, h, other))
			// A Book that comes to carry a pushed digest later leaves it Unlinked
			// until the next push, and it is listed, not ambiguous.
			pushDigest(t, h, owner, device, carried, 0.1, domain.KosyncMetadata{}, positionEpoch.Add(-time.Hour))
			h.Seeds().SeedBookDocumentDigest(t, owner, first, carried)
			documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 2)
			assert.Equal(t, carried, documents[1].Digest)
			assert.Equal(t, 1, documents[1].CarryingBooks)
		},
	}, {
		Name: "linking confirms the link, records the stored push as the Book's report and leaves the list",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			at := positionEpoch.Add(time.Minute)
			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, at)
			require.Nil(t, requireDetail(t, h, owner, bookID).ReadingPosition)

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))

			links := documentLinks(t, h, owner, bookID)
			require.Len(t, links, 1)
			assert.Equal(t, kosyncDigest, links[0].Digest)
			assert.Equal(t, domain.LinkConfirmed, links[0].How)
			requireDevicePosition(t, h, bookID, 0.4, at)
			assert.Empty(t, unlinkedDigests(t, h, owner))
			// A later push to the linked digest reaches the Book.
			later := at.Add(time.Hour)
			pushDigest(t, h, owner, device, kosyncDigest, 0.6, domain.KosyncMetadata{}, later)
			requireDevicePosition(t, h, bookID, 0.6, later)
		},
	}, {
		Name: "a digest links to one Book only: a second link is refused and keeps the first",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, second := seedBook(t, h, BookSeed{}), seedBook(t, h, BookSeed{})
			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch)
			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, first))
			require.ErrorIs(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, second), domain.ErrDocumentAlreadyLinked)
			require.ErrorIs(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, first), domain.ErrDocumentAlreadyLinked)
			assert.Len(t, documentLinks(t, h, owner, first), 1)
			assert.Empty(t, documentLinks(t, h, owner, second))
			assert.Nil(t, requireDetail(t, h, owner, second).ReadingPosition)
		},
	}, {
		Name: "linking refuses a Document nobody pushed, a dismissed one, another owner's Book and a Book out of Reading",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			theirs := h.Seeds().SeedBook(t, other, BookSeed{})
			removed := seedBook(t, h, BookSeed{SourceIdentifier: "unlinked-removed"})
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, removed))
			require.ErrorIs(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID), domain.ErrNotFound)

			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch)
			require.ErrorIs(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, theirs), domain.ErrNotFound)
			require.ErrorIs(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, removed), domain.ErrNotFound)
			require.ErrorIs(t, h.Unlinked().LinkUnlinkedDocument(other, kosyncDigest, theirs), domain.ErrNotFound)
			assert.Equal(t, []string{kosyncDigest}, unlinkedDigests(t, h, owner))

			h.Seeds().SeedDismissedDocument(t, owner, kosyncDigest)
			require.ErrorIs(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID), domain.ErrNotFound)
			assert.Empty(t, documentLinks(t, h, owner, bookID))
		},
	}, {
		Name: "linking a Previously read Book leaves it Previously read",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			_, err := h.BookState().ImportPreviouslyRead(owner, bookID)
			require.NoError(t, err)
			before := requireDetail(t, h, owner, bookID)
			pushDigest(t, h, owner, device, kosyncDigest, 0.9, domain.KosyncMetadata{}, positionEpoch)
			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))
			after := requireDetail(t, h, owner, bookID)
			assert.Equal(t, before.CompletionCount, after.CompletionCount)
			assert.Equal(t, before.WorkflowBucket(), after.WorkflowBucket())
			assert.Equal(t, before.IsCurrentReading, after.IsCurrentReading)
			require.NotNil(t, after.ReadingPosition)
		},
	}}
}
