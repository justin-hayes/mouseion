package webapp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/studyrules"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyPageSaysPlainlyWhenALanguageHasNoStudy(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, language string
	}{
		{"Latin", "la"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			view := studyPageView{Language: tc.language, LanguageLabel: tc.name, Available: false}
			require.NoError(t, StudyPage(domain.User{}, "csrf", view).Render(t.Context(), &body))
			require.Contains(t, body.String(), "Study isn't available for this language yet")
			require.NotContains(t, body.String(), "study-ready")
		})
	}
}

func TestStudyDetailsPageReportsReadyAndPreparingWords(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "de", LanguageLabel: "German",
		Counts: domain.StudyMaterialCounts{Ready: 12, Preparing: 1, Unpreparable: 2},
	})
	assert.Contains(t, page, "12 new words are ready.")
	assert.Contains(t, page, "1 more word is being prepared.")
	assert.Contains(t, page, "2 words were skipped because they have no usable sentence or meaning.")
}

func TestStudyPageServesAGermanLearnerAndPreparesAhead(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		services.Study = fixtures.Study{Store: store}
	})

	response := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `<h1 class="sr-only">Study · German</h1>`)
	assert.NotContains(t, response.Body.String(), "Primary navigation", "the offer takes the focus layout")
	assert.Contains(t, response.Body.String(), "Show answer", "Today serves its first planned new word")
	assert.NotContains(t, response.Body.String(), "Learn these words", "the batch offer is retired")
	details := getAs(t, h, "/de/study/details", cookies)
	require.Equal(t, http.StatusOK, details.Code)
	assert.Contains(t, details.Body.String(), "1 new word is ready.", "Study details carries the preparation counts")
	assert.NotContains(t, response.Body.String(), "1 new word is ready.")

	unprefixed := getAs(t, h, "/study", cookies)
	assert.Equal(t, http.StatusOK, unprefixed.Code, "the unprefixed address is the overview, not a redirect")
	assert.Contains(t, unprefixed.Body.String(), `id="study-overview"`)
	assert.Contains(t, unprefixed.Body.String(), `href="/de/study"`)
}

// studyFixtureSession is a signed-in learner over the fixtures store, whose
// clock the test controls.
func studyFixtureSession(t *testing.T) (http.Handler, []*http.Cookie, string, *fixtures.Store, *testutil.ManualClock) {
	t.Helper()
	return studyFixtureSessionWith(t, nil)
}

// studyFixtureSessionWith is studyFixtureSession with one service configured
// before the handler is built.
func studyFixtureSessionWith(t *testing.T, configure func(*Services)) (http.Handler, []*http.Cookie, string, *fixtures.Store, *testutil.ManualClock) {
	t.Helper()
	clock := testutil.NewManualClock(time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC))
	var fixtureStore *fixtures.Store
	h, cookies, csrf, _ := readingFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		fixtureStore = store
		services.Study = fixtures.Study{Store: store}
		services.StudyScheduler = studyrules.NewScheduler()
		services.StudyRecaller = studyrules.NewScheduler()
		services.Clock = clock.Func()
		if configure != nil {
			configure(services)
		}
	})
	return h, cookies, csrf, fixtureStore, clock
}

// seedFixtureDueReviewOccurrence gives one of SeedDueStudyReviews' synthetic
// due words the occurrence its material names, so Today's correction check
// does not withdraw it.
func seedFixtureDueReviewOccurrence(store *fixtures.Store, lemma string) {
	store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
		OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
		SourceDocumentID: "fixture-unit", StartOffset: 100, EndOffset: 200,
		SentenceOrdinal: 1, TokenOrdinal: 1,
		Surface: lemma, RawLemma: lemma, CanonicalLemma: lemma, UPOS: "NOUN", SentenceText: "Hier steht ein Wort.",
	})
}

// fixtureActiveNewWord returns the fixture learner's first active planned
// new-word entry for today and the progress row Today presented for it.
func fixtureActiveNewWord(t *testing.T, store *fixtures.Store, clock *testutil.ManualClock) (domain.StudyDayPlanItem, domain.StudyProgress) {
	t.Helper()
	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "the first planned new word is presented")
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.Active() {
			return item, progress[0]
		}
	}
	t.Fatal("plan holds no active new word")
	return domain.StudyDayPlanItem{}, domain.StudyProgress{}
}

