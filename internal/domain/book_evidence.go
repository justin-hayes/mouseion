package domain

import "time"

// ContentSignal reports whether a Book has the acquired content that analysis
// and Reading need. Persistence derives it from the source row.
type ContentSignal string

const (
	ContentNotAcquired       ContentSignal = "not-acquired"
	ContentNoCurrentRevision ContentSignal = "no-current-revision"
	ContentNonEPUB           ContentSignal = "non-epub"
	ContentCurrentEPUB       ContentSignal = "current-epub"
	// ContentCurrentImported is a current imported classical source (a pinned
	// CoNLL-U annotation) rather than an EPUB. Like a current EPUB, it is the
	// acquired content analysis and Reading need, so it admits a Reading.
	ContentCurrentImported ContentSignal = "current-imported"
)

// IsCurrentContent reports whether the signal names acquired current content
// that analysis and Reading can use, whether it is an EPUB or an imported
// classical source.
func (c ContentSignal) IsCurrentContent() bool {
	return c == ContentCurrentEPUB || c == ContentCurrentImported
}

// PublishedAnalysisSignal reports the analysis published for the Book's current
// content, taken from the current-analysis identity.
type PublishedAnalysisSignal string

const (
	PublishedNone    PublishedAnalysisSignal = "none"
	PublishedCurrent PublishedAnalysisSignal = "current"
	PublishedStale   PublishedAnalysisSignal = "stale"
)

// LatestRunSignal is the state of the Book's most recent analysis run.
// Queued and running are kept apart because the lifecycle copy names them
// differently. A run that completed but did not publish is kept apart from a
// failed run because only the latter is presented as a failed analysis. A
// completed, unpublished run is publication-pending while River work for it
// is live and publication-failed once that work is gone.
type LatestRunSignal string

const (
	RunNone               LatestRunSignal = "none"
	RunQueued             LatestRunSignal = "queued"
	RunRunning            LatestRunSignal = "running"
	RunPublicationPending LatestRunSignal = "publication-pending"
	RunPublicationFailed  LatestRunSignal = "publication-failed"
	RunFailed             LatestRunSignal = "failed"
	RunCancelled          LatestRunSignal = "cancelled"
	RunCompleted          LatestRunSignal = "completed"
)

// AnalysisSignals is the typed input to ClassifyBookEvidence. The zero value
// describes a Book with no acquired content and no analysis.
type AnalysisSignals struct {
	Content   ContentSignal
	Published PublishedAnalysisSignal
	LatestRun LatestRunSignal
	// RunSince is when the latest run was queued, or when it started running.
	// It is zero when the run is not queued or running, or when persistence did
	// not read it.
	RunSince time.Time
	// RunWorkGone reports that no River job for the latest run is in a live
	// state (available, pending, running, retryable or scheduled): the job is
	// gone, finalized, or discarded. Persistence reads it for a queued,
	// running, or publication-pending run; the rule is the one the Jobs page
	// reconciles with. A publication-pending run whose work is gone is
	// classified as publication-failed.
	RunWorkGone bool
	// FailureCode is the stable analysis failure code recorded on the latest
	// run or its attempt. It is empty for a run that failed before codes were
	// recorded, and presentation falls back to a generic sentence.
	FailureCode BookPreparationCode
	// PipelineOutdated reports that the published analysis was produced under
	// an Analysis pipeline identity other than the current one. It never changes
	// the evidence state; it only feeds the Analysis update offer (ADR 0107).
	PipelineOutdated bool
	// ClassicalPreparation is the Book's durable preparation evidence. It
	// applies only while no analysis is in effect; classification ignores it
	// once a published analysis is what Reading uses.
	ClassicalPreparation *ClassicalPreparationStatus
	// EPUBAcquisition is the Book's durable EPUB acquisition failure. Like
	// ClassicalPreparation it applies only while no analysis is in effect.
	EPUBAcquisition *EPUBAcquisitionStatus
}

// SettledForUnchangedLibraryFile reports whether the Book's current content is
// an EPUB revision with the analysis published for it, and its latest run
// completed. A queued, running, failed or cancelled run leaves the Book
// unsettled. Only a settled Book compares a pushed file with its revision
// (ADR 0149 decision 3).
func (s AnalysisSignals) SettledForUnchangedLibraryFile() bool {
	return s.Content == ContentCurrentEPUB &&
		s.Published == PublishedCurrent &&
		s.LatestRun == RunCompleted
}

