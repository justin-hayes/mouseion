package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

func TestVocabularyViewURLs(t *testing.T) {
	t.Parallel()
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Page: 2, Revision: "old"},
		Page:     domain.VocabularyBrowsePage{Page: 2, Total: 51, CorpusRevision: "loaded"},
	}
	require.Equal(t, "/de/corpus/vocabulary?page=3&rev=loaded", vocabularyPageURL(3, view), "paging carries the loaded revision")
	require.Equal(t, "/de/corpus/vocabulary?rev=loaded", vocabularyPageURL(1, view), "page 1 is omitted from built links")
	require.Equal(t, "/de/corpus/vocabulary?page=2", vocabularyRefreshURL(view), "refresh keeps the page and drops the revision")
	require.Equal(t, "/de/corpus/vocabulary", vocabularyFirstPageURL(view), "first page drops page and revision")
	require.Equal(t, "/de/corpus/vocabulary", vocabularyClearFiltersURL(view), "clear filters resets to the first unfiltered page")
}

func TestVocabularySummaryAndSubtitle(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "1 word in your German books", vocabularySummary(vocabularyView{Language: "de", Page: domain.VocabularyBrowsePage{Total: 1}}))
	assert.Equal(t, "1,204 words in your German books", vocabularySummary(vocabularyView{Language: "de", Page: domain.VocabularyBrowsePage{Total: 1204}}))
	assert.Equal(t, "3 words", vocabularySummary(vocabularyView{Page: domain.VocabularyBrowsePage{Total: 3}}))
	assert.Equal(t, "Every word in your German books, most frequent first.", vocabularySubtitle("de"))
	assert.Empty(t, vocabularySubtitle(""))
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
		require.Contains(t, html, `href="/de/corpus/vocabulary"`)
		require.NotContains(t, html, "revision-new")
		require.NotContains(t, html, "rev=")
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
		require.Contains(t, html, `>First page</a>`)
		require.Contains(t, html, `href="/de/corpus/vocabulary"`, "first page drops the revision")
		require.NotContains(t, html, "data-book-word")
	})
	t.Run("malformed page", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore()}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=abc&rev=revision-1")
		require.Equal(t, http.StatusBadRequest, status)
		require.Contains(t, html, "That page is not available")
		require.Contains(t, html, `Pages are numbered from 1, and &#34;abc&#34; is not a page number. No results were substituted.`)
		require.Contains(t, html, `>First page</a>`)
		require.Contains(t, html, `href="/de/corpus/vocabulary"`, "first page drops the revision")
	})
	t.Run("the last page is in range", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 51, Page: 3, CorpusRevision: "revision-1",
		}}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=3&rev=revision-1")
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, html, "Page 3 of 3")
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
		{VocabularyBrowseRow: page.Rows[0], State: bookWordNotIntroduced},
		{VocabularyBrowseRow: page.Rows[1], State: bookWordMature},
	}}
	var output bytes.Buffer
	require.NoError(t, VocabularyListPageView(domain.User{Username: "learner"}, "csrf", view).Render(context.Background(), &output))
	html := output.String()

	for _, want := range []string{
		`id="vocabulary-workflow"`, `id="vocabulary-results-heading"`, `tabindex="-1"`,
		`hx-target="#vocabulary-workflow"`, `hx-select="#vocabulary-workflow"`, `hx-swap="outerHTML"`,
		`hx-push-url="true"`, `hx-sync="#vocabulary-workflow:replace"`, `hx-indicator="#vocabulary-pending"`,
		`hx-on:htmx:error="window.showVocabularyNetworkRecovery(ctx)"`,
		`<th scope="col" role="columnheader">Lemma</th>`,
		`<th scope="col" role="columnheader">Part of speech</th>`,
		`<th scope="col" role="columnheader" class="book-words__number">Occurrences</th>`,
		`<th scope="col" role="columnheader" class="book-words__number">Books</th>`,
		`<th scope="col" role="columnheader">Study state</th>`,
		`Occurrences: </span>5<`, `Books: </span>2<`,
		`>gehen</a>`, `>Haus</a>`,
		`Not yet introduced`, `Mature`,
		`href="/de/corpus/concordance?as=lemma&amp;page=1&amp;term=gehen&amp;upos=VERB"`,
		`href="/de/corpus/concordance?as=lemma&amp;page=1&amp;term=haus&amp;upos=NOUN"`,
		`Page 1 of 2`, `href="/de/corpus/vocabulary?page=2&amp;rev=rev-1"`,
		`<script src="/static/book.js" defer></script>`,
		`aria-current="page"`,
	} {
		assert.Contains(t, html, want)
	}
	assert.NotContains(t, html, "from_book", "row links carry no origin yet")
	assert.NotContains(t, html, "from_vocabulary", "row links carry no origin yet")
	assert.Contains(t, html, `href="/de/corpus/vocabulary"`, "the current view link")
	assert.NotContains(t, html, `>Previous</a>`)
	assert.Contains(t, html, `action="/study/known-marks"`, "each row offers Mark as known for recognition")
	assert.Contains(t, html, `name="back" value="/de/corpus/vocabulary?rev=rev-1&amp;row=VERB%3Agehen"`)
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
	assert.Contains(t, html, `href="/de/corpus/vocabulary"`)
	assert.Contains(t, html, `id="vocabulary-results-heading"`)
	assert.NotContains(t, html, "Page 1 of")
	assert.NotContains(t, html, "data-book-word")
	assert.Contains(t, html, "0 words in your German books")
}
