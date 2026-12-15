package persistence

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// EnsureStudyDayPlan returns the learner's daily plan for the language and
// Study day containing now, making it once and atomically if none exists
// (ADR 0193 §2, §3, §11). The winner of the unique parent claim reads the
// progress snapshot in its transaction, plans the day's review entries and
// inserts them with the parent in one transaction. A loser reads the committed
// plan in a separate statement, including an existing empty plan. Concurrent
// ensures need no advisory lock: the unique constraint settles the race.
func (s *PostgresStore) EnsureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	day, err := studyDayDate(studyDay)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	var (
		plan domain.StudyDayPlan
		won  bool
	)
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		row, err := q.ClaimStudyDayPlan(ctx, sqlcgen.ClaimStudyDayPlanParams{
			Owner: owner, Language: language, StudyDay: day,
			NoNewWordsToday: false, CreatedAt: now.UTC(),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("claim study day plan: %w", err)
		}
		won = true
		txStore := &PostgresStore{pool: s.pool, tx: tx, studyFrequencies: s.studyFrequencies}
		plan, err = s.planAndInsertStudyDayPlanTx(ctx, q, txStore, row, owner, language, now)
		return err
	})
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	if won {
		return plan, nil
	}
	return s.GetStudyDayPlan(ctx, owner, language, studyDay)
}

// planAndInsertStudyDayPlanTx plans the winner's day and inserts its entries in
// the same transaction.
func (s *PostgresStore) planAndInsertStudyDayPlanTx(ctx context.Context, q *sqlcgen.Queries, txStore *PostgresStore, row sqlcgen.StudyDayPlan, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	plan := studyDayPlanFromRow(row)
	progress, err := txStore.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	statuses, err := txStore.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	dayStart := domain.StudyDayStart(now)
	production, err := txStore.planStudyDayProduction(ctx, owner, language, domain.StudyStatusOf(statuses, language), progress, dayStart)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	reviews := domain.PlanStudyDayReviews(progress, dayStart)
	planned := domain.SpreadStudyDayPlanItems(reviews, nil, production.ProductionReviews, production.FirstProductions)
	plan.Items = make([]domain.StudyDayPlanItem, 0, len(planned))
	for _, item := range planned {
		inserted, err := q.InsertStudyDayPlanItem(ctx, sqlcgen.InsertStudyDayPlanItemParams{
			Owner: owner, Plan: row.ID, Position: item.Position, Kind: string(item.Kind),
			ItemKind: item.Item.ItemKind.String(), CanonicalLemma: item.Item.CanonicalLemma,
			Upos: string(item.Item.UPOS), LexicalDiscriminator: item.Item.LexicalDiscriminator,
		})
		if err != nil {
			return domain.StudyDayPlan{}, fmt.Errorf("insert study day plan item: %w", err)
		}
		plan.Items = append(plan.Items, studyDayPlanItemFromRow(inserted, language))
	}
	return plan, nil
}

// planStudyDayProduction builds the Production planning words from the
// transaction's reads and plans the day's Production entries under status.
func (s *PostgresStore) planStudyDayProduction(ctx context.Context, owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, dayStart time.Time) (domain.StudyDayPlanProduction, error) {
	if status != domain.StudyStatusAcquiring && status != domain.StudyStatusMaintaining || len(progress) == 0 {
		return domain.StudyDayPlanProduction{}, nil
	}
	words, err := s.studyProductionPlanWords(ctx, owner, language, progress)
	if err != nil {
		return domain.StudyDayPlanProduction{}, err
	}
	return domain.PlanStudyDayProduction(words, dayStart, status), nil
}

type studyProductionPlanReads struct {
	production map[string]domain.ProductionProgress
	choices    map[domain.StudyItem]domain.StudyProductionChoice
	material   map[string]domain.StudyMaterial
	positions  map[string]domain.StudyMaterialPosition
	contexts   map[string][]domain.ReviewContext
	readText   []domain.StudyBookReadText
	table      domain.StudyFrequencyTable
	forms      map[domain.StudyItem][]string
}

