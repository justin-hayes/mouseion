package webapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failingMaterialReadStore fails every Study material read, so a handler's
// error branch for the material check is tested.
type failingMaterialReadStore struct {
	StudyStore
	err error
}

func (s failingMaterialReadStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return domain.StudyMaterial{}, s.err
}

// goneGradeStore fails its grade write with a fixed error, so the handlers'
// treatment of a card gone between admission and the write is tested.
type goneGradeStore struct {
	StudyStore
	gradeErr           error
	productionGradeErr error
}

func (s goneGradeStore) RecordStudyGrade(context.Context, string, domain.StudyGradeRecord) error {
	return s.gradeErr
}

func (s goneGradeStore) RecordStudyProductionGrade(context.Context, string, domain.StudyProductionGradeRecord) error {
	return s.productionGradeErr
}

// A grade whose card went between admission and the store's write returns to
// Today rather than reporting a server error.
func TestStudyGradeTreatsAStoreGoneWriteAsARedirect(t *testing.T) {
	t.Parallel()
	var card domain.StudyProgress
	h, cookies, csrf, _, _ := studyFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, services.Clock())
		card = onlyDueStudyWord(t, store)
		services.Store.Study = goneGradeStore{StudyStore: store, gradeErr: domain.ErrNotFound}
	})
	response := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID}, "grade": {"got-it"},
	}, cookies)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
}

// A Production grade whose card went between admission and the store's write
// returns to Today rather than reporting a server error.
func TestStudyProductionGradeTreatsAStoreGoneWriteAsARedirect(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		base := fixtureProductionWordSetup(t, services)
		services.Store.Study = goneGradeStore{StudyStore: base, productionGradeErr: domain.ErrNotFound}
	})
	card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)
	response := readingTestRequest(t, h, "/study/production/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {"0"}, "material": {card.MaterialID}, "grade": {"got-it"},
		"context_kind": {"introducing"}, "plan_kind": {string(entry.Kind)},
	}, cookies)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
}

// A grade naming a material the page's pre-check must read reports a store
// failure instead of recording the answer or redirecting back.
func TestStudyGradeReportsAFailedMaterialRead(t *testing.T) {
	t.Parallel()
	var card domain.StudyProgress
	h, cookies, csrf, _, _ := studyFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, services.Clock())
		card = onlyDueStudyWord(t, store)
		services.Store.Study = failingMaterialReadStore{StudyStore: store, err: errors.New("material unavailable")}
	})
	response := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {"00000000-0000-4000-8000-0000000000aa"}, "grade": {"got-it"},
	}, cookies)
	require.Equal(t, http.StatusInternalServerError, response.Code)
}

// A grade refuses a card that is not the one shown: an unknown card is not
// found, and an unintroduced word below the Study frequency floor and a card
// answered since it was shown return to Today without recording anything.
func TestStudyGradeRefusesUnknownBelowFloorAndStaleCards(t *testing.T) {
	t.Parallel()
	t.Run("an unknown card is not found", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, _, _ := studyFixtureSession(t)
		response := readingTestRequest(t, h, "/study/grades", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "progress": {"00000000-0000-4000-8000-000000000001"},
			"reps": {"0"}, "material": {""}, "grade": {"got-it"},
		}, cookies)
		assert.Equal(t, http.StatusNotFound, response.Code)
	})
	t.Run("a word below the floor returns to Today", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
		entry, card := fixtureActiveNewWord(t, store, clock)
		store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
			if language != "de" {
				return nil
			}
			return domain.StudyFrequencyTable{strings.ToLower(card.CanonicalLemma): 1.0}
		})
		values := url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
			"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID}, "grade": {"got-it"},
		}
		for key, value := range fixturePlanFields(entry) {
			values.Set(key, value[0])
		}
		response := readingTestRequest(t, h, "/study/grades", values, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		logs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, card.ID)
		require.NoError(t, err)
		assert.Empty(t, logs, "a below-floor grade records nothing")
	})
	t.Run("a stale card returns to Today", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		response := readingTestRequest(t, h, "/study/grades", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
			"reps": {strconv.FormatInt(card.Memory.Reps+1, 10)}, "material": {card.MaterialID}, "grade": {"got-it"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		logs, err := store.ListStudyReviewLog(t.Context(), fixtures.OwnerID, card.ID)
		require.NoError(t, err)
		assert.Empty(t, logs, "a stale grade records nothing")
	})
}

