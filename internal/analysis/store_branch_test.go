package analysis

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"
)

// branchStoreStub overrides only the store methods a branch test reaches; the
// embedded analysisStore satisfies the rest of the interface without use.
type branchStoreStub struct {
	analysisStore

	begin func(context.Context) (pgx.Tx, error)

	lockOwnerErr                 error
	lockRunForPublicationErr     error
	lockAttemptForPublicationErr error
	needsPublication             bool
	needsPublicationErr          error
	eligibility                  bool
	eligibilityErr               error
	publicationCorpusErr         error
	failAnalysisRunErr           error
	failOpenAttemptsErr          error
	listPublishedErr             error
	listClassicalUpdatesErr      error
	listBrowseTargetsErr         error
	browseCurrentRun             string
	browseCurrentRunErr          error
	browseReady                  bool
	browseReadyErr               error
	browseIdiomReady             bool
	browseIdiomReadyErr          error
	constructionVersionErr       error
	constructionTargetsErr       error
	lockClassicalGenerationErr   error
	lockClassicalPreparationErr  error
	sourceDecisionCountsErr      error
	sourceAdoptionSource         persistence.SourceStructureAdoptionSource
	sourceAdoptionErr            error
}

// unitTx is a transaction that only ever answers Rollback as already closed,
// so a deferred cleanup on a branch that returns before any statement is safe.
type unitTx struct{ pgx.Tx }

func (unitTx) Rollback(context.Context) error { return pgx.ErrTxClosed }

func (s *branchStoreStub) Begin(ctx context.Context) (pgx.Tx, error) {
	if s.begin != nil {
		return s.begin(ctx)
	}
	return unitTx{}, nil
}

func (s *branchStoreStub) LockAnalysisOwnerTx(context.Context, pgx.Tx, string) error {
	return s.lockOwnerErr
}

func (s *branchStoreStub) LockAnalysisRunForPublicationTx(context.Context, pgx.Tx, string, string) (string, error) {
	return "completed", s.lockRunForPublicationErr
}

func (s *branchStoreStub) LockAnalysisAttemptForPublicationTx(context.Context, pgx.Tx, string, int64) (string, bool, error) {
	return "", false, s.lockAttemptForPublicationErr
}

func (s *branchStoreStub) AnalysisNeedsPublicationTx(context.Context, pgx.Tx, string, string) (bool, error) {
	return s.needsPublication, s.needsPublicationErr
}

func (s *branchStoreStub) AnalysisRunIsPublicationEligibleTx(context.Context, pgx.Tx, string, string, string) (bool, error) {
	return s.eligibility, s.eligibilityErr
}

func (s *branchStoreStub) AnalysisPublicationCorpusIDTx(context.Context, pgx.Tx, string, string) (string, error) {
	return "", s.publicationCorpusErr
}

func (s *branchStoreStub) FailAnalysisRunTx(context.Context, pgx.Tx, string, string, string) error {
	return s.failAnalysisRunErr
}

func (s *branchStoreStub) FailOpenAnalysisAttemptsTx(context.Context, pgx.Tx, string, string) error {
	return s.failOpenAttemptsErr
}

func (s *branchStoreStub) ListPublishedAnalysisUpdates(context.Context, string, []string) ([]persistence.PublishedAnalysis, error) {
	return nil, s.listPublishedErr
}

func (s *branchStoreStub) ListClassicalAnalysisUpdates(context.Context, string, []string, string) ([]persistence.ClassicalAnalysisUpdateCandidate, error) {
	return nil, s.listClassicalUpdatesErr
}

func (s *branchStoreStub) ListBrowseCountRebuildTargetsTx(context.Context, pgx.Tx) ([]persistence.BrowseCountRebuildTarget, error) {
	return nil, s.listBrowseTargetsErr
}

func (s *branchStoreStub) BrowseCountCurrentRunTx(context.Context, pgx.Tx, string, string) (string, error) {
	return s.browseCurrentRun, s.browseCurrentRunErr
}

func (s *branchStoreStub) BrowseCountsAreReadyTx(context.Context, pgx.Tx, string, string) (bool, error) {
	return s.browseReady, s.browseReadyErr
}

func (s *branchStoreStub) BrowseCountIdiomCountsAreReadyTx(context.Context, pgx.Tx, string, string) (bool, error) {
	return s.browseIdiomReady, s.browseIdiomReadyErr
}

