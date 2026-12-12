package analysis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/jobstop"
	"github.com/justin-hayes/mouseion/internal/olaarchive"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

const (
	// ClassicalPreparationQueue is the dedicated serial queue classical Books
	// prepare on. It is never the shared analysis queue, so a whole-work move
	// never delays EPUB analysis.
	ClassicalPreparationQueue = "classical_preparation"

	// maxClassicalSourceBytes is the same 512 MiB hard ceiling the generator
	// applies to a pinned work file.
	maxClassicalSourceBytes int64 = 512 << 20

	// classicalPreparationTimeout bounds one download and preparation.
	classicalPreparationTimeout = 10 * time.Minute

	// classicalSourceIdleTimeout fails a pinned source body that makes no
	// progress, matching Catalog acquisition.
	classicalSourceIdleTimeout = 30 * time.Second
)

// liveJobStates are the River states in which an equivalent job still counts as
// pending work. A completed job never blocks the next submission or import.
var liveJobStates = []rivertype.JobState{
	rivertype.JobStateAvailable,
	rivertype.JobStatePending,
	rivertype.JobStateRunning,
	rivertype.JobStateRetryable,
	rivertype.JobStateScheduled,
}

// ErrWithdrawnClassicalDefinition refuses preparation of a Reading unit the
// running release no longer carries.
var ErrWithdrawnClassicalDefinition = errors.New("analysis: the Reading unit is no longer in the Classical catalog")

// ClassicalPreparationArgs names one Book and the definition revision to
// prepare. River uniqueness is scoped to the live states, so a completed run is
// a no-op and a failed or interrupted run can be submitted again.
type ClassicalPreparationArgs struct {
	OwnerID            string `json:"owner_id" river:"unique"`
	BookID             string `json:"book_id" river:"unique"`
	ReadingUnitKey     string `json:"reading_unit_key" river:"unique"`
	DefinitionRevision int    `json:"definition_revision" river:"unique"`
}

// Kind implements river.JobArgs.
func (ClassicalPreparationArgs) Kind() string { return ClassicalPreparationQueue }

// ClassicalPreparationStore is the persistence the preparation service and
// worker need. *persistence.PostgresStore implements it.
type ClassicalPreparationStore interface {
	LoadClassicalPreparationTarget(context.Context, string, string) (domain.ClassicalPreparationTarget, error)
	ClassicalPreparationComplete(context.Context, domain.ClassicalPreparationTarget) (bool, error)
	GetClassicalPreparationFailure(context.Context, string, string) (domain.ClassicalPreparationFailureRecord, bool, error)
	PutClassicalPreparationFailure(context.Context, domain.ClassicalPreparationFailureRecord) error
	ListLegacyLanguageRows(context.Context, string) ([]domain.LegacyLanguageRows, error)
	GetClassicalSource(context.Context, string) (domain.ClassicalSource, bool, error)
	PutClassicalSource(context.Context, domain.ClassicalSource) error
	PutClassicalPreparedDefinition(context.Context, domain.ClassicalPreparedDefinition) error
	HasReferenceTranslations(context.Context, string) (bool, error)
}

// ClassicalPreparationRegistrationStore is what registering the preparation
// worker needs: the worker's own store and the Greek import writer's store.
// *persistence.PostgresStore implements it.
type ClassicalPreparationRegistrationStore interface {
	ClassicalPreparationStore
	GreekImportStore
}

// ClassicalPreparationConfig supplies the release's reviewed layer pins and the
// acquisition bounds.
type ClassicalPreparationConfig struct {
	// Layers pins every upstream layer. Main passes the embedded release's
	// layers; tests supply a local layer server.
	Layers classical.Layers
	// Definitions are the release's reviewed Reading-unit definitions. A source
	// whose pin names several archive members (ola-conllu) reads them from
	// here, because the stored Reading unit keeps one file pin.
	Definitions []classical.Definition
	// HTTPClient fetches a pinned source. Nil uses a bounded default client.
	HTTPClient *http.Client
	// TempDir is where a source download is staged. Empty uses the system
	// temporary directory.
	TempDir string
	// IdleTimeout fails a pinned source body that makes no progress. Zero uses
	// the 30-second default; tests shorten it.
	IdleTimeout time.Duration
}

// WithClassicalPreparationStore supplies the store the To Read path uses to
// read a Book's definition and enqueue its preparation.
func (s *Service) WithClassicalPreparationStore(store ClassicalPreparationStore) *Service {
	if s != nil {
		s.classicalStore = store
	}
	return s
}

