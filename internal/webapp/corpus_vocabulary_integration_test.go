//go:build integration

package webapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedVocabularyBook creates an analyzed Book in language whose corpus holds
// words with their occurrence counts, builds its Browse projection and returns
// the Book id.
func seedVocabularyBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, language, owner, suffix, title string, words ...testutil.CorpusWord) string {
	t.Helper()
	book, source, corpus := seedAnalyzedBookIn(t, ctx, store, language, owner, suffix, title, nil)
	unitID := domain.EPUBUnitID(0, suffix)
	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, owner, book.ID).Scan(&runID))
	ordinal, offset := int64(0), int64(0)
	for _, word := range words {
		sentence := testutil.CorpusSentence(language, word)
		for range max(word.Occurrences, 1) {
			ordinal, offset = testutil.SeedCorpusSentence(t, ctx, store.Pool(), owner, corpus.ID, language, runID, unitID, ordinal, offset, sentence)
		}
	}
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, persistence.BuildVocabularyBrowseCountsTx(ctx, tx, owner, book.ID, source.ID, runID, corpus.ID, language))
	require.NoError(t, tx.Commit(ctx))
	return book.ID
}

func newVocabularyWebapp(t *testing.T, store *persistence.PostgresStore, username string) (*Handler, []*http.Cookie) {
	t.Helper()
	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour})
	cookies, _ := loginCookies(t, h, username, username+"-password")
	return h, cookies
}

func vocabularyRowHTML(page, lemma string) string {
	for _, row := range strings.Split(page, "<tr ")[1:] {
		row, _, _ = strings.Cut(row, "</tr>")
		if strings.Contains(row, "term="+url.QueryEscape(lemma)+"&amp;upos=") {
			return row
		}
	}
	return ""
}

func requireVocabularyHeldItemsLink(t *testing.T, body string) {
	t.Helper()
	link := `<a class="vocabulary-action-link" href="/de/corpus/held#study-discards-heading">Discarded and Marked known</a>`
	require.Contains(t, body, link)
	switchIndex := strings.Index(body, `aria-label="Corpus views"`)
	require.NotEqual(t, -1, switchIndex, "the Corpus view switch is present")
	assert.Greater(t, strings.Index(body, link), switchIndex, "the held link sits below the view switch")
}

