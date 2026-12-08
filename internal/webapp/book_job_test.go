package webapp

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bookJobNow is the injected clock every Book job presentation test reads.
var bookJobNow = time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)

func TestBookJobElapsedLabel(t *testing.T) {
	t.Parallel()
	for elapsed, want := range map[time.Duration]string{
		0:                               "under a minute",
		59 * time.Second:                "under a minute",
		time.Minute:                     "1 min",
		12*time.Minute + 30*time.Second: "12 min",
		59 * time.Minute:                "59 min",
		time.Hour:                       "1 h",
		3*time.Hour + 12*time.Minute:    "3 h 12 min",
	} {
		assert.Equal(t, want, bookJobElapsedLabel(elapsed), elapsed)
	}
}

func TestBookJobActivityNote(t *testing.T) {
	t.Parallel()
	ago := func(d time.Duration) time.Time { return bookJobNow.Add(-d) }
	tests := []struct {
		name string
		job  domain.ActiveJob
		want string
	}{
		{name: "queued, start unknown", job: domain.ActiveJob{Kind: domain.BookJobAnalysis, State: domain.JobLifecycleQueued}, want: "Analysis queued."},
		{name: "running, start unknown", job: domain.ActiveJob{Kind: domain.BookJobAnalysis, State: domain.JobLifecycleRunning}, want: "Analysis running."},
		{name: "queued for hours never takes long", job: domain.ActiveJob{Kind: domain.BookJobAnalysis, State: domain.JobLifecycleQueued, Since: ago(3 * time.Hour)}, want: "Analysis queued for 3 h."},
		{name: "running under the threshold", job: domain.ActiveJob{Kind: domain.BookJobAnalysis, State: domain.JobLifecycleRunning, Since: ago(12 * time.Minute)}, want: "Analysis running for 12 min."},
		{
			name: "analysis past the threshold",
			job:  domain.ActiveJob{Kind: domain.BookJobAnalysis, State: domain.JobLifecycleRunning, Since: ago(3*time.Hour + 12*time.Minute)},
			want: "Analysis running for 3 h 12 min. Taking longer than usual · Usually takes about 10 minutes.",
		},
		{
			name: "acquisition past the threshold",
			job:  domain.ActiveJob{Kind: domain.BookJobEPUBAcquisition, State: domain.JobLifecycleRunning, Since: ago(2 * time.Minute)},
			want: "Analysis running for 2 min. Taking longer than usual · Usually takes under a minute.",
		},
		{
			name: "preparation past the threshold",
			job:  domain.ActiveJob{Kind: domain.BookJobClassicalPreparation, State: domain.JobLifecycleRunning, Since: ago(5 * time.Minute)},
			want: "Analysis running for 5 min. Taking longer than usual · Usually takes a few minutes.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, bookJobActivityNote("Analysis", tt.job, bookJobNow))
		})
	}
}

// jobBook is a To Read German Book with the given acquired signals.
func jobBook(signals domain.AnalysisSignals) domain.MyBook {
	source := domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "book", OwnerID: "owner", Language: "de", MediaType: "application/epub+zip", ContentRevisionID: "revision", ContentSnapshotID: "snapshot"}, Signals: signals}
	return domain.MyBook{Book: domain.Book{ID: "book", OwnerID: "owner", Title: "Herkunft", LanguageState: domain.LanguageChosen, LanguageTag: "de"}, ReadingBucket: domain.ReadingBucketToRead, Acquired: &source}
}

