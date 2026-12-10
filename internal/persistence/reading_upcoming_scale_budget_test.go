//go:build integration && budget

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// studyReadingSignalsBudget is how long the language-wide reading signals may
// take on a library of five novel-length Started Books with their Reading
// positions partway through. The read is the input of every batch offer and
// every planning run, and of the New-word reason per card shown; it must stay
// interactive (spec #3261, Further Notes, and #3677). Before the horizon bound
// it measured about 3.1 s for four 100,000-token Books on a 16-core machine,
// nearly all of it reading the rest of each Book once. Reading only to the
// horizon in keyset pages brought it to about 0.19 s for those four Books; on
// this five-Book library, one at a time, in full 20,000-token pages, it took
// about 0.4 s, and reading the Books at once in pages sized to the horizon still
// open takes about 0.25 s. The budget sits between the two, so a return to
// reading the Books one after another or in fixed pages fails it.
const studyReadingSignalsBudget = 320 * time.Millisecond

// TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks seeds five Started
// Books of about 120,000 tokens each, the shape of a learner's open novels, and
// holds that the language-wide read, the Read text read, the tier Book read and
// the stream ordering stay interactive. Before the batched read, the store ran one query per Started
// Book and recomputed each placement per comparison.
func TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "reading-signals-scale")
	require.NoError(t, err)
	books := seedReadingSignalsScale(t, ctx, store, owner.ID)
	t.Logf("the scale library holds %d Books (%d tokens)",
		len(books), len(books)*readingSignalsScaleLibrary.units*readingSignalsScaleLibrary.sentencesPerUnit*10)

	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)

	signalsRuns := make([]time.Duration, repetitions)
	var signals domain.StudyReadingSignals
	for i := range signalsRuns {
		started := time.Now()
		signals, err = store.StudyReadingSignals(ctx, owner.ID, "de")
		signalsRuns[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("StudyReadingSignals", i+1, repetitions, signalsRuns[i]))
		require.NoError(t, err)
	}
	signalsElapsed := testutil.FastestRun(signalsRuns)
	t.Log(testutil.BudgetVerdictLog("StudyReadingSignals", signalsElapsed, repetitions, studyReadingSignalsBudget))
	t.Run("every other Started Book contributes upcoming words", func(t *testing.T) {
		require.Len(t, signals.UpcomingOther, len(books)-1)
	})
	t.Run("the Current reading contributes upcoming words", func(t *testing.T) {
		require.NotEmpty(t, signals.UpcomingCurrent)
	})
	t.Run("StudyReadingSignals stays within the deadline", func(t *testing.T) {
		require.Less(t, signalsElapsed, studyReadingSignalsBudget)
	})

	readTextRuns := make([]time.Duration, repetitions)
	var readText []domain.StudyBookReadText
	for i := range readTextRuns {
		started := time.Now()
		readText, err = store.StudyReadText(ctx, owner.ID, "de")
		readTextRuns[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("StudyReadText", i+1, repetitions, readTextRuns[i]))
		require.NoError(t, err)
	}
	readTextElapsed := testutil.FastestRun(readTextRuns)
	t.Log(testutil.BudgetVerdictLog("StudyReadText", readTextElapsed, repetitions, studyReadingSignalsBudget))
	t.Run("every analysed Book has a Read text entry", func(t *testing.T) {
		require.Len(t, readText, len(books))
	})
	t.Run("StudyReadText stays within the deadline", func(t *testing.T) {
		require.Less(t, readTextElapsed, studyReadingSignalsBudget)
	})

	var item domain.StudyItem
	for identity, count := range signals.UpcomingCurrent {
		if count >= domain.UpcomingMinCount {
			item = identity
			break
		}
	}
	require.NotEmpty(t, item)
	tierRuns := make([]time.Duration, repetitions)
	var tierBook string
	for i := range tierRuns {
		started := time.Now()
		tierBook, err = store.StudyTierBook(ctx, owner.ID, item)
		tierRuns[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("StudyTierBook", i+1, repetitions, tierRuns[i]))
		require.NoError(t, err)
	}
	tierElapsed := testutil.FastestRun(tierRuns)
	t.Log(testutil.BudgetVerdictLog("StudyTierBook", tierElapsed, repetitions, studyReadingSignalsBudget))
	t.Run("StudyTierBook names the Current reading", func(t *testing.T) {
		require.Equal(t, books[0], tierBook, "a tier-2 word names the Current reading")
	})
	t.Run("StudyTierBook stays within the deadline", func(t *testing.T) {
		require.Less(t, tierElapsed, studyReadingSignalsBudget)
	})

	placementRuns := make([]time.Duration, repetitions)
	var placement domain.StudyPlacement
	for i := range placementRuns {
		started := time.Now()
		placement, err = store.StudyPlacement(ctx, owner.ID, item)
		placementRuns[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("StudyPlacement", i+1, repetitions, placementRuns[i]))
		require.NoError(t, err)
	}
	placementElapsed := testutil.FastestRun(placementRuns)
	t.Log(testutil.BudgetVerdictLog("StudyPlacement", placementElapsed, repetitions, studyReadingSignalsBudget))
	t.Run("StudyPlacement places the word as the signals do", func(t *testing.T) {
		require.Equal(t, domain.StudyPlacementOf(item, signals), placement)
	})
	t.Run("StudyPlacement stays within the deadline", func(t *testing.T) {
		require.Less(t, placementElapsed, studyReadingSignalsBudget)
	})

	candidates, err := store.ListStudyCandidates(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, candidates)
	t.Logf("%d candidates to order", len(candidates))
	orderRuns := make([]time.Duration, repetitions)
	var order domain.StudyOrder
	for i := range orderRuns {
		started := time.Now()
		order = domain.OrderStudyStream(candidates, signals)
		orderRuns[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("OrderStudyStream", i+1, repetitions, orderRuns[i]))
	}
	orderElapsed := testutil.FastestRun(orderRuns)
	t.Log(testutil.BudgetVerdictLog("OrderStudyStream", orderElapsed, repetitions, studyReadingSignalsBudget))
	t.Run("OrderStudyStream orders every candidate", func(t *testing.T) {
		require.Len(t, order.Candidates, len(candidates))
	})
	t.Run("OrderStudyStream stays within the deadline", func(t *testing.T) {
		require.Less(t, orderElapsed, studyReadingSignalsBudget)
	})
}
