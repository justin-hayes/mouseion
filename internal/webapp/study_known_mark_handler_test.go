package webapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func knownMarkForm(csrf, language, word, back string) url.Values {
	return knownMarkFormWords(csrf, language, back, word)
}

func knownMarkFormWords(csrf, language, back string, words ...string) url.Values {
	return url.Values{
		"csrf_token": {csrf}, "language": {language}, "word": words, "back": {back},
	}
}

// knownMarkErrorStore answers the one write the mark route makes.
type knownMarkErrorStore struct {
	StudyStore
	err error
}

func (s knownMarkErrorStore) MarkStudyWordsKnown(context.Context, string, string, []domain.StudyItem, time.Time) (domain.StudyKnownMarkBatch, error) {
	return domain.StudyKnownMarkBatch{}, s.err
}

func (s knownMarkErrorStore) MarkStudyCardKnown(context.Context, string, domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error) {
	return domain.StudyKnownMarkBatch{}, s.err
}

func (s knownMarkErrorStore) UnmarkStudyWords(context.Context, string, string, []domain.StudyItem, time.Time) (domain.StudyKnownMarkBatch, error) {
	return domain.StudyKnownMarkBatch{}, s.err
}

func fixtureDiscards(t *testing.T, store *fixtures.Store) []domain.StudyDiscard {
	t.Helper()
	discards, err := store.ListStudyDiscards(context.Background(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	return discards
}

func TestStudyKnownMarkRefusesAForgedMalformedOrUnknownRequest(t *testing.T) {
	t.Parallel()
	runStudyKnownMarkRefusals(t, "/study/known-marks")
}

func TestStudyUnmarkRefusesAForgedMalformedOrUnknownRequest(t *testing.T) {
	t.Parallel()
	runStudyKnownMarkRefusals(t, "/study/known-marks/unmark")
}

func runStudyKnownMarkRefusals(t *testing.T, path string) {
	t.Helper()
	back := "/books/" + fixtures.BookID
	t.Run("a forged token is refused", func(t *testing.T) {
		h, cookies, _, store := readingFixtureSession(t)
		response := readingTestRequest(t, h, path, knownMarkForm("forged", "de", "NOUN:haus", back), cookies)
		assert.Equal(t, http.StatusForbidden, response.Code)
		assert.Empty(t, fixtureDiscards(t, store))
	})
	t.Run("malformed words are bad requests", func(t *testing.T) {
		h, cookies, csrf, store := readingFixtureSession(t)
		cases := map[string]url.Values{
			"missing word":                   {"csrf_token": {csrf}, "language": {"de"}, "back": {back}},
			"empty word":                     knownMarkForm(csrf, "de", "", back),
			"empty lemma":                    knownMarkForm(csrf, "de", "NOUN:", back),
			"empty upos":                     knownMarkForm(csrf, "de", ":haus", back),
			"an Idiom":                       knownMarkForm(csrf, "de", ":ins gras beissen", back),
			"no separator":                   knownMarkForm(csrf, "de", "haus", back),
			"empty lemma with discriminator": knownMarkForm(csrf, "de", "NOUN::furniture", back),
		}
		tooMany := make([]string, domain.VocabularyBrowsePageSize+1)
		for i := range tooMany {
			tooMany[i] = fmt.Sprintf("NOUN:wort%02d", i)
		}
		cases["more than a page of words"] = knownMarkFormWords(csrf, "de", back, tooMany...)
		for name, form := range cases {
			t.Run(name, func(t *testing.T) {
				response := readingTestRequest(t, h, path, form, cookies)
				assert.Equal(t, http.StatusBadRequest, response.Code, name)
			})
		}
		assert.Empty(t, fixtureDiscards(t, store))
	})
	t.Run("an unserved language is not found", func(t *testing.T) {
		h, cookies, csrf, store := readingFixtureSessionWith(t, func(services *Services) {
			services.StudyAvailable = func(language string) bool { return language == "de" }
		})
		response := readingTestRequest(t, h, path, knownMarkForm(csrf, "it", "NOUN:haus", back), cookies)
		assert.Equal(t, http.StatusNotFound, response.Code)
		assert.Empty(t, fixtureDiscards(t, store))
	})
	t.Run("a store failure is a server error", func(t *testing.T) {
		h, cookies, csrf, store := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = knownMarkErrorStore{StudyStore: services.Store.Study, err: errors.New("database down")}
		})
		response := readingTestRequest(t, h, path, knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
		assert.Empty(t, fixtureDiscards(t, store))
	})
}

// A bulk Mark or Unmark of one to a page of words applies in one batch: the
// notice counts what applied, a repeated Mark says nothing applied and offers
// no Undo, and an Idiom identity is skipped rather than marked (ADR 0206 §8).
func TestStudyKnownMarkBulkMarksAndUnmarksWordsAndSkipsAnIdiom(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	back := "/books/" + fixtures.BookID

	marked := readingTestRequest(t, h, "/study/known-marks",
		knownMarkFormWords(csrf, "de", back, "VERB:gehen", "NOUN:haus", "VERB:lesen"), cookies)
	require.Equal(t, http.StatusSeeOther, marked.Code)
	location, err := url.Parse(marked.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "Marked 3 words known", location.Query().Get("message"))
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)
	discards := fixtureDiscards(t, store)
	require.Len(t, discards, 3)
	for _, discard := range discards {
		assert.Equal(t, domain.StudyDiscardMarkedKnown, discard.Disposition)
	}

	// Marking the same page known again changes nothing and offers no Undo.
	again := readingTestRequest(t, h, "/study/known-marks",
		knownMarkFormWords(csrf, "de", back, "VERB:gehen", "NOUN:haus", "VERB:lesen"), cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	againLocation, err := url.Parse(again.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "No words to mark", againLocation.Query().Get("message"))
	assert.Empty(t, againLocation.Query().Get("known_batch"))
	assert.Len(t, fixtureDiscards(t, store), 3)

	// Unmark applies to Marked known words and skips an Idiom identity.
	unmarked := readingTestRequest(t, h, "/study/known-marks/unmark",
		knownMarkFormWords(csrf, "de", back, "NOUN:haus", "VERB:lesen", "IDIOM:ins gras beissen"), cookies)
	require.Equal(t, http.StatusSeeOther, unmarked.Code)
	unmarkedLocation, err := url.Parse(unmarked.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "Unmarked 2 words", unmarkedLocation.Query().Get("message"))
	assert.NotEmpty(t, unmarkedLocation.Query().Get("known_batch"))
	require.Len(t, fixtureDiscards(t, store), 1)
	assert.Equal(t, domain.WordItem("de", "gehen", "VERB", ""), fixtureDiscards(t, store)[0].StudyItem)

	// Unmarking a word that is not Marked known applies to nothing and offers no Undo.
	none := readingTestRequest(t, h, "/study/known-marks/unmark",
		knownMarkFormWords(csrf, "de", back, "NOUN:haus", "IDIOM:ins gras beissen"), cookies)
	require.Equal(t, http.StatusSeeOther, none.Code)
	noneLocation, err := url.Parse(none.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "No words to unmark", noneLocation.Query().Get("message"))
	assert.Empty(t, noneLocation.Query().Get("known_batch"))
	assert.Len(t, fixtureDiscards(t, store), 1)

	// An Idiom posted with a markable word is skipped, and the one word keeps
	// the singular notice.
	h, cookies, csrf, store = readingFixtureSession(t)
	mixed := readingTestRequest(t, h, "/study/known-marks",
		knownMarkFormWords(csrf, "de", back, "NOUN:haus", "IDIOM:ins gras beissen"), cookies)
	require.Equal(t, http.StatusSeeOther, mixed.Code)
	mixedLocation, err := url.Parse(mixed.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "Marked Haus (noun) known everywhere in German.", mixedLocation.Query().Get("message"))
	assert.NotEmpty(t, mixedLocation.Query().Get("known_batch"))
	require.Len(t, fixtureDiscards(t, store), 1)
	assert.Equal(t, domain.WordItem("de", "haus", "NOUN", ""), fixtureDiscards(t, store)[0].StudyItem)

	// An Idiom alone is skipped and creates no batch.
	onlyIdiom := readingTestRequest(t, h, "/study/known-marks",
		knownMarkFormWords(csrf, "de", back, "IDIOM:ins gras beissen"), cookies)
	require.Equal(t, http.StatusSeeOther, onlyIdiom.Code)
	onlyIdiomLocation, err := url.Parse(onlyIdiom.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "No words to mark", onlyIdiomLocation.Query().Get("message"))
	assert.Empty(t, onlyIdiomLocation.Query().Get("known_batch"))
	assert.Len(t, fixtureDiscards(t, store), 1)
}

func TestStudyKnownMarkNoticeWording(t *testing.T) {
	t.Parallel()
	word := domain.WordItem("de", "haus", "NOUN", "")
	assert.Equal(t, "Marked Haus (noun) known everywhere in German.",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 1, Items: []domain.StudyItem{word}}))
	assert.Equal(t, "Marked 3 words known",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 3, Items: []domain.StudyItem{word, word, word}}))
	assert.Equal(t, "Marked 3 words known. 1 Discarded words skipped",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 3, Items: []domain.StudyItem{word, word, word}, SkippedDiscarded: 1}))
	assert.Equal(t, "Marked Haus (noun) known everywhere in German. 2 Discarded words skipped",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 1, Items: []domain.StudyItem{word}, SkippedDiscarded: 2}))
	assert.Equal(t, "Unmarked Haus (noun); Study can offer it again.",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionUnmark, Count: 1, Items: []domain.StudyItem{word}}))
	assert.Equal(t, "Unmarked 2 words",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionUnmark, Count: 2, Items: []domain.StudyItem{word, word}}))
	assert.Equal(t, "No words to mark",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark}))
	assert.Equal(t, "No words to unmark",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionUnmark}))
}

