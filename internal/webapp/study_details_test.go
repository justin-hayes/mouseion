package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderStudyDetailsPage(t *testing.T, view studyDetailsView) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, StudyDetailsPage(domain.User{Username: "learner"}, "csrf", view).Render(t.Context(), &body))
	return body.String()
}

// The Study details page holds the language's settings and links: the Study
// status control, New words a day, the Checklist link with its figures,
// Reported words, Discarded words and Study evidence.
func TestStudyDetailsPageRendersSettingsAndLinks(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "de", LanguageLabel: "German",
		Status: domain.StudyStatusPaused, NewWordsPerDay: 20,
		Checklist: &studyChecklistEntry{
			ComingUp:   &studyChecklistComingUpFigures{BookTitle: "Der lange Weg nach Hause", Words: 12},
			MostCommon: &studyChecklistMostCommonFigures{Waiting: 2, Checked: 0},
		},
		Discarded: 3,
		Notice:    "German is now Paused.",
	})

	assert.Contains(t, page, `href="/de/study"`, "back link to the language's Study page")
	assert.Contains(t, page, `id="study-details-notice"`)
	assert.Contains(t, page, "German is now Paused.")
	assert.Contains(t, page, `action="/study/status"`)
	assert.Contains(t, page, `name="origin" value="details"`)
	assert.Contains(t, page, `aria-label="German Study status: Paused"`)
	assert.Contains(t, page, `name="status" value="paused" aria-pressed="true" disabled`)
	assert.Contains(t, page, "Today offers its reviews and finishes; no new words.")
	assert.Contains(t, page, `id="study-new-words-per-day-heading"`)
	assert.Contains(t, page, `action="/study/new-words-per-day"`)
	assert.Contains(t, page, `<option value="20" selected>20</option>`)
	assert.Contains(t, page, `href="/de/study/reports"`)
	assert.Contains(t, page, `aria-label="Reported words in German"`)
	assert.Contains(t, page, `href="/de/study/checklist"`)
	assert.Contains(t, page, `aria-label="Checklist for German: 12 coming up in Der lange Weg nach Hause · 2 common words to check · 0 words checked"`)
	assert.Contains(t, page, `id="study-checklist-link-coming-up"`)
	assert.Contains(t, page, `id="study-checklist-link-most-common">2 common words to check · 0 words checked`)
	assert.Contains(t, page, `href="/de/corpus#study-discards-heading"`)
	assert.Contains(t, page, `aria-label="Discarded words in German, 3 items"`)
	assert.Contains(t, page, `Discarded words<span class="metadata">3 items</span>`)
	assert.Contains(t, page, `href="/de/study/evidence"`)
	assert.Contains(t, page, `aria-label="Study evidence for German"`)
}

func TestStudyDetailsPageOmitsTheChecklistLinkWhenNoSourceIsOffered(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "la", LanguageLabel: "Latin", Status: domain.StudyStatusAcquiring,
		NewWordsPerDay: domain.DefaultStudyNewWordsPerDay,
	})
	assert.NotContains(t, page, `href="/la/study/checklist"`)
	assert.NotContains(t, page, `class="study-overview__checklist"`)
	assert.Contains(t, page, `aria-label="Discarded words in Latin, none"`)
}

// The confirmation is derived from saved state for allowlisted saved values
// only; the query's text is never reflected.
func TestStudyDetailsNoticeComesOnlyFromAllowlistedSavedState(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		query url.Values
		want  string
	}{
		"a saved status names the persisted status": {
			query: url.Values{"saved": {"status"}},
			want:  "German is now Paused.",
		},
		"a saved new-words setting names the persisted value": {
			query: url.Values{"saved": {"new-words-per-day"}},
			want:  "German: New words a day is now 20.",
		},
		"another saved value gets no notice": {
			query: url.Values{"saved": {"<script>alert(1)</script>"}},
		},
		"no saved value gets no notice": {query: url.Values{"message": {"anything"}}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := studyDetailsNotice(tc.query, "German", domain.StudyStatusPaused, 20)
			assert.Equal(t, tc.want, got)
		})
	}
}

