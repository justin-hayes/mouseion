package webapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// knownMarkBookBack is the fixture Book's word list at its served evidence
// revision, the list a Mark as known or Unmark form is bound to.
var knownMarkBookBack = "/books/" + fixtures.BookID + "?rev=fixture-current-reading-vocabulary-v1"

// knownMarkVocabularyBack is the fixture Book's Vocabulary list at its served
// evidence revision, the list a Mark as known or Unmark form is bound to.
var knownMarkVocabularyBack = "/de/corpus/vocabulary?book=" + fixtures.BookID + "&rev=fixture-current-reading-vocabulary-v1"

// knownMarkForm is a row's own Mark as known or Unmark form for one word.
func knownMarkForm(csrf, language, word, back string) url.Values {
	form := knownMarkFormWords(csrf, language, back, word)
	form.Set("scope", "row")
	return form
}

// discardFixtureWord puts the word in study as Mature and discards it, so the
// Book's word list shows it Discarded.
func discardFixtureWord(t *testing.T, store *fixtures.Store, lemma string, upos domain.UPOS, now time.Time) domain.StudyDiscard {
	t.Helper()
	identity := domain.WordItem("de", lemma, upos, "")
	id := store.SeedMatureStudyWord(fixtures.OwnerID, identity, domain.StudyMaterialReadyContent{
		Sentence: "Das " + lemma + " ist da.", TargetWord: lemma, Gloss: lemma, SentenceTranslation: "It is there.",
	}, now)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	var reps int64
	for _, word := range progress {
		if word.ID == id {
			reps = word.Memory.Reps
		}
	}
	discard, err := store.DiscardStudyItem(t.Context(), fixtures.OwnerID, domain.StudyDiscardRecord{ProgressID: id, ExpectedReps: reps, DiscardedAt: now})
	require.NoError(t, err)
	return discard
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

func (s knownMarkErrorStore) MarkStudyWordsKnown(context.Context, string, string, []domain.StudyItem, domain.StudyKnownMarkScope, time.Time) (domain.StudyKnownMarkBatch, error) {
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
	back := knownMarkVocabularyBack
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
		cases["duplicate words"] = knownMarkFormWords(csrf, "de", back, "NOUN:haus", "NOUN:haus")
		cases["a row's control with two words"] = url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "back": {back}, "scope": {"row"}, "word": {"NOUN:haus", "VERB:lesen"},
		}
		for name, form := range cases {
			t.Run(name, func(t *testing.T) {
				response := readingTestRequest(t, h, path, form, cookies)
				assert.Equal(t, http.StatusBadRequest, response.Code, name)
				assert.Contains(t, response.Body.String(), "Nothing was changed", "the refusal explains itself")
				assert.Contains(t, response.Body.String(), `id="known-mark-refused-back"`, "and leads back to the list")
			})
		}
		assert.Empty(t, fixtureDiscards(t, store))
	})
	t.Run("an empty or oversized selection says what to do", func(t *testing.T) {
		h, cookies, csrf, _ := readingFixtureSession(t)
		empty := readingTestRequest(t, h, path, url.Values{"csrf_token": {csrf}, "language": {"de"}, "back": {back}, "scope": {"page"}}, cookies)
		require.Equal(t, http.StatusBadRequest, empty.Code)
		assert.Contains(t, empty.Body.String(), "Select at least one word.")
		assert.Contains(t, empty.Body.String(), `href="/de/corpus/vocabulary?book=`+fixtures.BookID+`&amp;rev=fixture-current-reading-vocabulary-v1"`)
		tooMany := make([]string, domain.VocabularyBrowsePageSize+1)
		for i := range tooMany {
			tooMany[i] = fmt.Sprintf("NOUN:wort%02d", i)
		}
		oversized := readingTestRequest(t, h, path, knownMarkFormWords(csrf, "de", back, tooMany...), cookies)
		require.Equal(t, http.StatusBadRequest, oversized.Code)
		assert.Contains(t, oversized.Body.String(), "Select at most 25 words")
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
	back := knownMarkVocabularyBack
	corpusBack := "/de/corpus/held#study-known-marks-heading"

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

	// Unmark from the held page applies to Marked known words and skips an
	// Idiom identity.
	unmarked := readingTestRequest(t, h, "/study/known-marks/unmark",
		knownMarkFormWords(csrf, "de", corpusBack, "NOUN:haus", "VERB:lesen", "IDIOM:ins gras beissen"), cookies)
	require.Equal(t, http.StatusSeeOther, unmarked.Code)
	unmarkedLocation, err := url.Parse(unmarked.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "Unmarked 2 words", unmarkedLocation.Query().Get("message"))
	assert.NotEmpty(t, unmarkedLocation.Query().Get("known_batch"))
	require.Len(t, fixtureDiscards(t, store), 1)
	assert.Equal(t, domain.WordItem("de", "gehen", "VERB", ""), fixtureDiscards(t, store)[0].StudyItem)

	// Unmarking a word that is not Marked known applies to nothing and offers no Undo.
	none := readingTestRequest(t, h, "/study/known-marks/unmark",
		knownMarkFormWords(csrf, "de", corpusBack, "NOUN:haus", "IDIOM:ins gras beissen"), cookies)
	require.Equal(t, http.StatusSeeOther, none.Code)
	noneLocation, err := url.Parse(none.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "No words to unmark", noneLocation.Query().Get("message"))
	assert.Empty(t, noneLocation.Query().Get("known_batch"))
	assert.Len(t, fixtureDiscards(t, store), 1)

	// A word the Book's list does not show, such as an Idiom, refuses the
	// whole submission: nothing is marked.
	h, cookies, csrf, store = readingFixtureSession(t)
	mixed := readingTestRequest(t, h, "/study/known-marks",
		knownMarkFormWords(csrf, "de", back, "NOUN:haus", "IDIOM:ins gras beissen"), cookies)
	require.Equal(t, http.StatusConflict, mixed.Code)
	assert.Contains(t, mixed.Body.String(), "A selected word is not on this page of the list any more.")
	assert.Empty(t, fixtureDiscards(t, store))
}

func TestStudyKnownMarkNoticeWording(t *testing.T) {
	t.Parallel()
	word := domain.WordItem("de", "haus", "NOUN", "")
	assert.Equal(t, "Marked Haus (noun) known everywhere in German.",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 1, Items: []domain.StudyItem{word}}))
	assert.Equal(t, "Marked 3 words known",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, Count: 3, Items: []domain.StudyItem{word, word, word}}))
	assert.Equal(t, "Marked 3 words known. 1 Discarded word skipped",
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
	assert.Equal(t, "No words to mark. 2 Discarded words skipped",
		studyKnownMarkNotice("de", domain.StudyKnownMarkBatch{Action: domain.StudyKnownMarkActionMark, SkippedDiscarded: 2}),
		"an all-Discarded selection still reports what it skipped")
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

// A submitted Book word-list back is trimmed before validation and the
// redirect uses that normalized value instead of falling back to Reading.
func TestStudyKnownMarkRedirectUsesTrimmedBookBack(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	back := "  /books/" + fixtures.BookID + "?rev=fixture-current-reading-vocabulary-v1  "
	response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/books/"+fixtures.BookID, location.Path)
	assert.Equal(t, "fixture-current-reading-vocabulary-v1", location.Query().Get("rev"))
	require.Len(t, fixtureDiscards(t, store), 1)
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
	back := knownMarkVocabularyBack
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
		foreign, err := store.MarkStudyWordsKnown(t.Context(), "other-learner", "de", []domain.StudyItem{domain.WordItem("de", "buch", "NOUN", "")}, domain.StudyKnownMarkRow, clock.Now())
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/known-marks/batches/"+foreign.ID+"/undo", knownMarkUndoForm(csrf, "de", back), cookies).Code)
	})
	t.Run("a batch another Study action followed", func(t *testing.T) {
		_ = mark("VERB:lesen")
		assert.Equal(t, http.StatusConflict, readingTestRequest(t, h, path, knownMarkUndoForm(csrf, "de", back), cookies).Code)
		// The Vocabulary page silently offers no Undo for the closed batch.
		closed := performReadingRequest(t, h, http.MethodGet, back+"&known_batch="+url.QueryEscape(first), nil, cookies)
		require.Equal(t, http.StatusOK, closed.Code)
		assert.NotContains(t, closed.Body.String(), `id="vocabulary-known-mark-undo"`)
	})
	assert.Len(t, fixtureDiscards(t, store), 2, "every refused Undo changes nothing")
}

