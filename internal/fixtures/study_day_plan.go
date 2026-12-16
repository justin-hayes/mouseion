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
func (s *Store) EnsureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	s.mu.Lock()
	for i := range s.studyDayPlans {
		if s.studyDayPlans[i].OwnerID == owner && s.studyDayPlans[i].Language == language && s.studyDayPlans[i].StudyDay == studyDay {
			plan := cloneStudyDayPlan(s.studyDayPlans[i])
			s.mu.Unlock()
			return plan, nil
		}
	}
	s.mu.Unlock()

	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	dayStart := domain.StudyDayStart(now)
	reviews := domain.PlanStudyDayReviews(progress, dayStart)
	newWords, err := s.planNewWords(ctx, owner, language, progress, now)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		if s.studyDayPlans[i].OwnerID == owner && s.studyDayPlans[i].Language == language && s.studyDayPlans[i].StudyDay == studyDay {
			return cloneStudyDayPlan(s.studyDayPlans[i]), nil
		}
	}
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	production := s.planStudyDayProductionLocked(owner, language, status, progress, dayStart)
	planned := domain.SpreadStudyDayPlanItems(reviews, newWords, production.ProductionReviews, production.FirstProductions)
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
		item.Item.Language = language
		plan.Items = append(plan.Items, item)
	}
	s.studyDayPlans = append(s.studyDayPlans, plan)
	return cloneStudyDayPlan(plan), nil
}

// planNewWords chooses the fixture plan's new-word entries under Acquiring: up
// to the New words a day setting, in the fixture stream order, from words whose
// current ready material is usable in Read text. The fixture has no idiom
// switch, so Idioms are left out.
func (s *Store) planNewWords(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyDayPlanItem, error) {
	s.mu.Lock()
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	limit := defaultStudyNewWordsPerDayFor(s, owner, language)
	s.mu.Unlock()
	if status != domain.StudyStatusAcquiring || limit <= 0 {
		return nil, nil
	}
	candidates, err := s.readyNewWordCandidatesWithProgress(ctx, owner, language, progress, now)
	if err != nil {
		return nil, err
	}
	if len(candidates) > int(limit) {
		candidates = candidates[:int(limit)]
	}
	items := make([]domain.StudyDayPlanItem, 0, len(candidates))
	for _, identity := range candidates {
		items = append(items, domain.StudyDayPlanItem{Kind: domain.StudyDayPlanNewWord, Item: identity})
	}
	return items, nil
}

func defaultStudyNewWordsPerDayFor(s *Store, owner, language string) domain.StudyNewWordsPerDay {
	if values := s.studyNewWordsPerDay[owner]; values != nil {
		if value, ok := values[language]; ok {
			return value
		}
	}
	return domain.DefaultStudyNewWordsPerDay
}

