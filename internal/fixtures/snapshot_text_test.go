package fixtures

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCurrentSnapshotSelectedUnitTextsReportsNoFixtureSnapshotTexts(t *testing.T) {
	texts, err := NewStore().CurrentSnapshotSelectedUnitTexts(t.Context(), OwnerID, SourceID)
	require.NoError(t, err)
	assert.Empty(t, texts)
}
