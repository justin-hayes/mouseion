package webapp

import (
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
)

// needsActionClock is the fixed now the needs-action table measures job
// running times to.
var needsActionClock = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func needsActionBook(signals domain.AnalysisSignals) domain.MyBook {
	return domain.MyBook{
		Book:          domain.Book{LanguageState: domain.LanguageChosen, LanguageTag: "de"},
		ReadingBucket: domain.ReadingBucketToRead,
		Acquired:      &domain.SourceMaterialSummary{Signals: signals},
	}
}

func TestMyBookStatusLineNamesEachStateWithAStatusLine(t *testing.T) {
	t.Parallel()
	failedAcquisition := needsActionBook(domain.AnalysisSignals{})
	failedAcquisition.Acquired = nil
	failedAcquisition.EPUBAcquisition = &domain.EPUBAcquisitionStatus{
		Stage: domain.BookPreparationStageFetch, Code: domain.BookPreparationCodeSourceDownloadFailed,
	}
	languageless := needsActionBook(testAnalyzed)
	languageless.Book.LanguageState = domain.LanguageUnknown
	outdated := needsActionBook(testAnalyzed)
	outdated.Acquired.Signals.PipelineOutdated = true
	outdated.Acquired.AnalysisUpdate = &domain.AnalysisUpdateCandidate{}
	mainText := needsActionBook(testAnalyzed)
	mainText.Acquired.SourceStructureUpdate = &domain.SourceStructureUpdateCandidate{}

	runningAcquisition := needsActionBook(domain.AnalysisSignals{})
	runningAcquisition.Acquired = nil
	runningAcquisition.EPUBAcquisition = &domain.EPUBAcquisitionStatus{State: domain.JobLifecycleRunning, Since: needsActionClock.Add(-2 * time.Minute)}

	withdrawnUnprepared := needsActionBook(domain.AnalysisSignals{})
	withdrawnUnprepared.Acquired = nil
	withdrawnUnprepared.ReadingUnit = &domain.BookReadingUnit{Withdrawn: true}
	withdrawnReadable := needsActionBook(testAnalyzed)
	withdrawnReadable.ReadingUnit = &domain.BookReadingUnit{Withdrawn: true}
	classicalFetchFailed := needsActionBook(domain.AnalysisSignals{})
	classicalFetchFailed.Acquired = nil
	classicalFetchFailed.ReadingUnit = &domain.BookReadingUnit{}
	classicalFetchFailed.ClassicalPreparation = &domain.ClassicalPreparationStatus{Stage: domain.BookPreparationStageFetch, Code: domain.BookPreparationCodeSourceDownloadFailed}
	classicalSourceRefused := needsActionBook(domain.AnalysisSignals{})
	classicalSourceRefused.Acquired = nil
	classicalSourceRefused.ReadingUnit = &domain.BookReadingUnit{}
	classicalSourceRefused.ClassicalPreparation = &domain.ClassicalPreparationStatus{Stage: domain.BookPreparationStageSource, Code: domain.BookPreparationCodeSourcePinMismatch}
	classicalCatalogUnavailable := needsActionBook(domain.AnalysisSignals{})
	classicalCatalogUnavailable.Acquired = nil
	classicalCatalogUnavailable.ReadingUnit = &domain.BookReadingUnit{}
	classicalCatalogUnavailable.ClassicalPreparation = &domain.ClassicalPreparationStatus{Stage: domain.BookPreparationStageCatalog, Code: domain.BookPreparationCodeClassicalCatalogLegacyRows}

	reanalysisFailed := needsActionBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunFailed})

	dependencyParsingUnavailable := needsActionBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedNone, LatestRun: domain.RunFailed, FailureCode: domain.BookPreparationCodeDependencyParsingUnavailable})
	dependencyParsingUnready := dependencyParsingUnavailable
	dependencyParsingUnready.Book.LanguageTag = "fr"
	ready := domain.NewReadyLanguages([]string{"de"})

	tests := []struct {
		name string
		book domain.MyBook
		want string
	}{
		{"analysis failed", needsActionBook(testFailed), "Analysis failed."},
		{"dependency parsing unavailable in a ready language", dependencyParsingUnavailable, "Analysis failed."},
		{"dependency parsing unavailable in an unready language", dependencyParsingUnready, bookLanguageUnsupportedMessage},
		{"classical source refused is unavailable", classicalSourceRefused, "Waiting for a catalog update."},
		{"classical catalog unavailable is unavailable", classicalCatalogUnavailable, "Classical catalog unavailable."},
		{"re-analysis failed over a current publication", reanalysisFailed, "Re-analysis failed."},
		{"analysis stale", needsActionBook(testStale), "Analysis out of date."},
		{"acquisition failed", failedAcquisition, "Acquisition failed."},
		{"missing Book language", languageless, "Choose a Book language."},
		{"analysis update pending", outdated, "Analysis update available."},
		{"main-text selection", mainText, "Main-text selection update available."},
		{"healthy analysed Book", needsActionBook(testAnalyzed), ""},
		{"analysis running is not action", needsActionBook(testRunning), ""},
		{"analysis cancelled", needsActionBook(testCancelled), "Analysis stopped."},
		{"re-analysis cancelled over a current publication is stopped", needsActionBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunCancelled}), "Analysis stopped."},
		{"publication failed beside a current publication", needsActionBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunPublicationPending, RunWorkGone: true}), "Couldn't save analysis."},
		{"withdrawn unprepared Book is an update", withdrawnUnprepared, "No longer in the Classical catalog."},
		{"withdrawn readable Book is an update", withdrawnReadable, "No longer in the Classical catalog."},
		{"classical download failed", classicalFetchFailed, "Acquisition failed."},
		{"publication failed", needsActionBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunPublicationPending, RunWorkGone: true}), "Couldn't save analysis."},
		{"orphaned run is maybe stuck", needsActionBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunWorkGone: true}), "Analysis stopped unexpectedly."},
		{"orphaned re-analysis over a current publication is maybe stuck", needsActionBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunQueued, RunWorkGone: true}), "Analysis stopped unexpectedly."},
		{"analysis running past its threshold is maybe stuck", needsActionBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunSince: needsActionClock.Add(-20 * time.Minute)}), "Taking longer than usual."},
		{"analysis running under its threshold is not action", needsActionBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunSince: needsActionClock.Add(-19 * time.Minute)}), ""},
		{"EPUB acquisition running past its threshold is maybe stuck", runningAcquisition, "Taking longer than usual."},
		{"metadata only Book", domain.MyBook{Book: domain.Book{LanguageState: domain.LanguageChosen, LanguageTag: "de"}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := myBookStatusLine(domain.ClassifyBookState(tt.book, needsActionClock, ready))
			assert.Equal(t, tt.want != "", ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestMyBooksFilterIsKeptInTheAddress(t *testing.T) {
	t.Parallel()
	request, ok := parseMyBooksBrowseRequest(&url.URL{RawQuery: "filter=preparing&q=faust"})
	assert.True(t, ok)
	assert.Equal(t, myBooksFilterPreparing, request.filter)
	assert.False(t, request.legacyNeeds)

	request, ok = parseMyBooksBrowseRequest(&url.URL{RawQuery: "needs=action&q=faust"})
	assert.True(t, ok)
	assert.Equal(t, myBooksFilterNeedsAction, request.filter, "the retired needs filter reads as Needs action")
	assert.True(t, request.legacyNeeds)

	_, ok = parseMyBooksBrowseRequest(&url.URL{RawQuery: "needs=bogus"})
	assert.False(t, ok, "an unknown needs value is not Reading")
	_, ok = parseMyBooksBrowseRequest(&url.URL{RawQuery: "filter=bogus"})
	assert.False(t, ok, "an unknown filter is not Reading")

	browse := MyBooksBrowseState{Filter: myBooksFilterNeedsAction, Query: "faust"}
	assert.Equal(t, "/reading?filter=needs-action&q=faust", myBooksResultsURL(browse))
	assert.Equal(t, "/reading?filter=needs-action", myBooksClearSearchURL(browse))
	assert.Equal(t, "/reading?filter=preparing&q=faust", myBooksFilterURL(browse, myBooksFilterPreparing))
	assert.Equal(t, "/reading?q=faust", myBooksFilterURL(browse, myBooksFilterAll))

	returned := myBooksReturnURL("/reading?needs=action&disposition=to_read")
	assert.Equal(t, "/reading?filter=needs-action", returned, "a retired needs return location keeps the current filter")
}
