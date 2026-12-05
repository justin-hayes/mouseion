//go:build integration && budget

package webapp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// The evidence page derives every Encounter and Lookup of a study language on
// every read (spec #3261, Further Notes: Performance). The fixture below is the
// volume of a learner months into several novels: four analysed Books of about
// 100,000 tokens, 5,000 placed Read spans covering most of their text, 3,000
// resolved Lookups, and a Study history of 3,000 words with a mix of Mature,
// lapsed and Already-known states plus responded Fluency contexts.
const (
	evidenceScaleBooks             = 4
	evidenceScaleSentencesPerBook  = 10000 // ten tokens each: 100,000 per Book
	evidenceScaleTokensPerSentence = 10
	evidenceScaleSpansPerBook      = 1250
	// evidenceScaleSentencesPerSpan is how many 60-character sentences one
	// placed Read span covers, so 1,250 spans cover a whole Book.
	evidenceScaleSentencesPerSpan = evidenceScaleSentencesPerBook / evidenceScaleSpansPerBook
	evidenceScaleLookups          = 3000
	evidenceScaleStudiedWords     = 3000
	evidenceScaleFluencyForms     = 500
)

// evidenceScaleDeadline is how long the Study evidence page may take on the
// fixture below. The language-wide derivation reads every Encounter in the
// Books, so unlike the candidate pages it grows with text already read. On the
// fixture it measured about 2.6 s before the fixes here and about 0.85-1.0 s
// after them on a 16-core machine; the budget keeps headroom for a loaded CI
// machine while still catching a return to an unscalable pass. The CI runner
// measured 1.9 s, still below the unscalable 2.6 s.
const evidenceScaleDeadline = 2500 * time.Millisecond

// evidenceScaleBook is a seeded Book's facts the fixture needs.
type evidenceScaleBook struct {
	id, corpusID, unitID, runID, digest string
}

// seedEvidenceScale seeds the fixture described above and returns the Books.
func (s *studyHarness) seedEvidenceScale() []evidenceScaleBook {
	s.t.Helper()
	books := make([]evidenceScaleBook, evidenceScaleBooks)
	base := s.clock.Now().Add(-120 * 24 * time.Hour)
	for i := range books {
		key := fmt.Sprintf("evidence-scale-%d", i)
		seeded := s.seedBook(key, testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
		corpusID, unitID := analysisUnit(s.t, s.store, s.owner.ID, seeded.ID)
		var runID string
		require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, seeded.ID).Scan(&runID))
		// Replace the seed's single sentence with the novel-length text.
		_, err := s.store.Pool().Exec(s.ctx, `
DELETE FROM corpus_tokens WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3`, s.owner.ID, runID, corpusID)
		require.NoError(s.t, err)
		_, err = s.store.Pool().Exec(s.ctx, `
DELETE FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3`, s.owner.ID, runID, corpusID)
		require.NoError(s.t, err)
		_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO corpus_sentences (owner_id, analysis_run_id, corpus_id, unit_id, sentence_ordinal, sentence_text, start_offset, end_offset)
SELECT $1, $2, $3, $4, n, 'Satz ' || n, n * 60, n * 60 + 59
  FROM generate_series(0, $5::bigint - 1) AS n`, s.owner.ID, runID, corpusID, unitID, evidenceScaleSentencesPerBook)
		require.NoError(s.t, err)
		_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO corpus_tokens (owner_id, language, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
	surface, raw_lemma, canonical_lemma, upos, dependency, head, start_offset, end_offset)
SELECT $1, 'de', $2, $3, s, k,
       'w' || ((s * 7 + k * 13 + $6::bigint) % 20000),
       'w' || ((s * 7 + k * 13 + $6::bigint) % 20000),
       'w' || ((s * 7 + k * 13 + $6::bigint) % 20000),
       CASE WHEN k % 3 = 0 THEN 'NOUN' ELSE 'VERB' END, 'dep', 0, s * 60 + k * 6, s * 60 + k * 6 + 5
  FROM generate_series(0, $4::bigint - 1) AS s
 CROSS JOIN generate_series(0, $5::int - 1) AS k`, s.owner.ID, runID, corpusID,
			evidenceScaleSentencesPerBook, evidenceScaleTokensPerSentence, i)
		require.NoError(s.t, err)
		books[i] = evidenceScaleBook{id: seeded.ID, corpusID: corpusID, unitID: unitID, runID: runID,
			digest: fmt.Sprintf("evidence_scale_%d", i)}
	}
	device := s.encounterDevice()
	s.seedEvidenceScaleSpans(books, base, device)
	s.seedEvidenceScaleLookups(books, base, device)
	s.seedEvidenceScaleStudy(base)
	_, err := s.store.Pool().Exec(s.ctx, `
ANALYZE corpus_tokens, corpus_sentences, read_span_placements, read_spans, document_links,
        current_analysis_identity, lookups, lookup_resolutions, study_progress, study_review_log,
        study_material, study_fluency_context, study_fluency_response`)
	require.NoError(s.t, err)
	return books
}

