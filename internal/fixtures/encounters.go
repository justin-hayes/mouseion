package fixtures

// Contract status: illustrative. Canned reading state for browser scenarios;
// not held to internal/storecontract parity (ADR 0088).

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureEncounter is how many Encounters one Book's reading gave one
// vocabulary identity, with when it was first and last met and when each
// occurrence was last met. The fixture store has no analysed corpus to derive
// them from, so a scenario seeds what its Read spans stand for.
type fixtureEncounter struct {
	owner, bookID  string
	identity       domain.LookupIdentity
	count          int64
	first, last    time.Time
	occurrenceLast map[domain.EncounterOccurrenceKey]time.Time
}

// SeededEncounter is one identity's canned Encounter history in a Book.
type SeededEncounter struct {
	CanonicalLemma       string
	UPOS                 domain.UPOS
	LexicalDiscriminator string
	Count                int64
	// First and Last are when the Book's reading first and last met the word,
	// zero when the scenario only needs the count.
	First, Last time.Time
	// Occurrences are the Book's occurrences the reading met, with each one's
	// last time. Empty when the scenario only needs counts and ages.
	Occurrences []SeededEncounterOccurrence
}

// SeededEncounterOccurrence is one occurrence's canned last Encounter.
type SeededEncounterOccurrence struct {
	UnitID     string
	Start, End int64
	Last       time.Time
}

// SeededLookupTotal is how many of the learner's Lookups resolved to one
// effective vocabulary identity, which the Concordance summary shows beside the
// Encounters.
type SeededLookupTotal struct {
	CanonicalLemma string
	UPOS           domain.UPOS
	Count          int64
}

// fixtureConcordanceLookup is one identity's seeded Lookup total.
type fixtureConcordanceLookup struct {
	owner    string
	identity domain.LookupIdentity
	count    int64
}

// SeedBookEncounters records the Encounters the Book's reading gives, keyed by
// effective vocabulary identity in the named study language.
func (s *Store) SeedBookEncounters(owner, bookID, language string, seeded []SeededEncounter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, encounter := range seeded {
		occurrenceLast := make(map[domain.EncounterOccurrenceKey]time.Time, len(encounter.Occurrences))
		for _, occurrence := range encounter.Occurrences {
			occurrenceLast[domain.EncounterOccurrenceKey{BookID: bookID, UnitID: occurrence.UnitID, Start: occurrence.Start, End: occurrence.End}] = occurrence.Last
		}
		s.encounters = append(s.encounters, fixtureEncounter{
			owner: owner, bookID: bookID,
			identity: domain.LookupIdentity{
				Language: language, CanonicalLemma: encounter.CanonicalLemma, UPOS: encounter.UPOS, LexicalDiscriminator: encounter.LexicalDiscriminator,
			},
			count:          encounter.Count,
			first:          encounter.First,
			last:           encounter.Last,
			occurrenceLast: occurrenceLast,
		})
	}
}

// SeedConcordanceLookups records how many of the learner's Lookups resolved to
// each effective vocabulary identity, which the Concordance summary shows beside
// the Encounters.
func (s *Store) SeedConcordanceLookups(owner, language string, seeded []SeededLookupTotal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, total := range seeded {
		s.concordanceLookups = append(s.concordanceLookups, fixtureConcordanceLookup{
			owner:    owner,
			identity: domain.LookupIdentity{Language: language, CanonicalLemma: total.CanonicalLemma, UPOS: total.UPOS},
			count:    total.Count,
		})
	}
}

// concordanceLookupTotal is how many of the owner's Lookups the scenario says
// resolved to one identity.
func (s *Store) concordanceLookupTotal(owner string, identity domain.LookupIdentity) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	identity.Headword = ""
	var total int64
	for _, seeded := range s.concordanceLookups {
		if seeded.owner == owner && seeded.identity == identity {
			total += seeded.count
		}
	}
	return total
}

// encounterCountsForBooks sums the seeded Reading Encounters of the owner's
// asked-for Books in the language, keyed by effective vocabulary identity.
func (s *Store) encounterCountsForBooks(owner, language string, bookIDs []string) map[domain.LookupIdentity]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	wanted := make(map[string]struct{}, len(bookIDs))
	for _, bookID := range bookIDs {
		wanted[bookID] = struct{}{}
	}
	counts := make(map[domain.LookupIdentity]int64)
	for _, encounter := range s.encounters {
		if encounter.owner != owner || encounter.identity.Language != language {
			continue
		}
		if _, ok := wanted[encounter.bookID]; !ok {
			continue
		}
		counts[encounter.identity] += encounter.count
	}
	return counts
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

// IdentityEncounters is what the learner's reading gave each asked-for identity
// across the scenario's Books, aggregated from the seeded Encounters. Identities
// with no seeded Encounter are absent. It never changes Study.
func (s *Store) IdentityEncounters(_ context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.identityEncountersLocked(owner, identities), nil
}

// identityEncountersLocked is IdentityEncounters for a caller holding s.mu.
func (s *Store) identityEncountersLocked(owner string, identities []domain.LookupIdentity) map[domain.LookupIdentity]domain.EncounterStats {
	requested := requestedSeededIdentities(identities)
	stats := make(map[domain.LookupIdentity]domain.EncounterStats)
	books := make(map[domain.LookupIdentity]map[string]struct{})
	for _, encounter := range s.encounters {
		recordSeededEncounter(stats, books, requested, owner, encounter)
	}
	for identity, stat := range stats {
		stat.BookCount = len(books[identity])
		stats[identity] = stat
	}
	return stats
}

// requestedSeededIdentities keys the asked-for identities by their
// Headword-free form, preserving the caller's key for the result.
func requestedSeededIdentities(identities []domain.LookupIdentity) map[domain.LookupIdentity]domain.LookupIdentity {
	requested := make(map[domain.LookupIdentity]domain.LookupIdentity, len(identities))
	for _, identity := range identities {
		original := identity
		identity.Headword = ""
		requested[identity] = original
	}
	return requested
}

// recordSeededEncounter adds one seeded Book encounter to the asked-for
// identities' running stats.
func recordSeededEncounter(stats map[domain.LookupIdentity]domain.EncounterStats, books map[domain.LookupIdentity]map[string]struct{}, requested map[domain.LookupIdentity]domain.LookupIdentity, owner string, encounter fixtureEncounter) {
	if encounter.owner != owner {
		return
	}
	identity := encounter.identity
	identity.Headword = ""
	original, ok := requested[identity]
	if !ok {
		return
	}
	stat := stats[original]
	if stat.OccurrenceLast == nil {
		stat.OccurrenceLast = make(map[domain.EncounterOccurrenceKey]time.Time)
	}
	stat.Count += encounter.count
	if stat.First.IsZero() || (!encounter.first.IsZero() && encounter.first.Before(stat.First)) {
		stat.First = encounter.first
	}
	if stat.Last.IsZero() || encounter.last.After(stat.Last) {
		stat.Last = encounter.last
	}
	for occurrence, last := range encounter.occurrenceLast {
		if previous, exists := stat.OccurrenceLast[occurrence]; !exists || last.After(previous) {
			stat.OccurrenceLast[occurrence] = last
		}
	}
	stats[original] = stat
	if books[original] == nil {
		books[original] = map[string]struct{}{}
	}
	books[original][encounter.bookID] = struct{}{}
}
