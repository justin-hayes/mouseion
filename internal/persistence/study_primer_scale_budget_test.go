//go:build integration && budget

package persistence

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// primerSpanBudget is what counting the long Primer span may cost on a large
// Book. The read stops at the span, so this is the most expensive Primer signal
// read a session can ask for (ADR 0190 §2).
const primerSpanBudget = 300 * time.Millisecond

// The long-span fixture: one Read Book of primerScaleSentences sentences of ten
// distinct tokens each. Every counted token is a distinct word, so the read's
// result proves how far it reached.
const primerScaleSentences = 5_000

// TestStudyPrimerSignalsCountsTheLongSpanWithinBudget seeds a Book many times
// longer than the long span and holds that counting that span stays within its
// budget while it reaches every token of it.
func TestStudyPrimerSignalsCountsTheLongSpanWithinBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-primer-scale")
	require.NoError(t, err)

	// Every sentence takes 60 characters of one unit; the seeded first
	// sentence is replaced by the bulk load's.
	const unit = "epub-unit-v1:0:chapter"
	length := uint64(primerScaleSentences * 60)
	book := newUpcomingBook(t, ctx, store, owner.ID, "primerscale", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", strings.Repeat("x", int(length)), 0, length)},
		[]concordanceSentence{upcomingSentence(unit, 0, 0, "w0", noun("w0", 0, 2))})
	_, err = store.Pool().Exec(ctx, `DELETE FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, owner.ID, book.runID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
		SELECT $1, $2, $3, 'epub-unit-v1:0:chapter', n, 'Satz ' || n, n * 60, n * 60 + 59
		  FROM generate_series(0, $4::bigint - 1) AS n`,
		owner.ID, book.runID, book.corpus, primerScaleSentences)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,
			surface,raw_lemma,canonical_lemma,upos,dependency,head,start_offset,end_offset)
		SELECT $1, 'de', $2, $3, s, k, word.lemma, word.lemma, word.lemma, 'NOUN', 'root', 0, s * 60 + k * 6, s * 60 + k * 6 + 5
		  FROM generate_series(0, $4::bigint - 1) AS s
		 CROSS JOIN generate_series(0, 9) AS k
		 CROSS JOIN LATERAL (SELECT 'w' || (s * 10 + k) AS lemma) word`,
		owner.ID, book.runID, book.corpus, primerScaleSentences)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `ANALYZE corpus_tokens`)
	require.NoError(t, err)

	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	runs := make([]time.Duration, repetitions)
	var signals domain.StudyPrimerSignals
	for i := range runs {
		started := time.Now()
		signals, err = store.StudyPrimerSignals(ctx, owner.ID, "de", domain.PrimerSpanLong)
		runs[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("StudyPrimerSignals over the long span", i+1, repetitions, runs[i]))
		require.NoError(t, err)
	}
	fastest := testutil.FastestRun(runs)
	t.Log(testutil.BudgetVerdictLog("StudyPrimerSignals over the long span", fastest, repetitions, primerSpanBudget))

	require.Equal(t, book.book.ID, signals.Source.BookID)
	counted := 0
	for _, signal := range signals.Words {
		counted += signal.Count
	}
	assert.Len(t, signals.Words, domain.PrimerSpanLong, "every long-span token is a distinct word")
	assert.Equal(t, domain.PrimerSpanLong, counted, "the read counted the whole long span")
	last := domain.WordItem("de", fmt.Sprintf("w%d", domain.PrimerSpanLong-1), "NOUN", "")
	assert.Equal(t, domain.PrimerSpanLong-1, signals.Words[last].First, "the span's last position is counted")
	assert.Less(t, fastest, primerSpanBudget, "counting the %d-token span took %s", domain.PrimerSpanLong, fastest)
}