// seedEvidenceScaleSpans stores placed Read spans that between them cover each
// Book's text once. Every span has its own Document digest, so each shows its
// text anew.
func (s *studyHarness) seedEvidenceScaleSpans(books []evidenceScaleBook, base time.Time, device string) {
	s.t.Helper()
	for i, book := range books {
		_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO document_links (owner_id, document_digest, book_id, how)
SELECT $1, $2 || '_' || g, $3, 'confirmed'
  FROM generate_series(1, $4::int) AS g`, s.owner.ID, book.digest, book.id, evidenceScaleSpansPerBook)
		require.NoError(s.t, err)
		_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
SELECT $1, $2 || '_' || g, $3,
       '/body/DocFragment[1]/body/p[' || g || ']/text().0',
       '/body/DocFragment[1]/body/p[' || g || ']/text().500',
       $4::timestamptz + ($5::int * interval '1 day') + (g * interval '30 minutes'), 30
  FROM generate_series(1, $6::int) AS g`,
			s.owner.ID, book.digest, device, base, i, evidenceScaleSpansPerBook)
		require.NoError(s.t, err)
		_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
SELECT rs.id, $1, $2, $3,
       (g - 1) * $5::bigint, g * $5::bigint, 'exact', 'exact'
  FROM read_spans rs
 CROSS JOIN LATERAL (SELECT split_part(rs.document_digest, '_', 4)::bigint AS g) AS parts
 WHERE rs.owner_id = $4 AND rs.document_digest LIKE $6 || '_%'`,
			book.runID, book.corpusID, book.unitID, s.owner.ID,
			int64(evidenceScaleSentencesPerSpan*60), book.digest)
		require.NoError(s.t, err)
	}
}

// seedEvidenceScaleLookups stores resolved Lookups of the Books' tokens, spread
// over the seeded reading months.
func (s *studyHarness) seedEvidenceScaleLookups(books []evidenceScaleBook, base time.Time, device string) {
	s.t.Helper()
	perBook := evidenceScaleLookups / evidenceScaleBooks
	for _, book := range books {
		_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO lookups (owner_id, document_digest, device_id, word, selection, looked_up_at)
SELECT $1, $2 || '_1', $3, 'lookup-' || s || '-3', 'lookup',
       $4::timestamptz + ((s % 700) * interval '4 hours')
  FROM generate_series(0, $5::int - 1) AS s`, s.owner.ID, book.digest, device, base, perBook)
		require.NoError(s.t, err)
	}
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
SELECT l.id, t.analysis_run_id, cs.unit_id, t.start_offset, t.end_offset, t.sentence_ordinal, t.token_ordinal
  FROM lookups l
  JOIN document_links dl ON dl.owner_id = l.owner_id AND dl.document_digest = l.document_digest
  JOIN current_analysis_identity cai ON cai.owner_id = dl.owner_id AND cai.book_id = dl.book_id
  JOIN corpus_tokens t ON t.owner_id = l.owner_id AND t.analysis_run_id = cai.analysis_run_id
   AND t.corpus_id = cai.corpus_id
   AND t.sentence_ordinal = split_part(l.word, '-', 2)::bigint
   AND t.token_ordinal = split_part(l.word, '-', 3)::bigint
  JOIN corpus_sentences cs ON cs.owner_id = t.owner_id AND cs.analysis_run_id = t.analysis_run_id
   AND cs.corpus_id = t.corpus_id AND cs.sentence_ordinal = t.sentence_ordinal
 WHERE l.owner_id = $1 AND l.word LIKE 'lookup-%'`, s.owner.ID)
	require.NoError(s.t, err)
}

// seedEvidenceScaleStudy stores 3,000 words in study with review histories that
// include Mature words, lapsed words, words still below the Mature interval and
// Already-known answers, plus responded Fluency contexts.
func (s *studyHarness) seedEvidenceScaleStudy(base time.Time) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_material (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	state, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation)
SELECT DISTINCT ON (t.canonical_lemma, t.upos)
       $1, 'word', 'de', t.canonical_lemma, t.upos, COALESCE(t.lexical_discriminator, ''), 'ready',
       cai.book_id, t.analysis_run_id, t.corpus_id, t.sentence_ordinal, t.token_ordinal,
       cs.sentence_text, t.surface, 'the ' || t.surface, 'the ' || t.surface || ' stands.'
  FROM corpus_tokens t
  JOIN current_analysis_identity cai ON cai.owner_id = t.owner_id AND cai.analysis_run_id = t.analysis_run_id
   AND cai.corpus_id = t.corpus_id
  JOIN corpus_sentences cs ON cs.owner_id = t.owner_id AND cs.analysis_run_id = t.analysis_run_id
   AND cs.corpus_id = t.corpus_id AND cs.sentence_ordinal = t.sentence_ordinal
 WHERE t.owner_id = $1 AND t.language = 'de' AND t.token_ordinal = 3
 ORDER BY t.canonical_lemma, t.upos, t.sentence_ordinal
 LIMIT $2`, s.owner.ID, evidenceScaleStudiedWords)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	material_id, introduced_at, learned_meaning, state, due, scheduled_days, reps)
