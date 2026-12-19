package analysis

import (
	"context"
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type acquisitionStoreStub struct {
	book      domain.MyBook
	bookErr   error
	books     []domain.MyBook
	bookCalls int
	records   []domain.EPUBAcquisitionFailureRecord
	recordErr error
	clears    []string
	clearErr  error
	outputs   []domain.EPUBAcquisitionOutput
	outputErr error
}

func (s *acquisitionStoreStub) GetBookDetail(context.Context, string, string) (domain.MyBook, error) {
	if s.bookErr != nil {
		return domain.MyBook{}, s.bookErr
	}
	index := s.bookCalls
	s.bookCalls++
	if index < len(s.books) {
		return s.books[index], nil
	}
	return s.book, nil
}

func (*acquisitionStoreStub) GetSourceContentRevisionContent(context.Context, string, string) ([]byte, error) {
	return nil, nil
}

func (s *acquisitionStoreStub) RecordEPUBAcquisitionFailure(_ context.Context, record domain.EPUBAcquisitionFailureRecord) error {
	s.records = append(s.records, record)
	return s.recordErr
}

func (s *acquisitionStoreStub) ClearEPUBAcquisitionFailure(_ context.Context, owner, bookID string) error {
	s.clears = append(s.clears, owner+"/"+bookID)
	return s.clearErr
}

func (s *acquisitionStoreStub) RecordEPUBAcquisitionOutput(_ context.Context, _ int64, output domain.EPUBAcquisitionOutput) error {
	s.outputs = append(s.outputs, output)
	return s.outputErr
}

type acquisitionInserterStub struct {
	result *rivertype.JobInsertResult
	err    error
	args   river.JobArgs
	opts   *river.InsertOpts
}

func (s *acquisitionInserterStub) Insert(_ context.Context, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	s.args, s.opts = args, opts
	return s.result, s.err
}

// acquisitionFilesStub is the Library file persistence the worker reads. A
// zero value has no pending file.
type acquisitionFilesStub struct {
	file              domain.LibraryFile
	err               error
	completeCalls     int
	completedRevision string
}

func (s *acquisitionFilesStub) GetPendingLibraryFile(context.Context, string, string) (domain.LibraryFile, error) {
	if s.err != nil {
		return domain.LibraryFile{}, s.err
	}
	if s.file.SHA256 == "" {
		return domain.LibraryFile{}, domain.ErrNotFound
	}
	return s.file, nil
}

func (s *acquisitionFilesStub) CompleteLibraryFile(_ context.Context, _, _ string, _ domain.LibraryFile, revisionID string) (string, error) {
	s.completeCalls++
	s.completedRevision = revisionID
	return "", nil
}

func (*acquisitionFilesStub) JoinUnchangedLibraryFile(context.Context, string, string, string, string, domain.LibraryFile) (bool, string, error) {
	return false, "", nil
}

func libraryStub(files *acquisitionFilesStub) *LibraryFileAcquisition {
	return &LibraryFileAcquisition{Files: files}
}

type acquisitionAnalysisStub struct {
	calls    int
	sourceID string
	err      error
}

func (s *acquisitionAnalysisStub) SubmitAnalysis(_ context.Context, _, sourceID string) (domain.AnalysisJobHandle, error) {
	s.calls++
	s.sourceID = sourceID
	return domain.AnalysisJobHandle{ID: 42}, s.err
}

func TestEPUBAcquisitionArgsKindAndTimeout(t *testing.T) {
	t.Parallel()
	assert.Equal(t, EPUBAcquisitionQueue, (EPUBAcquisitionArgs{}).Kind())
	worker := &EPUBAcquisitionWorker{}
	assert.Equal(t, epubAcquisitionTimeout, worker.Timeout(nil))
}

func TestSubmitEPUBAcquisitionRefusesAnUnconfiguredOrIncompleteSubmission(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		service  *Service
		owner    string
		bookID   string
		inserter *acquisitionInserterStub
		wantErr  string
	}{
		{name: "nil service", service: nil, owner: "owner", bookID: "book"},
		{name: "no inserter", service: NewService(nil, nil), owner: "owner", bookID: "book"},
		{
			name: "missing owner", service: &Service{acquisitionInserter: &acquisitionInserterStub{}},
			owner: " ", bookID: "book",
		},
		{
			name: "missing Book", service: &Service{acquisitionInserter: &acquisitionInserterStub{}},
			owner: "owner", bookID: " ",
		},
		{
			name:    "insert failed",
			service: &Service{acquisitionInserter: &acquisitionInserterStub{err: errors.New("river down")}},
			owner:   "owner", bookID: "book", wantErr: "river down",
		},
		{
			name:    "no job returned",
			service: &Service{acquisitionInserter: &acquisitionInserterStub{}},
			owner:   "owner", bookID: "book", wantErr: "River returned no job",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := tt.service.SubmitEPUBAcquisition(context.Background(), tt.owner, tt.bookID)
			require.Error(t, err)
			if tt.wantErr != "" {
				assert.Contains(t, err.Error(), tt.wantErr)
			}
		})
	}
}

