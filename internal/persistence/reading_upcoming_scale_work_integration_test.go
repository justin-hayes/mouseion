//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// studyReadingSignalsWorkBudget is how many database blocks the language-wide
// reading signals may touch on five novel-length Started Books. It is about
// three times the measured value, recorded beside it.
//
// The read must count every Started Book's upcoming words by reading only to
// the horizon in keyset pages, joining only the page's sentences and person
// entities and skipping non-vocabulary tokens, on both custom and generic plans
// (#3677). The pre-#3677 query measured 492,151 blocks on this fixture and over
// a million once pgx switched to a generic plan, so it fails this budget.
//
// measured 19,354 blocks (11,077 blocks on a warmed generic plan).
const studyReadingSignalsWorkBudget int64 = 60_000

// studyTierBookWorkBudget is how many database blocks the tier Book read may
// touch. It delegates to StudyPlacement, so it reads the same pages.
//
// measured 19,328 blocks.
const studyTierBookWorkBudget int64 = 60_000

// studyPlacementWorkBudget is how many database blocks placing one word may
// touch on the same library. It counts only that word and stops at the page that
// reaches the horizon, so it reads the same pages as the language-wide read; it is about three
// times the measured value, recorded beside it.
//
// measured 19,292 blocks.
const studyPlacementWorkBudget int64 = 60_000

// TestStudyReadingSignalsWorkOnNovelLengthBooks is the database-work
// counterpart of TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks. It
// seeds the same five-Book, 600,000-token library, asserts the same signals,
// and holds the language-wide read and the tier Book read to a block budget.
// It runs in the ordinary parallel integration suite, so PR CI blocks a
// regression that the advisory wall-clock twin would only warn about.
//
// The in-memory stream ordering stays only in the wall-clock twin: it does no
// database work, so the work helper cannot measure it.
func TestStudyReadingSignalsWorkOnNovelLengthBooks(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "reading-signals-work")
	require.NoError(t, err)
	books := seedReadingSignalsScale(t, ctx, store, owner.ID)

	var signals domain.StudyReadingSignals
	work := testutil.MeasureDatabaseWorkWithin(t, ctx, store.Pool(), studyReadingSignalsWorkBudget, nil, func() {
		signals, err = store.StudyReadingSignals(ctx, owner.ID, "de")
	})
	require.NoError(t, err)
	t.Run("every other Started Book contributes upcoming words", func(t *testing.T) {
		require.Len(t, signals.UpcomingOther, len(books)-1)
	})
	t.Run("the Current reading contributes upcoming words", func(t *testing.T) {
		require.NotEmpty(t, signals.UpcomingCurrent)
	})
	t.Run("the language-wide read stays within its work budget", func(t *testing.T) {
		work.RequireWithin(t, "StudyReadingSignals", studyReadingSignalsWorkBudget)
	})

	// The library has no Read spans, so its Read text read is too small to
	// hold to a block budget; it is read here only to show every analysed Book
	// still has an entry now that the signals leave it out (#3452).
	readText, err := store.StudyReadText(ctx, owner.ID, "de")
	require.NoError(t, err)
	t.Run("every analysed Book has a Read text entry", func(t *testing.T) {
		require.Len(t, readText, len(books))
	})

	var item domain.StudyItem
	for identity, count := range signals.UpcomingCurrent {
		if count >= domain.UpcomingMinCount {
			item = identity
			break
		}
	}
	require.NotEmpty(t, item)
	var tierBook string
	work = testutil.MeasureDatabaseWorkWithin(t, ctx, store.Pool(), studyTierBookWorkBudget, nil, func() {
		tierBook, err = store.StudyTierBook(ctx, owner.ID, item)
	})
	require.NoError(t, err)
	t.Run("a tier-2 word names the Current reading", func(t *testing.T) {
		require.Equal(t, books[0], tierBook)
	})
	t.Run("the tier Book read stays within its work budget", func(t *testing.T) {
		work.RequireWithin(t, "StudyTierBook", studyTierBookWorkBudget)
	})

	var placement domain.StudyPlacement
	work = testutil.MeasureDatabaseWorkWithin(t, ctx, store.Pool(), studyPlacementWorkBudget, nil, func() {
		placement, err = store.StudyPlacement(ctx, owner.ID, item)
	})
	require.NoError(t, err)
	t.Run("a word's placement is the one the language-wide signals give", func(t *testing.T) {
		require.Equal(t, domain.StudyPlacementOf(item, signals), placement)
	})
	t.Run("placing one word stays within its work budget", func(t *testing.T) {
		work.RequireWithin(t, "StudyPlacement", studyPlacementWorkBudget)
	})

	// PostgreSQL switches a prepared statement to a generic plan after five
	// executions on a connection. Run enough reads across the pool to cross
	// that threshold on every connection, then measure again so a generic-plan
	// blowup fails CI (#3677).
	for range 6 {
		_, err = store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
	}
	work = testutil.MeasureDatabaseWorkWithin(t, ctx, store.Pool(), studyReadingSignalsWorkBudget, nil, func() {
		signals, err = store.StudyReadingSignals(ctx, owner.ID, "de")
	})
	require.NoError(t, err)
	t.Run("the language-wide read stays within its work budget on a warmed generic plan", func(t *testing.T) {
		work.RequireWithin(t, "StudyReadingSignals (generic plan)", studyReadingSignalsWorkBudget)
	})
}
