package webapp

import (
	"bytes"
	"context"
	"errors"
	stdhtml "html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var vocabularyHeadingTagPattern = regexp.MustCompile(`<[^>]+>`)

// vocabularyHeadingText reads the results heading's full text content,
// including its visually hidden applied filters.
func vocabularyHeadingText(body string) string {
	const marker = `<h2 id="vocabulary-results-heading"`
	at := strings.Index(body, marker)
	if at < 0 {
		return ""
	}
	rest := body[at:]
	rest = rest[strings.Index(rest, ">")+1:]
	end := strings.Index(rest, "</h2>")
	if end < 0 {
		return ""
	}
	return stdhtml.UnescapeString(vocabularyHeadingTagPattern.ReplaceAllString(rest[:end], ""))
}

func TestVocabularyAddressCanonicalization(t *testing.T) {
	t.Parallel()

	t.Run("an empty query is the first page without a revision", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, vocabularyAddress{Page: 1}, address)
		require.Equal(t, "/de/corpus/vocabulary", vocabularyURL("de", address))
	})
	t.Run("a page and an opaque revision round trip", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{"page": {"2"}, "rev": {" old "}})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, vocabularyAddress{Page: 2, Revision: " old "}, address)
		require.Equal(t, "/de/corpus/vocabulary?page=2&rev=+old+", vocabularyURL("de", address))
	})
	t.Run("a page containing a zero is a decimal page", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{"page": {"20"}})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, 20, address.Page)
	})
	t.Run("an explicit first page is the default", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{"page": {"1"}})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, vocabularyAddress{Page: 1}, address)
		require.Equal(t, "/de/corpus/vocabulary", vocabularyURL("de", address))
	})
	for _, raw := range []string{"abc", "0", "-1", " 2", "2 ", "1.5", "+2", "99999999999999999999"} {
		t.Run("malformed page "+raw, func(t *testing.T) {
			_, problem, status := parseVocabularyAddress(url.Values{"page": {raw}, "rev": {"stale"}})
			require.Equal(t, vocabularyPageMalformed, problem)
			require.Equal(t, http.StatusBadRequest, status)
		})
	}
	t.Run("defaults are omitted and keys stay alphabetical", func(t *testing.T) {
		require.Equal(t, "/de/corpus/vocabulary", vocabularyURL("de", vocabularyAddress{Page: 1}))
		require.Equal(t, "/de/corpus/vocabulary?rev=r", vocabularyURL("de", vocabularyAddress{Page: 1, Revision: "r"}))
		require.Equal(t, "/de/corpus/vocabulary?page=3", vocabularyURL("de", vocabularyAddress{Page: 3}))
		require.Equal(t, "/corpus/vocabulary?page=3", vocabularyURL("", vocabularyAddress{Page: 3}))
	})
}

func TestVocabularyAddressBookCanonicalization(t *testing.T) {
	t.Parallel()

	t.Run("repeated Books are deduplicated and sorted ascending", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{"book": {"book-b", "book-a", "book-b", "book-c"}})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, []string{"book-a", "book-b", "book-c"}, address.Books)
		require.Equal(t, "/de/corpus/vocabulary?book=book-a&book=book-b&book=book-c", vocabularyURL("de", address))
	})
	t.Run("no Book parameter selects all Books", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		assert.Empty(t, address.Books)
	})
	t.Run("an empty Book value is kept for validation to refuse as 404", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{"book": {""}, "page": {"2"}, "rev": {"r"}})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, []string{""}, address.Books)
		require.Equal(t, "/de/corpus/vocabulary?page=2&rev=r", vocabularyURL("de", address), "built links omit an empty book parameter")
	})
}

func TestVocabularySelectedBooksValidation(t *testing.T) {
	t.Parallel()
	options := []domain.MyBook{
		{Book: domain.Book{ID: "book-1"}},
		{Book: domain.Book{ID: "book-2"}},
	}
	for _, tc := range []struct {
		name   string
		books  []string
		want   vocabularyProblem
		status int
	}{
		{name: "no selection is all Books", status: http.StatusOK},
		{name: "each selected Book is a language option", books: []string{"book-1", "book-2"}, status: http.StatusOK},
		{name: "another learner's or language's Book is refused", books: []string{"book-1", "book-3"}, want: vocabularyBooksUnavailable, status: http.StatusNotFound},
		{name: "an empty Book id is refused", books: []string{""}, want: vocabularyBooksUnavailable, status: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			problem, status := validateVocabularyBooks(vocabularyAddress{Books: tc.books}, options)
			assert.Equal(t, tc.want, problem)
			assert.Equal(t, tc.status, status)
		})
	}
}

