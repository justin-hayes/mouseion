package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderedVocabularyRow(t *testing.T, page, lemma string) string {
	t.Helper()
	escaped := url.QueryEscape(lemma)
	for _, row := range strings.Split(page, "<tr ")[1:] {
		row, _, _ = strings.Cut(row, "</tr>")
		if strings.Contains(row, "term="+escaped+"&amp;upos=") || strings.Contains(row, "term="+escaped+"\"") {
			return row
		}
	}
	require.Failf(t, "row not rendered", "no row for %s in %s", lemma, page)
	return ""
}

func renderedVocabularyCell(t *testing.T, row, class string) string {
	t.Helper()
	marker := `<td role="cell" class="` + class
	start := strings.Index(row, marker)
	require.GreaterOrEqual(t, start, 0, "row has a %s cell: %s", class, row)
	end := strings.Index(row[start:], "</td>")
	require.GreaterOrEqual(t, end, 0, "row closes its %s cell: %s", class, row)
	return row[start : start+end+len("</td>")]
}

// Vocabulary rows offer the Book word list's controls for each Study state
// with the same labels, accessible names, routes and return addresses at the
// Vocabulary list's page and loaded evidence revision (ADR 0208 §3; ADR 0206
// §7; ADR 0207 §1; ADR 0146 §8).
func TestVocabularyRowControlsByStudyState(t *testing.T) {
	t.Parallel()
	rows := []domain.VocabularyBrowseRow{
		{CanonicalLemma: "essen", UPOS: "VERB", StudyState: domain.VocabularyStudyNotIntroduced},
		{CanonicalLemma: "laufen", UPOS: "VERB", StudyState: domain.VocabularyStudyInStudy},
		{CanonicalLemma: "lesen", UPOS: "VERB", StudyState: domain.VocabularyStudyMature},
		{CanonicalLemma: "weg", UPOS: "VERB", StudyState: domain.VocabularyStudyDiscarded, DiscardID: "discard-7"},
		{CanonicalLemma: "klug", UPOS: "VERB", StudyState: domain.VocabularyStudyMarkedKnown},
		{CanonicalLemma: "ins gras beissen", UPOS: "", StudyState: domain.VocabularyStudyNotIntroduced},
	}
	page := domain.VocabularyBrowsePage{
		Language: "de", Total: int64(len(rows)),
		Books:         []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
		AnalyzedBooks: 1, CorpusRevision: "rev-1", Rows: rows,
	}
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Page: 2, Revision: "old"},
		Page:     page,
	}
	for _, row := range rows {
		view.Rows = append(view.Rows, vocabularyRow{VocabularyBrowseRow: row, State: studyStateOf(row)})
	}
	var output bytes.Buffer
	require.NoError(t, VocabularyListPageView(domain.User{Username: "learner"}, "csrf-token", view).Render(context.Background(), &output))
	html := output.String()

	for _, lemma := range []string{"essen", "laufen", "lesen"} {
		t.Run(lemma+" offers Mark known", func(t *testing.T) {
			row := renderedVocabularyRow(t, html, lemma)
			stateCell := renderedVocabularyCell(t, row, "book-word__state")
			actionCell := renderedVocabularyCell(t, row, "book-word__actions")
			require.Less(t, strings.Index(row, `<td role="cell" class="book-word__state"`), strings.Index(row, `<td role="cell" class="book-words__toggle-cell"`), "the compact toggle cell follows the state cell", lemma)
			require.Less(t, strings.Index(row, `<td role="cell" class="book-words__toggle-cell"`), strings.Index(row, `<td role="cell" class="book-word__actions`), "the action cell follows the compact toggle cell in keyboard order", lemma)
			require.Contains(t, stateCell, `data-study-state>`)
			require.Zero(t, strings.Count(stateCell, "<form"), "the state cell holds no actions")
			require.Contains(t, actionCell, `action="/study/known-marks"`)
			require.Contains(t, actionCell, `method="post"`)
			require.Contains(t, actionCell, `name="word" value="VERB:`+lemma+`"`)
			require.Contains(t, actionCell, `aria-label="Mark known for recognition `+lemma+` (verb)"`)
			require.Contains(t, actionCell, `>Mark known</button>`)
			require.NotContains(t, actionCell, `>Mark as known for recognition</button>`)
			require.Contains(t, actionCell, `name="csrf_token" value="csrf-token"`)
			require.Contains(t, actionCell, `name="language" value="de"`)
			require.Contains(t, actionCell, `name="back" value="/de/corpus/vocabulary?page=2&amp;rev=rev-1&amp;row=VERB%3A`+lemma+`"`)
			require.Contains(t, actionCell, `<input type="hidden" name="scope" value="row">`)
			require.Equal(t, 1, strings.Count(actionCell, "<form"))
			require.NotContains(t, actionCell, `/restore`)
		})
	}

	t.Run("a Discarded row offers Restore and Mark known", func(t *testing.T) {
		discarded := renderedVocabularyRow(t, html, "weg")
		discardedState := renderedVocabularyCell(t, discarded, "book-word__state")
		discardedActions := renderedVocabularyCell(t, discarded, "book-word__actions")
		require.Contains(t, discardedState, `data-study-state>Discarded</span>`)
		require.Zero(t, strings.Count(discardedState, "<form"), "the state cell holds no actions")
		require.Contains(t, discardedActions, `action="/study/discards/discard-7/restore"`)
		require.Contains(t, discardedActions, `name="return_to" value="/de/corpus/vocabulary?page=2&amp;rev=rev-1&amp;row=VERB%3Aweg"`)
		require.Contains(t, discardedActions, `aria-label="Restore weg (verb)"`)
		require.Contains(t, discardedActions, `action="/study/known-marks"`)
		require.Contains(t, discardedActions, `name="word" value="VERB:weg"`)
		require.Contains(t, discardedActions, `aria-label="Mark known for recognition weg (verb)"`)
		require.Contains(t, discardedActions, `>Mark known</button>`)
		require.Contains(t, discardedActions, `name="back" value="/de/corpus/vocabulary?page=2&amp;rev=rev-1&amp;row=VERB%3Aweg"`)
		require.Contains(t, discardedActions, `<input type="hidden" name="scope" value="row">`)
		require.Equal(t, 2, strings.Count(discardedActions, "<form"), "Restore and Mark known sit side by side")
	})

	t.Run("a Marked known row offers Unmark", func(t *testing.T) {
		marked := renderedVocabularyRow(t, html, "klug")
		markedState := renderedVocabularyCell(t, marked, "book-word__state")
		markedActions := renderedVocabularyCell(t, marked, "book-word__actions")
		require.Contains(t, markedState, `data-study-state>Marked known</span>`)
		require.Contains(t, markedState, `book-word__dot--marked-known`)
		require.Zero(t, strings.Count(markedState, "<form"), "the state cell holds no actions")
		require.Contains(t, markedActions, `action="/study/known-marks/unmark"`)
		require.Contains(t, markedActions, `name="word" value="VERB:klug"`)
		require.Contains(t, markedActions, `aria-label="Unmark klug (verb)"`)
		require.Contains(t, markedActions, `>Unmark</button>`)
		require.Contains(t, markedActions, `name="back" value="/de/corpus/vocabulary?page=2&amp;rev=rev-1&amp;row=VERB%3Aklug"`)
		require.Equal(t, 1, strings.Count(markedActions, "<form"))
		require.NotContains(t, markedActions, `action="/study/known-marks"`)
		require.NotContains(t, markedActions, `/restore`)
	})

	t.Run("an Idiom row offers no mark control", func(t *testing.T) {
		idiom := renderedVocabularyRow(t, html, "ins gras beissen")
		require.Contains(t, idiom, "ins gras beissen")
		require.Zero(t, strings.Count(idiom, "<form"), "an Idiom row offers neither Restore nor a mark control")
		require.NotContains(t, idiom, `book-word-mark-known`)
		require.NotContains(t, idiom, `>Mark known</button>`)
	})
}

