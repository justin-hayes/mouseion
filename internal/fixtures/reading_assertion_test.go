package fixtures

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestMarkClassicalReadingUnitPreviouslyReadRefusesIncompleteIdentityAndUnknownUnits(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	_, err := store.MarkClassicalReadingUnitPreviouslyRead(ctx, "", "")
	require.ErrorContains(t, err, "identity is incomplete")
	_, err = store.MarkClassicalReadingUnitPreviouslyRead(ctx, OwnerID, "no-such-unit")
	require.ErrorContains(t, err, "not current")
}

func TestMarkClassicalReadingUnitPreviouslyReadRefusesTheCurrentReading(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	report, err := store.AddClassicalReadingUnits(ctx, OwnerID, []string{"fixture-iliad"})
	require.NoError(t, err)
	bookID := report.Books[0].BookID
	store.currentReadings[fixtureGoalKey(OwnerID, "de")] = domain.CurrentReading{OwnerID: OwnerID, Language: "de", BookID: bookID}

	_, err = store.MarkClassicalReadingUnitPreviouslyRead(ctx, OwnerID, "fixture-iliad")
	require.ErrorIs(t, err, domain.ErrBookIsCurrentReading)
}

func TestMarkBookPreviouslyReadRefusesIneligibleBooks(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	require.ErrorIs(t, store.MarkBookPreviouslyRead(ctx, OwnerID, routeDiffersBookID), domain.ErrPreviouslyReadIneligible, "an On hold Book is not To Read")

	require.NoError(t, store.MarkBookPreviouslyRead(ctx, OwnerID, routeTieABookID))
	require.ErrorIs(t, store.MarkBookPreviouslyRead(ctx, OwnerID, routeTieABookID), domain.ErrPreviouslyReadIneligible, "a Read Book is not To Read")
}
