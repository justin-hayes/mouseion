//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/testutil"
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
	assert.Contains(t, page, "Start all: Deutsch, then Italiano")
	assert.Contains(t, page, "Take these words")

	location := s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	assert.Equal(t, "/de/study?run=1", location)
	handoff := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, handoff, "Deutsch done")
	assert.Contains(t, handoff, "Next: Italiano, 1 due")
	assert.Contains(t, handoff, `href="/study/run/continue?from=de"`, "Continue goes through the run's entry point")
	assert.Contains(t, handoff, ">Continue to Italiano</a>", "Continue names the language it goes to")
	assert.Contains(t, handoff, `id="study-run-handoff-heading" tabindex="-1" autofocus aria-describedby="study-run-next"`, "the handoff takes focus and is described by the next language")
	assert.Contains(t, handoff, `id="study-run-stop"`)
	assert.Contains(t, handoff, `id="study-run-stay" href="/de/study"`, "Stay for Fluency leaves the run")
	assert.NotContains(t, handoff, "Nothing is mature yet", "the handoff replaces Fluency")

	plain := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, plain, "Nothing is mature yet", "outside a run Today is as it was")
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
	assert.Equal(t, "/de/study?run=1", s.runPost("/study/already-known", url.Values{"language": {"de"}, "progress": {card.ID}, "reps": {reps}}))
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

func TestStudyRunIsKeptByARefusedTakeAndBoostRemove(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("boosted", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	_, status := s.boostBook(book)
	require.Equal(t, http.StatusSeeOther, status)
	boosts := s.boosts(book)
	require.Len(t, boosts, 1)
	t.Run("boost remove", func(t *testing.T) {
		require.Contains(t, getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String(), runField, "Remove carries the run")
		require.Equal(t, "/de/study?run=1&boost=removed", s.runPost("/study/boosts/"+boosts[0].ID+"/remove", url.Values{"language": {"de"}}))
	})
	t.Run("refused take", func(t *testing.T) {
		s.post("/study/status", url.Values{"language": {"de"}, "status": {"maintaining"}})
		require.Equal(t, "/de/study?run=1&take=refused", s.runPost("/study/batches/take", url.Values{"language": {"de"}}))
	})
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
	// Not parallel: cardpolicy.OverrideStudyForTest switches Study process-wide.
	t.Cleanup(cardpolicy.OverrideStudyForTest("la", false))
	s := newStudyHarness(t)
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
	assert.Contains(t, getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String(), "Next: Italiano")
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
	if strings.Contains(page, "Take these words") {
		s.runPost("/study/batches/take", url.Values{"language": {"de"}})
		s.gradeAll()
		page = getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()
	}
	assert.Contains(t, page, "study-run-handoff", "Acquiring ends once its batches are taken")
}

// withThreeLanguages is German with its batch on offer, and Italian and Greek
// with one review due each: three languages with work left, in that order.
func withThreeLanguages(t *testing.T) *studyHarness {
	t.Helper()
	s := withItalianReview(t)
	s.seedWord("el", "σπίτι", "review", berlinTime(t, 26, 8, 0), nil)
	return s
}

// skipHandoff is the Skip form's address on a handoff page: the form is a GET
// to the current Today with the run and the skips it would add.
func skipHandoff(t *testing.T, page string) string {
	t.Helper()
	form := regexp.MustCompile(`(?s)<form id="study-run-skip" method="get" action="([^"]+)">(.*?)</form>`).FindStringSubmatch(page)
	require.NotNil(t, form, "the handoff has a Skip form")
	query := url.Values{}
	for _, input := range regexp.MustCompile(`name="([^"]+)" value="([^"]*)"`).FindAllStringSubmatch(form[2], -1) {
		query.Add(input[1], input[2])
	}
	return form[1] + "?" + query.Encode()
}

func TestStudyRunSkipPassesOverTheNextLanguageAndSkipsBuildUp(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})

	handoff := getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()
	assert.Contains(t, handoff, "Next: Italiano")
	assert.Contains(t, handoff, `>Skip Italiano</button>`, "the Skip button names the language")
	skip := skipHandoff(t, handoff)
	assert.Equal(t, "/de/study?run=1&skip=it", skip)

	handoff = getAs(t, s.h, skip, s.cookies).Body.String()
	assert.Contains(t, handoff, "Next: ", "the run offers the language after the skipped one")
	assert.NotContains(t, handoff, "Next: Italiano")
	assert.Contains(t, handoff, "Next: Ελληνικά")
	assert.Contains(t, handoff, ">Skip Ελληνικά</button>")
	assert.Contains(t, handoff, `name="skip" value="it"`)
	continueTo := regexp.MustCompile(`id="study-run-continue" class="button" href="([^"]+)"`).FindStringSubmatch(handoff)
	require.NotNil(t, continueTo)
	assert.Equal(t, "/study/run/continue?from=de&amp;skip=it", continueTo[1], "Continue keeps the skips")

	skip = skipHandoff(t, handoff)
	assert.Equal(t, "/de/study?run=1&skip=it&skip=el", skip, "skips build up across handoffs")
	done := getAs(t, s.h, skip, s.cookies).Body.String()
	assert.Contains(t, done, "All done for today")
	assert.NotContains(t, done, "Next:")
}

