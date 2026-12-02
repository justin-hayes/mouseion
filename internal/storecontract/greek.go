package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// greekIdentity is one imported classical identity: a canonical lemma, part of
// speech, scheme-qualified discriminator, and the citation headword the source
// froze. The headword is display-only evidence and never part of the identity.
func greekIdentity(lemma, upos, discriminator, headword string) domain.SnapshotIdentity {
	return domain.SnapshotIdentity{Language: GreekLanguage, CanonicalLemma: lemma, UPOS: upos, LexicalDiscriminator: discriminator, Headword: headword}
}

// greekVocabulary is a small imported analysis whose δέω homographs share a
// spelling and part of speech.
var greekVocabulary = []domain.SnapshotIdentity{
	greekIdentity("δέω", "VERB", "morpheus:1", "δέω"),
	greekIdentity("δέω", "VERB", "morpheus:2", "δέω"),
}

// seedGreekToRead seeds an analyzed To Read Greek Book for the learner under test.
func seedGreekToRead(t *testing.T, h Harness, vocabulary []domain.SnapshotIdentity) string {
	t.Helper()
	return h.Seeds().SeedBook(t, h.Seeds().Owner(), BookSeed{Language: GreekLanguage, Imported: true, Vocabulary: vocabulary})
}

// startGreekReading seeds a Greek Book with vocabulary, reports it Reading
// from a Device and records a qualifying Reading day, so the projection makes
// it the grc Current reading.
func startGreekReading(t *testing.T, h Harness, vocabulary []domain.SnapshotIdentity) (string, domain.CurrentReading) {
	t.Helper()
	owner := h.Seeds().Owner()
	bookID := seedGreekToRead(t, h, vocabulary)
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
	at := bookStatusObservedAt(t)
	recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
	recordReadingVisits(t, h, owner, device, kosyncDigest, at.Add(time.Hour))
	current, err := h.Store().GetCurrentReading(owner, GreekLanguage)
	require.NoError(t, err)
	return bookID, current
}

// greekScenarios are the Ancient Greek variants of the Current reading
// lifecycle. Readings are scoped to their study language: Greek never shares
// state with the modern-language scenarios or with Modern Greek.
func greekScenarios() []Scenario {
	return []Scenario{{
		Name: "a grc Device reading makes a Greek Book the grc reading only",
		Run: func(t *testing.T, h Harness) {
			bookID, reading := startGreekReading(t, h, greekVocabulary)
			assert.Equal(t, bookID, reading.BookID)

			// A Greek reading never appears in the modern-language study language.
			modern, err := h.Store().GetCurrentReading(h.Seeds().Owner(), Language)
			require.NoError(t, err)
			assert.Empty(t, modern.BookID, "a grc reading does not become the de reading")
		},
	}, {
		Name: "grc End does not move the hero",
		Run: func(t *testing.T, h Harness) {
			bookID, _ := startGreekReading(t, h, greekVocabulary)
			_, err := h.Store().StartCurrentReading(h.Seeds().Owner(), GreekLanguage, bookID)
			require.NoError(t, err, "the retired role still exists until its own ticket")
			require.NoError(t, h.Store().EndCurrentReading(h.Seeds().Owner(), GreekLanguage))
			current, err := h.Store().GetCurrentReading(h.Seeds().Owner(), GreekLanguage)
			require.NoError(t, err)
			assert.Equal(t, bookID, current.BookID, "the projection no longer reads the retired role")
		},
	}, {
		Name: "a grc Finished Book is Read and loses the hero",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, _ := startGreekReading(t, h, greekVocabulary)
			device := h.Kosync().SeedDevice(t, owner, bookStatusOtherDeviceName)
			finished := bookStatusObservedAt(t).Add(24 * time.Hour)
			confirmDocumentLink(t, h, owner, device, bookID, otherKosyncDigest, 0.6, positionEpoch)
			recordBookStatuses(t, h, owner, device, bookStatusBatchOf(otherKosyncDigest, completeBookStatus("2026-01-16", finished, false)), finished)

			assert.Equal(t, domain.MyBookBucketRead, requireDetail(t, h, owner, bookID).WorkflowBucket())
			current, err := h.Store().GetCurrentReading(owner, GreekLanguage)
			require.NoError(t, err)
			assert.Empty(t, current.BookID)
		},
	}, {
		Name: "grc and el readings are independent",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			greekBook, _ := startGreekReading(t, h, greekVocabulary)
			elBook := h.Seeds().SeedBook(t, owner, BookSeed{Language: "el", Vocabulary: []domain.SnapshotIdentity{{Language: "el", CanonicalLemma: "σπίτι", UPOS: "NOUN"}}})
			elDevice := h.Kosync().SeedDevice(t, owner, "Modern Greek Device")
			confirmDocumentLink(t, h, owner, elDevice, elBook, otherKosyncDigest, 0.5, positionEpoch)
			at := bookStatusObservedAt(t).Add(48 * time.Hour)
			recordBookStatuses(t, h, owner, elDevice, bookStatusBatchOf(otherKosyncDigest, bookStatusReport(domain.BookStatusReading, "2026-01-17", at, false)), at)
			recordReadingVisits(t, h, owner, elDevice, otherKosyncDigest, at.Add(time.Hour))

			greekReading, err := h.Store().GetCurrentReading(owner, GreekLanguage)
			require.NoError(t, err)
			assert.Equal(t, greekBook, greekReading.BookID)
			elReading, err := h.Store().GetCurrentReading(owner, "el")
			require.NoError(t, err)
			assert.Equal(t, elBook, elReading.BookID, "each language keeps its own Current reading")
		},
	}}
}
