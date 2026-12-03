package fixtures

// Contract status: contractual. Fluency context and response transitions must
// match internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyFluencyResponse is one stored answer to a Fluency context.
type StudyFluencyResponse struct {
	ID, OwnerID, ContextID string
	Response               domain.FluencyResponse
	RespondedAt            time.Time
}

// GetStudyProgress returns one word's Study progress.
func (s *Store) GetStudyProgress(_ context.Context, owner, id string) (domain.StudyProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.studyProgress {
		if item.OwnerID == owner && item.ID == id {
			item.Held = s.studyHeldLocked(owner, item.StudyItem)
			return item, nil
		}
	}
	return domain.StudyProgress{}, errNotFound
}

// ListStudyFluencyContexts returns every shown Fluency context of the learner's
// words in the study language, with when each was last answered. A context in a
// retired sentence, or whose sentence an Analysis update changed, is left out.
func (s *Store) ListStudyFluencyContexts(_ context.Context, owner, language string) ([]domain.FluencyContext, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	words := map[string]bool{}
	for _, item := range s.studyProgress {
		if item.OwnerID == owner && item.Language == language {
			words[item.ID] = true
		}
	}
	var contexts []domain.FluencyContext
	for _, item := range s.studyFluencyContexts {
		if item.OwnerID != owner || !words[item.ProgressID] {
			continue
		}
		item.SentenceTranslationTargets = append([]string{}, item.SentenceTranslationTargets...)
		item.Cited = item.Cited.Clone()
		s.attachFluencyResponsesLocked(owner, &item)
		contexts = append(contexts, item)
	}
	return s.visibleFluencyContextsLocked(owner, contexts), nil
}

