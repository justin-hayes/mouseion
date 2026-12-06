package analysis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classicalepub"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

// ClassicalGenerationQueue is the serial queue generation shares with Classical
// preparation. A generation job is its own kind, but it never runs beside a
// preparation for the same installation.
const ClassicalGenerationQueue = ClassicalPreparationQueue

// ErrClassicalGenerationTextMismatch refuses to write a device file whose cut
// no longer equals the published sentences. Such a file would break Highlight
// and Lookup matching, so the job writes nothing.
var ErrClassicalGenerationTextMismatch = errors.New("analysis: the classical cut does not match the published sentences")

// ClassicalGenerationArgs names one Book's generation job. RunID keys
// uniqueness so a newer publication can queue its own generation while an older
// one still runs.
type ClassicalGenerationArgs struct {
	OwnerID string `json:"owner_id" river:"unique"`
	BookID  string `json:"book_id" river:"unique"`
	RunID   string `json:"run_id" river:"unique"`
}

// Kind implements river.JobArgs.
func (ClassicalGenerationArgs) Kind() string { return "generate_classical_library_file" }

// InsertOpts makes a generation job unique per publication while it waits or
// runs. A failed job is re-enqueued by Activity's Retry (#3411).
func (ClassicalGenerationArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       ClassicalGenerationQueue,
		MaxAttempts: 1,
		UniqueOpts:  river.UniqueOpts{ByArgs: true, ByQueue: true, ByState: liveJobStates},
	}
}

// ClassicalGenerationHandle reports the outcome of one ensure-once generation
// submission. Queued names the live job, including a duplicate the enqueue
// reused. NotReady means preparation has not finished; Current means the
// current content revision already has a generated file. Either way there is
// nothing to queue.
type ClassicalGenerationHandle struct {
	JobID    int64
	Queued   bool
	NotReady bool
	Current  bool
}

// ClassicalGenerationSubmissionStore is the persistence the ensure-once
// generation submission needs: the preparation target, the prepared definition
// behind the published analysis, and whether that revision already has a file.
type ClassicalGenerationSubmissionStore interface {
	LoadClassicalPreparationTarget(context.Context, string, string) (domain.ClassicalPreparationTarget, error)
	LoadClassicalGenerationTarget(context.Context, string, string) (domain.ClassicalGenerationTarget, error)
	HasCurrentGeneratedLibraryFile(context.Context, string, string) (bool, error)
}

// SubmitClassicalGeneration enqueues one ensure-once generation job for a
// prepared classical Book whose current content revision has no generated
// Library file. The startup catch-up uses it as both backfill and crash
// recovery. A live duplicate reuses its job, so a queued or running generation
// is never enqueued twice.
func (s *Service) SubmitClassicalGeneration(ctx context.Context, owner, bookID string) (result ClassicalGenerationHandle, err error) {
	if s == nil || s.pool == nil || s.client == nil || s.classicalGenerationStore == nil {
		return result, errors.New("analysis: classical generation service is not configured")
	}
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(bookID) == "" {
		return result, errors.New("analysis: classical generation owner and Book are required")
	}
	target, err := s.classicalGenerationStore.LoadClassicalPreparationTarget(ctx, owner, bookID)
	if err != nil {
		return result, err
	}
	if target.Withdrawn {
		return result, ErrWithdrawnClassicalDefinition
	}
	if handle, done, err := s.classicalGenerationSettled(ctx, owner, bookID); done || err != nil {
		return handle, err
	}
	return s.insertClassicalGeneration(ctx, owner, bookID)
}

// classicalGenerationSettled applies the ensure-once checks that queue nothing:
// preparation has not published an analysis with a prepared definition, or the
// current content revision already has a generated file. Eligibility reads the
// published analysis, not the definition revision, so a translation-pin-only
// revision still gets its missing file.
func (s *Service) classicalGenerationSettled(ctx context.Context, owner, bookID string) (ClassicalGenerationHandle, bool, error) {
	_, err := s.classicalGenerationStore.LoadClassicalGenerationTarget(ctx, owner, bookID)
	if errors.Is(err, domain.ErrNotFound) {
		return ClassicalGenerationHandle{NotReady: true}, true, nil
	}
	if err != nil {
		return ClassicalGenerationHandle{}, false, err
	}
	hasFile, err := s.classicalGenerationStore.HasCurrentGeneratedLibraryFile(ctx, owner, bookID)
	if err != nil {
		return ClassicalGenerationHandle{}, false, err
	}
	if hasFile {
		return ClassicalGenerationHandle{Current: true}, true, nil
	}
	return ClassicalGenerationHandle{}, false, nil
}

