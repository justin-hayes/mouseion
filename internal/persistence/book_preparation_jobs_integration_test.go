//go:build integration

package persistence

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestListBookPreparationJobsReturnsEveryKindInOneShapeNewestFirst proves the
// one list seam: Classical preparation, EPUB acquisition and analysis rows come
// back as one shape, newest first, with each row naming and linking to its
// Book, and another owner's rows never leak in.
func TestListBookPreparationJobsReturnsEveryKindInOneShapeNewestFirst(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)

	classicalAt := time.Date(2026, time.November, 1, 10, 0, 0, 0, time.UTC)
	acquisitionAt := time.Date(2026, time.November, 2, 10, 0, 0, 0, time.UTC)
	analysisAt := time.Date(2026, time.November, 3, 10, 0, 0, 0, time.UTC)

	classicalJobID := insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, f.classicalBookID,
		map[string]any{"reading_unit_key": f.readingUnitKey, "definition_revision": f.revision},
		"discarded", classicalAt)
	acquisitionJobID := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, f.epubBookID,
		nil, "discarded", acquisitionAt)
	require.NoError(t, f.store.PutClassicalPreparationFailure(ctx, domain.ClassicalPreparationFailureRecord{
		OwnerID: f.owner, BookID: f.classicalBookID, ReadingUnitKey: f.readingUnitKey,
		DefinitionRevision: f.revision,
		Stage:              domain.BookPreparationStageSource,
		Code:               domain.BookPreparationCodeSourcePinMismatch,
	}))
	require.NoError(t, f.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: f.owner, BookID: f.epubBookID,
		Stage: domain.BookPreparationStageFetch,
		Code:  domain.BookPreparationCodeSourceDownloadFailed,
	}))
	analysis := insertFailedAnalysisJob(t, ctx, f.pool, f.store, f.owner, "Analysis book", 42, analysisAt)

	jobs, err := f.store.ListBookPreparationJobs(ctx, f.owner)
	require.NoError(t, err)
	require.Len(t, jobs, 3, "one row per Book preparation kind: %+v", jobs)

	t.Run("newest first across every kind", func(t *testing.T) {
		assert.Equal(t, []domain.BookPreparationKind{
			domain.BookPreparationKindAnalysis,
			domain.BookPreparationKindEPUBAcquisition,
			domain.BookPreparationKindClassical,
		}, []domain.BookPreparationKind{jobs[0].Kind, jobs[1].Kind, jobs[2].Kind})
	})

	t.Run("the analysis row carries its run identity, Book and progress", func(t *testing.T) {
		row := jobs[0]
		assert.Equal(t, analysis.jobID, row.JobID)
		assert.Equal(t, int64(1), row.DisplayNumber)
		assert.Equal(t, analysis.bookID, row.BookID)
		assert.Equal(t, "Analysis book", row.BookTitle)
		assert.Equal(t, domain.JobLifecycleFailed, row.Lifecycle)
		assert.Equal(t, domain.BookPreparationStageAnalysis, row.Stage)
		assert.Equal(t, domain.BookPreparationCodeDependencyParsingUnavailable, row.Code)
		require.NotNil(t, row.Progress)
		assert.Equal(t, 42, *row.Progress)
	})

	t.Run("the acquisition row shows the failure My Books explains", func(t *testing.T) {
		row := jobs[1]
		assert.Equal(t, acquisitionJobID, row.JobID)
		assert.Equal(t, f.epubBookID, row.BookID)
		assert.Equal(t, "An EPUB book", row.BookTitle)
		assert.Equal(t, domain.JobLifecycleFailed, row.Lifecycle)
		assert.Equal(t, domain.BookPreparationStageFetch, row.Stage)
		assert.Equal(t, domain.BookPreparationCodeSourceDownloadFailed, row.Code)
		assert.Nil(t, row.Progress, "only analysis reports progress")
	})

	t.Run("the classical row shows the failure My Books explains", func(t *testing.T) {
		row := jobs[2]
		assert.Equal(t, classicalJobID, row.JobID)
		assert.Equal(t, f.classicalBookID, row.BookID)
		assert.Equal(t, domain.JobLifecycleFailed, row.Lifecycle)
		assert.Equal(t, domain.BookPreparationStageSource, row.Stage)
		assert.Equal(t, domain.BookPreparationCodeSourcePinMismatch, row.Code)
		assert.Nil(t, row.Progress, "only analysis reports progress")
	})

	t.Run("another owner sees no rows", func(t *testing.T) {
		other, err := f.store.CreateUser(ctx, "preparation-list-other-owner")
		require.NoError(t, err)
		otherJobs, err := f.store.ListBookPreparationJobs(ctx, other.ID)
		require.NoError(t, err)
		assert.Empty(t, otherJobs)
	})
}

