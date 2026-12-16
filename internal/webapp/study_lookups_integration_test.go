//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/reqtiming"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedWordLookups gives the Book a linked digest and stores count resolved
// Lookups of word against its current analysis, as the plugin and the
// resolution job would: each at a distinct occurrence of the word, so a count
// of N is N occurrences. It returns once the Lookups resolve.
func (s *studyHarness) seedWordLookups(t *testing.T, book domain.Book, word string, count int) {
	t.Helper()
	var runID, corpusID, unitID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT ct.analysis_run_id::text, ct.corpus_id::text, cs.unit_id::text
  FROM corpus_tokens ct
  JOIN corpus_sentences cs ON cs.owner_id=ct.owner_id AND cs.analysis_run_id=ct.analysis_run_id
    AND cs.corpus_id=ct.corpus_id AND cs.sentence_ordinal=ct.sentence_ordinal
 WHERE ct.owner_id=$1 AND ct.canonical_lemma=$2
   AND ct.analysis_run_id=(SELECT bca.analysis_run_id FROM book_current_analyses bca WHERE bca.owner_id=$1 AND bca.book_id=$3)
 LIMIT 1`, s.owner.ID, word, book.ID).Scan(&runID, &corpusID, &unitID))
	type occurrence struct{ sentence, token, start, end int64 }
	var occurrences []occurrence
	rows, err := s.store.Pool().Query(s.ctx, `
SELECT ct.sentence_ordinal, ct.token_ordinal, ct.start_offset, ct.end_offset
  FROM corpus_tokens ct
 WHERE ct.owner_id=$1 AND ct.canonical_lemma=$2 AND ct.analysis_run_id=$3
 ORDER BY ct.sentence_ordinal, ct.token_ordinal
 LIMIT $4`, s.owner.ID, word, runID, count)
	require.NoError(t, err)
	t.Cleanup(func() { rows.Close() })
	for rows.Next() {
		var at occurrence
		require.NoError(t, rows.Scan(&at.sentence, &at.token, &at.start, &at.end))
		occurrences = append(occurrences, at)
	}
	require.NoError(t, rows.Err())
	require.Len(t, occurrences, count, "the Book has as many occurrences of %q as Lookups seeded", word)
	digest := "studylookups" + book.ID[:8]
	_, err = s.store.Pool().Exec(s.ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')
		ON CONFLICT DO NOTHING`, s.owner.ID, digest, book.ID)
	require.NoError(t, err)
	var deviceID string
	err = s.store.Pool().QueryRow(s.ctx, `SELECT id::text FROM devices WHERE owner_id=$1 AND username=$2`, s.owner.ID, "study-lookups-palma").Scan(&deviceID)
	if err != nil {
		device, createErr := s.store.CreateDevice(s.ctx, s.owner.ID, "Palma", "study-lookups-palma", "keyhash")
		require.NoError(t, createErr)
		deviceID = device.ID
	}
	lookups := make([]domain.Lookup, 0, count)
	for i := range count {
		lookups = append(lookups, domain.Lookup{Word: word, LookedUpAt: time.Now().UTC().Add(-time.Duration(i) * time.Minute)})
	}
	for i := range lookups {
		lookups[i].Digest = digest
	}
	receipt, err := s.store.RecordLookups(s.ctx, s.owner.ID, deviceID, domain.LookupBatch{
		Documents: []domain.PluginDocument{{Digest: digest, Title: book.Title}},
		Lookups:   lookups,
	}, time.Now().UTC())
	require.NoError(t, err)
	require.Equal(t, count, receipt.Accepted)
	rows, err = s.store.Pool().Query(s.ctx, `SELECT id::text FROM lookups WHERE owner_id=$1 AND document_digest=$2 AND word=$3 ORDER BY id`, s.owner.ID, digest, word)
	require.NoError(t, err)
	defer rows.Close()
	index := 0
	for rows.Next() {
		var lookupID string
		require.NoError(t, rows.Scan(&lookupID))
		at := occurrences[index]
		_, err := s.store.Pool().Exec(s.ctx, `INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, lookupID, runID, unitID, at.start, at.end, at.sentence, at.token)
		require.NoError(t, err)
		index++
	}
	require.NoError(t, rows.Err())
}

// TestStudyLeadsWithWordsUpcomingInTheCurrentReadingAndOrdersLookedUpOnesByFrequency
// holds ADR 0194 §2's effect on the stream and its cards: a word looked up twice
// is offered in frequency order behind a more frequent word and its card shows
// no New-word reason, while a word upcoming at least UpcomingMinCount times in
// the Current reading still leads tier 1 and explains why.
func TestStudyLeadsWithWordsUpcomingInTheCurrentReadingAndOrdersLookedUpOnesByFrequency(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 3})
	// The Reading position sits after "haus" and "buch" are read wholly and
	// after the first "tisch" occurrence, leaving two "tisch" upcoming in the
	// Current reading.
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 6)
	s.seedWordLookups(t, book, "buch", 2)

	s.startStudy()

	stream, err := s.store.GetStudyStream(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, []string{"tisch", "haus", "buch"}, lemmasOf(stream.Ordered(nil)),
		"the word upcoming twice in the Current reading leads; the repeatedly looked-up word stays in frequency order behind the more frequent word")
	assert.Equal(t, domain.StudyTierUpcomingCurrent,
		domain.StudyPlacementOf(domain.WordItem("de", "tisch", "NOUN", ""), stream.Signals).Tier)
	assert.Equal(t, domain.StudyTierFrequency,
		domain.StudyPlacementOf(domain.WordItem("de", "buch", "NOUN", ""), stream.Signals).Tier)

	s.take()
	first := s.currentCard()
	require.Equal(t, "tisch", first.CanonicalLemma, "the first card offered is the word upcoming in the Current reading")
	page, queries := s.tracedPage()
	t.Run("the question card says why before the answer", func(t *testing.T) {
		require.Contains(t, page, `Coming up 2× in <em lang="de">Study reading</em>`)
		require.Contains(t, page, `data-study-reason`)
	})
	// The reason needs only the Upcoming count; Read text is the costliest part
	// of the old language-wide read and the card never uses it (#3452). The
	// placed Read span pieces are not named: the card's encounter line reads
	// them too.
	t.Run("an introduction card reads no Read text", func(t *testing.T) {
		require.NotEmpty(t, queries, "the tracer records the render's queries")
		for _, readTextQuery := range []string{
			"ListStudyReadTextBooks", "ListReadSpanSentenceCandidatesForBooks", "ListStudyBookSentenceCounts",
		} {
			require.NotContains(t, queries, readTextQuery)
		}
	})

	s.grade(first, "got-it")
	second := s.currentCard()
	require.Equal(t, "haus", second.CanonicalLemma, "the more frequent word follows in frequency order")
	s.grade(second, "got-it")
	require.Equal(t, "buch", s.currentCard().CanonicalLemma, "the repeatedly looked-up word is offered in frequency order")
	buchPage := s.page()
	assert.NotContains(t, buchPage, "You looked this up", "a Lookup no longer explains a new word (ADR 0194 §2)")
	assert.NotContains(t, buchPage, `data-study-reason`, "the frequency-order card shows no New-word reason")
}

// tracedPage renders Today under a request-timing context and returns the page
// with the names of the queries the render ran.
func (s *studyHarness) tracedPage() (string, []string) {
	s.t.Helper()
	ctx, recorder := reqtiming.NewContext(s.t.Context())
	response := getAsIn(ctx, s.h, "/de/study", s.cookies)
	require.Equal(s.t, http.StatusOK, response.Code)
	recorded := recorder.Queries()
	names := make([]string, 0, len(recorded))
	for _, query := range recorded {
		names = append(names, query.Name)
	}
	return response.Body.String(), names
}

// lemmasOf is the candidates' lemmas in stream order.
func lemmasOf(ordered []domain.StudyCandidate) []string {
	lemmas := make([]string, len(ordered))
	for i, candidate := range ordered {
		lemmas[i] = candidate.CanonicalLemma
	}
	return lemmas
}
