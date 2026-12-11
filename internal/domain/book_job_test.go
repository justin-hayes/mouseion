package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// jobClock is the injected "now" every Book job test measures against.
var jobClock = time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)

func TestClassifyBookEvidenceReportsTheActiveJob(t *testing.T) {
	t.Parallel()
	since := jobClock.Add(-7 * time.Minute)
	epub := AnalysisSignals{Content: ContentCurrentEPUB, Published: PublishedNone}
	tests := []struct {
		name    string
		signals AnalysisSignals
		want    ActiveJob
	}{
		{name: "no run", signals: epub, want: ActiveJob{}},
		{
			name:    "queued analysis",
			signals: withRun(epub, RunQueued, since),
			want:    ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleQueued, Since: since},
		},
		{
			name:    "running analysis",
			signals: withRun(epub, RunRunning, since),
			want:    ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleRunning, Since: since},
		},
		{
			name:    "running re-analysis beside a published analysis",
			signals: AnalysisSignals{Content: ContentCurrentEPUB, Published: PublishedCurrent, LatestRun: RunRunning, RunSince: since},
			want:    ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleRunning, Since: since},
		},
		{name: "failed run", signals: withRun(epub, RunFailed, since), want: ActiveJob{}},
		{name: "cancelled run", signals: withRun(epub, RunCancelled, since), want: ActiveJob{}},
		{name: "completed run", signals: withRun(epub, RunCompleted, since), want: ActiveJob{}},
		{name: "publication pending", signals: withRun(epub, RunPublicationPending, since), want: ActiveJob{}},
		{
			name:    "queued EPUB acquisition",
			signals: AnalysisSignals{EPUBAcquisition: &EPUBAcquisitionStatus{State: JobLifecycleQueued, Since: since}},
			want:    ActiveJob{Kind: BookJobEPUBAcquisition, State: JobLifecycleQueued, Since: since},
		},
		{
			name:    "running EPUB acquisition",
			signals: AnalysisSignals{EPUBAcquisition: &EPUBAcquisitionStatus{State: JobLifecycleRunning, Since: since}},
			want:    ActiveJob{Kind: BookJobEPUBAcquisition, State: JobLifecycleRunning, Since: since},
		},
		{
			name:    "failed EPUB acquisition",
			signals: AnalysisSignals{EPUBAcquisition: &EPUBAcquisitionStatus{Stage: BookPreparationStageFetch, Code: BookPreparationCodeLibraryFileMissing}},
			want:    ActiveJob{},
		},
		{
			name:    "queued Classical preparation",
			signals: AnalysisSignals{ClassicalPreparation: &ClassicalPreparationStatus{State: ClassicalPreparationQueued, Since: since}},
			want:    ActiveJob{Kind: BookJobClassicalPreparation, State: JobLifecycleQueued, Since: since},
		},
		{
			name:    "running Classical preparation",
			signals: AnalysisSignals{ClassicalPreparation: &ClassicalPreparationStatus{State: ClassicalPreparationRunning, Since: since}},
			want:    ActiveJob{Kind: BookJobClassicalPreparation, State: JobLifecycleRunning, Since: since},
		},
		{
			name: "preparation beside an analysis in effect is not the Book's job",
			signals: AnalysisSignals{
				Content: ContentCurrentImported, Published: PublishedCurrent, LatestRun: RunCompleted,
				ClassicalPreparation: &ClassicalPreparationStatus{State: ClassicalPreparationRunning, Since: since},
			},
			want: ActiveJob{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, ClassifyBookEvidence(tt.signals, true, "de").Job)
		})
	}
}

func withRun(signals AnalysisSignals, run LatestRunSignal, since time.Time) AnalysisSignals {
	signals.LatestRun = run
	signals.RunSince = since
	return signals
}

