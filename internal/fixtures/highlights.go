package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureHighlight is one stored Highlight and the Device that sent it.
type fixtureHighlight struct {
	owner, deviceID string
	highlight       domain.Highlight
}

// RecordHighlights stores the batch's Highlights as the Postgres store does: one
// Highlight per owner, digest and key, a later one replacing it but for the created time and the Device. The batch's
// documents are registered first. A dismissed digest's Highlights are dropped
// and counted as accepted. Deletes follow the upserts and count only the
// Highlights they remove.
func (s *Store) RecordHighlights(_ context.Context, owner, deviceID string, batch domain.HighlightBatch, at time.Time) (domain.HighlightReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, document := range batch.Documents {
		s.registerKosyncDocumentLocked(owner, deviceID, document, at)
	}
	var receipt domain.HighlightReceipt
	for _, h := range batch.Upserts {
		receipt.Upserted++
		if s.kosyncProgress[kosyncKey{owner, h.Digest}].dismissed {
			continue
		}
		stored := fixtureHighlight{owner: owner, deviceID: deviceID, highlight: h}
		replaced := false
		for i, existing := range s.highlights {
			if existing.owner == owner && existing.highlight.Digest == h.Digest && existing.highlight.Key == h.Key {
				// An edit keeps the created time and the Device that first sent it.
				stored.deviceID, stored.highlight.CreatedAt = existing.deviceID, existing.highlight.CreatedAt
				s.highlights[i], replaced = stored, true
				break
			}
		}
		if !replaced {
			s.highlights = append(s.highlights, stored)
		}
	}
	receipt.Deleted = s.deleteHighlightsLocked(owner, batch.Deletes)
	return receipt, nil
}

// deleteHighlightsLocked removes the owner's Highlights the deletes name and
// returns how many it removed.
func (s *Store) deleteHighlightsLocked(owner string, deletes []domain.HighlightDelete) int {
	removed := 0
	for _, d := range deletes {
		for i, existing := range s.highlights {
			if existing.owner == owner && existing.highlight.Digest == d.Digest && existing.highlight.Key == d.Key {
				s.highlights = append(s.highlights[:i], s.highlights[i+1:]...)
				removed++
				break
			}
		}
	}
	return removed
}

// BookHighlights lists the Highlights of the owner's Book's linked digests in
// reading order, limit of them after skipping offset, and whether more follow.
func (s *Store) BookHighlights(_ context.Context, owner, bookID string, offset, limit int) (domain.BookHighlightsPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []domain.BookHighlight
	for _, stored := range s.highlights {
		if book, linked := s.linkedBookLocked(owner, stored.highlight.Digest); stored.owner == owner && linked && book == bookID {
			all = append(all, domain.BookHighlight{Highlight: stored.highlight, DeviceName: s.deviceNames[stored.deviceID]})
		}
	}
	return domain.PageBookHighlights(all, offset, limit), nil
}

// SeedBookHighlights links the Document digest to the Book and stores the
// Highlights as sent by a Device named deviceName, for browser scenarios.
func (s *Store) SeedBookHighlights(owner, bookID, digest, deviceName string, highlights []domain.Highlight) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deviceNames == nil {
		s.deviceNames = map[string]string{}
	}
	deviceID := "seeded-device-" + deviceName
	s.deviceNames[deviceID] = deviceName
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkAutomatic, time.Now())
	for _, h := range highlights {
		h.Digest = digest
		s.highlights = append(s.highlights, fixtureHighlight{owner: owner, deviceID: deviceID, highlight: h})
	}
}