// TestListBookPreparationJobsKeepsAcquisitionEvidenceHonest covers the two
// acquisition states beyond a plain failed job: a live job supersedes the
// Book's older failure record exactly as My Books reads it, and a failure
// recorded by the inline path, with no River job at all, still appears as its
// own failed row. A Classical failure whose revision has no job appears the
// same way.
func TestListBookPreparationJobsKeepsAcquisitionEvidenceHonest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)

	legacyBook, err := f.store.CreateBook(ctx, domain.Book{
		OwnerID:            f.owner,
		Title:              "Legacy acquisition book",
		MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState:      domain.LanguageChosen,
		LanguageTag:        "de",
	})
	require.NoError(t, err)

	// A live acquisition job for the fixture's EPUB Book, whose failure record
	// is therefore superseded while the job runs.
	insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, f.epubBookID, nil, "running", time.Date(2026, time.November, 2, 9, 0, 0, 0, time.UTC))
	require.NoError(t, f.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: f.owner, BookID: f.epubBookID,
		Stage: domain.BookPreparationStageFetch,
		Code:  domain.BookPreparationCodeSourceDownloadFailed,
	}))
	// A second EPUB Book failed inline, before acquisition became durable, so
	// its failure record has no River job.
	require.NoError(t, f.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: f.owner, BookID: legacyBook.ID,
		Stage: domain.BookPreparationStageImport,
		Code:  domain.BookPreparationCodeEPUBImportFailed,
	}))
	// A third EPUB Book could not resolve an entry at all, so its failure names
	// no connection or entry and has no River job.
	noIdentityBook, err := f.store.CreateBook(ctx, domain.Book{
		OwnerID:            f.owner,
		Title:              "No catalog identity Book",
		MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState:      domain.LanguageChosen,
		LanguageTag:        "de",
	})
	require.NoError(t, err)
	require.NoError(t, f.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: f.owner, BookID: noIdentityBook.ID,
		Stage: domain.BookPreparationStageEntry,
		Code:  domain.BookPreparationCodeCatalogEntryMissing,
	}))
	// A second Classical Book whose failure record has no matching River job.
	report, err := f.store.AddClassicalReadingUnits(ctx, f.owner, []string{"work-2"})
	require.NoError(t, err)
	require.NotEmpty(t, report.Books)
	classicalLegacy := report.Books[0]
	require.NoError(t, f.store.PutClassicalPreparationFailure(ctx, domain.ClassicalPreparationFailureRecord{
		OwnerID: f.owner, BookID: classicalLegacy.BookID, ReadingUnitKey: "work-2",
		DefinitionRevision: 1,
		Stage:              domain.BookPreparationStageFetch,
		Code:               domain.BookPreparationCodeSourceDownloadFailed,
	}))

	jobs, err := f.store.ListBookPreparationJobs(ctx, f.owner)
	require.NoError(t, err)
	require.Len(t, jobs, 4, "live row, legacy EPUB row, no-identity EPUB row, legacy Classical row: %+v", jobs)

	byBook := make(map[string]domain.BookPreparationJob, len(jobs))
	for _, job := range jobs {
		byBook[job.BookID] = job
	}

	t.Run("a live acquisition job supersedes its Book's failure record", func(t *testing.T) {
		row := byBook[f.epubBookID]
		assert.Equal(t, domain.BookPreparationKindEPUBAcquisition, row.Kind)
		assert.Equal(t, domain.JobLifecycleRunning, row.Lifecycle)
		assert.Equal(t, domain.BookPreparationStageNone, row.Stage)
		assert.Equal(t, domain.BookPreparationCodeNone, row.Code)
	})

	t.Run("an inline-era acquisition failure stays visible without a job", func(t *testing.T) {
		row := byBook[legacyBook.ID]
		assert.Equal(t, domain.BookPreparationKindEPUBAcquisition, row.Kind)
		assert.Equal(t, domain.JobLifecycleFailed, row.Lifecycle)
		assert.Equal(t, domain.BookPreparationStageImport, row.Stage)
		assert.Equal(t, domain.BookPreparationCodeEPUBImportFailed, row.Code)
	})

	t.Run("an entry failure without a catalog identity stays visible", func(t *testing.T) {
		row := byBook[noIdentityBook.ID]
		assert.Equal(t, domain.BookPreparationKindEPUBAcquisition, row.Kind)
		assert.Equal(t, domain.JobLifecycleFailed, row.Lifecycle)
		assert.Equal(t, domain.BookPreparationStageEntry, row.Stage)
		assert.Equal(t, domain.BookPreparationCodeCatalogEntryMissing, row.Code)
	})

	t.Run("a Classical failure with no matching job stays visible", func(t *testing.T) {
		row := byBook[classicalLegacy.BookID]
		assert.Equal(t, domain.BookPreparationKindClassical, row.Kind)
		assert.Equal(t, domain.JobLifecycleFailed, row.Lifecycle)
		assert.Equal(t, domain.BookPreparationStageFetch, row.Stage)
		assert.Equal(t, domain.BookPreparationCodeSourceDownloadFailed, row.Code)
	})
}

