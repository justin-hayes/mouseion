package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bookStateScenarios cover Book workflow disposition and the previously read
// import. Revisions are read back from the store rather than assumed, so a
// scenario holds whatever revision an adapter starts from.
func bookStateScenarios() []Scenario {
	scenarios := dispositionScenarios()
	scenarios = append(scenarios, bucketScenarios()...)
	scenarios = append(scenarios, importScenarios()...)
	scenarios = append(scenarios, removalScenarios()...)
	return append(scenarios, epubAcquisitionFailureScenarios()...)
}

// removalScenarios pin Remove from My Books: it ends membership only, keeps the
// Book's evidence, and applies to the Current reading.
func removalScenarios() []Scenario {
	return []Scenario{{
		Name: "Remove ends My Books membership and changes nothing else",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{Vocabulary: defaultVocabulary, SourceIdentifier: "removal-source"})
			detail := requireDetail(t, h, owner, bookID)
			completion, err := h.BookState().ImportPreviouslyRead(owner, bookID)
			require.NoError(t, err)
			before := requireDetail(t, h, owner, bookID)
			assert.Equal(t, bookID, before.Book.ID)
			assert.Equal(t, detail.Book.Title, before.Book.Title)

			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))
			_, err = h.BookState().GetBookDetail(owner, bookID)
			require.ErrorIs(t, err, domain.ErrNotFound, "Remove ends membership")

			restored, err := h.BookState().ResolveOrCreateBookForAcquisition(owner, "removal-source", Language, before.Book.Title)
			require.NoError(t, err)
			assert.Equal(t, bookID, restored, "ingest restores the same Book ID")
			restoredDetail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, domain.BookDispositionToRead, restoredDetail.Disposition)
			assert.Equal(t, domain.MyBookBucketRead, restoredDetail.WorkflowBucket(), "the restored Book keeps its history's bucket")
			require.NotNil(t, restoredDetail.Acquired, "the restored Book keeps its analysis evidence")
			assert.True(t, restoredDetail.Classification().AnalysisInEffect())
			assert.Equal(t, 1, restoredDetail.CompletionCount, "Remove keeps completion history")
			assert.Equal(t, domain.ReadingCompletionPreviouslyRead, restoredDetail.LatestCompletionSource)
			require.NotNil(t, restoredDetail.LatestCompletionAt)
			assert.True(t, restoredDetail.LatestCompletionAt.Equal(completion.CompletedAt), "the recorded completion is unchanged")
		},
	}, {
		Name: "Remove works on the Current reading and the next most recently read Started Book becomes current",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			first, firstDevice := linkedReadingBookWithSource(t, h, kosyncDigest, "removal-current-first")
			second, secondDevice := linkedReadingBookWithSource(t, h, otherKosyncDigest, "removal-current-second")
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, firstDevice, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
			recordReadingVisits(t, h, owner, firstDevice, kosyncDigest, at.Add(time.Hour))
			later := at.Add(24 * time.Hour)
			recordBookStatuses(t, h, owner, secondDevice, bookStatusBatchOf(otherKosyncDigest, bookStatusReport(domain.BookStatusReading, "2026-01-16", later, false)), later)
			recordReadingVisits(t, h, owner, secondDevice, otherKosyncDigest, later.Add(time.Hour))
			requireCurrent(t, h, second)

			title := requireDetail(t, h, owner, second).Book.Title
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, second))
			_, err := h.BookState().GetBookDetail(owner, second)
			require.ErrorIs(t, err, domain.ErrNotFound, "Remove ends membership of the Current reading")
			requireCurrent(t, h, first)

			restored, err := h.BookState().ResolveOrCreateBookForAcquisition(owner, "removal-current-second", Language, title)
			require.NoError(t, err)
			assert.Equal(t, second, restored, "Add restores the same Book")
			restoredDetail := requireDetail(t, h, owner, second)
			assert.Equal(t, domain.MyBookBucketStarted, restoredDetail.WorkflowBucket(), "the Device history makes the restored Book Started again")
			requireCurrent(t, h, second)
		},
	}, {
		Name: "Remove leaves no Current reading when no Started Book remains",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
			recordReadingVisits(t, h, owner, device, kosyncDigest, at.Add(time.Hour))
			requireCurrent(t, h, bookID)

			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))
			_, err := h.BookState().GetBookDetail(owner, bookID)
			require.ErrorIs(t, err, domain.ErrNotFound)
			requireNoCurrent(t, h)
		},
	}, {
		Name: "Remove is owner-scoped",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{})
			err := h.BookState().RemoveBookFromMyBooks(h.Seeds().OtherOwner(), bookID)
			require.ErrorIs(t, err, domain.ErrNotFound)
			requireDetail(t, h, h.Seeds().Owner(), bookID)
		},
	}}
}