// WithClassicalGenerationStore supplies the reads the ensure-once generation
// submission uses. They are separate from preparation so the preparation seam
// keeps its one store dependency.
func (s *Service) WithClassicalGenerationStore(store ClassicalGenerationSubmissionStore) *Service {
	if s != nil {
		s.classicalGenerationStore = store
	}
	return s
}

// SubmitClassicalPreparation enqueues one ensure-once preparation job for a
// classical Book. A published analysis for the same definition revision,
// source pin and interpretation version is a no-op. A live duplicate reuses its
// job; a failed or interrupted run is submitted again and resumes.
func (s *Service) SubmitClassicalPreparation(ctx context.Context, owner, bookID string) (result domain.ClassicalPreparationHandle, err error) {
	if s == nil || s.pool == nil || s.client == nil || s.classicalStore == nil {
		return result, errors.New("analysis: classical preparation service is not configured")
	}
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(bookID) == "" {
		return result, errors.New("analysis: classical preparation owner and Book are required")
	}
	target, err := s.classicalStore.LoadClassicalPreparationTarget(ctx, owner, bookID)
	if err != nil {
		return result, err
	}
	if target.Withdrawn {
		s.recordRefusedPreparation(ctx, target)
		return result, ErrWithdrawnClassicalDefinition
	}
	submission, err := s.classicalPreparationSubmissionState(ctx, owner, bookID, target)
	if err != nil {
		return result, err
	}
	if handle, done := submissionHandle(submission); done {
		return handle, nil
	}

	store := s.store
	tx, err := store.Begin(ctx)
	if err != nil {
		return result, fmt.Errorf("begin classical preparation submission: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if err := store.LockClassicalPreparationTx(ctx, tx, owner, bookID); err != nil {
		return result, err
	}
	// Re-check under the lock so two To Read requests cannot both enqueue.
	submission, err = s.classicalPreparationSubmissionState(ctx, owner, bookID, target)
	if err != nil {
		return result, err
	}
	if handle, done := submissionHandle(submission); done {
		return handle, nil
	}
	inserted, err := s.client.InsertTx(ctx, tx, ClassicalPreparationArgs{
		OwnerID:            owner,
		BookID:             bookID,
		ReadingUnitKey:     target.ReadingUnitKey,
		DefinitionRevision: target.DefinitionRevision,
	}, &river.InsertOpts{
		Queue:       ClassicalPreparationQueue,
		MaxAttempts: 1,
		UniqueOpts: river.UniqueOpts{
			ByArgs:  true,
			ByQueue: true,
			// A completed job must not block the next submission: the job checks
			// the prepared-definition record and no-ops. Failed and interrupted
			// runs are submitted again.
			ByState: liveJobStates,
		},
	})
	if err != nil {
		return result, fmt.Errorf("enqueue classical preparation: %w", err)
	}
	if commitErr := tx.Commit(ctx); commitErr != nil {
		return result, commitErr
	}
	// A unique duplicate returns the existing live job so the learner sees one
	// preparation, not two.
	return domain.ClassicalPreparationHandle{JobID: inserted.Job.ID, Queued: true}, nil
}

// classicalPreparationSubmission is the outcome of the ensure-once and terminal
// checks that a submission performs before inserting a job.
type classicalPreparationSubmission struct {
	Complete bool
	Terminal bool
}

// recordRefusedPreparation keeps the withdrawn state visible on the jobs
// surface even though no River job exists for a refused submission. A failure
// to record it is not fatal: the current Reading unit already carries the
// withdrawn tombstone the learner surfaces read.
func (s *Service) recordRefusedPreparation(ctx context.Context, target domain.ClassicalPreparationTarget) {
	err := s.classicalStore.PutClassicalPreparationFailure(ctx, domain.ClassicalPreparationFailureRecord{
		OwnerID:            target.OwnerID,
		BookID:             target.BookID,
		ReadingUnitKey:     target.ReadingUnitKey,
		DefinitionRevision: target.DefinitionRevision,
		Stage:              domain.BookPreparationStageWithdrawn,
		Code:               domain.BookPreparationCodeClassicalWithdrawn,
	})
	if err != nil {
		// The Book's current Reading unit already carries the withdrawn
		// tombstone every learner surface reads, so this is best effort.
		log.Printf("mouseion: record refused classical preparation owner=%s book=%s code=%s",
			target.OwnerID, target.BookID, domain.BookPreparationCodeClassicalWithdrawn)
	}
}

// submissionHandle reports the settled outcome of a submission that must not
// insert a job.
func submissionHandle(submission classicalPreparationSubmission) (domain.ClassicalPreparationHandle, bool) {
	switch {
	case submission.Complete:
		return domain.ClassicalPreparationHandle{Complete: true}, true
	case submission.Terminal:
		return domain.ClassicalPreparationHandle{Terminal: true}, true
	}
	return domain.ClassicalPreparationHandle{}, false
}

// classicalPreparationSubmissionState applies the catalog precondition, the
// ensure-once check and the terminal source-failure check. Callers run it before
// and again under the submission lock.
func (s *Service) classicalPreparationSubmissionState(ctx context.Context, owner, bookID string, target domain.ClassicalPreparationTarget) (classicalPreparationSubmission, error) {
	if err := refuseClassicalPreparationOnLegacyRows(ctx, s.classicalStore); err != nil {
		return classicalPreparationSubmission{}, err
	}
	complete, err := s.classicalStore.ClassicalPreparationComplete(ctx, target)
	if err != nil {
		return classicalPreparationSubmission{}, err
	}
	if complete {
		return classicalPreparationSubmission{Complete: true}, nil
	}
	terminal, err := classicalPreparationTerminal(ctx, s.classicalStore, owner, bookID, target)
	if err != nil {
		return classicalPreparationSubmission{}, err
	}
	return classicalPreparationSubmission{Terminal: terminal}, nil
}

// refuseClassicalPreparationOnLegacyRows applies the installation-wide
// fail-closed catalog precondition to preparation as well as Add. Existing
// Books stay readable; no new preparation starts while legacy rows exist.
func refuseClassicalPreparationOnLegacyRows(ctx context.Context, store ClassicalPreparationStore) error {
	legacy, err := store.ListLegacyLanguageRows(ctx, classical.Language)
	if err != nil {
		return fmt.Errorf("inspect classical catalog legacy rows: %w", err)
	}
	if len(legacy) > 0 {
		return classical.ErrLegacyRows
	}
	return nil
}

// classicalPreparationTerminal reports a settled source refusal for exactly the
// current definition revision. Such a failure clears when a newer revision
// arrives, so it must not be retried against the same reviewed definition.
func classicalPreparationTerminal(ctx context.Context, store ClassicalPreparationStore, owner, bookID string, target domain.ClassicalPreparationTarget) (bool, error) {
	failure, found, err := store.GetClassicalPreparationFailure(ctx, owner, bookID)
	if err != nil || !found {
		return false, err
	}
	if failure.DefinitionRevision < target.DefinitionRevision {
		return false, nil
	}
	return failure.Stage == domain.BookPreparationStageSource ||
		failure.Stage == domain.BookPreparationStageWithdrawn, nil
}

// ClassicalPreparationFailure returns the stable stage and code to record for a
// failed preparation. It never returns error text, source text or Greek. The
// stage is read from the domain's one code-to-stage table.
func ClassicalPreparationFailure(err error) (domain.BookPreparationStage, domain.BookPreparationCode) {
	code := classicalPreparationFailureCode(err)
	if code == "" {
		return domain.BookPreparationStageNone, ""
	}
	return domain.ClassicalPreparationStageForCode(code), code
}

// classicalPreparationFailureCode maps a preparation error to the stable code
// recorded for it. Adapter refusals collapse to their one aggregate code, and
// an unrecognised import failure uses the import-stage code.
func classicalPreparationFailureCode(err error) domain.BookPreparationCode {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrWithdrawnClassicalDefinition):
		return domain.BookPreparationCodeClassicalWithdrawn
	case errors.Is(err, classical.ErrLegacyRows):
		return domain.BookPreparationCodeClassicalCatalogLegacyRows
	}
	if importErr, ok := errors.AsType[*classical.PreparationError](err); ok {
		switch importErr.Code {
		case domain.BookPreparationCodeSourceDownloadFailed,
			domain.BookPreparationCodeSourcePinMismatch,
			domain.BookPreparationCodeSourceOversize,
			domain.BookPreparationCodeSourceLayerUnknown:
			return importErr.Code
		case domain.BookPreparationCodeSourceFormatUnknown,
			domain.BookPreparationCodeSourceMalformed, domain.BookPreparationCodeSourceUnknownPOS,
			domain.BookPreparationCodeInterpretationUnknown, domain.BookPreparationCodeSentenceUnassigned,
			domain.BookPreparationCodeSentenceAmbiguous, domain.BookPreparationCodeCitationRangeEmpty:
			return domain.BookPreparationCodeSourceAdapterRefused
		case domain.BookPreparationCodeNone, domain.BookPreparationCodeCatalogEntryMissing,
			domain.BookPreparationCodeSourceAdapterRefused, domain.BookPreparationCodeSourceReadFailed,
			domain.BookPreparationCodeOpeningMissing, domain.BookPreparationCodeLibraryFileMissing,
			domain.BookPreparationCodeEPUBImportFailed, domain.BookPreparationCodeClassicalWithdrawn,
			domain.BookPreparationCodeClassicalCatalogLegacyRows, domain.BookPreparationCodeClassicalFailed,
			domain.BookPreparationCodeClassicalGenerationMismatch,
			domain.BookPreparationCodeClassicalGenerationFailed,
			domain.BookPreparationCodeDefinitionWithdrawn, domain.BookPreparationCodeAnalysisFailed,
			domain.BookPreparationCodeDependencyParsingUnavailable,
			domain.BookPreparationCodeAnalysisInterrupted:
		}
	}
	return domain.BookPreparationCodeClassicalFailed
}

