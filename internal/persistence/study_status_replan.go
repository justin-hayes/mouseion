package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// SetStudyStatusAndReplan records the language's Study status and amends
// today's plan in the same transaction, discarding the previous status (ADR
// 0193 §3, §6, §9; the 2026-12-29 amendment A2).
func (s *PostgresStore) SetStudyStatusAndReplan(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	_, err := s.ChangeStudyStatus(ctx, owner, language, status, now)
	return err
}

// ChangeStudyStatus records the language's Study status and amends today's
// plan in the same transaction (ADR 0193 §3, §6, §9; the 2026-12-29 amendment
// A2). The status write preserves the language's New words a day setting.
// Only an existing plan that has held an entry is amended: a missing plan or a
// plan with no entries is left for the ordinary plan-making and first-fill
// rules. The plan row is locked, the order every plan mutation follows. It
// changes no progress or material and returns the previous status read under
// the same transaction.
func (s *PostgresStore) ChangeStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) (domain.StudyStatus, error) {
	if _, ok := domain.ParseStudyStatus(string(status)); !ok {
		return "", fmt.Errorf("set Study status: unknown status %q", status)
	}
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(domain.StudyDay(now))
	if err != nil {
		return "", err
	}
	var previous domain.StudyStatus
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := lockStudySettingTx(ctx, q, owner, language); err != nil {
			return err
		}
		var err error
		previous, err = lockAndRecordStudyStatusTx(ctx, q, owner, language, status, now)
		if err != nil {
			return err
		}
		locked, found, err := lockStudyDayPlanForStatusTx(ctx, q, owner, language, day)
		if err != nil || !found || previous == status {
			return err
		}
		return s.replanStudyDayPlanForStatusTx(ctx, q, locked, owner, previous, status, now)
	})
	if err != nil {
		return "", err
	}
	return previous, nil
}

// lockAndRecordStudyStatusTx locks the setting row, reads the previous status
// and writes the new one, preserving New words a day.
func lockAndRecordStudyStatusTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, status domain.StudyStatus, now time.Time) (domain.StudyStatus, error) {
	previous := domain.StudyStatusAcquiring
	row, err := q.LockStudyLanguageSettingStatus(ctx, sqlcgen.LockStudyLanguageSettingStatusParams{Owner: owner, Language: language})
	if err == nil {
		parsed, valid := domain.ParseStudyStatus(row)
		if !valid {
			return "", fmt.Errorf("stored Study status of %q is %q", language, row)
		}
		previous = parsed
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("lock Study status: %w", err)
	}
	if err := q.UpsertStudyLanguageStatus(ctx, sqlcgen.UpsertStudyLanguageStatusParams{
		Owner: owner, Language: language, Status: string(status), UpdatedAt: now,
	}); err != nil {
		return "", fmt.Errorf("set Study status: %w", err)
	}
	return previous, nil
}

// lockStudyDayPlanForStatusTx locks today's plan when one exists; found is
// false when no plan has been made yet. It never creates a plan.
func lockStudyDayPlanForStatusTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, day pgtype.Date) (sqlcgen.StudyDayPlan, bool, error) {
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{
		Owner: owner, Language: language, StudyDay: day,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.StudyDayPlan{}, false, nil
	}
	if err != nil {
		return sqlcgen.StudyDayPlan{}, false, fmt.Errorf("lock study day plan of day: %w", err)
	}
	return locked, true, nil
}

// replanStudyDayPlanForStatusTx amends the locked plan for a status transition
// and applies the difference in the caller's transaction. A plan with no
// entries has never held one and is not amended here.
func (s *PostgresStore) replanStudyDayPlanForStatusTx(ctx context.Context, q *sqlcgen.Queries, locked sqlcgen.StudyDayPlan, owner string, previous, status domain.StudyStatus, now time.Time) error {
	plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
	if err != nil {
		return err
	}
	if len(plan.Items) == 0 {
		return nil
	}
	updated, err := domain.RecomputeStudyDayPlanForStatus(plan, previous, status, now)
	if err != nil {
		return err
	}
	return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, plan.Items, updated.Items)
}
