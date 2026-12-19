package analysis

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	mouseionv1 "github.com/justin-hayes/mouseion/gen/go/mouseion/v1"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type finalizationRowClient struct {
	fakeRiverClient
	row *rivertype.JobRow
}

func (c finalizationRowClient) JobGet(context.Context, int64) (*rivertype.JobRow, error) {
	return c.row, nil
}

func TestResolveFinalizationAttemptUsesRiverJobOutcome(t *testing.T) {
	attempt := analysisRunAttempt{State: domain.JobLifecycleRunning, JobID: 7}

	t.Run("unreadable job leaves the attempt unchanged", func(t *testing.T) {
		service := &Service{client: fakeRiverClient{}}
		assert.Equal(t, attempt, service.resolveFinalizationAttempt(context.Background(), domain.JobLifecycleCompleted, attempt))
	})

	t.Run("discarded job fails the attempt with River's last error", func(t *testing.T) {
		service := &Service{client: finalizationRowClient{row: &rivertype.JobRow{State: rivertype.JobStateDiscarded, Errors: []rivertype.AttemptError{{Error: "worker terminated"}}}}}
		got := service.resolveFinalizationAttempt(context.Background(), domain.JobLifecycleCompleted, attempt)
		assert.Equal(t, domain.JobLifecycleFailed, got.State)
		assert.Equal(t, "worker terminated", got.Error)
	})

	t.Run("cancelled job cancels the attempt", func(t *testing.T) {
		service := &Service{client: finalizationRowClient{row: &rivertype.JobRow{State: rivertype.JobStateCancelled}}}
		got := service.resolveFinalizationAttempt(context.Background(), domain.JobLifecycleCompleted, attempt)
		assert.Equal(t, domain.JobLifecycleCancelled, got.State)
	})
}

func TestLogicalJobStateMapsRunState(t *testing.T) {
	tests := []struct {
		runState domain.JobLifecycleState
		want     domain.AnalysisJobState
	}{
		{runState: domain.JobLifecycleQueued, want: domain.AnalysisJobStateAvailable},
		{runState: domain.JobLifecycleRunning, want: domain.AnalysisJobStateRunning},
		{runState: domain.JobLifecycleCompleted, want: domain.AnalysisJobStateCompleted},
		{runState: domain.JobLifecycleCancelled, want: domain.AnalysisJobStateCancelled},
		{runState: domain.JobLifecycleFailed, want: domain.AnalysisJobStateDiscarded},
		{runState: domain.JobLifecycleState("unexpected"), want: domain.AnalysisJobStateAvailable},
	}
	for _, test := range tests {
		t.Run(string(test.runState), func(t *testing.T) {
			assert.Equal(t, test.want, logicalJobState(test.runState))
		})
	}
}

func TestRequireDependencyParsing(t *testing.T) {
	provider := analyzertest.CapabilityProvider{Value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{{
		Language: "de-DE", SupportedFeatures: []string{"tokenize", analyzer.FeatureDepparse}, Ready: true,
	}}}}

	t.Run("available dependency parsing is accepted", func(t *testing.T) {
		err := requireDependencyParsing(context.Background(), provider, "de")
		require.NoError(t, err)
	})

	t.Run("named entity recognition does not gate analysis", func(t *testing.T) {
		withNER := analyzertest.CapabilityProvider{Value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{{
			Language: "de", SupportedFeatures: []string{analyzer.FeatureDepparse, analyzer.FeatureNER}, Ready: true,
		}}}}
		require.NoError(t, requireDependencyParsing(context.Background(), withNER, "de"))
	})

	missing := analyzertest.CapabilityProvider{Value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{{
		Language: "de", SupportedFeatures: []string{"tokenize", "pos", "lemma"}, Ready: true,
	}}}}
	err := requireDependencyParsing(context.Background(), missing, "de")
	require.ErrorIs(t, err, ErrDependencyParsingUnavailable)
	assert.Contains(t, err.Error(), `language "de"`)
	assert.Equal(t, domain.BookPreparationCodeDependencyParsingUnavailable, analysisFailureCode(err))

	degraded := analyzertest.CapabilityProvider{Value: analyzer.Capabilities{
		Degraded:  true,
		Languages: []analyzer.LanguageCapability{{Language: "de", SupportedFeatures: []string{analyzer.FeatureDepparse}}},
	}}
	t.Run("degraded provider state still permits dependency parsing", func(t *testing.T) {
		err := requireDependencyParsing(context.Background(), degraded, "de")
		require.NoError(t, err)
	})

	outage := analyzertest.CapabilityProvider{Err: errors.New("NLP unavailable")}
	err = requireDependencyParsing(context.Background(), outage, "de")
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrDependencyParsingUnavailable)
	assert.Equal(t, domain.BookPreparationCodeAnalysisFailed, analysisFailureCode(err))
	assert.Equal(t, domain.BookPreparationCodeAnalysisFailed, analysisFailureCode(errors.New("stanza failed")))
}