// TestListBookPreparationJobsPlacesAcquisitionFailureOnTheLatestJob pins the
// My Books rule on /jobs: only a Book's latest acquisition job may state the
// failure record, a live latest job hides the record entirely, and a record no
// job row states — because the latest job completed, or no job exists — stays
// visible as its own failed row exactly once.
func TestListBookPreparationJobsPlacesAcquisitionFailureOnTheLatestJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)

	newBook := func(title string) string {
		book, err := f.store.CreateBook(ctx, domain.Book{
			OwnerID:            f.owner,
			Title:              title,
			MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
			LanguageState:      domain.LanguageChosen,
			LanguageTag:        "de",
		})
		require.NoError(t, err)
		return book.ID
	}
	recordFailure := func(bookID string) {
		require.NoError(t, f.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
			OwnerID: f.owner, BookID: bookID,
			Stage: domain.BookPreparationStageFetch,
			Code:  domain.BookPreparationCodeSourceDownloadFailed,
		}))
	}

	// Two settled attempts for one Book; only the newest row may state the
	// record.
	twoAttempts := newBook("Two discarded attempts")
	older := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, twoAttempts, nil,
		"discarded", time.Date(2026, time.November, 10, 9, 0, 0, 0, time.UTC))
	newest := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, twoAttempts, nil,
		"discarded", time.Date(2026, time.November, 11, 9, 0, 0, 0, time.UTC))
	recordFailure(twoAttempts)

	// A cancelled older attempt under a live newest one: My Books shows the
	// live job and hides the record, so no row states it.
	cancelledUnderLive := newBook("Cancelled under a live attempt")
	insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, cancelledUnderLive, nil,
		"cancelled", time.Date(2026, time.November, 10, 10, 0, 0, 0, time.UTC))
	insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, cancelledUnderLive, nil,
		"running", time.Date(2026, time.November, 11, 10, 0, 0, 0, time.UTC))
	recordFailure(cancelledUnderLive)

	// The latest attempt completed while the record still exists: the completed
	// row states nothing, and the record stays visible as its own failed row,
	// exactly as My Books reads the same evidence.
	completedWithRecord := newBook("Completed with a failure record")
	completed := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, completedWithRecord, nil,
		"completed", time.Date(2026, time.November, 12, 10, 0, 0, 0, time.UTC))
	recordFailure(completedWithRecord)

	jobs, err := f.store.ListBookPreparationJobs(ctx, f.owner)
	require.NoError(t, err)
	require.Len(t, jobs, 6, "two rows per Book: %+v", jobs)

	t.Run("only the newest settled attempt carries the failure", func(t *testing.T) {
		rows := preparationRowsFor(t, jobs, twoAttempts)
		require.Len(t, rows, 2, "both attempts stay in the history: %+v", rows)
		byID := make(map[int64]domain.BookPreparationJob, len(rows))
		for _, row := range rows {
			byID[row.JobID] = row
		}
		assert.Equal(t, domain.BookPreparationStageFetch, byID[newest].Stage)
		assert.Equal(t, domain.BookPreparationCodeSourceDownloadFailed, byID[newest].Code)
		assert.Equal(t, domain.BookPreparationStageNone, byID[older].Stage)
		assert.Equal(t, domain.BookPreparationCodeNone, byID[older].Code)
	})

	t.Run("a cancelled older attempt under a live job states nothing", func(t *testing.T) {
		rows := preparationRowsFor(t, jobs, cancelledUnderLive)
		require.Len(t, rows, 2, "the live job and its cancelled predecessor: %+v", rows)
		assert.Equal(t, []domain.JobLifecycleState{domain.JobLifecycleRunning, domain.JobLifecycleCancelled},
			[]domain.JobLifecycleState{rows[0].Lifecycle, rows[1].Lifecycle})
		for _, row := range rows {
			assert.Equal(t, domain.BookPreparationStageNone, row.Stage)
			assert.Equal(t, domain.BookPreparationCodeNone, row.Code)
		}
	})

	t.Run("a completed latest attempt keeps the record visible exactly once", func(t *testing.T) {
		rows := preparationRowsFor(t, jobs, completedWithRecord)
		require.Len(t, rows, 2, "the completed attempt plus the record's own failed row: %+v", rows)
		stating := 0
		var completedRow, failedRow domain.BookPreparationJob
		for _, row := range rows {
			if row.Stage != domain.BookPreparationStageNone {
				stating++
				failedRow = row
				continue
			}
			completedRow = row
		}
		assert.Equal(t, 1, stating, "the record is stated exactly once: %+v", rows)
		assert.Equal(t, completed, completedRow.JobID)
		assert.Equal(t, domain.JobLifecycleCompleted, completedRow.Lifecycle)
		assert.Equal(t, int64(0), failedRow.JobID, "the record's own row has no job identity")
		assert.Equal(t, domain.JobLifecycleFailed, failedRow.Lifecycle)
		assert.Equal(t, domain.BookPreparationStageFetch, failedRow.Stage)
		assert.Equal(t, domain.BookPreparationCodeSourceDownloadFailed, failedRow.Code)
	})

	t.Run("My Books reads the same three Books the same way", func(t *testing.T) {
		status := func(bookID string) *domain.EPUBAcquisitionStatus {
			detail, err := f.store.GetBookDetail(ctx, f.owner, bookID)
			require.NoError(t, err)
			return detail.EPUBAcquisition
		}
		settled := status(twoAttempts)
		require.NotNil(t, settled)
		assert.Equal(t, domain.BookPreparationStageFetch, settled.Stage)
		assert.Equal(t, domain.BookPreparationCodeSourceDownloadFailed, settled.Code)

		live := status(cancelledUnderLive)
		require.NotNil(t, live)
		assert.Equal(t, domain.JobLifecycleRunning, live.State)
		assert.Equal(t, domain.BookPreparationStageNone, live.Stage)

		completedStatus := status(completedWithRecord)
		require.NotNil(t, completedStatus)
		assert.Equal(t, domain.BookPreparationStageFetch, completedStatus.Stage)
		assert.Equal(t, domain.BookPreparationCodeSourceDownloadFailed, completedStatus.Code)
	})
}