func (s *branchStoreStub) ConstructionRebuildVersionTx(context.Context, pgx.Tx, string, string) (int, bool, error) {
	return 0, false, s.constructionVersionErr
}

func (s *branchStoreStub) ListConstructionRebuildTargetsTx(context.Context, pgx.Tx, int) ([]persistence.ConstructionRebuildTarget, error) {
	return nil, s.constructionTargetsErr
}

func (s *branchStoreStub) LockClassicalGenerationTx(context.Context, pgx.Tx, string, string) error {
	return s.lockClassicalGenerationErr
}

func (s *branchStoreStub) LockClassicalPreparationTx(context.Context, pgx.Tx, string, string) error {
	return s.lockClassicalPreparationErr
}

func (s *branchStoreStub) CarryDecisionsOntoIdenticalTokensTx(context.Context, pgx.Tx, string, string, string, string, int64) error {
	return nil
}

func (s *branchStoreStub) SourceStructureDecisionCounts(context.Context, string, []string) ([]persistence.SourceStructureDecisionCount, error) {
	return nil, s.sourceDecisionCountsErr
}

func (s *branchStoreStub) SourceStructureAdoptionSource(context.Context, string, string) (persistence.SourceStructureAdoptionSource, error) {
	return s.sourceAdoptionSource, s.sourceAdoptionErr
}

// TestFailOrphanedAnalysisAttemptReportsEachFailure covers the no-op and both
// record failures of the orphaned-attempt path.
func TestFailOrphanedAnalysisAttemptReportsEachFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	boom := errors.New("database unavailable")

	t.Run("nothing to fail leaves the run alone", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{}}
		require.NoError(t, service.failOrphanedAnalysisAttempt(ctx, nil, "owner", "run", false))
	})
	t.Run("a failed run is reported", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{failAnalysisRunErr: boom}}
		require.ErrorIs(t, service.failOrphanedAnalysisAttempt(ctx, nil, "owner", "run", true), boom)
	})
	t.Run("failed attempts are reported", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{failOpenAttemptsErr: boom}}
		require.ErrorIs(t, service.failOrphanedAnalysisAttempt(ctx, nil, "owner", "run", true), boom)
	})
}

// TestPublicationLockHelpersReportStoreErrors covers each lock read's error
// branch.
func TestPublicationLockHelpersReportStoreErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	boom := errors.New("database unavailable")
	a := JobArgs{OwnerID: "owner", RunID: "run", SourceMaterialID: "source"}

	t.Run("the run lock", func(t *testing.T) {
		t.Parallel()
		_, _, err := lockPublicationRun(ctx, &branchStoreStub{lockRunForPublicationErr: boom}, nil, a, 1)
		require.ErrorIs(t, err, boom)
	})
	t.Run("the attempt lock", func(t *testing.T) {
		t.Parallel()
		_, _, err := lockPublicationRun(ctx, &branchStoreStub{lockAttemptForPublicationErr: boom}, nil, a, 1)
		require.ErrorIs(t, err, boom)
	})
}

// TestPublishEligibleAnalysisStopsBeforeWrites covers the read and
// not-eligible branches of publication.
func TestPublishEligibleAnalysisStopsBeforeWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	boom := errors.New("database unavailable")
	a := JobArgs{OwnerID: "owner", RunID: "run", SourceMaterialID: "source", Language: "de"}

	t.Run("an eligibility read failure is returned", func(t *testing.T) {
		t.Parallel()
		err := publishEligibleAnalysis(ctx, &branchStoreStub{eligibilityErr: boom}, &branchStoreStub{}, nil, a, "book", 0, nil)
		require.ErrorIs(t, err, boom)
	})
	t.Run("an ineligible run publishes nothing", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, publishEligibleAnalysis(ctx, &branchStoreStub{}, &branchStoreStub{}, nil, a, "book", 0, nil))
	})
	t.Run("a corpus read failure is returned", func(t *testing.T) {
		t.Parallel()
		err := publishEligibleAnalysis(ctx, &branchStoreStub{eligibility: true, publicationCorpusErr: boom}, &branchStoreStub{}, nil, a, "book", 0, nil)
		require.ErrorIs(t, err, boom)
	})
}