// TestVocabularyLinksHeldItems holds ADR 0208 §4's navigation: the Vocabulary
// view links to the Discarded and Marked known page below the view switch in
// every view state, including withheld and error states.
func TestVocabularyLinksHeldItems(t *testing.T) {
	t.Parallel()
	readyBook := []domain.VocabularyBrowseBook{{ID: fixtures.BookID, Title: "Der lange Weg nach Hause", HasCurrentAnalysis: true, HasVocabularyEvidence: true}}
	row := domain.VocabularyBrowseRow{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, BookCount: 1}

	t.Run("with rows", func(t *testing.T) {
		store := fixtures.NewStore()
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "data-book-word")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("no Books in the language", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, page: domain.VocabularyBrowsePage{}}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "No Books in this study language yet.")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("no analyzed Books", func(t *testing.T) {
		store := fixtures.NewStore()
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioNoAnalysis))
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "No analyzed Books in this study language yet.")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("counts updating", func(t *testing.T) {
		store := fixtures.NewStore()
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioCountsUpdating))
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Updating vocabulary counts.")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("counts unavailable", func(t *testing.T) {
		store := fixtures.NewStore()
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioCountsUnavailable))
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Vocabulary counts unavailable.")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("failed read", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, err: errors.New("database unavailable")}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusInternalServerError, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Words could not be loaded")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("timed out read", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, wait: true}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 20*time.Millisecond)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusGatewayTimeout, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Words could not be loaded")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("changed revision", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 1, CorpusRevision: "revision-new", Rows: []domain.VocabularyBrowseRow{row},
		}}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?rev=revision-old", nil, cookies)
		require.Equal(t, http.StatusConflict, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Current evidence changed")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("malformed query", func(t *testing.T) {
		store := fixtures.NewStore()
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		for _, query := range []string{"page=abc", "state=unknown", "pos=PROPN", "sort=unknown", "upcoming=2", "upcoming=1"} {
			response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+query, nil, cookies)
			require.Equal(t, http.StatusBadRequest, response.Code, query)
			requireVocabularyHeldItemsLink(t, response.Body.String())
		}
	})

	t.Run("malformed query encoding returns 400 with recovery instead of widening the list", func(t *testing.T) {
		store := fixtures.NewStore()
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		for _, tc := range []struct {
			query, says, href string
		}{
			{"book=%ZZ", "Those Books are not available", `href="/de/corpus/vocabulary"`},
			{"page=%ZZ", "That page is not available", `href="/de/corpus/vocabulary"`},
			{"state=%ZZ", "That Study state is not available", `href="/de/corpus/vocabulary"`},
			{"sort=%ZZ", "That order is not available", `href="/de/corpus/vocabulary"`},
			{"upcoming=%ZZ", "The Coming up view is not available", `href="/de/corpus/vocabulary"`},
		} {
			response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+tc.query, nil, cookies)
			require.Equal(t, http.StatusBadRequest, response.Code, tc.query)
			body := response.Body.String()
			assert.Contains(t, body, tc.says, tc.query)
			assert.Contains(t, body, tc.href, tc.query)
			assert.NotContains(t, body, "data-book-word", tc.query)
		}
	})

	t.Run("page past the end", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 1, CorpusRevision: "revision", Rows: []domain.VocabularyBrowseRow{row},
		}}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=3", nil, cookies)
		require.Equal(t, http.StatusNotFound, response.Code)
		requireVocabularyHeldItemsLink(t, response.Body.String())
	})

	t.Run("no words match the filters", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 0, CorpusRevision: "revision",
		}}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?q=zzzz", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "No words match these filters.")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("all selected Books unanalyzed", func(t *testing.T) {
		store := fixtures.NewStore()
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioNoAnalysis))
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book="+url.QueryEscape(fixtures.BookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "The selected Books are not analyzed yet")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("Books unavailable", func(t *testing.T) {
		store := fixtures.NewStore()
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book=missing-book", nil, cookies)
		require.Equal(t, http.StatusNotFound, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Those Books are not available")
		requireVocabularyHeldItemsLink(t, body)
	})

	t.Run("Concordance does not show the link", func(t *testing.T) {
		store := fixtures.NewStore()
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/concordance", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.NotContains(t, response.Body.String(), `href="/de/corpus/held"`)
	})
}