// ClassicalPreparationWorker prepares one classical Book: it makes the pinned
// work file present, parses it, cuts the Book's Reading unit, stores only the
// unit text and publishes an ordinary analysis. It never calls the NLP service
// and never enqueues analyze_corpus.
type ClassicalPreparationWorker struct {
	river.WorkerDefaults[ClassicalPreparationArgs]

	Store   ClassicalPreparationStore
	Writer  ancientgreek.ImportWriter
	Client  jobInserter
	Config  ClassicalPreparationConfig
	mu      sync.Mutex
	cached  *ancientgreek.ParsedWork
	cacheID string
}

// Timeout bounds one preparation job.
func (w *ClassicalPreparationWorker) Timeout(*river.Job[ClassicalPreparationArgs]) time.Duration {
	return classicalPreparationTimeout
}

// Work implements river.Worker.
func (w *ClassicalPreparationWorker) Work(ctx context.Context, job *river.Job[ClassicalPreparationArgs]) (err error) {
	if w == nil || w.Store == nil {
		return errors.New("analysis: classical preparation store is required")
	}
	if w.Writer == nil {
		return errors.New("analysis: classical preparation writer is required")
	}
	target, err := w.Store.LoadClassicalPreparationTarget(ctx, job.Args.OwnerID, job.Args.BookID)
	if err != nil {
		return err
	}
	defer func() {
		// A shutdown is not a preparation failure: River runs the job again.
		if err != nil && !jobstop.CancelledByClientStop(ctx) {
			w.recordFailure(ctx, target, err)
		}
	}()
	if target.Withdrawn {
		return ErrWithdrawnClassicalDefinition
	}
	if err := refuseClassicalPreparationOnLegacyRows(ctx, w.Store); err != nil {
		return err
	}
	complete, err := w.Store.ClassicalPreparationComplete(ctx, target)
	if err != nil {
		return err
	}
	if complete {
		logClassicalPreparation("complete", target, 0, 0)
		w.ensureTranslationImport(ctx, target)
		return nil
	}
	parsed, err := w.parsedWork(ctx, target)
	if err != nil {
		return err
	}
	definition := targetDefinition(target)
	unit, err := parsed.CutUnit(definition)
	if err != nil {
		return err
	}
	written, err := w.Writer.WriteImportedAnalysis(ctx, ancientgreek.ImportWriteRequest{
		OwnerID:         target.OwnerID,
		BookID:          target.BookID,
		Definition:      definition,
		SourceBytes:     unit.SourceBytes,
		FullText:        unit.FullText,
		UnitID:          unit.UnitID,
		UnitTitle:       target.WorkTitle,
		Result:          unit.Result,
		SyntaxState:     unit.SyntaxState,
		NativeTagScheme: unit.NativeTagScheme,
		AnalyzerName:    unit.AnalyzerName,
		AnalyzerVersion: unit.AnalyzerVersion,
		ConfigIdentity:  unit.ConfigIdentity,
		RiverJobID:      riverJobID(job),
	})
	if err != nil {
		return err
	}
	if err := w.Store.PutClassicalPreparedDefinition(ctx, domain.ClassicalPreparedDefinition{
		OwnerID:               target.OwnerID,
		BookID:                target.BookID,
		ReadingUnitKey:        target.ReadingUnitKey,
		DefinitionRevision:    target.DefinitionRevision,
		SourceFileSHA256:      target.SourceFileSHA256,
		InterpretationVersion: target.InterpretationVersion,
		AnalysisRunID:         written.RunID,
	}); err != nil {
		return err
	}
	logClassicalPreparation("published", target, unit.Report.Sentences, unit.Report.Tokens)
	// Translation import is deliberately after the published analysis and is
	// best effort from here: a missing translation never un-publishes a Book,
	// and the learner sees no separate translation state.
	w.ensureTranslationImport(ctx, target)
	return nil
}