// The Vocabulary list offers the Book word list's current-page bulk Mark known
// and Unmark form, row checkboxes and select-page checkbox, with the same
// attributes and return address at the loaded revision (ADR 0208 §3; ADR 0206
// §8; ADR 0213 §1; decisions G8).
func TestVocabularyBulkFormAndRowCheckboxes(t *testing.T) {
	t.Parallel()
	rows := []domain.VocabularyBrowseRow{
		{CanonicalLemma: "essen", UPOS: "VERB", StudyState: domain.VocabularyStudyNotIntroduced},
		{CanonicalLemma: "klug", UPOS: "VERB", StudyState: domain.VocabularyStudyMarkedKnown},
		{CanonicalLemma: "ins gras beissen", UPOS: "", StudyState: domain.VocabularyStudyNotIntroduced},
	}
	page := domain.VocabularyBrowsePage{
		Language: "de", Total: int64(len(rows)),
		Books:         []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
		AnalyzedBooks: 1, CorpusRevision: "rev-1", Rows: rows,
	}
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Page: 2, Revision: "old"},
		Page:     page,
	}
	for _, row := range rows {
		view.Rows = append(view.Rows, vocabularyRow{VocabularyBrowseRow: row, State: studyStateOf(row)})
	}
	html := renderVocabularyView(t, view)

	require.Contains(t, html, `<section id="vocabulary-workflow"`)
	require.Contains(t, html, `data-select-page-region`)
	require.Contains(t, html, `<div class="book-words__bulk" data-book-bulk-track>`)
	require.Contains(t, html, `<form id="vocabulary-known-mark-bulk" class="book-words__bulk-form" method="post" action="/study/known-marks">`)
	require.Contains(t, html, `<button class="button button--outline" type="submit" aria-label="Mark known for recognition">Mark known</button>`)
	require.Contains(t, html, `formaction="/study/known-marks/unmark"`)
	require.NotContains(t, html, "Mark as known for recognition", "Vocabulary uses the short Mark known label")
	require.Contains(t, html, `<p class="book-words__bulk-count" role="status" data-book-bulk-count></p>`)
	require.NotContains(t, html, `<p class="book-words__bulk-count" role="status" data-book-bulk-count hidden>`, "the status live region stays available before the first selection")
	require.Contains(t, html, `<label class="book-words__select-page book-words__select-page--heading" data-book-select-page data-book-select-page-heading hidden>`)
	require.Contains(t, html, `<label class="book-words__select-page book-words__select-page--compact" data-book-select-page data-book-select-page-compact hidden>`)
	require.Equal(t, 2, strings.Count(html, `data-book-select-page-checkbox`), "one select-all checkbox in the Lemma heading and one in the results line")
	require.Contains(t, html, `<th scope="col" role="columnheader" aria-label="Lemma"><label class="book-words__select-page book-words__select-page--heading"`)
	require.Contains(t, html, `name="back" value="/de/corpus/vocabulary?page=2&amp;rev=rev-1"`)
	require.Contains(t, html, `<input type="hidden" name="scope" value="page">`)
	require.Contains(t, html, `type="checkbox" class="select-checkbox" name="word" value="VERB:essen" form="vocabulary-known-mark-bulk" data-book-word-select`)
	require.Contains(t, html, `Select essen (verb)`)
	require.Contains(t, html, `type="checkbox" class="select-checkbox" name="word" value="VERB:klug" form="vocabulary-known-mark-bulk" data-book-word-select`)
	require.Equal(t, 2, strings.Count(html, `data-book-word-select`), "one checkbox per word row; an Idiom row has none")
	idiom := renderedVocabularyRow(t, html, "ins gras beissen")
	require.NotContains(t, idiom, `data-book-word-select`)
}

