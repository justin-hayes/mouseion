package webapp

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMyBooksLanguageFilterIsKeptInTheAddress(t *testing.T) {
	t.Parallel()
	browse := MyBooksBrowseState{LanguageFilter: "it", Filter: myBooksFilterNeedsAction, MostReadable: true, Query: "faust"}

	t.Run("an explicit language is kept", func(t *testing.T) {
		request, ok := parseMyBooksBrowseRequest(&url.URL{RawQuery: "language=it"})
		require.True(t, ok)
		require.Equal(t, "it", request.languageFilter)
	})

	t.Run("an unknown language is not a not-found", func(t *testing.T) {
		request, ok := parseMyBooksBrowseRequest(&url.URL{RawQuery: "language=bogus"})
		require.True(t, ok)
		require.Equal(t, "bogus", request.languageFilter)
	})

	t.Run("an absent language shows All", func(t *testing.T) {
		request, ok := parseMyBooksBrowseRequest(&url.URL{})
		require.True(t, ok)
		require.Empty(t, request.languageFilter)
	})

	t.Run("the results address keeps every choice", func(t *testing.T) {
		require.Equal(t, "/reading?filter=needs-action&language=it&q=faust&sort=readable", myBooksResultsURL(browse))
	})

	t.Run("clearing the search keeps the language, filter and sort", func(t *testing.T) {
		require.Equal(t, "/reading?filter=needs-action&language=it&sort=readable", myBooksClearSearchURL(browse))
	})

	t.Run("changing the language keeps the other choices", func(t *testing.T) {
		require.Equal(t, "/reading?filter=needs-action&language=de&q=faust&sort=readable", myBooksLanguageFilterURL(browse, "de"))
	})

	t.Run("All keeps the language filter", func(t *testing.T) {
		require.Equal(t, "/reading?language=it&q=faust&sort=readable", myBooksFilterURL(browse, myBooksFilterAll))
	})

	t.Run("a Reading return address keeps its language", func(t *testing.T) {
		require.Equal(t, "/reading?filter=needs-action&language=it", myBooksReturnURL("/reading?language=it&filter=needs-action"))
	})

	t.Run("an old prefixed return address keeps its language as the filter", func(t *testing.T) {
		require.Equal(t, "/reading?language=de&q=faust", myBooksReturnURL("/de/reading?q=faust"))
	})

	t.Run("an old library return address keeps its filter and language", func(t *testing.T) {
		require.Equal(t, "/reading?filter=needs-action&language=it", myBooksReturnURL("/it/library?filter=needs-action"))
	})
}

func TestMyBooksLanguageOptionsCountEveryBookOfTheLanguage(t *testing.T) {
	t.Parallel()
	books := []domain.MyBook{
		{Book: domain.Book{ID: "de-1", LanguageState: domain.LanguageChosen, LanguageTag: "de"}},
		{Book: domain.Book{ID: "it-1", LanguageState: domain.LanguageChosen, LanguageTag: "it"}},
		{Book: domain.Book{ID: "de-2", LanguageState: domain.LanguageChosen, LanguageTag: "de"}},
		{Book: domain.Book{ID: "unchosen"}},
	}
	options := myBooksLanguageOptions(books)
	assert.Equal(t, []myBooksLanguageOption{
		{Label: "All · 4", Count: 4},
		{Language: "de", Label: "German · 2", Count: 2},
		{Language: "it", Label: "Italian · 1", Count: 1},
	}, options)

	assert.Equal(t, "it", myBooksActiveLanguageFilter("it", options))
	assert.Empty(t, myBooksActiveLanguageFilter("bogus", options), "an unknown language shows All")
	assert.Empty(t, myBooksActiveLanguageFilter("", options), "an absent language shows All")

	browse := MyBooksBrowseState{LanguageFilter: "it"}
	assert.True(t, myBooksBookInLanguage(browse, books[1]))
	assert.False(t, myBooksBookInLanguage(browse, books[0]))
	assert.False(t, myBooksBookInLanguage(browse, books[3]), "an unchosen Book belongs to no language")
}

func TestMyBooksLanguageFilterBecomesChipsFromSixLanguages(t *testing.T) {
	t.Parallel()
	booksFor := func(languages ...string) []domain.MyBook {
		books := make([]domain.MyBook, 0, len(languages))
		for i, language := range languages {
			books = append(books, domain.MyBook{Book: domain.Book{
				ID: fmt.Sprintf("book-%d", i), LanguageState: domain.LanguageChosen, LanguageTag: language,
			}})
		}
		return books
	}
	render := func(languages ...string) string {
		options := myBooksLanguageOptions(booksFor(languages...))
		var output bytes.Buffer
		require.NoError(t, MyBooksLanguageFilter(MyBooksBrowseState{Enabled: true, LanguageOptions: options}, false).Render(context.Background(), &output))
		return output.String()
	}

	five := render("de", "it", "fr", "el", "grc")
	assert.Contains(t, five, `class="segmented"`)
	assert.NotContains(t, five, "language-chip", "five languages stay one segmented strip")

	six := render("de", "it", "fr", "el", "grc", "la")
	assert.Contains(t, six, `class="language-chips"`, "six languages render as wrapping chips")
	assert.Contains(t, six, `class="language-chip"`)
	assert.NotContains(t, six, `class="segmented"`)
	assert.Contains(t, six, `data-language-filter="all"`)
	assert.Contains(t, six, `data-language-filter="la"`, "every language with Books is an option")
}