// TestListBookPreparationJobsPlacesClassicalFailureOnTheLatestJobForTheRevision
// pins the same rule per definition revision: within a revision only the
// latest job states the record, older attempts never repeat it, and a record
// whose latest revision job completed stays visible as its own failed row,
// exactly as My Books reads the same evidence.
func TestListBookPreparationJobsPlacesClassicalFailureOnTheLatestJobForTheRevision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)

	// The fixture's classical Book: two settled attempts for its revision; only
	// the newest may state the record.
	older := insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, f.classicalBookID,
		map[string]any{"reading_unit_key": f.readingUnitKey, "definition_revision": f.revision},
		"discarded", time.Date(2026, time.November, 10, 9, 0, 0, 0, time.UTC))
	newest := insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, f.classicalBookID,
		map[string]any{"reading_unit_key": f.readingUnitKey, "definition_revision": f.revision},
		"discarded", time.Date(2026, time.November, 11, 9, 0, 0, 0, time.UTC))
	require.NoError(t, f.store.PutClassicalPreparationFailure(ctx, domain.ClassicalPreparationFailureRecord{
		OwnerID: f.owner, BookID: f.classicalBookID, ReadingUnitKey: f.readingUnitKey,
		DefinitionRevision: f.revision,
		Stage:              domain.BookPreparationStageSource,
		Code:               domain.BookPreparationCodeSourcePinMismatch,
	}))

	// A second classical Book whose only attempt for the revision completed
	// while the record still exists.
	report, err := f.store.AddClassicalReadingUnits(ctx, f.owner, []string{"work-2"})
	require.NoError(t, err)
	require.Len(t, report.Books, 1)
	second := report.Books[0]
	secondDetail, err := f.store.GetBookDetail(ctx, f.owner, second.BookID)
	require.NoError(t, err)
	require.NotNil(t, secondDetail.ReadingUnit)
	insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, second.BookID,
		map[string]any{"reading_unit_key": second.ReadingUnitKey, "definition_revision": secondDetail.ReadingUnit.Revision},
		"completed", time.Date(2026, time.November, 12, 9, 0, 0, 0, time.UTC))
	require.NoError(t, f.store.PutClassicalPreparationFailure(ctx, domain.ClassicalPreparationFailureRecord{
		OwnerID: f.owner, BookID: second.BookID, ReadingUnitKey: second.ReadingUnitKey,
		DefinitionRevision: secondDetail.ReadingUnit.Revision,
		Stage:              domain.BookPreparationStageFetch,
		Code:               domain.BookPreparationCodeSourceDownloadFailed,
	}))

	jobs, err := f.store.ListBookPreparationJobs(ctx, f.owner)
	require.NoError(t, err)
	require.Len(t, jobs, 4, "two rows per classical Book: %+v", jobs)

	t.Run("only the newest attempt for the revision carries the failure", func(t *testing.T) {
		rows := preparationRowsFor(t, jobs, f.classicalBookID)
		require.Len(t, rows, 2, "both attempts stay in the history: %+v", rows)
		byID := make(map[int64]domain.BookPreparationJob, len(rows))
		for _, row := range rows {
			byID[row.JobID] = row
		}
		assert.Equal(t, domain.BookPreparationStageSource, byID[newest].Stage)
		assert.Equal(t, domain.BookPreparationCodeSourcePinMismatch, byID[newest].Code)
		assert.Equal(t, domain.BookPreparationStageNone, byID[older].Stage)
		assert.Equal(t, domain.BookPreparationCodeNone, byID[older].Code)
	})

	t.Run("a completed latest attempt keeps the record visible exactly once", func(t *testing.T) {
		rows := preparationRowsFor(t, jobs, second.BookID)
		require.Len(t, rows, 2, "the completed attempt plus the record's own failed row: %+v", rows)
		stating := 0
		var failedRow domain.BookPreparationJob
		for _, row := range rows {
			if row.Stage != domain.BookPreparationStageNone {
				stating++
				failedRow = row
			}
		}
		assert.Equal(t, 1, stating, "the record is stated exactly once: %+v", rows)
		assert.Equal(t, int64(0), failedRow.JobID, "the record's own row has no job identity")
		assert.Equal(t, domain.JobLifecycleFailed, failedRow.Lifecycle)
		assert.Equal(t, domain.BookPreparationStageFetch, failedRow.Stage)
		assert.Equal(t, domain.BookPreparationCodeSourceDownloadFailed, failedRow.Code)
	})

	t.Run("My Books reads both Books the same way", func(t *testing.T) {
		first, err := f.store.GetBookDetail(ctx, f.owner, f.classicalBookID)
		require.NoError(t, err)
		require.NotNil(t, first.ClassicalPreparation)
		assert.Equal(t, domain.BookPreparationStageSource, first.ClassicalPreparation.Stage)
		assert.Equal(t, domain.BookPreparationCodeSourcePinMismatch, first.ClassicalPreparation.Code)

		secondRead, err := f.store.GetBookDetail(ctx, f.owner, second.BookID)
		require.NoError(t, err)
		require.NotNil(t, secondRead.ClassicalPreparation)
		assert.Equal(t, domain.BookPreparationStageFetch, secondRead.ClassicalPreparation.Stage)
		assert.Equal(t, domain.BookPreparationCodeSourceDownloadFailed, secondRead.ClassicalPreparation.Code)
	})
}

// TestListBookPreparationJobsReportsMyBooksMembershipOnEveryKind proves the
// row's link predicate on all three kinds: a current member reports true, and
// a Book removed from My Books keeps its history rows while reporting false,
// exactly as the My Books route reports the Book missing.
func TestListBookPreparationJobsReportsMyBooksMembershipOnEveryKind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)

	classicalJobID := insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, f.classicalBookID,
		map[string]any{"reading_unit_key": f.readingUnitKey, "definition_revision": f.revision},
		"discarded", time.Date(2026, time.November, 1, 10, 0, 0, 0, time.UTC))
	acquisitionJobID := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, f.epubBookID,
		nil, "discarded", time.Date(2026, time.November, 2, 10, 0, 0, 0, time.UTC))
	analysis := insertFailedAnalysisJob(t, ctx, f.pool, f.store, f.owner, "Membership analysis book", 42, time.Date(2026, time.November, 3, 10, 0, 0, 0, time.UTC))

	require.NoError(t, f.store.RemoveBookFromMyBooks(ctx, f.owner, f.epubBookID))
	require.NoError(t, f.store.RemoveBookFromMyBooks(ctx, f.owner, analysis.bookID))

	jobs, err := f.store.ListBookPreparationJobs(ctx, f.owner)
	require.NoError(t, err)
	require.Len(t, jobs, 3, "one row per Book preparation kind: %+v", jobs)
	byKind := make(map[domain.BookPreparationKind]domain.BookPreparationJob, len(jobs))
	for _, job := range jobs {
		byKind[job.Kind] = job
	}

	t.Run("a current member reports true", func(t *testing.T) {
		row := byKind[domain.BookPreparationKindClassical]
		require.Equal(t, classicalJobID, row.JobID)
		assert.Equal(t, f.classicalBookID, row.BookID)
		assert.True(t, row.BookInMyBooks)
	})

	t.Run("a Book removed from My Books keeps its rows but reports false", func(t *testing.T) {
		acquisition := byKind[domain.BookPreparationKindEPUBAcquisition]
		require.Equal(t, acquisitionJobID, acquisition.JobID)
		assert.Equal(t, f.epubBookID, acquisition.BookID)
		assert.False(t, acquisition.BookInMyBooks)

		analysisRow := byKind[domain.BookPreparationKindAnalysis]
		require.Equal(t, analysis.jobID, analysisRow.JobID)
		assert.Equal(t, analysis.bookID, analysisRow.BookID)
		assert.False(t, analysisRow.BookInMyBooks)
	})

	t.Run("the My Books route agrees with every flag", func(t *testing.T) {
		_, err := f.store.GetBookDetail(ctx, f.owner, f.classicalBookID)
		require.NoError(t, err)
		_, err = f.store.GetBookDetail(ctx, f.owner, f.epubBookID)
		require.ErrorIs(t, err, ErrNotFound)
		_, err = f.store.GetBookDetail(ctx, f.owner, analysis.bookID)
		require.ErrorIs(t, err, ErrNotFound)
	})
}