// bulkBack returns to the loaded Vocabulary list at its filters, page and
// loaded revision with no row focus, so a bulk action lands where the
// checkboxes were (ADR 0206 §8; decisions G8).
func TestVocabularyBulkBackUsesTheLoadedRevisionWithoutRowFocus(t *testing.T) {
	t.Parallel()
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Page: 2, Revision: "old", Row: "NOUN:haus"},
		Query:    domain.VocabularyBrowseQuery{Page: 2},
		Page:     domain.VocabularyBrowsePage{CorpusRevision: "loaded"},
	}
	assert.Equal(t, "/de/corpus/vocabulary?page=2&rev=loaded", view.bulkBack())
}

// The Vocabulary address carries an optional row focus, omitted from built
// links when empty (decisions G2).
func TestVocabularyAddressCarriesRowFocus(t *testing.T) {
	t.Parallel()
	t.Run("an empty address has no row", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(nil)
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, 200, status)
		assert.Empty(t, address.Row)
	})
	t.Run("a row focus round trips in the canonical address", func(t *testing.T) {
		address, problem, status := parseVocabularyAddress(map[string][]string{
			"page": {"2"}, "rev": {"r"}, "row": {"NOUN:haus"},
		})
		require.Equal(t, vocabularyReady, problem)
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, vocabularyAddress{Page: 2, Revision: "r", Row: "NOUN:haus"}, address)
		assert.Equal(t, "/de/corpus/vocabulary?page=2&rev=r&row=NOUN%3Ahaus", vocabularyURL("de", address))
	})
	t.Run("a first page row focus omits page and revision", func(t *testing.T) {
		address, problem, _ := parseVocabularyAddress(map[string][]string{"row": {"NOUN:haus"}, "rev": {""}, "page": {"1"}})
		require.Equal(t, vocabularyReady, problem)
		assert.Equal(t, "/de/corpus/vocabulary?row=NOUN%3Ahaus", vocabularyURL("de", address))
	})
}

