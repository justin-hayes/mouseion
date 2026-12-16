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

// transactionStore returns a store whose reads and queries run on tx, so a
// plan amendment reads one snapshot in its write transaction.
func (s *PostgresStore) transactionStore(tx pgx.Tx) *PostgresStore {
	return &PostgresStore{
		pool: s.pool, tx: tx, studyFrequencies: s.studyFrequencies,
		studyIdiomsActive: s.studyIdiomsActive, studyIdiomIndexVersion: s.studyIdiomIndexVersion,
	}
}

// SetNoNewWordsToday records or clears the learner's No new words today choice
// on today's plan in one transaction (ADR 0193 §6, §9). Setting it when already
// set, or undoing when already clear, changes nothing. Setting it tombstones
// every active unshown new-word entry with reason setting; undo restores the
// plan's setting tombstones up to the current setting, fills from ready
// candidates, and re-spreads the active unshown new words and Production
// entries. A day with no plan has nothing to record.
//
//nolint:gocognit,nestif // one transaction handles the flag set and its undo branches.
func (s *PostgresStore) SetNoNewWordsToday(ctx context.Context, owner, language string, disabled bool, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(domain.StudyDay(now))
	if err != nil {
		return err
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{
			Owner: owner, Language: language, StudyDay: day,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock study day plan of day: %w", err)
		}
		if disabled {
			if locked.NoNewWordsToday {
				return nil
			}
			plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
			if err != nil {
				return err
			}
			updated, err := domain.SetStudyDayPlanNoNewWordsToday(plan, true, 0, nil, domain.StudyStatusAcquiring, now)
			if err != nil {
				return err
			}
			if err := q.SetStudyDayPlanNoNewWordsToday(ctx, sqlcgen.SetStudyDayPlanNoNewWordsTodayParams{
				NoNewWordsToday: true, Owner: owner, ID: plan.ID,
			}); err != nil {
				return fmt.Errorf("set study day plan no new words today: %w", err)
			}
			return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, plan.Items, updated.Items)
		}
		if !locked.NoNewWordsToday {
			return nil
		}
		txStore := s.transactionStore(tx)
		statuses, err := txStore.StudyLanguageStatuses(ctx, owner)
		if err != nil {
			return err
		}
		status := domain.StudyStatusOf(statuses, language)
		setting, err := txStore.StudyNewWordsPerDay(ctx, owner, language)
		if err != nil {
			return err
		}
		plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
		if err != nil {
			return err
		}
		var candidates []domain.StudyItem
		if status == domain.StudyStatusAcquiring {
			progress, err := txStore.ListStudyProgress(ctx, owner, language)
			if err != nil {
				return err
			}
			candidates, err = txStore.readyNewWordCandidates(ctx, owner, language, progress, now)
			if err != nil {
				return err
			}
		}
		updated, err := domain.SetStudyDayPlanNoNewWordsToday(plan, false, setting, candidates, status, now)
		if err != nil {
			return err
		}
		if err := q.SetStudyDayPlanNoNewWordsToday(ctx, sqlcgen.SetStudyDayPlanNoNewWordsTodayParams{
			NoNewWordsToday: false, Owner: owner, ID: plan.ID,
		}); err != nil {
			return fmt.Errorf("set study day plan no new words today: %w", err)
		}
		return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, plan.Items, updated.Items)
	})
}

// recomputeStudyDayPlanForSettingTx amends today's plan for a new setting in
// the caller's transaction, after the setting write. A day with no plan has
// nothing to amend. It loads today's plan under its row lock, reads one
// snapshot for the candidates, and applies the domain recomputation.
func (s *PostgresStore) recomputeStudyDayPlanForSettingTx(ctx context.Context, q *sqlcgen.Queries, tx pgx.Tx, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	day, err := studyDayDate(domain.StudyDay(now))
	if err != nil {
		return err
	}
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{
		Owner: owner, Language: language, StudyDay: day,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
	if err != nil {
		return err
	}
	txStore := s.transactionStore(tx)
	statuses, err := txStore.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return err
	}
	status := domain.StudyStatusOf(statuses, language)
	var candidates []domain.StudyItem
	if status == domain.StudyStatusAcquiring && !plan.NoNewWordsToday {
		progress, err := txStore.ListStudyProgress(ctx, owner, language)
		if err != nil {
			return err
		}
		candidates, err = txStore.readyNewWordCandidates(ctx, owner, language, progress, now)
		if err != nil {
			return err
		}
	}
	updated, err := domain.RecomputeStudyDayPlanForSetting(plan, candidates, value, status, now)
	if err != nil {
		return err
	}
	return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, plan.Items, updated.Items)
}

