//go:build integration

package webapp

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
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

	t.Run("the retired Book Coming up address opens the same Vocabulary list", func(t *testing.T) {
		vocabularyPage := perform(t, h, http.MethodGet, vocabularyTarget, nil, cookies)
		require.Equal(t, http.StatusOK, vocabularyPage.Code)
		bookPage := perform(t, h, http.MethodGet, bookTarget, nil, cookies)
		require.Equal(t, http.StatusSeeOther, bookPage.Code)
		require.Equal(t, vocabularyTarget, bookPage.Header().Get("Location"))

		vocabularyBody := vocabularyPage.Body.String()
		require.Equal(t, []string{
			browseRowElementID(browseRowKey("NOUN", "beta", "")),
			browseRowElementID(browseRowKey("NOUN", "zeta", "")),
			browseRowElementID(browseRowKey("NOUN", "alpha", "")),
			browseRowElementID(browseRowKey("VERB", "gehen", "")),
		}, vocabularyRenderedRowIDs(vocabularyBody))
		require.Equal(t, []string{"2", "1", "1", "1"}, vocabularyUpcomingMarks(vocabularyBody))
		require.Equal(t, "4 words · Page 1 of 1 · coming up", vocabularyHeadingText(vocabularyBody))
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
		require.Equal(t, "1 word · Page 1 of 1 · coming up · starting with “z”", vocabularyHeadingText(prefixBody))
		require.NotEmpty(t, vocabularyRowHTML(prefixBody, "zeta"))
		assert.Empty(t, vocabularyRowHTML(prefixBody, "beta"))

		state := perform(t, h, http.MethodGet, vocabularyTarget+"&state=mature", nil, cookies)
		require.Equal(t, http.StatusOK, state.Code)
		stateBody := state.Body.String()
		require.Equal(t, "1 word · Page 1 of 1 · coming up · Mature", vocabularyHeadingText(stateBody))
		require.NotEmpty(t, vocabularyRowHTML(stateBody, "beta"))
		assert.Empty(t, vocabularyRowHTML(stateBody, "alpha"))

		pos := perform(t, h, http.MethodGet, vocabularyTarget+"&pos=VERB", nil, cookies)
		require.Equal(t, http.StatusOK, pos.Code)
		posBody := pos.Body.String()
		require.Equal(t, "1 word · Page 1 of 1 · coming up · verb", vocabularyHeadingText(posBody))
		require.NotEmpty(t, vocabularyRowHTML(posBody, "gehen"))
		assert.Empty(t, vocabularyRowHTML(posBody, "beta"))

		combined := perform(t, h, http.MethodGet, vocabularyTarget+"&q=be&state=mature&pos=NOUN", nil, cookies)
		require.Equal(t, http.StatusOK, combined.Code)
		require.Equal(t, "1 word · Page 1 of 1 · coming up · noun · Mature · starting with “be”",
			vocabularyHeadingText(combined.Body.String()))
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
		assert.Equal(t, "3 words · Page 1 of 1 · coming up", vocabularyHeadingText(fresh.Body.String()))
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

func TestVocabularyComingUpPagesBeforePagingAndCarriesTheFilter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-upcoming-paging")
	words := make([]testutil.CorpusWord, 0, 51)
	for i := range 25 {
		words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("early%02d", i), UPOS: "NOUN"})
	}
	for i := range 26 {
		words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("late%02d", i), UPOS: "NOUN"})
	}
	book := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-upcoming-paging", "Coming up paging", words...)
	book.start(t, ctx, store, owner.ID)
	book.anchorAt(t, ctx, store, owner.ID, 25, time.Now().UTC())
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-upcoming-paging")
	upcomingTarget := vocabularyURL("de", vocabularyAddress{Books: []string{book.book.ID}, Upcoming: true})

	first := perform(t, h, http.MethodGet, upcomingTarget, nil, cookies)
	require.Equal(t, http.StatusOK, first.Code)
	body := first.Body.String()
	require.Equal(t, "26 words · Page 1 of 2 · coming up", vocabularyHeadingText(body))
	require.Contains(t, body, "Showing 1–25 of 26 words · Page 1 of 2")
	require.Len(t, vocabularyRenderedRowIDs(body), 25)
	require.Equal(t, 25, strings.Count(body, "data-upcoming>"), "every page 1 row is a kept upcoming word")
	require.NotContains(t, body, "term=early", "no non-upcoming word reaches page 1")
	require.NotEmpty(t, wordRow(body, "late00"))
	require.Empty(t, wordRow(body, "late25"))

	nextMatch := regexp.MustCompile(`<a[^>]*href="([^"]+)"[^>]*>Next</a>`).FindStringSubmatch(body)
	require.Len(t, nextMatch, 2, "the Next link carries the filter")
	next := html.UnescapeString(nextMatch[1])
	nextURL, err := url.Parse(next)
	require.NoError(t, err)
	require.Equal(t, "1", nextURL.Query().Get("upcoming"))
	require.Equal(t, "2", nextURL.Query().Get("page"))
	require.Equal(t, book.book.ID, nextURL.Query().Get("book"))
	require.NotEmpty(t, nextURL.Query().Get("rev"))

	second := perform(t, h, http.MethodGet, next, nil, cookies)
	require.Equal(t, http.StatusOK, second.Code)
	secondBody := second.Body.String()
	require.Contains(t, secondBody, "Showing 26 of 26 words · Page 2 of 2")
	require.Equal(t, "26 words · Page 2 of 2 · coming up", vocabularyHeadingText(secondBody))
	require.Len(t, vocabularyRenderedRowIDs(secondBody), 1)
	require.Equal(t, 1, strings.Count(secondBody, "data-upcoming>"))
	require.NotContains(t, secondBody, "term=early")
	require.NotEmpty(t, wordRow(secondBody, "late25"))
	require.Empty(t, wordRow(secondBody, "late00"))

	prevMatch := regexp.MustCompile(`<a[^>]*href="([^"]+)"[^>]*>Previous</a>`).FindStringSubmatch(secondBody)
	require.Len(t, prevMatch, 2, "the Previous link carries the filter")
	prev, err := url.Parse(html.UnescapeString(prevMatch[1]))
	require.NoError(t, err)
	require.Equal(t, "1", prev.Query().Get("upcoming"))
	require.Equal(t, book.book.ID, prev.Query().Get("book"))
	require.Empty(t, prev.Query().Get("page"), "page 1 is the default address")
	require.NotEmpty(t, prev.Query().Get("rev"))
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
		require.Equal(t, "1 word · Page 1 of 1 · coming up", vocabularyHeadingText(filtered.Body.String()))
	})

	for _, tc := range []struct {
		name         string
		page         string
		upcoming     string
		wantLocation string
	}{
		{
			name:         "no Book",
			page:         "/de/corpus/vocabulary",
			upcoming:     "/de/corpus/vocabulary?upcoming=1&page=2&rev=old",
			wantLocation: "/de/corpus/vocabulary",
		},
		{
			name:         "two Books",
			page:         "/de/corpus/vocabulary?book=" + url.QueryEscape(started.book.ID) + "&book=" + url.QueryEscape(started2.book.ID),
			upcoming:     "/de/corpus/vocabulary?book=" + url.QueryEscape(started.book.ID) + "&book=" + url.QueryEscape(started2.book.ID) + "&q=ha&upcoming=1&page=2&rev=old",
			wantLocation: "/de/corpus/vocabulary?book=" + url.QueryEscape(started.book.ID) + "&book=" + url.QueryEscape(started2.book.ID) + "&q=ha",
		},
		{
			name:         "a Book that is not Started",
			page:         "/de/corpus/vocabulary?book=" + url.QueryEscape(toRead.book.ID),
			upcoming:     "/de/corpus/vocabulary?book=" + url.QueryEscape(toRead.book.ID) + "&upcoming=1&page=2&rev=old",
			wantLocation: "/de/corpus/vocabulary?book=" + url.QueryEscape(toRead.book.ID),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := perform(t, h, http.MethodGet, tc.page, nil, cookies)
			require.Equal(t, http.StatusOK, page.Code)
			assert.NotContains(t, page.Body.String(), `>Coming up</a>`, "the Coming up link is absent")

			filtered := perform(t, h, http.MethodGet, tc.upcoming, nil, cookies)
			require.Equal(t, http.StatusSeeOther, filtered.Code)
			assert.Equal(t, tc.wantLocation, filtered.Header().Get("Location"))
			assert.NotContains(t, filtered.Body.String(), "data-book-word", "the redirect does not render the list")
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
		require.Equal(t, http.StatusSeeOther, filtered.Code)
		assert.Equal(t, target, filtered.Header().Get("Location"))
		assert.NotContains(t, filtered.Body.String(), "data-book-word", "the redirect does not render the list")
	})
}

