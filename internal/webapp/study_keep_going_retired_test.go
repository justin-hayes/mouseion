package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// retiredKeepGoingFixtureState stringifies the fixture learner's stored Study
// state so a test can assert a retired Keep going address wrote nothing.
func retiredKeepGoingFixtureState(t *testing.T, store *fixtures.Store, now string) string {
	t.Helper()
	ctx := t.Context()
	progress, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	discards, err := store.ListStudyDiscards(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	events, err := store.ListStudyAlreadyKnownEvents(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	production, err := store.ListStudyProduction(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	choices, err := store.ListStudyProductionChoices(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	reports, err := store.ListOpenStudyReports(ctx, fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	plan, err := store.GetStudyDayPlan(ctx, fixtures.OwnerID, "de", now)
	if err != nil {
		plan = domain.StudyDayPlan{}
	}
	setting, err := store.StudyNewWordsPerDay(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	return fmt.Sprintf("progress=%+v\ndiscards=%+v\nevents=%+v\nproduction=%+v\nchoices=%+v\nreports=%+v\nplan=%+v\nsetting=%v",
		progress, discards, events, production, choices, reports, plan, setting)
}

// TestRetiredStudyKeepGoingAddressesRedirectToSession holds the old Keep going
// GET addresses: each redirects to the language's Today session with no query,
// using the path language, a valid ?language=, or the Last study language, and
// records nothing.
func TestRetiredStudyKeepGoingAddressesRedirectToSession(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, clock := studyFixtureSession(t)
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	before := retiredKeepGoingFixtureState(t, store, domain.StudyDay(clock.Now()))

	for _, tc := range []struct{ name, path, location string }{
		{"prefixed session", "/de/study/keep-going", "/de/study"},
		{"prefixed drops the answer and card query", "/de/study/keep-going?answer=1&keep-going=1&keep-going-start=1&card=card-1&production=1&context_kind=introducing&context_id=ctx-1", "/de/study"},
		{"unprefixed uses the Last study language", "/study/keep-going?answer=1", "/de/study"},
		{"unprefixed uses a valid language query", "/study/keep-going?language=de&card=card-1", "/de/study"},
		{"unavailable prefix falls back to the Last study language", "/nl/study/keep-going?answer=1", "/de/study"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := getAs(t, h, tc.path, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.path)
			assert.Equal(t, tc.location, response.Header().Get("Location"), tc.path)
		})
	}
	assert.Equal(t, before, retiredKeepGoingFixtureState(t, store, domain.StudyDay(clock.Now())), "retired page redirects write nothing")
}

// TestRetiredStudyKeepGoingFormPostsRedirectAndRecordNothing holds the old
// Keep going form posts: every shared Study action route carries its old
// keep-going marker, redirects to the language's session, and records nothing.
func TestRetiredStudyKeepGoingFormPostsRedirectOverFixtureStore(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		services.StudyAvailable = func(language string) bool { return language == "de" }
	})
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	before := retiredKeepGoingFixtureState(t, store, domain.StudyDay(clock.Now()))

	for _, tc := range []struct {
		name, path string
		form       url.Values
	}{
		{"old grade", "/study/grades", url.Values{"language": {"de"}, "keep-going": {"1"}, "progress": {"p-1"}, "reps": {"0"}, "grade": {"got-it"}}},
		{"old grade with reveal and card markers", "/study/grades", url.Values{"language": {"de"}, "keep-going": {"1"}, "keep-going-start": {"1"}, "card": {"p-1"}, "production": {"1"}, "context_kind": {"introducing"}, "progress": {"p-1"}, "reps": {"0"}, "grade": {"got-it"}}},
		{"old Already known", "/study/already-known", url.Values{"language": {"de"}, "keep-going": {"1"}, "progress": {"p-1"}, "reps": {"0"}}},
		{"old Discard", "/study/discards", url.Values{"language": {"de"}, "keep-going": {"1"}, "progress": {"p-1"}, "reps": {"0"}, "material": {"m-1"}}},
		{"old Discard Undo", "/study/discards/00000000-0000-0000-0000-000000000001/undo", url.Values{"language": {"de"}, "keep-going": {"1"}}},
		{"old Discard Restore", "/study/discards/00000000-0000-0000-0000-000000000001/restore", url.Values{"language": {"de"}, "keep-going": {"1"}}},
		{"old Report", "/study/reports", url.Values{"language": {"de"}, "keep-going": {"1"}, "progress": {"p-1"}, "reps": {"0"}, "material": {"m-1"}, "kind": {"wrong_word"}, "context_kind": {"introducing"}}},
		{"old Report Undo", "/study/reports/00000000-0000-0000-0000-000000000001/undo", url.Values{"language": {"de"}, "keep-going": {"1"}}},
		{"old Report Next", "/study/reports/00000000-0000-0000-0000-000000000001/next", url.Values{"language": {"de"}, "keep-going": {"1"}}},
		{"old Report Dismiss", "/study/reports/00000000-0000-0000-0000-000000000001/dismiss", url.Values{"language": {"de"}, "keep-going": {"1"}}},
		{"old Production grade", "/study/production/grades", url.Values{"language": {"de"}, "keep-going": {"1"}, "progress": {"p-1"}, "reps": {"0"}, "grade": {"got-it"}, "context_kind": {"introducing"}}},
		{"old Production choice", "/study/production/choices", url.Values{"language": {"de"}, "keep-going": {"1"}, "progress": {"p-1"}, "choice": {"exclude"}, "source": {"production"}}},
		{"old Production choice Undo with reveal markers", "/study/production/choices/undo", url.Values{"language": {"de"}, "keep-going": {"1"}, "card": {"p-1"}, "production": {"1"}, "context_kind": {"review-context"}, "context_id": {"ctx-1"}, "undo_token": {"token"}}},
		{"old Keep going start marker on a form", "/study/grades", url.Values{"language": {"de"}, "keep-going-start": {"1"}, "progress": {"p-1"}, "reps": {"0"}, "grade": {"got-it"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.form.Set("csrf_token", csrf)
			response := readingTestRequest(t, h, tc.path, tc.form, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.name)
			assert.Equal(t, "/de/study", response.Header().Get("Location"), tc.name)
			assert.Equal(t, before, retiredKeepGoingFixtureState(t, store, domain.StudyDay(clock.Now())), tc.name+" records nothing")
		})
	}

	// A forged CSRF token is refused before any redirect or write.
	forged := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {"forged"}, "language": {"de"}, "keep-going": {"1"}, "progress": {"p-1"}, "reps": {"0"}, "grade": {"got-it"},
	}, cookies)
	require.Equal(t, http.StatusForbidden, forged.Code)
	assert.Empty(t, forged.Header().Get("Location"))
	assert.Equal(t, before, retiredKeepGoingFixtureState(t, store, domain.StudyDay(clock.Now())))

	// An unserved language is refused before any redirect or write.
	unserved := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"la"}, "keep-going": {"1"}, "progress": {"p-1"}, "reps": {"0"}, "grade": {"got-it"},
	}, cookies)
	require.Equal(t, http.StatusNotFound, unserved.Code)
	assert.Empty(t, unserved.Header().Get("Location"))
	assert.Equal(t, before, retiredKeepGoingFixtureState(t, store, domain.StudyDay(clock.Now())))

	// A Today form without the old marker still reaches its action route.
	response := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {"missing"}, "reps": {"0"}, "grade": {"got-it"},
	}, cookies)
	require.Equal(t, http.StatusNotFound, response.Code, "the route still exists; only the old marker retires")
}
