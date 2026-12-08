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

// testPublicationFailed is a finished run whose publication failed before any
// result was published for the current content: its River work is gone.
var testPublicationFailed = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunPublicationPending, RunWorkGone: true}

// publicationBook is a To Read German Book with the given signals.
func publicationBook(signals domain.AnalysisSignals) domain.MyBook {
	source := domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "book", OwnerID: "owner", Language: "de", MediaType: "application/epub+zip", ContentRevisionID: "revision", ContentSnapshotID: "snapshot"}, AnalysisRunID: "run", Signals: signals}
	return domain.MyBook{Book: domain.Book{ID: "book", OwnerID: "owner", LanguageState: domain.LanguageChosen, LanguageTag: "de"}, ReadingBucket: domain.ReadingBucketToRead, Acquired: &source}
}

// TestPublicationPendingHasOnePresentationOnEverySurface checks the surfaces
// that present a finished run awaiting publication. None may read as not
// started, and none may offer a recovery action.
func TestPublicationPendingHasOnePresentationOnEverySurface(t *testing.T) {
	t.Parallel()
	book := publicationBook(testPending)
	assert.Equal(t, "Analysis in progress.", myBookMarginEvidence(book, time.Time{}))
	assert.Empty(t, myBookEvidenceRecovery(book))
	_, needs := myBookStatusLine(domain.ClassifyBookState(book, time.Time{}, nil))
	assert.False(t, needs, "a publication in progress needs no action")
}

// TestPublicationFailedIsItsOwnStateWithRetry checks that a finished run whose
// publication failed no longer reads as in progress: it says what failed,
// needs action, and offers the retry that publishes it again.
func TestPublicationFailedIsItsOwnStateWithRetry(t *testing.T) {
	t.Parallel()
	for name, signals := range map[string]domain.AnalysisSignals{
		"pending whose work is gone": testPublicationFailed,
		"settled signal":             {Content: domain.ContentCurrentEPUB, LatestRun: domain.RunPublicationFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			book := publicationBook(signals)
			assert.Equal(t, "Couldn't save analysis. The analysis finished but publishing it failed.", myBookMarginEvidence(book, time.Time{}))
			assert.Equal(t, "Retry analysis", myBookEvidenceRecovery(book))
			status, needs := myBookStatusLine(domain.ClassifyBookState(book, time.Time{}, nil))
			assert.True(t, needs)
			assert.Equal(t, "Couldn't save analysis.", status)

			var row bytes.Buffer
			require.NoError(t, MyBookRow("csrf", book, "", time.Time{}, nil, false, nil).Render(context.Background(), &row))
			assert.Contains(t, row.String(), `action="/reading/books/book/reanalyze"`)
			assert.Contains(t, row.String(), ">Retry analysis</button>")
		})
	}
}

func TestCurrentReadingHeroNamesAFailedPublication(t *testing.T) {
	t.Parallel()
	item := readingBookView{Book: domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "book", Language: "de", MediaType: "application/epub+zip", ContentRevisionID: "revision", ContentSnapshotID: "snapshot"}, Signals: testPublicationFailed}}
	status, ok := currentReadingHeroStatusFor(item)
	require.True(t, ok)
	assert.Equal(t, "Couldn't save analysis.", status.Label)
	assert.Equal(t, analysisPublicationFailedReason, status.Description)
}

func TestAnalysisReadyForReadingRequiresCompletedPublishedAnalysisAndCorpus(t *testing.T) {
	t.Parallel()
	ready := domain.SourceMaterialSummary{Source: domain.SourceMaterial{MediaType: "application/epub+zip", ContentRevisionID: "revision", ContentSnapshotID: "snapshot"}, AnalysisRunID: "run", CorpusID: "corpus", Signals: testAnalyzed}
	assert.True(t, analysisReadyForReading(ready))

	withoutCorpus := ready
	withoutCorpus.CorpusID = ""
	assert.False(t, analysisReadyForReading(withoutCorpus), "Reading needs the corpus for coverage")

	pending := ready
	pending.Signals = testPending
	assert.False(t, analysisReadyForReading(pending))

	stale := ready
	stale.Signals = testStale
	assert.False(t, analysisReadyForReading(stale))
}

// TestCancelledAnalysisNeedsActionAndStartsAgain checks that a cancelled
// analysis is no longer a quiet note: it needs action and offers Start again
// through the one retry route, on Reading, the Book page and the hero.
func TestCancelledAnalysisNeedsActionAndStartsAgain(t *testing.T) {
	t.Parallel()
	book := publicationBook(testCancelled)
	assert.Equal(t, "Analysis cancelled. Start it again when you want to read this book.", myBookMarginEvidence(book, time.Time{}))
	assert.Equal(t, "Start again", myBookEvidenceRecovery(book))
	status, needs := myBookStatusLine(domain.ClassifyBookState(book, time.Time{}, nil))
	assert.True(t, needs)
	assert.Equal(t, "Analysis stopped.", status)

	var detail bytes.Buffer
	require.NoError(t, BookDetailActions(book, domain.ClassifyBookState(book, time.Time{}, nil), "csrf", false, time.Time{}).Render(context.Background(), &detail))
	assert.Contains(t, detail.String(), ">Start again</button>")
	assert.Contains(t, detail.String(), `action="/reading/books/book/reanalyze"`)

	item := readingBookView{Book: *book.Acquired}
	hero, ok := currentReadingHeroStatusFor(item)
	require.True(t, ok)
	assert.Equal(t, "Analysis stopped.", hero.Label)
	assert.Equal(t, analysisStoppedReason, hero.Description)
}

// TestCurrentReadingHeroNamesAMaybeStuckAnalysis checks that the hero says an
// orphaned run stopped unexpectedly and a running analysis past its threshold
// takes longer than usual, each as a status that needs action.
func TestCurrentReadingHeroNamesAMaybeStuckAnalysis(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	source := domain.SourceMaterial{ID: "book", Language: "de", MediaType: "application/epub+zip", ContentRevisionID: "revision", ContentSnapshotID: "snapshot"}

	orphaned := readingBookView{Book: domain.SourceMaterialSummary{Source: source, Signals: domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunWorkGone: true}}, Now: now}
	status, ok := currentReadingHeroStatusFor(orphaned)
	require.True(t, ok)
	assert.Equal(t, "Analysis stopped unexpectedly.", status.Label)
	assert.Equal(t, bookJobOrphanedRunningReason, status.Description)

	long := readingBookView{Book: domain.SourceMaterialSummary{Source: source, Signals: domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, LatestRun: domain.RunRunning, RunSince: now.Add(-25 * time.Minute)}}, Now: now}
	status, ok = currentReadingHeroStatusFor(long)
	require.True(t, ok)
	assert.Equal(t, "Taking longer than usual.", status.Label)
	assert.Equal(t, "Usually takes about 10 minutes.", status.Description)

	running := long
	running.Book.Signals.RunSince = now.Add(-5 * time.Minute)
	_, ok = currentReadingHeroStatusFor(running)
	assert.False(t, ok, "a running analysis under its threshold needs no action")
}
