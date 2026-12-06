//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The words these tests use, with the numbers the test table states. The corpus
// seeder writes the lemma as the surface, so a word's language frequency is its
// lemma's (spec #3375 Testing Decisions: fixtures state their own numbers).
const (
	belowFloorWord = "kabeljau"
	aboveFloorWord = "affe"
)

// floorTable is the small frequency table this file writes, so no test here
// reads the real wordfreq data.
var floorTable = domain.StudyFrequencyTable{
	aboveFloorWord: 5.0, // well above the Zipf 3.0 floor
	"haus":         5.0,
	"alt":          5.0,
	"wartet":       5.0,
	"warten":       5.0,
	belowFloorWord: 2.7, // below the floor
	"zisterne":     2.7,
	"bockshorn":    2.1,
}

// useFloorTable gives the harness the table above for German and no table for
// another language.
func (s *studyHarness) useFloorTable() {
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": floorTable}))
}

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
	s.useFloorTable()
	reading := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "alt", UPOS: "NOUN", Occurrences: 10},
		testutil.CorpusWord{Lemma: aboveFloorWord, UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: belowFloorWord, UPOS: "NOUN", Occurrences: 1},
	)
	library := s.seedBook("library",
		testutil.CorpusWord{Lemma: aboveFloorWord, UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: belowFloorWord, UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "zisterne", UPOS: "NOUN", Occurrences: 1},  // tier 4 below the floor
		testutil.CorpusWord{Lemma: "bockshorn", UPOS: "NOUN", Occurrences: 1}, // tier 5 below the floor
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
	s.useFloorTable()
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
	s.useFloorTable()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	introduced := s.clock.Now().Add(-24 * time.Hour)
	s.seedStudyProgressWord(t, belowFloorWord, "new", introduced, introduced)
	s.seedStudyProgressWord(t, "haus", "new", introduced, introduced)

	assert.Equal(t, []string{"haus"}, s.nextBatch(t),
		"the below-floor word is dropped and the common carried-over word still leads")
}

// TestStudyDropsATakenTodayWordBelowTheFrequencyFloor drops a word taken in a
// batch today that the learner has not introduced, so the next plan neither
// introduces it as a card nor lets it hold the batch open (ADR 0160 decision 2).
func TestStudyDropsATakenTodayWordBelowTheFrequencyFloor(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFloorTable()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	taken := s.clock.Now()
	s.seedStudyProgressWord(t, belowFloorWord, "new", taken, taken)
	s.seedStudyProgressWord(t, "haus", "new", taken, taken)

	card, err := s.shownCard()
	require.NoError(t, err, "the common word is still Today's card")
	require.Equal(t, "haus", card.Progress.CanonicalLemma,
		"the below-floor word is not introduced as a card")

	// The current batch holds only the common word, so answering it completes
	// the batch; the dropped word is not waiting to be answered.
	done := s.answer("/study/grades", card.Progress, url.Values{"grade": {"got-it"}})
	assert.Equal(t, "/de/study?batch=done", done, "the dropped word does not hold the batch open")

	summary := getAs(t, s.h, done, s.cookies).Body.String()
	assert.Contains(t, summary, "1 word added to your study", "the batch holds only the common word")
}
