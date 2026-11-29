package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseStudyStatusReadsOnlyTheThreeStatuses(t *testing.T) {
	for _, status := range StudyStatuses() {
		parsed, ok := ParseStudyStatus(string(status))
		assert.True(t, ok)
		assert.Equal(t, status, parsed)
	}
	for _, bad := range []string{"", "Paused", "done", "acquiring "} {
		_, ok := ParseStudyStatus(bad)
		assert.False(t, ok, "%q", bad)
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
