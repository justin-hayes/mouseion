package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/require"
)

// TestReadingRendersNoReadingTimePanelWithPageVisitsInTheCurrentLanguage is the
// Reading time slice's acceptance: Reading shows no Reading time panel even
// when the learner has Page visits in the Current reading's language.
func TestReadingRendersNoReadingTimePanelWithPageVisitsInTheCurrentLanguage(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 7, 14, 0, 0, 0, domain.StudyLocation())
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time { return now }
	})
	// The fixture's Current reading is German; record Page visits inside the
	// window the retired panel used, so it is absent because it is gone, not
	// because it had nothing to show.
	store.SeedBookPageVisits(fixtures.OwnerID, fixtures.BookID, "fixture-current-de", "Fixture Boox", []domain.PageVisit{{
		Page: 1, TotalPages: 300, Start: now, Duration: 12 * 60,
	}})

	response := performReadingRequest(t, h, http.MethodGet, readingPath(), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()

	t.Run("the page renders", func(t *testing.T) {
		require.Contains(t, body, "Reading")
	})
	t.Run("the Reading time panel is absent", func(t *testing.T) {
		require.NotContains(t, body, `id="reading-time"`)
		require.NotContains(t, body, "Reading time")
		require.NotContains(t, body, "reading-time")
	})
}

// TestReadingRendersNoStudyTodayPanelOrTodayAside is the Study today slice's
// acceptance: Reading shows neither the panel nor its "Today" aside, with a
// Current reading and with the onboarding checklist, even when reviews are due
// or New words are waiting.
func TestReadingRendersNoStudyTodayPanelOrTodayAside(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 7, 14, 0, 0, 0, domain.StudyLocation())

	cases := map[string]struct {
		prepare func(t *testing.T, store *fixtures.Store)
		page    string
	}{
		"with a Current reading and reviews due": {
			prepare: func(t *testing.T, store *fixtures.Store) {
				t.Helper()
				store.SeedDueStudyReviews(fixtures.OwnerID, 3, now)
			},
			page: `class="current-hero"`,
		},
		"with a Current reading and New words waiting": {
			prepare: func(t *testing.T, store *fixtures.Store) {
				t.Helper()
				require.NoError(t, store.SeedReadyStudyMaterial(fixtures.OwnerID, "de", 3))
			},
			page: `class="current-hero"`,
		},
		"with the onboarding checklist": {
			prepare: func(t *testing.T, store *fixtures.Store) {
				t.Helper()
				store.StartAsNewLearner()
				store.SeedDueStudyReviews(fixtures.OwnerID, 3, now)
			},
			page: `id="onboarding-title"`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
				services.Clock = func() time.Time { return now }
			})
			tc.prepare(t, store)

			response := performReadingRequest(t, h, http.MethodGet, readingPath(), nil, cookies)
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()

			t.Run("the page's own content renders", func(t *testing.T) {
				require.Contains(t, body, tc.page)
			})
			t.Run("the Study today panel and Today aside are absent", func(t *testing.T) {
				require.NotContains(t, body, `id="study-today"`)
				require.NotContains(t, body, "Study today")
				require.NotContains(t, body, `aria-label="Today"`)
				require.NotContains(t, body, `class="reading-today"`)
			})
		})
	}
}
