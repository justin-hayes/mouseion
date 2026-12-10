package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// panicStudy fails loudly when code that must not prepare Study material
// touches the Study service: the embedded nil interface panics on any call.
type panicStudy struct{ Study }

// studyHandlerSession is the studyFixtureSession over the fixture store with
// one service configured before the handler is built.
func studyHandlerSession(t *testing.T, configure func(*Services)) (http.Handler, []*http.Cookie, string, *fixtures.Store, *testutil.ManualClock) {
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

// studyHandlerBatchWords are common German nouns above the Study frequency
// floor, each seeded with a high occurrence count so the day's first batch is
// made of them.
var studyHandlerBatchWords = []string{"baum", "blume", "brot", "fisch", "garten", "kind", "katze", "licht", "mond", "stadt"}

// seedStudyHandlerWords puts the day's batch in the fixture learner's German
// stream without an analyzed Book behind it. The last word is rarer than the
// fixture's own candidate, so it is left over after the batch.
func seedStudyHandlerWords(t *testing.T, store *fixtures.Store) {
	t.Helper()
	for i, lemma := range studyHandlerBatchWords {
		occurrences := int64(1000 - i)
		if i == len(studyHandlerBatchWords)-1 {
			occurrences = 1
		}
		store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{
			StudyItem:   domain.WordItem("de", lemma, "NOUN", ""),
			Occurrences: occurrences,
		})
	}
}

// studyHandlerLedger is the fixture learner's German batch ledger now.
func studyHandlerLedger(t *testing.T, store *fixtures.Store, clock *testutil.ManualClock) domain.StudyBatchLedger {
	t.Helper()
	ledger, err := store.StudyBatchLedger(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	return ledger
}

// takeStudyHandlerBatch takes the day's New-word batch.
func takeStudyHandlerBatch(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf string) {
	t.Helper()
	response := readingTestRequest(t, h, "/study/batches/take", url.Values{"csrf_token": {csrf}, "language": {"de"}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
}

// gradeStudyHandlerBatch answers every word the batch introduced Got it.
func gradeStudyHandlerBatch(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf string, store *fixtures.Store) {
	t.Helper()
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, progress)
	for _, word := range progress {
		response := readingTestRequest(t, h, "/study/grades", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "progress": {word.ID},
			"reps": {strconv.FormatInt(word.Memory.Reps, 10)}, "grade": {"got-it"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
	}
}

// declineStudyHandlerBatch declines the batch the offer number names; an empty
// number sends no offer, as an old form would.
func declineStudyHandlerBatch(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf, offer string) {
	t.Helper()
	form := url.Values{"csrf_token": {csrf}, "language": {"de"}}
	if offer != "" {
		form.Set("offer", offer)
	}
	response := readingTestRequest(t, h, "/study/batches/decline", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
}

// A language Study does not serve gets the plain page and no preparation.
func TestStudyUnservedLanguageShowsThePageAndPreparesNothing(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, _ := studyHandlerSession(t, func(services *Services) {
		services.Study = panicStudy{}
		services.StudyAvailable = func(string) bool { return false }
	})

	page := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "Study isn't available for this language yet")
	assert.NotContains(t, page.Body.String(), `id="study-ready"`, "an unserved language shows no preparation")
	counts, err := store.CountStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Zero(t, counts, "no material is prepared for a language without Study")
}

// Study actions refuse a forged token, a signed-out request, an unserved
// language and a grade Study does not have, and record nothing.
func TestStudyActionsRefuseWhatTheyCannotCarryOut(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyHandlerSession(t, nil)
	progress := func() []domain.StudyProgress {
		list, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		return list
	}

	t.Run("a forged CSRF token is refused", func(t *testing.T) {
		response := readingTestRequest(t, h, "/study/batches/take", url.Values{"csrf_token": {"forged"}, "language": {"de"}}, cookies)
		assert.Equal(t, http.StatusForbidden, response.Code)
		assert.Empty(t, progress())
	})
	t.Run("a signed-out request is refused", func(t *testing.T) {
		response := readingTestRequest(t, h, "/study/batches/take", url.Values{"language": {"de"}}, nil)
		assert.NotEqual(t, http.StatusOK, response.Code)
		assert.Empty(t, progress())
	})
	t.Run("a language Study does not serve is not found", func(t *testing.T) {
		unserved, unservedCookies, unservedCSRF, _, _ := studyHandlerSession(t, func(services *Services) {
			services.StudyAvailable = func(string) bool { return false }
		})
		response := readingTestRequest(t, unserved, "/study/batches/take", url.Values{"csrf_token": {unservedCSRF}, "language": {"de"}}, unservedCookies)
		assert.Equal(t, http.StatusNotFound, response.Code)
	})
	t.Run("Study has two grades", func(t *testing.T) {
		response := readingTestRequest(t, h, "/study/grades", url.Values{"csrf_token": {csrf}, "language": {"de"}, "progress": {"x"}, "reps": {"0"}, "grade": {"hard"}}, cookies)
		assert.Equal(t, http.StatusBadRequest, response.Code)
	})
	assert.Empty(t, progress())
}

// Showing a batch records it as offered once, and a decline of a batch that is
// no longer the one on offer changes nothing while the quiet decline counts.
func TestStudyBatchOfferIsRecordedOnceAndAStaleDeclineIsIgnored(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyHandlerSession(t, nil)
	seedStudyHandlerWords(t, store)
	day := domain.StudyDay(clock.Now())

	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "10 new words are ready to learn.")
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 1}, studyHandlerLedger(t, store, clock))
	getAs(t, h, "/de/study", cookies)
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 1}, studyHandlerLedger(t, store, clock), "showing the batch again records nothing more")

	takeStudyHandlerBatch(t, h, cookies, csrf)
	require.Len(t, progressOf(t, store), 10)
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 1, Taken: 1}, studyHandlerLedger(t, store, clock))
	gradeStudyHandlerBatch(t, h, cookies, csrf, store)
	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, page, `name="offer" value="2"`, "the second batch is the second offer")
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 2, Taken: 1}, studyHandlerLedger(t, store, clock))

	// A tap on the first batch's form arrives after it was taken.
	declineStudyHandlerBatch(t, h, cookies, csrf, "1")
	assert.Zero(t, studyHandlerLedger(t, store, clock).Declined, "a stale decline changes nothing")
	declineStudyHandlerBatch(t, h, cookies, csrf, "")
	assert.Zero(t, studyHandlerLedger(t, store, clock).Declined, "a decline that names no offer changes nothing")
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")

	declineStudyHandlerBatch(t, h, cookies, csrf, "2")
	assert.Equal(t, 1, studyHandlerLedger(t, store, clock).Declined)
	page = getAs(t, h, "/de/study", cookies).Body.String()
	assert.NotContains(t, page, "Not today", "Today offers no further decline")
	assert.Contains(t, page, "Learn these words", "the batch stays takeable")

	declineStudyHandlerBatch(t, h, cookies, csrf, "3")
	assert.Equal(t, 1, studyHandlerLedger(t, store, clock).Declined, "a decline once Today has stopped offering changes nothing")
}

