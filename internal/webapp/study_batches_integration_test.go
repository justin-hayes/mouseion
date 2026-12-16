//go:build integration

package webapp

import (
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// twelveWords are German nouns whose occurrence counts fall one by one, so the
// stream order is fixed: the first ten are today's planned new words and the
// last two remain for later.
var twelveWords = []string{"baum", "blume", "brot", "fisch", "garten", "kind", "katze", "licht", "mond", "stadt", "wald", "wasser"}

// preparedTwelve seeds a Book with twelve words and prepares their Study
// material, so ten planned new words and two later ones exist.
func (s *studyHarness) preparedTwelve() {
	s.t.Helper()
	words := make([]testutil.CorpusWord, 0, len(twelveWords))
	for i, lemma := range twelveWords {
		words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: len(twelveWords) - i})
	}
	s.seedBook("reading", words...)
	opened := getAs(s.t, s.h, "/de/study", s.cookies)
	require.Contains(s.t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
	s.prepare("de")
	s.clearTodayPlan()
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

// take presents every active planned new word, as opening the session for each
// would, introducing their progress rows without answering them.
func (s *studyHarness) take() {
	s.t.Helper()
	plan, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(s.t, err)
	for _, item := range plan.Items {
		if item.Kind != domain.StudyDayPlanNewWord || !item.Active() {
			continue
		}
		_, err := s.store.PresentStudyDayPlanNewWord(s.ctx, s.owner.ID, plan.ID, item.ID, s.clock.Now())
		require.NoError(s.t, err)
	}
}

// gradeAll answers every card today's plan still serves Got it.
func (s *studyHarness) gradeAll() {
	s.t.Helper()
	for range 100 {
		page := s.page()
		if !pageHasCard(page) {
			return
		}
		response := s.gradePlanCard(page)
		require.Equal(s.t, http.StatusSeeOther, response.Code)
	}
	s.t.Fatal("gradeAll did not finish Today")
}

// pageHasCard reports whether a Today page renders a card to answer.
func pageHasCard(page string) bool {
	for i := 0; i+len(`name="progress"`) <= len(page); i++ {
		if page[i:i+len(`name="progress"`)] == `name="progress"` {
			return true
		}
	}
	return false
}

// studyWindowWords are 35 common German nouns above the Study frequency floor
// (ADR 0160), so a preparation window of them passes unchanged.
var studyWindowWords = []string{
	"abend", "arbeit", "auge", "baum", "berg", "blume", "brot", "dorf", "fisch", "frau",
	"freund", "garten", "gesicht", "hand", "haus", "herz", "woche", "jahr", "kind", "kopf",
	"land", "leben", "licht", "mann", "mensch", "mond", "mutter", "nacht", "platz", "schule",
	"see", "sonne", "stadt", "tag", "tisch",
}