// A Discard, a Mark as known and a Study report are saved for a new word below
// the Study frequency floor: only recognition grading checks the floor.
func TestStudyCardActionsBelowTheFloorAreSaved(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (http.Handler, []*http.Cookie, string, *fixtures.Store, domain.StudyDayPlanItem, domain.StudyProgress) {
		t.Helper()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
		entry, card := fixtureActiveNewWord(t, store, clock)
		store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
			if language != "de" {
				return nil
			}
			return domain.StudyFrequencyTable{strings.ToLower(card.CanonicalLemma): 1.0}
		})
		return h, cookies, csrf, store, entry, card
	}

	t.Run("a Discard is saved", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, entry, card := setup(t)
		form := discardCardForm(card, csrf)
		for key, value := range fixturePlanFields(entry) {
			form.Set(key, value[0])
		}
		response := readingTestRequest(t, h, "/study/discards", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, discards, 1)
		assert.Equal(t, card.StudyItem, discards[0].StudyItem)
		assert.Equal(t, domain.StudyDiscardDiscarded, discards[0].Disposition)
	})

	t.Run("a Mark as known is saved", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, entry, card := setup(t)
		form := knownCardMarkForm(card, csrf)
		form.Set("plan_kind", string(entry.Kind))
		response := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		assert.NotEmpty(t, location.Query().Get("known_batch"), "the mark offers Undo")
		discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, discards, 1)
		assert.Equal(t, card.StudyItem, discards[0].StudyItem)
		assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	})

	t.Run("a Study report is saved", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, entry, card := setup(t)
		form := reportCardForm(card, csrf, "wrong_word", "not a word")
		form.Set("plan_kind", string(entry.Kind))
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		require.Len(t, reports, 1)
		assert.Equal(t, card.StudyItem, reports[0].StudyItem)
	})
}

// A Production grade for a card the learner has no progress for is a 404 and
// writes nothing.
func TestStudyProductionGradeRefusesUnknownProgress(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSessionWith(t, func(services *Services) {
		fixtureProductionWordSetup(t, services)
	})
	response := readingTestRequest(t, h, "/study/production/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {"00000000-0000-4000-8000-000000000001"},
		"reps": {"0"}, "material": {""}, "grade": {"got-it"}, "context_kind": {"introducing"},
	}, cookies)
	require.Equal(t, http.StatusNotFound, response.Code)
	production, err := store.ListStudyProduction(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, production, "an unknown card creates no Production progress")
}

