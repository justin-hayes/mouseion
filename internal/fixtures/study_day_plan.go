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
// §11). The store lock is held across the initial settings read, plan
// construction and append, so a setting or status write cannot interleave. An
// existing plan that already holds an entry is returned unchanged; one that has
// never held an entry is filled once when the A4 condition holds (ADR 0193 A4).
func (s *Store) EnsureStudyDayPlan(_ context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		if s.studyDayPlans[i].OwnerID == owner && s.studyDayPlans[i].Language == language && s.studyDayPlans[i].StudyDay == studyDay {
			return s.fillEmptyStudyDayPlanLocked(owner, language, &s.studyDayPlans[i], now), nil
		}
	}
	progress := s.listStudyProgressLocked(owner, language)
	dayStart := domain.StudyDayStart(now)
	reviews := domain.PlanStudyDayReviews(progress, dayStart)
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	production := s.planStudyDayProductionLocked(owner, language, status, progress, dayStart)
	onlyNewWords := len(reviews) == 0 && len(production.ProductionReviews) == 0 && len(production.FirstProductions) == 0
	newWords := s.planNewWordsLocked(owner, language, progress, now, onlyNewWords)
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

// planNewWordsLocked chooses a new fixture plan's new-word entries under
// Acquiring: up to the New words a day setting, in the fixture stream order,
// from words whose current ready material is usable in Read text on an
// Eligible occurrence. When applyA4 holds (no reviews or Production entries
// would enter the plan), it evaluates the A4 condition before planning so a
// partial ready batch while material is being prepared leaves the plan empty
// (ADR 0193 A4). The fixture has no idiom switch, so Idioms are left out. The
// caller holds s.mu.
func (s *Store) planNewWordsLocked(owner, language string, progress []domain.StudyProgress, now time.Time, applyA4 bool) []domain.StudyDayPlanItem {
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	limit := defaultStudyNewWordsPerDayFor(s, owner, language)
	if status != domain.StudyStatusAcquiring || limit <= 0 {
		return nil
	}
	ordered, eligible := s.orderedNewWordCandidatesLocked(owner, language, progress, now)
	if applyA4 {
		readyCount := len(domain.EligibleStudyDayNewWordCandidates(ordered, eligible))
		if readyCount == 0 {
			return nil
		}
		preparing := s.newWordCandidateMaterialPreparingLocked(owner, language, progress, now)
		if !domain.StudyDayPlanCanFillNewWords(domain.StudyDayPlan{}, readyCount, limit, preparing) {
			return nil
		}
	}
	return domain.PlanStudyDayNewWords(ordered, eligible, limit)
}

// fillEmptyStudyDayPlanLocked fills a plan that has never held an entry once
// when the A4 condition holds (ADR 0193 A4). The caller holds s.mu.
func (s *Store) fillEmptyStudyDayPlanLocked(owner, language string, plan *domain.StudyDayPlan, now time.Time) domain.StudyDayPlan {
	if plan.HasHeldEntry() {
		return cloneStudyDayPlan(*plan)
	}
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	limit := defaultStudyNewWordsPerDayFor(s, owner, language)
	if status != domain.StudyStatusAcquiring || limit <= 0 {
		return cloneStudyDayPlan(*plan)
	}
	progress := s.listStudyProgressLocked(owner, language)
	ordered, eligible := s.orderedNewWordCandidatesLocked(owner, language, progress, now)
	readyCount := len(domain.EligibleStudyDayNewWordCandidates(ordered, eligible))
	if readyCount == 0 {
		return cloneStudyDayPlan(*plan)
	}
	preparing := s.newWordCandidateMaterialPreparingLocked(owner, language, progress, now)
	if !domain.StudyDayPlanCanFillNewWords(*plan, readyCount, limit, preparing) {
		return cloneStudyDayPlan(*plan)
	}
	newWords := domain.PlanStudyDayNewWords(ordered, eligible, limit)
	if len(newWords) == 0 {
		return cloneStudyDayPlan(*plan)
	}
	planned := domain.SpreadStudyDayPlanItems(nil, newWords, nil, nil)
	for _, item := range planned {
		s.planItemSeq++
		item.ID = fmt.Sprintf("fixture-study-day-plan-item-%d", s.planItemSeq)
		item.PlanID = plan.ID
		item.Item.Language = language
		plan.Items = append(plan.Items, item)
	}
	return cloneStudyDayPlan(*plan)
}

