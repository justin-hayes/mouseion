package studyrules

import (
	"context"
	"errors"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// CardStore is what card admission reads. Both the PostgreSQL store and the
// fixture store satisfy it; like the other rules in this package it declares
// only what admission's current rules read.
type CardStore interface {
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	StudyFrequencyTable(language string) domain.StudyFrequencyTable
	ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error)
	ListStudyProduction(ctx context.Context, owner, language string) ([]domain.ProductionProgress, error)
	ListStudyProductionChoices(ctx context.Context, owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error)
	GetStudyDayPlan(ctx context.Context, owner, language, studyDay string) (domain.StudyDayPlan, error)
}

// CardAction is the operation admission decides for a card. It is separate
// from domain.StudyCardAction, which lists a card's More menu.
type CardAction int

const (
	// CardActionGrade records a grade for the card shown.
	CardActionGrade CardAction = iota
	// CardActionDiscard records a Discard of the card shown.
	CardActionDiscard
	// CardActionReport records a Study report of the card shown.
	CardActionReport
	// CardActionMarkKnown records a Mark as known of a recognition card.
	CardActionMarkKnown
)

// CardOutcome is what admission decided about a card action.
type CardOutcome int

const (
	// CardAdmitted means the action may be recorded.
	CardAdmitted CardOutcome = iota
	// CardStale means the card is no longer the one shown or is not answerable
	// now; the action records nothing.
	CardStale
	// CardUnknown means the learner has no such card.
	CardUnknown
)

// CardInput is the action asked of a card and the card as the learner saw it.
// The Review context fields are part of the card as shown; verification of a
// context stays in the web app, so no rule reads them.
type CardInput struct {
	OwnerID        string
	Language       string
	Now            time.Time
	Action         CardAction
	CardType       domain.StudyCardType
	ProgressID     string
	Reps           int64
	ProductionReps int64
	MaterialID     string
	ContextKind    domain.ReviewContextKind
	ContextID      string
	PlanID         string
	PlanItemID     string
	PlanKind       domain.StudyDayPlanItemKind
}

// CardDecision is admission's answer. An admitted card carries its Study
// progress, the day's plan and the plan entry it answers, if any. An admitted
// Production card also carries the Production progress memory the handler
// schedules from: the stored one, or a new memory for a first attempt.
type CardDecision struct {
	Outcome          CardOutcome
	Progress         domain.StudyProgress
	Plan             domain.StudyDayPlan
	Entry            *domain.StudyDayPlanItem
	ProductionMemory domain.StudyMemory
}

// PlanMaker makes or reads the language's daily plan for the Study day
// containing now. The web app passes its plan maker so production still goes
// through the Study service.
type PlanMaker func(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error)

// cardFacts is what loading gathered for one card. Admission's decision is a
// pure function over these facts.
type cardFacts struct {
	progress              domain.StudyProgress
	progressFound         bool
	belowFloor            bool
	sameWord              bool
	plan                  domain.StudyDayPlan
	planMade              bool
	dayPlanRead           bool
	productionFound       bool
	productionMemory      domain.StudyMemory
	productionEligibility domain.StudyProductionEligibility
}

