//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestConcordanceLookupWorkOnALargeLibrary is the database-work counterpart of
// TestConcordanceLookupStaysInteractiveOnALargeLibrary. It seeds the same
// twelve-Book, 552,000-token library, makes the same seven lookups, asserts the
// same results, and holds each lookup's shared and temporary block work to a
// budget. It runs in the ordinary parallel integration suite.
//
// Each budget is about three times the value measured when the case was
// written; the measured value is recorded beside it. A case's work tracks how
// many occurrences of the term the lookup must read, so the budgets differ by
// an order of magnitude. A regression that reads the whole corpus instead of
// using a lookup index touches an order of magnitude more blocks in the
// selective cases, which is what fails here.
//
// Unlike the wall-clock twin, this counterpart collects statistics after
// seeding. Plans then don't depend on whether autovacuum happened to analyze a
// table midway through the subtest loop, and dropping a lookup index raises the
// measured work instead of lowering it. The twin keeps the no-statistics claim
// for elapsed time.
func TestConcordanceLookupWorkOnALargeLibrary(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "concordance-work", false)
	require.NoError(t, err)
	books := seedScaleLibrary(t, ctx, store, owner.ID, documentationScaleLibrary)
	priority := books[len(books)/2]
	var tokens int64
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM corpus_tokens WHERE owner_id=$1`, owner.ID).Scan(&tokens))
	require.Equal(t, int64(documentationScaleLibrary.books*documentationScaleLibrary.units*documentationScaleLibrary.sentencesPerUnit*10), tokens)
	// Vacuum and collect statistics once, after seeding, so every run measures
	// the same plan. Otherwise autovacuum may analyze some tables midway through
	// the subtest loop, and an insert-triggered vacuum can change the heap
	// fetches of an index-only scan while the loop runs.
	_, err = store.Pool().Exec(ctx, `VACUUM (ANALYZE)`)
	require.NoError(t, err)

	lookups := []struct {
		name      string
		lookup    domain.ConcordanceLookup
		match     string
		wantEmpty bool
		budget    int64
	}{
		// measured 6,141 blocks
		{"recognized lemma", domain.ConcordanceLookup{Term: "aufstehen", Page: 1}, domain.ConcordanceMatchLemma, false, 18_500},
		// measured 9,414 blocks
		{"lemma with part of speech", domain.ConcordanceLookup{Term: "aufstehen", Match: domain.ConcordanceMatchLemma, UPOS: "VERB", Page: 1}, domain.ConcordanceMatchLemma, false, 28_500},
		// measured 6,147 blocks
		{"lemma later page with priority", domain.ConcordanceLookup{Term: "aufstehen", Priority: priority, Page: 3}, domain.ConcordanceMatchLemma, false, 18_500},
		// measured 185,633 blocks
		{"frequent lemma", domain.ConcordanceLookup{Term: "der", Page: 2}, domain.ConcordanceMatchLemma, false, 560_000},
		// measured 17,270 blocks
		{"recognized form", domain.ConcordanceLookup{Term: "Stand", Page: 1}, domain.ConcordanceMatchForm, false, 52_000},
		// measured 17,236 blocks
		{"explicit form with priority", domain.ConcordanceLookup{Term: "stand", Match: domain.ConcordanceMatchForm, Priority: priority, Page: 2}, domain.ConcordanceMatchForm, false, 52_000},
		// measured 12,327 blocks
		{"no match", domain.ConcordanceLookup{Term: "nirgendwo", Page: 1}, domain.ConcordanceMatchForm, true, 37_000},
	}
	for _, tc := range lookups {
		t.Run(tc.name, func(t *testing.T) {
			var result domain.ConcordanceResult
			var lookupErr error
			work := testutil.MeasureDatabaseWork(t, ctx, store.Pool(), func() {
				result, lookupErr = store.ListVocabularyConcordance(ctx, owner.ID, "de", tc.lookup)
			})
			require.NoError(t, lookupErr)
			t.Run("matches the expected form", func(t *testing.T) {
				require.Equal(t, tc.match, result.Match)
			})
			t.Run("returns the expected occurrences", func(t *testing.T) {
				if tc.wantEmpty {
					require.Empty(t, result.Occurrences)
					return
				}
				require.Len(t, result.Occurrences, 25)
				require.True(t, result.HasNext)
			})
			if tc.lookup.Priority != "" {
				t.Run("names the priority state", func(t *testing.T) {
					require.Equal(t, domain.ConcordancePriorityMatches, result.PriorityState)
				})
			}
			t.Run("stays within the work budget", func(t *testing.T) {
				work.RequireWithin(t, "ListVocabularyConcordance "+tc.name, tc.budget)
			})
		})
	}
}
