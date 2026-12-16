package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/require"
)

func TestBookWordsUpcomingFilterIsStrictAndCarried(t *testing.T) {
	t.Parallel()

	t.Run("a valid filter is carried", func(t *testing.T) {
		view, problem, status := parseBookWordsRequest(url.Values{"upcoming": {"1"}, "q": {"ha"}, "state": {"in-study"}}, "de", "book", bookWordsComingUpOffered)
		require.Equal(t, bookWordsReady, problem)
		require.Equal(t, http.StatusOK, status)
		require.True(t, view.Upcoming)
		require.True(t, view.UpcomingAvailable)
		require.True(t, view.Query.Upcoming)
		require.Equal(t, bookWordsFilter{Prefix: "ha", State: "in-study", Upcoming: true}, view.Filter())
		require.True(t, view.Filtered())
	})

	t.Run("malformed values are refused", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			values url.Values
		}{
			{name: "empty", values: url.Values{"upcoming": {""}}},
			{name: "zero", values: url.Values{"upcoming": {"0"}}},
			{name: "true", values: url.Values{"upcoming": {"true"}}},
			{name: "padded leading", values: url.Values{"upcoming": {" 1"}}},
			{name: "padded trailing", values: url.Values{"upcoming": {"1 "}}},
			{name: "zero padded", values: url.Values{"upcoming": {"01"}}},
			{name: "other value", values: url.Values{"upcoming": {"yes"}}},
			{name: "repeated conflicting", values: url.Values{"upcoming": {"1", "0"}}},
			{name: "repeated same", values: url.Values{"upcoming": {"1", "1"}}},
			{name: "present without a value", values: url.Values{"upcoming": {}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, problem, status := parseBookWordsRequest(tc.values, "de", "book", bookWordsComingUpOffered)
				require.Equal(t, bookWordsUpcomingMalformed, problem)
				require.Equal(t, http.StatusBadRequest, status)
			})
		}
	})

	t.Run("an ineligible Book refuses the filter", func(t *testing.T) {
		_, problem, status := parseBookWordsRequest(url.Values{"upcoming": {"1"}}, "de", "book", bookWordsComingUpUnavailable)
		require.Equal(t, bookWordsUpcomingMalformed, problem)
		require.Equal(t, http.StatusBadRequest, status)
	})

	t.Run("filter off leaves it unset", func(t *testing.T) {
		off, problem, status := parseBookWordsRequest(url.Values{"q": {"ha"}}, "de", "book", bookWordsComingUpOffered)
		require.Equal(t, bookWordsReady, problem)
		require.Equal(t, http.StatusOK, status)
		require.False(t, off.Upcoming)
		require.False(t, off.Query.Upcoming)
		require.True(t, off.UpcomingAvailable)
	})
}

func TestBookWordsUpcomingURLsAndSummary(t *testing.T) {
	t.Parallel()
	view := bookWordsView{
		BookID: "book", Prefix: "ha", State: "in-study", Upcoming: true,
		Query: domain.VocabularyBrowseQuery{Page: 2},
		Page:  domain.VocabularyBrowsePage{Page: 2, Total: 51, CorpusRevision: "rev-1", CurrentBookID: "book"},
	}

	t.Run("urls carry the filter", func(t *testing.T) {
		require.Equal(t, "/books/book?page=2&q=ha&rev=rev-1&state=in-study&upcoming=1", bookWordsPageURL(2, view))
		require.Equal(t, "/books/book?page=2&q=ha&state=in-study&upcoming=1", bookWordsRefreshURL(view))
		require.Equal(t, "/books/book?state=in-study&upcoming=1", bookWordsClearPrefixURL(view))
		require.Equal(t, "/books/book?q=ha&upcoming=1", bookWordsAllStatesURL(view))
		require.Equal(t, "/books/book?q=ha&state=in-study&upcoming=1", bookWordsFirstPageURL(view))
		require.Equal(t, "/books/book", bookWordsUnfilteredURL(view))
	})

	t.Run("summary names coming up after the count", func(t *testing.T) {
		require.Equal(t, "2 words in this Book · coming up", bookWordsSummary(bookWordsView{Upcoming: true, Page: domain.VocabularyBrowsePage{Total: 2}}))
		require.Equal(t, "1,204 words in this Book · coming up · In study · starting with “ha”",
			bookWordsSummary(bookWordsView{Upcoming: true, Prefix: "ha", State: "in-study", Page: domain.VocabularyBrowsePage{Total: 1204}}))
		require.Equal(t, "3 words in this Book · coming up · starting with “ha”",
			bookWordsSummary(bookWordsView{Upcoming: true, Prefix: "ha", Page: domain.VocabularyBrowsePage{Total: 3}}))
		require.Equal(t, "1,204 words in this Book · In study · starting with “ha”",
			bookWordsSummary(bookWordsView{Prefix: "ha", State: "in-study", Page: domain.VocabularyBrowsePage{Total: 1204}}), "filter off is unchanged")
	})

	t.Run("an applied filter focuses the results heading", func(t *testing.T) {
		require.True(t, bookWordsHeadingFocused(bookWordsView{Upcoming: true, Page: domain.VocabularyBrowsePage{Page: 1}}))
	})
}

