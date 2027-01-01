package studyrules

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errCardAdmission = errors.New("store failed")

// cardAdmissionStore is the facts one admission reads, over fixed answers. It
// embeds the interface, so a read the test does not configure panics instead
// of returning a zero value.
type cardAdmissionStore struct {
	CardStore
	progress         []domain.StudyProgress
	progressSequence [][]domain.StudyProgress
	progressCalls    int
	materials        map[string]domain.StudyMaterial
	table            domain.StudyFrequencyTable
	forms            map[domain.StudyItem][]string
	production       []domain.ProductionProgress
	choices          map[domain.StudyItem]domain.StudyProductionChoice

	progressErr, formsErr, materialErr, productionErr, choicesErr error
}

func (s *cardAdmissionStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	if s.progressErr != nil {
		return nil, s.progressErr
	}
	if s.progressSequence != nil {
		index := s.progressCalls
		if index >= len(s.progressSequence) {
			index = len(s.progressSequence) - 1
		}
		s.progressCalls++
		return s.progressSequence[index], nil
	}
	return s.progress, nil
}

func (s *cardAdmissionStore) GetStudyMaterial(_ context.Context, _, id string) (domain.StudyMaterial, error) {
	if s.materialErr != nil {
		return domain.StudyMaterial{}, s.materialErr
	}
	material, ok := s.materials[id]
	if !ok {
		return domain.StudyMaterial{}, domain.ErrNotFound
	}
	return material, nil
}

func (s *cardAdmissionStore) StudyFrequencyTable(string) domain.StudyFrequencyTable {
	return s.table
}

func (s *cardAdmissionStore) ListStudyFrequencyForms(context.Context, string, string, []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	return s.forms, s.formsErr
}

func (s *cardAdmissionStore) ListStudyProduction(context.Context, string, string) ([]domain.ProductionProgress, error) {
	return s.production, s.productionErr
}

func (s *cardAdmissionStore) ListStudyProductionChoices(context.Context, string, string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	return s.choices, s.choicesErr
}

// cardPlanMaker answers admission's plan make/read with a fixed plan or
// failure.
type cardPlanMaker struct {
	plan domain.StudyDayPlan
	err  error
}

func (m cardPlanMaker) make(context.Context, string, string, time.Time) (domain.StudyDayPlan, error) {
	return m.plan, m.err
}

