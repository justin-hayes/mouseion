//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newWordEntries is the plan's new-word entries that have not been removed.
func newWordEntries(plan domain.StudyDayPlan) []domain.StudyDayPlanItem {
	var entries []domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.RemovedAt.IsZero() {
			entries = append(entries, item)
		}
	}
	return entries
}

// planEntryByID finds a plan entry by its ID.
func planEntryByID(t *testing.T, plan domain.StudyDayPlan, id string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("plan has no entry %s", id)
	return domain.StudyDayPlanItem{}
}

func TestStudyPlanIsFixedOnceItHoldsAnEntry(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(studyWindowWords...)}))
	s.seedBook("first", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.prepare("de")
	now := s.clock.Now()
	require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 5, now))
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	day := domain.StudyDay(now)
	plan := s.dayPlan("de", day)
	require.Len(t, plan.Items, 1, "the plan starts short: one ready new word")
	assert.Equal(t, domain.StudyDayPlanNewWord, plan.Items[0].Kind)
	assert.True(t, plan.StartedAt.IsZero())

	// More material becomes ready while the plan holds an entry and has not
	// started: preparation alone leaves the plan as it was.
	lemmas := studyWindowWords[1:5]
	words := make([]testutil.CorpusWord, 0, len(lemmas))
	for _, lemma := range lemmas {
		words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	s.seedBook("more", words...)
	s.prepareKeepingPlan()
	require.Len(t, s.dayPlan("de", day).Items, 1, "a plan that holds an entry never grows")

	// Opening Today serves its first card and starts the plan, without adding
	// the newly ready words.
	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	plan = s.dayPlan("de", day)
	entries := newWordEntries(plan)
	require.Len(t, entries, 1)
	assert.Equal(t, "haus", entries[0].Item.CanonicalLemma)
	assert.False(t, plan.StartedAt.IsZero(), "serving the first card starts the plan")
	assert.Contains(t, page.Body.String(), "Show answer")

	// More material becoming ready after the first card is shown adds nothing.
	s.seedBook("late", testutil.CorpusWord{Lemma: "dorf", UPOS: "NOUN", Occurrences: 1})
	s.prepareKeepingPlan()
	after := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, after.Code)
	later := s.dayPlan("de", day)
	assert.Len(t, newWordEntries(later), 1, "material becoming ready after the first card adds no entry")
	for _, entry := range later.Items {
		assert.NotEqual(t, "dorf", entry.Item.CanonicalLemma)
	}

	// Raising New words a day adds nothing to a plan that holds an entry.
	require.Equal(t, http.StatusSeeOther, s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"10"}}).Code)
	raised := s.dayPlan("de", day)
	assert.Equal(t, later.Items, raised.Items, "raising changes nothing in a plan that holds an entry")
	saved, err := s.store.StudyNewWordsPerDay(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(10), saved)
}

