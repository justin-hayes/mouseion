package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/dictionary"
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

// The details page shows what Study is preparing and what has left it: the
// preparation counts, the words waiting for a usable sentence or a read
// sentence, the withdrawn words and the Sources notices (ADR 0194 §2).
func TestStudyDetailsPageRendersPreparationLeaveAndSourceSections(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "de", LanguageLabel: "German",
		Status: domain.StudyStatusAcquiring, NewWordsPerDay: domain.DefaultStudyNewWordsPerDay,
		Counts:             domain.StudyMaterialCounts{Ready: 2, Preparing: 1, Unpreparable: 1},
		IdiomCounts:        domain.StudyMaterialCounts{Ready: 1},
		WaitingForSentence: []string{"Haus"},
		NoSuitableContext:  []string{"Weg"},
		Withdrawn:          []string{"Baum"},
		WaitingWords:       2,
		SourceNotices:      []string{dictionary.AttributionNotice},
	})

	assert.Contains(t, page, `id="study-preparation-heading">New words and idioms</h2>`)
	assert.Contains(t, page, `id="study-ready">1 new word and 1 idiom are ready.`)
	assert.Contains(t, page, `id="study-preparing">1 more word is being prepared.`)
	assert.Contains(t, page, `id="study-skipped">1 word was skipped because it has no usable sentence or meaning.`)
	assert.Contains(t, page, `id="study-waiting-sentence" lang="de"`)
	assert.Contains(t, page, `id="study-waiting-sentence-heading">Waiting for a usable sentence</h2>`)
	assert.Contains(t, page, `<li>Haus</li>`)
	assert.Contains(t, page, `id="study-no-suitable-context" lang="de"`)
	assert.Contains(t, page, `id="study-no-suitable-context-heading">No suitable context left</h2>`)
	assert.Contains(t, page, `<li>Weg</li>`)
	assert.Contains(t, page, `id="study-withdrawn" lang="de"`)
	assert.Contains(t, page, `id="study-withdrawn-heading">Withdrawn by a correction</h2>`)
	assert.Contains(t, page, `<li>Baum</li>`)
	assert.Contains(t, page, `id="study-waiting-read"`)
	assert.Contains(t, page, "2 new words are waiting for a sentence you've read.")
	assert.Contains(t, page, `id="study-source-notices-heading">Sources</h2>`)
	assert.Contains(t, page, dictionary.AttributionNotice)
}

func TestStudyDetailsPageNamesOneWordWaitingForAReadSentence(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "de", LanguageLabel: "German",
		WaitingWords: 1,
	})
	assert.Contains(t, page, "1 new word is waiting for a sentence you've read.")
}

// Each section of what Study is preparing and what has left it is absent when
// it has nothing to show (ADR 0194 §2). Today keeps its empty preparation
// message until its finished page is removed.
func TestStudyDetailsPageOmitsEmptyPreparationLeaveAndSourceSections(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "de", LanguageLabel: "German",
		NewWordsPerDay: domain.DefaultStudyNewWordsPerDay,
	})
	for _, marker := range []string{
		`id="study-preparation-heading"`, `id="study-ready"`, `id="study-preparing"`,
		`id="study-skipped"`, `id="study-empty"`, `id="study-waiting-sentence"`,
		`id="study-no-suitable-context"`, `id="study-withdrawn"`,
		`id="study-waiting-read"`, `id="study-source-notices-heading"`,
	} {
		assert.NotContains(t, page, marker)
	}

	today := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true})
	assert.Contains(t, today, `id="study-preparation-heading"`)
	assert.Contains(t, today, `id="study-empty"`)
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

// A failed read of any of the details page's section data is reported.
func TestStudyDetailsReportsFailedSectionReads(t *testing.T) {
	t.Parallel()
	t.Run("progress", func(t *testing.T) {
		t.Parallel()
		assertStudyDetailsReadFails(t, func(base StudyStore) StudyStore {
			return detailsReadFailure{StudyStore: base, listProgressErr: errors.New("progress unavailable")}
		})
	})
	t.Run("material counts", func(t *testing.T) {
		t.Parallel()
		assertStudyDetailsReadFails(t, func(base StudyStore) StudyStore {
			return detailsReadFailure{StudyStore: base, materialErr: errors.New("material unavailable")}
		})
	})
	t.Run("withdrawn word occurrences", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
		h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
			base := services.Store.Study
			store, ok := base.(*fixtures.Store)
			require.True(t, ok)
			store.SeedDueStudyReviewsIn(fixtures.OwnerID, "de", 1, now)
			progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			require.Len(t, progress, 1)
			require.NoError(t, store.SetStudyWordWithdrawn(t.Context(), fixtures.OwnerID, progress[0].ID, true, now))
			services.Store.Study = detailsReadFailure{StudyStore: base, occurrencesErr: errors.New("occurrences unavailable")}
		})
		response := getAs(t, h, "/de/study/details", cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
	t.Run("study evidence", func(t *testing.T) {
		t.Parallel()
		assertStudyDetailsReadFails(t, func(base StudyStore) StudyStore {
			return detailsReadFailure{StudyStore: base, evidenceErr: errors.New("evidence unavailable")}
		})
	})
}

func assertStudyDetailsReadFails(t *testing.T, wrap func(StudyStore) StudyStore) {
	t.Helper()
	h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = wrap(services.Store.Study)
	})
	response := getAs(t, h, "/de/study/details", cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

type detailsReadFailure struct {
	StudyStore
	listProgressErr, materialErr, occurrencesErr, evidenceErr error
}

func (s detailsReadFailure) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	if s.listProgressErr != nil {
		return nil, s.listProgressErr
	}
	return s.StudyStore.ListStudyProgress(ctx, owner, language)
}

func (s detailsReadFailure) ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error) {
	if s.materialErr != nil {
		return nil, s.materialErr
	}
	return s.StudyStore.ListCurrentStudyMaterial(ctx, owner, language)
}

func (s detailsReadFailure) FindStudyOccurrences(ctx context.Context, owner string, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	if s.occurrencesErr != nil {
		return nil, s.occurrencesErr
	}
	return s.StudyStore.FindStudyOccurrences(ctx, owner, identity, source)
}

func (s detailsReadFailure) StudyEvidence(ctx context.Context, owner, language string) (domain.StudyEvidenceFacts, error) {
	if s.evidenceErr != nil {
		return domain.StudyEvidenceFacts{}, s.evidenceErr
	}
	return s.StudyStore.StudyEvidence(ctx, owner, language)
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