// TestListBookPreparationJobsNamesTheLibraryThatPushedEachBook proves the
// origin Activity shows: the library that last pushed the Book, read for every
// Book in one query, kept after the library is revoked, and empty for a Book
// that was never pushed.
func TestListBookPreparationJobsNamesTheLibraryThatPushedEachBook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)

	insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, f.classicalBookID,
		map[string]any{"reading_unit_key": f.readingUnitKey, "definition_revision": f.revision},
		"completed", time.Date(2026, time.November, 1, 10, 0, 0, 0, time.UTC))
	insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, f.epubBookID,
		nil, "completed", time.Date(2026, time.November, 2, 10, 0, 0, 0, time.UTC))
	analysis := insertFailedAnalysisJob(t, ctx, f.pool, f.store, f.owner, "Unpushed analysis book", 42, time.Date(2026, time.November, 3, 10, 0, 0, 0, time.UTC))

	libraryA, err := f.store.CreateCalibreLibrary(ctx, f.owner, "Library A", "origin-a", "key-a")
	require.NoError(t, err)
	libraryB, err := f.store.CreateCalibreLibrary(ctx, f.owner, "Library B", "origin-b", "key-b")
	require.NoError(t, err)
	push := func(bookID, libraryID string) {
		t.Helper()
		_, err := f.pool.Exec(ctx, `
			INSERT INTO book_push_provenance(owner_id, book_id, calibre_library_id) VALUES ($1, $2, $3)
			ON CONFLICT (owner_id, book_id) DO UPDATE SET calibre_library_id = excluded.calibre_library_id`,
			f.owner, bookID, libraryID)
		require.NoError(t, err)
	}
	origins := func() map[string]string {
		t.Helper()
		jobs, err := f.store.ListBookPreparationJobs(ctx, f.owner)
		require.NoError(t, err)
		byBook := map[string]string{}
		for _, job := range jobs {
			require.NotEmpty(t, job.BookID)
			byBook[job.BookID] = job.PushedFromLibrary
		}
		return byBook
	}

	push(f.epubBookID, libraryA.ID)
	got := origins()
	for _, id := range []string{f.epubBookID, f.classicalBookID, analysis.bookID} {
		require.Contains(t, got, id, "every Book has a row, so an empty origin is a read, not a missing job")
	}
	t.Run("a pushed Book names its library", func(t *testing.T) {
		require.Equal(t, "Library A", got[f.epubBookID])
	})
	t.Run("a Classical work has no origin", func(t *testing.T) {
		require.Empty(t, got[f.classicalBookID])
	})
	t.Run("a Book with no push provenance has no origin", func(t *testing.T) {
		require.Empty(t, got[analysis.bookID])
	})

	push(f.epubBookID, libraryB.ID)
	t.Run("a repushed Book names the library that last pushed it", func(t *testing.T) {
		require.Equal(t, "Library B", origins()[f.epubBookID])
	})

	require.NoError(t, f.store.RevokeCalibreLibrary(ctx, f.owner, libraryB.ID, time.Now()))
	t.Run("a revoked library still names its origin", func(t *testing.T) {
		require.Equal(t, "Library B", origins()[f.epubBookID])
	})
}

