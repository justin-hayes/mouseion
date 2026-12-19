//go:build integration

package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) report(card domain.StudyProgress, kind, note string) *httptest.ResponseRecorder {
	s.t.Helper()
	return s.post("/study/reports", s.reportForm(card, kind, note))
}

// reportForm is the form a card's Report control submits.
func (s *studyHarness) reportForm(card domain.StudyProgress, kind, note string) url.Values {
	return s.withPlanFields(url.Values{
		"language": {"de"}, "progress": {card.ID}, "reps": {strconv.FormatInt(card.Memory.Reps, 10)},
		"material": {card.MaterialID}, "kind": {kind}, "note": {note},
	}, card)
}

func (s *studyHarness) openReports() []domain.StudyReport {
	s.t.Helper()
	reports, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportWrongWord)
	require.NoError(s.t, err)
	return reports
}

// twoReviewsDue introduces both words, answers them Got it and moves to the
// next Study day, when both reviews are due.
func (s *studyHarness) twoReviewsDue() {
	s.t.Helper()
	s.clock.Set(berlinTime(s.t, 25, 22))
	s.introduceAllGotIt()
	s.clock.Set(berlinTime(s.t, 26, 9))
	require.Equal(s.t, 2, s.today().Remaining)
}

func TestStudyReportingADueWordHoldsItWithoutGradingAndAdvances(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	card := s.currentCard()
	before := s.reviewLog(card.ID)

	response := s.report(card, "wrong_word", "  kam … umhin  ")
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"), "the learner goes on to the next card")

	reports := s.openReports()
	require.Len(t, reports, 1)
	assert.Equal(t, card.ID, reports[0].ProgressID)
	assert.Equal(t, "kam … umhin", reports[0].Note)
	held := s.progressByID(card.ID)
	assert.True(t, held.Held)
	assert.Equal(t, card.Memory.Reps, held.Memory.Reps, "the review is not graded")
	assert.True(t, card.Memory.Due.Equal(held.Memory.Due), "and the schedule does not move")
	assert.Len(t, s.reviewLog(card.ID), len(before), "no review-log row is written")

	assert.Equal(t, 1, s.today().Remaining, "a held word is not in the finish line")
	assert.NotEqual(t, card.ID, s.currentCard().ID, "the next card is the other word")
	page := s.page()
	assert.Contains(t, page, "1 review left today.")
	details := s.detailsPage("de")
	assert.Contains(t, details, "1 word is held because you reported it.")

	// The other word is answered: Today finishes with the held word
	// outstanding, and the finished Study page redirects silently to the
	// overview even though a word is held (ADR 0195 §1).
	s.grade(s.currentCard(), "got-it")
	assert.True(t, s.today().Finished)
	finished := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusSeeOther, finished.Code, "the held word does not keep a finished Today open")
	assert.Equal(t, "/study", finished.Header().Get("Location"))
	assert.NotContains(t, getAs(t, s.h, "/study", s.cookies).Body.String(), "1 word is held because you reported it.")

	// Reporting the same card again, or after the word is held, yields one report.
	require.Equal(t, http.StatusSeeOther, s.report(card, "wrong_word", "again").Code)
	assert.Len(t, s.openReports(), 1)
}

// TestStudyReportNextAfterRolloverFallsBackToToday holds that Next after
// 05:00, when the new Study day's plan has not been made yet, retires the
// report and returns to Today instead of failing; the following GET makes and
// serves the new day (ADR 0195 §1).
func TestStudyReportNextAfterRolloverFallsBackToToday(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.report(card, "unsuitable_context", "not this sentence").Code)
	reports := s.unsuitableReports()
	require.Len(t, reports, 1)

	// 05:01 on the next Study day: the new day's plan does not exist yet.
	s.clock.Set(berlinTime(t, 27, 5).Add(time.Minute))
	_, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, "de", domain.StudyDay(s.clock.Now()))
	require.ErrorIs(t, err, domain.ErrNotFound, "no plan exists for the new Study day yet")

	next := s.post("/study/reports/"+reports[0].ID+"/next", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, next.Code)
	assert.Equal(t, "/de/study", next.Header().Get("Location"), "a missing new-day plan falls back to Today rather than a server error")
	ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, reports[0].ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndRetired, ended.EndReason, "the report still retires")

	opened := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, opened.Code)
	assert.Contains(t, opened.Body.String(), "Show answer", "the new day's plan is made and serves its card")
	plan, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, "de", domain.StudyDay(s.clock.Now()))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDay(s.clock.Now()), plan.StudyDay)
}