SELECT $1, m.item_kind, m.language, m.canonical_lemma, m.upos, m.lexical_discriminator,
       m.id, $2::timestamptz, 'meaning', 'review', $2::timestamptz, 1, 1
  FROM study_material m
 WHERE m.owner_id = $1 AND m.language = 'de' AND m.state = 'ready'`, s.owner.ID, base)
	require.NoError(s.t, err)
	// A third of the words reach Mature early; a third lapse later; the rest
	// stay below the Mature interval. The row number is stable within the seed.
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after)
SELECT $1, p.id, p.material_id, 'got-it',
       $2::timestamptz + (20 * interval '1 day') + ((rn % 40) * interval '1 hour'),
       ($2::timestamptz + (20 * interval '1 day'))::date,
       '{"state":"learning"}'::jsonb,
       CASE WHEN rn % 3 = 0
            THEN '{"state":"review","scheduled_days":30}'::jsonb
            WHEN rn % 3 = 1
            THEN '{"state":"review","scheduled_days":30}'::jsonb
            ELSE '{"state":"review","scheduled_days":5}'::jsonb END
  FROM (SELECT id, material_id, row_number() OVER (ORDER BY canonical_lemma, upos) AS rn
          FROM study_progress WHERE owner_id = $1 AND language = 'de') AS p`, s.owner.ID, base)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after)
