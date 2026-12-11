package fixtures

// Contract status: contractual. The Screening read must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088, ADR 0179).

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyScreeningCandidates reads the words a Screening page may offer
// (ADR 0179 §3): the effective vocabulary identities with at least one
// occurrence in the fixture store's Read text, with their Personal
// analyzed-Book occurrences and the surface forms the frequency floor sums.
//
// The fixture store's Read text is the whole of every Book it can quote, so an
// occurrence in a seeded Book is met in Read text. A seeded Study candidate
// with no occurrence behind it is not: the word was never met. The domain
// orders the words and decides the rest.
func (s *Store) ListStudyScreeningCandidates(ctx context.Context, owner, language string) ([]domain.StudyScreeningCandidate, error) {
	language = canonicalization.NormalizeLanguage(language)
	tallies := s.screeningTalliesLocked(owner, language)
	identities := make([]domain.StudyItem, 0, len(tallies))
	for identity := range tallies {
		identities = append(identities, identity)
	}
	forms, err := s.ListStudyFrequencyForms(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	screening := make([]domain.StudyScreeningCandidate, 0, len(tallies))
	for identity, candidate := range tallies {
		candidate.Forms = distinctForms(forms[identity])
		screening = append(screening, *candidate)
	}
	return screening, nil
}

// distinctForms keeps one of each surface form, as the PostgreSQL read's
// DISTINCT does, so both adapters state the same frequency inputs.
func distinctForms(forms []string) []string {
	seen := make(map[string]bool, len(forms))
	distinct := make([]string, 0, len(forms))
	for _, form := range forms {
		if seen[form] {
			continue
		}
		seen[form] = true
		distinct = append(distinct, form)
	}
	return distinct
}

// screeningScenarioWords are the words the browser Screening scenario adds to
// the fixture Book. The default fixture already has Haus and Hund occurrences,
// and the dictionary gives every one of these a German article.
var screeningScenarioWords = []string{"tisch", "fenster"}

// SeedScreeningScenario gives German four words the learner has met in Read
// text, with a small frequency table so the browser spec sees a stated order:
// Haus, Hund, Tisch, Fenster. It changes nothing outside its own fixture
// server.
func (s *Store) SeedScreeningScenario(owner string) {
	s.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if canonicalization.NormalizeLanguage(language) != "de" {
			return domain.StudyFrequencyTableFor(language)
		}
		return domain.StudyFrequencyTable{"haus": 5.0, "hund": 4.7, "tisch": 4.5, "fenster": 4.2}
	})
	for i, lemma := range screeningScenarioWords {
		s.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: owner, BookID: BookID, CorpusID: "fixture-corpus", AnalysisRunID: ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(100 + 10*i), EndOffset: int64(105 + 10*i),
			SentenceOrdinal: int64(5 + i), TokenOrdinal: 1, Surface: lemma, RawLemma: lemma,
			CanonicalLemma: lemma, UPOS: "NOUN", SentenceText: "Hier steht " + lemma + " im Satz.",
		})
	}
}

// screeningTalliesLocked counts each identity's occurrences across the
// language's seeded Books. Every Book the store can quote contributes; a
// seeded candidate with no occurrence is absent.
func (s *Store) screeningTalliesLocked(owner, language string) map[domain.StudyItem]*domain.StudyScreeningCandidate {
	s.mu.Lock()
	defer s.mu.Unlock()
	tallies := map[domain.StudyItem]*domain.StudyScreeningCandidate{}
	for _, book := range s.books {
		if book.Source.OwnerID != owner || canonicalization.NormalizeLanguage(book.Source.Language) != language || book.BookID == "" {
			continue
		}
		for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, book.BookID)] {
			identity, counts := s.effectiveStudyIdentityLocked(owner, book.BookID, language, occurrence)
			if !counts {
				continue
			}
			candidate := tallies[identity]
			if candidate == nil {
				candidate = &domain.StudyScreeningCandidate{StudyItem: identity, InReadText: true}
				tallies[identity] = candidate
			}
			candidate.Occurrences++
		}
	}
	return tallies
}
