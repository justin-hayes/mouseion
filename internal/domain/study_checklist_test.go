package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The Checklist offers Coming up in an Acquiring or Maintaining modern language
// and Most common in an Acquiring language with External frequency evidence;
// a language Study does not serve offers neither (ADR 0191 §1-§2).
func TestStudyChecklistOfferedReportsEachSourcesRule(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		status         StudyStatus
		studyAvailable bool
		sourceEvidence bool
		frequency      bool
		want           StudyChecklistSources
	}{
		{
			name:   "an Acquiring modern language with frequency evidence",
			status: StudyStatusAcquiring, studyAvailable: true, frequency: true,
			want: StudyChecklistSources{ComingUp: true, MostCommon: true},
		},
		{
			name:   "an Acquiring modern language without frequency evidence",
			status: StudyStatusAcquiring, studyAvailable: true,
			want: StudyChecklistSources{ComingUp: true},
		},
		{
			name:   "a Maintaining modern language with frequency evidence",
			status: StudyStatusMaintaining, studyAvailable: true, frequency: true,
			want: StudyChecklistSources{ComingUp: true},
		},
		{
			name:   "a Maintaining modern language without frequency evidence",
			status: StudyStatusMaintaining, studyAvailable: true,
			want: StudyChecklistSources{ComingUp: true},
		},
		{
			name:   "a Paused modern language with frequency evidence",
			status: StudyStatusPaused, studyAvailable: true, frequency: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "a Paused modern language without frequency evidence",
			status: StudyStatusPaused, studyAvailable: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "an Acquiring source-evidence language with frequency evidence",
			status: StudyStatusAcquiring, studyAvailable: true, sourceEvidence: true, frequency: true,
			want: StudyChecklistSources{MostCommon: true},
		},
		{
			name:   "an Acquiring source-evidence language without frequency evidence",
			status: StudyStatusAcquiring, studyAvailable: true, sourceEvidence: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "a Maintaining source-evidence language with frequency evidence",
			status: StudyStatusMaintaining, studyAvailable: true, sourceEvidence: true, frequency: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "a Maintaining source-evidence language without frequency evidence",
			status: StudyStatusMaintaining, studyAvailable: true, sourceEvidence: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "a Paused source-evidence language with frequency evidence",
			status: StudyStatusPaused, studyAvailable: true, sourceEvidence: true, frequency: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "a Paused source-evidence language without frequency evidence",
			status: StudyStatusPaused, studyAvailable: true, sourceEvidence: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "an Acquiring modern language Study does not serve, with frequency evidence",
			status: StudyStatusAcquiring, frequency: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "an Acquiring modern language Study does not serve, without frequency evidence",
			status: StudyStatusAcquiring,
			want:   StudyChecklistSources{},
		},
		{
			name:   "a Maintaining modern language Study does not serve",
			status: StudyStatusMaintaining, frequency: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "a Paused modern language Study does not serve",
			status: StudyStatusPaused, frequency: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "an Acquiring source-evidence language Study does not serve, with frequency evidence",
			status: StudyStatusAcquiring, sourceEvidence: true, frequency: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "an Acquiring source-evidence language Study does not serve, without frequency evidence",
			status: StudyStatusAcquiring, sourceEvidence: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "a Maintaining source-evidence language Study does not serve",
			status: StudyStatusMaintaining, sourceEvidence: true, frequency: true,
			want: StudyChecklistSources{},
		},
		{
			name:   "a Paused source-evidence language Study does not serve",
			status: StudyStatusPaused, sourceEvidence: true, frequency: true,
			want: StudyChecklistSources{},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := StudyChecklistOffered(test.status, test.studyAvailable, test.sourceEvidence, test.frequency)
			assert.Equal(t, test.want, got)
		})
	}
}
