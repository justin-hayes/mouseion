package webapp

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

// A Marked known row is held, not Discarded: the overview counts only
// Discards (ADR 0206 §11), and counts Marked known words from the same read
// (ADR 0206 §9).
func TestStudyOverviewDiscardedCountsOnlyDiscardedRows(t *testing.T) {
	t.Parallel()
	h := &Handler{}
	store := overviewDiscardStore{discards: []domain.StudyDiscard{
		{ID: "d-1", Disposition: domain.StudyDiscardDiscarded},
		{ID: "m-1", Disposition: domain.StudyDiscardMarkedKnown},
	}}
	row := studyOverviewRow{Language: "de"}

	h.studyOverviewDiscarded(t.Context(), store, "owner", &row)

	require.Equal(t, 1, row.Discarded)
	require.Equal(t, 1, row.KnownMarked)
	require.False(t, row.DiscardsUnavailable)
	require.False(t, row.KnownMarksUnavailable)
}

// countingDiscardStore records how many times the overview reads the list, so
// a test can hold that one read serves both counts.
type countingDiscardStore struct {
	discards []domain.StudyDiscard
	calls    int
}

func (s *countingDiscardStore) ListStudyDiscards(context.Context, string, string) ([]domain.StudyDiscard, error) {
	s.calls++
	return s.discards, nil
}

// One ListStudyDiscards read serves both the Discarded and the Marked known
// counts (ADR 0206 §9).
func TestStudyOverviewCountsDiscardedAndMarkedKnownFromOneRead(t *testing.T) {
	t.Parallel()
	h := &Handler{}
	store := &countingDiscardStore{discards: []domain.StudyDiscard{
		{ID: "d-1", Disposition: domain.StudyDiscardDiscarded},
		{ID: "m-1", Disposition: domain.StudyDiscardMarkedKnown},
		{ID: "m-2", Disposition: domain.StudyDiscardMarkedKnown},
	}}
	row := studyOverviewRow{Language: "de"}

	h.studyOverviewDiscarded(t.Context(), store, "owner", &row)

	require.Equal(t, 1, store.calls, "the Discarded and Marked known counts share one read")
	require.Equal(t, 1, row.Discarded)
	require.Equal(t, 2, row.KnownMarked)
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

// The focus card leads with the first served language with cards left in the
// automatic order: most recently studied first, then by name; a Paused language
// is not chosen while a non-Paused served language has cards left.
func TestStudyOverviewHeroFollowsTheAutomaticOrder(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time { return now }
	})
	for _, language := range []string{"de", "it", "fr"} {
		store.SeedDueStudyReviewsIn(fixtures.OwnerID, language, 1, now)
	}

	language, ok := overviewHeroLanguage(t, h, cookies)
	require.True(t, ok)
	require.Equal(t, "fr", language, "with no reviews the case-folded name decides")

	recordReview := func(language string, at time.Time) {
		t.Helper()
		items, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, language)
		require.NoError(t, err)
		require.NotEmpty(t, items)
		after := items[0].Memory
		after.LastReview = at
		require.NoError(t, store.RecordStudyGrade(t.Context(), fixtures.OwnerID, domain.StudyGradeRecord{
			ProgressID: items[0].ID, ExpectedReps: items[0].Memory.Reps,
			Grade: domain.StudyGradeGotIt, ReviewedAt: at, StudyDay: domain.StudyDay(at), After: after,
		}))
	}
	recordReview("de", now.Add(-2*time.Hour))
	recordReview("it", now.Add(-time.Hour))

	language, ok = overviewHeroLanguage(t, h, cookies)
	require.True(t, ok)
	require.Equal(t, "it", language, "the most recently studied language comes first")

	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "it", domain.StudyStatusPaused, now))
	language, ok = overviewHeroLanguage(t, h, cookies)
	require.True(t, ok)
	require.Equal(t, "de", language, "a Paused language is not chosen while a non-Paused one has cards left")
}

// lastStudiedFailure is a Study store whose last-studied read fails.
type lastStudiedFailure struct {
	StudyStore
}

func (lastStudiedFailure) StudyLanguageLastStudied(context.Context, string) (map[string]time.Time, error) {
	return nil, errors.New("last studied unavailable")
}

// A failed last-studied read is degraded: the overview still serves its rows in
// recent-and-name order.
func TestStudyOverviewKeepsItsOrderWhenLastStudiedCannotBeRead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time { return now }
		services.Store.Study = lastStudiedFailure{StudyStore: services.Store.Study}
	})
	for _, language := range []string{"de", "it", "fr"} {
		store.SeedDueStudyReviewsIn(fixtures.OwnerID, language, 1, now)
	}

	response := getAs(t, h, "/study", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	languages, _ := overviewRowsFromPage(t, response.Body.String())
	assert.Equal(t, []string{"fr", "de", "it"}, languages, "with no last-studied times the names decide")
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
	require.Contains(t, rows["fr"], "1 card left")
	require.Contains(t, rows["fr"], `href="/fr/study"`)
}

// The overview row shows no Checklist link or figures, whatever the language's
// Study status.
func TestStudyOverviewShowsNoChecklistLinkForAnyStatus(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	cases := map[string]domain.StudyStatus{
		"Acquiring with External frequency evidence": domain.StudyStatusAcquiring,
		"Maintaining": domain.StudyStatusMaintaining,
		"Paused":      domain.StudyStatusPaused,
	}
	for name, status := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
				services.Clock = func() time.Time { return now }
			})
			if status != domain.StudyStatusAcquiring {
				require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", status, now))
			}

			_, rows := overviewRowsFromPage(t, getAs(t, h, "/study", cookies).Body.String())
			require.NotContains(t, rows["de"], `href="/de/study/checklist"`)
			require.NotContains(t, rows["de"], `class="study-overview__checklist"`)
			require.NotContains(t, rows["de"], "Checklist for German")
			require.NotContains(t, rows["de"], "common words to check")
			require.NotContains(t, rows["de"], `href="/de/study/priming"`)
			require.NotContains(t, rows["de"], `href="/de/study/screening"`)
		})
	}
}

// A stale finished=checklist query shows no completion notice.
func TestStudyOverviewShowsNoNoticeForFinishedChecklist(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, nil)

	page := getAs(t, h, "/study?finished=checklist&language=de", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.NotContains(t, page.Body.String(), `id="study-completion-notice"`)
	assert.NotContains(t, page.Body.String(), "checklist complete")
}

// /study is the overview and a language's /<language>/study is its Today: the
// overview never redirects, and Today with nothing left returns to it instead
// of rendering the overview.
func TestStudyOverviewLeavesTodayOnThePrefixedRoute(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, nil)

	overview := getAs(t, h, "/study", cookies)
	require.Equal(t, http.StatusOK, overview.Code, "/study is the overview, not a redirect")
	assert.Contains(t, overview.Body.String(), `id="study-overview"`)
	assert.Contains(t, overview.Body.String(), `data-navigation-context="study"`)

	today := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, today.Code, "a plan that has never held an entry stays on Today's ordinary empty state")
	assert.Contains(t, today.Body.String(), `id="study-idle"`)
}
