//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The words below are real German words below and above the Study frequency
// floor (Zipf 3.0, ADR 0160). The corpus seeder writes the lemma as the surface,
// so the word's language frequency is its lemma's.
const (
	belowFloorWord = "kabeljau" // Zipf 2.72
	aboveFloorWord = "affe"     // Zipf 3.71
)

// seedStudyProgressWord puts one word in study with an unpreparable material
// record, as seedReviews does, so a test can state a taken-but-not-introduced
// word or a due review without preparing it.
func (s *studyHarness) seedStudyProgressWord(t *testing.T, lemma, state string, introducedAt, due time.Time) {
	t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  VALUES ($1, 'de', $2, 'NOUN', 'unpreparable', 'sentence-quality')
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due)
SELECT $1, 'de', $2, 'NOUN', id, $3, 'seeded', $4, $5 FROM m`,
		s.owner.ID, lemma, introducedAt, state, due)
	require.NoError(t, err)
}

// TestStudyNeverOffersAWordBelowTheFrequencyFloor holds the floor before every
// new-word tier: a word upcoming and looked up (tier 1), looked up twice
// (tier 4) and in today's frequency order (tier 5) stays out, while a common
// word is still offered (ADR 0160).
func TestStudyNeverOffersAWordBelowTheFrequencyFloor(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "alt", UPOS: "NOUN", Occurrences: 10},
		testutil.CorpusWord{Lemma: aboveFloorWord, UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: belowFloorWord, UPOS: "NOUN", Occurrences: 1},
	)
	library := s.seedBook("library",
		testutil.CorpusWord{Lemma: aboveFloorWord, UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: belowFloorWord, UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "zisterne", UPOS: "NOUN", Occurrences: 1},  // Zipf 2.75, tier 4 below the floor
		testutil.CorpusWord{Lemma: "bockshorn", UPOS: "NOUN", Occurrences: 1}, // Zipf 2.13, tier 5 below the floor
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 5},
	)
	s.seedCurrentReadingPosition(t, reading, 10) // after the ten read "alt" sentences
	s.seedWordLookups(t, reading, aboveFloorWord, 1)
	s.seedWordLookups(t, reading, belowFloorWord, 1)
	s.seedWordLookups(t, library, "zisterne", domain.LookupMinCount)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	s.clock.Set(berlinTime(t, 25, 9, 0))

	material := s.materialByLemma()
	assert.Contains(t, material, aboveFloorWord, "a common word above the floor is prepared")
	assert.Contains(t, material, "haus", "a common word above the floor is prepared")
	for _, lemma := range []string{belowFloorWord, "zisterne", "bockshorn"} {
		assert.NotContains(t, material, lemma, "a word below the floor is never prepared")
	}

	batch := s.nextBatch(t)
	assert.Equal(t, []string{aboveFloorWord, "alt", "haus"}, batch, "only the words above the floor are offered")
}

// TestStudyKeepsAWordInStudyBelowTheFrequencyFloor holds the floor away from a
// word already in study: its progress and reviews stay (ADR 0160 decision 5).
func TestStudyKeepsAWordInStudyBelowTheFrequencyFloor(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedStudyProgressWord(t, belowFloorWord, "review", s.clock.Now().Add(-48*time.Hour), s.clock.Now())

	card := s.currentCard()
	require.Equal(t, belowFloorWord, card.CanonicalLemma, "the word in study is still reviewed")
	assert.Equal(t, domain.StudyStateReview, card.Memory.State, "the floor never touches a word in study")

	progress := s.progress()
	require.Len(t, progress, 1)
	assert.Equal(t, belowFloorWord, progress[0].CanonicalLemma, "the word keeps its progress")
}

// TestStudyDropsATakenButNotIntroducedWordBelowTheFrequencyFloor drops a word
// taken in an earlier day's batch and never introduced at the next plan, while
// a common carried-over word still leads the batch (ADR 0160 decision 2).
func TestStudyDropsATakenButNotIntroducedWordBelowTheFrequencyFloor(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	introduced := s.clock.Now().Add(-24 * time.Hour)
	s.seedStudyProgressWord(t, belowFloorWord, "new", introduced, introduced)
	s.seedStudyProgressWord(t, "haus", "new", introduced, introduced)

	assert.Equal(t, []string{"haus"}, s.nextBatch(t),
		"the below-floor word is dropped and the common carried-over word still leads")
}
