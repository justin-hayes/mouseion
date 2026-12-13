//go:build integration && budget

package persistence

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyFrequencyFormsBudget is what the Study frequency floor's forms read may
// cost for a batch of words over a production-sized library. The Study
// overview and Today wait on it twice per request (#3678): it took about
// 173 ms for this test's read before the index and the skip scan, and a median
// of 682 ms over two calls in production when each word's probe of a Book
// fetched every occurrence of its lemma across the whole library.
const studyFrequencyFormsBudget = 75 * time.Millisecond

// TestStudyFrequencyFormsStayFastAcrossManyWordsAndBooks seeds the 552,000
// token library of the concordance scale test, where "der" occurs 55,200 times
// over twelve Books, and holds the read of the forms of 200 words, the common
// "der" among them, to its budget.
func TestStudyFrequencyFormsStayFastAcrossManyWordsAndBooks(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-frequency-scale")
	require.NoError(t, err)
	books := seedScaleLibrary(t, ctx, store, owner.ID, documentationScaleLibrary)
	for _, book := range books {
		corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, book)
		_, err = store.Pool().Exec(ctx, `INSERT INTO vocabulary_browse_count_readiness(owner_id,book_id,language,analysis_run_id,corpus_id,builder_version)
			VALUES($1,$2,'de',$3,$4,$5)`, owner.ID, book, run, corpus, VocabularyBrowseCountBuilderVersion)
		require.NoError(t, err)
	}
	_, err = store.Pool().Exec(ctx, `ANALYZE`)
	require.NoError(t, err)

	identities := []domain.StudyItem{
		{Language: "de", CanonicalLemma: "der", UPOS: "DET"},
		{Language: "de", CanonicalLemma: "aufstehen", UPOS: "VERB"},
	}
	for i := range 198 {
		identities = append(identities, domain.StudyItem{Language: "de", CanonicalLemma: fmt.Sprintf("w%d", i), UPOS: "NOUN"})
	}

	read := func() time.Duration {
		started := time.Now()
		forms, err := store.ListStudyFrequencyForms(ctx, owner.ID, "de", identities)
		elapsed := time.Since(started)
		require.NoError(t, err)
		require.Empty(t, forms[identities[0]], "a function word is not vocabulary evidence")
		require.Equal(t, []string{"stand"}, forms[identities[1]])
		require.Equal(t, []string{"w0"}, forms[identities[2]])
		return elapsed
	}
	read() // warm the connection and the statement cache

	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	runs := make([]time.Duration, repetitions)
	for i := range runs {
		runs[i] = read()
		t.Log(testutil.BudgetRunLog("the Study frequency forms read", i+1, repetitions, runs[i]))
	}
	fastest := testutil.FastestRun(runs)
	t.Log(testutil.BudgetVerdictLog("the Study frequency forms read", fastest, repetitions, studyFrequencyFormsBudget))
	assert.Less(t, fastest, studyFrequencyFormsBudget, "the read of %d words took %s", len(identities), fastest)
}