func TestStudyKnownMarkMarksAWordAndReturnsToTheCurrentListPosition(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	back := "/books/" + fixtures.BookID + "?q=ha&rev=fixture-current-reading-vocabulary-v1&row=NOUN%3Ahaus"
	response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/books/"+fixtures.BookID, location.Path)
	query := location.Query()
	assert.Equal(t, "ha", query.Get("q"))
	assert.Equal(t, "fixture-current-reading-vocabulary-v1", query.Get("rev"))
	assert.Equal(t, "NOUN:haus", query.Get("row"))
	assert.Equal(t, "Marked Haus (noun) known everywhere in German.", query.Get("message"))

	discards := fixtureDiscards(t, store)
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	assert.Equal(t, domain.WordItem("de", "haus", "NOUN", ""), discards[0].StudyItem)

	page := performReadingRequest(t, h, http.MethodGet, location.RequestURI(), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Marked Haus (noun) known everywhere in German.")
	row := renderedBookWordRow(t, body, "haus")
	assert.Contains(t, row, `data-study-state>Marked known</span>`)
	assert.Contains(t, row, `book-word__dot--marked-known`)
	assert.Contains(t, row, `action="/study/known-marks/unmark"`)
	assert.Contains(t, row, `aria-label="Unmark Haus (noun)"`)

	filtered := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?state=marked-known", nil, cookies)
	require.Equal(t, http.StatusOK, filtered.Code)
	filteredBody := filtered.Body.String()
	assert.Contains(t, filteredBody, `data-study-state>Marked known</span>`)
	assert.Contains(t, filteredBody, `1 word in this Book · Marked known`)
	assert.Contains(t, filteredBody, `<option value="marked-known" selected>Marked known</option>`)

	// A repeated tap is a no-op and changes nothing more.
	again := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Len(t, fixtureDiscards(t, store), 1)
}

func TestStudyKnownUnmarkUnmarksAWordAndReturnsToTheCurrentListPosition(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	back := "/books/" + fixtures.BookID + "?q=ha&rev=fixture-current-reading-vocabulary-v1&row=NOUN%3Ahaus"
	marked := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, marked.Code)
	require.Len(t, fixtureDiscards(t, store), 1)

	response := readingTestRequest(t, h, "/study/known-marks/unmark", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/books/"+fixtures.BookID, location.Path)
	query := location.Query()
	assert.Equal(t, "ha", query.Get("q"))
	assert.Equal(t, "fixture-current-reading-vocabulary-v1", query.Get("rev"))
	assert.Equal(t, "NOUN:haus", query.Get("row"))
	assert.Equal(t, "Unmarked Haus (noun); Study can offer it again.", query.Get("message"))
	assert.Empty(t, fixtureDiscards(t, store), "the Marked known row is deleted")

	page := performReadingRequest(t, h, http.MethodGet, location.RequestURI(), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Unmarked Haus (noun); Study can offer it again.")
	row := renderedBookWordRow(t, body, "haus")
	assert.Contains(t, row, `data-study-state>Mature</span>`)
	assert.Contains(t, row, `action="/study/known-marks"`)
	assert.NotContains(t, row, `/study/known-marks/unmark`)

	// A repeated Unmark changes nothing more.
	again := readingTestRequest(t, h, "/study/known-marks/unmark", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Empty(t, fixtureDiscards(t, store))
}

// knownMarkUndoStore answers the Undo read and write with canned values, so a
// handler test can exercise the refusals and failures.
type knownMarkUndoStore struct {
	StudyStore
	batch       domain.StudyKnownMarkBatch
	undoable    bool
	undoableErr error
	undoErr     error
}

func (s knownMarkUndoStore) StudyKnownMarkBatchUndoable(context.Context, string, string) (domain.StudyKnownMarkBatch, bool, error) {
	return s.batch, s.undoable, s.undoableErr
}

func (s knownMarkUndoStore) UndoStudyKnownMarkBatch(context.Context, string, string, time.Time) error {
	return s.undoErr
}

func knownMarkUndoForm(csrf, language, back string) url.Values {
	return url.Values{"csrf_token": {csrf}, "language": {language}, "back": {back}}
}

// Marking a word from Words in this book returns with the batch whose Undo the
// page offers, and posting that Undo reverses it and returns to the list with
// the notice "Undone." (ADR 0206 §8).
func TestStudyKnownMarkUndoReversesTheBatchAndReturnsToTheList(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	back := "/books/" + fixtures.BookID + "?q=ha&rev=fixture-current-reading-vocabulary-v1&row=NOUN%3Ahaus"
	marked := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, marked.Code)
	location, err := url.Parse(marked.Header().Get("Location"))
	require.NoError(t, err)
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)

	page := performReadingRequest(t, h, http.MethodGet, location.RequestURI(), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Marked Haus (noun) known everywhere in German.")
	assert.Contains(t, body, `id="book-known-mark-undo"`)
	assert.Contains(t, body, `action="/study/known-marks/batches/`+batchID+`/undo"`)
	assert.Contains(t, body, `name="back" value="/books/`+fixtures.BookID+`?q=ha&amp;rev=fixture-current-reading-vocabulary-v1&amp;row=NOUN%3Ahaus"`)

	// The batch alone names what it did when the page has no message.
	onlyBatch := performReadingRequest(t, h, http.MethodGet, "/books/"+fixtures.BookID+"?known_batch="+url.QueryEscape(batchID), nil, cookies)
	require.Equal(t, http.StatusOK, onlyBatch.Code)
	assert.Contains(t, onlyBatch.Body.String(), "Marked 1 word known.")
	assert.Contains(t, onlyBatch.Body.String(), `action="/study/known-marks/batches/`+batchID+`/undo"`)

	undo := readingTestRequest(t, h, "/study/known-marks/batches/"+batchID+"/undo", knownMarkUndoForm(csrf, "de", back), cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/books/"+fixtures.BookID, undoLocation.Path)
	assert.Equal(t, "ha", undoLocation.Query().Get("q"))
	assert.Equal(t, "fixture-current-reading-vocabulary-v1", undoLocation.Query().Get("rev"))
	assert.Equal(t, "NOUN:haus", undoLocation.Query().Get("row"))
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	assert.Empty(t, undoLocation.Query().Get("known_batch"))
	assert.Empty(t, fixtureDiscards(t, store), "Undo deletes the Marked known row")

	// The old batch link renders no Undo form and no error.
	old := performReadingRequest(t, h, http.MethodGet, "/books/"+fixtures.BookID+"?known_batch="+url.QueryEscape(batchID), nil, cookies)
	require.Equal(t, http.StatusOK, old.Code)
	assert.NotContains(t, old.Body.String(), `id="book-known-mark-undo"`)
}

// The Undo route refuses a forged CSRF with 403, an unserved language, a
// missing batch or another learner's batch with 404, and a batch no longer
// undoable with 409 (ADR 0206 §8).
func TestStudyKnownMarkUndoRefusesAForgedForeignOrStaleBatch(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	back := "/books/" + fixtures.BookID
	mark := func(word string) string {
		t.Helper()
		response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", word, back), cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID)
		return batchID
	}
	first := mark("NOUN:haus")
	path := "/study/known-marks/batches/" + first + "/undo"

	t.Run("a forged token", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, path, knownMarkUndoForm("forged", "de", back), cookies).Code)
	})
	t.Run("an unserved language", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, path, knownMarkUndoForm(csrf, "xx", back), cookies).Code)
	})
	t.Run("an unknown or non-uuid batch", func(t *testing.T) {
		for _, id := range []string{"00000000-0000-4000-8000-000000000001", "not-a-batch"} {
			assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/known-marks/batches/"+id+"/undo", knownMarkUndoForm(csrf, "de", back), cookies).Code, id)
		}
	})
	t.Run("another learner's batch", func(t *testing.T) {
		foreign, err := store.MarkStudyWordsKnown(t.Context(), "other-learner", "de", []domain.StudyItem{domain.WordItem("de", "buch", "NOUN", "")}, clock.Now())
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/known-marks/batches/"+foreign.ID+"/undo", knownMarkUndoForm(csrf, "de", back), cookies).Code)
	})
	t.Run("a batch another Study action followed", func(t *testing.T) {
		_ = mark("NOUN:lesen")
		assert.Equal(t, http.StatusConflict, readingTestRequest(t, h, path, knownMarkUndoForm(csrf, "de", back), cookies).Code)
		// The Book detail page silently offers no Undo for the closed batch.
		closed := performReadingRequest(t, h, http.MethodGet, "/books/"+fixtures.BookID+"?known_batch="+url.QueryEscape(first), nil, cookies)
		require.Equal(t, http.StatusOK, closed.Code)
		assert.NotContains(t, closed.Body.String(), `id="book-known-mark-undo"`)
	})
	assert.Len(t, fixtureDiscards(t, store), 2, "every refused Undo changes nothing")
}