// newWordCandidateMaterialPreparingLocked reports whether any usable new-word
// candidate material is being prepared: a pending current material that is not
// waiting on the current reading evidence (ADR 0193 A4). The caller holds s.mu.
func (s *Store) newWordCandidateMaterialPreparingLocked(owner, language string, progress []domain.StudyProgress, now time.Time) bool {
	pending, identities := s.pendingNewWordCandidateMaterialsLocked(owner, language, progress, now)
	if len(pending) == 0 {
		return false
	}
	if table := s.StudyFrequencyTable(language); table != nil {
		pending = s.newWordMaterialsAboveFloorLocked(owner, language, pending, identities, table)
		if len(pending) == 0 {
			return false
		}
	}
	pending = s.currentNewWordCandidateMaterialsLocked(owner, language, pending)
	if len(pending) == 0 {
		return false
	}
	evidence := domain.StudyReadingEvidenceFingerprint(s.studyReadTextLocked(owner, language), nil)
	return domain.StudyNewWordMaterialPreparing(pending, evidence)
}

// currentNewWordCandidateMaterialsLocked keeps the pending materials whose
// identities are still current Corpus candidates, as new-word preparation
// selects them. A pending identity whose last source is gone is orphaned and
// is not being prepared. The caller holds s.mu.
func (s *Store) currentNewWordCandidateMaterialsLocked(owner, language string, pending []domain.StudyMaterial) []domain.StudyMaterial {
	current := make(map[domain.StudyItem]bool)
	for _, candidate := range s.listStudyCandidatesLocked(owner, language) {
		identity := candidate.StudyItem
		identity.Language = language
		current[identity] = true
	}
	kept := make([]domain.StudyMaterial, 0, len(pending))
	for _, item := range pending {
		identity := item.StudyItem
		identity.Language = language
		if current[identity] {
			kept = append(kept, item)
		}
	}
	return kept
}

func (s *Store) pendingNewWordCandidateMaterialsLocked(owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyMaterial, []domain.StudyItem) {
	blocked := s.newWordBlockedIdentitiesLocked(owner, language, progress, now)
	pending := make([]domain.StudyMaterial, 0)
	identities := make([]domain.StudyItem, 0)
	for _, item := range s.studyMaterial {
		if item.OwnerID != owner || item.Language != language || s.studySuperseded[item.ID] || item.IsRefresh() {
			continue
		}
		if item.State != domain.StudyMaterialPending || item.IsIdiom() {
			continue
		}
		identity := item.StudyItem
		identity.Language = language
		if blocked[identity] {
			continue
		}
		pending = append(pending, item)
		identities = append(identities, identity)
	}
	return pending, identities
}

func (s *Store) newWordMaterialsAboveFloorLocked(owner, language string, pending []domain.StudyMaterial, identities []domain.StudyItem, table domain.StudyFrequencyTable) []domain.StudyMaterial {
	forms := s.studyFrequencyFormsLocked(owner, language, identities)
	kept := make([]domain.StudyMaterial, 0, len(pending))
	for _, item := range pending {
		identity := item.StudyItem
		identity.Language = language
		if !domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
			kept = append(kept, item)
		}
	}
	return kept
}

func defaultStudyNewWordsPerDayFor(s *Store, owner, language string) domain.StudyNewWordsPerDay {
	if values := s.studyNewWordsPerDay[owner]; values != nil {
		if value, ok := values[language]; ok {
			return value
		}
	}
	return domain.DefaultStudyNewWordsPerDay
}

