//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// twelveWords are German nouns whose occurrence counts fall one by one, so the
// stream order is fixed: the first batch of ten leaves the last two.
var twelveWords = []string{"baum", "blume", "brot", "fisch", "garten", "kind", "katze", "licht", "mond", "stadt", "wald", "wasser"}

// preparedTwelve seeds a Book with twelve words and prepares their Study
// material, so a batch of ten and a short batch of two both exist.
func (s *studyHarness) preparedTwelve() {
	s.t.Helper()
	words := make([]testutil.CorpusWord, 0, len(twelveWords))
	for i, lemma := range twelveWords {
		words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: len(twelveWords) - i})
	}
	s.seedBook("reading", words...)
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	s.prepare("de")
}

// seedReviews puts n words in study on a day-scale schedule, each due at due.
func (s *studyHarness) seedReviews(n int, due time.Time) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  SELECT $1, 'de', 'seed' || g, 'NOUN', 'unpreparable', 'sentence-quality' FROM generate_series(1, $2::int) g
  RETURNING id, canonical_lemma)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', canonical_lemma, 'NOUN', id, $3, 'seeded', 'review', $4, 5, 5, 1, 1, $3 FROM m`,
		s.owner.ID, n, due.Add(-48*time.Hour), due)
	require.NoError(s.t, err)
}

func (s *studyHarness) seedLedger(studyDay string, taken int) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `INSERT INTO study_batch_ledger (owner_id, language, study_day, batches_offered, batches_taken) VALUES ($1, 'de', $2::date, $3, $3)`, s.owner.ID, studyDay, taken)
	require.NoError(s.t, err)
}

func (s *studyHarness) ledger() domain.StudyBatchLedger {
	s.t.Helper()
	ledger, err := s.store.StudyBatchLedger(s.ctx, s.owner.ID, "de", domain.StudyDay(s.clock.Now()))
	require.NoError(s.t, err)
	return ledger
}

func (s *studyHarness) take() {
	s.t.Helper()
	require.Equal(s.t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
}

// gradeAll answers every card that is due now Got it.
func (s *studyHarness) gradeAll() {
	s.t.Helper()
	for {
		card, err := s.store.NextStudyCard(s.ctx, s.owner.ID, "de", s.clock.Now())
		if err != nil {
			return
		}
		s.grade(card.Progress, "got-it")
	}
}

// studyWindowWords are 35 common German nouns above the Study frequency floor
// (ADR 0160), so a preparation window of them passes unchanged.
var studyWindowWords = []string{
	"abend", "arbeit", "auge", "baum", "berg", "blume", "brot", "dorf", "fisch", "frau",
	"freund", "garten", "gesicht", "hand", "haus", "herz", "woche", "jahr", "kind", "kopf",
	"land", "leben", "licht", "mann", "mensch", "mond", "mutter", "nacht", "platz", "schule",
	"see", "sonne", "stadt", "tag", "tisch",
}

// Taking the batch, without opening Study again, asks for the words the batch
// moved out of the preparation window to be prepared: the take handler is one of
// the moments preparation runs ahead.
func TestStudyTakingABatchPreparesTheNextWordsAhead(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(studyWindowWords...)}))
	words := make([]testutil.CorpusWord, 0, len(studyWindowWords))
	for i, lemma := range studyWindowWords {
		words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: len(studyWindowWords) - i})
	}
	s.seedBook("reading", words...)
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "a day's window to be prepared", func() (bool, string) {
		return s.counts().Ready == domain.StudyPreparationWindow, "the window is not ready; pending jobs: " + s.pendingStudyJobs()
	})
	s.clock.Set(berlinTime(t, 25, 9, 0))

	// Taking the batch, without opening Study again, prepares the words that
	// the batch moved out of the window.
	s.take()
	testutil.Eventually(t, 60*time.Second, "the next words to be prepared", func() (bool, string) {
		return s.counts().Ready == len(words), "the remaining words are not prepared yet; pending jobs: " + s.pendingStudyJobs()
	})
}