func TestVocabularyBooksSummaryAndClearURL(t *testing.T) {
	t.Parallel()
	analyzedA := analyzedVocabularyBook("book-1", "Alpha Book")
	analyzedB := analyzedVocabularyBook("book-2", "Beta Book")
	unanalyzed := domain.MyBook{Book: domain.Book{ID: "book-3", Title: "Gamma Book", LanguageTag: "de", OwnerID: "owner-1"}}
	options := []domain.MyBook{analyzedA, analyzedB, unanalyzed}
	view := vocabularyView{
		Language:    "de",
		Address:     vocabularyAddress{Books: []string{"book-1", "book-2"}, Page: 2, Revision: "old"},
		BookOptions: options,
	}

	t.Run("several selected Books read by count", func(t *testing.T) {
		require.Equal(t, "2 Books", vocabularyBooksSummary(view))
	})
	t.Run("clearing Books clears only the selection and resets page, revision and Coming up", func(t *testing.T) {
		cleared := view
		cleared.Address = vocabularyAddress{
			Books: []string{"book-1", "book-2"}, Page: 2, Revision: "old",
			Prefix: "ha", State: "mature", POS: []string{"NOUN"}, Sort: "lemma", Upcoming: true,
		}
		require.Equal(t, "/de/corpus/vocabulary?pos=NOUN&q=ha&sort=lemma&state=mature", vocabularyClearBooksURL(cleared))
	})
	t.Run("one selected analyzed Book reads its title", func(t *testing.T) {
		one := view
		one.Address.Books = []string{"book-1"}
		require.Equal(t, "Alpha Book", vocabularyBooksSummary(one))
	})
	t.Run("one selected unanalyzed Book reads its title", func(t *testing.T) {
		one := view
		one.Address.Books = []string{"book-3"}
		require.Equal(t, "Gamma Book", vocabularyBooksSummary(one))
	})
	t.Run("no selection counts the analyzed Books", func(t *testing.T) {
		all := view
		all.Address = vocabularyAddress{Page: 1}
		require.Equal(t, "All analyzed Books (2)", vocabularyBooksSummary(all))
	})
	t.Run("no analyzed Books reads so", func(t *testing.T) {
		noAnalyzed := view
		noAnalyzed.Address = vocabularyAddress{Page: 1}
		noAnalyzed.BookOptions = []domain.MyBook{unanalyzed}
		require.Equal(t, "No analyzed Books", vocabularyBooksSummary(noAnalyzed))
	})
	t.Run("no options at all also reads No analyzed Books", func(t *testing.T) {
		noOptions := view
		noOptions.Address = vocabularyAddress{Page: 1}
		noOptions.BookOptions = nil
		require.Equal(t, "No analyzed Books", vocabularyBooksSummary(noOptions))
	})
}

func TestVocabularyViewURLs(t *testing.T) {
	t.Parallel()
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Books: []string{"book-1", "book-2"}, Page: 2, Revision: "old"},
		Page:     domain.VocabularyBrowsePage{Page: 2, Total: 51, CorpusRevision: "loaded"},
	}
	t.Run("paging keeps the Books and carries the loaded revision", func(t *testing.T) {
		require.Equal(t, "/de/corpus/vocabulary?book=book-1&book=book-2&page=3&rev=loaded", vocabularyPageURL(3, view))
	})
	t.Run("page 1 is omitted from built links", func(t *testing.T) {
		require.Equal(t, "/de/corpus/vocabulary?book=book-1&book=book-2&rev=loaded", vocabularyPageURL(1, view))
	})
	t.Run("refresh keeps the Books and page and drops the revision", func(t *testing.T) {
		require.Equal(t, "/de/corpus/vocabulary?book=book-1&book=book-2&page=2", vocabularyRefreshURL(view))
	})
	t.Run("first page drops page and revision and keeps the Books", func(t *testing.T) {
		require.Equal(t, "/de/corpus/vocabulary?book=book-1&book=book-2", vocabularyFirstPageURL(view))
	})
	t.Run("clear filters keeps the selected Books", func(t *testing.T) {
		require.Equal(t, "/de/corpus/vocabulary?book=book-1&book=book-2", vocabularyClearFiltersURL(view))
	})
	t.Run("clearing Books drops page and revision", func(t *testing.T) {
		require.Equal(t, "/de/corpus/vocabulary", vocabularyClearBooksURL(view))
	})
	t.Run("changing sort keeps the selected Books and drops page and revision", func(t *testing.T) {
		require.Equal(t, "/de/corpus/vocabulary?book=book-1&book=book-2&sort=lemma", vocabularySortURL("lemma", view))
	})
}

func TestVocabularySummaryAndSubtitle(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		view vocabularyView
		want string
	}{
		{"one word", vocabularyView{Page: domain.VocabularyBrowsePage{Page: 1, Total: 1}}, "1 word · Page 1 of 1"},
		{"many words", vocabularyView{Page: domain.VocabularyBrowsePage{Page: 2, Total: 1204}}, "1,204 words · Page 2 of 49"},
		{"no words omit the page part", vocabularyView{Address: vocabularyAddress{Page: 2}, Page: domain.VocabularyBrowsePage{Page: 2, Total: 0}}, "0 words"},
		{"several words on one page", vocabularyView{Page: domain.VocabularyBrowsePage{Page: 1, Total: 3}}, "3 words · Page 1 of 1"},
		{"the address page does not override the loaded page", vocabularyView{Address: vocabularyAddress{Page: 2}, Page: domain.VocabularyBrowsePage{Page: 1, Total: 26}}, "26 words · Page 1 of 2"},
		{"a zero loaded page uses the address page", vocabularyView{Address: vocabularyAddress{Page: 2}, Page: domain.VocabularyBrowsePage{Total: 26}}, "26 words · Page 2 of 2"},
		{"page one is implicit", vocabularyView{Page: domain.VocabularyBrowsePage{Total: 26}}, "26 words · Page 1 of 2"},
	} {
		t.Run("summary: "+tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, vocabularySummary(tc.view))
		})
	}
	t.Run("applied filters name coming up, part of speech, state and prefix in order", func(t *testing.T) {
		require.Equal(t, " · coming up · noun, verb · Mature · starting with “ha”", vocabularyAppliedFilters(vocabularyView{
			Address: vocabularyAddress{Prefix: " ha ", State: "mature", POS: []string{"VERB", "NOUN"}, Upcoming: true},
		}))
	})
	t.Run("all four parts of speech apply no filter", func(t *testing.T) {
		require.Empty(t, vocabularyAppliedFilters(vocabularyView{
			Address: vocabularyAddress{POS: []string{"NOUN", "VERB", "ADJ", "ADV"}},
		}))
	})
	t.Run("subtitle names the study language", func(t *testing.T) {
		require.Equal(t, "Every word in your German books.", vocabularySubtitle("de"))
	})
	t.Run("subtitle is empty without a language", func(t *testing.T) {
		require.Empty(t, vocabularySubtitle(""))
	})
}

