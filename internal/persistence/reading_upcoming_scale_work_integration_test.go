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
// reading signals may touch on four novel-length Started Books. It is about
// three times the measured value, recorded beside it.
//
// The read must count every Started Book's upcoming words by reading only to
// the horizon in keyset pages. Reading each Book in full touches several times
// more blocks.
//
// measured 280,189 blocks.
const studyReadingSignalsWorkBudget int64 = 840_000

// studyTierBookWorkBudget is how many database blocks the tier Book read may
// touch. It repeats the language-wide read for one item, so it sits near the
// same value.
//
// measured 280,186 blocks.
const studyTierBookWorkBudget int64 = 840_000

// studyPlacementWorkBudget is how many database blocks placing one word may
// touch on the same library. It counts only that word, reads no token that
// cannot count and stops one page past the horizon, so it sits below the
// language-wide read, which reads whole 20,000-token pages. This library holds
// only nouns, so the part-of-speech filter saves nothing here; it is about three
// times the measured value, recorded beside it.
//
// measured 210,782 blocks.
const studyPlacementWorkBudget int64 = 630_000

// TestStudyReadingSignalsWorkOnNovelLengthBooks is the database-work
// counterpart of TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks. It
// seeds the same four-Book, 400,000-token library, asserts the same signals,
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
}
