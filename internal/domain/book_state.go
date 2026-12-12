package domain

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// BookStateGroup is what the learner can do about a Book, the grouping the
// Reading page, its filter and the header's attention count share
// (doc/design/redesign/HANDOFF.md, Book states). Every Book in Reading is in
// exactly one group.
type BookStateGroup string

const (
	// BookStateFine is a readable Book with nothing to do: only its Reading
	// status (Started, On hold, To Read, Read) is shown.
	BookStateFine BookStateGroup = "fine"
	// BookStateWait is a Book whose preparation is queued or running, or has
	// not started yet. It needs no action.
	BookStateWait BookStateGroup = "wait"
	// BookStateMaybeStuck is a job that disappeared, a result that could not
	// be published, or a job running longer than usual.
	BookStateMaybeStuck BookStateGroup = "maybe-stuck"
	// BookStateRetry is a failure a retry can fix.
	BookStateRetry BookStateGroup = "retry"
	// BookStateDeadEnd is a failure no retry fixes: only a new pushed file or a
	// resync from Calibre helps.
	BookStateDeadEnd BookStateGroup = "dead-end"
	// BookStateStopped is a cancelled analysis.
	BookStateStopped BookStateGroup = "stopped"
	// BookStateUnavailable is a Book that cannot be prepared and nothing in
	// Mouseion or Calibre fixes: the server no longer analyses its language, a
	// Classical source waits for a catalog update, or the Classical catalog
	// holds legacy rows. It is counted on its own and never needs action.
	BookStateUnavailable BookStateGroup = "unavailable"
	// BookStateUpdates is an optional later improvement: a better analysis, a
	// new main-text choice, or a withdrawn catalog text. It is counted on its
	// own and never needs action.
	BookStateUpdates BookStateGroup = "updates"
	// BookStateDegraded is a readable Book missing a decoration: its cover or
	// its coverage counts. It has no pill and no count.
	BookStateDegraded BookStateGroup = "degraded"
)

// NeedsAction reports the groups the learner must act on or nothing changes:
// Retry, Dead end, Stopped and Maybe stuck.
func (g BookStateGroup) NeedsAction() bool {
	switch g {
	case BookStateRetry, BookStateDeadEnd, BookStateStopped, BookStateMaybeStuck:
		return true
	case BookStateFine, BookStateWait, BookStateUnavailable, BookStateUpdates, BookStateDegraded:
	}
	return false
}

// Preparing reports the Wait group, the Books the Reading filter lists as
// Preparing.
func (g BookStateGroup) Preparing() bool { return g == BookStateWait }

// BookCondition is the one state within a group that picks a Book's words and
// its main action. It names the state without carrying prose or a raw code.
type BookCondition string

const (
	ConditionReadable BookCondition = "readable"

	// Degraded.
	ConditionCoverMissing        BookCondition = "cover-missing"
	ConditionCoverageUnavailable BookCondition = "coverage-unavailable"

	// Wait.
	ConditionQueued      BookCondition = "queued"
	ConditionRunning     BookCondition = "running"
	ConditionPublishing  BookCondition = "publishing"
	ConditionReanalysing BookCondition = "reanalysing"
	ConditionNotStarted  BookCondition = "not-started"

	// Maybe stuck.
	ConditionTakingLong        BookCondition = "taking-long"
	ConditionOrphaned          BookCondition = "orphaned"
	ConditionInterrupted       BookCondition = "interrupted"
	ConditionPublicationFailed BookCondition = "publication-failed"

	// Retry.
	ConditionDownloadFailed     BookCondition = "download-failed"
	ConditionAnalysisFailed     BookCondition = "analysis-failed"
	ConditionReanalysisFailed   BookCondition = "reanalysis-failed"
	ConditionContentUnavailable BookCondition = "content-unavailable"

	// Dead end.
	ConditionUnusableFile      BookCondition = "unusable-file"
	ConditionOversizeFile      BookCondition = "oversize-file"
	ConditionPushedFileMissing BookCondition = "pushed-file-missing"
	ConditionNotOnServer       BookCondition = "not-on-server"

	// Unavailable.
	ConditionLanguageUnsupported   BookCondition = "language-unsupported"
	ConditionAwaitingCatalogUpdate BookCondition = "awaiting-catalog-update"
	ConditionCatalogUnavailable    BookCondition = "catalog-unavailable"

	// Stopped.
	ConditionCancelled BookCondition = "cancelled"
	// ConditionReanalysisCancelled is a cancelled re-analysis over a published
	// analysis: Stopped, but the Book stays readable.
	ConditionReanalysisCancelled BookCondition = "reanalysis-cancelled"

	// Updates.
	ConditionAnalysisUpdate BookCondition = "analysis-update"
	ConditionMainTextUpdate BookCondition = "main-text-update"
	ConditionOutOfDate      BookCondition = "out-of-date"
	ConditionWithdrawn      BookCondition = "withdrawn"
)

