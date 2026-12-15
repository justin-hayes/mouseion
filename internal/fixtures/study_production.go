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

// SeedMatureEarlyReviewWord puts a word in study on a Mature schedule that is
// not due today, with ready translated material and one ready Review context,
// so a browser fixture can show its recognition card in Keep going. Its
// schedule is far enough along that its Early review does not outscore a
// Production review, while still below Keep going's recall floor.
func (s *Store) SeedMatureEarlyReviewWord(owner string, identity domain.StudyItem, content domain.StudyMaterialReadyContent, now time.Time) string {
	s.mu.Lock()
	offset := int64(200 + 10*len(s.lemmaOccurrences[lemmaOccurrenceKey(owner, content.BookID)]))
	s.mu.Unlock()
	s.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
		OwnerID: owner, BookID: content.BookID, CorpusID: content.CorpusID, AnalysisRunID: content.AnalysisRunID,
		SourceDocumentID: "fixture-unit", StartOffset: offset, EndOffset: offset + int64(len([]rune(content.TargetWord))),
		SentenceOrdinal: content.SentenceOrdinal, TokenOrdinal: content.TokenOrdinal,
		Surface: content.TargetWord, RawLemma: identity.CanonicalLemma, CanonicalLemma: identity.CanonicalLemma,
		UPOS: identity.UPOS, SentenceText: content.Sentence,
	})
	id := s.SeedMatureStudyWord(owner, identity, content, now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		if s.studyProgress[i].OwnerID != owner || s.studyProgress[i].ID != id {
			continue
		}
		memory := &s.studyProgress[i].Memory
		memory.State = domain.StudyStateReview
		memory.Stability = 30
		memory.Difficulty = 5
		memory.ScheduledDays = domain.MatureDays + 9
		memory.Reps = 6
		memory.Due = now.AddDate(0, 0, 10)
		memory.LastReview = now.AddDate(0, 0, -10)
	}
	s.studyReviewContexts = append(s.studyReviewContexts, domain.ReviewContext{
		ID: fmt.Sprintf("fixture-review-context-%d", len(s.studyReviewContexts)+1), OwnerID: owner, ProgressID: id,
		Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: content.BookID, AnalysisRunID: content.AnalysisRunID, CorpusID: content.CorpusID,
		SentenceOrdinal: content.SentenceOrdinal, TokenOrdinal: content.TokenOrdinal,
		Sentence: content.Sentence, TargetWord: content.TargetWord, Gloss: content.Gloss,
		SentenceTranslation:        content.SentenceTranslation,
		SentenceTranslationTargets: append([]string{}, content.SentenceTranslationTargets...),
		RankingStep:                1, CreatedAt: now.UTC(),
	})
	return id
}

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
	s.studyProductionLog = append(s.studyProductionLog, domain.StudyProductionReviewLog{
		ID: fmt.Sprintf("fixture-study-production-review-%d", len(s.studyProductionLog)+1), OwnerID: owner,
		ProductionID: stored.ID, MaterialID: word.MaterialID, Grade: record.Grade,
		ReviewedAt: record.ReviewedAt.UTC(), StudyDay: record.StudyDay, Before: before, After: record.After,
		ContextKind: kind, ReviewContextID: record.ReviewContextID,
	})
	applyStudyProductionPlanAnswer(plan, planItem, record)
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