// insertPreparationRiverJob inserts one settled or live preparation job the way
// River records it. args may carry extra kind-specific arguments.
func insertPreparationRiverJob(t *testing.T, ctx context.Context, pool *pgxpool.Pool, kind, owner, bookID string, args map[string]any, state string, createdAt time.Time) int64 {
	t.Helper()
	jobArgs := map[string]any{"owner_id": owner, "book_id": bookID}
	maps.Copy(jobArgs, args)
	encoded, err := json.Marshal(jobArgs)
	require.NoError(t, err)
	var id int64
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO river_job(kind, args, state, queue, max_attempts, priority, attempt, created_at, finalized_at)
		VALUES ($1, $2::jsonb, $3::river_job_state, $1, 1, 1, 0, $4::timestamptz,
		        CASE WHEN $3 IN ('discarded', 'cancelled', 'completed') THEN $4::timestamptz ELSE NULL END)
		RETURNING id`,
		kind, encoded, state, createdAt).Scan(&id))
	return id
}

// preparationRowsFor returns the merged list's rows for one Book.
func preparationRowsFor(t *testing.T, jobs []domain.BookPreparationJob, bookID string) []domain.BookPreparationJob {
	t.Helper()
	var rows []domain.BookPreparationJob
	for _, job := range jobs {
		if job.BookID == bookID {
			rows = append(rows, job)
		}
	}
	return rows
}

// insertFailedAnalysisJob seeds one failed analysis job with its Book and
// source, returning the identities the /jobs row must carry. The River job is
// seeded for real, so its id is unique across every seeded job.
func insertFailedAnalysisJob(t *testing.T, ctx context.Context, pool *pgxpool.Pool, store *PostgresStore, owner, title string, progress int, createdAt time.Time) (job struct {
	jobID, displayNumber int64
	bookID, sourceID     string
}) {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner, Title: title,
		MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState:      domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	source, err := store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: owner, Language: "de", SourceIdentifier: "preparation-list-" + book.ID,
		Title: title, MediaType: "application/epub+zip", ContentHash: "sha256:preparation-list-" + book.ID,
		Content: []byte("Haus."), FullText: "Haus.",
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.EPUBUnitID(0, book.ID), Order: 0, SpineIndex: 0, ManifestID: book.ID,
		SourceHref: book.ID, ResolvedHref: book.ID, Text: "Haus.",
		EndOffset: 5, MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE source_materials SET book_id=$1 WHERE id=$2`, book.ID, source.ID)
	require.NoError(t, err)

	jobID := insertPreparationRiverJob(t, ctx, pool, "analysis", owner, book.ID,
		map[string]any{"source_material_id": source.ID}, "completed", createdAt)

	var revisionID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content, full_text)
		VALUES ($1, $2, 0, $3, $4, $5)
		RETURNING revision_id::text`,
		owner, source.ID, "legacy:preparation-list-"+book.ID, []byte("Haus."), "Haus.").Scan(&revisionID))
	var runID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO analysis_runs(owner_id, source_material_id, content_revision_id, snapshot_id,
			analyzer_name, analyzer_version, config_identity, state, failure_code, created_at)
		VALUES ($1, $2, $3, gen_random_uuid(), 'fake', '1', 'fake-identity', 'failed', 'dependency_parsing_unavailable', $4)
		RETURNING id::text`, owner, source.ID, revisionID, createdAt).Scan(&runID))
	const displayNumber int64 = 1
	_, err = pool.Exec(ctx, `
		INSERT INTO analysis_jobs(river_job_id, owner_id, source_material_id, content_hash, progress, display_number, analysis_run_id, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		jobID, owner, source.ID, "sha256:preparation-list-"+book.ID, progress, displayNumber, runID, createdAt)
	require.NoError(t, err)
	return struct {
		jobID, displayNumber int64
		bookID, sourceID     string
	}{jobID, displayNumber, book.ID, source.ID}
}

// seedJoinedLibraryFile seeds the durable facts an Unchanged Library file join
// leaves (ADR 0149): the Book's published analysis names its current content
// revision, and its current Library file names that same revision.
func seedJoinedLibraryFile(t *testing.T, ctx context.Context, f bookPreparationFailureFixture, title string) (bookID string) {
	t.Helper()
	book, err := f.store.CreateBook(ctx, domain.Book{
		OwnerID: f.owner, Title: title,
		MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState:      domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	source, err := f.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: f.owner, Language: "de", SourceIdentifier: "joined-" + book.ID, Title: title,
		MediaType: "application/epub+zip", Content: []byte("Haupttext."), FullText: "Haupttext.",
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.EPUBUnitID(0, book.ID), Order: 0, SpineIndex: 0, ManifestID: book.ID,
		SourceHref: book.ID, ResolvedHref: book.ID, Text: "Haupttext.",
		EndOffset: 10, MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `UPDATE source_materials SET book_id=$1 WHERE id=$2`, book.ID, source.ID)
	require.NoError(t, err)
	var snapshotID string
	require.NoError(t, f.pool.QueryRow(ctx,
		`SELECT current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`,
		f.owner, source.ID).Scan(&snapshotID))
	var runID, corpusID string
	require.NoError(t, f.pool.QueryRow(ctx, `
		INSERT INTO analysis_runs(owner_id, source_material_id, content_revision_id, snapshot_id,
			analyzer_name, analyzer_version, config_identity, state, completed_at)
		VALUES ($1, $2, $3, $4, 'test', '1', 'joined', 'completed', now())
		RETURNING id::text`, f.owner, source.ID, source.ContentRevisionID, snapshotID).Scan(&runID))
	artifactHash := "sha256:joined-" + book.ID
	require.NoError(t, f.store.PutArtifact(ctx, domain.NormalizedArtifact{
		ContentHash: artifactHash, Language: "de", SchemaVersion: "1",
		NormalizationProfile: "de", NormalizationVersion: "1", AnalyzerName: "test", AnalyzerVersion: "1",
	}, nil))
	require.NoError(t, f.pool.QueryRow(ctx, `
		INSERT INTO corpora(owner_id, source_material_id, artifact_hash, analysis_run_id, status)
		VALUES ($1, $2, $3, $4, 'complete')
		RETURNING id::text`, f.owner, source.ID, artifactHash, runID).Scan(&corpusID))
	_, err = f.pool.Exec(ctx, `UPDATE analysis_runs SET corpus_id=$1 WHERE owner_id=$2 AND id=$3`, corpusID, f.owner, runID)
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `
		INSERT INTO book_current_analyses(owner_id, book_id, source_material_id, analysis_run_id)
		VALUES ($1, $2, $3, $4)`, f.owner, book.ID, source.ID, runID)
	require.NoError(t, err)
	library, err := f.store.CreateCalibreLibrary(ctx, f.owner, "Shelf "+title, "shelf-"+book.ID, "keyhash")
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `
		INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, calibre_library_id, content_revision_id, became_current_at)
		VALUES ($1, $2, 'current', $3, $4, 10, $5, $6, now())`,
		f.owner, book.ID, strings.Repeat("a", 64), strings.Repeat("b", 32), library.ID, source.ContentRevisionID)
	require.NoError(t, err)
	return book.ID
}

// setPreparationRiverJobOutput records a result on a preparation job the way
// River stores recorded output.
func setPreparationRiverJobOutput(t *testing.T, ctx context.Context, pool *pgxpool.Pool, jobID int64, output domain.EPUBAcquisitionOutput) {
	t.Helper()
	encoded, err := json.Marshal(output)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE river_job SET metadata = jsonb_set(metadata, '{output}', $2::jsonb) WHERE id=$1`, jobID, encoded)
	require.NoError(t, err)
}

