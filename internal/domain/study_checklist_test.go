package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The Checklist offers Most common only in an Acquiring language Study serves
// that has External frequency evidence; a language Study does not serve, or one
// that is Maintaining or Paused, offers no source (ADR 0196 §5).
func TestStudyChecklistOfferedReportsMostCommon(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		status         StudyStatus
		studyAvailable bool
		frequency      bool
		want           bool
	}{
		{
			name:   "an Acquiring language with frequency evidence",
			status: StudyStatusAcquiring, studyAvailable: true, frequency: true,
			want: true,
		},
		{
			name:   "an Acquiring language without frequency evidence",
			status: StudyStatusAcquiring, studyAvailable: true,
		},
		{
			name:   "a Maintaining language with frequency evidence",
			status: StudyStatusMaintaining, studyAvailable: true, frequency: true,
		},
		{
			name:   "a Maintaining language without frequency evidence",
			status: StudyStatusMaintaining, studyAvailable: true,
		},
		{
			name:   "a Paused language with frequency evidence",
			status: StudyStatusPaused, studyAvailable: true, frequency: true,
		},
		{
			name:   "a Paused language without frequency evidence",
			status: StudyStatusPaused, studyAvailable: true,
		},
		{
			name:   "an Acquiring language Study does not serve, with frequency evidence",
			status: StudyStatusAcquiring, frequency: true,
		},
		{
			name:   "an Acquiring language Study does not serve, without frequency evidence",
			status: StudyStatusAcquiring,
		},
		{
			name:   "a Maintaining language Study does not serve",
			status: StudyStatusMaintaining, frequency: true,
		},
		{
			name:   "a Paused language Study does not serve",
			status: StudyStatusPaused, frequency: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := StudyChecklistOffered(test.status, test.studyAvailable, test.frequency)
			assert.Equal(t, test.want, got)
		})
	}
}
