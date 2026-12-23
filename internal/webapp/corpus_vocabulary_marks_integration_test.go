//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedVocabularyMarkWords(s *studyHarness) {
	s.t.Helper()
	words := make([]testutil.CorpusWord, 0, 27)
	for i := range 27 {
		words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("wort%02d", i), UPOS: "NOUN", Occurrences: 1})
	}
	s.seedBook("reading", words...)
}

func TestVocabularyRowMarks(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	seedVocabularyMarkWords(s)

	row := func(t *testing.T, path, lemma string) string {
		t.Helper()
		page := getAs(t, s.h, path, s.cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		return renderedVocabularyRow(t, page.Body.String(), lemma)
	}

	// Mark, Undo, then Unmark and Undo on page 2 keep the same filters, page,
	// revision and row focus (ADR 0208 §3; ADR 0206 §§7–8).
	t.Run("mark and Undo on page 2", func(t *testing.T) {
		rowHTML := row(t, "/de/corpus/vocabulary?page=2&q=wort", "wort26")
		action, fields := renderedFormFor(t, rowHTML, `name="word" value="NOUN:wort26"`)
		require.Equal(t, "/study/known-marks", action)
		back, err := url.Parse(fields.Get("back"))
		require.NoError(t, err)
		require.Equal(t, "/de/corpus/vocabulary", back.Path)
		require.Equal(t, "2", back.Query().Get("page"))
		require.Equal(t, "wort", back.Query().Get("q"))
		require.Equal(t, "NOUN:wort26", back.Query().Get("row"))
		rev := back.Query().Get("rev")
		require.NotEmpty(t, rev)

		marked := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, marked.Code, marked.Body.String())
		location, err := url.Parse(marked.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "/de/corpus/vocabulary", location.Path)
		assert.Equal(t, "2", location.Query().Get("page"))
		assert.Equal(t, "wort", location.Query().Get("q"))
		assert.Equal(t, rev, location.Query().Get("rev"))
		assert.Equal(t, "NOUN:wort26", location.Query().Get("row"))
		headword := lemmadisplay.Format("de", "wort26", "NOUN")
		assert.Equal(t, fmt.Sprintf("Marked %s (noun) known everywhere in German.", headword), location.Query().Get("message"))
		batchID := location.Query().Get("known_batch")
		require.NotEmpty(t, batchID)

		page := getAs(t, s.h, location.RequestURI(), s.cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		body := page.Body.String()
		assert.Contains(t, body, fmt.Sprintf("Marked %s (noun) known everywhere in German.", headword))
		markedRow := renderedVocabularyRow(t, body, "wort26")
		assert.Contains(t, markedRow, `data-study-state>Marked known</span>`)
		assert.Contains(t, markedRow, `autofocus`, "the marked row takes focus on return")
		assert.Contains(t, markedRow, `action="/study/known-marks/unmark"`)
		assert.Contains(t, markedRow, fmt.Sprintf(`aria-label="Unmark %s (noun)"`, headword))
		assert.NotContains(t, body, `id="vocabulary-focus-row-missing"`)

		undoAction, undoFields := renderedFormFor(t, body, `id="vocabulary-known-mark-undo"`)
		assert.Equal(t, "/study/known-marks/batches/"+batchID+"/undo", undoAction)
		assert.Equal(t, fields.Get("back"), undoFields.Get("back"))
		undone := s.post(undoAction, undoFields)
		require.Equal(t, http.StatusSeeOther, undone.Code, undone.Body.String())
		undoLocation, err := url.Parse(undone.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "/de/corpus/vocabulary", undoLocation.Path)
		assert.Equal(t, "2", undoLocation.Query().Get("page"))
		assert.Equal(t, "wort", undoLocation.Query().Get("q"))
		assert.Equal(t, rev, undoLocation.Query().Get("rev"))
		assert.Equal(t, "NOUN:wort26", undoLocation.Query().Get("row"))
		assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
		assert.Empty(t, undoLocation.Query().Get("known_batch"))

		restored := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
		require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
		restoredBody := restored.Body.String()
		assert.Contains(t, restoredBody, "Undone.")
		assert.Contains(t, restoredBody, `data-study-state>Not yet introduced</span>`)
		assert.NotContains(t, restoredBody, `id="vocabulary-known-mark-undo"`)
	})

	t.Run("unmark and Undo on page 2", func(t *testing.T) {
		rowHTML := row(t, "/de/corpus/vocabulary?page=2&q=wort", "wort26")
		action, fields := renderedFormFor(t, rowHTML, `name="word" value="NOUN:wort26"`)
		marked := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, marked.Code, marked.Body.String())
		location, err := url.Parse(marked.Header().Get("Location"))
		require.NoError(t, err)
		markedPage := getAs(t, s.h, location.RequestURI(), s.cookies)
		require.Equal(t, http.StatusOK, markedPage.Code, markedPage.Body.String())

		markedRow := renderedVocabularyRow(t, markedPage.Body.String(), "wort26")
		unmarkAction, unmarkFields := renderedFormFor(t, markedRow, `name="word" value="NOUN:wort26"`)
		require.Equal(t, "/study/known-marks/unmark", unmarkAction)
		unmarked := s.post(unmarkAction, unmarkFields)
		require.Equal(t, http.StatusSeeOther, unmarked.Code, unmarked.Body.String())
		unmarkLocation, err := url.Parse(unmarked.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "/de/corpus/vocabulary", unmarkLocation.Path)
		assert.Equal(t, "2", unmarkLocation.Query().Get("page"))
		assert.Equal(t, "wort", unmarkLocation.Query().Get("q"))
		assert.Equal(t, "NOUN:wort26", unmarkLocation.Query().Get("row"))
		headword := lemmadisplay.Format("de", "wort26", "NOUN")
		assert.Equal(t, fmt.Sprintf("Unmarked %s (noun); Study can offer it again.", headword), unmarkLocation.Query().Get("message"))
		batchID := unmarkLocation.Query().Get("known_batch")
		require.NotEmpty(t, batchID)

		unmarkedPage := getAs(t, s.h, unmarkLocation.RequestURI(), s.cookies)
		require.Equal(t, http.StatusOK, unmarkedPage.Code, unmarkedPage.Body.String())
		unmarkedBody := unmarkedPage.Body.String()
		assert.Contains(t, unmarkedBody, fmt.Sprintf("Unmarked %s (noun); Study can offer it again.", headword))
		assert.Contains(t, renderedVocabularyRow(t, unmarkedBody, "wort26"), `data-study-state>Not yet introduced</span>`)
		undoAction, undoFields := renderedFormFor(t, unmarkedBody, `id="vocabulary-known-mark-undo"`)
		assert.Equal(t, "/study/known-marks/batches/"+batchID+"/undo", undoAction)
		undone := s.post(undoAction, undoFields)
		require.Equal(t, http.StatusSeeOther, undone.Code, undone.Body.String())
		undoLocation, err := url.Parse(undone.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "2", undoLocation.Query().Get("page"))
		assert.Equal(t, "wort", undoLocation.Query().Get("q"))
		assert.Equal(t, "NOUN:wort26", undoLocation.Query().Get("row"))
		assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
		restored := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
		require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
		assert.Contains(t, renderedVocabularyRow(t, restored.Body.String(), "wort26"), `data-study-state>Marked known</span>`)
	})

	// A Discarded row offers Restore and Mark as known; Restore returns to the
	// same Vocabulary row and the row leaves Discarded (ADR 0146 §8).
	t.Run("Restore a Discarded word", func(t *testing.T) {
		discardID := s.seedHeldRow("word", "wort00", "NOUN", "discarded", s.clock.Now())
		rowHTML := row(t, "/de/corpus/vocabulary?q=wort", "wort00")
		assert.Contains(t, rowHTML, `data-study-state>Discarded</span>`)
		restoreAction, restoreFields := renderedFormFor(t, rowHTML, `action="/study/discards/`+discardID+`/restore"`)
		assert.Contains(t, rowHTML, `aria-label="Restore Wort00 (noun)"`)
		returnTo, err := url.Parse(restoreFields.Get("return_to"))
		require.NoError(t, err)
		assert.Equal(t, "/de/corpus/vocabulary", returnTo.Path)
		assert.Equal(t, "wort", returnTo.Query().Get("q"))
		assert.Equal(t, "NOUN:wort00", returnTo.Query().Get("row"))
		assert.NotEmpty(t, returnTo.Query().Get("rev"))

		restored := s.post(restoreAction, restoreFields)
		require.Equal(t, http.StatusSeeOther, restored.Code, restored.Body.String())
		restoreLocation, err := url.Parse(restored.Header().Get("Location"))
		require.NoError(t, err)
		assert.Equal(t, "/de/corpus/vocabulary", restoreLocation.Path)
		assert.Equal(t, "wort", restoreLocation.Query().Get("q"))
		assert.Equal(t, returnTo.Query().Get("rev"), restoreLocation.Query().Get("rev"))
		assert.Equal(t, "NOUN:wort00", restoreLocation.Query().Get("row"))
		page := getAs(t, s.h, restoreLocation.RequestURI(), s.cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		restoredRow := renderedVocabularyRow(t, page.Body.String(), "wort00")
		assert.Contains(t, restoredRow, `data-study-state>Not yet introduced</span>`)
		assert.NotContains(t, restoredRow, `/restore`)
	})

	// Mark replaces a Discarded word's Discard in place and its Undo restores the
	// Discard state and Restore control (ADR 0206 §6, §8).
	t.Run("mark a Discarded word and Undo", func(t *testing.T) {
		discardID := s.seedHeldRow("word", "wort01", "NOUN", "discarded", s.clock.Now())
		rowHTML := row(t, "/de/corpus/vocabulary?q=wort", "wort01")
		assert.Contains(t, rowHTML, `data-study-state>Discarded</span>`)
		action, fields := renderedFormFor(t, rowHTML, `name="word" value="NOUN:wort01"`)
		require.Equal(t, "/study/known-marks", action)
		marked := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, marked.Code, marked.Body.String())
		location, err := url.Parse(marked.Header().Get("Location"))
		require.NoError(t, err)
		markedPage := getAs(t, s.h, location.RequestURI(), s.cookies)
		require.Equal(t, http.StatusOK, markedPage.Code, markedPage.Body.String())
		markedRow := renderedVocabularyRow(t, markedPage.Body.String(), "wort01")
		assert.Contains(t, markedRow, `data-study-state>Marked known</span>`)
		assert.NotContains(t, markedRow, `/restore`)

		undoAction, undoFields := renderedFormFor(t, markedPage.Body.String(), `id="vocabulary-known-mark-undo"`)
		undone := s.post(undoAction, undoFields)
		require.Equal(t, http.StatusSeeOther, undone.Code, undone.Body.String())
		undoLocation, err := url.Parse(undone.Header().Get("Location"))
		require.NoError(t, err)
		restored := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
		require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
		restoredRow := renderedVocabularyRow(t, restored.Body.String(), "wort01")
		assert.Contains(t, restoredRow, `data-study-state>Discarded</span>`)
		assert.Contains(t, restoredRow, `action="/study/discards/`+discardID+`/restore"`)
	})
}