func TestMyBookMarginEvidenceSaysHowLongTheJobRan(t *testing.T) {
	t.Parallel()
	running := domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunSince: bookJobNow.Add(-18 * time.Minute)}
	stuck := domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunSince: bookJobNow.Add(-25 * time.Minute)}
	queued := domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunQueued, RunSince: bookJobNow.Add(-4 * time.Minute)}
	reanalysis := domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunRunning, RunSince: bookJobNow.Add(-30 * time.Minute)}
	classical := jobBook(domain.AnalysisSignals{})
	classical.Acquired = nil
	classical.ReadingUnit = &domain.BookReadingUnit{ReadingUnitKey: "unit", Revision: 1}
	classical.ClassicalPreparation = &domain.ClassicalPreparationStatus{State: domain.ClassicalPreparationRunning, CurrentRevision: 1, Since: bookJobNow.Add(-6 * time.Minute)}
	acquiring := jobBook(domain.AnalysisSignals{})
	acquiring.Acquired = nil
	acquiring.EPUBAcquisition = &domain.EPUBAcquisitionStatus{State: domain.JobLifecycleRunning, Since: bookJobNow.Add(-30 * time.Second)}
	pushed := jobBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunCompleted})
	pushed.HasPendingLibraryFile = true
	pushed.EPUBAcquisition = &domain.EPUBAcquisitionStatus{State: domain.JobLifecycleQueued, Since: bookJobNow.Add(-3 * time.Minute)}
	tests := []struct {
		name string
		book domain.MyBook
		want string
	}{
		{name: "running analysis", book: jobBook(running), want: "Analysis running for 18 min."},
		{name: "analysis taking longer than usual", book: jobBook(stuck), want: "Analysis running for 25 min. Taking longer than usual · Usually takes about 10 minutes."},
		{name: "queued analysis", book: jobBook(queued), want: "Analysis queued for 4 min."},
		{name: "re-analysis beside a published analysis", book: jobBook(reanalysis), want: "Re-analysis running for 30 min. Taking longer than usual · Usually takes about 10 minutes. Coverage updating."},
		{name: "Classical preparation", book: classical, want: "Analysis incomplete. Preparation running for 6 min. Taking longer than usual · Usually takes a few minutes."},
		{name: "EPUB acquisition", book: acquiring, want: "Analysis incomplete. Preparation running for under a minute."},
		{name: "pending Library file", book: pushed, want: "Analysis incomplete. Preparation queued for 3 min."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, myBookMarginEvidence(tt.book, bookJobNow))
		})
	}
}

func TestReadingAndBookDetailRenderTheJobsElapsedTime(t *testing.T) {
	t.Parallel()
	book := jobBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunSince: bookJobNow.Add(-21 * time.Minute)})
	want := "Analysis running for 21 min. Taking longer than usual · Usually takes about 10 minutes."

	var row bytes.Buffer
	require.NoError(t, MyBookRow("csrf", book, "", bookJobNow, nil, false, nil).Render(context.Background(), &row))
	assert.Contains(t, row.String(), want)

	var detail bytes.Buffer
	require.NoError(t, BookDetailActions(book, domain.ClassifyBookState(book, bookJobNow, nil), "csrf", false, bookJobNow).Render(context.Background(), &detail))
	assert.Contains(t, detail.String(), want)
}

func TestOrphanedRunOffersRestartOnReadingAndBookDetail(t *testing.T) {
	t.Parallel()
	since := bookJobNow.Add(-40 * time.Minute)
	tests := []struct {
		name    string
		signals domain.AnalysisSignals
		want    string
	}{
		{
			name:    "running",
			signals: domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunSince: since, RunWorkGone: true},
			want:    "Analysis stopped unexpectedly. The analysis job disappeared partway through.",
		},
		{
			name:    "queued",
			signals: domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunQueued, RunSince: since, RunWorkGone: true},
			want:    "Analysis stopped unexpectedly. The analysis job disappeared before it started.",
		},
		{
			name:    "re-analysis beside a published analysis",
			signals: domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunRunning, RunSince: since, RunWorkGone: true},
			want:    "Re-analysis stopped unexpectedly. The analysis job disappeared partway through. Coverage updating.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			book := jobBook(tt.signals)
			assert.Equal(t, tt.want, myBookMarginEvidence(book, bookJobNow))
			assert.Equal(t, analysisRestartLabel, myBookEvidenceRecovery(book))

			var row bytes.Buffer
			require.NoError(t, MyBookRow("csrf", book, "", bookJobNow, nil, false, nil).Render(context.Background(), &row))
			assert.Contains(t, row.String(), ">"+analysisRestartLabel+"</button>")
			assert.Contains(t, row.String(), `action="/reading/books/book/reanalyze"`)
		})
	}
}

func TestReadingPreparingRowShowsStepPercentAndElapsed(t *testing.T) {
	t.Parallel()
	book := jobBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunSince: bookJobNow.Add(-18 * time.Minute)})
	state := domain.ClassifyBookState(book, bookJobNow, nil)
	progress := 62
	jobs := []domain.BookPreparationJob{{
		Kind: domain.BookPreparationKindAnalysis, Lifecycle: domain.JobLifecycleRunning,
		Stage: domain.BookPreparationStageAnalysis, Progress: &progress, CreatedAt: bookJobNow.Add(-18 * time.Minute),
	}}

	assert.Equal(t, "Step 2 of 3 · 62% · 18 min", myBookPreparationProgress(book, state, jobs, bookJobNow))
	// Without a reported progress value, no percent is invented.
	assert.Equal(t, "Step 2 of 3 · 18 min", myBookPreparationProgress(book, state, nil, bookJobNow))
}
