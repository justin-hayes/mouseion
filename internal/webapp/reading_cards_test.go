package webapp

import (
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

// readingCardsNow is the instant the Also reading cards are tested at: the
// fixture's Seeded Reading days are still within the 14-day window.
var readingCardsNow = time.Date(2026, time.January, 3, 12, 0, 0, 0, time.UTC)

func alsoReadingCardHTML(t *testing.T, body, bookID string) string {
	t.Helper()
	start := strings.Index(body, `data-book-id="`+bookID+`"`)
	require.NotEqual(t, -1, start, "Also reading card for %s is missing", bookID)
	card := body[start:]
	end := strings.Index(card, "</li>")
	require.NotEqual(t, -1, end, "Also reading card for %s is unterminated", bookID)
	return card[:end]
}

func TestAlsoReadingCardsRenderInFeatureOrder(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC)
	card := func(id, title, language string, age time.Duration) readingBookView {
		lastRead := now.Add(-age)
		item := testReadingBook(id, title, testAnalyzed)
		item.Language = language
		item.Book.BookTitle = title
		item.LastRead = &lastRead
		item.Now = now
		item.Coverage = &domain.AnalysisCoverage{
			AnalyzableTokenCount: 1000, MatureTokenCount: 240, InStudyTokenCount: 250,
		}
		return item
	}
	html := renderReading(t, readingPageView{AlsoReading: []readingBookView{
		card("b", "Also Beta", "it", time.Hour),
		card("c", "Also Gamma", "de", 2*time.Hour),
		card("d", "Also Delta", "fr", 3*time.Hour),
	}})

	t.Run("the block is introduced", func(t *testing.T) {
		require.Contains(t, html, `id="also-reading"`)
		require.Contains(t, html, "Also reading")
		require.Contains(t, html, "Most recently read · up to 3")
	})

	t.Run("cards follow the feature order", func(t *testing.T) {
		beta, gamma, delta := strings.Index(html, "Also Beta"), strings.Index(html, "Also Gamma"), strings.Index(html, "Also Delta")
		require.True(t, beta >= 0 && gamma > beta && delta > gamma, "cards follow the feature order: %s", html)
	})

	t.Run("a card carries its language", func(t *testing.T) {
		require.Contains(t, html, `lang="it"`)
	})

	t.Run("a card carries its Last read", func(t *testing.T) {
		require.Contains(t, html, "1 hour ago")
		require.Contains(t, html, "2 hours ago")
	})

	t.Run("a card carries its coverage bar and figures", func(t *testing.T) {
		require.Contains(t, html, `role="img"`)
		require.Contains(t, html, "24.0% Mature")
		require.Contains(t, html, "1.0% in study")
	})

	t.Run("a card carries its actions", func(t *testing.T) {
		require.Contains(t, html, "Book details")
		require.NotContains(t, html, "Boost")
		require.NotContains(t, html, "data-boost-book")
		require.Contains(t, html, bookDetailURL("b"))
	})
}

func TestAlsoReadingRendersNoHeadingWithoutCards(t *testing.T) {
	t.Parallel()
	html := renderReading(t, readingPageView{})
	assert.NotContains(t, html, `id="also-reading"`)
	assert.NotContains(t, html, "Also reading")
	assert.NotContains(t, html, "Most recently read · up to 3")
}

func TestCurrentReadingHeroShowsWhenItWasLastRead(t *testing.T) {
	t.Parallel()
	currentReading := testReadingBook("current", "Der lange Weg nach Hause", testNoContent)
	lastRead := time.Date(2026, time.December, 4, 11, 0, 0, 0, time.UTC)
	currentReading.LastRead = &lastRead
	currentReading.Now = lastRead.Add(time.Hour)
	html := renderReading(t, readingPageView{CurrentReading: &currentReading})

	t.Run("the hero carries the Last read label", func(t *testing.T) {
		require.Contains(t, html, `class="current-hero__last-read"`)
	})
	t.Run("the hero carries the read time", func(t *testing.T) {
		require.Contains(t, html, `· read <time datetime="2026-12-04T11:00:00Z"`)
		require.Contains(t, html, "1 hour ago")
	})
}

