package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestJobLifecycleViewLabelsAndTones(t *testing.T) {
	tests := []struct {
		state domain.JobLifecycleState
		label string
		tone  StatusTone
	}{
		{domain.JobLifecycleQueued, "Queued", StatusInfo},
		{domain.JobLifecycleRunning, "Running", StatusInfo},
		{domain.JobLifecycleCompleted, "Completed", StatusSuccess},
		{domain.JobLifecycleFailed, "Failed", StatusDanger},
		{domain.JobLifecycleCancelled, "Cancelled", StatusDanger},
	}

	for _, test := range tests {
		t.Run(string(test.state), func(t *testing.T) {
			view := jobLifecycleViewFor(test.state)
			assert.Equal(t, test.label, view.Label)
			assert.Equal(t, test.tone, view.Tone)
		})
	}
}

func TestJobLifecycleViewUnknownStateDefaultsToQueued(t *testing.T) {
	view := jobLifecycleViewFor(domain.JobLifecycleState("unrecognised"))
	assert.Equal(t, "Queued", view.Label)
	assert.Equal(t, StatusInfo, view.Tone)
}

func TestBookPreparationKindLabelNamesEveryKind(t *testing.T) {
	assert.Equal(t, "Classical preparation", bookPreparationKindLabel(domain.BookPreparationKindClassical))
	assert.Equal(t, "EPUB acquisition", bookPreparationKindLabel(domain.BookPreparationKindEPUBAcquisition))
	assert.Equal(t, "Analysis", bookPreparationKindLabel(domain.BookPreparationKindAnalysis))
	assert.Equal(t, "Book preparation", bookPreparationKindLabel(domain.BookPreparationKind("unrecognised")))
}

func TestAnalysisStatusSummaryCoversEveryLifecycle(t *testing.T) {
	tests := map[string]struct {
		status analysis.Status
		want   string
	}{
		"completed at finalize": {
			status: analysis.Status{Lifecycle: domain.JobLifecycleCompleted, Stage: domain.BookPreparationStageFinalize},
			want:   analysisCompleteSummary,
		},
		"completed at analysis": {
			status: analysis.Status{Lifecycle: domain.JobLifecycleCompleted, Stage: domain.BookPreparationStageAnalysis},
			want:   analysisCompleteSummary,
		},
		"running at finalize": {
			status: analysis.Status{Lifecycle: domain.JobLifecycleRunning, Stage: domain.BookPreparationStageFinalize},
			want:   "The analysis corpus is complete; selection and publication are still in progress.",
		},
		"running at analysis": {
			status: analysis.Status{Lifecycle: domain.JobLifecycleRunning, Stage: domain.BookPreparationStageAnalysis, Progress: 42, Attempt: 1},
			want:   "42% complete · attempt 1",
		},
		"queued at analysis": {
			status: analysis.Status{Lifecycle: domain.JobLifecycleQueued, Stage: domain.BookPreparationStageAnalysis},
			want:   "0% complete · attempt 1",
		},
		"failed at analysis": {
			status: analysis.Status{Lifecycle: domain.JobLifecycleFailed, Stage: domain.BookPreparationStageAnalysis},
			want:   "Analysis failed. Review the message and retry the EPUB snapshot when you are ready.",
		},
		"cancelled at analysis": {
			status: analysis.Status{Lifecycle: domain.JobLifecycleCancelled, Stage: domain.BookPreparationStageAnalysis},
			want:   "Analysis cancelled. Retry the EPUB snapshot when you are ready.",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.want, analysisStatusSummary(test.status))
		})
	}
}