// PreparationState is the learner-facing state of a Book's classical
// preparation, derived from ClassicalPreparationStatus. It names the stage
// without carrying prose, a raw code, or source detail.
type PreparationState string

const (
	PreparationNone               PreparationState = ""
	PreparationQueued             PreparationState = "queued"
	PreparationRunning            PreparationState = "running"
	PreparationFetchFailed        PreparationState = "fetch-failed"
	PreparationImportFailed       PreparationState = "import-failed"
	PreparationSourceRefused      PreparationState = "source-refused"
	PreparationWithdrawn          PreparationState = "withdrawn"
	PreparationCatalogUnavailable PreparationState = "catalog-unavailable"
	PreparationCleared            PreparationState = "cleared"
)

// PreparationClassification is the Book's classical preparation state. It is
// empty when preparation does not apply, which includes every Book whose
// analysis is already in effect.
type PreparationClassification struct {
	State PreparationState
}

// Applies reports whether the classification presents a classical preparation
// state for the Book.
func (p PreparationClassification) Applies() bool {
	return p.State != PreparationNone
}

// InProgress reports preparation that is queued or running.
func (p PreparationClassification) InProgress() bool {
	return p.State == PreparationQueued || p.State == PreparationRunning
}

// AnalysisPhase is the Book's analysis status as My Books and Reading present
// it. Phase precedence is part of the classification: an in-progress run hides
// a stale or unpublished result, and a failed run hides a stale one. A current
// published analysis is not hidden by a newer queued, running, failed, or
// cancelled run; that run is secondary information.
type AnalysisPhase string

const (
	PhaseNotAnalyzed AnalysisPhase = "not-analyzed"
	PhaseAnalyzing   AnalysisPhase = "analyzing"
	PhaseFailed      AnalysisPhase = "failed"
	PhaseCancelled   AnalysisPhase = "cancelled"
	PhaseStale       AnalysisPhase = "stale"
	PhaseAnalyzed    AnalysisPhase = "analyzed"
)

// BookEvidenceRecovery names the one recovery action a Book offers.
type BookEvidenceRecovery string

const (
	RecoveryNone             BookEvidenceRecovery = "none"
	RecoveryRetryAcquisition BookEvidenceRecovery = "retry-acquisition"
	RecoveryRetryAnalysis    BookEvidenceRecovery = "retry-analysis"
	RecoveryRetryPreparation BookEvidenceRecovery = "retry-preparation"
	// RecoveryRestartAnalysis restarts an orphaned analysis run through the
	// same retry path.
	RecoveryRestartAnalysis BookEvidenceRecovery = "restart-analysis"
	// RecoveryStartAnalysisAgain starts a cancelled analysis again through the
	// same retry path. A cancellation is not an error, but the Book cannot be
	// read until its analysis runs.
	RecoveryStartAnalysisAgain BookEvidenceRecovery = "start-analysis-again"
)

// BookEvidenceClassification is the domain's reading of a Book's signals,
// Reading bucket, and language. Presentation reads these results rather than
// re-deriving them from signals.
type BookEvidenceClassification struct {
	Content  ContentSignal
	Evidence BookEvidenceState
	Phase    AnalysisPhase
	Run      LatestRunSignal
	// FailureCode is the stable code for a failed latest run. It is empty when
	// the run failed before codes were recorded.
	FailureCode BookPreparationCode
	Eligibility CurrentReadingEligibilityReason
	Recovery    BookEvidenceRecovery
	// Preparation is the classical preparation state while no analysis is in
	// effect. Presentation reads it instead of the raw preparation failure.
	Preparation PreparationClassification
	// Acquisition is the EPUB acquisition state while no analysis is in
	// effect. Presentation reads it instead of the raw failure.
	Acquisition AcquisitionClassification
	// Withdrawn reports that the Book's Reading unit is withdrawn from the
	// Classical catalog. Unlike Preparation it holds whether or not an
	// analysis is in effect: a readable Book can be withdrawn too.
	Withdrawn bool
	// Update is the Analysis update offer, which is independent of Evidence.
	Update AnalysisUpdateOffer
	// Job is the Book's queued or running job: its Classical preparation or
	// EPUB acquisition while that applies, otherwise its latest analysis run.
	Job ActiveJob
}