func TestSnapshotAnalysisExcludesSpeakerLabelsFromStatisticsButKeepsEvidence(t *testing.T) {
	result := analyzer.Result{
		Language: "de",
		Sentences: []analyzer.Sentence{{
			Text: "Valentin fällt. Das Buch.",
			Tokens: []analyzer.Token{
				{Surface: "Valentin", CanonicalLemma: "Valentin", UPOS: "PROPN", Dependency: "nsubj", Location: analyzer.SourceLocation{SourceDocumentID: "unit", EndOffset: 8}},
				{Surface: "fällt", CanonicalLemma: "fallen", UPOS: "VERB", Dependency: "root", Location: analyzer.SourceLocation{SourceDocumentID: "unit", StartOffset: 9, EndOffset: 15}},
				{Surface: "Buch", CanonicalLemma: "Buch", UPOS: "NOUN", Dependency: "obl", Location: analyzer.SourceLocation{SourceDocumentID: "unit", StartOffset: 21, EndOffset: 25}},
			},
			Location: analyzer.SourceLocation{SourceDocumentID: "unit", EndOffset: 26},
		}},
		Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "test", AnalyzerVersion: "1"},
		NormalizationProfile: analyzer.NormalizationProfile{Name: "test", Version: "1"},
	}
	merge := snapshotChunkMerge{result: result, completed: 1}
	structure := domain.SnapshotStructure{Recorded: true, RoleSpans: []domain.UnitRoleSpan{{UnitID: "unit", Role: domain.SourceStructureRoleSpeaker, StartOffset: 0, EndOffset: 15}}}

	analyzed, err := merge.analysis(JobArgs{ContentHash: "hash", AnalyzerName: "test", AnalyzerVersion: "1", ConfigIdentity: "config"}, structure)
	require.NoError(t, err)
	assert.Equal(t, int64(1), analyzed.statistics.AnalyzableTokenCount, "the speaker label is not an analyzable token")
	assert.Equal(t, int64(1), analyzed.statistics.DistinctLemmaCount)
	assert.Len(t, analyzed.result.Sentences[0].Tokens, 3, "all analyzer evidence stays in the corpus")
	assert.Equal(t, "fallen", analyzed.result.Sentences[0].Tokens[1].CanonicalLemma)
}

// TestSnapshotChunkMergeUnionsNamedEntityLabels pins that a multi-chunk
// analysis records the whole model label set once, sorted and deduplicated,
// rather than only the first chunk's set.
func TestSnapshotChunkMergeUnionsNamedEntityLabels(t *testing.T) {
	var merge snapshotChunkMerge
	merge.merge(0, analyzer.Result{Analysis: analyzer.AnalysisProvenance{NamedEntityLabels: []string{"LOC", "PER"}}})
	merge.merge(1, analyzer.Result{Analysis: analyzer.AnalysisProvenance{NamedEntityLabels: []string{"ORG", "PER"}}})

	assert.Equal(t, []string{"LOC", "ORG", "PER"}, merge.result.Analysis.NamedEntityLabels)
}

