package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// StudyLanguageStatuses is the Study status the learner chose for each study
// language; a language with none is absent and is Acquiring (ADR 0145).
func (s *PostgresStore) StudyLanguageStatuses(ctx context.Context, owner string) (map[string]domain.StudyStatus, error) {
	rows, err := s.queries().ListStudyLanguageStatuses(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("list Study statuses: %w", err)
	}
	statuses := make(map[string]domain.StudyStatus, len(rows))
	for _, row := range rows {
		status, ok := domain.ParseStudyStatus(row.Status)
		if !ok {
			return nil, fmt.Errorf("stored Study status of %q is %q", row.Language, row.Status)
		}
		statuses[row.Language] = status
	}
	return statuses, nil
}

// SetStudyLanguageStatus records the language's Study status. It changes
// nothing else: no progress, batch or material.
func (s *PostgresStore) SetStudyLanguageStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	if _, ok := domain.ParseStudyStatus(string(status)); !ok {
		return fmt.Errorf("set Study status: unknown status %q", status)
	}
	err := sqlcgen.New(s.pool).UpsertStudyLanguageStatus(ctx, sqlcgen.UpsertStudyLanguageStatusParams{Owner: owner, Language: language, Status: string(status), UpdatedAt: now})
	if err != nil {
		return fmt.Errorf("set Study status: %w", err)
	}
	return nil
}

// StudyNewWordsPerDay returns the language's New words a day setting (ADR 0193
// §3, §9). A NULL column and a language with no setting row both read as the
// default 10; an explicit 0 is preserved.
func (s *PostgresStore) StudyNewWordsPerDay(ctx context.Context, owner, language string) (domain.StudyNewWordsPerDay, error) {
	value, err := s.queries().GetStudyNewWordsPerDay(ctx, sqlcgen.GetStudyNewWordsPerDayParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DefaultStudyNewWordsPerDay, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get Study new words per day: %w", err)
	}
	return domain.StudyNewWordsPerDay(value), nil
}

// SetStudyNewWordsPerDay records the language's New words a day setting. It
// changes only the setting and updated_at: a language with no setting row gets
// one with the Acquiring status, and an existing row keeps its status and
// priority.
func (s *PostgresStore) SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	if !value.Valid() {
		return fmt.Errorf("set Study new words per day: invalid value %d", value)
	}
	err := s.queries().UpsertStudyNewWordsPerDay(ctx, sqlcgen.UpsertStudyNewWordsPerDayParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language), NewWordsPerDay: int(value), UpdatedAt: now,
	})
	if err != nil {
		return fmt.Errorf("set Study new words per day: %w", err)
	}
	return nil
}

// StudyLanguagePriorities is the position the learner gave each study language;
// a language not placed is absent (ADR 0145).
func (s *PostgresStore) StudyLanguagePriorities(ctx context.Context, owner string) (map[string]int, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyLanguagePriorities(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("list Study priorities: %w", err)
	}
	positions := make(map[string]int, len(rows))
	for _, row := range rows {
		positions[row.Language] = row.PriorityPosition
	}
	return positions, nil
}

// SetStudyLanguagePriorities records the positions together or not at all. A
// language with no setting row gets one with the Acquiring status; the status
// of an existing row is left alone.
func (s *PostgresStore) SetStudyLanguagePriorities(ctx context.Context, owner string, positions map[string]int, now time.Time) (err error) {
	for language, position := range positions {
		if position < 1 {
			return fmt.Errorf("set Study priorities: position %d of %q is not positive", position, language)
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("set Study priorities: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	for language, position := range positions {
		if err := q.UpsertStudyLanguagePriority(ctx, sqlcgen.UpsertStudyLanguagePriorityParams{Owner: owner, Language: language, Position: position, UpdatedAt: now}); err != nil {
			return fmt.Errorf("set Study priorities: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("set Study priorities: %w", err)
	}
	return nil
}

// GetStoredActiveStudyLanguage returns the nullable learner context without
// resolving it against the currently derived study-language set.
func (s *PostgresStore) GetStoredActiveStudyLanguage(ctx context.Context, owner string) (string, error) {
	value, err := s.queries().GetStoredActiveStudyLanguage(ctx, owner)
	if err != nil {
		return "", missing(err)
	}
	return pgText(value), nil
}

// SetActiveStudyLanguage stores only the context pointer. Callers validate it
// against the learner's allowed language context before writing; reads remain lazy.
func (s *PostgresStore) SetActiveStudyLanguage(ctx context.Context, owner, language string) error {
	language = canonicalization.NormalizeLanguage(strings.TrimSpace(language))
	affected, err := s.queries().SetActiveStudyLanguage(ctx, sqlcgen.SetActiveStudyLanguageParams{
		ID: owner, ActiveStudyLanguage: nullableTextArg(language),
	})
	if err == nil && affected == 0 {
		return ErrNotFound
	}
	return err
}

// MostRecentlyActivatedStudyLanguage is deliberately a read-time fallback;
// creating or retagging a Book never updates the stored context eagerly. It
// orders by the Book's creation time, since no Book is ever restored.
func (s *PostgresStore) MostRecentlyActivatedStudyLanguage(ctx context.Context, owner string) (string, error) {
	value, err := s.queries().MostRecentlyActivatedStudyLanguage(ctx, owner)
	if err != nil {
		return "", missing(err)
	}
	return value, nil
}

func (s *PostgresStore) ListStudyProgressLanguages(ctx context.Context, owner string) ([]domain.StudyLanguage, error) {
	rows, err := s.queries().ListStudyProgressLanguages(ctx, owner)
	if err != nil {
		return nil, err
	}
	var out []domain.StudyLanguage
	for _, row := range rows {
		out = append(out, domain.StudyLanguage{Language: row.Language, DisplayName: row.DisplayName})
	}
	return out, nil
}
