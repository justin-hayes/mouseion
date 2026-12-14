package fixtures

// Contract status: contractual. A Pre-screened word's entry into study must
// match internal/storecontract scenarios shared with PostgreSQL (ADR 0088,
// ADR 0190).

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyPreScreenedWords reads every word a Primer card first answered
// Already known, with the facts entry decides on: Study progress, a cancelling
// resolved Lookup, and the word's occurrences in Read text (ADR 0190 §5). The
// fixture store's Read text is the whole of every Book it lists, so every
// seeded occurrence of a Book in the language is met.
func (s *Store) ListStudyPreScreenedWords(_ context.Context, owner, language string) ([]domain.StudyPreScreenedWord, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	words := make([]domain.StudyPreScreenedWord, 0)
	seen := make(map[domain.StudyItem]bool)
	for _, card := range s.studyPrimerCards {
		card.Language = canonicalization.NormalizeLanguage(card.Language)
		if card.OwnerID != owner || card.Language != language || card.FirstAnswer != domain.StudyPrimerAnswerAlreadyKnown || seen[card.StudyItem] {
			continue
		}
		seen[card.StudyItem] = true
		words = append(words, s.preScreenedWordLocked(owner, language, card.StudyItem))
	}
	sortPreScreenedWords(words)
	return words, nil
}

// RecordStudyPreScreenedEntrances stores the Pre-screened words that now enter
// study with the fixture store's transitions (ADR 0190 §5–§6): a superseded
// unpreparable placeholder, Mature progress at the shared spread's due time,
// and an Already-known event with source priming. A word whose current ready
// material quotes a read sentence keeps it. The recheck inside the store is the
// same domain rule the read exposes.
func (s *Store) RecordStudyPreScreenedEntrances(_ context.Context, owner, language string, identities []domain.StudyItem, now time.Time) ([]domain.StudyPreScreenedEntrance, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" || len(identities) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	eligible := s.eligiblePreScreenedLocked(owner, language, identities)
	if len(eligible) == 0 {
		return nil, nil
	}
	return s.writePreScreenedLocked(owner, language, eligible, now), nil
}

// eligiblePreScreenedLocked keeps the submitted words the entry recheck still
// accepts. The caller holds s.mu.
func (s *Store) eligiblePreScreenedLocked(owner, language string, identities []domain.StudyItem) []domain.StudyPreScreenedWord {
	eligible := make([]domain.StudyPreScreenedWord, 0, len(identities))
	seen := make(map[domain.StudyItem]bool)
	for _, identity := range identities {
		identity = domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)
		if identity.IsIdiom() || seen[identity] {
			continue
		}
		seen[identity] = true
		word := s.preScreenedWordLocked(owner, language, identity)
		if !s.alreadyKnownPrimerAnswerLocked(owner, language, identity) || s.studyDiscardedLocked(owner, identity) ||
			!domain.StudyPreScreenedEnters(word) {
			continue
		}
		eligible = append(eligible, word)
	}
	sortPreScreenedWords(eligible)
	return eligible
}

