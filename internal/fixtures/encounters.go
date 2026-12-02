package fixtures

// Contract status: illustrative. Canned reading state for browser scenarios;
// not held to internal/storecontract parity (ADR 0088).

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureEncounter is how many Encounters one Book's reading gave one
// vocabulary identity. The fixture store has no analysed corpus to derive them
// from, so a scenario seeds the counts its Read spans stand for.
type fixtureEncounter struct {
	owner, bookID string
	identity      domain.LookupIdentity
	count         int64
}

// SeededEncounter is one identity's canned Encounter count in a Book.
type SeededEncounter struct {
	CanonicalLemma, UPOS, LexicalDiscriminator string
	Count                                      int64
}

// SeedBookEncounters records the Encounters the Book's reading gives, keyed by
// effective vocabulary identity in the named study language.
func (s *Store) SeedBookEncounters(owner, bookID, language string, seeded []SeededEncounter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, encounter := range seeded {
		s.encounters = append(s.encounters, fixtureEncounter{
			owner: owner, bookID: bookID,
			identity: domain.LookupIdentity{
				Language: language, CanonicalLemma: encounter.CanonicalLemma, UPOS: encounter.UPOS, LexicalDiscriminator: encounter.LexicalDiscriminator,
			},
			count: encounter.Count,
		})
	}
}

// BookEncounters is how many times the learner met each effective vocabulary
// identity while reading the Book, from the scenario's seeded counts. It is
// Book-scoped and display only.
func (s *Store) BookEncounters(_ context.Context, owner, language, bookID string) (map[domain.LookupIdentity]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	counts := make(map[domain.LookupIdentity]int64)
	for _, encounter := range s.encounters {
		if encounter.owner == owner && encounter.bookID == bookID && encounter.identity.Language == language {
			counts[encounter.identity] += encounter.count
		}
	}
	return counts, nil
}
