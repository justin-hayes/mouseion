package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureLookup is one stored Lookup and the Device that sent it.
type fixtureLookup struct {
	owner, deviceID string
	lookup          domain.Lookup
	resolution      domain.LookupResolution
	// analysed is whether the Book had an analysis in effect when the Lookup was
	// resolved. A resolution made without one is stale once the Book is analysed.
	analysed bool
}

// RecordLookups stores the batch's Lookups as the Postgres store does: one
// Lookup per owner, digest, word and looked-up time, the rest duplicates. The
// batch's documents are registered first. A dismissed digest's Lookups are
// dropped and counted as accepted.
func (s *Store) RecordLookups(_ context.Context, owner, deviceID string, batch domain.LookupBatch, at time.Time) (domain.LookupReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, document := range batch.Documents {
		s.registerKosyncDocumentLocked(owner, deviceID, document, at)
	}
	var receipt domain.LookupReceipt
	for _, l := range batch.Lookups {
		if s.kosyncProgress[kosyncKey{owner, l.Digest}].dismissed {
			receipt.Accepted++
			continue
		}
		if slices.ContainsFunc(s.lookups, func(stored fixtureLookup) bool {
			return stored.owner == owner && stored.lookup.Digest == l.Digest && stored.lookup.Word == l.Word && stored.lookup.LookedUpAt.Equal(l.LookedUpAt)
		}) {
			receipt.Duplicates++
			continue
		}
		s.lookups = append(s.lookups, fixtureLookup{owner: owner, deviceID: deviceID, lookup: l})
		receipt.Accepted++
	}
	return receipt, nil
}

// BookLookups lists the Lookups of the owner's Book's linked digests, newest
// first, limit of them after skipping offset, and whether more follow.
func (s *Store) BookLookups(_ context.Context, owner, bookID string, offset, limit int) (domain.BookLookupsPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []domain.BookLookup
	for _, stored := range s.lookups {
		if book, linked := s.linkedBookLocked(owner, stored.lookup.Digest); stored.owner == owner && linked && book == bookID {
			all = append(all, domain.BookLookup{Lookup: stored.lookup, DeviceName: s.deviceNames[stored.deviceID], Resolution: s.currentResolutionLocked(owner, bookID, stored)})
		}
	}
	slices.SortStableFunc(all, func(a, b domain.BookLookup) int { return b.LookedUpAt.Compare(a.LookedUpAt) })
	if offset > len(all) {
		offset = len(all)
	}
	all = all[offset:]
	page := domain.BookLookupsPage{More: len(all) > limit}
	if page.More {
		all = all[:limit]
	}
	page.Lookups = all
	return page, nil
}

// currentResolutionLocked is the stored resolution, or none when it was made
// against another analysis of the Book than the one in effect now.
func (s *Store) currentResolutionLocked(owner, bookID string, stored fixtureLookup) domain.LookupResolution {
	if stored.resolution.Tried && stored.analysed != s.analysisInEffectLocked(owner, bookID) {
		return domain.LookupResolution{}
	}
	return stored.resolution
}

// analysisInEffectLocked reports whether the Book has a published analysis.
func (s *Store) analysisInEffectLocked(owner, bookID string) bool {
	book, err := s.bookDetailLocked(owner, bookID)
	return err == nil && book.Classification().AnalysisInEffect()
}

// SeedBookLookups links the Document digest to the Book and stores the Lookups
// as sent by a Device named deviceName, for browser scenarios.
func (s *Store) SeedBookLookups(owner, bookID, digest, deviceName string, lookups []domain.Lookup) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deviceNames == nil {
		s.deviceNames = map[string]string{}
	}
	deviceID := "seeded-device-" + deviceName
	s.deviceNames[deviceID] = deviceName
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkAutomatic, time.Now())
	for _, l := range lookups {
		l.Digest = digest
		s.lookups = append(s.lookups, fixtureLookup{owner: owner, deviceID: deviceID, lookup: l})
	}
}

// ResolveBookLookups resolves the Book's Lookups that are not resolved yet, as
// the Postgres store does where the fixtures can: a Book with no text or no
// analysis leaves them unresolved for that reason, and a context found in no
// unit or in several leaves them not found or ambiguous. The fixtures hold no
// analysed words, so a context found once is not found either, unless the
// resolution was seeded.
func (s *Store) ResolveBookLookups(_ context.Context, owner, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	book, err := s.bookDetailLocked(owner, bookID)
	if err != nil {
		return err
	}
	var units []*domain.LookupText
	for _, seeded := range s.bookTexts {
		if seeded.owner == owner && seeded.bookID == bookID {
			for _, unit := range seeded.units {
				units = append(units, domain.NewLookupText(unit.Text))
			}
		}
	}
	for i, stored := range s.lookups {
		if linked, ok := s.linkedBookLocked(owner, stored.lookup.Digest); stored.owner != owner || !ok || linked != bookID || s.currentResolutionLocked(owner, bookID, stored).Tried {
			continue
		}
		s.lookups[i].resolution = domain.LookupResolution{Tried: true, Reason: unresolvedReason(book, units, stored.lookup)}
		s.lookups[i].analysed = book.Classification().AnalysisInEffect()
	}
	return nil
}

// unresolvedReason is why a Lookup of the Book is not resolved.
func unresolvedReason(book domain.MyBook, units []*domain.LookupText, lookup domain.Lookup) domain.LookupUnresolvedReason {
	switch {
	case book.Acquired == nil:
		return domain.LookupNoText
	case !book.Classification().AnalysisInEffect():
		return domain.LookupNoAnalysis
	}
	matches := 0
	for _, unit := range units {
		matches += len(unit.Matches(lookup.ContextBefore, lookup.Surface(), lookup.ContextAfter))
	}
	if matches > 1 {
		return domain.LookupAmbiguous
	}
	return domain.LookupNotFound
}

// SeedLookupResolution stores the resolution of the owner's Lookup, as the
// resolve job would, for browser scenarios.
func (s *Store) SeedLookupResolution(owner, digest, word string, lookedUpAt time.Time, resolution domain.LookupResolution) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, stored := range s.lookups {
		if stored.owner == owner && stored.lookup.Digest == digest && stored.lookup.Word == word && stored.lookup.LookedUpAt.Equal(lookedUpAt) {
			s.lookups[i].resolution = resolution
			bookID, _ := s.linkedBookLocked(owner, digest)
			s.lookups[i].analysed = s.analysisInEffectLocked(owner, bookID)
		}
	}
}