// Undo validates its back before writing: retired Corpus addresses, another
// language's list, malformed query encoding and other invalid addresses are
// refused with 400 and leave the batch and Study state unchanged, while a valid
// Vocabulary address returns there with "Undone.".
func TestStudyKnownMarkUndoValidatesBackBeforeWriting(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	mark := func(word string) string {
		t.Helper()
		response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", word, knownMarkVocabularyBack), cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID)
		return batchID
	}
	batchID := mark("NOUN:haus")
	path := "/study/known-marks/batches/" + batchID + "/undo"
	for _, back := range []string{
		"/de/corpus#study-known-marks-heading",
		"/de/corpus/concordance?term=haus#study-known-marks-heading",
		"/it/corpus/vocabulary",
		"/it/corpus/held#study-known-marks-heading",
		"/de/corpus/vocabulary?book=%ZZ",
		"https://evil.test/de/corpus/vocabulary",
	} {
		t.Run(back, func(t *testing.T) {
			response := readingTestRequest(t, h, path, knownMarkUndoForm(csrf, "de", back), cookies)
			require.Equal(t, http.StatusBadRequest, response.Code, back)
			body := response.Body.String()
			assert.Contains(t, body, "did not come from a word list in this language", back)
			assert.Contains(t, body, `id="known-mark-refused-back"`, back)
			require.Len(t, fixtureDiscards(t, store), 1, "the refused Undo changes nothing")
			assert.Equal(t, domain.StudyDiscardMarkedKnown, fixtureDiscards(t, store)[0].Disposition)
		})
	}
	valid := "/de/corpus/vocabulary?page=1"
	response := readingTestRequest(t, h, path, knownMarkUndoForm(csrf, "de", valid), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path)
	assert.Equal(t, "Undone.", location.Query().Get("message"))
	assert.Empty(t, fixtureDiscards(t, store))
}

