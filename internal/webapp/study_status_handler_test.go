package webapp

import (
	"context"
	"errors"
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

// A status choice persists, is shown on the details page and the overview row,
// and changes no Study progress or material.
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
	assert.Equal(t, "/de/study/details?saved=status", response.Header().Get("Location"))
	statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusPaused, statuses["de"])

	page := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
	assert.Contains(t, page, "German is now Paused.")
	assert.Contains(t, getAs(t, h, "/study", cookies).Body.String(), "Study status: Paused")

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

// The status form is offered only on the Study details page of a language
// Study serves, never on the overview row.
func TestStudyStatusControlIsOfferedOnlyForServedLanguages(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
		services.StudyAvailable = func(language string) bool { return language != "it" }
	})
	overview := getAs(t, h, "/study", cookies).Body.String()
	assert.NotContains(t, overview, `aria-label="German Study status: Acquiring"`)
	assert.NotContains(t, overview, `action="/study/status"`)
	details := getAs(t, h, "/de/study/details", cookies).Body.String()
	assert.Contains(t, details, `aria-label="German Study status: Acquiring"`)
	assert.Equal(t, http.StatusNotFound, getAs(t, h, "/it/study/details", cookies).Code)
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

			done := getAs(t, h, "/de/study", cookies)
			require.Equal(t, http.StatusOK, done.Code, "no review is due, so Today shows its ordinary empty state")
			assert.NotContains(t, done.Body.String(), "study-card-heading")
			details := getAs(t, h, "/de/study/details", cookies).Body.String()
			assert.Contains(t, details, `aria-label="German Study status: `+status.Label()+`"`)
			assert.NotContains(t, details, "Learn these words")

			progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Empty(t, progress, "no word is introduced")
			overview := getAs(t, h, "/study", cookies).Body.String()
			row := studyOverviewLanguageRow(t, overview, "de")
			assert.NotContains(t, row, "New words left in today's plan")
			assert.NotContains(t, row, `study-overview__new-words`)
			assert.Contains(t, row, "Study status: "+status.Label())
			assert.Contains(t, row, `href="/de/study/details"`)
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
			done := getAs(t, h, "/de/study", cookies)
			require.Equal(t, http.StatusOK, done.Code, "a plan that has never held an entry shows its ordinary empty state")
			assert.NotContains(t, done.Body.String(), "study-card-heading")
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
// Acquiring restores nothing that day.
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

			response := postStudyStatus(t, h, cookies, token, "de", "acquiring")
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study/details?saved=status-next-day", response.Header().Get("Location"))
			restored, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now))
			require.NoError(t, err)
			assert.Equal(t, planAfter, restored, "switching back restores nothing that day")
			assert.Equal(t, domain.StudyDayPlanRemovedStatus, restored.Items[1].RemovedReason, "the same row stays a status tombstone")
			assert.Equal(t, planBefore.Items[1].ID, restored.Items[1].ID)
			assert.Equal(t, 1, restored.Remaining())
			page = getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
			assert.Contains(t, page, "German is now Acquiring. New cards start with your next Study day.")
		})
	}
}