func TestSubmitEPUBAcquisitionCarriesOwnerAndBookOnce(t *testing.T) {
	t.Parallel()
	inserter := &acquisitionInserterStub{result: &rivertype.JobInsertResult{Job: &rivertype.JobRow{ID: 91}}}
	service := &Service{acquisitionInserter: inserter}

	handle, err := service.SubmitEPUBAcquisition(context.Background(), "owner", "book")

	require.NoError(t, err)
	assert.Equal(t, int64(91), handle.JobID)
	args, ok := inserter.args.(EPUBAcquisitionArgs)
	require.True(t, ok)
	assert.Equal(t, "owner", args.OwnerID)
	assert.Equal(t, "book", args.BookID)
	require.NotNil(t, inserter.opts)
	assert.Equal(t, EPUBAcquisitionQueue, inserter.opts.Queue)
	assert.Equal(t, 1, inserter.opts.MaxAttempts)
}

func TestEPUBAcquisitionWorkerRefusesMissingCollaborators(t *testing.T) {
	t.Parallel()
	job := &river.Job[EPUBAcquisitionArgs]{}
	tests := []struct {
		name   string
		worker *EPUBAcquisitionWorker
	}{
		{name: "nil worker", worker: nil},
		{name: "store", worker: &EPUBAcquisitionWorker{}},
		{name: "Library files", worker: &EPUBAcquisitionWorker{Store: &acquisitionStoreStub{}, Analysis: &acquisitionAnalysisStub{}}},
		{name: "analysis", worker: &EPUBAcquisitionWorker{Store: &acquisitionStoreStub{}, Library: libraryStub(&acquisitionFilesStub{})}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Error(t, tt.worker.Work(context.Background(), job))
		})
	}
}

func TestEPUBAcquisitionWorkerSkipBranches(t *testing.T) {
	t.Parallel()
	toRead := domain.MyBook{Book: domain.Book{ID: "book", LanguageTag: "de"}, ReadingBucket: domain.ReadingBucketToRead}
	tests := []struct {
		name      string
		store     *acquisitionStoreStub
		wantSkip  bool
		wantError bool
	}{
		{name: "missing Book", store: &acquisitionStoreStub{bookErr: domain.ErrNotFound}, wantSkip: true},
		{name: "detail read failed", store: &acquisitionStoreStub{bookErr: errors.New("database down")}, wantError: true},
		{name: "Read Book in Reading", store: &acquisitionStoreStub{book: domain.MyBook{Book: domain.Book{ID: "book"}, ReadingBucket: domain.ReadingBucketRead}}},
		{name: "no language", store: &acquisitionStoreStub{book: domain.MyBook{Book: domain.Book{ID: "book"}, ReadingBucket: domain.ReadingBucketToRead}}},
		{name: "To Read Book, the Current reading included", store: &acquisitionStoreStub{book: toRead}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			worker := &EPUBAcquisitionWorker{Store: tt.store}
			skip, err := worker.skip(context.Background(), "owner", "book")
			if tt.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantSkip, skip)
		})
	}
}

