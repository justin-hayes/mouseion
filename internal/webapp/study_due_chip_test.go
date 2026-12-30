package webapp

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dueCountFailure is a Study store whose grouped due count fails.
type dueCountFailure struct {
	StudyStore
}

func (s dueCountFailure) CountIncompleteStudyDayPlanItemsByLanguage(context.Context, string, time.Time) (map[string]int, error) {
	return nil, errors.New("due count unavailable")
}

func TestShellShowsTheDueCount(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) { services.Clock = time.Now })
	store.SeedDueStudyReviews(fixtures.OwnerID, 2, time.Now())
	page := getAs(t, h, "/reading", cookies).Body.String()
	assert.Contains(t, page, `aria-label="Study, 2 reviews due"`)
}

func TestShellOmitsTheDueChipWithoutAStudyStore(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) { services.Store.Study = nil })
	response := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), "site-nav__count")
}

func TestPagesKeepServingWhenTheDueCountCannotBeRead(t *testing.T) {
	t.Parallel()
	failing := func(services *Services) {
		services.Store.Study = dueCountFailure{StudyStore: services.Store.Study}
	}
	for _, path := range []string{"/reading", "/de/study"} {
		t.Run(path, func(t *testing.T) {
			h, cookies, _, _, _ := studyFixtureSessionWith(t, failing)
			response := getAs(t, h, path, cookies)
			require.Equal(t, http.StatusOK, response.Code)
			assert.NotContains(t, response.Body.String(), "site-nav__count")
		})
	}
}

// heldStateFailure is a Study store whose held-entry read fails.
type heldStateFailure struct {
	StudyStore
}

func (heldStateFailure) StudyDayPlanHeldLanguages(context.Context, string, time.Time) (map[string]bool, error) {
	return nil, errors.New("held state unavailable")
}

// When the held-entry read fails, a zero count says it is unavailable instead
// of falsely claiming Done or Nothing yet, and the overview stays not done.
//
//nolint:paralleltest // it captures the process-wide log output.
func TestStudyOverviewZeroCountIsUnavailableWhenHeldStateCannotBeRead(t *testing.T) {
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = time.Now
		services.Store.Study = heldStateFailure{StudyStore: services.Store.Study}
	})
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })

	response := getAs(t, h, "/study", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	_, rows := overviewRowsFromPage(t, page)
	require.NotEmpty(t, rows["de"])
	require.Contains(t, rows["de"], "Cards unavailable")
	assert.NotContains(t, rows["de"], "Done")
	assert.NotContains(t, rows["de"], "Nothing yet")
	assert.NotContains(t, page, `id="study-overview-done"`)
	assert.Contains(t, logs.String(), "mouseion: read study day plan held languages: held state unavailable")
}

func TestStudyOverviewKeepsItsRowsWhenTheDueCountCannotBeRead(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = dueCountFailure{StudyStore: services.Store.Study}
	})
	response := getAs(t, h, "/study", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `href="/de/study"`)
	assert.Contains(t, page, "Cards unavailable")
	assert.NotContains(t, page, "Done")
}

// dueCountSpy counts the grouped plan-count reads.
type dueCountSpy struct {
	StudyStore
	grouped *int
}

func (s dueCountSpy) CountIncompleteStudyDayPlanItemsByLanguage(ctx context.Context, owner string, now time.Time) (map[string]int, error) {
	*s.grouped++
	return s.StudyStore.CountIncompleteStudyDayPlanItemsByLanguage(ctx, owner, now)
}

// planEnsureFailure makes the store's on-demand plan fail.
type planEnsureFailure struct {
	StudyStore
	err error
}

func (s planEnsureFailure) EnsureStudyDayPlan(context.Context, string, string, time.Time) (domain.StudyDayPlan, error) {
	return domain.StudyDayPlan{}, s.err
}