// studyProductionPlanWords builds each progress word's Production planning
// circumstances from one transaction-bound read of the language's Production
// data.
func (s *PostgresStore) studyProductionPlanWords(ctx context.Context, owner, language string, progress []domain.StudyProgress) ([]domain.StudyProductionPlanWord, error) {
	reads, err := s.readStudyProductionPlanInputs(ctx, owner, language, progress)
	if err != nil {
		return nil, err
	}
	words := make([]domain.StudyProductionPlanWord, 0, len(progress))
	for _, word := range progress {
		words = append(words, domain.StudyProductionPlanWord{
			Progress:   word,
			Production: reads.production[word.ID],
			Eligibility: domain.StudyProductionEligibility{
				FrequencyMass: domain.StudyFrequencyTotal(word.StudyItem, reads.forms[word.StudyItem], reads.table),
				Choice:        reads.choices[word.StudyItem],
			},
			HasUsableSentence: studyProductionSentenceUsable(reads, word),
		})
	}
	return words, nil
}

func (s *PostgresStore) readStudyProductionPlanInputs(ctx context.Context, owner, language string, progress []domain.StudyProgress) (studyProductionPlanReads, error) {
	production, err := s.ListStudyProduction(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	choices, err := s.ListStudyProductionChoices(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	material, err := s.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	positions, err := s.ListStudyMaterialPositions(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	contexts, err := s.listStudyReviewContextsForPlan(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	readText, err := s.StudyReadText(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	table := s.StudyFrequencyTable(language)
	forms, err := s.studyProductionPlanForms(ctx, owner, language, progress, table)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	productionByProgress := make(map[string]domain.ProductionProgress, len(production))
	for _, item := range production {
		productionByProgress[item.ProgressID] = item
	}
	materialByID := make(map[string]domain.StudyMaterial, len(material))
	for _, item := range material {
		materialByID[item.ID] = item
	}
	contextsByProgress := make(map[string][]domain.ReviewContext)
	for _, reviewContext := range contexts {
		contextsByProgress[reviewContext.ProgressID] = append(contextsByProgress[reviewContext.ProgressID], reviewContext)
	}
	return studyProductionPlanReads{
		production: productionByProgress, choices: choices, material: materialByID,
		positions: positions, contexts: contextsByProgress, readText: readText, table: table, forms: forms,
	}, nil
}

func (s *PostgresStore) studyProductionPlanForms(ctx context.Context, owner, language string, progress []domain.StudyProgress, table domain.StudyFrequencyTable) (map[domain.StudyItem][]string, error) {
	if table == nil {
		return map[domain.StudyItem][]string{}, nil
	}
	identities := make([]domain.StudyItem, 0, len(progress))
	for _, word := range progress {
		if domain.StudyProductionEligible(word, domain.StudyProductionEligibility{Choice: domain.StudyProductionInclude}) {
			identities = append(identities, word.StudyItem)
		}
	}
	return s.ListStudyFrequencyForms(ctx, owner, language, identities)
}

func studyProductionSentenceUsable(reads studyProductionPlanReads, word domain.StudyProgress) bool {
	material, ok := reads.material[word.MaterialID]
	if !ok {
		return false
	}
	sentences := domain.StudyProductionSentences(material, reads.positions[word.MaterialID], reads.contexts[word.ID], reads.readText)
	return slices.ContainsFunc(sentences, domain.StudyProductionSentenceBlankable)
}

// GetStudyDayPlan returns the learner's daily plan and its entries in position
// order. domain.ErrNotFound means no plan exists for the language and day.
func (s *PostgresStore) GetStudyDayPlan(ctx context.Context, owner, language, studyDay string) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(studyDay)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	q := s.queries()
	row, err := q.GetStudyDayPlan(ctx, sqlcgen.GetStudyDayPlanParams{Owner: owner, Language: language, StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyDayPlan{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyDayPlan{}, fmt.Errorf("get study day plan: %w", err)
	}
	plan := studyDayPlanFromRow(row)
	rows, err := q.ListStudyDayPlanItems(ctx, sqlcgen.ListStudyDayPlanItemsParams{Owner: owner, Plan: plan.ID})
	if err != nil {
		return domain.StudyDayPlan{}, fmt.Errorf("list study day plan items: %w", err)
	}
	plan.Items = make([]domain.StudyDayPlanItem, 0, len(rows))
	for _, itemRow := range rows {
		plan.Items = append(plan.Items, studyDayPlanItemFromRow(itemRow, plan.Language))
	}
	return plan, nil
}

// CountIncompleteStudyDayPlanItemsByLanguage counts each language's incomplete
// entries in the daily plan for the Study day containing now, in one read
// across languages: entries neither completed nor removed (ADR 0193 §5). A
// language with none left is absent.
func (s *PostgresStore) CountIncompleteStudyDayPlanItemsByLanguage(ctx context.Context, owner string, now time.Time) (map[string]int, error) {
	day, err := studyDayDate(domain.StudyDay(now))
	if err != nil {
		return nil, err
	}
	rows, err := sqlcgen.New(s.pool).CountIncompleteStudyDayPlanItemsByLanguage(ctx, sqlcgen.CountIncompleteStudyDayPlanItemsByLanguageParams{
		Owner: owner, StudyDay: day,
	})
	if err != nil {
		return nil, fmt.Errorf("count incomplete study day plan items by language: %w", err)
	}
	remaining := make(map[string]int, len(rows))
	for _, row := range rows {
		remaining[row.Language] = int(row.Remaining)
	}
	return remaining, nil
}

// StartStudyDayPlan records when Today first served a card from the plan or
// first showed its finished state; a later call changes nothing.
func (s *PostgresStore) StartStudyDayPlan(ctx context.Context, owner, planID string, now time.Time) error {
	if !validUUID(planID) {
		return nil
	}
	if err := sqlcgen.New(s.pool).StartStudyDayPlan(ctx, sqlcgen.StartStudyDayPlanParams{StartedAt: now.UTC(), Owner: owner, ID: planID}); err != nil {
		return fmt.Errorf("start study day plan: %w", err)
	}
	return nil
}

// ShowStudyDayPlanItem records when the server first served the plan entry as
// the session's current card; a later call changes nothing.
func (s *PostgresStore) ShowStudyDayPlanItem(ctx context.Context, owner, planID, itemID string, now time.Time) error {
	if !validUUID(planID) || !validUUID(itemID) {
		return nil
	}
	if err := sqlcgen.New(s.pool).ShowStudyDayPlanItem(ctx, sqlcgen.ShowStudyDayPlanItemParams{ShownAt: now.UTC(), Owner: owner, Plan: planID, ID: itemID}); err != nil {
		return fmt.Errorf("show study day plan item: %w", err)
	}
	return nil
}

func studyDayPlanFromRow(row sqlcgen.StudyDayPlan) domain.StudyDayPlan {
	plan := domain.StudyDayPlan{
		ID: row.ID, OwnerID: row.OwnerID, Language: row.Language,
		StudyDay:        row.StudyDay.Time.Format(time.DateOnly),
		NoNewWordsToday: row.NoNewWordsToday, AnswerCount: row.AnswerCount,
		CreatedAt: row.CreatedAt, StartedAt: timestampTime(row.StartedAt),
	}
	return plan
}

func studyDayPlanItemFromRow(row sqlcgen.StudyDayPlanItem, language string) domain.StudyDayPlanItem {
	return domain.StudyDayPlanItem{
		ID: row.ID, PlanID: row.PlanID, Position: row.Position,
		Kind: domain.StudyDayPlanItemKind(row.Kind),
		Item: domain.StudyItem{
			ItemKind: studyItemKind(row.ItemKind), Language: language,
			CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos),
			LexicalDiscriminator: row.LexicalDiscriminator,
		},
		ShownAt:       timestampTime(row.ShownAt),
		CompletedAt:   timestampTime(row.CompletedAt),
		RemovedAt:     timestampTime(row.RemovedAt),
		RemovedReason: domain.StudyDayPlanRemovalReason(pgText(row.RemovedReason)),
		ReturnsAfter:  nullableIntPtr(row.ReturnsAfter),
	}
}

func timestampTime(value pgtype.Timestamptz) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	return value.Time
}

func nullableIntPtr(value pgtype.Int4) *int {
	if !value.Valid {
		return nil
	}
	v := int(value.Int32)
	return &v
}

// removeStudyDayPlanItemsForIdentityTx marks the word's active entries in the
// plan for the Study day containing actionAt as removed for reason, in the
// caller's transaction (ADR 0193 §7). The word's progress row is locked before
// the plan row, the order every plan mutation follows; a day with no plan has
// nothing to remove.
func removeStudyDayPlanItemsForIdentityTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(domain.StudyDay(actionAt))
	if err != nil {
		return err
	}
	if _, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day}); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	if _, err := q.RemoveStudyDayPlanItemsForIdentity(ctx, sqlcgen.RemoveStudyDayPlanItemsForIdentityParams{
		RemovedAt: actionAt.UTC(), RemovedReason: string(reason), Owner: owner, Language: language, StudyDay: day,
		ItemKind: identity.ItemKind.String(), CanonicalLemma: identity.CanonicalLemma, Upos: string(identity.UPOS),
		LexicalDiscriminator: identity.LexicalDiscriminator,
	}); err != nil {
		return fmt.Errorf("remove study day plan items: %w", err)
	}
	return nil
}

// restoreStudyDayPlanItemsForIdentityTx clears the removal of the word's
// entries removed for reason in the plan for the Study day containing actionAt,
// in the caller's transaction (ADR 0193 §7). It restores nothing on a later
// Study day: an undo next day leaves the old plan as it stands.
func restoreStudyDayPlanItemsForIdentityTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt, now time.Time) error {
	if !domain.SameStudyDay(actionAt, now) {
		return nil
	}
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(domain.StudyDay(actionAt))
	if err != nil {
		return err
	}
	if _, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day}); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	if _, err := q.RestoreStudyDayPlanItemsForIdentity(ctx, sqlcgen.RestoreStudyDayPlanItemsForIdentityParams{
		Owner: owner, Language: language, StudyDay: day,
		ItemKind: identity.ItemKind.String(), CanonicalLemma: identity.CanonicalLemma, Upos: string(identity.UPOS),
		LexicalDiscriminator: identity.LexicalDiscriminator, RemovedReason: string(reason),
	}); err != nil {
		return fmt.Errorf("restore study day plan items: %w", err)
	}
	return nil
}