// Bulk Mark on a Vocabulary page applies to every selected eligible word in one
// batch, skips and counts Discarded words, and one Undo reverses exactly that
// batch, leaving earlier marks and Discards in place (ADR 0208 §3; ADR 0206
// §§6, 8; decisions G8).
func TestVocabularyBulkMarks(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	words := []testutil.CorpusWord{
		{Lemma: "wort00", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "wort01", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "wort02", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "wort03", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "wort04", UPOS: "NOUN", Occurrences: 1},
	}
	s.seedBook("reading", words...)
	now := s.clock.Now()
	s.seedStudyProgressWord(t, "wort01", "learning", now, now)
	s.seedStudyProgressWord(t, "wort02", "review", now, now)
	s.exec(`UPDATE study_progress SET scheduled_days=$2 WHERE owner_id=$1 AND canonical_lemma='wort02'`, s.owner.ID, domain.MatureDays)
	discardedID := s.seedHeldRow("word", "wort03", "NOUN", "discarded", now)
	markedID := s.seedHeldRow("word", "wort04", "NOUN", "marked_known", now)

	page := getAs(t, s.h, "/de/corpus/vocabulary", s.cookies)
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	_, bulk := renderedFormFor(t, page.Body.String(), `id="vocabulary-known-mark-bulk"`)
	require.Equal(t, "page", bulk.Get("scope"))
	require.Equal(t, "de", bulk.Get("language"))
	back, err := url.Parse(bulk.Get("back"))
	require.NoError(t, err)
	require.Equal(t, "/de/corpus/vocabulary", back.Path)
	rev := back.Query().Get("rev")
	require.NotEmpty(t, rev)
	for _, lemma := range []string{"wort00", "wort01", "wort02", "wort03", "wort04"} {
		bulk.Add("word", "NOUN:"+lemma)
	}

	marked := s.post("/study/known-marks", bulk)
	require.Equal(t, http.StatusSeeOther, marked.Code, marked.Body.String())
	location, err := url.Parse(marked.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path)
	assert.Empty(t, location.Query().Get("page"))
	assert.Empty(t, location.Query().Get("row"))
	assert.Equal(t, rev, location.Query().Get("rev"))
	assert.Equal(t, "Marked 3 words known. 1 Discarded word skipped", location.Query().Get("message"))
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)

	byLemma := map[string]domain.StudyDiscard{}
	for _, discard := range s.discards() {
		byLemma[discard.CanonicalLemma] = discard
	}
	require.Len(t, byLemma, 5)
	for _, lemma := range []string{"wort00", "wort01", "wort02", "wort04"} {
		assert.Equal(t, domain.StudyDiscardMarkedKnown, byLemma[lemma].Disposition, lemma)
	}
	assert.Equal(t, domain.StudyDiscardDiscarded, byLemma["wort03"].Disposition)
	assert.Equal(t, discardedID, byLemma["wort03"].ID, "the skipped Discard keeps its row")
	assert.Equal(t, markedID, byLemma["wort04"].ID, "an existing Mark is left in place")

	returned := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, returned.Code, returned.Body.String())
	returnedBody := returned.Body.String()
	assert.Contains(t, returnedBody, "Marked 3 words known. 1 Discarded word skipped")
	for _, lemma := range []string{"wort00", "wort01", "wort02", "wort04"} {
		assert.Contains(t, renderedVocabularyRow(t, returnedBody, lemma), `data-study-state>Marked known</span>`, lemma)
	}
	assert.Contains(t, renderedVocabularyRow(t, returnedBody, "wort03"), `data-study-state>Discarded</span>`)

	undoAction, undoFields := renderedFormFor(t, returnedBody, `id="vocabulary-known-mark-undo"`)
	require.Equal(t, "/study/known-marks/batches/"+batchID+"/undo", undoAction)
	undone := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undone.Code, undone.Body.String())
	undoLocation, err := url.Parse(undone.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", undoLocation.Path)
	assert.Equal(t, rev, undoLocation.Query().Get("rev"))
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	assert.Empty(t, undoLocation.Query().Get("known_batch"))

	byLemma = map[string]domain.StudyDiscard{}
	for _, discard := range s.discards() {
		byLemma[discard.CanonicalLemma] = discard
	}
	require.Len(t, byLemma, 2, "Undo removes only the three words this batch marked")
	assert.Equal(t, domain.StudyDiscardDiscarded, byLemma["wort03"].Disposition)
	assert.Equal(t, discardedID, byLemma["wort03"].ID)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, byLemma["wort04"].Disposition)
	assert.Equal(t, markedID, byLemma["wort04"].ID)

	restored := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
	restoredBody := restored.Body.String()
	assert.Contains(t, restoredBody, "Undone.")
	assert.Contains(t, renderedVocabularyRow(t, restoredBody, "wort00"), `data-study-state>Not yet introduced</span>`)
	assert.Contains(t, renderedVocabularyRow(t, restoredBody, "wort01"), `data-study-state>In study</span>`)
	assert.Contains(t, renderedVocabularyRow(t, restoredBody, "wort02"), `data-study-state>Mature</span>`)
	assert.Contains(t, renderedVocabularyRow(t, restoredBody, "wort03"), `data-study-state>Discarded</span>`)
	assert.Contains(t, renderedVocabularyRow(t, restoredBody, "wort04"), `data-study-state>Marked known</span>`)
}

