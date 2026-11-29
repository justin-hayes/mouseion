package storecontract

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedAmbiguousDigest seeds two Books that both carry the digest and returns
// their ids.
func seedAmbiguousDigest(t *testing.T, h Harness, owner, digest string) (first, second string) {
	t.Helper()
	first, second = h.Seeds().SeedBook(t, owner, BookSeed{}), h.Seeds().SeedBook(t, owner, BookSeed{})
	h.Seeds().SeedBookDocumentDigest(t, owner, first, digest)
	h.Seeds().SeedBookDocumentDigest(t, owner, second, digest)
	return first, second
}

// ambiguousDocumentScenarios pin the Ambiguous documents list and resolving
// one to the Book the learner chooses (ADR 0088 Decision 2: both adapters
// answer alike).
func ambiguousDocumentScenarios() []Scenario {
	return []Scenario{{
		Name: "an ambiguous digest lists its candidate Books and leaves the Unlinked list",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, second := seedAmbiguousDigest(t, h, owner, kosyncDigest)
			pushDigest(t, h, owner, device, kosyncDigest, 0.3, domain.KosyncMetadata{Title: "Der Titel"}, positionEpoch)
			pushDigest(t, h, owner, device, otherKosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)

			documents, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 1)
			assert.Equal(t, kosyncDigest, documents[0].Digest)
			assert.Equal(t, "Der Titel", documents[0].Title)
			assert.Equal(t, kosyncDeviceName, documents[0].DeviceName)
			assert.Equal(t, 2, documents[0].CarryingBooks)
			require.Len(t, documents[0].Candidates, 2)
			assert.ElementsMatch(t, []string{first, second}, []string{documents[0].Candidates[0].BookID, documents[0].Candidates[1].BookID})
			assert.NotEmpty(t, documents[0].Candidates[0].Title)
			assert.Equal(t, []string{otherKosyncDigest}, unlinkedDigests(t, h, owner))
		},
	}, {
		Name: "the ambiguous list leaves out dismissed, linked, single-Book and other owners' digests",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			const (
				dismissed = "11111111111111111111111111111111"
				single    = "22222222222222222222222222222222"
				linked    = "33333333333333333333333333333333"
			)
			seedAmbiguousDigest(t, h, owner, dismissed)
			_, resolved := seedAmbiguousDigest(t, h, owner, linked)
			h.Seeds().SeedBookDocumentDigest(t, owner, seedBook(t, h, BookSeed{}), single)
			for _, digest := range []string{dismissed, single, linked} {
				pushDigest(t, h, owner, device, digest, 0.1, domain.KosyncMetadata{}, positionEpoch)
			}
			h.Seeds().SeedDismissedDocument(t, owner, dismissed)
			require.NoError(t, h.Unlinked().ResolveAmbiguousDocument(owner, linked, resolved))
			// Another owner's own ambiguous digest is theirs alone.
			seedAmbiguousDigest(t, h, other, kosyncDigest)
			pushDigest(t, h, other, otherDevice, kosyncDigest, 0.1, domain.KosyncMetadata{}, positionEpoch)

			documents, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			assert.Empty(t, documents)
			documents, err = h.Unlinked().ListAmbiguousDocuments(other)
			require.NoError(t, err)
			require.Len(t, documents, 1)
			assert.Equal(t, kosyncDigest, documents[0].Digest)
		},
	}, {
		Name: "resolving links the chosen Book, records the stored push and leaves the list",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, second := seedAmbiguousDigest(t, h, owner, kosyncDigest)
			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch)

			require.NoError(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, second))

			links := documentLinks(t, h, owner, second)
			require.Len(t, links, 1)
			assert.Equal(t, domain.LinkConfirmed, links[0].How)
			requireDevicePosition(t, h, second, 0.4, positionEpoch)
			assert.Empty(t, documentLinks(t, h, owner, first))
			documents, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			assert.Empty(t, documents)
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, first), domain.ErrDocumentAlreadyLinked)
		},
	}, {
		Name: "resolving refuses a Book that does not carry the digest, an unpushed, a dismissed and a single-Book digest",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, _ := seedAmbiguousDigest(t, h, owner, kosyncDigest)
			stranger := seedBook(t, h, BookSeed{})
			theirs := h.Seeds().SeedBook(t, other, BookSeed{})
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, first), domain.ErrNotFound, "nothing pushed")

			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch)
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, stranger), domain.ErrNotFound)
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, theirs), domain.ErrNotFound)
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(other, kosyncDigest, theirs), domain.ErrNotFound)
			assert.Empty(t, documentLinks(t, h, owner, stranger))

			// A Book that comes to carry a pushed digest later leaves it Unlinked.
			pushDigest(t, h, owner, device, otherKosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch)
			h.Seeds().SeedBookDocumentDigest(t, owner, stranger, otherKosyncDigest)
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(owner, otherKosyncDigest, stranger), domain.ErrNotFound, "one Book carries it")

			h.Seeds().SeedDismissedDocument(t, owner, kosyncDigest)
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, first), domain.ErrNotFound)
		},
	}, {
		Name: "dismissing an ambiguous digest removes it from the ambiguous list",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			seedAmbiguousDigest(t, h, owner, kosyncDigest)
			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch)
			require.NoError(t, h.Unlinked().DismissUnlinkedDocument(owner, kosyncDigest, positionEpoch))
			documents, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			assert.Empty(t, documents)
		},
	}}
}
