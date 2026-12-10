package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// panicStudy fails loudly when code that must not prepare Study material
// touches the Study service: the embedded nil interface panics on any call.
type panicStudy struct{ Study }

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

// seedStudyHandlerForecast puts count words in study due the next Study day, so
// the day's forecast review load reaches a brake threshold without a review due
// today.
func seedStudyHandlerForecast(t *testing.T, store *fixtures.Store, count int, now time.Time) {
	t.Helper()
	for i := range count {
		store.SeedEarlyStudyWord(fixtures.OwnerID, "de", fmt.Sprintf("forecast%03d", i), 1, now)
	}
}

// studyHandlerLedger is the fixture learner's German batch ledger now.
func studyHandlerLedger(t *testing.T, store *fixtures.Store, clock *testutil.ManualClock) domain.StudyBatchLedger {
	t.Helper()
	ledger, err := store.StudyBatchLedger(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	return ledger
}

// studyHandlerProgress is the fixture learner's German Study progress.
func studyHandlerProgress(t *testing.T, store *fixtures.Store) []domain.StudyProgress {
	t.Helper()
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	return progress
}

// takeStudyHandlerBatch takes the day's New-word batch.
func takeStudyHandlerBatch(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf string) {
	t.Helper()
	response := readingTestRequest(t, h, "/study/batches/take", url.Values{"csrf_token": {csrf}, "language": {"de"}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	require.Equal(t, "/de/study", response.Header().Get("Location"))
}

// gradeStudyHandlerWord answers one card Got it.
func gradeStudyHandlerWord(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf string, word domain.StudyProgress) {
	t.Helper()
	response := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {word.ID},
		"reps": {strconv.FormatInt(word.Memory.Reps, 10)}, "grade": {"got-it"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
}

// gradeStudyHandlerBatch answers every word the batch introduced Got it.
func gradeStudyHandlerBatch(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf string, store *fixtures.Store) {
	t.Helper()
	progress := studyHandlerProgress(t, store)
	require.NotEmpty(t, progress)
	for _, word := range progress {
		gradeStudyHandlerWord(t, h, cookies, csrf, word)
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
	require.Equal(t, "/de/study", response.Header().Get("Location"))
}

// Again on the last due review brings the same card back at once, graded at the
// time it was given, so Today never waits on an empty page.
func TestStudyAgainOnTheLastDueReviewServesTheSameCardAgain(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedPoetryStudyCard(fixtures.OwnerID, clock.Now())
	card := onlyDueStudyWord(t, store)

	response := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "grade": {"again"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)

	page := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, fmt.Sprintf(`name="progress" value=%q`, card.ID), "the same card is served again")
	assert.NotContains(t, body, "study-waiting", "the waiting page is gone")

	logs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, card.ID)
	require.NoError(t, err)
	require.Len(t, logs, 1)
	assert.Equal(t, domain.StudyGradeAgain, logs[0].Grade)
	assert.True(t, clock.Now().Equal(logs[0].ReviewedAt), "the grade is stored at the time it was given")
}

// A repeat graded just before the Study-day boundary is still a same-day
// repeat: Today serves it rather than the idle page, though Remaining is 1.
func TestStudyACappedRepeatNearTheBoundaryIsServed(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	clock.Set(time.Date(2026, 11, 25, 3, 55, 0, 0, time.UTC)) // 04:55 Berlin
	store.SeedPoetryStudyCard(fixtures.OwnerID, clock.Now())
	card := onlyDueStudyWord(t, store)

	response := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "grade": {"again"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)

	clock.Advance(3 * time.Minute)
	page := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, fmt.Sprintf(`name="progress" value=%q`, card.ID), "the repeat capped at the boundary is served")
	assert.NotContains(t, body, "Nothing to study right now.", "Today never idles while a repeat is pending")
}

// An introduction repeat capped at the boundary is served before the next batch
// offer: the offer stays held back while it is pending.
func TestStudyACappedIntroductionRepeatHoldsTheBatchOfferBack(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	clock.Set(time.Date(2026, 11, 25, 3, 59, 30, 0, time.UTC)) // 04:59:30 Berlin, 30s before the boundary
	seedStudyHandlerWords(t, store)
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	takeStudyHandlerBatch(t, h, cookies, csrf)
	progress := studyHandlerProgress(t, store)
	require.NotEmpty(t, progress)
	for _, word := range progress[:len(progress)-1] {
		gradeStudyHandlerWord(t, h, cookies, csrf, word)
	}
	last := progress[len(progress)-1]
	response := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {last.ID},
		"reps": {strconv.FormatInt(last.Memory.Reps, 10)}, "grade": {"again"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)

	clock.Advance(10 * time.Second)
	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, page, fmt.Sprintf(`name="progress" value=%q`, last.ID), "the repeat capped at the boundary is served")
	assert.NotContains(t, page, "Learn these words", "the next batch waits for the repeat")
}

// A language Study does not serve gets the plain page and no preparation.
func TestStudyUnservedLanguageShowsThePageAndPreparesNothing(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, _ := studyFixtureSessionWith(t, func(services *Services) {
		services.Study = panicStudy{}
		services.StudyAvailable = func(string) bool { return false }
	})

	page := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), "Study isn't available for this language yet")
	require.NotContains(t, page.Body.String(), `id="study-ready"`, "an unserved language shows no preparation")
	counts, err := store.CountStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Zero(t, counts, "no material is prepared for a language without Study")
}

