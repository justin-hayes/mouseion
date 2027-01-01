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
// context stays in the web app, so no rule reads them. StudyReps is the word's
// Study rep count and ProductionReps its Production rep count; each action
// reads the one its card showed. ProductionRepsMissing reports that the shown
// Production Discard form carried no Production rep count, as a page from
// before the count existed: its count is not checked and only the same-day
// plan rules apply. StudyDayShown is the raw Study day the card's form carried,
// validated by the card action rules through domain.StudyDayShownBefore.
type CardInput struct {
	OwnerID               string
	Language              string
	Now                   time.Time
	Action                CardAction
	CardType              domain.StudyCardType
	ProgressID            string
	StudyReps             int64
	ProductionReps        int64
	ProductionRepsMissing bool
	MaterialID            string
	ContextKind           domain.ReviewContextKind
	ContextID             string
	PlanKind              domain.StudyDayPlanItemKind
	StudyDayShown         string
}

// CardDecision is admission's answer. An admitted card carries its Study
// progress, the day's plan and the plan entry it answers, if any. An admitted
// Production card also carries the Production progress saved for the word, if
// any, and the Production progress memory the handler schedules from: the
// stored one, or a new memory for a first attempt.
type CardDecision struct {
	Outcome            CardOutcome
	Progress           domain.StudyProgress
	Plan               domain.StudyDayPlan
	Entry              *domain.StudyDayPlanItem
	ProductionMemory   domain.StudyMemory
	ProductionProgress *domain.ProductionProgress
}

// PlanMaker makes or reads the language's daily plan for the Study day
// containing now. The web app passes its plan maker so production still goes
// through the Study service.
type PlanMaker func(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error)

// AdmitCard decides whether an action may be recorded for the card the learner
// was shown. It loads the facts its rules need in the order the action had
// before card admission existed, makes the day's plan only where the action
// did, and returns a store or plan failure as an error rather than as stale or
// unknown.
func AdmitCard(ctx context.Context, store CardStore, makePlan PlanMaker, input CardInput) (CardDecision, error) {
	switch {
	case input.Action == CardActionMarkKnown:
		return admitMarkKnown(ctx, store, makePlan, input)
	case input.Action == CardActionDiscard && input.CardType == domain.StudyCardProduction:
		return admitProductionDiscard(ctx, store, makePlan, input)
	case input.Action == CardActionDiscard:
		return admitRecognitionDiscard(ctx, store, makePlan, input)
	case input.Action == CardActionReport && input.CardType == domain.StudyCardProduction:
		return admitProductionReport(ctx, store, makePlan, input)
	case input.Action == CardActionReport:
		return admitRecognitionReport(ctx, store, makePlan, input)
	case input.CardType == domain.StudyCardProduction:
		return admitProductionGrade(ctx, store, makePlan, input)
	default:
		return admitRecognitionGrade(ctx, store, makePlan, input)
	}
}