// TestPublishEligibleAnalysisReportsABrowseProjectionFailure covers the corpus
// projection write that follows a successful eligibility read.
func TestPublishEligibleAnalysisReportsABrowseProjectionFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := JobArgs{OwnerID: "owner", RunID: "run", SourceMaterialID: "source", Language: "de"}
	store := &branchStoreStub{eligibility: true}
	store.analysisStore = nil
	// A publication corpus read and decision carry-over succeed; the Browse
	// projection's transaction statement fails.
	err := publishEligibleAnalysis(ctx, store, &branchStoreStub{}, failingQueryTx{}, a, "book", 0, nil)
	require.Error(t, err)
}

// failingQueryTx fails every row read, so the first corpus projection read
// ends publication.
type failingQueryTx struct{ pgx.Tx }

func (failingQueryTx) QueryRow(context.Context, string, ...any) pgx.Row { return failingRow{} }

// failingRow returns the transaction's failure from Scan.
type failingRow struct{}

func (failingRow) Scan(...any) error { return errors.New("transaction unavailable") }

// TestPublishCompletedRunReportsTheOwnerLockFailure covers the first write of
// publication.
func TestPublishCompletedRunReportsTheOwnerLockFailure(t *testing.T) {
	t.Parallel()
	boom := errors.New("database unavailable")
	worker := &Worker{Clock: fixedTriggerClock, store: &branchStoreStub{lockOwnerErr: boom}}
	err := worker.publishCompletedRun(context.Background(), JobArgs{OwnerID: "owner", RunID: "run", SourceMaterialID: "source"}, 1)
	require.ErrorIs(t, err, boom)
}

// TestAnalysisUpdateCandidatesReportsStoreErrors covers the published-analysis
// read failure that ends the EPUB candidate scan.
func TestAnalysisUpdateCandidatesReportsStoreErrors(t *testing.T) {
	t.Parallel()
	boom := errors.New("database unavailable")
	service := &Service{
		store:        &branchStoreStub{listPublishedErr: boom},
		capabilities: analyzertest.CapabilityProvider{},
	}
	_, err := service.AnalysisUpdateCandidates(context.Background(), "owner", []string{uuid.NewString()})
	require.ErrorIs(t, err, boom)
}

// TestBrowseRebuildSchedulingReportsStoreErrors covers each reconciliation read
// and the current-run lookup.
func TestBrowseRebuildSchedulingReportsStoreErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	boom := errors.New("database unavailable")

	t.Run("the target list", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{listBrowseTargetsErr: boom}, client: fakeRiverClient{}}
		require.ErrorIs(t, service.EnqueueMissingBrowseCountRebuilds(ctx), boom)
	})
	t.Run("the current run", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{browseCurrentRunErr: boom}, client: fakeRiverClient{}}
		require.ErrorIs(t, service.EnqueueBrowseCountRebuild(ctx, "owner", "book"), boom)
	})
	t.Run("the Browse readiness", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{browseCurrentRun: "run", browseReadyErr: boom}, client: fakeRiverClient{}}
		require.ErrorIs(t, service.EnqueueBrowseCountRebuild(ctx, "owner", "book"), boom)
	})
	t.Run("the Idiom readiness", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{browseCurrentRun: "run", browseReady: true, browseIdiomReadyErr: boom}, client: fakeRiverClient{}}
		require.ErrorIs(t, service.EnqueueBrowseCountRebuild(ctx, "owner", "book"), boom)
	})
}

// TestBrowseRebuildWorkerReportsTheAnalysisRead covers the worker's first read
// failing before it builds anything.
func TestBrowseRebuildWorkerReportsTheAnalysisRead(t *testing.T) {
	t.Parallel()
	boom := errors.New("database unavailable")
	worker := &BrowseCountsRebuildWorker{clock: fixedTriggerClock, store: &browseCountWorkerStub{err: boom}}
	err := worker.Work(context.Background(), &river.Job[BrowseCountsRebuildArgs]{Args: BrowseCountsRebuildArgs{OwnerID: "owner", BookID: "book", RunID: "run"}})
	require.ErrorIs(t, err, boom)
}

// browseCountWorkerStub fails the analysis read and otherwise satisfies the
// worker's seam.
type browseCountWorkerStub struct {
	browseCountStore
	err error
}

func (s *browseCountWorkerStub) Begin(context.Context) (pgx.Tx, error) {
	return unitTx{}, nil
}

func (s *browseCountWorkerStub) LoadBrowseCountAnalysisTx(context.Context, pgx.Tx, string, string, string) (persistence.BrowseCountAnalysis, error) {
	return persistence.BrowseCountAnalysis{}, s.err
}