// Study actions refuse a forged token, a signed-out request, an unserved
// language and a grade Study does not have, and record nothing.
func TestStudyActionsRefuseWhatTheyCannotCarryOut(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSession(t)

	t.Run("a forged CSRF token is refused", func(t *testing.T) {
		response := readingTestRequest(t, h, "/study/batches/take", url.Values{"csrf_token": {"forged"}, "language": {"de"}}, cookies)
		require.Equal(t, http.StatusForbidden, response.Code)
		require.Empty(t, studyHandlerProgress(t, store))
	})
	t.Run("a signed-out request is refused", func(t *testing.T) {
		response := readingTestRequest(t, h, "/study/batches/take", url.Values{"language": {"de"}}, nil)
		require.NotEqual(t, http.StatusOK, response.Code)
		require.Empty(t, studyHandlerProgress(t, store))
	})
	t.Run("a language Study does not serve is not found", func(t *testing.T) {
		unserved, unservedCookies, unservedCSRF, _, _ := studyFixtureSessionWith(t, func(services *Services) {
			services.StudyAvailable = func(string) bool { return false }
		})
		response := readingTestRequest(t, unserved, "/study/batches/take", url.Values{"csrf_token": {unservedCSRF}, "language": {"de"}}, unservedCookies)
		require.Equal(t, http.StatusNotFound, response.Code)
	})
	t.Run("Study has two grades", func(t *testing.T) {
		response := readingTestRequest(t, h, "/study/grades", url.Values{"csrf_token": {csrf}, "language": {"de"}, "progress": {"x"}, "reps": {"0"}, "grade": {"hard"}}, cookies)
		require.Equal(t, http.StatusBadRequest, response.Code)
	})
	require.Empty(t, studyHandlerProgress(t, store))
}

// Showing a batch records it as offered once, and a decline of a batch that is
// no longer the one on offer changes nothing while the quiet decline counts.
func TestStudyBatchOfferIsRecordedOnceAndAStaleDeclineIsIgnored(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	seedStudyHandlerWords(t, store)
	day := domain.StudyDay(clock.Now())

	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "10 new words are ready to learn.")
	require.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 1}, studyHandlerLedger(t, store, clock))
	getAs(t, h, "/de/study", cookies)
	require.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 1}, studyHandlerLedger(t, store, clock), "showing the batch again records nothing more")

	takeStudyHandlerBatch(t, h, cookies, csrf)
	require.Len(t, studyHandlerProgress(t, store), 10)
	require.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 1, Taken: 1}, studyHandlerLedger(t, store, clock))
	gradeStudyHandlerBatch(t, h, cookies, csrf, store)
	page := getAs(t, h, "/de/study", cookies).Body.String()
	require.Contains(t, page, `name="offer" value="2"`, "the second batch is the second offer")
	require.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 2, Taken: 1}, studyHandlerLedger(t, store, clock))

	// A tap on the first batch's form arrives after it was taken.
	declineStudyHandlerBatch(t, h, cookies, csrf, "1")
	require.Zero(t, studyHandlerLedger(t, store, clock).Declined, "a stale decline changes nothing")
	declineStudyHandlerBatch(t, h, cookies, csrf, "")
	require.Zero(t, studyHandlerLedger(t, store, clock).Declined, "a decline that names no offer changes nothing")
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")

	declineStudyHandlerBatch(t, h, cookies, csrf, "2")
	require.Equal(t, 1, studyHandlerLedger(t, store, clock).Declined)
	page = getAs(t, h, "/de/study", cookies).Body.String()
	require.NotContains(t, page, "Not today", "Today offers no further decline")
	require.Contains(t, page, "Learn these words", "the batch stays takeable")

	declineStudyHandlerBatch(t, h, cookies, csrf, "3")
	require.Equal(t, 1, studyHandlerLedger(t, store, clock).Declined, "a decline once Today has stopped offering changes nothing")
}