func TestReadingPageLanguageFilterNarrowsTheSectionsOnly(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
	})
	ctx := context.Background()
	all, err := store.ListMyBooksBrowse(ctx, fixtures.OwnerID, "", "", "", false, 0, 1000)
	require.NoError(t, err)

	page := performReadingRequest(t, h, http.MethodGet, "/reading?language=it", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()

	assert.Contains(t, body, `data-language-filter="it" aria-current="page"`, "the active language is current")
	assert.Contains(t, body, `name="language" value="it"`, "the search form keeps the filter")
	assert.Contains(t, body, fmt.Sprintf("All · %d", len(all.Items)))
	deCount, itCount := 0, 0
	for _, book := range all.Items {
		switch myBookStudyLanguage(book) {
		case "de":
			deCount++
		case "it":
			itCount++
		}
	}
	assert.Contains(t, body, fmt.Sprintf("German · %d", deCount))
	assert.Contains(t, body, fmt.Sprintf("Italian · %d", itCount))
	assert.NotContains(t, body, "French · ", "a language without Books has no option")

	// The hero and Needs your attention stay over every language: the German
	// hero and a German attention row remain while the sections are Italian.
	for _, want := range []string{
		`id="journey-book-` + fixtures.BookID + `"`,
		`id="reading-attention"`,
		`id="book-row-fixture-failed"`,
		`id="book-row-` + fixtures.ItalianGoalBookID + `"`,
	} {
		assert.Contains(t, body, want, "language filter changed the page above the sections: %s", body)
	}
	assert.NotContains(t, body, `id="book-row-`+fixtures.BookID+`"`, "the German Started row is narrowed away: %s", body)
}

func TestReadingPageStatusFilterCountsFollowTheLanguageFilter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.January, 3, 12, 0, 0, 0, time.UTC)
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.AnalysisInsights = fixtures.Insights{}
		services.Clock = func() time.Time { return now }
	})
	ctx := context.Background()
	all, err := store.ListMyBooksBrowse(ctx, fixtures.OwnerID, "", "", "", false, 0, 1000)
	require.NoError(t, err)
	italianCounts := domain.CountBookStates(myBooksBrowseBooks(MyBooksBrowseState{LanguageFilter: "it"}, all.Items), now, nil)
	allCounts := domain.CountBookStates(all.Items, now, nil)
	require.NotEqual(t, allCounts.NeedsAction, italianCounts.NeedsAction, "the fixture has attention Books in another language")

	page := performReadingRequest(t, h, http.MethodGet, "/reading?language=it", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, fmt.Sprintf("Needs action · %d", italianCounts.NeedsAction), "the status count follows the language filter")
	assert.Contains(t, body, fmt.Sprintf("Preparing · %d", italianCounts.Preparing), "the status count follows the language filter")
	assert.Contains(t, body, `id="book-row-fixture-failed"`, "Needs your attention stays unfiltered above Your books")
}

func TestReadingPageLanguageFilterCombinesWithSearchAndSort(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)

	page := performReadingRequest(t, h, http.MethodGet, "/reading?language=it&q=Una&sort=readable", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `id="book-row-`+fixtures.ItalianGoalBookID+`"`)
	assert.NotContains(t, body, `id="book-row-`+fixtures.BookID+`"`)
	assert.Contains(t, body, "Title order", "the most-readable sort stays on")
	assert.Contains(t, body, `data-language-filter="it" aria-current="page"`)
	assert.Contains(t, body, "/reading?language=it&amp;q=Una&amp;sort=readable", "the filter links keep the search and sort")
	assert.Contains(t, body, "/reading?language=de&amp;q=Una&amp;sort=readable", "another language keeps the search and sort")

	none := performReadingRequest(t, h, http.MethodGet, "/reading?language=de&q=Una", nil, cookies)
	require.Equal(t, http.StatusOK, none.Code)
	assert.Contains(t, none.Body.String(), "No Books in German match", "a filtered search says which language had no match")
}

func TestReadingPageUnknownLanguageShowsAll(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)

	page := performReadingRequest(t, h, http.MethodGet, "/reading?language=bogus", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `data-language-filter="all" aria-current="page"`, "All is the fallback: %s", body)
	assert.Contains(t, body, `id="book-row-`+fixtures.BookID+`"`, "every language's Books are shown")
}