// PublicationPending reports a completed analysis run whose result is still
// being published and whose Book is not stale or failed.
func (c BookEvidenceClassification) PublicationPending() bool {
	return c.Run == RunPublicationPending &&
		(c.Phase == PhaseAnalyzing || c.Phase == PhaseNotAnalyzed)
}

// PublicationFailed reports a completed analysis run whose result was never
// published and whose River work is gone. An older published analysis that
// still matches the content stays in effect beside it. Retry publishes it
// again.
func (c BookEvidenceClassification) PublicationFailed() bool {
	return c.Run == RunPublicationFailed &&
		(c.Phase == PhaseNotAnalyzed || c.Phase == PhaseStale || c.Phase == PhaseAnalyzed)
}

// CompletedAnalysis reports a published analysis of the Book's current content
// whose latest run completed. Coverage statistics are a separate concern and
// are not part of the classification.
func (c BookEvidenceClassification) CompletedAnalysis() bool {
	return c.Evidence == BookAnalyzed && c.Run == RunCompleted
}

// RunFinished reports that the latest run reached its completed state, whether
// or not its result has been published.
func (c BookEvidenceClassification) RunFinished() bool {
	return c.Run == RunCompleted || c.Run == RunPublicationPending || c.Run == RunPublicationFailed
}

// ReAnalysisShadowed reports a newer analysis run that is queued, running,
// failed, cancelled, or awaiting or failing publication while the published
// analysis still matches the current content. The published analysis stays in
// effect; the run is secondary.
func (c BookEvidenceClassification) ReAnalysisShadowed() bool {
	return c.Phase == PhaseAnalyzed && newerRun(c.Run)
}

// AnalysisInEffect reports that the published analysis is what Reading and the
// chooser use: its latest run completed, or a newer run is shadowed by it.
func (c BookEvidenceClassification) AnalysisInEffect() bool {
	return analysisInEffect(c.Phase, c.Run)
}

// analysisInEffect is the shared phase-and-run test for a published analysis
// that Reading uses.
func analysisInEffect(phase AnalysisPhase, run LatestRunSignal) bool {
	return phase == PhaseAnalyzed && (run == RunCompleted || newerRun(run))
}

// newerRun reports the runs that a published analysis outlives while its
// content still matches. A newer run awaiting or failing publication is one of
// them: the older published analysis stays readable until the new one is
// published.
func newerRun(run LatestRunSignal) bool {
	switch run {
	case RunQueued, RunRunning, RunFailed, RunCancelled, RunPublicationPending, RunPublicationFailed:
		return true
	case RunNone, RunCompleted:
	}
	return false
}

// ClassifyBookEvidence is the single domain entry point for Analysis evidence,
// Current reading eligibility, and recovery. The To Read bucket and language
// affect only eligibility; a false toRead or an empty language is not To Read
// or chosen.
func ClassifyBookEvidence(signals AnalysisSignals, toRead bool, language string) BookEvidenceClassification {
	content := signals.Content
	if content == "" {
		content = ContentNotAcquired
	}
	signals.LatestRun = latestRun(signals)
	evidencePhase := analysisPhase(signals)
	phase := evidencePhase
	evidence := evidenceState(content, evidencePhase)
	recovery := recoveryAction(content, signals, evidencePhase)
	job := analysisJob(signals)
	preparation := classifyPreparation(signals.ClassicalPreparation)
	acquisition := classifyEPUBAcquisition(signals.EPUBAcquisition)
	withdrawn := preparation.classification.State == PreparationWithdrawn
	switch {
	case preparation.classification.Applies() && !analysisInEffect(evidencePhase, runOrNone(signals.LatestRun)):
		evidence = preparation.evidence
		phase = preparation.phase
		recovery = preparation.recovery
		job = preparation.job
	case acquisition.classification.Applies() && !analysisInEffect(evidencePhase, runOrNone(signals.LatestRun)):
		evidence = acquisition.evidence
		phase = acquisition.phase
		recovery = acquisition.recovery
		job = acquisition.job
	default:
		// A failure never applies beside an analysis in effect, and an empty
		// status never presents a preparation or acquisition state.
		preparation = preparationEvidence{}
		acquisition = acquisitionEvidence{}
	}
	return BookEvidenceClassification{
		Content:     content,
		Evidence:    evidence,
		Phase:       phase,
		Run:         runOrNone(signals.LatestRun),
		FailureCode: failureCodeForRun(signals.LatestRun, signals.FailureCode),
		Eligibility: eligibilityReason(content, signals, evidencePhase, toRead, language),
		Recovery:    recovery,
		Preparation: preparation.classification,
		Acquisition: acquisition.classification,
		Withdrawn:   withdrawn,
		Update:      analysisUpdateOffer(content, signals, toRead),
		Job:         job,
	}
}

