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
	assert.Contains(t, response.Body.String(), "Learn these words")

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

func TestStudyDecliningABatchOverTheFixtureStoreIntroducesNothing(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSession(t)
	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "offer": {"1"}}

	// Opening Study prepares the material the batch is made of.
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/batches/decline", form, cookies).Code)
	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, page, `id="study-finished"`, "Today finishes after its reviews")
	assert.Contains(t, page, "Learn these words", "the declined batch stays takeable")
	assert.NotContains(t, page, "Not today", "Today offers no further batch once the learner declined")
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress)
}

func TestStudyAfterDecliningABatchTheLearnerCanStillTakeIt(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSession(t)
	form := func(extra url.Values) url.Values {
		extra.Set("csrf_token", csrf)
		extra.Set("language", "de")
		return extra
	}

	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/batches/decline", form(url.Values{"offer": {"1"}}), cookies).Code)
	page := getAs(t, h, "/de/study", cookies).Body.String()
	require.Contains(t, page, `id="study-finished"`, "Today finishes after its reviews")
	require.Contains(t, page, "Learn these words", "the learner can change their mind")

	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/batches/take", form(url.Values{}), cookies).Code)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "the declined batch was taken")
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Show answer", "its word is the next card")
}

func TestStudyTakingABatchOverTheFixtureStoreShowsACardAndGradesIt(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	form := func(extra url.Values) url.Values {
		extra.Set("csrf_token", csrf)
		extra.Set("language", "de")
		return extra
	}

	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/batches/take", form(url.Values{}), cookies).Code)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "taking the batch introduces its word")
	assert.NotEmpty(t, progress[0].LearnedMeaning, "the learned meaning is recorded on introduction")

	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, page, "Show answer")
	assert.Contains(t, page, `<mark class="study-card__target">`)
	assert.Contains(t, page, progress[0].LearnedMeaning, "the answer is rendered hidden until asked for")
	assert.Contains(t, page, `<div class="study-card__back" data-study-answer hidden>`)
	page = getAs(t, h, "/de/study?answer=1", cookies).Body.String()
	assert.Contains(t, page, progress[0].LearnedMeaning)
	assert.Contains(t, page, `value="again"`)
	assert.Contains(t, page, `value="got-it"`)

	grade := func(name string) *httptest.ResponseRecorder {
		return readingTestRequest(t, h, "/study/grades", form(url.Values{"progress": {progress[0].ID}, "reps": {"0"}, "grade": {name}}), cookies)
	}
	require.Equal(t, http.StatusSeeOther, grade("got-it").Code)
	graded, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStateReview, graded[0].Memory.State)
	assert.True(t, domain.NextStudyDayStart(clock.Now()).Equal(graded[0].Memory.Due), "Got it on first sight is due the next Study day")
	require.Equal(t, http.StatusSeeOther, grade("again").Code, "a repeated tap of the same card is ignored")
	logs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, progress[0].ID)
	require.NoError(t, err)
	assert.Len(t, logs, 1)
	assert.Equal(t, http.StatusBadRequest, grade("hard").Code, "Study has two grades")
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Nothing to study right now.")
}

func TestStudyAlreadyKnownOverTheFixtureStoreIsOfferedOnlyOnTheIntroduction(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	form := func(extra url.Values) url.Values {
		extra.Set("csrf_token", csrf)
		extra.Set("language", "de")
		return extra
	}
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/batches/take", form(url.Values{}), cookies).Code)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	question := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, question, "Already known", "the answer side is rendered hidden until Show answer")
	assert.Contains(t, question, `<div class="study-session__actions" data-study-answer hidden>`)
	assert.Contains(t, getAs(t, h, "/de/study?answer=1", cookies).Body.String(), "Already known")

	answer := func(reps string) *httptest.ResponseRecorder {
		return readingTestRequest(t, h, "/study/already-known", form(url.Values{"progress": {progress[0].ID}, "reps": {reps}}), cookies)
	}
	require.Equal(t, http.StatusSeeOther, answer("0").Code)
	known, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.True(t, domain.IsStudyMature(known[0]))
	assert.True(t, clock.Now().AddDate(0, 0, domain.MatureDays).Equal(known[0].Memory.Due))
	logs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, progress[0].ID)
	require.NoError(t, err)
	assert.Empty(t, logs, "never a grade")
	events, err := store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, events, 1)

	require.Equal(t, http.StatusSeeOther, answer("1").Code, "a later review cannot be answered Already known")
	events, err = store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, events, 1)
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Nothing to study right now.")
}

func TestStudyKeepGoingOverTheFixtureStoreWaitsForADoneToday(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _, _ := studyFixtureSession(t)
	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "offer": {"1"}}

	// Opening Study prepares the word the batch is made of; an undecided batch
	// keeps Today open.
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	early := getAs(t, h, "/de/study/keep-going", cookies)
	require.Equal(t, http.StatusSeeOther, early.Code)
	assert.Equal(t, "/de/study", early.Header().Get("Location"))

	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/batches/decline", form, cookies).Code)
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), `id="study-keep-going"`, "a Done Today offers Keep going")

	page := getAs(t, h, "/de/study/keep-going", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "New word", "the fixture's ready new word is introduced")
	assert.Contains(t, page.Body.String(), "Already known", "on Today's introduction card")
}
