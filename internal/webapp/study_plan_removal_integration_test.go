//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// planItemForLemma finds a plan entry for a lemma.
func planItemForLemma(t *testing.T, plan domain.StudyDayPlan, lemma string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.Item.CanonicalLemma == lemma {
			return item
		}
	}
	t.Fatalf("plan has no entry for %s", lemma)
	return domain.StudyDayPlanItem{}
}

// twoReviewPlan seeds two reviews due on 2026-11-26, opens Today to make the
// day's plan, and returns it.
func (s *studyHarness) twoReviewPlan() domain.StudyDayPlan {
	s.t.Helper()
	s.prepared()
	s.twoReviewsDue()
	s.page()
	plan := s.dayPlan("de", "2026-11-26")
	require.Len(s.t, plan.Items, 2)
	return plan
}

func TestStudyPlanDiscardRemovesEntryAndSameDayUndoRestoresItInPlace(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	plan := s.twoReviewPlan()
	assert.Equal(t, 2, todayRemaining(t, s.page()))
	card := s.currentCard()

	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	stored := s.dayPlan("de", "2026-11-26")
	removed := planItemForLemma(t, stored, card.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)
	assert.False(t, removed.RemovedAt.IsZero())
	assert.Equal(t, plan.Items[0].Position, removed.Position)
	assert.Equal(t, 1, stored.Remaining(), "the removed entry does not count")
	nextPage := s.page()
	assert.Equal(t, 1, todayRemaining(t, nextPage), "N left drops by the removed entry")
	assert.NotContains(t, nextPage, `id="study-finished-continue"`, "a receipt with work left offers no overview link")
	assert.NotEqual(t, card.ID, s.currentCard().ID, "the removed entry is not served")

	discards := s.discards()
	require.Len(t, discards, 1)
	response := s.post("/study/discards/"+discards[0].ID+"/undo", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, response.Code)

	restored := s.dayPlan("de", "2026-11-26")
	entry := planItemForLemma(t, restored, card.CanonicalLemma)
	assert.True(t, entry.RemovedAt.IsZero(), "same-day undo clears removed_at")
	assert.Empty(t, entry.RemovedReason)
	assert.True(t, entry.Active())
	assert.Equal(t, plan.Items[0].Position, entry.Position, "the entry is restored in its place")
	assert.Equal(t, 2, restored.Remaining())
	assert.Equal(t, 2, todayRemaining(t, s.page()), "N left returns")
	assert.Equal(t, card.ID, s.currentCard().ID, "the restored entry is served again")
}

func TestStudyPlanDiscardUndoneNextDayLeavesOldPlanUnchanged(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	_ = s.twoReviewPlan()
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	discards := s.discards()
	require.Len(t, discards, 1)
	removed := planItemForLemma(t, s.dayPlan("de", "2026-11-26"), card.CanonicalLemma)
	require.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)

	// The next Study day: the old plan is history and the Undo must not restore
	// its entry.
	s.clock.Set(berlinTime(t, 27, 9))
	response := s.post("/study/discards/"+discards[0].ID+"/undo", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, response.Code)

	oldDay := s.dayPlan("de", "2026-11-26")
	stillRemoved := planItemForLemma(t, oldDay, card.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, stillRemoved.RemovedReason)
	assert.False(t, stillRemoved.RemovedAt.IsZero())
	assert.Equal(t, 1, oldDay.Remaining())
	assert.Empty(t, s.discards(), "the undo itself lifts the discard")
}

func TestStudyPlanWrongWordReportRemovesEntryAndDropsNLeft(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	_ = s.twoReviewPlan()
	card := s.currentCard()

	response := s.report(card, "wrong_word", "wrong word")
	require.Equal(t, http.StatusSeeOther, response.Code)

	stored := s.dayPlan("de", "2026-11-26")
	removed := planItemForLemma(t, stored, card.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedHeld, removed.RemovedReason)
	assert.False(t, removed.RemovedAt.IsZero())
	assert.Equal(t, 1, stored.Remaining())
	assert.Equal(t, 1, todayRemaining(t, s.page()))
	assert.NotEqual(t, card.ID, s.currentCard().ID)
}

func TestStudyPlanUnsuitableContextReportRemovesEntryOnEveryMaterial(t *testing.T) {
	t.Parallel()
	t.Run("introducing material", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		_ = s.twoReviewPlan()
		card := s.currentCard()

		response := s.report(card, "unsuitable_context", "bad sentence")
		require.Equal(t, http.StatusSeeOther, response.Code)

		stored := s.dayPlan("de", "2026-11-26")
		removed := planItemForLemma(t, stored, card.CanonicalLemma)
		assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, removed.RemovedReason)
		assert.False(t, removed.RemovedAt.IsZero())
		assert.Equal(t, 1, stored.Remaining())
		assert.Equal(t, 1, todayRemaining(t, s.page()))
		assert.NotEqual(t, card.ID, s.currentCard().ID)
	})

	t.Run("review context leaves no active plan entry", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		word := s.matureHaus()
		context := s.seedReviewContext(word)
		s.makeReviewDue(word.ID)
		s.page()
		card := s.currentCard()
		require.Equal(t, word.ID, card.ID)

		form := s.reportForm(card, "unsuitable_context", "bad context")
		form.Set("context_kind", string(domain.ReviewContextReview))
		form.Set("context_id", context.ID)
		response := s.post("/study/reports", form)
		require.Equal(t, http.StatusSeeOther, response.Code)

		stored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		entry := planItemForLemma(t, stored, card.CanonicalLemma)
		assert.False(t, entry.Active(), "the suppressed entry leaves the plan")
		assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, entry.RemovedReason)
		assert.Equal(t, 0, stored.Remaining(), "the report does not strand N left")
		assert.True(t, stored.Finished())
		reported := s.progressByID(word.ID)
		assert.Equal(t, word.MaterialID, reported.MaterialID, "the Study material is unaffected")
		assert.False(t, reported.Reintroducing, "nothing is re-introduced")
		finished := getAs(t, s.h, "/de/study", s.cookies)
		require.Equal(t, http.StatusSeeOther, finished.Code, "Today with nothing left returns to the overview")
		assert.Equal(t, "/study", finished.Header().Get("Location"))
	})
}

func TestStudyPlanCorrectionWithdrawalRemovesEntryAndDropsNLeft(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	_ = s.twoReviewPlan()
	card := s.currentCard()

	require.NoError(t, s.store.SetStudyWordWithdrawn(s.ctx, s.owner.ID, card.ID, true, s.clock.Now()))
	stored := s.dayPlan("de", "2026-11-26")
	removed := planItemForLemma(t, stored, card.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedWithdrawn, removed.RemovedReason)
	assert.False(t, removed.RemovedAt.IsZero())
	assert.Equal(t, 1, stored.Remaining())
	assert.Equal(t, 1, todayRemaining(t, s.page()))
	assert.NotEqual(t, card.ID, s.currentCard().ID)
}