// markKnownBack is the Vocabulary list address at its current page and loaded
// evidence revision, focusing the row, never the stale request revision.
func TestVocabularyMarkKnownBackUsesTheLoadedRevision(t *testing.T) {
	t.Parallel()
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Page: 2, Revision: "old"},
		Query:    domain.VocabularyBrowseQuery{Page: 2},
		Page:     domain.VocabularyBrowsePage{CorpusRevision: "loaded"},
	}
	row := domain.VocabularyBrowseRow{CanonicalLemma: "haus", UPOS: "NOUN"}
	assert.Equal(t, "/de/corpus/vocabulary?page=2&rev=loaded&row=NOUN%3Ahaus", view.markKnownBack(row))
}

func renderVocabularyView(t *testing.T, view vocabularyView) string {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, VocabularyListPageView(domain.User{Username: "learner"}, "csrf", view).Render(context.Background(), &output))
	return output.String()
}

// A returning row action focuses its row; when the row is gone the Book word
// list's missing-row message shows and the results heading takes focus
// (decisions G5–G6).
func TestVocabularyFocusRowOnReturn(t *testing.T) {
	t.Parallel()
	page := domain.VocabularyBrowsePage{
		Language: "de", Total: 1, AnalyzedBooks: 1, CorpusRevision: "rev-1",
		Books: []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
		Rows:  []domain.VocabularyBrowseRow{{CanonicalLemma: "haus", UPOS: "NOUN", StudyState: domain.VocabularyStudyMature}},
	}
	base := vocabularyView{
		Language: "de", Address: vocabularyAddress{Page: 1, Revision: "rev-1", Row: "NOUN:haus"}, Page: page,
		Rows: []vocabularyRow{{VocabularyBrowseRow: page.Rows[0], State: studyStateMature}},
	}

	t.Run("a present row takes focus and the heading does not", func(t *testing.T) {
		view := base
		view.FocusRow = "NOUN:haus"
		view.FocusRowFound = true
		html := renderVocabularyView(t, view)
		assert.Contains(t, renderedVocabularyRow(t, html, "haus"), `autofocus`)
		assert.NotRegexp(t, `id="vocabulary-results-heading"[^>]* autofocus`, html)
		assert.NotContains(t, html, `id="vocabulary-focus-row-missing"`)
	})
	t.Run("a missing row shows the shared message and focuses the heading", func(t *testing.T) {
		view := base
		view.FocusRow = "NOUN:weg"
		view.FocusRowFound = false
		html := renderVocabularyView(t, view)
		assert.Regexp(t, `id="vocabulary-results-heading"[^>]* autofocus`, html)
		assert.Contains(t, html, `id="vocabulary-focus-row-missing"`)
		assert.Contains(t, html, "The word you came from is no longer on this page. Your filters and page are restored; no other word was substituted.")
		assert.NotContains(t, renderedVocabularyRow(t, html, "haus"), `autofocus`)
	})
}