// ensureTranslationImport starts the separate, non-blocking translation import
// when the definition pins a translation and the installation has no rows for
// that pin yet. A failure to check or enqueue is logged and ignored, because the
// Book is already analyzed and translation failure must not affect it.
func (w *ClassicalPreparationWorker) ensureTranslationImport(ctx context.Context, target domain.ClassicalPreparationTarget) {
	if w.Client == nil || !target.HasTranslation() {
		return
	}
	exists, err := w.Store.HasReferenceTranslations(ctx, target.TranslationFileSHA256)
	if err != nil {
		log.Printf("mouseion: check reference translation pin=%s: %v", target.TranslationFileSHA256, err)
		return
	}
	if exists {
		return
	}
	if _, err := w.Client.Insert(ctx, ClassicalTranslationArgs{
		Layer:         target.TranslationLayer,
		FileName:      target.TranslationFileName,
		Size:          target.TranslationFileSize,
		SHA256:        target.TranslationFileSHA256,
		CitationStart: target.TranslationCitationStart,
		CitationEnd:   target.TranslationCitationEnd,
		Language:      targetLanguage(target),
	}, &river.InsertOpts{
		Queue:       ClassicalTranslationQueue,
		MaxAttempts: classicalTranslationMaxAttempts,
		UniqueOpts: river.UniqueOpts{
			ByArgs:  true,
			ByQueue: true,
			ByState: liveJobStates,
		},
	}); err != nil {
		log.Printf("mouseion: enqueue reference translation pin=%s: %v", target.TranslationFileSHA256, err)
	}
}