// TestAdmitCard holds card admission's decision for a recognition grade: the
// Unknown, Stale and Plan rules, and an error for every failing store read or
// plan maker.
func TestAdmitCard(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	yesterday := "2026-11-24"
	sameDay := domain.StudyDay(now)
	tomorrow := "2026-11-26"
	malformedDay := "2026-11-xx"
	identity := domain.WordItem("de", "haus", domain.UPOS("NOUN"), "")
	otherIdentity := domain.WordItem("de", "buch", domain.UPOS("NOUN"), "")

	baseProgress := domain.StudyProgress{
		ID: "progress", OwnerID: "owner", StudyItem: identity, MaterialID: "current",
		Memory: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(-time.Hour),
			Reps: 2, LastReview: now.Add(-24 * time.Hour),
		},
	}
	otherProgress := baseProgress
	otherProgress.ID = "other-progress"
	withdrawn := baseProgress
	withdrawn.Withdrawn = true
	future := baseProgress
	future.Memory.Due = now.Add(48 * time.Hour)
	corrected := baseProgress
	corrected.CorrectedAt = now.Add(-12 * time.Hour)
	reintroducing := baseProgress
	reintroducing.Reintroducing = true
	newProgress := baseProgress
	newProgress.Memory = domain.StudyMemory{State: domain.StudyStateNew, Due: now}
	learningProgress := baseProgress
	learningProgress.Memory = domain.StudyMemory{
		State: domain.StudyStateLearning, Due: now.Add(-time.Hour),
		LastReview: now.Add(-time.Hour),
	}

	planItem := func(id string, kind domain.StudyDayPlanItemKind, item domain.StudyItem) domain.StudyDayPlanItem {
		return domain.StudyDayPlanItem{ID: id, PlanID: "plan", Kind: kind, Item: item}
	}
	planWith := func(items ...domain.StudyDayPlanItem) domain.StudyDayPlan {
		return domain.StudyDayPlan{ID: "plan", OwnerID: "owner", Language: "de", StudyDay: domain.StudyDay(now), Items: items}
	}
	reviewEntry := planItem("review-entry", domain.StudyDayPlanReview, identity)
	newWordEntry := planItem("new-entry", domain.StudyDayPlanNewWord, identity)
	reviewPlan := planWith(reviewEntry)
	newWordPlan := planWith(newWordEntry)
	completedReviewEntry := reviewEntry
	completedReviewEntry.CompletedAt = now
	removedReviewEntry := reviewEntry
	removedReviewEntry.RemovedAt = now

	byItemKind := identity
	byItemKind.ItemKind = domain.StudyItemIdiom
	byLemma := identity
	byLemma.CanonicalLemma = "buch"
	byUPOS := identity
	byUPOS.UPOS = "VERB"
	byDiscriminator := identity
	byDiscriminator.LexicalDiscriminator = "other"

	gradeInput := func() CardInput {
		return CardInput{
			OwnerID: "owner", Language: "de", Now: now,
			Action: CardActionGrade, CardType: domain.StudyCardRecognition,
			ProgressID: "progress", StudyReps: 2, MaterialID: "current",
			ContextKind: domain.ReviewContextIntroducing,
		}
	}

	matureProgress := baseProgress
	matureProgress.Memory.ScheduledDays = domain.MatureDays
	productionProgress := domain.ProductionProgress{
		ID: "production", OwnerID: "owner", ProgressID: "progress",
		Memory: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(-time.Hour),
			Reps: 5, LastReview: now.Add(-24 * time.Hour),
		},
	}
	futureMature := matureProgress
	futureMature.Memory.Due = now.Add(48 * time.Hour)
	heldMature := matureProgress
	heldMature.Held = true
	notMature := matureProgress
	notMature.Memory.ScheduledDays = domain.MatureDays - 1
	correctedMature := matureProgress
	correctedMature.CorrectedAt = now.Add(-12 * time.Hour)
	reintroducingMature := matureProgress
	reintroducingMature.Reintroducing = true
	includeChoices := map[domain.StudyItem]domain.StudyProductionChoice{identity: domain.StudyProductionInclude}
	excludeChoices := map[domain.StudyItem]domain.StudyProductionChoice{identity: domain.StudyProductionExclude}
	newProductionMemory := domain.NewProductionMemory(now)

	productionReviewEntry := planItem("production-review-entry", domain.StudyDayPlanProductionReview, identity)
	firstProductionEntry := planItem("first-production-entry", domain.StudyDayPlanFirstProduction, identity)
	productionReviewPlan := planWith(productionReviewEntry)
	firstProductionPlan := planWith(firstProductionEntry)

	productionInput := func() CardInput {
		return CardInput{
			OwnerID: "owner", Language: "de", Now: now,
			Action: CardActionGrade, CardType: domain.StudyCardProduction,
			ProgressID: "progress", ProductionReps: 0, MaterialID: "current",
			ContextKind: domain.ReviewContextIntroducing,
			PlanKind:    domain.StudyDayPlanFirstProduction,
		}
	}
	productionReportInput := func() CardInput {
		return CardInput{
			OwnerID: "owner", Language: "de", Now: now,
			Action: CardActionReport, CardType: domain.StudyCardProduction,
			ProgressID: "progress", StudyReps: 2, ProductionReps: 0, MaterialID: "current",
			ContextKind: domain.ReviewContextIntroducing,
			PlanKind:    domain.StudyDayPlanFirstProduction,
		}
	}
	productionReportOn := func(shown string) CardInput {
		in := productionReportInput()
		in.StudyDayShown = shown
		return in
	}
	wrongLanguagePlan := firstProductionPlan
	wrongLanguagePlan.Language = "fr"
	completedFirstProductionEntry := firstProductionEntry
	completedFirstProductionEntry.CompletedAt = now
	removedFirstProductionEntry := firstProductionEntry
	removedFirstProductionEntry.RemovedAt = now
	otherWordProductionEntry := planItem("first-production-entry", domain.StudyDayPlanFirstProduction, otherIdentity)
	upperLanguageMature := matureProgress
	upperLanguageMature.Language = "DE"
	upperLanguageIdentity := identity
	upperLanguageIdentity.Language = "DE"
	upperLanguageChoices := map[domain.StudyItem]domain.StudyProductionChoice{
		upperLanguageIdentity: domain.StudyProductionInclude,
	}

	recognitionDiscardInput := func() CardInput {
		return CardInput{
			OwnerID: "owner", Language: "de", Now: now,
			Action: CardActionDiscard, CardType: domain.StudyCardRecognition,
			ProgressID: "progress", StudyReps: 2, MaterialID: "current",
		}
	}
	recognitionDiscardOn := func(shown string) CardInput {
		in := recognitionDiscardInput()
		in.PlanKind = domain.StudyDayPlanReview
		in.StudyDayShown = shown
		return in
	}
	productionDiscardInput := func() CardInput {
		return CardInput{
			OwnerID: "owner", Language: "de", Now: now,
			Action: CardActionDiscard, CardType: domain.StudyCardProduction,
			ProgressID: "progress", StudyReps: 2, MaterialID: "current",
			PlanKind: domain.StudyDayPlanProductionReview,
		}
	}
	productionDiscardOn := func(shown string) CardInput {
		in := productionDiscardInput()
		in.StudyDayShown = shown
		return in
	}
	recognitionReportInput := func() CardInput {
		return CardInput{
			OwnerID: "owner", Language: "de", Now: now,
			Action: CardActionReport, CardType: domain.StudyCardRecognition,
			ProgressID: "progress", StudyReps: 2, MaterialID: "current",
			ContextKind: domain.ReviewContextIntroducing,
		}
	}
	recognitionReportOn := func(shown string) CardInput {
		in := recognitionReportInput()
		in.PlanKind = domain.StudyDayPlanReview
		in.StudyDayShown = shown
		return in
	}
	heldBase := baseProgress
	heldBase.Held = true
	markedKnownBase := baseProgress
	markedKnownBase.Held, markedKnownBase.RecognitionOnlyHold = true, true
	markedKnownMature := matureProgress
	markedKnownMature.Held, markedKnownMature.RecognitionOnlyHold = true, true
	withdrawnMature := matureProgress
	withdrawnMature.Withdrawn = true
	completedProductionReviewEntry := productionReviewEntry
	completedProductionReviewEntry.CompletedAt = now

	markKnownInput := func() CardInput {
		return CardInput{
			OwnerID: "owner", Language: "de", Now: now,
			Action: CardActionMarkKnown, CardType: domain.StudyCardRecognition,
			ProgressID: "progress", StudyReps: 2, MaterialID: "current",
			PlanKind: domain.StudyDayPlanReview,
		}
	}
	markKnownOn := func(shown string) CardInput {
		in := markKnownInput()
		in.StudyDayShown = shown
		return in
	}
	idiomProgress := baseProgress
	idiomProgress.ItemKind = domain.StudyItemIdiom
	shownReviewEntry := reviewEntry
	shownReviewEntry.ShownAt = now
	shownReviewPlan := planWith(shownReviewEntry)
	completedShownReviewEntry := shownReviewEntry
	completedShownReviewEntry.CompletedAt = now
	shownNewWordEntry := newWordEntry
	shownNewWordEntry.ShownAt = now
	shownNewWordPlan := planWith(shownNewWordEntry)
	shownOtherWordReviewEntry := reviewEntry
	shownOtherWordReviewEntry.Item = otherIdentity
	shownOtherWordReviewEntry.ShownAt = now

	tests := []struct {
		name                 string
		input                CardInput
		progress             []domain.StudyProgress
		production           []domain.ProductionProgress
		choices              map[domain.StudyItem]domain.StudyProductionChoice
		table                domain.StudyFrequencyTable
		forms                map[domain.StudyItem][]string
		progressErr          error
		formsErr             error
		materialErr          error
		productionErr        error
		choicesErr           error
		plan                 domain.StudyDayPlan
		planErr              error
		want                 CardOutcome
		wantProgress         string
		wantErr              bool
		wantEntry            string
		wantProductionMemory *domain.StudyMemory
		wantProduction       *domain.ProductionProgress
	}{
		{
			name: "a due review with no plan fields is admitted", input: gradeInput(),
			want: CardAdmitted,
		},
		{
			name:  "another card's progress in the list does not stand in",
			input: gradeInput(), progress: []domain.StudyProgress{otherProgress, baseProgress},
			want: CardAdmitted,
		},
		{
			name: "an unknown card is unknown", input: gradeInput(),
			progress: []domain.StudyProgress{}, want: CardUnknown,
		},
		{
			name: "another learner's or card's progress is unknown", input: gradeInput(),
			progress: []domain.StudyProgress{otherProgress}, want: CardUnknown,
		},
		{
			name:     "a new word below the floor is stale",
			input:    func() CardInput { in := gradeInput(); in.StudyReps = 0; return in }(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 1.0},
			want:     CardStale, wantProgress: "progress",
		},
		{
			name:     "a new word below the floor does not read material",
			input:    func() CardInput { in := gradeInput(); in.StudyReps = 0; in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 1.0}, materialErr: errCardAdmission,
			want: CardStale, wantProgress: "progress",
		},
		{
			name: "a new word above the floor is admitted on its new-word entry",
			input: func() CardInput {
				in := gradeInput()
				in.StudyReps = 0
				in.PlanKind = domain.StudyDayPlanNewWord
				return in
			}(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 5.0}, plan: newWordPlan,
			want: CardAdmitted, wantEntry: "new-entry",
		},
		{
			name: "a language with no frequency table keeps a new word without reading forms",
			input: func() CardInput {
				in := gradeInput()
				in.StudyReps = 0
				in.PlanKind = domain.StudyDayPlanNewWord
				return in
			}(),
			progress: []domain.StudyProgress{newProgress}, formsErr: errCardAdmission, plan: newWordPlan,
			want: CardAdmitted, wantEntry: "new-entry",
		},
		{
			name: "an empty frequency table keeps a new word",
			input: func() CardInput {
				in := gradeInput()
				in.StudyReps = 0
				in.PlanKind = domain.StudyDayPlanNewWord
				return in
			}(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{}, plan: newWordPlan,
			want: CardAdmitted, wantEntry: "new-entry",
		},
		{
			name: "an introduced word is not held to the floor", input: gradeInput(),
			progress: []domain.StudyProgress{baseProgress},
			table:    domain.StudyFrequencyTable{"haus": 1.0}, want: CardAdmitted,
		},
		{
			name: "the progress read failure is an error", input: gradeInput(),
			progressErr: errCardAdmission, wantErr: true,
		},
		{
			name:     "the floor forms read failure is an error",
			input:    func() CardInput { in := gradeInput(); in.StudyReps = 0; return in }(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 5.0}, formsErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "changed reps are stale",
			input: func() CardInput { in := gradeInput(); in.StudyReps = 3; return in }(),
			want:  CardStale,
		},
		{
			name: "a withdrawn card is stale", input: gradeInput(),
			progress: []domain.StudyProgress{withdrawn}, want: CardStale,
		},
		{
			name: "a card not answerable now is stale", input: gradeInput(),
			progress: []domain.StudyProgress{future}, want: CardStale,
		},
		{
			name: "the corrected card's current material is admitted", input: gradeInput(),
			progress: []domain.StudyProgress{corrected}, want: CardAdmitted,
		},
		{
			name:     "an earlier material a correction replaced is stale",
			input:    func() CardInput { in := gradeInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{corrected}, materialErr: errCardAdmission,
			want: CardStale,
		},
		{
			name:     "a reintroducing word's material is stale",
			input:    func() CardInput { in := gradeInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{reintroducing}, want: CardStale,
		},
		{
			name:     "a reintroducing word's other material is stale without reading it",
			input:    func() CardInput { in := gradeInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{reintroducing}, materialErr: errCardAdmission,
			want: CardStale,
		},
		{
			name:     "a reintroducing word with no shown material is stale",
			input:    func() CardInput { in := gradeInput(); in.MaterialID = ""; return in }(),
			progress: []domain.StudyProgress{reintroducing}, want: CardStale,
		},
		{
			name:     "an earlier material after a refresh is admitted",
			input:    func() CardInput { in := gradeInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, want: CardAdmitted,
		},
		{
			name:     "an unknown material is stale",
			input:    func() CardInput { in := gradeInput(); in.MaterialID = "missing"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, want: CardStale,
		},
		{
			name:     "another word's material is stale",
			input:    func() CardInput { in := gradeInput(); in.MaterialID = "other"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, want: CardStale,
		},
		{
			name:     "empty shown material is admitted without reading the store",
			input:    func() CardInput { in := gradeInput(); in.MaterialID = ""; return in }(),
			progress: []domain.StudyProgress{baseProgress}, materialErr: errCardAdmission,
			want: CardAdmitted,
		},
		{
			name:  "the current material is admitted without reading the store",
			input: gradeInput(), progress: []domain.StudyProgress{baseProgress},
			materialErr: errCardAdmission, want: CardAdmitted,
		},
		{
			name:     "a failed material read is an error",
			input:    func() CardInput { in := gradeInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, materialErr: errCardAdmission,
			wantErr: true,
		},
		{
			name:  "a plan kind other than review or new word is stale",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanProductionReview; return in }(),
			plan:  reviewPlan, want: CardStale,
		},
		{
			name:  "a named kind with no active matching entry is stale",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  newWordPlan, want: CardStale,
		},
		{
			name:  "a completed plan entry is stale",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(completedReviewEntry), want: CardStale,
		},
		{
			name:  "a removed plan entry is stale",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(removedReviewEntry), want: CardStale,
		},
		{
			name:  "a completed entry does not hide a later active entry",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(completedReviewEntry, reviewEntry),
			want:  CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "a plan entry for another word is stale",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(planItem("other", domain.StudyDayPlanReview, otherIdentity)), want: CardStale,
		},
		{
			name:  "a plan entry of another item kind is stale",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(planItem("idiom", domain.StudyDayPlanReview, byItemKind)), want: CardStale,
		},
		{
			name:  "a plan entry of another lemma is stale",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(planItem("lemma", domain.StudyDayPlanReview, byLemma)), want: CardStale,
		},
		{
			name:  "a plan entry of another part of speech is stale",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(planItem("upos", domain.StudyDayPlanReview, byUPOS)), want: CardStale,
		},
		{
			name:  "a plan entry of another lexical discriminator is stale",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(planItem("discriminator", domain.StudyDayPlanReview, byDiscriminator)), want: CardStale,
		},
		{
			name:  "a named review entry is admitted with its plan and entry",
			input: func() CardInput { in := gradeInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  reviewPlan, want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:     "with no kind a new word is stale",
			input:    func() CardInput { in := gradeInput(); in.StudyReps = 0; return in }(),
			progress: []domain.StudyProgress{newProgress}, plan: newWordPlan, want: CardStale,
		},
		{
			name:     "with no kind a learning word is stale",
			input:    func() CardInput { in := gradeInput(); in.StudyReps = 0; return in }(),
			progress: []domain.StudyProgress{learningProgress}, want: CardStale,
		},
		{
			name:  "with no kind a reviewed word answers its active review entry",
			input: gradeInput(), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "with no kind a reviewed word without a review entry is admitted without one",
			input: gradeInput(), plan: newWordPlan,
			want: CardAdmitted,
		},
		{
			name: "the plan maker failure is an error", input: gradeInput(),
			planErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production: an unknown card is unknown",
			input: productionInput(), progress: []domain.StudyProgress{}, want: CardUnknown,
		},
		{
			name: "production: a new word below the floor is stale, not unknown",
			input: func() CardInput {
				in := productionInput()
				in.StudyReps = 0
				return in
			}(),
			progress: []domain.StudyProgress{newProgress}, choices: includeChoices,
			table: domain.StudyFrequencyTable{"haus": 1.0}, want: CardStale,
		},
		{
			name:  "production: a first production with 0 reps is admitted",
			input: productionInput(), choices: includeChoices, plan: firstProductionPlan,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name: "production: a first production with other reps is stale",
			input: func() CardInput {
				in := productionInput()
				in.ProductionReps = 1
				return in
			}(),
			choices: includeChoices, plan: firstProductionPlan, want: CardStale,
		},
		{
			name: "production: compares Production reps, not Study reps",
			input: func() CardInput {
				in := productionInput()
				in.StudyReps = 2
				in.ProductionReps = 5
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			production: []domain.ProductionProgress{productionProgress},
			choices:    includeChoices, plan: productionReviewPlan,
			want: CardAdmitted, wantEntry: "production-review-entry",
			wantProductionMemory: &productionProgress.Memory,
			wantProduction:       &productionProgress,
		},
		{
			name: "production: form reps matching Study reps but not Production reps are stale",
			input: func() CardInput {
				in := productionInput()
				in.StudyReps = 2
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			production: []domain.ProductionProgress{productionProgress},
			choices:    includeChoices, plan: productionReviewPlan, want: CardStale,
		},
		{
			name:  "production: a not-due production card is not stale",
			input: productionInput(), progress: []domain.StudyProgress{futureMature},
			choices: includeChoices, plan: firstProductionPlan,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name: "production: a reintroducing word's material is stale",
			input: func() CardInput {
				in := productionInput()
				in.MaterialID = "earlier"
				return in
			}(),
			progress: []domain.StudyProgress{reintroducingMature},
			choices:  includeChoices, want: CardStale,
		},
		{
			name: "production: a reintroducing word with no shown material is stale",
			input: func() CardInput {
				in := productionInput()
				in.MaterialID = ""
				return in
			}(),
			progress: []domain.StudyProgress{reintroducingMature},
			choices:  includeChoices, want: CardStale,
		},
		{
			name: "production: an earlier material a correction replaced is stale",
			input: func() CardInput {
				in := productionInput()
				in.MaterialID = "earlier"
				return in
			}(),
			progress: []domain.StudyProgress{correctedMature},
			choices:  includeChoices, materialErr: errCardAdmission, want: CardStale,
		},
		{
			name: "production: an earlier material after a refresh is admitted",
			input: func() CardInput {
				in := productionInput()
				in.MaterialID = "earlier"
				return in
			}(),
			choices: includeChoices, plan: firstProductionPlan,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name: "production: an unknown material is stale",
			input: func() CardInput {
				in := productionInput()
				in.MaterialID = "missing"
				return in
			}(),
			choices: includeChoices, want: CardStale,
		},
		{
			name: "production: another word's material is stale",
			input: func() CardInput {
				in := productionInput()
				in.MaterialID = "other"
				return in
			}(),
			choices: includeChoices, want: CardStale,
		},
		{
			name: "production: empty shown material is admitted without reading it",
			input: func() CardInput {
				in := productionInput()
				in.MaterialID = ""
				return in
			}(),
			choices: includeChoices, materialErr: errCardAdmission, plan: firstProductionPlan,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name:  "production: the current material is admitted without reading it",
			input: productionInput(), choices: includeChoices, materialErr: errCardAdmission,
			plan: firstProductionPlan, want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name: "production: a failed material read is an error",
			input: func() CardInput {
				in := productionInput()
				in.MaterialID = "earlier"
				return in
			}(),
			choices: includeChoices, materialErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production: an included choice is admitted over frequency",
			input: productionInput(), choices: includeChoices,
			table: domain.StudyFrequencyTable{"haus": 5.0}, plan: firstProductionPlan,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name:  "production: an excluded word with a matching plan entry is stale",
			input: productionInput(), choices: excludeChoices,
			table: domain.StudyFrequencyTable{"haus": 4.2}, plan: firstProductionPlan, want: CardStale,
		},
		{
			name:  "production: no choice with frequency in the Production band is admitted",
			input: productionInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table: domain.StudyFrequencyTable{"haus": 4.2}, plan: firstProductionPlan,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name:  "production: no choice with frequency outside the Production band is stale",
			input: productionInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table: domain.StudyFrequencyTable{"haus": 5.0}, want: CardStale,
		},
		{
			name:  "production: no choice and no frequency data is stale",
			input: productionInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			want: CardStale,
		},
		{
			name:  "production: a word not yet Mature is stale",
			input: productionInput(), progress: []domain.StudyProgress{notMature},
			choices: includeChoices, want: CardStale,
		},
		{
			name:  "production: a held word is stale",
			input: productionInput(), progress: []domain.StudyProgress{heldMature},
			choices: includeChoices, want: CardStale,
		},
		{
			name:  "production: the production progress read failure is an error",
			input: productionInput(), choices: includeChoices, plan: firstProductionPlan,
			productionErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production: the production choices read failure is an error",
			input: productionInput(), choicesErr: errCardAdmission, plan: firstProductionPlan, wantErr: true,
		},
		{
			name:  "production: the production frequency forms read failure is an error",
			input: productionInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table: domain.StudyFrequencyTable{"haus": 4.2}, formsErr: errCardAdmission, plan: firstProductionPlan, wantErr: true,
		},
		{
			name:  "production: the plan maker failure is an error",
			input: productionInput(), choices: includeChoices,
			planErr: errCardAdmission, wantErr: true,
		},
		{
			name: "production: a missing plan kind is stale before making the plan",
			input: func() CardInput {
				in := productionInput()
				in.PlanKind = ""
				return in
			}(),
			choices: includeChoices, planErr: errCardAdmission, want: CardStale,
		},
		{
			name: "production: a non-Production plan kind is stale before making the plan",
			input: func() CardInput {
				in := productionInput()
				in.PlanKind = domain.StudyDayPlanReview
				return in
			}(),
			choices: includeChoices, planErr: errCardAdmission, want: CardStale,
		},
		{
			name: "production: a Production kind with no active matching entry is stale",
			input: func() CardInput {
				in := productionInput()
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			choices: includeChoices, plan: firstProductionPlan, want: CardStale,
		},
		{
			name:  "recognition discard: a due review with no plan fields answers its review entry",
			input: recognitionDiscardInput(), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition discard: a reviewed word without a review entry is admitted without one",
			input: recognitionDiscardInput(), plan: newWordPlan,
			want: CardAdmitted,
		},
		{
			name:  "recognition discard: an unknown card is unknown",
			input: recognitionDiscardInput(), progress: []domain.StudyProgress{},
			want: CardUnknown,
		},
		{
			name:  "recognition discard: changed reps are stale after making the plan",
			input: func() CardInput { in := recognitionDiscardInput(); in.StudyReps = 3; return in }(),
			plan:  reviewPlan, want: CardStale,
		},
		{
			name:  "recognition discard: a withdrawn card is stale",
			input: recognitionDiscardInput(), progress: []domain.StudyProgress{withdrawn},
			want: CardStale,
		},
		{
			name:  "recognition discard: a card not answerable now is stale",
			input: recognitionDiscardInput(), progress: []domain.StudyProgress{future},
			want: CardStale,
		},
		{
			name:     "recognition discard: an earlier material after a refresh is admitted",
			input:    func() CardInput { in := recognitionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:     "recognition discard: an earlier material a correction replaced is stale",
			input:    func() CardInput { in := recognitionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{corrected}, materialErr: errCardAdmission,
			plan: reviewPlan, want: CardStale,
		},
		{
			name:     "recognition discard: a reintroducing word's material is stale",
			input:    func() CardInput { in := recognitionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{reintroducing}, plan: reviewPlan, want: CardStale,
		},
		{
			name:     "recognition discard: a reintroducing word's other material is stale without reading it",
			input:    func() CardInput { in := recognitionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{reintroducing}, materialErr: errCardAdmission,
			plan: reviewPlan, want: CardStale,
		},
		{
			name:     "recognition discard: a reintroducing word with no shown material is stale",
			input:    func() CardInput { in := recognitionDiscardInput(); in.MaterialID = ""; return in }(),
			progress: []domain.StudyProgress{reintroducing}, plan: reviewPlan, want: CardStale,
		},
		{
			name:     "recognition discard: an unknown material is stale",
			input:    func() CardInput { in := recognitionDiscardInput(); in.MaterialID = "missing"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, plan: reviewPlan, want: CardStale,
		},
		{
			name:     "recognition discard: another word's material is stale",
			input:    func() CardInput { in := recognitionDiscardInput(); in.MaterialID = "other"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, plan: reviewPlan, want: CardStale,
		},
		{
			name:     "recognition discard: a failed material read is an error",
			input:    func() CardInput { in := recognitionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, materialErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "recognition discard: the current material is admitted without reading the store",
			input: recognitionDiscardInput(), progress: []domain.StudyProgress{baseProgress}, materialErr: errCardAdmission,
			plan: reviewPlan, want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:     "recognition discard: empty shown material is admitted without reading the store",
			input:    func() CardInput { in := recognitionDiscardInput(); in.MaterialID = ""; return in }(),
			progress: []domain.StudyProgress{baseProgress}, materialErr: errCardAdmission, plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition discard: a word held by a report or discard is stale",
			input: recognitionDiscardInput(), progress: []domain.StudyProgress{heldBase},
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "recognition discard: a Marked known word offers Discard but is not answerable",
			input: recognitionDiscardInput(), progress: []domain.StudyProgress{markedKnownBase},
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name: "recognition discard: a new word below the floor is admitted without reading forms",
			input: func() CardInput {
				in := recognitionDiscardInput()
				in.StudyReps = 0
				in.PlanKind = domain.StudyDayPlanNewWord
				return in
			}(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 1.0}, formsErr: errCardAdmission, plan: newWordPlan,
			want: CardAdmitted, wantEntry: "new-entry",
		},
		{
			name: "recognition discard: a plan kind other than review or new word is stale",
			input: func() CardInput {
				in := recognitionDiscardInput()
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			plan: reviewPlan, want: CardStale,
		},
		{
			name:  "recognition discard: a named kind with no active matching entry is stale",
			input: func() CardInput { in := recognitionDiscardInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  newWordPlan, want: CardStale,
		},
		{
			name:  "recognition discard: a completed plan entry is stale",
			input: func() CardInput { in := recognitionDiscardInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(completedReviewEntry), want: CardStale,
		},
		{
			name:  "recognition discard: a plan entry for another word is stale",
			input: func() CardInput { in := recognitionDiscardInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(planItem("other", domain.StudyDayPlanReview, otherIdentity)), want: CardStale,
		},
		{
			name:  "recognition discard: a named review entry is admitted with its entry",
			input: func() CardInput { in := recognitionDiscardInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  reviewPlan, want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:     "recognition discard: with no kind a new word is stale",
			input:    func() CardInput { in := recognitionDiscardInput(); in.StudyReps = 0; return in }(),
			progress: []domain.StudyProgress{newProgress}, plan: newWordPlan, want: CardStale,
		},
		{
			name:     "recognition discard: with no kind a learning word is stale",
			input:    func() CardInput { in := recognitionDiscardInput(); in.StudyReps = 0; return in }(),
			progress: []domain.StudyProgress{learningProgress}, want: CardStale,
		},
		{
			name:  "recognition discard: the plan maker failure is an error",
			input: recognitionDiscardInput(), planErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "recognition discard: changed day carries its active entry",
			input: recognitionDiscardOn(yesterday), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition discard: changed day without an entry is admitted without one",
			input: recognitionDiscardOn(yesterday), plan: newWordPlan,
			want: CardAdmitted,
		},
		{
			name:  "recognition discard: changed day without an entry and moved reps is stale",
			input: func() CardInput { in := recognitionDiscardOn(yesterday); in.StudyReps = 3; return in }(),
			plan:  newWordPlan, want: CardStale,
		},
		{
			name:  "recognition discard: same day carries its active entry",
			input: recognitionDiscardOn(sameDay), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition discard: same day without an entry is stale",
			input: recognitionDiscardOn(sameDay), plan: newWordPlan,
			want: CardStale,
		},
		{
			name:  "recognition discard: missing day carries its active entry",
			input: recognitionDiscardOn(""), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition discard: missing day without an entry is stale",
			input: recognitionDiscardOn(""), plan: newWordPlan,
			want: CardStale,
		},
		{
			name:  "recognition discard: malformed day carries its active entry",
			input: recognitionDiscardOn(malformedDay), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition discard: malformed day without an entry is stale",
			input: recognitionDiscardOn(malformedDay), plan: newWordPlan,
			want: CardStale,
		},
		{
			name:  "recognition discard: future day carries its active entry",
			input: recognitionDiscardOn(tomorrow), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition discard: future day without an entry is stale",
			input: recognitionDiscardOn(tomorrow), plan: newWordPlan,
			want: CardStale,
		},
		{
			name: "recognition discard: another card type's kind after the day changes is stale",
			input: func() CardInput {
				in := recognitionDiscardOn(yesterday)
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			plan: reviewPlan, want: CardStale,
		},
		{
			name: "recognition discard: no kind on a new word after the day changes is stale",
			input: func() CardInput {
				in := recognitionDiscardInput()
				in.StudyReps = 0
				in.StudyDayShown = yesterday
				return in
			}(),
			progress: []domain.StudyProgress{newProgress}, plan: newWordPlan, want: CardStale,
		},
		{
			name: "recognition grade: changed day without an entry is stale",
			input: func() CardInput {
				in := gradeInput()
				in.PlanKind = domain.StudyDayPlanReview
				in.StudyDayShown = yesterday
				return in
			}(),
			plan: newWordPlan, want: CardStale,
		},
		{
			name:  "recognition report: a due review with no plan fields answers its review entry",
			input: recognitionReportInput(), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition report: a reviewed word without a review entry is admitted without one",
			input: recognitionReportInput(), plan: newWordPlan,
			want: CardAdmitted,
		},
		{
			name:  "recognition report: an unknown card is unknown",
			input: recognitionReportInput(), progress: []domain.StudyProgress{},
			want: CardUnknown,
		},
		{
			name:  "recognition report: changed reps are stale after making the plan",
			input: func() CardInput { in := recognitionReportInput(); in.StudyReps = 3; return in }(),
			plan:  reviewPlan, want: CardStale,
		},
		{
			name:  "recognition report: a withdrawn card is stale",
			input: recognitionReportInput(), progress: []domain.StudyProgress{withdrawn},
			plan: reviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "recognition report: a card not answerable now is stale before making the plan",
			input: recognitionReportInput(), progress: []domain.StudyProgress{future},
			plan: reviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "recognition report: a wrong material is stale after making the plan without reading its word",
			input:    func() CardInput { in := recognitionReportInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, materialErr: errCardAdmission,
			plan: reviewPlan, want: CardStale,
		},
		{
			name:     "recognition report: empty shown material is admitted without reading the store",
			input:    func() CardInput { in := recognitionReportInput(); in.MaterialID = ""; return in }(),
			progress: []domain.StudyProgress{baseProgress}, materialErr: errCardAdmission, plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name: "recognition report: a new word below the floor is admitted without reading forms",
			input: func() CardInput {
				in := recognitionReportInput()
				in.StudyReps = 0
				in.PlanKind = domain.StudyDayPlanNewWord
				return in
			}(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 1.0}, formsErr: errCardAdmission, plan: newWordPlan,
			want: CardAdmitted, wantEntry: "new-entry",
		},
		{
			name: "recognition report: a plan kind other than review or new word is stale",
			input: func() CardInput {
				in := recognitionReportInput()
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			plan: reviewPlan, want: CardStale,
		},
		{
			name:  "recognition report: a named kind with no active matching entry is stale",
			input: func() CardInput { in := recognitionReportInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  newWordPlan, want: CardStale,
		},
		{
			name:  "recognition report: a completed plan entry is stale",
			input: func() CardInput { in := recognitionReportInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(completedReviewEntry), want: CardStale,
		},
		{
			name:  "recognition report: a removed plan entry is stale",
			input: func() CardInput { in := recognitionReportInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(removedReviewEntry), want: CardStale,
		},
		{
			name:  "recognition report: a plan entry for another word is stale",
			input: func() CardInput { in := recognitionReportInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  planWith(planItem("other", domain.StudyDayPlanReview, otherIdentity)), want: CardStale,
		},
		{
			name:  "recognition report: a named review entry is admitted with its entry",
			input: func() CardInput { in := recognitionReportInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			plan:  reviewPlan, want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:     "recognition report: with no kind a new word is stale",
			input:    func() CardInput { in := recognitionReportInput(); in.StudyReps = 0; return in }(),
			progress: []domain.StudyProgress{newProgress}, plan: newWordPlan, want: CardStale,
		},
		{
			name:     "recognition report: with no kind a learning word is stale",
			input:    func() CardInput { in := recognitionReportInput(); in.StudyReps = 0; return in }(),
			progress: []domain.StudyProgress{learningProgress}, want: CardStale,
		},
		{
			name:  "recognition report: the progress read failure is an error",
			input: recognitionReportInput(), progressErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "recognition report: the plan maker failure is an error",
			input: recognitionReportInput(), planErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "recognition report: changed day carries its active entry",
			input: recognitionReportOn(yesterday), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition report: changed day without an entry is admitted without one",
			input: recognitionReportOn(yesterday), plan: newWordPlan,
			want: CardAdmitted,
		},
		{
			name:  "recognition report: changed day without an entry and moved reps is stale",
			input: func() CardInput { in := recognitionReportOn(yesterday); in.StudyReps = 3; return in }(),
			plan:  newWordPlan, want: CardStale,
		},
		{
			name:  "recognition report: same day carries its active entry",
			input: recognitionReportOn(sameDay), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "recognition report: same day without an entry is stale",
			input: recognitionReportOn(sameDay), plan: newWordPlan,
			want: CardStale,
		},
		{
			name: "recognition report: changed day keeps the exact material rule",
			input: func() CardInput {
				in := recognitionReportOn(yesterday)
				in.MaterialID = "earlier"
				return in
			}(),
			progress: []domain.StudyProgress{baseProgress}, plan: reviewPlan, want: CardStale,
		},
		{
			name: "recognition report: another card type's kind after the day changes is stale",
			input: func() CardInput {
				in := recognitionReportOn(yesterday)
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			plan: reviewPlan, want: CardStale,
		},
		{
			name: "recognition report: no kind on a new word after the day changes is stale",
			input: func() CardInput {
				in := recognitionReportInput()
				in.StudyReps = 0
				in.StudyDayShown = yesterday
				return in
			}(),
			progress: []domain.StudyProgress{newProgress}, plan: newWordPlan, want: CardStale,
		},
		{
			name:  "production discard: an eligible word with a Production entry is admitted",
			input: productionDiscardInput(), choices: includeChoices,
			plan: productionReviewPlan, want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name: "production discard: a first-production kind with its active entry is admitted",
			input: func() CardInput {
				in := productionDiscardInput()
				in.PlanKind = domain.StudyDayPlanFirstProduction
				return in
			}(),
			choices: includeChoices,
			plan:    firstProductionPlan, want: CardAdmitted, wantEntry: "first-production-entry",
		},
		{
			name:  "production discard: an unknown card is unknown",
			input: productionDiscardInput(), progress: []domain.StudyProgress{}, want: CardUnknown,
		},
		{
			name: "production discard: an unknown card with a missing plan kind is unknown",
			input: func() CardInput {
				in := productionDiscardInput()
				in.PlanKind = ""
				return in
			}(),
			progress: []domain.StudyProgress{}, want: CardUnknown,
		},
		{
			name: "production discard: an unknown card with a non-Production plan kind is unknown",
			input: func() CardInput {
				in := productionDiscardInput()
				in.PlanKind = domain.StudyDayPlanReview
				return in
			}(),
			progress: []domain.StudyProgress{}, want: CardUnknown,
		},
		{
			name:    "production discard: changed Study reps are stale",
			input:   func() CardInput { in := productionDiscardInput(); in.StudyReps = 3; return in }(),
			choices: includeChoices, planErr: errCardAdmission, want: CardStale,
		},
		{
			name: "production discard: a matching Production rep count is admitted",
			input: func() CardInput {
				in := productionDiscardInput()
				in.ProductionReps = 5
				return in
			}(),
			production: []domain.ProductionProgress{productionProgress},
			choices:    includeChoices, plan: productionReviewPlan,
			want: CardAdmitted, wantEntry: "production-review-entry",
			wantProduction: &productionProgress,
		},
		{
			name:  "production discard: changed Production reps are stale",
			input: productionDiscardInput(), production: []domain.ProductionProgress{productionProgress},
			choices: includeChoices, plan: productionReviewPlan, want: CardStale,
		},
		{
			name:  "production discard: changed Production reps after the day changes are stale",
			input: productionDiscardOn(yesterday), production: []domain.ProductionProgress{productionProgress},
			choices: includeChoices, plan: firstProductionPlan, want: CardStale,
		},
		{
			name: "production discard: a missing Production rep count is not checked",
			input: func() CardInput {
				in := productionDiscardInput()
				in.ProductionRepsMissing = true
				return in
			}(),
			production: []domain.ProductionProgress{productionProgress},
			choices:    includeChoices, plan: productionReviewPlan,
			want: CardAdmitted, wantEntry: "production-review-entry",
			wantProduction: &productionProgress,
		},
		{
			name:  "production discard: the admitted Production progress read failure is an error",
			input: productionDiscardInput(), productionErr: errCardAdmission,
			choices: includeChoices, plan: productionReviewPlan, wantErr: true,
		},
		{
			name:  "production discard: a withdrawn card is stale",
			input: productionDiscardInput(), progress: []domain.StudyProgress{withdrawnMature},
			choices: includeChoices, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "production discard: an earlier material after a refresh is admitted",
			input:    func() CardInput { in := productionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{matureProgress}, choices: includeChoices,
			plan: productionReviewPlan, want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:     "production discard: an earlier material a correction replaced is stale",
			input:    func() CardInput { in := productionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{correctedMature}, choices: includeChoices,
			materialErr: errCardAdmission, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "production discard: a reintroducing word's material is stale",
			input:    func() CardInput { in := productionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{reintroducingMature}, choices: includeChoices,
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "production discard: a reintroducing word's other material is stale without reading it",
			input:    func() CardInput { in := productionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{reintroducingMature}, choices: includeChoices,
			materialErr: errCardAdmission, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "production discard: a reintroducing word with no shown material is stale",
			input:    func() CardInput { in := productionDiscardInput(); in.MaterialID = ""; return in }(),
			progress: []domain.StudyProgress{reintroducingMature}, choices: includeChoices,
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "production discard: an unknown material is stale",
			input:    func() CardInput { in := productionDiscardInput(); in.MaterialID = "missing"; return in }(),
			progress: []domain.StudyProgress{matureProgress}, choices: includeChoices,
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "production discard: another word's material is stale",
			input:    func() CardInput { in := productionDiscardInput(); in.MaterialID = "other"; return in }(),
			progress: []domain.StudyProgress{matureProgress}, choices: includeChoices,
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "production discard: a failed material read is an error",
			input:    func() CardInput { in := productionDiscardInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{matureProgress}, choices: includeChoices,
			materialErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production discard: the current material is admitted without reading the store",
			input: productionDiscardInput(), progress: []domain.StudyProgress{matureProgress}, choices: includeChoices,
			materialErr: errCardAdmission, plan: productionReviewPlan,
			want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:     "production discard: empty shown material is admitted without reading the store",
			input:    func() CardInput { in := productionDiscardInput(); in.MaterialID = ""; return in }(),
			progress: []domain.StudyProgress{matureProgress}, choices: includeChoices,
			materialErr: errCardAdmission, plan: productionReviewPlan,
			want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:  "production discard: a held word is stale without reading eligibility",
			input: productionDiscardInput(), progress: []domain.StudyProgress{heldMature},
			choicesErr: errCardAdmission, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production discard: a Marked known word on a Production card is admitted",
			input: productionDiscardInput(), progress: []domain.StudyProgress{markedKnownMature},
			choices: includeChoices, plan: productionReviewPlan,
			want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:  "production discard: an excluded word is stale",
			input: productionDiscardInput(), choices: excludeChoices,
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production discard: a word not yet Mature is stale",
			input: productionDiscardInput(), progress: []domain.StudyProgress{notMature},
			choices: includeChoices, planErr: errCardAdmission, want: CardStale,
		},
		{
			name: "production discard: a new word below the floor is stale, not unknown",
			input: func() CardInput {
				in := productionDiscardInput()
				in.StudyReps = 0
				return in
			}(),
			progress: []domain.StudyProgress{newProgress}, choices: includeChoices,
			table: domain.StudyFrequencyTable{"haus": 1.0}, formsErr: errCardAdmission,
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production discard: a not-due card is admitted",
			input: productionDiscardInput(), progress: []domain.StudyProgress{futureMature},
			choices: includeChoices, plan: productionReviewPlan,
			want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:  "production discard: no choice with frequency in the Production band is admitted",
			input: productionDiscardInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table: domain.StudyFrequencyTable{"haus": 4.2}, plan: productionReviewPlan,
			want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:  "production discard: no choice with frequency outside the Production band is stale",
			input: productionDiscardInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table: domain.StudyFrequencyTable{"haus": 5.0}, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production discard: no choice and no frequency data is stale",
			input: productionDiscardInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name:    "production discard: a missing plan kind is stale before reading the plan",
			input:   func() CardInput { in := productionDiscardInput(); in.PlanKind = ""; return in }(),
			choices: includeChoices, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:    "production discard: a non-Production plan kind is stale before reading the plan",
			input:   func() CardInput { in := productionDiscardInput(); in.PlanKind = domain.StudyDayPlanReview; return in }(),
			choices: includeChoices, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production discard: a Production kind with no active matching entry is stale",
			input: productionDiscardInput(), choices: includeChoices,
			plan: firstProductionPlan, want: CardStale,
		},
		{
			name:  "production discard: a completed plan entry is stale",
			input: productionDiscardInput(), choices: includeChoices,
			plan: planWith(completedProductionReviewEntry), want: CardStale,
		},
		{
			name:  "production discard: a plan entry for another word is stale",
			input: productionDiscardInput(), choices: includeChoices,
			plan: planWith(planItem("other", domain.StudyDayPlanProductionReview, otherIdentity)), want: CardStale,
		},
		{
			name:  "production discard: changed day carries its active entry",
			input: productionDiscardOn(yesterday), choices: includeChoices,
			plan: productionReviewPlan, want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:  "production discard: changed day without an entry is admitted without one",
			input: productionDiscardOn(yesterday), choices: includeChoices,
			plan: firstProductionPlan, want: CardAdmitted,
		},
		{
			name:    "production discard: changed day without an entry and moved reps is stale",
			input:   func() CardInput { in := productionDiscardOn(yesterday); in.StudyReps = 3; return in }(),
			choices: includeChoices, plan: firstProductionPlan, want: CardStale,
		},
		{
			name:  "production discard: same day carries its active entry",
			input: productionDiscardOn(sameDay), choices: includeChoices,
			plan: productionReviewPlan, want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:  "production discard: same day without an entry is stale",
			input: productionDiscardOn(sameDay), choices: includeChoices,
			plan: firstProductionPlan, want: CardStale,
		},
		{
			name:  "production discard: missing day carries its active entry",
			input: productionDiscardOn(""), choices: includeChoices,
			plan: productionReviewPlan, want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:  "production discard: missing day without an entry is stale",
			input: productionDiscardOn(""), choices: includeChoices,
			plan: firstProductionPlan, want: CardStale,
		},
		{
			name:  "production discard: malformed day carries its active entry",
			input: productionDiscardOn(malformedDay), choices: includeChoices,
			plan: productionReviewPlan, want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:  "production discard: malformed day without an entry is stale",
			input: productionDiscardOn(malformedDay), choices: includeChoices,
			plan: firstProductionPlan, want: CardStale,
		},
		{
			name:  "production discard: future day carries its active entry",
			input: productionDiscardOn(tomorrow), choices: includeChoices,
			plan: productionReviewPlan, want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name:  "production discard: future day without an entry is stale",
			input: productionDiscardOn(tomorrow), choices: includeChoices,
			plan: firstProductionPlan, want: CardStale,
		},
		{
			name: "production discard: a missing Production rep count carries its active entry after the day changes",
			input: func() CardInput {
				in := productionDiscardOn(yesterday)
				in.ProductionRepsMissing = true
				return in
			}(),
			choices: includeChoices, plan: productionReviewPlan,
			want: CardAdmitted, wantEntry: "production-review-entry",
		},
		{
			name: "production discard: a missing Production rep count before a changed day is admitted without an entry",
			input: func() CardInput {
				in := productionDiscardOn(yesterday)
				in.ProductionRepsMissing = true
				return in
			}(),
			choices: includeChoices, plan: firstProductionPlan, want: CardAdmitted,
		},
		{
			name: "production discard: a pre-upgrade form with no Study day keeps the same-day rule",
			input: func() CardInput {
				in := productionDiscardInput()
				in.ProductionRepsMissing = true
				in.StudyDayShown = ""
				return in
			}(),
			choices: includeChoices, plan: firstProductionPlan, want: CardStale,
		},
		{
			name: "production discard: a missing plan kind after the day changes is stale",
			input:   func() CardInput { in := productionDiscardOn(yesterday); in.PlanKind = ""; return in }(),
			choices: includeChoices, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:    "production grade: changed day without an entry is stale",
			input:   func() CardInput { in := productionInput(); in.StudyDayShown = yesterday; return in }(),
			choices: includeChoices, plan: newWordPlan, want: CardStale,
		},
		{
			name:  "production discard: the progress read failure is an error",
			input: productionDiscardInput(), progressErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production discard: the choices read failure is an error",
			input: productionDiscardInput(), choicesErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production discard: the frequency forms read failure is an error",
			input: productionDiscardInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table: domain.StudyFrequencyTable{"haus": 4.2}, formsErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production discard: the plan maker failure is an error",
			input: productionDiscardInput(), choices: includeChoices,
			planErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production report: a matching Production entry is admitted",
			input: productionReportInput(), choices: includeChoices,
			plan: firstProductionPlan, materialErr: errCardAdmission,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name: "production report: a matching stored Production rep count is admitted",
			input: func() CardInput {
				in := productionReportInput()
				in.ProductionReps = 5
				return in
			}(),
			production: []domain.ProductionProgress{productionProgress}, choices: includeChoices,
			plan: firstProductionPlan, want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &productionProgress.Memory,
			wantProduction:       &productionProgress,
		},
		{
			name:     "production report: a normalized word language matches the plan language",
			input:    productionReportInput(),
			progress: []domain.StudyProgress{upperLanguageMature}, choices: upperLanguageChoices,
			plan: firstProductionPlan, want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name:  "production report: a Marked known word on a Production card is admitted",
			input: productionReportInput(), progress: []domain.StudyProgress{markedKnownMature},
			choices: includeChoices, plan: firstProductionPlan,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name:  "production report: no choice with frequency in the Production band is admitted",
			input: productionReportInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table: domain.StudyFrequencyTable{"haus": 4.2}, plan: firstProductionPlan,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name:  "production report: a matching Production entry after the day changes is admitted",
			input: productionReportOn(yesterday), choices: includeChoices, plan: firstProductionPlan,
			want: CardAdmitted, wantEntry: "first-production-entry",
			wantProductionMemory: &newProductionMemory,
		},
		{
			name:  "production report: no active entry on the same day is stale",
			input: productionReportInput(), choices: includeChoices, plan: productionReviewPlan, want: CardStale,
		},
		{
			name:  "production report: no active entry after the day changes is admitted without one",
			input: productionReportOn(yesterday), choices: includeChoices, plan: productionReviewPlan,
			want:                 CardAdmitted,
			wantProductionMemory: &newProductionMemory,
		},
		{
			name:  "production report: malformed shown day without an entry is stale",
			input: productionReportOn(malformedDay), choices: includeChoices, plan: productionReviewPlan, want: CardStale,
		},
		{
			name:  "production report: future shown day without an entry is stale",
			input: productionReportOn(tomorrow), choices: includeChoices, plan: productionReviewPlan, want: CardStale,
		},
		{
			name:  "production report: an unknown card is unknown",
			input: productionReportInput(), progress: []domain.StudyProgress{},
			productionErr: errCardAdmission, choicesErr: errCardAdmission, planErr: errCardAdmission,
			want: CardUnknown,
		},
		{
			name:          "production report: changed Study reps are stale",
			input:         func() CardInput { in := productionReportInput(); in.StudyReps = 3; return in }(),
			productionErr: errCardAdmission, choicesErr: errCardAdmission, planErr: errCardAdmission,
			want: CardStale,
		},
		{
			name:  "production report: a withdrawn card is stale",
			input: productionReportInput(), progress: []domain.StudyProgress{withdrawnMature},
			productionErr: errCardAdmission, planErr: errCardAdmission, want: CardStale,
		},
		{
			name: "production report: a wrong material is stale without reading its word",
			input: func() CardInput {
				in := productionReportInput()
				in.MaterialID = "earlier"
				return in
			}(),
			progress: []domain.StudyProgress{matureProgress}, materialErr: errCardAdmission,
			productionErr: errCardAdmission, want: CardStale,
		},
		{
			name: "production report: changed Production reps are stale",
			input: func() CardInput {
				in := productionReportInput()
				in.ProductionReps = 4
				return in
			}(),
			production: []domain.ProductionProgress{productionProgress},
			choicesErr: errCardAdmission, planErr: errCardAdmission, want: CardStale,
		},
		{
			name: "production report: changed Production reps after the day changes without an entry are stale",
			input: func() CardInput {
				in := productionReportOn(yesterday)
				in.ProductionReps = 4
				return in
			}(),
			production: []domain.ProductionProgress{productionProgress},
			choicesErr: errCardAdmission, planErr: errCardAdmission, want: CardStale,
		},
		{
			name: "production report: a first production with non-zero reps is stale",
			input: func() CardInput {
				in := productionReportInput()
				in.ProductionReps = 1
				return in
			}(),
			choicesErr: errCardAdmission, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production report: a word not offering Discard is stale",
			input: productionReportInput(), progress: []domain.StudyProgress{heldMature},
			choicesErr: errCardAdmission, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production report: an excluded word is stale",
			input: productionReportInput(), choices: excludeChoices,
			planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production report: a word not yet Mature is stale",
			input: productionReportInput(), progress: []domain.StudyProgress{notMature},
			choices: includeChoices, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production report: no choice with frequency outside the Production band is stale",
			input: productionReportInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table: domain.StudyFrequencyTable{"haus": 5.0}, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "production report: a different plan language is stale",
			input: productionReportInput(), choices: includeChoices,
			plan: wrongLanguagePlan, want: CardStale,
		},
		{
			name:  "production report: a completed plan entry is stale",
			input: productionReportInput(), choices: includeChoices,
			plan: planWith(completedFirstProductionEntry), want: CardStale,
		},
		{
			name:  "production report: a removed plan entry is stale",
			input: productionReportInput(), choices: includeChoices,
			plan: planWith(removedFirstProductionEntry), want: CardStale,
		},
		{
			name: "production report: a plan entry of another kind is stale",
			input: func() CardInput {
				in := productionReportInput()
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			choices: includeChoices, plan: firstProductionPlan, want: CardStale,
		},
		{
			name: "production report: a recognition plan kind after the day changes is stale",
			input: func() CardInput {
				in := productionReportOn(yesterday)
				in.PlanKind = domain.StudyDayPlanReview
				return in
			}(),
			choices: includeChoices, plan: reviewPlan, want: CardStale,
		},
		{
			name:  "production report: a plan entry for another word is stale",
			input: productionReportInput(), choices: includeChoices,
			plan: planWith(otherWordProductionEntry), want: CardStale,
		},
		{
			name:  "production report: the progress read failure is an error",
			input: productionReportInput(), progressErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production report: the Production progress read failure is an error",
			input: productionReportInput(), productionErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production report: the choices read failure is an error",
			input: productionReportInput(), choicesErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production report: the frequency forms read failure is an error",
			input: productionReportInput(), choices: map[domain.StudyItem]domain.StudyProductionChoice{},
			table: domain.StudyFrequencyTable{"haus": 4.2}, formsErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "production report: the plan maker failure is an error",
			input: productionReportInput(), choices: includeChoices,
			planErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "mark as known: an unknown card is unknown",
			input: markKnownInput(), progress: []domain.StudyProgress{},
			want: CardUnknown,
		},
		{
			name:  "mark as known: changed reps are stale before making the plan",
			input: func() CardInput { in := markKnownInput(); in.StudyReps = 3; return in }(),
			plan:  shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "mark as known: a withdrawn card is stale",
			input: markKnownInput(), progress: []domain.StudyProgress{withdrawn},
			plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "mark as known: a card not answerable now is stale before making the plan",
			input: markKnownInput(), progress: []domain.StudyProgress{future},
			plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "mark as known: an earlier material after a refresh is admitted",
			input:    func() CardInput { in := markKnownInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, plan: shownReviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:     "mark as known: an earlier material a correction replaced is stale",
			input:    func() CardInput { in := markKnownInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{corrected}, materialErr: errCardAdmission,
			plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "mark as known: a reintroducing word's material is stale",
			input:    func() CardInput { in := markKnownInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{reintroducing}, plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "mark as known: a reintroducing word's other material is stale without reading it",
			input:    func() CardInput { in := markKnownInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{reintroducing}, materialErr: errCardAdmission,
			plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "mark as known: a reintroducing word with no shown material is stale",
			input:    func() CardInput { in := markKnownInput(); in.MaterialID = ""; return in }(),
			progress: []domain.StudyProgress{reintroducing}, plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "mark as known: an unknown material is stale",
			input:    func() CardInput { in := markKnownInput(); in.MaterialID = "missing"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "mark as known: another word's material is stale",
			input:    func() CardInput { in := markKnownInput(); in.MaterialID = "other"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:     "mark as known: a failed material read is an error",
			input:    func() CardInput { in := markKnownInput(); in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{baseProgress}, materialErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "mark as known: the current material is admitted without reading the store",
			input: markKnownInput(), progress: []domain.StudyProgress{baseProgress},
			materialErr: errCardAdmission, plan: shownReviewPlan, want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:     "mark as known: empty shown material is admitted with a shown review entry",
			input:    func() CardInput { in := markKnownInput(); in.MaterialID = ""; return in }(),
			progress: []domain.StudyProgress{baseProgress}, materialErr: errCardAdmission,
			plan: shownReviewPlan, want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "mark as known: a held card is stale before making the plan",
			input: markKnownInput(), progress: []domain.StudyProgress{heldBase},
			plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name:  "mark as known: an Idiom is stale before making the plan",
			input: markKnownInput(), progress: []domain.StudyProgress{idiomProgress},
			plan: shownReviewPlan, planErr: errCardAdmission, want: CardStale,
		},
		{
			name: "mark as known: a word below the floor is admitted without reading the floor",
			input: func() CardInput {
				in := markKnownInput()
				in.StudyReps = 0
				in.PlanKind = domain.StudyDayPlanNewWord
				return in
			}(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 1.0}, formsErr: errCardAdmission,
			plan: shownNewWordPlan, want: CardAdmitted, wantEntry: "new-entry",
		},
		{
			name:  "mark as known: an active review entry not shown is stale",
			input: markKnownInput(), plan: reviewPlan, want: CardStale,
		},
		{
			name:  "mark as known: changed day with a review entry not shown is admitted with its entry",
			input: markKnownOn(yesterday), plan: reviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "mark as known: changed day without an entry is admitted without one",
			input: markKnownOn(yesterday), plan: newWordPlan,
			want: CardAdmitted,
		},
		{
			name:  "mark as known: changed day without an entry and moved reps is stale",
			input: func() CardInput { in := markKnownOn(yesterday); in.StudyReps = 3; return in }(),
			plan:  newWordPlan, want: CardStale,
		},
		{
			name:  "mark as known: changed day with no kind and no entry is admitted without one",
			input: func() CardInput { in := markKnownOn(yesterday); in.PlanKind = ""; return in }(),
			plan:  newWordPlan, want: CardAdmitted,
		},
		{
			name: "mark as known: changed day with no kind on a new word is stale",
			input: func() CardInput {
				in := markKnownOn(yesterday)
				in.StudyReps = 0
				in.PlanKind = ""
				return in
			}(),
			progress: []domain.StudyProgress{newProgress}, plan: newWordPlan, want: CardStale,
		},
		{
			name: "mark as known: another card type's kind after the day changes is stale",
			input: func() CardInput {
				in := markKnownOn(yesterday)
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			plan: reviewPlan, want: CardStale,
		},
		{
			name:  "mark as known: a named review entry shown is admitted with its entry",
			input: markKnownInput(), plan: shownReviewPlan,
			want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name: "mark as known: a plan kind other than review or new word is stale",
			input: func() CardInput {
				in := markKnownInput()
				in.PlanKind = domain.StudyDayPlanProductionReview
				return in
			}(),
			plan: shownReviewPlan, want: CardStale,
		},
		{
			name:  "mark as known: a named kind with no active matching entry is stale",
			input: markKnownInput(), plan: shownNewWordPlan, want: CardStale,
		},
		{
			name:  "mark as known: a completed plan entry is stale",
			input: markKnownInput(), plan: planWith(completedShownReviewEntry), want: CardStale,
		},
		{
			name:  "mark as known: a plan entry for another word is stale",
			input: markKnownInput(), plan: planWith(shownOtherWordReviewEntry), want: CardStale,
		},
		{
			name:  "mark as known: with no kind a reviewed word with a shown review entry is admitted with its entry",
			input: func() CardInput { in := markKnownInput(); in.PlanKind = ""; return in }(),
			plan:  shownReviewPlan, want: CardAdmitted, wantEntry: "review-entry",
		},
		{
			name:  "mark as known: with no kind a reviewed word without a review entry is stale",
			input: func() CardInput { in := markKnownInput(); in.PlanKind = ""; return in }(),
			plan:  shownNewWordPlan, want: CardStale,
		},
		{
			name:     "mark as known: with no kind a new word is stale",
			input:    func() CardInput { in := markKnownInput(); in.StudyReps = 0; in.PlanKind = ""; return in }(),
			progress: []domain.StudyProgress{newProgress}, plan: shownNewWordPlan, want: CardStale,
		},
		{
			name:     "mark as known: with no kind a learning word is stale",
			input:    func() CardInput { in := markKnownInput(); in.StudyReps = 0; in.PlanKind = ""; return in }(),
			progress: []domain.StudyProgress{learningProgress}, plan: shownReviewPlan, want: CardStale,
		},
		{
			name:  "mark as known: the progress read failure is an error",
			input: markKnownInput(), progressErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "mark as known: the plan maker failure is an error",
			input: markKnownInput(), planErr: errCardAdmission, wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			progress := test.progress
			if progress == nil {
				if test.input.CardType == domain.StudyCardProduction {
					progress = []domain.StudyProgress{matureProgress}
				} else {
					progress = []domain.StudyProgress{baseProgress}
				}
			}
			store := &cardAdmissionStore{
				progress: progress,
				materials: map[string]domain.StudyMaterial{
					"current": {ID: "current", OwnerID: "owner", StudyItem: identity},
					"earlier": {ID: "earlier", OwnerID: "owner", StudyItem: identity},
					"other":   {ID: "other", OwnerID: "owner", StudyItem: otherIdentity},
				},
				table: test.table, forms: test.forms,
				production: test.production, choices: test.choices,
				progressErr: test.progressErr, formsErr: test.formsErr, materialErr: test.materialErr,
				productionErr: test.productionErr, choicesErr: test.choicesErr,
			}
			maker := cardPlanMaker{plan: test.plan, err: test.planErr}
			decision, err := AdmitCard(t.Context(), store, maker.make, test.input)
			if test.wantErr {
				require.ErrorIs(t, err, errCardAdmission)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.want, decision.Outcome)
			if test.wantProgress != "" {
				require.Equal(t, test.wantProgress, decision.Progress.ID)
			}
			if test.want != CardAdmitted {
				return
			}
			t.Run("carries the card's progress", func(t *testing.T) {
				require.Equal(t, "progress", decision.Progress.ID)
			})
			t.Run("carries the day's plan", func(t *testing.T) {
				require.Equal(t, test.plan, decision.Plan)
			})
			if test.input.CardType == domain.StudyCardProduction &&
				(test.input.Action == CardActionGrade || test.input.Action == CardActionReport) {
				t.Run("carries the Production progress memory", func(t *testing.T) {
					require.NotNil(t, test.wantProductionMemory, "production card case states the expected Production memory")
					require.Equal(t, *test.wantProductionMemory, decision.ProductionMemory)
				})
			}
			if test.input.CardType == domain.StudyCardProduction {
				t.Run("carries the expected stored Production progress", func(t *testing.T) {
					if test.wantProduction == nil {
						require.Nil(t, decision.ProductionProgress)
						return
					}
					require.NotNil(t, decision.ProductionProgress)
					require.Equal(t, *test.wantProduction, *decision.ProductionProgress)
				})
			}
			if test.wantEntry == "" {
				t.Run("answers no plan entry", func(t *testing.T) {
					require.Nil(t, decision.Entry)
				})
				return
			}
			t.Run("answers its plan entry", func(t *testing.T) {
				require.NotNil(t, decision.Entry)
				require.Equal(t, test.wantEntry, decision.Entry.ID)
			})
		})
	}
}

// TestAdmitCardRecognitionDiscardReReadsProgressAfterPlan holds the baseline's
// second progress read for a Discard: after making the plan, a word that no
// longer offers Discard is stale, and a failed second read is an error.
func TestAdmitCardRecognitionDiscardReReadsProgressAfterPlan(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	identity := domain.WordItem("de", "haus", domain.UPOS("NOUN"), "")
	progress := domain.StudyProgress{
		ID: "progress", OwnerID: "owner", StudyItem: identity, MaterialID: "current",
		Memory: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(-time.Hour),
			Reps: 2, LastReview: now.Add(-24 * time.Hour),
		},
	}
	held := progress
	held.Held = true
	input := CardInput{
		OwnerID: "owner", Language: "de", Now: now,
		Action: CardActionDiscard, CardType: domain.StudyCardRecognition,
		ProgressID: "progress", StudyReps: 2, MaterialID: "current",
	}
	maker := cardPlanMaker{}

	t.Run("a word no longer offering Discard is stale", func(t *testing.T) {
		t.Parallel()
		store := &cardAdmissionStore{progressSequence: [][]domain.StudyProgress{{progress}, {held}}}
		decision, err := AdmitCard(t.Context(), store, maker.make, input)
		require.NoError(t, err)
		assert.Equal(t, CardStale, decision.Outcome)
		assert.Equal(t, 2, store.progressCalls, "progress is read again after the plan")
	})
	t.Run("a failed second read is an error", func(t *testing.T) {
		t.Parallel()
		failing := &secondProgressFailureStore{cardAdmissionStore: &cardAdmissionStore{progress: []domain.StudyProgress{progress}}}
		decision, err := AdmitCard(t.Context(), failing, maker.make, input)
		require.ErrorIs(t, err, errCardAdmission)
		assert.Equal(t, CardDecision{}, decision)
	})
}

// secondProgressFailureStore fails ListStudyProgress after the first read.
type secondProgressFailureStore struct {
	*cardAdmissionStore
	reads int
}

func (s *secondProgressFailureStore) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	s.reads++
	if s.reads > 1 {
		return nil, errCardAdmission
	}
	return s.cardAdmissionStore.ListStudyProgress(ctx, owner, language)
}
