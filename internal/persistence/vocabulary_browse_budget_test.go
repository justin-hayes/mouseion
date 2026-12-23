//go:build integration && budget

package persistence

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// vocabularyBrowseScaleBudget is the two-second warm-median target of ADR 0208
// §6 and ADR 0084 for the all-Books Vocabulary list on a deployed-size library.
const vocabularyBrowseScaleBudget = 2 * time.Second

// seedVocabularyBudgetLibrary seeds the scale test's German library (20 Books
// of 9,000 words) for the Vocabulary budget test. It is the shared place later
// tickets extend the library with reading marks before measuring the same list.
func seedVocabularyBudgetLibrary(t *testing.T, ctx context.Context, store *PostgresStore, owner string) []string {
	t.Helper()
	return seedBrowseScaleLibrary(t, ctx, store, owner, browseScaleLibraries[0])
}

// seedVocabularyBudgetReadingMarks gives five of the budget library's Books the
// reading marks the all-Books list must include: 100,000 analyzed tokens each,
// a Read span covering each whole Book, and 400 resolved Lookups across them.
// The tokens carry the same effective identities as the projection's top core
// rows so the list's first page carries non-zero marks while the library stays
// the scale fixture's.
func seedVocabularyBudgetReadingMarks(t *testing.T, ctx context.Context, store *PostgresStore, owner string, books []string) {
	t.Helper()
	require.GreaterOrEqual(t, len(books), 5)
	device, err := store.CreateDevice(ctx, owner, "Budget Device", "vocabulary-budget-device", "budget-key-hash")
	require.NoError(t, err)
	const (
		tokensPerBook     = 100000
		lookupsPerBook    = 80
		coreIdentities    = 3000
		libraryIdentities = 9000
	)
	for index, bookID := range books[:5] {
		var run, corpus, unit string
		require.NoError(t, store.Pool().QueryRow(ctx, `
			SELECT cai.analysis_run_id::text, cai.corpus_id::text, u.unit_id
			  FROM current_analysis_identity cai
			  JOIN source_material_units u ON u.owner_id=cai.owner_id AND u.source_material_id=cai.source_material_id AND u.snapshot_id=cai.snapshot_id
			 WHERE cai.owner_id=$1 AND cai.book_id=$2
			 ORDER BY u.unit_order
			 LIMIT 1`, owner, bookID).Scan(&run, &corpus, &unit))
		_, err := store.Pool().Exec(ctx, `
			INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
			SELECT $1,$2,$3,$4,s,'budget '||s,(s-1)*60,(s-1)*60+59
			  FROM generate_series(1,$5::bigint) s`, owner, run, corpus, unit, int64(tokensPerBook/10))
		require.NoError(t, err)
		_, err = store.Pool().Exec(ctx, `
			WITH tok AS (
				SELECT s, k,
					CASE WHEN (((s-1)*10 + k) % $5::int) < $6::int THEN ((s-1)*10 + k) % $5::int
					     ELSE $6::int + $7::int * (($5::int - $6::int) / 2) + (((s-1)*10 + k) % $5::int - $6::int) END AS id
				  FROM generate_series(1,$4::bigint) s
				 CROSS JOIN generate_series(0,9) k
			)
			INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,
				surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset)
			SELECT $1,'de',$2,$3,s,k,
			       'wort'||lpad(id::text,6,'0'),'wort'||lpad(id::text,6,'0'),'wort'||lpad(id::text,6,'0'),
			       (ARRAY['NOUN','VERB','ADJ','ADV'])[(id % 4)::int + 1],'root',0,'{}',
			       (s-1)*60 + k*6, (s-1)*60 + k*6 + 5
			  FROM tok`, owner, run, corpus, int64(tokensPerBook/10), libraryIdentities, coreIdentities, index)
		require.NoError(t, err)

		digest := fmt.Sprintf("%032x", index+1)
		_, err = store.Pool().Exec(ctx, `
			INSERT INTO document_links(owner_id,document_digest,book_id,how) VALUES($1,$2,$3,'confirmed')`,
			owner, digest, bookID)
		require.NoError(t, err)
		_, err = store.Pool().Exec(ctx, `
			WITH span AS (
				INSERT INTO read_spans(owner_id,document_digest,device_id,start_xpointer,end_xpointer,started_at,duration_seconds)
				VALUES($1,$2,$3,'/body/DocFragment[2]/body/p[1]/text().0','/body/DocFragment[2]/body/p[10000]/text().0',now(),120)
				RETURNING id
			)
			INSERT INTO read_span_placements(read_span_id,analysis_run_id,corpus_id,unit_id,span_start,span_end,start_precision,end_precision)
			SELECT span.id,$4,$5,$6,0,$7,'exact','exact' FROM span`,
			owner, digest, device.ID, run, corpus, unit, int64(tokensPerBook/10)*60)
		require.NoError(t, err)
		_, err = store.Pool().Exec(ctx, `
			WITH src AS (
				SELECT g::bigint AS g, (49 + 50 * ((g - 1) % 60))::bigint AS id
				  FROM generate_series(1,$6::bigint) g
			), inserted AS (
				INSERT INTO lookups(owner_id,document_digest,device_id,word,selection,looked_up_at,received_at)
				SELECT $1,$3,$2,'budget-'||src.g,'budget-'||src.g,now() + src.g * interval '1 second',now()
				  FROM src
				RETURNING id, word
			), matched AS (
				SELECT inserted.id AS lookup_id, src.g, src.id
				  FROM inserted JOIN src ON inserted.word = 'budget-'||src.g
			)
			INSERT INTO lookup_resolutions(lookup_id,analysis_run_id,unit_id,span_start,span_end,sentence_ordinal,token_ordinal)
			SELECT matched.lookup_id,$4,$5,t.start_offset,t.end_offset,t.sentence_ordinal,t.token_ordinal
			  FROM matched
			  CROSS JOIN LATERAL (
				SELECT t.sentence_ordinal,t.token_ordinal,t.start_offset,t.end_offset
				  FROM corpus_tokens t
				 WHERE t.owner_id=$1 AND t.analysis_run_id=$4 AND t.corpus_id=$7
				   AND t.canonical_lemma='wort'||lpad(matched.id::text,6,'0')
				   AND t.upos=(ARRAY['NOUN','VERB','ADJ','ADV'])[(matched.id % 4)::int + 1]
				 ORDER BY t.sentence_ordinal,t.token_ordinal
				 OFFSET ((matched.g - 1) / 60)
				 LIMIT 1
			) t`,
			owner, device.ID, digest, run, unit, int64(lookupsPerBook), corpus)
		require.NoError(t, err)
	}
	var resolved int64
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM lookup_resolutions WHERE analysis_run_id IS NOT NULL AND reason IS NULL AND lookup_id IN (SELECT id FROM lookups WHERE owner_id=$1)`, owner).Scan(&resolved))
	require.Equal(t, int64(5*lookupsPerBook), resolved)
	_, err = store.Pool().Exec(ctx, `ANALYZE corpus_tokens, corpus_sentences, lookups, lookup_resolutions, read_spans, read_span_placements, document_links, devices`)
	require.NoError(t, err)
}

// TestVocabularyStaysInteractiveOnALargeLibrary holds the all-Books Vocabulary
// list and the one-Book Not-yet-introduced summary read to a warm median of at
// most two seconds on the deployed German library.
func TestVocabularyStaysInteractiveOnALargeLibrary(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large library")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "vocabulary-browse-budget")
	require.NoError(t, err)
	books := seedVocabularyBudgetLibrary(t, ctx, store, owner.ID)
	require.Len(t, books, 20)
	seedVocabularyBudgetReadingMarks(t, ctx, store, owner.ID, books)

	query := domain.VocabularyBrowseQuery{Language: "de", Sort: "occurrences", Page: 1}
	warm, err := store.ListVocabularyBrowsePage(ctx, owner.ID, "de", query)
	require.NoError(t, err)
	require.Len(t, warm.Rows, domain.VocabularyBrowsePageSize)
	require.Greater(t, warm.Total, int64(domain.VocabularyBrowsePageSize))
	require.Positive(t, warm.Rows[0].LookedUpCount, "the all-Books list includes the reading's Lookup marks")
	require.Positive(t, warm.Rows[0].EncounterCount, "the all-Books list includes the reading's Encounter marks")

	bookQuery := domain.VocabularyBrowseQuery{
		Language: "de", BookIDs: []string{books[0]},
		StudyState: domain.VocabularyStudyNotIntroduced, Sort: "occurrences", Page: 1,
	}
	bookWarm, err := store.ListVocabularyBrowsePage(ctx, owner.ID, "de", bookQuery)
	require.NoError(t, err)
	require.Len(t, bookWarm.Rows, domain.VocabularyBrowsePageSize)
	require.Greater(t, bookWarm.Total, int64(domain.VocabularyBrowsePageSize))

	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	if os.Getenv(testutil.BudgetRepetitionsEnv) == "" {
		// ADR 0208 §6 asks for a warm median, so the default measures at least
		// three runs after the warm-up calls above.
		repetitions = 3
	}
	measure := func(what string, query domain.VocabularyBrowseQuery, wantTotal int64) time.Duration {
		runs := make([]time.Duration, repetitions)
		for i := range runs {
			started := time.Now()
			page, err := store.ListVocabularyBrowsePage(ctx, owner.ID, "de", query)
			runs[i] = time.Since(started)
			t.Log(testutil.BudgetRunLog(what, i+1, repetitions, runs[i]))
			require.NoError(t, err)
			require.Len(t, page.Rows, domain.VocabularyBrowsePageSize)
			require.Equal(t, wantTotal, page.Total)
		}
		median := testutil.MedianRun(runs)
		t.Log(testutil.BudgetMedianVerdictLog(what, median, repetitions, vocabularyBrowseScaleBudget))
		return median
	}
	allBooksMedian := measure("all-Books vocabulary list", query, warm.Total)
	bookMedian := measure("one-Book not-yet-introduced vocabulary list", bookQuery, bookWarm.Total)
	assert.LessOrEqual(t, allBooksMedian, vocabularyBrowseScaleBudget, "the all-Books Vocabulary list median took %s", allBooksMedian)
	assert.LessOrEqual(t, bookMedian, vocabularyBrowseScaleBudget, "the one-Book Vocabulary summary list median took %s", bookMedian)
}