// readyNewWordCandidatesWithProgress is the fixture store's ready, usable
// new-word candidates in stream order, without the setting's limit. The
// caller supplies the progress snapshot.
//
//nolint:gocognit // the candidate eligibility checks share one read of fixture state.
func (s *Store) readyNewWordCandidatesWithProgress(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyItem, error) {
	material, err := s.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	positions, err := s.ListStudyMaterialPositions(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	readText, err := s.StudyReadText(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	blocked, err := s.newWordBlockedIdentities(ctx, owner, language, progress, now)
	if err != nil {
		return nil, err
	}
	identities := make([]domain.StudyItem, 0, len(material))
	seen := make(map[domain.StudyItem]bool, len(material))
	for _, item := range material {
		identity := item.StudyItem
		identity.Language = language
		if identity.IsIdiom() || blocked[identity] || item.State != domain.StudyMaterialReady || seen[identity] {
			continue
		}
		if !domain.StudyNewWordMaterialUsable(item, positions[item.ID], readText) {
			continue
		}
		seen[identity] = true
		identities = append(identities, identity)
	}
	if len(identities) == 0 {
		return nil, nil
	}
	table := s.StudyFrequencyTable(language)
	if table != nil {
		forms, err := s.ListStudyFrequencyForms(ctx, owner, language, identities)
		if err != nil {
			return nil, err
		}
		above := identities[:0:0]
		for _, identity := range identities {
			if !domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
				above = append(above, identity)
			}
		}
		identities = above
		if len(identities) == 0 {
			return nil, nil
		}
	}
	eligibleReady := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		eligibleReady[identity] = true
	}
	stream, err := s.GetStudyStreamAmong(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	ordered := stream.Ordered(nil)
	words := ordered[:0:0]
	for _, candidate := range ordered {
		if !candidate.IsIdiom() {
			words = append(words, candidate)
		}
	}
	return domain.EligibleStudyDayNewWordCandidates(words, eligibleReady), nil
}

func (s *Store) newWordBlockedIdentities(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) (map[domain.StudyItem]bool, error) {
	blocked := map[domain.StudyItem]bool{}
	reports, err := s.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, err
	}
	discards, err := s.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	for _, identity := range append(domain.StudyHeldIdentities(reports), domain.StudyDiscardedIdentities(discards)...) {
		identity.Language = language
		blocked[identity] = true
	}
	preScreenedWords, err := s.ListStudyPreScreenedWords(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	for _, word := range preScreenedWords {
		if domain.StudyPreScreened(domain.StudyPreScreenedFacts{
			AlreadyKnownAnswer: true, InStudy: word.InStudy, HasResolvedLookup: word.HasResolvedLookup,
		}) {
			identity := word.StudyItem
			identity.Language = language
			blocked[identity] = true
		}
	}
	for _, word := range progress {
		if domain.StudyNewWordProgressExcluded(word, now) {
			identity := word.StudyItem
			identity.Language = language
			blocked[identity] = true
		}
	}
	return blocked, nil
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

// PresentStudyDayPlanNewWord serves a planned new-word entry as the session's
// current card and marks the entry shown and its plan started, in one locked
// step (ADR 0193 §4, §5, §11). The fixture store's first presentation creates
// the word's progress or rebinds its untouched legacy row (state new, no reps)
// to its current usable material; a repeat or reveal uses the bound progress and
// material without rebinding. domain.ErrNotFound means the entry is not active
// in today's plan or has no usable material.
//
//nolint:gocognit // one locked step validates, resolves or rebinds progress, and marks the plan.
func (s *Store) PresentStudyDayPlanNewWord(_ context.Context, owner, planID, itemID string, now time.Time) (domain.StudyCard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now = now.UTC()
	plan := s.findStudyDayPlanByIDLocked(owner, planID)
	if plan == nil || plan.StudyDay != domain.StudyDay(now) {
		return domain.StudyCard{}, errNotFound
	}
	item := studyDayPlanItemByID(plan, itemID)
	if item == nil || item.Kind != domain.StudyDayPlanNewWord || !item.Active() {
		return domain.StudyCard{}, errNotFound
	}
	identity := item.Item
	identity.Language = plan.Language
	if s.studyHeldLocked(owner, identity) {
		return domain.StudyCard{}, errNotFound
	}
	index := s.progressIndexLocked(owner, identity)
	var progress *domain.StudyProgress
	if index >= 0 {
		progress = &s.studyProgress[index]
	}
	var material domain.StudyMaterial
	switch {
	case progress == nil:
		resolved, ok := s.resolveNewWordMaterialLocked(owner, plan.Language, identity)
		if !ok {
			return domain.StudyCard{}, errNotFound
		}
		material = resolved
		created := domain.StudyProgress{
			ID:               s.nextStudyProgressIDLocked(),
			OwnerID:          owner,
			StudyItem:        identity,
			MaterialID:       material.ID,
			IntroducedAt:     now,
			LearnedMeaning:   material.Gloss,
			LearnedCitations: material.Cited.Clone(),
			Memory:           domain.NewStudyMemory(now),
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		s.studyProgress = append(s.studyProgress, created)
		progress = &s.studyProgress[len(s.studyProgress)-1]
	case domain.StudyUntouchedNewWord(*progress):
		if progress.Withdrawn || progress.StudyContextReplaced(now) {
			return domain.StudyCard{}, errNotFound
		}
		if !item.ShownAt.IsZero() {
			bound, ok := s.boundNewWordMaterialLocked(owner, progress.MaterialID)
			if !ok {
				return domain.StudyCard{}, errNotFound
			}
			material = bound
		} else {
			resolved, ok := s.resolveNewWordMaterialLocked(owner, plan.Language, identity)
			if !ok {
				return domain.StudyCard{}, errNotFound
			}
			material = resolved
			progress.MaterialID = material.ID
			progress.IntroducedAt = now
			progress.LearnedMeaning = material.Gloss
			progress.LearnedCitations = material.Cited.Clone()
			progress.Memory = domain.NewStudyMemory(now)
			progress.UpdatedAt = now
		}
	default:
		if item.ShownAt.IsZero() || progress.Withdrawn || progress.Reintroducing || progress.StudyContextReplaced(now) {
			return domain.StudyCard{}, errNotFound
		}
		bound, ok := s.boundNewWordMaterialLocked(owner, progress.MaterialID)
		if !ok {
			return domain.StudyCard{}, errNotFound
		}
		material = bound
	}
	if plan.StartedAt.IsZero() {
		plan.StartedAt = now
	}
	if item.ShownAt.IsZero() {
		item.ShownAt = now
	}
	return domain.StudyCard{Progress: *progress, Material: cloneStudyMaterial(material)}, nil
}

// resolveNewWordMaterialLocked finds the word's current ready material usable in
// the fixture's whole-Book Read text. The caller holds s.mu.
func (s *Store) resolveNewWordMaterialLocked(owner, language string, identity domain.StudyItem) (domain.StudyMaterial, bool) {
	for _, item := range s.studyMaterial {
		if item.OwnerID != owner || item.Language != language || item.StudyItem != identity ||
			item.State != domain.StudyMaterialReady || s.studySuperseded[item.ID] || item.IsRefresh() {
			continue
		}
		if s.fixtureMaterialInReadTextLocked(owner, language, item) {
			return cloneStudyMaterial(item), true
		}
	}
	return domain.StudyMaterial{}, false
}

// fixtureMaterialInReadTextLocked reports whether the material's Book lies in
// the language's Read text: the fixture's Read text is the whole of every Book
// it lists, and material for a Book it does not list has no position.
func (s *Store) fixtureMaterialInReadTextLocked(owner, language string, material domain.StudyMaterial) bool {
	if material.BookID == "" {
		return false
	}
	for _, book := range s.books {
		if book.Source.OwnerID == owner && book.Source.Language == language && book.BookID == material.BookID {
			return true
		}
	}
	return false
}

// boundNewWordMaterialLocked returns the ready material a progress row is
// bound to, for its Again repeat or reveal. The caller holds s.mu.
func (s *Store) boundNewWordMaterialLocked(owner, materialID string) (domain.StudyMaterial, bool) {
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.ID == materialID && item.State == domain.StudyMaterialReady {
			return cloneStudyMaterial(item), true
		}
	}
	return domain.StudyMaterial{}, false
}

// activePlannedNewWordsLocked is the set of word identities holding an active
// new-word entry in the language's plan for the Study day containing now
// (ADR 0193 §3, §10). The caller holds s.mu.
func (s *Store) activePlannedNewWordsLocked(owner, language string, now time.Time) map[domain.StudyItem]bool {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	reserved := map[domain.StudyItem]bool{}
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		for _, item := range plan.Items {
			if item.Kind != domain.StudyDayPlanNewWord || !item.Active() {
				continue
			}
			identity := item.Item
			identity.Language = language
			reserved[identity] = true
		}
	}
	return reserved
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
