//go:build integration && budget

package persistence

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// studyScreeningCandidatesBudget is how long building the Screening candidate
// list may take over a learner's library. The list backs the Screening page and
// the waiting-words count on the Study page's Screening link, so it must stay
// interactive (#3829). On a learner's 293,000-token library with 846 Read text
// ranges it took 4.1 s once its reads ran on generic plans, and about 0.73 s on
// custom plans; this test's library took about 3 s. Testing Read text with
// multiranges, reading lemma sets that stay cheap on a generic plan, checking
// each frequency form once across Books, and running the independent reads at
// once bring both to about 0.2-0.3 s on a busy machine.
const studyScreeningCandidatesBudget = 400 * time.Millisecond

// screeningScaleLibrary is the shape of the Screening scale library: three
// Books of 8 units of 1,250 sentences of ten tokens each, 300,000 tokens in
// all, the size of the learner library the budget was measured on.
var screeningScaleLibrary = scaleLibrary{books: 3, units: 8, sentencesPerUnit: screeningScaleSentencesPerUnit}

// screeningScaleSentencesPerUnit is how many 60-character sentences each unit
// of the Screening scale library holds, and screeningScaleUnitLength the unit's
// length in the Book's text.
const (
	screeningScaleSentencesPerUnit = 1250
	screeningScaleUnitLength       = screeningScaleSentencesPerUnit * 60
)

// screeningScaleReadSentences is how far into each Book the learner has read:
// every fourth sentence of the first 1,332 is Read text, so each Book holds
// 333 Read text ranges, a thousand in all.
const screeningScaleReadSentences = 1332

// TestStudyScreeningCandidatesStayInteractiveOnALearnersLibrary seeds a
// learner's library with Read text spread over a thousand ranges, and holds
// that building the Screening candidate list stays within its budget on the
// plans PostgreSQL settles on after five executions and on generic plans.
func TestStudyScreeningCandidatesStayInteractiveOnALearnersLibrary(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	databaseURL := integrationDatabase(t, ctx)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "study-screening-scale")
	require.NoError(t, err)
	seedScreeningScale(t, ctx, store, owner.ID)

	candidates, err := store.ListStudyScreeningCandidates(ctx, owner.ID, "de")
	require.NoError(t, err)
	t.Logf("%d Screening candidates", len(candidates))
	t.Run("the library offers a learner's worth of words", func(t *testing.T) {
		require.Greater(t, len(candidates), 2000)
		multipleForms := 0
		for _, candidate := range candidates {
			require.GreaterOrEqual(t, candidate.LemmaOccurrences, candidate.Occurrences, "%v", candidate.StudyItem)
			if len(candidate.Forms) > 1 {
				multipleForms++
			}
		}
		require.Greater(t, multipleForms, len(candidates)/2, "most words are written several ways")
	})

	// PostgreSQL may switch a prepared statement to a generic plan after five
	// executions on a connection, where a parameter's value no longer shapes
	// the plan; that is where the list once took seconds. Measure on the plans
	// the cache settles on after warming, and on generic plans forced.
	settled := measureScreeningCandidates(t, ctx, store, owner.ID, "on the settled plans")
	genericURL, err := url.Parse(databaseURL)
	require.NoError(t, err)
	query := genericURL.Query()
	query.Set("plan_cache_mode", "force_generic_plan")
	genericURL.RawQuery = query.Encode()
	generic := measureScreeningCandidates(t, ctx, openIntegrationStore(t, ctx, genericURL.String()), owner.ID, "on generic plans")
	t.Run("the candidate list stays within its budget on the settled plans", func(t *testing.T) {
		require.Less(t, settled, studyScreeningCandidatesBudget)
	})
	t.Run("the candidate list stays within its budget on generic plans", func(t *testing.T) {
		require.Less(t, generic, studyScreeningCandidatesBudget)
	})
}