func TestAggregateLemmasIsIdempotent(t *testing.T) {
	result := analyzer.Result{Language: "de", Sentences: []analyzer.Sentence{{Tokens: []analyzer.Token{{CanonicalLemma: "haus", UPOS: "NOUN", Morphology: map[string]string{"Number": "Sing"}}, {CanonicalLemma: "haus", UPOS: "NOUN", Morphology: map[string]string{"Number": "Sing"}}, {CanonicalLemma: "5", UPOS: "NOUN"}}}}}
	lemmas, err := aggregateLemmas("sha256:x", result)
	require.NoError(t, err)
	require.Len(t, lemmas, 1)
	assert.Equal(t, int64(2), lemmas[0].Frequency)
	assert.Equal(t, "sha256:x", lemmas[0].ContentHash)
}

func TestAggregateLemmasExcludesSeparableParticles(t *testing.T) {
	result := analyzer.Result{Language: "de", Sentences: []analyzer.Sentence{{Tokens: []analyzer.Token{
		{CanonicalLemma: "aufstehen", UPOS: "VERB", Dependency: "root"},
		{CanonicalLemma: "auf", UPOS: "ADV", Dependency: "compound:prt"},
	}}}}

	lemmas, err := aggregateLemmas("sha256:x", result)
	require.NoError(t, err)

	require.Len(t, lemmas, 1)
	assert.Equal(t, "aufstehen", lemmas[0].CanonicalLemma)
}

func TestAggregateLemmasExcludesRecoveredAdvmodParticles(t *testing.T) {
	corpus, err := analyzer.FromProto(&mouseionv1.NormalizedCorpus{
		SchemaVersion: "1.1.0",
		Language:      "de",
		Sentences: []*mouseionv1.Sentence{{
			Text: "Großmutter sieht fern.",
			Tokens: []*mouseionv1.Token{
				{Surface: "Großmutter", CanonicalLemma: "großmutter", Pos: "NOUN", Dependency: "nsubj", Head: 1},
				{Surface: "sieht", CanonicalLemma: "fernsehen", Pos: "VERB", Dependency: "root", Head: 1},
				{Surface: "fern", CanonicalLemma: "fern", Pos: "ADV", Dependency: "advmod", Head: 1},
			},
		}},
	})
	require.NoError(t, err)

	lemmas, err := aggregateLemmas("sha256:x", corpus)
	require.NoError(t, err)

	require.Len(t, lemmas, 2)
	got := []string{lemmas[0].CanonicalLemma, lemmas[1].CanonicalLemma}
	assert.ElementsMatch(t, []string{"fernsehen", "großmutter"}, got)
	assert.NotContains(t, got, "fern")
}

func TestOffsetResultLocations(t *testing.T) {
	result := analyzer.Result{Sentences: []analyzer.Sentence{{
		Location: analyzer.SourceLocation{StartOffset: 0, EndOffset: 8},
		Tokens:   []analyzer.Token{{Location: analyzer.SourceLocation{StartOffset: 1, EndOffset: 6}}},
	}}}

	offsetResultLocations(&result, 100_000)

	assert.Equal(t, analyzer.SourceLocation{StartOffset: 100_000, EndOffset: 100_008}, result.Sentences[0].Location)
	assert.Equal(t, analyzer.SourceLocation{StartOffset: 100_001, EndOffset: 100_006}, result.Sentences[0].Tokens[0].Location)
}

