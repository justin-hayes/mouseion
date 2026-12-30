package webapp

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/require"
)

func TestVocabularyFilterAddresses(t *testing.T) {
	t.Parallel()

	t.Run("each filter canonicalizes into the shared address and URL", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			values  url.Values
			want    vocabularyAddress
			wantURL string
		}{
			{
				name:    "lemma prefix is trimmed",
				values:  url.Values{"q": {"  ha  "}},
				want:    vocabularyAddress{Page: 1, Prefix: "ha"},
				wantURL: "/de/corpus/vocabulary?q=ha",
			},
			{
				name:    "blank lemma prefix is the default",
				values:  url.Values{"q": {"   "}},
				want:    vocabularyAddress{Page: 1},
				wantURL: "/de/corpus/vocabulary",
			},
			{
				name:    "an exact state is kept",
				values:  url.Values{"state": {"in-study"}},
				want:    vocabularyAddress{Page: 1, State: "in-study"},
				wantURL: "/de/corpus/vocabulary?state=in-study",
			},
			{
				name:    "an empty state is the default",
				values:  url.Values{"state": {""}},
				want:    vocabularyAddress{Page: 1},
				wantURL: "/de/corpus/vocabulary",
			},
			{
				name:    "parts of speech are deduped and ordered canonically",
				values:  url.Values{"pos": {"VERB", "NOUN", "VERB"}},
				want:    vocabularyAddress{Page: 1, POS: []string{"NOUN", "VERB"}},
				wantURL: "/de/corpus/vocabulary?pos=NOUN&pos=VERB",
			},
			{
				name:    "all four parts of speech are none",
				values:  url.Values{"pos": {"ADV", "VERB", "NOUN", "ADJ"}},
				want:    vocabularyAddress{Page: 1},
				wantURL: "/de/corpus/vocabulary",
			},
			{
				name:    "combined filters keep alphabetical keys and canonical values",
				values:  url.Values{"page": {"2"}, "q": {"  ha  "}, "state": {"mature"}, "pos": {"ADV", "NOUN"}, "rev": {"old"}},
				want:    vocabularyAddress{Page: 2, Revision: "old", Prefix: "ha", State: "mature", POS: []string{"NOUN", "ADV"}},
				wantURL: "/de/corpus/vocabulary?page=2&pos=NOUN&pos=ADV&q=ha&rev=old&state=mature",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				address, problem, status := parseVocabularyAddress(tc.values)
				require.Equal(t, vocabularyReady, problem)
				require.Equal(t, http.StatusOK, status)
				require.Equal(t, tc.want, address)
				require.Equal(t, tc.wantURL, vocabularyURL("de", address))
			})
		}
	})

	t.Run("malformed filters are refused in page, state and pos order", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			values url.Values
			want   vocabularyProblem
		}{
			{name: "malformed page wins over malformed state and pos", values: url.Values{"page": {"abc"}, "state": {"known"}, "pos": {"bad"}}, want: vocabularyPageMalformed},
			{name: "repeated page is malformed", values: url.Values{"page": {"2", "3"}}, want: vocabularyPageMalformed},
			{name: "malformed state wins over malformed pos", values: url.Values{"page": {"2"}, "state": {"known"}, "pos": {"bad"}}, want: vocabularyStateMalformed},
			{name: "uppercase state is not exact", values: url.Values{"state": {"Mature"}}, want: vocabularyStateMalformed},
			{name: "padded state is not exact", values: url.Values{"state": {" mature"}}, want: vocabularyStateMalformed},
			{name: "repeated state is malformed", values: url.Values{"state": {"mature", "in-study"}}, want: vocabularyStateMalformed},
			{name: "lowercase pos is not exact", values: url.Values{"pos": {"noun"}}, want: vocabularyPOSMalformed},
			{name: "empty pos is malformed", values: url.Values{"pos": {""}}, want: vocabularyPOSMalformed},
			{name: "empty repeated pos is malformed", values: url.Values{"pos": {"NOUN", ""}}, want: vocabularyPOSMalformed},
			{name: "pos without a value is malformed", values: url.Values{"pos": {}}, want: vocabularyPOSMalformed},
			{name: "unknown pos beside a valid one is malformed", values: url.Values{"pos": {"NOUN", "BOGUS"}}, want: vocabularyPOSMalformed},
			{name: "malformed pos wins after a valid state", values: url.Values{"state": {"mature"}, "pos": {"NOUN", "BOGUS"}}, want: vocabularyPOSMalformed},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, problem, status := parseVocabularyAddress(tc.values)
				require.Equal(t, tc.want, problem)
				require.Equal(t, http.StatusBadRequest, status)
			})
		}
	})

	t.Run("recovery links keep other valid filters and reset page and revision", func(t *testing.T) {
		stateAddress, problem, status := parseVocabularyAddress(url.Values{
			"page": {"2"}, "rev": {"old"}, "q": {" ha "}, "state": {"known"}, "pos": {"VERB", "NOUN"},
		})
		require.Equal(t, vocabularyStateMalformed, problem)
		require.Equal(t, http.StatusBadRequest, status)
		require.Equal(t, "/de/corpus/vocabulary?pos=NOUN&pos=VERB&q=ha",
			vocabularyAllStatesURL(vocabularyView{Language: "de", Address: stateAddress}))

		posAddress, problem, status := parseVocabularyAddress(url.Values{
			"page": {"2"}, "rev": {"old"}, "q": {"ha"}, "state": {"mature"}, "pos": {"NOUN", "BOGUS"},
		})
		require.Equal(t, vocabularyPOSMalformed, problem)
		require.Equal(t, http.StatusBadRequest, status)
		require.Equal(t, "/de/corpus/vocabulary?q=ha&state=mature",
			vocabularyAllPOSURL(vocabularyView{Language: "de", Address: posAddress}))

		pageAddress, problem, status := parseVocabularyAddress(url.Values{
			"page": {"abc"}, "rev": {"old"}, "q": {"ha"}, "state": {"mature"}, "pos": {"VERB"},
		})
		require.Equal(t, vocabularyPageMalformed, problem)
		require.Equal(t, http.StatusBadRequest, status)
		require.Equal(t, "/de/corpus/vocabulary?pos=VERB&q=ha&state=mature",
			vocabularyFirstPageURL(vocabularyView{Language: "de", Address: pageAddress}))
	})

	t.Run("built links keep filters, canonicalize direct addresses and drop defaults", func(t *testing.T) {
		require.Equal(t, "/de/corpus/vocabulary?pos=NOUN&pos=VERB&q=ha&state=in-study",
			vocabularyURL("de", vocabularyAddress{Page: 1, Prefix: "  ha  ", State: "in-study", POS: []string{"VERB", "NOUN", "NOUN"}}))
		require.Equal(t, "/de/corpus/vocabulary", vocabularyURL("de", vocabularyAddress{Page: 1, POS: []string{"NOUN", "VERB", "ADJ", "ADV"}}))
		require.Equal(t, "/de/corpus/vocabulary", vocabularyURL("de", vocabularyAddress{Page: 1, Prefix: "   "}))
	})

	t.Run("paging, refresh, first page, clear filters and recovery links keep the right fields", func(t *testing.T) {
		view := vocabularyView{
			Language: "de",
			Address: vocabularyAddress{
				Page: 2, Revision: "old", Prefix: "ha", State: "mature", POS: []string{"NOUN", "VERB"},
			},
			Page: domain.VocabularyBrowsePage{Page: 2, Total: 51, CorpusRevision: "loaded"},
		}
		require.Equal(t, "/de/corpus/vocabulary?page=3&pos=NOUN&pos=VERB&q=ha&rev=loaded&state=mature", vocabularyPageURL(3, view))
		require.Equal(t, "/de/corpus/vocabulary?pos=NOUN&pos=VERB&q=ha&rev=loaded&state=mature", vocabularyPageURL(1, view))
		require.Equal(t, "/de/corpus/vocabulary?page=2&pos=NOUN&pos=VERB&q=ha&state=mature", vocabularyRefreshURL(view))
		require.Equal(t, "/de/corpus/vocabulary?pos=NOUN&pos=VERB&q=ha&state=mature", vocabularyFirstPageURL(view))
		require.Equal(t, "/de/corpus/vocabulary", vocabularyClearFiltersURL(view))
		require.Equal(t, "/de/corpus/vocabulary?pos=NOUN&pos=VERB&q=ha", vocabularyAllStatesURL(view))
		require.Equal(t, "/de/corpus/vocabulary?q=ha&state=mature", vocabularyAllPOSURL(view))
	})

	t.Run("the results heading names each applied filter in order", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			address  vocabularyAddress
			page     domain.VocabularyBrowsePage
			wantText string
			wantUsed string
		}{
			{
				name:     "prefix, state and parts of speech",
				address:  vocabularyAddress{Prefix: "ha", State: "mature", POS: []string{"VERB", "NOUN"}},
				page:     domain.VocabularyBrowsePage{Page: 1, Total: 26},
				wantText: "26 words · Page 1 of 2",
				wantUsed: " · noun, verb · Mature · starting with “ha”",
			},
			{
				name:     "one part of speech",
				address:  vocabularyAddress{POS: []string{"ADV"}},
				page:     domain.VocabularyBrowsePage{Page: 1, Total: 1},
				wantText: "1 word · Page 1 of 1",
				wantUsed: " · adverb",
			},
			{
				name:     "all four parts of speech mean no filter",
				address:  vocabularyAddress{POS: []string{"NOUN", "VERB", "ADJ", "ADV"}},
				page:     domain.VocabularyBrowsePage{Page: 1, Total: 3},
				wantText: "3 words · Page 1 of 1",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				view := vocabularyView{Language: "de", Address: tc.address, Page: tc.page}
				require.Equal(t, tc.wantText, vocabularySummary(view))
				require.Equal(t, tc.wantUsed, vocabularyAppliedFilters(view))
			})
		}
	})
}