// Bulk Unmark on a Vocabulary page applies to the selected Marked known words
// in one batch and one Undo restores them, leaving other words unchanged
// (ADR 0208 §3; ADR 0206 §8).
func TestVocabularyBulkUnmark(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading",
		testutil.CorpusWord{Lemma: "wort00", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "wort01", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "wort02", UPOS: "NOUN", Occurrences: 1},
	)
	now := s.clock.Now()
	s.seedHeldRow("word", "wort01", "NOUN", "marked_known", now)
	s.seedHeldRow("word", "wort02", "NOUN", "marked_known", now)

	page := getAs(t, s.h, "/de/corpus/vocabulary", s.cookies)
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	_, bulk := renderedFormFor(t, page.Body.String(), `id="vocabulary-known-mark-bulk"`)
	back, err := url.Parse(bulk.Get("back"))
	require.NoError(t, err)
	rev := back.Query().Get("rev")
	require.NotEmpty(t, rev)
	for _, lemma := range []string{"wort00", "wort01", "wort02"} {
		bulk.Add("word", "NOUN:"+lemma)
	}

	unmarked := s.post("/study/known-marks/unmark", bulk)
	require.Equal(t, http.StatusSeeOther, unmarked.Code, unmarked.Body.String())
	location, err := url.Parse(unmarked.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path)
	assert.Equal(t, rev, location.Query().Get("rev"))
	assert.Equal(t, "Unmarked 2 words", location.Query().Get("message"))
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)
	assert.Empty(t, s.discards())

	returned := getAs(t, s.h, location.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, returned.Code, returned.Body.String())
	returnedBody := returned.Body.String()
	assert.Contains(t, returnedBody, "Unmarked 2 words")
	for _, lemma := range []string{"wort00", "wort01", "wort02"} {
		assert.Contains(t, renderedVocabularyRow(t, returnedBody, lemma), `data-study-state>Not yet introduced</span>`, lemma)
	}

	undoAction, undoFields := renderedFormFor(t, returnedBody, `id="vocabulary-known-mark-undo"`)
	require.Equal(t, "/study/known-marks/batches/"+batchID+"/undo", undoAction)
	undone := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undone.Code, undone.Body.String())
	undoLocation, err := url.Parse(undone.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))

	byLemma := map[string]domain.StudyDiscard{}
	for _, discard := range s.discards() {
		byLemma[discard.CanonicalLemma] = discard
	}
	require.Len(t, byLemma, 2)
	for _, lemma := range []string{"wort01", "wort02"} {
		assert.Equal(t, domain.StudyDiscardMarkedKnown, byLemma[lemma].Disposition, lemma)
	}
	restored := getAs(t, s.h, undoLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
	for _, lemma := range []string{"wort01", "wort02"} {
		assert.Contains(t, renderedVocabularyRow(t, restored.Body.String(), lemma), `data-study-state>Marked known</span>`, lemma)
	}
}