func TestVocabularyPagerSummary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		page domain.VocabularyBrowsePage
		want string
	}{
		{"first page", domain.VocabularyBrowsePage{Page: 1, Total: 42}, "Showing 1–25 of 42 words · Page 1 of 2"},
		{"last page", domain.VocabularyBrowsePage{Page: 2, Total: 42}, "Showing 26–42 of 42 words · Page 2 of 2"},
		{"single row page", domain.VocabularyBrowsePage{Page: 2, Total: 26}, "Showing 26 of 26 words · Page 2 of 2"},
		{"total one", domain.VocabularyBrowsePage{Page: 1, Total: 1}, "Showing 1 of 1 word · Page 1 of 1"},
		{"larger totals", domain.VocabularyBrowsePage{Page: 41, Total: 1204}, "Showing 1,001–1,025 of 1,204 words · Page 41 of 49"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, vocabularyPagerSummary(tc.page))
		})
	}
}

type vocabularyStateStore struct {
	*fixtures.Store
	page domain.VocabularyBrowsePage
	err  error
	wait bool
}

func (s vocabularyStateStore) ListVocabularyBrowsePage(ctx context.Context, _, language string, _ domain.VocabularyBrowseQuery) (domain.VocabularyBrowsePage, error) {
	if s.wait {
		<-ctx.Done()
		return domain.VocabularyBrowsePage{}, ctx.Err()
	}
	if s.err != nil {
		return domain.VocabularyBrowsePage{}, s.err
	}
	page := s.page
	page.Language = language
	return page, nil
}

func renderVocabularyState(t *testing.T, services Services, target string) (int, string) {
	t.Helper()
	h := &Handler{services: services}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	view, status := h.loadVocabularyView(request.Context(), request, "owner-1", "de")
	var output bytes.Buffer
	require.NoError(t, VocabularyListPageView(domain.User{Username: "learner"}, "csrf", view).Render(context.Background(), &output))
	return status, output.String()
}

