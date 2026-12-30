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

// lockStudySettingTx serializes first-plan creation with setting and status
// writes for one learner and language, even before any setting row exists. The
// advisory lock is taken before the setting row and plan row locks, matching
// the existing lock order (ADR 0193 A1, A2, A4).
func lockStudySettingTx(ctx context.Context, q *sqlcgen.Queries, owner, language string) error {
	if err := q.LockStudySetting(ctx, owner+":"+language); err != nil {
		return fmt.Errorf("lock study setting: %w", err)
	}
	return nil
}

// SetStudyLanguageStatus records the language's Study status and applies the
// same A2 transition rule as SetStudyStatusAndReplan (ADR 0193 §6; the
// 2026-12-29 amendment A2). It changes no progress or material and makes no
// plan.
func (s *PostgresStore) SetStudyLanguageStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	_, err := s.ChangeStudyStatus(ctx, owner, language, status, now)
	return err
}

func studyProductionIdentity(item domain.StudyItem) domain.StudyItem {
	item.Language = ""
	return item
}

// StudyNewWordsPerDay returns the language's New words a day setting (ADR 0193
// §3, §9). A NULL column and a language with no setting row both read as the
// default 10; an explicit 0 is preserved.
func (s *PostgresStore) StudyNewWordsPerDay(ctx context.Context, owner, language string) (domain.StudyNewWordsPerDay, error) {
	return studyNewWordsPerDayTx(ctx, s.queries(), owner, canonicalization.NormalizeLanguage(language))
}

// studyNewWordsPerDayTx reads the language's effective New words a day
// setting: a NULL column and an absent row both read as the default 10. It
// runs on the caller's transaction so a write can compare its previous value
// under the same lock.
func studyNewWordsPerDayTx(ctx context.Context, q *sqlcgen.Queries, owner, language string) (domain.StudyNewWordsPerDay, error) {
	value, err := q.GetStudyNewWordsPerDay(ctx, sqlcgen.GetStudyNewWordsPerDayParams{
		Owner: owner, Language: language,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DefaultStudyNewWordsPerDay, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get Study new words per day: %w", err)
	}
	return domain.StudyNewWordsPerDay(value), nil
}

// SetStudyNewWordsPerDay records the language's New words a day setting and
// lowers today's plan when the change is a strict decrease from the effective
// previous value, discarding that previous value (ADR 0193 A1, §9).
func (s *PostgresStore) SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	_, err := s.ChangeStudyNewWordsPerDay(ctx, owner, language, value, now)
	return err
}

// ChangeStudyNewWordsPerDay records the language's New words a day setting and
// lowers today's plan in the same transaction (ADR 0193 A1, §9): a strict
// decrease from the effective previous value removes unshown new-word entries
// from the end and re-spreads the rest, while raising or saving the same
// value leaves today's plan unchanged and restores no tombstone. A NULL column
// and an absent row both read as the default 10. A language with no setting
// row gets one with the Acquiring status, and an existing row keeps its
// status; a day with no plan has nothing to amend. It returns the effective
// previous value read under the same lock as the write.
func (s *PostgresStore) ChangeStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) (domain.StudyNewWordsPerDay, error) {
	if !value.Valid() {
		return 0, fmt.Errorf("set Study new words per day: invalid value %d", value)
	}
	language = canonicalization.NormalizeLanguage(language)
	var previous domain.StudyNewWordsPerDay
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		previous, err = s.changeStudyNewWordsPerDayTx(ctx, sqlcgen.New(tx), tx, owner, language, value, now)
		return err
	})
	if err != nil {
		return 0, err
	}
	return previous, nil
}

// setStudyNewWordsPerDayTx writes the setting and lowers today's plan in the
// caller's transaction, serialized with first-plan creation so a downgrade
// cannot leave a new plan holding cards planned under the old setting.
func (s *PostgresStore) setStudyNewWordsPerDayTx(ctx context.Context, q *sqlcgen.Queries, tx pgx.Tx, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	_, err := s.changeStudyNewWordsPerDayTx(ctx, q, tx, owner, language, value, now)
	return err
}

func (s *PostgresStore) changeStudyNewWordsPerDayTx(ctx context.Context, q *sqlcgen.Queries, tx pgx.Tx, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) (domain.StudyNewWordsPerDay, error) {
	if err := lockStudySettingTx(ctx, q, owner, language); err != nil {
		return 0, err
	}
	previous, err := studyNewWordsPerDayTx(ctx, q, owner, language)
	if err != nil {
		return 0, err
	}
	if err := q.UpsertStudyNewWordsPerDay(ctx, sqlcgen.UpsertStudyNewWordsPerDayParams{
		Owner: owner, Language: language, NewWordsPerDay: int(value), UpdatedAt: now,
	}); err != nil {
		return 0, fmt.Errorf("set Study new words per day: %w", err)
	}
	if value >= previous {
		return previous, nil
	}
	if err := s.recomputeStudyDayPlanForSettingTx(ctx, q, tx, owner, language, previous, value, now); err != nil {
		return 0, err
	}
	return previous, nil
}

// StudyLanguageLastStudied returns each study language's latest recognition or
// Production review time; a language with no review is absent (ADR 0195 §4).
func (s *PostgresStore) StudyLanguageLastStudied(ctx context.Context, owner string) (map[string]time.Time, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyLanguageLastStudied(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("list Study last studied times: %w", err)
	}
	last := make(map[string]time.Time, len(rows))
	for _, row := range rows {
		last[row.Language] = row.LastStudied
	}
	return last, nil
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
