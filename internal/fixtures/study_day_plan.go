package fixtures

// Contract status: contractual. Daily plan making, reading and completion must
// match internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// EnsureStudyDayPlan returns the learner's daily plan for the language and
// Study day containing now, making it once if none exists (ADR 0193 §2, §3,
// §11). An existing plan, including an empty one, is returned unchanged.
func (s *Store) EnsureStudyDayPlan(_ context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID == owner && plan.Language == language && plan.StudyDay == studyDay {
			return cloneStudyDayPlan(*plan), nil
		}
	}
	progress := s.listStudyProgressLocked(owner, language)
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	dayStart := domain.StudyDayStart(now)
	reviews := domain.PlanStudyDayReviews(progress, dayStart)
	production := s.planStudyDayProductionLocked(owner, language, status, progress, dayStart)
	planned := domain.SpreadStudyDayPlanItems(reviews, nil, production.ProductionReviews, production.FirstProductions)
	s.planSeq++
	plan := domain.StudyDayPlan{
		ID:        fmt.Sprintf("fixture-study-day-plan-%d", s.planSeq),
		OwnerID:   owner,
		Language:  language,
		StudyDay:  studyDay,
		CreatedAt: now.UTC(),
		Items:     make([]domain.StudyDayPlanItem, 0, len(planned)),
	}
	for _, item := range planned {
		s.planItemSeq++
		item.ID = fmt.Sprintf("fixture-study-day-plan-item-%d", s.planItemSeq)
		item.PlanID = plan.ID
		if item.Item.Language == "" {
			item.Item.Language = language
		}
		plan.Items = append(plan.Items, item)
	}
	s.studyDayPlans = append(s.studyDayPlans, plan)
	return cloneStudyDayPlan(plan), nil
}

// planStudyDayProductionLocked plans the day's Production entries for the
// fixture store. The caller holds s.mu.
func (s *Store) planStudyDayProductionLocked(owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, dayStart time.Time) domain.StudyDayPlanProduction {
	if status != domain.StudyStatusAcquiring && status != domain.StudyStatusMaintaining || len(progress) == 0 {
		return domain.StudyDayPlanProduction{}
	}
	words := s.studyProductionPlanWordsLocked(owner, language, progress)
	return domain.PlanStudyDayProduction(words, dayStart, status)
}

type fixtureProductionPlanReads struct {
	production map[string]domain.ProductionProgress
	choices    map[domain.StudyItem]domain.StudyProductionChoice
	material   map[string]domain.StudyMaterial
	positions  map[string]domain.StudyMaterialPosition
	contexts   map[string][]domain.ReviewContext
	readText   []domain.StudyBookReadText
	table      domain.StudyFrequencyTable
	forms      map[domain.StudyItem][]string
}

func (s *Store) studyProductionPlanWordsLocked(owner, language string, progress []domain.StudyProgress) []domain.StudyProductionPlanWord {
	reads := s.readProductionPlanInputsLocked(owner, language, progress)
	words := make([]domain.StudyProductionPlanWord, 0, len(progress))
	for _, word := range progress {
		eligibility := domain.StudyProductionEligibility{
			FrequencyMass: domain.StudyFrequencyTotal(word.StudyItem, reads.forms[word.StudyItem], reads.table),
			Choice:        reads.choices[word.StudyItem],
		}
		words = append(words, domain.StudyProductionPlanWord{
			Progress:          word,
			Production:        reads.production[word.ID],
			Eligibility:       eligibility,
			HasUsableSentence: fixtureHasUsableProductionSentence(reads, word),
		})
	}
	return words
}

