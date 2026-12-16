package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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

// SetStudyLanguageStatus records the language's Study status. Pausing removes
// today's unshown Production plan entries with reason status; unpausing or
// changing the status restores eligible removed entries, leaving shown cards
// active. It changes no progress or material.
func (s *PostgresStore) SetStudyLanguageStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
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
		if err := q.UpsertStudyLanguageStatus(ctx, sqlcgen.UpsertStudyLanguageStatusParams{Owner: owner, Language: language, Status: string(status), UpdatedAt: now}); err != nil {
			return fmt.Errorf("set Study status: %w", err)
		}
		if status == domain.StudyStatusPaused {
			return removeStatusStudyDayPlanProductionItems(ctx, q, owner, language, day, now)
		}
		return s.restoreStatusStudyDayPlanProductionItems(ctx, q, tx, owner, language, now)
	})
}

func removeStatusStudyDayPlanProductionItems(ctx context.Context, q *sqlcgen.Queries, owner, language string, day pgtype.Date, now time.Time) error {
	if _, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day}); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	if _, err := q.RemoveStatusStudyDayPlanProductionItems(ctx, sqlcgen.RemoveStatusStudyDayPlanProductionItemsParams{
		RemovedAt: now.UTC(), Owner: owner, Language: language, StudyDay: day,
	}); err != nil {
		return fmt.Errorf("remove status study day plan production items: %w", err)
	}
	return nil
}

func (s *PostgresStore) restoreStatusStudyDayPlanProductionItems(ctx context.Context, q *sqlcgen.Queries, tx pgx.Tx, owner, language string, now time.Time) error {
	txStore := &PostgresStore{pool: s.pool, tx: tx, studyFrequencies: s.studyFrequencies}
	plan, err := txStore.GetStudyDayPlan(ctx, owner, language, domain.StudyDay(now))
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	progress, err := txStore.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	words, err := txStore.studyProductionPlanWords(ctx, owner, language, progress)
	if err != nil {
		return err
	}
	byIdentity := make(map[domain.StudyItem]domain.StudyProductionPlanWord, len(words))
	for _, word := range words {
		byIdentity[studyProductionIdentity(word.Progress.StudyItem)] = word
	}
	for _, item := range plan.Items {
		word, ok := byIdentity[studyProductionIdentity(item.Item)]
		if !ok || !restorableStatusProductionItem(item, word) {
			continue
		}
		if _, err := q.RestoreStudyDayPlanItem(ctx, sqlcgen.RestoreStudyDayPlanItemParams{
			Owner: owner, Plan: plan.ID, Item: item.ID, Reason: string(domain.StudyDayPlanRemovedStatus),
		}); err != nil {
			return fmt.Errorf("restore status study day plan item: %w", err)
		}
	}
	return nil
}

func restorableStatusProductionItem(item domain.StudyDayPlanItem, word domain.StudyProductionPlanWord) bool {
	if item.RemovedReason != domain.StudyDayPlanRemovedStatus || !item.CompletedAt.IsZero() || !word.HasUsableSentence {
		return false
	}
	if item.Kind != domain.StudyDayPlanProductionReview && item.Kind != domain.StudyDayPlanFirstProduction {
		return false
	}
	return domain.StudyProductionEligible(word.Progress, word.Eligibility)
}

func studyProductionIdentity(item domain.StudyItem) domain.StudyItem {
	item.Language = ""
	return item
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

// SetStudyNewWordsPerDay records the language's New words a day setting and
// amends today's plan in the same transaction (ADR 0193 §6, §9): raising it
// adds ready candidates, lowering it removes unshown new-word entries from the
// end, and both re-spread the rest of the session. A language with no setting
// row gets one with the Acquiring status, and an existing row keeps its status
// and priority; a day with no plan has nothing to amend.
func (s *PostgresStore) SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	if !value.Valid() {
		return fmt.Errorf("set Study new words per day: invalid value %d", value)
	}
	language = canonicalization.NormalizeLanguage(language)
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := q.UpsertStudyNewWordsPerDay(ctx, sqlcgen.UpsertStudyNewWordsPerDayParams{
			Owner: owner, Language: language, NewWordsPerDay: int(value), UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("set Study new words per day: %w", err)
		}
		return s.recomputeStudyDayPlanForSettingTx(ctx, q, tx, owner, language, value, now)
	})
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