func TestVocabularyViewStatesRenderOwnMessages(t *testing.T) {
	t.Parallel()
	readyBook := []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}}
	row := domain.VocabularyBrowseRow{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, BookCount: 1}

	t.Run("no Books in the language", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{Rows: []domain.VocabularyBrowseRow{row}}}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary")
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, html, "No Books in this study language yet. Add or sync a Book in this language to list its words here.")
		require.Contains(t, html, `href="/reading"`)
		require.NotContains(t, html, "data-book-word", "rows are withheld")
		require.NotContains(t, html, `id="vocabulary-results-heading"`)
	})
	t.Run("no analyzed Books", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
			Books: []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book"}},
			Rows:  []domain.VocabularyBrowseRow{row},
		}}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary")
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, html, "No analyzed Books in this study language yet. Analyze a Book to list its words here.")
		require.Contains(t, html, `href="/reading"`)
		require.NotContains(t, html, "data-book-word", "rows are withheld")
		require.NotContains(t, html, `id="vocabulary-results-heading"`)
	})
	t.Run("counts updating", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 1, Rows: []domain.VocabularyBrowseRow{row},
			BrowseCountsUpdating: true, CorpusRevision: "rev-1",
		}}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=2&rev=rev-1")
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, html, `id="vocabulary-counts-status"`)
		require.Contains(t, html, "Updating vocabulary counts.")
		require.Contains(t, html, "Words are withheld until every currently analyzed Book in this study language has exact, ready counts. Refresh status to check again.")
		require.Contains(t, html, `href="/de/corpus/vocabulary?page=2"`, "refresh status keeps the page and drops the revision")
		require.NotContains(t, html, "data-book-word", "rows are withheld")
		require.NotContains(t, html, `id="vocabulary-results-heading"`)
	})
	t.Run("counts unavailable", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 1, Rows: []domain.VocabularyBrowseRow{row},
			BrowseCountsUnavailable: true, CorpusRevision: "rev-1",
		}}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=2&rev=rev-1")
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, html, `id="vocabulary-counts-status"`)
		require.Contains(t, html, "Vocabulary counts unavailable.")
		require.Contains(t, html, "Counts could not be rebuilt after repeated attempts.")
		require.Contains(t, html, "restart Mouseion")
		require.Contains(t, html, `href="/de/corpus/vocabulary?page=2"`)
		require.NotContains(t, html, "data-book-word", "rows are withheld")
		require.NotContains(t, html, `id="vocabulary-results-heading"`)
	})
	t.Run("failed read", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), err: errors.New("database unavailable")}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=2&rev=rev-1")
		require.Equal(t, http.StatusInternalServerError, status)
		require.Contains(t, html, "Words could not be loaded")
		require.Contains(t, html, "Your search was not applied")
		require.Contains(t, html, `name="page" value="2"`, "retry preserves the page")
		require.Contains(t, html, `name="rev" value="rev-1"`, "retry preserves the revision")
		require.Contains(t, html, `>First page</a>`)
		require.Contains(t, html, `href="/de/corpus/vocabulary"`)
		require.NotContains(t, html, "data-book-word")
	})
	t.Run("timed out read", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), wait: true}
		services := browseTestServices(store)
		services.InteractiveReadTimeout = 20 * time.Millisecond
		status, html := renderVocabularyState(t, services, "/de/corpus/vocabulary?page=3")
		require.Equal(t, http.StatusGatewayTimeout, status)
		require.Contains(t, html, "Words could not be loaded")
		require.Contains(t, html, "Retry")
		require.Contains(t, html, `name="page" value="3"`)
	})
	t.Run("changed revision is refused before a page past the end", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 1, CorpusRevision: "revision-new", Rows: []domain.VocabularyBrowseRow{row},
		}}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=9&rev=revision-old")
		require.Equal(t, http.StatusConflict, status)
		require.Contains(t, html, "Current evidence changed")
		require.Contains(t, html, "Refresh words")
		require.Contains(t, html, `feedback--error`, "a blocking failure uses error feedback")
		require.Contains(t, html, `<a class="button" href="/de/corpus/vocabulary">Refresh words</a>`)
		require.NotContains(t, html, `role="button"`, "navigation keeps native link semantics")
		require.Contains(t, html, `href="/de/corpus/vocabulary"`)
		require.NotContains(t, html, "revision-new")
		require.NotContains(t, html, "rev=")
		require.Contains(t, html, `data-vocabulary-filter`, "a non-malformed recovery address keeps the filter bar")
		require.Contains(t, html, `id="vocabulary-prefix"`)
		require.NotContains(t, html, "data-book-word")
	})
	t.Run("page past the end", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 51, CorpusRevision: "revision-1",
		}}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=4&rev=revision-1")
		require.Equal(t, http.StatusNotFound, status)
		require.Contains(t, html, "That page is not available")
		require.Contains(t, html, "Page 4 is past the end of these results, which have 3.")
		require.Contains(t, html, `feedback--error`)
		require.Contains(t, html, `>First page</a>`)
		require.Contains(t, html, `<a class="button" href="/de/corpus/vocabulary">First page</a>`, "first page drops the revision")
		require.Contains(t, html, `data-vocabulary-filter`, "a non-malformed recovery address keeps the filter bar")
		require.Contains(t, html, `id="vocabulary-prefix"`)
		require.NotContains(t, html, "data-book-word")
	})
	t.Run("malformed page", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore()}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=abc&rev=revision-1")
		require.Equal(t, http.StatusBadRequest, status)
		require.Contains(t, html, "That page is not available")
		require.Contains(t, html, `Pages are numbered from 1, and &#34;abc&#34; is not a page number. No results were substituted.`)
		require.Contains(t, html, `feedback--error`)
		require.Contains(t, html, `>First page</a>`)
		require.Contains(t, html, `<a class="button" href="/de/corpus/vocabulary">First page</a>`, "first page drops the revision")
		require.NotContains(t, html, `data-vocabulary-filter`, "a malformed-address recovery page has no filter bar")
	})
	t.Run("the last page is in range", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 51, Page: 3, CorpusRevision: "revision-1",
		}}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=3&rev=revision-1")
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, html, "Showing 51 of 51 words · Page 3 of 3")
		require.Contains(t, html, `id="vocabulary-results-heading"`)
	})
}

func TestVocabularySwapAttributesReplaceTheWorkflowAndRecoverOnErrors(t *testing.T) {
	t.Parallel()
	href := "/de/corpus/vocabulary?page=2&rev=rev-1"
	attributes := vocabularySwapAttributes(href)
	for key, want := range map[string]string{
		"hx-get": href, "hx-target": "#vocabulary-workflow", "hx-select": "#vocabulary-workflow",
		"hx-swap": "outerHTML", "hx-push-url": "true", "hx-sync": "#vocabulary-workflow:replace",
		"hx-config": "timeout:9s", "hx-indicator": "#vocabulary-pending",
		"hx-status:409": "target:#vocabulary-recovery select:#vocabulary-recovery swap:outerHTML push:false",
		"hx-status:4xx": "target:#vocabulary-recovery select:#vocabulary-recovery swap:outerHTML push:false",
		"hx-status:5xx": "target:#vocabulary-recovery select:#vocabulary-recovery swap:outerHTML push:false",
	} {
		assert.Equal(t, want, attributes[key], key)
	}
}