// orderedNewWordCandidatesLocked reads the fixture's eligible ready new-word
// candidates in stream order and the set of their identities. The predicate is
// the one new-word selection uses (ADR 0193 §3, §9; ADR 0156, ADR 0160):
// current ready material usable in Read text on an Eligible occurrence
// (ADR 0180 §1), not held, discarded, withdrawn, re-introducing,
// context-replaced or in study, above the frequency floor, and a current Corpus
// candidate. The caller holds s.mu.
//
//nolint:gocognit // the candidate eligibility checks share one locked read.
func (s *Store) orderedNewWordCandidatesLocked(owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyCandidate, map[domain.StudyItem]bool) {
	language = canonicalization.NormalizeLanguage(language)
	blocked := s.newWordBlockedIdentitiesLocked(owner, language, progress, now)
	books := make(map[string]bool)
	readText := make([]domain.StudyBookReadText, 0)
	for _, book := range s.books {
		if book.Source.OwnerID != owner || book.Source.Language != language || book.BookID == "" {
			continue
		}
		books[book.BookID] = true
		readText = append(readText, domain.StudyBookReadText{
			BookID: book.BookID, Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}},
		})
	}
	identities := make([]domain.StudyItem, 0, len(s.studyMaterial))
	seen := make(map[domain.StudyItem]bool, len(s.studyMaterial))
	for _, item := range s.studyMaterial {
		if item.OwnerID != owner || item.Language != language || s.studySuperseded[item.ID] || item.IsRefresh() {
			continue
		}
		identity := item.StudyItem
		identity.Language = language
		if identity.IsIdiom() || blocked[identity] || item.State != domain.StudyMaterialReady || seen[identity] {
			continue
		}
		position := domain.StudyMaterialPosition{}
		if books[item.BookID] {
			position = domain.StudyMaterialPosition{BookID: item.BookID}
		}
		if !domain.StudyNewWordMaterialUsable(item, position, readText) || !s.fixtureMaterialEligibleLocked(owner, item) {
			continue
		}
		seen[identity] = true
		identities = append(identities, identity)
	}
	if len(identities) == 0 {
		return nil, map[domain.StudyItem]bool{}
	}
	if table := s.StudyFrequencyTable(language); table != nil {
		forms := s.studyFrequencyFormsLocked(owner, language, identities)
		above := identities[:0:0]
		for _, identity := range identities {
			if !domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
				above = append(above, identity)
			}
		}
		identities = above
		if len(identities) == 0 {
			return nil, map[domain.StudyItem]bool{}
		}
	}
	eligibleReady := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		eligibleReady[identity] = true
	}
	candidates := s.listStudyCandidatesLocked(owner, language)
	among := make([]domain.StudyCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		identity := candidate.StudyItem
		identity.Language = language
		if identity.IsIdiom() || !eligibleReady[identity] {
			continue
		}
		candidate.StudyItem = identity
		among = append(among, candidate)
	}
	ordered := domain.StudyStream{Candidates: among}.Ordered(nil)
	eligible := make(map[domain.StudyItem]bool, len(ordered))
	for i := range ordered {
		ordered[i].Language = language
		eligible[ordered[i].StudyItem] = true
	}
	return ordered, eligible
}

// newWordBlockedIdentitiesLocked names the identities today's new-word
// selection must skip: held, discarded, withdrawn, re-introducing or
// context-replaced words, and words already in study. An untouched legacy batch
// row does not block (ADR 0193 §10). The caller holds s.mu.
func (s *Store) newWordBlockedIdentitiesLocked(owner, language string, progress []domain.StudyProgress, now time.Time) map[domain.StudyItem]bool {
	blocked := map[domain.StudyItem]bool{}
	reports := s.openStudyReportsLocked(func(r domain.StudyReport) bool {
		return r.OwnerID == owner && r.Language == language && r.Kind == domain.StudyReportWrongWord
	})
	for _, identity := range domain.StudyHeldIdentities(reports) {
		identity.Language = language
		blocked[identity] = true
	}
	var discards []domain.StudyDiscard
	for _, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.Language == language {
			discards = append(discards, discard)
		}
	}
	for _, identity := range domain.StudyDiscardedIdentities(discards) {
		identity.Language = language
		blocked[identity] = true
	}
	for _, word := range progress {
		if domain.StudyNewWordProgressExcluded(word, now) {
			identity := word.StudyItem
			identity.Language = language
			blocked[identity] = true
		}
	}
	return blocked
}