// studyItemOfPlanIdentity builds a word's Study identity from the stored
// columns plan and discard rows key it by.
func studyItemOfPlanIdentity(itemKind, language, canonicalLemma, upos, lexicalDiscriminator string) domain.StudyItem {
	return domain.StudyItem{
		ItemKind: studyItemKind(itemKind), Language: language, CanonicalLemma: canonicalLemma,
		UPOS: domain.UPOS(upos), LexicalDiscriminator: lexicalDiscriminator,
	}
}

// RemoveStudyDayPlanItem removes one active incomplete plan entry with its
// reason, keeping its position and writing no grade.
func (s *PostgresStore) RemoveStudyDayPlanItem(ctx context.Context, owner, planID, itemID string, reason domain.StudyDayPlanRemovalReason, now time.Time) error {
	if !validUUID(planID) || !validUUID(itemID) {
		return nil
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if _, err := q.LockStudyDayPlan(ctx, sqlcgen.LockStudyDayPlanParams{Owner: owner, ID: planID}); errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return fmt.Errorf("lock study day plan: %w", err)
		}
		if _, err := q.RemoveStudyDayPlanItem(ctx, sqlcgen.RemoveStudyDayPlanItemParams{
			RemovedAt: now.UTC(), Reason: string(reason), Owner: owner, Plan: planID, Item: itemID,
		}); err != nil {
			return fmt.Errorf("remove study day plan item: %w", err)
		}
		return nil
	})
}

