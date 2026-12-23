//go:build integration

package webapp

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func bookSummaryCard(t *testing.T, body string) string {
	t.Helper()
	_, card, found := strings.Cut(body, `id="vocabulary-workflow"`)
	require.True(t, found, "Words in this book card is rendered")
	card, _, found = strings.Cut(card, `</section>`)
	require.True(t, found, "Words in this book card closes")
	return card
}

func summaryPreviewRows(t *testing.T, card string) []string {
	t.Helper()
	var rows []string
	for _, part := range strings.Split(card, `<li class="book-words__preview-row"`)[1:] {
		row, _, ok := strings.Cut(part, `</li>`)
		require.True(t, ok, "preview row closes")
		rows = append(rows, row)
	}
	return rows
}

var previewLemmaPattern = regexp.MustCompile(`class="vocabulary-lemma-link" href="([^"]+)">([^<]+)</a>`)

func previewLemma(t *testing.T, row string) (href, lemma string) {
	t.Helper()
	match := previewLemmaPattern.FindStringSubmatch(row)
	require.Len(t, match, 3, "preview row has a word link")
	return html.UnescapeString(match[1]), match[2]
}

func vocabularyListLemmas(body string) []string {
	pattern := regexp.MustCompile(`class="vocabulary-lemma-link" href="[^"]+">([^<]+)</a>`)
	matches := pattern.FindAllStringSubmatch(body, -1)
	lemmas := make([]string, 0, len(matches))
	for _, match := range matches {
		lemmas = append(lemmas, match[1])
	}
	return lemmas
}