// Every Vocabulary state renders the action's notice and Undo receipt, so an
// Undo is never lost on a 409, 404, withheld or failed page (decisions G6).
func TestVocabularyKnownMarkReceiptRendersInEveryState(t *testing.T) {
	t.Parallel()
	const notice = "Marked Haus (noun) known everywhere in German."

	markedStore := func(t *testing.T) (*fixtures.Store, string) {
		t.Helper()
		store := fixtures.NewStore()
		batch, err := store.MarkStudyWordsKnown(t.Context(), fixtures.OwnerID, "de", []domain.StudyItem{
			domain.WordItem("de", "haus", "NOUN", ""),
		}, domain.StudyKnownMarkRow, time.Now())
		require.NoError(t, err)
		require.Equal(t, 1, batch.Count)
		return store, batch.ID
	}
	receiptPath := func(path, batchID, message string) string {
		query := url.Values{"known_batch": {batchID}}
		if message != "" {
			query.Set("message", message)
		}
		if strings.Contains(path, "?") {
			return path + "&" + query.Encode()
		}
		return path + "?" + query.Encode()
	}
	requireReceipt := func(t *testing.T, body, batchID, message string) {
		t.Helper()
		assert.Contains(t, body, message)
		assert.Contains(t, body, `id="vocabulary-known-mark-undo"`)
		assert.Contains(t, body, `action="/study/known-marks/batches/`+batchID+`/undo"`)
		assert.Contains(t, body, `name="back" value="/de/corpus/vocabulary`)
	}

	t.Run("a normal page", func(t *testing.T) {
		store, batchID := markedStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		response := getAs(t, h, receiptPath("/de/corpus/vocabulary", batchID, notice), cookies)
		require.Equal(t, http.StatusOK, response.Code)
		requireReceipt(t, response.Body.String(), batchID, notice)
	})
	t.Run("a batch alone names its notice", func(t *testing.T) {
		store, batchID := markedStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		response := getAs(t, h, receiptPath("/de/corpus/vocabulary", batchID, ""), cookies)
		require.Equal(t, http.StatusOK, response.Code)
		requireReceipt(t, response.Body.String(), batchID, "Marked 1 word known.")
	})
	t.Run("a malformed page returns 400 with the receipt", func(t *testing.T) {
		store, batchID := markedStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		response := getAs(t, h, receiptPath("/de/corpus/vocabulary?page=abc", batchID, notice), cookies)
		require.Equal(t, http.StatusBadRequest, response.Code)
		require.Contains(t, response.Body.String(), "That page is not available")
		requireReceipt(t, response.Body.String(), batchID, notice)
	})
	t.Run("a stale revision returns 409 with the receipt", func(t *testing.T) {
		store, batchID := markedStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		response := getAs(t, h, receiptPath("/de/corpus/vocabulary?rev=stale", batchID, notice), cookies)
		require.Equal(t, http.StatusConflict, response.Code)
		require.Contains(t, response.Body.String(), "Current evidence changed")
		requireReceipt(t, response.Body.String(), batchID, notice)
	})
	t.Run("a page past the end returns 404 with the receipt", func(t *testing.T) {
		store, batchID := markedStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		response := getAs(t, h, receiptPath("/de/corpus/vocabulary?page=9&rev=fixture-current-reading-vocabulary-v1", batchID, notice), cookies)
		require.Equal(t, http.StatusNotFound, response.Code)
		require.Contains(t, response.Body.String(), "That page is not available")
		requireReceipt(t, response.Body.String(), batchID, notice)
	})
	for _, scenario := range []string{fixtures.VocabularyBrowseScenarioCountsUpdating, fixtures.VocabularyBrowseScenarioCountsUnavailable} {
		t.Run("withheld counts "+scenario, func(t *testing.T) {
			store, batchID := markedStore(t)
			require.NoError(t, store.SetVocabularyBrowseScenario(scenario))
			h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
			response := getAs(t, h, receiptPath("/de/corpus/vocabulary", batchID, notice), cookies)
			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Body.String(), "vocabulary-counts-status")
			requireReceipt(t, response.Body.String(), batchID, notice)
		})
	}
	t.Run("a failed read returns 500 with the receipt", func(t *testing.T) {
		var batchID string
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			if store, ok := services.Store.Reading.(*fixtures.Store); ok {
				batch, err := store.MarkStudyWordsKnown(t.Context(), fixtures.OwnerID, "de", []domain.StudyItem{
					domain.WordItem("de", "haus", "NOUN", ""),
				}, domain.StudyKnownMarkRow, time.Now())
				require.NoError(t, err)
				batchID = batch.ID
			}
			services.Store.Reading = failingVocabularyBrowseRead{ReadingStore: services.Store.Reading, err: errors.New("database unavailable")}
		})
		require.NotEmpty(t, batchID)
		response := getAs(t, h, receiptPath("/de/corpus/vocabulary", batchID, notice), cookies)
		require.Equal(t, http.StatusInternalServerError, response.Code)
		require.Contains(t, response.Body.String(), "Words could not be loaded")
		requireReceipt(t, response.Body.String(), batchID, notice)
	})
	t.Run("a stale receipt shows neither its notice nor Undo", func(t *testing.T) {
		store, batchID := markedStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		require.NoError(t, store.UndoStudyKnownMarkBatch(t.Context(), fixtures.OwnerID, batchID, time.Now().Add(time.Minute)))
		response := getAs(t, h, receiptPath("/de/corpus/vocabulary", batchID, notice), cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.NotContains(t, response.Body.String(), `id="vocabulary-known-mark-undo"`)
		assert.NotContains(t, response.Body.String(), notice)
	})
	t.Run("a failed receipt read hides the Undo without failing the page", func(t *testing.T) {
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = knownMarkUndoStore{StudyStore: services.Store.Study, undoableErr: errors.New("database down")}
		})
		response := getAs(t, h, "/de/corpus/vocabulary?known_batch=batch-1&message="+url.QueryEscape(notice), cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.NotContains(t, response.Body.String(), `id="vocabulary-known-mark-undo"`)
		assert.NotContains(t, response.Body.String(), notice)
		assert.NotContains(t, response.Body.String(), "could not be loaded")
	})
}

