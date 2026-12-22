//go:build integration

package webapp

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func vocabularyUpcomingMarks(body string) []string {
	matches := regexp.MustCompile(`data-upcoming>coming up (\d+)×`).FindAllStringSubmatch(body, -1)
	marks := make([]string, 0, len(matches))
	for _, match := range matches {
		marks = append(marks, match[1])
	}
	return marks
}

func TestVocabularyComingUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-coming-up")
	book := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-coming-up", "Coming up Book",
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "zeta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "alpha", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "gehen", UPOS: "VERB"},
	)
	// An unselected analyzed Book still contributes to the All Books column
	// while the selected Book scopes In selected Books and Coming up.
	seedWordList(t, ctx, store, owner.ID, "corpus-vocab-coming-up-other", "Other Book",
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
	)
	book.start(t, ctx, store, owner.ID)
	seedStudyWord(t, ctx, store, owner.ID, "beta", true)
	seedStudyWord(t, ctx, store, owner.ID, "alpha", false)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-coming-up")
	vocabularyTarget := "/de/corpus/vocabulary?book=" + url.QueryEscape(book.book.ID) + "&upcoming=1"
	bookTarget := bookDetailURL(book.book.ID) + "?upcoming=1"

	t.Run("same words, counts and order as the Book word list Coming up filter", func(t *testing.T) {
		vocabularyPage := perform(t, h, http.MethodGet, vocabularyTarget, nil, cookies)
		require.Equal(t, http.StatusOK, vocabularyPage.Code)
		bookPage := perform(t, h, http.MethodGet, bookTarget, nil, cookies)
		require.Equal(t, http.StatusOK, bookPage.Code)

		vocabularyBody := vocabularyPage.Body.String()
		bookBody := bookPage.Body.String()
		require.Equal(t, vocabularyRenderedRowIDs(bookBody), vocabularyRenderedRowIDs(vocabularyBody),
			"the Vocabulary list keeps the Book word list's Coming up order")
		require.Equal(t, vocabularyUpcomingMarks(bookBody), vocabularyUpcomingMarks(vocabularyBody),
			"each row shows the same coming up count")
		require.Equal(t, []string{
			browseRowElementID(browseRowKey("NOUN", "beta", "")),
			browseRowElementID(browseRowKey("NOUN", "zeta", "")),
			browseRowElementID(browseRowKey("NOUN", "alpha", "")),
			browseRowElementID(browseRowKey("VERB", "gehen", "")),
		}, vocabularyRenderedRowIDs(vocabularyBody))
		require.Equal(t, []string{"2", "1", "1", "1"}, vocabularyUpcomingMarks(vocabularyBody))
		require.Contains(t, vocabularyBody, "4 words in your German books · coming up")
		require.Contains(t, vocabularyBody, `<th scope="col" role="columnheader" class="book-words__number">In selected Books</th>`)
		betaRow := vocabularyRowHTML(vocabularyBody, "beta")
		require.Contains(t, betaRow, `<small data-upcoming>coming up 2×</small>`)
		require.Contains(t, betaRow, "In selected Books: </span>2<")
		require.Contains(t, betaRow, "All Books: </span>7<")
		require.Contains(t, betaRow, "Books: </span>1<")
		require.Contains(t, vocabularyRowHTML(vocabularyBody, "zeta"), `<small data-upcoming>coming up 1×</small>`)
	})

	t.Run("lemma, state and part-of-speech filters combine with Coming up", func(t *testing.T) {
		prefix := perform(t, h, http.MethodGet, vocabularyTarget+"&q=z", nil, cookies)
		require.Equal(t, http.StatusOK, prefix.Code)
		prefixBody := prefix.Body.String()
		require.Equal(t, "1 word in your German books · coming up · starting with “z”", vocabularyFilterHeadingText(prefixBody))
		require.NotEmpty(t, vocabularyRowHTML(prefixBody, "zeta"))
		assert.Empty(t, vocabularyRowHTML(prefixBody, "beta"))

		state := perform(t, h, http.MethodGet, vocabularyTarget+"&state=mature", nil, cookies)
		require.Equal(t, http.StatusOK, state.Code)
		stateBody := state.Body.String()
		require.Equal(t, "1 word in your German books · coming up · Mature", vocabularyFilterHeadingText(stateBody))
		require.NotEmpty(t, vocabularyRowHTML(stateBody, "beta"))
		assert.Empty(t, vocabularyRowHTML(stateBody, "alpha"))

		pos := perform(t, h, http.MethodGet, vocabularyTarget+"&pos=VERB", nil, cookies)
		require.Equal(t, http.StatusOK, pos.Code)
		posBody := pos.Body.String()
		require.Equal(t, "1 word in your German books · coming up · verb", vocabularyFilterHeadingText(posBody))
		require.NotEmpty(t, vocabularyRowHTML(posBody, "gehen"))
		assert.Empty(t, vocabularyRowHTML(posBody, "beta"))

		combined := perform(t, h, http.MethodGet, vocabularyTarget+"&q=be&state=mature&pos=NOUN", nil, cookies)
		require.Equal(t, http.StatusOK, combined.Code)
		require.Equal(t, "1 word in your German books · coming up · noun · Mature · starting with “be”",
			vocabularyFilterHeadingText(combined.Body.String()))
		require.NotEmpty(t, vocabularyRowHTML(combined.Body.String(), "beta"))
	})

	t.Run("no matches uses the Book word list Coming up message", func(t *testing.T) {
		none := perform(t, h, http.MethodGet, vocabularyTarget+"&q=zzz", nil, cookies)
		require.Equal(t, http.StatusOK, none.Code)
		body := none.Body.String()
		require.Contains(t, body, "No words coming up in this Book match these filters.")
		require.Contains(t, body, `class="empty-state"`)
		require.Contains(t, body, `href="/de/corpus/vocabulary?book=`+url.QueryEscape(book.book.ID)+`"`)
		require.Contains(t, body, `>Clear filters</a>`)
		require.NotContains(t, body, "data-book-word")
	})

	t.Run("a page loaded before the Reading position moved gets 409 and keeps Coming up on refresh", func(t *testing.T) {
		initial := perform(t, h, http.MethodGet, vocabularyTarget, nil, cookies)
		require.Equal(t, http.StatusOK, initial.Code)
		revMatch := regexp.MustCompile(`rev=([0-9a-f]+)`).FindStringSubmatch(initial.Body.String())
		require.Len(t, revMatch, 2, "the list carries its evidence revision")
		oldRev := revMatch[1]

		book.anchorAt(t, ctx, store, owner.ID, 2, time.Now().UTC())
		fresh := perform(t, h, http.MethodGet, vocabularyTarget, nil, cookies)
		require.Equal(t, http.StatusOK, fresh.Code)
		assert.Contains(t, fresh.Body.String(), "3 words in your German books · coming up")
		assert.Empty(t, vocabularyRowHTML(fresh.Body.String(), "beta"))

		stale := perform(t, h, http.MethodGet, vocabularyTarget+"&rev="+oldRev, nil, cookies)
		assert.Equal(t, http.StatusConflict, stale.Code)
		assert.Contains(t, stale.Body.String(), "Current evidence changed")
		refreshMatch := regexp.MustCompile(`class="button" href="([^"]+)">Refresh words`).FindStringSubmatch(stale.Body.String())
		require.Len(t, refreshMatch, 2)
		refresh, err := url.Parse(html.UnescapeString(refreshMatch[1]))
		require.NoError(t, err)
		assert.Equal(t, "1", refresh.Query().Get("upcoming"), "Refresh words keeps Coming up")
		assert.Equal(t, book.book.ID, refresh.Query().Get("book"))
		assert.Empty(t, refresh.Query().Get("rev"))
	})
}