// SwapStaleStudyDayPlanNewWord checks a planned new-word entry at its turn:
// an unshown stale entry is replaced in place by the next eligible ready
// candidate, even after the first card has been shown (ADR 0193 §6). The entry
// row, position and counts do not change; a shown entry is never swapped, and a
// stale entry with no ready candidate is returned unchanged for a later turn to
// retry.
func (s *Store) SwapStaleStudyDayPlanNewWord(_ context.Context, owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now = now.UTC()
	plan := s.findStudyDayPlanByIDLocked(owner, planID)
	if plan == nil || plan.StudyDay != domain.StudyDay(now) {
		return domain.StudyDayPlanItem{}, false, errNotFound
	}
	item := studyDayPlanItemByID(plan, itemID)
	if item == nil || item.Kind != domain.StudyDayPlanNewWord || !item.Active() {
		return domain.StudyDayPlanItem{}, false, errNotFound
	}
	if !item.ShownAt.IsZero() {
		return *item, false, nil
	}
	progress := s.listStudyProgressLocked(owner, plan.Language)
	ordered, eligible := s.orderedNewWordCandidatesLocked(owner, plan.Language, progress, now)
	if !domain.StudyDayPlanNewWordStale(*plan, *item, eligible) {
		return *item, false, nil
	}
	candidate, ok := domain.NextStudyDayPlanNewWordCandidate(*plan, *item, ordered, eligible)
	if !ok {
		return *item, false, nil
	}
	item.Item = candidate.Item
	item.Item.Language = plan.Language
	return *item, true, nil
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
	retired    map[string][]domain.StudyOccurrenceRef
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
	retiredByIdentity := s.retiredOccurrencesByIdentityLocked(owner, language)
	retiredByProgress := make(map[string][]domain.StudyOccurrenceRef, len(progress))
	for _, word := range progress {
		retiredByProgress[word.ID] = retiredByIdentity[word.StudyItem]
	}
	table := s.StudyFrequencyTable(language)
	return fixtureProductionPlanReads{
		production: productionByProgress, choices: choices, material: materialByID, positions: positions,
		contexts: contextsByProgress, retired: retiredByProgress, readText: readText, table: table,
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
	sentences := domain.StudyProductionSentences(material, reads.positions[word.MaterialID], reads.contexts[word.ID], reads.readText, reads.retired[word.ID])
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

// StudyDayPlanHeldLanguages reports which languages' daily plans for the
// Study day containing now have held an entry: at least one item row, removed
// rows included (ADR 0193 A4). A language whose plan has never held an entry is
// absent.
func (s *Store) StudyDayPlanHeldLanguages(_ context.Context, owner string, now time.Time) (map[string]bool, error) {
	studyDay := domain.StudyDay(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	held := map[string]bool{}
	for _, plan := range s.studyDayPlans {
		if plan.OwnerID == owner && plan.StudyDay == studyDay && len(plan.Items) > 0 {
			held[plan.Language] = true
		}
	}
	return held, nil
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
// reason, keeping its position and writing no grade, then re-spreads the active
// unshown entries (ADR 0193 §4, §7).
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
	return respreadStudyDayPlanLocked(plan, true)
}

// respreadStudyDayPlanLocked re-spreads a plan's active unshown entries after a
// removal or restore. The caller holds s.mu.
func respreadStudyDayPlanLocked(plan *domain.StudyDayPlan, changed bool) error {
	if !changed {
		return nil
	}
	respread, err := domain.RespreadStudyDayPlanItems(plan.Items)
	if err != nil {
		return fmt.Errorf("respread study day plan items: %w", err)
	}
	plan.Items = respread
	return nil
}

// markIneligibleProductionPlanItemsLocked tombstones every active incomplete
// Production entry of the word in the plan for owner, language and Study day,
// then re-spreads the active unshown entries. The caller holds s.mu.
//
//nolint:gocognit // one pass matches the word's Production entries and re-spreads the plan.
func (s *Store) markIneligibleProductionPlanItemsLocked(owner, language, studyDay string, identity domain.StudyItem, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	wanted := planItemIdentity(identity)
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		changed := false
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
			changed = true
		}
		if err := respreadStudyDayPlanLocked(plan, changed); err != nil {
			return err
		}
	}
	return nil
}

// restoreIneligibleProductionPlanItemsLocked clears ineligible Production
// tombstones of the word in the plan for owner, language and Study day, then
// re-spreads the active unshown entries. The caller holds s.mu.
//
//nolint:gocognit // one pass matches the word's Production entries and re-spreads the plan.
func (s *Store) restoreIneligibleProductionPlanItemsLocked(owner, language, studyDay string, identity domain.StudyItem) error {
	language = canonicalization.NormalizeLanguage(language)
	wanted := planItemIdentity(identity)
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		changed := false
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
			changed = true
		}
		if err := respreadStudyDayPlanLocked(plan, changed); err != nil {
			return err
		}
	}
	return nil
}