func TestBrowseOriginCarriesTheUpcomingFilter(t *testing.T) {
	t.Parallel()

	t.Run("valid origin carries the filter and return restores it", func(t *testing.T) {
		origin := parseBrowseOrigin(url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"1"}, originKeyState: {"in-study"}, originKeyPage: {"2"}})
		require.True(t, origin.Active())
		require.True(t, origin.Upcoming)
		require.Equal(t, "1", origin.Values().Get(originKeyUpcoming))
		require.Equal(t, "/books/book?page=2&state=in-study&upcoming=1", origin.ReturnURL())
	})

	t.Run("malformed upcoming drops the whole origin", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			values url.Values
		}{
			{name: "zero", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"0"}}},
			{name: "empty", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {""}}},
			{name: "repeated conflicting", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"1", "0"}}},
			{name: "repeated same", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"1", "1"}}},
			{name: "present without a value", values: url.Values{originKeyBook: {"book"}, originKeyUpcoming: {}}},
			{name: "partial origin", values: url.Values{originKeyUpcoming: {"1"}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				require.False(t, parseBrowseOrigin(tc.values).Active())
			})
		}
	})

	t.Run("filter off emits no upcoming field", func(t *testing.T) {
		off := parseBrowseOrigin(url.Values{originKeyBook: {"book"}})
		require.False(t, off.Upcoming)
		require.False(t, off.Values().Has(originKeyUpcoming))
	})

	t.Run("safe Concordance return validates it with the origin", func(t *testing.T) {
		require.True(t, safeConcordanceReturnKeys(url.Values{"term": {"haus"}, originKeyBook: {"book"}, originKeyUpcoming: {"1"}}))
		valid := "/de/corpus/concordance?term=haus&page=1&focus=x&from_book=book&from_upcoming=1#x"
		require.Equal(t, valid, safeConcordanceReturnURL(valid, "de"))
		require.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL("/de/corpus/concordance?term=haus&page=1&focus=x&from_book=book&from_upcoming=0#x", "de"))
		require.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL("/de/corpus/concordance?term=haus&page=1&focus=x&from_book=book&from_upcoming=1&from_upcoming=0#x", "de"))
		require.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL("/de/corpus/concordance?term=haus&page=1&focus=x&from_upcoming=1#x", "de"), "partial origin is dropped")
	})
}

func renderUpcomingBookWords(t *testing.T, view bookWordsView) string {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, BookWords(view).Render(context.Background(), &output))
	return output.String()
}

func upcomingWordsPage() domain.VocabularyBrowsePage {
	return domain.VocabularyBrowsePage{
		CurrentBookID: "book-1", Total: 2, InventoryTotal: 2, ScopedInventoryTotal: 2, CorpusRevision: "rev",
		Books: []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
		Rows: []domain.VocabularyBrowseRow{
			{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, UpcomingCount: 3, LookedUpCount: 2, EncounterCount: 4, StudyState: domain.VocabularyStudyNotIntroduced},
			{CanonicalLemma: "lesen", UPOS: "VERB", OccurrenceCount: 1, UpcomingCount: 1, StudyState: domain.VocabularyStudyInStudy},
		},
	}
}