func TestEPUBAcquisitionWorkerAcquireBranches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		files      *acquisitionFilesStub
		wantRecord bool
		wantErr    error
	}{
		{name: "Library file lookup failed", files: &acquisitionFilesStub{err: errors.New("database down")}},
		{name: "never pushed", files: &acquisitionFilesStub{}, wantRecord: true, wantErr: ErrNoLibraryFile},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := &acquisitionStoreStub{}
			worker := &EPUBAcquisitionWorker{Store: store, Library: libraryStub(tt.files), Analysis: &acquisitionAnalysisStub{}}
			err := worker.acquireAndSubmit(context.Background(), "owner", "book", 0)
			require.Error(t, err)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			}
			assert.Equal(t, tt.wantRecord, len(store.records) == 1)
			assert.Empty(t, store.clears)
		})
	}
}

func TestEPUBAcquisitionWorkerRecordsPushGuidanceForANeverPushedBook(t *testing.T) {
	t.Parallel()
	store := &acquisitionStoreStub{}
	analysis := &acquisitionAnalysisStub{}
	worker := &EPUBAcquisitionWorker{Store: store, Library: libraryStub(&acquisitionFilesStub{}), Analysis: analysis}

	err := worker.acquireAndSubmit(context.Background(), "owner", "book", 0)

	require.ErrorIs(t, err, ErrNoLibraryFile)
	require.Len(t, store.records, 1)
	record := store.records[0]
	assert.Equal(t, domain.BookPreparationStageEntry, record.Stage)
	assert.Equal(t, domain.BookPreparationCodeCatalogEntryMissing, record.Code)
	assert.Zero(t, analysis.calls, "nothing is analysed")
}

// sequencedDetailStore returns configured Book detail reads in order, so a
// worker's reload before and after an import can be exercised separately.
type sequencedDetailStore struct {
	*acquisitionStoreStub
	details    []domain.MyBook
	detailErrs []error
	next       int
}

func (s *sequencedDetailStore) GetBookDetail(context.Context, string, string) (domain.MyBook, error) {
	index := s.next
	s.next++
	if index < len(s.detailErrs) && s.detailErrs[index] != nil {
		return domain.MyBook{}, s.detailErrs[index]
	}
	if index < len(s.details) {
		return s.details[index], nil
	}
	return domain.MyBook{}, nil
}

func TestEPUBAcquisitionWorkerPrepareLibraryFileReportsReloadErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		store      *sequencedDetailStore
		wantImport bool
	}{
		{
			name:  "before import",
			store: &sequencedDetailStore{acquisitionStoreStub: &acquisitionStoreStub{}, detailErrs: []error{errors.New("reload before import failed")}},
		},
		{
			name: "after import",
			store: &sequencedDetailStore{
				acquisitionStoreStub: &acquisitionStoreStub{},
				details:              []domain.MyBook{{Book: domain.Book{LanguageTag: "de"}}},
				detailErrs:           []error{nil, errors.New("reload after import failed")},
			},
			wantImport: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			files := &acquisitionFilesStub{file: domain.LibraryFile{SHA256: "abc"}}
			imports := 0
			worker := &EPUBAcquisitionWorker{
				Store: tt.store,
				Library: &LibraryFileAcquisition{
					Files: files,
					Read:  func(context.Context, string) ([]byte, error) { return []byte("epub"), nil },
					Import: func(context.Context, string, string, string, epub.LocalFile) (epub.ImportResult, error) {
						imports++
						return epub.ImportResult{Source: domain.SourceMaterial{ID: "imported-source", ContentRevisionID: "imported-revision"}}, nil
					},
				},
				Analysis: &acquisitionAnalysisStub{},
			}

			_, _, err := worker.prepareLibraryFile(context.Background(), "owner", "book", files.file)

			t.Run("the reload error is reported", func(t *testing.T) {
				require.ErrorContains(t, err, "reload")
			})
			t.Run("the import runs only when the initial reload succeeded", func(t *testing.T) {
				if tt.wantImport {
					require.Equal(t, 1, imports)
				} else {
					require.Zero(t, imports)
				}
			})
			t.Run("it never completes the Library file", func(t *testing.T) {
				require.Zero(t, files.completeCalls)
			})
			t.Run("it records no acquisition failure", func(t *testing.T) {
				require.Empty(t, tt.store.records)
			})
		})
	}
}