// recordFailure writes one stable failure outcome for the Book and logs only
// identifiers, counts and codes. It never logs the error text, which could carry
// source detail, and it never logs Greek.
func (w *ClassicalPreparationWorker) recordFailure(ctx context.Context, target domain.ClassicalPreparationTarget, err error) {
	stage, code := ClassicalPreparationFailure(err)
	if stage == domain.BookPreparationStageNone {
		return
	}
	record := domain.ClassicalPreparationFailureRecord{
		OwnerID:            target.OwnerID,
		BookID:             target.BookID,
		ReadingUnitKey:     target.ReadingUnitKey,
		DefinitionRevision: target.DefinitionRevision,
		Stage:              stage,
		Code:               code,
	}
	if putErr := w.Store.PutClassicalPreparationFailure(ctx, record); putErr != nil {
		log.Printf("mouseion: record classical preparation failure owner=%s book=%s unit=%s revision=%d stage=%s code=%s",
			target.OwnerID, target.BookID, target.ReadingUnitKey, target.DefinitionRevision, stage, code)
		return
	}
	log.Printf("mouseion: classical preparation failed owner=%s book=%s unit=%s revision=%d stage=%s code=%s",
		target.OwnerID, target.BookID, target.ReadingUnitKey, target.DefinitionRevision, stage, code)
}

// parsedWork makes the Book's pinned source present and parses it with the
// adapter its source format names. A single-file format downloads and stores
// one file; an archive format reads its pinned members by range.
func (w *ClassicalPreparationWorker) parsedWork(ctx context.Context, target domain.ClassicalPreparationTarget) (*ancientgreek.ParsedWork, error) {
	if target.SourceFormat == classical.SourceFormatOLACoNLLU {
		return w.parseArchiveSource(ctx, target)
	}
	data, err := w.sourceBytes(ctx, target)
	if err != nil {
		return nil, err
	}
	return w.parse(target, data)
}