// insertClassicalGeneration re-checks eligibility under the per-Book lock and
// inserts the job in the same transaction, keyed to the current analysis run.
func (s *Service) insertClassicalGeneration(ctx context.Context, owner, bookID string) (result ClassicalGenerationHandle, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return result, fmt.Errorf("begin classical generation submission: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 472))`, owner+":"+bookID); err != nil {
		return result, fmt.Errorf("lock classical generation submission: %w", err)
	}
	// Re-check under the lock so two submissions cannot both enqueue, and so a
	// publication that landed meanwhile is the one the job is keyed to.
	current, err := s.classicalGenerationStore.LoadClassicalGenerationTarget(ctx, owner, bookID)
	if errors.Is(err, domain.ErrNotFound) {
		return ClassicalGenerationHandle{NotReady: true}, nil
	}
	if err != nil {
		return result, err
	}
	hasFile, err := s.classicalGenerationStore.HasCurrentGeneratedLibraryFile(ctx, owner, bookID)
	if err != nil {
		return result, err
	}
	if hasFile {
		return ClassicalGenerationHandle{Current: true}, nil
	}
	opts := (ClassicalGenerationArgs{}).InsertOpts()
	inserted, err := s.client.InsertTx(ctx, tx, ClassicalGenerationArgs{
		OwnerID: owner,
		BookID:  bookID,
		RunID:   current.AnalysisRunID,
	}, &opts)
	if err != nil {
		return result, fmt.Errorf("enqueue classical generation: %w", err)
	}
	if commitErr := tx.Commit(ctx); commitErr != nil {
		return result, commitErr
	}
	return ClassicalGenerationHandle{JobID: inserted.Job.ID, Queued: true}, nil
}

// ClassicalGenerationStore is the persistence the generation job needs: the
// preparation target and source path, the current analysis, the published
// sentences, the Library file write and the failure code it records on its own
// River job.
type ClassicalGenerationStore interface {
	ClassicalPreparationStore
	LoadClassicalGenerationTarget(context.Context, string, string) (domain.ClassicalGenerationTarget, error)
	ListUnitSentenceTexts(context.Context, string, string, string, string) ([]string, error)
	StoreGeneratedLibraryFile(context.Context, domain.GeneratedLibraryFile) (domain.GeneratedLibraryFileWrite, error)
	LibraryFileReferenced(context.Context, string) (bool, error)
	RecordClassicalGenerationFailure(context.Context, int64, domain.BookPreparationCode) error
}

// classicalGenerationInserter is the insert-only River client that queues a
// generation from inside the publication transaction. It has no workers and
// never connects.
var classicalGenerationInserter = sync.OnceValues(func() (*river.Client[pgx.Tx], error) {
	return river.NewClient(riverpgxv5.New(nil), &river.Config{})
})

// EnqueueClassicalGenerationTx queues generation for a classical Book in
// Reading in the caller's transaction, so it is durable exactly when the
// analysis publishes. A Book that is not in Reading queues nothing.
func EnqueueClassicalGenerationTx(ctx context.Context, tx pgx.Tx, owner, book, run string) error {
	_, err := enqueueClassicalGenerationTx(ctx, tx, owner, book, run)
	return err
}

