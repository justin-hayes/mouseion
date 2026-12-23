package webapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVocabularyOriginParsesAndBuildsValues(t *testing.T) {
	t.Parallel()

	t.Run("all fields canonicalize into the Vocabulary origin", func(t *testing.T) {
		values := url.Values{
			"from_vocabulary": {"1"},
			"from_books":      {"book-b", "book-a", "book-b"},
			"from_q":          {"ha"},
			"from_state":      {"in-study"},
			"from_pos":        {"ADV", "NOUN", "ADV"},
			"from_sort":       {"lemma"},
			"from_page":       {"2"},
			"from_row":        {"NOUN:haus"},
			"from_rev":        {"rev-1"},
		}
		origin := parseBrowseOrigin(values)
		require.True(t, origin.Active())
		require.True(t, origin.Vocabulary)
		encoded := origin.Values().Encode()
		assert.Equal(t, "from_books=book-a&from_books=book-b&from_page=2&from_pos=NOUN&from_pos=ADV&from_q=ha&from_rev=rev-1&from_row=NOUN%3Ahaus&from_sort=lemma&from_state=in-study&from_vocabulary=1", encoded)
	})

	t.Run("from_vocabulary=1 alone is the unfiltered first page", func(t *testing.T) {
		origin := parseBrowseOrigin(url.Values{"from_vocabulary": {"1"}})
		require.True(t, origin.Active())
		assert.Equal(t, "from_vocabulary=1", origin.Values().Encode())
	})

	t.Run("default sort and all four parts of speech are omitted", func(t *testing.T) {
		origin := parseBrowseOrigin(url.Values{
			"from_vocabulary": {"1"},
			"from_pos":        {"ADV", "VERB", "NOUN", "ADJ"},
			"from_sort":       {"occurrences"},
			"from_state":      {"mature"},
			"from_page":       {"1"},
		})
		require.True(t, origin.Active())
		assert.Equal(t, "from_state=mature&from_vocabulary=1", origin.Values().Encode())
	})

	t.Run("Coming up omits a valid sort from the origin", func(t *testing.T) {
		origin := parseBrowseOrigin(url.Values{
			"from_vocabulary": {"1"},
			"from_upcoming":   {"1"},
			"from_sort":       {"books"},
		})
		require.True(t, origin.Active())
		assert.True(t, origin.Upcoming)
		assert.False(t, origin.Values().Has("from_sort"))
		assert.Equal(t, "from_upcoming=1&from_vocabulary=1", origin.Values().Encode())
	})

	t.Run("values at the length limit and the 200-Book limit are accepted", func(t *testing.T) {
		atLimit := strings.Repeat("x", maxOriginValueLength)
		origin := parseBrowseOrigin(url.Values{"from_vocabulary": {"1"}, "from_q": {atLimit}})
		require.True(t, origin.Active())
		assert.Equal(t, atLimit, origin.Prefix)

		books := make([]string, maxOriginBooks)
		for i := range books {
			books[i] = fmt.Sprintf("book-%03d", i)
		}
		origin = parseBrowseOrigin(url.Values{"from_vocabulary": {"1"}, "from_books": books})
		require.True(t, origin.Active())
		assert.Len(t, origin.Values()["from_books"], maxOriginBooks)
	})
}

func TestVocabularyRowOriginCarriesTheLoadedPageAndAddress(t *testing.T) {
	t.Parallel()
	row := domain.VocabularyBrowseRow{CanonicalLemma: "haus", UPOS: "NOUN"}
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Books: []string{"book-b", "book-a"}, Page: 2, Prefix: "ha", State: "mature", POS: []string{"NOUN"}, Sort: "lemma"},
		Page:     domain.VocabularyBrowsePage{Page: 0, CorpusRevision: "rev-1"},
	}
	origin := view.rowOrigin(row)
	assert.Equal(t, 2, origin.Page, "a zero loaded page falls back to the address page")
	assert.Equal(t, "NOUN:haus", origin.Row)
	assert.Equal(t, "rev-1", origin.Revision)

	view.Page.Page = 1
	origin = view.rowOrigin(row)
	assert.Equal(t, 1, origin.Page, "a loaded first page is not replaced by a larger address page")
}

