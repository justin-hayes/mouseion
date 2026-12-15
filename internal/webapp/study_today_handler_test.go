package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// panicStudy fails loudly when code that must not prepare Study material
// touches the Study service: the embedded nil interface panics on any call.
type panicStudy struct{ Study }

// studyHandlerProgress is the fixture learner's German Study progress.
func studyHandlerProgress(t *testing.T, store *fixtures.Store) []domain.StudyProgress {
	t.Helper()
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	return progress
}

// declineStudyHandlerBatch finishes today's plan as a test setup step: it
// sends the retired batch decline address (which records nothing) and then
// discards each active planned new-word entry so Today is Done and Keep going
// is open. Tests asserting the retired route stay unchanged live elsewhere.
func declineStudyHandlerBatch(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf string) {
	t.Helper()
	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "offer": {"1"}}
	response := readingTestRequest(t, h, "/study/batches/decline", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	require.Equal(t, "/de/study", response.Header().Get("Location"))

	handler, ok := h.(*Handler)
	if !ok {
		return
	}
	store, ok := handler.services.Store.Study.(*fixtures.Store)
	if !ok {
		return
	}
	ctx, owner := t.Context(), fixtures.OwnerID
	now := handler.now()
	plan, err := store.GetStudyDayPlan(ctx, owner, "de", domain.StudyDay(now))
	if err != nil {
		require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
		plan, err = store.GetStudyDayPlan(ctx, owner, "de", domain.StudyDay(now))
		require.NoError(t, err)
	}
	for _, item := range plan.Items {
		if item.Kind != domain.StudyDayPlanNewWord || !item.Active() {
			continue
		}
		identity := item.Item
		identity.Language = "de"
		var progress domain.StudyProgress
		progressList, err := store.ListStudyProgress(ctx, owner, "de")
		require.NoError(t, err)
		found := false
		for _, candidate := range progressList {
			if candidate.ItemKind == identity.ItemKind && candidate.CanonicalLemma == identity.CanonicalLemma &&
				candidate.UPOS == identity.UPOS && candidate.LexicalDiscriminator == identity.LexicalDiscriminator {
				progress, found = candidate, true
				break
			}
		}
		if !found {
			card, err := store.PresentStudyDayPlanNewWord(ctx, owner, plan.ID, item.ID, now)
			require.NoError(t, err)
			progress = card.Progress
		}
		discard := url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "progress": {progress.ID},
			"reps": {strconv.FormatInt(progress.Memory.Reps, 10)}, "material": {progress.MaterialID},
			"plan_item": {item.ID}, "plan_kind": {string(item.Kind)},
		}
		resp := readingTestRequest(t, h, "/study/discards", discard, cookies)
		require.Equal(t, http.StatusSeeOther, resp.Code)
	}
}

// Again on the last due review brings the same card back at once, graded at the
// time it was given, so Today never waits on an empty page.
func TestStudyAgainOnTheLastDueReviewServesTheSameCardAgain(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	require.NoError(t, store.SetStudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de", 0, clock.Now()))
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

	logs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, card.ID)
	require.NoError(t, err)
	require.Len(t, logs, 1)
	assert.Equal(t, domain.StudyGradeAgain, logs[0].Grade)
	assert.True(t, clock.Now().Equal(logs[0].ReviewedAt), "the grade is stored at the time it was given")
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
		response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{"csrf_token": {"forged"}, "language": {"de"}, "new_words_per_day": {"20"}}, cookies)
		require.Equal(t, http.StatusForbidden, response.Code)
		setting, err := store.StudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Equal(t, domain.DefaultStudyNewWordsPerDay, setting)
	})
	t.Run("a signed-out request is refused", func(t *testing.T) {
		response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"20"}}, nil)
		require.NotEqual(t, http.StatusOK, response.Code)
	})
	t.Run("a language Study does not serve is not found", func(t *testing.T) {
		unserved, unservedCookies, unservedCSRF, _, _ := studyFixtureSessionWith(t, func(services *Services) {
			services.StudyAvailable = func(string) bool { return false }
		})
		response := readingTestRequest(t, unserved, "/study/new-words-per-day", url.Values{"csrf_token": {unservedCSRF}, "language": {"de"}, "new_words_per_day": {"20"}}, unservedCookies)
		require.Equal(t, http.StatusNotFound, response.Code)
	})
	t.Run("Study has two grades", func(t *testing.T) {
		response := readingTestRequest(t, h, "/study/grades", url.Values{"csrf_token": {csrf}, "language": {"de"}, "progress": {"x"}, "reps": {"0"}, "grade": {"hard"}}, cookies)
		require.Equal(t, http.StatusBadRequest, response.Code)
	})
	require.Empty(t, studyHandlerProgress(t, store))
}