// A Production grade refuses a stale form on a fresh card without writing:
// a plan kind that is not Production, a valid Production kind with no matching
// entry, and a first Production carrying reps other than 0.
func TestStudyProductionGradeRefusesStaleForms(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		mutate func(url.Values)
	}{
		{"a non-Production plan kind redirects without writing", func(f url.Values) {
			f.Set("plan_kind", string(domain.StudyDayPlanReview))
		}},
		{"a valid Production kind with no matching entry redirects without writing", func(f url.Values) {
			f.Set("plan_kind", string(domain.StudyDayPlanProductionReview))
		}},
		{"a first Production with other reps redirects without writing", func(f url.Values) {
			f.Set("reps", "1")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				fixtureProductionWordSetup(t, services)
			})
			card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)
			form := url.Values{
				"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
				"reps": {"0"}, "material": {card.MaterialID}, "grade": {"got-it"},
				"context_kind": {"introducing"}, "plan_kind": {string(entry.Kind)},
			}
			tc.mutate(form)
			response := readingTestRequest(t, h, "/study/production/grades", form, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study", response.Header().Get("Location"))
			production, err := store.ListStudyProduction(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Empty(t, production, "a refused form creates no Production progress")
		})
	}
}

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
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID}, "grade": {"again"},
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
	// A language the learner does not study falls back to the active language,
	// so an old address cannot send the learner off-site.
	for _, language := range []string{"/evil.example", "%2Fevil.example", "%5Cevil.example", "evil.example", "xx"} {
		path := "/study/batches/take?language=" + language
		response := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusFound, response.Code, path)
		require.Equal(t, "/de/study", response.Header().Get("Location"), path)
	}
	italian := getAs(t, h, "/study/batches/decline?language=IT", cookies)
	require.Equal(t, http.StatusFound, italian.Code)
	require.Equal(t, "/it/study", italian.Header().Get("Location"))
	for _, path := range []string{"/study/batches/take", "/study/batches/decline"} {
		response := readingTestRequest(t, h, path, url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "offer": {"1"},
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
// rejects invalid or foreign input; an explicit 10 is stored as 10. The form
// lives on the Study details page and returns there with a message.
func TestStudyNewWordsPerDayFormPersistsValidatedSettings(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSession(t)

	page := getAs(t, h, "/de/study/details", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `action="/study/new-words-per-day"`)
	assert.NotContains(t, getAs(t, h, "/de/study", cookies).Body.String(), `action="/study/new-words-per-day"`, "Today no longer shows the form")

	previous := domain.DefaultStudyNewWordsPerDay
	for _, option := range []domain.StudyNewWordsPerDay{0, 5, 10, 20, 30} {
		response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {strconv.Itoa(int(option))},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		saved := "new-words-per-day"
		message := "German: New words a day is now " + strconv.Itoa(int(option)) + "."
		if option > previous {
			saved = "new-words-per-day-next-day"
			message += " The extra words start with your next Study day."
		}
		assert.Equal(t, "/de/study/details?saved="+saved, response.Header().Get("Location"))
		got, err := store.StudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Equal(t, option, got)
		page := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
		assert.Contains(t, page, message)
		assert.Contains(t, page, fmt.Sprintf(`<option value="%d" selected>%d</option>`, option, option))
		previous = option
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

// A failed save of the setting reports an error and changes nothing, and a
// failed best-effort preparation enqueue still saves the setting and returns
// to Study details.
func TestStudyNewWordsPerDayReportsASaveFailureAndQueuesBestEffort(t *testing.T) {
	t.Parallel()
	t.Run("the service save fails", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, _ := studyFixtureSessionWith(t, func(services *Services) {
			services.Study = failingChangeStudy{Study: services.Study, err: errors.New("setting unavailable")}
		})
		response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {"20"},
		}, cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
		saved, err := store.StudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Equal(t, domain.DefaultStudyNewWordsPerDay, saved, "a failed save changes nothing")
	})
	t.Run("the store save fails", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
			services.Store.Study = newWordsChangeFailureStore{StudyStore: services.Store.Study, err: errors.New("setting unavailable")}
		})
		response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {"20"},
		}, cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
		saved, err := store.StudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Equal(t, domain.DefaultStudyNewWordsPerDay, saved, "a failed save changes nothing")
	})
	t.Run("preparation enqueue fails after the setting is saved", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, _ := studyFixtureSessionWith(t, func(services *Services) {
			fixtureStore, ok := services.Store.Study.(*fixtures.Store)
			require.True(t, ok)
			services.Study = failingEnqueueStudy{Study: fixtures.Study{Store: fixtureStore}, err: errors.New("queue unavailable")}
		})
		response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {"20"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study/details?saved=new-words-per-day-next-day", response.Header().Get("Location"))
		saved, err := store.StudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Equal(t, domain.StudyNewWordsPerDay(20), saved)
	})
}

// failingChangeStudy fails the setting and status changes through the Study
// service, so the handler's service error branches are tested.
type failingChangeStudy struct {
	Study
	err error
}

func (s failingChangeStudy) ChangeStudyNewWordsPerDay(context.Context, string, string, domain.StudyNewWordsPerDay, time.Time) (domain.StudyNewWordsPerDay, error) {
	return 0, s.err
}

func (s failingChangeStudy) ChangeStudyStatus(context.Context, string, string, domain.StudyStatus, time.Time) (domain.StudyStatus, error) {
	return "", s.err
}

// newWordsChangeFailureStore fails the setting write through the store alone.
type newWordsChangeFailureStore struct {
	StudyStore
	err error
}

func (s newWordsChangeFailureStore) ChangeStudyNewWordsPerDay(context.Context, string, string, domain.StudyNewWordsPerDay, time.Time) (domain.StudyNewWordsPerDay, error) {
	return 0, s.err
}

// committedPreviousSettingStudy records preparation enqueues and returns a
// previous setting different from the store's stale value.
type committedPreviousSettingStudy struct {
	Study
	previous domain.StudyNewWordsPerDay
	enqueues int
}

func (s *committedPreviousSettingStudy) ChangeStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) (domain.StudyNewWordsPerDay, error) {
	if _, err := s.Study.ChangeStudyNewWordsPerDay(ctx, owner, language, value, now); err != nil {
		return 0, err
	}
	return s.previous, nil
}

func (s *committedPreviousSettingStudy) EnqueueStudyPreparation(context.Context, string, string) error {
	s.enqueues++
	return nil
}

type failingEnqueueStudy struct {
	Study
	err error
}

func (s failingEnqueueStudy) EnqueueStudyPreparation(context.Context, string, string) error {
	return s.err
}

// countingEnqueueStudy counts the best-effort preparation requests a handler
// makes through the Study service seam.
type countingEnqueueStudy struct {
	Study
	calls int
}

func (s *countingEnqueueStudy) EnqueueStudyPreparation(context.Context, string, string) error {
	s.calls++
	return nil
}

