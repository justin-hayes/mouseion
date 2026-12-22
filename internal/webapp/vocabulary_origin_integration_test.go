//go:build integration

package webapp

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	vocabularyRowLinkPattern = regexp.MustCompile(`class="vocabulary-lemma-link" href="([^"]+)"`)
	concordanceNextPattern   = regexp.MustCompile(`href="([^"]+)"[^>]*>Next 25</a>`)
	concordanceFormPattern   = regexp.MustCompile(`<a[^>]*class="corpus-form[^"]*"[^>]*href="([^"]+)"`)
)

func vocabularyOriginBooksQuery(ids ...string) []string {
	books := append([]string(nil), ids...)
	slices.Sort(books)
	return books
}

func requireVocabularyOriginQuery(t *testing.T, query url.Values, books []string, loadedRev string) {
	t.Helper()
	assert.Equal(t, "1", query.Get("from_vocabulary"))
	assert.Equal(t, books, query["from_books"])
	assert.Equal(t, "f", query.Get("from_q"))
	assert.Equal(t, "mature", query.Get("from_state"))
	assert.Equal(t, []string{"NOUN"}, query["from_pos"])
	assert.Equal(t, "2", query.Get("from_page"))
	assert.NotEmpty(t, query.Get("from_row"))
	assert.Equal(t, loadedRev, query.Get("from_rev"))
	assert.False(t, query.Has("from_book"))
}

func requireOriginHiddenFields(t *testing.T, body string, origin url.Values) {
	t.Helper()
	for _, key := range []string{
		"from_vocabulary", "from_books", "from_q", "from_state", "from_pos",
		"from_sort", "from_upcoming", "from_page", "from_row", "from_rev",
	} {
		for _, value := range origin[key] {
			assert.Contains(t, body, fmt.Sprintf(`name=%q value=%q`, key, html.EscapeString(value)), key)
		}
	}
}

func requireOriginQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	parsed, err := url.Parse(html.UnescapeString(raw))
	require.NoError(t, err)
	require.Equal(t, "/de/corpus/concordance", parsed.Path)
	return parsed.Query()
}