// parseArchiveSource fetches the Work's CoNLL-U and Citation members from the
// pinned archive and parses them. The members are not stored: the published
// analysis is the Book's durable evidence, and a later preparation fetches
// again.
func (w *ClassicalPreparationWorker) parseArchiveSource(ctx context.Context, target domain.ClassicalPreparationTarget) (*ancientgreek.ParsedWork, error) {
	cacheID := target.SourceFileSHA256 + "\x00" + target.InterpretationVersion
	if pin, ok := w.Config.sourcePin(target); ok {
		shas := make([]string, len(pin.Members))
		for i, member := range pin.Members {
			shas[i] = member.SHA256
		}
		cacheID += "\x00" + strings.Join(shas, "\x00")
	}
	w.mu.Lock()
	if w.cached != nil && w.cacheID == cacheID {
		defer w.mu.Unlock()
		return w.cached, nil
	}
	w.mu.Unlock()
	members, err := w.Config.fetchArchiveMembers(ctx, target, classicalPreparationTimeout)
	if err != nil {
		return nil, err
	}
	parsed, err := ancientgreek.ParseOlaSource(members[0], members[1])
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cached, w.cacheID = parsed, cacheID
	return parsed, nil
}

// sourceBytes returns the verified pinned work file, from the installation
// store when present or from a fresh download otherwise. Every use verifies the
// bytes again, so a corrupted row is never parsed.
func (w *ClassicalPreparationWorker) sourceBytes(ctx context.Context, target domain.ClassicalPreparationTarget) ([]byte, error) {
	stored, found, err := w.Store.GetClassicalSource(ctx, target.SourceFileSHA256)
	if err != nil {
		return nil, err
	}
	if found {
		// The stored row's own size is the published file's size. A pending
		// Analysis update may already have put a newer size on the Reading unit,
		// while generation must still cut the stored published bytes.
		if err := verifyClassicalSource(stored.Content, stored.Size, target.SourceFileSHA256); err != nil {
			return nil, err
		}
		return stored.Content, nil
	}
	data, err := w.Config.fetchPinnedSource(ctx, target.SourceLayer, target.SourceFileName, target.SourceFileSize, target.SourceFileSHA256, classicalPreparationTimeout)
	if err != nil {
		return nil, err
	}
	if err := w.Store.PutClassicalSource(ctx, domain.ClassicalSource{
		SHA256:   target.SourceFileSHA256,
		Layer:    target.SourceLayer,
		FileName: target.SourceFileName,
		Size:     int64(len(data)),
		Content:  data,
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// fetchPinnedSource fetches one reviewed layer file into the acquisition temp
// directory, verifies its pinned size and digest while streaming, and returns
// its bytes. Both Classical workers share it, so the request setup, size
// ceiling and no-progress watchdog exist once.
func (c ClassicalPreparationConfig) fetchPinnedSource(ctx context.Context, layerKey, fileName string, size int64, digest string, timeout time.Duration) (data []byte, err error) {
	layer, ok := c.Layers.Layer(layerKey)
	if !ok {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceLayerUnknown}
	}
	if size > maxClassicalSourceBytes {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceOversize}
	}
	sourceURL, err := classicalSourceURL(layer.BaseURL, fileName)
	if err != nil {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceLayerUnknown}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, http.NoBody)
	if err != nil {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceDownloadFailed}
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	staged, err := download.Fetch(ctx, client, request, download.Options{
		Dir:         c.TempDir,
		Limit:       size,
		Expected:    &download.Expectation{Size: size, Digest: digest},
		IdleTimeout: c.sourceIdleTimeout(),
		Timeout:     timeout,
		CheckResponse: func(response *http.Response) error {
			if response.StatusCode != http.StatusOK {
				return fmt.Errorf("analysis: pinned source returned %s", response.Status)
			}
			return nil
		},
	})
	if err != nil {
		return nil, classicalDownloadError(err)
	}
	defer func() {
		if removeErr := os.Remove(staged.Path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove classical source temp file: %w", removeErr))
		}
	}()
	data, err = os.ReadFile(staged.Path)
	if err != nil {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceDownloadFailed}
	}
	return data, nil
}

// errArchiveRange marks a response that is not the requested byte range. It is
// a pin failure: the server did not return the reviewed member, and the body
// is never read, so a mirror that ignores Range cannot cost a full download.
var errArchiveRange = errors.New("analysis: archive server did not return the requested range")

