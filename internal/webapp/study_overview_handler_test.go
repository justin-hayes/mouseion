package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// overviewBatchesStore answers the two reads the overview's New-word figure
// makes, so a test can hold the day's ledger and progress fixed.
type overviewBatchesStore struct {
	ledger   domain.StudyBatchLedger
	progress []domain.StudyProgress
}

func (s overviewBatchesStore) StudyBatchLedger(context.Context, string, string, string) (domain.StudyBatchLedger, error) {
	return s.ledger, nil
}

func (s overviewBatchesStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	return s.progress, nil
}

// overviewIntroducedToday is count distinct words introduced on the Study day
// at now.
func overviewIntroducedToday(count int, now time.Time) []domain.StudyProgress {
	progress := make([]domain.StudyProgress, 0, count)
	for i := range count {
		progress = append(progress, domain.StudyProgress{
			StudyItem:    domain.WordItem("de", "today-"+strconv.Itoa(i), "NOUN", ""),
			IntroducedAt: now.Add(-time.Hour),
			Memory:       domain.StudyMemory{State: domain.StudyStateReview, Due: now.Add(48 * time.Hour)},
		})
	}
	return progress
}

// overviewForecastReviews is count review words, introduced a month ago, whose
// next review falls on the coming Study day, so they load the backlog brake.
func overviewForecastReviews(count int, now time.Time) []domain.StudyProgress {
	progress := make([]domain.StudyProgress, 0, count)
	for i := range count {
		progress = append(progress, domain.StudyProgress{
			StudyItem:    domain.WordItem("de", "forecast-"+strconv.Itoa(i), "NOUN", ""),
			IntroducedAt: now.AddDate(0, -1, 0),
			Memory:       domain.StudyMemory{State: domain.StudyStateReview, Due: now.Add(12 * time.Hour), Reps: 1},
		})
	}
	return progress
}

// The overview's New-word figure is Today's offer: the batch cap less what the
// day's ledger used, the day's new-word allowance less what was already
// introduced, and the backlog brake's forecast, whichever leaves fewest.
func TestStudyOverviewBatchesLeftAppliesTheDaysNewWordCount(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	cases := map[string]struct {
		ledger     domain.StudyBatchLedger
		introduced int
		forecast   int
		status     domain.StudyStatus
		want       int
	}{
		"the full cap":                                    {domain.StudyBatchLedger{}, 0, 0, domain.StudyStatusAcquiring, 3},
		"a taken batch is used":                           {domain.StudyBatchLedger{Taken: 1}, 0, 0, domain.StudyStatusAcquiring, 2},
		"twenty introduced leave one batch":               {domain.StudyBatchLedger{}, 20, 0, domain.StudyStatusAcquiring, 1},
		"twenty-one introduced leave no full batch":       {domain.StudyBatchLedger{}, 21, 0, domain.StudyStatusAcquiring, 0},
		"the count withholds the batch the ledger allows": {domain.StudyBatchLedger{Taken: 1, Declined: 1}, 21, 0, domain.StudyStatusAcquiring, 0},
		"a forecast of 100 leaves one batch":              {domain.StudyBatchLedger{}, 0, 100, domain.StudyStatusAcquiring, 1},
		"a forecast of 150 leaves none":                   {domain.StudyBatchLedger{}, 0, 150, domain.StudyStatusAcquiring, 0},
		"a Paused language offers none":                   {domain.StudyBatchLedger{}, 0, 0, domain.StudyStatusPaused, 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			progress := append(overviewIntroducedToday(tc.introduced, now), overviewForecastReviews(tc.forecast, now)...)
			h := &Handler{}
			store := overviewBatchesStore{ledger: tc.ledger, progress: progress}
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/study", nil)

			left, err := h.studyOverviewBatchesLeft(request, store, "owner", "de", tc.status, now)

			require.NoError(t, err)
			require.Equal(t, tc.want, left)
		})
	}
}

// overviewDiscardStore answers the overview's Discarded list read.
type overviewDiscardStore struct {
	discards []domain.StudyDiscard
}

func (s overviewDiscardStore) ListStudyDiscards(context.Context, string, string) ([]domain.StudyDiscard, error) {
	return s.discards, nil
}

// The discarded figure counts the Discarded list the store answers, and its
// link stays available.
func TestStudyOverviewCountsTheDiscardedItems(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		discards []domain.StudyDiscard
		want     int
	}{
		"none":     {nil, 0},
		"one item": {[]domain.StudyDiscard{{}}, 1},
		"several":  {[]domain.StudyDiscard{{}, {}, {}}, 3},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := &Handler{}
			store := overviewDiscardStore{discards: tc.discards}
			row := studyOverviewRow{Language: "de"}

			h.studyOverviewDiscarded(t.Context(), store, "owner", &row)

			require.Equal(t, tc.want, row.Discarded)
			require.False(t, row.DiscardsUnavailable)
		})
	}
}

// overviewReadingStore is the library the hero card names its Current reading
// from, and lets a test fail either read.
type overviewReadingStore struct {
	ReadingStore
	current domain.CurrentReading
	readErr error
	book    domain.Book
	bookErr error
}

func (s overviewReadingStore) GetCurrentReadingAcrossLanguages(context.Context, string) (domain.CurrentReading, error) {
	return s.current, s.readErr
}

