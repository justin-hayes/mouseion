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
			all = append(all, domain.BookLookup{Lookup: stored.lookup, DeviceName: s.deviceNames[stored.deviceID]})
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
