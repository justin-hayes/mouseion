package webapp

import (
	"context"
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReadingPageShowsEveryStudyLanguage covers the cross-language page at
// /reading: one hero across languages, every language's Books in the sections,
// and the masthead counting Started Books across them (ADR 0155 §1, §2).
func TestReadingPageShowsEveryStudyLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
	})
	ctx := context.Background()
	require.NoError(t, store.SetActiveStudyLanguage(ctx, fixtures.OwnerID, "it"))

	page := performReadingRequest(t, h, http.MethodGet, "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()

	// Both seeded Current readings tie on the qualifying day; the Book
	// identifier decides, so the German Book is the one hero.
	assert.Contains(t, body, `id="journey-book-`+fixtures.BookID+`"`, "the cross-language hero is missing: %s", body)
	assert.NotContains(t, body, `id="journey-book-`+fixtures.ItalianGoalBookID+`"`, "only one Book is the hero: %s", body)
	for _, want := range []string{
		"Der lange Weg nach Hause",
		"Una meta italiana",
		"2 languages · 3 started",
		`id="reading-started"`,
		`id="reading-attention"`,
		"Review updates",
	} {
		assert.Contains(t, body, want, "cross-language Reading missing %q: %s", want, body)
	}

	assert.NotContains(t, body, `id="active-study-language"`, "Reading has no study-language picker")
	stored, err := store.GetStoredActiveStudyLanguage(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, "it", stored, "Reading does not record the Last study language")
}

// TestReadingPageKeepsThePerLanguageAddress covers the other half of the
// transition: /{language}/reading still renders its own language.
func TestReadingPageKeepsThePerLanguageAddress(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)
	ctx := context.Background()
	require.NoError(t, store.SetActiveStudyLanguage(ctx, fixtures.OwnerID, "it"))

	page := performReadingRequest(t, h, http.MethodGet, "/it/reading", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `id="journey-book-`+fixtures.ItalianGoalBookID+`"`, "the Italian page keeps its hero")
	assert.NotContains(t, body, `id="journey-book-`+fixtures.BookID+`"`, "the Italian page does not show the German hero")
	assert.Contains(t, body, `id="active-study-language"`, "a per-language page keeps the picker")
	assert.Contains(t, body, "Italian collection")
}
