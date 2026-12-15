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
	rows, err := sqlcgen.New(s.pool).ListStudyProductionChoices(ctx, sqlcgen.ListStudyProductionChoicesParams{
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
	return nil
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