func TestStudyPlanStaleSwapAtItsTurnAndNotAfterShown(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(studyWindowWords...)}))
	s.seedReviewedWords(1)
	newLemmas := studyWindowWords[:7]
	books := make(map[string]domain.Book, len(newLemmas))
	for _, lemma := range newLemmas {
		books[lemma] = s.seedBook("new-"+lemma, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	s.prepare("de")
	now := s.clock.Now()
	require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 5, now))
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	day := domain.StudyDay(now)
	plan := s.dayPlan("de", day)
	require.Len(t, plan.Items, 6, "one review and five planned new words")
	require.Equal(t, domain.StudyDayPlanReview, plan.Items[0].Kind, "the review comes before the new words in the spread")
	planned := map[string]bool{}
	for _, entry := range newWordEntries(plan) {
		planned[entry.Item.CanonicalLemma] = true
	}
	unplanned := map[string]bool{}
	for _, lemma := range newLemmas {
		if !planned[lemma] {
			unplanned[lemma] = true
		}
	}
	require.Len(t, unplanned, 2, "two ready candidates were not planned")
	firstNew := plan.Items[1]
	require.Equal(t, domain.StudyDayPlanNewWord, firstNew.Kind)
	s.clearBookReadText(t, books[firstNew.Item.CanonicalLemma])

	// The review is the next card: the later stale new word is not swapped
	// proactively on page load.
	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), `study-card__kind--review`)
	beforeTurn := s.dayPlan("de", day)
	assert.False(t, beforeTurn.StartedAt.IsZero())
	staleBefore := planEntryByID(t, beforeTurn, firstNew.ID)
	assert.Equal(t, firstNew.Item, staleBefore.Item, "the stale entry is untouched until its turn")
	assert.True(t, staleBefore.ShownAt.IsZero())
	require.Equal(t, http.StatusSeeOther, s.gradePlanCard(page.Body.String()).Code)

	// At its turn the stale new word is swapped in place for a ready unplanned
	// candidate.
	next := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, next.Code)
	after := s.dayPlan("de", day)
	swapped := planEntryByID(t, after, firstNew.ID)
	assert.Equal(t, firstNew.ID, swapped.ID)
	assert.Equal(t, firstNew.Position, swapped.Position, "the swap keeps the entry in place")
	assert.False(t, swapped.ShownAt.IsZero(), "the swapped entry is now shown")
	assert.True(t, unplanned[swapped.Item.CanonicalLemma], "the entry swapped to an unused ready candidate")
	assert.NotEqual(t, firstNew.Item, swapped.Item)
	assert.Len(t, newWordEntries(after), 5, "the swap adds no entry")
	assert.Equal(t, 5, after.Remaining(), "one review is done and five new words remain")
	swappedProgress := s.progressByLemma(swapped.Item.CanonicalLemma)
	assert.Equal(t, swappedProgress.ID, pageProgressID(t, next.Body.String()))
	for _, entry := range newWordEntries(after) {
		assert.NotEqual(t, firstNew.Item.CanonicalLemma, entry.Item.CanonicalLemma, "the stale word left the plan")
	}

	// Once the entry has been shown, its material becoming unusable does not
	// swap it again, even though another ready candidate exists.
	s.clearBookReadText(t, books[swapped.Item.CanonicalLemma])
	shown := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, shown.Code)
	reloaded := s.dayPlan("de", day)
	same := planEntryByID(t, reloaded, firstNew.ID)
	assert.Equal(t, swapped.Item, same.Item, "a shown entry is never swapped")
	assert.Len(t, newWordEntries(reloaded), 5, "no placeholder candidate is added after the swap")
	assert.Equal(t, swappedProgress.ID, pageProgressID(t, shown.Body.String()), "the shown card keeps its bound progress")
}

func TestStudyPlanStaleSwapWithoutCandidateFailsClosedAndRetries(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(studyWindowWords...)}))
	book := s.seedBook("only", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.prepare("de")
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	now := s.clock.Now()
	day := domain.StudyDay(now)
	plan := s.dayPlan("de", day)
	require.Len(t, plan.Items, 1)
	staleItem := plan.Items[0]
	s.clearBookReadText(t, book)

	// No ready candidate exists at its turn: the entry stays unshown and active,
	// and Today is not presented as finished.
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.NotContains(t, page, "Today is finished.")
	after := s.dayPlan("de", day)
	entry := planEntryByID(t, after, staleItem.ID)
	assert.Equal(t, staleItem.Item, entry.Item)
	assert.True(t, entry.Active(), "the stale entry is not completed or removed")
	assert.True(t, entry.ShownAt.IsZero(), "the stale entry stays unshown")
	assert.Equal(t, 1, after.Remaining())
	assert.False(t, after.Finished(), "N left is not stranded as finished")

	// New material becoming ready adds no entry to the fixed plan; the stale
	// entry retries at its turn, swaps to the candidate in place and is served.
	s.seedBook("second", testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 1})
	s.prepareKeepingPlan()
	next := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, next.Code)
	swapped := s.dayPlan("de", day)
	require.Len(t, newWordEntries(swapped), 1, "a plan that holds an entry adds no entry")
	entry = planEntryByID(t, swapped, staleItem.ID)
	assert.Equal(t, staleItem.Position, entry.Position, "the swap keeps the entry in place")
	assert.Equal(t, "baum", entry.Item.CanonicalLemma, "the stale entry retried and swapped at its turn")
	assert.False(t, entry.ShownAt.IsZero())
	served := s.progressByLemma("baum")
	assert.Equal(t, served.ID, pageProgressID(t, next.Body.String()), "the swapped entry is served")

	// Later material becoming ready adds nothing, and a shown entry never swaps.
	s.seedBook("third", testutil.CorpusWord{Lemma: "dorf", UPOS: "NOUN", Occurrences: 1})
	s.prepareKeepingPlan()
	retried := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, retried.Code)
	afterRetry := s.dayPlan("de", day)
	assert.Len(t, newWordEntries(afterRetry), 1, "no top-up after the plan holds an entry")
	shown := planEntryByID(t, afterRetry, staleItem.ID)
	assert.Equal(t, "baum", shown.Item.CanonicalLemma, "a shown entry is never swapped")
	assert.Equal(t, served.ID, s.progressByLemma("baum").ID, "the already served entry is untouched")
}
