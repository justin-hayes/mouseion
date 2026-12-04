package webapp

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func startedSummaryHTML(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, "data-started-summary")
	require.NotEqual(t, -1, start, "the started summary row is missing: %s", body)
	summary := body[start:]
	end := strings.Index(summary, "</section>")
	require.NotEqual(t, -1, end, "the started summary row is unterminated")
	return summary[:end]
}

func renderStartedSummary(t *testing.T, remaining []domain.MyBook, now time.Time) string {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, StartedSummaryRow(remaining, now, "").Render(context.Background(), &output))
	return output.String()
}

// TestReadingPageSummarisesRemainingStartedBooks proves the page's summary row
// with six Started Books: the German hero, three recent cards, and the two
// remaining Books older than the 14-day window.
func TestReadingPageSummarisesRemainingStartedBooks(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
		services.Clock = func() time.Time { return readingCardsNow }
	})
	// Route match becomes the third recent card.
	store.SeedBookPageVisits(fixtures.OwnerID, "fixture-route-match", "fixture-started-de", "Fixture Boox", []domain.PageVisit{{
		Page: 1, TotalPages: 100, Start: readingCardsNow.Add(-24 * time.Hour), Duration: 60,
	}})
	// The Italian route is the newest card.
	store.SeedBookStatus(fixtures.OwnerID, "fixture-italian-route", "fixture-italian-route-document", "fixture-cards-device", "2026-01-02", domain.BookStatusReading, readingCardsNow.Add(-26*time.Hour))
	store.SeedBookPageVisits(fixtures.OwnerID, "fixture-italian-route", "fixture-italian-route-document", "Fixture Boox", []domain.PageVisit{{
		Page: 1, TotalPages: 100, Start: readingCardsNow.Add(-2 * time.Hour), Duration: 60,
	}})
	// Two Started Books older than the 14-day window stay in the summary row.
	store.SeedBookStatus(fixtures.OwnerID, "fixture-route-tie-a", "fixture-route-tie-a-document", "fixture-current-device-de", "2025-12-13", domain.BookStatusReading, readingCardsNow.AddDate(0, 0, -21))
	store.SeedBookPageVisits(fixtures.OwnerID, "fixture-route-tie-a", "fixture-route-tie-a-document", "Fixture Boox", []domain.PageVisit{{
		Page: 1, TotalPages: 100, Start: readingCardsNow.AddDate(0, 0, -20), Duration: 60,
	}})
	store.SeedBookStatus(fixtures.OwnerID, "fixture-route-tie-b", "fixture-route-tie-b-document", "fixture-current-device-de", "2025-12-12", domain.BookStatusReading, readingCardsNow.AddDate(0, 0, -22))
	store.SeedBookPageVisits(fixtures.OwnerID, "fixture-route-tie-b", "fixture-route-tie-b-document", "Fixture Boox", []domain.PageVisit{{
		Page: 1, TotalPages: 100, Start: readingCardsNow.AddDate(0, 0, -21), Duration: 60,
	}})

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()

	summary := startedSummaryHTML(t, body)
	assert.Contains(t, summary, "2 more started books")
	assert.Contains(t, summary, "Route tie A")
	assert.Contains(t, summary, "Route tie B")
	assert.Contains(t, summary, `lang="de"`)
	assert.Contains(t, summary, `href="/reading#reading-started"`)
	assert.NotContains(t, summary, "filter=")
	assert.NotContains(t, summary, "language=")
	assert.NotContains(t, summary, "q=")

	newest, oldest := strings.Index(summary, "Route tie A"), strings.Index(summary, "Route tie B")
	require.True(t, newest >= 0 && oldest > newest, "the row follows Last read order: %s", summary)
	assert.Equal(t, 3, strings.Count(body, "data-book-id="), "only the three cards render: %s", body)
	assert.Greater(t, strings.Index(body, "data-started-summary"), strings.Index(body, `id="also-reading"`), "the row sits below the cards")
	assert.Less(t, strings.Index(body, "data-started-summary"), strings.Index(body, `id="reading-books-heading"`), "the row sits above Your books")
}

// TestStartedSummaryRowNamesOneOldBook proves the singular lead and that a Book
// read more than 14 days ago is in the row with its own language and time.
func TestStartedSummaryRowNamesOneOldBook(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC)
	lastRead := now.AddDate(0, 0, -20)
	book := domain.MyBook{
		Book:     domain.Book{ID: "old", Title: "Der ferne Spiegel", LanguageTag: "de", LanguageState: domain.LanguageChosen},
		LastRead: &lastRead,
	}

	html := renderStartedSummary(t, []domain.MyBook{book}, now)

	assert.Contains(t, html, "1 more started book")
	assert.NotContains(t, html, "1 more started books")
	assert.Contains(t, html, `lang="de"`)
	assert.Contains(t, html, `read <time datetime="2026-11-14T12:00:00Z"`)
	assert.NotContains(t, html, "Der ferne Spiegel read", "the Book title is not itself part of the time phrase")
	assert.Contains(t, html, `href="/reading#reading-started"`)
}

func TestStartedSummaryShowsAtMostThreeCovers(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC)
	books := make([]domain.MyBook, 0, 4)
	for _, id := range []string{"a", "b", "c", "d"} {
		books = append(books, domain.MyBook{Book: domain.Book{ID: id, Title: "Book " + id, LanguageTag: "de"}})
	}

	html := renderStartedSummary(t, books, now)

	assert.Contains(t, html, "4 more started books")
	assert.Equal(t, 3, strings.Count(html, `class="started-summary__cover"`), "at most three mini covers: %s", html)
}

func TestStartedSummaryRendersNothingWithoutRemainingBooks(t *testing.T) {
	t.Parallel()
	html := renderStartedSummary(t, nil, time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC))
	assert.NotContains(t, html, "data-started-summary")
	assert.NotContains(t, html, "more started book")
}