// restoreEligibleIneligibleProductionPlanItemsTx clears the word's ineligible
// Production tombstones in the current Study day's plan when the word currently
// practises production and still has a usable Production sentence, in the
// caller's transaction. A word that lapsed, stays excluded or lost its last cue
// keeps its tombstone; other removal reasons and other days are untouched.
func (s *PostgresStore) restoreEligibleIneligibleProductionPlanItemsTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, now time.Time) error {
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	var word *domain.StudyProgress
	for i := range progress {
		if studyProductionIdentity(progress[i].StudyItem) == studyProductionIdentity(identity) {
			word = &progress[i]
			break
		}
	}
	if word == nil {
		return nil
	}
	reads, err := s.readStudyProductionPlanInputs(ctx, owner, language, []domain.StudyProgress{*word})
	if err != nil {
		return err
	}
	eligibility := domain.StudyProductionEligibility{
		FrequencyMass: domain.StudyFrequencyTotal(word.StudyItem, reads.forms[word.StudyItem], reads.table),
		Choice:        reads.choices[word.StudyItem],
	}
	if !domain.StudyProductionEligible(*word, eligibility) || !studyProductionSentenceUsable(reads, *word) {
		return nil
	}
	return restoreIneligibleStudyDayPlanProductionItemsTx(ctx, q, owner, language, domain.StudyDay(now), word.StudyItem)
}