// measureScreeningCandidates warms the store's connections, then returns the
// fastest of the configured repetitions of building the candidate list.
func measureScreeningCandidates(t *testing.T, ctx context.Context, store *PostgresStore, owner, plans string) time.Duration {
	t.Helper()
	read := func() time.Duration {
		started := time.Now()
		_, err := store.ListStudyScreeningCandidates(ctx, owner, "de")
		elapsed := time.Since(started)
		require.NoError(t, err)
		return elapsed
	}
	for range 10 {
		read()
	}
	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	what := "ListStudyScreeningCandidates " + plans
	runs := make([]time.Duration, repetitions)
	for i := range runs {
		runs[i] = read()
		t.Log(testutil.BudgetRunLog(what, i+1, repetitions, runs[i]))
	}
	fastest := testutil.FastestRun(runs)
	t.Log(testutil.BudgetVerdictLog(what, fastest, repetitions, studyScreeningCandidatesBudget))
	return fastest
}

// seedScreeningScale seeds the Screening scale library: the Books, their Read
// text, the Browse projection the candidates come from, person entities at a
// novel's density, a few learner corrections and two hundred Not yet answers. It
// collects statistics so the reads plan as a deployed database's would.
func seedScreeningScale(t *testing.T, ctx context.Context, store *PostgresStore, owner string) {
	t.Helper()
	device, err := store.CreateDevice(ctx, owner, "Palma", "screening-scale-"+uuid.NewString(), "keyhash")
	require.NoError(t, err)
	for index := range screeningScaleLibrary.books {
		seedScreeningScaleBook(t, ctx, store, owner, device.ID, index)
	}
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO vocabulary_browse_counts(owner_id,book_id,language,analysis_run_id,corpus_id,canonical_lemma,upos,occurrence_count,lexical_discriminator)
		SELECT t.owner_id, cai.book_id, t.language, t.analysis_run_id, t.corpus_id, t.canonical_lemma, t.upos,
		       count(*), COALESCE(t.lexical_discriminator, '')
		  FROM corpus_tokens t
		  JOIN current_analysis_identity cai ON cai.owner_id = t.owner_id AND cai.analysis_run_id = t.analysis_run_id
		   AND cai.corpus_id = t.corpus_id
		 WHERE t.owner_id = $1
		 GROUP BY t.owner_id, cai.book_id, t.language, t.analysis_run_id, t.corpus_id, t.canonical_lemma, t.upos, t.lexical_discriminator`, owner)
	require.NoError(t, err)
	// Person entities at a novel's density: one in every other sentence,
	// spanning two words.
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO corpus_named_entities(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,type)
		SELECT s.owner_id, s.analysis_run_id, s.corpus_id, s.sentence_ordinal, 1, 2, 'person'
		  FROM corpus_sentences s
		 WHERE s.owner_id = $1 AND s.sentence_ordinal % 2 = 0`, owner)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO study_screening_not_yet(owner_id,item_kind,language,canonical_lemma,upos,lexical_discriminator,answered_at)
		SELECT $1, 'word', 'de', 'w' || n, 'NOUN', '', now() FROM generate_series(0, 199) AS n`, owner)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `ANALYZE`)
	require.NoError(t, err)
}

// seedScreeningScaleBook creates one analyzed Book of the Screening scale
// library, links it to a document the learner read, and places a Read span over
// every fourth of its first sentences. Half of its tokens are non-vocabulary
// parts of speech; the vocabulary words come from 4,000 lemmas, each written
// several ways. Its units follow one another in the Book's text, so a Read text
// range names one stretch of one unit.
func seedScreeningScaleBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, device string, index int) {
	t.Helper()
	library := screeningScaleLibrary
	units := make([]domain.ExtractedUnit, library.units)
	var offset uint64
	for u := range units {
		text := fmt.Sprintf("Kapitel %d", u)
		text += strings.Repeat(" ", screeningScaleUnitLength-len(text))
		units[u] = concordanceUnit(uint64(u), fmt.Sprintf("screening-%d-%d", index, u), text, offset, offset+screeningScaleUnitLength)
		offset += screeningScaleUnitLength + 2
	}
	book, source := createConcordanceBook(t, ctx, store, owner, fmt.Sprintf("Screening Book %02d", index), fmt.Sprintf("screening-%s-%d", owner, index), units)
	insertConcordanceAnalysis(t, ctx, store, source, true, nil)
	corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner, book.ID)
	sentences := library.units * library.sentencesPerUnit
	_, err := store.Pool().Exec(ctx, `
		INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
		SELECT $1, $2, $3, 'epub-unit-v1:' || (n / $5) || ':screening-' || $4::int || '-' || (n / $5),
		       n, 'Satz ' || n, (n % $5) * 60, (n % $5) * 60 + 59
		  FROM generate_series(0, $6::bigint - 1) AS n
		 ORDER BY n`,
		owner, run, corpus, index, library.sentencesPerUnit, sentences)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,
			surface,raw_lemma,canonical_lemma,upos,dependency,head,start_offset,end_offset)
		SELECT $1, 'de', $2, $3, s, k, w.surface, w.lemma, w.lemma, w.upos, 'dep', 0,
		       (s % $4) * 60 + k * 6, (s % $4) * 60 + k * 6 + 5
		  FROM generate_series(0, $5::bigint - 1) AS s
		 CROSS JOIN generate_series(0, 9) AS k
		 CROSS JOIN LATERAL (SELECT 'w' || ((s * 7 + k * 13 + $6::bigint * 101) % 4000) AS word) v
		 CROSS JOIN LATERAL (SELECT
		       CASE k WHEN 0 THEN 'Der' WHEN 2 THEN 'mit' WHEN 5 THEN 'er' WHEN 7 THEN 'und' WHEN 9 THEN '.'
		            ELSE v.word || (ARRAY['', 'e', 'en', 'es'])[(s / 4000 + k) % 4 + 1] END AS surface,
		       CASE k WHEN 0 THEN 'der' WHEN 2 THEN 'mit' WHEN 5 THEN 'er' WHEN 7 THEN 'und' WHEN 9 THEN '.'
		            ELSE v.word END AS lemma,
		       CASE k WHEN 0 THEN 'DET' WHEN 2 THEN 'ADP' WHEN 4 THEN 'VERB' WHEN 5 THEN 'PRON' WHEN 6 THEN 'ADJ'
		            WHEN 7 THEN 'CCONJ' WHEN 8 THEN 'ADV' WHEN 9 THEN 'PUNCT' ELSE 'NOUN' END AS upos) w
		 ORDER BY s, k`,
		owner, run, corpus, library.sentencesPerUnit, sentences, index)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO vocabulary_browse_count_readiness(owner_id,book_id,language,analysis_run_id,corpus_id,builder_version)
		VALUES($1,$2,'de',$3,$4,$5)`, owner, book.ID, run, corpus, VocabularyBrowseCountBuilderVersion)
	require.NoError(t, err)

	digest := fmt.Sprintf("screening%032x", index)
	_, err = store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1,$2,$3,'confirmed')`, owner, digest, book.ID)
	require.NoError(t, err)
	// One counting Read span over each fourth sentence, placed in the current
	// analysis; the sentence ordinal rides in the span's XPointer.
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
		SELECT $1, $2, $3, '/body/DocFragment[1]/body/p[' || n || ']/text().0', '/body/DocFragment[1]/body/p[' || n || ']/text().0',
		       now() - interval '30 days' + n * interval '1 minute', 30
		  FROM generate_series(0, $4::bigint - 1, 4) AS n`,
		owner, digest, device, screeningScaleReadSentences)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
		SELECT r.id, $3, $4, 'epub-unit-v1:' || (x.n / $5) || ':screening-' || $6::int || '-' || (x.n / $5),
		       (x.n % $5) * 60, (x.n % $5) * 60 + 59, 'exact', 'exact'
		  FROM read_spans r
		 CROSS JOIN LATERAL (SELECT substring(r.start_xpointer FROM 'p\[(\d+)\]')::bigint AS n) x
		 WHERE r.owner_id = $1 AND r.document_digest = $2`,
		owner, digest, run, corpus, library.sentencesPerUnit, index)
	require.NoError(t, err)

	// A few learner corrections, in the Read text: some move a word to
	// another lemma, some exclude it.
	for n := int64(0); n < 40; n += 4 {
		unit := fmt.Sprintf("epub-unit-v1:0:screening-%d-0", index)
		start := n*60 + 3*6
		if n%8 == 0 {
			insertOccurrenceDecision(t, ctx, store, owner, book.ID, corpus, run, unit, start, start+5, "korrigiert", false)
		} else {
			insertOccurrenceDecision(t, ctx, store, owner, book.ID, corpus, run, unit, start, start+5, "", true)
		}
	}
}