// latestRun settles a publication-pending run whose River work is gone as
// publication-failed: nothing will publish it any more.
func latestRun(signals AnalysisSignals) LatestRunSignal {
	if signals.LatestRun == RunPublicationPending && signals.RunWorkGone {
		return RunPublicationFailed
	}
	return signals.LatestRun
}

// analysisJob is the latest analysis run while it is queued or running.
func analysisJob(signals AnalysisSignals) ActiveJob {
	switch signals.LatestRun {
	case RunQueued:
		return ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleQueued, Since: signals.RunSince, Orphaned: signals.RunWorkGone}
	case RunRunning:
		return ActiveJob{Kind: BookJobAnalysis, State: JobLifecycleRunning, Since: signals.RunSince, Orphaned: signals.RunWorkGone}
	case RunNone, RunPublicationPending, RunPublicationFailed, RunFailed, RunCancelled, RunCompleted:
	}
	return ActiveJob{}
}

// preparationEvidence is the classification fragment a preparation state
// contributes while no analysis is in effect.
type preparationEvidence struct {
	classification PreparationClassification
	evidence       BookEvidenceState
	phase          AnalysisPhase
	recovery       BookEvidenceRecovery
	job            ActiveJob
}

// classifyPreparation maps durable classical preparation evidence onto the
// evidence state, phase and one recovery action the learner sees. A nil or
// empty status classifies as no preparation.
func classifyPreparation(status *ClassicalPreparationStatus) preparationEvidence {
	if status == nil {
		return preparationEvidence{}
	}
	if status.Withdrawn {
		return preparationEvidence{PreparationClassification{State: PreparationWithdrawn}, BookUnavailable, PhaseFailed, RecoveryNone, ActiveJob{}}
	}
	switch status.State {
	case ClassicalPreparationQueued:
		return preparationEvidence{
			PreparationClassification{State: PreparationQueued},
			BookAcquiredUnassessed, PhaseAnalyzing, RecoveryNone,
			ActiveJob{Kind: BookJobClassicalPreparation, State: JobLifecycleQueued, Since: status.Since},
		}
	case ClassicalPreparationRunning:
		return preparationEvidence{
			PreparationClassification{State: PreparationRunning},
			BookAcquiredUnassessed, PhaseAnalyzing, RecoveryNone,
			ActiveJob{Kind: BookJobClassicalPreparation, State: JobLifecycleRunning, Since: status.Since},
		}
	case "":
	}
	switch status.Stage {
	case BookPreparationStageFetch:
		return preparationEvidence{PreparationClassification{State: PreparationFetchFailed}, BookUnavailable, PhaseNotAnalyzed, RecoveryRetryAcquisition, ActiveJob{}}
	case BookPreparationStageImport:
		return preparationEvidence{PreparationClassification{State: PreparationImportFailed}, BookAcquiredUnassessed, PhaseFailed, RecoveryRetryAnalysis, ActiveJob{}}
	case BookPreparationStageSource:
		return preparationEvidence{PreparationClassification{State: PreparationSourceRefused}, BookAcquiredUnassessed, PhaseFailed, RecoveryNone, ActiveJob{}}
	case BookPreparationStageWithdrawn:
		return preparationEvidence{PreparationClassification{State: PreparationWithdrawn}, BookUnavailable, PhaseFailed, RecoveryNone, ActiveJob{}}
	case BookPreparationStageCatalog:
		return preparationEvidence{PreparationClassification{State: PreparationCatalogUnavailable}, BookUnavailable, PhaseNotAnalyzed, RecoveryNone, ActiveJob{}}
	case BookPreparationStageNone, BookPreparationStageEntry, BookPreparationStageAnalysis,
		BookPreparationStageFinalize:
		// Not a Classical preparation failure stage.
	}
	if status.Cleared {
		return preparationEvidence{PreparationClassification{State: PreparationCleared}, BookAcquiredUnassessed, PhaseNotAnalyzed, RecoveryRetryPreparation, ActiveJob{}}
	}
	return preparationEvidence{}
}

