package study

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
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

// Primer preparation runs in an Acquiring or Maintaining language whose card
// policy is the modern-language provider route; Paused and source-evidence
// languages never get it (ADR 0133, ADR 0178 §3, ADR 0190 §4).
func TestPrimerLaneEligibleForAcquiringAndMaintainingModernLanguages(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		status   domain.StudyStatus
		language string
		want     bool
	}{
		{name: "an Acquiring modern language", status: domain.StudyStatusAcquiring, language: "de", want: true},
		{name: "a Maintaining modern language", status: domain.StudyStatusMaintaining, language: "de", want: true},
		{name: "an Acquiring source-evidence language", status: domain.StudyStatusAcquiring, language: "grc", want: false},
		{name: "a Maintaining source-evidence language", status: domain.StudyStatusMaintaining, language: "grc", want: false},
		{name: "a Paused language", status: domain.StudyStatusPaused, language: "de", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.want, primerLaneEligible(test.status, test.language))
		})
	}
}

// A Primer word whose pending material was tried against the current Primer
// source and found no passing sentence takes no Primer target place, so the
// window reaches the next Primer words (ADR 0178 §6).
func TestPrimerPreparableWordsSkipsWordsAlreadyTriedWithoutASentence(t *testing.T) {
	t.Parallel()
	source := domain.StudyPrimerSource{BookID: "book-primer", StartOffset: 40}
	tried := domain.WordItem("de", "tisch", "NOUN", "")
	unseen := domain.WordItem("de", "hund", "NOUN", "")
	words := []domain.StudyPrimerWord{{StudyItem: tried}, {StudyItem: unseen}}
	current := map[domain.StudyItem]domain.StudyMaterial{
		tried: {State: domain.StudyMaterialPending, ReadingEvidenceFingerprint: domain.StudyPrimerSourceFingerprint(source)},
	}

	preparable := primerPreparableWords(words, current, source)

	require.Len(t, preparable, 1)
	assert.Equal(t, unseen, preparable[0].StudyItem)
}