// linkedReadingBookWithSource seeds a To Read Book whose acquisition source
// restores it after removal, links the scenario digest to it, and returns the
// Book and the Device that linked it.
func linkedReadingBookWithSource(t *testing.T, h Harness, digest, sourceIdentifier string) (string, string) {
	t.Helper()
	owner := h.Seeds().Owner()
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	bookID := seedBook(t, h, BookSeed{SourceIdentifier: sourceIdentifier})
	confirmDocumentLink(t, h, owner, device, bookID, digest, 0.5, positionEpoch)
	return bookID, device
}

// epubAcquisitionFailureScenarios pin the durable reason a failed EPUB
// acquisition leaves on a To Read Book, and its removal after success.
func epubAcquisitionFailureScenarios() []Scenario {
	return []Scenario{{
		Name: "an EPUB acquisition failure is recorded against the Book and cleared on success",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{MetadataOnly: true})
			record := domain.EPUBAcquisitionFailureRecord{
				OwnerID: owner, BookID: bookID,
				Stage: domain.BookPreparationStageImport, Code: domain.BookPreparationCodeEPUBImportFailed,
			}
			require.NoError(t, h.BookState().RecordEPUBAcquisitionFailure(record))

			detail := requireDetail(t, h, owner, bookID)
			require.NotNil(t, detail.EPUBAcquisition)
			assert.Equal(t, domain.BookPreparationStageImport, detail.EPUBAcquisition.Stage)
			assert.Equal(t, domain.BookPreparationCodeEPUBImportFailed, detail.EPUBAcquisition.Code)
			classification := detail.Classification()
			assert.Equal(t, domain.AcquisitionImportFailed, classification.Acquisition.State)
			assert.Equal(t, domain.BookUnavailable, classification.Evidence)
			assert.Equal(t, domain.RecoveryRetryAcquisition, classification.Recovery)

			_, err := h.BookState().GetBookDetail(h.Seeds().OtherOwner(), bookID)
			require.ErrorIs(t, err, domain.ErrNotFound, "the failure never crosses owners")

			require.NoError(t, h.BookState().ClearEPUBAcquisitionFailure(owner, bookID))
			detail = requireDetail(t, h, owner, bookID)
			assert.Nil(t, detail.EPUBAcquisition)
			assert.Equal(t, domain.AcquisitionNone, detail.Classification().Acquisition.State)
		},
	}, {
		Name: "a source-stage EPUB acquisition failure offers no retry",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{MetadataOnly: true})
			require.NoError(t, h.BookState().RecordEPUBAcquisitionFailure(domain.EPUBAcquisitionFailureRecord{
				OwnerID: owner, BookID: bookID,
				Stage: domain.BookPreparationStageSource, Code: domain.BookPreparationCodeSourceOversize,
			}))
			detail := requireDetail(t, h, owner, bookID)
			classification := detail.Classification()
			assert.Equal(t, domain.AcquisitionSourceOversize, classification.Acquisition.State)
			assert.Equal(t, domain.RecoveryNone, classification.Recovery)
		},
	}}
}