// A failed Undo read or write is a server error; a race refusing the write is
// 404 or 409 and changes nothing.
func TestStudyKnownMarkUndoReportsFailures(t *testing.T) {
	t.Parallel()
	back := knownMarkVocabularyBack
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
}

// The Book detail page reports a failed Undo offer read as a server error.
// The Book detail Undo offer is removed by #4391 (ADR 0208 §5).
func TestBookDetailKnownMarkOfferReportsAFailedRead(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = knownMarkUndoStore{StudyStore: services.Store.Study, undoableErr: errors.New("database down")}
	})
	response := performReadingRequest(t, h, http.MethodGet, "/books/"+fixtures.BookID+"?known_batch=batch-1", nil, cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

func TestStudyKnownMarkRefusesABackThatIsNotAWordList(t *testing.T) {
	t.Parallel()
	for _, back := range []string{
		"https://evil.test/books/" + fixtures.BookID,
		"//evil.test/books/" + fixtures.BookID,
		"/books/" + fixtures.BookID + "/extra",
		"/books/" + fixtures.BookID + "#fragment",
		"/activity",
		"",
		"/de/corpus#study-known-marks-heading",
		"/de/corpus/held#study-known-marks-heading",
	} {
		t.Run(back, func(t *testing.T) {
			h, cookies, csrf, store := readingFixtureSession(t)
			response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
			require.Equal(t, http.StatusBadRequest, response.Code, "a Mark is bound to a Book's word list")
			assert.Empty(t, response.Header().Get("Location"))
			assert.NotContains(t, response.Body.String(), "evil.test")
			assert.Empty(t, fixtureDiscards(t, store))
		})
	}
	t.Run("a Corpus Unmark of another language", func(t *testing.T) {
		h, cookies, csrf, store := readingFixtureSession(t)
		response := readingTestRequest(t, h, "/study/known-marks/unmark", knownMarkForm(csrf, "de", "NOUN:haus", "/it/corpus/held#study-known-marks-heading"), cookies)
		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Empty(t, fixtureDiscards(t, store))
	})
	t.Run("a former Corpus Unmark address is refused", func(t *testing.T) {
		for _, back := range []string{
			"/de/corpus#study-known-marks-heading",
			"/de/corpus/concordance?term=haus#study-known-marks-heading",
		} {
			h, cookies, csrf, store := readingFixtureSession(t)
			response := readingTestRequest(t, h, "/study/known-marks/unmark", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
			require.Equal(t, http.StatusBadRequest, response.Code)
			assert.Contains(t, response.Body.String(), "This form did not come from a word list in this language. Nothing was changed.")
			assert.Contains(t, response.Body.String(), `id="known-mark-refused-back"`)
			assert.Contains(t, response.Body.String(), `href="/de/corpus/held#study-known-marks-heading"`)
			assert.Empty(t, fixtureDiscards(t, store))
		}
	})
}

// A Book list's Mark as known or Unmark is bound to the page and evidence
// revision it came from (ADR 0206 §8): a stale revision, a word on another
// page or filter, another learner's or missing Book, or a Book in another
// language refuses the whole submission, mixed valid and invalid words
// included, and nothing is written.
func TestStudyKnownMarkIsBoundToTheBookListPageAndRevision(t *testing.T) {
	t.Parallel()
	book := "/books/" + fixtures.BookID
	cases := map[string]struct {
		back   string
		words  []string
		status int
		says   string
	}{
		"a stale revision":              {book + "?rev=fixture-stale-revision", []string{"NOUN:haus"}, http.StatusConflict, "This word list changed since the page was loaded."},
		"an older revision":             {book + "?rev=fixture-current-reading-vocabulary-v0", []string{"NOUN:haus"}, http.StatusConflict, "This word list changed since the page was loaded."},
		"no revision":                   {book, []string{"NOUN:haus"}, http.StatusConflict, "This word list changed since the page was loaded."},
		"a word another filter hides":   {book + "?q=ha&rev=fixture-current-reading-vocabulary-v1", []string{"NOUN:haus", "VERB:lesen"}, http.StatusConflict, "A selected word is not on this page"},
		"a word the Book does not have": {knownMarkBookBack, []string{"NOUN:haus", "NOUN:nirgendwo"}, http.StatusConflict, "A selected word is not on this page"},
		"a page past the list":          {book + "?page=9&rev=fixture-current-reading-vocabulary-v1", []string{"NOUN:haus"}, http.StatusConflict, "This word list changed"},
		"a missing Book":                {"/books/missing-book?rev=fixture-current-reading-vocabulary-v1", []string{"NOUN:haus"}, http.StatusNotFound, "This Book is not in your library."},
		"a malformed list address":      {book + "?state=bogus&rev=fixture-current-reading-vocabulary-v1", []string{"NOUN:haus"}, http.StatusBadRequest, "address is not valid."},
	}
	for name, tc := range cases {
		for _, path := range []string{"/study/known-marks", "/study/known-marks/unmark"} {
			t.Run(name+" "+path, func(t *testing.T) {
				t.Parallel()
				h, cookies, csrf, store := readingFixtureSession(t)
				response := readingTestRequest(t, h, path, knownMarkFormWords(csrf, "de", tc.back, tc.words...), cookies)
				require.Equal(t, tc.status, response.Code)
				assert.Contains(t, response.Body.String(), tc.says)
				assert.Contains(t, response.Body.String(), `id="known-mark-refused-back"`)
				assert.Empty(t, fixtureDiscards(t, store), "nothing is written")
			})
		}
	}
	t.Run("a Book in another language", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store := readingFixtureSessionWith(t, func(services *Services) {
			services.StudyAvailable = func(string) bool { return true }
		})
		response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "it", "NOUN:haus", knownMarkBookBack), cookies)
		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "belongs to a Book in another language")
		assert.Empty(t, fixtureDiscards(t, store))
	})
	t.Run("a malformed query encoding in the Book address", func(t *testing.T) {
		t.Parallel()
		for _, back := range []string{
			book + "?rev=fixture-current-reading-vocabulary-v1&page=%ZZ",
			book + "?q=%ZZ&rev=fixture-current-reading-vocabulary-v1",
		} {
			h, cookies, csrf, store := readingFixtureSession(t)
			response := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
			require.Equal(t, http.StatusBadRequest, response.Code, back)
			assert.Contains(t, response.Body.String(), "address is not valid. Nothing was changed.", back)
			assert.Contains(t, response.Body.String(), `href="`+book+`"`, back)
			assert.Empty(t, fixtureDiscards(t, store), back)
		}
	})
}

