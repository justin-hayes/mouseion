//go:build integration

package webapp

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var dueChipPattern = regexp.MustCompile(`aria-label="Study, (\d+) reviews? due"`)

// dueChip is the number the Study tab's due chip shows on a page; ok is false
// when the chip is absent.
func dueChip(t *testing.T, page string) (count int, ok bool) {
	t.Helper()
	match := dueChipPattern.FindStringSubmatch(page)
	if match == nil {
		return 0, false
	}
	count, err := strconv.Atoi(match[1])
	require.NoError(t, err)
	return count, true
}

// seedWord puts one word in study in a language with the given scheduling
// state, due time and last answer (nil for none).
func (s *studyHarness) seedWord(language, lemma, state string, due time.Time, lastReview *time.Time) string {
	s.t.Helper()
	var id string
	err := s.store.Pool().QueryRow(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  VALUES ($1, $2, $3, 'NOUN', 'unpreparable', 'sentence-quality') RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, $2, $3, 'NOUN', id, $4, 'seeded', $5, $6, 5, 5, 1, 1, $7 FROM m RETURNING id::text`,
		s.owner.ID, language, lemma, due.Add(-72*time.Hour), state, due, lastReview).Scan(&id)
	require.NoError(s.t, err)
	return id
}

func (s *studyHarness) exec(query string, args ...any) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, query, args...)
	require.NoError(s.t, err)
}

var todayRemainingPattern = regexp.MustCompile(`id="study-remaining"[^>]*>(\d+) reviews? left today`)

// todayRemaining is the count the Today page shows: zero once it is finished.
func todayRemaining(t *testing.T, page string) int {
	t.Helper()
	match := todayRemainingPattern.FindStringSubmatch(page)
	if match == nil {
		require.True(t, strings.Contains(page, `id="study-finished"`) ||
			strings.Contains(page, "Reviews done for today"), "Today shows a count or is finished")
		return 0
	}
	count, err := strconv.Atoi(match[1])
	require.NoError(t, err)
	return count
}

// assertChipMatchesToday is the rule proof: the chip is the count the domain
// rule gives Today's finish line. It reads the Reading page, which never
// reconciles, so words seeded without a library sentence stay in study.
func (s *studyHarness) assertChipMatchesToday(want int, why string) {
	s.t.Helper()
	remaining := s.today().Remaining
	require.Equal(s.t, want, remaining, why+": the domain rule's count")
	count, ok := dueChip(s.t, getAs(s.t, s.h, "/reading", s.cookies).Body.String())
	if want == 0 {
		assert.False(s.t, ok, why+": no chip at zero")
		return
	}
	require.True(s.t, ok, why+": chip present")
	assert.Equal(s.t, want, count, why+": chip equals the rule's count")
}

// assertChipIsTodaysCount is the parity proof: the chip is the count the Today
// page renders, on Today itself and, once Today has reconciled, elsewhere.
// Today with a card is the Study session, whose focus layout has no main
// navigation and so no chip.
func (s *studyHarness) assertChipIsTodaysCount(why string) int {
	s.t.Helper()
	today := getAs(s.t, s.h, "/de/study", s.cookies).Body.String()
	want := todayRemaining(s.t, today)
	pages := map[string]string{"Reading": getAs(s.t, s.h, "/reading", s.cookies).Body.String()}
	if strings.Contains(today, `aria-label="Primary navigation"`) {
		pages["Today"] = today
	}
	for name, page := range pages {
		count, ok := dueChip(s.t, page)
		if want == 0 {
			assert.False(s.t, ok, why+": no chip at zero on "+name)
			continue
		}
		require.True(s.t, ok, why+": chip present on "+name)
		assert.Equal(s.t, want, count, why+": chip equals Today's count on "+name)
	}
	return want
}

// A Paused language's Today still serves its due reviews, and the due chip
// leaves the language out: the chip only has the reviews of Acquiring and
// Maintaining languages.
func TestPausedLanguageTodayStillServesReviewsAndLeavesTheChip(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	// Today with a card is the Study session, without the main navigation, so
	// the chip is read on Reading.
	count, ok := dueChip(t, getAs(t, s.h, "/reading", s.cookies).Body.String())
	require.True(t, ok)
	require.Equal(t, 2, count)

	require.NoError(t, s.h.services.Store.Study.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))
	today := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Equal(t, 2, todayRemaining(t, today), "a Paused language's Today still serves its due reviews")
	_, ok = dueChip(t, today)
	assert.False(t, ok, "its own chip is absent while only Paused languages have reviews due")
	_, ok = dueChip(t, getAs(t, s.h, "/reading", s.cookies).Body.String())
	assert.False(t, ok)
	assert.Contains(t, getAs(t, s.h, "/study", s.cookies).Body.String(), "2 reviews due", "the overview row keeps its count")
}
