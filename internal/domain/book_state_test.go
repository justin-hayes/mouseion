package domain

import (
	"testing"
	"time"
)

var bookStateNow = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

// stateBook is a Book in Reading with a chosen language, a cover and ready
// coverage counts, so only the signals a case sets decide its state.
func stateBook(bucket ReadingBucket, signals *AnalysisSignals) MyBook {
	book := MyBook{
		Book:                Book{ID: "b", LanguageState: LanguageChosen, LanguageTag: "de"},
		Cover:               BookCover{State: BookCoverAvailable},
		ReadingBucket:       bucket,
		CoverageTotalTokens: 100,
	}
	if signals != nil {
		book.Acquired = &SourceMaterialSummary{Signals: *signals}
	}
	return book
}

func signalsFor(content ContentSignal, published PublishedAnalysisSignal, run LatestRunSignal) *AnalysisSignals {
	return &AnalysisSignals{Content: content, Published: published, LatestRun: run}
}

func TestClassifyBookStateCoversEveryDesignedState(t *testing.T) {
	t.Parallel()
	analysed := func() *AnalysisSignals { return signalsFor(ContentCurrentEPUB, PublishedCurrent, RunCompleted) }
	with := func(book MyBook, edit func(*MyBook)) MyBook {
		edit(&book)
		return book
	}
	acquisitionFailure := func(stage BookPreparationStage, code BookPreparationCode) MyBook {
		return with(stateBook(ReadingBucketToRead, nil), func(b *MyBook) {
			b.EPUBAcquisition = &EPUBAcquisitionStatus{Stage: stage, Code: code}
		})
	}
	classical := func(status *ClassicalPreparationStatus) MyBook {
		return with(stateBook(ReadingBucketToRead, nil), func(b *MyBook) {
			b.ReadingUnit = &BookReadingUnit{}
			b.ClassicalPreparation = status
		})
	}
	failedRun := func(code BookPreparationCode) MyBook {
		signals := signalsFor(ContentCurrentEPUB, PublishedNone, RunFailed)
		signals.FailureCode = code
		return stateBook(ReadingBucketToRead, signals)
	}
	running := func(since time.Duration, gone bool) MyBook {
		signals := signalsFor(ContentCurrentEPUB, PublishedNone, RunRunning)
		signals.RunSince = bookStateNow.Add(-since)
		signals.RunWorkGone = gone
		return stateBook(ReadingBucketToRead, signals)
	}

	tests := []struct {
		name string
		book MyBook
		want BookState
	}{
		// Fine: Reading status only.
		{"started", stateBook(ReadingBucketStarted, analysed()), BookState{BookStateFine, ConditionReadable}},
		{"to read", stateBook(ReadingBucketToRead, analysed()), BookState{BookStateFine, ConditionReadable}},
		{"on hold", stateBook(ReadingBucketOnHold, analysed()), BookState{BookStateFine, ConditionReadable}},
		{"finished", stateBook(ReadingBucketRead, analysed()), BookState{BookStateFine, ConditionReadable}},
		{"metadata-only finished Book", stateBook(ReadingBucketRead, nil), BookState{BookStateFine, ConditionReadable}},

		// Wait.
		{"analysis queued", stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunQueued)), BookState{BookStateWait, ConditionQueued}},
		{"analysis running", running(12*time.Minute, false), BookState{BookStateWait, ConditionRunning}},
		{"analysis running with an unknown start", stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunRunning)), BookState{BookStateWait, ConditionRunning}},
		{"queued for hours is still waiting", with(stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunQueued)), func(b *MyBook) { b.Acquired.Signals.RunSince = bookStateNow.Add(-5 * time.Hour) }), BookState{BookStateWait, ConditionQueued}},
		{"publication pending", stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunPublicationPending)), BookState{BookStateWait, ConditionPublishing}},
		{"re-analysis running", stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunRunning)), BookState{BookStateWait, ConditionReanalysing}},
		{"re-analysis awaiting publication", stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunPublicationPending)), BookState{BookStateWait, ConditionReanalysing}},
		{"not analysed yet", stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunNone)), BookState{BookStateWait, ConditionNotStarted}},
		{"acquisition running", with(stateBook(ReadingBucketToRead, nil), func(b *MyBook) {
			b.EPUBAcquisition = &EPUBAcquisitionStatus{State: JobLifecycleRunning, Since: bookStateNow.Add(-time.Minute)}
		}), BookState{BookStateWait, ConditionRunning}},
		{"acquisition queued", with(stateBook(ReadingBucketToRead, nil), func(b *MyBook) {
			b.EPUBAcquisition = &EPUBAcquisitionStatus{State: JobLifecycleQueued}
		}), BookState{BookStateWait, ConditionQueued}},
		{"pushed file preparing on a finished Book", with(stateBook(ReadingBucketRead, analysed()), func(b *MyBook) {
			b.HasPendingLibraryFile = true
			b.EPUBAcquisition = &EPUBAcquisitionStatus{State: JobLifecycleRunning}
		}), BookState{BookStateWait, ConditionRunning}},
		{"classical preparation running", classical(&ClassicalPreparationStatus{State: ClassicalPreparationRunning, Since: bookStateNow.Add(-time.Minute)}), BookState{BookStateWait, ConditionRunning}},
		{"classical preparation not started", classical(nil), BookState{BookStateWait, ConditionNotStarted}},
		{"classical preparation cleared by a newer revision", classical(&ClassicalPreparationStatus{Cleared: true}), BookState{BookStateWait, ConditionNotStarted}},
		{"a finished classical Book never prepared waits for nothing", with(classical(nil), func(b *MyBook) { b.ReadingBucket = ReadingBucketRead }), BookState{BookStateFine, ConditionReadable}},
		{"a finished Book not analysed waits for nothing", stateBook(ReadingBucketRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunNone)), BookState{BookStateFine, ConditionReadable}},

		// Maybe stuck.
		{"analysis running past its threshold", running(20*time.Minute, false), BookState{BookStateMaybeStuck, ConditionTakingLong}},
		{"re-analysis running past its threshold", with(stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunRunning)), func(b *MyBook) {
			b.Acquired.Signals.RunSince = bookStateNow.Add(-25 * time.Minute)
		}), BookState{BookStateMaybeStuck, ConditionTakingLong}},
		{"acquisition running past its threshold", with(stateBook(ReadingBucketToRead, nil), func(b *MyBook) {
			b.EPUBAcquisition = &EPUBAcquisitionStatus{State: JobLifecycleRunning, Since: bookStateNow.Add(-2 * time.Minute)}
		}), BookState{BookStateMaybeStuck, ConditionTakingLong}},
		{"classical preparation past its threshold", classical(&ClassicalPreparationStatus{State: ClassicalPreparationRunning, Since: bookStateNow.Add(-5 * time.Minute)}), BookState{BookStateMaybeStuck, ConditionTakingLong}},
		{"orphaned running job", running(40*time.Minute, true), BookState{BookStateMaybeStuck, ConditionOrphaned}},
		{"orphaned queued re-analysis", with(stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunQueued)), func(b *MyBook) {
			b.Acquired.Signals.RunWorkGone = true
		}), BookState{BookStateMaybeStuck, ConditionOrphaned}},
		{"analysis interrupted", failedRun(BookPreparationCodeAnalysisInterrupted), BookState{BookStateMaybeStuck, ConditionInterrupted}},
		{"publication failed", with(stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunPublicationPending)), func(b *MyBook) {
			b.Acquired.Signals.RunWorkGone = true
		}), BookState{BookStateMaybeStuck, ConditionPublicationFailed}},
		{"re-analysis publication failed beside the published analysis", with(stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunPublicationPending)), func(b *MyBook) {
			b.Acquired.Signals.RunWorkGone = true
		}), BookState{BookStateMaybeStuck, ConditionPublicationFailed}},

		// Retry.
		{"acquisition download failed", acquisitionFailure(BookPreparationStageFetch, BookPreparationCodeSourceDownloadFailed), BookState{BookStateRetry, ConditionDownloadFailed}},
		{"acquisition import failed", acquisitionFailure(BookPreparationStageImport, BookPreparationCodeEPUBImportFailed), BookState{BookStateRetry, ConditionDownloadFailed}},
		{"analysis failed", failedRun(BookPreparationCodeAnalysisFailed), BookState{BookStateRetry, ConditionAnalysisFailed}},
		{"analysis failed before codes were recorded", failedRun(BookPreparationCodeNone), BookState{BookStateRetry, ConditionAnalysisFailed}},
		{"classical preparation import failed", classical(&ClassicalPreparationStatus{Stage: BookPreparationStageImport, Code: BookPreparationCodeClassicalFailed}), BookState{BookStateRetry, ConditionAnalysisFailed}},
		{"classical download failed", classical(&ClassicalPreparationStatus{Stage: BookPreparationStageFetch, Code: BookPreparationCodeSourceDownloadFailed}), BookState{BookStateRetry, ConditionDownloadFailed}},
		{"re-analysis failed", stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunFailed)), BookState{BookStateRetry, ConditionReanalysisFailed}},
		{"content unavailable", stateBook(ReadingBucketToRead, signalsFor(ContentNoCurrentRevision, PublishedNone, RunNone)), BookState{BookStateRetry, ConditionContentUnavailable}},
		{"pushed file failed on a finished Book", with(stateBook(ReadingBucketRead, analysed()), func(b *MyBook) {
			b.HasPendingLibraryFile = true
			b.EPUBAcquisition = &EPUBAcquisitionStatus{Stage: BookPreparationStageImport, Code: BookPreparationCodeEPUBImportFailed}
		}), BookState{BookStateRetry, ConditionDownloadFailed}},

		// Dead end.
		{"format unknown", acquisitionFailure(BookPreparationStageSource, BookPreparationCodeSourceFormatUnknown), BookState{BookStateDeadEnd, ConditionUnusableFile}},
		{"source refused", acquisitionFailure(BookPreparationStageSource, BookPreparationCodeSourceAdapterRefused), BookState{BookStateDeadEnd, ConditionUnusableFile}},
		{"oversize", acquisitionFailure(BookPreparationStageSource, BookPreparationCodeSourceOversize), BookState{BookStateDeadEnd, ConditionOversizeFile}},
		{"pushed file missing", acquisitionFailure(BookPreparationStageFetch, BookPreparationCodeLibraryFileMissing), BookState{BookStateDeadEnd, ConditionPushedFileMissing}},
		{"legacy: not on the server", acquisitionFailure(BookPreparationStageEntry, BookPreparationCodeCatalogEntryMissing), BookState{BookStateDeadEnd, ConditionNotOnServer}},
		{"legacy: no Book language", with(stateBook(ReadingBucketToRead, analysed()), func(b *MyBook) { b.Book.LanguageState = LanguageUnknown }), BookState{BookStateDeadEnd, ConditionNoLanguage}},

		// Unavailable.
		{"dependency parsing unavailable", failedRun(BookPreparationCodeDependencyParsingUnavailable), BookState{BookStateUnavailable, ConditionLanguageUnsupported}},
		{"classical source refused", classical(&ClassicalPreparationStatus{Stage: BookPreparationStageSource, Code: BookPreparationCodeSourcePinMismatch}), BookState{BookStateUnavailable, ConditionAwaitingCatalogUpdate}},
		{"legacy: classical catalog unavailable", classical(&ClassicalPreparationStatus{Stage: BookPreparationStageCatalog, Code: BookPreparationCodeClassicalCatalogLegacyRows}), BookState{BookStateUnavailable, ConditionCatalogUnavailable}},

		// Stopped.
		{"analysis cancelled", stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunCancelled)), BookState{BookStateStopped, ConditionCancelled}},
		{"re-analysis cancelled over a published analysis", stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunCancelled)), BookState{BookStateStopped, ConditionReanalysisCancelled}},

		// Updates.
		{"analysis update available", with(stateBook(ReadingBucketStarted, analysed()), func(b *MyBook) {
			b.Acquired.AnalysisUpdate = &AnalysisUpdateCandidate{}
		}), BookState{BookStateUpdates, ConditionAnalysisUpdate}},
		{"main-text update", with(stateBook(ReadingBucketStarted, analysed()), func(b *MyBook) {
			b.Acquired.SourceStructureUpdate = &SourceStructureUpdateCandidate{}
		}), BookState{BookStateUpdates, ConditionMainTextUpdate}},
		{"main-text update is not offered on a finished Book", with(stateBook(ReadingBucketRead, analysed()), func(b *MyBook) {
			b.Acquired.SourceStructureUpdate = &SourceStructureUpdateCandidate{}
		}), BookState{BookStateFine, ConditionReadable}},
		{"analysis out of date", stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedStale, RunCompleted)), BookState{BookStateUpdates, ConditionOutOfDate}},
		{"withdrawn from the catalog", classical(&ClassicalPreparationStatus{Withdrawn: true}), BookState{BookStateUpdates, ConditionWithdrawn}},
		{"readable Book withdrawn from the catalog", with(stateBook(ReadingBucketStarted, analysed()), func(b *MyBook) {
			b.ReadingUnit = &BookReadingUnit{Withdrawn: true}
		}), BookState{BookStateUpdates, ConditionWithdrawn}},
		{"readable Book with a durable withdrawn status", with(stateBook(ReadingBucketStarted, analysed()), func(b *MyBook) {
			b.ReadingUnit = &BookReadingUnit{}
			b.ClassicalPreparation = &ClassicalPreparationStatus{Withdrawn: true}
		}), BookState{BookStateUpdates, ConditionWithdrawn}},
		{"failed re-analysis of a withdrawn Book still needs a retry", with(stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunFailed)), func(b *MyBook) {
			b.ReadingUnit = &BookReadingUnit{Withdrawn: true}
		}), BookState{BookStateRetry, ConditionReanalysisFailed}},

		// Degraded.
		{"cover pending", with(stateBook(ReadingBucketStarted, analysed()), func(b *MyBook) { b.Cover.State = BookCoverPending }), BookState{BookStateDegraded, ConditionCoverMissing}},
		{"no cover", with(stateBook(ReadingBucketToRead, analysed()), func(b *MyBook) { b.Cover.State = BookCoverNone }), BookState{BookStateDegraded, ConditionCoverMissing}},
		{"coverage unavailable", with(stateBook(ReadingBucketStarted, analysed()), func(b *MyBook) { b.CoverageTotalTokens = 0 }), BookState{BookStateDegraded, ConditionCoverageUnavailable}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ClassifyBookState(tt.book, bookStateNow, nil)
			if got != tt.want {
				t.Fatalf("ClassifyBookState = %+v, want %+v", got, tt.want)
			}
			if got.Group == BookStateUnavailable && got.NeedsAction() {
				t.Fatalf("Unavailable state %+v must not need action", got)
			}
		})
	}
}

