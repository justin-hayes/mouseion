package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analysisinsights"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/riverqueue/river/rivertype"
)

// ListBookPreparationJobs is the fixed preparation history in the one Book
// preparation shape Activity renders: the analysis projection, whose rows name
// and link to their current My Books members, and the canned EPUB acquisition
// rows, one of them for a Book that has left Reading. The in-memory fixture
// binds no River queue, so the acquisition rows never change.
func (s *Store) ListBookPreparationJobs(_ context.Context, owner string) ([]domain.BookPreparationJob, error) {
	return s.bookPreparationJobs(owner), nil
}

// bookPreparationJobs is the owner's fixed preparation history, newest first.
func (s *Store) bookPreparationJobs(owner string) []domain.BookPreparationJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	books := s.myBooksForOwner(owner)
	bySource := make(map[string]domain.MyBook, len(books))
	for _, book := range books {
		if book.Acquired != nil {
			if _, seen := bySource[book.Acquired.Source.ID]; !seen {
				bySource[book.Acquired.Source.ID] = book
			}
		}
	}
	jobs := make([]domain.BookPreparationJob, 0, len(s.jobs))
	for _, job := range s.jobs {
		progress := job.Progress
		row := domain.BookPreparationJob{
			Kind:          domain.BookPreparationKindAnalysis,
			JobID:         job.ID,
			DisplayNumber: job.DisplayNumber,
			Lifecycle:     job.Lifecycle,
			Stage:         job.Stage,
			Code:          job.FailureCode,
			Progress:      &progress,
			CreatedAt:     job.CreatedAt,
			FinishedAt:    job.FinishedAt,
			Attempt:       job.Attempt,
		}
		if book, ok := bySource[job.SourceMaterialID]; ok {
			row.BookID = book.Book.ID
			row.BookTitle = strings.TrimSpace(book.Book.Title)
			row.BookInMyBooks = true
		}
		jobs = append(jobs, row)
	}
	if owner == OwnerID {
		jobs = append(jobs, s.preparationJobs...)
	}
	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].CreatedAt.After(jobs[j].CreatedAt) })
	return jobs
}

