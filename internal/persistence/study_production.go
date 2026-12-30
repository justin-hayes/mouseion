package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyProduction returns every word's Production progress in the study
// language, oldest first. A word's language lives on its Study progress.
func (s *PostgresStore) ListStudyProduction(ctx context.Context, owner, language string) ([]domain.ProductionProgress, error) {
	rows, err := s.queries().ListStudyProduction(ctx, sqlcgen.ListStudyProductionParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study production: %w", err)
	}
	progress := make([]domain.ProductionProgress, 0, len(rows))
	for _, row := range rows {
		progress = append(progress, productionProgressFromRow(row))
	}
	return progress, nil
}

// RecordStudyProductionGrade stores one graded production review: the log row
// with the state before and after, and the word's new production memory,
// created at the first grade. The word's Study progress is locked first, so a
// card graded twice is graded once: the second grade returns
// domain.ErrStudyStale. It never writes Study progress or the review log.
// ErrNotFound means the word is not the learner's.
func (s *PostgresStore) RecordStudyProductionGrade(ctx context.Context, owner string, record domain.StudyProductionGradeRecord) error {
	if !validUUID(record.ProgressID) {
		return ErrNotFound
	}
	day, err := studyDayDate(record.StudyDay)
	if err != nil {
		return err
	}
	if err := validateStudyProductionGradeRecord(record); err != nil {
		return err
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := lockStudyActionScopeForProgressTx(ctx, q, owner, record.ProgressID); err != nil {
			return err
		}
		return recordStudyProductionGradeTx(ctx, q, owner, record, day)
	})
}

func validateStudyProductionGradeRecord(record domain.StudyProductionGradeRecord) error {
	if _, ok := domain.ParseStudyGrade(string(record.Grade)); !ok {
		return fmt.Errorf("record study production grade: unknown grade %q", record.Grade)
	}
	kind := record.ContextKind
	if kind == "" {
		kind = domain.ReviewContextIntroducing
	}
	if kind != domain.ReviewContextIntroducing && kind != domain.ReviewContextReview {
		return fmt.Errorf("record study production grade: unknown context kind %q", kind)
	}
	if (kind == domain.ReviewContextReview) != (record.ReviewContextID != "") {
		return fmt.Errorf("record study production grade: context kind %q does not match review context %q", kind, record.ReviewContextID)
	}
	hasPlan := record.PlanID != "" || record.PlanItemID != "" || record.PlanItemKind != ""
	if hasPlan && (record.PlanID == "" || record.PlanItemID == "" || record.PlanItemKind == "") {
		return domain.ErrStudyStale
	}
	return nil
}

func recordStudyProductionGradeTx(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyProductionGradeRecord, day pgtype.Date) error {
	locked, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: record.ProgressID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock study progress: %w", err)
	}
	beforeProgress := studyProgressFromRow(locked)
	if beforeProgress.Withdrawn {
		return domain.ErrStudyStale
	}
	if err := refuseStaleStudyAnswerMaterial(ctx, q, owner, beforeProgress, record.MaterialID); err != nil {
		return err
	}
	held, err := q.IsStudyItemProductionHeld(ctx, sqlcgen.IsStudyItemProductionHeldParams{
		Owner: owner, ItemKind: beforeProgress.ItemKind.String(), Language: beforeProgress.Language,
		CanonicalLemma: beforeProgress.CanonicalLemma, Upos: string(beforeProgress.UPOS), LexicalDiscriminator: beforeProgress.LexicalDiscriminator,
	})
	if err != nil {
		return fmt.Errorf("check study production hold: %w", err)
	}
	if held {
		return domain.ErrStudyStale
	}
	if err := requireProductionChoiceAllowsGrade(ctx, q, owner, beforeProgress); err != nil {
		return err
	}
	production, before, err := lockOrCreateStudyProduction(ctx, q, owner, record)
	if err != nil {
		return err
	}
	materialID := record.MaterialID
	if materialID == "" {
		materialID = beforeProgress.MaterialID
	}
	if err := appendStudyProductionReview(ctx, q, owner, record, production, before, materialID, day); err != nil {
		return err
	}
	if record.PlanID != "" {
		return answerStudyProductionPlanItemTx(ctx, q, owner, beforeProgress, record, day)
	}
	return nil
}