func (s *studyHarness) dismiss(report domain.StudyReport) *httptest.ResponseRecorder {
	s.t.Helper()
	return s.post("/study/reports/"+report.ID+"/dismiss", url.Values{"language": {"de"}})
}

func TestStudyDismissingAReportReleasesTheWordLaterByTheTimeItWasHeld(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.report(card, "wrong_word", "").Code)
	report := s.openReports()[0]
	logs := len(s.reviewLog(card.ID))
	materialBefore, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, card.MaterialID)
	require.NoError(t, err)

	held := 30 * time.Hour
	s.clock.Set(report.CreatedAt.Add(held))
	response := s.dismiss(report)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?finished=reports&language=de", response.Header().Get("Location"),
		"dismissing the last open report lands on the overview with the completion message")
	overview := completionOverview(t, s, response.Header().Get("Location"))
	assert.Contains(t, overview, `id="study-completion-notice"`)
	assert.Contains(t, overview, "German: no reported words left.")

	assert.Empty(t, s.openReports(), "the entry leaves Reported words")
	ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, report.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndDismissed, ended.EndReason)
	word := s.progressByID(card.ID)
	assert.False(t, word.Held)
	assert.True(t, card.Memory.Due.Add(held).Equal(word.Memory.Due), "due moved from %v by %v, got %v", card.Memory.Due, held, word.Memory.Due)
	assert.Equal(t, card.Memory.Reps, word.Memory.Reps)
	assert.InDelta(t, card.Memory.Stability, word.Memory.Stability, 0)
	assert.Equal(t, card.Memory.State, word.Memory.State)
	assert.Equal(t, card.MaterialID, word.MaterialID, "the material is unchanged")
	assert.Equal(t, card.LearnedMeaning, word.LearnedMeaning, "the Learned meaning is unchanged")
	unchanged, shifted := card.Memory, word.Memory
	unchanged.Due, shifted.Due = time.Time{}, time.Time{}
	assert.Equal(t, unchanged, shifted, "the FSRS state is otherwise unchanged")
	assert.Len(t, s.reviewLog(card.ID), logs, "no review-log row is written")
	materialAfter, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, card.MaterialID)
	require.NoError(t, err)
	assert.Equal(t, materialBefore, materialAfter)

	// A second tap on the same entry changes nothing and carries no
	// completion message.
	again := s.dismiss(report)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, "/de/study/reports", again.Header().Get("Location"))
	assert.True(t, card.Memory.Due.Add(held).Equal(s.progressByID(card.ID).Memory.Due))
}

// TestStudyDismissingAReportLeavesReportedWordsWhileAnotherRemains holds that
// a dismissal returns to Reported words while another Wrong-word report is
// still open, and reaches the overview only on the last one (ADR 0195 §1).
func TestStudyDismissingAReportLeavesReportedWordsWhileAnotherRemains(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	firstCard := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.report(firstCard, "wrong_word", "").Code)
	secondCard := s.currentCard()
	require.NotEqual(t, firstCard.ID, secondCard.ID)
	require.Equal(t, http.StatusSeeOther, s.report(secondCard, "wrong_word", "").Code)
	reports := s.openReports()
	require.Len(t, reports, 2)

	first := s.dismiss(reports[0])
	require.Equal(t, http.StatusSeeOther, first.Code)
	assert.Equal(t, "/de/study/reports", first.Header().Get("Location"), "another report remains open")
	assert.Len(t, s.openReports(), 1)

	second := s.dismiss(reports[1])
	require.Equal(t, http.StatusSeeOther, second.Code)
	assert.Equal(t, "/study?finished=reports&language=de", second.Header().Get("Location"))
	overview := completionOverview(t, s, second.Header().Get("Location"))
	assert.Contains(t, overview, `id="study-completion-notice"`)
	assert.Contains(t, overview, "German: no reported words left.")
	assert.Empty(t, s.openReports())
}
