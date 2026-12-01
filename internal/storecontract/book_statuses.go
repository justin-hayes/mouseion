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
// KOReader plugin sends, and the Reading completion a live Finished report
// records for the linked Book.
type BookStatusStore interface {
	// RecordBookStatuses stores the batch's Book status reports under the
	// owner's Document digests on behalf of the Device and counts the new and
	// duplicate ones. A live Finished report for a linked Book in Reading
	// records a Device completion with Finish's effects.
	RecordBookStatuses(owner, deviceID string, batch domain.BookStatusBatch, at time.Time) (domain.BookStatusReceipt, error)
}

const (
	// bookStatusDate is the status date the completion scenarios report.
	bookStatusDate = "2026-01-15"
	// bookStatusObserved is when the plugin saw the status change, within one
	// day of bookStatusDate.
	bookStatusObserved = "2026-01-15T18:00:00Z"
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
	return domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: kosyncDigest, Title: "Faust", Authors: "Goethe"}},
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
			assert.Equal(t, 1, detail.CompletionCount)
			assert.Equal(t, domain.BookDispositionInbox, detail.Disposition, "a Device completion clears To Read as Finish does")
			assert.Equal(t, domain.ReadingCompletionDevice, detail.LatestCompletionSource)
			assert.Equal(t, kosyncDeviceName, detail.LatestCompletionDeviceName)
			require.NotNil(t, detail.LatestCompletionAt)
			assert.True(t, detail.LatestCompletionAt.Equal(observed), "completed at %v, want %v", detail.LatestCompletionAt, observed)
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
		},
	}, {
		Name: "a Finished Book status for the Current reading clears the role",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, _ := startReading(t, h, defaultVocabulary)
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			requireCurrent(t, h, bookID)

			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)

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
		Name: "a backfill Finished Book status records nothing yet",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)

			receipt := recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, true)), observed)

			assert.Equal(t, domain.BookStatusReceipt{Accepted: 1}, receipt)
			detail := requireDetail(t, h, owner, bookID)
			assert.Zero(t, detail.CompletionCount)
			assert.Equal(t, domain.BookDispositionToRead, detail.Disposition)
		},
	}, {
		Name: "a reread Book gains a second Device completion",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			observed := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, observed, false)), observed)
			require.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount)

			require.NoError(t, h.BookState().SetBookDisposition(owner, bookID, domain.BookDispositionToRead))
			// A reread turns the status back to reading before it is finished
			// again; the reading report in between is what makes the new
			// Finished report a second completion rather than a resend.
			reading := observed.AddDate(0, 0, 29)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, "2026-02-13", reading, false)), reading)
			reread := observed.AddDate(0, 0, 30)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus("2026-02-14", reread, false)), reread)

			assert.Equal(t, 2, requireDetail(t, h, owner, bookID).CompletionCount, "a reread finished after reading again is a second completion")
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
			assert.Equal(t, domain.MyBookBucketToRead, detail.WorkflowBucket())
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