func TestVocabularyListsWordsAcrossBooks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	alice := createUpcomingAccount(t, ctx, store, "corpus-vocab-alice")
	bob := createUpcomingAccount(t, ctx, store, "corpus-vocab-bob")
	seedVocabularyBook(t, ctx, store, "de", alice.ID, "corpus-vocab-a", "Alice Book A", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	seedVocabularyBook(t, ctx, store, "de", alice.ID, "corpus-vocab-b", "Alice Book B", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	seedVocabularyBook(t, ctx, store, "it", alice.ID, "corpus-vocab-it", "Alice Italian Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 5},
		testutil.CorpusWord{Lemma: "casa", UPOS: "NOUN", Occurrences: 2},
	)
	seedVocabularyBook(t, ctx, store, "de", bob.ID, "corpus-vocab-bob", "Bob German Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 4},
		testutil.CorpusWord{Lemma: "geheim", UPOS: "NOUN", Occurrences: 1},
	)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, alice.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-alice")

	response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	row := vocabularyRowHTML(body, "haus")
	require.NotEmpty(t, row, "the cross-Book lemma row is rendered")
	assert.Contains(t, row, "Occurrences: </span>4<", "three occurrences in one Book and one in another total four")
	assert.Contains(t, row, "Books: </span>2<", "the lemma appears in two Books")
	assert.Regexp(t, `href="/de/corpus/concordance\?as=lemma&amp;from_rev=[0-9a-f]+&amp;from_row=NOUN%3Ahaus&amp;from_vocabulary=1&amp;page=1&amp;term=haus&amp;upos=NOUN"`, row,
		"the row opens exact lemma and POS in Concordance with its Vocabulary origin")
	assert.NotContains(t, row, "from_book", "a Vocabulary origin never carries a Book origin marker")
	assert.NotContains(t, body, "casa", "words in another study language are absent")
	assert.NotContains(t, body, "geheim", "words in another learner's Books are absent")
	assert.Equal(t, 1, strings.Count(body, "data-book-word "), "the language's one identity is listed once")
	assert.Equal(t, "1 word · Page 1 of 1", vocabularyHeadingText(body))
}

func TestVocabularySelectedBooks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-selected")
	bookA := seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-selected-a", "Alpha Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "common", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "alpha", UPOS: "NOUN", Occurrences: 1},
	)
	bookB := seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-selected-b", "Beta Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "common", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN", Occurrences: 1},
	)
	bookC := seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-selected-c", "Gamma Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 5},
		testutil.CorpusWord{Lemma: "common", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "gamma", UPOS: "NOUN", Occurrences: 1},
	)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-selected")

	selectedQuery := url.Values{"book": {bookB, bookA, bookA}}
	response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+selectedQuery.Encode(), nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `<th scope="col" role="columnheader" class="book-words__number">In selected Books</th>`)
	assert.Contains(t, body, `<th scope="col" role="columnheader" class="book-words__number">All Books</th>`)
	assert.Contains(t, body, `<th scope="col" role="columnheader" class="book-words__number">Books</th>`)
	assert.Equal(t, "4 words · Page 1 of 1", vocabularyHeadingText(body))

	common := vocabularyRowHTML(body, "common")
	require.NotEmpty(t, common, "a word shared by the selected Books is listed")
	assert.Contains(t, common, "In selected Books: </span>4<")
	assert.Contains(t, common, "All Books: </span>5<")
	assert.Contains(t, common, "Books: </span>2<")
	haus := vocabularyRowHTML(body, "haus")
	require.NotEmpty(t, haus)
	assert.Contains(t, haus, "In selected Books: </span>3<")
	assert.Contains(t, haus, "All Books: </span>8<")
	assert.Contains(t, haus, "Books: </span>2<")
	alpha := vocabularyRowHTML(body, "alpha")
	require.NotEmpty(t, alpha)
	assert.Contains(t, alpha, "In selected Books: </span>1<")
	assert.Contains(t, alpha, "All Books: </span>1<")
	assert.Contains(t, alpha, "Books: </span>1<")
	beta := vocabularyRowHTML(body, "beta")
	require.NotEmpty(t, beta)
	assert.Contains(t, beta, "In selected Books: </span>1<")
	assert.Contains(t, beta, "All Books: </span>1<")
	assert.Contains(t, beta, "Books: </span>1<")
	assert.Empty(t, vocabularyRowHTML(body, "gamma"), "a word only in an unselected Book is absent")

	order := []string{"common", "haus", "alpha", "beta"}
	last := -1
	for _, lemma := range order {
		at := strings.Index(body, "term="+lemma+"&amp;upos=NOUN")
		require.NotEqual(t, -1, at, "row %s is listed", lemma)
		require.Greater(t, at, last, "row %s follows the previous row", lemma)
		last = at
	}

	all := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
	require.Equal(t, http.StatusOK, all.Code)
	assert.NotEmpty(t, vocabularyRowHTML(all.Body.String(), "gamma"), "all Books include the third Book's own word")
	_ = bookC
}