// The notice token follows the status transition: moves toward Acquiring say
// new cards start with the next Study day; other transitions keep the old
// message.
func TestStudyStatusNoticeTokenFollowsTheTransition(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name             string
		previous, status domain.StudyStatus
		saved, notice    string
	}{
		{"acquiring to paused", domain.StudyStatusAcquiring, domain.StudyStatusPaused, "status", "German is now Paused."},
		{"acquiring to maintaining", domain.StudyStatusAcquiring, domain.StudyStatusMaintaining, "status", "German is now Maintaining."},
		{"maintaining to paused", domain.StudyStatusMaintaining, domain.StudyStatusPaused, "status", "German is now Paused."},
		{"paused to maintaining", domain.StudyStatusPaused, domain.StudyStatusMaintaining, "status-next-day", "German is now Maintaining. New cards start with your next Study day."},
		{"paused to acquiring", domain.StudyStatusPaused, domain.StudyStatusAcquiring, "status-next-day", "German is now Acquiring. New cards start with your next Study day."},
		{"maintaining to acquiring", domain.StudyStatusMaintaining, domain.StudyStatusAcquiring, "status-next-day", "German is now Acquiring. New cards start with your next Study day."},
		{"acquiring to acquiring", domain.StudyStatusAcquiring, domain.StudyStatusAcquiring, "status", "German is now Acquiring."},
		{"paused to paused", domain.StudyStatusPaused, domain.StudyStatusPaused, "status", "German is now Paused."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(func(string) domain.StudyFrequencyTable { return nil })
			h, cookies, token, store := fixtureSessionWithStore(t, store, func(services *Services) {
				services.Clock = func() time.Time { return now }
			})
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", tc.previous, now))
			response := postStudyStatus(t, h, cookies, token, "de", string(tc.status))
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study/details?saved="+tc.saved, response.Header().Get("Location"))
			page := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
			assert.Contains(t, page, tc.notice)
		})
	}
}

// A failed status write reports an error and records nothing, through the
// store alone and through the Study service.
func TestStudyStatusReportsASaveFailureAndRecordsNothing(t *testing.T) {
	t.Parallel()
	t.Run("through the store", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		h, cookies, token, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = failingChangeStatusStore{StudyStore: services.Store.Study, err: errors.New("status unavailable")}
		})
		response := postStudyStatus(t, h, cookies, token, "de", "paused")
		assert.Equal(t, http.StatusInternalServerError, response.Code)
		statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		assert.Empty(t, statuses, "a failed save records no status")
	})
	t.Run("through the Study service", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		h, cookies, token, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Study = failingChangeStudy{Study: fixtures.Study{Store: store}, err: errors.New("status unavailable")}
		})
		response := postStudyStatus(t, h, cookies, token, "de", "paused")
		assert.Equal(t, http.StatusInternalServerError, response.Code)
		statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		assert.Empty(t, statuses, "a failed save records no status")
	})
}

type failingChangeStatusStore struct {
	StudyStore
	err error
}

func (s failingChangeStatusStore) ChangeStudyStatus(context.Context, string, string, domain.StudyStatus, time.Time) (domain.StudyStatus, error) {
	return "", s.err
}

// committedPreviousStatusStore returns a stale Acquiring status read while its
// committed write reports the previous status Paused.
type committedPreviousStatusStore struct {
	StudyStore
	previous domain.StudyStatus
}

func (s committedPreviousStatusStore) StudyLanguageStatuses(context.Context, string) (map[string]domain.StudyStatus, error) {
	return map[string]domain.StudyStatus{"de": domain.StudyStatusAcquiring}, nil
}

func (s committedPreviousStatusStore) ChangeStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) (domain.StudyStatus, error) {
	if _, err := s.StudyStore.ChangeStudyStatus(ctx, owner, language, status, now); err != nil {
		return "", err
	}
	return s.previous, nil
}

// The notice token follows the previous status returned by the committed
// write, not a stale read of the store.
func TestStudyStatusNoticeUsesTheCommittedPreviousStatus(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	h, cookies, token, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Store.Study = committedPreviousStatusStore{StudyStore: store, previous: domain.StudyStatusPaused}
	})
	response := postStudyStatus(t, h, cookies, token, "de", "acquiring")
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=status-next-day", response.Header().Get("Location"), "Paused to Acquiring moves toward Acquiring")
}

// A status change through the fixture Study service records the status and
// makes no daily plan when none was made yet; the plan follows A4 when a page
// ensures it.
func TestStudyStatusChangeThroughFixtureStudyServiceLeavesMissingPlanUnmade(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	seedReadyBatch(t, store)
	now := clock.Now()
	require.Equal(t, http.StatusSeeOther, postStudyStatus(t, h, cookies, csrf, "de", "maintaining").Code)
	statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusMaintaining, statuses["de"])
	_, err = store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now))
	require.ErrorIs(t, err, domain.ErrNotFound, "a status change makes no plan when none exists")
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "no progress is written")
}
