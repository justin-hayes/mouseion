package webapp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyOverviewLanguageRow is the page's part for one language's overview row.
func studyOverviewLanguageRow(t *testing.T, page, language string) string {
	t.Helper()
	marker := `id="study-language-` + language + `"`
	start := strings.Index(page, marker)
	require.GreaterOrEqual(t, start, 0, "the overview lists %s: %s", language, page)
	rest := page[start:]
	if next := strings.Index(rest[len(marker):], `id="study-language-`); next >= 0 {
		return rest[:len(marker)+next]
	}
	return rest
}

// seedReadyBatch seeds two ready words in the fixture learner's German Study
// stream, so Today can offer them as a New-word batch.
func seedReadyBatch(t *testing.T, store *fixtures.Store) {
	t.Helper()
	require.NoError(t, store.SeedReadyStudyMaterial(fixtures.OwnerID, "de", 2))
	for i := range 2 {
		store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{
			StudyItem:   domain.WordItem("de", fmt.Sprintf("fixture-waiting-%d", i), "NOUN", ""),
			Occurrences: 3,
		})
	}
}

// postStudyStatus posts one Study status choice as the fixture learner. An
// empty token leaves it out, as a forged request would.
func postStudyStatus(t *testing.T, h http.Handler, cookies []*http.Cookie, token, language, status string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"language": {language}, "status": {status}}
	if token != "" {
		form.Set("csrf_token", token)
	}
	return performReadingRequest(t, h, http.MethodPost, "/study/status", form, cookies)
}

// A status choice persists, is shown on the overview, and changes no Study
// progress or material.
func TestStudyStatusChoicePersistsAndLeavesProgressAlone(t *testing.T) {
	t.Parallel()
	h, cookies, token, store := fixtureSessionWithStore(t, fixtures.NewStore(), nil)
	now := time.Now()
	store.SeedDueStudyReviews(fixtures.OwnerID, 2, now)
	require.NoError(t, store.SeedReadyStudyMaterial(fixtures.OwnerID, "de", 2))
	progressBefore, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	materialBefore, err := store.ListCurrentStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)

	response := postStudyStatus(t, h, cookies, token, "de", "paused")
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?status=paused&status_language=de", response.Header().Get("Location"))
	statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusPaused, statuses["de"])

	page := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
	assert.Contains(t, page, "German is now Paused.")

	progressAfter, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	materialAfter, err := store.ListCurrentStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, progressBefore, progressAfter, "Study progress is unchanged")
	assert.Equal(t, materialBefore, materialAfter, "Study material is unchanged")

	require.Equal(t, http.StatusSeeOther, postStudyStatus(t, h, cookies, token, "de", "maintaining").Code)
	statuses, err = store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusMaintaining, statuses["de"], "choosing again replaces the status")
}

// A status request the learner cannot make is refused and records nothing.
func TestStudyStatusRefusesRequestsItCannotCarryOut(t *testing.T) {
	t.Parallel()
	failing := func(services *Services) {
		services.StudyAvailable = func(language string) bool { return language != "it" }
	}
	h, cookies, token, store := fixtureSessionWithStore(t, fixtures.NewStore(), failing)

	t.Run("a missing CSRF token", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, postStudyStatus(t, h, cookies, "", "de", "paused").Code)
	})
	t.Run("a language Study does not serve", func(t *testing.T) {
		response := postStudyStatus(t, h, cookies, token, "it", "paused")
		require.Equal(t, http.StatusNotFound, response.Code)
	})
	t.Run("a language that is not one of the learner's", func(t *testing.T) {
		response := postStudyStatus(t, h, cookies, token, "el", "paused")
		require.Equal(t, http.StatusNotFound, response.Code)
	})
	t.Run("a status that does not exist", func(t *testing.T) {
		response := postStudyStatus(t, h, cookies, token, "de", "asleep")
		require.Equal(t, http.StatusBadRequest, response.Code)
	})
	t.Run("a refusal records nothing", func(t *testing.T) {
		statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		assert.Empty(t, statuses)
	})
}

// The status form is offered only for a language Study serves.
func TestStudyStatusControlIsOfferedOnlyForServedLanguages(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
		services.StudyAvailable = func(language string) bool { return language != "it" }
	})
	page := getAs(t, h, "/study", cookies).Body.String()
	assert.Contains(t, page, `aria-label="German Study status: Acquiring"`)
	assert.NotContains(t, page, `aria-label="Italian Study status:`)
}

// The notice names the status the saved row shows, never the one the query
// claims, and is left off for a language that is not listed or not served.
func TestStudyStatusNoticeFollowsTheSavedStatus(t *testing.T) {
	t.Parallel()
	rows := []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusPaused},
		{Language: "it", Label: "Italian", Available: true, Status: domain.StudyStatusAcquiring},
		{Language: "xx", Label: "Klingon", Available: false},
	}
	tests := []struct {
		name  string
		query url.Values
		want  string
	}{
		{
			name:  "a saved status is named from the row",
			query: url.Values{"status_language": {"de"}, "status": {"acquiring"}},
			want:  "German is now Paused.",
		},
		{
			name:  "the query's status decides whether there is a notice",
			query: url.Values{"status_language": {"de"}, "status": {"asleep"}},
		},
		{
			name:  "a language that is not listed gets no notice",
			query: url.Values{"status_language": {"fr"}, "status": {"paused"}},
		},
		{
			name:  "a language Study does not serve gets no notice",
			query: url.Values{"status_language": {"xx"}, "status": {"paused"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, studyStatusNotice(tt.query, rows))
		})
	}
}