func TestEPUBAcquisitionWorkerSubmitAnalysisBranches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		store       *acquisitionStoreStub
		analysis    *acquisitionAnalysisStub
		sourceID    string
		revisionID  string
		wantError   bool
		wantCalls   int
		wantRecords int
	}{
		{name: "reload failed", store: &acquisitionStoreStub{bookErr: errors.New("database down")}, sourceID: "imported-source", revisionID: "imported-revision", wantError: true},
		{name: "no current source", store: &acquisitionStoreStub{}, sourceID: "imported-source", revisionID: "imported-revision", wantError: true, wantRecords: 1},
		{name: "no imported source", store: &acquisitionStoreStub{book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "current-source", ContentRevisionID: "imported-revision"}}}}, sourceID: "", revisionID: "imported-revision", wantError: true},
		{name: "current source differs", store: &acquisitionStoreStub{book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "current-source", ContentRevisionID: "imported-revision"}}}}, sourceID: "imported-source", revisionID: "imported-revision", wantError: true, wantRecords: 1},
		{name: "current revision differs", store: &acquisitionStoreStub{book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "imported-source", ContentRevisionID: "other-revision"}}}}, sourceID: "imported-source", revisionID: "imported-revision", wantError: true, wantRecords: 1},
		{name: "analysis failed", store: &acquisitionStoreStub{book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "imported-source", ContentRevisionID: "imported-revision"}}}}, analysis: &acquisitionAnalysisStub{err: errors.New("analysis unavailable")}, sourceID: "imported-source", revisionID: "imported-revision", wantError: true, wantCalls: 1},
		{name: "submitted", store: &acquisitionStoreStub{book: domain.MyBook{Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "imported-source", ContentRevisionID: "imported-revision"}}}}, sourceID: "imported-source", revisionID: "imported-revision", wantCalls: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.analysis == nil {
				tt.analysis = &acquisitionAnalysisStub{}
			}
			worker := &EPUBAcquisitionWorker{Store: tt.store, Analysis: tt.analysis}
			err := worker.submitAnalysis(context.Background(), "owner", "book", tt.sourceID, tt.revisionID)
			t.Run("the submission outcome is reported", func(t *testing.T) {
				if tt.wantError {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
				}
			})
			t.Run("the analysis call names only the imported source", func(t *testing.T) {
				require.Equal(t, tt.wantCalls, tt.analysis.calls)
				if tt.wantCalls > 0 {
					require.Equal(t, tt.sourceID, tt.analysis.sourceID)
				}
			})
			t.Run("a mismatched source or revision records the acquisition failure", func(t *testing.T) {
				require.Len(t, tt.store.records, tt.wantRecords)
			})
		})
	}
}

func TestEPUBAcquisitionWorkerRejectsAnImportOtherThanTheBooksCurrentRevision(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		imported    epub.ImportResult
		reloaded    domain.MyBook
		wantMessage string
	}{
		{
			name:        "another source became current",
			imported:    epub.ImportResult{Source: domain.SourceMaterial{ID: "imported-source", ContentRevisionID: "imported-revision"}},
			reloaded:    domain.MyBook{Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "other-source", ContentRevisionID: "imported-revision"}}},
			wantMessage: "not the Book's current source revision",
		},
		{
			name:        "another revision became current",
			imported:    epub.ImportResult{Source: domain.SourceMaterial{ID: "imported-source", ContentRevisionID: "imported-revision"}},
			reloaded:    domain.MyBook{Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "imported-source", ContentRevisionID: "other-revision"}}},
			wantMessage: "not the Book's current source revision",
		},
		{
			name:        "no current source",
			imported:    epub.ImportResult{Source: domain.SourceMaterial{ID: "imported-source", ContentRevisionID: "imported-revision"}},
			reloaded:    domain.MyBook{},
			wantMessage: "not the Book's current source revision",
		},
		{
			name:        "import produced no revision",
			imported:    epub.ImportResult{Source: domain.SourceMaterial{ID: "imported-source"}},
			reloaded:    domain.MyBook{Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "imported-source", ContentRevisionID: "imported-revision"}}},
			wantMessage: "produced no current content revision",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			files := &acquisitionFilesStub{file: domain.LibraryFile{SHA256: "abc"}}
			store := &acquisitionStoreStub{books: []domain.MyBook{
				{Book: domain.Book{LanguageTag: "de"}},
				tt.reloaded,
			}}
			worker := &EPUBAcquisitionWorker{
				Store: store,
				Library: &LibraryFileAcquisition{
					Files: files,
					Read:  func(context.Context, string) ([]byte, error) { return []byte("epub"), nil },
					Import: func(context.Context, string, string, string, epub.LocalFile) (epub.ImportResult, error) {
						return tt.imported, nil
					},
				},
				Analysis: &acquisitionAnalysisStub{},
			}

			_, _, err := worker.prepareLibraryFile(context.Background(), "owner", "book", files.file)

			t.Run("the mismatch is reported", func(t *testing.T) {
				require.ErrorContains(t, err, tt.wantMessage)
			})
			t.Run("the failure is recorded as a retryable import failure", func(t *testing.T) {
				require.Len(t, store.records, 1)
				require.Equal(t, domain.BookPreparationStageImport, store.records[0].Stage)
				require.Equal(t, domain.BookPreparationCodeEPUBImportFailed, store.records[0].Code)
			})
			t.Run("the Library file is not completed", func(t *testing.T) {
				require.Zero(t, files.completeCalls)
			})
		})
	}
}

