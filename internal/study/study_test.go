package study

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// A migrated word's first material waits until it is about to come due, so a
// migration of thousands of words queues no thousands of provider jobs at once.
func TestReintroductionDueWaitsForAMigratedWordsFirstMaterial(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 5, 4, 0, 0, 0, time.UTC)
	word := domain.StudyProgress{
		StudyItem: domain.WordItem("de", "haus", "NOUN", ""), AwaitingFirstMaterial: true,
		Memory: domain.StudyMemory{Due: now.Add(firstMaterialLeadTime + time.Hour)},
	}
	service := &Service{}
	require.False(t, service.reintroductionDue(word, domain.StudyMaterial{}, false, now))

	word.Memory.Due = now.Add(firstMaterialLeadTime)
	require.True(t, service.reintroductionDue(word, domain.StudyMaterial{}, false, now),
		"the material is prepared exactly at the lead time")
}
