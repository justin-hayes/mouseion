package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/require"
)

func TestVocabularySortAddresses(t *testing.T) {
	t.Parallel()

	t.Run("an absent sort is the default occurrences order omitted from links", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, vocabularyAddress{Page: 1}, address)
		require.Equal(t, "/de/corpus/vocabulary", vocabularyURL("de", address))
	})

	t.Run("an explicit occurrences sort is the default omitted from links", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(url.Values{"sort": {"occurrences"}})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, vocabularyAddress{Page: 1}, address)
		require.Equal(t, "/de/corpus/vocabulary", vocabularyURL("de", address))
	})

	for _, sort := range []string{"books", "lemma"} {
		t.Run("sort "+sort+" round trips", func(t *testing.T) {
			address, problem, status := parseVocabularyAddress(url.Values{"page": {"2"}, "rev": {"r"}, "sort": {sort}})
			require.Equal(t, vocabularyReady, problem)
			require.Equal(t, http.StatusOK, status)
			require.Equal(t, vocabularyAddress{Page: 2, Revision: "r", Sort: sort}, address)
			require.Equal(t, "/de/corpus/vocabulary?page=2&rev=r&sort="+sort, vocabularyURL("de", address))
		})
	}

	for _, tc := range []struct {
		name   string
		values url.Values
	}{
		{name: "another value", values: url.Values{"sort": {"bogus"}}},
		{name: "empty value", values: url.Values{"sort": {""}}},
		{name: "wrong case", values: url.Values{"sort": {"Books"}}},
		{name: "padded value", values: url.Values{"sort": {" books"}}},
		{name: "repeated values", values: url.Values{"sort": {"books", "lemma"}}},
	} {
		t.Run("malformed sort: "+tc.name, func(t *testing.T) {
			_, problem, status := parseVocabularyAddress(tc.values)
			require.Equal(t, vocabularySortMalformed, problem)
			require.Equal(t, http.StatusBadRequest, status)
		})
	}

	t.Run("sort links keep the other parameters and drop page and revision", func(t *testing.T) {
		view := vocabularyView{Language: "de", Address: vocabularyAddress{Page: 2, Revision: "old", Sort: "books"}}
		require.Equal(t, "/de/corpus/vocabulary", vocabularySortURL("occurrences", view))
		require.Equal(t, "/de/corpus/vocabulary?sort=books", vocabularySortURL("books", view))
		require.Equal(t, "/de/corpus/vocabulary?sort=lemma", vocabularySortURL("lemma", view))
		require.Equal(t, "/de/corpus/vocabulary", vocabularyURL("de", vocabularyAddress{Page: 1, Sort: vocabularySortOccurrences}),
			"an address naming the default occurrences order still omits it")
	})

	t.Run("sort link attributes swap the workflow and mark only the active order", func(t *testing.T) {
		href := "/de/corpus/vocabulary?sort=lemma"
		active := vocabularySortChipAttributes(href, true)
		require.Equal(t, "true", active["aria-current"])
		require.Equal(t, href, active["hx-get"])
		require.Equal(t, "#vocabulary-workflow", active["hx-target"])
		require.Equal(t, "#vocabulary-workflow", active["hx-select"])
		require.NotContains(t, vocabularySortChipAttributes(href, false), "aria-current")
	})

	t.Run("malformed sort renders 400 with the default-order recovery link", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore()}
		status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?page=2&rev=stale&sort=bogus")
		require.Equal(t, http.StatusBadRequest, status)
		require.Contains(t, html, "That order is not available")
		require.Contains(t, html, `&#34;bogus&#34;`)
		require.Contains(t, html, `href="/de/corpus/vocabulary"`, "the recovery link drops sort, page and revision")
		require.Contains(t, html, `>Show most frequent</a>`)
		require.NotContains(t, html, "data-book-word")

		repeatedStatus, repeated := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?sort=books&sort=lemma")
		require.Equal(t, http.StatusBadRequest, repeatedStatus)
		require.Contains(t, repeated, "books, lemma")
	})

	t.Run("load passes the chosen sort to the read", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore()}
		h := &Handler{services: browseTestServices(store)}
		request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/de/corpus/vocabulary?sort=lemma", nil)
		view, status := h.loadVocabularyView(request.Context(), request, "owner-1", "de")
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, vocabularySortLemma, view.Query.Sort)
		require.Equal(t, vocabularySortLemma, view.Address.Sort)
	})
}

