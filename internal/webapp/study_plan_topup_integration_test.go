//go:build integration

package webapp

import (
	"net/http"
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

// TestStudyTodayOffersAPlannedWordWhosePreScreenReturns holds ADR 0194 §4: a
// word already in today's plan stays offered when its pre-screen returns.
func TestStudyTodayOffersAPlannedWordWhosePreScreenReturns(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("haus")}))
	s.seedBook("only", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.prepare("de")
	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	now := s.clock.Now()
	day := domain.StudyDay(now)
	plan := s.dayPlan("de", day)
	require.Len(t, plan.Items, 1)
	entry := plan.Items[0]
	require.Equal(t, domain.StudyDayPlanNewWord, entry.Kind)
	require.Equal(t, domain.WordItem("de", "haus", "NOUN", ""), entry.Item)

	// Restore the word's Pre-screened answer as a pre-screen a Lookup released
	// before ADR 0194 does on read; Checklist confirmation skips an active
	// planned word, so the legacy row is seeded directly.
	var batchID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, offered_at, answered_at)
VALUES ($1, 'de', $2, 'taken', $3, $3)
RETURNING id::text`, s.owner.ID, day, now.UTC()).Scan(&batchID))
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, "position",
                               first_answer, first_answered_at, checked_at)
VALUES ($1, $2, 'de', 'haus', 'NOUN', '', 0, 'already-known', $3, $3)`, s.owner.ID, batchID, now.UTC())
	require.NoError(t, err)

	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `study-card__kind--new`, "Today serves the planned word after its pre-screen returns")
	after := s.dayPlan("de", day)
	served := planEntryByID(t, after, entry.ID)
	assert.Equal(t, entry.Item, served.Item, "the planned entry keeps its word")
	assert.False(t, served.ShownAt.IsZero(), "the planned word was offered")
}

func TestStudyPlanTopUpNewWordsBeforeFirstCardAndNotAfter(t *testing.T) {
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

	// More material becomes ready through the real preparation jobs while the
	// plan has not started; preparation alone does not top the plan up.
	lemmas := studyWindowWords[1:5]
	words := make([]testutil.CorpusWord, 0, len(lemmas))
	for _, lemma := range lemmas {
		words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	s.seedBook("more", words...)
	s.prepareKeepingPlan()
	require.Len(t, s.dayPlan("de", day).Items, 1, "preparation alone leaves the plan as it was")

	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	plan = s.dayPlan("de", day)
	entries := newWordEntries(plan)
	require.Len(t, entries, 5, "Today tops the plan up to New words a day before serving its first card")
	seen := map[string]bool{}
	for _, entry := range entries {
		seen[entry.Item.CanonicalLemma] = true
	}
	assert.True(t, seen["haus"])
	for _, lemma := range lemmas {
		assert.True(t, seen[lemma], "topped-up candidate %s", lemma)
	}
	assert.False(t, plan.StartedAt.IsZero(), "serving the first card starts the plan")
	assert.Contains(t, page.Body.String(), "Show answer")

	// More material becoming ready after the first card was shown adds nothing.
	s.seedBook("late", testutil.CorpusWord{Lemma: "dorf", UPOS: "NOUN", Occurrences: 1})
	s.prepareKeepingPlan()
	after := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, after.Code)
	later := s.dayPlan("de", day)
	assert.Len(t, newWordEntries(later), 5, "material becoming ready after the first card adds no entry")
	for _, entry := range later.Items {
		assert.NotEqual(t, "dorf", entry.Item.CanonicalLemma)
	}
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

	// New material becoming ready before the first card tops the plan up; the
	// stale entry is still skipped at its turn and serving moves to the next
	// plan entry.
	s.seedBook("second", testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 1})
	s.prepareKeepingPlan()
	next := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, next.Code)
	topped := s.dayPlan("de", day)
	require.Len(t, newWordEntries(topped), 2)
	assert.True(t, planEntryByID(t, topped, staleItem.ID).Active())
	assert.True(t, planEntryByID(t, topped, staleItem.ID).ShownAt.IsZero())
	served := s.progressByLemma("baum")
	assert.Equal(t, served.ID, pageProgressID(t, next.Body.String()), "serving moved to the next plan entry")

	// Later, after the plan has started, a newly ready candidate is not topped
	// up; the stale entry at its turn swaps to it and is served.
	s.seedBook("third", testutil.CorpusWord{Lemma: "dorf", UPOS: "NOUN", Occurrences: 1})
	s.prepareKeepingPlan()
	retried := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, retried.Code)
	afterRetry := s.dayPlan("de", day)
	assert.Len(t, newWordEntries(afterRetry), 2, "no top-up after the plan started")
	swapped := planEntryByID(t, afterRetry, staleItem.ID)
	assert.Equal(t, "dorf", swapped.Item.CanonicalLemma, "the stale entry retried and swapped at a later turn")
	assert.Equal(t, served.ID, s.progressByLemma("baum").ID, "the already served entry is untouched")
}
