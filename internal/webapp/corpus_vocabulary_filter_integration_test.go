//go:build integration

package webapp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func vocabularyFilterHeadingText(body string) string {
	return vocabularyHeadingText(body)
}

func TestVocabularyFilters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-filters")
	words := []testutil.CorpusWord{
		{Lemma: "haus", UPOS: "NOUN", Occurrences: 2},
		{Lemma: "heim", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "gehen", UPOS: "VERB", Occurrences: 3},
		{Lemma: "schnell", UPOS: "ADJ", Occurrences: 1},
		{Lemma: "bald", UPOS: "ADV", Occurrences: 1},
	}
	for i := range 30 {
		words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("filler%02d", i), UPOS: "NOUN", Occurrences: 1})
	}
	firstBook := seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-filters", "Filtered Book", words...)
	seedStudyWord(t, ctx, store, owner.ID, "haus", true)
	seedStudyWord(t, ctx, store, owner.ID, "heim", false)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-filters")

	t.Run("lemma prefix alone keeps matching rows and reports the page count", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?q=ha", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		require.Equal(t, "1 word · Page 1 of 1 · starting with “ha”", vocabularyFilterHeadingText(body))
		require.Contains(t, body, "Showing 1 of 1 word · Page 1 of 1")
		require.Equal(t, 1, strings.Count(body, "data-book-word "))
		require.NotEmpty(t, vocabularyRowHTML(body, "haus"))
		assert.Empty(t, vocabularyRowHTML(body, "heim"), "the prefix does not widen to the other lemma")
		assert.Empty(t, vocabularyRowHTML(body, "gehen"), "the prefix excludes other lemmas")
	})

	t.Run("Study state alone keeps only words in that state", func(t *testing.T) {
		mature := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?state=mature", nil, cookies)
		require.Equal(t, http.StatusOK, mature.Code)
		matureBody := mature.Body.String()
		require.Equal(t, "1 word · Page 1 of 1 · Mature", vocabularyFilterHeadingText(matureBody))
		require.Contains(t, matureBody, "Showing 1 of 1 word · Page 1 of 1")
		require.NotEmpty(t, vocabularyRowHTML(matureBody, "haus"))
		assert.Empty(t, vocabularyRowHTML(matureBody, "heim"))
		assert.Empty(t, vocabularyRowHTML(matureBody, "gehen"))

		study := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?state=in-study", nil, cookies)
		require.Equal(t, http.StatusOK, study.Code)
		studyBody := study.Body.String()
		require.Equal(t, "1 word · Page 1 of 1 · In study", vocabularyFilterHeadingText(studyBody))
		require.NotEmpty(t, vocabularyRowHTML(studyBody, "heim"))
		assert.Empty(t, vocabularyRowHTML(studyBody, "haus"))
	})

	t.Run("part of speech alone keeps only matching identities across pages", func(t *testing.T) {
		verb := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?pos=VERB", nil, cookies)
		require.Equal(t, http.StatusOK, verb.Code)
		verbBody := verb.Body.String()
		require.Equal(t, "1 word · Page 1 of 1 · verb", vocabularyFilterHeadingText(verbBody))
		require.Contains(t, verbBody, "Showing 1 of 1 word · Page 1 of 1")
		require.NotEmpty(t, vocabularyRowHTML(verbBody, "gehen"))
		assert.Empty(t, vocabularyRowHTML(verbBody, "haus"))

		adjective := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?pos=ADJ", nil, cookies)
		require.Equal(t, http.StatusOK, adjective.Code)
		require.Equal(t, "1 word · Page 1 of 1 · adjective", vocabularyFilterHeadingText(adjective.Body.String()))
		require.NotEmpty(t, vocabularyRowHTML(adjective.Body.String(), "schnell"))

		adverb := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?pos=ADV", nil, cookies)
		require.Equal(t, http.StatusOK, adverb.Code)
		require.Equal(t, "1 word · Page 1 of 1 · adverb", vocabularyFilterHeadingText(adverb.Body.String()))
		require.NotEmpty(t, vocabularyRowHTML(adverb.Body.String(), "bald"))

		nouns := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?pos=NOUN", nil, cookies)
		require.Equal(t, http.StatusOK, nouns.Code)
		nounBody := nouns.Body.String()
		require.Equal(t, "32 words · Page 1 of 2 · noun", vocabularyFilterHeadingText(nounBody))
		require.Contains(t, nounBody, "Showing 1–25 of 32 words · Page 1 of 2")
		require.Equal(t, 25, strings.Count(nounBody, "data-book-word "))
		require.NotEmpty(t, vocabularyRowHTML(nounBody, "filler00"))
		require.Regexp(t, `href="/de/corpus/vocabulary\?page=2&amp;pos=NOUN&amp;rev=[0-9a-f]+"`, nounBody,
			"paging carries the applied filter and the loaded revision")
	})

	t.Run("several parts of speech combine in canonical order and all four mean none", func(t *testing.T) {
		both := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?pos=VERB&pos=NOUN&pos=VERB", nil, cookies)
		require.Equal(t, http.StatusOK, both.Code)
		bothBody := both.Body.String()
		require.Equal(t, "33 words · Page 1 of 2 · noun, verb", vocabularyFilterHeadingText(bothBody))
		require.Contains(t, bothBody, "Showing 1–25 of 33 words · Page 1 of 2")
		require.NotEmpty(t, vocabularyRowHTML(bothBody, "gehen"))
		require.NotEmpty(t, vocabularyRowHTML(bothBody, "haus"))
		assert.Empty(t, vocabularyRowHTML(bothBody, "schnell"))

		all := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?pos=ADV&pos=VERB&pos=NOUN&pos=ADJ", nil, cookies)
		require.Equal(t, http.StatusOK, all.Code)
		allBody := all.Body.String()
		require.Equal(t, "35 words · Page 1 of 2", vocabularyFilterHeadingText(allBody))
		require.Contains(t, allBody, "Showing 1–25 of 35 words · Page 1 of 2")
		require.NotEmpty(t, vocabularyRowHTML(allBody, "gehen"))
		require.NotEmpty(t, vocabularyRowHTML(allBody, "bald"))
	})

	t.Run("all three filters combine with totals and page counts", func(t *testing.T) {
		combined := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?q=ha&state=mature&pos=NOUN", nil, cookies)
		require.Equal(t, http.StatusOK, combined.Code)
		combinedBody := combined.Body.String()
		require.Equal(t, "1 word · Page 1 of 1 · noun · Mature · starting with “ha”", vocabularyFilterHeadingText(combinedBody))
		require.Contains(t, combinedBody, "Showing 1 of 1 word · Page 1 of 1")
		require.NotEmpty(t, vocabularyRowHTML(combinedBody, "haus"))

		fillers := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?q=f&state=not-introduced&pos=NOUN", nil, cookies)
		require.Equal(t, http.StatusOK, fillers.Code)
		fillersBody := fillers.Body.String()
		require.Equal(t, "30 words · Page 1 of 2 · noun · Not yet introduced · starting with “f”", vocabularyFilterHeadingText(fillersBody))
		require.Contains(t, fillersBody, "Showing 1–25 of 30 words · Page 1 of 2")
		require.Equal(t, 25, strings.Count(fillersBody, "data-book-word "))
		require.Regexp(t, `href="/de/corpus/vocabulary\?page=2&amp;pos=NOUN&amp;q=f&amp;rev=[0-9a-f]+&amp;state=not-introduced"`, fillersBody)

		empty := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?q=ha&state=mature&pos=VERB", nil, cookies)
		require.Equal(t, http.StatusOK, empty.Code)
		emptyBody := empty.Body.String()
		require.Equal(t, "0 words · verb · Mature · starting with “ha”", vocabularyFilterHeadingText(emptyBody))
		require.Contains(t, emptyBody, "No words match these filters.")
		require.Contains(t, emptyBody, `href="/de/corpus/vocabulary#vocabulary-results-heading"`)
		require.Contains(t, emptyBody, `>Clear filters</a>`)
		assert.NotContains(t, emptyBody, "data-book-word")
	})

	t.Run("prefix, state, part of speech and two Books combine in one filter", func(t *testing.T) {
		secondBook := seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-filters-second", "Second Filter Book",
			testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
			testutil.CorpusWord{Lemma: "hand", UPOS: "NOUN", Occurrences: 2},
		)
		seedStudyWord(t, ctx, store, owner.ID, "hand", true)
		both := perform(t, h, http.MethodGet,
			"/de/corpus/vocabulary?book="+firstBook+"&book="+secondBook+"&pos=NOUN&q=ha&state=mature", nil, cookies)
		require.Equal(t, http.StatusOK, both.Code)
		body := both.Body.String()
		require.Equal(t, "2 words · Page 1 of 1 · noun · Mature · starting with “ha”", vocabularyFilterHeadingText(body))
		require.Contains(t, body, "Showing 1–2 of 2 words · Page 1 of 1")
		require.Equal(t, 2, strings.Count(body, "data-book-word "))
		haus := vocabularyRowHTML(body, "haus")
		require.NotEmpty(t, haus)
		require.Contains(t, haus, "In selected Books: </span>3<")
		require.Contains(t, haus, "All Books: </span>3<")
		require.Contains(t, haus, "Books: </span>2<")
		hand := vocabularyRowHTML(body, "hand")
		require.NotEmpty(t, hand)
		require.Contains(t, hand, "In selected Books: </span>2<")
		require.Contains(t, hand, "Books: </span>1<")
		require.Contains(t, body, `name="book" value="`+firstBook+`" checked`)
		require.Contains(t, body, `name="book" value="`+secondBook+`" checked`)

		one := perform(t, h, http.MethodGet,
			"/de/corpus/vocabulary?book="+firstBook+"&pos=NOUN&q=ha&state=mature", nil, cookies)
		require.Equal(t, http.StatusOK, one.Code)
		oneBody := one.Body.String()
		require.Equal(t, "1 word · Page 1 of 1 · noun · Mature · starting with “ha”", vocabularyFilterHeadingText(oneBody))
		require.NotEmpty(t, vocabularyRowHTML(oneBody, "haus"))
		assert.Empty(t, vocabularyRowHTML(oneBody, "hand"), "a word only in the other selected Book is absent")
	})

	t.Run("malformed filters return 400 with recovery links keeping other valid filters", func(t *testing.T) {
		state := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=2&q=ha&state=known&pos=NOUN&rev=stale", nil, cookies)
		require.Equal(t, http.StatusBadRequest, state.Code)
		require.Contains(t, state.Body.String(), "That Study state is not available")
		require.Contains(t, state.Body.String(), `href="/de/corpus/vocabulary?pos=NOUN&amp;q=ha">Show all states</a>`)
		assert.NotContains(t, state.Body.String(), "data-book-word")

		pos := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=2&q=ha&state=mature&pos=NOUN&pos=BOGUS&rev=stale", nil, cookies)
		require.Equal(t, http.StatusBadRequest, pos.Code)
		require.Contains(t, pos.Body.String(), "That part of speech is not available")
		require.Contains(t, pos.Body.String(), `href="/de/corpus/vocabulary?q=ha&amp;state=mature">Show all parts of speech</a>`)
		assert.NotContains(t, pos.Body.String(), "data-book-word")

		page := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=abc&q=ha&state=mature&pos=NOUN&rev=stale", nil, cookies)
		require.Equal(t, http.StatusBadRequest, page.Code)
		require.Contains(t, page.Body.String(), "That page is not available")
		require.Contains(t, page.Body.String(), `href="/de/corpus/vocabulary?pos=NOUN&amp;q=ha&amp;state=mature">First page</a>`)
		assert.NotContains(t, page.Body.String(), "data-book-word")
	})
}
