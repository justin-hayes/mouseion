package fixtures

// Contract status: contractual. Review-context reads and writes must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyReviewContexts returns the learner's Review contexts, oldest first:
// all of a language's, or of one word when progressID is not empty. An unused
// agreeing context whose sentence changed under an Analysis update, whose
// Learned meaning changed after it was created, whose token no longer
// identifies the word or whose token is not Eligible vocabulary is removed, so
// its occurrence can be assessed again (ADR 0157 §10, ADR 0180 §1). A used
// context stays as history.
func (s *Store) ListStudyReviewContexts(_ context.Context, owner, language, progressID string) ([]domain.ReviewContext, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listStudyReviewContextsLocked(owner, language, progressID), nil
}

// listStudyReviewContextsLocked is ListStudyReviewContexts for a caller holding
// s.mu.
func (s *Store) listStudyReviewContextsLocked(owner, language, progressID string) []domain.ReviewContext {
	words := map[string]bool{}
	for _, item := range s.studyProgress {
		if item.OwnerID == owner && (language == "" || item.Language == language) {
			words[item.ID] = true
		}
	}
	used := s.usedReviewContextsLocked(owner)
	var contexts []domain.ReviewContext
	kept := s.studyReviewContexts[:0]
	for i := range s.studyReviewContexts {
		item, keep, visible := s.applyReviewContextRulesLocked(owner, words, used, progressID, s.studyReviewContexts[i])
		if !keep {
			continue
		}
		kept = append(kept, item)
		if visible {
			contexts = append(contexts, item)
		}
	}
	s.studyReviewContexts = kept
	sort.SliceStable(contexts, func(i, j int) bool {
		if !contexts[i].CreatedAt.Equal(contexts[j].CreatedAt) {
			return contexts[i].CreatedAt.Before(contexts[j].CreatedAt)
		}
		return contexts[i].ID < contexts[j].ID
	})
	return contexts
}

// checkedReviewContextLocked decides one unused agreeing context against the
// sentence holding its token now and the meaning it was judged against: it
// moves an unchanged sentence onto the new analysis, or reports that the
// context must be removed so its occurrence can be assessed again. The caller
// holds s.mu.
func (s *Store) checkedReviewContextLocked(owner string, item domain.ReviewContext) (bool, domain.ReviewContext) {
	if s.reviewContextMeaningStaleLocked(owner, item) {
		return true, item
	}
	located, err := s.studyLocatorLocked(owner, item.Source())
	if err != nil {
		return true, item
	}
	occurrence, ok := s.studyOccurrenceAtLocatorLocked(owner, located)
	if !ok {
		return true, item
	}
	if !s.reviewContextCurrentTokenUsableLocked(owner, item, occurrence) {
		return true, item
	}
	current := domain.StudySentence{
		Occurrence: studyOccurrenceRef(occurrence),
		Text:       occurrence.SentenceText,
	}
	ref, action := domain.ReviewStudySentence(domain.StudySentenceEvidence{
		Source: located, Current: current.Occurrence, Sentence: item.Sentence, CurrentSentence: current.Text,
	})
	switch action {
	case domain.StudyRefreshNone:
		return false, item
	case domain.StudyRefreshRefresh:
		return true, item
	case domain.StudyRefreshRelocate:
		item.AnalysisRunID, item.CorpusID = ref.AnalysisRunID, ref.CorpusID
		item.SentenceOrdinal, item.TokenOrdinal = ref.SentenceOrdinal, ref.TokenOrdinal
	}
	return false, item
}

// reviewContextCurrentTokenUsableLocked reports whether the current token
// still identifies the context's word and, for a word, is Eligible vocabulary
// under the one domain rule (ADR 0157 §10, ADR 0180 §1). An Idiom's occurrence
// is a matched word, never the headword, so eligibility leaves it alone. The
// caller holds s.mu.
func (s *Store) reviewContextCurrentTokenUsableLocked(owner string, item domain.ReviewContext, occurrence domain.LemmaReviewOccurrence) bool {
	progress := s.progressByIDLocked(owner, item.ProgressID)
	if progress == nil {
		return false
	}
	word := progress.StudyItem
	identity, resolves := s.resolvedStudyIdentityLocked(owner, occurrence.BookID, word.Language, occurrence)
	if !domain.StudyOccurrenceIdentifies(word, !resolves, identity.CanonicalLemma, occurrence.UPOS) {
		return false
	}
	if word.IsIdiom() {
		return true
	}
	return domain.OccurrenceEligible(word.Language, identity.CanonicalLemma, occurrence.UPOS, occurrence.Dependency)
}

