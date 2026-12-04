//go:build integration

package webapp

import (
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A tier-2 word with no met sentence is introduced from the read part of the
// Current reading, even though the Library's sentence is far more frequent and
// comes first in the Concordance (spec #3261, #3271).
func TestTierTwoWordIsIntroducedFromTheCurrentReadingsReadPart(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 5})
	s.seedBook("library", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 10})
	// Sentence 0 is read; sentences 1 to 4 are upcoming, so haus is tier 2.
	s.seedCurrentReadingPosition(t, reading, 1)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)

	material := s.materialByLemma()["haus"]
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.Equal(t, reading.ID, material.BookID, "the Current reading's read part introduces the tier-2 word")
	assert.Equal(t, int64(0), material.SentenceOrdinal, "the sentence comes from the read part")
}

// A tier-3 word is introduced from the read part of the Book with the largest
// single-Book count, not from a more frequent Book (spec #3261, #3271).
func TestTierThreeWordIsIntroducedFromItsTierBooksReadPart(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	current := s.seedBook("reading", testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 3})
	tier := s.seedBook("other", testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 5})
	lesser := s.seedBook("second", testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 3})
	s.seedBook("library",
		testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 10},
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 1}) // gives the unread current word a read sentence
	s.markStarted(t, tier)
	s.markStarted(t, lesser)
	// Sentence 0 is read in both; the other Book's four upcoming occurrences
	// beat the second Book's two, so it is the tier Book.
	s.anchorReadingPosition(t, tier, 1)
	s.anchorReadingPosition(t, lesser, 1)
	s.seedCurrentReadingPosition(t, current, 0)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)

	material := s.materialByLemma()["zukunft"]
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.Equal(t, tier.ID, material.BookID, "the Book with the largest count introduces the tier-3 word")
	assert.Equal(t, int64(0), material.SentenceOrdinal, "the sentence comes from the tier Book's read part")
}

// A tier-4 word has no Book preference, so today's Corpus ranking decides
// (spec #3261, #3271).
func TestLookupTierWordHasNoBookPreference(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "affe", UPOS: "NOUN", Occurrences: 1},   // sentence 0, read
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 1}) // sentence 1, upcoming once
	library := s.seedBook("library",
		testutil.CorpusWord{Lemma: "affe", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 1}) // gives the unread current word a read sentence
	// affe is read and has no upcoming occurrence, so only its Lookups place it.
	s.seedCurrentReadingPosition(t, reading, 1)
	s.seedWordLookups(t, library, "affe", domain.LookupMinCount)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)

	material := s.materialByLemma()["affe"]
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.Equal(t, library.ID, material.BookID, "a tier-4 word is not introduced from the Current reading")
}

// A tier-5 word has no Book preference either, so today's Corpus ranking
// decides (spec #3261, #3271).
func TestFrequencyTierWordHasNoBookPreference(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "affe", UPOS: "NOUN", Occurrences: 1},   // sentence 0, read
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 1}) // sentence 1, upcoming once
	library := s.seedBook("library",
		testutil.CorpusWord{Lemma: "affe", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 1}) // gives the unread current word a read sentence
	s.seedCurrentReadingPosition(t, reading, 1)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)

	material := s.materialByLemma()["affe"]
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.Equal(t, library.ID, material.BookID, "a tier-5 word is not introduced from the Current reading")
}

// A tier Book's unread sentence is never used: the search reads on to a read
// sentence in another Book (spec #3261, #3268, #3271).
func TestTierBookUnreadSentenceIsNotUsed(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	library := s.seedBook("library", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	// The Current reading is at its start, so all of its passing sentences are
	// unread; haus is still tier 2 from the three upcoming occurrences.
	s.seedCurrentReadingPosition(t, reading, 0)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)

	material := s.materialByLemma()["haus"]
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.Equal(t, library.ID, material.BookID, "the unread tier Book is never quoted")
}

// An item on an active Boost keeps its Boost Book's read part ahead of the tier
// Book (ADR 0141, spec #3271).
func TestBoostBookWinsOverTheTierBook(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	current := s.seedBook("reading", testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 5})
	boosted := s.seedBook("boost", testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 3})
	s.markStarted(t, boosted)
	s.anchorReadingPosition(t, boosted, 1) // sentence 0 read, two upcoming
	s.seedCurrentReadingPosition(t, current, 1)
	_, err := s.store.StartStudyBoost(s.ctx, s.owner.ID, boosted.ID, "", s.clock.Now())
	require.NoError(t, err)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)

	material := s.materialByLemma()["anfang"]
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.Equal(t, boosted.ID, material.BookID, "the Boost Book wins over the Current reading's tier Book")
	assert.Equal(t, int64(0), material.SentenceOrdinal, "the sentence comes from the Boost Book's read part")
}

// A sentence the learner has met still wins over the tier Book (spec #3261,
// #3270, #3271).
func TestMetSentenceStillWinsOverTheTierBook(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"}
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 5})
	met := testutil.GatePassingSentence("de", word)
	weakenSentence(&met) // still accepted, but it ranks below an unmet sentence
	metBook := s.seedBookSentence("met", word, met)
	s.seedCurrentReadingPosition(t, reading, 1)

	device := s.encounterDevice()
	s.placeBookReadSpan(device, "studytiermetsentence", metBook, s.clock.Now().Add(-time.Hour))

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)

	material := s.materialByLemma()["haus"]
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.Equal(t, strings.TrimSpace(met.Text), material.Sentence, "the met sentence is chosen")
	assert.Equal(t, metBook.ID, material.BookID, "the met sentence wins over the Current reading's tier Book")
}
