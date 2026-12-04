package fixtures

// Contract status: contractual. Review-context reads and writes must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"sort"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyReviewContexts returns the learner's Review contexts, oldest first:
// all of a language's, or of one word when progressID is not empty.
func (s *Store) ListStudyReviewContexts(_ context.Context, owner, language, progressID string) ([]domain.ReviewContext, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	words := map[string]bool{}
	for _, item := range s.studyProgress {
		if item.OwnerID == owner && (language == "" || item.Language == language) {
			words[item.ID] = true
		}
	}
	used := s.usedReviewContextsLocked(owner)
	var contexts []domain.ReviewContext
	for _, item := range s.studyReviewContexts {
		if item.OwnerID != owner || !words[item.ProgressID] {
			continue
		}
		if progressID != "" && item.ProgressID != progressID {
			continue
		}
		item.Used = used[item.ID]
		retired := s.retiredLocked(owner, func(r domain.StudyReport) bool { return r.ProgressID == item.ProgressID })
		item.Retired = domain.RetiredStudyOccurrence(retired, item.Source())
		item.SentenceTranslationTargets = append([]string{}, item.SentenceTranslationTargets...)
		item.Cited = item.Cited.Clone()
		contexts = append(contexts, item)
	}
	sort.SliceStable(contexts, func(i, j int) bool {
		if !contexts[i].CreatedAt.Equal(contexts[j].CreatedAt) {
			return contexts[i].CreatedAt.Before(contexts[j].CreatedAt)
		}
		return contexts[i].ID < contexts[j].ID
	})
	return contexts, nil
}

// NextStudyReviewContext returns the oldest ready, unused Review context of a
// word, skipping one whose sentence a report retired.
func (s *Store) NextStudyReviewContext(_ context.Context, owner, progressID string) (domain.ReviewContext, bool, error) {
	contexts, err := s.ListStudyReviewContexts(context.Background(), owner, "", progressID)
	if err != nil {
		return domain.ReviewContext{}, false, err
	}
	for _, item := range contexts {
		if item.Agreement == domain.FluencyAgrees && !item.Used && !item.Stale && !item.Retired {
			return item, true, nil
		}
	}
	return domain.ReviewContext{}, false, nil
}

// RecordStudyReviewContext stores one assessed occurrence of a word.
func (s *Store) RecordStudyReviewContext(_ context.Context, owner string, record domain.ReviewContextRecord) error {
	reason, ok := domain.ParseFluencyReason(string(record.Reason))
	if !ok || reason.Agreement() != record.Agreement {
		return fmt.Errorf("record study review context: reason %q does not give agreement %q", record.Reason, record.Agreement)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	known := false
	var kind domain.StudyItemKind
	for _, item := range s.studyProgress {
		if item.OwnerID == owner && item.ID == record.ProgressID {
			known, kind = true, item.ItemKind
		}
	}
	if !known {
		return errNotFound
	}
	for _, item := range s.studyReviewContexts {
		if item.OwnerID == owner && item.ProgressID == record.ProgressID &&
			item.AnalysisRunID == record.AnalysisRunID && item.SentenceOrdinal == record.SentenceOrdinal && item.TokenOrdinal == record.TokenOrdinal {
			return domain.ErrReviewContextNotStored
		}
	}
	s.studyReviewContexts = append(s.studyReviewContexts, domain.ReviewContext{
		ID: fmt.Sprintf("fixture-review-context-%d", len(s.studyReviewContexts)+1), OwnerID: owner, ProgressID: record.ProgressID, ItemKind: kind,
		Agreement: record.Agreement, Reason: record.Reason,
		BookID: record.BookID, AnalysisRunID: record.AnalysisRunID, CorpusID: record.CorpusID,
		SentenceOrdinal: record.SentenceOrdinal, TokenOrdinal: record.TokenOrdinal,
		Sentence: record.Sentence, TargetWord: record.TargetWord, Gloss: record.Gloss, SentenceTranslation: record.SentenceTranslation,
		SentenceTranslationTargets: append([]string{}, record.SentenceTranslationTargets...),
		Form:                       record.Form, RankingStep: record.RankingStep, SeededFromFluencyContextID: record.SeededFromFluencyContextID,
		Cited: record.Cited.Clone(),
	})
	return nil
}

// usedReviewContextsLocked names the contexts a graded review has shown. The
// caller holds s.mu.
func (s *Store) usedReviewContextsLocked(owner string) map[string]bool {
	used := map[string]bool{}
	for _, entry := range s.studyReviewLog {
		if entry.OwnerID == owner && entry.ReviewContextID != "" {
			used[entry.ReviewContextID] = true
		}
	}
	return used
}

// reviewContextLocked finds one stored Review context of the word. The caller
// holds s.mu.
func (s *Store) reviewContextLocked(owner, progressID, id string) (domain.ReviewContext, bool) {
	for _, item := range s.studyReviewContexts {
		if item.OwnerID == owner && item.ProgressID == progressID && item.ID == id {
			return item, true
		}
	}
	return domain.ReviewContext{}, false
}
