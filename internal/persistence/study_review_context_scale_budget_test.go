//go:build integration && budget

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reviewContextCheckBudget is what the language-wide Review-context check may
// cost. Every Today render, Keep going and Keep going grade runs it; it
// measured about 1.4 s for 512 German contexts when it read each context's
// whole unit of sentences (#3606).
const reviewContextCheckBudget = 100 * time.Millisecond

// TestReviewContextCheckStaysFastWithManyContextsInLongUnits seeds Books of
// 20 units of 230 sentences with 512 Review contexts between them, and holds
// the language-wide read of each context's current sentence to its budget.
func TestReviewContextCheckStaysFastWithManyContextsInLongUnits(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "review-context-scale")
	require.NoError(t, err)
	library := scaleLibrary{books: 4, units: 20, sentencesPerUnit: 230}
	books := seedScaleLibrary(t, ctx, store, owner.ID, library)
	const perBook = 128
	for index, book := range books {
		seedScaleReviewContexts(t, ctx, store, owner.ID, book, perBook, index, library)
	}
	_, err = store.Pool().Exec(ctx, `ANALYZE`)
	require.NoError(t, err)

	read := func() time.Duration {
		started := time.Now()
		found, err := store.studyReviewContextSentences(ctx, owner.ID, "de", "")
		elapsed := time.Since(started)
		require.NoError(t, err)
		require.Len(t, found, perBook*len(books))
		return elapsed
	}
	read() // warm the connection and the statement cache

	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	runs := make([]time.Duration, repetitions)
	for i := range runs {
		runs[i] = read()
		t.Log(testutil.BudgetRunLog("the language-wide Review-context check", i+1, repetitions, runs[i]))
	}
	fastest := testutil.FastestRun(runs)
	t.Log(testutil.BudgetVerdictLog("the language-wide Review-context check", fastest, repetitions, reviewContextCheckBudget))
	assert.Less(t, fastest, reviewContextCheckBudget, "the check of %d contexts took %s", perBook*len(books), fastest)
}
