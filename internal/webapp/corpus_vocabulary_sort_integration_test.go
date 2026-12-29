//go:build integration

package webapp

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

func vocabularyRenderedRowIDs(body string) []string {
	matches := regexp.MustCompile(`<tr id="(browse-row-[^"]+)"`).FindAllStringSubmatch(body, -1)
	ids := make([]string, 0, len(matches))
	for _, match := range matches {
		ids = append(ids, match[1])
	}
	return ids
}

func TestVocabularySorts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-sorts")

	bookA := []testutil.CorpusWord{
		{Lemma: "echo", UPOS: "NOUN", Occurrences: 5},
		{Lemma: "beta", UPOS: "NOUN", Occurrences: 4},
		{Lemma: "alpha", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "gamma", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "gamma", UPOS: "VERB", Occurrences: 2},
		{Lemma: "delta", UPOS: "NOUN", LexicalDiscriminator: "a", Occurrences: 1},
		{Lemma: "delta", UPOS: "NOUN", LexicalDiscriminator: "b", Occurrences: 1},
	}
	for i := range 20 {
		bookA = append(bookA, testutil.CorpusWord{Lemma: fmt.Sprintf("filler%02d", i), UPOS: "NOUN", Occurrences: 1})
	}
	bookB := []testutil.CorpusWord{
		{Lemma: "echo", UPOS: "NOUN", Occurrences: 4},
		{Lemma: "beta", UPOS: "NOUN", Occurrences: 4},
		{Lemma: "alpha", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "gamma", UPOS: "NOUN", Occurrences: 1},
	}
	seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-sort-a", "Sort Book A", bookA...)
	seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-sort-b", "Sort Book B", bookB...)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-sorts")

	row := func(upos domain.UPOS, lemma, discriminator string) string {
		return browseRowElementID(browseRowKey(upos, lemma, discriminator))
	}
	fillers := func(from, to int) []string {
		ids := make([]string, 0, to-from)
		for i := from; i < to; i++ {
			ids = append(ids, row("NOUN", fmt.Sprintf("filler%02d", i), ""))
		}
		return ids
	}

	occurrencesPage1 := []string{
		row("NOUN", "echo", ""), row("NOUN", "beta", ""), row("NOUN", "alpha", ""),
		row("NOUN", "gamma", ""), row("VERB", "gamma", ""),
		row("NOUN", "delta", "a"), row("NOUN", "delta", "b"),
	}
	occurrencesPage1 = append(occurrencesPage1, fillers(0, 18)...)
	occurrencesPage2 := fillers(18, 20)

	booksPage1 := []string{
		row("NOUN", "alpha", ""), row("NOUN", "beta", ""),
		row("NOUN", "echo", ""), row("NOUN", "gamma", ""),
		row("NOUN", "delta", "a"), row("NOUN", "delta", "b"),
	}
	booksPage1 = append(booksPage1, fillers(0, 19)...)
	booksPage2 := append(fillers(19, 20), row("VERB", "gamma", ""))

	lemmaPage1 := []string{
		row("NOUN", "alpha", ""), row("NOUN", "beta", ""),
		row("NOUN", "delta", "a"), row("NOUN", "delta", "b"),
		row("NOUN", "echo", ""),
	}
	lemmaPage1 = append(lemmaPage1, fillers(0, 20)...)
	lemmaPage2 := []string{row("NOUN", "gamma", ""), row("VERB", "gamma", "")}

	for _, tc := range []struct {
		name  string
		sort  string
		page1 []string
		page2 []string
	}{
		{name: "most frequent", page1: occurrencesPage1, page2: occurrencesPage2},
		{name: "in most Books", sort: "books", page1: booksPage1, page2: booksPage2},
		{name: "A to Z", sort: "lemma", page1: lemmaPage1, page2: lemmaPage2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := "/de/corpus/vocabulary"
			if tc.sort != "" {
				target += "?sort=" + tc.sort
			}
			first := perform(t, h, http.MethodGet, target, nil, cookies)
			require.Equal(t, http.StatusOK, first.Code)
			require.Equal(t, tc.page1, vocabularyRenderedRowIDs(first.Body.String()))
			require.Contains(t, first.Body.String(), "Showing 1–25 of 27 words · Page 1 of 2")
			nextPattern := `href="/de/corpus/vocabulary\?page=2&amp;rev=[0-9a-f]+`
			if tc.sort != "" {
				nextPattern += `&amp;sort=` + tc.sort
			}
			require.Regexp(t, nextPattern+`"`, first.Body.String(), "paging carries the chosen sort and loaded revision")

			secondTarget := "/de/corpus/vocabulary?page=2"
			if tc.sort != "" {
				secondTarget += "&sort=" + tc.sort
			}
			second := perform(t, h, http.MethodGet, secondTarget, nil, cookies)
			require.Equal(t, http.StatusOK, second.Code)
			require.Equal(t, tc.page2, vocabularyRenderedRowIDs(second.Body.String()))
			require.Contains(t, second.Body.String(), "Showing 26–27 of 27 words · Page 2 of 2")
		})
	}

	t.Run("malformed sort returns 400 with the default-order recovery link", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=2&rev=stale&sort=bogus", nil, cookies)
		require.Equal(t, http.StatusBadRequest, response.Code)
		body := response.Body.String()
		require.Contains(t, body, "That order is not available")
		require.Contains(t, body, `href="/de/corpus/vocabulary"`)
		require.Contains(t, body, `>Show most frequent</a>`)
		require.NotContains(t, body, "data-book-word")
	})
}