func (s *Store) readProductionPlanInputsLocked(owner, language string, progress []domain.StudyProgress) fixtureProductionPlanReads {
	production := s.listStudyProductionLocked(owner, language)
	productionByProgress := make(map[string]domain.ProductionProgress, len(production))
	for _, item := range production {
		productionByProgress[item.ProgressID] = item
	}
	choices := map[domain.StudyItem]domain.StudyProductionChoice{}
	for _, item := range s.studyProductionChoices {
		if item.OwnerID == owner && item.Language == language {
			choices[item.StudyItem] = item.Choice
		}
	}
	materialByID := map[string]domain.StudyMaterial{}
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.Language == language && !s.studySuperseded[item.ID] && !item.IsRefresh() {
			materialByID[item.ID] = item
		}
	}
	bookIDs, readText := s.productionPlanReadTextLocked(owner, language)
	positions := map[string]domain.StudyMaterialPosition{}
	for id, item := range materialByID {
		if bookIDs[item.BookID] {
			positions[id] = domain.StudyMaterialPosition{BookID: item.BookID}
		}
	}
	contextsByProgress := map[string][]domain.ReviewContext{}
	for _, reviewContext := range s.listStudyReviewContextsLocked(owner, language, "") {
		contextsByProgress[reviewContext.ProgressID] = append(contextsByProgress[reviewContext.ProgressID], reviewContext)
	}
	table := s.StudyFrequencyTable(language)
	return fixtureProductionPlanReads{
		production: productionByProgress, choices: choices, material: materialByID, positions: positions,
		contexts: contextsByProgress, readText: readText, table: table,
		forms: s.productionPlanFrequencyFormsLocked(owner, language, progress, table),
	}
}

func (s *Store) productionPlanReadTextLocked(owner, language string) (map[string]bool, []domain.StudyBookReadText) {
	bookIDs := map[string]bool{}
	var readText []domain.StudyBookReadText
	for _, book := range s.books {
		if book.Source.OwnerID != owner || book.Source.Language != language || book.BookID == "" {
			continue
		}
		bookIDs[book.BookID] = true
		readText = append(readText, domain.StudyBookReadText{
			BookID: book.BookID, Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}},
		})
	}
	return bookIDs, readText
}

func (s *Store) productionPlanFrequencyFormsLocked(owner, language string, progress []domain.StudyProgress, table domain.StudyFrequencyTable) map[domain.StudyItem][]string {
	if table == nil {
		return nil
	}
	identities := make([]domain.StudyItem, 0, len(progress))
	for _, word := range progress {
		if domain.StudyProductionEligible(word, domain.StudyProductionEligibility{Choice: domain.StudyProductionInclude}) {
			identities = append(identities, word.StudyItem)
		}
	}
	return s.studyFrequencyFormsLocked(owner, language, identities)
}

func fixtureHasUsableProductionSentence(reads fixtureProductionPlanReads, word domain.StudyProgress) bool {
	material, ok := reads.material[word.MaterialID]
	if !ok {
		return false
	}
	sentences := domain.StudyProductionSentences(material, reads.positions[word.MaterialID], reads.contexts[word.ID], reads.readText)
	return slices.ContainsFunc(sentences, domain.StudyProductionSentenceBlankable)
}

// GetStudyDayPlan returns the learner's plan for the language and Study day,
// with its entries in position order.
func (s *Store) GetStudyDayPlan(_ context.Context, owner, language, studyDay string) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		plan := s.studyDayPlans[i]
		if plan.OwnerID == owner && plan.Language == language && plan.StudyDay == studyDay {
			return cloneStudyDayPlan(plan), nil
		}
	}
	return domain.StudyDayPlan{}, errNotFound
}

// CountIncompleteStudyDayPlanItemsByLanguage counts each language's incomplete
// entries in the daily plan for the Study day containing now, in one read
// across languages: entries neither completed nor removed (ADR 0193 §5). A
// language with none left is absent.
func (s *Store) CountIncompleteStudyDayPlanItemsByLanguage(_ context.Context, owner string, now time.Time) (map[string]int, error) {
	studyDay := domain.StudyDay(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	remaining := map[string]int{}
	for _, plan := range s.studyDayPlans {
		if plan.OwnerID != owner || plan.StudyDay != studyDay {
			continue
		}
		for _, item := range plan.Items {
			if item.CompletedAt.IsZero() && item.RemovedAt.IsZero() {
				remaining[plan.Language]++
			}
		}
	}
	return remaining, nil
}

// StartStudyDayPlan records when Today first served a card from the plan or
// first showed its finished state; a later call changes nothing.
func (s *Store) StartStudyDayPlan(_ context.Context, owner, planID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID == owner && plan.ID == planID && plan.StartedAt.IsZero() {
			plan.StartedAt = now.UTC()
		}
	}
	return nil
}

// ShowStudyDayPlanItem records when the server first served the plan entry as
// the session's current card; a later call changes nothing.
func (s *Store) ShowStudyDayPlanItem(_ context.Context, owner, planID, itemID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.ID != planID {
			continue
		}
		for j := range plan.Items {
			item := &plan.Items[j]
			if item.ID == itemID && item.ShownAt.IsZero() {
				item.ShownAt = now.UTC()
			}
		}
	}
	return nil
}

