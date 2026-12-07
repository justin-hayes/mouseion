package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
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
	assert.Contains(t, body, "Reading")
	assert.NotContains(t, body, `id="reading-time"`)
	assert.NotContains(t, body, "Reading time")
	assert.NotContains(t, body, "reading-time")
}
