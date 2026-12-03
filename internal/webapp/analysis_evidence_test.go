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
	_, needs := myBookNeedsAction(book)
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
			status, needs := myBookNeedsAction(book)
			assert.True(t, needs)
			assert.Equal(t, "Couldn't save analysis.", status)

			var row bytes.Buffer
			require.NoError(t, MyBookRow("csrf", book, "", time.Time{}).Render(context.Background(), &row))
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
	status, needs := myBookNeedsAction(book)
	assert.True(t, needs)
	assert.Equal(t, "Analysis stopped.", status)

	var detail bytes.Buffer
	require.NoError(t, BookDetailActions(book, "csrf", false, time.Time{}).Render(context.Background(), &detail))
	assert.Contains(t, detail.String(), ">Start again</button>")
	assert.Contains(t, detail.String(), `action="/reading/books/book/reanalyze"`)

	item := readingBookView{Book: *book.Acquired}
	hero, ok := currentReadingHeroStatusFor(item)
	require.True(t, ok)
	assert.Equal(t, "Analysis stopped.", hero.Label)
	assert.Equal(t, analysisStoppedReason, hero.Description)
}
