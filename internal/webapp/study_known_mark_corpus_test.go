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
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The held page's Marked known rows come from the held rows filtered to
// Marked known, newest first by disposition time, each named by headword and
// part of speech with the key its Unmark form posts (ADR 0206 §9).
func TestStudyKnownMarkRowsFilterOrderAndNameRows(t *testing.T) {
	t.Parallel()
	older := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	newer := older.Add(time.Hour)
	rows := studyKnownMarkRows("de", []domain.StudyDiscard{
		{ID: "d-1", StudyItem: domain.WordItem("de", "weg", "VERB", ""), Disposition: domain.StudyDiscardDiscarded, DispositionAt: newer},
		{ID: "m-old", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), Disposition: domain.StudyDiscardMarkedKnown, DispositionAt: older},
		{ID: "m-new", StudyItem: domain.WordItem("de", "lesen", "VERB", "sense"), Disposition: domain.StudyDiscardMarkedKnown, DispositionAt: newer},
		{ID: "m-tie", StudyItem: domain.WordItem("de", "buch", "NOUN", ""), Disposition: domain.StudyDiscardMarkedKnown, DispositionAt: newer},
	})
	require.Len(t, rows, 3)
	haus := lemmadisplay.Format("de", "haus", "NOUN")
	lesen := lemmadisplay.Format("de", "lesen", "VERB")
	assert.Equal(t, studyKnownMarkRow{
		ID: "m-new", Headword: lesen, PartOfSpeech: "verb", Word: "VERB:lesen:sense",
		UnmarkLabel: "Unmark " + lesen + " (verb)", SelectLabel: "Select " + lesen + " (verb)",
	}, rows[0], "newest first; an equal disposition time breaks the tie on id")
	assert.Equal(t, "m-tie", rows[1].ID)
	assert.Equal(t, studyKnownMarkRow{
		ID: "m-old", Headword: haus, PartOfSpeech: "noun", Word: "NOUN:haus",
		UnmarkLabel: "Unmark " + haus + " (noun)", SelectLabel: "Select " + haus + " (noun)",
	}, rows[2])
	assert.Empty(t, studyKnownMarkRows("de", nil), "an empty list has no rows")
}

// countingDiscardListStore counts the held-row reads a page makes.
type countingDiscardListStore struct {
	discardListStore
	reads *int
}

func (s countingDiscardListStore) ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error) {
	*s.reads++
	return s.discardListStore.ListStudyDiscards(ctx, owner, language)
}

// The held page reads the held rows once and derives its Discarded and
// Marked known lists from that read; a failed read marks both lists not
// loaded rather than empty, and a page with no study language has neither.
func TestCorpusHeldListsReadOnceAndMarkBothNotLoadedOnFailure(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/corpus/held", nil)
	reads := 0
	ok := &Handler{services: Services{Store: StoreDependencies{Study: countingDiscardListStore{reads: &reads, discardListStore: discardListStore{discards: []domain.StudyDiscard{
		{ID: "d-1", StudyItem: domain.WordItem("de", "weg", "VERB", ""), Disposition: domain.StudyDiscardDiscarded},
		{ID: "m-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), Disposition: domain.StudyDiscardMarkedKnown},
	}}}}}}
	discards, marks := ok.corpusHeldLists(request, t.Context(), "owner", "de")
	assert.Equal(t, 1, reads, "one read serves both lists")
	require.NotNil(t, discards)
	require.NotNil(t, marks)
	require.Len(t, discards.Rows, 1)
	assert.Equal(t, "d-1", discards.Rows[0].ID)
	require.Len(t, marks.Rows, 1)
	assert.Equal(t, "m-1", marks.Rows[0].ID)

	failed := &Handler{services: Services{Store: StoreDependencies{Study: discardListStore{err: errors.New("database unavailable")}}}}
	discards, marks = failed.corpusHeldLists(request, t.Context(), "owner", "de")
	require.NotNil(t, discards)
	require.NotNil(t, marks)
	assert.True(t, discards.LoadFailed)
	assert.True(t, marks.LoadFailed)
	assert.Empty(t, marks.Rows)

	discards, marks = failed.corpusHeldLists(request, t.Context(), "owner", "")
	assert.Nil(t, discards)
	assert.Nil(t, marks)
}

// renderedKnownMarksSection renders the held page's Marked known list.
func renderedKnownMarksSection(t *testing.T, marks *studyKnownMarksView) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, studyKnownMarksSection("csrf", "de", marks).Render(t.Context(), &body))
	return body.String()
}

