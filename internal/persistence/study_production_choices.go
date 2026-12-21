package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyProductionChoices returns the learner's Production choices in the
// study language, keyed by the word's vocabulary identity. The language is
// normalized, and an identity with no choice is absent.
func (s *PostgresStore) ListStudyProductionChoices(ctx context.Context, owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	rows, err := s.queries().ListStudyProductionChoices(ctx, sqlcgen.ListStudyProductionChoicesParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return nil, fmt.Errorf("list study production choices: %w", err)
	}
	choices := make(map[domain.StudyItem]domain.StudyProductionChoice, len(rows))
	for _, row := range rows {
		record := studyProductionChoiceFromRow(row)
		choices[record.StudyItem] = record.Choice
	}
	return choices, nil
}

// SetStudyProductionChoice records the learner's choice for the word whose
// Study progress the card named (ADR 0192 §3-§5). The word's Study progress is
// locked first, as a Production grade locks it, and the choice is read and
// written under the word's identity; the latest choice wins. A same-value
// repeat is a no-op: Changed is false and no time moves. PreviousChoice and
// PreviousChosenAt are the choice it replaced, empty when there was none.
// ErrNotFound means the word is not the learner's in the language;
// ErrInvalidStudyProductionChoice means the item is an Idiom or the choice is
// not include or exclude.
func (s *PostgresStore) SetStudyProductionChoice(ctx context.Context, owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error) {
	if !validUUID(progressID) {
		return domain.StudyProductionChoiceChange{}, ErrNotFound
	}
	language = canonicalization.NormalizeLanguage(language)
	var change domain.StudyProductionChoiceChange
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := lockStudyActionScopeTx(ctx, q, owner, language); err != nil {
			return err
		}
		progress, err := lockStudyProductionChoiceProgress(ctx, q, owner, language, progressID)
		if err != nil {
			return err
		}
		return setStudyProductionChoiceTx(ctx, q, owner, progress, choice, chosenAt, &change)
	})
	if err != nil {
		return domain.StudyProductionChoiceChange{}, err
	}
	return change, nil
}

// lockStudyProductionChoiceProgress locks the word's Study progress, as a
// Production grade does. A word that is not the learner's in the language is
// ErrNotFound.
func lockStudyProductionChoiceProgress(ctx context.Context, q *sqlcgen.Queries, owner, language, progressID string) (domain.StudyProgress, error) {
	row, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: progressID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyProgress{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyProgress{}, fmt.Errorf("lock study progress: %w", err)
	}
	progress := studyProgressFromRow(row)
	if progress.Language != language {
		return domain.StudyProgress{}, ErrNotFound
	}
	return progress, nil
}

// setStudyProductionChoiceTx validates and stores the choice for the locked
// word's identity, recording what it replaced.
func setStudyProductionChoiceTx(ctx context.Context, q *sqlcgen.Queries, owner string, progress domain.StudyProgress, choice domain.StudyProductionChoice, chosenAt time.Time, change *domain.StudyProductionChoiceChange) error {
	if progress.IsIdiom() {
		return domain.ErrInvalidStudyProductionChoice
	}
	choice, ok := domain.ParseStudyProductionChoice(string(choice))
	if !ok {
		return domain.ErrInvalidStudyProductionChoice
	}
	identity := sqlcgen.LockStudyProductionChoiceOfIdentityParams{
		Owner: owner, Language: progress.Language, CanonicalLemma: progress.CanonicalLemma,
		Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator,
	}
	existing, err := q.LockStudyProductionChoiceOfIdentity(ctx, identity)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return fmt.Errorf("lock study production choice: %w", err)
	default:
		previous := studyProductionChoiceFromRow(existing)
		change.PreviousChoice, change.PreviousChosenAt = previous.Choice, previous.ChosenAt
	}
	stored, err := q.UpsertStudyProductionChoice(ctx, sqlcgen.UpsertStudyProductionChoiceParams{
		Owner: owner, Language: progress.Language, CanonicalLemma: progress.CanonicalLemma,
		Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator,
		Choice: string(choice), ChosenAt: chosenAt.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// A same-value repeat updates no row; return the unchanged choice.
		current, lockErr := q.LockStudyProductionChoiceOfIdentity(ctx, identity)
		if lockErr != nil {
			return fmt.Errorf("lock study production choice: %w", lockErr)
		}
		change.Current = studyProductionChoiceFromRow(current)
		return nil
	}
	if err != nil {
		return fmt.Errorf("upsert study production choice: %w", err)
	}
	change.Current = studyProductionChoiceFromRow(stored)
	change.Changed = true
	studyDay := domain.StudyDay(chosenAt)
	if choice == domain.StudyProductionExclude {
		return removeIneligibleStudyDayPlanProductionItemsTx(ctx, q, owner, progress.Language, studyDay, progress.StudyItem, chosenAt)
	}
	return nil
}