// The due read makes a missing plan for every served language on demand,
// including a Paused one, and skips a language Study does not serve. The
// Paused language's plan is made but its entries stay out of the chip.
func TestShellDueReadMakesMissingPlansForServedLanguagesIncludingPaused(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.November, 26, 9, 0, 0, 0, time.UTC)
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time { return now }
		services.StudyAvailable = func(language string) bool { return language != "it" }
	})
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "de", 1, now)
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "it", 1, now)
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "fr", 2, now)
	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "fr", domain.StudyStatusPaused, now))

	page := getAs(t, h, "/reading", cookies).Body.String()
	assert.Contains(t, page, `aria-label="Study, 1 review due"`)
	for language, want := range map[string]int{"de": 1, "fr": 2} {
		plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, language, domain.StudyDay(now))
		require.NoError(t, err, "%s has a plan", language)
		assert.Len(t, plan.Items, want, "%s plan entries", language)
		assert.True(t, plan.StartedAt.IsZero())
	}
	_, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "it", domain.StudyDay(now))
	assert.ErrorIs(t, err, domain.ErrNotFound, "an unserved language gets no plan")
}

func TestShellHidesTheChipWhenAPlanCannotBeMade(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = planEnsureFailure{StudyStore: services.Store.Study, err: errors.New("plan unavailable")}
	})
	response := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), "site-nav__count")
}

func TestShellReadsTheGroupedDueCountOncePerRender(t *testing.T) {
	t.Parallel()
	var grouped int
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = dueCountSpy{StudyStore: services.Store.Study, grouped: &grouped}
	})
	require.Equal(t, http.StatusOK, getAs(t, h, "/reading", cookies).Code)
	assert.Equal(t, 1, grouped)
}

func TestStudyOverviewSharesItsGroupedDueReadWithTheChip(t *testing.T) {
	t.Parallel()
	var grouped int
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = dueCountSpy{StudyStore: services.Store.Study, grouped: &grouped}
	})
	require.Equal(t, http.StatusOK, getAs(t, h, "/study", cookies).Code)
	assert.Equal(t, 1, grouped, "the rows and the chip share one read")
}

func TestStudyDetailsChipTakesItsOwnCountForItsLanguage(t *testing.T) {
	t.Parallel()
	var grouped int
	h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = dueCountSpy{StudyStore: services.Store.Study, grouped: &grouped}
	})
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study/details", cookies).Code)
	assert.Equal(t, 1, grouped, "the page and the chip share the render's one grouped read")
}

func languageOption(language string) activeStudyLanguageOption {
	var option activeStudyLanguageOption
	option.Language = language
	return option
}

func TestShellDueTotalSumsServedLanguages(t *testing.T) {
	t.Parallel()
	view := &shellView{
		Options:   []activeStudyLanguageOption{languageOption("de"), languageOption("it"), languageOption("xx")},
		available: func(language string) bool { return language != "xx" },
		due: dueRead{load: func(context.Context, time.Time) (map[string]int, error) {
			return map[string]int{"de": 5, "it": 2, "xx": 9}, nil
		}},
	}
	assert.Equal(t, 7, view.studyDue(t.Context()), "a language Study does not serve is left out")
	view.setStudyDue("de", 1)
	assert.Equal(t, 3, view.studyDue(t.Context()), "a page's own count replaces its language's figure")
}

func TestShellDueTotalLeavesOutPausedLanguages(t *testing.T) {
	t.Parallel()
	statuses := map[string]domain.StudyStatus{"it": domain.StudyStatusPaused, "fr": domain.StudyStatusMaintaining}
	view := func(load func(context.Context) (map[string]domain.StudyStatus, error)) *shellView {
		return &shellView{
			Options: []activeStudyLanguageOption{languageOption("de"), languageOption("fr"), languageOption("it")},
			due: dueRead{load: func(context.Context, time.Time) (map[string]int, error) {
				return map[string]int{"de": 5, "fr": 3, "it": 2}, nil
			}},
			status: statusRead{load: load},
		}
	}
	v := view(func(context.Context) (map[string]domain.StudyStatus, error) { return statuses, nil })
	assert.Equal(t, 8, v.studyDue(t.Context()), "Maintaining counts, Paused does not")
	v.setStudyDue("it", 7)
	assert.Equal(t, 8, v.studyDue(t.Context()), "a Paused language's own page count stays out too")

	failed := view(func(context.Context) (map[string]domain.StudyStatus, error) {
		return nil, errors.New("statuses unavailable")
	})
	assert.Zero(t, failed.studyDue(t.Context()), "the chip is hidden while the non-Paused total is unavailable")
}

