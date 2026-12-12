package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestMarkClassicalReadingUnitPreviouslyReadRefusesIncompleteIdentityAndUnknownUnits(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	_, err := store.MarkClassicalReadingUnitPreviouslyRead(ctx, "", "", time.Now())
	require.ErrorContains(t, err, "identity is incomplete")
	_, err = store.MarkClassicalReadingUnitPreviouslyRead(ctx, OwnerID, "no-such-unit", time.Now())
	require.ErrorContains(t, err, "not current")
}

func TestMarkBookPreviouslyReadRefusesIneligibleBooks(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	require.ErrorIs(t, store.MarkBookPreviouslyRead(ctx, OwnerID, routeDiffersBookID, time.Now()), domain.ErrPreviouslyReadIneligible, "an On hold Book is not To Read")

	require.NoError(t, store.MarkBookPreviouslyRead(ctx, OwnerID, routeTieABookID, time.Now()))
	require.ErrorIs(t, store.MarkBookPreviouslyRead(ctx, OwnerID, routeTieABookID, time.Now()), domain.ErrPreviouslyReadIneligible, "a Read Book is not To Read")
}
