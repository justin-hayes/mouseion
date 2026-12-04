//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedEvidenceLookup stores a resolved Lookup of one word of the Book at the
// given time, as the plugin route would once the resolution job has run.
func (s *studyHarness) seedEvidenceLookup(device, digest string, book domain.Book, lemma, surface string, at time.Time) {
	s.t.Helper()
	var runID, corpusID, unitID string
	var sentence, token, start, end int64
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT cai.analysis_run_id::text, cai.corpus_id::text, cs.unit_id::text,
       t.sentence_ordinal, t.token_ordinal, t.start_offset, t.end_offset
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id = cai.owner_id AND cs.analysis_run_id = cai.analysis_run_id
   AND cs.corpus_id = cai.corpus_id
  JOIN corpus_tokens t ON t.owner_id = cs.owner_id AND t.analysis_run_id = cs.analysis_run_id
   AND t.corpus_id = cs.corpus_id AND t.sentence_ordinal = cs.sentence_ordinal
 WHERE cai.owner_id=$1 AND cai.book_id=$2 AND t.canonical_lemma=$3
 ORDER BY t.sentence_ordinal, t.token_ordinal
 LIMIT 1`, s.owner.ID, book.ID, lemma).Scan(&runID, &corpusID, &unitID, &sentence, &token, &start, &end))
	var lookupID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO lookups (owner_id, document_digest, device_id, word, selection, looked_up_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id::text`, s.owner.ID, digest, device, surface, surface, at).Scan(&lookupID))
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, lookupID, runID, unitID, start, end, sentence, token)
	require.NoError(s.t, err)
}

func evidenceRow(t *testing.T, body, label string) string {
	t.Helper()
	start := `data-study-state="` + label + `"`
	index := strings.Index(body, start)
	require.GreaterOrEqual(t, index, 0, "the page lists %q", label)
	rest := body[index:]
	if next := strings.Index(rest, `data-study-state="`); next > 0 {
		rest = rest[:next]
	}
	return rest
}

func TestStudyEvidencePageClassifiesEventsByTheirMomentAcrossTheLanguage(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	matureBook := s.seedBook("evidence-mature", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	learningBook := s.seedBook("evidence-learning", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.prepareStudyBooks()
	device := s.encounterDevice()
	start := s.clock.Now()

	// Both words are met before they are in study.
	s.placeBookReadSpan(device, "evid_haus_before", matureBook, start.Add(-2*time.Hour))
	s.placeBookReadSpan(device, "evid_buch_before", learningBook, start.Add(-time.Hour))
	s.seedEvidenceLookup(device, "evid_haus_before", matureBook, "haus", "Haus", start.Add(-2*time.Hour+time.Minute))

	s.take()
	progress := map[string]domain.StudyProgress{}
	for _, word := range s.progress() {
		progress[word.CanonicalLemma] = word
	}
	require.Contains(t, progress, "haus")
	require.Contains(t, progress, "buch")
	// One word becomes Mature at once, the other stays in study below 21 days.
	require.Equal(t, http.StatusSeeOther, s.post("/study/already-known", url.Values{
		"language": {"de"}, "progress": {progress["haus"].ID}, "reps": {"0"},
	}).Code)
	s.grade(progress["buch"], "again")

	// A word outside Study has its own Book, analysed but never introduced.
	outside := s.seedBook("evidence-outside", testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1})
	after := start.Add(3 * time.Hour)
	s.placeBookReadSpan(device, "evid_haus_after", matureBook, after)
	s.placeBookReadSpan(device, "evid_buch_after", learningBook, after.Add(time.Hour))
	s.placeBookReadSpan(device, "evid_buch_after_again", learningBook, after.Add(2*time.Hour))
	s.placeBookReadSpan(device, "evid_tisch_after", outside, after.Add(3*time.Hour))
	s.seedEvidenceLookup(device, "evid_haus_after", matureBook, "haus", "Haus", after.Add(time.Minute))
	s.seedEvidenceLookup(device, "evid_buch_after", learningBook, "buch", "Buch", after.Add(time.Hour+time.Minute))
	s.seedEvidenceLookup(device, "evid_tisch_after", outside, "tisch", "Tisch", after.Add(3*time.Hour+time.Minute))

	facts, err := s.store.StudyEvidence(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, facts.Histories[domain.WordItem("de", "haus", "NOUN", "")].Forms, "the Already-known answer's material form is in the history")
	require.NotEmpty(t, facts.Histories[domain.WordItem("de", "buch", "NOUN", "")].Forms, "the graded review's material form is in the history")

	page := getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Study evidence")
	assert.Contains(t, body, `<th scope="col">Study state</th>`)

	notInStudy := evidenceRow(t, body, "Not in study")
	assert.Contains(t, notInStudy, `<th scope="row">Not in study</th>`)
	assert.Contains(t, notInStudy, `<td class="study-evidence__number">3</td>`, "the two Encounters before study and the outside word's one")
	assert.Contains(t, notInStudy, `<td class="study-evidence__number">2</td>`, "the before-study Lookup and the outside word's one")
	assert.Contains(t, notInStudy, `<td class="study-evidence__number">66.7</td>`)

	inStudy := evidenceRow(t, body, "In study, not Mature")
	assert.Contains(t, inStudy, `<th scope="row">In study, not Mature</th>`)
	assert.Contains(t, inStudy, `<td class="study-evidence__number">2</td>`, "the two Encounters after the review")
	assert.Contains(t, inStudy, `<td class="study-evidence__number">1</td>`, "the one Lookup after the review")
	assert.Contains(t, inStudy, `<td class="study-evidence__number">50.0</td>`)

	mature := evidenceRow(t, body, "Mature")
	assert.Contains(t, mature, `<th scope="row">Mature</th>`)
	assert.Contains(t, mature, `<td class="study-evidence__number">1</td>`, "the one Encounter after Already known")
	assert.Contains(t, mature, `<td class="study-evidence__number">1</td>`, "the one Lookup after Already known")
	assert.Contains(t, mature, `<td class="study-evidence__number">100.0</td>`)

	unprefixed := getAs(t, s.h, "/study/evidence", s.cookies)
	assert.Equal(t, http.StatusSeeOther, unprefixed.Code, "the unprefixed route redirects to the language's page")
	assert.Equal(t, "/de/study/evidence", unprefixed.Header().Get("Location"))

	other := createAccount(t, s.ctx, s.store, "study-evidence-other", "other-password")
	otherCookies, _ := loginCookies(t, s.h, other.Username, "other-password")
	otherPage := getAs(t, s.h, "/de/study/evidence", otherCookies)
	assert.NotContains(t, otherPage.Body.String(), "66.7", "evidence belongs to its learner")
	assert.NotContains(t, otherPage.Body.String(), "In study, not Mature")
}

func TestStudyEvidencePageShowsItsEmptyStateWithoutDeviceData(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	// A German Book makes German a study language; no Read span or Lookup is
	// seeded, so the page still has no Device data.
	s.seedBook("evidence-empty", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	page := getAs(t, s.h, "/de/study/evidence", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "No Device reading yet")
	assert.Contains(t, page.Body.String(), `href="/devices"`)
	assert.NotContains(t, page.Body.String(), `id="study-evidence"`)
}