func TestReadingPageFeaturesAlsoReadingCardsFromTheStore(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
		services.Clock = func() time.Time { return readingCardsNow }
	})
	// Two more Started Books with visits inside the window give the page three
	// cards beside the German hero, in Last read order.
	store.SeedBookStatus(fixtures.OwnerID, "fixture-italian-route", "fixture-italian-route-document", "fixture-cards-device", "2026-01-02", domain.BookStatusReading, readingCardsNow.Add(-26*time.Hour))
	store.SeedBookPageVisits(fixtures.OwnerID, "fixture-italian-route", "fixture-italian-route-document", "Fixture Boox", []domain.PageVisit{{
		Page: 1, TotalPages: 100, Start: readingCardsNow.Add(-2 * time.Hour), Duration: 60,
	}})
	store.SeedBookPageVisits(fixtures.OwnerID, "fixture-route-match", "fixture-route-match-document", "Fixture Boox", []domain.PageVisit{{
		Page: 1, TotalPages: 100, Start: readingCardsNow.Add(-24 * time.Hour), Duration: 60,
	}})

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	require.Contains(t, body, `id="also-reading"`, "the cross-language page features the cards: %s", body)
	assert.Contains(t, body, "Also reading")
	assert.Equal(t, 3, strings.Count(body, "data-book-id="), "at most three cards render: %s", body)

	// The Current reading keeps the hero; the cards follow Last read, newest
	// first: the Italian route (2 hours ago), Route match (a day ago), then the
	// Italian goal (a day and an hour ago).
	newest := strings.Index(body, "Italian route baseline")
	middle := strings.Index(body, "Route match: familiar German")
	oldest := strings.Index(body, "Una meta italiana")
	require.True(t, newest >= 0 && middle > newest && oldest > middle, "cards follow Last read order: %s", body)

	card := alsoReadingCardHTML(t, body, fixtures.ItalianGoalBookID)
	t.Run("the card carries its identity and language", func(t *testing.T) {
		require.Contains(t, card, "Una meta italiana")
		require.Contains(t, card, `lang="it"`)
	})
	t.Run("the card carries its Last read", func(t *testing.T) {
		require.Contains(t, card, "read ")
	})
	t.Run("the card carries its coverage bar", func(t *testing.T) {
		require.Contains(t, card, `role="img"`)
	})
	t.Run("the card's actions leave the study language", func(t *testing.T) {
		require.Contains(t, card, "Book details")
		require.NotContains(t, card, "Boost")
		require.NotContains(t, card, "data-boost-book")
		require.Contains(t, card, bookDetailURL(fixtures.ItalianGoalBookID))
	})
}

func TestReadingPageHasNoAlsoReadingHeadingWithoutCards(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.NotContains(t, body, `id="also-reading"`, "no Started Book was read within the window: %s", body)
	assert.NotContains(t, body, "Also reading")
}

func TestAlsoReadingCardDetailsLeaveTheStudyLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
		services.Clock = func() time.Time { return readingCardsNow }
	})
	ctx := context.Background()
	stored := func() string {
		t.Helper()
		language, err := store.GetStoredActiveStudyLanguage(ctx, fixtures.OwnerID)
		require.NoError(t, err)
		return language
	}
	require.Equal(t, "de", stored())

	detail := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.ItalianGoalBookID), nil, cookies)
	require.Equal(t, http.StatusOK, detail.Code)
	assert.Equal(t, "de", stored(), "Book details leaves the study language alone")
}

// TestReadingShowsTheBookLanguageTagNotTheSourceLanguage covers a Calibre
// re-push that corrects a Book's language: it updates the tag, not the
// acquired source, so Reading must show the tag.
func TestReadingShowsTheBookLanguageTagNotTheSourceLanguage(t *testing.T) {
	t.Parallel()
	build := func(id, title string) readingBookView {
		item := testReadingBook(id, title, testAnalyzed)
		item.Book.Source.Language = "de"
		item.Language = "fr"
		item.Book.BookAuthor = "A. Reader"
		return item
	}
	hero, card := build("hero", "Le Titre"), build("card", "La Carte")
	html := renderReading(t, readingPageView{CurrentReading: &hero, AlsoReading: []readingBookView{card}, ShowLanguageLabels: true})

	for name, want := range map[string]string{
		"the hero title":  `class="current-hero__title" lang="fr"`,
		"the card title":  `class="also-reading-card__title" lang="fr"`,
		"the card author": `class="also-reading-card__author" lang="fr"`,
	} {
		t.Run(name+" carries the tag", func(t *testing.T) { require.Contains(t, html, want) })
	}
	t.Run("nothing carries the source language", func(t *testing.T) { require.NotContains(t, html, `lang="de"`) })
}
