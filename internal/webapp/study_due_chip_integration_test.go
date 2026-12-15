//go:build integration

package webapp

import (
	"net/http"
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

// seedWord puts one review word in study, due at the given time, with no last
// answer.
func (s *studyHarness) seedWord(language, lemma string, due time.Time) {
	s.t.Helper()
	s.exec(`
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  VALUES ($1, $2, $3, 'NOUN', 'unpreparable', 'sentence-quality') RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, $2, $3, 'NOUN', id, $4, 'seeded', 'review', $5, 5, 5, 1, 1, NULL FROM m`,
		s.owner.ID, language, lemma, due.Add(-72*time.Hour), due)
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

// The due chip counts the incomplete entries of today's plans across
// languages, in one read: entries of every kind that are neither completed nor
// removed count, and the overview rows use the same figure.
func TestDueChipCountsIncompleteEntriesOfTodaysPlans(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 26, 9))
	s.seedWord("de", "haus", berlinTime(t, 26, 8))
	s.seedWord("de", "buch", berlinTime(t, 26, 8))
	s.seedWord("it", "casa", berlinTime(t, 26, 8))
	studyDay := domain.StudyDay(s.clock.Now())

	// Reading renders the chip; its read makes the missing plans on demand.
	count, ok := dueChip(t, getAs(t, s.h, "/reading", s.cookies).Body.String())
	require.True(t, ok)
	assert.Equal(t, 3, count, "two German review entries and one Italian")
	for language, want := range map[string]int{"de": 2, "it": 1} {
		plan, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, language, studyDay)
		require.NoError(t, err)
		assert.Len(t, plan.Items, want, "%s plan entries", language)
		assert.True(t, plan.StartedAt.IsZero(), "the chip read makes the plan without starting it")
	}

	// An incomplete new-word entry counts; a completed one and a removed one
	// do not. The overview row shares the chip's per-language figure.
	german := s.dayPlan("de", studyDay)
	s.exec(`INSERT INTO study_day_plan_item (owner_id, plan_id, position, kind, item_kind, canonical_lemma, upos, lexical_discriminator)
		VALUES ($1, $2, 2, 'new-word', 'word', 'neu', 'NOUN', '')`, s.owner.ID, german.ID)
	s.exec(`INSERT INTO study_day_plan_item (owner_id, plan_id, position, kind, item_kind, canonical_lemma, upos, lexical_discriminator, completed_at)
		VALUES ($1, $2, 3, 'production-review', 'word', 'fertig', 'NOUN', '', $3)`, s.owner.ID, german.ID, s.clock.Now())
	s.exec(`INSERT INTO study_day_plan_item (owner_id, plan_id, position, kind, item_kind, canonical_lemma, upos, lexical_discriminator, removed_at, removed_reason)
		VALUES ($1, $2, 4, 'first-production', 'word', 'weg', 'NOUN', '', $3, 'setting')`, s.owner.ID, german.ID, s.clock.Now())

	count, ok = dueChip(t, getAs(t, s.h, "/reading", s.cookies).Body.String())
	require.True(t, ok)
	assert.Equal(t, 4, count, "three incomplete German entries and one Italian")
	_, rows := overviewRowsFromPage(t, getAs(t, s.h, "/study", s.cookies).Body.String())
	assert.Contains(t, rows["de"], "3 reviews due", "the overview row uses the plan's incomplete entries")
	assert.Contains(t, rows["it"], "1 review due")
}

// Reading outside Study creates a missing plan when the due chip reads it, but
// never amends an existing one: a later review does not join today's plan.
func TestDueChipReadMakesAMissingPlanWithoutAmendingIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 26, 9))
	s.seedWord("de", "haus", berlinTime(t, 26, 8))

	count, ok := dueChip(t, getAs(t, s.h, "/reading", s.cookies).Body.String())
	require.True(t, ok)
	assert.Equal(t, 1, count)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	require.Len(t, plan.Items, 1)
	assert.True(t, plan.StartedAt.IsZero(), "the chip read only makes the plan")
	assert.True(t, plan.Items[0].ShownAt.IsZero())

	s.seedWord("de", "buch", berlinTime(t, 26, 8))
	count, ok = dueChip(t, getAs(t, s.h, "/reading", s.cookies).Body.String())
	require.True(t, ok)
	assert.Equal(t, 1, count, "a review added later is not added to the plan")
	amended := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.Equal(t, plan.ID, amended.ID)
	assert.Len(t, amended.Items, 1)
}

// The due chip drops as plan cards are completed and is absent at zero.
func TestDueChipDropsAsCardsCompleteAndIsAbsentAtZero(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()

	count, ok := dueChip(t, getAs(t, s.h, "/reading", s.cookies).Body.String())
	require.True(t, ok)
	require.Equal(t, 2, count)

	for i, want := range []int{1, 0} {
		page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
		require.NotEmpty(t, pageProgressID(t, page))
		require.Equal(t, http.StatusSeeOther, s.gradePlanCard(page).Code)
		count, ok = dueChip(t, getAs(t, s.h, "/reading", s.cookies).Body.String())
		if want == 0 {
			assert.False(t, ok, "step %d: no chip at zero", i)
			continue
		}
		require.True(t, ok, "step %d", i)
		assert.Equal(t, want, count)
	}
}

// Reading the chip makes a Paused language's missing plan on demand too, while
// leaving the Paused language out of the chip.
func TestDueChipMakesAPausedLanguagesPlanAndLeavesItOut(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 26, 9))
	s.seedWord("de", "haus", berlinTime(t, 26, 8))
	s.seedWord("it", "casa", berlinTime(t, 26, 8))
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "it", domain.StudyStatusPaused, s.clock.Now()))

	count, ok := dueChip(t, getAs(t, s.h, "/reading", s.cookies).Body.String())
	require.True(t, ok)
	assert.Equal(t, 1, count, "only the Acquiring language's entry counts")
	for _, language := range []string{"de", "it"} {
		plan, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, language, domain.StudyDay(s.clock.Now()))
		require.NoError(t, err, "%s has a plan", language)
		assert.Len(t, plan.Items, 1, "%s plan holds its due review", language)
	}
	_, rows := overviewRowsFromPage(t, getAs(t, s.h, "/study", s.cookies).Body.String())
	assert.Contains(t, rows["it"], "1 review due", "the Paused row keeps its plan count")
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