func studyDayPlanWithItemsTx(ctx context.Context, q *sqlcgen.Queries, row sqlcgen.StudyDayPlan) (domain.StudyDayPlan, error) {
	plan := studyDayPlanFromRow(row)
	rows, err := q.ListStudyDayPlanItems(ctx, sqlcgen.ListStudyDayPlanItemsParams{Owner: row.OwnerID, Plan: row.ID})
	if err != nil {
		return domain.StudyDayPlan{}, fmt.Errorf("list study day plan items: %w", err)
	}
	plan.Items = make([]domain.StudyDayPlanItem, 0, len(rows))
	for _, itemRow := range rows {
		plan.Items = append(plan.Items, studyDayPlanItemFromRow(itemRow, plan.Language))
	}
	return plan, nil
}

// applyStudyDayPlanAmendmentTx persists the difference between a plan's items
// before and after a recomputation: tombstones, restores, position moves and
// inserted entries. Positions are unique deferrable, so an amendment's moves
// settle together at commit.
//
//nolint:gocognit // one transaction applies removals, restores, moves and inserts.
func applyStudyDayPlanAmendmentTx(ctx context.Context, q *sqlcgen.Queries, owner, planID string, before, after []domain.StudyDayPlanItem) error {
	beforeByID := make(map[string]domain.StudyDayPlanItem, len(before))
	for _, item := range before {
		beforeByID[item.ID] = item
	}
	for _, item := range after {
		if item.ID == "" {
			continue
		}
		previous, ok := beforeByID[item.ID]
		if !ok {
			continue
		}
		switch {
		case previous.RemovedAt.IsZero() && !item.RemovedAt.IsZero():
			if _, err := q.RemoveStudyDayPlanItem(ctx, sqlcgen.RemoveStudyDayPlanItemParams{
				RemovedAt: item.RemovedAt.UTC(), Reason: string(item.RemovedReason),
				Owner: owner, Plan: planID, Item: item.ID,
			}); err != nil {
				return fmt.Errorf("remove study day plan item: %w", err)
			}
		case !previous.RemovedAt.IsZero() && item.RemovedAt.IsZero():
			if _, err := q.RestoreStudyDayPlanItem(ctx, sqlcgen.RestoreStudyDayPlanItemParams{
				Owner: owner, Plan: planID, Item: item.ID, Reason: string(previous.RemovedReason),
			}); err != nil {
				return fmt.Errorf("restore study day plan item: %w", err)
			}
		}
		if previous.Position != item.Position {
			rows, err := q.UpdateStudyDayPlanItemPosition(ctx, sqlcgen.UpdateStudyDayPlanItemPositionParams{
				Position: item.Position, Owner: owner, Plan: planID, ID: item.ID,
			})
			if err != nil {
				return fmt.Errorf("update study day plan item position: %w", err)
			}
			if rows != 1 {
				return fmt.Errorf("update study day plan item position: item %s is not movable", item.ID)
			}
		}
	}
	for _, item := range after {
		if item.ID != "" {
			continue
		}
		if _, err := q.InsertStudyDayPlanItem(ctx, sqlcgen.InsertStudyDayPlanItemParams{
			Owner: owner, Plan: planID, Position: item.Position, Kind: string(item.Kind),
			ItemKind: item.Item.ItemKind.String(), CanonicalLemma: item.Item.CanonicalLemma,
			Upos: string(item.Item.UPOS), LexicalDiscriminator: item.Item.LexicalDiscriminator,
		}); err != nil {
			return fmt.Errorf("insert study day plan item: %w", err)
		}
	}
	return nil
}

// StudyReviewForecast counts tomorrow's forecast line: recognition reviews due
// on the next Study day or earlier plus Production reviews due on the next
// Study day under the current status, eligibility and frequency (ADR 0193 §9).
// It reads Study progress, Production progress, choices, statuses and corpus
// forms only, with no candidate or provider work.
func (s *PostgresStore) StudyReviewForecast(ctx context.Context, owner, language string, now time.Time) (int, error) {
	language = canonicalization.NormalizeLanguage(language)
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return 0, err
	}
	production, err := s.ListStudyProduction(ctx, owner, language)
	if err != nil {
		return 0, err
	}
	choices, err := s.ListStudyProductionChoices(ctx, owner, language)
	if err != nil {
		return 0, err
	}
	statuses, err := s.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return 0, err
	}
	status := domain.StudyStatusOf(statuses, language)
	table := s.StudyFrequencyTable(language)
	forms := map[domain.StudyItem][]string{}
	if table != nil {
		identities := make([]domain.StudyItem, 0, len(progress))
		for _, word := range progress {
			if domain.StudyProductionEligible(word, domain.StudyProductionEligibility{Choice: domain.StudyProductionInclude}) {
				identities = append(identities, word.StudyItem)
			}
		}
		forms, err = s.ListStudyFrequencyForms(ctx, owner, language, identities)
		if err != nil {
			return 0, err
		}
	}
	return domain.StudyTomorrowReviewForecast(progress, production, choices, forms, table, status, now), nil
}
