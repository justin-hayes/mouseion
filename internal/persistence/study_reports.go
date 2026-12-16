package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// CreateStudyReport records a Study report of the card the learner was shown:
// the word's current Study material, or the Review context it rotated to
// (ADR 0157 §12). The word is locked first, as a grade locks it, so a card
// answered since it was shown is domain.ErrStudyStale. Reporting the same
// material again while its report is open returns that report. The word's
// scheduling state is never touched. ErrNotFound means the word is not the
// learner's.
func (s *PostgresStore) CreateStudyReport(ctx context.Context, owner string, record domain.StudyReportRecord) (domain.StudyReport, error) {
	if _, ok := domain.ParseStudyReportKind(string(record.Kind)); !ok {
		return domain.StudyReport{}, fmt.Errorf("create study report: unknown kind %q", record.Kind)
	}
	if !record.ValidContext() {
		return domain.StudyReport{}, fmt.Errorf("create study report: context kind %q does not match context %q", record.ContextKind, record.ReviewContextID)
	}
	note, ok := domain.CleanStudyReportNote(record.Note)
	if !ok {
		return domain.StudyReport{}, fmt.Errorf("create study report: note is longer than %d characters", domain.StudyReportNoteMax)
	}
	if record.ProgressID != "" && !validUUID(record.ProgressID) {
		return domain.StudyReport{}, ErrNotFound
	}
	if record.ReviewContextID != "" && !validUUID(record.ReviewContextID) {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	if record.ProgressID == "" && record.ReviewContextID != "" {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	if !record.ValidProductionCue() {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	var report domain.StudyReport
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		report, err = createStudyReport(ctx, sqlcgen.New(tx), owner, record, note)
		return err
	})
	if err != nil {
		return domain.StudyReport{}, err
	}
	return report, nil
}

// createStudyReport runs CreateStudyReport inside its transaction, with the
// word locked.
//
//nolint:gocognit // the Progress and material-only report branches share one transition with its plan removal.
func createStudyReport(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, note string) (domain.StudyReport, error) {
	if record.ProgressID == "" {
		return createStudyMaterialReport(ctx, q, owner, record, note)
	}
	progress, existing, err := lockReportedWord(ctx, q, owner, record)
	if err != nil {
		return domain.StudyReport{}, err
	}
	if existing != nil {
		return *existing, nil
	}
	if err := validateStudyReportProductionCue(ctx, q, owner, record, progress); err != nil {
		return domain.StudyReport{}, err
	}
	created, err := q.CreateStudyReport(ctx, sqlcgen.CreateStudyReportParams{
		Owner: owner, Progress: record.ProgressID, Kind: string(record.Kind), Note: note, CreatedAt: record.CreatedAt.UTC(),
		ReviewContext: nullableUUIDArg(record.ReviewContextID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	if err != nil && isUniqueViolation(err) {
		return repeatedStudyReportOnConflict(ctx, q, owner, progress, record)
	}
	if err != nil {
		return domain.StudyReport{}, fmt.Errorf("create study report: %w", err)
	}
	if record.Kind == domain.StudyReportWrongWord && progress.Memory.Reps == 0 {
		// A word never graded stays unintroduced while it is held: it has no
		// Study progress to hold. The report keeps naming it.
		if _, err := q.DeleteUnreviewedStudyProgress(ctx, sqlcgen.DeleteUnreviewedStudyProgressParams{Owner: owner, ID: record.ProgressID}); err != nil {
			return domain.StudyReport{}, fmt.Errorf("remove unreviewed study progress: %w", err)
		}
	}
	if record.ReviewContextID == "" {
		if err := retireReportedSentence(ctx, q, owner, record, created); err != nil {
			return domain.StudyReport{}, err
		}
	}
	if err := removeReportedWordFromPlanTx(ctx, q, owner, progress.Language, progress.StudyItem, record); err != nil {
		return domain.StudyReport{}, err
	}
	return studyReportFromRow(created), nil
}

// createStudyMaterialReport records a material-only report: a Primer card's
// report, whose word has no Study progress row. The material is locked, an
// exact repeat returns its report, and a new report copies the ready current
// material's occurrence, sentence, Gloss and translation. The report holds the
// word (Wrong word) or supersedes the material (Unsuitable context) and leaves
// any active plan entries of the word's identity out as held or reintroduced.
//
//nolint:gocognit // the repeat, ready-material validation and creation branches commit in one transition.
func createStudyMaterialReport(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, note string) (domain.StudyReport, error) {
	if record.ReviewContextID != "" || record.HasProductionCue() {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	if !validUUID(record.MaterialID) {
		return domain.StudyReport{}, ErrNotFound
	}
	row, err := q.LockStudyReportMaterial(ctx, sqlcgen.LockStudyReportMaterialParams{Owner: owner, ID: record.MaterialID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyReport{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyReport{}, fmt.Errorf("lock study report material: %w", err)
	}
	identity := domain.StudyItem{
		ItemKind: studyItemKind(row.ItemKind), Language: row.Language, CanonicalLemma: row.CanonicalLemma,
		UPOS: domain.UPOS(row.Upos), LexicalDiscriminator: row.LexicalDiscriminator,
	}
	source := domain.StudyOccurrenceRef{
		BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
		SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
	}
	existing, found, err := openStudyReportForMaterial(ctx, q, owner, identity, row.ID, record.Kind)
	if err != nil {
		return domain.StudyReport{}, err
	}
	if found {
		if !studyReportMatchesMaterialCue(existing, row.ID, source) {
			return domain.StudyReport{}, domain.ErrStudyStale
		}
		return existing, nil
	}
	if row.ItemKind != domain.StudyItemWord.String() || row.State != string(domain.StudyMaterialReady) || row.Superseded || row.Refresh {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	created, err := q.CreateStudyReportFromMaterial(ctx, sqlcgen.CreateStudyReportFromMaterialParams{
		Kind: string(record.Kind), Note: note, CreatedAt: record.CreatedAt.UTC(), Owner: owner, Material: row.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	if err != nil && isUniqueViolation(err) {
		return repeatedMaterialStudyReportOnConflict(ctx, q, owner, identity, row.ID, source, record)
	}
	if err != nil {
		return domain.StudyReport{}, fmt.Errorf("create study report from material: %w", err)
	}
	if err := retireReportedSentence(ctx, q, owner, record, created); err != nil {
		return domain.StudyReport{}, err
	}
	if err := removeReportedWordFromPlanTx(ctx, q, owner, row.Language, identity, record); err != nil {
		return domain.StudyReport{}, err
	}
	return studyReportFromRow(created), nil
}

// repeatedMaterialStudyReportOnConflict resolves a unique violation on a
// material-only report insert: an exact repeat returns that report, while a
// conflicting open report leaves nothing written.
func repeatedMaterialStudyReportOnConflict(ctx context.Context, q *sqlcgen.Queries, owner string, identity domain.StudyItem, materialID string, source domain.StudyOccurrenceRef, record domain.StudyReportRecord) (domain.StudyReport, error) {
	repeated, found, err := openStudyReportForMaterial(ctx, q, owner, identity, materialID, record.Kind)
	if err != nil {
		return domain.StudyReport{}, err
	}
	if !found || !studyReportMatchesMaterialCue(repeated, materialID, source) {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	return repeated, nil
}

// removeReportedWordFromPlanTx takes the reported word's active entries out of
// the day's plan: a Wrong-word report holds it (§7 held), while an
// Unsuitable-context report leaves with reason reintroduced, whether it was on
// the introducing material or a Review context (ADR 0157 §12; a Review-context
// report leaves the material alone and the next Mature review uses the next
// context, but the reported day's card is not served again).
func removeReportedWordFromPlanTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, record domain.StudyReportRecord) error {
	switch record.Kind {
	case domain.StudyReportWrongWord:
		return removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, language, identity, domain.StudyDayPlanRemovedHeld, record.CreatedAt)
	case domain.StudyReportUnsuitableContext:
		return removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, language, identity, domain.StudyDayPlanRemovedReintroduced, record.CreatedAt)
	}
	return nil
}

// retireReportedSentence applies what an introducing report changes besides the
// report row. An Unsuitable-context report replaces the word's material so it is
// re-introduced from another context (ADR 0135 §3); either report discards a
// refresh already preparing that material, so it cannot overtake reconciliation
// (ADR 0154 §3–4). A Review-context report leaves the material alone
// (ADR 0157 §12).
func retireReportedSentence(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, created sqlcgen.StudyReport) error {
	if record.Kind == domain.StudyReportUnsuitableContext {
		if _, err := q.SupersedeStudyMaterial(ctx, sqlcgen.SupersedeStudyMaterialParams{Owner: owner, ID: created.MaterialID}); err != nil {
			return fmt.Errorf("supersede reported study material: %w", err)
		}
	}
	if err := q.DeleteStudyRefreshesOfMaterial(ctx, sqlcgen.DeleteStudyRefreshesOfMaterialParams{Owner: owner, Material: created.MaterialID}); err != nil {
		return fmt.Errorf("discard refreshed study material: %w", err)
	}
	return nil
}

// lockReportedWord locks the word a report names and settles what the report
// may do. It returns a report that stands when the new one repeats it, which a
// word with no Study progress left can only be, and domain.ErrStudyStale for a
// card answered, withdrawn or replaced since it was shown. The material the
// learner was shown is compared under the lock.
func lockReportedWord(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord) (domain.StudyProgress, *domain.StudyReport, error) {
	row, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: record.ProgressID})
	if errors.Is(err, pgx.ErrNoRows) {
		// A word reported before its first graded review has no progress left:
		// a repeat of that report is the report, not a missing word.
		existing, found, lookupErr := openProgressGoneStudyReport(ctx, q, owner, record)
		switch {
		case lookupErr != nil:
			return domain.StudyProgress{}, nil, lookupErr
		case !found:
			return domain.StudyProgress{}, nil, ErrNotFound
		}
		return domain.StudyProgress{}, &existing, nil
	}
	if err != nil {
		return domain.StudyProgress{}, nil, fmt.Errorf("lock study progress: %w", err)
	}
	progress := studyProgressFromRow(row)
	existing, found, err := openStudyReportOf(ctx, q, owner, progress, record)
	if err != nil {
		return progress, nil, err
	}
	if found {
		if err := verifyRepeatedStudyReport(ctx, q, owner, record, progress, existing); err != nil {
			return progress, nil, err
		}
		return progress, &existing, nil
	}
	if progress.Withdrawn || progress.Memory.Reps != record.ExpectedReps || (record.MaterialID != "" && progress.MaterialID != record.MaterialID) {
		return progress, nil, domain.ErrStudyStale
	}
	return progress, nil, nil
}

// openProgressGoneStudyReport finds the open report a repeat names when the
// word's Study progress row is gone. A Wrong-word report is looked up by the
// word's vocabulary identity, as the unique open Wrong-word index and the
// Primer path do; an Unsuitable-context report by its material.
func openProgressGoneStudyReport(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord) (domain.StudyReport, bool, error) {
	if record.Kind != domain.StudyReportWrongWord || !validUUID(record.MaterialID) {
		return openStudyReportOfMaterial(ctx, q, owner, record.MaterialID, record.Kind)
	}
	row, err := q.GetStudyMaterial(ctx, sqlcgen.GetStudyMaterialParams{Owner: owner, ID: record.MaterialID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyReport{}, false, nil
	}
	if err != nil {
		return domain.StudyReport{}, false, fmt.Errorf("get study material: %w", err)
	}
	identity := domain.StudyItem{
		ItemKind: studyItemKind(row.ItemKind), Language: row.Language, CanonicalLemma: row.CanonicalLemma,
		UPOS: domain.UPOS(row.Upos), LexicalDiscriminator: row.LexicalDiscriminator,
	}
	existing, found, err := openStudyReportForMaterial(ctx, q, owner, identity, record.MaterialID, record.Kind)
	if err != nil || !found {
		return existing, found, err
	}
	source := domain.StudyOccurrenceRef{
		BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
		SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
	}
	if !studyReportMatchesMaterialCue(existing, record.MaterialID, source) {
		return domain.StudyReport{}, false, domain.ErrStudyStale
	}
	return existing, true, nil
}

// validateStudyReportProductionCue checks a Production card's cue when the
// record carries one; a recognition report has no cue to check.
func validateStudyReportProductionCue(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, progress domain.StudyProgress) error {
	if !record.HasProductionCue() {
		return nil
	}
	return validateStudyReportProductionCueTx(ctx, q, owner, record, progress)
}

// validateStudyReportProductionCueTx checks a Production card's report cue
// under the locked word: the Production rep count still matches (no grade
// landed since), the named daily plan entry is still active in the report's
// Study day, and the sentence the card showed is a usable one of the word.
func validateStudyReportProductionCueTx(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, progress domain.StudyProgress) error {
	if err := requireProductionReportRepsTx(ctx, q, owner, record, progress); err != nil {
		return err
	}
	if err := requireActiveProductionReportPlanTx(ctx, q, owner, record, progress); err != nil {
		return err
	}
	return requireUsableProductionReportContextTx(ctx, q, owner, record, progress)
}

func requireProductionReportRepsTx(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, progress domain.StudyProgress) error {
	expected := *record.ExpectedProductionReps
	row, err := q.LockStudyProductionByProgress(ctx, sqlcgen.LockStudyProductionByProgressParams{Owner: owner, Progress: progress.ID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if expected != 0 {
			return domain.ErrStudyStale
		}
	case err != nil:
		return fmt.Errorf("lock study production: %w", err)
	default:
		if productionProgressFromRow(row).Memory.Reps != expected {
			return domain.ErrStudyStale
		}
	}
	return nil
}

func requireUsableProductionReportContextTx(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, progress domain.StudyProgress) error {
	if record.ReviewContextID != "" {
		return requireUsedProductionReportReviewContextTx(ctx, q, owner, record, progress)
	}
	return requireUnretiredProductionReportMaterialTx(ctx, q, owner, record, progress)
}

func requireUsedProductionReportReviewContextTx(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, progress domain.StudyProgress) error {
	contextRow, err := q.GetStudyReportReviewContext(ctx, sqlcgen.GetStudyReportReviewContextParams{
		Owner: owner, Context: record.ReviewContextID, Progress: progress.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrStudyStale
	}
	if err != nil {
		return fmt.Errorf("get study report review context: %w", err)
	}
	if !contextRow.Agrees || !contextRow.Used || contextRow.Retired {
		return domain.ErrStudyStale
	}
	return nil
}

func requireUnretiredProductionReportMaterialTx(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, progress domain.StudyProgress) error {
	materialRow, err := q.GetStudyMaterial(ctx, sqlcgen.GetStudyMaterialParams{Owner: owner, ID: record.MaterialID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrStudyStale
	}
	if err != nil {
		return fmt.Errorf("get study material: %w", err)
	}
	retired, err := q.HasRetiringStudyReportForOccurrence(ctx, sqlcgen.HasRetiringStudyReportForOccurrenceParams{
		Owner: owner, ItemKind: progress.ItemKind.String(), Language: progress.Language,
		CanonicalLemma: progress.CanonicalLemma, Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator,
		Book: materialRow.BookID, AnalysisRun: materialRow.AnalysisRunID, Corpus: materialRow.CorpusID, SentenceOrdinal: materialRow.SentenceOrdinal,
	})
	if err != nil {
		return fmt.Errorf("check retired study occurrence: %w", err)
	}
	if retired {
		return domain.ErrStudyStale
	}
	return nil
}

// repeatedStudyReportOnConflict resolves a unique violation on the report
// insert: an exact repeat of the same cue returns that report, while a
// conflicting open report leaves nothing written.
func repeatedStudyReportOnConflict(ctx context.Context, q *sqlcgen.Queries, owner string, progress domain.StudyProgress, record domain.StudyReportRecord) (domain.StudyReport, error) {
	repeated, found, err := openStudyReportOf(ctx, q, owner, progress, record)
	if err != nil {
		return domain.StudyReport{}, err
	}
	if !found {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	if err := verifyRepeatedStudyReport(ctx, q, owner, record, progress, repeated); err != nil {
		return domain.StudyReport{}, err
	}
	return repeated, nil
}

// verifyRepeatedStudyReport refuses a report whose open report is on the same
// material or word identity but another sentence cue.
func verifyRepeatedStudyReport(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, progress domain.StudyProgress, existing domain.StudyReport) error {
	material := record.MaterialID
	if material == "" {
		material = progress.MaterialID
	}
	occurrence, found, err := studyReportCueOccurrence(ctx, q, owner, record, material)
	if err != nil {
		return err
	}
	if !found || existing.MaterialID != material || !studyReportMatchesCueOccurrence(existing.Source, occurrence) {
		return domain.ErrStudyStale
	}
	return nil
}

// studyReportMatchesMaterialCue reports whether an open report repeats a
// material-only report exactly: the same material and sentence occurrence.
func studyReportMatchesMaterialCue(report domain.StudyReport, materialID string, source domain.StudyOccurrenceRef) bool {
	return report.MaterialID == materialID &&
		report.Source.BookID == source.BookID && report.Source.CorpusID == source.CorpusID &&
		report.Source.SentenceOrdinal == source.SentenceOrdinal && report.Source.TokenOrdinal == source.TokenOrdinal
}

// studyReportCueOccurrence is the sentence occurrence a report record names:
// its Review context's sentence, or its material's.
func studyReportCueOccurrence(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, material string) (productionReportOccurrence, bool, error) {
	if record.ReviewContextID != "" {
		return productionReportReviewContextOccurrence(ctx, q, owner, record)
	}
	return productionReportMaterialOccurrence(ctx, q, owner, material)
}

func studyReportMatchesCueOccurrence(source domain.StudyOccurrenceRef, occurrence productionReportOccurrence) bool {
	return source.BookID == occurrence.bookID && source.CorpusID == occurrence.corpusID &&
		source.SentenceOrdinal == occurrence.sentenceOrdinal && source.TokenOrdinal == occurrence.tokenOrdinal
}

// requireActiveProductionReportPlanTx locks the report's Study day's plan and
// verifies its named entry is the active Production entry of that kind for the
// word.
func requireActiveProductionReportPlanTx(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord, progress domain.StudyProgress) error {
	day, err := studyDayDate(domain.StudyDay(record.CreatedAt))
	if err != nil {
		return err
	}
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: progress.Language, StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrStudyStale
	}
	if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	if locked.ID != record.PlanID {
		return domain.ErrStudyStale
	}
	rows, err := q.ListStudyDayPlanItems(ctx, sqlcgen.ListStudyDayPlanItemsParams{Owner: owner, Plan: locked.ID})
	if err != nil {
		return fmt.Errorf("list study day plan items: %w", err)
	}
	for _, row := range rows {
		item := studyDayPlanItemFromRow(row, locked.Language)
		if item.ID != record.PlanItemID {
			continue
		}
		if !item.Active() || item.Kind != record.PlanKind || !planItemHasIdentity(item, progress.StudyItem) {
			return domain.ErrStudyStale
		}
		return nil
	}
	return domain.ErrStudyStale
}

// productionReportOccurrence is the sentence occurrence a report record names.
type productionReportOccurrence struct {
	bookID, corpusID              string
	sentenceOrdinal, tokenOrdinal int64
}

func productionReportReviewContextOccurrence(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyReportRecord) (productionReportOccurrence, bool, error) {
	row, err := q.GetStudyReportReviewContext(ctx, sqlcgen.GetStudyReportReviewContextParams{
		Owner: owner, Context: record.ReviewContextID, Progress: record.ProgressID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return productionReportOccurrence{}, false, nil
	}
	if err != nil {
		return productionReportOccurrence{}, false, fmt.Errorf("get study report review context: %w", err)
	}
	return productionReportOccurrence{
		bookID: row.BookID, corpusID: row.CorpusID, sentenceOrdinal: row.SentenceOrdinal, tokenOrdinal: row.TokenOrdinal,
	}, true, nil
}

func productionReportMaterialOccurrence(ctx context.Context, q *sqlcgen.Queries, owner, materialID string) (productionReportOccurrence, bool, error) {
	if !validUUID(materialID) {
		return productionReportOccurrence{}, false, nil
	}
	row, err := q.GetStudyMaterial(ctx, sqlcgen.GetStudyMaterialParams{Owner: owner, ID: materialID})
	if errors.Is(err, pgx.ErrNoRows) {
		return productionReportOccurrence{}, false, nil
	}
	if err != nil {
		return productionReportOccurrence{}, false, fmt.Errorf("get study material: %w", err)
	}
	return productionReportOccurrence{
		bookID: row.BookID, corpusID: row.CorpusID, sentenceOrdinal: row.SentenceOrdinal, tokenOrdinal: row.TokenOrdinal,
	}, true, nil
}

// isUniqueViolation reports whether an error is PostgreSQL's unique violation.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// openStudyReportOf finds the open report that a new report would repeat: a
// Wrong-word report of the word's vocabulary identity, or an Unsuitable-context
// report of the material the learner was shown (the word's current material
// when the record names none).
func openStudyReportOf(ctx context.Context, q *sqlcgen.Queries, owner string, progress domain.StudyProgress, record domain.StudyReportRecord) (report domain.StudyReport, found bool, err error) {
	material := record.MaterialID
	if material == "" {
		material = progress.MaterialID
	}
	return openStudyReportForMaterial(ctx, q, owner, progress.StudyItem, material, record.Kind)
}

// openStudyReportForMaterial finds the open report of the kind on the word's
// identity (Wrong word) or material (Unsuitable context). The Wrong-word
// lookup matches the unique open Wrong-word index, so both the progress and
// material-only paths share it.
func openStudyReportForMaterial(ctx context.Context, q *sqlcgen.Queries, owner string, identity domain.StudyItem, material string, kind domain.StudyReportKind) (domain.StudyReport, bool, error) {
	if kind == domain.StudyReportWrongWord {
		row, err := q.GetOpenWrongWordStudyReportOfIdentity(ctx, sqlcgen.GetOpenWrongWordStudyReportOfIdentityParams{
			Owner: owner, Language: identity.Language, ItemKind: identity.ItemKind.String(),
			CanonicalLemma: identity.CanonicalLemma, Upos: string(identity.UPOS), LexicalDiscriminator: identity.LexicalDiscriminator,
		})
		return studyReportOrNone(row, err)
	}
	return openStudyReportOfMaterial(ctx, q, owner, material, kind)
}

// openStudyReportOfMaterial finds the open report of the kind on the material.
func openStudyReportOfMaterial(ctx context.Context, q *sqlcgen.Queries, owner, material string, kind domain.StudyReportKind) (domain.StudyReport, bool, error) {
	if !validUUID(material) {
		return domain.StudyReport{}, false, nil
	}
	row, err := q.GetOpenStudyReportOfMaterial(ctx, sqlcgen.GetOpenStudyReportOfMaterialParams{Owner: owner, Material: material, Kind: string(kind)})
	return studyReportOrNone(row, err)
}

func studyReportOrNone(row sqlcgen.StudyReport, err error) (domain.StudyReport, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyReport{}, false, nil
	}
	if err != nil {
		return domain.StudyReport{}, false, fmt.Errorf("get open study report: %w", err)
	}
	return studyReportFromRow(row), true, nil
}

// GetOpenStudyReportOfMaterial returns the open report of the kind on the Study
// material, or ErrNotFound. It finds a report whose word has no Study progress.
func (s *PostgresStore) GetOpenStudyReportOfMaterial(ctx context.Context, owner, materialID string, kind domain.StudyReportKind) (domain.StudyReport, error) {
	report, found, err := openStudyReportOfMaterial(ctx, sqlcgen.New(s.pool), owner, materialID, kind)
	if err != nil {
		return domain.StudyReport{}, err
	}
	if !found {
		return domain.StudyReport{}, ErrNotFound
	}
	return report, nil
}

// ListRetiredStudyMaterialIDs returns the given Study materials whose sentence a
// non-undone Unsuitable-context report retired for the word's identity, whether
// the report named the material itself or its sentence as a Review context.
func (s *PostgresStore) ListRetiredStudyMaterialIDs(ctx context.Context, owner string, materialIDs []string) (map[string]bool, error) {
	ids := make([]string, 0, len(materialIDs))
	for _, id := range materialIDs {
		if validUUID(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return map[string]bool{}, nil
	}
	rows, err := s.queries().ListRetiredStudyMaterialIDs(ctx, sqlcgen.ListRetiredStudyMaterialIDsParams{Owner: owner, Materials: ids})
	if err != nil {
		return nil, fmt.Errorf("list retired study materials: %w", err)
	}
	retired := make(map[string]bool, len(rows))
	for _, id := range rows {
		retired[id] = true
	}
	return retired, nil
}

// RetireClosedStudyReports ends, as retired, the learner's open
// Unsuitable-context reports in the language whose Undo window has closed
// because another Study action followed. Their sentences stay retired. The
// open reports are the few the learner has not yet moved on from.
func (s *PostgresStore) RetireClosedStudyReports(ctx context.Context, owner, language string, now time.Time) error {
	reports, err := s.ListOpenStudyReports(ctx, owner, language, domain.StudyReportUnsuitableContext)
	if err != nil {
		return err
	}
	for _, report := range reports {
		undoable, err := s.StudyReportUndoable(ctx, owner, report.ID)
		if err != nil {
			return err
		}
		if undoable {
			continue
		}
		if err := s.EndStudyReport(ctx, owner, report.ID, domain.StudyReportEndRetired, now); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// GetStudyReport returns one report, open or ended. A missing or foreign
// report is ErrNotFound.
func (s *PostgresStore) GetStudyReport(ctx context.Context, owner, id string) (domain.StudyReport, error) {
	if !validUUID(id) {
		return domain.StudyReport{}, ErrNotFound
	}
	row, err := sqlcgen.New(s.pool).GetStudyReport(ctx, sqlcgen.GetStudyReportParams{Owner: owner, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyReport{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyReport{}, fmt.Errorf("get study report: %w", err)
	}
	return studyReportFromRow(row), nil
}

// GetOpenStudyReport returns the word's open report of the kind, or
// ErrNotFound.
func (s *PostgresStore) GetOpenStudyReport(ctx context.Context, owner, language, progressID string, kind domain.StudyReportKind) (domain.StudyReport, error) {
	if !validUUID(progressID) {
		return domain.StudyReport{}, ErrNotFound
	}
	row, err := sqlcgen.New(s.pool).GetOpenStudyReport(ctx, sqlcgen.GetOpenStudyReportParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language), Progress: uuidArg(progressID), Kind: string(kind),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyReport{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyReport{}, fmt.Errorf("get open study report: %w", err)
	}
	return studyReportFromRow(row), nil
}

// ListOpenStudyReports returns the learner's open reports of the kind in the
// study language, oldest first.
func (s *PostgresStore) ListOpenStudyReports(ctx context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error) {
	rows, err := s.queries().ListOpenStudyReports(ctx, sqlcgen.ListOpenStudyReportsParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language), Kind: string(kind),
	})
	if err != nil {
		return nil, fmt.Errorf("list open study reports: %w", err)
	}
	return studyReportsFromRows(rows), nil
}

// ListOpenWrongWordReportsForBook returns the learner's open Wrong-word reports
// whose reported occurrence is in the Book, oldest first.
func (s *PostgresStore) ListOpenWrongWordReportsForBook(ctx context.Context, owner, bookID string) ([]domain.StudyReport, error) {
	if !validUUID(bookID) {
		return nil, nil
	}
	rows, err := sqlcgen.New(s.pool).ListOpenStudyReportsForBook(ctx, sqlcgen.ListOpenStudyReportsForBookParams{
		Owner: owner, Book: bookID, Kind: string(domain.StudyReportWrongWord),
	})
	if err != nil {
		return nil, fmt.Errorf("list open study reports for book: %w", err)
	}
	return studyReportsFromRows(rows), nil
}

// ListRetiredStudyOccurrences returns the occurrences retired as the word's
// context by its Unsuitable-context reports not ended as undone, each with its
// locator so it is found again after an Analysis update
// (domain.RetiredStudyOccurrence).
func (s *PostgresStore) ListRetiredStudyOccurrences(ctx context.Context, owner, progressID string) ([]domain.StudyOccurrenceRef, error) {
	if !validUUID(progressID) {
		return nil, nil
	}
	rows, err := sqlcgen.New(s.pool).ListRetiredStudyReportsOfWord(ctx, sqlcgen.ListRetiredStudyReportsOfWordParams{Owner: owner, Progress: uuidArg(progressID)})
	if err != nil {
		return nil, fmt.Errorf("list retired study occurrences: %w", err)
	}
	return s.locatedReportSources(ctx, owner, studyReportsFromRows(rows)), nil
}

// ListRetiredStudyOccurrencesOfWord is ListRetiredStudyOccurrences by the word's
// vocabulary identity, for material preparation, which knows no progress row.
func (s *PostgresStore) ListRetiredStudyOccurrencesOfWord(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	identity = normalizedStudyIdentity(identity)
	rows, err := s.queries().ListRetiredStudyReportsOfIdentity(ctx, sqlcgen.ListRetiredStudyReportsOfIdentityParams{
		Owner: owner, ItemKind: identity.ItemKind.String(), Language: identity.Language, CanonicalLemma: identity.CanonicalLemma, Upos: string(identity.UPOS),
		LexicalDiscriminator: identity.LexicalDiscriminator,
	})
	if err != nil {
		return nil, fmt.Errorf("list retired study occurrences of word: %w", err)
	}
	return s.locatedReportSources(ctx, owner, studyReportsFromRows(rows)), nil
}

// locatedReportSources names the sentences the reports retired, in every run
// they are known in: the run each was reported in and, when an Analysis update
// carried the reported token to the Book's current run, the sentence it is in
// there. The token is carried as a Lemma correction is (ADR 0126): the same
// source span, surface and source lemma. A report whose token is gone keeps its
// own run only.
func (s *PostgresStore) locatedReportSources(ctx context.Context, owner string, reports []domain.StudyReport) []domain.StudyOccurrenceRef {
	refs := make([]domain.StudyOccurrenceRef, 0, len(reports))
	for _, report := range reports {
		refs = append(refs, report.Source)
		for _, moved := range s.currentRunOccurrences(ctx, owner, report) {
			if moved.AnalysisRunID != report.Source.AnalysisRunID || moved.SentenceOrdinal != report.Source.SentenceOrdinal {
				refs = append(refs, moved)
			}
		}
	}
	return refs
}

// currentRunOccurrences finds the reported token in the Book's current analysis
// when it is carried there unchanged.
func (s *PostgresStore) currentRunOccurrences(ctx context.Context, owner string, report domain.StudyReport) []domain.StudyOccurrenceRef {
	source, q := report.Source, s.queries()
	if !validUUID(source.AnalysisRunID) || !validUUID(source.CorpusID) || !validUUID(source.BookID) {
		return nil
	}
	token, err := q.GetStudyOccurrenceToken(ctx, sqlcgen.GetStudyOccurrenceTokenParams{
		Owner: owner, AnalysisRun: source.AnalysisRunID, Corpus: source.CorpusID, SentenceOrdinal: source.SentenceOrdinal, TokenOrdinal: source.TokenOrdinal,
	})
	if err != nil {
		return nil
	}
	rows, err := q.ListStudySourceTokens(ctx, sqlcgen.ListStudySourceTokensParams{
		Owner: owner, Language: report.Language, Book: source.BookID, AnalysisRun: source.AnalysisRunID,
		SentenceOrdinal: source.SentenceOrdinal, TokenOrdinal: source.TokenOrdinal,
		UnitID: token.UnitID, StartOffset: token.StartOffset, EndOffset: token.EndOffset,
	})
	if err != nil {
		return nil
	}
	var moved []domain.StudyOccurrenceRef
	for _, row := range rows {
		if row.Surface == token.Surface && row.RawLemma == token.RawLemma {
			moved = append(moved, domain.StudyOccurrenceRef{
				BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
				SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
			})
		}
	}
	return moved
}

// EndStudyReport ends an open report because its occurrence was repaired or is
// gone (domain.StudyReportEnd.Repair). A repaired Wrong-word report releases its
// word, keeping its Study progress: the word is due at the start of the next
// Study day, to be re-introduced. A report that is missing, foreign or already
// ended is ErrNotFound.
func (s *PostgresStore) EndStudyReport(ctx context.Context, owner, id string, reason domain.StudyReportEnd, now time.Time) error {
	if !reason.Repair() {
		return fmt.Errorf("end study report: %q is not a repair", reason)
	}
	return s.changeStudyReport(ctx, owner, id, func(ctx context.Context, q *sqlcgen.Queries, report domain.StudyReport, progress domain.StudyProgress) error {
		if err := endStudyReport(ctx, q, owner, id, reason, now); err != nil {
			return err
		}
		if report.Kind != domain.StudyReportWrongWord || progress.ID == "" {
			return nil
		}
		if err := q.UpdateStudyProgressDue(ctx, sqlcgen.UpdateStudyProgressDueParams{Owner: owner, ID: progress.ID, Due: domain.NextStudyDayStart(now).UTC()}); err != nil {
			return fmt.Errorf("move study due: %w", err)
		}
		return nil
	})
}

// DismissStudyReport ends an open Wrong-word report without a repair. The
// word's due time moves later by the time it was held, so the report never
// makes it overdue (ADR 0135 §2). A report that is missing, foreign, ended or
// of another kind is ErrNotFound.
func (s *PostgresStore) DismissStudyReport(ctx context.Context, owner, id string, now time.Time) error {
	return s.changeStudyReport(ctx, owner, id, func(ctx context.Context, q *sqlcgen.Queries, report domain.StudyReport, progress domain.StudyProgress) error {
		if report.Kind != domain.StudyReportWrongWord {
			return ErrNotFound
		}
		if err := endStudyReport(ctx, q, owner, report.ID, domain.StudyReportEndDismissed, now); err != nil {
			return err
		}
		if progress.ID == "" {
			return nil
		}
		due := domain.StudyHeldDue(progress.Memory.Due, report.CreatedAt, now)
		if err := q.UpdateStudyProgressDue(ctx, sqlcgen.UpdateStudyProgressDueParams{Owner: owner, ID: progress.ID, Due: due.UTC()}); err != nil {
			return fmt.Errorf("move study due: %w", err)
		}
		return nil
	})
}

// UndoStudyReport ends an open Unsuitable-context report as undone and returns
// the word to the material, learned meaning and correction time it had when it
// was reported. It is refused with domain.ErrStudyStale once any other Study
// action of the learner in the language followed the report: a graded review,
// a batch taken or declined, or another report. A report that is missing,
// foreign, ended or of another kind is ErrNotFound.
func (s *PostgresStore) UndoStudyReport(ctx context.Context, owner, id string, now time.Time) error {
	return retryCurrentStudyMaterialConflict(func() error { return s.undoStudyReport(ctx, owner, id, now) })
}

func (s *PostgresStore) undoStudyReport(ctx context.Context, owner, id string, now time.Time) error {
	return s.changeStudyReport(ctx, owner, id, func(ctx context.Context, q *sqlcgen.Queries, report domain.StudyReport, progress domain.StudyProgress) error {
		if report.Kind != domain.StudyReportUnsuitableContext {
			return ErrNotFound
		}
		locked, err := q.LockStudyReport(ctx, sqlcgen.LockStudyReportParams{Owner: owner, ID: id})
		if err != nil {
			return fmt.Errorf("lock study report: %w", err)
		}
		acted, err := q.StudyActionSince(ctx, sqlcgen.StudyActionSinceParams{Owner: owner, Language: report.Language, Since: locked.RecordedAt, Report: uuidArg(id)})
		if err != nil {
			return fmt.Errorf("study action since: %w", err)
		}
		if acted {
			return domain.ErrStudyStale
		}
		if err := endStudyReport(ctx, q, owner, id, domain.StudyReportEndUndone, now); err != nil {
			return err
		}
		return restoreReportedMaterial(ctx, q, owner, report, progress)
	})
}

// StudyReportUndoable reports whether the report is an open Unsuitable-context
// report that no other Study action has followed, so Undo is still offered.
func (s *PostgresStore) StudyReportUndoable(ctx context.Context, owner, id string) (bool, error) {
	if !validUUID(id) {
		return false, nil
	}
	q := sqlcgen.New(s.pool)
	row, err := q.GetStudyReport(ctx, sqlcgen.GetStudyReportParams{Owner: owner, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get study report: %w", err)
	}
	report := studyReportFromRow(row)
	if !report.Open() || report.Kind != domain.StudyReportUnsuitableContext {
		return false, nil
	}
	acted, err := q.StudyActionSince(ctx, sqlcgen.StudyActionSinceParams{Owner: owner, Language: report.Language, Since: row.RecordedAt, Report: uuidArg(id)})
	if err != nil {
		return false, fmt.Errorf("study action since: %w", err)
	}
	return !acted, nil
}

// restoreReportedMaterial returns the word to the material it was reported in:
// any replacement is itself replaced, the reported record is current again and
// the word's learned meaning, correction time and meaning-refresh time are as
// they were.
func restoreReportedMaterial(ctx context.Context, q *sqlcgen.Queries, owner string, report domain.StudyReport, progress domain.StudyProgress) error {
	if progress.ID == "" {
		// A material-only report (a Primer card's) has no progress row and no
		// previous material: Undo makes the reported material current again and
		// supersedes any replacement prepared since. A report that had previous
		// state (a Today card whose progress row was later removed) keeps its
		// old no-op.
		if report.PreviousMaterialID != "" || report.MaterialID == "" {
			return nil
		}
		return makeStudyMaterialCurrent(ctx, q, owner, report.StudyItem, report.MaterialID)
	}
	if report.PreviousMaterialID == "" {
		return nil
	}
	if err := makeStudyMaterialCurrent(ctx, q, owner, progress.StudyItem, report.PreviousMaterialID); err != nil {
		return err
	}
	if err := q.RestoreStudyProgressMaterial(ctx, sqlcgen.RestoreStudyProgressMaterialParams{
		Owner: owner, ID: progress.ID, Material: report.PreviousMaterialID, LearnedMeaning: report.PreviousLearnedMeaning,
		LearnedSenseIds: nonNilStrings(report.PreviousLearnedCitations.SenseIDs), LearnedEntryIds: nonNilStrings(report.PreviousLearnedCitations.EntryIDs),
		LearnedDictionaryPin: report.PreviousLearnedCitations.DictionaryPin,
		CorrectedAt:          pgtype.Timestamptz{Time: report.PreviousCorrectedAt.UTC(), Valid: !report.PreviousCorrectedAt.IsZero()},
		MeaningRefreshedAt:   pgtype.Timestamptz{Time: report.PreviousMeaningRefreshedAt.UTC(), Valid: !report.PreviousMeaningRefreshedAt.IsZero()},
	}); err != nil {
		return fmt.Errorf("restore study progress: %w", err)
	}
	return nil
}

// changeStudyReport runs a change to an open report and its word in one
// transaction, locking the word before the report as a grade does.
func (s *PostgresStore) changeStudyReport(ctx context.Context, owner, id string, change func(context.Context, *sqlcgen.Queries, domain.StudyReport, domain.StudyProgress) error) error {
	if !validUUID(id) {
		return ErrNotFound
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		row, err := q.GetStudyReport(ctx, sqlcgen.GetStudyReportParams{Owner: owner, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get study report: %w", err)
		}
		// The word's progress row is gone when it was removed after the report.
		var progress domain.StudyProgress
		if row.ProgressID.Valid {
			progressRow, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: uuidString(row.ProgressID)})
			if err != nil {
				return fmt.Errorf("lock study progress: %w", err)
			}
			progress = studyProgressFromRow(progressRow)
		}
		locked, err := q.LockStudyReport(ctx, sqlcgen.LockStudyReportParams{Owner: owner, ID: id})
		if err != nil {
			return fmt.Errorf("lock study report: %w", err)
		}
		report := studyReportFromRow(locked)
		if !report.Open() {
			return ErrNotFound
		}
		return change(ctx, q, report, progress)
	})
}

func endStudyReport(ctx context.Context, q *sqlcgen.Queries, owner, id string, reason domain.StudyReportEnd, now time.Time) error {
	ended, err := q.EndStudyReport(ctx, sqlcgen.EndStudyReportParams{Owner: owner, ID: id, Now: now.UTC(), Reason: string(reason)})
	if err != nil {
		return fmt.Errorf("end study report: %w", err)
	}
	if ended == 0 {
		return ErrNotFound
	}
	return nil
}

func studyReportsFromRows(rows []sqlcgen.StudyReport) []domain.StudyReport {
	reports := make([]domain.StudyReport, 0, len(rows))
	for _, row := range rows {
		reports = append(reports, studyReportFromRow(row))
	}
	return reports
}

func studyReportFromRow(row sqlcgen.StudyReport) domain.StudyReport {
	report := domain.StudyReport{
		ID: row.ID, OwnerID: row.OwnerID,
		ItemKind: studyItemKind(row.ItemKind), Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos), LexicalDiscriminator: row.LexicalDiscriminator,
		ProgressID: uuidString(row.ProgressID), MaterialID: row.MaterialID, Kind: domain.StudyReportKind(row.Kind), Note: row.Note,
		Source: domain.StudyOccurrenceRef{
			BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
			SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
		},
		Sentence: row.Sentence, TargetWord: row.TargetWord, Gloss: row.Gloss, SentenceTranslation: row.SentenceTranslation,
		CreatedAt: row.CreatedAt,
	}
	if row.PreviousMaterialID.Valid {
		report.PreviousMaterialID = uuidString(row.PreviousMaterialID)
	}
	if row.PreviousCorrectedAt.Valid {
		report.PreviousCorrectedAt = row.PreviousCorrectedAt.Time
	}
	if row.PreviousMeaningRefreshedAt.Valid {
		report.PreviousMeaningRefreshedAt = row.PreviousMeaningRefreshedAt.Time
	}
	report.PreviousLearnedMeaning = row.PreviousLearnedMeaning.String
	report.PreviousLearnedCitations = domain.StudyCitations{
		SenseIDs: row.PreviousLearnedSenseIds, EntryIDs: row.PreviousLearnedEntryIds, DictionaryPin: row.PreviousLearnedDictionaryPin.String,
	}
	if row.EndedAt.Valid {
		report.EndedAt = row.EndedAt.Time
		report.EndReason = domain.StudyReportEnd(row.EndReason.String)
	}
	return report
}

// StudyOccurrenceState reads the occurrence a report names by key: its own
// token in the Book's current run, or the token at its locator in a new run. It
// is not present once the token is no longer in the Book's current analysis. The
// cost is the one source lookup of the correction check, whatever the word.
func (s *PostgresStore) StudyOccurrenceState(ctx context.Context, owner, language string, source domain.StudyOccurrenceRef) (domain.StudyOccurrenceState, error) {
	if !validUUID(source.BookID) || !validUUID(source.AnalysisRunID) {
		return domain.StudyOccurrenceState{}, nil
	}
	rows, err := sqlcgen.New(s.pool).ListStudySourceTokens(ctx, sqlcgen.ListStudySourceTokensParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language), Book: source.BookID, AnalysisRun: source.AnalysisRunID,
		SentenceOrdinal: source.SentenceOrdinal, TokenOrdinal: source.TokenOrdinal,
		UnitID: source.UnitID, StartOffset: source.StartOffset, EndOffset: source.EndOffset,
	})
	if err != nil {
		return domain.StudyOccurrenceState{}, fmt.Errorf("list study source tokens: %w", err)
	}
	if len(rows) == 0 {
		return domain.StudyOccurrenceState{}, nil
	}
	// The token itself outranks one found by its locator.
	best := rows[0]
	for _, row := range rows[1:] {
		if studySourceRank(row, source) < studySourceRank(best, source) {
			best = row
		}
	}
	return domain.StudyOccurrenceState{Present: true, Excluded: best.DecisionExcluded, Corrected: best.DecisionLemma.Valid && !best.DecisionExcluded}, nil
}