// Today plans its ready new words under Acquiring; a fresh Maintaining or
// Paused plan holds none, and the overview's row counts the plan's new words.
func TestTodayPlansNoNewWordsUnderMaintainingOrPaused(t *testing.T) {
	t.Parallel()
	t.Run("an Acquiring Today plans and serves its ready new words", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore().WithStudyFrequencies(func(string) domain.StudyFrequencyTable { return nil })
		h, cookies, _, store := fixtureSessionWithStore(t, store, nil)
		seedReadyBatch(t, store)
		page := getAs(t, h, "/de/study", cookies).Body.String()
		assert.Contains(t, page, `id="study-card-heading"`, "Today serves the first planned new word")
		assert.NotContains(t, page, "Learn these words", "the batch offer is retired")
	})
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(func(string) domain.StudyFrequencyTable { return nil })
			h, cookies, token, store := fixtureSessionWithStore(t, store, nil)
			seedReadyBatch(t, store)
			require.Equal(t, http.StatusSeeOther, postStudyStatus(t, h, cookies, token, "de", string(status)).Code)

			page := getAs(t, h, "/de/study", cookies).Body.String()
			assert.Contains(t, page, `id="study-status-line"`)
			assert.Contains(t, page, "This language is "+status.Label())
			assert.Contains(t, page, `href="/de/study/details"`, "the line links to Study details to change it")
			assert.Contains(t, page, `id="study-finished"`, "no review is due, so Today is finished")
			assert.NotContains(t, page, "Learn these words")
			assert.NotContains(t, page, `id="study-idle"`)

			progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Empty(t, progress, "no word is introduced")
			overview := getAs(t, h, "/study", cookies).Body.String()
			row := studyOverviewLanguageRow(t, overview, "de")
			assert.Contains(t, row, "New words left in today's plan")
			assert.Contains(t, row, `study-overview__new-words">none`)
			assert.NotContains(t, row, "batches left")
		})
	}
}

// The retired batch take POST redirects to Today and records nothing under
// Maintaining and Paused.
func TestRetiredTakePostRedirectsAndRecordsNothing(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(func(string) domain.StudyFrequencyTable { return nil })
			h, cookies, token, store := fixtureSessionWithStore(t, store, nil)
			seedReadyBatch(t, store)
			require.Equal(t, http.StatusSeeOther, postStudyStatus(t, h, cookies, token, "de", string(status)).Code)
			require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
			progressBefore, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			planBefore, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(time.Now()))
			require.NoError(t, err)

			response := performReadingRequest(t, h, http.MethodPost, "/study/batches/take", url.Values{"language": {"de"}, "csrf_token": {token}}, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study", response.Header().Get("Location"))
			progressAfter, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Equal(t, progressBefore, progressAfter, "no progress is written")
			planAfter, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(time.Now()))
			require.NoError(t, err)
			assert.Equal(t, planBefore, planAfter, "the plan is unchanged")
		})
	}
}

// A status change re-plans the rest of today through the store-alone path
// used by a session with no Study service: unchosen new words leave with reason
// status, a shown card stays, and no progress is written. Switching back to
// Acquiring restores the same tombstoned row.
func TestStatusChangeReplansTodayAndLeavesProgressAlone(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(func(string) domain.StudyFrequencyTable { return nil })
			h, cookies, token, store := fixtureSessionWithStore(t, store, func(services *Services) {
				services.Clock = func() time.Time { return now }
			})
			seedReadyBatch(t, store)
			page := getAs(t, h, "/de/study", cookies).Body.String()
			require.Contains(t, page, `id="study-card-heading"`, "the Acquiring Today serves its plan's first new word")
			progressBefore, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			require.Len(t, progressBefore, 1)
			planBefore, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now))
			require.NoError(t, err)
			require.Len(t, planBefore.Items, 2)
			require.False(t, planBefore.Items[0].ShownAt.IsZero(), "the first entry was served and shown")

			require.Equal(t, http.StatusSeeOther, postStudyStatus(t, h, cookies, token, "de", string(status)).Code)
			progressAfter, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Equal(t, progressBefore, progressAfter, "the status change writes no progress")
			planAfter, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now))
			require.NoError(t, err)
			require.Len(t, planAfter.Items, 2, "the plan keeps its history")
			assert.True(t, planAfter.Items[0].Active(), "a shown new word stays active")
			assert.Equal(t, planBefore.Items[0].Position, planAfter.Items[0].Position)
			assert.Equal(t, domain.StudyDayPlanRemovedStatus, planAfter.Items[1].RemovedReason, "the unshown new word leaves with reason status")
			assert.True(t, now.Equal(planAfter.Items[1].RemovedAt))
			assert.Equal(t, planBefore.Items[1].Position, planAfter.Items[1].Position, "the tombstone keeps its position")
			assert.Equal(t, 1, planAfter.Remaining())

			require.Equal(t, http.StatusSeeOther, postStudyStatus(t, h, cookies, token, "de", "acquiring").Code)
			restored, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now))
			require.NoError(t, err)
			assert.True(t, restored.Items[1].Active(), "switching back restores the same row")
			assert.Equal(t, planBefore.Items[1].ID, restored.Items[1].ID)
			assert.Equal(t, 2, restored.Remaining())
		})
	}
}

// A status change through the fixture Study service re-plans today's plan,
// ensuring it exists under the new status when none was made yet.
func TestStudyStatusChangeThroughFixtureStudyServiceReplans(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	seedReadyBatch(t, store)
	now := clock.Now()
	require.Equal(t, http.StatusSeeOther, postStudyStatus(t, h, cookies, csrf, "de", "maintaining").Code)
	statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusMaintaining, statuses["de"])
	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now))
	require.NoError(t, err)
	assert.Empty(t, plan.Items, "a fresh Maintaining plan holds no new words")
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "no progress is written")
}