// Today counts only the words a batch could still introduce: a reported or
// discarded word with ready material is not new, and neither is a word in
// study.
func TestStudyTodayCountsOnlyNewWordCandidatesAsReady(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	seedStudyHandlerWords(t, store)

	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "10 new words are ready to learn.")
	takeStudyHandlerBatch(t, h, cookies, csrf)
	progress := studyHandlerProgress(t, store)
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
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), `>1 new word is ready.<`)

	gradeStudyHandlerBatch(t, h, cookies, csrf, store)
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), `>1 new word is ready.<`, "graded words stay out of the count")
}

// The next day's forecast brakes Today's offers: under 100 reviews it offers
// the day's batches, at 100 one, and at 150 none.
func TestStudyBatchOfferFollowsTheNextDaysForecast(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		forecast   int
		wantOffer  bool
		wantIntake int
	}{
		{"99 reviews leave the full cap", 99, true, 10},
		{"100 reviews allow one batch", 100, true, 10},
		{"150 reviews allow none", 150, false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, cookies, csrf, store, clock := studyFixtureSession(t)
			seedStudyHandlerForecast(t, store, tc.forecast, clock.Now())
			seedStudyHandlerWords(t, store)
			before := len(studyHandlerProgress(t, store))

			if tc.wantOffer {
				require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
			} else {
				page := getAs(t, h, "/de/study", cookies).Body.String()
				require.NotContains(t, page, "Learn these words", "a full brake offers no batch")
				require.Contains(t, page, "Nothing to study right now.")
			}
			takeStudyHandlerBatch(t, h, cookies, csrf)
			require.Len(t, studyHandlerProgress(t, store), before+tc.wantIntake)
		})
	}
}

// studyHandlerAllowanceWords are 35 common German nouns above the Study
// frequency floor, so a fixture can walk through a whole day's new-word
// allowance.
var studyHandlerAllowanceWords = []string{
	"abend", "arbeit", "auge", "baum", "berg", "blume", "brot", "dorf", "fisch", "frau",
	"freund", "garten", "gesicht", "hand", "haus", "herz", "woche", "jahr", "kind", "kopf",
	"land", "leben", "licht", "mann", "mensch", "mond", "mutter", "nacht", "platz", "schule",
	"see", "sonne", "stadt", "tag", "tisch",
}

// Twenty words introduced today leave room for one more full batch; taking it
// reaches the thirty-word allowance, and the count, not the ledger, withholds
// the next one.
func TestStudyNewWordCountCapsTheDaysNewWordBatches(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	for i, lemma := range studyHandlerAllowanceWords {
		store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{
			StudyItem:   domain.WordItem("de", lemma, "NOUN", ""),
			Occurrences: int64(1000 - i),
		})
	}

	for range 3 {
		require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words", "a full batch still fits the allowance")
		takeStudyHandlerBatch(t, h, cookies, csrf)
		gradeStudyHandlerBatch(t, h, cookies, csrf, store)
	}
	require.Equal(t, 30, domain.StudyNewWordCount(studyHandlerProgress(t, store), clock.Now()))

	page := getAs(t, h, "/de/study", cookies).Body.String()
	require.NotContains(t, page, "Learn these words", "a full batch would take the count past the thirty-word allowance")
	require.Contains(t, page, "Nothing to study right now.")
	takeStudyHandlerBatch(t, h, cookies, csrf)
	require.Len(t, studyHandlerProgress(t, store), 30, "a batch past the allowance cannot be taken")
}

// Discarding the batch's last unanswered word completes the batch and keeps its
// Undo: the summary counts the graded words only.
func TestStudyDiscardingTheLastUnansweredWordEndsTheBatchWithItsSummary(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSession(t)
	// The fixture's own candidate joins these two, so the batch holds three.
	for i, lemma := range studyHandlerBatchWords[:2] {
		store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{
			StudyItem:   domain.WordItem("de", lemma, "NOUN", ""),
			Occurrences: int64(1000 - i),
		})
	}
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	takeStudyHandlerBatch(t, h, cookies, csrf)
	progress := studyHandlerProgress(t, store)
	require.Len(t, progress, 3)
	gradeStudyHandlerWord(t, h, cookies, csrf, progress[0])
	gradeStudyHandlerWord(t, h, cookies, csrf, progress[1])
	last := progress[2]

	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "progress": {last.ID}, "reps": {strconv.FormatInt(last.Memory.Reps, 10)}, "material": {last.MaterialID}}
	response := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	require.Regexp(t, `^/de/study\?batch=done&discarded=[^&]+$`, location, "the discard completes the batch and keeps its Undo")

	summary := getAs(t, h, location, cookies).Body.String()
	require.Contains(t, summary, "2 words added to your study", "the discarded word left the batch")
	require.Contains(t, summary, `<dt>Got it</dt><dd>2</dd>`)
	require.Contains(t, summary, `id="study-discarded-undo"`)
}