func TestBookDetailWordSummary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	words := make([]testutil.CorpusWord, 0, 12)
	for i := range 12 {
		words = append(words, testutil.CorpusWord{
			Lemma: fmt.Sprintf("wort%02d", i), UPOS: "NOUN", Occurrences: 12 - i,
		})
	}
	t.Run("shows the first ten Not yet introduced words of the Vocabulary list in order", func(t *testing.T) {
		store := openWebappIntegrationStore(t, ctx)
		owner := createUpcomingAccount(t, ctx, store, "summary-many")
		require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
		bookID := seedVocabularyBook(t, ctx, store, "de", owner.ID, "summary-many", "Summary many", words...)
		h, cookies := newVocabularyWebapp(t, store, "summary-many")
		response := perform(t, h, http.MethodGet, bookDetailURL(bookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		body := response.Body.String()
		card := bookSummaryCard(t, body)
		assert.NotContains(t, card, "<form", "the summary card has no form")
		assert.Contains(t, body, "Words in this book")
		assert.Contains(t, card, `<p class="book-words__lede numeric" data-lemma-count>12 lemmas</p>`)
		assert.Contains(t, card, `<a href="/de/corpus/vocabulary?book=`+bookID+`&amp;state=not-introduced">Not yet introduced, 12 words</a>`)
		assert.Contains(t, card, `href="/de/corpus/vocabulary?book=`+bookID+`">Browse all words</a>`)

		rows := summaryPreviewRows(t, card)
		require.Len(t, rows, 10, "the preview is limited to ten words")
		preview := make([]string, 0, len(rows))
		for _, row := range rows {
			_, lemma := previewLemma(t, row)
			preview = append(preview, lemma)
			assert.Contains(t, row, `class="book-word__pos-chip"`)
			assert.Contains(t, row, "in this book")
		}
		assert.Equal(t, "Wort00", preview[0])
		assert.Equal(t, "Wort09", preview[9])
		assert.Contains(t, rows[0], "12× in this book")

		countLink := regexp.MustCompile(`href="([^"]+)">Not yet introduced, 12 words</a>`).FindStringSubmatch(card)
		require.Len(t, countLink, 2)
		list := perform(t, h, http.MethodGet, html.UnescapeString(countLink[1]), nil, cookies)
		require.Equal(t, http.StatusOK, list.Code, list.Body.String())
		vocabularyLemmas := vocabularyListLemmas(list.Body.String())
		require.Len(t, vocabularyLemmas, 12, "the Vocabulary list holds every Not yet introduced word")
		assert.Equal(t, vocabularyLemmas[:10], preview, "preview is the first ten rows of the Vocabulary list in order")

		href, _ := previewLemma(t, rows[0])
		parsed, err := url.Parse(href)
		require.NoError(t, err)
		query := parsed.Query()
		assert.Equal(t, "/de/corpus/concordance", parsed.Path)
		assert.Equal(t, "lemma", query.Get("as"))
		assert.Equal(t, "wort00", query.Get("term"))
		assert.Equal(t, "NOUN", query.Get("upos"))
		assert.Equal(t, "1", query.Get("from_vocabulary"))
		assert.Equal(t, []string{bookID}, query["from_books"])
		assert.Equal(t, "not-introduced", query.Get("from_state"))
		assert.Equal(t, "NOUN:wort00", query.Get("from_row"))
		assert.NotEmpty(t, query.Get("from_rev"))
	})

	t.Run("shows every word when the Book has fewer than ten", func(t *testing.T) {
		store := openWebappIntegrationStore(t, ctx)
		owner := createUpcomingAccount(t, ctx, store, "summary-few")
		require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
		bookID := seedVocabularyBook(t, ctx, store, "de", owner.ID, "summary-few", "Summary few",
			testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
			testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2},
			testutil.CorpusWord{Lemma: "lesen", UPOS: "VERB", Occurrences: 1},
		)
		h, cookies := newVocabularyWebapp(t, store, "summary-few")
		response := perform(t, h, http.MethodGet, bookDetailURL(bookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		card := bookSummaryCard(t, response.Body.String())
		rows := summaryPreviewRows(t, card)
		require.Len(t, rows, 3)
		for _, want := range []string{"Haus", "Buch", "lesen"} {
			found := false
			for _, row := range rows {
				if _, lemma := previewLemma(t, row); lemma == want {
					found = true
				}
			}
			assert.True(t, found, want)
		}
		assert.NotContains(t, card, "<form")
	})
}

func TestBookDetailWordSummaryStates(t *testing.T) {
	t.Parallel()

	t.Run("no completed analysis shows the present message with no counts or links", func(t *testing.T) {
		h, cookies, _, store := readingFixtureSession(t)
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioNoAnalysis))
		response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		card := bookSummaryCard(t, response.Body.String())
		assert.Contains(t, card, "This Book has no current completed analysis")
		assert.NotContains(t, card, "data-lemma-count")
		assert.NotContains(t, card, "data-book-word-preview")
		assert.NotContains(t, card, "/de/corpus/vocabulary?book=")
		assert.NotContains(t, card, "Coming up")
	})

	t.Run("no completed analysis outranks a failed or timed-out read", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			stub    func(*fixtures.Store) vocabularyStubStore
			timeout time.Duration
		}{
			{name: "failed read", stub: func(base *fixtures.Store) vocabularyStubStore {
				return vocabularyStubStore{Store: base, err: errors.New("database unavailable")}
			}},
			{name: "timed out read", stub: func(base *fixtures.Store) vocabularyStubStore {
				return vocabularyStubStore{Store: base, wait: true}
			}, timeout: 50 * time.Millisecond},
		} {
			t.Run(tc.name, func(t *testing.T) {
				base := fixtures.NewStore()
				require.NoError(t, base.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioNoAnalysis))
				stub := tc.stub(base)
				h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), tc.timeout)
				response := perform(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
				require.Equal(t, http.StatusOK, response.Code)
				body := response.Body.String()
				assert.Contains(t, body, `id="book-detail-analysis"`, "the rest of the page renders")
				card := bookSummaryCard(t, body)
				assert.Contains(t, card, "This Book has no current completed analysis")
				assert.NotContains(t, card, "Words could not be loaded")
				assert.NotContains(t, card, `href="/books/fixture-book">Try again</a>`)
				assert.NotContains(t, card, "data-lemma-count")
				assert.NotContains(t, card, "data-book-word-preview")
				assert.NotContains(t, card, "/de/corpus/vocabulary?book=")
				assert.NotContains(t, card, "Coming up")
			})
		}
	})

	t.Run("counts updating shows its message, Refresh status and Browse all words only", func(t *testing.T) {
		h, cookies, _, store := readingFixtureSession(t)
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioCountsUpdating))
		response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, `id="book-detail-analysis"`, "the rest of the page renders")
		card := bookSummaryCard(t, body)
		assert.Contains(t, card, `id="vocabulary-counts-status"`)
		assert.Contains(t, card, "Updating vocabulary counts.")
		assert.Contains(t, card, `href="/books/fixture-book">Refresh status</a>`)
		assert.Contains(t, card, `href="/de/corpus/vocabulary?book=fixture-book">Browse all words</a>`)
		assert.NotContains(t, card, "data-lemma-count")
		assert.NotContains(t, card, "data-book-word-preview")
		assert.NotContains(t, card, "upcoming=1")
	})

	t.Run("counts unavailable shows its message, Refresh status and Browse all words only", func(t *testing.T) {
		h, cookies, _, store := readingFixtureSession(t)
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioCountsUnavailable))
		response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		card := bookSummaryCard(t, response.Body.String())
		assert.Contains(t, card, `id="vocabulary-counts-status"`)
		assert.Contains(t, card, "Vocabulary counts unavailable.")
		assert.Contains(t, card, `href="/books/fixture-book">Refresh status</a>`)
		assert.Contains(t, card, `href="/de/corpus/vocabulary?book=fixture-book">Browse all words</a>`)
		assert.NotContains(t, card, "data-lemma-count")
		assert.NotContains(t, card, "data-book-word-preview")
		assert.NotContains(t, card, "upcoming=1")
	})

	t.Run("an analyzed Book with no words says so with no counts or links", func(t *testing.T) {
		h, cookies, _, store := readingFixtureSession(t)
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioNoVocabulary))
		response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		card := bookSummaryCard(t, response.Body.String())
		assert.Contains(t, card, "This Book has no words to list.")
		assert.NotContains(t, card, "data-lemma-count")
		assert.NotContains(t, card, "/de/corpus/vocabulary?book=")
		assert.NotContains(t, card, "data-book-word-preview")
	})

	t.Run("no Not yet introduced words keeps the counts and links and replaces the preview", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, page: domain.VocabularyBrowsePage{
			Books:         []domain.VocabularyBrowseBook{{ID: fixtures.BookID, Title: "Der lange Weg nach Hause", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
			AnalyzedBooks: 1, Total: 1, ScopedInventoryTotal: 1,
			StudyStateCounts: map[domain.VocabularyStudyState]int64{
				domain.VocabularyStudyNotIntroduced: 0,
				domain.VocabularyStudyInStudy:       1,
				domain.VocabularyStudyMature:        0,
				domain.VocabularyStudyMarkedKnown:   0,
				domain.VocabularyStudyDiscarded:     0,
			},
		}}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		card := bookSummaryCard(t, response.Body.String())
		assert.Contains(t, card, "No words left to introduce in this Book.")
		assert.Contains(t, card, `<p class="book-words__lede numeric" data-lemma-count>1 lemmas</p>`)
		assert.Contains(t, card, `<a href="/de/corpus/vocabulary?book=fixture-book&amp;state=in-study">In study, 1 word</a>`)
		assert.Contains(t, card, `href="/de/corpus/vocabulary?book=fixture-book">Browse all words</a>`)
		assert.Contains(t, card, `href="/de/corpus/vocabulary?book=fixture-book&amp;upcoming=1">Coming up</a>`)
		assert.NotContains(t, card, "data-book-word-preview")
	})

	t.Run("failed read returns 200 with the rest of the page and a Try again link", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, err: errors.New("database unavailable")}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, `id="book-detail-analysis"`, "the rest of the page renders")
		card := bookSummaryCard(t, body)
		assert.Contains(t, card, "Words could not be loaded")
		assert.Contains(t, card, `href="/books/fixture-book">Try again</a>`)
		assert.NotContains(t, card, "Your search was not applied")
		assert.NotContains(t, card, "Clear search")
		assert.NotContains(t, card, "<form")
		assert.NotContains(t, card, "data-lemma-count")
		assert.NotContains(t, card, "data-book-word-preview")
	})

	t.Run("timed out read returns 200 with the same card copy", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, wait: true}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 50*time.Millisecond)
		response := perform(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, `id="book-detail-analysis"`)
		card := bookSummaryCard(t, body)
		assert.Contains(t, card, "Words could not be loaded")
		assert.Contains(t, card, `href="/books/fixture-book">Try again</a>`)
	})
}