// StudyProductionChoiceUndoable returns the stored choice when Undo is still
// offered for the receipt: the row is the learner's in the language, its
// current choice is exclude, its updated_at equals the receipt's, no same-
// language Study action followed, and no same-language Production review was
// logged after it. A missing, foreign or stale row is not undoable.
func (s *PostgresStore) StudyProductionChoiceUndoable(ctx context.Context, owner, language string, receipt domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, bool, error) {
	if !validUUID(receipt.ID) {
		return domain.StudyProductionChoiceRecord{}, false, nil
	}
	language = canonicalization.NormalizeLanguage(language)
	q := sqlcgen.New(s.pool)
	row, err := q.GetStudyProductionChoiceByID(ctx, sqlcgen.GetStudyProductionChoiceByIDParams{Owner: owner, ID: receipt.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyProductionChoiceRecord{}, false, nil
	}
	if err != nil {
		return domain.StudyProductionChoiceRecord{}, false, fmt.Errorf("get study production choice: %w", err)
	}
	record := studyProductionChoiceFromRow(row)
	if !studyProductionChoiceUndoMatches(record, owner, language, receipt) {
		return record, false, nil
	}
	acted, err := q.StudyActionSince(ctx, sqlcgen.StudyActionSinceParams{
		Owner: owner, Language: language, Since: record.UpdatedAt, Report: nullableUUIDArg(""), Discard: nullableUUIDArg(""),
		KnownMarkBatch: nullableUUIDArg(""),
	})
	if err != nil {
		return domain.StudyProductionChoiceRecord{}, false, fmt.Errorf("study action since: %w", err)
	}
	reviewed, err := q.StudyProductionReviewSince(ctx, sqlcgen.StudyProductionReviewSinceParams{Owner: owner, Language: language, Since: record.UpdatedAt})
	if err != nil {
		return domain.StudyProductionChoiceRecord{}, false, fmt.Errorf("study production review since: %w", err)
	}
	return record, !acted && !reviewed, nil
}

// UndoStudyProductionChoice reverses the learner's exclude choice for the
// receipt while Undo is still offered (ADR 0192 §4, §5). It locks the word's
// Study progress before the choice row, as setting a choice does, and checks
// the row owner, language, id, updated_at version, exclude choice and the
// absence of a later same-language Study action or Production review. A
// previous choice restores that choice and its chosen_at on the same row,
// keeping created_at and advancing updated_at; no previous choice deletes the
// row. On the same Study day as the exclude, in the same transaction, it also
// clears the word's ineligible Production tombstones in that day's plan when
// the restored choice makes it practise production and it still has a usable
// sentence. A missing or foreign row is ErrNotFound; a stale or superseded
// receipt is ErrStudyStale.
func (s *PostgresStore) UndoStudyProductionChoice(ctx context.Context, owner, language string, receipt domain.StudyProductionChoiceReceipt, now time.Time) error {
	if !validUUID(receipt.ID) {
		return ErrNotFound
	}
	language = canonicalization.NormalizeLanguage(language)
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := lockStudyActionScopeTx(ctx, q, owner, language); err != nil {
			return err
		}
		current, err := lockStudyProductionChoiceForUndo(ctx, q, owner, language, receipt)
		if err != nil {
			return err
		}
		if err := checkStudyProductionChoiceUndoFollowed(ctx, q, owner, language, current); err != nil {
			return err
		}
		if err := applyStudyProductionChoiceUndo(ctx, q, owner, language, receipt); err != nil {
			return err
		}
		if !domain.SameStudyDay(current.ChosenAt, now) {
			return nil
		}
		txStore := &PostgresStore{pool: s.pool, tx: tx, studyFrequencies: s.studyFrequencies}
		return txStore.restoreEligibleIneligibleProductionPlanItemsTx(ctx, q, owner, language, current.StudyItem, now)
	})
}

