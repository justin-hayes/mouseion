package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordStatisticsBatch sends a Page visit batch naming the documents, with no
// visits, as the plugin does for a document it has statistics for.
func recordStatisticsBatch(t *testing.T, h Harness, owner, device string, at time.Time, documents ...domain.PageVisitDocument) {
	t.Helper()
	_, err := h.PageVisits().RecordPageVisits(owner, device, domain.PageVisitBatch{Documents: documents}, at)
	require.NoError(t, err)
}

// statisticsDocumentScenarios pin a document seen only through statistics: it
// is Unlinked with no position under its statistics title and authors, which
// kosync and the plugin's Lookups outrank, and the statistics document seen
// most recently wins among several.
func statisticsDocumentScenarios() []Scenario {
	faust := domain.PageVisitDocument{Digest: kosyncDigest, Title: "Faust", Authors: "Goethe", Language: "de", Pages: 300}
	return []Scenario{{
		Name: "a document seen only through statistics is Unlinked with its statistics title and no position",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)

			recordStatisticsBatch(t, h, owner, device, positionEpoch, faust)

			documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 1)
			assert.Equal(t, kosyncDigest, documents[0].Digest)
			assert.Equal(t, "Faust", documents[0].Title)
			assert.Equal(t, "Goethe", documents[0].Authors)
			assert.Equal(t, kosyncDeviceName, documents[0].DeviceName)
			assert.False(t, documents[0].HasPosition)
			_, err = h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.ErrorIs(t, err, domain.ErrNotFound)
			assert.Empty(t, unlinkedDigests(t, h, other), "another owner sees nothing")
		},
	}, {
		Name: "the statistics title fills only what kosync and the Lookups sent none of",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{Title: "Kosync Titel"}, positionEpoch)
			registerDocuments(t, h, owner, device, positionEpoch, domain.LookupDocument{Digest: otherKosyncDigest, Title: "Lookup Titel"})

			recordStatisticsBatch(t, h, owner, device, positionEpoch.Add(time.Hour), faust,
				domain.PageVisitDocument{Digest: otherKosyncDigest, Title: "Statistik Titel", Authors: "S. Writer"})

			documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 2)
			byDigest := map[string]domain.UnlinkedDocument{}
			for _, document := range documents {
				byDigest[document.Digest] = document
			}
			assert.Equal(t, "Kosync Titel", byDigest[kosyncDigest].Title, "kosync outranks statistics")
			assert.Equal(t, "Goethe", byDigest[kosyncDigest].Authors, "statistics fill the authors kosync sent none of")
			assert.Equal(t, "Lookup Titel", byDigest[otherKosyncDigest].Title, "the Lookups outrank statistics")
			assert.Equal(t, "S. Writer", byDigest[otherKosyncDigest].Authors)
		},
	}, {
		Name: "the statistics document seen most recently supplies the title",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			recordStatisticsBatch(t, h, owner, device, positionEpoch, faust)
			renamed := faust
			renamed.Title, renamed.Authors = "Faust. Der Tragödie erster Teil", "J. W. Goethe"
			recordStatisticsBatch(t, h, owner, device, positionEpoch.Add(time.Hour), renamed)

			documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 1)
			assert.Equal(t, "Faust. Der Tragödie erster Teil", documents[0].Title)
			assert.Equal(t, "J. W. Goethe", documents[0].Authors)

			recordStatisticsBatch(t, h, owner, device, positionEpoch.Add(2*time.Hour), faust)
			documents, err = h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			assert.Equal(t, "Faust", documents[0].Title, "seeing the first one again makes it the latest")
		},
	}, {
		Name: "linking a statistics-only document brings its Reading time onto the Book",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			recordVisits(t, h, owner, device, visitAt(1, 90, positionEpoch))
			assert.Zero(t, readingTime(t, h, owner, bookID).Visits)

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))

			assert.Equal(t, domain.BookReadingTime{Total: 90 * time.Second, Visits: 1}, readingTime(t, h, owner, bookID))
			assert.Empty(t, unlinkedDigests(t, h, owner))
		},
	}, {
		Name: "a Book that carries a statistics-only digest links to it automatically and gets its Reading time",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)

			recordVisits(t, h, owner, device, visitAt(1, 90, positionEpoch))

			links := documentLinks(t, h, owner, bookID)
			require.Len(t, links, 1)
			assert.Equal(t, domain.LinkAutomatic, links[0].How)
			assert.Equal(t, 90*time.Second, readingTime(t, h, owner, bookID).Total)
		},
	}, {
		Name: "a statistics-only document that several Books carry is listed as ambiguous under its statistics title",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, second := seedBook(t, h, BookSeed{}), seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, first, kosyncDigest)
			h.Seeds().SeedBookDocumentDigest(t, owner, second, kosyncDigest)

			recordStatisticsBatch(t, h, owner, device, positionEpoch, faust)

			ambiguous, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			require.Len(t, ambiguous, 1)
			assert.Equal(t, "Faust", ambiguous[0].Title)
			assert.Equal(t, "Goethe", ambiguous[0].Authors)
		},
	}}
}