// fixturePlanFields is the plan marker set for one entry.
func fixturePlanFields(entry domain.StudyDayPlanItem) url.Values {
	return url.Values{"plan_kind": {string(entry.Kind)}}
}

func TestStudyRetiredBatchRoutesOverTheFixtureStoreRecordNothing(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "offer": {"1"}}

	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, page, "Show answer", "Today serves the first planned new word")
	_, card := fixtureActiveNewWord(t, store, clock)
	before := studyHandlerProgress(t, store)

	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/batches/decline", form, cookies).Code)
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Show answer", "the card is still served")
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/batches/take", form, cookies).Code)
	after := studyHandlerProgress(t, store)
	require.Len(t, after, len(before), "the retired routes introduce nothing")
	assert.Equal(t, before[0].ID, after[0].ID)
	assert.Equal(t, before[0].StudyItem, after[0].StudyItem)
	assert.Equal(t, before[0].LearnedMeaning, after[0].LearnedMeaning)
	assert.Equal(t, card.ID, after[0].ID)
}

func TestStudyPlannedNewWordOverTheFixtureStoreShowsACardAndGradesIt(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Show answer")
	entry, card := fixtureActiveNewWord(t, store, clock)
	assert.NotEmpty(t, card.LearnedMeaning, "the learned meaning is recorded on introduction")

	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, page, `<mark class="study-card__target">`)
	assert.Contains(t, page, card.LearnedMeaning, "the answer is rendered hidden until asked for")
	assert.Contains(t, page, `<div class="study-card__back" data-study-answer hidden>`)
	page = getAs(t, h, "/de/study?answer=1", cookies).Body.String()
	assert.Contains(t, page, card.LearnedMeaning)
	assert.Contains(t, page, `value="again"`)
	assert.Contains(t, page, `value="got-it"`)

	grade := func(name string) *httptest.ResponseRecorder {
		values := url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
			"reps": {"0"}, "grade": {name},
		}
		for key, value := range fixturePlanFields(entry) {
			values.Set(key, value[0])
		}
		return readingTestRequest(t, h, "/study/grades", values, cookies)
	}
	gradedResponse := grade("got-it")
	require.Equal(t, http.StatusSeeOther, gradedResponse.Code)
	assert.Equal(t, "/study?finished=today&language=de", gradedResponse.Header().Get("Location"), "Got it on the last planned entry lands on the overview with today's completion")
	graded, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStateReview, graded[0].Memory.State)
	assert.True(t, domain.NextStudyDayStart(clock.Now()).Equal(graded[0].Memory.Due), "Got it on first sight is due the next Study day")
	require.Equal(t, http.StatusSeeOther, grade("again").Code, "a repeated tap of the same card is ignored")
	logs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, card.ID)
	require.NoError(t, err)
	assert.Len(t, logs, 1)
	assert.Equal(t, http.StatusBadRequest, grade("hard").Code, "Study has two grades")
	finished := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusSeeOther, finished.Code, "Today with nothing left returns to the overview")
	assert.Equal(t, "/study", finished.Header().Get("Location"), "reopening a finished Today is silent")
}

func TestStudyIntroductionCardOverTheFixtureStoreOffersOnlyAgainAndGotIt(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, clock := studyFixtureSession(t)
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Show answer")
	_, _ = fixtureActiveNewWord(t, store, clock)
	question := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, question, `<div class="study-session__actions" data-study-answer hidden>`)
	assert.NotContains(t, question, "Already known")
	assert.NotContains(t, question, `action="/study/already-known"`)
	page := getAs(t, h, "/de/study?answer=1", cookies).Body.String()
	assert.Contains(t, page, "Again")
	assert.Contains(t, page, "Got it")
	assert.Equal(t, 2, strings.Count(page, `<button class="study-grade `), "the revealed card offers exactly Again and Got it")
	assert.NotContains(t, page, "Already known")
	assert.NotContains(t, page, `action="/study/already-known"`)
	assert.NotContains(t, page, `data-study-key="3"`)
}