func TestVocabularyListPageRendersColumnsPagerAndConcordanceLinks(t *testing.T) {
	t.Parallel()
	page := domain.VocabularyBrowsePage{
		Language: "de", Books: []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true}},
		AnalyzedBooks: 1, Total: 26, Page: 1, CorpusRevision: "rev-1",
		Rows: []domain.VocabularyBrowseRow{
			{CanonicalLemma: "gehen", UPOS: "VERB", OccurrenceCount: 5, BookCount: 2, StudyState: domain.VocabularyStudyNotIntroduced},
			{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, BookCount: 1, StudyState: domain.VocabularyStudyMature},
		},
	}
	view := vocabularyView{Language: "de", Address: vocabularyAddress{Page: 1}, Page: page, Rows: []vocabularyRow{
		{VocabularyBrowseRow: page.Rows[0], State: studyStateNotIntroduced},
		{VocabularyBrowseRow: page.Rows[1], State: studyStateMature},
	}}
	var output bytes.Buffer
	require.NoError(t, VocabularyListPageView(domain.User{Username: "learner"}, "csrf", view).Render(context.Background(), &output))
	html := output.String()

	for _, want := range []string{
		`id="vocabulary-workflow"`, `id="vocabulary-results-heading"`, `tabindex="-1"`,
		`hx-target="#vocabulary-workflow"`, `hx-select="#vocabulary-workflow"`, `hx-swap="outerHTML"`,
		`hx-push-url="true"`, `hx-sync="#vocabulary-workflow:replace"`, `hx-indicator="#vocabulary-pending"`,
		`hx-on:htmx:error="window.showVocabularyNetworkRecovery(ctx)"`,
		`<th scope="col" role="columnheader" aria-label="Lemma"><label class="book-words__select-page book-words__select-page--heading"`,
		`<span class="sr-only">Select all on this page</span></label> Lemma</th>`,
		`<th scope="col" role="columnheader">Part of speech</th>`,
		`<th scope="col" role="columnheader" class="book-words__number">Occurrences</th>`,
		`<th scope="col" role="columnheader" class="book-words__number">Books</th>`,
		`<th scope="col" role="columnheader">Study state</th>`,
		`<th scope="col" role="columnheader" class="sr-only">Action</th>`,
		`Occurrences: </span>5<`, `Books: </span>2<`,
		`>gehen</a>`, `>Haus</a>`,
		`<span class="book-word__pos-chip">Verb</span>`,
		`<span class="book-word__pos-chip">Noun</span>`,
		`Not yet introduced`, `Mature`,
		`href="/de/corpus/concordance?as=lemma&amp;from_rev=rev-1&amp;from_row=VERB%3Agehen&amp;from_vocabulary=1&amp;page=1&amp;term=gehen&amp;upos=VERB"`,
		`href="/de/corpus/concordance?as=lemma&amp;from_rev=rev-1&amp;from_row=NOUN%3Ahaus&amp;from_vocabulary=1&amp;page=1&amp;term=haus&amp;upos=NOUN"`,
		`Showing 1–25 of 26 words · Page 1 of 2`, `href="/de/corpus/vocabulary?page=2&amp;rev=rev-1"`,
		`<script src="/static/book.js" defer></script>`,
		`aria-current="page"`,
	} {
		assert.Contains(t, html, want)
	}
	assert.NotContains(t, html, "from_book", "a Vocabulary origin never carries a Book origin marker")
	assert.NotContains(t, html, `class="book-word__pos-chip" title=`, "the part-of-speech chip repeats no title")
	assert.Contains(t, html, "from_vocabulary=1", "row links carry the Vocabulary origin")
	assert.Contains(t, html, `href="/de/corpus/vocabulary"`, "the current view link")
	assert.NotContains(t, html, `>Previous</a>`)
	assert.Equal(t, "26 words · Page 1 of 2", vocabularyHeadingText(html))
	assert.Contains(t, html, `action="/study/known-marks"`, "each row offers Mark known")
	assert.Contains(t, html, `name="back" value="/de/corpus/vocabulary?rev=rev-1&amp;row=VERB%3Agehen"`)
}

func TestVocabularyPartOfSpeechNames(t *testing.T) {
	t.Parallel()
	rows := []domain.VocabularyBrowseRow{
		{CanonicalLemma: "haus", UPOS: "NOUN", StudyState: domain.VocabularyStudyNotIntroduced},
		{CanonicalLemma: "gehen", UPOS: "VERB", StudyState: domain.VocabularyStudyInStudy},
		{CanonicalLemma: "schnell", UPOS: "ADJ", StudyState: domain.VocabularyStudyMature},
		{CanonicalLemma: "bald", UPOS: "ADV", StudyState: domain.VocabularyStudyMature},
	}
	page := domain.VocabularyBrowsePage{
		Language: "de", Total: int64(len(rows)),
		Books:         []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
		AnalyzedBooks: 1, CorpusRevision: "rev-1", Rows: rows,
	}
	view := vocabularyView{Language: "de", Address: vocabularyAddress{Page: 1}, Page: page}
	for _, row := range rows {
		view.Rows = append(view.Rows, vocabularyRow{VocabularyBrowseRow: row, State: studyStateOf(row)})
	}
	html := renderVocabularyView(t, view)
	for _, tc := range []struct{ lemma, upos, name string }{
		{"haus", "NOUN", "Noun"},
		{"gehen", "VERB", "Verb"},
		{"schnell", "ADJ", "Adjective"},
		{"bald", "ADV", "Adverb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := renderedVocabularyRow(t, html, tc.lemma)
			assert.Contains(t, row, `<span class="book-word__pos-chip">`+tc.name+`</span>`)
			assert.Contains(t, row, `upos=`+tc.upos)
		})
	}
}