// studyDayPlanAnswerTargetLocked validates the plan entry a grade answers. It
// returns the plan and entry to update, or stale when no active entry matches
// the answer's Study day, identity and kind. The caller holds s.mu.
func (s *Store) studyDayPlanAnswerTargetLocked(owner string, progress domain.StudyProgress, record domain.StudyGradeRecord) (*domain.StudyDayPlan, *domain.StudyDayPlanItem, bool) {
	if record.PlanID == "" {
		return nil, nil, false
	}
	plan := s.findStudyDayPlanByIDLocked(owner, record.PlanID)
	if plan == nil || record.PlanItemKind == "" || plan.StudyDay != record.StudyDay || plan.Language != progress.Language {
		return nil, nil, true
	}
	item := studyDayPlanItemByID(plan, record.PlanItemID)
	if item == nil || !studyDayPlanItemAnswers(*item, progress, record.PlanItemKind) {
		return nil, nil, true
	}
	return plan, item, false
}

// findStudyDayPlanByIDLocked returns the learner's plan with the ID, or nil.
// The caller holds s.mu.
func (s *Store) findStudyDayPlanByIDLocked(owner, planID string) *domain.StudyDayPlan {
	for i := range s.studyDayPlans {
		if s.studyDayPlans[i].OwnerID == owner && s.studyDayPlans[i].ID == planID {
			return &s.studyDayPlans[i]
		}
	}
	return nil
}

// studyDayPlanItemByID returns the plan's entry with the ID, or nil.
func studyDayPlanItemByID(plan *domain.StudyDayPlan, itemID string) *domain.StudyDayPlanItem {
	for i := range plan.Items {
		if plan.Items[i].ID == itemID {
			return &plan.Items[i]
		}
	}
	return nil
}

// RemoveStudyDayPlanItem removes one active incomplete plan entry with its
// reason, keeping its position and writing no grade.
func (s *Store) RemoveStudyDayPlanItem(_ context.Context, owner, planID, itemID string, reason domain.StudyDayPlanRemovalReason, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan := s.findStudyDayPlanByIDLocked(owner, planID)
	if plan == nil {
		return nil
	}
	item := studyDayPlanItemByID(plan, itemID)
	if item == nil || !item.CompletedAt.IsZero() || !item.RemovedAt.IsZero() {
		return nil
	}
	item.RemovedAt = now.UTC()
	item.RemovedReason = reason
	return nil
}

// RestoreIneligibleStudyDayPlanProductionItem clears a same-day ineligible
// Production tombstone for the word when its choice is undone.
func (s *Store) RestoreIneligibleStudyDayPlanProductionItem(_ context.Context, owner, language string, identity domain.StudyItem, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.restoreIneligibleProductionPlanItemsLocked(owner, language, domain.StudyDay(now), identity)
	return nil
}

// markIneligibleProductionPlanItemsLocked tombstones every active incomplete
// Production entry of the word in the plan for owner, language and Study day.
// The caller holds s.mu.
func (s *Store) markIneligibleProductionPlanItemsLocked(owner, language, studyDay string, identity domain.StudyItem, now time.Time) {
	language = canonicalization.NormalizeLanguage(language)
	wanted := planItemIdentity(identity)
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		for j := range plan.Items {
			item := &plan.Items[j]
			if !studyDayPlanItemIsProduction(*item) || item.Kind == domain.StudyDayPlanReview {
				continue
			}
			if planItemIdentity(item.Item) != wanted || !item.CompletedAt.IsZero() || !item.RemovedAt.IsZero() {
				continue
			}
			item.RemovedAt = now.UTC()
			item.RemovedReason = domain.StudyDayPlanRemovedIneligible
		}
	}
}

// restoreIneligibleProductionPlanItemsLocked clears ineligible Production
// tombstones of the word in the plan for owner, language and Study day. The
// caller holds s.mu.
func (s *Store) restoreIneligibleProductionPlanItemsLocked(owner, language, studyDay string, identity domain.StudyItem) {
	language = canonicalization.NormalizeLanguage(language)
	wanted := planItemIdentity(identity)
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		for j := range plan.Items {
			item := &plan.Items[j]
			if !studyDayPlanItemIsProduction(*item) || planItemIdentity(item.Item) != wanted {
				continue
			}
			if item.RemovedReason != domain.StudyDayPlanRemovedIneligible || !item.CompletedAt.IsZero() {
				continue
			}
			item.RemovedAt = time.Time{}
			item.RemovedReason = ""
		}
	}
}

