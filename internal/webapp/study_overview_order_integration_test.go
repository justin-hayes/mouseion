//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recognitionReview writes one recognition review log row for the language's
// word, as a graded card would.
func (s *studyHarness) recognitionReview(language, lemma string, at time.Time) {
	s.t.Helper()
	s.exec(`
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after)
SELECT p.owner_id, p.id, p.material_id, 'got-it', $4, $5, '{}'::jsonb, '{}'::jsonb
  FROM study_progress p
 WHERE p.owner_id = $1 AND p.language = $2 AND p.canonical_lemma = $3`,
		s.owner.ID, language, lemma, at.UTC(), domain.StudyDay(at))
}

// productionReview writes one Production progress and review log row for the
// language's word, as a graded Production card would.
func (s *studyHarness) productionReview(language, lemma string, at time.Time) {
	s.t.Helper()
	s.exec(`
WITH progress AS (
  SELECT id, material_id FROM study_progress
   WHERE owner_id = $1 AND language = $2 AND canonical_lemma = $3
), production AS (
  INSERT INTO study_production_progress (owner_id, progress_id, state, due, stability, difficulty,
                                         scheduled_days, reps, lapses, remaining_steps, last_review, created_at, updated_at)
  SELECT $1, id, 'review', $4, 30, 5, 30, 1, 0, 0, $4, $4, $4 FROM progress
  RETURNING id, owner_id
)
INSERT INTO study_production_review_log (owner_id, production_id, material_id, grade, reviewed_at, study_day,
                                         state_before, state_after, context_kind)
SELECT production.owner_id, production.id, progress.material_id, 'got-it', $4, $5,
       '{}'::jsonb, '{}'::jsonb, 'introducing'
  FROM production CROSS JOIN progress`,
		s.owner.ID, language, lemma, at.UTC(), domain.StudyDay(at))
}

// The overview orders itself: non-Paused served languages with cards left
// today first, then the rest, then the Paused group, then unserved languages.
// Within the first three groups the most recently studied comes first (the
// latest recognition or Production review), ties by case-folded name. The
// focus card opens the first language with cards left in that order.
func TestStudyOverviewOrdersByCardsLeftThenLastStudiedThenName(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "xx", "zz")
	s.clock.Set(berlinTime(t, 26, 9))
	now := s.clock.Now()

	s.seedWord("de", "haus", now.Add(-time.Hour))
	s.seedWord("it", "casa", now.Add(-time.Hour))
	s.seedWord("fr", "maison", now.Add(24*time.Hour))
	s.seedWord("el", "σπίτι", now.Add(-time.Hour))
	s.seedWord("ru", "дом", now.Add(24*time.Hour))
	s.seedWord("xx", "ex", now.Add(-time.Hour))
	s.seedWord("zz", "zed", now.Add(-time.Hour))
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "el", domain.StudyStatusPaused, now))
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "ru", domain.StudyStatusPaused, now))

	// German's latest review is a Production review after Italian's
	// recognition review; French is more recent still but has no cards left.
	s.recognitionReview("de", "haus", now.Add(-2*time.Hour))
	s.productionReview("de", "haus", now.Add(-45*time.Minute))
	s.recognitionReview("it", "casa", now.Add(-time.Hour))
	s.recognitionReview("fr", "maison", now.Add(-30*time.Minute))
	s.recognitionReview("el", "σπίτι", now.Add(-time.Hour))
	s.recognitionReview("ru", "дом", now.Add(-10*time.Minute))
	s.recognitionReview("zz", "zed", now.Add(-5*time.Minute))

	languages, rows := s.overviewRows()
	assert.Equal(t, []string{"de", "it", "fr", "el", "ru", "xx", "zz"}, languages,
		"active with cards, active without, Paused ordered by cards and recent, unserved by name")
	assert.Contains(t, rows["it"], "1 card left")
	assert.Contains(t, rows["fr"], "Nothing yet")
	assert.Contains(t, rows["el"], "1 card left")
	assert.Contains(t, rows["ru"], "Nothing yet")

	hero, ok := overviewHeroLanguage(t, s.h, s.cookies)
	require.True(t, ok)
	assert.Equal(t, "de", hero, "the focus card opens the first language with cards left in that order")
}

// The focus card falls back to the first Paused language with cards left when
// no non-Paused language has any, and never names a language Study does not
// serve.
func TestStudyOverviewFocusCardFallsBackToPausedWithCardsLeft(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "xx")
	s.clock.Set(berlinTime(t, 26, 9))
	now := s.clock.Now()

	s.seedWord("de", "haus", now.Add(24*time.Hour))
	s.seedWord("el", "σπίτι", now.Add(-time.Hour))
	s.seedWord("xx", "ex", now.Add(-time.Hour))
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "el", domain.StudyStatusPaused, now))

	hero, ok := overviewHeroLanguage(t, s.h, s.cookies)
	require.True(t, ok)
	assert.Equal(t, "el", hero, "a Paused language is the fallback when no non-Paused one has cards left")
}

// The old Study priority form is retired: it checks CSRF, records nothing and
// redirects to the overview (ADR 0195 §4-§5).
func TestRetiredStudyPriorityPostRedirectsAndRecordsNothing(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 26, 9))
	now := s.clock.Now()
	s.seedWord("de", "haus", now.Add(-time.Hour))
	s.seedWord("it", "casa", now.Add(-time.Hour))
	s.recognitionReview("it", "casa", now.Add(-time.Hour))
	before := retiredKeepGoingStateSnapshot(t, s)

	response := s.post("/study/priority", url.Values{"language": {"it"}, "direction": {"up"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study", response.Header().Get("Location"))
	assert.Equal(t, before, retiredKeepGoingStateSnapshot(t, s), "the retired action records nothing")

	forged := perform(t, s.h, http.MethodPost, "/study/priority",
		url.Values{"csrf_token": {"forged"}, "language": {"it"}, "direction": {"up"}}, s.cookies)
	require.Equal(t, http.StatusForbidden, forged.Code)
	assert.Empty(t, forged.Header().Get("Location"))
	assert.Equal(t, before, retiredKeepGoingStateSnapshot(t, s), "a forged request records nothing")
}
