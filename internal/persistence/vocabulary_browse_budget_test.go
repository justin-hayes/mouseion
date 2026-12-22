//go:build integration && budget

package persistence

import (
	"context"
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

// TestVocabularyStaysInteractiveOnALargeLibrary holds the all-Books Vocabulary
// list to a warm median of at most two seconds on the deployed German library.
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

	query := domain.VocabularyBrowseQuery{Language: "de", Sort: "occurrences", Page: 1}
	warm, err := store.ListVocabularyBrowsePage(ctx, owner.ID, "de", query)
	require.NoError(t, err)
	require.Len(t, warm.Rows, domain.VocabularyBrowsePageSize)
	require.Greater(t, warm.Total, int64(domain.VocabularyBrowsePageSize))

	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	runs := make([]time.Duration, repetitions)
	for i := range runs {
		started := time.Now()
		page, err := store.ListVocabularyBrowsePage(ctx, owner.ID, "de", query)
		runs[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("all-Books vocabulary list", i+1, repetitions, runs[i]))
		require.NoError(t, err)
		require.Len(t, page.Rows, domain.VocabularyBrowsePageSize)
		require.Equal(t, warm.Total, page.Total)
	}
	median := testutil.MedianRun(runs)
	t.Log(testutil.BudgetMedianVerdictLog("all-Books vocabulary list", median, repetitions, vocabularyBrowseScaleBudget))
	assert.Less(t, median, vocabularyBrowseScaleBudget, "the all-Books Vocabulary list median took %s", median)
}