// The Study status form on the details page returns there with a message from
// the persisted status; the overview form keeps its own return.
func TestStudyStatusFormReturnsToDetailsWhenOriginIsDetails(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSession(t)
	response := readingTestRequest(t, h, "/study/status", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "status": {"paused"}, "origin": {"details"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=status", response.Header().Get("Location"))
	statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusPaused, statuses["de"])
	page := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
	assert.Contains(t, page, "German is now Paused.")
	assert.Contains(t, page, `name="status" value="paused" aria-pressed="true" disabled`)

	// Without origin=details the overview form redirects to the overview.
	response = readingTestRequest(t, h, "/study/status", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "status": {"acquiring"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?status=acquiring&status_language=de", response.Header().Get("Location"))
}

// Opening Study details prepares nothing, records nothing, and keeps the Last
// study language.
func TestStudyDetailsIsReadOnlyOverTheFixtureStore(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, clock := studyFixtureSession(t)
	now := clock.Now()
	require.NoError(t, store.SetActiveStudyLanguage(t.Context(), fixtures.OwnerID, "it"))
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "de", 2, now)

	for range 2 {
		response := getAs(t, h, "/de/study/details", cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), "Study details")
	}
	stored, err := store.GetStoredActiveStudyLanguage(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, "it", stored, "opening Study details does not record the Last study language")
	_, err = store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now))
	assert.ErrorIs(t, err, domain.ErrNotFound, "opening Study details makes no daily plan")
}

// plannedNewWordsReadOnly reads reservations from the existing plan without
// making one, and reports a plan read failure.
func TestStudyDetailsPlannedNewWordsReadOnly(t *testing.T) {
	t.Parallel()
	t.Run("no Study store reads no reservations", func(t *testing.T) {
		t.Parallel()
		h := &Handler{}
		reserved, err := h.plannedNewWordsReadOnly(t.Context(), "owner", "de", time.Now())
		require.NoError(t, err)
		assert.Empty(t, reserved)
	})
	t.Run("a failed plan read is reported", func(t *testing.T) {
		t.Parallel()
		h := &Handler{services: Services{Store: StoreDependencies{Study: detailsPlanReadFailure{}}}}
		_, err := h.plannedNewWordsReadOnly(t.Context(), "owner", "de", time.Now())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "plan unavailable")
	})
	t.Run("a missing plan reads no reservations", func(t *testing.T) {
		t.Parallel()
		h := &Handler{services: Services{Store: StoreDependencies{Study: fixtures.NewStore()}}}
		reserved, err := h.plannedNewWordsReadOnly(t.Context(), fixtures.OwnerID, "de", time.Now())
		require.NoError(t, err)
		assert.Empty(t, reserved)
	})
}

type detailsPlanReadFailure struct{ StudyStore }

func (detailsPlanReadFailure) GetStudyDayPlan(context.Context, string, string, string) (domain.StudyDayPlan, error) {
	return domain.StudyDayPlan{}, errors.New("plan unavailable")
}

// A failed plan read while Screening candidates reserve words is reported.
func TestStudyDetailsScreeningCandidatesReportAPlanFailure(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{Store: StoreDependencies{Study: detailsPlanEnsureFailure{StudyStore: fixtures.NewStore()}}, Clock: time.Now}}
	_, err := h.studyScreeningCandidates(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusAcquiring)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "plan ensure unavailable")
}

type detailsPlanEnsureFailure struct{ StudyStore }

func (detailsPlanEnsureFailure) EnsureStudyDayPlan(context.Context, string, string, time.Time) (domain.StudyDayPlan, error) {
	return domain.StudyDayPlan{}, errors.New("plan ensure unavailable")
}

// A language Study does not serve has no Study details page.
func TestStudyDetailsOverTheFixtureStoreIsNotFoundForAnUnservedLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
		services.StudyAvailable = func(language string) bool { return language != "de" }
	})
	response := getAs(t, h, "/de/study/details", cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)
}

// The session header links to the language's Study details page beside End
// session.
func TestStudySessionHeaderLinksToDetailsBesideEndSession(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studySessionCardView())
	assert.Contains(t, page, `class="study-session-header__start"`)
	assert.Contains(t, page, `href="/de/study/details"`)
	assert.Contains(t, page, `>Details</a>`)
	assert.Contains(t, page, `href="/study"`)
	assert.Contains(t, page, `>End session</span>`)
}