func TestNormalizedArtifactHashIncludesAnalysisIdentity(t *testing.T) {
	result := analyzer.Result{
		Language:      "de",
		SchemaVersion: "1.0.0",
		NormalizationProfile: analyzer.NormalizationProfile{
			Name: "german-standard-post-1996", Version: "4",
		},
		Analysis: analyzer.AnalysisProvenance{AnalyzerName: "stanza", AnalyzerVersion: "1.14.0"},
	}
	base := normalizedArtifactHash("sha256:source", "scope", "scope-identity", "mouseion-scoped-analyzer", "3", "selection-default-v1", result)

	changedProfile := result
	changedProfile.NormalizationProfile.Version = "3"
	assert.NotEqual(t, base, normalizedArtifactHash("sha256:source", "scope", "scope-identity", "mouseion-scoped-analyzer", "3", "selection-default-v1", changedProfile), "normalization profile version did not change artifact identity")
	assert.NotEqual(t, base, normalizedArtifactHash("sha256:source", "scope", "scope-identity", "mouseion-scoped-analyzer", "2", "selection-default-v1", result), "analyzer version did not change artifact identity")
	assert.NotEqual(t, base, normalizedArtifactHash("sha256:source", "scope", "scope-identity", "mouseion-scoped-analyzer", "3", "selection-default-v2", result), "configuration identity did not change artifact identity")
	assert.NotEqual(t, base, normalizedArtifactHash("sha256:source", "scope", "old-scope-identity", "mouseion-scoped-analyzer", "3", "selection-default-v1", result), "analysis identity did not change artifact identity")
}

func TestSnapshotAnalysisUsesDeclaredMainTextSelection(t *testing.T) {
	units := []snapshotUnit{
		{UnitID: "front", Order: 0, LandmarkTypes: []string{"titlepage"}},
		{UnitID: "main", Order: 1, LandmarkTypes: []string{"BODYMATTER"}},
		{UnitID: "back", Order: 2, LandmarkTypes: []string{"bibliography"}},
	}

	decision := identifyMainText(units)
	assert.Equal(t, mainTextConfigIdentity, snapshotConfigIdentityFor(decision))
	assert.Equal(t, []string{"main"}, decision.SelectedUnitIDs)
	assert.Equal(t, []string{"front", "back"}, decision.ExcludedUnitIDs)
	assert.Equal(t, []snapshotUnit{units[1]}, selectedSnapshotUnits(units, decision.SelectedUnitIDs))

	noOp := identifyMainText([]snapshotUnit{
		{UnitID: "first", Order: 0, LandmarkTypes: []string{"bodymatter"}},
		{UnitID: "second", Order: 1},
	})
	assert.Equal(t, snapshotConfigIdentity, snapshotConfigIdentityFor(noOp))
	assert.False(t, noOp.Applies)
}

func TestIdentifyMainTextCopiesConventionAncillaryFromSnapshotUnits(t *testing.T) {
	units := []snapshotUnit{
		{UnitID: "title", Order: 0, ConventionAncillary: true},
		{UnitID: "main", Order: 1},
	}
	decision := identifyMainText(units)
	assert.Equal(t, conventionConfigIdentity, snapshotConfigIdentityFor(decision))
	assert.Equal(t, []string{"main"}, decision.SelectedUnitIDs)
	assert.Equal(t, []string{"title"}, decision.ExcludedUnitIDs)
	assert.Equal(t, []string{"title"}, decision.Convention.ExcludedUnitIDs)
}

func TestCleanupCancelledAnalysisTreatsMissingLiveJobAsSuccess(t *testing.T) {
	cancelled := false
	err := cleanupCancelledAnalysis(context.Background(), "owner", "run", func(context.Context, string, string) (int64, error) {
		return 0, pgx.ErrNoRows
	}, func(context.Context, int64) (*rivertype.JobRow, error) {
		cancelled = true
		return &rivertype.JobRow{}, nil
	})

	require.NoError(t, err)
	assert.False(t, cancelled)
}