func TestVocabularyOriginDropsMalformedValuesWhole(t *testing.T) {
	t.Parallel()

	oversized := strings.Repeat("x", maxOriginValueLength+1)
	manyBooks := make([]string, 201)
	for i := range manyBooks {
		manyBooks[i] = "book-" + strings.Repeat("a", i%5)
	}
	for _, tc := range []struct {
		name   string
		values url.Values
	}{
		{name: "both markers", values: url.Values{"from_vocabulary": {"1"}, "from_book": {"book"}}},
		{name: "both markers even malformed vocabulary", values: url.Values{"from_vocabulary": {"0"}, "from_book": {"book"}}},
		{name: "marker zero", values: url.Values{"from_vocabulary": {"0"}}},
		{name: "marker empty", values: url.Values{"from_vocabulary": {""}}},
		{name: "marker repeated", values: url.Values{"from_vocabulary": {"1", "1"}}},
		{name: "marker without value", values: url.Values{"from_vocabulary": {}}},
		{name: "books empty value", values: url.Values{"from_vocabulary": {"1"}, "from_books": {""}}},
		{name: "books one empty among values", values: url.Values{"from_vocabulary": {"1"}, "from_books": {"book-a", ""}}},
		{name: "books over 200", values: url.Values{"from_vocabulary": {"1"}, "from_books": manyBooks}},
		{name: "prefix oversized", values: url.Values{"from_vocabulary": {"1"}, "from_q": {oversized}}},
		{name: "book id oversized", values: url.Values{"from_vocabulary": {"1"}, "from_books": {oversized}}},
		{name: "prefix repeated", values: url.Values{"from_vocabulary": {"1"}, "from_q": {"ha", "he"}}},
		{name: "state invalid", values: url.Values{"from_vocabulary": {"1"}, "from_state": {"known"}}},
		{name: "state repeated", values: url.Values{"from_vocabulary": {"1"}, "from_state": {"mature", "mature"}}},
		{name: "pos invalid", values: url.Values{"from_vocabulary": {"1"}, "from_pos": {"BOGUS"}}},
		{name: "pos empty", values: url.Values{"from_vocabulary": {"1"}, "from_pos": {""}}},
		{name: "sort invalid", values: url.Values{"from_vocabulary": {"1"}, "from_sort": {"bogus"}}},
		{name: "sort empty", values: url.Values{"from_vocabulary": {"1"}, "from_sort": {""}}},
		{name: "sort repeated", values: url.Values{"from_vocabulary": {"1"}, "from_sort": {"books", "lemma"}}},
		{name: "upcoming zero", values: url.Values{"from_vocabulary": {"1"}, "from_upcoming": {"0"}}},
		{name: "upcoming repeated", values: url.Values{"from_vocabulary": {"1"}, "from_upcoming": {"1", "1"}}},
		{name: "page zero", values: url.Values{"from_vocabulary": {"1"}, "from_page": {"0"}}},
		{name: "page text", values: url.Values{"from_vocabulary": {"1"}, "from_page": {"abc"}}},
		{name: "page empty", values: url.Values{"from_vocabulary": {"1"}, "from_page": {""}}},
		{name: "page repeated", values: url.Values{"from_vocabulary": {"1"}, "from_page": {"1", "2"}}},
		{name: "row empty", values: url.Values{"from_vocabulary": {"1"}, "from_row": {""}}},
		{name: "row repeated", values: url.Values{"from_vocabulary": {"1"}, "from_row": {"NOUN:haus", "NOUN:heim"}}},
		{name: "revision empty", values: url.Values{"from_vocabulary": {"1"}, "from_rev": {""}}},
		{name: "revision repeated", values: url.Values{"from_vocabulary": {"1"}, "from_rev": {"a", "b"}}},
		{name: "vocabulary keys without marker", values: url.Values{"from_books": {"book-a"}}},
		{name: "book origin with vocabulary keys", values: url.Values{"from_book": {"book"}, "from_books": {"book"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			origin := parseBrowseOrigin(tc.values)
			assert.False(t, origin.Active())
			assert.Empty(t, origin.Values())
		})
	}
}

func TestConcordanceReturnAllowListHandlesVocabularyAndRetiredBookOrigins(t *testing.T) {
	t.Parallel()

	values := url.Values{
		"term": {"haus"}, "page": {"1"}, "focus": {"x"},
		"from_vocabulary": {"1"}, "from_books": {"book-a", "book-b"}, "from_q": {"ha"},
		"from_state": {"mature"}, "from_pos": {"NOUN", "VERB"}, "from_sort": {"lemma"},
		"from_upcoming": {"1"}, "from_page": {"2"}, "from_row": {"NOUN:haus"}, "from_rev": {"rev-1"},
	}
	assert.True(t, safeConcordanceReturnKeys(values))
	valid := "/de/corpus/concordance?" + values.Encode() + "#x"
	assert.Equal(t, valid, safeConcordanceReturnURL(valid, "de"))

	malformed := url.Values{
		"term": {"haus"}, "page": {"1"}, "focus": {"x"},
		"from_vocabulary": {"1"}, "from_book": {"book"},
	}
	stripped := safeConcordanceReturnURL("/de/corpus/concordance?"+malformed.Encode()+"#x", "de")
	strippedURL, err := url.Parse(stripped)
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/concordance", strippedURL.Path)
	assert.Equal(t, "haus", strippedURL.Query().Get("term"))
	assert.Equal(t, "1", strippedURL.Query().Get("page"))
	assert.False(t, strippedURL.Query().Has("from_vocabulary"))
	assert.False(t, strippedURL.Query().Has("from_book"))
}

// A raw query that cannot be parsed drops the whole origin when any origin key
// is present, including a malformed origin value or a malformed unrelated
// value beside a valid origin.
func TestVocabularyOriginDropsWholeOriginOnMalformedQueryEncoding(t *testing.T) {
	t.Parallel()
	for _, rawQuery := range []string{
		"term=haus&from_vocabulary=1&from_q=%ZZ",
		"term=haus&from_vocabulary=1&from_books=%ZZ",
		"term=haus&from_vocabulary=1&from_state=%ZZ",
		"term=haus&from_vocabulary=1&from_sort=%ZZ",
		"term=haus&from_vocabulary=1&unrelated=%ZZ",
		"term=haus&from_book=book-1&from_q=%ZZ",
		"term=haus&from_q=%ZZ",
	} {
		t.Run(rawQuery, func(t *testing.T) {
			t.Parallel()
			request := parseConcordanceRequest(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/corpus/concordance?"+rawQuery, nil))
			assert.False(t, request.origin.Active(), rawQuery)
			assert.Empty(t, request.origin.Values(), rawQuery)
		})
	}
}

// failSecondStudyLanguagesShell lets the shell load once, then fails the
// Concordance handler's own language read so the early error page renders.
type failSecondStudyLanguagesShell struct {
	ShellStore
	fail  bool
	calls int
}

func (s *failSecondStudyLanguagesShell) ListStudyLanguages(ctx context.Context, owner string) ([]domain.StudyLanguage, error) {
	if s.fail {
		s.calls++
		if s.calls > 1 {
			return nil, errors.New("database unavailable")
		}
	}
	return s.ShellStore.ListStudyLanguages(ctx, owner)
}

// A Concordance error page raised before the language lists load still returns
// to Vocabulary in the URL's language, never the Last study language or an
// unprefixed address (ADR 0131).
func TestConcordanceErrorPageVocabularyReturnKeepsURLanguage(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SetActiveStudyLanguage(t.Context(), fixtures.OwnerID, "it"))
	shell := &failSecondStudyLanguagesShell{}
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		shell.ShellStore = services.Store.Shell
		services.Store.Shell = shell
	})
	shell.fail = true
	response := getAs(t, h, "/de/corpus/concordance?term=haus&as=lemma&upos=NOUN&page=1&from_vocabulary=1", cookies)
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	body := response.Body.String()
	require.Contains(t, body, "Back to Vocabulary")
	assert.Regexp(t, `id="concordance-origin-return" href="/de/corpus/vocabulary`, body)
	assert.NotContains(t, body, `href="/it/corpus/vocabulary`)
	assert.NotContains(t, body, `href="/corpus/vocabulary`)
}