// BooksInPreparation is the owner's My Books whose fixture analysis job is
// queued or running, the same jobs ListBookPreparationJobs shows, in id order.
func (s *Store) BooksInPreparation(_ context.Context, owner string) ([]string, error) {
	var ids []string
	for _, job := range s.bookPreparationJobs(owner) {
		if job.BookID != "" && job.Lifecycle.Active() && !slices.Contains(ids, job.BookID) {
			ids = append(ids, job.BookID)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func (s *Store) analysisJobState(id int64) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range s.jobs {
		if job.ID == id {
			return string(job.Lifecycle), true
		}
	}
	return "", false
}

// cancelFixtureAnalysisJob reports whether a queued or running fixture job was
// cancelled.
func (s *Store) cancelFixtureAnalysisJob(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.jobs {
		if s.jobs[i].ID == id && s.jobs[i].Lifecycle.Active() {
			s.jobs[i].Lifecycle = domain.JobLifecycleCancelled
			return true
		}
	}
	return false
}

// fixtureCancellableJobID is the only fixture analysis job that starts running,
// so the browser smoke can cancel it without changing the fixed jobs. It is
// the running analysis of Analyse läuft.
const fixtureCancellableJobID int64 = 59

// fixtureRunningSourceID is the Book whose analysis job runs: Activity shows
// its real percent, and the browser specs finish or cancel it.
const fixtureRunningSourceID = "fixture-running"

// fixtureStaleJobID is the stale Book's analysis, finished three weeks ago, so
// Activity's Done section keeps it out of the last seven days.
const fixtureStaleJobID int64 = 60

// stampFixtureJobs dates the fixture jobs from the server's start, so Activity
// shows them at believable local times: the published analysis finished this
// morning on its second try, the failure an hour ago, the running analysis
// started twelve minutes ago, and the older history one day apart.
func (s *Store) stampFixtureJobs(now time.Time) {
	for i := range s.jobs {
		job := &s.jobs[i]
		created, took, attempt := now.Add(-time.Duration(job.DisplayNumber)*24*time.Hour), 9*time.Minute, 1
		switch {
		case job.ID == 42:
			created, took, attempt = now.Add(-3*time.Hour), 80*time.Minute, 2
		case job.ID == 43 && job.SourceMaterialID == "fixture-failed":
			created, took = now.Add(-50*time.Minute), 9*time.Minute
		case job.ID == fixtureCancellableJobID:
			created, took = now.Add(-12*time.Minute), 0
		case job.ID == fixtureStaleJobID:
			created = now.Add(-21 * 24 * time.Hour)
		}
		job.CreatedAt, job.UpdatedAt, job.Attempt = created, created, attempt
		if !job.Lifecycle.Active() {
			finished := created.Add(took)
			job.FinishedAt = &finished
		}
	}
	s.preparationJobs = fixturePreparationJobs(now)
}

// fixturePreparationJobs are the canned EPUB acquisition rows: the running
// Book's file received just before its analysis, the two failed acquisitions
// Reading explains, and a Book that left Reading after its file arrived.
func fixturePreparationJobs(now time.Time) []domain.BookPreparationJob {
	settled := func(created time.Time, took time.Duration) *time.Time {
		finished := created.Add(took)
		return &finished
	}
	acquisition := func(id int64, bookID, title string, lifecycle domain.JobLifecycleState, created time.Time) domain.BookPreparationJob {
		return domain.BookPreparationJob{
			Kind: domain.BookPreparationKindEPUBAcquisition, JobID: id, BookID: bookID, BookTitle: title,
			BookInMyBooks: true, Lifecycle: lifecycle, CreatedAt: created, FinishedAt: settled(created, time.Second), Attempt: 1,
		}
	}
	running := acquisition(70, fixtureRunningSourceID, "Analyse läuft", domain.JobLifecycleCompleted, now.Add(-13*time.Minute))
	unusable := acquisition(71, unusableFileBookID, "Unbrauchbare Datei", domain.JobLifecycleFailed, now.Add(-2*time.Hour))
	unusable.Stage, unusable.Code = domain.BookPreparationStageSource, domain.BookPreparationCodeSourceFormatUnknown
	download := acquisition(72, "fixture-acquisition-failed", "Nicht herunterladbar", domain.JobLifecycleFailed, now.Add(-26*time.Hour))
	download.Stage, download.Code = domain.BookPreparationStageFetch, domain.BookPreparationCodeSourceDownloadFailed
	left := acquisition(73, "fixture-left-reading", "Ausgelesener Roman", domain.JobLifecycleCompleted, now.Add(-2*24*time.Hour))
	left.BookInMyBooks = false
	left.PushedFromLibrary = "Justin's Library"
	generation := domain.BookPreparationJob{
		Kind: domain.BookPreparationKindClassicalGeneration, JobID: 74, BookID: fixtureRunningSourceID, BookTitle: "Analyse läuft",
		BookInMyBooks: true, Lifecycle: domain.JobLifecycleFailed, CreatedAt: now.Add(-40 * time.Minute),
		FinishedAt: settled(now.Add(-40*time.Minute), time.Second), Attempt: 1,
		Code: domain.BookPreparationCodeClassicalGenerationMismatch,
	}
	return []domain.BookPreparationJob{running, unusable, download, left, generation}
}

// FinishFixturePreparation completes a Book's running fixture analysis now:
// its job finishes and its evidence becomes a published analysis, as when a
// real job publishes. It reports whether the Book had a running job.
func (s *Store) FinishFixturePreparation(bookID string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	finished := false
	for i := range s.jobs {
		job := &s.jobs[i]
		if job.SourceMaterialID == bookID && job.Lifecycle.Active() {
			job.Lifecycle, job.Stage, job.Progress = domain.JobLifecycleCompleted, domain.BookPreparationStageFinalize, 100
			job.FinishedAt = &now
			finished = true
		}
	}
	if !finished {
		return false
	}
	for i := range s.books {
		if s.books[i].Source.ID == bookID {
			s.books[i].Signals = analyzedSignals
		}
	}
	return true
}

func fixtureJobs() []domain.AnalysisJob {
	jobs := []domain.AnalysisJob{{ID: 42, DisplayNumber: 1, OwnerID: OwnerID, SourceMaterialID: SourceID, AnalysisRunID: ResultRunID, CorpusID: "fixture-corpus", Lifecycle: domain.JobLifecycleCompleted, Stage: domain.BookPreparationStageFinalize, Progress: 100}, {ID: 43, DisplayNumber: 2, OwnerID: OwnerID, SourceMaterialID: "fixture-failed", Lifecycle: domain.JobLifecycleFailed, Stage: domain.BookPreparationStageAnalysis, FailureCode: domain.BookPreparationCodeAnalysisFailed, Progress: 42}}
	for i := int64(3); i <= 18; i++ {
		jobs = append(jobs, domain.AnalysisJob{ID: 40 + i, DisplayNumber: i, OwnerID: OwnerID, SourceMaterialID: SourceID, AnalysisRunID: "fixture-history-" + strconv.FormatInt(i, 10), CorpusID: "fixture-corpus", Lifecycle: domain.JobLifecycleCompleted, Stage: domain.BookPreparationStageFinalize, Progress: 100})
	}
	return append(jobs,
		domain.AnalysisJob{ID: fixtureCancellableJobID, DisplayNumber: 19, OwnerID: OwnerID, SourceMaterialID: fixtureRunningSourceID, AnalysisRunID: "fixture-cancellable-run", Lifecycle: domain.JobLifecycleRunning, Stage: domain.BookPreparationStageAnalysis, Progress: 35},
		domain.AnalysisJob{ID: fixtureStaleJobID, DisplayNumber: 20, OwnerID: OwnerID, SourceMaterialID: staleBookID, AnalysisRunID: "fixture-stale-run", Lifecycle: domain.JobLifecycleCompleted, Stage: domain.BookPreparationStageFinalize, Progress: 100})
}

// Analysis serves the fixed analysis projections. Only the running fixture job
// in fixtureCancellableJobID changes state, and only in Store memory.
type Analysis struct{ Store *Store }

func (Analysis) SubmitReadingBookAnalysis(context.Context, string, string, string) (analysis.Handle, error) {
	return analysis.Handle{ID: 42, DisplayNumber: 1, RunID: ResultRunID}, nil
}

func (a Analysis) Get(ctx context.Context, owner string, id int64) (analysis.Status, error) {
	if state, ok := a.cancellableJobState(id); ok {
		return analysis.Status{ID: id, DisplayNumber: 19, State: rivertype.JobState(state), Progress: 35, SourceMaterialID: fixtureRunningSourceID, RunID: "fixture-cancellable-run", Lifecycle: domain.JobLifecycleForRiverState(state), Stage: domain.BookPreparationStageAnalysis}, nil
	}
	if id == 43 {
		return analysis.Status{ID: 43, DisplayNumber: 2, State: rivertype.JobStateDiscarded, SourceMaterialID: "fixture-failed", FailureCode: domain.BookPreparationCodeAnalysisFailed, Lifecycle: domain.JobLifecycleFailed, Stage: domain.BookPreparationStageAnalysis, Progress: 42}, nil
	}
	return analysis.Status{ID: 42, DisplayNumber: 1, State: rivertype.JobStateCompleted, Progress: 100, SourceMaterialID: SourceID, CorpusID: "fixture-corpus", RunID: ResultRunID, Lifecycle: domain.JobLifecycleCompleted, Stage: domain.BookPreparationStageFinalize}, nil
}

func (Analysis) Retry(context.Context, string, int64) (analysis.Handle, error) {
	return analysis.Handle{ID: 43, DisplayNumber: 2}, nil
}

// RetryClassicalGeneration is a deliberate no-op: the fixture binds no River
// queue, so Activity and Book detail only show the retry form.
func (Analysis) RetryClassicalGeneration(context.Context, string, string) (analysis.ClassicalGenerationHandle, error) {
	return analysis.ClassicalGenerationHandle{}, nil
}

// Reconcile has nothing to reconcile without River; it reports the fixed status.
func (a Analysis) Reconcile(ctx context.Context, owner string, id int64) (analysis.Status, error) {
	return a.Get(ctx, owner, id)
}

// Cancel moves the running fixture job to cancelled in memory. Nothing is queued
// or stopped, and every other fixture job stays in its fixed state.
func (a Analysis) Cancel(ctx context.Context, owner string, id int64) (analysis.Status, error) {
	if a.Store == nil || !a.Store.cancelFixtureAnalysisJob(id) {
		return analysis.Status{}, analysis.ErrNotFound
	}
	return a.Get(ctx, owner, id)
}

// EnqueueBrowseCountRebuild is a deliberate no-op: the fixture has no count projection.
func (Analysis) EnqueueBrowseCountRebuild(context.Context, string, string) error { return nil }

func (a Analysis) cancellableJobState(id int64) (string, bool) {
	if a.Store == nil || id != fixtureCancellableJobID {
		return "", false
	}
	return a.Store.analysisJobState(id)
}

func (Analysis) GetCompletedAnalysis(_ context.Context, _ string, sourceMaterialID, runID string) (analysis.CompletedAnalysis, error) {
	result := analysis.CompletedAnalysis{RunID: ResultRunID, OwnerID: OwnerID, SourceMaterialID: SourceID, SnapshotID: "fixture-snapshot", JobID: 42, DisplayNumber: 1, Source: domain.SourceMaterial{ID: SourceID, OwnerID: OwnerID, Language: "de", Title: "Der lange Weg nach Hause"}, Corpus: domain.Corpus{ID: "fixture-corpus", OwnerID: OwnerID, SourceMaterialID: SourceID, AnalysisRunID: ResultRunID, Statistics: &domain.AnalysisStatistics{AnalyzableTokenCount: 123456, DistinctLemmaCount: 45678, TextProfile: &domain.TextProfile{SentenceCount: 2048, NormalizedTokenCount: 130000, EmptySentenceCount: 3, MedianSentenceTokenCount: 12.5, P90SentenceTokenCount: 38, LongSentenceCount: 117}}}}
	if sourceMaterialID == routeMatchBookID && runID == "fixture-route-match-run" {
		result.RunID = runID
		result.SourceMaterialID = sourceMaterialID
		result.Source = domain.SourceMaterial{ID: sourceMaterialID, OwnerID: OwnerID, Language: "de", Title: "Route match: familiar German"}
		result.Corpus = domain.Corpus{ID: "fixture-route-match-corpus", OwnerID: OwnerID, SourceMaterialID: sourceMaterialID, AnalysisRunID: runID, Statistics: result.Corpus.Statistics}
	}
	return result, nil
}

const (
	// CountsUpdatingCorpusID is the corpus of Route tie B, whose counts are updating.
	CountsUpdatingCorpusID = "fixture-route-tie-b-corpus"
	// StatisticsUnavailableCorpusID is the corpus of Route differs, which has no statistics.
	StatisticsUnavailableCorpusID = "fixture-route-differs-corpus"
)

type Insights struct{}

// Coverage is the canned coverage. Two Books stand in for the degraded states
// Reading shows as words, for browser acceptance: Route tie B has updating
// counts and Route differs has no statistics.
func (Insights) Coverage(_ context.Context, _, corpusID string) (domain.AnalysisCoverage, error) {
	switch corpusID {
	case CountsUpdatingCorpusID:
		return domain.AnalysisCoverage{}, analysisinsights.ErrCountsUpdating
	case StatisticsUnavailableCorpusID:
		return domain.AnalysisCoverage{}, analysisinsights.ErrStatisticsUnavailable
	}
	lemmas := make([]domain.LemmaOccurrence, 0, 18)
	for i := 1; i <= 18; i++ {
		lemmas = append(lemmas, domain.LemmaOccurrence{Language: "de", CanonicalLemma: fmt.Sprintf("Randlemma-%02d", i), UPOS: "NOUN", OccurrenceCount: int64(100 - i)})
	}
	projections := make([]domain.CoverageProjection, 0, 8)
	for i := int64(1); i <= 8; i++ {
		projections = append(projections, domain.CoverageProjection{TopLemmaCount: i * 3, SelectedLemmaCount: i * 3, OccurrenceCount: i * 2400, EligibleTokenCount: 80000, ProjectedTokenCount: 50000 + i*7000})
	}
	thresholds := []domain.CoverageThreshold{{TargetPercent: 90, LemmaCount: 120, OccurrenceCount: 90000, EligibleTokenCount: 100000, Reachable: true}, {TargetPercent: 95, LemmaCount: 240, OccurrenceCount: 95000, EligibleTokenCount: 100000, Reachable: true}, {TargetPercent: 97, LemmaCount: 390, OccurrenceCount: 97000, EligibleTokenCount: 100000, Reachable: true}, {TargetPercent: 99, LemmaCount: 999, OccurrenceCount: 0, EligibleTokenCount: 100000, Reachable: false}}
	return domain.AnalysisCoverage{SourceMaterialID: SourceID, AnalysisRunID: ResultRunID, AnalyzableTokenCount: 123456, DistinctLemmaCount: 45678, MatureTokenCount: 45678, MatureLemmaCount: 12000, InStudyTokenCount: 52000, InStudyLemmaCount: 13500, UnknownTokenCount: 77778, UnknownLemmaCount: 33678, TopUnknownLemmas: lemmas, UnknownConcentration: domain.CoverageProjection{TopLemmaCount: 10, OccurrenceCount: 1000, EligibleTokenCount: 5000}, Projections: projections, Thresholds: thresholds, TextProfile: &domain.TextProfile{SentenceCount: 2048, NormalizedTokenCount: 130000, EmptySentenceCount: 3, MedianSentenceTokenCount: 12.5, P90SentenceTokenCount: 38, LongSentenceCount: 117}}, nil
}
