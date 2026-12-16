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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookWordsUpcomingFilterIsStrictAndCarried(t *testing.T) {
	t.Parallel()
	view, problem, status := parseBookWordsRequest(url.Values{"upcoming": {"1"}, "q": {"ha"}, "state": {"in-study"}}, "de", "book", true)
	assert.Equal(t, bookWordsReady, problem)
	assert.Equal(t, http.StatusOK, status)
	assert.True(t, view.Upcoming)
	assert.True(t, view.UpcomingAvailable)
	assert.True(t, view.Query.Upcoming)
	assert.Equal(t, bookWordsFilter{Prefix: "ha", State: "in-study", Upcoming: true}, view.Filter())
	assert.True(t, view.Filtered())

	for _, malformed := range []string{"", "0", "true", " 1", "1 ", "01", "yes"} {
		_, problem, status = parseBookWordsRequest(url.Values{"upcoming": {malformed}}, "de", "book", true)
		assert.Equal(t, bookWordsUpcomingMalformed, problem, malformed)
		assert.Equal(t, http.StatusBadRequest, status, malformed)
		assert.True(t, bookWordsHeadingFocused(bookWordsView{Upcoming: true, Page: domain.VocabularyBrowsePage{Page: 1}}))
	}

	_, problem, status = parseBookWordsRequest(url.Values{"upcoming": {"1"}}, "de", "book", false)
	assert.Equal(t, bookWordsUpcomingMalformed, problem, "a Book without Upcoming text refuses the filter")
	assert.Equal(t, http.StatusBadRequest, status)

	off, problem, status := parseBookWordsRequest(url.Values{"q": {"ha"}}, "de", "book", true)
	assert.Equal(t, bookWordsReady, problem)
	assert.Equal(t, http.StatusOK, status)
	assert.False(t, off.Upcoming)
	assert.False(t, off.Query.Upcoming)
	assert.True(t, off.UpcomingAvailable)
}

func TestBookWordsUpcomingURLsAndSummary(t *testing.T) {
	t.Parallel()
	view := bookWordsView{
		BookID: "book", Prefix: "ha", State: "in-study", Upcoming: true,
		Query: domain.VocabularyBrowseQuery{Page: 2},
		Page:  domain.VocabularyBrowsePage{Page: 2, Total: 51, CorpusRevision: "rev-1", CurrentBookID: "book"},
	}
	assert.Equal(t, "/books/book?page=2&q=ha&rev=rev-1&state=in-study&upcoming=1", bookWordsPageURL(2, view))
	assert.Equal(t, "/books/book?page=2&q=ha&state=in-study&upcoming=1", bookWordsRefreshURL(view))
	assert.Equal(t, "/books/book?state=in-study&upcoming=1", bookWordsClearPrefixURL(view))
	assert.Equal(t, "/books/book?q=ha&upcoming=1", bookWordsAllStatesURL(view))
	assert.Equal(t, "/books/book?q=ha&state=in-study&upcoming=1", bookWordsFirstPageURL(view))
	assert.Equal(t, "/books/book", bookWordsUnfilteredURL(view))

	assert.Equal(t, "2 words in this Book · coming up", bookWordsSummary(bookWordsView{Upcoming: true, Page: domain.VocabularyBrowsePage{Total: 2}}))
	assert.Equal(t, "1,204 words in this Book · coming up · In study · starting with “ha”",
		bookWordsSummary(bookWordsView{Upcoming: true, Prefix: "ha", State: "in-study", Page: domain.VocabularyBrowsePage{Total: 1204}}))
	assert.Equal(t, "3 words in this Book · coming up · starting with “ha”",
		bookWordsSummary(bookWordsView{Upcoming: true, Prefix: "ha", Page: domain.VocabularyBrowsePage{Total: 3}}))
	assert.Equal(t, "1,204 words in this Book · In study · starting with “ha”",
		bookWordsSummary(bookWordsView{Prefix: "ha", State: "in-study", Page: domain.VocabularyBrowsePage{Total: 1204}}), "filter off is unchanged")
}