func TestVocabularyBookAddresses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	alice := createUpcomingAccount(t, ctx, store, "corpus-vocab-addresses-alice")
	bob := createUpcomingAccount(t, ctx, store, "corpus-vocab-addresses-bob")
	words := make([]testutil.CorpusWord, 0, 26)
	for i := range 26 {
		words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("wort%02d", i), UPOS: "NOUN", Occurrences: 1})
	}
	aliceBook := seedVocabularyBook(t, ctx, store, "de", alice.ID, "corpus-vocab-addresses-a", "Alice German", words...)
	aliceOther := seedVocabularyBook(t, ctx, store, "de", alice.ID, "corpus-vocab-addresses-b", "Alice German Other",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	aliceItalian := seedVocabularyBook(t, ctx, store, "it", alice.ID, "corpus-vocab-addresses-it", "Alice Italian",
		testutil.CorpusWord{Lemma: "casa", UPOS: "NOUN", Occurrences: 1})
	bobBook := seedVocabularyBook(t, ctx, store, "de", bob.ID, "corpus-vocab-addresses-bob", "Bob German",
		testutil.CorpusWord{Lemma: "geheim", UPOS: "NOUN", Occurrences: 1})
	unanalyzedBook, err := store.CreateBook(ctx, domain.Book{
		OwnerID: alice.ID, Title: "Alice Unanalyzed", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de",
	})
	require.NoError(t, err)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, alice.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-addresses-alice")

	t.Run("another learner's Book returns 404 with Show all Books", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book="+url.QueryEscape(bobBook)+"&page=2&rev=stale", nil, cookies)
		require.Equal(t, http.StatusNotFound, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Show all Books")
		assert.Contains(t, body, `href="/de/corpus/vocabulary"`)
		assert.NotContains(t, body, "data-book-word")
		assert.NotContains(t, body, "geheim")
	})
	t.Run("a Book in another study language returns 404 with Show all Books", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book="+url.QueryEscape(aliceItalian), nil, cookies)
		require.Equal(t, http.StatusNotFound, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Show all Books")
		assert.NotContains(t, body, "data-book-word")
		assert.NotContains(t, body, "casa")
	})
	t.Run("malformed and empty Book ids return 404", func(t *testing.T) {
		for _, raw := range []string{"not-a-book", "", " fixture-book "} {
			t.Run(fmt.Sprintf("%q", raw), func(t *testing.T) {
				query := url.Values{"book": {raw}}
				response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+query.Encode(), nil, cookies)
				require.Equal(t, http.StatusNotFound, response.Code)
				body := response.Body.String()
				assert.Contains(t, body, "Show all Books")
				assert.NotContains(t, body, "data-book-word")
			})
		}
	})
	t.Run("paging keeps the selected Books", func(t *testing.T) {
		first := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book="+url.QueryEscape(aliceBook), nil, cookies)
		require.Equal(t, http.StatusOK, first.Code)
		firstBody := first.Body.String()
		assert.Equal(t, 25, strings.Count(firstBody, "data-book-word "))
		assert.Contains(t, firstBody, "Showing 1–25 of 26 words · Page 1 of 2")
		nextHref := `href="/de/corpus/vocabulary?book=` + url.QueryEscape(aliceBook) + `&amp;page=2&amp;rev=`
		assert.Contains(t, firstBody, nextHref, "the pager keeps the selected Book")

		second := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book="+url.QueryEscape(aliceBook)+"&page=2", nil, cookies)
		require.Equal(t, http.StatusOK, second.Code)
		secondBody := second.Body.String()
		assert.Contains(t, secondBody, "Showing 26 of 26 words · Page 2 of 2")
		assert.Equal(t, 1, strings.Count(secondBody, "data-book-word "))
		assert.Contains(t, secondBody, `href="/de/corpus/vocabulary?book=`+url.QueryEscape(aliceBook)+`&amp;rev=`, "Previous keeps the selected Book")
		assert.NotContains(t, secondBody, "wort24", "page 2 does not repeat page 1")

		outOfRange := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book="+url.QueryEscape(aliceBook)+"&page=99", nil, cookies)
		require.Equal(t, http.StatusNotFound, outOfRange.Code)
		assert.Contains(t, outOfRange.Body.String(), `href="/de/corpus/vocabulary?book=`+url.QueryEscape(aliceBook)+`"`, "First page keeps the selected Book")
	})
	t.Run("an unanalyzed selected Book is valid and shows the selected Books message", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?book="+url.QueryEscape(unanalyzedBook.ID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "The selected Books are not analyzed yet")
		assert.Contains(t, body, `>Show all Books</a>`)
		assert.Contains(t, body, `href="/de/corpus/vocabulary"`)
		assert.Regexp(t, `value="`+regexp.QuoteMeta(unanalyzedBook.ID)+`"[^>]*disabled`, body)
		assert.Contains(t, body, "Alice Unanalyzed")
		assert.Contains(t, body, "Not analyzed yet")
		assert.NotContains(t, body, "data-book-word")
	})
	t.Run("a selection with an analyzed Book lists the analyzed Book's words", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?"+url.Values{"book": {aliceOther, unanalyzedBook.ID}}.Encode(), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.NotContains(t, body, "The selected Books are not analyzed yet")
		assert.NotEmpty(t, vocabularyRowHTML(body, "haus"))
	})
}