// BookState is a Book's group and the condition within it.
type BookState struct {
	Group     BookStateGroup
	Condition BookCondition
}

// NeedsAction reports a state the learner must act on.
func (s BookState) NeedsAction() bool { return s.Group.NeedsAction() }

// ReadyLanguages is the set of languages the NLP service reports ready for
// dependency parsing, as Book-state classification reads it. A Book whose
// language is ready may retry a dependency-parsing failure instead of being
// Unavailable. The zero value and an empty set mean no language is ready.
type ReadyLanguages map[string]struct{}

// NewReadyLanguages builds the set from language codes, normalising each as
// analysis capability matching does.
func NewReadyLanguages(languages []string) ReadyLanguages {
	set := make(ReadyLanguages, len(languages))
	for _, language := range languages {
		if normalized := canonicalization.NormalizeLanguage(language); normalized != "" {
			set[normalized] = struct{}{}
		}
	}
	return set
}

// Has reports whether the language is in the set.
func (r ReadyLanguages) Has(language string) bool {
	_, ok := r[canonicalization.NormalizeLanguage(language)]
	return ok
}

// ClassifyBookState is the one mapping from a Book's evidence to its state
// group at now. It reads the Book's classification, its pending Library file,
// the update offers the caller annotated and the set of languages the NLP
// service reports ready for dependency parsing, so the Reading list, its
// counts and the header agree. The first applicable state wins, most basic
// first: a pushed file's preparation, acquisition and classical preparation, a
// job that may be stuck, then the analysis.
func ClassifyBookState(book MyBook, now time.Time, ready ReadyLanguages) BookState {
	classification := book.Classification()
	if acquisition, _ := book.PendingLibraryFileAcquisition(); acquisition.Applies() {
		return acquisitionState(acquisition.State, book.PendingLibraryFileJob(), now)
	}
	if book.WorkflowBucket() == MyBookBucketToRead && classification.Acquisition.Applies() {
		// A failed acquisition only presents on a Book the learner chose to
		// read; a stale row never presents on a Book with another bucket.
		return acquisitionState(classification.Acquisition.State, classification.Job, now)
	}
	if classification.Preparation.Applies() {
		return preparationState(book, classification.Preparation.State, classification.Job, now)
	}
	if book.Acquired == nil {
		if book.AwaitingPreparation() {
			return notStartedState(book)
		}
		return readableState(book, false)
	}
	return analysisState(book, classification, now, ready)
}

// jobState is a queued or running job's state at now: Maybe stuck once it is
// orphaned or running longer than usual, otherwise Wait.
func jobState(job ActiveJob, now time.Time) BookState {
	if job.Active() && job.Orphaned {
		return BookState{BookStateMaybeStuck, ConditionOrphaned}
	}
	if job.TakingLong(now) {
		return BookState{BookStateMaybeStuck, ConditionTakingLong}
	}
	if job.Running() {
		return BookState{BookStateWait, ConditionRunning}
	}
	return BookState{BookStateWait, ConditionQueued}
}

