package fixtures

// Contract status: illustrative. The fixture store's remaining historical
// Primer card state serves the retired fixture snapshot until #4150 drops the
// Primer tables.

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixturePrimerCardRecord is one historical Primer card row in the fixture
// store: its owner plus the card record the retired snapshot reads.
type fixturePrimerCardRecord struct {
	OwnerID string
	Record  domain.StudyPrimerCardRecord
}

// SeedStudyPrimerCard gives the learner a historical Primer card with the given
// first answer.
func (s *Store) SeedStudyPrimerCard(owner, language string, identity domain.StudyItem, answer domain.StudyPrimerAnswer, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.studyPrimerCards = append(s.studyPrimerCards, fixturePrimerCardRecord{
		OwnerID: owner,
		Record: domain.StudyPrimerCardRecord{
			StudyItem:   domain.WordItem(canonicalization.NormalizeLanguage(language), identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator),
			StudyDay:    domain.StudyDay(at),
			FirstAnswer: answer,
		},
	})
}

// ListStudyPrimerCardRecords returns every historical Primer card record of the
// language with its Study day and first answer. The retired page snapshot still
// reads it until #4150 removes the Primer tables.
func (s *Store) ListStudyPrimerCardRecords(_ context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var records []domain.StudyPrimerCardRecord
	language = canonicalization.NormalizeLanguage(language)
	for _, card := range s.studyPrimerCards {
		if card.OwnerID == owner && canonicalization.NormalizeLanguage(card.Record.Language) == language {
			records = append(records, card.Record)
		}
	}
	return records, nil
}
