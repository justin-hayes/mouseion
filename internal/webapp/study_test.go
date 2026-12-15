package webapp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/study"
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

func TestStudyPageReportsReadyAndPreparingWords(t *testing.T) {
	t.Parallel()
	var body bytes.Buffer
	view := studyPageView{Language: "de", LanguageLabel: "German", Available: true, Counts: domain.StudyMaterialCounts{Ready: 12, Preparing: 1, Unpreparable: 2}}
	require.NoError(t, StudyPage(domain.User{}, "csrf", view).Render(t.Context(), &body))
	assert.Contains(t, body.String(), "12 new words are ready.")
	assert.Contains(t, body.String(), "1 more word is being prepared.")
	assert.Contains(t, body.String(), "2 words were skipped because they have no usable sentence or meaning.")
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
	assert.Contains(t, response.Body.String(), "1 new word is ready.", "opening the page prepares material for the next words")
	assert.Contains(t, response.Body.String(), "Show answer", "Today serves its first planned new word")
	assert.NotContains(t, response.Body.String(), "Learn these words", "the batch offer is retired")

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
		services.StudyScheduler = study.NewScheduler()
		services.StudyRecaller = study.NewScheduler()
		services.Clock = clock.Func()
		if configure != nil {
			configure(services)
		}
	})
	return h, cookies, csrf, fixtureStore, clock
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
	return url.Values{"plan_item": {entry.ID}, "plan_kind": {string(entry.Kind)}}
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
	require.Equal(t, http.StatusSeeOther, grade("got-it").Code)
	graded, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStateReview, graded[0].Memory.State)
	assert.True(t, domain.NextStudyDayStart(clock.Now()).Equal(graded[0].Memory.Due), "Got it on first sight is due the next Study day")
	require.Equal(t, http.StatusSeeOther, grade("again").Code, "a repeated tap of the same card is ignored")
	logs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, card.ID)
	require.NoError(t, err)
	assert.Len(t, logs, 1)
	assert.Equal(t, http.StatusBadRequest, grade("hard").Code, "Study has two grades")
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), `id="study-finished"`, "Today finishes after its one card")
}

func TestStudyAlreadyKnownOverTheFixtureStoreIsOfferedOnlyOnTheIntroduction(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Show answer")
	entry, card := fixtureActiveNewWord(t, store, clock)
	question := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, question, "Already known", "the answer side is rendered hidden until Show answer")
	assert.Contains(t, question, `<div class="study-session__actions" data-study-answer hidden>`)
	assert.Contains(t, getAs(t, h, "/de/study?answer=1", cookies).Body.String(), "Already known")

	answer := func(reps string) *httptest.ResponseRecorder {
		values := url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID}, "reps": {reps},
		}
		for key, value := range fixturePlanFields(entry) {
			values.Set(key, value[0])
		}
		return readingTestRequest(t, h, "/study/already-known", values, cookies)
	}
	require.Equal(t, http.StatusSeeOther, answer("0").Code)
	known, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.True(t, domain.IsStudyMature(known[0]))
	assert.True(t, clock.Now().AddDate(0, 0, domain.MatureDays).Equal(known[0].Memory.Due))
	logs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, card.ID)
	require.NoError(t, err)
	assert.Empty(t, logs, "never a grade")
	events, err := store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, events, 1)

	require.Equal(t, http.StatusSeeOther, answer("1").Code, "a later review cannot be answered Already known")
	events, err = store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, events, 1)
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), `id="study-finished"`)
}

func TestStudyKeepGoingOverTheFixtureStoreWaitsForADoneToday(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)

	// Opening Study plans and presents a new word; its active entry keeps Today
	// open and Keep going sends the learner back.
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Show answer")
	early := getAs(t, h, "/de/study/keep-going", cookies)
	require.Equal(t, http.StatusSeeOther, early.Code)
	assert.Equal(t, "/de/study", early.Header().Get("Location"))

	// Answering the introduction Already known finishes today's plan.
	entry, card := fixtureActiveNewWord(t, store, clock)
	values := url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID}, "reps": {"0"},
	}
	for key, value := range fixturePlanFields(entry) {
		values.Set(key, value[0])
	}
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/already-known", values, cookies).Code)
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), `id="study-keep-going"`, "a Done Today offers Keep going")

	// Keep going no longer introduces new words.
	page := getAs(t, h, "/de/study/keep-going", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.NotContains(t, page.Body.String(), "New word", "Keep going introduces no new word")
	assert.Contains(t, page.Body.String(), "Nothing worth studying now")
}