func TestStudyRunAllDoneListsSkippedLanguagesLinkedOutsideTheRun(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	done := getAs(t, s.h, "/de/study?run=1&skip=it&skip=el", s.cookies).Body.String()
	require.Contains(t, done, `id="study-run-skipped"`)
	assert.Contains(t, done, `<a href="/it/study">Italiano</a>`, "each skipped language links to its Today, outside the run")
	assert.Contains(t, done, `<a href="/el/study">`)

	t.Run("the done page lists them", func(t *testing.T) {
		page := getAs(t, s.h, "/study/run/done?skip=it&skip=el", s.cookies)
		require.Equal(t, http.StatusOK, page.Code)
		require.Contains(t, page.Body.String(), `<a href="/it/study">Italiano</a>`)
	})
	t.Run("nothing skipped lists nothing", func(t *testing.T) {
		require.NotContains(t, getAs(t, s.h, "/study/run/done", s.cookies).Body.String(), "study-run-skipped")
	})
}

func TestStudyRunSkipsAreKeptByEveryTodayFormAndLastOnlyForTheRun(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	field := `name="skip" value="it"`
	t.Run("a Today form carries the skips", func(t *testing.T) {
		require.Contains(t, getAs(t, s.h, "/de/study?run=1&skip=it", s.cookies).Body.String(), field)
	})
	t.Run("Start all begins with none", func(t *testing.T) {
		require.Equal(t, "/de/study?run=1", s.startAll())
		response := s.post("/study/run", url.Values{"skip": {"de"}})
		require.Equal(t, "/de/study?run=1", response.Header().Get("Location"), "even when the request carries skips")
	})
	t.Run("a redirect keeps the skips", func(t *testing.T) {
		location := s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}, "skip": {"it"}})
		require.Equal(t, "/de/study?run=1&skip=it", location)
	})
}

func TestStudyRunDropsInvalidSkips(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	// Unknown, not studied (French) skips, and a repeat.
	page := getAs(t, s.h, "/de/study?run=1&skip=zz&skip=fr&skip=la&skip=it&skip=it&skip=", s.cookies).Body.String()
	assert.Equal(t, 1, strings.Count(page, `name="skip" value="it"`), "only it is kept, once")
	assert.Equal(t, 1, strings.Count(page, `name="skip" value="el"`), "el is the skip being added")
	for _, bad := range []string{"zz", "fr", "la"} {
		assert.NotContains(t, page, `name="skip" value="`+bad+`"`)
	}
	assert.Contains(t, page, "Next: Ελληνικά", "the valid skip still passes over Italian")

	location := s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}, "skip": {"zz", "it", "fr"}})
	assert.Equal(t, "/de/study?run=1&skip=it", location)
}

func TestStudyRunContinueReevaluatesFromTheCurrentState(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	handoff := getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()
	require.Contains(t, handoff, "Next: Italiano")

	t.Run("a status changed after the handoff", func(t *testing.T) {
		s.post("/study/status", url.Values{"language": {"it"}, "status": {"paused"}})
		response := getAs(t, s.h, "/study/run/continue?from=de", s.cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Equal(t, "/el/study?run=1", response.Header().Get("Location"), "Italian is Paused now, so Continue goes to Greek")
	})
	t.Run("skips are kept and a skip naming the language left is dropped", func(t *testing.T) {
		response := getAs(t, s.h, "/study/run/continue?from=de&skip=el&skip=de", s.cookies)
		require.Equal(t, "/study/run/done?skip=el", response.Header().Get("Location"))
	})
	t.Run("an unknown language", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, getAs(t, s.h, "/study/run/continue?from=zz", s.cookies).Code)
		require.Equal(t, http.StatusNotFound, getAs(t, s.h, "/study/run/continue", s.cookies).Code)
	})
}

func TestStudyRunDropsASkipNamingTheLanguageShown(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	page := getAs(t, s.h, "/de/study?run=1&skip=de&skip=it", s.cookies).Body.String()
	assert.NotContains(t, page, `name="skip" value="de"`)
	assert.Contains(t, page, `name="skip" value="it"`)
	assert.Equal(t, "/de/study?run=1&skip=it", s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}, "skip": {"de", "it"}}))
}

func TestStudyRunSkippingEverythingLeavesStartAllToRestartWithNoSkips(t *testing.T) {
	t.Parallel()
	s := withThreeLanguages(t)
	s.runPost("/study/batches/decline", url.Values{"language": {"de"}, "offer": {"1"}})
	done := getAs(t, s.h, "/de/study?run=1&skip=it&skip=el", s.cookies).Body.String()
	require.Contains(t, done, "All done for today")
	assert.Contains(t, s.overview(), `id="study-run-start"`, "skipped languages still have work left")
	assert.Equal(t, "/it/study?run=1", s.startAll(), "Start all restarts with no skips")
}
