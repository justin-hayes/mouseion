package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func german(lemma, upos string) domain.SnapshotIdentity {
	return domain.SnapshotIdentity{Language: Language, CanonicalLemma: lemma, UPOS: upos}
}

// defaultVocabulary is a small analysis a seeded Book carries.
var defaultVocabulary = []domain.SnapshotIdentity{german("haus", "NOUN"), german("gehen", "VERB")}

// seedToRead seeds an analyzed To Read Book for the learner under test.
func seedToRead(t *testing.T, h Harness, vocabulary []domain.SnapshotIdentity) string {
	t.Helper()
	return h.Seeds().SeedBook(t, h.Seeds().Owner(), BookSeed{Vocabulary: vocabulary})
}

// requireCurrent asserts that the learner's current reading is bookID.
func requireCurrent(t *testing.T, h Harness, bookID string) {
	t.Helper()
	current, err := h.Store().GetCurrentReadingAcrossLanguages(h.Seeds().Owner())
	require.NoError(t, err)
	assert.Equal(t, bookID, current.BookID)
}

// requireNoCurrent asserts that the learner has no Current reading.
func requireNoCurrent(t *testing.T, h Harness) {
	t.Helper()
	current, err := h.Store().GetCurrentReadingAcrossLanguages(h.Seeds().Owner())
	require.NoError(t, err)
	assert.Empty(t, current.BookID)
}

func lifecycleScenarios() []Scenario {
	return []Scenario{{
		Name: "a Device opening makes a Book Started and current, and a qualifying day keeps it current",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)

			assert.Equal(t, domain.MyBookBucketStarted, requireDetail(t, h, owner, bookID).WorkflowBucket())
			requireCurrent(t, h, bookID)

			recordReadingVisits(t, h, owner, device, kosyncDigest, at.Add(time.Hour))
			requireCurrent(t, h, bookID)
		},
	}, {
		Name: "of two Books qualifying on one Reading day the one read later is current, whatever the Reading time",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			first, firstDevice := linkedReadingBook(t, h)
			second, secondDevice := linkedReadingBookDigest(t, h, otherKosyncDigest)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, firstDevice, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
			recordBookStatuses(t, h, owner, secondDevice, bookStatusBatchOf(otherKosyncDigest, bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)

			recordReadingVisitFor(t, h, owner, firstDevice, kosyncDigest, at.Add(time.Hour), 40*time.Minute)
			recordReadingVisitFor(t, h, owner, secondDevice, otherKosyncDigest, at.Add(3*time.Hour), 10*time.Minute)
			requireCurrent(t, h, second)

			recordReadingVisitFor(t, h, owner, firstDevice, kosyncDigest, at.Add(4*time.Hour), 6*time.Minute)
			requireCurrent(t, h, first)
		},
	}, {
		Name: "a brief look on a day a Book did not qualify does not displace a Book that qualified earlier today",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			_, firstDevice := linkedReadingBook(t, h)
			second, secondDevice := linkedReadingBookDigest(t, h, otherKosyncDigest)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, firstDevice, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
			recordBookStatuses(t, h, owner, secondDevice, bookStatusBatchOf(otherKosyncDigest, bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)

			recordReadingVisitFor(t, h, owner, firstDevice, kosyncDigest, at.Add(time.Hour), 10*time.Minute)
			recordReadingVisitFor(t, h, owner, secondDevice, otherKosyncDigest, at.Add(25*time.Hour), 10*time.Minute)
			recordReadingVisitFor(t, h, owner, firstDevice, kosyncDigest, at.Add(28*time.Hour), 2*time.Minute)

			requireCurrent(t, h, second)
		},
	}, {
		Name: "a Device Finished makes it Read, and the next Book becomes current",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			first, firstDevice := linkedReadingBook(t, h)
			second, secondDevice := linkedReadingBookDigest(t, h, otherKosyncDigest)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, firstDevice, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
			recordReadingVisits(t, h, owner, firstDevice, kosyncDigest, at.Add(time.Hour))
			later := at.Add(24 * time.Hour)
			recordBookStatuses(t, h, owner, secondDevice, bookStatusBatchOf(otherKosyncDigest, bookStatusReport(domain.BookStatusReading, "2026-01-16", later, false)), later)
			recordReadingVisits(t, h, owner, secondDevice, otherKosyncDigest, later.Add(time.Hour))
			requireCurrent(t, h, second)

			finished := later.Add(48 * time.Hour)
			recordBookStatuses(t, h, owner, secondDevice, bookStatusBatchOf(otherKosyncDigest, completeBookStatus("2026-01-18", finished, false)), finished)

			assert.Equal(t, domain.MyBookBucketRead, requireDetail(t, h, owner, second).WorkflowBucket())
			requireCurrent(t, h, first)
		},
	}, {
		Name: "Mark as reading after Finished makes it Started again",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, at, false)), at)
			require.Equal(t, domain.MyBookBucketRead, requireDetail(t, h, owner, bookID).WorkflowBucket())

			reread := at.Add(24 * time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, "2026-01-16", reread, false)), reread)

			assert.Equal(t, domain.MyBookBucketStarted, requireDetail(t, h, owner, bookID).WorkflowBucket())
		},
	}, {
		Name: "On hold moves it to On hold, and Reading takes it back to Started",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusAbandoned, bookStatusDate, at, false)), at)
			assert.Equal(t, domain.MyBookBucketOnHold, requireDetail(t, h, owner, bookID).WorkflowBucket())

			resumed := at.Add(time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, resumed, false)), resumed)
			assert.Equal(t, domain.MyBookBucketStarted, requireDetail(t, h, owner, bookID).WorkflowBucket())
		},
	}, {
		Name: "a Device opening on a second Device leaves a Finished Book Read",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			otherDevice := h.Kosync().SeedDevice(t, owner, bookStatusOtherDeviceName)
			confirmDocumentLink(t, h, owner, otherDevice, bookID, otherKosyncDigest, 0.6, positionEpoch)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, at, false)), at)

			deviceOpening := at.Add(time.Hour)
			recordBookStatuses(t, h, owner, otherDevice, bookStatusBatchOf(otherKosyncDigest, bookStatusReport(domain.BookStatusReading, bookStatusDate, deviceOpening, false)), deviceOpening)

			assert.Equal(t, domain.MyBookBucketRead, requireDetail(t, h, owner, bookID).WorkflowBucket(), "a Device opening never overrides another Device's Finished")
		},
	}, {
		Name: "Device reports never add a Book",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)

			_, err := h.BookState().GetBookDetail(owner, bookID)
			require.ErrorIs(t, err, domain.ErrNotFound, "a Device report restores no removed Book")
			requireNoCurrent(t, h)
		},
	}, {
		Name: "Mark as previously read applies only to To Read Books",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			toRead := seedToRead(t, h, defaultVocabulary)
			require.NoError(t, h.BookState().MarkBookPreviouslyRead(owner, toRead))
			assert.Equal(t, domain.MyBookBucketRead, requireDetail(t, h, owner, toRead).WorkflowBucket())

			started, device := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
			require.ErrorIs(t, h.BookState().MarkBookPreviouslyRead(owner, started), domain.ErrPreviouslyReadIneligible)
		},
	}}
}

