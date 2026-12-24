package fixtures

// Contract status: contractual. Study corrections (ADR 0134 §6) must match the
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyOccurrences returns the occurrences that resolve to the word's
// identity under current evidence: the analyzed Books' seeded occurrences with
// the learner's corrections and exclusions applied, and the occurrence a
// browser fixture seeds a candidate without a Book from. An occurrence
// domain.OccurrenceEligible rejects, such as a separable particle, does not
// resolve to the identity; a seeded candidate source carries no token
// dependency and stays as it is.
func (s *Store) ListStudyOccurrences(_ context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var refs []domain.StudyOccurrenceRef
	for _, book := range s.books {
		if book.Source.OwnerID != owner || book.Source.Language != identity.Language || book.BookID == "" {
			continue
		}
		for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, book.BookID)] {
			effective, counts := s.effectiveStudyIdentityLocked(owner, book.BookID, identity.Language, occurrence)
			if counts && effective == identity {
				refs = append(refs, occurrence.StudyRef())
			}
		}
	}
	for _, item := range s.studyCandidates {
		if item.owner == owner && item.StudyItem == identity {
			refs = append(refs, s.fixtureStudySourceForLanguageLocked(owner, identity.Language))
		}
	}
	return refs, nil
}

// FindStudyOccurrences returns the occurrences that decide a correction check:
// the source when it still resolves to the identity, else one Eligible
// occurrence.
func (s *Store) FindStudyOccurrences(ctx context.Context, owner string, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	valid, err := s.ListStudyOccurrences(ctx, owner, identity)
	if err != nil {
		return nil, err
	}
	return domain.StudyEvidenceWitnesses(valid, source), nil
}

// SupersedeStudyMaterial replaces a word's current Study material after a
// correction. A record that is missing, foreign or already superseded is
// domain.ErrNotFound.
func (s *Store) SupersedeStudyMaterial(_ context.Context, owner, materialID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.ID == materialID && !s.studySuperseded[item.ID] {
			if s.studySuperseded == nil {
				s.studySuperseded = map[string]bool{}
			}
			s.studySuperseded[item.ID] = true
			for _, refresh := range s.studyMaterial {
				if refresh.RefreshOfID == materialID && !s.studySuperseded[refresh.ID] {
					s.studySuperseded[refresh.ID] = true
				}
			}
			return nil
		}
	}
	return errNotFound
}

// SetStudyWordWithdrawn withdraws a word by a correction at now, or returns it
// when withdrawn is false. Its progress is kept either way.
func (s *Store) SetStudyWordWithdrawn(_ context.Context, owner, progressID string, withdrawn bool, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		if item := &s.studyProgress[i]; item.OwnerID == owner && item.ID == progressID {
			changed := item.Withdrawn != withdrawn
			item.Withdrawn, item.WithdrawnReason = withdrawn, ""
			if withdrawn && changed {
				return s.removeStudyDayPlanItemsForIdentityLocked(owner, item.Language, item.StudyItem, domain.StudyDayPlanRemovedWithdrawn, now)
			}
			return nil
		}
	}
	return errNotFound
}

// CompleteStudyReintroductions moves each word whose replacement Study
// material is ready onto it, with the new Gloss as its learned meaning and the
// word marked corrected at now. A word whose replacement material cannot be
// prepared is withdrawn. The FSRS state is untouched.
//
//nolint:gocognit // one pass applies each reintroduction and handles a withdrawal error.
func (s *Store) CompleteStudyReintroductions(_ context.Context, owner, language string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		item := &s.studyProgress[i]
		if item.OwnerID != owner || item.Language != language || item.Withdrawn {
			continue
		}
		for _, material := range s.studyMaterial {
			if material.OwnerID != owner || material.StudyItem != item.StudyItem || s.studySuperseded[material.ID] || material.ID == item.MaterialID || material.IsRefresh() {
				continue
			}
			switch material.State {
			case domain.StudyMaterialReady:
				item.MaterialID, item.LearnedMeaning, item.CorrectedAt, item.UpdatedAt = material.ID, material.Gloss, now.UTC(), now.UTC()
				item.LearnedCitations = material.Cited.Clone()
			case domain.StudyMaterialUnpreparable:
				if err := s.withdrawUnpreparableLocked(owner, item, now); err != nil {
					return err
				}
			case domain.StudyMaterialPending:
			}
		}
	}
	return nil
}

// withdrawUnpreparableLocked withdraws a word whose replacement material cannot
// be prepared, removing its active plan entries with reason withdrawn, with the
// reason "no suitable context left" when its contexts were reported as
// unsuitable. The caller holds s.mu.
func (s *Store) withdrawUnpreparableLocked(owner string, item *domain.StudyProgress, now time.Time) error {
	item.Withdrawn, item.UpdatedAt = true, now.UTC()
	if s.hasRetiringReportLocked(owner, item.ID) {
		item.WithdrawnReason = domain.StudyWithdrawnNoSuitableContext
	}
	return s.removeStudyDayPlanItemsForIdentityLocked(owner, item.Language, item.StudyItem, domain.StudyDayPlanRemovedWithdrawn, now)
}

// StudyOccurrenceLocator completes an occurrence with its locator. A token the
// analyses do not hold is domain.ErrNotFound.
func (s *Store) StudyOccurrenceLocator(_ context.Context, owner string, ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.studyLocatorLocked(owner, ref)
}