// admitRecognitionGrade applies the recognition grade's rules in the order the
// handler always read them: whole-list frequency floor, missing progress,
// material precheck, plan, then reps and answerability. A word the floor
// dropped is stale rather than unknown, so grading it returns to Today without
// introducing it (ADR 0160 decision 2).
func admitRecognitionGrade(ctx context.Context, store CardStore, makePlan PlanMaker, input CardInput) (CardDecision, error) {
	all, err := store.ListStudyProgress(ctx, input.OwnerID, input.Language)
	if err != nil {
		return CardDecision{}, err
	}
	aboveFloor, err := cardAboveFloor(ctx, store, input, all)
	if err != nil {
		return CardDecision{}, err
	}
	progress, found := findProgress(all, input.ProgressID)
	if !found {
		return CardDecision{Outcome: CardUnknown}, nil
	}
	if _, kept := findProgress(aboveFloor, input.ProgressID); !kept {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	materialStale, err := cardMaterialFacts(ctx, store, input.OwnerID, progress, input.MaterialID)
	if err != nil {
		return CardDecision{}, err
	}
	if materialStale {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	plan, err := makePlan(ctx, input.OwnerID, input.Language, input.Now)
	if err != nil {
		return CardDecision{}, err
	}
	target := decideCardPlan(input, progress, plan)
	if target.Outcome != CardAdmitted {
		return target, nil
	}
	if domain.StudyCardStale(progress, input.StudyReps, input.MaterialID,
		domain.StudyCardMaterialSameWordAfterRefresh, true, false) ||
		!domain.StudyCardAnswerable(progress, input.Now) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	target.Progress = progress
	return target, nil
}

// admitProductionGrade applies the Production grade's rules in the order the
// handler always read them: material precheck, Production plan-kind check,
// plan, eligibility, then Production reps.
func admitProductionGrade(ctx context.Context, store CardStore, makePlan PlanMaker, input CardInput) (CardDecision, error) {
	progress, found, err := findCardProgress(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if !found {
		return CardDecision{Outcome: CardUnknown}, nil
	}
	materialStale, err := cardMaterialFacts(ctx, store, input.OwnerID, progress, input.MaterialID)
	if err != nil {
		return CardDecision{}, err
	}
	if materialStale || !isProductionPlanKind(input.PlanKind) {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	plan, err := makePlan(ctx, input.OwnerID, input.Language, input.Now)
	if err != nil {
		return CardDecision{}, err
	}
	entry, entryFound := activeStudyDayPlanEntry(plan, progress, input.PlanKind)
	if !entryFound {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	eligibility, err := cardProductionEligibility(ctx, store, input, progress)
	if err != nil {
		return CardDecision{}, err
	}
	if !domain.StudyProductionEligible(progress, eligibility) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	production, productionFound, err := findCardProduction(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if cardProductionRepsDiffer(input.ProductionReps, production, productionFound) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	memory, productionProgress := cardProductionResult(input, production, productionFound)
	return CardDecision{
		Outcome: CardAdmitted, Progress: progress, Plan: plan, Entry: &entry,
		ProductionMemory: memory, ProductionProgress: productionProgress,
	}, nil
}

// admitRecognitionDiscard applies the recognition Discard's rules in the order
// the handler always read them: answerability, plan, a fresh read for the
// offered Discard control, then the same-word material and rep rule.
func admitRecognitionDiscard(ctx context.Context, store CardStore, makePlan PlanMaker, input CardInput) (CardDecision, error) {
	progress, found, err := findCardProgress(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if !found {
		return CardDecision{Outcome: CardUnknown}, nil
	}
	if !domain.StudyCardAnswerable(progress, input.Now) {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	plan, err := makePlan(ctx, input.OwnerID, input.Language, input.Now)
	if err != nil {
		return CardDecision{}, err
	}
	target := decideCardPlan(input, progress, plan)
	if target.Outcome != CardAdmitted {
		return target, nil
	}
	// The handler re-read the word after planning to check the card still
	// offers Discard; an answer found the card gone or no longer offering it.
	progress, found, err = findCardProgress(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if !found || !domain.StudyCardOffersDiscard(progress) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	materialStale, err := cardMaterialFacts(ctx, store, input.OwnerID, progress, input.MaterialID)
	if err != nil {
		return CardDecision{}, err
	}
	if materialStale ||
		domain.StudyCardStale(progress, input.StudyReps, input.MaterialID,
			domain.StudyCardMaterialSameWordAfterRefresh, true, false) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	return CardDecision{Outcome: CardAdmitted, Progress: progress, Plan: plan, Entry: target.Entry}, nil
}

// admitProductionDiscard applies the Production Discard's rules: progress,
// plan-kind validation, same-word material/offers, eligibility, plan made if
// needed, the Production rep count shown, then the stored Production progress
// for the admitted result. A supplied Production rep count that differs is
// stale on either side of 05:00; a form without one (a pre-upgrade page) is not
// checked and keeps the same-day plan rule. An unknown card outranks plan-kind
// validation; after the Study day changes no active entry is required.
func admitProductionDiscard(ctx context.Context, store CardStore, makePlan PlanMaker, input CardInput) (CardDecision, error) {
	progress, found, err := findCardProgress(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if !found {
		return CardDecision{Outcome: CardUnknown}, nil
	}
	if !isProductionPlanKind(input.PlanKind) {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	materialStale, err := cardMaterialFacts(ctx, store, input.OwnerID, progress, input.MaterialID)
	if err != nil {
		return CardDecision{}, err
	}
	if materialStale ||
		domain.StudyCardStale(progress, input.StudyReps, input.MaterialID,
			domain.StudyCardMaterialSameWordAfterRefresh, true, false) ||
		!domain.StudyCardOffersDiscard(progress) {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	eligibility, err := cardProductionEligibility(ctx, store, input, progress)
	if err != nil {
		return CardDecision{}, err
	}
	if !domain.StudyProductionEligible(progress, eligibility) {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	plan, err := makePlan(ctx, input.OwnerID, input.Language, input.Now)
	if err != nil {
		return CardDecision{}, err
	}
	entry, entryFound := activeStudyDayPlanEntry(plan, progress, input.PlanKind)
	changedDay := productionDiscardDayChanged(input)
	if !entryFound && !changedDay {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	production, productionFound, err := findCardProduction(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if productionDiscardRepsStale(input, production, productionFound) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	memory, productionProgress := cardProductionResult(input, production, productionFound)
	decision := CardDecision{
		Outcome: CardAdmitted, Progress: progress, Plan: plan,
		ProductionMemory: memory, ProductionProgress: productionProgress,
	}
	if entryFound {
		decision.Entry = &entry
	}
	return decision, nil
}

// admitRecognitionReport applies the recognition report's rules in the order
// the handler always read them: answerability, plan, then the exact material
// and rep rule.
func admitRecognitionReport(ctx context.Context, store CardStore, makePlan PlanMaker, input CardInput) (CardDecision, error) {
	progress, found, err := findCardProgress(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if !found {
		return CardDecision{Outcome: CardUnknown}, nil
	}
	if !domain.StudyCardAnswerable(progress, input.Now) {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	plan, err := makePlan(ctx, input.OwnerID, input.Language, input.Now)
	if err != nil {
		return CardDecision{}, err
	}
	target := decideCardPlan(input, progress, plan)
	if target.Outcome != CardAdmitted {
		return target, nil
	}
	if domain.StudyCardStale(progress, input.StudyReps, input.MaterialID,
		domain.StudyCardMaterialExact, false, false) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	return CardDecision{Outcome: CardAdmitted, Progress: progress, Plan: plan, Entry: target.Entry}, nil
}

// admitProductionReport applies the Production report's rules in the order the
// handler always read them: Study reps, material and offers; Production reps;
// eligibility; then the day's plan made if needed, with its active entry of the
// card's kind. After the Study day changes, a card with no active entry is
// admitted without one.
func admitProductionReport(ctx context.Context, store CardStore, makePlan PlanMaker, input CardInput) (CardDecision, error) {
	progress, found, err := findCardProgress(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if !found {
		return CardDecision{Outcome: CardUnknown}, nil
	}
	if domain.StudyCardStale(progress, input.StudyReps, input.MaterialID,
		domain.StudyCardMaterialExact, false, false) ||
		!domain.StudyCardOffersDiscard(progress) {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	production, productionFound, err := findCardProduction(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if cardProductionRepsDiffer(input.ProductionReps, production, productionFound) {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	eligibility, err := cardProductionEligibility(ctx, store, input, progress)
	if err != nil {
		return CardDecision{}, err
	}
	if !domain.StudyProductionEligible(progress, eligibility) || !isProductionPlanKind(input.PlanKind) {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	plan, err := makePlan(ctx, input.OwnerID, input.Language, input.Now)
	if err != nil {
		return CardDecision{}, err
	}
	if !domain.SameStudyLanguage(plan.Language, progress.Language) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	entry, entryFound := activeStudyDayPlanEntry(plan, progress, input.PlanKind)
	if !entryFound && !domain.StudyDayShownBefore(input.StudyDayShown, input.Now) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	memory, productionProgress := cardProductionResult(input, production, productionFound)
	decision := CardDecision{
		Outcome: CardAdmitted, Progress: progress, Plan: plan,
		ProductionMemory: memory, ProductionProgress: productionProgress,
	}
	if entryFound {
		decision.Entry = &entry
	}
	return decision, nil
}

// admitMarkKnown applies Mark as known's rules to a recognition card: the
// same-word-after-refresh material rule, answerable now, unheld and not an
// Idiom, then the recognition plan rule. On the same Study day the entry must
// also have been shown; once the Study day has changed the mark is admitted
// with or without an entry and does not require it was shown. The Study
// frequency floor is not checked.
func admitMarkKnown(ctx context.Context, store CardStore, makePlan PlanMaker, input CardInput) (CardDecision, error) {
	progress, found, err := findCardProgress(ctx, store, input)
	if err != nil {
		return CardDecision{}, err
	}
	if !found {
		return CardDecision{Outcome: CardUnknown}, nil
	}
	materialStale, err := cardMaterialFacts(ctx, store, input.OwnerID, progress, input.MaterialID)
	if err != nil {
		return CardDecision{}, err
	}
	if materialStale ||
		domain.StudyCardStale(progress, input.StudyReps, input.MaterialID,
			domain.StudyCardMaterialSameWordAfterRefresh, true, false) ||
		!domain.StudyCardAnswerable(progress, input.Now) ||
		progress.Held || progress.IsIdiom() {
		return CardDecision{Outcome: CardStale, Progress: progress}, nil
	}
	plan, err := makePlan(ctx, input.OwnerID, input.Language, input.Now)
	if err != nil {
		return CardDecision{}, err
	}
	target := decideCardPlan(input, progress, plan)
	changedDay := domain.StudyDayShownBefore(input.StudyDayShown, input.Now)
	if target.Outcome != CardAdmitted || (!changedDay && (target.Entry == nil || target.Entry.ShownAt.IsZero())) {
		return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}, nil
	}
	target.Progress = progress
	return target, nil
}

// cardAboveFloor drops every not-yet-introduced word below the Study frequency
// floor from the language's progress list, as the Today card did: one forms
// read for all those words together. A nil table or no progress reads nothing;
// a language with no frequency data keeps every word.
func cardAboveFloor(ctx context.Context, store CardStore, input CardInput, progress []domain.StudyProgress) ([]domain.StudyProgress, error) {
	table := store.StudyFrequencyTable(input.Language)
	if table == nil || len(progress) == 0 {
		return progress, nil
	}
	identities := make([]domain.StudyItem, 0, len(progress))
	for _, item := range progress {
		if domain.StudyNotYetIntroduced(item) {
			identities = append(identities, item.StudyItem)
		}
	}
	if len(identities) == 0 {
		return progress, nil
	}
	forms, err := store.ListStudyFrequencyForms(ctx, input.OwnerID, input.Language, identities)
	if err != nil {
		return nil, err
	}
	dropped := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		if domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
			dropped[identity] = true
		}
	}
	if len(dropped) == 0 {
		return progress, nil
	}
	kept := make([]domain.StudyProgress, 0, len(progress)-len(dropped))
	for _, item := range progress {
		if dropped[item.StudyItem] {
			continue
		}
		kept = append(kept, item)
	}
	return kept, nil
}

// cardMaterialFacts reads the same-word material fact only when it can change
// the material result, then applies the shared material rule with the word's
// replacement state. Actions that accept a refreshed sentence share it.
func cardMaterialFacts(ctx context.Context, store CardStore, owner string, progress domain.StudyProgress, materialID string) (bool, error) {
	sameWord := false
	if cardReadsSameWordMaterial(progress, materialID) {
		var err error
		sameWord, err = cardMaterialNamesWord(ctx, store, owner, progress, materialID)
		if err != nil {
			return false, err
		}
	}
	return domain.StudyMaterialStale(progress, materialID,
		domain.StudyCardMaterialSameWordAfterRefresh, sameWord, progress.Reintroducing), nil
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

// cardProductionResult is an admitted Production card's scheduling memory and
// stored Production progress: the stored ones, or a new memory for a first
// attempt and no stored progress.
func cardProductionResult(input CardInput, production domain.ProductionProgress, found bool) (domain.StudyMemory, *domain.ProductionProgress) {
	if found {
		stored := production
		return production.Memory, &stored
	}
	return domain.NewProductionMemory(input.Now), nil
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

// productionDiscardDayChanged reports whether a Production Discard acts on a
// later Study day than the form was shown on. A form without a Production rep
// count is a pre-upgrade page and keeps the same-day rule whatever its Study
// day says.
func productionDiscardDayChanged(input CardInput) bool {
	return !input.ProductionRepsMissing && domain.StudyDayShownBefore(input.StudyDayShown, input.Now)
}

// productionDiscardRepsStale reports whether a Production Discard's supplied
// Production rep count is checked and differs from the stored progress. A form
// without a count is not checked.
func productionDiscardRepsStale(input CardInput, production domain.ProductionProgress, found bool) bool {
	return !input.ProductionRepsMissing && cardProductionRepsDiffer(input.ProductionReps, production, found)
}

// cardProductionRepsDiffer reports whether the supplied Production rep count
// differs from the stored Production progress, or is non-zero for a first
// attempt with none.
func cardProductionRepsDiffer(expected int64, production domain.ProductionProgress, found bool) bool {
	if found {
		return production.Memory.Reps != expected
	}
	return expected != 0
}

// findCardProgress finds the card's Study progress for the learner and
// language, or reports it absent.
func findCardProgress(ctx context.Context, store CardStore, input CardInput) (domain.StudyProgress, bool, error) {
	all, err := store.ListStudyProgress(ctx, input.OwnerID, input.Language)
	if err != nil {
		return domain.StudyProgress{}, false, err
	}
	progress, found := findProgress(all, input.ProgressID)
	return progress, found, nil
}

// findProgress finds the word with the ID in a progress list.
func findProgress(all []domain.StudyProgress, id string) (domain.StudyProgress, bool) {
	for _, progress := range all {
		if progress.ID == id {
			return progress, true
		}
	}
	return domain.StudyProgress{}, false
}

// isProductionPlanKind reports whether kind is one of the day plan's Production
// entry kinds.
func isProductionPlanKind(kind domain.StudyDayPlanItemKind) bool {
	return kind == domain.StudyDayPlanProductionReview || kind == domain.StudyDayPlanFirstProduction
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

// decideCardPlan applies the recognition card plan rule to the made plan. After
// the Study day changes a card action other than a grade needs no active entry;
// plan-kind validation and the old batch-introduction refusal still apply.
func decideCardPlan(input CardInput, progress domain.StudyProgress, plan domain.StudyDayPlan) CardDecision {
	if input.PlanKind != "" {
		if input.PlanKind != domain.StudyDayPlanReview && input.PlanKind != domain.StudyDayPlanNewWord {
			return CardDecision{Outcome: CardStale, Progress: progress, Plan: plan}
		}
		if entry, found := activeStudyDayPlanEntry(plan, progress, input.PlanKind); found {
			return CardDecision{Outcome: CardAdmitted, Progress: progress, Plan: plan, Entry: &entry}
		}
		if input.Action != CardActionGrade && domain.StudyDayShownBefore(input.StudyDayShown, input.Now) {
			return CardDecision{Outcome: CardAdmitted, Progress: progress, Plan: plan}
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
