//go:build integration

package webapp

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newOneWordPlanHarness prepares one German new word and opens its planned
// card, so the day's plan holds exactly that entry.
func newOneWordPlanHarness(t *testing.T) (*studyHarness, domain.StudyProgress) {
	t.Helper()
	s := newStudyHarness(t)
	s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	opened := getAs(t, s.h, "/de/study", s.cookies)
	require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
	s.prepare("de")
	s.clearTodayPlan()
	card := s.currentCard()
	require.Equal(t, "haus", card.CanonicalLemma)
	require.Equal(t, 1, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Remaining())
	return s, card
}

// completionOverview follows a completion redirect and returns the overview's
// unescaped body.
func completionOverview(t *testing.T, s *studyHarness, location string) string {
	t.Helper()
	overview := getAs(t, s.h, location, s.cookies)
	require.Equal(t, http.StatusOK, overview.Code)
	return html.UnescapeString(overview.Body.String())
}

var finishedContinueLinkPattern = regexp.MustCompile(`(?s)<p id="study-finished-continue"[^>]*>.*?href="([^"]+)"`)

// followFinishedReceiptLink asserts a finished receipt-only Today page offers
// the link to the overview's completion message and follows the rendered link.
func followFinishedReceiptLink(t *testing.T, s *studyHarness, page string) {
	t.Helper()
	match := finishedContinueLinkPattern.FindStringSubmatch(page)
	require.Len(t, match, 2, "the finished receipt-only Today page offers a link to the overview")
	require.Contains(t, page, "Back to Study overview")
	location := html.UnescapeString(match[1])
	require.Equal(t, "/study?finished=today&language=de", location)
	overview := completionOverview(t, s, location)
	assert.Contains(t, overview, `id="study-completion-notice"`)
	assert.Contains(t, overview, "German: today's study is complete.")
}

func TestStudyFinishingAnswersLandOnOverviewWithCompletionMessage(t *testing.T) {
	t.Parallel()
	t.Run("recognition grade", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		s.twoReviewsDue()

		first := s.gradePlanCard(s.page())
		require.Equal(t, http.StatusSeeOther, first.Code)
		assert.Equal(t, "/de/study", first.Header().Get("Location"), "a non-final answer stays on Today")

		second := s.gradePlanCard(s.page())
		require.Equal(t, http.StatusSeeOther, second.Code)
		assert.Equal(t, "/study?finished=today&language=de", second.Header().Get("Location"))
		overview := completionOverview(t, s, second.Header().Get("Location"))
		assert.Contains(t, overview, `id="study-completion-notice"`)
		assert.Contains(t, overview, "German: today's study is complete.")

		reopened := getAs(t, s.h, "/de/study", s.cookies)
		require.Equal(t, http.StatusSeeOther, reopened.Code)
		assert.Equal(t, "/study", reopened.Header().Get("Location"), "reopening a finished plan is silent")
		silent := getAs(t, s.h, "/study", s.cookies).Body.String()
		assert.NotContains(t, silent, `id="study-completion-notice"`)
	})

	t.Run("Already known", func(t *testing.T) {
		t.Parallel()
		s, card := newOneWordPlanHarness(t)
		location := s.answer("/study/already-known", card, url.Values{})
		require.Equal(t, "/study?finished=today&language=de", location)
		overview := completionOverview(t, s, location)
		assert.Contains(t, overview, "German: today's study is complete.")
	})

	t.Run("Production grade", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		s.seedProductionWords("haus")
		page := s.page()
		require.Contains(t, page, `id="study-production-heading"`)
		response := s.post("/study/production/grades", productionGradeForm(t, page, "got-it"))
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Equal(t, "/study?finished=today&language=de", response.Header().Get("Location"))
		overview := completionOverview(t, s, response.Header().Get("Location"))
		assert.Contains(t, overview, "German: today's study is complete.")
	})

	t.Run("Again on the last entry stays on Today", func(t *testing.T) {
		t.Parallel()
		s, card := newOneWordPlanHarness(t)
		location := s.answer("/study/grades", card, url.Values{"grade": {"again"}})
		assert.Equal(t, "/de/study", location, "Again leaves the last entry incomplete")
		assert.False(t, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Finished())
	})

	t.Run("a non-final Already known stays on Today", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		s.page()
		card := s.currentCard()
		location := s.answer("/study/already-known", card, url.Values{})
		assert.Equal(t, "/de/study", location)
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		assert.False(t, plan.Finished())
		assert.Equal(t, 1, plan.Remaining())
	})

	t.Run("a non-final Production grade stays on Today", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus", "buch"}, map[string]float64{"haus": 4.2, "buch": 4.2})
		s.seedProductionWords("haus", "buch")
		page := s.page()
		require.Contains(t, page, `id="study-production-heading"`)
		response := s.post("/study/production/grades", productionGradeForm(t, page, "got-it"))
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.False(t, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Finished())
	})
}

func TestStudyEndSessionReturnsToOverviewSilently(t *testing.T) {
	t.Parallel()
	s, _ := newOneWordPlanHarness(t)
	page := s.page()
	assert.Contains(t, page, `class="study-session-header__end" href="/study"`, "End session is a plain link to the overview")

	overview := getAs(t, s.h, "/study", s.cookies)
	require.Equal(t, http.StatusOK, overview.Code)
	body := html.UnescapeString(overview.Body.String())
	assert.NotContains(t, body, `id="study-completion-notice"`, "ending early is not a completion")
	assert.NotContains(t, body, "today's study is complete.")
	assert.Equal(t, 1, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Remaining(), "End session changes no plan entry")
}