// AdmitCard decides whether an action may be recorded for the card the learner
// was shown. It loads the facts its rules need, making the day's plan only
// once the card is neither unknown nor stale, and returns a store or plan
// failure as an error rather than as stale or unknown.
func AdmitCard(ctx context.Context, store CardStore, makePlan PlanMaker, input CardInput) (CardDecision, error) {
	facts, err := loadCardFacts(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	decision, planNeeded := decideCard(input, facts)
	if !planNeeded {
		return decision, nil
	}
	if cardReadsDayPlan(input) {
		plan, err := store.GetStudyDayPlan(ctx, input.OwnerID, input.Language, domain.StudyDay(input.Now))
		if errors.Is(err, domain.ErrNotFound) {
			return CardDecision{Outcome: CardStale, Progress: facts.progress}, nil
		}
		if err != nil {
			return CardDecision{}, err
		}
		facts.plan, facts.dayPlanRead = plan, true
		decision, _ = decideCard(input, facts)
		return decision, nil
	}
	plan, err := makePlan(ctx, input.OwnerID, input.Language, input.Now)
	if err != nil {
		return CardDecision{}, err
	}
	facts.plan, facts.planMade = plan, true
	decision, _ = decideCard(input, facts)
	return decision, nil
}

// cardReadsDayPlan reports whether the card reads its day's plan without
// making it: a Production Discard or report reads the day's plan, while grades
// and a recognition Discard or report make it through the plan maker.
func cardReadsDayPlan(input CardInput) bool {
	return input.CardType == domain.StudyCardProduction &&
		(input.Action == CardActionDiscard || input.Action == CardActionReport)
}

// loadCardFacts loads the facts admission's rules need, stopping once an
// earlier rule decides the card so no later read runs.
func loadCardFacts(ctx context.Context, store CardStore, input CardInput) (cardFacts, error) {
	progress, found, err := findCardProgress(ctx, store, input)
	if err != nil {
		return cardFacts{}, err
	}
	if !found {
		return cardFacts{}, nil
	}
	facts := cardFacts{progress: progress, progressFound: true}
	// Mark as known is recognition-only and uses the exact material rule, so it
	// reads neither the Study frequency floor nor another material's word.
	if input.Action == CardActionMarkKnown {
		return facts, nil
	}
	if input.CardType == domain.StudyCardProduction {
		return loadProductionFacts(ctx, store, input, facts)
	}
	if err := loadRecognitionFacts(ctx, store, input, &facts); err != nil {
		return cardFacts{}, err
	}
	return facts, nil
}

// loadRecognitionFacts loads the Study frequency floor decision for a
// not-yet-introduced word and the same-word material fact when the material
// check needs it.
func loadRecognitionFacts(ctx context.Context, store CardStore, input CardInput, facts *cardFacts) error {
	// A Discard or report uses the exact material rule and does not check the
	// Study frequency floor, so it reads neither the floor forms nor another
	// material's word.
	if input.Action == CardActionDiscard || input.Action == CardActionReport {
		return nil
	}
	progress := facts.progress
	if domain.StudyNotYetIntroduced(progress) {
		belowFloor, err := cardBelowFloor(ctx, store, input, progress)
		if err != nil {
			return err
		}
		facts.belowFloor = belowFloor
		if belowFloor {
			return nil
		}
	}
	if !cardReadsSameWordMaterial(progress, input.MaterialID) {
		return nil
	}
	sameWord, err := cardMaterialNamesWord(ctx, store, input.OwnerID, progress, input.MaterialID)
	if err != nil {
		return err
	}
	facts.sameWord = sameWord
	return nil
}

// loadProductionFacts loads the material fact and, once the material counts,
// the Production progress memory and eligibility. It stops at the first rule
// that already decides the card.
func loadProductionFacts(ctx context.Context, store CardStore, input CardInput, facts cardFacts) (cardFacts, error) {
	if input.Action == CardActionDiscard {
		return loadProductionDiscardFacts(ctx, store, input, facts)
	}
	if input.Action == CardActionReport {
		return loadProductionReportFacts(ctx, store, input, facts)
	}
	progress := facts.progress
	if cardReadsSameWordMaterial(progress, input.MaterialID) {
		sameWord, err := cardMaterialNamesWord(ctx, store, input.OwnerID, progress, input.MaterialID)
		if err != nil {
			return cardFacts{}, err
		}
		facts.sameWord = sameWord
	}
	if cardMaterialStale(input, facts) {
		return facts, nil
	}
	production, found, err := findCardProduction(ctx, store, input)
	if err != nil {
		return cardFacts{}, err
	}
	facts.productionFound = found
	if found {
		facts.productionMemory = production.Memory
	}
	if cardProductionRepsStale(input, facts) {
		return facts, nil
	}
	eligibility, err := cardProductionEligibility(ctx, store, input, progress)
	if err != nil {
		return cardFacts{}, err
	}
	facts.productionEligibility = eligibility
	return facts, nil
}

// loadProductionReportFacts loads the Production report's facts once the exact
// material and Study rep rule passes: the Production progress rep count,
// whether the word still offers Discard, and its Production eligibility. The
// day's plan is read later by AdmitCard.
func loadProductionReportFacts(ctx context.Context, store CardStore, input CardInput, facts cardFacts) (cardFacts, error) {
	progress := facts.progress
	if domain.StudyCardStale(progress, input.Reps, input.MaterialID,
		domain.StudyCardMaterialExact, false, false) {
		return facts, nil
	}
	production, found, err := findCardProduction(ctx, store, input)
	if err != nil {
		return cardFacts{}, err
	}
	facts.productionFound = found
	if found {
		facts.productionMemory = production.Memory
	}
	if cardProductionRepsDiffer(input.ProductionReps, facts) {
		return facts, nil
	}
	if !domain.StudyCardOffersDiscard(progress) {
		return facts, nil
	}
	eligibility, err := cardProductionEligibility(ctx, store, input, progress)
	if err != nil {
		return cardFacts{}, err
	}
	facts.productionEligibility = eligibility
	return facts, nil
}

// loadProductionDiscardFacts loads the Production eligibility a Production
// Discard checks once the card is not already stale by the exact material rule
// or its Discard hold. It reads no Production progress: the exact rule compares
// Study reps.
func loadProductionDiscardFacts(ctx context.Context, store CardStore, input CardInput, facts cardFacts) (cardFacts, error) {
	progress := facts.progress
	if domain.StudyCardStale(progress, input.Reps, input.MaterialID,
		domain.StudyCardMaterialExact, false, false) ||
		!domain.StudyCardOffersDiscard(progress) {
		return facts, nil
	}
	eligibility, err := cardProductionEligibility(ctx, store, input, progress)
	if err != nil {
		return cardFacts{}, err
	}
	facts.productionEligibility = eligibility
	return facts, nil
}

// findCardProduction finds the card's Production progress for the word, or
// reports it absent for a first Production attempt.
func findCardProduction(ctx context.Context, store CardStore, input CardInput) (domain.ProductionProgress, bool, error) {
	all, err := store.ListStudyProduction(ctx, input.OwnerID, input.Language)
	if err != nil {
		return domain.ProductionProgress{}, false, err
	}
	for _, production := range all {
		if production.ProgressID == input.ProgressID {
			return production, true, nil
		}
	}
	return domain.ProductionProgress{}, false, nil
}

// cardProductionEligibility reads the word's Production circumstances the
// grade checks: its latest Production choice, or when it has none its language
// frequency. A language with no frequency table has zero mass.
func cardProductionEligibility(ctx context.Context, store CardStore, input CardInput, progress domain.StudyProgress) (domain.StudyProductionEligibility, error) {
	choices, err := store.ListStudyProductionChoices(ctx, input.OwnerID, input.Language)
	if err != nil {
		return domain.StudyProductionEligibility{}, err
	}
	if choice := choices[progress.StudyItem]; choice != "" {
		return domain.StudyProductionEligibility{Choice: choice}, nil
	}
	table := store.StudyFrequencyTable(input.Language)
	if table == nil {
		return domain.StudyProductionEligibility{}, nil
	}
	forms, err := store.ListStudyFrequencyForms(ctx, input.OwnerID, input.Language, []domain.StudyItem{progress.StudyItem})
	if err != nil {
		return domain.StudyProductionEligibility{}, err
	}
	return domain.StudyProductionEligibility{
		FrequencyMass: domain.StudyFrequencyTotal(progress.StudyItem, forms[progress.StudyItem], table),
	}, nil
}

// cardMaterialStale is the production grade's material check, sharing the
// recognition grade's rule: another material counts only for the same word
// after a refresh, and a word waiting for replacement material is stale.
func cardMaterialStale(input CardInput, facts cardFacts) bool {
	return domain.StudyMaterialStale(facts.progress, input.MaterialID,
		domain.StudyCardMaterialSameWordAfterRefresh, facts.sameWord, facts.progress.Reintroducing)
}

// cardProductionRepsStale reports whether the Production grade's form rep
// count differs from the stored Production progress, or is non-zero for a
// first attempt with none.
func cardProductionRepsStale(input CardInput, facts cardFacts) bool {
	return cardProductionRepsDiffer(input.Reps, facts)
}

// cardProductionRepsDiffer reports whether the supplied Production rep count
// differs from the stored Production progress, or is non-zero for a first
// attempt with none.
func cardProductionRepsDiffer(expected int64, facts cardFacts) bool {
	if facts.productionFound {
		return facts.productionMemory.Reps != expected
	}
	return expected != 0
}

// cardBelowFloor applies the Study frequency floor to a not-yet-introduced
// word. A language with no frequency table has no floor and reads no forms.
func cardBelowFloor(ctx context.Context, store CardStore, input CardInput, progress domain.StudyProgress) (bool, error) {
	table := store.StudyFrequencyTable(input.Language)
	if len(table) == 0 {
		return false, nil
	}
	forms, err := store.ListStudyFrequencyForms(ctx, input.OwnerID, input.Language, []domain.StudyItem{progress.StudyItem})
	if err != nil {
		return false, err
	}
	return domain.StudyFrequencyBelowFloor(progress.StudyItem, forms[progress.StudyItem], table), nil
}

// findCardProgress finds the card's Study progress for the learner and
// language, or reports it absent.
func findCardProgress(ctx context.Context, store CardStore, input CardInput) (domain.StudyProgress, bool, error) {
	all, err := store.ListStudyProgress(ctx, input.OwnerID, input.Language)
	if err != nil {
		return domain.StudyProgress{}, false, err
	}
	for _, progress := range all {
		if progress.ID == input.ProgressID {
			return progress, true, nil
		}
	}
	return domain.StudyProgress{}, false, nil
}

// cardReadsSameWordMaterial reports whether the shown material's word
// identity can change the material check: a non-empty material other than the
// current one, for a word neither corrected since the card was shown nor
// waiting for replacement material. A corrected or re-introducing word refuses
// any other material without reading it.
func cardReadsSameWordMaterial(progress domain.StudyProgress, shownMaterialID string) bool {
	return shownMaterialID != "" && shownMaterialID != progress.MaterialID &&
		!progress.Corrected() && !progress.Reintroducing
}

// cardMaterialNamesWord reports whether the supplied material names the same
// word identity as the progress row. An unknown, foreign or another word's
// material reports false; a failed read is returned.
func cardMaterialNamesWord(ctx context.Context, store CardStore, owner string, progress domain.StudyProgress, materialID string) (bool, error) {
	material, err := store.GetStudyMaterial(ctx, owner, materialID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return material.StudyItem == progress.StudyItem, nil
}

// decideCard is the pure decision over the loaded facts. It reports whether
// the day's plan must be loaded before the decision can finish: Unknown and
// Stale are final without it, so a refused card never makes a plan.
func decideCard(input CardInput, facts cardFacts) (CardDecision, bool) {
	if !facts.progressFound || facts.belowFloor {
		return CardDecision{Outcome: CardUnknown}, false
	}
	if input.Action == CardActionMarkKnown {
		return decideMarkKnown(input, facts)
	}
	if input.Action == CardActionDiscard {
		if input.CardType == domain.StudyCardProduction {
			return decideProductionDiscard(input, facts)
		}
		return decideRecognitionDiscard(input, facts)
	}
	if input.Action == CardActionReport {
		if input.CardType == domain.StudyCardProduction {
			return decideProductionReport(input, facts)
		}
		return decideRecognitionReport(input, facts)
	}
	if input.CardType == domain.StudyCardProduction {
		return decideProductionCard(input, facts)
	}
	progress := facts.progress
	if domain.StudyCardStale(progress, input.Reps, input.MaterialID,
		domain.StudyCardMaterialSameWordAfterRefresh, facts.sameWord, progress.Reintroducing) ||
		!domain.StudyCardAnswerable(progress, input.Now) {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if !facts.planMade {
		return CardDecision{}, true
	}
	return decideCardPlan(input, progress, facts.plan), false
}

// decideMarkKnown applies Mark as known's rules to a recognition card: the
// exact material rule, answerable now, unheld and not an Idiom. Its plan rule
// is the recognition grade's and always requires a shown active plan entry. The
// Study frequency floor is not checked.
func decideMarkKnown(input CardInput, facts cardFacts) (CardDecision, bool) {
	progress := facts.progress
	if domain.StudyCardStale(progress, input.Reps, input.MaterialID,
		domain.StudyCardMaterialExact, false, false) ||
		!domain.StudyCardAnswerable(progress, input.Now) ||
		progress.Held || progress.IsIdiom() {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if !facts.planMade {
		return CardDecision{}, true
	}
	decision := decideCardPlan(input, progress, facts.plan)
	if decision.Outcome != CardAdmitted || decision.Entry == nil || decision.Entry.ShownAt.IsZero() {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: facts.plan}, false
	}
	return decision, false
}

// decideRecognitionDiscard applies the recognition card's Discard rules: the
// exact material rule, answerable now, and offering Discard. Its plan rule is
// the recognition grade's, so the day's plan is made once those pass.
func decideRecognitionDiscard(input CardInput, facts cardFacts) (CardDecision, bool) {
	progress := facts.progress
	if domain.StudyCardStale(progress, input.Reps, input.MaterialID,
		domain.StudyCardMaterialExact, false, false) ||
		!domain.StudyCardAnswerable(progress, input.Now) ||
		!domain.StudyCardOffersDiscard(progress) {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if !facts.planMade {
		return CardDecision{}, true
	}
	return decideCardPlan(input, progress, facts.plan), false
}

// decideRecognitionReport applies the recognition card's report rules: the
// exact material rule and answerable now. Its plan rule is the recognition
// grade's, so the day's plan is made once those pass.
func decideRecognitionReport(input CardInput, facts cardFacts) (CardDecision, bool) {
	progress := facts.progress
	if domain.StudyCardStale(progress, input.Reps, input.MaterialID,
		domain.StudyCardMaterialExact, false, false) ||
		!domain.StudyCardAnswerable(progress, input.Now) {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if !facts.planMade {
		return CardDecision{}, true
	}
	return decideCardPlan(input, progress, facts.plan), false
}

// decideProductionReport applies the Production card's report rules: the
// exact material and Study rep rule, the Production rep count, offering
// Discard, and Production eligibility. Its plan rule reads the day's plan
// without making it and requires the plan, entry, kind and word named by the
// cue.
func decideProductionReport(input CardInput, facts cardFacts) (CardDecision, bool) {
	progress := facts.progress
	if domain.StudyCardStale(progress, input.Reps, input.MaterialID,
		domain.StudyCardMaterialExact, false, false) {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if cardProductionRepsDiffer(input.ProductionReps, facts) {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if !domain.StudyCardOffersDiscard(progress) {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if !domain.StudyProductionEligible(progress, facts.productionEligibility) {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if !facts.dayPlanRead {
		return CardDecision{}, true
	}
	entry, found := productionReportPlanItemActive(
		facts.plan, input.PlanID, input.PlanItemID, input.PlanKind, progress)
	if !found {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: facts.plan}, false
	}
	memory := facts.productionMemory
	if !facts.productionFound {
		memory = domain.NewProductionMemory(input.Now)
	}
	return CardDecision{
		Outcome: CardAdmitted, Progress: progress, Plan: facts.plan, Entry: &entry,
		ProductionMemory: memory,
	}, false
}

// productionReportPlanItemActive reports whether the named plan entry is the
// active incomplete Production entry of that kind for the word, in the plan
// and normalized word language.
func productionReportPlanItemActive(plan domain.StudyDayPlan, planID, itemID string, kind domain.StudyDayPlanItemKind, current domain.StudyProgress) (domain.StudyDayPlanItem, bool) {
	if plan.ID != planID || !domain.SameStudyLanguage(plan.Language, current.Language) {
		return domain.StudyDayPlanItem{}, false
	}
	for _, item := range plan.Items {
		if item.ID != itemID {
			continue
		}
		if item.Active() && item.Kind == kind && sameStudyItem(item.Item, current.StudyItem) {
			return item, true
		}
		return domain.StudyDayPlanItem{}, false
	}
	return domain.StudyDayPlanItem{}, false
}

// decideProductionDiscard applies the Production card's Discard rules: the
// exact material rule against Study reps, offering Discard, and Production
// eligibility. Its plan rule reads the day's plan without making it and needs
// a valid Production plan kind and active entry.
func decideProductionDiscard(input CardInput, facts cardFacts) (CardDecision, bool) {
	progress := facts.progress
	if domain.StudyCardStale(progress, input.Reps, input.MaterialID,
		domain.StudyCardMaterialExact, false, false) ||
		!domain.StudyCardOffersDiscard(progress) ||
		!domain.StudyProductionEligible(progress, facts.productionEligibility) {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if input.PlanKind != domain.StudyDayPlanProductionReview && input.PlanKind != domain.StudyDayPlanFirstProduction {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if !facts.dayPlanRead {
		return CardDecision{}, true
	}
	entry, found := activeStudyDayPlanEntry(facts.plan, progress, input.PlanKind)
	if !found {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: facts.plan}, false
	}
	return CardDecision{Outcome: CardAdmitted, Progress: progress, Plan: facts.plan, Entry: &entry}, false
}

// decideProductionCard applies the Production grade's rules to the loaded
// facts. Its material part is the recognition grade's, its reps compare with
// Production progress, and the word must be Production-eligible. The frequency
// floor and answerability are not checked. A valid Production plan kind makes
// the day's plan before the entry is looked up.
func decideProductionCard(input CardInput, facts cardFacts) (CardDecision, bool) {
	progress := facts.progress
	if cardMaterialStale(input, facts) || cardProductionRepsStale(input, facts) ||
		!domain.StudyProductionEligible(progress, facts.productionEligibility) {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if input.PlanKind != domain.StudyDayPlanProductionReview && input.PlanKind != domain.StudyDayPlanFirstProduction {
		return CardDecision{Outcome: CardStale, Progress: progress}, false
	}
	if !facts.planMade {
		return CardDecision{}, true
	}
	entry, found := activeStudyDayPlanEntry(facts.plan, progress, input.PlanKind)
	if !found {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: facts.plan}, false
	}
	memory := facts.productionMemory
	if !facts.productionFound {
		memory = domain.NewProductionMemory(input.Now)
	}
	return CardDecision{
		Outcome: CardAdmitted, Progress: progress, Plan: facts.plan, Entry: &entry,
		ProductionMemory: memory,
	}, false
}

// decideCardPlan applies the recognition grade's plan rule to the made plan.
func decideCardPlan(input CardInput, progress domain.StudyProgress, plan domain.StudyDayPlan) CardDecision {
	if input.PlanKind != "" {
		if input.PlanKind != domain.StudyDayPlanReview && input.PlanKind != domain.StudyDayPlanNewWord {
			return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}
		}
		if entry, found := activeStudyDayPlanEntry(plan, progress, input.PlanKind); found {
			return CardDecision{Outcome: CardAdmitted, Progress: progress, Plan: plan, Entry: &entry}
		}
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}
	}
	// An old batch introduction's card or repeat carries no plan fields and is
	// refused, not recorded as a non-plan answer.
	if progress.Memory.State == domain.StudyStateNew || progress.Memory.State == domain.StudyStateLearning {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}
	}
	if entry, found := activeStudyDayPlanEntry(plan, progress, domain.StudyDayPlanReview); found {
		return CardDecision{Outcome: CardAdmitted, Progress: progress, Plan: plan, Entry: &entry}
	}
	return CardDecision{Outcome: CardAdmitted, Progress: progress, Plan: plan}
}

// activeStudyDayPlanEntry finds the plan's active incomplete entry of kind for
// the progress word, matching its identity. An old form's plan entry ID is not
// compared: after 05:00 the answer is recorded on the new day's entry instead.
func activeStudyDayPlanEntry(plan domain.StudyDayPlan, progress domain.StudyProgress, kind domain.StudyDayPlanItemKind) (domain.StudyDayPlanItem, bool) {
	for _, item := range plan.Items {
		if item.Kind != kind || !item.Active() {
			continue
		}
		if sameStudyItem(item.Item, progress.StudyItem) {
			return item, true
		}
	}
	return domain.StudyDayPlanItem{}, false
}

// sameStudyItem reports whether two Study items name the same word: the plan
// owns the language, so it is not compared.
func sameStudyItem(a, b domain.StudyItem) bool {
	return a.ItemKind == b.ItemKind && a.CanonicalLemma == b.CanonicalLemma &&
		a.UPOS == b.UPOS && a.LexicalDiscriminator == b.LexicalDiscriminator
}
