package fixtures

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapshotSelectedUnitTextsReportsNoFixtureSnapshotTexts(t *testing.T) {
	texts, err := NewStore().SnapshotSelectedUnitTexts(t.Context(), OwnerID, SourceID, "snapshot")
	require.NoError(t, err)
	assert.Empty(t, texts)
}