func (s overviewReadingStore) GetBookDetail(context.Context, string, string) (domain.MyBook, error) {
	return domain.MyBook{Book: s.book}, s.bookErr
}

// The hero card names a Book only when the learner's one Current reading is in
// the hero's language; like a degraded capability, any failed read leaves the
// line out instead of failing the page.
func TestStudyOverviewHeroReadingUsesOnlyTheLanguagesCurrentReading(t *testing.T) {
	t.Parallel()
	now := time.Now()
	reading := domain.CurrentReading{OwnerID: "owner", Language: "de", BookID: "book-current", CreatedAt: now, UpdatedAt: now}
	cases := map[string]struct {
		store overviewReadingStore
		want  string
	}{
		"the hero language's reading names its Book": {
			store: overviewReadingStore{current: reading, book: domain.Book{ID: "book-current", Title: "Der lange Weg nach Hause"}},
			want:  "Der lange Weg nach Hause",
		},
		"another language's reading is not the hero's": {
			store: overviewReadingStore{current: domain.CurrentReading{OwnerID: "owner", Language: "it", BookID: "book-current"}},
		},
		"no Current reading leaves the line out": {},
		"a failed Current-reading read is degraded": {
			store: overviewReadingStore{readErr: errors.New("current reading unavailable")},
		},
		"a failed Book read is degraded": {
			store: overviewReadingStore{current: reading, bookErr: errors.New("book unavailable")},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := &Handler{services: Services{Store: StoreDependencies{Reading: tc.store}}}
			hero := &studyOverviewHeroView{Language: "de", Label: "German", Due: 2}

			h.studyOverviewHeroReading(t.Context(), "owner", hero)

			require.Equal(t, tc.want, hero.Reading)
		})
	}
}

var overviewHeroLanguagePattern = regexp.MustCompile(`<section id="study-hero"[^>]*data-language="([^"]+)"`)

// overviewHeroLanguage is the language the focus card leads with, or false when
// the overview serves none.
func overviewHeroLanguage(t *testing.T, h http.Handler, cookies []*http.Cookie) (string, bool) {
	t.Helper()
	page := getAs(t, h, "/study", cookies).Body.String()
	match := overviewHeroLanguagePattern.FindStringSubmatch(page)
	if match == nil {
		return "", false
	}
	return match[1], true
}

// The focus card leads with the first language with work left in the learner's
// stored order, and never with a Paused language though its reviews are due.
func TestStudyOverviewHeroFollowsTheStoredPriorityAndStatus(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time { return now }
	})
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "de", 1, now)
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "it", 1, now)

	language, ok := overviewHeroLanguage(t, h, cookies)
	require.True(t, ok)
	require.Equal(t, "fr", language, "French comes first by name")

	require.NoError(t, store.SetStudyLanguagePriorities(t.Context(), fixtures.OwnerID, map[string]int{"it": 1, "de": 2}, now))
	language, ok = overviewHeroLanguage(t, h, cookies)
	require.True(t, ok)
	require.Equal(t, "it", language, "the learner's stored order decides")

	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "it", domain.StudyStatusPaused, now))
	language, ok = overviewHeroLanguage(t, h, cookies)
	require.True(t, ok)
	require.Equal(t, "de", language, "a Paused language is never chosen though its reviews still fall due")
}

// A language the learner has Study progress in but no Books for stays on the
// overview, with its due reviews and its link into Today.
func TestStudyOverviewListsALanguageWithProgressAndNoBooks(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time { return now }
	})
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "fr", 1, now)

	page := getAs(t, h, "/study", cookies).Body.String()
	languages, rows := overviewRowsFromPage(t, page)

	require.Contains(t, languages, "fr", "French has progress and no Book")
	require.Contains(t, rows["fr"], "1 review due")
	require.Contains(t, rows["fr"], `href="/fr/study"`)
}

// A language card links to the Checklist while the language offers a source,
// and a Paused language's card does not (ADR 0191 §1-§2, §7).
func TestStudyOverviewLinksToChecklistWhileTheLanguageOffersASource(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time { return now }
	})

	_, rows := overviewRowsFromPage(t, getAs(t, h, "/study", cookies).Body.String())
	require.Contains(t, rows["de"], `href="/de/study/checklist"`, "an Acquiring German offers a Checklist source")
	require.Contains(t, rows["de"], `aria-label="Checklist for German: 0 coming up · 1 common word to check · 0 words checked"`)
	require.NotContains(t, rows["de"], `href="/de/study/priming"`)
	require.NotContains(t, rows["de"], `href="/de/study/screening"`)

	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusPaused, now))
	_, rows = overviewRowsFromPage(t, getAs(t, h, "/study", cookies).Body.String())
	require.NotContains(t, rows["de"], `href="/de/study/checklist"`, "a Paused German offers no Checklist source")
}

// /study is the overview and a language's /<language>/study is its Today: the
// overview never redirects and Today never renders the overview.
func TestStudyOverviewLeavesTodayOnThePrefixedRoute(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, nil)

	overview := getAs(t, h, "/study", cookies)
	require.Equal(t, http.StatusOK, overview.Code, "/study is the overview, not a redirect")
	assert.Contains(t, overview.Body.String(), `id="study-overview"`)
	assert.Contains(t, overview.Body.String(), `data-navigation-context="study"`)

	today := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, today.Code)
	assert.NotContains(t, today.Body.String(), `id="study-overview"`)
}