func acquisitionState(state AcquisitionState, job ActiveJob, now time.Time) BookState {
	switch state {
	case AcquisitionInProgress:
		return jobState(job, now)
	case AcquisitionFetchFailed, AcquisitionImportFailed:
		return BookState{BookStateRetry, ConditionDownloadFailed}
	case AcquisitionSourceFormatUnknown, AcquisitionSourceRefused:
		return BookState{BookStateDeadEnd, ConditionUnusableFile}
	case AcquisitionSourceOversize:
		return BookState{BookStateDeadEnd, ConditionOversizeFile}
	case AcquisitionLibraryFileMissing:
		return BookState{BookStateDeadEnd, ConditionPushedFileMissing}
	case AcquisitionEntryMissing:
		return BookState{BookStateDeadEnd, ConditionNotOnServer}
	case AcquisitionNone:
	}
	return BookState{BookStateFine, ConditionReadable}
}

func preparationState(book MyBook, state PreparationState, job ActiveJob, now time.Time) BookState {
	switch state {
	case PreparationQueued, PreparationRunning:
		return jobState(job, now)
	case PreparationFetchFailed:
		return BookState{BookStateRetry, ConditionDownloadFailed}
	case PreparationImportFailed:
		return BookState{BookStateRetry, ConditionAnalysisFailed}
	case PreparationSourceRefused:
		return BookState{BookStateUnavailable, ConditionAwaitingCatalogUpdate}
	case PreparationCatalogUnavailable:
		return BookState{BookStateUnavailable, ConditionCatalogUnavailable}
	case PreparationWithdrawn:
		return BookState{BookStateUpdates, ConditionWithdrawn}
	case PreparationCleared:
		return notStartedState(book)
	case PreparationNone:
	}
	return BookState{BookStateFine, ConditionReadable}
}

func analysisState(book MyBook, classification BookEvidenceClassification, now time.Time, ready ReadyLanguages) BookState {
	if classification.Job.MaybeStuck(now) {
		return jobState(classification.Job, now)
	}
	switch {
	case classification.PublicationFailed():
		return BookState{BookStateMaybeStuck, ConditionPublicationFailed}
	case classification.PublicationPending():
		return BookState{BookStateWait, ConditionPublishing}
	case classification.Phase == PhaseAnalyzing:
		return jobState(classification.Job, now)
	case classification.Phase == PhaseFailed:
		return failedAnalysisState(classification.FailureCode, book.Book.LanguageTag, ready)
	case classification.Phase == PhaseCancelled:
		return BookState{BookStateStopped, ConditionCancelled}
	case classification.Phase == PhaseStale:
		return BookState{BookStateUpdates, ConditionOutOfDate}
	case classification.Phase == PhaseNotAnalyzed:
		if classification.Evidence == BookUnavailable {
			// Content unavailable has no design of its own; it falls back to
			// "Couldn't prepare · Retry".
			return BookState{BookStateRetry, ConditionContentUnavailable}
		}
		return notStartedState(book)
	}
	if classification.ReAnalysisShadowed() {
		switch classification.Run {
		case RunQueued, RunRunning, RunPublicationPending:
			return BookState{BookStateWait, ConditionReanalysing}
		case RunFailed:
			return BookState{BookStateRetry, ConditionReanalysisFailed}
		case RunCancelled:
			// The published analysis stays readable, but the cancelled
			// re-analysis only runs again when the learner starts it.
			return BookState{BookStateStopped, ConditionReanalysisCancelled}
		case RunNone, RunPublicationFailed, RunCompleted:
		}
	}
	if classification.Update != AnalysisUpdateNone && book.Acquired.AnalysisUpdate != nil {
		return BookState{BookStateUpdates, ConditionAnalysisUpdate}
	}
	if book.AcceptsAnalysisChange() && book.Acquired.SourceStructureUpdate != nil {
		return BookState{BookStateUpdates, ConditionMainTextUpdate}
	}
	if classification.Withdrawn {
		// A readable Book whose Reading unit left the Classical catalog.
		return BookState{BookStateUpdates, ConditionWithdrawn}
	}
	return readableState(book, classification.Phase == PhaseAnalyzed)
}

// notStartedState is a Book with no preparation and no job. It waits to start
// unless it is Read: a finished Book, such as one read before Mouseion, needs
// no preparation.
func notStartedState(book MyBook) BookState {
	if book.WorkflowBucket() == MyBookBucketRead {
		return readableState(book, false)
	}
	return BookState{BookStateWait, ConditionNotStarted}
}