// TestVocabularyOriginRoundTrip walks a Vocabulary excursion through Concordance,
// paging and Sentence study and back, restoring the exact address and row focus
// for filtered lists and Coming up (ADR 0208 §1; decisions G5).
func TestVocabularyOriginRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("two Books, all filters, a sort and page 2", func(t *testing.T) {
		store := openWebappIntegrationStore(t, ctx)
		owner := createUpcomingAccount(t, ctx, store, "vocabulary-origin-round-trip")
		bookAWords := make([]testutil.CorpusWord, 0, 30)
		for i := range 30 {
			occurrences := 1
			if i == 22 {
				occurrences = 30
			}
			bookAWords = append(bookAWords, testutil.CorpusWord{Lemma: fmt.Sprintf("filler%02d", i), UPOS: "NOUN", Occurrences: occurrences})
		}
		bookBWords := make([]testutil.CorpusWord, 0, 5)
		for i := 25; i < 30; i++ {
			bookBWords = append(bookBWords, testutil.CorpusWord{Lemma: fmt.Sprintf("filler%02d", i), UPOS: "NOUN", Occurrences: 1})
		}
		bookA := seedVocabularyBook(t, ctx, store, "de", owner.ID, "vocabulary-origin-round-trip-a", "Origin Book A", bookAWords...)
		bookB := seedVocabularyBook(t, ctx, store, "de", owner.ID, "vocabulary-origin-round-trip-b", "Origin Book B", bookBWords...)
		for i := range 30 {
			seedStudyWord(t, ctx, store, owner.ID, fmt.Sprintf("filler%02d", i), true)
		}
		require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
		h, cookies := newVocabularyWebapp(t, store, "vocabulary-origin-round-trip")
		books := vocabularyOriginBooksQuery(bookA, bookB)
		query := url.Values{
			"book": books, "page": {"2"}, "pos": {"NOUN"}, "q": {"f"}, "sort": {"books"}, "state": {"mature"},
		}
		page := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+query.Encode(), nil, cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		body := page.Body.String()
		require.Equal(t, "30 words in your German books · noun · Mature · starting with “f”", vocabularyFilterHeadingText(body))
		require.Contains(t, body, "Page 2 of 2")
		rowHTML := vocabularyRowHTML(body, "filler22")
		require.NotEmpty(t, rowHTML)

		linkMatch := vocabularyRowLinkPattern.FindStringSubmatch(rowHTML)
		require.Len(t, linkMatch, 2)
		concordanceHref := html.UnescapeString(linkMatch[1])
		parsedHref, err := url.Parse(concordanceHref)
		require.NoError(t, err)
		require.Equal(t, "/de/corpus/concordance", parsedHref.Path)
		assert.Equal(t, "lemma", parsedHref.Query().Get("as"))
		assert.Equal(t, "NOUN", parsedHref.Query().Get("upos"))
		assert.Equal(t, "filler22", parsedHref.Query().Get("term"))
		assert.Empty(t, parsedHref.Query().Get("priority"), "the origin never supplies the captured priority")
		loadedRev := parsedHref.Query().Get("from_rev")
		requireVocabularyOriginQuery(t, parsedHref.Query(), books, loadedRev)
		assert.Equal(t, "books", parsedHref.Query().Get("from_sort"))
		assert.Equal(t, "NOUN:filler22", parsedHref.Query().Get("from_row"))
		assert.False(t, parsedHref.Query().Has("from_upcoming"))

		concordance := perform(t, h, http.MethodGet, concordanceHref, nil, cookies)
		require.Equal(t, http.StatusOK, concordance.Code, concordance.Body.String())
		concordanceBody := concordance.Body.String()
		assert.Contains(t, concordanceBody, "Back to Vocabulary")
		assert.NotContains(t, concordanceBody, "Back to book vocabulary")
		assert.Contains(t, concordanceHeadingText(concordanceBody), "filler22")
		requireOriginHiddenFields(t, concordanceBody, parsedHref.Query())

		backMatch := originBackPattern.FindStringSubmatch(concordanceBody)
		require.Len(t, backMatch, 2)
		back := html.UnescapeString(backMatch[1])
		backURL, err := url.Parse(back)
		require.NoError(t, err)
		assert.Equal(t, "/de/corpus/vocabulary", backURL.Path)
		assert.Equal(t, books, backURL.Query()["book"])
		assert.Equal(t, "2", backURL.Query().Get("page"))
		assert.Equal(t, "NOUN", backURL.Query().Get("pos"))
		assert.Equal(t, "f", backURL.Query().Get("q"))
		assert.Equal(t, "books", backURL.Query().Get("sort"))
		assert.Equal(t, "mature", backURL.Query().Get("state"))
		assert.Equal(t, "NOUN:filler22", backURL.Query().Get("row"))
		assert.Equal(t, loadedRev, backURL.Query().Get("rev"))
		assert.False(t, backURL.Query().Has("from_vocabulary"))

		formMatch := concordanceFormPattern.FindStringSubmatch(concordanceBody)
		require.Len(t, formMatch, 2, "the Forms found links are rendered")
		requireVocabularyOriginQuery(t, requireOriginQuery(t, formMatch[1]), books, loadedRev)

		// An independent search keeps the origin but not the exact identity.
		search := url.Values{"term": {"filler23"}}
		for key, values := range parsedHref.Query() {
			if strings.HasPrefix(key, "from_") {
				search[key] = values
			}
		}
		searched := perform(t, h, http.MethodGet, "/de/corpus/concordance?"+search.Encode(), nil, cookies)
		require.Equal(t, http.StatusOK, searched.Code, searched.Body.String())
		assert.Contains(t, searched.Body.String(), "Back to Vocabulary")
		searchBack := originBackPattern.FindStringSubmatch(searched.Body.String())
		require.Len(t, searchBack, 2)
		assert.Equal(t, back, html.UnescapeString(searchBack[1]), "a new search keeps the same way back")

		// Concordance paging keeps the origin.
		nextMatch := concordanceNextPattern.FindStringSubmatch(concordanceBody)
		require.Len(t, nextMatch, 2, "30 occurrences span two Concordance pages")
		nextQuery := requireOriginQuery(t, nextMatch[1])
		requireVocabularyOriginQuery(t, nextQuery, books, loadedRev)
		assert.Equal(t, "2", nextQuery.Get("page"))
		second := perform(t, h, http.MethodGet, html.UnescapeString(nextMatch[1]), nil, cookies)
		require.Equal(t, http.StatusOK, second.Code, second.Body.String())
		secondBack := originBackPattern.FindStringSubmatch(second.Body.String())
		require.Len(t, secondBack, 2)
		assert.Equal(t, back, html.UnescapeString(secondBack[1]), "paging keeps the same way back")

		// Sentence study keeps the origin on its return link.
		study := perform(t, h, http.MethodGet, html.UnescapeString(originStudyPattern.FindStringSubmatch(second.Body.String())[1]), nil, cookies)
		require.Equal(t, http.StatusOK, study.Code, study.Body.String())
		returnMatch := originReturnPattern.FindStringSubmatch(study.Body.String())
		require.Len(t, returnMatch, 2)
		returnedURL := html.UnescapeString(returnMatch[1])
		returnedQuery := requireOriginQuery(t, strings.SplitN(returnedURL, "#", 2)[0])
		requireVocabularyOriginQuery(t, returnedQuery, books, loadedRev)
		returned := perform(t, h, http.MethodGet, strings.SplitN(returnedURL, "#", 2)[0], nil, cookies)
		require.Equal(t, http.StatusOK, returned.Code, returned.Body.String())
		returnedBack := originBackPattern.FindStringSubmatch(returned.Body.String())
		require.Len(t, returnedBack, 2)
		assert.Equal(t, back, html.UnescapeString(returnedBack[1]), "Sentence study preserves the origin")

		restored := perform(t, h, http.MethodGet, back, nil, cookies)
		require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
		restoredBody := restored.Body.String()
		assert.Equal(t, "30 words in your German books · noun · Mature · starting with “f”", vocabularyFilterHeadingText(restoredBody))
		assert.Contains(t, restoredBody, "Page 2 of 2")
		rowID := browseRowElementID(browseRowKey("NOUN", "filler22", ""))
		assert.Regexp(t, `<tr id="`+rowID+`"[^>]* tabindex="-1" autofocus`, restoredBody)
		assert.NotContains(t, restoredBody, "vocabulary-focus-row-missing")
		assert.NotContains(t, restoredBody, `id="vocabulary-results-heading" class="book-words__summary" tabindex="-1" autofocus`)

		missingRow := perform(t, h, http.MethodGet, returnWithParam(t, back, "row", "NOUN:fehlt"), nil, cookies)
		require.Equal(t, http.StatusOK, missingRow.Code, missingRow.Body.String())
		assert.Contains(t, missingRow.Body.String(), "The word you came from is no longer on this page. Your filters and page are restored; no other word was substituted.")
		assert.Contains(t, missingRow.Body.String(), `id="vocabulary-results-heading" class="book-words__summary" tabindex="-1" autofocus`)
		assert.NotContains(t, missingRow.Body.String(), `<tr id="`+rowID+`"[^>]* tabindex="-1" autofocus`)

		changed := perform(t, h, http.MethodGet, returnWithParam(t, back, "rev", "stale-revision"), nil, cookies)
		require.Equal(t, http.StatusConflict, changed.Code, changed.Body.String())
		assert.Contains(t, changed.Body.String(), "Current evidence changed")
		assert.Contains(t, changed.Body.String(), "Refresh words")
		assert.NotContains(t, changed.Body.String(), "browse-row-")

		foreign := perform(t, h, http.MethodGet, returnWithParam(t, back, "book", "another-owners-book"), nil, cookies)
		require.Equal(t, http.StatusNotFound, foreign.Code, foreign.Body.String())
		assert.Contains(t, foreign.Body.String(), "Those Books are not available")
		assert.Contains(t, foreign.Body.String(), "Show all Books")
		assert.NotContains(t, foreign.Body.String(), "data-book-word")
	})

	t.Run("Coming up keeps the origin and omits the ignored sort", func(t *testing.T) {
		store := openWebappIntegrationStore(t, ctx)
		owner := createUpcomingAccount(t, ctx, store, "vocabulary-origin-upcoming")
		words := make([]testutil.CorpusWord, 0, 30)
		for i := range 30 {
			words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("filler%02d", i), UPOS: "NOUN"})
		}
		book := seedWordList(t, ctx, store, owner.ID, "vocabulary-origin-upcoming", "Coming up origin", words...)
		seedWordList(t, ctx, store, owner.ID, "vocabulary-origin-upcoming-other", "Other Book",
			testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"})
		for i := range 30 {
			seedStudyWord(t, ctx, store, owner.ID, fmt.Sprintf("filler%02d", i), true)
		}
		book.start(t, ctx, store, owner.ID)
		require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
		h, cookies := newVocabularyWebapp(t, store, "vocabulary-origin-upcoming")
		books := []string{book.book.ID}
		query := url.Values{
			"book": books, "page": {"2"}, "pos": {"NOUN"}, "q": {"f"}, "sort": {"books"}, "state": {"mature"}, "upcoming": {"1"},
		}
		page := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+query.Encode(), nil, cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		body := page.Body.String()
		require.Equal(t, "30 words in your German books · coming up · noun · Mature · starting with “f”", vocabularyFilterHeadingText(body))
		require.Contains(t, body, "Page 2 of 2")
		rowHTML := vocabularyRowHTML(body, "filler27")
		require.NotEmpty(t, rowHTML)
		linkMatch := vocabularyRowLinkPattern.FindStringSubmatch(rowHTML)
		require.Len(t, linkMatch, 2)
		concordanceHref := html.UnescapeString(linkMatch[1])
		parsedHref, err := url.Parse(concordanceHref)
		require.NoError(t, err)
		loadedRev := parsedHref.Query().Get("from_rev")
		requireVocabularyOriginQuery(t, parsedHref.Query(), books, loadedRev)
		assert.Equal(t, "1", parsedHref.Query().Get("from_upcoming"))
		assert.False(t, parsedHref.Query().Has("from_sort"), "a valid sort is omitted while Coming up is on")
		assert.Equal(t, "NOUN:filler27", parsedHref.Query().Get("from_row"))

		concordance := perform(t, h, http.MethodGet, concordanceHref, nil, cookies)
		require.Equal(t, http.StatusOK, concordance.Code, concordance.Body.String())
		concordanceBody := concordance.Body.String()
		assert.Contains(t, concordanceBody, "Back to Vocabulary")
		assert.NotContains(t, concordanceBody, "Back to book vocabulary")
		requireOriginHiddenFields(t, concordanceBody, parsedHref.Query())
		backMatch := originBackPattern.FindStringSubmatch(concordanceBody)
		require.Len(t, backMatch, 2)
		back := html.UnescapeString(backMatch[1])
		backURL, err := url.Parse(back)
		require.NoError(t, err)
		assert.Equal(t, "/de/corpus/vocabulary", backURL.Path)
		assert.Equal(t, books, backURL.Query()["book"])
		assert.Equal(t, "2", backURL.Query().Get("page"))
		assert.Equal(t, "NOUN", backURL.Query().Get("pos"))
		assert.Equal(t, "f", backURL.Query().Get("q"))
		assert.Equal(t, "mature", backURL.Query().Get("state"))
		assert.Equal(t, "1", backURL.Query().Get("upcoming"))
		assert.Equal(t, "NOUN:filler27", backURL.Query().Get("row"))
		assert.Equal(t, loadedRev, backURL.Query().Get("rev"))
		assert.False(t, backURL.Query().Has("sort"), "a valid sort is omitted while Coming up is on")

		studyMatch := originStudyPattern.FindStringSubmatch(concordanceBody)
		require.Len(t, studyMatch, 2)
		study := perform(t, h, http.MethodGet, html.UnescapeString(studyMatch[1]), nil, cookies)
		require.Equal(t, http.StatusOK, study.Code, study.Body.String())
		returnMatch := originReturnPattern.FindStringSubmatch(study.Body.String())
		require.Len(t, returnMatch, 2)
		returnedURL := html.UnescapeString(returnMatch[1])
		returnedQuery := requireOriginQuery(t, strings.SplitN(returnedURL, "#", 2)[0])
		requireVocabularyOriginQuery(t, returnedQuery, books, loadedRev)
		assert.Equal(t, "1", returnedQuery.Get("from_upcoming"))
		returned := perform(t, h, http.MethodGet, strings.SplitN(returnedURL, "#", 2)[0], nil, cookies)
		require.Equal(t, http.StatusOK, returned.Code, returned.Body.String())
		assert.Contains(t, returned.Body.String(), "Back to Vocabulary")

		restored := perform(t, h, http.MethodGet, back, nil, cookies)
		require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
		restoredBody := restored.Body.String()
		assert.Equal(t, "30 words in your German books · coming up · noun · Mature · starting with “f”", vocabularyFilterHeadingText(restoredBody))
		assert.Contains(t, restoredBody, "Page 2 of 2")
		rowID := browseRowElementID(browseRowKey("NOUN", "filler27", ""))
		assert.Regexp(t, `<tr id="`+rowID+`"[^>]* tabindex="-1" autofocus`, restoredBody)
		assert.NotContains(t, restoredBody, "vocabulary-focus-row-missing")
		assert.NotContains(t, restoredBody, `id="vocabulary-results-heading" class="book-words__summary" tabindex="-1" autofocus`)
	})

	t.Run("malformed query encoding drops the whole origin", func(t *testing.T) {
		store := openWebappIntegrationStore(t, ctx)
		owner := createUpcomingAccount(t, ctx, store, "vocabulary-origin-malformed-encoding")
		bookID := seedVocabularyBook(t, ctx, store, "de", owner.ID, "vocabulary-origin-malformed-encoding", "Malformed Origin Book",
			testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
		require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
		h, cookies := newVocabularyWebapp(t, store, "vocabulary-origin-malformed-encoding")
		for _, rawQuery := range []string{
			"term=haus&as=lemma&upos=NOUN&page=1&from_vocabulary=1&from_q=%ZZ",
			"term=haus&as=lemma&upos=NOUN&page=1&from_book=" + bookID + "&from_q=%ZZ",
			"term=haus&as=lemma&upos=NOUN&page=1&from_vocabulary=1&unrelated=%ZZ",
		} {
			response := perform(t, h, http.MethodGet, "/de/corpus/concordance?"+rawQuery, nil, cookies)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			body := response.Body.String()
			assert.Contains(t, concordanceHeadingText(body), "haus", rawQuery)
			assert.NotContains(t, body, `id="concordance-origin-return"`, rawQuery)
			assert.NotContains(t, body, "Back to Vocabulary", rawQuery)
			assert.NotContains(t, body, "Back to book vocabulary", rawQuery)
		}
	})

	t.Run("from_vocabulary=1 alone returns to the unfiltered Vocabulary page", func(t *testing.T) {
		store := openWebappIntegrationStore(t, ctx)
		owner := createUpcomingAccount(t, ctx, store, "vocabulary-origin-alone")
		seedVocabularyBook(t, ctx, store, "de", owner.ID, "vocabulary-origin-alone", "Alone Book",
			testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
		require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
		h, cookies := newVocabularyWebapp(t, store, "vocabulary-origin-alone")
		concordance := perform(t, h, http.MethodGet, "/de/corpus/concordance?term=haus&as=lemma&upos=NOUN&page=1&from_vocabulary=1", nil, cookies)
		require.Equal(t, http.StatusOK, concordance.Code, concordance.Body.String())
		assert.Contains(t, concordance.Body.String(), "Back to Vocabulary")
		backMatch := originBackPattern.FindStringSubmatch(concordance.Body.String())
		require.Len(t, backMatch, 2)
		assert.Equal(t, "/de/corpus/vocabulary", html.UnescapeString(backMatch[1]))
	})
}

// TestVocabularyOriginRejected verifies malformed Vocabulary origins are dropped
// whole while Concordance still renders (decisions G5).
func TestVocabularyOriginRejected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "vocabulary-origin-rejected")
	book := seedVocabularyBook(t, ctx, store, "de", owner.ID, "vocabulary-origin-rejected", "Rejected Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "vocabulary-origin-rejected")

	base := func() url.Values {
		return url.Values{"term": {"haus"}, "as": {"lemma"}, "upos": {"NOUN"}, "page": {"1"}, "from_vocabulary": {"1"}}
	}
	manyBooks := make([]string, 201)
	for i := range manyBooks {
		manyBooks[i] = fmt.Sprintf("book-%03d", i)
	}
	oversized := strings.Repeat("x", maxOriginValueLength+1)
	for _, tc := range []struct {
		name  string
		apply func(url.Values)
	}{
		{name: "both markers", apply: func(v url.Values) { v.Set("from_book", book) }},
		{name: "both markers even malformed vocabulary", apply: func(v url.Values) {
			v.Set("from_vocabulary", "0")
			v.Set("from_book", book)
		}},
		{name: "marker zero", apply: func(v url.Values) { v.Set("from_vocabulary", "0") }},
		{name: "marker empty", apply: func(v url.Values) { v.Set("from_vocabulary", "") }},
		{name: "marker repeated", apply: func(v url.Values) { v.Add("from_vocabulary", "1") }},
		{name: "vocabulary books without marker", apply: func(v url.Values) {
			v.Del("from_vocabulary")
			v.Set("from_books", book)
		}},
		{name: "books empty", apply: func(v url.Values) { v.Set("from_books", "") }},
		{name: "books one empty", apply: func(v url.Values) {
			v.Add("from_books", "book-a")
			v.Add("from_books", "")
		}},
		{name: "books over 200", apply: func(v url.Values) {
			v["from_books"] = manyBooks
		}},
		{name: "prefix oversized", apply: func(v url.Values) { v.Set("from_q", oversized) }},
		{name: "book id oversized", apply: func(v url.Values) { v.Set("from_books", oversized) }},
		{name: "prefix repeated", apply: func(v url.Values) {
			v.Add("from_q", "ha")
			v.Add("from_q", "he")
		}},
		{name: "state invalid", apply: func(v url.Values) { v.Set("from_state", "known") }},
		{name: "state repeated", apply: func(v url.Values) {
			v.Add("from_state", "mature")
			v.Add("from_state", "mature")
		}},
		{name: "pos invalid", apply: func(v url.Values) { v.Set("from_pos", "BOGUS") }},
		{name: "pos empty", apply: func(v url.Values) { v.Set("from_pos", "") }},
		{name: "sort invalid", apply: func(v url.Values) { v.Set("from_sort", "bogus") }},
		{name: "sort repeated", apply: func(v url.Values) {
			v.Add("from_sort", "books")
			v.Add("from_sort", "lemma")
		}},
		{name: "upcoming zero", apply: func(v url.Values) { v.Set("from_upcoming", "0") }},
		{name: "upcoming repeated", apply: func(v url.Values) {
			v.Add("from_upcoming", "1")
			v.Add("from_upcoming", "1")
		}},
		{name: "page zero", apply: func(v url.Values) { v.Set("from_page", "0") }},
		{name: "page text", apply: func(v url.Values) { v.Set("from_page", "abc") }},
		{name: "page empty", apply: func(v url.Values) { v.Set("from_page", "") }},
		{name: "page repeated", apply: func(v url.Values) {
			v.Add("from_page", "1")
			v.Add("from_page", "2")
		}},
		{name: "row empty", apply: func(v url.Values) { v.Set("from_row", "") }},
		{name: "row repeated", apply: func(v url.Values) {
			v.Add("from_row", "NOUN:haus")
			v.Add("from_row", "NOUN:heim")
		}},
		{name: "revision empty", apply: func(v url.Values) { v.Set("from_rev", "") }},
		{name: "revision repeated", apply: func(v url.Values) {
			v.Add("from_rev", "a")
			v.Add("from_rev", "b")
		}},
		{name: "book origin with vocabulary keys", apply: func(v url.Values) {
			v.Del("from_vocabulary")
			v.Set("from_book", book)
			v.Set("from_books", book)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := base()
			tc.apply(values)
			response := perform(t, h, http.MethodGet, "/de/corpus/concordance?"+values.Encode(), nil, cookies)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			body := response.Body.String()
			assert.Contains(t, concordanceHeadingText(body), "haus", "the Concordance page still works")
			assert.NotContains(t, body, `id="concordance-origin-return"`)
			assert.NotContains(t, body, "Back to Vocabulary")
			assert.NotContains(t, body, "Back to book vocabulary")
		})
	}
}