func TestVocabularyComingUpOffer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-coming-up-offer")
	started := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-offer-started", "Started Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"})
	started.start(t, ctx, store, owner.ID)
	started2 := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-offer-started-2", "Second Started Book",
		testutil.CorpusWord{Lemma: "weg", UPOS: "NOUN"})
	started2.start(t, ctx, store, owner.ID)
	toRead := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-offer-toread", "To Read Book",
		testutil.CorpusWord{Lemma: "lesen", UPOS: "NOUN"})
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-coming-up-offer")

	t.Run("offered with exactly one Started analyzed Book", func(t *testing.T) {
		page := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book="+url.QueryEscape(started.book.ID), nil, cookies)
		require.Equal(t, http.StatusOK, page.Code)
		body := page.Body.String()
		require.Contains(t, body, `>Coming up</a>`)
		require.Contains(t, body, `href="/de/corpus/vocabulary?book=`+url.QueryEscape(started.book.ID)+`&amp;upcoming=1"`)
		filtered := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book="+url.QueryEscape(started.book.ID)+"&upcoming=1", nil, cookies)
		require.Equal(t, http.StatusOK, filtered.Code)
		require.Contains(t, filtered.Body.String(), `aria-current="true"`)
		require.Contains(t, filtered.Body.String(), "1 word in your German books · coming up")
	})

	sortedBooks := []string{started.book.ID, started2.book.ID}
	slices.Sort(sortedBooks)
	for _, tc := range []struct {
		name     string
		page     string
		upcoming string
		wantHref string
	}{
		{
			name:     "no Book",
			page:     "/de/corpus/vocabulary",
			upcoming: "/de/corpus/vocabulary?upcoming=1&page=2&rev=old",
			wantHref: `href="/de/corpus/vocabulary">Show all words</a>`,
		},
		{
			name:     "two Books",
			page:     "/de/corpus/vocabulary?book=" + url.QueryEscape(started.book.ID) + "&book=" + url.QueryEscape(started2.book.ID),
			upcoming: "/de/corpus/vocabulary?book=" + url.QueryEscape(started.book.ID) + "&book=" + url.QueryEscape(started2.book.ID) + "&q=ha&upcoming=1&page=2&rev=old",
			wantHref: `href="/de/corpus/vocabulary?book=` + url.QueryEscape(sortedBooks[0]) + `&amp;book=` + url.QueryEscape(sortedBooks[1]) + `&amp;q=ha">Show all words</a>`,
		},
		{
			name:     "a Book that is not Started",
			page:     "/de/corpus/vocabulary?book=" + url.QueryEscape(toRead.book.ID),
			upcoming: "/de/corpus/vocabulary?book=" + url.QueryEscape(toRead.book.ID) + "&upcoming=1&page=2&rev=old",
			wantHref: `href="/de/corpus/vocabulary?book=` + url.QueryEscape(toRead.book.ID) + `">Show all words</a>`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := perform(t, h, http.MethodGet, tc.page, nil, cookies)
			require.Equal(t, http.StatusOK, page.Code)
			assert.NotContains(t, page.Body.String(), `>Coming up</a>`, "the Coming up link is absent")

			filtered := perform(t, h, http.MethodGet, tc.upcoming, nil, cookies)
			require.Equal(t, http.StatusBadRequest, filtered.Code)
			body := filtered.Body.String()
			assert.Contains(t, body, "The Coming up view is not available")
			assert.Contains(t, body, tc.wantHref)
			assert.NotContains(t, body, "data-book-word")
			assert.NotContains(t, body, `id="vocabulary-results-heading"`)
		})
	}

	t.Run("a Started Book without a current completed analysis is not offered", func(t *testing.T) {
		noAnalysis := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-offer-noanalysis", "No Analysis Book",
			testutil.CorpusWord{Lemma: "schreiben", UPOS: "NOUN"})
		noAnalysis.start(t, ctx, store, owner.ID)
		_, err := store.Pool().Exec(ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, owner.ID, noAnalysis.book.ID)
		require.NoError(t, err)
		target := "/de/corpus/vocabulary?book=" + url.QueryEscape(noAnalysis.book.ID)
		page := perform(t, h, http.MethodGet, target, nil, cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.NotContains(t, page.Body.String(), `>Coming up</a>`)
		filtered := perform(t, h, http.MethodGet, target+"&upcoming=1", nil, cookies)
		require.Equal(t, http.StatusBadRequest, filtered.Code)
		assert.Contains(t, filtered.Body.String(), "The Coming up view is not available")
		assert.Contains(t, filtered.Body.String(), `href="/de/corpus/vocabulary?book=`+url.QueryEscape(noAnalysis.book.ID)+`">Show all words</a>`)
	})
}