func TestActiveJobTakingLongAtItsThreshold(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		kind    BookJobKind
		state   JobLifecycleState
		elapsed time.Duration
		want    bool
	}{
		{name: "analysis just under 20 minutes", kind: BookJobAnalysis, state: JobLifecycleRunning, elapsed: 20*time.Minute - time.Second, want: false},
		{name: "analysis at 20 minutes", kind: BookJobAnalysis, state: JobLifecycleRunning, elapsed: 20 * time.Minute, want: true},
		{name: "analysis queued for hours", kind: BookJobAnalysis, state: JobLifecycleQueued, elapsed: 3 * time.Hour, want: false},
		{name: "acquisition just under 2 minutes", kind: BookJobEPUBAcquisition, state: JobLifecycleRunning, elapsed: 2*time.Minute - time.Second, want: false},
		{name: "acquisition at 2 minutes", kind: BookJobEPUBAcquisition, state: JobLifecycleRunning, elapsed: 2 * time.Minute, want: true},
		{name: "acquisition queued for an hour", kind: BookJobEPUBAcquisition, state: JobLifecycleQueued, elapsed: time.Hour, want: false},
		{name: "preparation just under 5 minutes", kind: BookJobClassicalPreparation, state: JobLifecycleRunning, elapsed: 5*time.Minute - time.Second, want: false},
		{name: "preparation at 5 minutes", kind: BookJobClassicalPreparation, state: JobLifecycleRunning, elapsed: 5 * time.Minute, want: true},
		{name: "preparation queued for an hour", kind: BookJobClassicalPreparation, state: JobLifecycleQueued, elapsed: time.Hour, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			job := ActiveJob{Kind: tt.kind, State: tt.state, Since: jobClock.Add(-tt.elapsed)}
			assert.Equal(t, tt.want, job.TakingLong(jobClock))
		})
	}
}

func TestActiveJobElapsed(t *testing.T) {
	t.Parallel()
	running := ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleRunning, Since: jobClock.Add(-12 * time.Minute)}
	elapsed, ok := running.Elapsed(jobClock)
	assert.True(t, ok)
	assert.Equal(t, 12*time.Minute, elapsed)

	unknown := ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleRunning}
	_, ok = unknown.Elapsed(jobClock)
	assert.False(t, ok, "an unread start has no elapsed time")
	assert.False(t, unknown.TakingLong(jobClock.Add(24*time.Hour)), "an unread start never takes long")

	future := ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleRunning, Since: jobClock.Add(time.Minute)}
	elapsed, ok = future.Elapsed(jobClock)
	assert.True(t, ok)
	assert.Zero(t, elapsed, "a clock behind the start reports zero")

	_, ok = ActiveJob{}.Elapsed(jobClock)
	assert.False(t, ok, "no job has no elapsed time")
	assert.False(t, ActiveJob{}.TakingLong(jobClock))
	assert.False(t, ActiveJob{Kind: BookJobNone, State: JobLifecycleRunning, Since: jobClock.Add(-time.Hour)}.TakingLong(jobClock))
}

func TestBookJobDurationTable(t *testing.T) {
	t.Parallel()
	for kind, typical := range map[BookJobKind]string{
		BookJobAnalysis:             "about 10 minutes",
		BookJobEPUBAcquisition:      "under a minute",
		BookJobClassicalPreparation: "a few minutes",
	} {
		duration, ok := kind.Duration()
		assert.True(t, ok, kind)
		assert.Equal(t, typical, duration.Typical, kind)
	}
	_, ok := BookJobNone.Duration()
	assert.False(t, ok)
}

func TestPendingLibraryFileJob(t *testing.T) {
	t.Parallel()
	since := jobClock.Add(-time.Minute)
	book := MyBook{HasPendingLibraryFile: true, EPUBAcquisition: &EPUBAcquisitionStatus{State: JobLifecycleRunning, Since: since}}
	assert.Equal(t, ActiveJob{Kind: BookJobEPUBAcquisition, State: JobLifecycleRunning, Since: since}, book.PendingLibraryFileJob())
	book.HasPendingLibraryFile = false
	assert.Equal(t, ActiveJob{}, book.PendingLibraryFileJob())
}