// A failed Undo read or write is a server error; a race refusing the write is
// 404 or 409 and changes nothing.
func TestStudyKnownMarkUndoReportsFailures(t *testing.T) {
	t.Parallel()
	back := "/books/" + fixtures.BookID
	batch := domain.StudyKnownMarkBatch{ID: "batch-1", Language: "de", Action: domain.StudyKnownMarkActionMark, Count: 1}
	cases := []struct {
		name     string
		store    func(StudyStore) StudyStore
		wantCode int
	}{
		{"the read fails", func(inner StudyStore) StudyStore {
			return knownMarkUndoStore{StudyStore: inner, undoableErr: errors.New("database down")}
		}, http.StatusInternalServerError},
		{"a foreign batch language", func(inner StudyStore) StudyStore {
			wrong := batch
			wrong.Language = "it"
			return knownMarkUndoStore{StudyStore: inner, batch: wrong, undoable: true}
		}, http.StatusNotFound},
		{"the write races with another action", func(inner StudyStore) StudyStore {
			return knownMarkUndoStore{StudyStore: inner, batch: batch, undoable: true, undoErr: domain.ErrStudyStale}
		}, http.StatusConflict},
		{"the write finds the batch gone", func(inner StudyStore) StudyStore {
			return knownMarkUndoStore{StudyStore: inner, batch: batch, undoable: true, undoErr: domain.ErrNotFound}
		}, http.StatusNotFound},
		{"the write fails", func(inner StudyStore) StudyStore {
			return knownMarkUndoStore{StudyStore: inner, batch: batch, undoable: true, undoErr: errors.New("database down")}
		}, http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cookies, csrf, _ := readingFixtureSessionWith(t, func(services *Services) {
				services.Store.Study = tc.store(services.Store.Study)
			})
			response := readingTestRequest(t, h, "/study/known-marks/batches/batch-1/undo", knownMarkUndoForm(csrf, "de", back), cookies)
			assert.Equal(t, tc.wantCode, response.Code)
		})
	}

	t.Run("the Book detail page reports a failed read", func(t *testing.T) {
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = knownMarkUndoStore{StudyStore: services.Store.Study, undoableErr: errors.New("database down")}
		})
		response := performReadingRequest(t, h, http.MethodGet, "/books/"+fixtures.BookID+"?known_batch=batch-1", nil, cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
}

func TestStudyKnownMarkBackIsNeverAnOpenRedirect(t *testing.T) {
	t.Parallel()
	for _, back := range []string{
		"https://evil.test/books/" + fixtures.BookID,
		"//evil.test/books/" + fixtures.BookID,
		"/books/" + fixtures.BookID + "/extra",
		"/books/" + fixtures.BookID + "#fragment",
		"/activity",
	} {
		t.Run(back, func(t *testing.T) {
			h, cookies, csrf, store := readingFixtureSession(t)
			response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			location, err := url.Parse(response.Header().Get("Location"))
			require.NoError(t, err)
			assert.Empty(t, location.Host)
			assert.NotContains(t, response.Header().Get("Location"), "evil.test")
			assert.False(t, strings.HasPrefix(location.Path, "/books/"+fixtures.BookID+"/"))
			assert.Equal(t, "Marked Haus (noun) known everywhere in German.", location.Query().Get("message"))
			assert.Len(t, fixtureDiscards(t, store), 1)
		})
	}
}
