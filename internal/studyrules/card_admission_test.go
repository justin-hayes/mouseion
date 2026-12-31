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
	progress  []domain.StudyProgress
	materials map[string]domain.StudyMaterial
	table     domain.StudyFrequencyTable
	forms     map[domain.StudyItem][]string

	progressErr, formsErr, materialErr error
}

func (s *cardAdmissionStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	return s.progress, s.progressErr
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
			ProgressID: "progress", Reps: 2, MaterialID: "current",
			ContextKind: domain.ReviewContextIntroducing,
		}
	}

	tests := []struct {
		name        string
		input       CardInput
		progress    []domain.StudyProgress
		table       domain.StudyFrequencyTable
		forms       map[domain.StudyItem][]string
		progressErr error
		formsErr    error
		materialErr error
		plan        domain.StudyDayPlan
		planErr     error
		want        CardOutcome
		wantErr     bool
		wantEntry   string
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
			name:     "a new word below the floor is unknown",
			input:    func() CardInput { in := gradeInput(); in.Reps = 0; return in }(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 1.0}, want: CardUnknown,
		},
		{
			name:     "a new word below the floor does not read material",
			input:    func() CardInput { in := gradeInput(); in.Reps = 0; in.MaterialID = "earlier"; return in }(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 1.0}, materialErr: errCardAdmission,
			want: CardUnknown,
		},
		{
			name: "a new word above the floor is admitted on its new-word entry",
			input: func() CardInput {
				in := gradeInput()
				in.Reps = 0
				in.PlanKind = domain.StudyDayPlanNewWord
				return in
			}(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 5.0}, plan: newWordPlan,
			want: CardAdmitted, wantEntry: "new-entry",
		},
		{
			name: "a language with no frequency table keeps a new word",
			input: func() CardInput {
				in := gradeInput()
				in.Reps = 0
				in.PlanKind = domain.StudyDayPlanNewWord
				return in
			}(),
			progress: []domain.StudyProgress{newProgress}, plan: newWordPlan,
			want: CardAdmitted, wantEntry: "new-entry",
		},
		{
			name: "an empty frequency table keeps a new word without reading forms",
			input: func() CardInput {
				in := gradeInput()
				in.Reps = 0
				in.PlanKind = domain.StudyDayPlanNewWord
				return in
			}(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{}, formsErr: errCardAdmission, plan: newWordPlan,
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
			input:    func() CardInput { in := gradeInput(); in.Reps = 0; return in }(),
			progress: []domain.StudyProgress{newProgress},
			table:    domain.StudyFrequencyTable{"haus": 5.0}, formsErr: errCardAdmission, wantErr: true,
		},
		{
			name:  "changed reps are stale",
			input: func() CardInput { in := gradeInput(); in.Reps = 3; return in }(),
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
			input:    func() CardInput { in := gradeInput(); in.Reps = 0; return in }(),
			progress: []domain.StudyProgress{newProgress}, plan: newWordPlan, want: CardStale,
		},
		{
			name:     "with no kind a learning word is stale",
			input:    func() CardInput { in := gradeInput(); in.Reps = 0; return in }(),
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
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			progress := test.progress
			if progress == nil {
				progress = []domain.StudyProgress{baseProgress}
			}
			store := &cardAdmissionStore{
				progress: progress,
				materials: map[string]domain.StudyMaterial{
					"current": {ID: "current", OwnerID: "owner", StudyItem: identity},
					"earlier": {ID: "earlier", OwnerID: "owner", StudyItem: identity},
					"other":   {ID: "other", OwnerID: "owner", StudyItem: otherIdentity},
				},
				table: test.table, forms: test.forms,
				progressErr: test.progressErr, formsErr: test.formsErr, materialErr: test.materialErr,
			}
			maker := cardPlanMaker{plan: test.plan, err: test.planErr}
			decision, err := AdmitCard(t.Context(), store, maker.make, test.input)
			if test.wantErr {
				require.ErrorIs(t, err, errCardAdmission)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.want, decision.Outcome)
			if test.want != CardAdmitted {
				return
			}
			assert.Equal(t, "progress", decision.Progress.ID)
			assert.Equal(t, test.plan, decision.Plan)
			if test.wantEntry == "" {
				assert.Nil(t, decision.Entry)
				return
			}
			require.NotNil(t, decision.Entry)
			assert.Equal(t, test.wantEntry, decision.Entry.ID)
		})
	}
}
