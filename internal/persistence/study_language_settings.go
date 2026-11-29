package persistence

import (
	"context"
	"fmt"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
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
