//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const runField = `name="run" value="1"`

// runPost is post with the run a Today form carries.
func (s *studyHarness) runPost(path string, form url.Values) string {
	s.t.Helper()
	form.Set("run", "1")
	response := s.post(path, form)
	require.Equal(s.t, http.StatusSeeOther, response.Code)
	return response.Header().Get("Location")
}

func (s *studyHarness) startAll() string {
	s.t.Helper()
	response := s.post("/study/run", url.Values{})
	require.Equal(s.t, http.StatusSeeOther, response.Code)
	return response.Header().Get("Location")
}

// withItalianReview is German with its batch on offer and Italian with one
// review due, so both have work left. The clock is the Study day after.
func withItalianReview(t *testing.T) *studyHarness {
	t.Helper()
	s := newStudyHarness(t)
	s.prepared()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.seedWord("it", "casa", "review", berlinTime(t, 26, 8, 0), nil)
	return s
}

func (s *studyHarness) overview() string {
	s.t.Helper()
	return getAs(s.t, s.h, "/study", s.cookies).Body.String()
}

func TestStudyRunGoesThroughTheLanguagesInPriorityOrder(t *testing.T) {
	t.Parallel()
	s := withItalianReview(t)
	assert.Contains(t, s.overview(), `id="study-run-start"`)
	assert.Equal(t, "/de/study?run=1", s.startAll(), "German is first in the order and has its batch on offer")

	page := getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()
	assert.Contains(t, page, "Start all: German, then Italian")
	assert.Contains(t, page, "Learn these words")

	location := s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	assert.Equal(t, "/de/study?run=1", location)
	handoff := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, handoff, "German done")
	assert.Contains(t, handoff, "Next: Italian, 1 due")
	assert.Contains(t, handoff, `href="/study/run/continue?from=de"`, "Continue goes through the run's entry point")
	assert.Contains(t, handoff, ">Continue to Italian</a>", "Continue names the language it goes to")
	assert.Contains(t, handoff, `id="study-run-handoff-heading" tabindex="-1" autofocus aria-describedby="study-run-next"`, "the handoff takes focus and is described by the next language")
	assert.Contains(t, handoff, `id="study-run-stop"`)
	assert.NotContains(t, handoff, `id="study-run-stay"`, "the handoff ends the turn without leaving to a card")

	plain := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, plain, `id="study-finished"`, "outside a run the finished Today is as it was")
	assert.NotContains(t, plain, "study-run-handoff")
}