func TestVocabularyOrdersAndPages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-order")
	words := []testutil.CorpusWord{
		{Lemma: "alpha", UPOS: "NOUN", Occurrences: 3},
		{Lemma: "beta", UPOS: "NOUN", Occurrences: 3},
		{Lemma: "gamma", UPOS: "NOUN", Occurrences: 2},
		{Lemma: "gamma", UPOS: "VERB", Occurrences: 2},
		{Lemma: "delta", UPOS: "NOUN", LexicalDiscriminator: "b", Occurrences: 1},
		{Lemma: "delta", UPOS: "NOUN", LexicalDiscriminator: "a", Occurrences: 1},
	}
	for i := range 20 {
		words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("filler%02d", i), UPOS: "NOUN", Occurrences: 1})
	}
	seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-order", "Ordered Book", words...)
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-order")

	t.Run("orders by occurrences, lemma, part of speech and lexical discriminator across 25-row pages", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Showing 1–25 of 26 words · Page 1 of 2")
		assert.Equal(t, 25, strings.Count(body, "data-book-word "), "a page holds 25 rows")
		order := []string{
			browseRowElementID(browseRowKey("NOUN", "alpha", "")),
			browseRowElementID(browseRowKey("NOUN", "beta", "")),
			browseRowElementID(browseRowKey("NOUN", "gamma", "")),
			browseRowElementID(browseRowKey("VERB", "gamma", "")),
			browseRowElementID(browseRowKey("NOUN", "delta", "a")),
			browseRowElementID(browseRowKey("NOUN", "delta", "b")),
			browseRowElementID(browseRowKey("NOUN", "filler00", "")),
			browseRowElementID(browseRowKey("NOUN", "filler18", "")),
		}
		last := -1
		for _, id := range order {
			at := strings.Index(body, id)
			require.NotEqual(t, -1, at, "row %s is on the first page", id)
			require.Greater(t, at, last, "row %s is after the previous row", id)
			last = at
		}
		assert.NotContains(t, body, browseRowElementID(browseRowKey("NOUN", "filler19", "")), "the 26th row is on page 2")
		assert.Regexp(t, `href="/de/corpus/vocabulary\?page=2&amp;rev=[0-9a-f]+"`, body, "the page link carries the loaded revision")

		second := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=2", nil, cookies)
		require.Equal(t, http.StatusOK, second.Code)
		assert.Contains(t, second.Body.String(), "Showing 26 of 26 words · Page 2 of 2")
		assert.Equal(t, 1, strings.Count(second.Body.String(), "data-book-word "))
		assert.Contains(t, second.Body.String(), browseRowElementID(browseRowKey("NOUN", "filler19", "")))
		assert.NotContains(t, second.Body.String(), browseRowElementID(browseRowKey("NOUN", "alpha", "")))
	})

	t.Run("malformed page returns 400 with a First page link and no rows", func(t *testing.T) {
		for _, page := range []string{"abc", "0", "-3", "1.5"} {
			response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page="+page+"&rev=stale", nil, cookies)
			require.Equal(t, http.StatusBadRequest, response.Code, page)
			body := response.Body.String()
			assert.Contains(t, body, "That page is not available", page)
			assert.Contains(t, body, `>First page</a>`, page)
			assert.Contains(t, body, `href="/de/corpus/vocabulary"`, page)
			assert.NotContains(t, body, "data-book-word", page)
		}
	})

	t.Run("a page past the end returns 404 with a First page link and no rows", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=3", nil, cookies)
		require.Equal(t, http.StatusNotFound, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Page 3 is past the end of these results, which have 2.")
		assert.Contains(t, body, `>First page</a>`)
		assert.Contains(t, body, `href="/de/corpus/vocabulary"`)
		assert.NotContains(t, body, "data-book-word")
	})

	t.Run("a malformed page is refused before reading evidence", func(t *testing.T) {
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=abc", nil, cookies)
		assert.Equal(t, http.StatusBadRequest, response.Code)
	})

	t.Run("a huge positive page past the end returns 404 instead of overflowing the SQL offset", func(t *testing.T) {
		for _, page := range []string{"400000000000000000", "9223372036854775807"} {
			t.Run(page, func(t *testing.T) {
				response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page="+page, nil, cookies)
				require.Equal(t, http.StatusNotFound, response.Code)
				body := response.Body.String()
				assert.Contains(t, body, "Page "+page+" is past the end of these results, which have 2.")
				assert.Contains(t, body, `>First page</a>`)
				assert.Contains(t, body, `href="/de/corpus/vocabulary"`)
				assert.NotContains(t, body, "data-book-word")
			})
		}
	})
}