func studyDayPlanItemIsProduction(item domain.StudyDayPlanItem) bool {
	return item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction
}

func planItemIdentity(item domain.StudyItem) domain.StudyItem {
	item.Language = ""
	return item
}

// studyDayPlanProductionAnswerTargetLocked validates the plan entry a
// Production grade answers. The caller holds s.mu.
func (s *Store) studyDayPlanProductionAnswerTargetLocked(owner string, progress domain.StudyProgress, record domain.StudyProductionGradeRecord) (*domain.StudyDayPlan, *domain.StudyDayPlanItem, bool) {
	hasPlan := record.PlanID != "" || record.PlanItemID != "" || record.PlanItemKind != ""
	if !hasPlan {
		return nil, nil, false
	}
	if record.PlanID == "" || record.PlanItemID == "" ||
		(record.PlanItemKind != domain.StudyDayPlanProductionReview && record.PlanItemKind != domain.StudyDayPlanFirstProduction) {
		return nil, nil, true
	}
	plan := s.findStudyDayPlanByIDLocked(owner, record.PlanID)
	if plan == nil || plan.StudyDay != record.StudyDay || plan.Language != progress.Language {
		return nil, nil, true
	}
	item := studyDayPlanItemByID(plan, record.PlanItemID)
	if item == nil || !studyDayPlanItemAnswers(*item, progress, record.PlanItemKind) {
		return nil, nil, true
	}
	return plan, item, false
}

// studyDayPlanItemAnswers reports whether the active plan entry matches the
// answer's word identity and kind.
func studyDayPlanItemAnswers(item domain.StudyDayPlanItem, progress domain.StudyProgress, kind domain.StudyDayPlanItemKind) bool {
	if !item.Active() || item.Kind != kind {
		return false
	}
	return item.Item.ItemKind == progress.ItemKind && item.Item.CanonicalLemma == progress.CanonicalLemma &&
		item.Item.UPOS == progress.UPOS && item.Item.LexicalDiscriminator == progress.LexicalDiscriminator
}

// studyDayPlanItemHasIdentity reports whether the entry names the word identity.
func studyDayPlanItemHasIdentity(item domain.StudyDayPlanItem, identity domain.StudyItem) bool {
	return item.Item.ItemKind == identity.ItemKind && item.Item.CanonicalLemma == identity.CanonicalLemma &&
		item.Item.UPOS == identity.UPOS && item.Item.LexicalDiscriminator == identity.LexicalDiscriminator
}

// removeStudyDayPlanItemsForIdentityLocked marks the word's active entries in
// the plan for the Study day containing actionAt as removed for reason (ADR
// 0193 §7). The caller holds s.mu.
func (s *Store) removeStudyDayPlanItemsForIdentityLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(actionAt)
	removedAt := actionAt.UTC()
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		for j := range plan.Items {
			item := &plan.Items[j]
			if !item.Active() || !studyDayPlanItemHasIdentity(*item, identity) {
				continue
			}
			item.RemovedAt, item.RemovedReason = removedAt, reason
		}
	}
}

// restoreStudyDayPlanItemsForIdentityLocked clears the removal of the word's
// entries removed for reason in the plan for the Study day containing actionAt,
// only on that same Study day (ADR 0193 §7). The caller holds s.mu.
func (s *Store) restoreStudyDayPlanItemsForIdentityLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt, now time.Time) {
	if !domain.SameStudyDay(actionAt, now) {
		return
	}
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(actionAt)
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		for j := range plan.Items {
			item := &plan.Items[j]
			if item.RemovedAt.IsZero() || item.RemovedReason != reason || !item.CompletedAt.IsZero() || !studyDayPlanItemHasIdentity(*item, identity) {
				continue
			}
			item.RemovedAt, item.RemovedReason = time.Time{}, ""
		}
	}
}

// cloneStudyDayPlan returns a deep copy of the plan and its items.
func cloneStudyDayPlan(plan domain.StudyDayPlan) domain.StudyDayPlan {
	clone := plan
	clone.Items = make([]domain.StudyDayPlanItem, len(plan.Items))
	for i, item := range plan.Items {
		clone.Items[i] = item
		if item.ReturnsAfter != nil {
			v := *item.ReturnsAfter
			clone.Items[i].ReturnsAfter = &v
		}
	}
	return clone
}
