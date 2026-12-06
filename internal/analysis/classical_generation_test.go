package analysis

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassicalGenerationFailureCodeIsStable(t *testing.T) {
	t.Parallel()
	assert.Equal(t, domain.BookPreparationCodeClassicalGenerationMismatch, ClassicalGenerationFailureCode(ErrClassicalGenerationTextMismatch))
	assert.Equal(t, domain.BookPreparationCodeDefinitionWithdrawn, ClassicalGenerationFailureCode(ErrWithdrawnClassicalDefinition))
	assert.Equal(t, domain.BookPreparationCodeClassicalGenerationFailed, ClassicalGenerationFailureCode(errors.New("cut failed")))
}

// TestRetryClassicalGenerationRefusesAWithdrawnDefinition proves Retry returns
// the stable definition_withdrawn code before it touches the pool or enqueues
// anything.
func TestRetryClassicalGenerationRefusesAWithdrawnDefinition(t *testing.T) {
	t.Parallel()
	store := &preparationStoreStub{target: domain.ClassicalPreparationTarget{
		OwnerID: "owner-1", BookID: "book-1", Withdrawn: true,
	}}
	service := &Service{pool: &pgxpool.Pool{}, classicalStore: store}

	_, err := service.RetryClassicalGeneration(context.Background(), "owner-1", "book-1")

	require.ErrorIs(t, err, ErrWithdrawnClassicalDefinition)
	assert.Equal(t, domain.BookPreparationCodeDefinitionWithdrawn, ClassicalGenerationFailureCode(err))
	assert.Zero(t, store.putCalls, "a withdrawn retry writes nothing")
}