func TestShellDueTotalAfterAFailedGroupedRead(t *testing.T) {
	t.Parallel()
	failing := func() *shellView {
		return &shellView{due: dueRead{load: func(context.Context, time.Time) (map[string]int, error) {
			return nil, errors.New("due count unavailable")
		}}}
	}
	t.Run("a known page count is kept when it is the only served language", func(t *testing.T) {
		view := failing()
		view.Options = []activeStudyLanguageOption{languageOption("de")}
		view.setStudyDue("de", 4)
		assert.Equal(t, 4, view.studyDue(t.Context()))
	})
	t.Run("the chip is hidden while another served language is unknown", func(t *testing.T) {
		view := failing()
		view.Options = []activeStudyLanguageOption{languageOption("de"), languageOption("it")}
		view.setStudyDue("de", 4)
		assert.Zero(t, view.studyDue(t.Context()))
	})
}

func TestNavigationContextForTitle(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]NavigationContext{
		"Reading": NavigationReading, "My Books": NavigationReading, "My Library": NavigationReading, "Learning": NavigationReading,
		"Study": NavigationStudy, "Corpus": NavigationCorpus,
		"Catalog": NavigationCatalogs, "Catalogs": NavigationCatalogs, "Account": NavigationNone,
	} {
		assert.Equal(t, want, navigationContextForTitle(title), title)
	}
}

func TestSettingsRedirectsToReading(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(*Services) {})
	response := getAs(t, h, "/settings", cookies)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/reading", response.Header().Get("Location"))
}

func TestStudyLanguagePickerWithoutALanguageReturnsToReading(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(*Services) {})
	response := getAs(t, h, "/study-language", cookies)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/reading", response.Header().Get("Location"))
}

func TestLanguageFallbackKeepsTheQueryForTheSamePage(t *testing.T) {
	t.Parallel()
	view := &shellView{LastLanguage: "de"}
	path, query := languageFallback(view, pageKindStudy, "/study", "x=1")
	assert.Equal(t, "/de/study", path)
	assert.Equal(t, "x=1", query, "the same page keeps the query")
	path, query = languageFallback(view, pageKindSentenceStudy, "/corpus/concordance/sentence", "x=1")
	assert.Equal(t, "/de/corpus/concordance", path)
	assert.Empty(t, query, "a deep page lands on its landing page with no query")
	path, query = languageFallback(view, pageKindCorpus, "/corpus", "term=gehen")
	assert.Equal(t, "/de/corpus/concordance", path)
	assert.Equal(t, "term=gehen", query, "a Corpus term bookmark keeps its Concordance query")
	path, query = languageFallback(view, pageKindCorpus, "/corpus", "q=haus")
	assert.Equal(t, "/de/corpus/vocabulary", path)
	assert.Empty(t, query, "Corpus without a term lands on Vocabulary with its query dropped")
	path, query = languageFallback(view, pageKindVocabulary, "/corpus/vocabulary", "q=haus")
	assert.Equal(t, "/de/corpus/vocabulary", path)
	assert.Empty(t, query, "Vocabulary drops its query on a language change")
	path, query = languageFallback(view, pageKindCorpusHeld, "/corpus/held", "message=old")
	assert.Equal(t, "/de/corpus/vocabulary", path)
	assert.Empty(t, query, "the held page lands on Vocabulary with its query dropped")
}
