package fixtures

// Contract status: contractual. The Primer span read and card records must
// match internal/storecontract scenarios shared with PostgreSQL (ADR 0088,
// ADR 0178).

import (
	"context"
	"maps"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixturePrimerCardRecord is one historical Primer card row in the fixture
// store: its owner plus the card record selection reads.
type fixturePrimerCardRecord struct {
	OwnerID string
	Record  domain.StudyPrimerCardRecord
}

// SeedStudyPreScreen gives the learner a historical Primer card first answered
// Already known, so the word reads as a Pre-screened word.
func (s *Store) SeedStudyPreScreen(owner, language string, identity domain.StudyItem, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.studyPrimerCards = append(s.studyPrimerCards, fixturePrimerCardRecord{
		OwnerID: owner,
		Record: domain.StudyPrimerCardRecord{
			StudyItem:   domain.WordItem(canonicalization.NormalizeLanguage(language), identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator),
			StudyDay:    domain.StudyDay(at),
			FirstAnswer: domain.StudyPrimerAnswerAlreadyKnown,
		},
	})
}

// SeedStudyPrimerSignals gives the language a Primer span. The zero value,
// which is what an unseeded language has, offers none.
func (s *Store) SeedStudyPrimerSignals(owner, language, bookID string, words map[domain.StudyItem]domain.StudyPrimerSignal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.studyPrimerSignals == nil {
		s.studyPrimerSignals = map[string]domain.StudyPrimerSignals{}
	}
	signals := domain.StudyPrimerSignals{Source: domain.StudyPrimerSource{BookID: bookID}, Words: map[domain.StudyItem]domain.StudyPrimerSignal{}}
	for item, signal := range words {
		signals.Words[domain.WordItem(canonicalization.NormalizeLanguage(language), item.CanonicalLemma, item.UPOS, item.LexicalDiscriminator)] = signal
	}
	s.studyPrimerSignals[primerSignalsKey(owner, language)] = signals
}

func primerSignalsKey(owner, language string) string {
	return owner + "\x00" + canonicalization.NormalizeLanguage(language)
}

// StudyPrimerSignals is the seeded Primer span of the language's Primer source
// Book (ADR 0178 §3, ADR 0190 §2). The fixture records no Started Book Reading
// position, so a language with no seeded span has no Primer words; the seeded
// signals are returned whatever span is asked for.
func (s *Store) StudyPrimerSignals(_ context.Context, owner, language string, _ int) (domain.StudyPrimerSignals, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	signals := s.studyPrimerSignals[primerSignalsKey(owner, language)]
	signals.Words = maps.Clone(signals.Words)
	return signals, nil
}

// ListStudyPrimerCardRecords returns every historical Primer card record of the
// language with its Study day and first answer, the inputs Primer selection
// reads across Study days (ADR 0178 §5).
func (s *Store) ListStudyPrimerCardRecords(_ context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listStudyPrimerCardRecordsLocked(owner, canonicalization.NormalizeLanguage(language)), nil
}

// listStudyPrimerCardRecordsLocked is ListStudyPrimerCardRecords for a caller
// holding s.mu.
func (s *Store) listStudyPrimerCardRecordsLocked(owner, language string) []domain.StudyPrimerCardRecord {
	var records []domain.StudyPrimerCardRecord
	for _, card := range s.studyPrimerCards {
		if card.OwnerID == owner && canonicalization.NormalizeLanguage(card.Record.Language) == language {
			records = append(records, card.Record)
		}
	}
	return records
}

// primerSignalPlacement is where the seeded Primer span places a word for a
// card's reason: tier 1 (upcoming in the Current reading), naming the source
// Book. A word with no seeded signal is tier 3.
func (s *Store) primerSignalPlacement(owner, language string, item domain.StudyItem) domain.StudyPlacement {
	s.mu.Lock()
	defer s.mu.Unlock()
	signals := s.studyPrimerSignals[primerSignalsKey(owner, language)]
	signal, ok := signals.Words[item]
	if !ok || signals.Source.BookID == "" {
		return domain.StudyPlacementOf(item, domain.StudyReadingSignals{})
	}
	return domain.StudyPlacement{
		Tier:          domain.StudyTierUpcomingCurrent,
		UpcomingCount: signal.Count,
		BookID:        signals.Source.BookID,
	}
}