func TestStudyOpeningFinishedPlanRedirectsSilently(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.take()
	s.gradeAll()
	require.True(t, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Finished())

	for name, target := range map[string]string{
		"plain Today":       "/de/study",
		"naked receipt":     "/de/study?reported=",
		"stale report":      "/de/study?reported=00000000-0000-4000-8000-000000000000",
		"stale discard":     "/de/study?discarded=00000000-0000-4000-8000-000000000000",
		"stale choice undo": "/de/study?production-undo=stale",
		"stale no words":    "/de/study?no-new-words-today=1",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			response := getAs(t, s.h, target, s.cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/study", response.Header().Get("Location"))
		})
	}
	overview := getAs(t, s.h, "/study", s.cookies).Body.String()
	assert.NotContains(t, overview, `id="study-completion-notice"`, "opening a finished plan adds no message")
}

func TestStudyFinishedReceiptsRenderBeforeTheOverviewRedirect(t *testing.T) {
	t.Parallel()
	t.Run("a discard's Undo offer renders on the empty plan", func(t *testing.T) {
		t.Parallel()
		s, card := newOneWordPlanHarness(t)
		response := s.post("/study/discards", s.discardForm(card))
		require.Equal(t, http.StatusSeeOther, response.Code)
		location := response.Header().Get("Location")
		require.True(t, strings.HasPrefix(location, "/de/study?discarded="), location)
		page := getAs(t, s.h, location, s.cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.Contains(t, page.Body.String(), `id="study-discarded"`, "the Undo offer renders before the empty-plan redirect")
		assert.Contains(t, page.Body.String(), `id="study-discarded-undo"`)
		assert.NotContains(t, page.Body.String(), `id="study-finished"`)
		followFinishedReceiptLink(t, s, page.Body.String())
	})

	t.Run("an unsuitable-context report shows its card, then Next completes", func(t *testing.T) {
		t.Parallel()
		s, card := newOneWordPlanHarness(t)
		response := s.report(card, "unsuitable_context", "not this sentence")
		require.Equal(t, http.StatusSeeOther, response.Code)
		location := response.Header().Get("Location")
		require.True(t, strings.HasPrefix(location, "/de/study?reported="), location)
		page := getAs(t, s.h, location, s.cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.Contains(t, page.Body.String(), `id="study-reported"`, "the reported card renders before the empty-plan redirect")
		assert.Contains(t, page.Body.String(), `id="study-reported-next"`)
		assert.NotContains(t, page.Body.String(), `id="study-finished-continue"`, "a focused card page keeps its Next completion path")

		reports := s.unsuitableReports()
		require.Len(t, reports, 1)
		next := s.post("/study/reports/"+reports[0].ID+"/next", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, next.Code)
		require.Equal(t, "/study?finished=today&language=de", next.Header().Get("Location"), "moving on from the receipt names completion")
		assert.Contains(t, completionOverview(t, s, next.Header().Get("Location")), "German: today's study is complete.")
	})

	t.Run("a wrong-word report with no receipt completes at once", func(t *testing.T) {
		t.Parallel()
		s, card := newOneWordPlanHarness(t)
		response := s.report(card, "wrong_word", "wrong word")
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Equal(t, "/study?finished=today&language=de", response.Header().Get("Location"))
		assert.Contains(t, completionOverview(t, s, response.Header().Get("Location")), "German: today's study is complete.")
	})

	t.Run("a Production choice Undo renders on the empty plan", func(t *testing.T) {
		t.Parallel()
		s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
		word := s.seedProductionWords("haus")["haus"]
		page := s.page()
		require.Contains(t, page, `id="study-production-heading"`)
		response := s.post("/study/production/choices", url.Values{
			"language": {"de"}, "progress": {word.ID}, "choice": {"exclude"}, "source": {"production"},
		})
		require.Equal(t, http.StatusSeeOther, response.Code)
		location := response.Header().Get("Location")
		require.Contains(t, location, "production-undo=")
		undoPage := getAs(t, s.h, location, s.cookies)
		require.Equal(t, http.StatusOK, undoPage.Code)
		assert.Contains(t, undoPage.Body.String(), `id="study-production-choice-undo"`)
		assert.NotContains(t, undoPage.Body.String(), `id="study-finished"`)
		followFinishedReceiptLink(t, s, undoPage.Body.String())

		stale := getAs(t, s.h, "/de/study?production-undo=stale", s.cookies)
		require.Equal(t, http.StatusSeeOther, stale.Code)
		assert.Equal(t, "/study", stale.Header().Get("Location"))
	})

	t.Run("setting No new words today keeps its Undo reachable", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
		opened := getAs(t, s.h, "/de/study", s.cookies)
		require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
		s.prepare("de")
		s.clearTodayPlan()
		require.NoError(t, s.planner.PlanDayRollover(s.ctx))
		require.Equal(t, 1, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Remaining())

		response := s.post("/study/no-new-words-today", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study?no-new-words-today=1", response.Header().Get("Location"))
		require.True(t, s.dayPlan("de", domain.StudyDay(s.clock.Now())).Finished(), "the setting emptied the plan")

		page := getAs(t, s.h, response.Header().Get("Location"), s.cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.Contains(t, page.Body.String(), `action="/study/no-new-words-today/undo"`, "the Undo stays reachable")
		assert.Contains(t, page.Body.String(), "Undo No new words today")
		assert.NotContains(t, page.Body.String(), `id="study-finished"`)
		followFinishedReceiptLink(t, s, page.Body.String())

		plain := getAs(t, s.h, "/de/study", s.cookies)
		require.Equal(t, http.StatusSeeOther, plain.Code)
		assert.Equal(t, "/study", plain.Header().Get("Location"), "opening Today later is silent")
	})
}
