package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Priming is offered in an Acquiring or a Maintaining modern language and never
// in a Paused one; a source-evidence language is out in every status (ADR 0133,
// ADR 0190 §4).
func TestStudyPrimingOfferedForAcquiringAndMaintainingModernLanguages(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		status         StudyStatus
		sourceEvidence bool
		want           bool
	}{
		{name: "an Acquiring modern language", status: StudyStatusAcquiring, want: true},
		{name: "a Maintaining modern language", status: StudyStatusMaintaining, want: true},
		{name: "a Paused modern language", status: StudyStatusPaused, want: false},
		{name: "an Acquiring source-evidence language", status: StudyStatusAcquiring, sourceEvidence: true, want: false},
		{name: "a Maintaining source-evidence language", status: StudyStatusMaintaining, sourceEvidence: true, want: false},
		{name: "a Paused source-evidence language", status: StudyStatusPaused, sourceEvidence: true, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, StudyPrimingOffered(test.status, test.sourceEvidence))
		})
	}
}