// lockStudyProductionChoiceForUndo resolves and locks the word's Study
// progress before its choice row, as setting a choice does, and checks the
// claimed choice version.
func lockStudyProductionChoiceForUndo(ctx context.Context, q *sqlcgen.Queries, owner, language string, receipt domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, error) {
	existing, err := q.GetStudyProductionChoiceByID(ctx, sqlcgen.GetStudyProductionChoiceByIDParams{Owner: owner, ID: receipt.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyProductionChoiceRecord{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyProductionChoiceRecord{}, fmt.Errorf("get study production choice: %w", err)
	}
	unlocked := studyProductionChoiceFromRow(existing)
	if unlocked.Language != language {
		return domain.StudyProductionChoiceRecord{}, ErrNotFound
	}
	_, progressErr := q.LockStudyProgressOfIdentity(ctx, sqlcgen.LockStudyProgressOfIdentityParams{
		Owner: owner, ItemKind: domain.StudyItemWord.String(), Language: unlocked.Language,
		CanonicalLemma: unlocked.CanonicalLemma, Upos: string(unlocked.UPOS), LexicalDiscriminator: unlocked.LexicalDiscriminator,
	})
	if progressErr != nil && !errors.Is(progressErr, pgx.ErrNoRows) {
		return domain.StudyProductionChoiceRecord{}, fmt.Errorf("lock study progress: %w", progressErr)
	}
	locked, err := q.LockStudyProductionChoiceByID(ctx, sqlcgen.LockStudyProductionChoiceByIDParams{Owner: owner, ID: receipt.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyProductionChoiceRecord{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyProductionChoiceRecord{}, fmt.Errorf("lock study production choice: %w", err)
	}
	current := studyProductionChoiceFromRow(locked)
	if !studyProductionChoiceUndoMatches(current, owner, language, receipt) {
		return domain.StudyProductionChoiceRecord{}, domain.ErrStudyStale
	}
	return current, nil
}

// checkStudyProductionChoiceUndoFollowed refuses an undo once a Study action or
// Production grade followed the choice in the language.
func checkStudyProductionChoiceUndoFollowed(ctx context.Context, q *sqlcgen.Queries, owner, language string, current domain.StudyProductionChoiceRecord) error {
	acted, err := q.StudyActionSince(ctx, sqlcgen.StudyActionSinceParams{
		Owner: owner, Language: language, Since: current.UpdatedAt, Report: nullableUUIDArg(""), Discard: nullableUUIDArg(""),
		KnownMarkBatch: nullableUUIDArg(""),
	})
	if err != nil {
		return fmt.Errorf("study action since: %w", err)
	}
	if acted {
		return domain.ErrStudyStale
	}
	reviewed, err := q.StudyProductionReviewSince(ctx, sqlcgen.StudyProductionReviewSinceParams{Owner: owner, Language: language, Since: current.UpdatedAt})
	if err != nil {
		return fmt.Errorf("study production review since: %w", err)
	}
	if reviewed {
		return domain.ErrStudyStale
	}
	return nil
}

// applyStudyProductionChoiceUndo deletes the row when there was no previous
// choice, or restores the previous choice and chosen_at.
func applyStudyProductionChoiceUndo(ctx context.Context, q *sqlcgen.Queries, owner, language string, receipt domain.StudyProductionChoiceReceipt) error {
	if receipt.PreviousChoice == "" {
		rows, err := q.DeleteStudyProductionChoice(ctx, sqlcgen.DeleteStudyProductionChoiceParams{Owner: owner, ID: receipt.ID})
		if err != nil {
			return fmt.Errorf("delete study production choice: %w", err)
		}
		if rows == 0 {
			return domain.ErrStudyStale
		}
		return nil
	}
	_, err := q.RestoreStudyProductionChoice(ctx, sqlcgen.RestoreStudyProductionChoiceParams{
		Owner: owner, Language: language, ID: receipt.ID,
		Choice: string(receipt.PreviousChoice), ChosenAt: receipt.PreviousChosenAt.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrStudyStale
	}
	if err != nil {
		return fmt.Errorf("restore study production choice: %w", err)
	}
	return nil
}

// studyProductionChoiceUndoMatches reports whether a stored choice is the
// exclude version the receipt names, owned by the learner in the language,
// with a usable previous choice.
func studyProductionChoiceUndoMatches(record domain.StudyProductionChoiceRecord, owner, language string, receipt domain.StudyProductionChoiceReceipt) bool {
	if record.OwnerID != owner || record.Language != language || record.ID != receipt.ID {
		return false
	}
	if record.Choice != domain.StudyProductionExclude {
		return false
	}
	if !record.UpdatedAt.Equal(receipt.ExpectedUpdatedAt) {
		return false
	}
	if receipt.PreviousChoice == "" {
		return receipt.PreviousChosenAt.IsZero()
	}
	if _, ok := domain.ParseStudyProductionChoice(string(receipt.PreviousChoice)); !ok {
		return false
	}
	return !receipt.PreviousChosenAt.IsZero()
}

func studyProductionChoiceFromRow(row sqlcgen.StudyProductionChoice) domain.StudyProductionChoiceRecord {
	return domain.StudyProductionChoiceRecord{
		ID: row.ID, OwnerID: row.OwnerID,
		Language: row.Language, CanonicalLemma: row.CanonicalLemma,
		UPOS: domain.UPOS(row.Upos), LexicalDiscriminator: row.LexicalDiscriminator,
		Choice:   domain.StudyProductionChoice(row.Choice),
		ChosenAt: row.ChosenAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