func upcomingBookWordsView(page domain.VocabularyBrowsePage) bookWordsView {
	view := bookWordsView{
		BookID: "book-1", Language: "de", UpcomingAvailable: true, Page: page,
		Query: domain.VocabularyBrowseQuery{Language: "de", CurrentBookID: "book-1", ReadingBookID: "book-1", Page: 1},
	}
	for _, row := range page.Rows {
		view.Rows = append(view.Rows, bookWordRow{VocabularyBrowseRow: row, State: bookWordStateOf(row)})
	}
	return view
}

func TestBookWordsComingUpCheckboxAndRowMark(t *testing.T) {
	t.Parallel()
	page := upcomingWordsPage()

	t.Run("filter off shows the unchecked box and no mark", func(t *testing.T) {
		off := renderUpcomingBookWords(t, upcomingBookWordsView(page))
		require.Regexp(t, `id="vocabulary-upcoming"[^>]*name="upcoming"`, off)
		require.Contains(t, off, `value="1"`)
		require.NotRegexp(t, `id="vocabulary-upcoming"[^>]*checked`, off, "an unchecked box is not checked")
		require.NotContains(t, off, "data-upcoming", "filter off shows no coming up mark")
		require.Contains(t, off, `data-looked-up>looked up 2×</small>`)
		require.Contains(t, off, `data-met>met 4×</small>`)
	})

	t.Run("filter on checks the box and shows counts beside the existing marks", func(t *testing.T) {
		view := upcomingBookWordsView(page)
		view.Upcoming = true
		on := renderUpcomingBookWords(t, view)
		require.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, on)
		require.Contains(t, on, `<small data-upcoming>coming up 3×</small>`)
		require.Contains(t, on, `<small data-upcoming>coming up 1×</small>`)
		require.Contains(t, on, `data-looked-up>looked up 2×</small>`)
		require.Contains(t, on, `data-met>met 4×</small>`)
		require.Contains(t, on, `2 words in this Book · coming up`)
		require.Contains(t, on, `autofocus`, "the results heading is focused after applying the filter")
	})

	t.Run("an ineligible Book renders no checkbox or mark", func(t *testing.T) {
		ineligible := upcomingBookWordsView(page)
		ineligible.UpcomingAvailable = false
		withoutCheckbox := renderUpcomingBookWords(t, ineligible)
		require.NotContains(t, withoutCheckbox, `name="upcoming"`)
		require.NotContains(t, withoutCheckbox, "data-upcoming")
	})
}