// TestListBookPreparationJobsAttributesAJoinToItsJob proves the result line
// belongs to the job that performed the join. An earlier completed preparation
// that left the same file current reports nothing, and neither does a job that
// has not completed.
func TestListBookPreparationJobsAttributesAJoinToItsJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)

	bookID := seedJoinedLibraryFile(t, ctx, f, "Joined book")
	earlierJobID := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, bookID,
		nil, "completed", time.Now().UTC().Add(-time.Hour))
	joinedJobID := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, bookID,
		nil, "completed", time.Now().UTC())
	setPreparationRiverJobOutput(t, ctx, f.pool, joinedJobID, domain.EPUBAcquisitionOutput{TextUnchanged: true})
	runningJobID := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, bookID,
		nil, "running", time.Now().UTC())

	jobs, err := f.store.ListBookPreparationJobs(ctx, f.owner)
	require.NoError(t, err)
	byJob := make(map[int64]domain.BookPreparationJob, len(jobs))
	for _, job := range jobs {
		byJob[job.JobID] = job
	}

	t.Run("the completed job that joined reports the unchanged text", func(t *testing.T) {
		require.True(t, byJob[joinedJobID].TextUnchanged)
	})
	t.Run("an earlier completed preparation is not credited with a later join", func(t *testing.T) {
		require.False(t, byJob[earlierJobID].TextUnchanged)
	})
	t.Run("a preparation that has not completed reports no result", func(t *testing.T) {
		require.False(t, byJob[runningJobID].TextUnchanged)
	})
}