// A Vocabulary bulk Mark submission that names no word, more than one page,
// a stale revision, or a word from another page changes nothing (ADR 0208 §3;
// ADR 0206 §8; decisions G8).
func TestVocabularyBulkMarkRefusals(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	seedVocabularyMarkWords(s)

	bulkForm := func(t *testing.T, path string) url.Values {
		t.Helper()
		page := getAs(t, s.h, path, s.cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		_, fields := renderedFormFor(t, page.Body.String(), `id="vocabulary-known-mark-bulk"`)
		require.Equal(t, "page", fields.Get("scope"))
		return fields
	}

	t.Run("no word", func(t *testing.T) {
		fields := bulkForm(t, "/de/corpus/vocabulary?q=wort")
		back := fields.Get("back")
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusBadRequest, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Select at least one word. Nothing was changed.")
		assert.Contains(t, body, `id="known-mark-refused-back"`)
		assert.Contains(t, body, `href="`+strings.ReplaceAll(back, "&", "&amp;")+`"`)
		assert.Empty(t, s.discards())
	})

	t.Run("26 words", func(t *testing.T) {
		fields := bulkForm(t, "/de/corpus/vocabulary?q=wort")
		for i := range domain.VocabularyBrowsePageSize + 1 {
			fields.Add("word", fmt.Sprintf("NOUN:wort%02d", i))
		}
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusBadRequest, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, fmt.Sprintf("Select at most %d words, one page of the list. Nothing was changed.", domain.VocabularyBrowsePageSize))
		assert.Contains(t, body, `id="known-mark-refused-back"`)
		assert.Empty(t, s.discards())
	})

	t.Run("a duplicate word is refused", func(t *testing.T) {
		fields := bulkForm(t, "/de/corpus/vocabulary?q=wort")
		fields.Add("word", "NOUN:wort00")
		fields.Add("word", "NOUN:wort00")
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusBadRequest, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "A selected word could not be read. Nothing was changed.")
		assert.Contains(t, body, `id="known-mark-refused-back"`)
		assert.Empty(t, s.discards())
	})

	t.Run("a stale revision", func(t *testing.T) {
		fields := bulkForm(t, "/de/corpus/vocabulary?q=wort")
		back, err := url.Parse(fields.Get("back"))
		require.NoError(t, err)
		query := back.Query()
		query.Set("rev", "stale-revision")
		back.RawQuery = query.Encode()
		fields.Set("back", back.String())
		fields.Add("word", "NOUN:wort00")
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusConflict, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "This word list changed since the page was loaded. Nothing was changed.")
		assert.Contains(t, body, `href="/de/corpus/vocabulary?q=wort"`, "the recovery drops the stale revision and page")
		assert.Empty(t, s.discards())
	})

	t.Run("one word from another page", func(t *testing.T) {
		fields := bulkForm(t, "/de/corpus/vocabulary?page=2&q=wort")
		fields.Add("word", "NOUN:wort26")
		fields.Add("word", "NOUN:wort00")
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusConflict, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "A selected word is not on this page of the list any more. Nothing was changed.")
		assert.Contains(t, body, `href="/de/corpus/vocabulary?q=wort"`)
		assert.Empty(t, s.discards())
	})
}