func TestClassifyBookStateRetriesADependencyParsingFailureOnlyWhenItsLanguageIsReady(t *testing.T) {
	t.Parallel()
	failedRun := func(language string) MyBook {
		signals := signalsFor(ContentCurrentEPUB, PublishedNone, RunFailed)
		signals.FailureCode = BookPreparationCodeDependencyParsingUnavailable
		book := stateBook(ReadingBucketToRead, signals)
		book.Book.LanguageTag = language
		return book
	}
	tests := []struct {
		name  string
		book  MyBook
		ready ReadyLanguages
		want  BookState
	}{
		{"ready language retries", failedRun("de"), NewReadyLanguages([]string{"de"}), BookState{BookStateRetry, ConditionAnalysisFailed}},
		{"a ready language matched after normalisation retries", failedRun("de-DE"), NewReadyLanguages([]string{"de"}), BookState{BookStateRetry, ConditionAnalysisFailed}},
		{"another language is unavailable", failedRun("de"), NewReadyLanguages([]string{"fr"}), BookState{BookStateUnavailable, ConditionLanguageUnsupported}},
		{"an empty set is unavailable", failedRun("de"), NewReadyLanguages(nil), BookState{BookStateUnavailable, ConditionLanguageUnsupported}},
		{"a nil set is unavailable", failedRun("de"), nil, BookState{BookStateUnavailable, ConditionLanguageUnsupported}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ClassifyBookState(tt.book, bookStateNow, tt.ready); got != tt.want {
				t.Fatalf("ClassifyBookState = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestBookStateGroupNeedsActionIsRetryDeadEndStoppedAndMaybeStuck(t *testing.T) {
	t.Parallel()
	want := map[BookStateGroup]bool{
		BookStateFine: false, BookStateWait: false, BookStateMaybeStuck: true, BookStateRetry: true,
		BookStateDeadEnd: true, BookStateStopped: true, BookStateUnavailable: false, BookStateUpdates: false, BookStateDegraded: false,
	}
	for group, needs := range want {
		if group.NeedsAction() != needs {
			t.Errorf("%s.NeedsAction() = %v, want %v", group, !needs, needs)
		}
		if group.Preparing() != (group == BookStateWait) {
			t.Errorf("%s.Preparing() = %v", group, group.Preparing())
		}
	}
}

func TestCountBookStatesCountsUpdatesAndUnavailableApartFromNeedsAction(t *testing.T) {
	t.Parallel()
	update := stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunCompleted))
	update.Acquired.AnalysisUpdate = &AnalysisUpdateCandidate{}
	dependencyFailure := func(language string) MyBook {
		book := stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunFailed))
		book.Acquired.Signals.FailureCode = BookPreparationCodeDependencyParsingUnavailable
		book.Book.LanguageTag = language
		return book
	}
	deadEnd := stateBook(ReadingBucketToRead, nil)
	deadEnd.EPUBAcquisition = &EPUBAcquisitionStatus{Stage: BookPreparationStageSource, Code: BookPreparationCodeSourceFormatUnknown}
	books := []MyBook{
		stateBook(ReadingBucketStarted, signalsFor(ContentCurrentEPUB, PublishedCurrent, RunCompleted)),
		stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunFailed)),
		stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunCancelled)),
		stateBook(ReadingBucketToRead, signalsFor(ContentCurrentEPUB, PublishedNone, RunQueued)),
		update,
		dependencyFailure("de"),
		dependencyFailure("fr"),
		deadEnd,
	}
	counts := CountBookStates(books, bookStateNow, NewReadyLanguages([]string{"de"}))
	if counts.NeedsAction != 4 || counts.Preparing != 1 || counts.Unavailable != 1 || counts.Updates != 1 {
		t.Fatalf("counts = %+v, want 4 needing action, 1 preparing, 1 unavailable, 1 update", counts)
	}
	if counts.ByGroup[BookStateRetry] != 2 || counts.ByGroup[BookStateDeadEnd] != 1 || counts.ByGroup[BookStateStopped] != 1 || counts.ByGroup[BookStateFine] != 1 || counts.ByGroup[BookStateUnavailable] != 1 {
		t.Fatalf("by group = %v", counts.ByGroup)
	}
}