func TestClassifyBookEvidenceDetectsOrphanedRuns(t *testing.T) {
	t.Parallel()
	since := jobClock.Add(-40 * time.Minute)
	epub := AnalysisSignals{Content: ContentCurrentEPUB, Published: PublishedNone, RunSince: since, RunWorkGone: true}
	published := AnalysisSignals{Content: ContentCurrentEPUB, Published: PublishedCurrent, RunSince: since, RunWorkGone: true}
	tests := []struct {
		name     string
		signals  AnalysisSignals
		orphaned bool
		phase    AnalysisPhase
		recovery BookEvidenceRecovery
	}{
		{name: "running run without live work", signals: withLatestRun(epub, RunRunning), orphaned: true, phase: PhaseAnalyzing, recovery: RecoveryRestartAnalysis},
		{name: "queued run without live work", signals: withLatestRun(epub, RunQueued), orphaned: true, phase: PhaseAnalyzing, recovery: RecoveryRestartAnalysis},
		{name: "re-analysis without live work", signals: withLatestRun(published, RunRunning), orphaned: true, phase: PhaseAnalyzed, recovery: RecoveryRestartAnalysis},
		{name: "running run with live work", signals: withLatestRun(AnalysisSignals{Content: ContentCurrentEPUB, RunSince: since}, RunRunning), orphaned: false, phase: PhaseAnalyzing, recovery: RecoveryNone},
		{name: "a settled run is never orphaned", signals: withLatestRun(epub, RunFailed), orphaned: false, phase: PhaseFailed, recovery: RecoveryRetryAnalysis},
		{name: "a run of content not acquired offers nothing", signals: AnalysisSignals{LatestRun: RunRunning, RunWorkGone: true}, orphaned: true, phase: PhaseAnalyzing, recovery: RecoveryNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ClassifyBookEvidence(tt.signals, true, "de")
			assert.Equal(t, tt.orphaned, got.Job.Orphaned)
			assert.Equal(t, tt.phase, got.Phase)
			assert.Equal(t, tt.recovery, got.Recovery)
		})
	}
}

func withLatestRun(signals AnalysisSignals, run LatestRunSignal) AnalysisSignals {
	signals.LatestRun = run
	return signals
}

func TestOrphanedRunNeverTakesLong(t *testing.T) {
	t.Parallel()
	job := ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleRunning, Since: jobClock.Add(-3 * time.Hour), Orphaned: true}
	assert.False(t, job.TakingLong(jobClock), "an orphaned run is reported as orphaned, not as taking long")
}

func TestActiveJobOfAnUnknownKindNeverTakesLong(t *testing.T) {
	t.Parallel()
	job := ActiveJob{Kind: BookJobKind("unknown"), State: JobLifecycleRunning, Since: jobClock.Add(-24 * time.Hour)}
	assert.False(t, job.TakingLong(jobClock), "a kind without a threshold has no stuck verdict")
}

func TestActiveJobMaybeStuck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		job  ActiveJob
		want bool
	}{
		{"orphaned running run", ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleRunning, Since: jobClock.Add(-time.Minute), Orphaned: true}, true},
		{"orphaned queued run", ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleQueued, Orphaned: true}, true},
		{"running past the threshold", ActiveJob{Kind: BookJobEPUBAcquisition, State: JobLifecycleRunning, Since: jobClock.Add(-2 * time.Minute)}, true},
		{"running under the threshold", ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleRunning, Since: jobClock.Add(-19 * time.Minute)}, false},
		{"queued for hours", ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleQueued, Since: jobClock.Add(-3 * time.Hour)}, false},
		{"no job", ActiveJob{Orphaned: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.job.MaybeStuck(jobClock))
		})
	}
}