func studyDayPlanItemIsProduction(item domain.StudyDayPlanItem) bool {
	return item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction
}

// studyDayPlanItemIsRecognition reports whether the entry is recognition work:
// a recognition review or a new-word introduction (ADR 0207 §1).
func studyDayPlanItemIsRecognition(item domain.StudyDayPlanItem) bool {
	return item.Kind == domain.StudyDayPlanReview || item.Kind == domain.StudyDayPlanNewWord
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
// the plan for the Study day containing actionAt as removed for reason, then
// re-spreads the active unshown entries (ADR 0193 §4, §7). The caller holds
// s.mu.
func (s *Store) removeStudyDayPlanItemsForIdentityLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) error {
	_, err := s.removeStudyDayPlanItemsForIdentityMatchingLocked(owner, language, identity, reason, actionAt,
		func(domain.StudyDayPlanItem) bool { return true })
	return err
}

// removeStudyDayPlanProductionItemsForIdentityLocked removes only the word's
// active Production entries from the plan for the Study day containing actionAt,
// leaving recognition and new-word entries active (ADR 0157 §12). The caller
// holds s.mu.
func (s *Store) removeStudyDayPlanProductionItemsForIdentityLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) error {
	_, err := s.removeStudyDayPlanItemsForIdentityMatchingLocked(owner, language, identity, reason, actionAt,
		func(item domain.StudyDayPlanItem) bool {
			return item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction
		})
	return err
}

// removeStudyDayPlanRecognitionItemsForIdentityLocked removes only the word's
// active recognition and new-word entries from the plan for the Study day
// containing actionAt, leaving Production entries active (ADR 0207 §1).
func (s *Store) removeStudyDayPlanRecognitionItemsForIdentityLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) error {
	_, err := s.removeStudyDayPlanItemsForIdentityMatchingLocked(owner, language, identity, reason, actionAt, studyDayPlanItemIsRecognition)
	return err
}

// removeStudyDayPlanRecognitionItemsForIdentityReturningLocked is
// removeStudyDayPlanRecognitionItemsForIdentityLocked that names the
// recognition entries it removed, so the action's Undo restores exactly those
// (ADR 0207 §1, §3). The caller holds s.mu.
func (s *Store) removeStudyDayPlanRecognitionItemsForIdentityReturningLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) ([]string, error) {
	return s.removeStudyDayPlanItemsForIdentityMatchingLocked(owner, language, identity, reason, actionAt, studyDayPlanItemIsRecognition)
}

