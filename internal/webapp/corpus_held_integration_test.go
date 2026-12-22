//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedHeldRow inserts a held row (Discarded or Marked known) directly, returning
// its id. The row's identity need not occur in any Book, as ADR 0208 §4 allows.
func (s *studyHarness) seedHeldRow(kind, lemma, upos, disposition string, at time.Time) string {
	s.t.Helper()
	var id string
	err := s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, discarded_at, disposition, disposition_at)
VALUES ($1, $2, 'de', $3, $4, $5, $6, $5)
RETURNING id::text`, s.owner.ID, kind, lemma, upos, at, disposition).Scan(&id)
	require.NoError(s.t, err)
	return id
}

// The Discarded and Marked known page lists every held item in the language:
// a Discarded word, a Discarded Idiom, a Marked known word and a held word with
// no current evidence in any Book all appear under their sections, with the
// page title, a Back to Corpus link and Corpus as the current destination
// (ADR 0208 §4).
func TestHeldItemsPage(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	now := s.clock.Now()
	discardWordID := s.seedHeldRow("word", "haus", "NOUN", "discarded", now)
	discardIdiomID := s.seedHeldRow("idiom", "ins gras beißen", "", "discarded", now.Add(time.Minute))
	knownMarkID := s.seedHeldRow("word", "buch", "NOUN", "marked_known", now.Add(2*time.Minute))
	noEvidenceID := s.seedHeldRow("word", "verschwunden", "NOUN", "discarded", now.Add(3*time.Minute))

	page := getAs(t, s.h, "/de/corpus/held", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()

	assert.Contains(t, body, `<h1>Discarded and Marked known</h1>`)
	assert.Contains(t, body, `href="/de/corpus"`)
	assert.Contains(t, body, `>Back to Corpus</a>`)
	assert.Contains(t, body, `data-navigation-context="corpus"`)
	assert.Contains(t, body, `href="/de/corpus" aria-current="page" class="site-nav__link site-nav__link--current"`)

	assert.Contains(t, body, `id="study-discards"`)
	assert.Contains(t, body, `id="study-discards-heading">Discarded</h2>`)
	assert.Contains(t, body, `id="study-discard-`+discardWordID+`"`)
	assert.Contains(t, body, `id="study-discard-`+discardIdiomID+`"`)
	assert.Contains(t, body, `id="study-discard-`+noEvidenceID+`"`)

	haus := lemmadisplay.Format("de", "haus", "NOUN")
	verschwunden := lemmadisplay.Format("de", "verschwunden", "NOUN")
	assert.Contains(t, body, `aria-label="Restore `+haus+` (noun)"`)
	assert.Contains(t, body, `aria-label="Restore ins gras beißen (idiom)"`)
	assert.Contains(t, body, `aria-label="Restore `+verschwunden+` (noun)"`)
	assert.NotContains(t, body, "Nothing is discarded.")

	assert.Contains(t, body, `id="study-known-marks"`)
	assert.Contains(t, body, `id="study-known-marks-heading">Marked known words</h2>`)
	assert.Contains(t, body, `id="study-known-mark-`+knownMarkID+`"`)
	buch := lemmadisplay.Format("de", "buch", "NOUN")
	assert.Contains(t, body, `aria-label="Unmark `+buch+` (noun)"`)
	assert.NotContains(t, body, "No Marked known words.")
}

// Restore, Unmark, bulk Unmark and Undo on the Discarded and Marked known page
// each return to the page at their section's anchor, keeping the notice and
// Undo receipt (ADR 0208 §4).
func TestHeldItemsPageActionsReturn(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	now := s.clock.Now()
	discardID := s.seedHeldRow("word", "haus", "NOUN", "discarded", now)
	s.seedHeldRow("word", "buch", "NOUN", "marked_known", now.Add(time.Minute))
	s.seedHeldRow("word", "lesen", "VERB", "marked_known", now.Add(2*time.Minute))

	// Restore returns to the Discarded section.
	page := getAs(t, s.h, "/de/corpus/held", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	restoreAction, restoreFields := renderedFormFor(t, page.Body.String(), `action="/study/discards/`+discardID+`/restore"`)
	restored := s.post(restoreAction, restoreFields)
	require.Equal(t, http.StatusSeeOther, restored.Code, restored.Body.String())
	restoreLocation, err := url.Parse(restored.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", restoreLocation.Path)
	assert.Equal(t, "study-discards-heading", restoreLocation.Fragment)

	// Unmark returns to the Marked known section with its notice and Undo, and
	// Undo returns there with its own notice.
	page = getAs(t, s.h, "/de/corpus/held", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	unmarkAction, unmarkFields := renderedFormFor(t, page.Body.String(), `aria-label="Unmark Buch (noun)"`)
	assert.Equal(t, "/study/known-marks/unmark", unmarkAction)
	unmarked := s.post(unmarkAction, unmarkFields)
	require.Equal(t, http.StatusSeeOther, unmarked.Code, unmarked.Body.String())
	unmarkLocation, err := url.Parse(unmarked.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", unmarkLocation.Path)
	assert.Equal(t, "study-known-marks-heading", unmarkLocation.Fragment)
	assert.Equal(t, "Unmarked Buch (noun); Study can offer it again.", unmarkLocation.Query().Get("message"))
	require.NotEmpty(t, unmarkLocation.Query().Get("known_batch"))

	afterUnmark := getAs(t, s.h, unmarkLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, afterUnmark.Code)
	unmarkedBody := afterUnmark.Body.String()
	assert.Contains(t, unmarkedBody, "Unmarked Buch (noun); Study can offer it again.")
	undoAction, undoFields := renderedFormFor(t, unmarkedBody, `id="study-known-mark-undo"`)
	assert.Equal(t, "/de/corpus/held#study-known-marks-heading", undoFields.Get("back"))
	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code, undo.Body.String())
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", undoLocation.Path)
	assert.Equal(t, "study-known-marks-heading", undoLocation.Fragment)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))

	// Bulk Unmark returns to the same section with its count and Undo.
	page = getAs(t, s.h, "/de/corpus/held", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	_, bulk := renderedFormFor(t, page.Body.String(), `id="study-known-mark-bulk"`)
	bulk.Del("word")
	bulk.Add("word", browseRowKey("NOUN", "buch", ""))
	bulk.Add("word", browseRowKey("VERB", "lesen", ""))
	bulkUnmarked := s.post("/study/known-marks/unmark", bulk)
	require.Equal(t, http.StatusSeeOther, bulkUnmarked.Code, bulkUnmarked.Body.String())
	bulkLocation, err := url.Parse(bulkUnmarked.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", bulkLocation.Path)
	assert.Equal(t, "study-known-marks-heading", bulkLocation.Fragment)
	assert.Equal(t, "Unmarked 2 words", bulkLocation.Query().Get("message"))
	require.NotEmpty(t, bulkLocation.Query().Get("known_batch"))

	afterBulk := getAs(t, s.h, bulkLocation.RequestURI(), s.cookies)
	require.Equal(t, http.StatusOK, afterBulk.Code)
	bulkBody := afterBulk.Body.String()
	assert.Contains(t, bulkBody, "Unmarked 2 words")
	assert.Contains(t, bulkBody, "No Marked known words.")
	bulkUndoAction, bulkUndoFields := renderedFormFor(t, bulkBody, `id="study-known-mark-undo"`)
	bulkUndo := s.post(bulkUndoAction, bulkUndoFields)
	require.Equal(t, http.StatusSeeOther, bulkUndo.Code, bulkUndo.Body.String())
	bulkUndoLocation, err := url.Parse(bulkUndo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/held", bulkUndoLocation.Path)
	assert.Equal(t, "study-known-marks-heading", bulkUndoLocation.Fragment)
	assert.Equal(t, "Undone.", bulkUndoLocation.Query().Get("message"))
}

// The Concordance page no longer carries the Discarded or Marked known lists
// (ADR 0208 §4).
func TestConcordancePageHasNoHeldLists(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.seedHeldRow("word", "haus", "NOUN", "discarded", s.clock.Now())
	s.seedHeldRow("word", "buch", "NOUN", "marked_known", s.clock.Now())

	page := getAs(t, s.h, "/de/corpus/concordance", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	for _, absent := range []string{
		`id="study-discards-heading"`,
		`id="study-known-marks-heading"`,
		"#study-discards",
		"#study-known-marks",
	} {
		assert.NotContains(t, body, absent)
	}
}