// TestVocabularyWithholdsRowsWhenAnotherAnalyzedBookAwaitsRecounting holds
// ADR 0208 §6's language-wide gate over real PostgreSQL: selecting a ready Book
// must still withhold its rows while an unselected analyzed Book in the same
// language awaits recounting, both while updating and after its rebuild has
// exhausted its retries.
func TestVocabularyWithholdsRowsWhenAnotherAnalyzedBookAwaitsRecounting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "corpus-vocab-withheld")
	selectedBook := seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-withheld-ready", "Ready Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})
	otherBook := seedVocabularyBook(t, ctx, store, "de", owner.ID, "corpus-vocab-withheld-other", "Other Book",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	require.NoError(t, store.SetActiveStudyLanguage(ctx, owner.ID, "de"))
	h, cookies := newVocabularyWebapp(t, store, "corpus-vocab-withheld")
	selectedAddress := "/de/corpus/vocabulary?book=" + url.QueryEscape(selectedBook)

	ready := perform(t, h, http.MethodGet, selectedAddress, nil, cookies)
	require.Equal(t, http.StatusOK, ready.Code)
	require.NotEmpty(t, vocabularyRowHTML(ready.Body.String(), "haus"), "the selected ready Book lists its word before recounting")

	_, err := store.Pool().Exec(ctx, `DELETE FROM vocabulary_browse_count_readiness WHERE owner_id=$1 AND book_id=$2`, owner.ID, otherBook)
	require.NoError(t, err)
	updating := perform(t, h, http.MethodGet, selectedAddress, nil, cookies)
	require.Equal(t, http.StatusOK, updating.Code)
	updatingBody := updating.Body.String()
	assert.Contains(t, updatingBody, `id="vocabulary-counts-status"`)
	assert.Contains(t, updatingBody, "Updating vocabulary counts.")
	assert.Contains(t, updatingBody, "Words are withheld until every currently analyzed Book in this study language has exact, ready counts.")
	assert.Contains(t, updatingBody, `href="/de/corpus/vocabulary?book=`+url.QueryEscape(selectedBook)+`"`, "Refresh status keeps the selected Book")
	assert.NotContains(t, updatingBody, "data-book-word", "the selected Book's rows are withheld too")
	assert.Empty(t, vocabularyRowHTML(updatingBody, "haus"))

	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, owner.ID, otherBook).Scan(&runID))
	riverClient, err := river.NewClient(riverpgxv5.New(store.Pool()), &river.Config{})
	require.NoError(t, err)
	testutil.StopOnCleanup(t, "River client", riverClient.Stop)
	failedJob, err := riverClient.Insert(ctx, analysis.BrowseCountsRebuildArgs{OwnerID: owner.ID, BookID: otherBook, RunID: runID}, &river.InsertOpts{Queue: analysis.Queue, MaxAttempts: 1})
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `UPDATE river_job SET state='discarded',finalized_at=now() WHERE id=$1`, failedJob.Job.ID)
	require.NoError(t, err)

	unavailable := perform(t, h, http.MethodGet, selectedAddress, nil, cookies)
	require.Equal(t, http.StatusOK, unavailable.Code)
	unavailableBody := unavailable.Body.String()
	assert.Contains(t, unavailableBody, `id="vocabulary-counts-status"`)
	assert.Contains(t, unavailableBody, "Vocabulary counts unavailable.")
	assert.Contains(t, unavailableBody, "restart Mouseion")
	assert.Contains(t, unavailableBody, `href="/de/corpus/vocabulary?book=`+url.QueryEscape(selectedBook)+`"`)
	assert.NotContains(t, unavailableBody, "data-book-word")
	assert.Empty(t, vocabularyRowHTML(unavailableBody, "haus"))
}

type vocabularyStubStore struct {
	*fixtures.Store
	page domain.VocabularyBrowsePage
	err  error
	wait bool
}

func (s vocabularyStubStore) ListVocabularyBrowsePage(ctx context.Context, _, language string, _ domain.VocabularyBrowseQuery) (domain.VocabularyBrowsePage, error) {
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

func newVocabularyFixtureSession(t *testing.T, base *fixtures.Store, deps StoreDependencies, timeout time.Duration) (http.Handler, []*http.Cookie) {
	t.Helper()
	authService := auth.New(fixtures.NewAuthStore(), time.Hour, time.Now)
	services := Services{
		Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour),
		Store: deps, Analysis: fixtures.Analysis{Store: base}, SessionLifetime: time.Hour, InteractiveReadTimeout: timeout,
	}
	h := New(services)
	cookies, _ := loginCookies(t, h, fixtures.Username, fixtures.Password)
	return h, cookies
}