// TestConstructionRebuildReportsStoreErrors covers the worker's first read and
// the startup target list.
func TestConstructionRebuildReportsStoreErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	boom := errors.New("database unavailable")

	worker := &ConstructionRebuildWorker{store: &branchStoreStub{constructionVersionErr: boom}}
	require.ErrorIs(t, worker.Work(ctx, &river.Job[ConstructionRebuildArgs]{Args: ConstructionRebuildArgs{OwnerID: "owner", RunID: "run"}}), boom)

	service := &Service{store: &branchStoreStub{constructionTargetsErr: boom}, client: fakeRiverClient{}}
	require.ErrorIs(t, service.EnqueueMissingConstructionRebuilds(ctx), boom)
}

// TestClassicalSubmissionLocksReportErrors covers the generation and
// preparation lock failures.
func TestClassicalSubmissionLocksReportErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	boom := errors.New("database unavailable")

	t.Run("generation", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{lockClassicalGenerationErr: boom}, client: fakeRiverClient{}}
		_, err := service.insertClassicalGeneration(ctx, "owner", "book")
		require.ErrorIs(t, err, boom)
	})
	t.Run("preparation", func(t *testing.T) {
		t.Parallel()
		preparation := &preparationStoreStub{target: domain.ClassicalPreparationTarget{DefinitionRevision: 1}}
		service := &Service{
			pool: new(pgxpool.Pool), client: fakeRiverClient{}, classicalStore: preparation,
			store: &branchStoreStub{lockClassicalPreparationErr: boom},
		}
		_, err := service.SubmitClassicalPreparation(ctx, "owner", "book")
		require.ErrorIs(t, err, boom)
	})
}

// TestClassicalGenerationEligibilityErrorIsReturned covers the eligibility read
// that precedes the enqueue.
func TestClassicalGenerationEligibilityErrorIsReturned(t *testing.T) {
	t.Parallel()
	boom := errors.New("database unavailable")
	eligibility := &generationEligibilityStub{err: boom}
	_, err := enqueueClassicalGenerationTx(context.Background(), eligibility, nil, "owner", "book", "run")
	require.ErrorIs(t, err, boom)
}

// generationEligibilityStub reports the failure of the Reading-unit read.
type generationEligibilityStub struct{ err error }

func (s *generationEligibilityStub) ClassicalGenerationBookHasReadingUnitTx(context.Context, pgx.Tx, string, string) (bool, error) {
	return false, s.err
}

// TestSourceStructureReadErrors covers the decision-count and adoption-source
// reads' failures.
func TestSourceStructureReadErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	boom := errors.New("database unavailable")

	t.Run("decision counts", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{sourceDecisionCountsErr: boom}}
		_, err := service.attachStructureDecisionCounts(ctx, "owner", map[string]domain.SourceStructureUpdateCandidate{"source": {}}, []string{"source"})
		require.ErrorIs(t, err, boom)
	})
	t.Run("no store", func(t *testing.T) {
		t.Parallel()
		_, err := (&Service{}).loadAdoptionSource(ctx, "owner", "source")
		require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})
	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{sourceAdoptionErr: persistence.ErrNotFound}}
		_, err := service.loadAdoptionSource(ctx, "owner", "source")
		require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)
	})
	t.Run("read failure", func(t *testing.T) {
		t.Parallel()
		service := &Service{store: &branchStoreStub{sourceAdoptionErr: boom}}
		_, err := service.loadAdoptionSource(ctx, "owner", "source")
		require.ErrorIs(t, err, boom)
	})
}

// TestSnapshotLoadersReportStoreErrors covers the unit-read failures that end
// each snapshot load.
func TestSnapshotLoadersReportStoreErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	boom := errors.New("database unavailable")
	store := &snapshotLoaderStub{err: boom}

	_, err := loadSnapshotUnits(ctx, store, "owner", "source", "revision", "snapshot")
	require.ErrorIs(t, err, boom)
	_, err = loadSnapshotUnitsTx(ctx, store, nil, "owner", "source", "revision", "snapshot")
	require.ErrorIs(t, err, boom)
	_, err = loadSnapshotUnitsForSelection(ctx, store, "owner", "source", "revision", "snapshot")
	require.ErrorIs(t, err, boom)
}

// snapshotLoaderStub fails every unit read.
type snapshotLoaderStub struct {
	snapshotRunStore
	err error
}