// failedAnalysisState splits a failed analysis by its recorded code: an
// interrupted run may be stuck, a language the service does not report ready
// for dependency parsing is Unavailable, and every other failure can be
// retried. A dependency-parsing failure in a language the service now reports
// ready is a retry: the retry admission accepts that language, so the
// learner's retry can succeed.
func failedAnalysisState(code BookPreparationCode, language string, ready ReadyLanguages) BookState {
	switch code {
	case BookPreparationCodeAnalysisInterrupted:
		return BookState{BookStateMaybeStuck, ConditionInterrupted}
	case BookPreparationCodeDependencyParsingUnavailable:
		if ready.Has(language) {
			return BookState{BookStateRetry, ConditionAnalysisFailed}
		}
		return BookState{BookStateUnavailable, ConditionLanguageUnsupported}
	case BookPreparationCodeNone, BookPreparationCodeCatalogEntryMissing,
		BookPreparationCodeSourceDownloadFailed, BookPreparationCodeSourcePinMismatch,
		BookPreparationCodeSourceOversize, BookPreparationCodeSourceLayerUnknown,
		BookPreparationCodeSourceFormatUnknown, BookPreparationCodeSourceAdapterRefused,
		BookPreparationCodeSourceReadFailed, BookPreparationCodeSourceMalformed,
		BookPreparationCodeSourceUnknownPOS, BookPreparationCodeInterpretationUnknown,
		BookPreparationCodeSentenceUnassigned, BookPreparationCodeSentenceAmbiguous,
		BookPreparationCodeCitationRangeEmpty, BookPreparationCodeOpeningMissing,
		BookPreparationCodeLibraryFileMissing, BookPreparationCodeEPUBImportFailed,
		BookPreparationCodeClassicalWithdrawn, BookPreparationCodeClassicalCatalogLegacyRows,
		BookPreparationCodeClassicalFailed, BookPreparationCodeClassicalGenerationMismatch,
		BookPreparationCodeClassicalGenerationFailed, BookPreparationCodeDefinitionWithdrawn,
		BookPreparationCodeAnalysisFailed:
	}
	return BookState{BookStateRetry, ConditionAnalysisFailed}
}

// readableState is a readable Book's state: Degraded while an analysed Book's
// coverage counts are not ready or its cover is missing, otherwise Fine.
func readableState(book MyBook, analysed bool) BookState {
	if analysed && book.CoverageTotalTokens <= 0 {
		return BookState{BookStateDegraded, ConditionCoverageUnavailable}
	}
	if book.Cover.State != BookCoverAvailable {
		return BookState{BookStateDegraded, ConditionCoverMissing}
	}
	return BookState{BookStateFine, ConditionReadable}
}

// BookStateCounts is how many of a learner's Books are in each group, for the
// attention summary, the Reading filter and the header.
type BookStateCounts struct {
	ByGroup map[BookStateGroup]int
	// NeedsAction is Retry, Dead end, Stopped and Maybe stuck together.
	NeedsAction int
	// Preparing is the Wait group.
	Preparing int
	// Unavailable is the Unavailable group, counted on its own.
	Unavailable int
	// Updates is the Updates group, counted on its own.
	Updates int
}

// CountBookStates classifies every Book at now and counts the groups.
func CountBookStates(books []MyBook, now time.Time, ready ReadyLanguages) BookStateCounts {
	counts := BookStateCounts{ByGroup: make(map[BookStateGroup]int)}
	for _, book := range books {
		counts.add(ClassifyBookState(book, now, ready))
	}
	return counts
}

func (c *BookStateCounts) add(state BookState) {
	c.ByGroup[state.Group]++
	if state.NeedsAction() {
		c.NeedsAction++
	}
	if state.Group.Preparing() {
		c.Preparing++
	}
	if state.Group == BookStateUnavailable {
		c.Unavailable++
	}
	if state.Group == BookStateUpdates {
		c.Updates++
	}
}