// studyLocatorLocked completes an occurrence with its locator. The caller holds
// s.mu.
func (s *Store) studyLocatorLocked(owner string, ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
	for key, occurrences := range s.lemmaOccurrences {
		if !strings.HasPrefix(key, owner+"\x00") {
			continue
		}
		for _, occurrence := range occurrences {
			if occurrence.AnalysisRunID == ref.AnalysisRunID && occurrence.CorpusID == ref.CorpusID &&
				occurrence.SentenceOrdinal == ref.SentenceOrdinal && occurrence.TokenOrdinal == ref.TokenOrdinal {
				ref.UnitID, ref.StartOffset, ref.EndOffset = occurrence.SourceDocumentID, occurrence.StartOffset, occurrence.EndOffset
				return ref, nil
			}
		}
	}
	// The fixture keeps only the current run's occurrences, so an occurrence an
	// Analysis update moved to another run is found by the locator recorded
	// when it moved.
	if alias, ok := s.studyLocatorAliases[studyLocatorKey(owner, ref.AnalysisRunID, ref.CorpusID, ref.SentenceOrdinal, ref.TokenOrdinal)]; ok {
		return alias, nil
	}
	return domain.StudyOccurrenceRef{}, errNotFound
}

// studyLocatorKey identifies one stored occurrence's place in its run.
func studyLocatorKey(owner, run, corpus string, sentence, token int64) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%d", owner, run, corpus, sentence, token)
}

// StudyOccurrenceSentence returns the token at an occurrence's locator with the
// sentence holding it. A token no seeded analysis holds is domain.ErrNotFound.
func (s *Store) StudyOccurrenceSentence(_ context.Context, owner string, ref domain.StudyOccurrenceRef) (domain.StudySentence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.studyOccurrenceSentenceLocked(owner, ref)
}

// studyOccurrenceSentenceLocked returns the token at an occurrence's locator
// with the sentence holding it. The caller holds s.mu.
func (s *Store) studyOccurrenceSentenceLocked(owner string, ref domain.StudyOccurrenceRef) (domain.StudySentence, error) {
	occurrence, ok := s.studyOccurrenceAtLocatorLocked(owner, ref)
	if !ok {
		return domain.StudySentence{}, errNotFound
	}
	return domain.StudySentence{
		Occurrence: occurrence.StudyRef(),
		Text:       occurrence.SentenceText,
	}, nil
}

// studyOccurrenceAtLocatorLocked finds the seeded occurrence at a located
// ref's token: the same Book, unit and source span, selecting the target token
// by its ordinal or, when the current span lacks that ordinal, its span rank
// (clamped to the last word), matching the current-token query of a shared span
// (ADR 0150). The caller holds s.mu.
func (s *Store) studyOccurrenceAtLocatorLocked(owner string, ref domain.StudyOccurrenceRef) (domain.LemmaReviewOccurrence, bool) {
	matches := s.studyOccurrencesAtLocatorLocked(owner, ref)
	if len(matches) == 0 {
		return domain.LemmaReviewOccurrence{}, false
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].SentenceOrdinal != matches[j].SentenceOrdinal {
			return matches[i].SentenceOrdinal < matches[j].SentenceOrdinal
		}
		return matches[i].TokenOrdinal < matches[j].TokenOrdinal
	})
	return occurrenceAtTargetToken(matches, ref.TokenOrdinal), true
}

// studyOccurrencesAtLocatorLocked returns the seeded occurrences at a located
// ref's Book, unit and source span. The caller holds s.mu.
func (s *Store) studyOccurrencesAtLocatorLocked(owner string, ref domain.StudyOccurrenceRef) []domain.LemmaReviewOccurrence {
	var matches []domain.LemmaReviewOccurrence
	for key, occurrences := range s.lemmaOccurrences {
		if !strings.HasPrefix(key, owner+"\x00") {
			continue
		}
		for _, occurrence := range occurrences {
			if occurrence.BookID != ref.BookID || occurrence.SourceDocumentID != ref.UnitID ||
				occurrence.StartOffset != ref.StartOffset || occurrence.EndOffset != ref.EndOffset {
				continue
			}
			matches = append(matches, occurrence)
		}
	}
	return matches
}

// occurrenceAtTargetToken selects the span occurrence at tokenOrdinal, or the
// one at its rank when the current span lacks that ordinal, clamped to the last
// word.
func occurrenceAtTargetToken(matches []domain.LemmaReviewOccurrence, tokenOrdinal int64) domain.LemmaReviewOccurrence {
	for _, occurrence := range matches {
		if occurrence.TokenOrdinal == tokenOrdinal {
			return occurrence
		}
	}
	rank := 0
	for _, occurrence := range matches {
		if occurrence.TokenOrdinal < tokenOrdinal {
			rank++
		}
	}
	if rank >= len(matches) {
		rank = len(matches) - 1
	}
	return matches[rank]
}

// RelocateStudyMaterial names the occurrence a word's ready, current material
// now comes from. The sentence, Gloss and translation are kept.
func (s *Store) RelocateStudyMaterial(_ context.Context, owner, materialID string, ref domain.StudyOccurrenceRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyMaterial {
		item := &s.studyMaterial[i]
		if item.OwnerID == owner && item.ID == materialID && item.State == domain.StudyMaterialReady && !s.studySuperseded[item.ID] {
			item.AnalysisRunID, item.CorpusID, item.SentenceOrdinal, item.TokenOrdinal = ref.AnalysisRunID, ref.CorpusID, ref.SentenceOrdinal, ref.TokenOrdinal
			return nil
		}
	}
	return errNotFound
}

// SetStudyMaterialEvidence records the occurrences a preparation attempt saw
// on a pending record.
func (s *Store) SetStudyMaterialEvidence(_ context.Context, owner, materialID, evidence string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyMaterial {
		item := &s.studyMaterial[i]
		if item.OwnerID == owner && item.ID == materialID && item.State == domain.StudyMaterialPending {
			item.EvidenceFingerprint = evidence
			return nil
		}
	}
	return errNotFound
}