func TestBookDetailComingUpLink(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "detail-coming-up")
	started := seedWordList(t, ctx, store, owner.ID, "detail-coming-up-started", "Coming up started",
		testutil.CorpusWord{Lemma: "gehen", UPOS: "VERB", Occurrences: 1})
	started.start(t, ctx, store, owner.ID)
	toRead := seedWordList(t, ctx, store, owner.ID, "detail-coming-up-toread", "Coming up to read",
		testutil.CorpusWord{Lemma: "lesen", UPOS: "VERB", Occurrences: 1})
	noAnalysis := seedWordList(t, ctx, store, owner.ID, "detail-coming-up-noanalysis", "Coming up no analysis",
		testutil.CorpusWord{Lemma: "schreiben", UPOS: "VERB", Occurrences: 1})
	noAnalysis.start(t, ctx, store, owner.ID)
	_, err := store.Pool().Exec(ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, owner.ID, noAnalysis.book.ID)
	require.NoError(t, err)
	h, cookies := newUpcomingWebapp(t, store, "detail-coming-up")

	startedResponse := perform(t, h, http.MethodGet, bookDetailURL(started.book.ID), nil, cookies)
	require.Equal(t, http.StatusOK, startedResponse.Code)
	startedCard := bookSummaryCard(t, startedResponse.Body.String())
	assert.Contains(t, startedCard, `href="/de/corpus/vocabulary?book=`+started.book.ID+`&amp;upcoming=1">Coming up</a>`)

	toReadResponse := perform(t, h, http.MethodGet, bookDetailURL(toRead.book.ID), nil, cookies)
	require.Equal(t, http.StatusOK, toReadResponse.Code)
	toReadCard := bookSummaryCard(t, toReadResponse.Body.String())
	assert.NotContains(t, toReadCard, `>Coming up</a>`)
	assert.NotContains(t, toReadCard, "upcoming=1")

	noAnalysisResponse := perform(t, h, http.MethodGet, bookDetailURL(noAnalysis.book.ID), nil, cookies)
	require.Equal(t, http.StatusOK, noAnalysisResponse.Code)
	noAnalysisBody := noAnalysisResponse.Body.String()
	assert.Contains(t, bookSummaryCard(t, noAnalysisBody), "no current completed analysis")
	assert.NotContains(t, noAnalysisBody, `>Coming up</a>`)
	assert.NotContains(t, noAnalysisBody, "upcoming=1")
}