func TestVocabularyResultsHeadingFocus(t *testing.T) {
	t.Parallel()
	base := vocabularyView{Language: "de", Address: vocabularyAddress{Page: 1}}
	require.False(t, vocabularyHeadingFocused(base), "the unfiltered first page does not steal focus")
	for _, address := range []vocabularyAddress{
		{Page: 1, Prefix: "ha"},
		{Page: 1, State: "mature"},
		{Page: 1, POS: []string{"NOUN"}},
		{Page: 1, Books: []string{"book-1"}},
		{Page: 1, Sort: "lemma"},
		{Page: 1, Books: []string{"book-1"}, Upcoming: true},
		{Page: 2},
	} {
		view := base
		view.Address = address
		require.True(t, vocabularyHeadingFocused(view), "%+v", address)
	}
	found := base
	found.FocusRow, found.FocusRowFound = "NOUN:haus", true
	found.Address.Prefix = "ha"
	require.False(t, vocabularyHeadingFocused(found), "a found row takes focus instead of the heading")
	missing := found
	missing.FocusRowFound = false
	require.True(t, vocabularyHeadingFocused(missing), "a missing row focuses the heading")

	readyBook := []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}}
	store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
		Books: readyBook, AnalyzedBooks: 1, Total: 0, CorpusRevision: "loaded",
	}}
	status, html := renderVocabularyState(t, browseTestServices(store), "/de/corpus/vocabulary?q=zz")
	require.Equal(t, http.StatusOK, status)
	require.Regexp(t, `id="vocabulary-results-heading"[^>]* autofocus`, html, "a filtered plain request focuses the heading")
	require.Contains(t, html, `href="/de/corpus/vocabulary#vocabulary-results-heading"`)
	require.Contains(t, html, `hx-get="/de/corpus/vocabulary"`, "Clear filters swaps the workflow with the clean address")
	require.Contains(t, html, `hx-target="#vocabulary-workflow"`)
	require.Contains(t, html, `hx-swap="outerHTML"`)
}