func TestVocabularyComingUpReplacesSort(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-coming-up-sort")
	book := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-coming-up-sort", "Coming up sort",
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "alpha", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "zeta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "zeta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "zeta", UPOS: "NOUN"},
	)
	book.start(t, ctx, store, owner.ID)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-coming-up-sort")
	bookQuery := "book=" + url.QueryEscape(book.book.ID)

	t.Run("sort=lemma with upcoming=1 keeps Coming up order and omits sort from links", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+bookQuery+"&sort=lemma&upcoming=1", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		require.Equal(t, []string{
			browseRowElementID(browseRowKey("NOUN", "zeta", "")),
			browseRowElementID(browseRowKey("NOUN", "beta", "")),
			browseRowElementID(browseRowKey("NOUN", "alpha", "")),
		}, vocabularyRenderedRowIDs(body), "Coming up order by count then first occurrence wins over A–Z")
		require.Equal(t, []string{"3", "1", "1"}, vocabularyUpcomingMarks(body))
		require.Contains(t, body, "3 words in your German books · coming up")
		require.NotContains(t, body, `aria-label="Sort words"`, "sort links are hidden while Coming up is on")
		link := vocabularyAnchorForLabel(t, body, "Coming up")
		require.Contains(t, link, `aria-current="true"`)
		require.Contains(t, link, `href="/de/corpus/vocabulary?`+strings.ReplaceAll(bookQuery, "&", "&amp;")+`&amp;sort=lemma"`, "turning it off restores the chosen sort")
		backMatch := regexp.MustCompile(`name="back" value="([^"]+)"`).FindStringSubmatch(body)
		require.Len(t, backMatch, 2)
		require.NotContains(t, backMatch[1], "sort=", "links that keep Coming up omit sort")
		require.Contains(t, backMatch[1], "upcoming=1")
	})

	t.Run("turning Coming up on carries the chosen sort and turning it off restores it", func(t *testing.T) {
		page := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+bookQuery+"&sort=lemma", nil, cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		on := vocabularyAnchorForLabel(t, page.Body.String(), "Coming up")
		require.Contains(t, on, `href="/de/corpus/vocabulary?`+strings.ReplaceAll(bookQuery, "&", "&amp;")+`&amp;sort=lemma&amp;upcoming=1"`,
			"the toggle-on link carries the chosen sort")

		filtered := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+bookQuery+"&sort=lemma&upcoming=1", nil, cookies)
		require.Equal(t, http.StatusOK, filtered.Code, filtered.Body.String())
		body := filtered.Body.String()
		require.Equal(t, []string{
			browseRowElementID(browseRowKey("NOUN", "zeta", "")),
			browseRowElementID(browseRowKey("NOUN", "beta", "")),
			browseRowElementID(browseRowKey("NOUN", "alpha", "")),
		}, vocabularyRenderedRowIDs(body), "Coming up order still wins over the dormant sort")
		require.NotContains(t, body, `aria-label="Sort words"`)
		off := vocabularyAnchorForLabel(t, body, "Coming up")
		require.Contains(t, off, `href="/de/corpus/vocabulary?`+strings.ReplaceAll(bookQuery, "&", "&amp;")+`&amp;sort=lemma"`,
			"turning it off restores the chosen sort")
		assert.GreaterOrEqual(t, strings.Count(body, `name="sort" value="lemma"`), 2,
			"the filter form and Book selector carry the dormant sort")

		empty := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+bookQuery+"&q=zzz&sort=lemma&upcoming=1", nil, cookies)
		require.Equal(t, http.StatusOK, empty.Code, empty.Body.String())
		assert.Contains(t, empty.Body.String(), `href="/de/corpus/vocabulary?`+strings.ReplaceAll(bookQuery, "&", "&amp;")+`&amp;sort=lemma"`,
			"Clear filters keeps the dormant sort")
		assert.Contains(t, empty.Body.String(), `>Clear filters</a>`)
	})

	t.Run("malformed sort still returns 400 with the default-order recovery link keeping upcoming", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+bookQuery+"&sort=bogus&upcoming=1&page=2&rev=stale", nil, cookies)
		require.Equal(t, http.StatusBadRequest, response.Code)
		body := response.Body.String()
		require.Contains(t, body, "That order is not available")
		require.Contains(t, body, `href="/de/corpus/vocabulary?`+strings.ReplaceAll(bookQuery, "&", "&amp;")+`&amp;upcoming=1">Show most frequent</a>`)
		require.NotContains(t, body, "data-book-word")
	})
}