// fetchArchiveMembers reads the Reading unit's pinned archive members in pin
// order, each by its own Range request and verified against its pin.
func (c ClassicalPreparationConfig) fetchArchiveMembers(ctx context.Context, target domain.ClassicalPreparationTarget, timeout time.Duration) ([][]byte, error) {
	layer, ok := c.Layers.Layer(target.SourceLayer)
	if !ok || layer.FetchKind != classical.FetchKindArchiveRange {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceLayerUnknown}
	}
	pin, ok := c.sourcePin(target)
	if !ok {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourcePinMismatch}
	}
	members := make([][]byte, 0, len(pin.Members))
	for _, member := range pin.Members {
		data, err := c.fetchArchiveMember(ctx, layer, member, timeout)
		if err != nil {
			return nil, err
		}
		members = append(members, data)
	}
	return members, nil
}

// sourcePin finds the release's pin for the target's Reading unit, provided it
// is the very pin the stored unit records and names two members.
func (c ClassicalPreparationConfig) sourcePin(target domain.ClassicalPreparationTarget) (classical.SourcePin, bool) {
	for _, definition := range c.Definitions {
		if definition.Key == target.ReadingUnitKey && definition.Source.SHA256 == target.SourceFileSHA256 && len(definition.Source.Members) == 2 {
			return definition.Source, true
		}
	}
	return classical.SourcePin{}, false
}

// fetchArchiveMember requests one member's byte window with HTTP Range,
// requires a 206 response whose Content-Range is exactly the requested range,
// then inflates and verifies the member.
func (c ClassicalPreparationConfig) fetchArchiveMember(ctx context.Context, layer classical.Layer, member classical.ArchiveMember, timeout time.Duration) (data []byte, err error) {
	if member.Size > maxClassicalSourceBytes {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceOversize}
	}
	start, end, err := olaarchive.Window(member, layer.ArchiveSize)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, layer.ArchiveURL, http.NoBody)
	if err != nil {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceDownloadFailed}
	}
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	// Identity encoding keeps the byte offsets of the archive itself.
	request.Header.Set("Accept-Encoding", "identity")
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	staged, err := download.Fetch(ctx, client, request, download.Options{
		Dir:         c.TempDir,
		Limit:       end - start + 1,
		IdleTimeout: c.sourceIdleTimeout(),
		Timeout:     timeout,
		CheckResponse: func(response *http.Response) error {
			want := fmt.Sprintf("bytes %d-%d/%d", start, end, layer.ArchiveSize)
			if response.StatusCode != http.StatusPartialContent || response.Header.Get("Content-Range") != want {
				return errArchiveRange
			}
			return nil
		},
	})
	if err != nil {
		if errors.Is(err, download.ErrTooLarge) {
			// A 206 body longer than the window asked for is not the pinned
			// archive, so it is a pin failure, not an oversize file (#2679).
			return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourcePinMismatch}
		}
		return nil, classicalDownloadError(err)
	}
	defer func() {
		if removeErr := os.Remove(staged.Path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove classical source temp file: %w", removeErr))
		}
	}()
	window, err := os.ReadFile(staged.Path)
	if err != nil {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceDownloadFailed}
	}
	if int64(len(window)) != end-start+1 {
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourcePinMismatch}
	}
	return olaarchive.Extract(window, member)
}

func (c ClassicalPreparationConfig) sourceIdleTimeout() time.Duration {
	if c.IdleTimeout > 0 {
		return c.IdleTimeout
	}
	return classicalSourceIdleTimeout
}

// classicalDownloadError maps the shared helper's failure kinds onto the
// import codes the Classical workers and failure reporting already use.
func classicalDownloadError(err error) error {
	switch {
	case errors.Is(err, download.ErrTooLarge):
		return &classical.PreparationError{Code: domain.BookPreparationCodeSourceOversize}
	case errors.Is(err, download.ErrMismatch), errors.Is(err, errArchiveRange):
		return &classical.PreparationError{Code: domain.BookPreparationCodeSourcePinMismatch}
	default:
		return &classical.PreparationError{Code: domain.BookPreparationCodeSourceDownloadFailed}
	}
}