// seedBook seeds an analyzed To Read Book for the learner under test, unless
// the seed names the retired Inbox state.
func seedBook(t *testing.T, h Harness, seed BookSeed) string {
	t.Helper()
	return h.Seeds().SeedBook(t, h.Seeds().Owner(), seed)
}

// requireDetail returns the Book as the learner sees it, failing on error.
func requireDetail(t *testing.T, h Harness, owner, bookID string) domain.MyBook {
	t.Helper()
	detail, err := h.BookState().GetBookDetail(owner, bookID)
	require.NoError(t, err)
	return detail
}

func dispositionScenarios() []Scenario {
	return []Scenario{{
		Name: "a disposition change applies at the expected revision and a verified replay is a no-op",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedReadBook(t, h)
			initial := requireDetail(t, h, owner, bookID).DispositionRevision
			applied, err := h.BookState().TransitionBookDisposition(owner, bookID, initial, domain.BookDispositionToRead)
			require.NoError(t, err)
			assert.True(t, applied)
			applied, err = h.BookState().TransitionBookDisposition(owner, bookID, initial, domain.BookDispositionToRead)
			require.NoError(t, err)
			assert.False(t, applied)
			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, domain.BookDispositionToRead, detail.Disposition)
			assert.Equal(t, initial+1, detail.DispositionRevision)
		},
	}, {
		Name: "a stale disposition choice cannot reverse a newer one",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedReadBook(t, h)
			initial := requireDetail(t, h, owner, bookID).DispositionRevision
			applied, err := h.BookState().TransitionBookDisposition(owner, bookID, initial, domain.BookDispositionToRead)
			require.NoError(t, err)
			require.True(t, applied)
			applied, err = h.BookState().TransitionBookDisposition(owner, bookID, initial+1, domain.BookDispositionInbox)
			require.NoError(t, err)
			require.True(t, applied)
			_, err = h.BookState().TransitionBookDisposition(owner, bookID, initial, domain.BookDispositionToRead)
			require.ErrorIs(t, err, domain.ErrStaleBookDisposition)
			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, domain.BookDispositionInbox, detail.Disposition)
			assert.Equal(t, initial+2, detail.DispositionRevision)
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket(), "recorded history keeps the reversed Book Read")
		},
	}, {
		Name: "disposition is owner-scoped",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			bookID := seedBook(t, h, BookSeed{})
			initial := requireDetail(t, h, owner, bookID).DispositionRevision
			_, err := h.BookState().TransitionBookDisposition(other, bookID, initial, domain.BookDispositionToRead)
			require.ErrorIs(t, err, domain.ErrNotFound)
			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, domain.BookDispositionToRead, detail.Disposition)
			assert.Equal(t, initial, detail.DispositionRevision)
		},
	}}
}

// bucketScenarios pin the projection's one-bucket invariant: every active
// member is in exactly one visible bucket, and the bucket follows the latest
// reading event.
func bucketScenarios() []Scenario {
	return []Scenario{{
		Name: "every active member has exactly one projection bucket",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			toRead := requireDetail(t, h, owner, seedBook(t, h, BookSeed{}))
			assert.Equal(t, domain.MyBookBucketToRead, toRead.WorkflowBucket())
			require.NotEmpty(t, toRead.WorkflowBucket())

			read := requireDetail(t, h, owner, seedReadBook(t, h))
			assert.Equal(t, domain.MyBookBucketRead, read.WorkflowBucket())

			startedID, startedDevice := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, startedDevice, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
			assert.Equal(t, domain.MyBookBucketStarted, requireDetail(t, h, owner, startedID).WorkflowBucket())

			onHoldID, onHoldDevice := linkedReadingBookDigest(t, h, otherKosyncDigest)
			recordBookStatuses(t, h, owner, onHoldDevice, bookStatusBatchOf(otherKosyncDigest, bookStatusReport(domain.BookStatusAbandoned, bookStatusDate, at, false)), at)
			assert.Equal(t, domain.MyBookBucketOnHold, requireDetail(t, h, owner, onHoldID).WorkflowBucket())
		},
	}}
}