func TestVocabularyListPageShowsNoWordsState(t *testing.T) {
	t.Parallel()
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Page: 1},
		Page: domain.VocabularyBrowsePage{
			Language: "de", Books: []domain.VocabularyBrowseBook{{ID: "book-1", HasCurrentAnalysis: true}},
			AnalyzedBooks: 1, Total: 0, CorpusRevision: "rev-1",
		},
	}
	var output bytes.Buffer
	require.NoError(t, VocabularyListPageView(domain.User{Username: "learner"}, "csrf", view).Render(context.Background(), &output))
	html := output.String()
	assert.Contains(t, html, "No words match these filters.")
	assert.Contains(t, html, "Clear filters")
	assert.Contains(t, html, `href="/de/corpus/vocabulary#vocabulary-results-heading"`)
	assert.Contains(t, html, `id="vocabulary-results-heading"`)
	assert.NotContains(t, html, "Page 1 of")
	assert.NotContains(t, html, "Showing ")
	assert.NotContains(t, html, "data-book-word")
	assert.Equal(t, "0 words", vocabularyHeadingText(html))
}

// analyzedVocabularyBook builds a Book option whose evidence classifies as a
// current completed analysis.
func analyzedVocabularyBook(id, title string) domain.MyBook {
	return domain.MyBook{
		Book: domain.Book{ID: id, Title: title, LanguageTag: "de", OwnerID: "owner-1"},
		Acquired: &domain.SourceMaterialSummary{Signals: domain.AnalysisSignals{
			Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunCompleted,
		}},
	}
}

