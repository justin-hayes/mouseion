package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatchedConventionParams(t *testing.T) {
	t.Run("empty identity is the base convention and stores nulls", func(t *testing.T) {
		identity, version, err := matchedConventionParams(domain.SnapshotStructure{})
		require.NoError(t, err)
		assert.False(t, identity.Valid)
		assert.False(t, version.Valid)
	})

	t.Run("non-blank identity stores its version", func(t *testing.T) {
		identity, version, err := matchedConventionParams(domain.SnapshotStructure{
			MatchedConvention: domain.MatchedConvention{Identity: "test-convention", Version: 3},
		})
		require.NoError(t, err)
		assert.True(t, identity.Valid)
		assert.Equal(t, "test-convention", identity.String)
		assert.True(t, version.Valid)
		assert.Equal(t, int32(3), version.Int32)
	})

	t.Run("a version outside the column range is rejected", func(t *testing.T) {
		_, _, err := matchedConventionParams(domain.SnapshotStructure{
			MatchedConvention: domain.MatchedConvention{Identity: "test-convention", Version: int(uint32(1 << 31))},
		})
		require.ErrorContains(t, err, "matched convention version")
	})
}