// parse reuses the last parsed work file when the pin and interpretation
// version match. Parse results are not stored across restarts.
func (w *ClassicalPreparationWorker) parse(target domain.ClassicalPreparationTarget, data []byte) (*ancientgreek.ParsedWork, error) {
	cacheID := target.SourceFileSHA256 + "\x00" + target.InterpretationVersion
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cached != nil && w.cacheID == cacheID {
		return w.cached, nil
	}
	parsed, err := parseClassicalSource(target.SourceFormat, data)
	if err != nil {
		return nil, err
	}
	w.cached, w.cacheID = parsed, cacheID
	return parsed, nil
}

// parseClassicalSource chooses the import adapter by the definition's source
// format, so a later reader adapter adds an adapter rather than reshaping the
// job.
func parseClassicalSource(format string, data []byte) (*ancientgreek.ParsedWork, error) {
	switch format {
	case classical.SourceFormatOGACoNLLU:
		return ancientgreek.ParseOgaSource(data)
	default:
		return nil, &classical.PreparationError{Code: domain.BookPreparationCodeSourceFormatUnknown}
	}
}

// targetDefinition converts a reconciled target into the domain definition the
// adapter and writer consume.
func targetDefinition(target domain.ClassicalPreparationTarget) domain.ReadingUnitDefinition {
	return domain.ReadingUnitDefinition{
		Key:                   target.ReadingUnitKey,
		Language:              targetLanguage(target),
		WorkTitle:             target.WorkTitle,
		WorkAuthor:            target.WorkAuthor,
		OriginalTitle:         target.OriginalTitle,
		EditionLabel:          target.EditionLabel,
		CitationStart:         target.CitationStart,
		CitationEnd:           target.CitationEnd,
		SourceFileName:        target.SourceFileName,
		SourceFileSize:        target.SourceFileSize,
		SourceFileSHA256:      target.SourceFileSHA256,
		InterpretationVersion: target.InterpretationVersion,
	}
}

// targetLanguage is the classical language of the target's Reading unit. A
// target that records none is Ancient Greek, the language every Reading unit
// had before Latin.
func targetLanguage(target domain.ClassicalPreparationTarget) string {
	if target.Language != "" {
		return target.Language
	}
	return classical.Language
}

// verifyClassicalSource rechecks a stored or downloaded file against its
// reviewed pin.
func verifyClassicalSource(data []byte, size int64, digest string) error {
	if int64(len(data)) > size {
		return &classical.PreparationError{Code: domain.BookPreparationCodeSourceOversize}
	}
	if int64(len(data)) != size {
		return &classical.PreparationError{Code: domain.BookPreparationCodeSourcePinMismatch}
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != digest {
		return &classical.PreparationError{Code: domain.BookPreparationCodeSourcePinMismatch}
	}
	return nil
}

// classicalSourceURL joins a reviewed layer base URL and one pinned file name.
func classicalSourceURL(baseURL, fileName string) (string, error) {
	base, err := url.Parse(baseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", errors.New("analysis: layer base URL is invalid")
	}
	if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
	}
	reference, err := url.Parse(fileName)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(reference).String(), nil
}

// AddClassicalPreparationWorker registers the serial worker on a River worker
// set and returns it, so main can attach the River client used to enqueue the
// separate translation import. clock stamps the Study planner trigger a
// publication queues: the server passes the wall clock, and a test may fix it.
func AddClassicalPreparationWorker(workers *river.Workers, store ClassicalPreparationRegistrationStore, config ClassicalPreparationConfig, clock func() time.Time) *ClassicalPreparationWorker {
	writer := NewGreekImportWriter(store)
	writer.Clock = clock
	worker := &ClassicalPreparationWorker{Store: store, Writer: writer, Config: config}
	if err := river.AddWorkerSafely(workers, worker); err != nil {
		log.Printf("mouseion: register classical preparation worker: %v", err)
	}
	return worker
}

// logClassicalPreparation records identifiers, counts and a state word only.
// It never logs a Book title, source text or Greek.
func logClassicalPreparation(state string, target domain.ClassicalPreparationTarget, sentences, tokens int) {
	log.Printf("mouseion: classical preparation %s owner=%s book=%s unit=%s revision=%d sentences=%d tokens=%d",
		state, target.OwnerID, target.BookID, target.ReadingUnitKey, target.DefinitionRevision, sentences, tokens)
}

// riverJobID is the River job id, or zero when the job carries no row (a test
// calling Work directly).
func riverJobID(job *river.Job[ClassicalPreparationArgs]) int64 {
	if job == nil || job.JobRow == nil {
		return 0
	}
	return job.ID
}