func TestVocabularyBookSelectorRendersOptionsSummaryAndHiddenInputs(t *testing.T) {
	t.Parallel()
	analyzed := analyzedVocabularyBook("book-1", "Alpha Book")
	unanalyzed := domain.MyBook{Book: domain.Book{ID: "book-2", Title: "Beta Book", LanguageTag: "de", OwnerID: "owner-1"}}
	page := domain.VocabularyBrowsePage{
		Language: "de", AnalyzedBooks: 1, Total: 1, CorpusRevision: "rev-1",
		Books: []domain.VocabularyBrowseBook{
			{ID: "book-1", Title: "Alpha Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true},
		},
		Rows: []domain.VocabularyBrowseRow{{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, AcrossBooksOccurrenceCount: 3, BookCount: 1}},
	}
	view := vocabularyView{
		Language:    "de",
		Address:     vocabularyAddress{Books: []string{"book-1"}, Page: 2, Revision: "rev-1"},
		BookOptions: []domain.MyBook{analyzed, unanalyzed},
		Page:        page,
		Rows:        []vocabularyRow{{VocabularyBrowseRow: page.Rows[0], State: studyStateNotIntroduced}},
	}
	html := renderVocabularyView(t, view)
	for _, want := range []string{
		`aria-label="Books: Alpha Book"`,
		`<span class="vocabulary-books__summary-text">Alpha Book</span>`,
		`name="book" value="book-1" checked`,
		`name="book" value="book-2"`,
		`<span class="vocabulary-books__title">Beta Book</span>`,
		`Not analyzed yet`,
		`Not analyzed yet (1)`,
		`>Apply books</button>`,
		`>All Books</a>`,
		`href="/de/corpus/vocabulary#vocabulary-results-heading"`,
		`<legend>Books</legend>`,
	} {
		assert.Contains(t, html, want)
	}
	assert.Contains(t, html, `<details class="vocabulary-books__unanalyzed">`, "the unanalyzed disclosure is closed without a selected unanalyzed Book")
	assert.Less(t, strings.Index(html, `<span class="vocabulary-books__title">Alpha Book</span>`), strings.Index(html, `<span class="vocabulary-books__title">Beta Book</span>`), "options stay in title order")
	assert.NotContains(t, html, `name="page"`, "the filter form starts a changed selection at page 1")
	assert.NotContains(t, html, `name="rev"`, "the filter form drops the stale revision")
	assert.NotContains(t, html, `name="row"`, "the filter form drops any row focus")
	assert.NotContains(t, html, `name="upcoming"`, "the filter form omits Coming up unless it is on")

	t.Run("two selected Books summarise by count", func(t *testing.T) {
		selected := view
		selected.Address.Books = []string{"book-1", "book-2"}
		html := renderVocabularyView(t, selected)
		assert.Contains(t, html, `aria-label="Books: 2 Books"`)
		assert.Contains(t, html, `<span class="vocabulary-books__summary-text">2 Books</span>`)
		assert.Contains(t, html, `aria-label="Vocabulary"`)
	})
	t.Run("no selected Books summarise the analyzed Books", func(t *testing.T) {
		all := view
		all.Address.Books = nil
		all.Address.Page = 1
		all.Address.Revision = ""
		html := renderVocabularyView(t, all)
		assert.Contains(t, html, `aria-label="Books: All analyzed Books (1)"`)
		assert.Contains(t, html, `<span class="vocabulary-books__summary-text">All analyzed Books (1)</span>`)
		assert.NotContains(t, html, `name="book" value="book-1" checked`)
	})
	t.Run("no analyzed Books reads so and keeps the unanalyzed disclosure", func(t *testing.T) {
		none := view
		none.Address = vocabularyAddress{Page: 1}
		none.BookOptions = []domain.MyBook{unanalyzed}
		html := renderVocabularyView(t, none)
		assert.Contains(t, html, `aria-label="Books: No analyzed Books"`)
		assert.Contains(t, html, `<span class="vocabulary-books__summary-text">No analyzed Books</span>`)
		assert.Contains(t, html, `Not analyzed yet (1)`)
	})
	t.Run("the unanalyzed disclosure is absent when every Book is analyzed", func(t *testing.T) {
		onlyAnalyzed := view
		onlyAnalyzed.Address = vocabularyAddress{Page: 1}
		onlyAnalyzed.BookOptions = []domain.MyBook{analyzed}
		html := renderVocabularyView(t, onlyAnalyzed)
		assert.NotContains(t, html, `vocabulary-books__unanalyzed`)
		assert.NotContains(t, html, `Not analyzed yet`)
	})
	t.Run("a selected unanalyzed Book stays selected and opens its disclosure", func(t *testing.T) {
		selected := view
		selected.Address = vocabularyAddress{Books: []string{"book-2"}, Page: 2, Revision: "rev-1"}
		html := renderVocabularyView(t, selected)
		assert.Contains(t, html, `aria-label="Books: Beta Book"`)
		assert.Regexp(t, `details class="vocabulary-books__unanalyzed"[^>]*open`, html,
			"the unanalyzed disclosure opens when it holds a selected Book")
		assert.Contains(t, html, `name="book" value="book-2" checked disabled`)
		assert.Contains(t, html, `<input type="hidden" name="book" value="book-2">`, "a disabled selected Book is still submitted")
	})
	t.Run("a non-default sort and Coming up are carried as hidden inputs", func(t *testing.T) {
		sorted := view
		sorted.Address.Sort = "lemma"
		sorted.Address.Upcoming = true
		html := renderVocabularyView(t, sorted)
		assert.Contains(t, html, `<input type="hidden" name="sort" value="lemma">`)
		assert.Contains(t, html, `<input type="hidden" name="upcoming" value="1">`)
		assert.Less(t, strings.Index(html, `name="sort"`), strings.Index(html, `name="upcoming"`), "carried inputs stay in canonical key order")
		assert.NotContains(t, html, `name="page"`)
		assert.NotContains(t, html, `name="rev"`)
		assert.NotContains(t, html, `name="row"`)
	})
}

func TestVocabularySelectedBooksUnanalyzedYieldsToCountsStates(t *testing.T) {
	t.Parallel()
	base := vocabularyView{
		Language:    "de",
		Address:     vocabularyAddress{Books: []string{"book-2"}},
		BookOptions: []domain.MyBook{{Book: domain.Book{ID: "book-2", Title: "Beta Book", LanguageTag: "de"}}},
		Page: domain.VocabularyBrowsePage{
			Language: "de", CorpusRevision: "rev-1",
			Books: []domain.VocabularyBrowseBook{{ID: "book-2", Title: "Beta Book"}},
		},
	}
	for _, tc := range []struct {
		name     string
		updating bool
		unavail  bool
		want     string
	}{
		{name: "counts unavailable", unavail: true, want: "Vocabulary counts unavailable."},
		{name: "counts updating", updating: true, want: "Updating vocabulary counts."},
		{name: "ready counts", want: "The selected Books are not analyzed yet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := base
			view.Page.BrowseCountsUpdating = tc.updating
			view.Page.BrowseCountsUnavailable = tc.unavail
			html := renderVocabularyView(t, view)
			assert.Contains(t, html, tc.want)
			if tc.updating || tc.unavail {
				assert.NotContains(t, html, "The selected Books are not analyzed yet")
				assert.Contains(t, html, `id="vocabulary-counts-status"`)
			}
		})
	}
}

func TestVocabularyBookOptionAnalysisRequiresCurrentCompletedAnalysis(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		option domain.MyBook
	}{
		{
			name:   "a current completed analysis is enabled",
			option: analyzedVocabularyBook("book-1", "Alpha Book"),
		},
		{
			name: "a published analysis with no completed run is not a current completed analysis",
			option: domain.MyBook{
				Book: domain.Book{ID: "book-2", Title: "Beta Book", LanguageTag: "de", OwnerID: "owner-1"},
				Acquired: &domain.SourceMaterialSummary{Signals: domain.AnalysisSignals{
					Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunNone,
				}},
			},
		},
		{
			name: "an analysis in effect without acquired content is not a vocabulary analysis",
			option: domain.MyBook{
				Book: domain.Book{ID: "book-3", Title: "Gamma Book", LanguageTag: "de", OwnerID: "owner-1"},
				Acquired: &domain.SourceMaterialSummary{Signals: domain.AnalysisSignals{
					Content: domain.ContentNotAcquired, Published: domain.PublishedCurrent, LatestRun: domain.RunCompleted,
				}},
			},
		},
		{
			name:   "a Book without an analysis is not analyzed",
			option: domain.MyBook{Book: domain.Book{ID: "book-4", Title: "Delta Book", LanguageTag: "de", OwnerID: "owner-1"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.name == "a current completed analysis is enabled", vocabularyBookHasCurrentAnalysis(tc.option))
		})
	}
}