// The held page's Marked known list names each word with Unmark and a
// checkbox, offers one bulk Unmark for the first 25 checked rows, says when
// nothing is marked known, and says when the list could not be read instead of
// showing it as empty (ADR 0206 §9).
func TestStudyCorpusKnownMarksListShowsRowsOrTheLoadFailure(t *testing.T) {
	t.Parallel()

	t.Run("each word names its Unmark control and checkbox", func(t *testing.T) {
		t.Parallel()
		page := renderedKnownMarksSection(t, &studyKnownMarksView{Rows: []studyKnownMarkRow{
			{ID: "m-1", Headword: "Haus", PartOfSpeech: "noun", Word: "NOUN:haus", UnmarkLabel: "Unmark Haus (noun)", SelectLabel: "Select Haus (noun)"},
			{ID: "m-2", Headword: "lesen", PartOfSpeech: "verb", Word: "VERB:lesen", UnmarkLabel: "Unmark lesen (verb)", SelectLabel: "Select lesen (verb)"},
		}})
		require.Contains(t, page, `id="study-known-marks"`)
		require.Contains(t, page, `aria-labelledby="study-known-marks-heading"`)
		require.Contains(t, page, `id="study-known-marks-heading">Marked known words</h2>`)
		require.NotContains(t, page, `id="study-known-marks-empty"`)
		require.Contains(t, page, `id="study-known-mark-m-1"`)
		require.Contains(t, page, `<span lang="de"><strong>Haus</strong></span>`)
		require.Contains(t, page, `<span>(noun)</span>`)
		require.Contains(t, page, `aria-label="Unmark Haus (noun)"`)
		require.Contains(t, page, `id="study-known-mark-m-2"`)
		require.Contains(t, page, `aria-label="Unmark lesen (verb)"`)
		require.Contains(t, page, `id="study-known-mark-bulk"`)
		require.Contains(t, page, `action="/study/known-marks/unmark"`)
		require.Contains(t, page, `name="back" value="/de/corpus/held#study-known-marks-heading"`)
		require.Contains(t, page, `name="word" value="NOUN:haus" form="study-known-mark-bulk" data-book-word-select`)
		require.Contains(t, page, `name="word" value="VERB:lesen" form="study-known-mark-bulk" data-book-word-select`)
		require.Contains(t, page, `data-select-page-region`)
		require.Contains(t, page, `data-select-page-limit="25"`)
		require.Contains(t, page, `data-book-select-page hidden`)
		require.Equal(t, 3, strings.Count(page, "<form"), "one bulk form and one per-row form for each of two rows")
		require.Equal(t, 3, strings.Count(page, "</form>"))
	})
	t.Run("nothing marked known says so", func(t *testing.T) {
		t.Parallel()
		for _, marks := range []*studyKnownMarksView{nil, {}} {
			page := renderedKnownMarksSection(t, marks)
			require.Contains(t, page, `id="study-known-marks-empty"`)
			require.Contains(t, page, "No Marked known words.")
			require.NotContains(t, page, `id="study-known-marks-error"`)
		}
	})
	t.Run("an unread list is not an empty one", func(t *testing.T) {
		t.Parallel()
		page := renderedKnownMarksSection(t, &studyKnownMarksView{LoadFailed: true})
		require.Contains(t, page, `id="study-known-marks-error"`)
		require.Contains(t, page, "could not be loaded")
		require.Contains(t, page, "Reload the page to try again")
		require.NotContains(t, page, `id="study-known-marks-empty"`)
	})
}