func TestVocabularyComingUpTurnsOffWhenBooksDontAllowIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-coming-up-turn-off")
	started := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-turn-off-started", "Started Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "weg", UPOS: "NOUN"},
	)
	started.start(t, ctx, store, owner.ID)
	second := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-turn-off-second", "Second Started Book",
		testutil.CorpusWord{Lemma: "lesen", UPOS: "NOUN"})
	second.start(t, ctx, store, owner.ID)
	toRead := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-turn-off-toread", "To Read Book",
		testutil.CorpusWord{Lemma: "schreiben", UPOS: "NOUN"})
	noAnalysis := seedWordList(t, ctx, store, owner.ID, "corpus-vocab-turn-off-noanalysis", "No Analysis Book",
		testutil.CorpusWord{Lemma: "gehen", UPOS: "VERB"})
	noAnalysis.start(t, ctx, store, owner.ID)
	_, err := store.Pool().Exec(ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, owner.ID, noAnalysis.book.ID)
	require.NoError(t, err)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-coming-up-turn-off")
	startedBook := url.QueryEscape(started.book.ID)
	secondBook := url.QueryEscape(second.book.ID)

	for _, tc := range []struct {
		name         string
		target       string
		wantLocation string
	}{
		{
			name:         "no Books selected",
			target:       "/de/corpus/vocabulary?upcoming=1&page=2&rev=old",
			wantLocation: "/de/corpus/vocabulary",
		},
		{
			name:         "two Books selected",
			target:       "/de/corpus/vocabulary?book=" + startedBook + "&book=" + secondBook + "&upcoming=1&page=2&rev=old",
			wantLocation: "/de/corpus/vocabulary?book=" + startedBook + "&book=" + secondBook,
		},
		{
			name:         "one Book not Started",
			target:       "/de/corpus/vocabulary?book=" + url.QueryEscape(toRead.book.ID) + "&upcoming=1&page=2&rev=old",
			wantLocation: "/de/corpus/vocabulary?book=" + url.QueryEscape(toRead.book.ID),
		},
		{
			name:         "Started Book without a current completed analysis",
			target:       "/de/corpus/vocabulary?book=" + url.QueryEscape(noAnalysis.book.ID) + "&upcoming=1",
			wantLocation: "/de/corpus/vocabulary?book=" + url.QueryEscape(noAnalysis.book.ID),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := perform(t, h, http.MethodGet, tc.target, nil, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			require.Equal(t, tc.wantLocation, response.Header().Get("Location"))
			assert.NotContains(t, response.Body.String(), "data-book-word", "the redirect does not render the list")
		})
	}

	t.Run("keeps filters, sort, row and the mark receipt and opens the page with Undo", func(t *testing.T) {
		const notice = "Marked 1 word known."
		batch, err := store.MarkStudyWordsKnown(ctx, owner.ID, "de", []domain.StudyItem{
			domain.WordItem("de", "weg", "NOUN", ""),
		}, domain.StudyKnownMarkRow, time.Now())
		require.NoError(t, err)
		require.Equal(t, 1, batch.Count)
		target := "/de/corpus/vocabulary?" + strings.Join([]string{
			"upcoming=1", "page=2", "rev=old", "state=mature", "sort=lemma",
			"pos=NOUN", "q=ha", "row=NOUN%3Ahaus", "book=" + startedBook,
			"book=" + secondBook, "known_batch=" + url.QueryEscape(batch.ID),
			"message=" + url.QueryEscape(notice), "error=oops",
		}, "&")
		wantLocation := "/de/corpus/vocabulary?book=" + startedBook + "&book=" + secondBook +
			"&error=oops&known_batch=" + batch.ID + "&message=Marked+1+word+known." +
			"&pos=NOUN&q=ha&row=NOUN%3Ahaus&sort=lemma&state=mature"

		response := perform(t, h, http.MethodGet, target, nil, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Equal(t, wantLocation, response.Header().Get("Location"))

		opened := perform(t, h, http.MethodGet, wantLocation, nil, cookies)
		require.Equal(t, http.StatusOK, opened.Code, opened.Body.String())
		body := opened.Body.String()
		assert.Contains(t, body, notice)
		assert.Contains(t, body, `id="vocabulary-known-mark-undo"`)
		assert.Contains(t, body, `action="/study/known-marks/batches/`+batch.ID+`/undo"`)
		assert.Contains(t, body, `>Undo</button>`)

		partial := performWithHeader(t, h, http.MethodGet, target, nil, cookies, "HX-Request-Type", "partial")
		require.Equal(t, http.StatusOK, partial.Code, partial.Body.String())
		require.Equal(t, wantLocation, partial.Header().Get("Hx-Push-Url"), "an enhanced Search pushes the same cleaned address")
		require.Empty(t, partial.Header().Get("Hx-Redirect"))
	})

	t.Run("an enhanced Search swaps the cleaned view in place", func(t *testing.T) {
		target := "/de/corpus/vocabulary?book=" + startedBook + "&book=" + secondBook + "&upcoming=1&page=2&rev=old"
		cleaned := "/de/corpus/vocabulary?book=" + startedBook + "&book=" + secondBook
		response := performWithHeader(t, h, http.MethodGet, target, nil, cookies, "HX-Request-Type", "partial")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.Equal(t, cleaned, response.Header().Get("Hx-Push-Url"))
		require.Empty(t, response.Header().Get("Hx-Redirect"), "enhanced Search stays in place instead of navigating")
		require.Empty(t, response.Header().Get("Location"))
		body := response.Body.String()
		require.Contains(t, body, `id="vocabulary-workflow"`)
		require.Contains(t, body, `id="vocabulary-results-heading"`)
		require.Contains(t, body, "data-book-word")
		require.NotContains(t, body, "coming up", "the cleaned view has Coming up off")
	})

	t.Run("an enhanced Search that clears every filter still swaps the list and its heading focus target", func(t *testing.T) {
		response := performWithHeader(t, h, http.MethodGet, "/de/corpus/vocabulary?upcoming=1&page=2&rev=old", nil, cookies, "HX-Request-Type", "partial")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.Equal(t, "/de/corpus/vocabulary", response.Header().Get("Hx-Push-Url"))
		body := response.Body.String()
		require.Contains(t, body, `id="vocabulary-workflow"`)
		require.Contains(t, body, `id="vocabulary-results-heading"`)
		require.NotEmpty(t, vocabularyRowHTML(body, "haus"))
		require.NotContains(t, body, "data-upcoming")
	})

	t.Run("malformed upcoming still returns 400 for an enhanced Search", func(t *testing.T) {
		response := performWithHeader(t, h, http.MethodGet, "/de/corpus/vocabulary?upcoming=2", nil, cookies, "HX-Request-Type", "partial")
		require.Equal(t, http.StatusBadRequest, response.Code)
		require.Contains(t, response.Body.String(), "The Coming up view is not available")
		require.Empty(t, response.Header().Get("Hx-Push-Url"))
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
		require.Equal(t, "3 words · Page 1 of 1 · coming up", vocabularyHeadingText(body))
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
		assert.Equal(t, 1, strings.Count(body, `name="sort" value="lemma"`),
			"the single filter form carries the dormant sort")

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
