package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// StudyLanguageStatuses is the Study status the learner chose for each study
// language; a language with none is absent and is Acquiring (ADR 0145).
func (s *PostgresStore) StudyLanguageStatuses(ctx context.Context, owner string) (map[string]domain.StudyStatus, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyLanguageStatuses(ctx, owner)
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
// nothing else: no progress, batch, Boost or material.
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