// TestBooksInPreparationListsDistinctBooksWithLiveJobs proves the header
// pill's count: each Book with a queued or running preparation, acquisition or
// analysis job counts once, settled jobs never count, and an analysis job is
// read by its run and counts only while a River job for that run is live, the
// orphan rule the Book's evidence uses.
func TestBooksInPreparationListsDistinctBooksWithLiveJobs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)
	at := time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)
	count := func(t *testing.T) int {
		t.Helper()
		ids, err := f.store.BooksInPreparation(ctx, f.owner)
		require.NoError(t, err)
		return len(ids)
	}

	analysis := insertFailedAnalysisJob(t, ctx, f.pool, f.store, f.owner, "Analysis book", 0, at)
	insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, f.classicalBookID,
		map[string]any{"reading_unit_key": f.readingUnitKey, "definition_revision": f.revision}, "completed", at)
	insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, f.epubBookID, nil, "discarded", at)
	assert.Zero(t, count(t), "settled jobs and a failed run do not count")

	insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, f.epubBookID, nil, "available", at.Add(time.Minute))
	insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, f.epubBookID, nil, "running", at.Add(2*time.Minute))
	assert.Equal(t, 1, count(t), "two live jobs for one Book count once")

	insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, f.classicalBookID,
		map[string]any{"reading_unit_key": f.readingUnitKey, "definition_revision": f.revision}, "retryable", at.Add(time.Minute))
	assert.Equal(t, 2, count(t), "a retryable Classical preparation is still waiting")
	ids, err := f.store.BooksInPreparation(ctx, f.owner)
	require.NoError(t, err)
	expected := []string{f.epubBookID, f.classicalBookID}
	slices.Sort(expected)
	assert.Equal(t, expected, ids, "the ids of the Books, in id order")

	var runID string
	require.NoError(t, f.pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM analysis_jobs WHERE river_job_id = $1`, analysis.jobID).Scan(&runID))
	_, err = f.pool.Exec(ctx, `UPDATE analysis_runs SET state = 'running', failure_code = NULL WHERE id = $1`, runID)
	require.NoError(t, err)
	assert.Equal(t, 2, count(t), "an orphaned running run, with no live River job, is not in preparation")
	runJobID := insertPreparationRiverJob(t, ctx, f.pool, "analyze_corpus", f.owner, analysis.bookID, map[string]any{"run_id": runID}, "running", at)
	assert.Equal(t, 3, count(t), "a running analysis run counts its Book")
	_, err = f.pool.Exec(ctx, `UPDATE analysis_runs SET state = 'queued' WHERE id = $1`, runID)
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `UPDATE river_job SET state = 'retryable' WHERE id = $1`, runJobID)
	require.NoError(t, err)
	assert.Equal(t, 3, count(t), "a queued run whose River job will retry counts its Book")
	_, err = f.pool.Exec(ctx, `UPDATE river_job SET state = 'discarded', finalized_at = now() WHERE id = $1`, runJobID)
	require.NoError(t, err)
	assert.Equal(t, 2, count(t), "a queued run whose River job was discarded is orphaned")

	t.Run("a completed run counts while its finalization is live in River", func(t *testing.T) {
		_, err := f.pool.Exec(ctx, `UPDATE analysis_runs SET state = 'completed' WHERE id = $1`, runID)
		require.NoError(t, err)
		require.Equal(t, 2, count(t))
		_, err = f.pool.Exec(ctx, `
			INSERT INTO analysis_run_attempts(run_id, owner_id, source_material_id, attempt_number, river_job_id, state)
			VALUES ($1, $2, $3, 1, $4, 'running')`, runID, f.owner, analysis.sourceID, runJobID)
		require.NoError(t, err)
		assert.Equal(t, 2, count(t), "an open finalization attempt whose River job was discarded is orphaned")
		_, err = f.pool.Exec(ctx, `DELETE FROM analysis_run_attempts WHERE run_id = $1`, runID)
		require.NoError(t, err)
		finalizeJobID := insertPreparationRiverJob(t, ctx, f.pool, "analyze_corpus", f.owner, analysis.bookID, map[string]any{"run_id": runID}, "running", at)
		_, err = f.pool.Exec(ctx, `
			INSERT INTO analysis_run_attempts(run_id, owner_id, source_material_id, attempt_number, river_job_id, state)
			VALUES ($1, $2, $3, 1, $4, 'running')`, runID, f.owner, analysis.sourceID, finalizeJobID)
		require.NoError(t, err)
		assert.Equal(t, 3, count(t))
		_, err = f.pool.Exec(ctx, `UPDATE river_job SET state = 'discarded', finalized_at = now() WHERE id = $1`, finalizeJobID)
		require.NoError(t, err)
		assert.Equal(t, 2, count(t), "River settled the finalization the attempt row still calls running")
	})

	t.Run("a failed read reports the error", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := f.store.BooksInPreparation(cancelled, f.owner)
		require.Error(t, err)
	})

	t.Run("another owner counts none of them", func(t *testing.T) {
		other, err := f.store.CreateUser(ctx, "preparation-count-other-owner")
		require.NoError(t, err)
		ids, err := f.store.BooksInPreparation(ctx, other.ID)
		require.NoError(t, err)
		assert.Empty(t, ids)
	})
}

// TestListBookPreparationJobsReportsWhenEachJobFinished proves the timing the
// Activity timeline reads: a settled job reports when it finished and its
// latest attempt, from River for the preparation kinds and from the run's
// latest attempt for analysis, while a queued or running job has not finished.
func TestListBookPreparationJobsReportsWhenEachJobFinished(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBookPreparationFailureFixture(t, Migrate)
	at := time.Date(2026, time.December, 3, 5, 53, 34, 0, time.UTC)

	acquisitionJobID := insertPreparationRiverJob(t, ctx, f.pool, "epub_acquisition", f.owner, f.epubBookID, nil, "completed", at)
	_, err := f.pool.Exec(ctx, `UPDATE river_job SET attempt = 1, finalized_at = $2 WHERE id = $1`, acquisitionJobID, at.Add(time.Second))
	require.NoError(t, err)
	runningJobID := insertPreparationRiverJob(t, ctx, f.pool, "classical_preparation", f.owner, f.classicalBookID,
		map[string]any{"reading_unit_key": f.readingUnitKey, "definition_revision": f.revision}, "running", at)

	analysis := insertFailedAnalysisJob(t, ctx, f.pool, f.store, f.owner, "Timed analysis", 100, at)
	var runID string
	require.NoError(t, f.pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM analysis_jobs WHERE river_job_id = $1`, analysis.jobID).Scan(&runID))
	finished := at.Add(80*time.Minute + 12*time.Second)
	_, err = f.pool.Exec(ctx, `UPDATE analysis_runs SET state = 'completed', failure_code = NULL, attempt_count = 2, completed_at = $2 WHERE id = $1`, runID, finished.Add(-time.Minute))
	require.NoError(t, err)
	for attempt, state := range []string{"failed", "completed"} {
		attemptJobID := insertPreparationRiverJob(t, ctx, f.pool, "analysis", f.owner, analysis.bookID, nil, "completed", at)
		_, err = f.pool.Exec(ctx, `
			INSERT INTO analysis_run_attempts(run_id, owner_id, source_material_id, attempt_number, river_job_id, state, finalized_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, runID, f.owner, analysis.sourceID, attempt+1, attemptJobID, state, finished)
		require.NoError(t, err)
	}

	jobs, err := f.store.ListBookPreparationJobs(ctx, f.owner)
	require.NoError(t, err)
	byID := map[int64]domain.BookPreparationJob{}
	for _, job := range jobs {
		byID[job.JobID] = job
	}

	t.Run("a settled River job reports River's finish and attempt", func(t *testing.T) {
		row := byID[acquisitionJobID]
		require.NotNil(t, row.FinishedAt)
		assert.True(t, row.FinishedAt.Equal(at.Add(time.Second)))
		assert.Equal(t, 1, row.Attempt)
	})

	t.Run("a running job has not finished", func(t *testing.T) {
		assert.Nil(t, byID[runningJobID].FinishedAt)
	})

	t.Run("an analysis reports its latest attempt's finalization", func(t *testing.T) {
		row := byID[analysis.jobID]
		assert.Equal(t, domain.JobLifecycleCompleted, row.Lifecycle)
		assert.Equal(t, 2, row.Attempt)
		require.NotNil(t, row.FinishedAt)
		assert.True(t, row.FinishedAt.Equal(finished))
	})

	t.Run("a failure record with no job finished when it failed", func(t *testing.T) {
		require.NoError(t, f.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
			OwnerID: f.owner, BookID: f.epubBookID,
			Stage: domain.BookPreparationStageFetch, Code: domain.BookPreparationCodeSourceDownloadFailed,
		}))
		jobs, err := f.store.ListBookPreparationJobs(ctx, f.owner)
		require.NoError(t, err)
		var synthetic *domain.BookPreparationJob
		for i := range jobs {
			if jobs[i].JobID == 0 && jobs[i].BookID == f.epubBookID {
				synthetic = &jobs[i]
			}
		}
		require.NotNil(t, synthetic, "the record shows as its own failed row: %+v", jobs)
		require.NotNil(t, synthetic.FinishedAt)
		assert.True(t, synthetic.FinishedAt.Equal(synthetic.CreatedAt))
		assert.Zero(t, synthetic.Attempt)
	})
}