func restoreIneligibleStudyDayPlanProductionItemsTx(ctx context.Context, q *sqlcgen.Queries, owner, language, studyDay string, item domain.StudyItem) error {
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(studyDay)
	if err != nil {
		return err
	}
	if _, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day}); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	if _, err := q.RestoreIneligibleStudyDayPlanProductionItems(ctx, sqlcgen.RestoreIneligibleStudyDayPlanProductionItemsParams{
		Owner: owner, Language: language, StudyDay: day,
		ItemKind: item.ItemKind.String(), CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
	}); err != nil {
		return fmt.Errorf("restore ineligible study day plan production items: %w", err)
	}
	return nil
}

// removeIneligibleStudyDayPlanProductionItemsTx tombstones every active
// incomplete Production entry of the word in the Study day's plan.
func removeIneligibleStudyDayPlanProductionItemsTx(ctx context.Context, q *sqlcgen.Queries, owner, language, studyDay string, item domain.StudyItem, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(studyDay)
	if err != nil {
		return err
	}
	if _, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day}); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	if _, err := q.RemoveIneligibleStudyDayPlanProductionItems(ctx, sqlcgen.RemoveIneligibleStudyDayPlanProductionItemsParams{
		RemovedAt: now.UTC(), Owner: owner, Language: language, StudyDay: day,
		ItemKind: item.ItemKind.String(), CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
	}); err != nil {
		return fmt.Errorf("remove ineligible study day plan production items: %w", err)
	}
	return nil
}

// answerStudyDayPlanItemTx records one committed answer on the plan entry in
// the caller's transaction. The progress row is locked before the plan row, the
// order every plan mutation follows. An entry that is not active or does not
// match the graded word's identity and kind for the answer's Study day leaves
// the transaction stale, so an old form never updates yesterday's entry or
// counter.
func answerStudyDayPlanItemTx(ctx context.Context, q *sqlcgen.Queries, owner string, before domain.StudyProgress, record domain.StudyGradeRecord, day pgtype.Date) error {
	if !validUUID(record.PlanID) || !validUUID(record.PlanItemID) {
		return domain.ErrStudyStale
	}
	if record.PlanItemKind == "" {
		return domain.ErrStudyStale
	}
	locked, err := q.LockStudyDayPlan(ctx, sqlcgen.LockStudyDayPlanParams{Owner: owner, ID: record.PlanID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrStudyStale
	}
	if err != nil {
		return fmt.Errorf("lock study day plan: %w", err)
	}
	if locked.StudyDay.Time.Format(time.DateOnly) != record.StudyDay || locked.Language != before.Language {
		return domain.ErrStudyStale
	}
	rows, err := q.AnswerStudyDayPlanItem(ctx, sqlcgen.AnswerStudyDayPlanItemParams{
		Complete: record.Grade == domain.StudyGradeGotIt, AnsweredAt: record.ReviewedAt.UTC(),
		AgainGap: domain.AgainGap,
		Owner:    owner, Plan: record.PlanID, Item: record.PlanItemID, StudyDay: day,
		Kind: string(record.PlanItemKind), ItemKind: before.ItemKind.String(),
		CanonicalLemma: before.CanonicalLemma, Upos: string(before.UPOS),
		LexicalDiscriminator: before.LexicalDiscriminator,
	})
	if err != nil {
		return fmt.Errorf("answer study day plan item: %w", err)
	}
	if rows == 0 {
		return domain.ErrStudyStale
	}
	if err := q.IncrementStudyDayPlanAnswers(ctx, sqlcgen.IncrementStudyDayPlanAnswersParams{Owner: owner, ID: record.PlanID}); err != nil {
		return fmt.Errorf("increment study day plan answers: %w", err)
	}
	return nil
}
