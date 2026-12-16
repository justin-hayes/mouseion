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

// SetStudyStatusAndReplan records the language's Study status and ensures and
// amends today's plan in the same transaction (ADR 0193 §3, §6, §9). The
// status write preserves the language's New words a day setting and priority.
// A missing plan is made under the new status; an existing plan is re-planned
// for the transition, re-spreading the rest of the session. The plan row is
// locked, the order every plan mutation follows. It changes no progress or
// material.
func (s *PostgresStore) SetStudyStatusAndReplan(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	if _, ok := domain.ParseStudyStatus(string(status)); !ok {
		return fmt.Errorf("set Study status: unknown status %q", status)
	}
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(domain.StudyDay(now))
	if err != nil {
		return err
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		txStore := s.transactionStore(tx)
		previous, err := lockAndRecordStudyStatusTx(ctx, q, owner, language, status, now)
		if err != nil {
			return err
		}
		locked, created, err := s.studyDayPlanForStatusTx(ctx, q, txStore, owner, language, day, now)
		if err != nil {
			return err
		}
		if created || previous == status {
			return nil
		}
		return s.replanStudyDayPlanForStatusTx(ctx, q, txStore, locked, owner, language, previous, status, now)
	})
}

// lockAndRecordStudyStatusTx locks the setting row, reads the previous status
// and writes the new one, preserving New words a day and priority.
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

// studyDayPlanForStatusTx locks today's plan, creating it under the current
// status when none exists. created reports a fresh plan, which needs no
// transition amendment.
func (s *PostgresStore) studyDayPlanForStatusTx(ctx context.Context, q *sqlcgen.Queries, txStore *PostgresStore, owner, language string, day pgtype.Date, now time.Time) (sqlcgen.StudyDayPlan, bool, error) {
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{
		Owner: owner, Language: language, StudyDay: day,
	})
	if err == nil {
		return locked, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.StudyDayPlan{}, false, fmt.Errorf("lock study day plan of day: %w", err)
	}
	claimed, err := q.ClaimStudyDayPlan(ctx, sqlcgen.ClaimStudyDayPlanParams{
		Owner: owner, Language: language, StudyDay: day,
		NoNewWordsToday: false, CreatedAt: now.UTC(),
	})
	switch {
	case err == nil:
		_, err := s.planAndInsertStudyDayPlanTx(ctx, q, txStore, claimed, owner, language, now)
		return sqlcgen.StudyDayPlan{}, true, err
	case errors.Is(err, pgx.ErrNoRows):
		locked, err = q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{
			Owner: owner, Language: language, StudyDay: day,
		})
		if err != nil {
			return sqlcgen.StudyDayPlan{}, false, fmt.Errorf("lock study day plan of day: %w", err)
		}
		return locked, false, nil
	default:
		return sqlcgen.StudyDayPlan{}, false, fmt.Errorf("claim study day plan: %w", err)
	}
}

// replanStudyDayPlanForStatusTx amends the locked plan for a status transition
// and applies the difference in the caller's transaction.

func (s *PostgresStore) replanStudyDayPlanForStatusTx(ctx context.Context, q *sqlcgen.Queries, txStore *PostgresStore, locked sqlcgen.StudyDayPlan, owner, language string, previous, status domain.StudyStatus, now time.Time) error {
	plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
	if err != nil {
		return err
	}
	needNewWords, needProduction := statusReplanReads(previous, status)
	var progress []domain.StudyProgress
	if needNewWords || needProduction {
		progress, err = txStore.ListStudyProgress(ctx, owner, language)
		if err != nil {
			return err
		}
	}
	var (
		setting           domain.StudyNewWordsPerDay
		newWordCandidates []domain.StudyItem
		productionWords   []domain.StudyProductionPlanWord
	)
	if needNewWords {
		setting, newWordCandidates, err = loadStatusNewWordsTx(ctx, txStore, plan.NoNewWordsToday, owner, language, progress, now)
		if err != nil {
			return err
		}
	}
	if needProduction {
		productionWords, err = txStore.studyProductionPlanWords(ctx, owner, language, progress)
		if err != nil {
			return err
		}
	}
	updated, err := domain.RecomputeStudyDayPlanForStatus(plan, previous, status, setting, newWordCandidates, productionWords, now)
	if err != nil {
		return err
	}
	return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, plan.Items, updated.Items)
}

func loadStatusNewWordsTx(ctx context.Context, txStore *PostgresStore, noNewWords bool, owner, language string, progress []domain.StudyProgress, now time.Time) (domain.StudyNewWordsPerDay, []domain.StudyItem, error) {
	setting, err := txStore.StudyNewWordsPerDay(ctx, owner, language)
	if err != nil {
		return 0, nil, err
	}
	if noNewWords {
		return setting, nil, nil
	}
	candidates, err := txStore.readyNewWordCandidates(ctx, owner, language, progress, now)
	if err != nil {
		return 0, nil, err
	}
	return setting, candidates, nil
}

// statusReplanReads reports which candidate reads a transition needs.
func statusReplanReads(previous, status domain.StudyStatus) (newWords, production bool) {
	switch status {
	case domain.StudyStatusAcquiring:
		return previous == domain.StudyStatusMaintaining || previous == domain.StudyStatusPaused, previous == domain.StudyStatusPaused
	case domain.StudyStatusMaintaining:
		return false, previous == domain.StudyStatusPaused
	case domain.StudyStatusPaused:
		return false, false
	}
	return false, false
}