type failingVocabularyBrowseRead struct {
	ReadingStore
	err error
}

func (s failingVocabularyBrowseRead) ListVocabularyBrowsePage(context.Context, string, string, domain.VocabularyBrowseQuery) (domain.VocabularyBrowsePage, error) {
	return domain.VocabularyBrowsePage{}, s.err
}

// safeVocabularyBack accepts only the local Vocabulary address for the
// submitted language, with an optional query and no fragment, encoded path,
// traversal or trailing slash (decisions G7).
func TestSafeVocabularyBackAllowsOnlyTheSubmittedLanguagesVocabularyAddress(t *testing.T) {
	t.Parallel()
	for _, allowed := range []string{
		"/de/corpus/vocabulary",
		"/de/corpus/vocabulary?page=2",
		"/de/corpus/vocabulary?page=2&rev=r&row=NOUN%3Ahaus",
		"/de/corpus/vocabulary?q=ha&state=in-study",
	} {
		back, ok := safeVocabularyBack(allowed, "de")
		assert.True(t, ok, allowed)
		assert.Equal(t, allowed, back)
	}
	for _, refused := range []string{
		"",
		"://bad",
		"https://evil.test/de/corpus/vocabulary",
		"//evil.test/de/corpus/vocabulary",
		"//user@/de/corpus/vocabulary",
		"foo:/de/corpus/vocabulary",
		"/it/corpus/vocabulary",
		"/de/corpus",
		"/de/corpus/vocabulary/",
		"/de/corpus/vocabulary#study-known-marks-heading",
		"/de/corpus/%76ocabulary",
		"/de/corpus/vocabulary/../vocabulary",
		"/de/corpus/held",
		"de/corpus/vocabulary",
	} {
		_, ok := safeVocabularyBack(refused, "de")
		assert.False(t, ok, refused)
	}
	_, ok := safeVocabularyBack("/de/corpus/vocabulary", "")
	assert.False(t, ok, "an empty submitted language names no Vocabulary page")
}