SELECT $1, p.id, p.material_id, 'again',
       $2::timestamptz + (70 * interval '1 day'),
       ($2::timestamptz + (70 * interval '1 day'))::date,
       '{"state":"review","scheduled_days":30}'::jsonb,
       '{"state":"relearning","scheduled_days":1}'::jsonb
  FROM (SELECT id, material_id, row_number() OVER (ORDER BY canonical_lemma, upos) AS rn
          FROM study_progress WHERE owner_id = $1 AND language = 'de') AS p
 WHERE p.rn % 3 = 1`, s.owner.ID, base)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	progress_id, material_id, source, answered_at, study_day)
SELECT $1, 'word', 'de', p.canonical_lemma, p.upos, p.lexical_discriminator, p.id, p.material_id,
       'introduction', $2::timestamptz + (40 * interval '1 day'),
       ($2::timestamptz + (40 * interval '1 day'))::date
  FROM (SELECT id, material_id, canonical_lemma, upos, lexical_discriminator,
               row_number() OVER (ORDER BY canonical_lemma, upos) AS rn
          FROM study_progress WHERE owner_id = $1 AND language = 'de') AS p
 WHERE p.rn % 7 = 0`, s.owner.ID, base)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO study_fluency_context (owner_id, item_kind, progress_id, agreement, reason, book_id,
	analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss,
	sentence_translation, form_surface)
SELECT $1, 'word', p.id, 'agrees', 'same-meaning', m.book_id, m.analysis_run_id, m.corpus_id,
       m.sentence_ordinal, m.token_ordinal, m.sentence, m.target_word, m.gloss,
       m.sentence_translation, m.target_word
  FROM (SELECT id, material_id, row_number() OVER (ORDER BY canonical_lemma, upos) AS rn
          FROM study_progress WHERE owner_id = $1 AND language = 'de') AS p
  JOIN study_material m ON m.owner_id = $1 AND m.id = p.material_id
 WHERE p.rn % 6 = 0
 LIMIT $2`, s.owner.ID, evidenceScaleFluencyForms)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO study_fluency_response (owner_id, context_id, response, responded_at)
SELECT $1, c.id, 'recognised', $2::timestamptz + (50 * interval '1 day')
  FROM study_fluency_context c
  JOIN study_progress p ON p.owner_id = c.owner_id AND p.id = c.progress_id
 WHERE c.owner_id = $1 AND p.language = 'de'`, s.owner.ID, base)
	require.NoError(s.t, err)
}

// TestStudyEvidencePageStaysFastOnTheScaleLibrary measures the language-wide
// derived read on months of reading: four novel-length analysed Books, 5,000
// placed Read spans over most of their 400,000 tokens, 3,000 resolved Lookups
// and 3,000 words of Study history.
//
//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestStudyEvidencePageStaysFastOnTheScaleLibrary(t *testing.T) {
	s := newStudyHarness(t)
	s.seedEvidenceScale()

	// A first request warms the connection pool and Postgres plans; the timed
	// requests are the page as a learner sees it repeatedly.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/evidence", s.cookies).Code)
	t.Logf("the evidence scale fixture holds %d Books (%d tokens), %d spans and %d lookups",
		evidenceScaleBooks, evidenceScaleBooks*evidenceScaleSentencesPerBook*evidenceScaleTokensPerSentence,
		evidenceScaleBooks*evidenceScaleSpansPerBook, evidenceScaleLookups)
	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	var page *httptest.ResponseRecorder
	runs := make([]time.Duration, repetitions)
	for i := range runs {
		started := time.Now()
		page = getAs(t, s.h, "/de/study/evidence", s.cookies)
		runs[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("the Study evidence page", i+1, repetitions, runs[i]))
	}
	fastest := testutil.FastestRun(runs)
	t.Log(testutil.BudgetVerdictLog("the Study evidence page", fastest, repetitions, evidenceScaleDeadline))
	t.Run("the Study evidence page answers", func(t *testing.T) {
		require.Equal(t, http.StatusOK, page.Code)
		require.Contains(t, page.Body.String(), `data-study-state="Mature, in a form Study has shown"`)
	})
	t.Run("the Study evidence page stays within the deadline", func(t *testing.T) {
		require.Less(t, fastest, evidenceScaleDeadline, "the Study evidence page took %s", fastest)
	})
}
