package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bookStateScenarios cover the Book workflow bucket, the Book language every
// write requires, and the previously read import.
func bookStateScenarios() []Scenario {
	scenarios := bucketScenarios()
	scenarios = append(scenarios, bookLanguageScenarios()...)
	scenarios = append(scenarios, importScenarios()...)
	return append(scenarios, epubAcquisitionFailureScenarios()...)
}

// bookLanguageScenarios pin that no store writes a Book without a Book
// language (spec #3543).
func bookLanguageScenarios() []Scenario {
	const provenance = domain.MetadataProvenanceCatalogueSync
	return []Scenario{{
		Name: "creating a Book without a Book language is refused",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			created, err := h.BookState().CreateBook(domain.Book{
				OwnerID: owner, Title: "Contract Book",
				MetadataProvenance: provenance, LanguageTag: Language,
			})
			require.NoError(t, err)
			require.NotEmpty(t, created.ID)

			_, err = h.BookState().CreateBook(domain.Book{
				OwnerID: owner, Title: "No language",
				MetadataProvenance: provenance,
			})
			require.Error(t, err, "a Book without a Book language is refused")
		},
	}, {
		Name: "updating a Book's metadata to no Book language is refused",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{MetadataOnly: true})
			updated, err := h.BookState().UpdateBookMetadata(owner, bookID, "Renamed", "An Author", Language)
			require.NoError(t, err)
			assert.Equal(t, "Renamed", updated.Title)
			assert.Equal(t, Language, updated.LanguageTag)

			_, err = h.BookState().UpdateBookMetadata(owner, bookID, "No language", "", "")
			require.Error(t, err, "an update to no Book language is refused")
			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, "Renamed", detail.Book.Title, "a refused update writes nothing")
			assert.Equal(t, Language, detail.Book.LanguageTag, "a refused update keeps the Book language")
		},
	}}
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

			onHoldID, onHoldDevice := linkedOtherReadingBook(t, h)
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
	require.NoError(t, h.BookState().MarkBookPreviouslyRead(h.Seeds().Owner(), bookID, previouslyReadCompletedAt(t)))
	return bookID
}

// previouslyReadCompletedAt is the completion time the previously-read
// scenarios pass in: whole seconds, so PostgreSQL round-trips it exactly.
func previouslyReadCompletedAt(t *testing.T) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, "2026-02-03T04:05:06Z")
	require.NoError(t, err)
	return at
}

func importScenarios() []Scenario {
	return []Scenario{{
		Name: "previously-read import records a chosen-language Book that is not the current reading",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			at := previouslyReadCompletedAt(t)
			completion, err := h.BookState().ImportPreviouslyRead(owner, bookID, at)
			require.NoError(t, err)
			assert.Equal(t, domain.ReadingCompletionPreviouslyRead, completion.Source)
			assert.Equal(t, bookID, completion.BookID)
			assert.Equal(t, Language, completion.Language)
			assert.True(t, completion.CompletedAt.Equal(at), "completed at %v, want the time passed in, %v", completion.CompletedAt, at)
		},
	}, {
		Name: "previously-read import replays the same completion",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			first, err := h.BookState().ImportPreviouslyRead(owner, bookID, previouslyReadCompletedAt(t))
			require.NoError(t, err)
			second, err := h.BookState().ImportPreviouslyRead(owner, bookID, previouslyReadCompletedAt(t).Add(time.Hour))
			require.NoError(t, err)
			assert.True(t, second.CompletedAt.Equal(first.CompletedAt))
			assert.Equal(t, first.Source, second.Source)
		},
	}, {
		Name: "marking an unstarted To Read Book previously read records it and moves it to Read",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.BookState().MarkBookPreviouslyRead(owner, bookID, previouslyReadCompletedAt(t)))
			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
			assert.Equal(t, 1, detail.CompletionCount)
			assert.Equal(t, domain.ReadingCompletionPreviouslyRead, detail.LatestCompletionSource)

			require.ErrorIs(t, h.BookState().MarkBookPreviouslyRead(owner, bookID, previouslyReadCompletedAt(t)), domain.ErrPreviouslyReadIneligible, "only a To Read Book is accepted")
			assert.Equal(t, 1, requireDetail(t, h, owner, bookID).CompletionCount, "a refused replay adds no second history row")
		},
	}, {
		Name: "marking a Book that is not a To Read Book is refused",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			started, device := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
			require.ErrorIs(t, h.BookState().MarkBookPreviouslyRead(owner, started, previouslyReadCompletedAt(t)), domain.ErrPreviouslyReadIneligible)
			assert.Zero(t, requireDetail(t, h, owner, started).CompletionCount, "a refused assertion records no history")

			finished := at.Add(time.Hour)
			recordBookStatuses(t, h, owner, device, bookStatusBatchOf(kosyncDigest, completeBookStatus(bookStatusDate, finished, false)), finished)
			require.ErrorIs(t, h.BookState().MarkBookPreviouslyRead(owner, started, previouslyReadCompletedAt(t)), domain.ErrPreviouslyReadIneligible)
		},
	}, {
		Name: "marking a re-read To Read Book previously read is refused",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			_, err := h.BookState().ImportPreviouslyRead(owner, bookID, previouslyReadCompletedAt(t))
			require.NoError(t, err)
			require.ErrorIs(t, h.BookState().MarkBookPreviouslyRead(owner, bookID, previouslyReadCompletedAt(t)), domain.ErrPreviouslyReadIneligible, "a Book with history was already read")
			assert.Equal(t, domain.MyBookBucketRead, requireDetail(t, h, owner, bookID).WorkflowBucket(), "the refusal leaves the re-read Book Read")
		},
	}, {
		Name: "previously-read import refuses a Book with existing history",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, device := linkedReadingBook(t, h)
			at := bookStatusObservedAt(t)
			recordBookStatuses(t, h, owner, device, bookStatusBatch(completeBookStatus(bookStatusDate, at, false)), at)
			_, err := h.BookState().ImportPreviouslyRead(owner, bookID, previouslyReadCompletedAt(t))
			require.ErrorIs(t, err, domain.ErrNotFound)
		},
	}, {
		Name: "previously-read import is owner-scoped",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{})
			_, err := h.BookState().ImportPreviouslyRead(h.Seeds().OtherOwner(), bookID, previouslyReadCompletedAt(t))
			require.ErrorIs(t, err, domain.ErrNotFound)
		},
	}}
}