// writePreScreenedLocked stores the eligible words and reports their
// entrances. The caller holds s.mu.
func (s *Store) writePreScreenedLocked(owner, language string, eligible []domain.StudyPreScreenedWord, now time.Time) []domain.StudyPreScreenedEntrance {
	load := s.screeningReviewLoadLocked(owner, language)
	due := domain.SpreadStudyScreeningFirstReviews(len(eligible), load, now)
	entrances := make([]domain.StudyPreScreenedEntrance, 0, len(eligible))
	for i, word := range eligible {
		existing, hasMaterial := s.currentStudyMaterialLocked(owner, word.StudyItem)
		kept := hasMaterial && domain.StudyPreScreenedKeepsMaterial(existing, word.Occurrences)
		if hasMaterial && !kept {
			if s.studySuperseded == nil {
				s.studySuperseded = map[string]bool{}
			}
			s.studySuperseded[existing.ID] = true
		}
		materialID := fmt.Sprintf("fixture-study-material-%d", len(s.studyMaterial)+1)
		s.studyMaterial = append(s.studyMaterial, domain.StudyMaterial{
			ID: materialID, OwnerID: owner, StudyItem: word.StudyItem,
			State: domain.StudyMaterialUnpreparable, OmissionReason: domain.StudyOmissionScreening,
			CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
		})
		if s.studySuperseded == nil {
			s.studySuperseded = map[string]bool{}
		}
		s.studySuperseded[materialID] = true
		memory := domain.StudyAlreadyKnownMemory(domain.StudyMemory{}, now)
		memory.Due = due[i]
		progressID := s.nextStudyProgressIDLocked()
		s.studyProgress = append(s.studyProgress, domain.StudyProgress{
			ID: progressID, OwnerID: owner, StudyItem: word.StudyItem, MaterialID: materialID,
			IntroducedAt: now.UTC(), LearnedMeaning: word.CanonicalLemma, Memory: memory,
			CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
		})
		s.studyAlreadyKnown = append(s.studyAlreadyKnown, domain.StudyAlreadyKnownEvent{
			ID: fmt.Sprintf("fixture-study-already-known-%d", len(s.studyAlreadyKnown)+1), OwnerID: owner, StudyItem: word.StudyItem,
			ProgressID: progressID, MaterialID: materialID, Source: domain.StudyAlreadyKnownPriming,
			AnsweredAt: now.UTC(), StudyDay: domain.StudyDay(now),
		})
		entrances = append(entrances, domain.StudyPreScreenedEntrance{StudyItem: word.StudyItem, MaterialKept: kept})
	}
	s.noteStudyActionLocked(owner, language)
	return entrances
}

// preScreenedWordLocked reads one word's Pre-screened facts. The caller holds
// s.mu.
func (s *Store) preScreenedWordLocked(owner, language string, identity domain.StudyItem) domain.StudyPreScreenedWord {
	return domain.StudyPreScreenedWord{
		StudyItem:         identity,
		InStudy:           s.progressIndexLocked(owner, identity) >= 0,
		HasResolvedLookup: s.resolvedLookupOfLocked(owner, language, identity),
		Occurrences:       s.preScreenedOccurrencesLocked(owner, language, identity),
	}
}

// preScreenedOccurrencesLocked reads the word's occurrences in the language's
// seeded Books. The fixture's Read text is the whole of every Book it lists, so
// every seeded occurrence counts. The caller holds s.mu.
func (s *Store) preScreenedOccurrencesLocked(owner, language string, identity domain.StudyItem) []domain.StudyOccurrenceRef {
	var occurrences []domain.StudyOccurrenceRef
	for _, book := range s.books {
		if book.Source.OwnerID != owner || canonicalization.NormalizeLanguage(book.Source.Language) != language || book.BookID == "" {
			continue
		}
		for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, book.BookID)] {
			effective, counts := s.effectiveStudyIdentityLocked(owner, book.BookID, language, occurrence)
			if !counts || effective != identity {
				continue
			}
			occurrences = append(occurrences, domain.StudyOccurrenceRef{
				BookID: book.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
				SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
			})
		}
	}
	return occurrences
}

// currentStudyMaterialLocked reads the word's one current material, if any. The
// caller holds s.mu.
func (s *Store) currentStudyMaterialLocked(owner string, identity domain.StudyItem) (domain.StudyMaterial, bool) {
	for _, material := range s.studyMaterial {
		if material.OwnerID == owner && material.StudyItem == identity && !s.studySuperseded[material.ID] && !material.IsRefresh() {
			return material, true
		}
	}
	return domain.StudyMaterial{}, false
}

// sortPreScreenedWords orders words by identity, the order the entry spreads
// their due times in.
func sortPreScreenedWords(words []domain.StudyPreScreenedWord) {
	sort.SliceStable(words, func(i, j int) bool {
		a, b := words[i].StudyItem, words[j].StudyItem
		if a.CanonicalLemma != b.CanonicalLemma {
			return a.CanonicalLemma < b.CanonicalLemma
		}
		if a.UPOS != b.UPOS {
			return a.UPOS < b.UPOS
		}
		return a.LexicalDiscriminator < b.LexicalDiscriminator
	})
}