// linkedReadingBookDigest seeds a To Read Book, links digest to it, and returns
// the Book and the Device that linked it.
func linkedReadingBookDigest(t *testing.T, h Harness, digest string) (string, string) {
	t.Helper()
	owner := h.Seeds().Owner()
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	bookID := seedBook(t, h, BookSeed{})
	confirmDocumentLink(t, h, owner, device, bookID, digest, 0.5, positionEpoch)
	return bookID, device
}

// recordReadingVisits records one qualifying Page visit of the digest for the
// Device, so the Book's run has a Reading day of five minutes or more.
func recordReadingVisits(t *testing.T, h Harness, owner, device, digest string, start time.Time) {
	t.Helper()
	recordReadingVisitFor(t, h, owner, device, digest, start, 6*time.Minute)
}

// recordReadingVisitFor records one Page visit of the digest lasting duration.
func recordReadingVisitFor(t *testing.T, h Harness, owner, device, digest string, start time.Time, qualifyingDuration time.Duration) {
	t.Helper()
	receipt, err := h.PageVisits().RecordPageVisits(owner, device, domain.PageVisitBatch{
		Documents: []domain.PageVisitDocument{{Digest: digest, Title: "Faust", Authors: "Goethe", Language: Language, Pages: 100}},
		Visits:    []domain.PageVisit{{Digest: digest, Page: 1, TotalPages: 100, Start: start, Duration: int(qualifyingDuration.Seconds())}},
	}, positionEpoch)
	require.NoError(t, err)
	require.Equal(t, 1, receipt.Accepted)
}