// answerStudyProductionPlanItemTx records one committed Production answer on
// the plan entry in the caller's transaction through the shared plan-answer
// transaction after the progress, choice and Production row are locked and the
// plan row is locked next. Got it completes the entry and clears its Again
// gap; Again sets the answer count after which it returns. A removed,
// completed, foreign or mismatched entry is stale, rolling back the Production
// grade too.
func answerStudyProductionPlanItemTx(ctx context.Context, q *sqlcgen.Queries, owner string, before domain.StudyProgress, record domain.StudyProductionGradeRecord, day pgtype.Date) error {
	if record.PlanItemKind != domain.StudyDayPlanProductionReview && record.PlanItemKind != domain.StudyDayPlanFirstProduction {
		return domain.ErrStudyStale
	}
	return answerStudyDayPlanItemTx(ctx, q, owner, before, studyPlanAnswer{
		PlanID: record.PlanID, PlanItemID: record.PlanItemID, Kind: record.PlanItemKind,
		StudyDay: record.StudyDay, AnsweredAt: record.ReviewedAt,
		Complete: record.Grade == domain.StudyGradeGotIt,
	}, day)
}

// requireProductionChoiceAllowsGrade rechecks the word's latest Production
// choice under its locked Study progress row, so an exclude cannot race a
// grade. An excluded word's Production card is stale.
func requireProductionChoiceAllowsGrade(ctx context.Context, q *sqlcgen.Queries, owner string, progress domain.StudyProgress) error {
	choice, err := q.LockStudyProductionChoiceOfIdentity(ctx, sqlcgen.LockStudyProductionChoiceOfIdentityParams{
		Owner: owner, Language: progress.Language, CanonicalLemma: progress.CanonicalLemma,
		Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock study production choice: %w", err)
	}
	if domain.StudyProductionChoice(choice.Choice) == domain.StudyProductionExclude {
		return domain.ErrStudyStale
	}
	return nil
}

// lockOrCreateStudyProduction reads a word's Production progress under lock, or
// creates it from the first grade's new memory. A repeated first grade, or a
// grade of a card shown with another production rep count, is
// domain.ErrStudyStale.
func lockOrCreateStudyProduction(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyProductionGradeRecord) (sqlcgen.StudyProductionProgress, domain.StudyMemory, error) {
	row, err := q.LockStudyProductionByProgress(ctx, sqlcgen.LockStudyProductionByProgressParams{Owner: owner, Progress: record.ProgressID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if record.ExpectedReps != 0 {
			return sqlcgen.StudyProductionProgress{}, domain.StudyMemory{}, domain.ErrStudyStale
		}
		created, err := q.InsertStudyProduction(ctx, insertStudyProductionParams(owner, record.ProgressID, record.After))
		if errors.Is(err, pgx.ErrNoRows) {
			// Another request created the progress first, so the card is stale.
			return sqlcgen.StudyProductionProgress{}, domain.StudyMemory{}, domain.ErrStudyStale
		}
		if err != nil {
			return sqlcgen.StudyProductionProgress{}, domain.StudyMemory{}, fmt.Errorf("insert study production: %w", err)
		}
		return created, domain.NewProductionMemory(record.ReviewedAt), nil
	case err != nil:
		return sqlcgen.StudyProductionProgress{}, domain.StudyMemory{}, fmt.Errorf("lock study production: %w", err)
	}
	production := productionProgressFromRow(row)
	if production.Memory.Reps != record.ExpectedReps {
		return sqlcgen.StudyProductionProgress{}, domain.StudyMemory{}, domain.ErrStudyStale
	}
	if err := q.UpdateStudyProductionMemory(ctx, updateStudyProductionMemoryParams(owner, production.ID, record.After)); err != nil {
		return sqlcgen.StudyProductionProgress{}, domain.StudyMemory{}, fmt.Errorf("update study production: %w", err)
	}
	return row, production.Memory, nil
}

func insertStudyProductionParams(owner, progress string, after domain.StudyMemory) sqlcgen.InsertStudyProductionParams {
	return sqlcgen.InsertStudyProductionParams{
		State: string(after.State), Due: after.Due.UTC(), Stability: after.Stability, Difficulty: after.Difficulty,
		ScheduledDays: after.ScheduledDays, Reps: after.Reps, Lapses: after.Lapses, RemainingSteps: after.RemainingSteps,
		LastReview: pgtype.Timestamptz{Time: after.LastReview.UTC(), Valid: !after.LastReview.IsZero()},
		Owner:      owner, Progress: progress,
	}
}

func updateStudyProductionMemoryParams(owner, id string, after domain.StudyMemory) sqlcgen.UpdateStudyProductionMemoryParams {
	return sqlcgen.UpdateStudyProductionMemoryParams{
		State: string(after.State), Due: after.Due.UTC(), Stability: after.Stability, Difficulty: after.Difficulty,
		ScheduledDays: after.ScheduledDays, Reps: after.Reps, Lapses: after.Lapses, RemainingSteps: after.RemainingSteps,
		LastReview: pgtype.Timestamptz{Time: after.LastReview.UTC(), Valid: !after.LastReview.IsZero()},
		Owner:      owner, ID: id,
	}
}

// appendStudyProductionReview appends the production log row. It records the
// material the card showed, falling back to the word's Study material when the
// record names none, and the Review context a Review-context card showed. No
// row means the context is not the word's, so the grade is stale.
func appendStudyProductionReview(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyProductionGradeRecord, production sqlcgen.StudyProductionProgress, before domain.StudyMemory, materialID string, day pgtype.Date) error {
	kind := record.ContextKind
	if kind == "" {
		kind = domain.ReviewContextIntroducing
	}
	encodedBefore, err := json.Marshal(before)
	if err != nil {
		return fmt.Errorf("encode study production state: %w", err)
	}
	encodedAfter, err := json.Marshal(record.After)
	if err != nil {
		return fmt.Errorf("encode study production state: %w", err)
	}
	rows, err := q.AppendStudyProductionReviewLog(ctx, sqlcgen.AppendStudyProductionReviewLogParams{
		Owner: owner, Production: production.ID, Material: materialID, Grade: string(record.Grade),
		ReviewedAt: record.ReviewedAt.UTC(), StudyDay: day, StateBefore: encodedBefore, StateAfter: encodedAfter,
		ContextKind: string(kind), ReviewContext: nullableUUIDArg(record.ReviewContextID),
	})
	if err != nil {
		return fmt.Errorf("append study production review log: %w", err)
	}
	if rows == 0 {
		// The Review context is not the word's: the card is stale.
		return domain.ErrStudyStale
	}
	return nil
}

// ListStudyProductionReviewLog returns a Production progress's graded reviews,
// oldest first.
func (s *PostgresStore) ListStudyProductionReviewLog(ctx context.Context, owner, productionID string) ([]domain.StudyProductionReviewLog, error) {
	if !validUUID(productionID) {
		return nil, nil
	}
	rows, err := sqlcgen.New(s.pool).ListStudyProductionReviewLog(ctx, sqlcgen.ListStudyProductionReviewLogParams{Owner: owner, Production: productionID})
	if err != nil {
		return nil, fmt.Errorf("list study production review log: %w", err)
	}
	logs := make([]domain.StudyProductionReviewLog, 0, len(rows))
	for _, row := range rows {
		entry := domain.StudyProductionReviewLog{
			ID: row.ID, OwnerID: row.OwnerID, ProductionID: row.ProductionID, MaterialID: row.MaterialID,
			Grade: domain.StudyGrade(row.Grade), ReviewedAt: row.ReviewedAt, StudyDay: row.StudyDay.Time.Format(time.DateOnly),
			ContextKind: domain.ReviewContextKind(row.ContextKind), ReviewContextID: uuidString(row.ReviewContextID),
		}
		if err := json.Unmarshal(row.StateBefore, &entry.Before); err != nil {
			return nil, fmt.Errorf("decode study production state: %w", err)
		}
		if err := json.Unmarshal(row.StateAfter, &entry.After); err != nil {
			return nil, fmt.Errorf("decode study production state: %w", err)
		}
		logs = append(logs, entry)
	}
	return logs, nil
}

// ListStudyProductionSentenceUses returns, by Production progress ID, each
// sentence its log has shown and when a production card last showed it, for the
// study language's words. The material is the introducing sentence; a Review
// context is named by its id. A word with no production grades is absent.
func (s *PostgresStore) ListStudyProductionSentenceUses(ctx context.Context, owner, language string) (map[string][]domain.StudyProductionSentenceUse, error) {
	rows, err := s.queries().ListStudyProductionSentenceUses(ctx, sqlcgen.ListStudyProductionSentenceUsesParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return nil, fmt.Errorf("list study production sentence uses: %w", err)
	}
	uses := make(map[string][]domain.StudyProductionSentenceUse, len(rows))
	for _, row := range rows {
		uses[row.ProductionID] = append(uses[row.ProductionID], domain.StudyProductionSentenceUse{
			ContextKind: domain.ReviewContextKind(row.ContextKind), ReviewContextID: row.ReviewContextID, LastUsedAt: row.LastUsedAt,
		})
	}
	return uses, nil
}

func productionProgressFromRow(row sqlcgen.StudyProductionProgress) domain.ProductionProgress {
	memory := domain.StudyMemory{
		State: domain.StudyCardState(row.State), Due: row.Due, Stability: row.Stability, Difficulty: row.Difficulty,
		ScheduledDays: row.ScheduledDays, Reps: row.Reps, Lapses: row.Lapses, RemainingSteps: row.RemainingSteps,
	}
	if row.LastReview.Valid {
		memory.LastReview = row.LastReview.Time
	}
	return domain.ProductionProgress{
		ID: row.ID, OwnerID: row.OwnerID, ProgressID: row.ProgressID,
		Memory: memory, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