func TestVocabularyFilterFormAndRecovery(t *testing.T) {
	t.Parallel()
	readyBook := []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}}

	t.Run("the filter form shows applied filters and keeps them in paging links", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 26, Page: 2, CorpusRevision: "loaded",
			Rows: []domain.VocabularyBrowseRow{{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, BookCount: 1, StudyState: domain.VocabularyStudyMature}},
		}}
		status, html := renderVocabularyState(t, browseTestServices(store),
			"/de/corpus/vocabulary?page=2&pos=NOUN&pos=VERB&q=ha&rev=loaded&state=mature")
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, html, `data-vocabulary-filter`)
		require.Regexp(t, `name="q"[^>]*value="ha"`, html)
		require.Regexp(t, `<option value="mature"[^>]*selected[^>]*>Mature</option>`, html)
		require.Regexp(t, `id="vocabulary-pos-NOUN"[^>]*name="pos"[^>]*value="NOUN"[^>]*checked`, html)
		require.Regexp(t, `id="vocabulary-pos-VERB"[^>]*name="pos"[^>]*value="VERB"[^>]*checked`, html)
		require.NotRegexp(t, `id="vocabulary-pos-ADJ"[^>]*name="pos"[^>]*value="ADJ"[^>]*checked`, html)
		require.Equal(t, "26 words · Page 2 of 2 · noun, verb · Mature · starting with “ha”", vocabularyHeadingText(html))
		require.Contains(t, html, "Showing 26 of 26 words · Page 2 of 2")
		require.Contains(t, html, `href="/de/corpus/vocabulary?pos=NOUN&amp;pos=VERB&amp;q=ha&amp;rev=loaded&amp;state=mature"`)
		require.Contains(t, html, `hx-get="/de/corpus/vocabulary?pos=NOUN&amp;pos=VERB&amp;q=ha&amp;rev=loaded&amp;state=mature"`)
		require.Contains(t, html, `hx-target="#vocabulary-workflow"`)
		require.Contains(t, html, `hx-push-url="true"`)
	})

	t.Run("the one filter form holds every field and carries sort and upcoming but not page, revision or row", func(t *testing.T) {
		view := vocabularyView{
			Language: "de",
			Address: vocabularyAddress{
				Books: []string{"book-1"}, Page: 2, Revision: "old", Row: "NOUN:haus",
				Prefix: "ha", State: "mature", POS: []string{"NOUN"}, Sort: "lemma", Upcoming: true,
			},
			BookOptions: []domain.MyBook{analyzedVocabularyBook("book-1", "Alpha Book")},
			Page: domain.VocabularyBrowsePage{
				Language: "de", AnalyzedBooks: 1, Total: 0, CorpusRevision: "loaded",
				Books: []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Alpha Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
			},
			UpcomingAvailable: true,
		}
		html := renderVocabularyView(t, view)
		require.Equal(t, 1, strings.Count(html, `data-vocabulary-filter`), "there is one Vocabulary filter form")
		require.Contains(t, html, `placeholder="Filter by prefix…"`)
		require.Regexp(t, `name="q"[^>]*value="ha"`, html)
		require.Regexp(t, `<option value="mature"[^>]*selected[^>]*>Mature</option>`, html)
		require.Regexp(t, `name="book" value="book-1"[^>]*checked`, html)
		require.Regexp(t, `id="vocabulary-pos-NOUN"[^>]*name="pos"[^>]*value="NOUN"[^>]*checked`, html)
		require.Contains(t, html, `<input type="hidden" name="sort" value="lemma">`)
		require.Contains(t, html, `<input type="hidden" name="upcoming" value="1">`)
		require.NotContains(t, html, `name="page"`)
		require.NotContains(t, html, `name="rev"`)
		require.NotContains(t, html, `name="row"`)
		require.Less(t, strings.Index(html, `id="vocabulary-prefix"`), strings.Index(html, `id="vocabulary-state"`))
		require.Less(t, strings.Index(html, `id="vocabulary-state"`), strings.Index(html, `class="vocabulary-books"`))
		require.Less(t, strings.Index(html, `class="vocabulary-books"`), strings.Index(html, `Part of speech`))
		require.Less(t, strings.Index(html, `Part of speech`), strings.Index(html, `>Search</button>`))
	})

	t.Run("a malformed state returns 400 with Show all states keeping other filters", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore()}
		status, html := renderVocabularyState(t, browseTestServices(store),
			"/de/corpus/vocabulary?page=2&pos=NOUN&pos=VERB&q=ha&rev=stale&state=known")
		require.Equal(t, http.StatusBadRequest, status)
		require.Contains(t, html, "That Study state is not available")
		require.Contains(t, html, "is none of them")
		require.Contains(t, html, `href="/de/corpus/vocabulary?pos=NOUN&amp;pos=VERB&amp;q=ha">Show all states</a>`)
		require.NotContains(t, html, `data-vocabulary-filter`, "malformed-address recovery has no filter bar")
		require.NotContains(t, html, "data-book-word")
		require.NotContains(t, html, `id="vocabulary-results-heading"`)
	})

	t.Run("a malformed part of speech returns 400 with Show all parts of speech keeping other filters", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore()}
		status, html := renderVocabularyState(t, browseTestServices(store),
			"/de/corpus/vocabulary?page=2&state=mature&pos=NOUN&pos=bad&q=ha&rev=stale")
		require.Equal(t, http.StatusBadRequest, status)
		require.Contains(t, html, "That part of speech is not available")
		require.Contains(t, html, "is none of them")
		require.Contains(t, html, "&#34;bad&#34; is none of them")
		require.NotContains(t, html, "NOUN, bad")
		require.Contains(t, html, `href="/de/corpus/vocabulary?q=ha&amp;state=mature">Show all parts of speech</a>`)
		require.NotContains(t, html, `data-vocabulary-filter`, "malformed-address recovery has no filter bar")
		require.NotContains(t, html, "data-book-word")
		require.NotContains(t, html, `id="vocabulary-results-heading"`)
	})

	t.Run("a malformed page keeps valid filters on First page", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore()}
		status, html := renderVocabularyState(t, browseTestServices(store),
			"/de/corpus/vocabulary?page=abc&q=ha&state=mature&pos=NOUN&rev=stale")
		require.Equal(t, http.StatusBadRequest, status)
		require.Contains(t, html, "That page is not available")
		require.Contains(t, html, `href="/de/corpus/vocabulary?pos=NOUN&amp;q=ha&amp;state=mature">First page</a>`)
		require.NotContains(t, html, `data-vocabulary-filter`, "malformed-address recovery has no filter bar")
		require.NotContains(t, html, "data-book-word")
	})

	t.Run("a failed read retries all filters and page with the revision", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore()}
		store.err = errors.New("database unavailable")
		status, html := renderVocabularyState(t, browseTestServices(store),
			"/de/corpus/vocabulary?page=2&pos=NOUN&q=ha&rev=rev-1&state=mature")
		require.Equal(t, http.StatusInternalServerError, status)
		require.Contains(t, html, "Words could not be loaded")
		require.Regexp(t, `name="q" value="ha"`, html)
		require.Regexp(t, `name="state" value="mature"`, html)
		require.Regexp(t, `name="pos" value="NOUN"`, html)
		require.Regexp(t, `name="page" value="2"`, html)
		require.Regexp(t, `name="rev" value="rev-1"`, html)
		require.Contains(t, html, `href="/de/corpus/vocabulary?pos=NOUN&amp;q=ha&amp;state=mature">First page</a>`)
	})

	t.Run("no matches keeps Clear filters dropping every filter and revision", func(t *testing.T) {
		store := vocabularyStateStore{Store: fixtures.NewStore(), page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 0, CorpusRevision: "loaded",
		}}
		status, html := renderVocabularyState(t, browseTestServices(store),
			"/de/corpus/vocabulary?q=zz&state=mature&pos=NOUN")
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, html, "No words match these filters.")
		require.Contains(t, html, `href="/de/corpus/vocabulary#vocabulary-results-heading"`)
		require.Contains(t, html, `>Clear filters</a>`)
		require.Equal(t, "0 words · noun · Mature · starting with “zz”", vocabularyHeadingText(html))
	})
}
