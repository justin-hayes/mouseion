package storecontract

import (
	"cmp"
	"slices"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// BookStatusStore is the Book status surface under test: the reports the
// KOReader plugin sends, and the Reading completion a Finished report records
// for the linked Book.
type BookStatusStore interface {
	// RecordBookStatuses stores the batch's Book status reports under the
	// owner's Document digests on behalf of the Device and counts the new and
	// duplicate ones. A live Finished report for a linked Book in Reading
	// records a Device completion with Finish's effects; a Reading or On hold
	// report withdraws that Device's completion when it was observed after the
	// Finished report and within one day of its status date. A backfill Finished
	// report records one dated noon UTC on its status date, and only when the
	// Book has no completion on or after that date. A report is applied at most
	// once: one stored before its digest was linked applies when the digest
	// links, and a later link never replays it.
	RecordBookStatuses(owner, deviceID string, batch domain.BookStatusBatch, at time.Time) (domain.BookStatusReceipt, error)
}

const (
	// bookStatusDate is the status date the completion scenarios report.
	bookStatusDate = "2026-01-15"
	// bookStatusObserved is when the plugin saw the status change, within one
	// day of bookStatusDate.
	bookStatusObserved = "2026-01-15T18:00:00Z"
	// bookStatusOtherDeviceName is a second Device the withdrawal scenarios
	// report from.
	bookStatusOtherDeviceName = "Kobo Libra"
)

// bookStatusObservedAt is when the plugin saw the status change, within one day
// of bookStatusDate.
func bookStatusObservedAt(t *testing.T) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, bookStatusObserved)
	require.NoError(t, err)
	return at
}

// bookStatusReport is one report of the scenario digest.
func bookStatusReport(status domain.BookStatus, statusDate string, observedAt time.Time, backfill bool) domain.BookStatusReport {
	return domain.BookStatusReport{
		Digest: kosyncDigest, Status: status, StatusDate: statusDate,
		ObservedAt: observedAt, Backfill: backfill,
	}
}

// completeBookStatus is one Finished report of the scenario digest.
func completeBookStatus(statusDate string, observedAt time.Time, backfill bool) domain.BookStatusReport {
	return bookStatusReport(domain.BookStatusComplete, statusDate, observedAt, backfill)
}

// bookStatusBatch is one batch naming the scenario digest and carrying the
// reports.
func bookStatusBatch(reports ...domain.BookStatusReport) domain.BookStatusBatch {
	return bookStatusBatchOf(kosyncDigest, reports...)
}

// bookStatusBatchOf is one batch naming the digest and carrying the reports.
func bookStatusBatchOf(digest string, reports ...domain.BookStatusReport) domain.BookStatusBatch {
	for i := range reports {
		reports[i].Digest = digest
	}
	return domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: "Faust", Authors: "Goethe"}},
		Statuses:  reports,
	}
}

// recordBookStatuses sends the batch as the Device and fails on error.
func recordBookStatuses(t *testing.T, h Harness, owner, device string, batch domain.BookStatusBatch, at time.Time) domain.BookStatusReceipt {
	t.Helper()
	receipt, err := h.BookStatuses().RecordBookStatuses(owner, device, batch, at)
	require.NoError(t, err)
	return receipt
}

// linkedReadingBook seeds a To Read Book, links the scenario digest to it, and
// returns the Book and the Device that linked it.
func linkedReadingBook(t *testing.T, h Harness) (string, string) {
	t.Helper()
	owner := h.Seeds().Owner()
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	bookID := seedBook(t, h, BookSeed{})
	confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
	return bookID, device
}

