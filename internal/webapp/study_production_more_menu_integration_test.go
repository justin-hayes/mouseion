//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyProductionCardMoreMenuIsHiddenBeforeAnswerAndOrderedAfter covers the
// Production card over HTTP against Postgres: the More menu waits hidden with
// the answer side, once revealed it orders Don't practise producing, Discard
// then Report with no Mark as known action, and the rendered Production choice
// form still excludes the word and undoes.
func TestStudyProductionCardMoreMenuIsHiddenBeforeAnswerAndOrderedAfter(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()

	front := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	item, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanFirstProduction)
	require.True(t, ok, "the word's first Production attempt is planned")
	requirePageOrder(t, front,
		`<div class="study-session__actions" data-study-answer hidden>`,
		`id="study-more"`,
		`data-study-reveal-form`,
	)

	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	requirePageOrder(t, back,
		`<div class="study-session__actions" data-study-answer>`,
		`class="study-grades"`,
		`<details class="study-more" id="study-more" data-study-more>`,
		`<summary class="study-more__summary" data-study-key="m">More <kbd class="study-key">M</kbd></summary>`,
		`id="study-dont-practise-producing"`,
		`id="study-discard"`,
		`id="study-report"`,
	)
	require.Contains(t, back, `<span>Never study <strong lang="de">Haus</strong> (noun)<span class="sr-only"> everywhere</span></span>`)
	require.Contains(t, back, `<summary class="study-quiet">Report Haus (noun)</summary>`)
	assert.NotContains(t, back, `id="study-mark-known"`)
	assert.NotContains(t, back, `action="/study/known-marks/card"`)
	assert.NotContains(t, back, "as known for recognition everywhere")
	assert.NotContains(t, back, "Already known")

	t.Run("the rendered Discard form carries the word's Study state and plan entry", func(t *testing.T) {
		t.Parallel()
		action, fields := renderedFormFor(t, back, `id="study-discard"`)
		assert.Equal(t, "/study/discards", action)
		assert.Equal(t, word.ID, fields.Get("progress"))
		assert.Equal(t, "6", fields.Get("reps"), "the Discard form carries the word's Study rep count")
		assert.Equal(t, word.MaterialID, fields.Get("material"))
		assert.Equal(t, "production", fields.Get("source"))
		assert.Equal(t, string(item.Kind), fields.Get("plan_kind"))
	})

	t.Run("the rendered Production choice form still excludes the word and undoes", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		word := s.seedProductionWord()
		back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		action, fields := renderedFormFor(t, back, `id="study-dont-practise-producing"`)
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, domain.StudyProductionExclude, s.productionChoices("de")[word.StudyItem])

		offer := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
		require.Contains(t, offer, `id="study-production-choice-undo-button"`)
		undoAction, undoFields := renderedFormFor(t, offer, `id="study-production-choice-undo-button"`)
		undo := s.post(undoAction, undoFields)
		require.Equal(t, http.StatusSeeOther, undo.Code)
		assert.Empty(t, s.productionChoices("de"), "Undo deletes the row when there was no earlier choice")
	})
}

// TestStudyProductionCardDiscardRemovesPlanAndSameDayUndoRestores covers Discard
// from a Production card against Postgres: the discard holds the word,
// removes the Production plan entry with reason discarded, keeps Study
// progress and Production progress/log, offers Undo, and same-day Undo
// restores the entry in place while next-day Undo leaves the old plan
// tombstoned.
func TestStudyProductionCardDiscardRemovesPlanAndSameDayUndoRestores(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	s.seedDueProductionReview(word, s.clock.Now().Add(-time.Hour))
	productionBefore, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	logsBefore := s.productionLog(word.ID)
	require.NotEmpty(t, logsBefore)
	studyBefore := s.progressByID(word.ID)

	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, back, `id="study-production-heading"`)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	entry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
	require.True(t, ok)
	action, fields := renderedFormFor(t, back, `id="study-discard"`)
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code)

	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, word.StudyItem, discards[0].StudyItem)
	assert.Equal(t, "/de/study?discarded="+discards[0].ID, response.Header().Get("Location"), "the redirect carries the Undo offer's discard")

	discarded := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	removed := planItemByID(discarded, entry.ID)
	require.NotNil(t, removed)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)
	assert.False(t, removed.RemovedAt.IsZero())
	assert.Equal(t, entry.Position, removed.Position, "the tombstone keeps its position")
	assert.Equal(t, 0, discarded.Remaining())
	assert.True(t, discarded.Finished())
	held := s.progressByID(word.ID)
	assert.True(t, held.Held, "the discarded word is held")
	assert.Equal(t, studyBefore.Memory.Reps, held.Memory.Reps, "the word keeps its Study progress")
	productionAfter, ok := s.productionProgress(word.ID)
	require.True(t, ok, "the discard keeps Production progress")
	assert.Equal(t, productionBefore, productionAfter)
	assert.Equal(t, logsBefore, s.productionLog(word.ID), "the discard keeps the production log")
	assert.Empty(t, s.reviewLog(word.ID), "a discard is never a grade")

	offer := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	require.Contains(t, offer, `id="study-discarded"`)
	require.Contains(t, offer, "Discarded Haus (noun) everywhere.")
	undoAction, undoFields := renderedFormFor(t, offer, `id="study-discarded"`)
	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, "/de/study", undo.Header().Get("Location"))

	restored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	restoredEntry := planItemByID(restored, entry.ID)
	require.NotNil(t, restoredEntry)
	assert.True(t, restoredEntry.RemovedAt.IsZero(), "same-day Undo clears removed_at")
	assert.Empty(t, restoredEntry.RemovedReason)
	assert.True(t, restoredEntry.Active())
	assert.Equal(t, entry.Position, restoredEntry.Position, "the entry is restored in its place")
	assert.Equal(t, 1, restored.Remaining())
	assert.Empty(t, s.discards(), "the undo lifts the discard")
	productionFinal, ok := s.productionProgress(word.ID)
	require.True(t, ok, "Undo keeps Production progress")
	assert.Equal(t, productionBefore, productionFinal)
	assert.Equal(t, logsBefore, s.productionLog(word.ID), "Undo keeps the production log")
	repg := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, repg, `id="study-production-heading"`, "the restored Production card is served again")
	require.Contains(t, repg, "Haus")
}