func TestVocabularyStates(t *testing.T) {
	t.Parallel()
	readyBook := []domain.VocabularyBrowseBook{{ID: fixtures.BookID, Title: "Der lange Weg nach Hause", HasCurrentAnalysis: true, HasVocabularyEvidence: true}}
	row := domain.VocabularyBrowseRow{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 2, BookCount: 1}

	t.Run("no Books in the language", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, page: domain.VocabularyBrowsePage{Rows: []domain.VocabularyBrowseRow{row}}}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "No Books in this study language yet. Add or sync a Book in this language to list its words here.")
		assert.Contains(t, body, `href="/reading"`)
		assert.NotContains(t, body, "data-book-word")
	})

	t.Run("no analyzed Books", func(t *testing.T) {
		store := fixtures.NewStore()
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioNoAnalysis))
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "No analyzed Books in this study language yet. Analyze a Book to list its words here.")
		assert.Contains(t, body, `href="/reading"`)
		assert.NotContains(t, body, "data-book-word")
	})

	t.Run("counts updating", func(t *testing.T) {
		store := fixtures.NewStore()
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioCountsUpdating))
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=2&rev=fixture-current-reading-vocabulary-v1", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, `id="vocabulary-counts-status"`)
		assert.Contains(t, body, "Updating vocabulary counts.")
		assert.Contains(t, body, "Words are withheld until every currently analyzed Book in this study language has exact, ready counts. Refresh status to check again.")
		assert.Contains(t, body, `href="/de/corpus/vocabulary?page=2"`)
		assert.NotContains(t, body, "data-book-word")
	})

	t.Run("counts unavailable", func(t *testing.T) {
		store := fixtures.NewStore()
		require.NoError(t, store.SetVocabularyBrowseScenario(fixtures.VocabularyBrowseScenarioCountsUnavailable))
		h, cookies := newVocabularyFixtureSession(t, store, storeDependencies(store), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary", nil, cookies)
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, `id="vocabulary-counts-status"`)
		assert.Contains(t, body, "Vocabulary counts unavailable.")
		assert.Contains(t, body, "restart Mouseion")
		assert.Contains(t, body, `href="/de/corpus/vocabulary"`)
		assert.NotContains(t, body, "data-book-word")
	})

	t.Run("failed read", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, err: errors.New("database unavailable")}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=2&rev=rev-1", nil, cookies)
		require.Equal(t, http.StatusInternalServerError, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Words could not be loaded")
		assert.Contains(t, body, "Your search was not applied")
		assert.Contains(t, body, `name="page" value="2"`)
		assert.Contains(t, body, `name="rev" value="rev-1"`)
		assert.Contains(t, body, "Retry")
		assert.Contains(t, body, `>First page</a>`)
		assert.NotContains(t, body, "data-book-word")
	})

	t.Run("timed out read", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, wait: true}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 20*time.Millisecond)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=2", nil, cookies)
		require.Equal(t, http.StatusGatewayTimeout, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Words could not be loaded")
		assert.Contains(t, body, "Retry")
		assert.Contains(t, body, `name="page" value="2"`)
	})

	t.Run("changed revision", func(t *testing.T) {
		base := fixtures.NewStore()
		stub := vocabularyStubStore{Store: base, page: domain.VocabularyBrowsePage{
			Books: readyBook, AnalyzedBooks: 1, Total: 1, CorpusRevision: "revision-new", Rows: []domain.VocabularyBrowseRow{row},
		}}
		h, cookies := newVocabularyFixtureSession(t, base, storeDependencies(stub), 0)
		response := perform(t, h, http.MethodGet, "/de/corpus/vocabulary?page=99&rev=revision-old", nil, cookies)
		require.Equal(t, http.StatusConflict, response.Code, "a stale revision wins over a page past the end")
		body := response.Body.String()
		assert.Contains(t, body, "Current evidence changed")
		assert.Contains(t, body, "Refresh words")
		assert.Contains(t, body, `href="/de/corpus/vocabulary"`)
		assert.NotContains(t, body, "revision-new")
		assert.NotContains(t, body, "rev=")
		assert.NotContains(t, body, "data-book-word")
	})
}