// applyReviewContextRulesLocked applies the store's scope and usability rules to one
// context: keep reports whether the stored row stays, and visible whether the
// read returns it. An unused agreeing context whose sentence, meaning, token
// identity or eligibility changed is removed. The caller holds s.mu.
func (s *Store) applyReviewContextRulesLocked(owner string, words, used map[string]bool, progressID string, item domain.ReviewContext) (kept domain.ReviewContext, keep, visible bool) {
	if item.OwnerID != owner || !words[item.ProgressID] {
		return item, true, false
	}
	if progressID != "" && item.ProgressID != progressID {
		return item, true, false
	}
	item.Used = used[item.ID]
	var retired []domain.StudyOccurrenceRef
	if progress := s.progressByIDLocked(owner, item.ProgressID); progress != nil {
		retired = s.retiredLocked(owner, func(r domain.StudyReport) bool { return r.StudyItem == progress.StudyItem })
	}
	item.Retired = domain.RetiredStudyOccurrence(retired, item.Source())
	item.SentenceTranslationTargets = append([]string{}, item.SentenceTranslationTargets...)
	item.Cited = item.Cited.Clone()
	if !item.Used && item.Agreement == domain.LearnedMeaningAgrees {
		remove, adjusted := s.checkedReviewContextLocked(owner, item)
		if remove {
			return item, false, false
		}
		item = adjusted
	}
	return item, true, true
}

// reviewContextMeaningStaleLocked reports whether an agreeing context's
// agreement was judged against a Learned meaning that a refresh or a corrected
// re-introduction has since replaced. The caller holds s.mu.
func (s *Store) reviewContextMeaningStaleLocked(owner string, item domain.ReviewContext) bool {
	progress := s.progressByIDLocked(owner, item.ProgressID)
	if progress == nil {
		return false
	}
	changedAt := progress.MeaningRefreshedAt
	if progress.CorrectedAt.After(changedAt) {
		changedAt = progress.CorrectedAt
	}
	return !changedAt.IsZero() && item.CreatedAt.Before(changedAt)
}

// NextStudyReviewContext returns the next usable Review context of a word:
// ready (agreeing, unused, not retired) and in Read text now
// (ADR 0157 §5, spec #3349), in rank order (domain.NextReadyReviewContext). ok
// is false when the word has none.
func (s *Store) NextStudyReviewContext(ctx context.Context, owner string, progress domain.StudyProgress, language string) (domain.ReviewContext, bool, error) {
	contexts, err := s.ListStudyReviewContexts(ctx, owner, "", progress.ID)
	if err != nil {
		return domain.ReviewContext{}, false, err
	}
	read, err := s.StudyReadText(ctx, owner, language)
	if err != nil {
		return domain.ReviewContext{}, false, err
	}
	shown, err := s.StudyEvidenceForms(ctx, owner, language)
	if err != nil {
		return domain.ReviewContext{}, false, err
	}
	next, ok := domain.NextReadyReviewContext(language, contexts, read, shown.Surfaces(progress.StudyItem))
	return next, ok, nil
}

// RecordStudyReviewContext stores one assessed occurrence of a word.
func (s *Store) RecordStudyReviewContext(_ context.Context, owner string, record domain.ReviewContextRecord) error {
	reason, ok := domain.ParseLearnedMeaningReason(string(record.Reason))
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
		if item.OwnerID == owner && reviewContextConflicts(item, record) {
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
		Form:                       record.Form, RankingStep: record.RankingStep,
		MatchedTokenOrdinals: append([]int{}, record.MatchedTokenOrdinals...),
		Cited:                record.Cited.Clone(), CreatedAt: time.Now().UTC(),
	})
	return nil
}

// reviewContextConflicts reports whether a stored context of the learner keeps
// the record from being stored: the word's occurrence is assessed once.
func reviewContextConflicts(item domain.ReviewContext, record domain.ReviewContextRecord) bool {
	return item.ProgressID == record.ProgressID &&
		item.AnalysisRunID == record.AnalysisRunID && item.SentenceOrdinal == record.SentenceOrdinal && item.TokenOrdinal == record.TokenOrdinal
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
