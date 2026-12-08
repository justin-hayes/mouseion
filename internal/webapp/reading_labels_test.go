package webapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// currentReadingHeroHTML slices the hero out of the Reading page so a label
// assertion cannot match a row or a card instead.
func currentReadingHeroHTML(t *testing.T, body, bookID string) string {
	t.Helper()
	start := strings.Index(body, `id="`+readingBookAnchorID(bookID)+`"`)
	require.NotEqual(t, -1, start, "hero for %s is missing", bookID)
	hero := body[start:]
	end := strings.Index(hero, "</article>")
	require.NotEqual(t, -1, end, "hero for %s is unterminated", bookID)
	return hero[:end]
}

func TestReadingLabelsEveryBookWhenTheStartedBooksSpanLanguages(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
		services.Clock = func() time.Time { return readingCardsNow }
	})

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()

	t.Run("the hero names the Current reading's language without a lang", func(t *testing.T) {
		hero := currentReadingHeroHTML(t, body, fixtures.BookID)
		assert.Contains(t, hero, `<span class="book-language-label" data-book-language="de">German</span>`, "the label is the English name and carries no lang")
		assert.Contains(t, hero, `class="current-hero__title" lang="de"`, "the title keeps the Book's lang")
		assert.Contains(t, hero, `class="current-hero__author" lang="de"`, "the author keeps the Book's lang")
	})

	t.Run("an Also reading card names its language without a lang", func(t *testing.T) {
		card := alsoReadingCardHTML(t, body, fixtures.ItalianGoalBookID)
		assert.Contains(t, card, `<span class="book-language-label" data-book-language="it">Italian</span>`, "the label is the English name and carries no lang")
		assert.Contains(t, card, `class="also-reading-card__title" lang="it"`, "the title keeps the Book's lang")
		assert.Contains(t, card, `class="also-reading-card__author" lang="it"`, "the author keeps the Book's lang")
	})

	t.Run("a row adds the language before the Last read", func(t *testing.T) {
		italian := myBookRowHTML(t, body, fixtures.ItalianGoalBookID)
		assert.Contains(t, italian, `<span class="metadata library-book__language" data-book-language="it">· Italian</span>`, "the row names the language and carries no lang")
		assert.Contains(t, italian, `class="bibliographic-title" lang="it"`, "the title keeps the Book's lang")
		assert.Contains(t, italian, `class="library-book__author" lang="it"`, "the author keeps the Book's lang")
		requireInOrder(t, italian, `>· Italian</span>`, `data-last-read`)

		german := myBookRowHTML(t, body, fixtures.BookID)
		assert.Contains(t, german, `<span class="metadata library-book__language" data-book-language="de">· German</span>`)
	})
}

func TestReadingLabelsNoBookWhenTheStartedBooksShareOneLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
		services.Clock = func() time.Time { return readingCardsNow }
	})
	// The Italian Started Book moves On hold. Italian Books remain in Reading,
	// but only in other buckets, which never make the labels show (ADR 0155 §5).
	store.SeedBookStatus(fixtures.OwnerID, fixtures.ItalianGoalBookID, "fixture-current-it", "fixture-current-device-it", "2026-01-02", domain.BookStatusAbandoned, readingCardsNow.Add(-24*time.Hour))

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()

	assert.NotContains(t, body, `class="book-language-label"`, "one Started language shows no hero or card label")
	assert.NotContains(t, body, `class="library-book__language"`, "one Started language shows no row label")
}

func TestReadingLabelsSurviveAnEnhancedSearch(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
		services.Clock = func() time.Time { return readingCardsNow }
	})

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading?q=Der+lange", nil)
	request.Header.Set("Hx-Request-Type", "partial")
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	require.NotContains(t, body, `id="primary-goal-section"`, "an enhanced search swaps only the results")
	row := myBookRowHTML(t, body, fixtures.BookID)
	assert.Contains(t, row, `<span class="metadata library-book__language" data-book-language="de">· German</span>`, "the labels come from the scope's Started Books, never the matched rows")
	assert.Contains(t, row, `class="bibliographic-title" lang="de"`, "the swapped row keeps the Book's lang")
}
