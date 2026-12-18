package fixtures

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestCurrentSnapshotConventionReportsNoFixtureSnapshot(t *testing.T) {
	_, err := NewStore().CurrentSnapshotConvention(t.Context(), OwnerID, SourceID)
	require.ErrorIs(t, err, domain.ErrExtractedUnitsUnavailable)
}