// vocabularyBack drops the one-time receipt parameters and keeps the list
// position the Undo returns to.
func TestVocabularyBackDropsReceiptParametersAndKeepsTheListPosition(t *testing.T) {
	t.Parallel()
	withPosition := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/de/corpus/vocabulary?known_batch=b&message=Marked&error=oops&page=2&rev=r&row=NOUN%3Ahaus", http.NoBody)
	assert.Equal(t, "/de/corpus/vocabulary?page=2&rev=r&row=NOUN%3Ahaus", vocabularyBack(withPosition, "de"))
	onlyReceipt := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/de/corpus/vocabulary?known_batch=b&message=Marked", http.NoBody)
	assert.Equal(t, "/de/corpus/vocabulary", vocabularyBack(onlyReceipt, "de"))
}

// Paging drops the row focus a returning action carried, so moving to another
// page never reports the old row as missing or focuses the results heading.
func TestVocabularyPagingDropsRowFocus(t *testing.T) {
	t.Parallel()
	view := vocabularyView{
		Language: "de",
		Address:  vocabularyAddress{Page: 2, Revision: "old", Row: "NOUN:haus"},
		Page:     domain.VocabularyBrowsePage{CorpusRevision: "loaded"},
	}
	assert.Equal(t, "/de/corpus/vocabulary?page=3&rev=loaded", vocabularyPageURL(3, view))
}

// A Vocabulary back form returns to its Vocabulary address through
// bookActionPath, as Book detail and held page backs already do.
func TestBookActionPathAcceptsAVocabularyBack(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/known-marks", strings.NewReader(url.Values{
		"language": {"de"}, "back": {"/de/corpus/vocabulary?page=2&rev=r"},
	}.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	assert.Equal(t, "/de/corpus/vocabulary?page=2&rev=r", bookActionPath(request, ""))
}

// The Vocabulary submission page check refuses an unparseable address before
// reading and a failed page read with 503, writing nothing.
func TestVocabularyKnownMarkPageCheckParseAndLoadRefusals(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/known-marks", http.NoBody)
	h := &Handler{services: Services{Store: StoreDependencies{
		Reading: failingVocabularyBrowseRead{
			ReadingStore: &fixtures.Store{}, err: errors.New("database unavailable"),
		},
		VocabularyBooks: &fixtures.Store{},
	}}}
	t.Run("an unparseable address", func(t *testing.T) {
		refusal := h.vocabularyKnownMarkPageCheck(request, "de", "://bad", []string{"NOUN:haus"})
		require.NotNil(t, refusal)
		assert.Equal(t, http.StatusBadRequest, refusal.status)
		assert.Contains(t, refusal.message, "did not come from a word list")
		assert.Equal(t, NavigationCorpus, refusal.navigation)
	})
	t.Run("a malformed filter address keeps the other filters", func(t *testing.T) {
		refusal := h.vocabularyKnownMarkPageCheck(request, "de", "/de/corpus/vocabulary?q=wort&page=abc", []string{"NOUN:haus"})
		require.NotNil(t, refusal)
		assert.Equal(t, http.StatusBadRequest, refusal.status)
		assert.Contains(t, refusal.message, "address is not valid")
		assert.Equal(t, "/de/corpus/vocabulary?q=wort", refusal.back)
	})
	t.Run("a failed page read", func(t *testing.T) {
		refusal := h.vocabularyKnownMarkPageCheck(request, "de", "/de/corpus/vocabulary", []string{"NOUN:haus"})
		require.NotNil(t, refusal)
		assert.Equal(t, http.StatusServiceUnavailable, refusal.status)
		assert.Contains(t, refusal.message, "could not be loaded to check the selection")
		assert.Equal(t, "/de/corpus/vocabulary", refusal.back)
		assert.Equal(t, NavigationCorpus, refusal.navigation)
	})
}

// TestVocabularyKnownMarkReceiptFromHandler covers the handler path itself:
// the receipt is read from the request's query on a normal GET.
func TestVocabularyKnownMarkReceiptFromHandler(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	batch, err := store.MarkStudyWordsKnown(t.Context(), fixtures.OwnerID, "de", []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
	}, domain.StudyKnownMarkRow, time.Now())
	require.NoError(t, err)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
	response := getAs(t, h, "/de/corpus/vocabulary?message="+url.QueryEscape("Undone."), cookies)
	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), "Undone.")
	assert.NotContains(t, response.Body.String(), `id="vocabulary-known-mark-undo"`)
	assert.NotEmpty(t, batch.ID)
}