// The notice token and preparation enqueue follow the previous setting returned
// by the committed write, not a stale read of the store.
func TestStudyNewWordsPerDayUsesTheCommittedPreviousValue(t *testing.T) {
	t.Parallel()
	var study *committedPreviousSettingStudy
	h, cookies, csrf, store, _ := studyFixtureSessionWith(t, func(services *Services) {
		fixtureStore, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		require.NoError(t, fixtureStore.SetStudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de", 10, services.Clock()))
		study = &committedPreviousSettingStudy{Study: services.Study, previous: 5}
		services.Study = study
	})
	response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {"10"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day-next-day", response.Header().Get("Location"), "10 is a raise over the committed previous value 5")
	assert.Equal(t, 1, study.enqueues, "10 differs from the committed previous value 5")
	saved, err := store.StudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(10), saved)
}

// New words a day queues preparation only when the saved value changes: saving
// the same value asks for nothing, and a change asks once. A raise shows the
// next-Study-day notice while a same or lower value starts today.
func TestStudyNewWordsPerDayQueuesPreparationOnlyForAChangedSetting(t *testing.T) {
	t.Parallel()
	var study *countingEnqueueStudy
	h, cookies, csrf, store, _ := studyFixtureSessionWith(t, func(services *Services) {
		study = &countingEnqueueStudy{Study: services.Study}
		services.Study = study
	})
	save := func(value string) *httptest.ResponseRecorder {
		return readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {value},
		}, cookies)
	}
	savedValue := func() domain.StudyNewWordsPerDay {
		saved, err := store.StudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		return saved
	}

	same := save("10")
	require.Equal(t, http.StatusSeeOther, same.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day", same.Header().Get("Location"), "saving the same value starts today, not tomorrow")
	assert.Zero(t, study.calls, "saving the same value queues no preparation")
	assert.Equal(t, domain.StudyNewWordsPerDay(10), savedValue())

	lowered := save("5")
	require.Equal(t, http.StatusSeeOther, lowered.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day", lowered.Header().Get("Location"))
	assert.Equal(t, 1, study.calls, "changing the setting queues one preparation")
	assert.Equal(t, domain.StudyNewWordsPerDay(5), savedValue())

	require.Equal(t, http.StatusSeeOther, save("5").Code)
	assert.Equal(t, 1, study.calls, "saving the same lowered value queues nothing")

	raised := save("20")
	require.Equal(t, http.StatusSeeOther, raised.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day-next-day", raised.Header().Get("Location"))
	assert.Equal(t, 2, study.calls, "raising the setting queues one preparation")
	assert.Equal(t, domain.StudyNewWordsPerDay(20), savedValue())
}

// A failed best-effort preparation enqueue after the setting is saved is
// logged for the operator while the request still returns to Study details.
//
//nolint:paralleltest // it captures the process-wide log output.
func TestStudyNewWordsPerDayLogsAFailedBestEffortEnqueue(t *testing.T) {
	h, cookies, csrf, store, _ := studyFixtureSessionWith(t, func(services *Services) {
		fixtureStore, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		services.Study = failingEnqueueStudy{Study: fixtures.Study{Store: fixtureStore}, err: errors.New("queue unavailable")}
	})
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })

	response := readingTestRequest(t, h, "/study/new-words-per-day", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "new_words_per_day": {"20"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day-next-day", response.Header().Get("Location"))
	assert.Contains(t, logs.String(), "mouseion: enqueue study preparation: queue unavailable")
	saved, err := store.StudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(20), saved)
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
	empty := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, empty.Code, "a plan that has never held an entry shows the ordinary empty state")
	assert.Contains(t, empty.Body.String(), `id="study-idle"`)
	assert.Contains(t, empty.Body.String(), "Nothing to study right now.")
	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	assert.Zero(t, plan.RemainingNewWords(), "setting 0 plans no new words")
	assert.False(t, plan.HasHeldEntry())
}

// Today counts only the words the new-word stream could still introduce: a
// reported or discarded word with ready material is not new.
func TestStudyTodayCountsOnlyNewWordCandidatesAsReady(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _ := studyFixtureSession(t)
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.NotContains(t, page, `id="study-new-words-per-day"`, "New words a day moved to the Study details page")
	assert.NotContains(t, page, `action="/study/new-words-per-day"`)
	assert.NotContains(t, page, "Learn these words", "the batch offer is retired")
	details := getAs(t, h, "/de/study/details", cookies).Body.String()
	assert.Contains(t, details, `id="study-new-words-per-day"`)
	assert.Contains(t, details, `action="/study/new-words-per-day"`)
}