// A Corpus Unmark returns to the list with its notice and Undo form, while the
// batch is undoable; Undo reverses it, and an unknown, foreign or stale batch
// offers nothing and no error (ADR 0206 §8, §9).
func TestStudyCorpusKnownMarksShowsTheUndoOfferAndUndoesIt(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := readingFixtureSession(t)
	back := "/de/corpus/held#study-known-marks-heading"
	// The held page offers only Unmark: a word is marked from a Book's list,
	// so the marks are made through the store.
	mark := func(lemma, upos string) string {
		t.Helper()
		batch, err := store.MarkStudyWordsKnown(t.Context(), fixtures.OwnerID, "de", []domain.StudyItem{domain.WordItem("de", lemma, domain.UPOS(upos), "")}, domain.StudyKnownMarkRow, time.Now())
		require.NoError(t, err)
		require.Equal(t, 1, batch.Count)
		return batch.ID
	}

	batchID := mark("haus", "NOUN")
	page := performReadingRequest(t, h, http.MethodGet, "/de/corpus/held?"+url.Values{"message": {"Marked Haus (noun) known everywhere in German."}, "known_batch": {batchID}}.Encode(), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Marked Haus (noun) known everywhere in German.")
	assert.Contains(t, body, `id="study-known-marks"`)
	assert.Contains(t, body, `id="study-known-mark-undo"`)
	assert.Contains(t, body, `action="/study/known-marks/batches/`+batchID+`/undo"`)
	assert.Contains(t, body, `id="study-known-mark-undo-button"`)
	assert.Contains(t, body, `name="back" value="/de/corpus/held#study-known-marks-heading"`)

	// The batch alone names what it did when the page has no message, and a
	// query on the held page is kept on the Undo back address.
	onlyBatch := performReadingRequest(t, h, http.MethodGet, "/de/corpus/held?term=haus&known_batch="+url.QueryEscape(batchID), nil, cookies)
	require.Equal(t, http.StatusOK, onlyBatch.Code)
	assert.Contains(t, onlyBatch.Body.String(), "Marked 1 word known.")
	assert.Contains(t, onlyBatch.Body.String(), `id="study-known-mark-undo"`)
	assert.Contains(t, onlyBatch.Body.String(), `name="back" value="/de/corpus/held?term=haus#study-known-marks-heading"`)

	unmarked := readingTestRequest(t, h, "/study/known-marks/unmark", knownMarkForm(csrf, "de", "NOUN:haus", back), cookies)
	require.Equal(t, http.StatusSeeOther, unmarked.Code)
	unmarkedLocation, err := url.Parse(unmarked.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", unmarkedLocation.Path)
	assert.Equal(t, "study-known-marks-heading", unmarkedLocation.Fragment)
	assert.Equal(t, "Unmarked Haus (noun); Study can offer it again.", unmarkedLocation.Query().Get("message"))
	unmarkBatch := unmarkedLocation.Query().Get("known_batch")
	require.NotEmpty(t, unmarkBatch)
	emptied := performReadingRequest(t, h, http.MethodGet, unmarkedLocation.RequestURI(), nil, cookies)
	require.Equal(t, http.StatusOK, emptied.Code)
	assert.Contains(t, emptied.Body.String(), "No Marked known words.")
	assert.Contains(t, emptied.Body.String(), `action="/study/known-marks/batches/`+unmarkBatch+`/undo"`)

	undo := readingTestRequest(t, h, "/study/known-marks/batches/"+unmarkBatch+"/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "back": {back},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", undoLocation.Path)
	assert.Equal(t, "study-known-marks-heading", undoLocation.Fragment)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	assert.Empty(t, undoLocation.Query().Get("known_batch"))
	restored := performReadingRequest(t, h, http.MethodGet, undoLocation.RequestURI(), nil, cookies)
	require.Equal(t, http.StatusOK, restored.Code)
	assert.Contains(t, restored.Body.String(), "Undone.")
	assert.Contains(t, restored.Body.String(), `id="study-known-mark-`)
	assert.NotContains(t, restored.Body.String(), `id="study-known-mark-undo"`)
	discards := fixtureDiscards(t, store)
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)

	t.Run("an unknown batch offers nothing", func(t *testing.T) {
		page := performReadingRequest(t, h, http.MethodGet, "/de/corpus/held?known_batch=unknown", nil, cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.NotContains(t, page.Body.String(), `id="study-known-mark-undo"`)
		assert.NotContains(t, page.Body.String(), "could not be loaded")
	})
	t.Run("another learner's batch offers nothing", func(t *testing.T) {
		foreign, err := store.MarkStudyWordsKnown(t.Context(), "other-learner", "de", []domain.StudyItem{domain.WordItem("de", "buch", "NOUN", "")}, domain.StudyKnownMarkRow, time.Now())
		require.NoError(t, err)
		page := performReadingRequest(t, h, http.MethodGet, "/de/corpus/held?known_batch="+url.QueryEscape(foreign.ID), nil, cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.NotContains(t, page.Body.String(), `id="study-known-mark-undo"`)
		assert.NotContains(t, page.Body.String(), "could not be loaded")
	})
	t.Run("a stale receipt shows neither its notice nor Undo", func(t *testing.T) {
		staleID := mark("lesen", "VERB")
		mark("buch", "NOUN")
		page := performReadingRequest(t, h, http.MethodGet, "/de/corpus/held?"+url.Values{"message": {"Marked lesen (verb) known everywhere in German."}, "known_batch": {staleID}}.Encode(), nil, cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.NotContains(t, page.Body.String(), `id="study-known-mark-undo"`)
		assert.NotContains(t, page.Body.String(), "Marked lesen (verb) known everywhere", "a no-longer-undoable receipt shows no notice")
		assert.NotContains(t, page.Body.String(), "could not be loaded")
	})
}

// A failed Undo-batch read on the held page logs and offers no Undo without
// failing the page, as the list's own failed read degrades.
func TestStudyCorpusKnownMarkOfferHidesAFailedRead(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = knownMarkUndoStore{StudyStore: services.Store.Study, undoableErr: errors.New("database down")}
	})
	response := performReadingRequest(t, h, http.MethodGet, "/de/corpus/held?known_batch=batch-1", nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), `id="study-known-mark-undo"`)
	assert.NotContains(t, response.Body.String(), "could not be loaded")
}

// A Marked known back field accepts only a held page address with at most the
// section anchor, never another page, a host or another fragment; the former
// Corpus and Concordance addresses are refused (ADR 0208 §4).
func TestSafeCorpusKnownMarkBackAllowsOnlyHeldAddresses(t *testing.T) {
	t.Parallel()
	for _, allowed := range []string{
		"/de/corpus/held#study-known-marks-heading",
		"/de/corpus/held",
		"/de/corpus/held?term=haus#study-known-marks-heading",
	} {
		back, ok := safeCorpusKnownMarkBack(allowed, "de")
		assert.True(t, ok, allowed)
		assert.Equal(t, allowed, back)
	}
	for _, refused := range []string{
		"https://evil.test/de/corpus/held",
		"//evil.test/de/corpus/held",
		"/de/corpus/held#other",
		"/books/b1",
		"/de/corpus/other",
		"/de/other/corpus/held",
		"/de/corpus/held/",
		"/../corpus/held",
		"/de/corpus#study-known-marks-heading",
		"/de/corpus",
		"/de/corpus?term=haus#study-known-marks-heading",
		"/de/corpus/concordance?term=haus#study-known-marks-heading",
		"/de/corpus/concordance",
		"/it/corpus/held#study-known-marks-heading",
		"/de/corpus/held?term=%ZZ#study-known-marks-heading",
		"",
	} {
		_, ok := safeCorpusKnownMarkBack(refused, "de")
		assert.False(t, ok, refused)
	}
}