func TestVocabularySelectedBooksColumnsAndCounts(t *testing.T) {
	t.Parallel()
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Books: []string{"book-1", "book-2"}},
		BookOptions: []domain.MyBook{
			analyzedVocabularyBook("book-1", "Alpha Book"),
			analyzedVocabularyBook("book-2", "Beta Book"),
		},
		Page: domain.VocabularyBrowsePage{
			Language: "de", AnalyzedBooks: 2, Total: 1, CorpusRevision: "rev-1",
			Books: []domain.VocabularyBrowseBook{
				{ID: "book-1", Title: "Alpha Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true},
				{ID: "book-2", Title: "Beta Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true},
			},
			Rows: []domain.VocabularyBrowseRow{{
				CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 4, AcrossBooksOccurrenceCount: 9, BookCount: 2,
			}},
		},
		Rows: []vocabularyRow{{
			domain.VocabularyBrowseRow{
				CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 4, AcrossBooksOccurrenceCount: 9, BookCount: 2,
			}, studyStateNotIntroduced,
		}},
	}
	html := renderVocabularyView(t, view)
	for _, want := range []string{
		`<th scope="col" role="columnheader" aria-label="Lemma"><label class="book-words__select-page book-words__select-page--heading"`,
		`<span class="sr-only">Select all on this page</span></label> Lemma</th>`,
		`<th scope="col" role="columnheader">Part of speech</th>`,
		`<th scope="col" role="columnheader" class="book-words__number">In selected Books</th>`,
		`<th scope="col" role="columnheader" class="book-words__number">All Books</th>`,
		`<th scope="col" role="columnheader" class="book-words__number">Books</th>`,
		`<th scope="col" role="columnheader">Study state</th>`,
		`<th scope="col" role="columnheader" class="sr-only">Action</th>`,
		`In selected Books: </span>4<`,
		`All Books: </span>9<`,
		`Books: </span>2<`,
	} {
		assert.Contains(t, html, want)
	}
	assert.NotContains(t, html, `<th scope="col" role="columnheader" class="book-words__number">Occurrences</th>`)
}

func TestVocabularySelectedBooksUnanalyzedShowsMessageAndShowAllBooks(t *testing.T) {
	t.Parallel()
	view := vocabularyView{
		Language:    "de",
		Address:     vocabularyAddress{Books: []string{"book-2"}, Page: 2, Revision: "rev-1"},
		BookOptions: []domain.MyBook{{Book: domain.Book{ID: "book-2", Title: "Beta Book", LanguageTag: "de"}}},
		Page: domain.VocabularyBrowsePage{
			Language: "de", CorpusRevision: "rev-1",
			Books: []domain.VocabularyBrowseBook{{ID: "book-2", Title: "Beta Book"}},
			Rows:  []domain.VocabularyBrowseRow{{CanonicalLemma: "haus", UPOS: "NOUN"}},
		},
	}
	html := renderVocabularyView(t, view)
	assert.Contains(t, html, "The selected Books are not analyzed yet")
	assert.Contains(t, html, `>Show all Books</a>`)
	assert.Contains(t, html, `href="/de/corpus/vocabulary"`)
	assert.NotContains(t, html, "data-book-word")
	assert.NotContains(t, html, `id="vocabulary-results-heading"`)
	assert.Contains(t, html, "Beta Book")
	assert.Contains(t, html, "Not analyzed yet")
}

type vocabularyBooksFailStore struct {
	*fixtures.Store
	err  error
	wait bool
}

func (s vocabularyBooksFailStore) ListVocabularyBrowseBooks(ctx context.Context, _, _ string) ([]domain.MyBook, error) {
	if s.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, s.err
}

func TestVocabularyOptionsReadFailureAndTimeoutOfferRetry(t *testing.T) {
	t.Parallel()
	t.Run("failed Book options read", func(t *testing.T) {
		store := vocabularyBooksFailStore{Store: fixtures.NewStore(), err: errors.New("database unavailable")}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?book=book-1&page=2&rev=rev-1")
		require.Equal(t, http.StatusInternalServerError, status)
		require.Contains(t, html, "Words could not be loaded")
		require.Contains(t, html, `name="book" value="book-1"`)
		require.Contains(t, html, `name="page" value="2"`)
		require.Contains(t, html, `name="rev" value="rev-1"`)
	})
	t.Run("timed out Book options read", func(t *testing.T) {
		store := vocabularyBooksFailStore{Store: fixtures.NewStore(), wait: true}
		services := browseTestServices(store)
		services.InteractiveReadTimeout = 20 * time.Millisecond
		status, html := renderVocabularyState(t, services, "/de/corpus/vocabulary?book=book-1")
		require.Equal(t, http.StatusGatewayTimeout, status)
		require.Contains(t, html, "Words could not be loaded")
		require.Contains(t, html, `name="book" value="book-1"`)
	})
}

func TestVocabularyUnknownSelectedBookReturns404WithShowAllBooks(t *testing.T) {
	t.Parallel()
	store := vocabularyStateStore{Store: fixtures.NewStore()}
	status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?book=foreign-book&page=2&rev=rev-1")
	require.Equal(t, http.StatusNotFound, status)
	assert.Contains(t, html, "Show all Books")
	assert.Contains(t, html, `href="/de/corpus/vocabulary"`)
	assert.NotContains(t, html, "data-book-word")
	assert.NotContains(t, html, `id="vocabulary-results-heading"`)
}