// TestStudyProductionCardDiscardRemovesEveryActiveIdentityEntry covers a mixed
// plan: the word has an active recognition review entry and an active
// Production entry when its Production card is discarded. Both active entries
// leave with reason discarded and same-day Undo restores both in place.
func TestStudyProductionCardDiscardRemovesEveryActiveIdentityEntry(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
		"haus": 4.2, "buch": 5.0, "maus": 4.2,
	}}))
	word := s.seedProductionWord()
	s.makeRecognitionCardDue(word.ID)
	// The word's recognition review falls due after its Production review, so
	// the Production card is served while both of the word's entries are active.
	now := s.clock.Now()
	_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET due=$2 WHERE owner_id=$1 AND id=$3`,
		s.owner.ID, now.Add(-30*time.Minute), word.ID)
	require.NoError(t, err)
	s.seedDueProductionReview(word, now.Add(-time.Hour))

	other := s.seedProductionWordFor("buch", "a book", "Here stands the book in the sentence.")
	s.makeRecognitionCardDue(other.ID)
	_, err = s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET due=$2 WHERE owner_id=$1 AND id=$3`,
		s.owner.ID, now.Add(-2*time.Hour), other.ID)
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	plan := s.dayPlan("de", domain.StudyDay(now))
	require.Len(t, plan.Items, 3, "the plan holds the other review, the Production entry and the word's recognition review")
	prodEntry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanProductionReview)
	require.True(t, ok)
	reviewEntry := homeReviewEntry(t, plan, "haus")

	// Grade the other word's review to reach the Production card.
	var page string
	for range 5 {
		page = getAs(t, s.h, "/de/study", s.cookies).Body.String()
		if pageProgressID(t, page) == word.ID && strings.Contains(page, `id="study-production-heading"`) {
			break
		}
		require.Equal(t, http.StatusSeeOther, s.gradePlanCard(page).Code)
	}
	require.Equal(t, word.ID, pageProgressID(t, page))
	require.Contains(t, page, `id="study-production-heading"`)
	current := s.dayPlan("de", domain.StudyDay(now))
	assert.True(t, planItemByID(current, reviewEntry.ID).Active(), "the word's recognition entry is still active when its Production card shows")
	assert.True(t, planItemByID(current, prodEntry.ID).Active())

	action, fields := renderedFormFor(t, getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String(), `id="study-discard"`)
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code)

	after := s.dayPlan("de", domain.StudyDay(now))
	prodAfter := planItemByID(after, prodEntry.ID)
	reviewAfter := planItemByID(after, reviewEntry.ID)
	require.NotNil(t, prodAfter)
	require.NotNil(t, reviewAfter)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, prodAfter.RemovedReason)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, reviewAfter.RemovedReason)
	assert.Equal(t, prodEntry.Position, prodAfter.Position)
	assert.Equal(t, reviewEntry.Position, reviewAfter.Position)
	assert.Equal(t, 0, after.Remaining())

	discards := s.discards()
	require.Len(t, discards, 1)
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards/"+discards[0].ID+"/undo", url.Values{"language": {"de"}}).Code)
	restored := s.dayPlan("de", domain.StudyDay(now))
	assert.True(t, planItemByID(restored, prodEntry.ID).Active(), "Undo restores the Production entry")
	assert.True(t, planItemByID(restored, reviewEntry.ID).Active(), "Undo restores the recognition entry")
	assert.Equal(t, prodEntry.Position, planItemByID(restored, prodEntry.ID).Position)
	assert.Equal(t, reviewEntry.Position, planItemByID(restored, reviewEntry.ID).Position)
}

// homeReviewEntry finds a lemma's active recognition review plan entry.
func homeReviewEntry(t *testing.T, plan domain.StudyDayPlan, lemma string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanReview && item.Item.CanonicalLemma == lemma {
			return item
		}
	}
	t.Fatalf("plan has no recognition review entry for %s", lemma)
	return domain.StudyDayPlanItem{}
}

// TestStudyProductionCardDiscardUndoneNextDayLeavesOldPlanTombstoned covers a
// next-day Undo from a Production card discard: the discard lifts but the old
// plan's entry stays tombstoned.
func TestStudyProductionCardDiscardUndoneNextDayLeavesOldPlanTombstoned(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	action, fields := renderedFormFor(t, back, `id="study-discard"`)
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code)
	discards := s.discards()
	require.Len(t, discards, 1)
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	entry, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanFirstProduction)
	require.True(t, ok)
	require.Equal(t, domain.StudyDayPlanRemovedDiscarded, entry.RemovedReason)

	s.clock.Set(berlinTime(t, 26, 9))
	undo := s.post("/study/discards/"+discards[0].ID+"/undo", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	oldDay := s.dayPlan("de", domain.StudyDay(berlinTime(t, 25, 9)))
	stillRemoved := planItemByID(oldDay, entry.ID)
	require.NotNil(t, stillRemoved)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, stillRemoved.RemovedReason)
	assert.False(t, stillRemoved.RemovedAt.IsZero())
	assert.Empty(t, s.discards(), "the undo itself lifts the discard")
	_, ok = s.productionProgress(word.ID)
	assert.False(t, ok, "no Production progress existed to lose")
}