func analysisPhase(signals AnalysisSignals) AnalysisPhase {
	if signals.Published == PublishedCurrent && newerRun(signals.LatestRun) {
		// The published analysis matches the current content, so a newer run
		// that is still queued or running, or that failed or was cancelled, is
		// secondary information rather than the Book's analysis phase.
		return PhaseAnalyzed
	}
	switch signals.LatestRun {
	case RunQueued, RunRunning:
		return PhaseAnalyzing
	case RunFailed:
		return PhaseFailed
	case RunCancelled:
		return PhaseCancelled
	case RunNone, RunPublicationPending, RunPublicationFailed, RunCompleted:
	}
	switch signals.Published {
	case PublishedStale:
		return PhaseStale
	case PublishedCurrent:
		return PhaseAnalyzed
	case PublishedNone:
	}
	if signals.LatestRun == RunPublicationPending {
		return PhaseAnalyzing
	}
	return PhaseNotAnalyzed
}

func evidenceState(content ContentSignal, phase AnalysisPhase) BookEvidenceState {
	switch content {
	case ContentNotAcquired:
		return BookNotAcquired
	case ContentNoCurrentRevision:
		return BookUnavailable
	case ContentNonEPUB, ContentCurrentEPUB, ContentCurrentImported:
	}
	switch phase {
	case PhaseStale:
		return BookStale
	case PhaseAnalyzed:
		return BookAnalyzed
	case PhaseNotAnalyzed, PhaseAnalyzing, PhaseFailed, PhaseCancelled:
		return BookAcquiredUnassessed
	}
	return BookAcquiredUnassessed
}

func eligibilityReason(content ContentSignal, signals AnalysisSignals, phase AnalysisPhase, toRead bool, language string) CurrentReadingEligibilityReason {
	switch {
	case !toRead:
		return CurrentReadingNotToRead
	case language == "":
		return CurrentReadingNoChosenLanguage
	case !content.IsCurrentContent():
		return CurrentReadingNeedsCurrentContent
	case phase == PhaseAnalyzed && (signals.LatestRun == RunCompleted || newerRun(signals.LatestRun)):
		return CurrentReadingEligible
	case phase == PhaseAnalyzing:
		return CurrentReadingAnalysisInProgress
	case signals.LatestRun == RunFailed:
		return CurrentReadingFailed
	case phase == PhaseCancelled:
		return CurrentReadingCancelled
	case phase == PhaseStale:
		return CurrentReadingStale
	default:
		return CurrentReadingNoCompletedAnalysis
	}
}

func recoveryAction(content ContentSignal, signals AnalysisSignals, phase AnalysisPhase) BookEvidenceRecovery {
	if content == ContentNotAcquired {
		return RecoveryNone
	}
	if analysisJob(signals).Orphaned {
		return RecoveryRestartAnalysis
	}
	if signals.LatestRun == RunPublicationFailed {
		return RecoveryRetryAnalysis
	}
	if signals.Published == PublishedCurrent && retryableRun(signals.LatestRun) {
		return RecoveryRetryAnalysis
	}
	switch phase {
	case PhaseFailed, PhaseStale:
		return RecoveryRetryAnalysis
	case PhaseCancelled:
		return RecoveryStartAnalysisAgain
	case PhaseNotAnalyzed, PhaseAnalyzing, PhaseAnalyzed:
	}
	if content == ContentNoCurrentRevision {
		return RecoveryRetryAcquisition
	}
	return RecoveryNone
}

// retryableRun reports a newer run whose failure or cancellation offers a retry
// while the published analysis stays in effect.
func retryableRun(run LatestRunSignal) bool {
	return run == RunFailed || run == RunCancelled
}

func runOrNone(run LatestRunSignal) LatestRunSignal {
	if run == "" {
		return RunNone
	}
	return run
}

// failureCodeForRun keeps a failure code only for a run that failed. A code
// projected from a completed run's finalization attempt belongs to that
// attempt, not to the Book's failed analysis.
func failureCodeForRun(run LatestRunSignal, code BookPreparationCode) BookPreparationCode {
	if run != RunFailed {
		return BookPreparationCodeNone
	}
	return code
}
