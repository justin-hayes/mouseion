package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// statisticsTitled is a statistics document of the shared digest under a title.
func statisticsTitled(title string) domain.PageVisitDocument {
	return domain.PageVisitDocument{Digest: kosyncDigest, Title: title, Authors: "Someone", Language: "de", Pages: 300}
}

// titleAmbiguityScenarios pin the second kind of ambiguity (spec #2908): a
// digest that statistics report under several titles, which KOReader does when
// a stale sidecar cache gives several books one digest. Titles that differ only
// once normalised are ambiguous; case and edition suffixes do not count.
func titleAmbiguityScenarios() []Scenario {
	return []Scenario{{
		Name: "a digest statistics report under several titles is ambiguous and leaves the Unlinked list",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			recordStatisticsBatch(t, h, owner, device, positionEpoch, statisticsTitled("Faust"), statisticsTitled("Romeo und Julia"), statisticsTitled("Faust (German Edition)"))
			pushDigest(t, h, owner, device, otherKosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)

			ambiguous, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			require.Len(t, ambiguous, 1)
			assert.Equal(t, kosyncDigest, ambiguous[0].Digest)
			assert.True(t, ambiguous[0].TitleAmbiguous)
			assert.Empty(t, ambiguous[0].Candidates)
			assert.Equal(t, []string{"Faust", "Faust (German Edition)", "Romeo und Julia"}, ambiguous[0].Titles)
			assert.Equal(t, []string{otherKosyncDigest}, unlinkedDigests(t, h, owner))
			theirs, err := h.Unlinked().ListAmbiguousDocuments(other)
			require.NoError(t, err)
			assert.Empty(t, theirs, "another owner sees nothing")
		},
	}, {
		Name: "titles that differ only in case, accents or edition are not ambiguous",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			recordStatisticsBatch(t, h, owner, device, positionEpoch,
				statisticsTitled("Faust"), statisticsTitled("FAUST"), statisticsTitled("Faust (German Edition)"), statisticsTitled(""))

			ambiguous, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			assert.Empty(t, ambiguous)
			assert.Equal(t, []string{kosyncDigest}, unlinkedDigests(t, h, owner))
		},
	}, {
		Name: "a title-ambiguous digest is never linked automatically, though one Book carries it",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)

			recordStatisticsBatch(t, h, owner, device, positionEpoch, statisticsTitled("Faust"), statisticsTitled("Romeo und Julia"))
			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch.Add(time.Minute))

			assert.Empty(t, documentLinks(t, h, owner, bookID))
			ambiguous, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			require.Len(t, ambiguous, 1)
			assert.True(t, ambiguous[0].TitleAmbiguous)
		},
	}, {
		Name: "a digest that is already linked stays linked when statistics report another title",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			recordStatisticsBatch(t, h, owner, device, positionEpoch, statisticsTitled("Faust"))
			require.Len(t, documentLinks(t, h, owner, bookID), 1)

			recordStatisticsBatch(t, h, owner, device, positionEpoch.Add(time.Hour), statisticsTitled("Romeo und Julia"))
			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch.Add(2*time.Hour))

			links := documentLinks(t, h, owner, bookID)
			require.Len(t, links, 1)
			assert.Equal(t, domain.LinkAutomatic, links[0].How)
			ambiguous, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			assert.Empty(t, ambiguous)
			assert.Empty(t, unlinkedDigests(t, h, owner))
		},
	}, {
		Name: "resolving a title-ambiguous digest links any Book in the learner's Reading as confirmed",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID, unrelated := seedBook(t, h, BookSeed{}), seedBook(t, h, BookSeed{})
			theirs := h.Seeds().SeedBook(t, other, BookSeed{})
			recordStatisticsBatch(t, h, owner, device, positionEpoch, statisticsTitled("Faust"), statisticsTitled("Romeo und Julia"))
			pushDigest(t, h, owner, device, kosyncDigest, 0.4, domain.KosyncMetadata{}, positionEpoch.Add(time.Minute))

			require.ErrorIs(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID), domain.ErrNotFound, "resolved, not linked")
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, theirs), domain.ErrNotFound)
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(other, kosyncDigest, theirs), domain.ErrNotFound)
			assert.Empty(t, documentLinks(t, h, owner, bookID))

			require.NoError(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, bookID))

			links := documentLinks(t, h, owner, bookID)
			require.Len(t, links, 1)
			assert.Equal(t, domain.LinkConfirmed, links[0].How)
			requireDevicePosition(t, h, bookID, 0.4, positionEpoch.Add(time.Minute))
			assert.Empty(t, documentLinks(t, h, owner, unrelated))
			ambiguous, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			assert.Empty(t, ambiguous)
			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, unrelated), domain.ErrDocumentAlreadyLinked)
		},
	}, {
		Name: "resolving refuses a digest that is neither carried by several Books nor reported under several titles",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			recordStatisticsBatch(t, h, owner, device, positionEpoch, statisticsTitled("Faust"), statisticsTitled("FAUST"))

			require.ErrorIs(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, bookID), domain.ErrNotFound)
		},
	}}
}