// enqueueClassicalGenerationTx inserts the job and reports its id, zero when
// the Book is not in Reading.
func enqueueClassicalGenerationTx(ctx context.Context, tx pgx.Tx, owner, book, run string) (int64, error) {
	var eligible bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1
		FROM book_reading_units bru
		JOIN book_membership m ON m.owner_id = bru.owner_id AND m.book_id = bru.book_id AND m.state = 'active'
		WHERE bru.owner_id = $1 AND bru.book_id = $2)`, owner, book).Scan(&eligible); err != nil {
		return 0, fmt.Errorf("check Book in Reading for classical generation: %w", err)
	}
	if !eligible {
		return 0, nil
	}
	client, err := classicalGenerationInserter()
	if err != nil {
		return 0, fmt.Errorf("create classical generation inserter: %w", err)
	}
	inserted, err := client.InsertTx(ctx, tx, ClassicalGenerationArgs{OwnerID: owner, BookID: book, RunID: run}, nil)
	if err != nil {
		return 0, fmt.Errorf("enqueue classical generation for Book %s: %w", book, err)
	}
	return inserted.Job.ID, nil
}

// RetryClassicalGeneration re-enqueues generation for a failed device file. It
// loads the Book, re-checks the definition, and writes nothing when the
// definition is withdrawn: the caller reports the stable definition_withdrawn
// code instead. A Book whose published analysis already has its current file
// queues nothing, because only a confirmed Analysis update may replace a file.
func (s *Service) RetryClassicalGeneration(ctx context.Context, owner, bookID string) (result ClassicalGenerationHandle, err error) {
	if s == nil || s.pool == nil || s.classicalGenerationStore == nil {
		return result, errors.New("analysis: classical generation retry is not configured")
	}
	target, err := s.classicalGenerationStore.LoadClassicalPreparationTarget(ctx, owner, bookID)
	if err != nil {
		return result, err
	}
	if target.Withdrawn {
		return result, ErrWithdrawnClassicalDefinition
	}
	current, err := s.classicalGenerationStore.LoadClassicalGenerationTarget(ctx, owner, bookID)
	if err != nil {
		return result, err
	}
	hasFile, err := s.classicalGenerationStore.HasCurrentGeneratedLibraryFile(ctx, owner, bookID)
	if err != nil {
		return result, err
	}
	if hasFile {
		return ClassicalGenerationHandle{Current: true}, nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return result, fmt.Errorf("begin classical generation retry: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	jobID, err := enqueueClassicalGenerationTx(ctx, tx, owner, bookID, current.AnalysisRunID)
	if err != nil {
		return result, err
	}
	if jobID == 0 {
		// The Book is no longer in Reading; there is nothing to make a device
		// file for. A queued job already waiting is left to run.
		return result, tx.Commit(ctx)
	}
	return ClassicalGenerationHandle{JobID: jobID, Queued: true}, tx.Commit(ctx)
}

// ClassicalGenerationWorker generates and stores one classical Book's device
// file from the cut that published its current analysis.
type ClassicalGenerationWorker struct {
	river.WorkerDefaults[ClassicalGenerationArgs]

	Store  ClassicalGenerationStore
	Files  libraryfile.Dir
	Config ClassicalPreparationConfig

	source ClassicalPreparationWorker
}

// AddClassicalGenerationWorker registers the generation worker on the serial
// classical queue.
func AddClassicalGenerationWorker(workers *river.Workers, store *persistence.PostgresStore, config ClassicalPreparationConfig, files libraryfile.Dir) *ClassicalGenerationWorker {
	worker := newClassicalGenerationWorker(store, config, files)
	if err := river.AddWorkerSafely(workers, worker); err != nil {
		log.Printf("mouseion: register classical generation worker: %v", err)
	}
	return worker
}

// newClassicalGenerationWorker wires the cut path the preparation worker uses,
// so generation never parses the pinned source a second way.
func newClassicalGenerationWorker(store ClassicalGenerationStore, config ClassicalPreparationConfig, files libraryfile.Dir) *ClassicalGenerationWorker {
	worker := &ClassicalGenerationWorker{Store: store, Files: files, Config: config}
	worker.source = ClassicalPreparationWorker{Store: store, Config: config}
	return worker
}

// Timeout bounds one generation job.
func (w *ClassicalGenerationWorker) Timeout(*river.Job[ClassicalGenerationArgs]) time.Duration {
	return classicalPreparationTimeout
}

// Work implements river.Worker.
func (w *ClassicalGenerationWorker) Work(ctx context.Context, job *river.Job[ClassicalGenerationArgs]) (err error) {
	if w == nil || w.Store == nil {
		return errors.New("analysis: classical generation store is required")
	}
	defer func() {
		if err != nil {
			w.recordFailure(ctx, job, err)
		}
	}()
	target, err := w.Store.LoadClassicalPreparationTarget(ctx, job.Args.OwnerID, job.Args.BookID)
	if err != nil {
		return err
	}
	if target.Withdrawn {
		// A withdrawn definition keeps the file it has and gets no new one.
		return ErrWithdrawnClassicalDefinition
	}
	current, err := w.Store.LoadClassicalGenerationTarget(ctx, target.OwnerID, target.BookID)
	if err != nil {
		return err
	}
	unit, err := w.cut(ctx, publishedCutTarget(target, current))
	if err != nil {
		return err
	}
	published, err := w.Store.ListUnitSentenceTexts(ctx, target.OwnerID, current.AnalysisRunID, current.CorpusID, unit.UnitID)
	if err != nil {
		return err
	}
	if !cutMatchesPublished(unit, published) {
		return ErrClassicalGenerationTextMismatch
	}
	data, textRanges, err := w.generateBytes(target, unit)
	if err != nil {
		return err
	}
	return w.store(ctx, target, current, data, textRanges)
}

// store keeps the generated bytes, with each text spine file's unit range, and
// makes them the Book's current file. The identical bytes already current write
// nothing; a replacement removes the old bytes only when no Library file row
// references them.
func (w *ClassicalGenerationWorker) store(ctx context.Context, target domain.ClassicalPreparationTarget, current domain.ClassicalGenerationTarget, data []byte, textRanges []classicalepub.TextRange) error {
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if err := w.Files.KeepBytes(data, sha); err != nil {
		return err
	}
	write, err := w.Store.StoreGeneratedLibraryFile(ctx, domain.GeneratedLibraryFile{
		OwnerID:           target.OwnerID,
		BookID:            target.BookID,
		SHA256:            sha,
		DocumentDigest:    download.PartialMD5Of(data),
		Size:              int64(len(data)),
		ContentRevisionID: current.ContentRevisionID,
		GeneratorVersion:  classicalepub.GeneratorVersion,
		TextRanges:        libraryFileTextRanges(textRanges),
	})
	if err != nil {
		return err
	}
	if write.Unchanged {
		log.Printf("mouseion: classical generation kept the current file owner=%s book=%s unit=%s generator=%s",
			target.OwnerID, target.BookID, target.ReadingUnitKey, classicalepub.GeneratorVersion)
		return nil
	}
	if write.SupersededSHA != "" && write.SupersededSHA != sha {
		// The old bytes leave only when no Library file row, of any owner, still
		// references them. A failed cleanup never fails a stored file: the row is
		// committed and the feed serves it.
		if err := w.Files.RemoveUnreferenced(ctx, write.SupersededSHA, w.Store.LibraryFileReferenced); err != nil {
			log.Printf("mouseion: remove superseded Library file owner=%s book=%s: %v", target.OwnerID, target.BookID, err)
		}
	}
	log.Printf("mouseion: classical generation stored owner=%s book=%s unit=%s revision=%d size=%d generator=%s",
		target.OwnerID, target.BookID, target.ReadingUnitKey, target.DefinitionRevision, len(data), classicalepub.GeneratorVersion)
	return nil
}

// recordFailure writes the stable code to the job and logs identifiers only.
// The Book's preparation state is never touched: a failed device file must not
// fail the Book.
func (w *ClassicalGenerationWorker) recordFailure(ctx context.Context, job *river.Job[ClassicalGenerationArgs], err error) {
	code := ClassicalGenerationFailureCode(err)
	// A synthetic job in a unit test carries no River row, so there is nowhere
	// to record the code.
	if job.JobRow != nil {
		if recordErr := w.Store.RecordClassicalGenerationFailure(context.WithoutCancel(ctx), job.ID, code); recordErr != nil {
			log.Printf("mouseion: record classical generation failure owner=%s book=%s: %v",
				job.Args.OwnerID, job.Args.BookID, recordErr)
		}
	}
	// Never error or source text.
	log.Printf("mouseion: classical generation failed owner=%s book=%s code=%s",
		job.Args.OwnerID, job.Args.BookID, code)
}

// generateBytes renders the EPUB from the cut the job verified and the source
// layer's credit, with the unit range each text spine file holds.
func (w *ClassicalGenerationWorker) generateBytes(target domain.ClassicalPreparationTarget, unit ancientgreek.PreparedUnit) ([]byte, []classicalepub.TextRange, error) {
	credit, ok := w.Config.Layers.TextCredit(target.SourceLayer)
	if !ok {
		return nil, nil, fmt.Errorf("generate classical EPUB: source layer %q declares no imprint credit", target.SourceLayer)
	}
	definition := targetDefinition(target)
	data, textRanges, err := classicalepub.Generate(classicalepub.Input{
		Unit:                  unit,
		Key:                   target.ReadingUnitKey,
		Language:              definition.Language,
		WorkTitle:             target.WorkTitle,
		WorkAuthor:            target.WorkAuthor,
		OriginalTitle:         target.OriginalTitle,
		EditionLabel:          target.EditionLabel,
		SourceFileName:        target.SourceFileName,
		SourceFileSHA256:      target.SourceFileSHA256,
		InterpretationVersion: target.InterpretationVersion,
		Credit:                credit,
		ConstituentBooks:      target.ConstituentBooks,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("generate classical EPUB: %w", err)
	}
	return data, textRanges, nil
}

// libraryFileTextRanges converts the generator's ranges to the record the store
// writes with the Library file row.
func libraryFileTextRanges(ranges []classicalepub.TextRange) []domain.LibraryFileTextRange {
	stored := make([]domain.LibraryFileTextRange, len(ranges))
	for index, textRange := range ranges {
		stored[index] = domain.LibraryFileTextRange{
			SpineIndex:  textRange.SpineIndex,
			StartOffset: int64(textRange.StartOffset), //nolint:gosec // a unit's rune offsets are far below int64's maximum.
			EndOffset:   int64(textRange.EndOffset),   //nolint:gosec // a unit's rune offsets are far below int64's maximum.
		}
	}
	return stored
}

// publishedCutTarget pins the cut to the source and interpretation version that
// produced the published analysis. A pending Analysis update may already have
// rewritten the Reading unit's newer pin; cutting that would not reproduce the
// published sentences and must never fail the file with the mismatch code.
func publishedCutTarget(target domain.ClassicalPreparationTarget, current domain.ClassicalGenerationTarget) domain.ClassicalPreparationTarget {
	target.SourceFileSHA256 = current.SourceFileSHA256
	target.InterpretationVersion = current.InterpretationVersion
	target.DefinitionRevision = current.DefinitionRevision
	if current.SourceFileName != "" {
		target.SourceFileName = current.SourceFileName
	}
	return target
}

// cut acquires and cuts through the preparation path.
func (w *ClassicalGenerationWorker) cut(ctx context.Context, target domain.ClassicalPreparationTarget) (ancientgreek.PreparedUnit, error) {
	if w.source.Store == nil {
		return ancientgreek.PreparedUnit{}, errors.New("analysis: classical generation cut source is not configured")
	}
	parsed, err := w.source.parsedWork(ctx, target)
	if err != nil {
		return ancientgreek.PreparedUnit{}, err
	}
	return parsed.CutUnit(targetDefinition(target))
}

// cutMatchesPublished reports whether the cut's sentences are exactly the
// published sentence_text values, in order.
func cutMatchesPublished(unit ancientgreek.PreparedUnit, published []string) bool {
	if len(unit.Result.Sentences) != len(published) {
		return false
	}
	for i, sentence := range unit.Result.Sentences {
		if sentence.Text != published[i] {
			return false
		}
	}
	return true
}

// ClassicalGenerationFailureCode maps a generation error to the stable code
// Activity reports (#3411). It never includes error text or source text.
func ClassicalGenerationFailureCode(err error) domain.BookPreparationCode {
	switch {
	case errors.Is(err, ErrClassicalGenerationTextMismatch):
		return domain.BookPreparationCodeClassicalGenerationMismatch
	case errors.Is(err, ErrWithdrawnClassicalDefinition):
		return domain.BookPreparationCodeDefinitionWithdrawn
	default:
		return domain.BookPreparationCodeClassicalGenerationFailed
	}
}