func TestStudyRunEndsWhenNothingIsLeftAndStartAllIsHidden(t *testing.T) {
	t.Parallel()
	s := withItalianReview(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	s.exec(`UPDATE study_progress SET due=$2 WHERE owner_id=$1 AND language='it'`, s.owner.ID, berlinTime(t, 27, 9, 0))

	done := getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()
	assert.Contains(t, done, "All done for today")
	assert.Contains(t, done, `href="/study"`)
	assert.Contains(t, done, "the run has no more turns", "it claims nothing about languages outside the run")
	assert.NotContains(t, done, "Next:")

	assert.NotContains(t, s.overview(), `id="study-run-start"`, "no language has work left")
	assert.Equal(t, "/study/run/done", s.startAll())
	page := getAs(t, s.h, "/study/run/done", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "All done for today")
}

func TestStudyRunLeavesOutPausedLanguagesAndThoseDoneOutsideTheRun(t *testing.T) {
	t.Parallel()
	s := withItalianReview(t)
	s.post("/study/status", url.Values{"language": {"de"}, "status": {"paused"}})
	assert.Equal(t, "/it/study?run=1", s.startAll(), "a Paused language has no turn")

	s.post("/study/status", url.Values{"language": {"de"}, "status": {"acquiring"}})
	s.post("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	assert.Equal(t, "/it/study?run=1", s.startAll(), "German was finished outside the run, so it starts at Italian")
}

func TestStudyRunMaintainingTurnEndsAfterItsReviews(t *testing.T) {
	t.Parallel()
	s := withItalianReview(t)
	s.post("/study/status", url.Values{"language": {"de"}, "status": {"maintaining"}})
	assert.Equal(t, "/it/study?run=1", s.startAll(), "Maintaining offers no batch, so German has no work left")
	s.post("/study/status", url.Values{"language": {"it"}, "status": {"maintaining"}})
	s.exec(`UPDATE study_progress SET due=$2 WHERE owner_id=$1 AND language='it'`, s.owner.ID, berlinTime(t, 27, 9, 0))
	assert.Equal(t, "/study/run/done", s.startAll(), "a status change applies at the next step")
}

func TestStudyRunIsKeptByEveryTodayForm(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	assert.Contains(t, getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String(), runField, "the Take form carries the run")
	assert.Equal(t, "/de/study?run=1", s.runPost("/study/batches/take", url.Values{"language": {"de"}}))

	card := s.currentCard()
	assert.Contains(t, getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String(), runField, "Show answer carries the run")
	answer := getAs(t, s.h, "/de/study?run=1&answer=1", s.cookies).Body.String()
	assert.GreaterOrEqual(t, strings.Count(answer, runField), 4, "Again, Got it, Already known and Report carry the run")
	assert.NotContains(t, getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String(), runField, "a plain Today carries none")

	reps := strconv.FormatInt(card.Memory.Reps, 10)
	assert.Equal(t, "/de/study?run=1", s.runPost("/study/grades", url.Values{"language": {"de"}, "progress": {card.ID}, "reps": {reps}, "grade": {"got-it"}}))
	assert.Equal(t, "/de/study?run=1", s.runPost("/study/grades", url.Values{"language": {"de"}, "progress": {card.ID}, "reps": {reps}, "grade": {"got-it"}}), "a stale grade keeps it too")

	card = s.currentCard()
	reps = strconv.FormatInt(card.Memory.Reps, 10)
	assert.Equal(t, "/de/study?run=1&batch=done", s.runPost("/study/already-known", url.Values{"language": {"de"}, "progress": {card.ID}, "reps": {reps}}), "the batch summary keeps the run")
}

func TestStudyRunIsKeptThroughReportsUndoAndNext(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	card := s.currentCard()

	form := s.reportForm(card, "unsuitable_context", "")
	location := s.runPost("/study/reports", form)
	report := s.unsuitableReports()[0]
	assert.Equal(t, "/de/study?run=1&reported="+report.ID, location)
	reported := getAs(t, s.h, location, s.cookies).Body.String()
	assert.GreaterOrEqual(t, strings.Count(reported, runField), 2, "Undo and Next carry the run")

	assert.Equal(t, "/de/study?run=1&answer=1", s.runPost("/study/reports/"+report.ID+"/undo", url.Values{"language": {"de"}}))
	s.report(s.currentCard(), "unsuitable_context", "")
	report = s.unsuitableReports()[0]
	assert.Equal(t, "/de/study?run=1", s.runPost("/study/reports/"+report.ID+"/next", url.Values{"language": {"de"}}))

	wrong := s.reportForm(s.currentCard(), "wrong_word", "")
	assert.Equal(t, "/de/study?run=1", s.runPost("/study/reports", wrong))
}

func TestStudyRunIsKeptByARefusedTake(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.setStatus(domain.StudyStatusMaintaining)
	require.Equal(t, "/de/study?run=1&take=refused", s.runPost("/study/batches/take", url.Values{"language": {"de"}}))
}

func TestStudyRunDropsInvalidParameters(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	for _, query := range []string{"run=2", "run=", "run=true", "run=1x"} {
		t.Run(query, func(t *testing.T) {
			page := getAs(t, s.h, "/de/study?"+query, s.cookies).Body.String()
			require.NotContains(t, page, `id="study-run"`)
			require.NotContains(t, page, runField)
		})
	}
	t.Run("a forged run on a post", func(t *testing.T) {
		// Only run=1 is a run.
		response := s.post("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}, "run": {"nope"}})
		require.Equal(t, "/de/study", response.Header().Get("Location"))
	})
}

func TestStudyRunLeavesLanguagesStudyDoesNotServe(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "la")
	s.seedWord("la", "domus", "review", berlinTime(t, 25, 8, 0), nil)
	page := getAs(t, s.h, "/la/study?run=1", s.cookies).Body.String()
	assert.NotContains(t, page, `id="study-run"`, "a language Study does not serve has no run")
	assert.NotContains(t, page, runField)
}

func TestStudyRunHasWorkLeftWhileTakenWordsAreNotIntroduced(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.runPost("/study/batches/take", url.Values{"language": {"de"}})
	assert.Equal(t, "/de/study?run=1", s.startAll(), "words taken and not yet introduced are work Today still shows")
	assert.NotContains(t, getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String(), "study-run-handoff")
}

func TestStudyRunStatusChangeAppliesAtTheNextStep(t *testing.T) {
	t.Parallel()
	s := withItalianReview(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	assert.Contains(t, getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String(), "Next: Italian")
	s.post("/study/status", url.Values{"language": {"it"}, "status": {"paused"}})
	assert.Contains(t, getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String(), "All done for today")
}

func TestStudyRunTurnEndsAfterReviewsWhenMaintainingAndAfterTheBatchWhenAcquiring(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	s.post("/study/status", url.Values{"language": {"de"}, "status": {"maintaining"}})
	assert.NotContains(t, getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String(), "study-run-handoff", "reviews are due")
	s.gradeAll()
	assert.Contains(t, getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String(), "study-run-handoff", "Maintaining ends after its reviews")

	s.post("/study/status", url.Values{"language": {"de"}, "status": {"acquiring"}})
	s.clock.Set(berlinTime(t, 27, 9, 0))
	s.gradeAll()
	page := getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()
	if strings.Contains(page, "Learn these words") {
		s.runPost("/study/batches/take", url.Values{"language": {"de"}})
		s.gradeAll()
		page = getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()
	}
	assert.Contains(t, page, "study-run-handoff", "Acquiring ends once its batches are taken")
}

// withThreeLanguages is German with its batch on offer, and Greek and Italian
// with one review due each: three languages with work left, in that order.
func withThreeLanguages(t *testing.T) *studyHarness {
	t.Helper()
	s := withItalianReview(t)
	s.seedWord("el", "σπίτι", "review", berlinTime(t, 26, 8, 0), nil)
	return s
}

// TestStudyRunIgnoresSkipOnToday shows a Today address that still carries
// skip= values is the Today without them: nothing is passed over, nothing is
// kept in the page.
func TestStudyRunIgnoresSkipOnToday(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	plain := getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()

	t.Run("a skip of a language with work left", func(t *testing.T) {
		page := getAs(t, s.h, "/de/study?run=1&skip=it", s.cookies).Body.String()
		require.NotContains(t, page, `name="skip"`)
		require.NotContains(t, page, "study-run-skip", "the handoff has no Skip button")
		assert.Contains(t, page, "Next: Greek", "Italian is not passed over")
		require.Equal(t, plain, page, "the skip behaves as if it were absent")
	})
	t.Run("the language shown, an unknown language and an empty value", func(t *testing.T) {
		page := getAs(t, s.h, "/de/study?run=1&skip=de&skip=zz&skip=", s.cookies).Body.String()
		require.NotContains(t, page, `name="skip"`)
		require.NotContains(t, page, "study-run-skip", "the handoff has no Skip button")
		require.Equal(t, plain, page, "none is kept")
	})
}

func TestStudyRunDoneShowsNoSkippedList(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	s.exec(`UPDATE study_progress SET due=$2 WHERE owner_id=$1 AND language IN ('el', 'it')`, s.owner.ID, berlinTime(t, 27, 9, 0))

	t.Run("on Today", func(t *testing.T) {
		done := getAs(t, s.h, "/de/study?run=1&skip=it&skip=el", s.cookies).Body.String()
		require.Contains(t, done, "All done for today")
		assert.NotContains(t, done, `id="study-run-skipped"`)
	})
	t.Run("at its own address", func(t *testing.T) {
		page := getAs(t, s.h, "/study/run/done?skip=it&skip=el", s.cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.Contains(t, page.Body.String(), "All done for today")
		assert.NotContains(t, page.Body.String(), `id="study-run-skipped"`)
	})
}

func TestStudyRunContinueReevaluatesFromTheCurrentState(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	handoff := getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()
	require.Contains(t, handoff, "Next: Greek")

	t.Run("a status changed after the handoff", func(t *testing.T) {
		s.post("/study/status", url.Values{"language": {"el"}, "status": {"paused"}})
		response := getAs(t, s.h, "/study/run/continue?from=de", s.cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Equal(t, "/it/study?run=1", response.Header().Get("Location"), "Greek is Paused now, so Continue goes to Italian")
	})
	t.Run("a skip changes nothing", func(t *testing.T) {
		without := getAs(t, s.h, "/study/run/continue?from=de", s.cookies)
		require.Equal(t, http.StatusSeeOther, without.Code)
		with := getAs(t, s.h, "/study/run/continue?from=de&skip=it", s.cookies)
		require.Equal(t, http.StatusSeeOther, with.Code)
		require.Equal(t, without.Header().Get("Location"), with.Header().Get("Location"), "a skip behaves as if it were absent")
		require.Equal(t, "/it/study?run=1", with.Header().Get("Location"))
	})
	t.Run("an unknown language", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, getAs(t, s.h, "/study/run/continue?from=zz", s.cookies).Code)
		require.Equal(t, http.StatusNotFound, getAs(t, s.h, "/study/run/continue", s.cookies).Code)
	})
}