func bookStatusScenarios() []Scenario {
	return []Scenario{{
		Name: "a Finished Book status records a Device completion and moves the Book to Read",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)

			receipt := recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)

			assert.Equal(t, domain.BookStatusReceipt{Accepted: 1}, receipt)
			detail := requireDetail(t, h, owner, bookID)
			t.Run("records the completion and the Device that reported it", func(t *testing.T) {
				require.Equal(t, 1, detail.CompletionCount)
				require.Equal(t, domain.BookDispositionInbox, detail.Disposition, "a Device completion clears To Read as Finish does")
				require.Equal(t, domain.ReadingCompletionDevice, detail.LatestCompletionSource)
				require.Equal(t, kosyncDeviceName, detail.LatestCompletionDeviceName)
				require.NotNil(t, detail.LatestCompletionAt)
				require.True(t, detail.LatestCompletionAt.Equal(observed), "completed at %v, want %v", detail.LatestCompletionAt, observed)
			})
			t.Run("makes the Book Read", func(t *testing.T) {
				require.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
			})
		},
	}, {
		Name: "a Finished Book status for the Current reading clears the role",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, observed, false)), observed)
			recordReadingVisits(t, h, owner, device, kosyncDigest, observed.Add(time.Hour))
			requireCurrent(t, h, bookID)

			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed.Add(2*time.Hour), false)), observed.Add(2*time.Hour))

			current, err := h.Store().GetCurrentReading(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, current.BookID)
			assert.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)
		},
	}, {
		Name: "a repeated Finished Book status records nothing",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)

			first := recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			require.Equal(t, domain.BookStatusReceipt{Accepted: 1}, first)
			same := recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			assert.Equal(t, domain.BookStatusReceipt{Duplicates: 1}, same, "the identical report is a duplicate")

			later := observed.Add(time.Hour)
			resent := recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, later, false)), later)
			assert.Equal(t, domain.BookStatusReceipt{Accepted: 1}, resent, "a resend with a new observed time is a new report")
			assert.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount, "an unchanged status records no second completion")

			edited := observed.Add(2 * time.Hour)
			reported := recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus("2026-01-16", edited, false)), edited)
			assert.Equal(t, domain.BookStatusReceipt{Accepted: 1}, reported, "an edited sidecar date is still the same Finished status")
			assert.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount, "a second Finished report records nothing while the latest was Finished")
		},
	}, {
		Name: "a Finished Book status for a Book not in Reading is unaffected",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			const identifier = "status-not-in-reading"
			bookID := seedBook(t, h, BookSeed{SourceIdentifier: identifier})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))

			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)

			restored, err := h.BookState().ResolveOrCreateBookForAcquisition(owner, identifier, Language, "Contract Book")
			require.NoError(t, err)
			require.Equal(t, bookID, restored)
			assert.Zero(t, requireDetail(t, h, owner, bookID).CompletionCount, "a Book outside Reading records nothing")
		},
	}, {
		Name: "a backfill Finished Book status records a completion at noon UTC on its status date",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)

			receipt := recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, true)), observed)

			assert.Equal(t, domain.BookStatusReceipt{Accepted: 1}, receipt)
			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 1, detail.CompletionCount)
			require.NotNil(t, detail.LatestCompletionAt)
			want := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
			assert.True(t, detail.LatestCompletionAt.Equal(want), "completed at %v, want %v", detail.LatestCompletionAt, want)
			assert.Equal(t, domain.BookDispositionInbox, detail.Disposition, "a backfill completion clears To Read as Finish does")
			assert.Equal(t, domain.ReadingCompletionDevice, detail.LatestCompletionSource)
			assert.Equal(t, kosyncDeviceName, detail.LatestCompletionDeviceName)
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
		},
	}, {
		Name: "a backfill Finished Book status is skipped when a completion exists on or after its date",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			require.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)

			later := observed.Add(time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, later, true)), later)

			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 1, detail.CompletionCount, "a completion on the status date blocks the backfill")
			require.NotNil(t, detail.LatestCompletionAt)
			assert.True(t, detail.LatestCompletionAt.Equal(observed), "the live completion stands, dated %v, want %v", detail.LatestCompletionAt, observed)
		},
	}, {
		Name: "a backfill Finished Book status applies when an older completion exists",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			early := time.Date(2026, time.January, 10, 18, 0, 0, 0, time.UTC)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus("2026-01-10", early, false)), early)
			require.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)

			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, true)), observed)

			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 2, detail.CompletionCount, "a backfill after an older completion is a reread and both remain")
			require.NotNil(t, detail.LatestCompletionAt)
			want := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
			assert.True(t, detail.LatestCompletionAt.Equal(want), "completed at %v, want %v", detail.LatestCompletionAt, want)
		},
	}, {
		Name: "a non-Finished backfill Book status records nothing",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)

			receipt := recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, observed, true)), observed)

			assert.Equal(t, domain.BookStatusReceipt{Accepted: 1}, receipt)
			detail := requireDetail(t, h, owner, bookID)
			assert.Zero(t, detail.CompletionCount)
			assert.Equal(t, domain.BookDispositionToRead, detail.Disposition)
		},
	}, {
		Name: "a backfill Finished Book status for an unlinked digest applies when the digest is linked",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			observed := bookStatusObservedAt(t)

			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, true)), observed)
			assert.Zero(t, requireDetail(t, h, owner, bookID).CompletionCount, "an unlinked digest records no completion")

			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)

			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 1, detail.CompletionCount)
			require.NotNil(t, detail.LatestCompletionAt)
			want := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
			assert.True(t, detail.LatestCompletionAt.Equal(want), "completed at %v, want %v", detail.LatestCompletionAt, want)
		},
	}, {
		Name: "several backfill reports stored before linking apply oldest status date first",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			observed := bookStatusObservedAt(t)
			// The later date is stored first, so applying them in storage order
			// would let its completion block the earlier report.
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus("2026-01-14", observed, true)), observed)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus("2026-01-12", observed, true)), observed)
			assert.Zero(t, requireDetail(t, h, owner, bookID).CompletionCount, "an unlinked digest records nothing")

			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)

			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 2, detail.CompletionCount)
			require.NotNil(t, detail.LatestCompletionAt)
			want := time.Date(2026, time.January, 14, 12, 0, 0, 0, time.UTC)
			assert.True(t, detail.LatestCompletionAt.Equal(want), "completed at %v, want %v", detail.LatestCompletionAt, want)
		},
	}, {
		Name: "a reread keeps the completion and finishing again adds a second one",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			require.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)

			// Going back to reading a month later is a reread, not a mistaken
			// tap: the first completion stays.
			reading := time.Date(2026, time.February, 13, 18, 0, 0, 0, time.UTC)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, "2026-02-13", reading, false)), reading)
			detail := requireDetail(t, h, owner, bookID)
			require.Equal(t, 1, detail.CompletionCount)
			require.NotNil(t, detail.LatestCompletionAt)
			require.True(t, detail.LatestCompletionAt.Equal(observed), "the first completion stands, dated %v, want %v", detail.LatestCompletionAt, observed)

			reread := reading.AddDate(0, 0, 1)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus("2026-02-14", reread, false)), reread)

			detail = requireDetail(t, h, owner, bookID)
			assert.Equal(t, 2, detail.CompletionCount, "a reread adds a second completion")
			require.NotNil(t, detail.LatestCompletionAt)
			assert.True(t, detail.LatestCompletionAt.Equal(reread), "the latest completion is the reread, dated %v, want %v", detail.LatestCompletionAt, reread)
		},
	}, {
		Name: "taking Finished back the next day withdraws the completion",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			require.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)

			// A status date one day after the Finished report is still a
			// mistaken tap, so the completion goes.
			reading := time.Date(2026, time.January, 16, 18, 0, 0, 0, time.UTC)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, "2026-01-16", reading, false)), reading)

			detail := requireDetail(t, h, owner, bookID)
			assert.Zero(t, detail.CompletionCount)
			assert.Equal(t, domain.BookDispositionToRead, detail.Disposition)
			assert.Equal(t, domain.MyBookBucketStarted, detail.WorkflowBucket(), "the Reading report is the latest reading event")
		},
	}, {
		Name: "relinking a Digest does not replay the reports it already applied",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, owner, device, bookID, otherKosyncDigest, 0.6, positionEpoch)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			require.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)

			// Another Digest of the same Book takes the completion back. The
			// Finished report is already applied, so relinking its Digest must
			// not record the completion again.
			reading := observed.Add(time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatchOf(otherKosyncDigest, bookStatusReport(domain.BookStatusReading, "2026-01-16", reading, false)), reading)
			require.Zero(t, requireDetail(t, h, owner, bookID).CompletionCount)

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest))
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.7, positionEpoch.Add(time.Hour))

			detail := requireDetail(t, h, owner, bookID)
			assert.Zero(t, detail.CompletionCount, "a report applied before the unlink is not applied again")
			assert.Equal(t, domain.BookDispositionToRead, detail.Disposition)
		},
	}, {
		Name: "a Book removed from Reading keeps its Device completion when a status is taken back",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			const identifier = "status-removed-from-reading"
			bookID := seedBook(t, h, BookSeed{SourceIdentifier: identifier})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			require.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))

			reading := observed.Add(time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, "2026-01-16", reading, false)), reading)

			restored, err := h.BookState().ResolveOrCreateBookForAcquisition(owner, identifier, Language, "Contract Book")
			require.NoError(t, err)
			require.Equal(t, bookID, restored)
			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 1, detail.CompletionCount, "a Book outside Reading records nothing, so its completion stays")
			assert.Equal(t, domain.ReadingCompletionDevice, detail.LatestCompletionSource)
			require.NotNil(t, detail.LatestCompletionAt)
			assert.True(t, detail.LatestCompletionAt.Equal(observed), "completed at %v, want %v", detail.LatestCompletionAt, observed)
		},
	}, {
		Name: "a Device completion leaves Study candidates and Boosts unchanged",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := boostBook(t, h, 3)
			h.Seeds().SeedCurrentReading(t, owner, Language, bookID)
			_, err := h.StudyBoosts().StartStudyBoost(owner, bookID, "", studyBoostDay)
			require.NoError(t, err)
			before, err := h.Study().ListStudyCandidates(owner, Language)
			require.NoError(t, err)

			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)

			after, err := h.Study().ListStudyCandidates(owner, Language)
			require.NoError(t, err)
			// The To Read occurrence counts follow the disposition, as Finish's
			// do; the candidate identities and their Corpus occurrences do not
			// change.
			assert.Equal(t, withoutToReadOccurrences(before), withoutToReadOccurrences(after))
			boosts, err := h.StudyBoosts().ListStudyBoostsForBook(owner, bookID)
			require.NoError(t, err)
			assert.Len(t, boosts, 1, "a Device completion leaves the Book's Boost running")
			assert.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)
		},
	}, {
		Name: "a Finished Book status noticed late dates the completion at noon UTC on its status date",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := time.Date(2026, time.January, 20, 9, 30, 0, 0, time.UTC)

			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)

			detail := requireDetail(t, h, owner, bookID)
			require.NotNil(t, detail.LatestCompletionAt)
			want := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
			assert.True(t, detail.LatestCompletionAt.Equal(want), "completed at %v, want %v", detail.LatestCompletionAt, want)
		},
	}, {
		Name: "marking the Book as reading withdraws the Device's completion and returns it to To Read",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			require.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)

			reading := observed.Add(time.Hour)
			receipt := recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, reading, false)), reading)

			assert.Equal(t, domain.BookStatusReceipt{Accepted: 1}, receipt)
			detail := requireDetail(t, h, owner, bookID)
			assert.Zero(t, detail.CompletionCount)
			assert.Nil(t, detail.LatestCompletionAt)
			assert.Empty(t, detail.LatestCompletionSource)
			assert.Equal(t, domain.BookDispositionToRead, detail.Disposition, "no completion left returns the stored disposition to To Read")
			assert.Equal(t, domain.MyBookBucketStarted, detail.WorkflowBucket(), "the Reading report is the latest reading event")
		},
	}, {
		Name: "a withdrawal leaves an earlier completion and the Book stays Read",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			require.NoError(t, h.BookState().MarkBookPreviouslyRead(owner, bookID))
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			require.Equal(t, 2, requireDetail(t, h, owner, bookID).CompletionCount)

			reading := observed.Add(time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, reading, false)), reading)

			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 1, detail.CompletionCount, "the Previously read completion stays")
			assert.Equal(t, domain.ReadingCompletionPreviouslyRead, detail.LatestCompletionSource)
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
		},
	}, {
		Name: "a withdrawal takes only its own Device's completion and leaves a manual one",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, _ := startReading(t, h, defaultVocabulary)
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, owner, bookStatusOtherDeviceName)
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			otherFinished := observed.Add(30 * time.Minute)
			recordBookStatuses(t, h, owner, otherDevice, bookStatusBatch(completeBookStatus(bookStatusDate, otherFinished, false)), otherFinished)
			// Finish records the manual completion on top of both Device ones.
			require.NoError(t, h.BookState().SetBookDisposition(owner, bookID, domain.BookDispositionToRead))
			_, err := h.Store().StartCurrentReading(owner, Language, bookID)
			require.NoError(t, err)
			_, err = h.Store().FinishCurrentReading(owner, Language)
			require.NoError(t, err)
			require.Equal(t, 3, requireDetail(t, h, owner, bookID).CompletionCount)

			// The other Device taking its own Finished back leaves this
			// Device's completion and the manual one.
			otherReading := observed.Add(time.Hour)
			recordBookStatuses(t, h, owner, otherDevice, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, otherReading, false)), otherReading)
			assert.Equal(t, 2, requireDetail(t, h, owner, bookID).CompletionCount, "another Device's report withdraws only its own completion")

			reading := observed.Add(2 * time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, reading, false)), reading)

			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 1, detail.CompletionCount, "the manual completion stays")
			assert.Equal(t, domain.ReadingCompletionCurrentReading, detail.LatestCompletionSource)
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
		},
	}, {
		Name: "On hold with no Device completion changes nothing",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)

			receipt := recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusAbandoned, bookStatusDate, observed, false)), observed)

			assert.Equal(t, domain.BookStatusReceipt{Accepted: 1}, receipt)
			detail := requireDetail(t, h, owner, bookID)
			assert.Zero(t, detail.CompletionCount)
			assert.Equal(t, domain.BookDispositionToRead, detail.Disposition)
			assert.Equal(t, domain.MyBookBucketOnHold, detail.WorkflowBucket())
		},
	}, {
		Name: "finishing again after a withdrawal records a new completion",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			onHold := observed.Add(time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusAbandoned, bookStatusDate, onHold, false)), onHold)
			require.Zero(t, requireDetail(t, h, owner, bookID).CompletionCount)

			finished := observed.Add(2 * time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, finished, false)), finished)

			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 1, detail.CompletionCount)
			assert.Equal(t, domain.ReadingCompletionDevice, detail.LatestCompletionSource)
			assert.Equal(t, kosyncDeviceName, detail.LatestCompletionDeviceName)
			require.NotNil(t, detail.LatestCompletionAt)
			assert.True(t, detail.LatestCompletionAt.Equal(finished), "completed at %v, want %v", detail.LatestCompletionAt, finished)
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
		},
	}, {
		Name: "a Finished Book status stored before the link records the completion when a push links the digest",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			assert.Zero(t, requireDetail(t, h, owner, bookID).CompletionCount, "an unlinked digest records nothing")

			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			pushDocument(t, h, owner, device, "/body/DocFragment[1]", 0.05, observed)

			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 1, detail.CompletionCount, "the stored Finished report records the completion on linking")
			assert.Equal(t, domain.BookDispositionInbox, detail.Disposition)
			assert.Equal(t, domain.ReadingCompletionDevice, detail.LatestCompletionSource)
			assert.Equal(t, kosyncDeviceName, detail.LatestCompletionDeviceName)
			require.NotNil(t, detail.LatestCompletionAt)
			assert.True(t, detail.LatestCompletionAt.Equal(observed), "completed at %v, want %v", detail.LatestCompletionAt, observed)
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
		},
	}, {
		Name: "a Finished then Mark as reading Book status stored before the link records nothing",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			reading := observed.Add(time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, "2026-01-16", reading, false)), reading)

			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)

			detail := requireDetail(t, h, owner, bookID)
			assert.Zero(t, detail.CompletionCount, "the later Reading report withdraws the completion on linking")
			assert.Equal(t, domain.BookDispositionToRead, detail.Disposition)
			assert.Equal(t, domain.MyBookBucketStarted, detail.WorkflowBucket())
		},
	}, {
		Name: "linking a digest whose Book is not in Reading records no completion",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			const identifier = "status-link-not-in-reading"
			bookID := seedBook(t, h, BookSeed{SourceIdentifier: identifier})
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			pushDocument(t, h, owner, device, "/body/DocFragment[1]", 0.05, observed)

			restored, err := h.BookState().ResolveOrCreateBookForAcquisition(owner, identifier, Language, "Contract Book")
			require.NoError(t, err)
			require.Equal(t, bookID, restored)
			assert.Zero(t, requireDetail(t, h, owner, bookID).CompletionCount, "a Book outside Reading records nothing")
		},
	}, {
		Name: "unlinking keeps the completion the linked digest recorded",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			require.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest))

			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 1, detail.CompletionCount, "unlinking withdraws no completion")
			assert.Equal(t, domain.BookDispositionInbox, detail.Disposition)
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
		},
	}, {
		Name: "resolving an ambiguous digest applies its stored Book statuses to the chosen Book",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, second := seedAmbiguousDigest(t, h, owner, kosyncDigest)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)

			require.NoError(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, second))

			assert.Equal(t, 1, requireDetail(t, h, owner, second).CompletionCount)
			assert.Zero(t, requireDetail(t, h, owner, first).CompletionCount)
		},
	}}
}

// withoutToReadOccurrences drops the counts only a To Read disposition
// contributes, so a comparison ignores the disposition change Finish also makes.
// The store may return the rows in any order, so the result is sorted.
func withoutToReadOccurrences(candidates []domain.StudyCandidate) []domain.StudyCandidate {
	reduced := make([]domain.StudyCandidate, len(candidates))
	for i, candidate := range candidates {
		candidate.ToReadOccurrences = 0
		reduced[i] = candidate
	}
	slices.SortFunc(reduced, func(left, right domain.StudyCandidate) int {
		if order := cmp.Compare(left.Language, right.Language); order != 0 {
			return order
		}
		if order := cmp.Compare(left.CanonicalLemma, right.CanonicalLemma); order != 0 {
			return order
		}
		if order := cmp.Compare(left.UPOS, right.UPOS); order != 0 {
			return order
		}
		return cmp.Compare(left.LexicalDiscriminator, right.LexicalDiscriminator)
	})
	return reduced
}