// seedReadBook creates a Book with one completion, so it is a valid Read
// member of My Books.
func seedReadBook(t *testing.T, h Harness) string {
	t.Helper()
	bookID := seedBook(t, h, BookSeed{})
	require.NoError(t, h.BookState().MarkBookPreviouslyRead(h.Seeds().Owner(), bookID))
	return bookID
}

func importScenarios() []Scenario {
	return []Scenario{{
		Name: "previously-read import records a chosen-language Book that is not the current reading",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			completion, err := h.BookState().ImportPreviouslyRead(owner, bookID)
			require.NoError(t, err)
			assert.Equal(t, domain.ReadingCompletionPreviouslyRead, completion.Source)
			assert.Equal(t, bookID, completion.BookID)
			assert.Equal(t, Language, completion.Language)
		},
	}, {
		Name: "previously-read import replays the same completion",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			first, err := h.BookState().ImportPreviouslyRead(owner, bookID)
			require.NoError(t, err)
			second, err := h.BookState().ImportPreviouslyRead(owner, bookID)
			require.NoError(t, err)
			assert.True(t, second.CompletedAt.Equal(first.CompletedAt))
			assert.Equal(t, first.Source, second.Source)
		},
	}, {
		Name: "marking an unstarted To Read Book previously read records it and moves it to Read",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.BookState().MarkBookPreviouslyRead(owner, bookID))
			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, domain.BookDispositionInbox, detail.Disposition, "marking clears the To Read disposition")
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
			assert.Equal(t, 1, detail.CompletionCount)
			assert.Equal(t, domain.ReadingCompletionPreviouslyRead, detail.LatestCompletionSource)

			require.ErrorIs(t, h.BookState().MarkBookPreviouslyRead(owner, bookID), domain.ErrPreviouslyReadIneligible, "only a To Read Book is accepted")
			assert.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount, "a refused replay adds no second history row")
		},
	}, {
		Name: "marking a Book that is not a To Read Book is refused",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			started, device := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
			require.ErrorIs(t, h.BookState().MarkBookPreviouslyRead(owner, started), domain.ErrPreviouslyReadIneligible)
			assert.Zero(t, requireDetail(t, h, owner, started).CompletionCount, "a refused assertion records no history")

			finished := at.Add(time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatchOf(kosyncDigest, completeBookStatus(bookStatusDate, finished, false)), finished)
			require.ErrorIs(t, h.BookState().MarkBookPreviouslyRead(owner, started), domain.ErrPreviouslyReadIneligible)
		},
	}, {
		Name: "marking a re-read To Read Book previously read is refused",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			_, err := h.BookState().ImportPreviouslyRead(owner, bookID)
			require.NoError(t, err)
			require.ErrorIs(t, h.BookState().MarkBookPreviouslyRead(owner, bookID), domain.ErrPreviouslyReadIneligible, "a Book with history was already read")
			assert.Equal(t, domain.BookDispositionToRead, requireDetail(t, h, owner, bookID).Disposition, "the refusal leaves the re-read Book To Read")
		},
	}, {
		Name: "previously-read import refuses a Book with existing history",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, at, false)), at)
			_, err := h.BookState().ImportPreviouslyRead(owner, bookID)
			require.ErrorIs(t, err, domain.ErrNotFound)
		},
	}, {
		Name: "previously-read import refuses a Book whose language is not chosen",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{LanguageUnknown: true})
			_, err := h.BookState().ImportPreviouslyRead(owner, bookID)
			require.ErrorIs(t, err, domain.ErrNotFound)
		},
	}, {
		Name: "previously-read import is owner-scoped",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{})
			_, err := h.BookState().ImportPreviouslyRead(h.Seeds().OtherOwner(), bookID)
			require.ErrorIs(t, err, domain.ErrNotFound)
		},
	}}
}