func TestBrowseOriginCarriesTheUpcomingFilter(t *testing.T) {
	t.Parallel()
	origin := parseBrowseOrigin(url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"1"}, originKeyState: {"in-study"}, originKeyPage: {"2"}})
	require.True(t, origin.Active())
	assert.True(t, origin.Upcoming)
	assert.Equal(t, "1", origin.Values().Get(originKeyUpcoming))
	assert.Equal(t, "/books/book?page=2&state=in-study&upcoming=1", origin.ReturnURL())
	assert.False(t, parseBrowseOrigin(url.Values{originKeyBook: {"book"}, originKeyUpcoming: {"0"}}).Active(), "a malformed upcoming field drops the whole origin")
	assert.False(t, parseBrowseOrigin(url.Values{originKeyBook: {"book"}, originKeyUpcoming: {""}}).Active(), "an empty upcoming field drops the whole origin")
	assert.False(t, parseBrowseOrigin(url.Values{originKeyUpcoming: {"1"}}).Active(), "a partial origin is dropped whole")
	off := parseBrowseOrigin(url.Values{originKeyBook: {"book"}})
	assert.False(t, off.Upcoming)
	assert.False(t, off.Values().Has(originKeyUpcoming), "filter off emits no upcoming field")

	assert.True(t, safeConcordanceReturnKeys(url.Values{"term": {"haus"}, originKeyBook: {"book"}, originKeyUpcoming: {"1"}}))
	valid := "/de/corpus/concordance?term=haus&page=1&focus=x&from_book=book&from_upcoming=1#x"
	assert.Equal(t, valid, safeConcordanceReturnURL(valid, "de"))
	assert.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL("/de/corpus/concordance?term=haus&page=1&focus=x&from_book=book&from_upcoming=0#x", "de"))
	assert.Equal(t, "/de/corpus/concordance", safeConcordanceReturnURL("/de/corpus/concordance?term=haus&page=1&focus=x&from_upcoming=1#x", "de"), "partial origin is dropped")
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
	off := renderUpcomingBookWords(t, upcomingBookWordsView(page))
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*name="upcoming"`, off)
	assert.Contains(t, off, `value="1"`)
	assert.NotRegexp(t, `id="vocabulary-upcoming"[^>]*checked`, off, "an unchecked box is not checked")
	assert.NotContains(t, off, "data-upcoming", "filter off shows no coming up mark")
	assert.Contains(t, off, `data-looked-up>looked up 2×</small>`)
	assert.Contains(t, off, `data-met>met 4×</small>`)

	view := upcomingBookWordsView(page)
	view.Upcoming = true
	on := renderUpcomingBookWords(t, view)
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, on)
	assert.Contains(t, on, `<small data-upcoming>coming up 3×</small>`)
	assert.Contains(t, on, `<small data-upcoming>coming up 1×</small>`)
	assert.Contains(t, on, `data-looked-up>looked up 2×</small>`)
	assert.Contains(t, on, `data-met>met 4×</small>`)
	assert.Contains(t, on, `2 words in this Book · coming up`)
	assert.Contains(t, on, `autofocus`, "the results heading is focused after applying the filter")

	ineligible := upcomingBookWordsView(page)
	ineligible.UpcomingAvailable = false
	withoutCheckbox := renderUpcomingBookWords(t, ineligible)
	assert.NotContains(t, withoutCheckbox, `name="upcoming"`, "an ineligible Book renders no checkbox")
	assert.NotContains(t, withoutCheckbox, "data-upcoming")
}

func TestBookWordsUpcomingEmptyMalformedAndWithheldStates(t *testing.T) {
	t.Parallel()
	emptyPage := upcomingWordsPage()
	emptyPage.Rows = nil
	emptyPage.Total, emptyPage.InventoryTotal, emptyPage.ScopedInventoryTotal = 0, 0, 0
	view := upcomingBookWordsView(emptyPage)
	view.Upcoming = true
	empty := renderUpcomingBookWords(t, view)
	assert.Contains(t, empty, "No words coming up in this Book match these filters.")
	assert.Contains(t, empty, `class="empty-state"`, "the shared empty-state component is used")
	assert.Contains(t, empty, `href="/books/book-1">Show all words</a>`)
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, empty, "the checkbox remains in the empty state")

	malformed := bookWordsView{BookID: "book-1", Language: "de", Problem: bookWordsUpcomingMalformed, RequestedUpcoming: "0"}
	html := renderUpcomingBookWords(t, malformed)
	assert.Contains(t, html, "The Coming up view is not available")
	assert.Contains(t, html, `href="/books/book-1">Show all words</a>`)
	assert.NotContains(t, html, `id="vocabulary-browse-results"`, "no results are substituted")

	withheld := upcomingWordsPage()
	withheld.Rows = nil
	withheld.Total = 0
	withheld.BrowseCountsUpdating = true
	withheldView := upcomingBookWordsView(withheld)
	withheldView.Upcoming = true
	updating := renderUpcomingBookWords(t, withheldView)
	assert.Contains(t, updating, "Updating vocabulary counts")
	assert.NotContains(t, updating, "No words coming up in this Book match these filters.", "the withheld list takes precedence")
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, updating)

	withheld.BrowseCountsUpdating = false
	withheld.BrowseCountsUnavailable = true
	withheldView.Page = withheld
	unavailable := renderUpcomingBookWords(t, withheldView)
	assert.Contains(t, unavailable, "Vocabulary counts unavailable")
	assert.NotContains(t, unavailable, "No words coming up in this Book match these filters.")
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
	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, body)
	assert.Contains(t, body, "2 words in this Book · coming up")
	assert.Contains(t, fixtureUnitWordRow(body, "lesen"), `<small data-upcoming>coming up 3×</small>`)
	assert.Contains(t, fixtureUnitWordRow(body, "haus"), `<small data-upcoming>coming up 2×</small>`)
	assert.Empty(t, fixtureUnitWordRow(body, "gehen"))
	assert.Less(t, strings.Index(body, "term=lesen"), strings.Index(body, "term=haus"), "upcoming order leads with lesen")

	require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioNoAnalysis))
	noAnalysis := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
	assert.NotContains(t, noAnalysis.Body.String(), `name="upcoming"`, "no completed analysis renders no checkbox")
	filtered := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?upcoming=1", nil, cookies)
	assert.Equal(t, http.StatusBadRequest, filtered.Code)
	assert.Contains(t, filtered.Body.String(), "The Coming up view is not available")
	assert.Contains(t, filtered.Body.String(), `href="/books/`+fixtures.BookID+`">Show all words</a>`)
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
	assert.Contains(t, form, `id="vocabulary-state"`)
	assert.Contains(t, form, `id="vocabulary-upcoming"`)
	assert.Contains(t, form, `type="submit">Search</button>`)
}