func TestCleanupCancelledAnalysisReportsPostCommitFailures(t *testing.T) {
	lookupErr := errors.New("River lookup unavailable")
	err := cleanupCancelledAnalysis(context.Background(), "owner", "run", func(context.Context, string, string) (int64, error) {
		return 0, lookupErr
	}, func(context.Context, int64) (*rivertype.JobRow, error) {
		return nil, errors.New("should not cancel")
	})
	require.ErrorIs(t, err, lookupErr)

	cancelErr := errors.New("River cancellation unavailable")
	err = cleanupCancelledAnalysis(context.Background(), "owner", "run", func(context.Context, string, string) (int64, error) {
		return 42, nil
	}, func(context.Context, int64) (*rivertype.JobRow, error) {
		return nil, cancelErr
	})
	require.ErrorIs(t, err, cancelErr)
}

// runStateStoreStub answers only the two run-state reads loadRunState makes;
// the embedded analysisStore satisfies the rest of the interface without use.
type runStateStoreStub struct {
	analysisStore
	stored persistence.AnalysisRunState
	locked string
}

func (s runStateStoreStub) AnalysisRunStateTx(context.Context, pgx.Tx, string, string) (persistence.AnalysisRunState, error) {
	return s.stored, nil
}

func (s runStateStoreStub) LockAnalysisRunStateTx(context.Context, pgx.Tx, string, string) (string, error) {
	return s.locked, nil
}

func TestLoadRunStateParsesLifecycle(t *testing.T) {
	t.Run("unlocked read parses the run and attempt state", func(t *testing.T) {
		service := &Service{store: runStateStoreStub{stored: persistence.AnalysisRunState{
			State:   "completed",
			Attempt: &persistence.AnalysisRunAttempt{State: "running"},
		}}}
		run, err := service.loadRunState(context.Background(), nil, "owner", "run", false)
		require.NoError(t, err)
		assert.Equal(t, domain.JobLifecycleCompleted, run.State)
		require.NotNil(t, run.Attempt)
		assert.Equal(t, domain.JobLifecycleRunning, run.Attempt.State)
	})

	t.Run("locked read parses the run state", func(t *testing.T) {
		service := &Service{store: runStateStoreStub{locked: "cancelled"}}
		run, err := service.loadRunState(context.Background(), nil, "owner", "run", true)
		require.NoError(t, err)
		assert.Equal(t, domain.JobLifecycleCancelled, run.State)
	})

	for name, store := range map[string]runStateStoreStub{
		"unknown run state":     {stored: persistence.AnalysisRunState{State: "interrupted"}},
		"unknown attempt state": {stored: persistence.AnalysisRunState{State: "running", Attempt: &persistence.AnalysisRunAttempt{State: "interrupted"}}},
		"unknown locked state":  {locked: "interrupted"},
	} {
		t.Run(name, func(t *testing.T) {
			service := &Service{store: store}
			_, err := service.loadRunState(context.Background(), nil, "owner", "run", store.locked != "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), `"interrupted"`)
		})
	}
}

// publicationRunLockStub answers only the two publication row locks with
// states the caller chooses; the embedded publicationStore satisfies the rest.
type publicationRunLockStub struct {
	publicationStore
	runState     string
	attemptState string
}

func (s publicationRunLockStub) LockAnalysisRunForPublicationTx(context.Context, pgx.Tx, string, string) (string, error) {
	return s.runState, nil
}

func (s publicationRunLockStub) LockAnalysisAttemptForPublicationTx(context.Context, pgx.Tx, string, int64) (string, bool, error) {
	return s.attemptState, true, nil
}

func TestLockPublicationRunRejectsUnknownStoredState(t *testing.T) {
	t.Parallel()
	a := JobArgs{OwnerID: "owner", RunID: "run"}
	for name, store := range map[string]publicationRunLockStub{
		"run":     {runState: "paused", attemptState: "running"},
		"attempt": {runState: "running", attemptState: "paused"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, err := lockPublicationRun(context.Background(), store, nil, a, 1)
			require.Error(t, err)
			assert.Contains(t, err.Error(), `"paused"`)
		})
	}
}