// RecordStudyFluencyContext stores one assessed occurrence of a mature word.
func (s *Store) RecordStudyFluencyContext(_ context.Context, owner string, record domain.FluencyContextRecord) error {
	if reason, ok := domain.ParseFluencyReason(string(record.Reason)); !ok || reason.Agreement() != record.Agreement {
		return fmt.Errorf("record study fluency context: reason %q does not give agreement %q", record.Reason, record.Agreement)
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
	if !s.fluencyContextFitsLocked(owner, record) {
		return domain.ErrFluencyContextNotStored
	}
	s.studyFluencyContexts = append(s.studyFluencyContexts, domain.FluencyContext{
		ID: fmt.Sprintf("fixture-fluency-context-%d", len(s.studyFluencyContexts)+1), OwnerID: owner, ProgressID: record.ProgressID, ItemKind: kind,
		Agreement: record.Agreement, Reason: record.Reason,
		BookID: record.BookID, AnalysisRunID: record.AnalysisRunID, CorpusID: record.CorpusID,
		SentenceOrdinal: record.SentenceOrdinal, TokenOrdinal: record.TokenOrdinal,
		Sentence: record.Sentence, TargetWord: record.TargetWord, Gloss: record.Gloss, SentenceTranslation: record.SentenceTranslation,
		SentenceTranslationTargets: append([]string{}, record.SentenceTranslationTargets...),
		Form:                       record.Form, Cited: record.Cited.Clone(), CreatedAt: time.Now().UTC(),
	})
	return nil
}

// fluencyContextFitsLocked reports whether the context may be stored: the
// occurrence is not already assessed for the word, and an agreeing context
// leaves the word within its limit. The caller holds s.mu.
func (s *Store) fluencyContextFitsLocked(owner string, record domain.FluencyContextRecord) bool {
	agreeing := 0
	// A context in a retired or changed sentence is hidden and does not count
	// towards the word's limit.
	visible := map[string]bool{}
	for _, item := range s.visibleFluencyContextsLocked(owner, s.studyFluencyContexts) {
		visible[item.ID] = true
	}
	for _, item := range s.studyFluencyContexts {
		if item.OwnerID != owner || item.ProgressID != record.ProgressID {
			continue
		}
		if item.AnalysisRunID == record.AnalysisRunID && item.SentenceOrdinal == record.SentenceOrdinal && item.TokenOrdinal == record.TokenOrdinal {
			return false
		}
		if item.Agreement == domain.FluencyAgrees && visible[item.ID] {
			agreeing++
		}
	}
	return record.Agreement != domain.FluencyAgrees || agreeing < domain.FluencyContextsPerWord
}

// RecordStudyFluencyResponse appends the learner's answer to one of their
// agreeing Fluency contexts. It writes nothing else.
func (s *Store) RecordStudyFluencyResponse(_ context.Context, owner string, record domain.FluencyResponseRecord) error {
	if _, ok := domain.ParseFluencyResponse(string(record.Response)); !ok {
		return fmt.Errorf("record study fluency response: unknown response %q", record.Response)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.studyFluencyContexts {
		if item.OwnerID == owner && item.ID == record.ContextID && item.Agreement == domain.FluencyAgrees {
			s.studyFluencyResponses = append(s.studyFluencyResponses, StudyFluencyResponse{
				ID: fmt.Sprintf("fixture-fluency-response-%d", len(s.studyFluencyResponses)+1), OwnerID: owner,
				ContextID: record.ContextID, Response: record.Response, RespondedAt: record.RespondedAt.UTC(),
			})
			s.noteStudyActionLocked(owner, s.contextLanguageLocked(owner, item.ProgressID))
			return nil
		}
	}
	return errNotFound
}

// ListStudyFluencyResponses returns a context's answers, oldest first.
func (s *Store) ListStudyFluencyResponses(_ context.Context, owner, contextID string) ([]StudyFluencyResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var responses []StudyFluencyResponse
	for _, item := range s.studyFluencyResponses {
		if item.OwnerID == owner && item.ContextID == contextID {
			responses = append(responses, item)
		}
	}
	return responses, nil
}

// SeedMatureStudyWord puts a word in study as already mature, with its Study
// material, so a browser fixture can show Fluency without weeks of reviews. The
// word is on a 30-day schedule, due long after now.
func (s *Store) SeedMatureStudyWord(owner string, identity domain.StudyItem, content domain.StudyMaterialReadyContent, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	materialID := fmt.Sprintf("fixture-study-material-%d", len(s.studyMaterial)+1)
	s.studyMaterial = append(s.studyMaterial, domain.StudyMaterial{
		ID: materialID, OwnerID: owner, StudyItem: identity, State: domain.StudyMaterialReady,
		BookID: content.BookID, AnalysisRunID: content.AnalysisRunID, CorpusID: content.CorpusID,
		SentenceOrdinal: content.SentenceOrdinal, TokenOrdinal: content.TokenOrdinal,
		Sentence: content.Sentence, TargetWord: content.TargetWord, Gloss: content.Gloss,
		SentenceTranslation: content.SentenceTranslation, SentenceTranslationTargets: content.SentenceTranslationTargets,
		Cited: content.Cited.Clone(), Passage: content.Passage,
		CreatedAt: now, UpdatedAt: now,
	})
	id := s.nextStudyProgressIDLocked()
	s.studyProgress = append(s.studyProgress, domain.StudyProgress{
		ID: id, OwnerID: owner, StudyItem: identity, MaterialID: materialID,
		IntroducedAt: now.Add(-40 * 24 * time.Hour), LearnedMeaning: content.Gloss, LearnedCitations: content.Cited.Clone(),
		Memory: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(30 * 24 * time.Hour), Stability: 30, Difficulty: 5,
			ScheduledDays: 30, Reps: 6, LastReview: now.Add(-24 * time.Hour),
		},
		CreatedAt: now, UpdatedAt: now,
	})
	return id
}

// SeedFluencyContext stores a ready Fluency context for a word, for a browser
// fixture.
func (s *Store) SeedFluencyContext(owner, progressID string, record domain.FluencyContextRecord) error {
	record.ProgressID = progressID
	return s.RecordStudyFluencyContext(context.Background(), owner, record)
}

// attachFluencyResponsesLocked sets a context's answers, oldest first, and when
// it was last answered. The caller holds s.mu.
func (s *Store) attachFluencyResponsesLocked(owner string, item *domain.FluencyContext) {
	for _, response := range s.studyFluencyResponses {
		if response.OwnerID != owner || response.ContextID != item.ID {
			continue
		}
		item.Responses = append(item.Responses, domain.FluencyResponseEvent{Response: response.Response, At: response.RespondedAt})
		if response.RespondedAt.After(item.LastResponseAt) {
			item.LastResponseAt = response.RespondedAt
		}
	}
	sort.SliceStable(item.Responses, func(i, j int) bool { return item.Responses[i].At.Before(item.Responses[j].At) })
}

// contextLanguageLocked is the study language of the word a context belongs to.
// The caller holds s.mu.
func (s *Store) contextLanguageLocked(owner, progressID string) string {
	if progress := s.progressByIDLocked(owner, progressID); progress != nil {
		return progress.Language
	}
	return ""
}

// StudyBookInCorpus reports whether the Book is still in My Books. A Book the
// fixture does not know (a seeded Fluency source) counts as in the Corpus.
func (s *Store) StudyBookInCorpus(_ context.Context, owner, bookID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fixtureBookActiveLocked(owner, bookID), nil
}