func (s *snapshotLoaderStub) ListSnapshotUnits(context.Context, string, string, string, string) ([]persistence.SnapshotUnit, error) {
	return nil, s.err
}

func (s *snapshotLoaderStub) ListSnapshotUnitsTx(context.Context, pgx.Tx, string, string, string, string) ([]persistence.SnapshotUnit, error) {
	return nil, s.err
}

func (s *snapshotLoaderStub) SnapshotHasGutenbergHeader(context.Context, string, string, string, string) (bool, error) {
	return false, s.err
}

// TestPersistNormalizedCorpusReportsEachFailure covers every store write and
// validation step of the corpus writer.
func TestPersistNormalizedCorpusReportsEachFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	boom := errors.New("database unavailable")

	validToken := analyzer.Token{Dependency: "root", Head: 0}
	validSentence := analyzer.Sentence{Tokens: []analyzer.Token{validToken}}
	target := persistence.CorpusWriteTarget{OwnerID: "owner", AnalysisRunID: "run", CorpusID: "corpus", Language: "de"}

	tests := []struct {
		name   string
		store  *corpusWriteStub
		result analyzer.Result
	}{
		{"sentences", &corpusWriteStub{sentencesErr: boom}, analyzer.Result{Sentences: []analyzer.Sentence{validSentence}}},
		{"unprinted nodes", &corpusWriteStub{unprintedErr: boom}, analyzer.Result{Sentences: []analyzer.Sentence{validSentence}}},
		{"tokens", &corpusWriteStub{tokensErr: boom}, analyzer.Result{Sentences: []analyzer.Sentence{validSentence}}},
		{"multiword tokens", &corpusWriteStub{multiwordErr: boom}, analyzer.Result{Sentences: []analyzer.Sentence{validSentence}}},
		{"named entities", &corpusWriteStub{entitiesErr: boom}, analyzer.Result{Sentences: []analyzer.Sentence{validSentence}}},
		{"statistics", &corpusWriteStub{statisticsErr: boom}, analyzer.Result{Sentences: []analyzer.Sentence{validSentence}}},
		{"invalid unprinted node", &corpusWriteStub{}, analyzer.Result{Sentences: []analyzer.Sentence{{Tokens: []analyzer.Token{validToken}, UnprintedNodes: []analyzer.UnprintedSyntaxNode{{Dependency: "root"}}}}}},
		{"invalid Multiword token", &corpusWriteStub{}, analyzer.Result{Sentences: []analyzer.Sentence{{Tokens: []analyzer.Token{validToken}, MultiwordTokens: []analyzer.MultiwordToken{{FirstWord: 0, LastWord: 0}}}}}},
		{"invalid Named entity", &corpusWriteStub{}, analyzer.Result{Sentences: []analyzer.Sentence{{Tokens: []analyzer.Token{validToken}, Entities: []analyzer.NamedEntity{{Type: "bogus"}}}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Error(t, persistNormalizedCorpus(ctx, tc.store, nil, target, tc.result))
		})
	}
}

// corpusWriteStub fails the write a test names and accepts the others.
type corpusWriteStub struct {
	corpusWriteStore
	sentencesErr  error
	unprintedErr  error
	tokensErr     error
	multiwordErr  error
	entitiesErr   error
	statisticsErr error
}

func (s *corpusWriteStub) InsertCorpusSentencesTx(context.Context, pgx.Tx, persistence.CorpusWriteTarget, []analyzer.Sentence) error {
	return s.sentencesErr
}

func (s *corpusWriteStub) InsertCorpusUnprintedNodesTx(context.Context, pgx.Tx, persistence.CorpusWriteTarget, []analyzer.Sentence) error {
	return s.unprintedErr
}

func (s *corpusWriteStub) InsertCorpusTokensTx(context.Context, pgx.Tx, persistence.CorpusWriteTarget, []analyzer.Sentence) error {
	return s.tokensErr
}

func (s *corpusWriteStub) InsertCorpusMultiwordTokensTx(context.Context, pgx.Tx, persistence.CorpusWriteTarget, []analyzer.Sentence) error {
	return s.multiwordErr
}

func (s *corpusWriteStub) InsertCorpusNamedEntitiesTx(context.Context, pgx.Tx, persistence.CorpusWriteTarget, []analyzer.Sentence) error {
	return s.entitiesErr
}

func (s *corpusWriteStub) RefreshCorpusStatisticsTx(context.Context, pgx.Tx) error {
	return s.statisticsErr
}