// Today counts only the words a batch could still introduce: a reported or
// discarded word with ready material is not new, and neither is a word in
// study.
func TestStudyTodayCountsOnlyNewWordCandidatesAsReady(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyHandlerSession(t, nil)
	seedStudyHandlerWords(t, store)

	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "10 new words are ready to learn.")
	takeStudyHandlerBatch(t, h, cookies, csrf)
	progress := progressOf(t, store)
	require.Len(t, progress, 10)

	// The fixture's own candidate keeps its occurrence, so its report stays
	// open; a seeded word's discard does not depend on an occurrence.
	reported, discarded := progress[0], progress[0]
	for _, word := range progress {
		if word.CanonicalLemma == "weg" {
			reported = word
		} else {
			discarded = word
		}
	}
	require.NotEqual(t, reported.ID, discarded.ID)
	_, err := store.CreateStudyReport(t.Context(), fixtures.OwnerID, domain.StudyReportRecord{
		ProgressID: reported.ID, MaterialID: reported.MaterialID, Kind: domain.StudyReportWrongWord, CreatedAt: clock.Now(),
	})
	require.NoError(t, err)
	_, err = store.DiscardStudyItem(t.Context(), fixtures.OwnerID, domain.StudyDiscardRecord{
		ProgressID: discarded.ID, MaterialID: discarded.MaterialID, DiscardedAt: clock.Now(),
	})
	require.NoError(t, err)

	// The seeded word the batch left behind is the only candidate left: the
	// reported and discarded words are held, not new, and the taken words are
	// in study.
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), `>1 new word is ready.<`)

	gradeStudyHandlerBatch(t, h, cookies, csrf, store)
	assert.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), `>1 new word is ready.<`, "graded words stay out of the count")
}

// progressOf is the fixture learner's German Study progress.
func progressOf(t *testing.T, store *fixtures.Store) []domain.StudyProgress {
	t.Helper()
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	return progress
}