// attemptRunStateStub answers the two reads ensureAttemptTx makes before it
// would start a new attempt.
type attemptRunStateStub struct {
	analysisStore
	locked string
}

func (s attemptRunStateStub) LiveAttemptJobTx(context.Context, pgx.Tx, string, string) (int64, error) {
	return 0, pgx.ErrNoRows
}

func (s attemptRunStateStub) LockAnalysisRunStateTx(context.Context, pgx.Tx, string, string) (string, error) {
	return s.locked, nil
}

func TestEnsureAttemptTxRejectsAnUnknownRunState(t *testing.T) {
	t.Parallel()
	service := &Service{store: attemptRunStateStub{locked: "interrupted"}}
	_, err := service.ensureAttemptTx(context.Background(), nil, JobArgs{}, "run", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"interrupted"`)
}

// submissionMatchStub answers the one read submitExistingRun makes first.
type submissionMatchStub struct {
	analysisStore
	match persistence.AnalysisRunMatch
}

func (s submissionMatchStub) AnalysisRunForSubmissionTx(context.Context, pgx.Tx, string, persistence.NewAnalysisRun) (persistence.AnalysisRunMatch, error) {
	return s.match, nil
}

func TestSubmitExistingRunRejectsAnUnknownRunState(t *testing.T) {
	t.Parallel()
	service := &Service{store: submissionMatchStub{match: persistence.AnalysisRunMatch{Found: true, RunID: "run", State: "interrupted"}}}
	_, _, err := service.submitExistingRun(context.Background(), nil, "owner", JobArgs{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"interrupted"`)
}

// beginRunStoreStub answers beginSnapshotRun's two writes and its state read.
type beginRunStoreStub struct {
	snapshotWorkerStore
}

func (beginRunStoreStub) MarkAnalysisRunRunning(context.Context, string, string) error { return nil }

func (beginRunStoreStub) MarkAnalysisRunAttemptRunning(context.Context, string, int64) error {
	return nil
}

func (beginRunStoreStub) AnalysisRunState(context.Context, string, string) (string, error) {
	return "", errSnapshotStateRead
}

var errSnapshotStateRead = errors.New("snapshot state read failed")

func TestBeginSnapshotRunReportsAStateReadFailure(t *testing.T) {
	t.Parallel()
	worker := newWorker(beginRunStoreStub{}, fixedTriggerClock)
	_, err := worker.beginSnapshotRun(context.Background(), JobArgs{OwnerID: "owner", RunID: "run"}, 1)
	require.ErrorIs(t, err, errSnapshotStateRead)
}

// rollbackOnlyTx is a pgx.Tx whose only reachable method is Rollback; the
// snapshot-work test fails before it touches the transaction.
type rollbackOnlyTx struct {
	pgx.Tx
}

func (rollbackOnlyTx) Rollback(context.Context) error { return nil }

// snapshotLockStoreStub fails the run-state lock read persistSnapshotWork
// makes first.
type snapshotLockStoreStub struct {
	snapshotWorkerStore
}

func (snapshotLockStoreStub) Begin(context.Context) (pgx.Tx, error) {
	return rollbackOnlyTx{}, nil
}

func (snapshotLockStoreStub) LockAnalysisRunStateTx(context.Context, pgx.Tx, string, string) (string, error) {
	return "", errSnapshotStateRead
}

func TestPersistSnapshotWorkReportsAStateLockFailure(t *testing.T) {
	t.Parallel()
	worker := newWorker(snapshotLockStoreStub{}, fixedTriggerClock)
	_, err := worker.persistSnapshotWork(context.Background(), JobArgs{OwnerID: "owner", RunID: "run"}, snapshotPlan{}, snapshotAnalysis{})
	require.ErrorIs(t, err, errSnapshotStateRead)
}
