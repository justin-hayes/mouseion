package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseStudyStatusReadsOnlyTheThreeStatuses(t *testing.T) {
	for _, status := range StudyStatuses() {
		t.Run("reads "+string(status), func(t *testing.T) {
			parsed, ok := ParseStudyStatus(string(status))
			require.True(t, ok)
			assert.Equal(t, status, parsed)
		})
	}
	for _, bad := range []string{"", "Paused", "done", "acquiring "} {
		t.Run("refuses "+bad, func(t *testing.T) {
			_, ok := ParseStudyStatus(bad)
			require.False(t, ok)
		})
	}
}

func TestStudyStatusOfDefaultsToAcquiring(t *testing.T) {
	statuses := map[string]StudyStatus{"it": StudyStatusPaused}
	assert.Equal(t, StudyStatusPaused, StudyStatusOf(statuses, "it"))
	assert.Equal(t, StudyStatusAcquiring, StudyStatusOf(statuses, "de"))
	assert.Equal(t, StudyStatusAcquiring, StudyStatusOf(nil, "de"))
}

func TestStudyStatusLabels(t *testing.T) {
	assert.Equal(t, "Acquiring", StudyStatusAcquiring.Label())
	assert.Equal(t, "Maintaining", StudyStatusMaintaining.Label())
	assert.Equal(t, "Paused", StudyStatusPaused.Label())
}
