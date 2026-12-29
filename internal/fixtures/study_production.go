package fixtures

// Contract status: contractual. Production progress and review-log transitions
// must match internal/storecontract scenarios shared with PostgreSQL (ADR
// 0088). The append-only trigger is SQL behavior with no fixture seam; the
// migration test covers it. Deleting a word's Study progress removes its
// Production progress and log, as the contract scenario requires.

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyProduction returns every word's Production progress in the study
// language, oldest first.
func (s *Store) ListStudyProduction(_ context.Context, owner, language string) ([]domain.ProductionProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listStudyProductionLocked(owner, language), nil
}

// listStudyProductionLocked is ListStudyProduction for a caller holding s.mu.
func (s *Store) listStudyProductionLocked(owner, language string) []domain.ProductionProgress {
	progress := make([]domain.ProductionProgress, 0, len(s.studyProduction))
	for _, item := range s.studyProduction {
		word := s.studyProgressByIDLocked(owner, item.ProgressID)
		if item.OwnerID != owner || word == nil || word.Language != language {
			continue
		}
		progress = append(progress, item)
	}
	sort.SliceStable(progress, func(i, j int) bool {
		if !progress[i].CreatedAt.Equal(progress[j].CreatedAt) {
			return progress[i].CreatedAt.Before(progress[j].CreatedAt)
		}
		return progress[i].ID < progress[j].ID
	})
	return progress
}

// RecordStudyProductionGrade stores one graded production review: the log row
// with the state before and after, and the word's new production memory,
// created at the first grade. A card graded twice is domain.ErrStudyStale;
// domain.ErrNotFound means the word is not the learner's. It never writes Study
// progress or the review log.
func (s *Store) RecordStudyProductionGrade(_ context.Context, owner string, record domain.StudyProductionGradeRecord) error {
	kind, err := validateStudyProductionGradeRecord(record)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	word := s.studyProgressByIDLocked(owner, record.ProgressID)
	if word == nil {
		return errNotFound
	}
	if record.MaterialID != "" && word.MaterialID != record.MaterialID &&
		!s.studyMaterialNamesWordLocked(owner, record.MaterialID, word.StudyItem) {
		return domain.ErrStudyStale
	}
	if s.studyProductionChoiceExcludesLocked(owner, word.StudyItem) {
		return domain.ErrStudyStale
	}
	if kind == domain.ReviewContextReview && !s.productionContextLocked(owner, record.ProgressID, record.ReviewContextID) {
		return domain.ErrStudyStale
	}
	return s.applyStudyProductionGradeLocked(owner, word, record, kind)
}

func validateStudyProductionGradeRecord(record domain.StudyProductionGradeRecord) (domain.ReviewContextKind, error) {
	if _, ok := domain.ParseStudyGrade(string(record.Grade)); !ok {
		return "", fmt.Errorf("record study production grade: unknown grade %q", record.Grade)
	}
	kind := record.ContextKind
	if kind == "" {
		kind = domain.ReviewContextIntroducing
	}
	if kind != domain.ReviewContextIntroducing && kind != domain.ReviewContextReview {
		return "", fmt.Errorf("record study production grade: unknown context kind %q", kind)
	}
	if (kind == domain.ReviewContextReview) != (record.ReviewContextID != "") {
		return "", fmt.Errorf("record study production grade: context kind %q does not match review context %q", kind, record.ReviewContextID)
	}
	return kind, nil
}

func (s *Store) applyStudyProductionGradeLocked(owner string, word *domain.StudyProgress, record domain.StudyProductionGradeRecord, kind domain.ReviewContextKind) error {
	plan, planItem, planStale := s.studyDayPlanProductionAnswerTargetLocked(owner, *word, record)
	if planStale {
		return domain.ErrStudyStale
	}
	before, err := s.storeProductionMemoryLocked(owner, record)
	if err != nil {
		return err
	}
	stored := s.studyProductionByWordLocked(owner, record.ProgressID)
	materialID := record.MaterialID
	if materialID == "" {
		materialID = word.MaterialID
	}
	s.studyProductionLog = append(s.studyProductionLog, domain.StudyProductionReviewLog{
		ID: fmt.Sprintf("fixture-study-production-review-%d", len(s.studyProductionLog)+1), OwnerID: owner,
		ProductionID: stored.ID, MaterialID: materialID, Grade: record.Grade,
		ReviewedAt: record.ReviewedAt.UTC(), StudyDay: record.StudyDay, Before: before, After: record.After,
		ContextKind: kind, ReviewContextID: record.ReviewContextID,
	})
	applyStudyProductionPlanAnswer(plan, planItem, record)
	s.noteStudyActionLocked(owner, word.Language)
	return nil
}

func (s *Store) storeProductionMemoryLocked(owner string, record domain.StudyProductionGradeRecord) (domain.StudyMemory, error) {
	before := domain.NewProductionMemory(record.ReviewedAt)
	production := s.studyProductionByWordLocked(owner, record.ProgressID)
	if production == nil {
		if record.ExpectedReps != 0 {
			return domain.StudyMemory{}, domain.ErrStudyStale
		}
		s.studyProductionSeq++
		s.studyProduction = append(s.studyProduction, domain.ProductionProgress{
			ID: fmt.Sprintf("fixture-study-production-%d", s.studyProductionSeq), OwnerID: owner,
			ProgressID: record.ProgressID, Memory: record.After,
			CreatedAt: record.ReviewedAt.UTC(), UpdatedAt: record.ReviewedAt.UTC(),
		})
		return before, nil
	}
	if production.Memory.Reps != record.ExpectedReps {
		return domain.StudyMemory{}, domain.ErrStudyStale
	}
	before = production.Memory
	production.Memory = record.After
	production.UpdatedAt = record.ReviewedAt.UTC()
	return before, nil
}