func TestEPUBAcquisitionWorkerRecordsAWriteFailure(t *testing.T) {
	t.Parallel()
	store := &acquisitionStoreStub{recordErr: errors.New("database down")}
	worker := &EPUBAcquisitionWorker{Store: store}

	worker.recordFailure(context.Background(), "owner", "book", epub.ErrInvalidEPUB)

	require.Len(t, store.records, 1)
	assert.Equal(t, domain.BookPreparationStageSource, store.records[0].Stage)
	assert.Equal(t, domain.BookPreparationCodeSourceFormatUnknown, store.records[0].Code)
}

func TestClassifyAcquisitionFailure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err   error
		stage domain.BookPreparationStage
		code  domain.BookPreparationCode
	}{
		{err: ErrNoLibraryFile, stage: domain.BookPreparationStageEntry, code: domain.BookPreparationCodeCatalogEntryMissing},
		{err: ErrLibraryFileMissing, stage: domain.BookPreparationStageFetch, code: domain.BookPreparationCodeLibraryFileMissing},
		{err: epub.ErrInvalidEPUB, stage: domain.BookPreparationStageSource, code: domain.BookPreparationCodeSourceFormatUnknown},
		{err: epub.ErrRetainedSizeLimit, stage: domain.BookPreparationStageSource, code: domain.BookPreparationCodeSourceOversize},
		{err: epub.ImportError{Err: errors.New("persist")}, stage: domain.BookPreparationStageImport, code: domain.BookPreparationCodeEPUBImportFailed},
		{err: epub.ImportError{Err: epub.ErrInvalidEPUB}, stage: domain.BookPreparationStageSource, code: domain.BookPreparationCodeSourceFormatUnknown},
		{err: errors.New("unexpected"), stage: domain.BookPreparationStageImport, code: domain.BookPreparationCodeEPUBImportFailed},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			t.Parallel()
			stage, code := classifyAcquisitionFailure(tt.err)
			assert.Equal(t, tt.stage, stage)
			assert.Equal(t, tt.code, code)
		})
	}
}

func TestEPUBAcquisitionWorkerStoppedForShutdownRecordsNoFailure(t *testing.T) {
	t.Parallel()
	run := func(cause error) *acquisitionStoreStub {
		store := &acquisitionStoreStub{}
		worker := &EPUBAcquisitionWorker{
			Store: store,
			Library: &LibraryFileAcquisition{
				Files: &acquisitionFilesStub{file: domain.LibraryFile{SHA256: "abc"}},
				Read:  func(context.Context, string) ([]byte, error) { return nil, errors.New("library file read interrupted") },
			},
			Analysis: &acquisitionAnalysisStub{},
		}
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(cause)
		require.Error(t, worker.acquireAndSubmit(ctx, "owner", "book", 0))
		return store
	}
	t.Run("a shutdown records no failure", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, run(errors.New("stop initiated")).records)
	})
	t.Run("a user cancel still records the failure", func(t *testing.T) {
		t.Parallel()
		require.Len(t, run(river.ErrJobCancelledRemotely).records, 1)
	})
}