func TestBookWordsUpcomingEmptyMalformedAndWithheldStates(t *testing.T) {
	t.Parallel()

	t.Run("empty upcoming list keeps the checkbox and shows the shared empty state", func(t *testing.T) {
		emptyPage := upcomingWordsPage()
		emptyPage.Rows = nil
		emptyPage.Total, emptyPage.InventoryTotal, emptyPage.ScopedInventoryTotal = 0, 0, 0
		view := upcomingBookWordsView(emptyPage)
		view.Upcoming = true
		empty := renderUpcomingBookWords(t, view)
		require.Contains(t, empty, "No words coming up in this Book match these filters.")
		require.Contains(t, empty, `class="empty-state"`, "the shared empty-state component is used")
		require.Contains(t, empty, `href="/books/book-1">Show all words</a>`)
		require.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, empty, "the checkbox remains in the empty state")
	})

	t.Run("malformed upcoming shows recovery without results", func(t *testing.T) {
		malformed := bookWordsView{BookID: "book-1", Language: "de", Problem: bookWordsUpcomingMalformed, RequestedUpcoming: "0"}
		html := renderUpcomingBookWords(t, malformed)
		require.Contains(t, html, "The Coming up view is not available")
		require.Contains(t, html, `href="/books/book-1">Show all words</a>`)
		require.NotContains(t, html, `id="vocabulary-browse-results"`, "no results are substituted")

		languageLess := bookWordsView{BookID: "book-1", Problem: bookWordsUpcomingMalformed, RequestedUpcoming: "1"}
		html = renderUpcomingBookWords(t, languageLess)
		require.Contains(t, html, "The Coming up view is not available")
		require.NotContains(t, html, "Study language:", "a page without a word list has no language to name")
	})

	t.Run("withheld counts take precedence over the empty state", func(t *testing.T) {
		withheld := upcomingWordsPage()
		withheld.Rows = nil
		withheld.Total = 0
		withheld.BrowseCountsUpdating = true
		withheldView := upcomingBookWordsView(withheld)
		withheldView.Upcoming = true
		updating := renderUpcomingBookWords(t, withheldView)
		require.Contains(t, updating, "Updating vocabulary counts")
		require.NotContains(t, updating, "No words coming up in this Book match these filters.")
		require.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, updating)

		withheld.BrowseCountsUpdating = false
		withheld.BrowseCountsUnavailable = true
		withheldView.Page = withheld
		unavailable := renderUpcomingBookWords(t, withheldView)
		require.Contains(t, unavailable, "Vocabulary counts unavailable")
		require.NotContains(t, unavailable, "No words coming up in this Book match these filters.")
	})
}

func fixtureUnitWordRow(page, lemma string) string {
	for _, row := range strings.Split(page, "<tr ")[1:] {
		row, _, _ = strings.Cut(row, "</tr>")
		if strings.Contains(row, "term="+lemma+"&amp;upos=") || strings.Contains(row, "term="+lemma+"&upos=") {
			return row
		}
	}
	return ""
}

func TestBookDetailFixtureOffersAndAppliesComingUp(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSession(t)

	t.Run("the fixture Book offers and applies the filter", func(t *testing.T) {
		response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?upcoming=1", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		require.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, body)
		require.Contains(t, body, "2 words in this Book · coming up")
		require.Contains(t, fixtureUnitWordRow(body, "lesen"), `<small data-upcoming>coming up 3×</small>`)
		require.Contains(t, fixtureUnitWordRow(body, "haus"), `<small data-upcoming>coming up 2×</small>`)
		require.Empty(t, fixtureUnitWordRow(body, "gehen"))
		require.Less(t, strings.Index(body, "term=lesen"), strings.Index(body, "term=haus"), "upcoming order leads with lesen")
	})

	t.Run("the no-analysis scenario hides the checkbox and refuses the filter", func(t *testing.T) {
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioNoAnalysis))
		noAnalysis := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
		require.NotContains(t, noAnalysis.Body.String(), `name="upcoming"`, "no completed analysis renders no checkbox")
		require.NotContains(t, noAnalysis.Body.String(), "Coming up", "no completed analysis renders no filter")
		filtered := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?upcoming=1", nil, cookies)
		require.Equal(t, http.StatusBadRequest, filtered.Code)
		require.Contains(t, filtered.Body.String(), "The Coming up view is not available")
		require.Contains(t, filtered.Body.String(), `href="/books/`+fixtures.BookID+`">Show all words</a>`)
	})
}

func TestBookWordsUpcomingCheckboxIsBesideTheStateSelectInSameForm(t *testing.T) {
	t.Parallel()
	page := upcomingWordsPage()
	view := upcomingBookWordsView(page)
	html := renderUpcomingBookWords(t, view)
	formStart := strings.Index(html, `data-book-words-filter`)
	require.NotEqual(t, -1, formStart)
	formEnd := strings.Index(html[formStart:], "</form>")
	require.NotEqual(t, -1, formEnd)
	form := html[formStart : formStart+formEnd]
	require.Contains(t, form, `id="vocabulary-state"`)
	require.Contains(t, form, `id="vocabulary-upcoming"`)
	require.Contains(t, form, `type="submit">Search</button>`)
}