// removeStudyDayPlanItemsForIdentityMatchingLocked marks the word's active
// entries matching remove in the plan for the Study day containing actionAt as
// removed for reason, then re-spreads the active unshown entries, and returns
// the IDs of the entries it removed. The caller holds s.mu.
func (s *Store) removeStudyDayPlanItemsForIdentityMatchingLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time, remove func(domain.StudyDayPlanItem) bool) ([]string, error) {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(actionAt)
	removedAt := actionAt.UTC()
	var removed []string
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		changed := false
		for j := range plan.Items {
			item := &plan.Items[j]
			if !item.Active() || !studyDayPlanItemHasIdentity(*item, identity) || !remove(*item) {
				continue
			}
			item.RemovedAt, item.RemovedReason = removedAt, reason
			removed = append(removed, item.ID)
			changed = true
		}
		if err := respreadStudyDayPlanLocked(plan, changed); err != nil {
			return nil, err
		}
	}
	return removed, nil
}

// restoreStudyDayPlanItemsByIDLocked clears the removal of exactly the named
// recognition entries an action removed for reason, in the plan for the Study
// day containing actionAt (ADR 0206 §4, §8; ADR 0207 §3–4). Each entry comes
// back in place at the position it kept and nothing else moves; saved IDs of
// Production entries - including those an older mark receipt named before the
// recognition-only rule - are ignored; an entry completed or removed for
// another reason since, and every later Study day, are left as they stand. The
// caller holds s.mu.
func (s *Store) restoreStudyDayPlanItemsByIDLocked(owner, language string, ids []string, reason domain.StudyDayPlanRemovalReason, actionAt, now time.Time) {
	if len(ids) == 0 || !domain.SameStudyDay(actionAt, now) {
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
			if slices.Contains(ids, item.ID) && studyDayPlanItemIsRecognition(*item) && !item.RemovedAt.IsZero() && item.RemovedReason == reason && item.CompletedAt.IsZero() {
				item.RemovedAt, item.RemovedReason = time.Time{}, ""
			}
		}
	}
}

// restoreStudyDayPlanItemsForIdentityLocked clears the removal of the word's
// entries removed for reason at actionAt in the plan for the Study day
// containing actionAt, only on that same Study day, then re-spreads the active
// unshown entries (ADR 0193 §4, §7). Only entries this action removed come
// back: a tombstone from an earlier action, even on the same day, stays
// removed. The caller holds s.mu.
func (s *Store) restoreStudyDayPlanItemsForIdentityLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt, now time.Time) error {
	if !domain.SameStudyDay(actionAt, now) {
		return nil
	}
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(actionAt)
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		changed := false
		for j := range plan.Items {
			item := &plan.Items[j]
			if item.RemovedAt.IsZero() || !item.RemovedAt.Equal(actionAt) || item.RemovedReason != reason || !item.CompletedAt.IsZero() || !studyDayPlanItemHasIdentity(*item, identity) {
				continue
			}
			item.RemovedAt, item.RemovedReason = time.Time{}, ""
			changed = true
		}
		if err := respreadStudyDayPlanLocked(plan, changed); err != nil {
			return err
		}
	}
	return nil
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
	if item.ShownAt.IsZero() {
		progressList := s.listStudyProgressLocked(owner, plan.Language)
		_, eligible := s.orderedNewWordCandidatesLocked(owner, plan.Language, progressList, now)
		if domain.StudyDayPlanNewWordStale(*plan, *item, eligible) {
			return domain.StudyCard{}, errNotFound
		}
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
// the fixture's whole-Book Read text on an Eligible occurrence (ADR 0180 §1).
// The caller holds s.mu.
func (s *Store) resolveNewWordMaterialLocked(owner, language string, identity domain.StudyItem) (domain.StudyMaterial, bool) {
	for _, item := range s.studyMaterial {
		if item.OwnerID != owner || item.Language != language || item.StudyItem != identity ||
			item.State != domain.StudyMaterialReady || s.studySuperseded[item.ID] || item.IsRefresh() {
			continue
		}
		if s.fixtureMaterialInReadTextLocked(owner, language, item) && s.fixtureMaterialEligibleLocked(owner, item) {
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