// A Vocabulary page submission validates the same list the GET serves: the
// selected Books must be the learner's options in the study language and
// Coming up must be offered by the one selected Book.
func TestVocabularyKnownMarkPageCheckValidatesListAvailability(t *testing.T) {
	t.Parallel()
	row := domain.VocabularyBrowseRow{CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1, BookCount: 1}
	page := domain.VocabularyBrowsePage{
		Language: "de", Total: 1, CorpusRevision: "rev-1", Rows: []domain.VocabularyBrowseRow{row},
		Books:         []domain.VocabularyBrowseBook{{ID: "started", Title: "Started", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
		AnalyzedBooks: 1,
	}
	options := []domain.MyBook{
		startedAnalyzedVocabularyBook("started", "Started"),
		startedAnalyzedVocabularyBook("started-2", "Second Started"),
		{Book: domain.Book{ID: "to-read", Title: "To Read", LanguageTag: "de"}},
	}
	store := vocabularyUpcomingStore{Store: fixtures.NewStore(), options: options, page: page}
	h := &Handler{services: browseTestServices(store)}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/known-marks", http.NoBody)
	words := []string{"NOUN:haus"}

	t.Run("the available Book and offered Coming up pass", func(t *testing.T) {
		refusal := h.vocabularyKnownMarkPageCheck(request, "de", "/de/corpus/vocabulary?book=started&rev=rev-1", words)
		assert.Nil(t, refusal)
		refusal = h.vocabularyKnownMarkPageCheck(request, "de", "/de/corpus/vocabulary?book=started&rev=rev-1&upcoming=1", words)
		assert.Nil(t, refusal)
	})
	t.Run("an unavailable, foreign or other-language Book is refused with 404", func(t *testing.T) {
		for _, back := range []string{
			"/de/corpus/vocabulary?book=started&book=missing&q=ha&page=2&rev=rev-1&row=NOUN%3Ahaus",
			"/de/corpus/vocabulary?book=another-owners-book&rev=rev-1",
		} {
			refusal := h.vocabularyKnownMarkPageCheck(request, "de", back, words)
			require.NotNil(t, refusal, back)
			assert.Equal(t, http.StatusNotFound, refusal.status, back)
			assert.Contains(t, refusal.message, "Those Books are not available", back)
			assert.Contains(t, refusal.message, "Nothing was changed", back)
			assert.NotContains(t, refusal.back, "missing", back)
			assert.NotContains(t, refusal.back, "another-owners-book", back)
			assert.Equal(t, NavigationCorpus, refusal.navigation, back)
		}
	})
	t.Run("unoffered Coming up is refused with 400 and drops only upcoming", func(t *testing.T) {
		refusal := h.vocabularyKnownMarkPageCheck(request, "de", "/de/corpus/vocabulary?book=started&book=started-2&sort=lemma&upcoming=1&page=2&rev=old", words)
		require.NotNil(t, refusal)
		assert.Equal(t, http.StatusBadRequest, refusal.status)
		assert.Contains(t, refusal.message, "The Coming up view is not available")
		assert.Contains(t, refusal.message, "Nothing was changed")
		assert.Equal(t, "/de/corpus/vocabulary?book=started&book=started-2&sort=lemma", refusal.back)
		assert.Equal(t, NavigationCorpus, refusal.navigation)
	})
	t.Run("a failed Book options read refuses before reading the list", func(t *testing.T) {
		failing := &Handler{services: browseTestServices(vocabularyOptionsFailStore{Store: fixtures.NewStore(), err: errors.New("database unavailable")})}
		refusal := failing.vocabularyKnownMarkPageCheck(request, "de", "/de/corpus/vocabulary?book=started&rev=rev-1", words)
		require.NotNil(t, refusal)
		assert.Equal(t, http.StatusServiceUnavailable, refusal.status)
		assert.Contains(t, refusal.message, "could not be loaded to check the selection")
	})
}

type vocabularyOptionsFailStore struct {
	*fixtures.Store
	err error
}

func (s vocabularyOptionsFailStore) ListVocabularyBrowseBooks(context.Context, string, string) ([]domain.MyBook, error) {
	return nil, s.err
}
