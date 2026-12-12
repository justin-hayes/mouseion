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

// screeningConfirmBudget is what confirming one Screening page may cost when
// the learner's candidate list is large. The confirm step rebuilt the whole
// candidate list inside its write and took 1.6-13.5 s locally (#3828); it now
// re-checks only the page's words.
const screeningConfirmBudget = 300 * time.Millisecond

// Screening's scale fixture: one Read Book of screeningScaleSentences
// sentences of ten tokens each. Nine are drawn from screeningScaleVocabulary
// distinct nouns, the tenth from screeningScaleCommon common ones that each
// occur in thousands of sentences, as the words leading a real page do. Every
// word is above the frequency floor, so every word is a candidate.
const (
	screeningScaleSentences  = 20_000
	screeningScaleVocabulary = 20_000
	screeningScaleCommon     = 10
)

// TestStudyScreeningConfirmStaysFastWithALargeCandidateList seeds 200,000
// tokens of Read text meeting 20,010 eligible words and holds that confirming a
// full page of them, its common words included, stays within its budget,
// however many words the learner could still be offered.
func TestStudyScreeningConfirmStaysFastWithALargeCandidateList(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	table := make(domain.StudyFrequencyTable, screeningScaleVocabulary)
	for i := range screeningScaleVocabulary {
		table[fmt.Sprintf("w%d", i)] = 4.0
	}
	for i := range screeningScaleCommon {
		table[fmt.Sprintf("h%d", i)] = 6.0
	}
	store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if language == "de" {
			return table
		}
		return nil
	})
	owner, err := store.CreateUser(ctx, "study-screening-scale")
	require.NoError(t, err)

	// Every sentence takes 60 characters of one unit; the seeded first
	// sentence is replaced by the bulk load's.
	length := uint64(screeningScaleSentences * 60)
	unit := concordanceUnit(0, "chapter", strings.Repeat("x", int(length)), 0, length)
	book := newUpcomingBook(t, ctx, store, owner.ID, "screeningscale", "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, "w0", concordanceToken{Surface: "w0", Lemma: "w0", Upos: "NOUN", Dependency: "root", Start: 0, End: 2}),
	})
	_, err = store.Pool().Exec(ctx, `DELETE FROM corpus_sentences WHERE owner_id=$1 AND analysis_run_id=$2`, owner.ID, book.runID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
		SELECT $1, $2, $3, 'epub-unit-v1:0:chapter', n, 'Satz ' || n, n * 60, n * 60 + 59
		  FROM generate_series(0, $4::bigint - 1) AS n`,
		owner.ID, book.runID, book.corpus, screeningScaleSentences)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,
			surface,raw_lemma,canonical_lemma,upos,dependency,head,start_offset,end_offset)
		SELECT $1, 'de', $2, $3, s, k, word.lemma, word.lemma, word.lemma, 'NOUN', 'root', 0, s * 60 + k * 6, s * 60 + k * 6 + 5
		  FROM generate_series(0, $4::bigint - 1) AS s
		 CROSS JOIN generate_series(0, 9) AS k
		 CROSS JOIN LATERAL (SELECT CASE WHEN k = 9 THEN 'h' || (s % $6::bigint)
		                                 ELSE 'w' || ((s * 9 + k) % $5::bigint) END AS lemma) word`,
		owner.ID, book.runID, book.corpus, screeningScaleSentences, screeningScaleVocabulary, screeningScaleCommon)
	require.NoError(t, err)
	// The learner read the Book in spans of fifty sentences, as reading
	// sessions leave it.
	for start := int64(0); start < int64(length); start += 50 * 60 {
		book.placeReadSpan(t, "epub-unit-v1:0:chapter", start, min(start+50*60, int64(length)), 60, time.Now().UTC().Add(-time.Hour))
	}
	buildScreeningCounts(t, ctx, store, owner.ID, book)
	_, err = store.Pool().Exec(ctx, `ANALYZE`)
	require.NoError(t, err)

	started := time.Now()
	candidates, err := store.ListStudyScreeningCandidates(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, candidates, screeningScaleVocabulary+screeningScaleCommon, "every word is met in Read text")
	t.Logf("reading the whole candidate list took %s", time.Since(started))

	// Every confirmation answers the same page, the common words first; what
	// the previous one wrote is removed outside the timing, so each finds the
	// page still eligible.
	words := make([]domain.StudyItem, 0, domain.ScreeningPageSize)
	for i := range screeningScaleCommon {
		words = append(words, domain.WordItem("de", fmt.Sprintf("h%d", i), "NOUN", ""))
	}
	for i := range domain.ScreeningPageSize - screeningScaleCommon {
		words = append(words, domain.WordItem("de", fmt.Sprintf("w%d", i), "NOUN", ""))
	}
	answeredAt := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	confirm := func() time.Duration {
		for _, table := range []string{"study_already_known_event", "study_progress", "study_material", "study_discard", "study_screening_not_yet"} {
			_, err := store.Pool().Exec(ctx, `DELETE FROM `+table+` WHERE owner_id=$1`, owner.ID)
			require.NoError(t, err)
		}
		started := time.Now()
		skipped, err := store.RecordStudyScreeningPage(ctx, owner.ID, "de", domain.StudyScreeningAnswer{
			Words: words, NotYet: words[screeningScaleCommon : screeningScaleCommon+2],
			Discarded: words[screeningScaleCommon+2 : screeningScaleCommon+4], AnsweredAt: answeredAt,
		})
		elapsed := time.Since(started)
		require.NoError(t, err)
		require.Empty(t, skipped, "every word of the page is still eligible")
		return elapsed
	}
	confirm() // warm the connection and the statement cache

	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	runs := make([]time.Duration, repetitions)
	for i := range runs {
		runs[i] = confirm()
		t.Log(testutil.BudgetRunLog("a Screening page confirmation", i+1, repetitions, runs[i]))
	}
	fastest := testutil.FastestRun(runs)
	t.Log(testutil.BudgetVerdictLog("a Screening page confirmation", fastest, repetitions, screeningConfirmBudget))
	assert.Less(t, fastest, screeningConfirmBudget, "confirming a page of %d words took %s", domain.ScreeningPageSize, fastest)
}