// A submitted Vocabulary return address is validated and checked against the
// page and revision it names (ADR 0208 §3; decisions G6–G7): an absolute
// address, another language, a fragment, a malformed query, a stale revision,
// a missing revision and a word off the page each change nothing.
func TestVocabularyMarkRefusals(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	seedVocabularyMarkWords(s)

	formAtPage2 := func(t *testing.T) url.Values {
		t.Helper()
		page := getAs(t, s.h, "/de/corpus/vocabulary?page=2&q=wort", s.cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		rowHTML := renderedVocabularyRow(t, page.Body.String(), "wort26")
		action, fields := renderedFormFor(t, rowHTML, `name="word" value="NOUN:wort26"`)
		require.Equal(t, "/study/known-marks", action)
		return fields
	}

	t.Run("an absolute address is refused", func(t *testing.T) {
		fields := formAtPage2(t)
		fields.Set("back", "https://evil.test"+fields.Get("back"))
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "This form did not come from a word list in this language. Nothing was changed.")
		assert.NotContains(t, response.Body.String(), "evil.test")
		assert.Empty(t, s.discards())
	})
	t.Run("another language's Vocabulary address is refused", func(t *testing.T) {
		fields := formAtPage2(t)
		fields.Set("back", strings.Replace(fields.Get("back"), "/de/", "/it/", 1))
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "This form did not come from a word list in this language. Nothing was changed.")
		assert.Empty(t, s.discards())
	})
	t.Run("a fragment is refused", func(t *testing.T) {
		fields := formAtPage2(t)
		fields.Set("back", fields.Get("back")+"#study-known-marks-heading")
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "This form did not come from a word list in this language. Nothing was changed.")
		assert.Empty(t, s.discards())
	})
	t.Run("a malformed query is refused before reading", func(t *testing.T) {
		fields := formAtPage2(t)
		back, err := url.Parse(fields.Get("back"))
		require.NoError(t, err)
		query := back.Query()
		query.Set("page", "abc")
		back.RawQuery = query.Encode()
		fields.Set("back", back.String())
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "address is not valid. Nothing was changed.")
		assert.Contains(t, response.Body.String(), `id="known-mark-refused-back"`)
		assert.Contains(t, response.Body.String(), `href="/de/corpus/vocabulary?q=wort"`, "the recovery keeps the other filters")
		assert.Empty(t, s.discards())
	})
	t.Run("a malformed query encoding in back is refused", func(t *testing.T) {
		for _, backValue := range []string{"/de/corpus/vocabulary?book=%ZZ", "/de/corpus/vocabulary?page=%ZZ"} {
			fields := formAtPage2(t)
			fields.Set("back", backValue)
			response := s.post("/study/known-marks", fields)
			require.Equal(t, http.StatusBadRequest, response.Code, backValue)
			body := response.Body.String()
			assert.Contains(t, body, "address is not valid. Nothing was changed.", backValue)
			assert.Contains(t, body, `href="/de/corpus/vocabulary"`, backValue)
			assert.Empty(t, s.discards(), backValue)
		}
	})
	t.Run("an unavailable Book in back is refused before reading", func(t *testing.T) {
		fields := formAtPage2(t)
		back, err := url.Parse(fields.Get("back"))
		require.NoError(t, err)
		query := back.Query()
		query.Add("book", "missing-book")
		back.RawQuery = query.Encode()
		fields.Set("back", back.String())
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusNotFound, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Those Books are not available. Nothing was changed.")
		assert.Contains(t, body, `href="/de/corpus/vocabulary?q=wort`, "Show all Books keeps the valid filters")
		assert.NotContains(t, body, "missing-book")
		assert.Empty(t, s.discards())
	})
	t.Run("a stale revision is refused", func(t *testing.T) {
		fields := formAtPage2(t)
		back, err := url.Parse(fields.Get("back"))
		require.NoError(t, err)
		query := back.Query()
		query.Set("rev", "stale-revision")
		back.RawQuery = query.Encode()
		fields.Set("back", back.String())
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusConflict, response.Code)
		assert.Contains(t, response.Body.String(), "This word list changed since the page was loaded. Nothing was changed.")
		assert.Contains(t, response.Body.String(), `href="/de/corpus/vocabulary?q=wort"`, "the recovery drops the page, row and stale revision")
		assert.Empty(t, s.discards())
	})
	t.Run("a missing revision is refused", func(t *testing.T) {
		fields := formAtPage2(t)
		back, err := url.Parse(fields.Get("back"))
		require.NoError(t, err)
		query := back.Query()
		query.Del("rev")
		back.RawQuery = query.Encode()
		fields.Set("back", back.String())
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusConflict, response.Code)
		assert.Contains(t, response.Body.String(), "This word list changed since the page was loaded. Nothing was changed.")
		assert.Empty(t, s.discards())
	})
	t.Run("a word not on the submitted page is refused", func(t *testing.T) {
		fields := formAtPage2(t)
		fields.Set("word", "NOUN:wort00")
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusConflict, response.Code)
		assert.Contains(t, response.Body.String(), "A selected word is not on this page of the list any more. Nothing was changed.")
		assert.Contains(t, response.Body.String(), `href="/de/corpus/vocabulary?q=wort"`)
		assert.Empty(t, s.discards())
	})
	t.Run("a Vocabulary refusal returns to the list with Corpus current", func(t *testing.T) {
		fields := formAtPage2(t)
		back := fields.Get("back")
		fields.Del("word")
		response := s.post("/study/known-marks", fields)
		require.Equal(t, http.StatusBadRequest, response.Code)
		body := response.Body.String()
		assert.Contains(t, body, "Select at least one word.")
		assert.Contains(t, body, `data-navigation-context="corpus"`)
		assert.Contains(t, body, `id="known-mark-refused-back"`)
		assert.Contains(t, body, `href="`+strings.ReplaceAll(back, "&", "&amp;")+`"`, "the refusal links back to the Vocabulary address the form named")
		assert.Empty(t, s.discards())
	})
}

// A submitted Vocabulary back is trimmed before validation and the redirect uses
// that normalized value, never a raw form field that falls back to Reading.
func TestVocabularyMarkRedirectUsesTrimmedBack(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	seedVocabularyMarkWords(s)
	page := getAs(t, s.h, "/de/corpus/vocabulary?q=wort", s.cookies)
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	rowHTML := renderedVocabularyRow(t, page.Body.String(), "wort00")
	action, fields := renderedFormFor(t, rowHTML, `name="word" value="NOUN:wort00"`)
	fields.Set("back", "  "+fields.Get("back")+"  ")
	marked := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, marked.Code, marked.Body.String())
	location, err := url.Parse(marked.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/vocabulary", location.Path, "the trimmed Vocabulary address is used")
	assert.Equal(t, "wort", location.Query().Get("q"))
	require.Len(t, s.discards(), 1)
}