func renderVocabularySortView(t *testing.T, view vocabularyView) string {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, VocabularyListPageView(domain.User{Username: "learner"}, "csrf", view).Render(context.Background(), &output))
	return output.String()
}

func vocabularyAnchorForLabel(t *testing.T, html, label string) string {
	t.Helper()
	pattern := regexp.MustCompile(`(?s)<a\b[^>]*>` + regexp.QuoteMeta(label) + `</a>`)
	matches := pattern.FindAllString(html, -1)
	require.Len(t, matches, 1, "one link labelled %q", label)
	return matches[0]
}

func TestVocabularySortLinksMarkTheActiveOrder(t *testing.T) {
	t.Parallel()
	readyPage := domain.VocabularyBrowsePage{
		Language: "de", Books: []domain.VocabularyBrowseBook{{ID: "book-1", HasCurrentAnalysis: true}},
		AnalyzedBooks: 1, Total: 1, Page: 1, CorpusRevision: "rev-1",
		Rows: []domain.VocabularyBrowseRow{{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1, BookCount: 1}},
	}

	t.Run("default order omits sort from every link and marks Most frequent current", func(t *testing.T) {
		view := vocabularyView{Language: "de", Address: vocabularyAddress{Page: 1}, Page: readyPage}
		html := renderVocabularySortView(t, view)
		require.Contains(t, html, `role="group" aria-label="Sort words"`)
		mostFrequent := vocabularyAnchorForLabel(t, html, "Most frequent")
		require.Contains(t, mostFrequent, `href="/de/corpus/vocabulary#vocabulary-results-heading"`)
		require.Contains(t, mostFrequent, `hx-get="/de/corpus/vocabulary"`)
		require.Contains(t, mostFrequent, `aria-current="true"`)
		inMostBooks := vocabularyAnchorForLabel(t, html, "In most Books")
		require.Contains(t, inMostBooks, `href="/de/corpus/vocabulary?sort=books"`)
		require.NotContains(t, inMostBooks, `aria-current`)
		az := vocabularyAnchorForLabel(t, html, "A–Z")
		require.Contains(t, az, `href="/de/corpus/vocabulary?sort=lemma"`)
		require.NotContains(t, az, `aria-current`)
	})

	t.Run("an alternate order marks its own link current and resets the page", func(t *testing.T) {
		view := vocabularyView{Language: "de", Address: vocabularyAddress{Page: 2, Revision: "old", Sort: "lemma"}, Page: readyPage}
		html := renderVocabularySortView(t, view)
		mostFrequent := vocabularyAnchorForLabel(t, html, "Most frequent")
		require.Contains(t, mostFrequent, `href="/de/corpus/vocabulary#vocabulary-results-heading"`)
		require.NotContains(t, mostFrequent, `aria-current="true"`)
		inMostBooks := vocabularyAnchorForLabel(t, html, "In most Books")
		require.Contains(t, inMostBooks, `href="/de/corpus/vocabulary?sort=books"`)
		require.NotContains(t, inMostBooks, `aria-current="true"`)
		az := vocabularyAnchorForLabel(t, html, "A–Z")
		require.Contains(t, az, `href="/de/corpus/vocabulary?sort=lemma"`)
		require.Contains(t, az, `aria-current="true"`)
	})

	t.Run("a hidden sort input carries a non-default order in retry forms", func(t *testing.T) {
		view := vocabularyView{Language: "de", Address: vocabularyAddress{Page: 2, Revision: "old", Sort: "books"}, Problem: vocabularyFailed}
		html := renderVocabularySortView(t, view)
		require.Contains(t, html, `name="sort" value="books"`)
		require.Contains(t, html, `name="page" value="2"`)
		require.Contains(t, html, `name="rev" value="old"`)

		defaultSort := vocabularyView{Language: "de", Address: vocabularyAddress{Page: 1}, Problem: vocabularyFailed}
		html = renderVocabularySortView(t, defaultSort)
		require.NotContains(t, html, `name="sort"`, "the default sort stays out of forms")

		explicitDefault := vocabularyView{Language: "de", Address: vocabularyAddress{Page: 1, Sort: vocabularySortOccurrences}, Problem: vocabularyFailed}
		html = renderVocabularySortView(t, explicitDefault)
		require.NotContains(t, html, `name="sort"`, "an address naming occurrences stays out of forms")
	})
}