func applyStudyProductionPlanAnswer(plan *domain.StudyDayPlan, planItem *domain.StudyDayPlanItem, record domain.StudyProductionGradeRecord) {
	if plan == nil {
		return
	}
	plan.AnswerCount++
	if record.Grade == domain.StudyGradeGotIt {
		planItem.CompletedAt = record.ReviewedAt.UTC()
		planItem.ReturnsAfter = nil
		return
	}
	returnsAfter := plan.AnswerCount + domain.AgainGap
	planItem.ReturnsAfter = &returnsAfter
}

// ListStudyProductionReviewLog returns a Production progress's graded reviews,
// oldest first.
func (s *Store) ListStudyProductionReviewLog(_ context.Context, owner, productionID string) ([]domain.StudyProductionReviewLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	logs := make([]domain.StudyProductionReviewLog, 0, len(s.studyProductionLog))
	for _, entry := range s.studyProductionLog {
		if entry.OwnerID == owner && entry.ProductionID == productionID {
			logs = append(logs, entry)
		}
	}
	return logs, nil
}

// ListStudyProductionSentenceUses returns, by Production progress ID, each
// sentence its log has shown and when a production card last showed it, for the
// study language's words. The material is the introducing sentence; a Review
// context is named by its id.
func (s *Store) ListStudyProductionSentenceUses(_ context.Context, owner, language string) (map[string][]domain.StudyProductionSentenceUse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	uses := map[string][]domain.StudyProductionSentenceUse{}
	for key, at := range s.productionSentenceUsesLocked(owner, language) {
		uses[key.production] = append(uses[key.production], domain.StudyProductionSentenceUse{
			ContextKind: key.kind, ReviewContextID: key.reviewContextID, LastUsedAt: at,
		})
	}
	for productionID := range uses {
		sort.SliceStable(uses[productionID], func(i, j int) bool {
			if uses[productionID][i].ContextKind != uses[productionID][j].ContextKind {
				return uses[productionID][i].ContextKind < uses[productionID][j].ContextKind
			}
			return uses[productionID][i].ReviewContextID < uses[productionID][j].ReviewContextID
		})
	}
	return uses, nil
}

// fixtureProductionUse names one sentence of one word's Production log. The
// caller holds s.mu.
type fixtureProductionUse struct {
	production      string
	kind            domain.ReviewContextKind
	reviewContextID string
}

// productionSentenceUsesLocked is each sentence's newest production use, by
// Production progress, for the word's study language. The caller holds s.mu.
func (s *Store) productionSentenceUsesLocked(owner, language string) map[fixtureProductionUse]time.Time {
	languages := map[string]string{}
	for _, item := range s.studyProduction {
		if word := s.studyProgressByIDLocked(owner, item.ProgressID); item.OwnerID == owner && word != nil {
			languages[item.ID] = word.Language
		}
	}
	latest := map[fixtureProductionUse]time.Time{}
	for _, entry := range s.studyProductionLog {
		if entry.OwnerID != owner || languages[entry.ProductionID] != language {
			continue
		}
		key := fixtureProductionUse{entry.ProductionID, entry.ContextKind, entry.ReviewContextID}
		if previous, ok := latest[key]; !ok || entry.ReviewedAt.After(previous) {
			latest[key] = entry.ReviewedAt
		}
	}
	return latest
}

// studyProgressByIDLocked is the word with the given production progress ID, or
// nil. The caller holds s.mu.
func (s *Store) studyProgressByIDLocked(owner, id string) *domain.StudyProgress {
	for i := range s.studyProgress {
		if s.studyProgress[i].OwnerID == owner && s.studyProgress[i].ID == id {
			return &s.studyProgress[i]
		}
	}
	return nil
}

// studyProductionChoiceExcludesLocked reports whether the learner's latest
// Production choice for the word is exclude. The caller holds s.mu.
func (s *Store) studyProductionChoiceExcludesLocked(owner string, identity domain.StudyItem) bool {
	choice := s.studyProductionChoiceForItemLocked(owner, identity)
	return choice != nil && choice.Choice == domain.StudyProductionExclude
}

// studyProductionByWordLocked is a word's Production progress, or nil. The
// caller holds s.mu.
func (s *Store) studyProductionByWordLocked(owner, progressID string) *domain.ProductionProgress {
	for i := range s.studyProduction {
		if s.studyProduction[i].OwnerID == owner && s.studyProduction[i].ProgressID == progressID {
			return &s.studyProduction[i]
		}
	}
	return nil
}

// productionContextLocked reports whether the context belongs to the word and
// agrees with its learned meaning, so a Production card may name it. The caller
// holds s.mu.
func (s *Store) productionContextLocked(owner, progressID, contextID string) bool {
	for _, item := range s.studyReviewContexts {
		if item.OwnerID == owner && item.ID == contextID {
			return item.ProgressID == progressID && item.Agreement == domain.LearnedMeaningAgrees
		}
	}
	return false
}
