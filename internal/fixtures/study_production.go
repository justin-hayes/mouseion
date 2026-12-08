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

// SeedProductionProgress gives a word Production progress on a day-scale
// schedule seen stability days ago, so a browser fixture can show a Production
// review without a first grade. Its recall is about 0.90, below Keep going's
// floor.
func (s *Store) SeedProductionProgress(owner, progressID string, stability int, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.studyProductionSeq++
	s.studyProduction = append(s.studyProduction, domain.ProductionProgress{
		ID: fmt.Sprintf("fixture-study-production-%d", s.studyProductionSeq), OwnerID: owner, ProgressID: progressID,
		Memory: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.AddDate(0, 0, stability), Stability: float64(stability),
			Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: now.AddDate(0, 0, -stability),
		},
		CreatedAt: now, UpdatedAt: now,
	})
}

// ListStudyProduction returns every word's Production progress in the study
// language, oldest first.
func (s *Store) ListStudyProduction(_ context.Context, owner, language string) ([]domain.ProductionProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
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
	return progress, nil
}

// RecordStudyProductionGrade stores one graded production review: the log row
// with the state before and after, and the word's new production memory,
// created at the first grade. A card graded twice is domain.ErrStudyStale;
// domain.ErrNotFound means the word is not the learner's. It never writes Study
// progress or the review log.
func (s *Store) RecordStudyProductionGrade(_ context.Context, owner string, record domain.StudyProductionGradeRecord) error {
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.studyProgressByIDLocked(owner, record.ProgressID) == nil {
		return errNotFound
	}
	if kind == domain.ReviewContextReview && !s.productionContextLocked(owner, record.ProgressID, record.ReviewContextID) {
		return domain.ErrStudyStale
	}
	before := domain.NewProductionMemory(record.ReviewedAt)
	production := s.studyProductionByWordLocked(owner, record.ProgressID)
	if production == nil {
		if record.ExpectedReps != 0 {
			return domain.ErrStudyStale
		}
		s.studyProductionSeq++
		s.studyProduction = append(s.studyProduction, domain.ProductionProgress{
			ID: fmt.Sprintf("fixture-study-production-%d", s.studyProductionSeq), OwnerID: owner,
			ProgressID: record.ProgressID, Memory: record.After,
			CreatedAt: record.ReviewedAt.UTC(), UpdatedAt: record.ReviewedAt.UTC(),
		})
	} else {
		if production.Memory.Reps != record.ExpectedReps {
			return domain.ErrStudyStale
		}
		before = production.Memory
		production.Memory = record.After
		production.UpdatedAt = record.ReviewedAt.UTC()
	}
	stored := s.studyProductionByWordLocked(owner, record.ProgressID)
	word := s.studyProgressByIDLocked(owner, record.ProgressID)
	s.studyProductionLog = append(s.studyProductionLog, domain.StudyProductionReviewLog{
		ID: fmt.Sprintf("fixture-study-production-review-%d", len(s.studyProductionLog)+1), OwnerID: owner,
		ProductionID: stored.ID, MaterialID: word.MaterialID, Grade: record.Grade,
		ReviewedAt: record.ReviewedAt.UTC(), StudyDay: record.StudyDay, Before: before, After: record.After,
		ContextKind: kind, ReviewContextID: record.ReviewContextID,
	})
	return nil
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