// Only a row's own Mark as known replaces a Discard (ADR 0206 §6, §8): the
// bulk control skips a Discarded word even when it is the only one checked,
// reports the skip, and records no batch and offers no Undo.
func TestStudyKnownMarkBulkSkipsALoneDiscardedWordAndTheRowControlReplacesIt(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	discard := discardFixtureWord(t, store, "haus", "NOUN", time.Now().Add(-time.Hour))

	bulk := knownMarkFormWords(csrf, "de", knownMarkVocabularyBack, "NOUN:haus")
	bulk.Set("scope", "page")
	for name, form := range map[string]url.Values{"the bulk control": bulk, "a form naming no scope": knownMarkFormWords(csrf, "de", knownMarkVocabularyBack, "NOUN:haus")} {
		response := readingTestRequest(t, h, "/study/known-marks", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code, name)
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "No words to mark. 1 Discarded word skipped", location.Query().Get("message"), name)
		assert.Empty(t, location.Query().Get("known_batch"), name+" creates no batch and offers no Undo")
		page := performReadingRequest(t, h, http.MethodGet, location.RequestURI(), nil, cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.Contains(t, page.Body.String(), "No words to mark. 1 Discarded word skipped", "the skip is reported even though nothing applied")
		discards := fixtureDiscards(t, store)
		require.Len(t, discards, 1)
		assert.Equal(t, domain.StudyDiscardDiscarded, discards[0].Disposition, name+" leaves the Discard")
	}

	row := readingTestRequest(t, h, "/study/known-marks", knownMarkForm(csrf, "de", "NOUN:haus", knownMarkVocabularyBack), cookies)
	require.Equal(t, http.StatusSeeOther, row.Code)
	location, err := url.Parse(row.Header().Get("Location"))
	require.NoError(t, err)
	assert.NotEmpty(t, location.Query().Get("known_batch"))
	discards := fixtureDiscards(t, store)
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition, "the row's own Mark replaces the Discard")
	assert.Equal(t, discard.ID, discards[0].ID)
}