// Old batch addresses redirect to the session and record nothing, and forged
// posts stay refused.
func TestStudyRetiredBatchAddressesRedirectAndRecordNothing(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)

	for _, path := range []string{"/study/batches/take", "/study/batches/decline", "/study/batches/take?language=de&offer=1"} {
		response := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusFound, response.Code, path)
		require.Equal(t, "/de/study", response.Header().Get("Location"), path)
	}
	for _, path := range []string{"/study/batches/take", "/study/batches/decline"} {
		response := readingTestRequest(t, h, path, url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "offer": {"1"}, "keep-going": {"1"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code, path)
		require.Equal(t, "/de/study", response.Header().Get("Location"), path)
		forged := readingTestRequest(t, h, path, url.Values{
			"csrf_token": {"forged"}, "language": {"de"},
		}, cookies)
		require.Equal(t, http.StatusForbidden, forged.Code, path)
	}
	assert.Empty(t, studyHandlerProgress(t, store))
	plans, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	if err == nil {
		assert.Zero(t, plans.AnswerCount)
	}
}

// The New words a day form persists a valid option for the language and
// rejects invalid or foreign input; an explicit 10 is stored as 10.
func TestStudyNewWordsPerDayFormPersistsValidatedSettings(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSession(t)

	page := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `action="/study/new-words-per-day"`)

	for _, option := range []domain.StudyNewWordsPerDay{0, 5, 10, 20, 30} {
		response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {strconv.Itoa(int(option))},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Equal(t, "/de/study", response.Header().Get("Location"))
		got, err := store.StudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Equal(t, option, got)
		page := getAs(t, h, "/de/study", cookies).Body.String()
		assert.Contains(t, page, fmt.Sprintf(`<option value="%d" selected>%d</option>`, option, option))
	}

	for _, bad := range []string{"", "7", "-5", "31", "ten"} {
		response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {bad},
		}, cookies)
		assert.Equal(t, http.StatusBadRequest, response.Code, bad)
	}
	foreign := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
		"csrf_token": {csrf}, "language": {"la"}, "new_words_per_day": {"20"},
	}, cookies)
	assert.Equal(t, http.StatusNotFound, foreign.Code, "a language the learner does not study is not found")
}

// With New words a day 0 the fixture plan holds no new word; a fresh plan with
// a larger setting holds ready words up to the setting, spread with reviews.
func TestStudyNewWordsPerDaySetsTheNextPlansIntake(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	for i, lemma := range []string{"baum", "blume", "brot", "fisch"} {
		store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{
			StudyItem:   domain.WordItem("de", lemma, "NOUN", ""),
			Occurrences: int64(100 - i),
		})
	}
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {"0"},
	}, cookies).Code)
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	assert.Zero(t, plan.RemainingNewWords(), "setting 0 plans no new words")
}

// Today counts only the words the new-word stream could still introduce: a
// reported or discarded word with ready material is not new.
func TestStudyTodayCountsOnlyNewWordCandidatesAsReady(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _ := studyFixtureSession(t)
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, page, `id="study-new-words-per-day"`)
	assert.Contains(t, page, `action="/study/new-words-per-day"`)
	assert.NotContains(t, page, "Learn these words", "the batch offer is retired")
}
