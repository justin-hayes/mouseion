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

// concordanceScaleBudget is well under the 8 s interactive read limit, so a
// regression to a plan that reads the whole corpus fails here rather than in
// the UI. Lookups measured about 0.4 s at most when this was written, nearly
// all of it in PostgreSQL; the old plans took 4 to 60 s.
const concordanceScaleBudget = 2 * time.Second

// TestConcordanceLookupStaysInteractiveOnALargeLibrary seeds about 550,000
// token occurrences across a dozen Books, the documentation-screenshot library
// in #2595, and holds that lemma and form lookups answer well within the
// interactive read limit. Nothing collects statistics, as on a freshly loaded
// database: the planner must not need them. A plan that joins and sorts the
// whole corpus before applying the lemma or form filter, or that rescans the
// candidates once per small-table row, takes many seconds here.
func TestConcordanceLookupStaysInteractiveOnALargeLibrary(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "concordance-scale", false)
	require.NoError(t, err)
	library := scaleLibrary{books: 12, units: 20, sentencesPerUnit: 230}
	books := seedScaleLibrary(t, ctx, store, owner.ID, library)
	priority := books[len(books)/2]
	var tokens int64
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM corpus_tokens WHERE owner_id=$1`, owner.ID).Scan(&tokens))
	require.Equal(t, int64(library.books*library.units*library.sentencesPerUnit*10), tokens)

	lookups := []struct {
		name      string
		lookup    domain.ConcordanceLookup
		match     string
		wantEmpty bool
	}{
		{"recognized lemma", domain.ConcordanceLookup{Term: "aufstehen", Page: 1}, domain.ConcordanceMatchLemma, false},
		{"lemma with part of speech", domain.ConcordanceLookup{Term: "aufstehen", Match: domain.ConcordanceMatchLemma, UPOS: "VERB", Page: 1}, domain.ConcordanceMatchLemma, false},
		{"lemma later page with priority", domain.ConcordanceLookup{Term: "aufstehen", Priority: priority, Page: 3}, domain.ConcordanceMatchLemma, false},
		{"frequent lemma", domain.ConcordanceLookup{Term: "der", Page: 2}, domain.ConcordanceMatchLemma, false},
		{"recognized form", domain.ConcordanceLookup{Term: "Stand", Page: 1}, domain.ConcordanceMatchForm, false},
		{"explicit form with priority", domain.ConcordanceLookup{Term: "stand", Match: domain.ConcordanceMatchForm, Priority: priority, Page: 2}, domain.ConcordanceMatchForm, false},
		{"no match", domain.ConcordanceLookup{Term: "nirgendwo", Page: 1}, domain.ConcordanceMatchForm, true},
	}
	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	for _, tc := range lookups {
		t.Run(tc.name, func(t *testing.T) {
			runs := make([]time.Duration, repetitions)
			for i := range runs {
				started := time.Now()
				result, err := store.ListVocabularyConcordance(ctx, owner.ID, "de", tc.lookup)
				runs[i] = time.Since(started)
				t.Log(testutil.BudgetRunLog(tc.name, i+1, repetitions, runs[i]))
				require.NoError(t, err)
				assert.Equal(t, tc.match, result.Match)
				if tc.wantEmpty {
					assert.Empty(t, result.Occurrences)
				} else {
					assert.Len(t, result.Occurrences, 25)
					assert.True(t, result.HasNext)
				}
				if tc.lookup.Priority != "" {
					assert.Equal(t, domain.ConcordancePriorityMatches, result.PriorityState)
				}
			}
			fastest := testutil.FastestRun(runs)
			t.Log(testutil.BudgetVerdictLog(tc.name, fastest, repetitions, concordanceScaleBudget))
			assert.Less(t, fastest, concordanceScaleBudget, "lookup took %s", fastest)
		})
	}
}