func TestBookDetailWordAddressesRedirect(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	alice := createUpcomingAccount(t, ctx, store, "redirect-alice")
	bob := createUpcomingAccount(t, ctx, store, "redirect-bob")
	require.NoError(t, store.SetActiveStudyLanguage(ctx, alice.ID, "de"))
	aliceBook := seedVocabularyBook(t, ctx, store, "de", alice.ID, "redirect-alice", "Redirect Alice",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	bobBook := seedVocabularyBook(t, ctx, store, "de", bob.ID, "redirect-bob", "Redirect Bob",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	h, cookies := newUpcomingWebapp(t, store, "redirect-alice")
	expected := func(values url.Values) string {
		return "/de/corpus/vocabulary?" + values.Encode()
	}

	for _, tc := range []struct {
		raw  string
		want url.Values
	}{
		{raw: "?q=ha", want: url.Values{"book": {aliceBook}, "q": {"ha"}}},
		{raw: "?state=mature", want: url.Values{"book": {aliceBook}, "state": {"mature"}}},
		{raw: "?upcoming=1", want: url.Values{"book": {aliceBook}, "upcoming": {"1"}}},
		{raw: "?page=2", want: url.Values{"book": {aliceBook}}},
		{raw: "?rev=r1", want: url.Values{"book": {aliceBook}}},
		{raw: "?row=NOUN%3Ahaus", want: url.Values{"book": {aliceBook}}},
		{raw: "?q=", want: url.Values{"book": {aliceBook}, "q": {""}}},
		{raw: "?state=", want: url.Values{"book": {aliceBook}, "state": {""}}},
		{raw: "?upcoming=", want: url.Values{"book": {aliceBook}, "upcoming": {""}}},
		{raw: "?page=", want: url.Values{"book": {aliceBook}}},
		{raw: "?rev=", want: url.Values{"book": {aliceBook}}},
		{raw: "?row=", want: url.Values{"book": {aliceBook}}},
		{raw: "?state=known&q=ha", want: url.Values{"book": {aliceBook}, "q": {"ha"}, "state": {"known"}}},
		{
			raw:  "?q=&q=ha&state=&state=known&upcoming=&upcoming=0&page=2&rev=r1&row=NOUN%3Ahaus&lookups=3&highlights=2&reading_days=1&message=Saved&known_batch=batch&error=bad",
			want: url.Values{"book": {aliceBook}, "q": {"", "ha"}, "state": {"", "known"}, "upcoming": {"", "0"}},
		},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			response := perform(t, h, http.MethodGet, bookDetailURL(aliceBook)+tc.raw, nil, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
			assert.Equal(t, expected(tc.want), response.Header().Get("Location"))
		})
	}

	t.Run("malformed encodings still redirect and keep raw pass-through values", func(t *testing.T) {
		for _, tc := range []struct {
			raw  string
			want string
		}{
			{raw: "?state=%ZZ", want: "/de/corpus/vocabulary?book=" + aliceBook + "&state=%ZZ"},
			{raw: "?state=%ZZ&page=2", want: "/de/corpus/vocabulary?book=" + aliceBook + "&state=%ZZ"},
			{raw: "?page=2&state=%ZZ", want: "/de/corpus/vocabulary?book=" + aliceBook + "&state=%ZZ"},
			{raw: "?q=%ZZ&page=2", want: "/de/corpus/vocabulary?book=" + aliceBook + "&q=%ZZ"},
			{raw: "?upcoming=%ZZ", want: "/de/corpus/vocabulary?book=" + aliceBook + "&upcoming=%ZZ"},
			{raw: "?page=%ZZ", want: "/de/corpus/vocabulary?book=" + aliceBook},
			{raw: "?state=known&q=%ZZ&page=2", want: "/de/corpus/vocabulary?book=" + aliceBook + "&state=known&q=%ZZ"},
		} {
			response := perform(t, h, http.MethodGet, bookDetailURL(aliceBook)+tc.raw, nil, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.raw)
			assert.Equal(t, tc.want, response.Header().Get("Location"), tc.raw)
		}
	})

	t.Run("Vocabulary explains a malformed state carried from Book detail", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, bookDetailURL(aliceBook)+"?state=%ZZ&page=2", nil, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		followed := perform(t, h, http.MethodGet, response.Header().Get("Location"), nil, cookies)
		require.Equal(t, http.StatusBadRequest, followed.Code)
		body := followed.Body.String()
		assert.Contains(t, body, "That Study state is not available")
		assert.Contains(t, body, "No results were substituted")
	})

	t.Run("an unknown Book is not found", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/books/missing?q=ha", nil, cookies)
		assert.Equal(t, http.StatusNotFound, response.Code)
	})
	t.Run("another learner's Book is not found", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, bookDetailURL(bobBook)+"?q=ha", nil, cookies)
		assert.Equal(t, http.StatusNotFound, response.Code)
		assert.Empty(t, response.Header().Get("Location"))
	})
	t.Run("a Book without a language ignores the old parameters and shows no card", func(t *testing.T) {
		book, err := store.CreateBook(ctx, domain.Book{OwnerID: alice.ID, Title: "No word-list language", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
		require.NoError(t, err)
		_, err = store.Pool().Exec(ctx, `UPDATE books SET language_tag = E'\t' WHERE owner_id=$1 AND id=$2`, alice.ID, book.ID)
		require.NoError(t, err)
		for _, raw := range []string{"", "?upcoming=1", "?q=ha&state=known&upcoming=1&page=2&rev=r1&row=NOUN%3Ahaus"} {
			response := perform(t, h, http.MethodGet, bookDetailURL(book.ID)+raw, nil, cookies)
			require.Equal(t, http.StatusOK, response.Code, raw)
			body := response.Body.String()
			assert.NotContains(t, body, `id="vocabulary-workflow"`, raw)
			assert.Contains(t, body, "No word-list language", raw)
		}
	})
	t.Run("the retired Reading address keeps only q", func(t *testing.T) {
		for _, tc := range []struct {
			raw  string
			want string
		}{
			{raw: "/reading?reading=" + aliceBook, want: bookDetailURL(aliceBook)},
			{raw: "/reading?reading=" + aliceBook + "&q=ha&state=mature&upcoming=1&page=2&rev=r1&row=NOUN%3Ahaus&all=1", want: bookDetailURL(aliceBook) + "?q=ha"},
			{raw: "/reading?reading=" + aliceBook + "&q=", want: bookDetailURL(aliceBook) + "?q="},
			{raw: "/reading?reading=" + aliceBook + "&q=ha&q=", want: bookDetailURL(aliceBook) + "?q=ha&q="},
			{raw: "/reading?reading=" + aliceBook + "&q=%ZZ&page=2", want: bookDetailURL(aliceBook) + "?q=%ZZ"},
		} {
			response := perform(t, h, http.MethodGet, tc.raw, nil, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.raw)
			assert.Equal(t, tc.want, response.Header().Get("Location"), tc.raw)
		}
		followed := perform(t, h, http.MethodGet, "/reading?reading="+aliceBook+"&q=ha&page=2", nil, cookies)
		require.Equal(t, http.StatusSeeOther, followed.Code)
		require.Equal(t, bookDetailURL(aliceBook)+"?q=ha", followed.Header().Get("Location"))
		next := perform(t, h, http.MethodGet, followed.Header().Get("Location"), nil, cookies)
		require.Equal(t, http.StatusSeeOther, next.Code)
		assert.Equal(t, expected(url.Values{"book": {aliceBook}, "q": {"ha"}}), next.Header().Get("Location"))

		malformed := perform(t, h, http.MethodGet, "/reading?reading="+aliceBook+"&q=%ZZ&page=2", nil, cookies)
		require.Equal(t, http.StatusSeeOther, malformed.Code)
		require.Equal(t, bookDetailURL(aliceBook)+"?q=%ZZ", malformed.Header().Get("Location"))
		malformedNext := perform(t, h, http.MethodGet, malformed.Header().Get("Location"), nil, cookies)
		require.Equal(t, http.StatusSeeOther, malformedNext.Code)
		assert.Equal(t, "/de/corpus/vocabulary?book="+aliceBook+"&q=%ZZ", malformedNext.Header().Get("Location"))
	})
}

func TestBookDetailPreviewReturnsToVocabulary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "preview-return")
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	bookID := seedVocabularyBook(t, ctx, store, "de", owner.ID, "preview-return", "Preview return",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2},
	)
	h, cookies := newVocabularyWebapp(t, store, "preview-return")
	response := perform(t, h, http.MethodGet, bookDetailURL(bookID), nil, cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	card := bookSummaryCard(t, response.Body.String())
	rows := summaryPreviewRows(t, card)
	require.Len(t, rows, 1)
	concordanceHref, lemma := previewLemma(t, rows[0])
	require.Equal(t, "Haus", lemma)
	parsed, err := url.Parse(concordanceHref)
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/concordance", parsed.Path)
	assert.Equal(t, "haus", parsed.Query().Get("term"))
	assert.Equal(t, "NOUN", parsed.Query().Get("upos"))
	assert.Equal(t, "1", parsed.Query().Get("from_vocabulary"))
	assert.Equal(t, []string{bookID}, parsed.Query()["from_books"])
	assert.Equal(t, "not-introduced", parsed.Query().Get("from_state"))
	assert.Equal(t, "NOUN:haus", parsed.Query().Get("from_row"))
	assert.NotEmpty(t, parsed.Query().Get("from_rev"))

	concordance := perform(t, h, http.MethodGet, concordanceHref, nil, cookies)
	require.Equal(t, http.StatusOK, concordance.Code, concordance.Body.String())
	concordanceBody := concordance.Body.String()
	assert.Contains(t, concordanceBody, "Back to Vocabulary")
	backMatch := originBackPattern.FindStringSubmatch(concordanceBody)
	require.Len(t, backMatch, 2)
	back := html.UnescapeString(backMatch[1])
	backURL, err := url.Parse(back)
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", backURL.Path)
	assert.Equal(t, []string{bookID}, backURL.Query()["book"])
	assert.Equal(t, "not-introduced", backURL.Query().Get("state"))
	assert.Equal(t, "NOUN:haus", backURL.Query().Get("row"))
	assert.False(t, backURL.Query().Has("from_vocabulary"))

	restored := perform(t, h, http.MethodGet, back, nil, cookies)
	require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
	body := restored.Body.String()
	rowID := browseRowElementID(browseRowKey("NOUN", "haus", ""))
	assert.Regexp(t, `<tr id="`+rowID+`"[^>]* tabindex="-1" autofocus`, body)
	assert.NotRegexp(t, `id="vocabulary-results-heading"[^>]* autofocus`, body)
	assert.NotContains(t, body, "vocabulary-focus-row-missing")
}
