package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureDocumentLink joins one owner's Document digest to a Book.
type fixtureDocumentLink struct {
	owner, digest, bookID string
	how                   domain.LinkHow
	createdAt             time.Time
}

// fixtureBookDigest is a Document digest one of the owner's Books carries in a
// content revision.
type fixtureBookDigest struct{ owner, bookID, digest string }

// linkedBookLocked is the Book the owner's digest is linked to. Callers hold
// s.mu.
func (s *Store) linkedBookLocked(owner, digest string) (string, bool) {
	for _, link := range s.documentLinks {
		if link.owner == owner && link.digest == digest {
			return link.bookID, true
		}
	}
	return "", false
}

// linkDocumentLocked links the digest to the Book and records the digest's
// stored push, if any, as the Book's report, its Reading days as statistics
// reports, and its stored Book status reports as they would have applied live:
// a live Finished report records a completion, a live Reading or On hold report
// takes one back, and a backfill Finished report finishes the Book under the
// backfill rule. A linked digest keeps its link. Callers hold s.mu.
func (s *Store) linkDocumentLocked(owner, digest, bookID string, how domain.LinkHow, at time.Time) {
	if _, linked := s.linkedBookLocked(owner, digest); linked {
		return
	}
	s.documentLinks = append(s.documentLinks, fixtureDocumentLink{owner: owner, digest: digest, bookID: bookID, how: how, createdAt: at})
	s.addPushReportLocked(owner, bookID, kosyncKey{owner, digest})
	var stored []domain.PageVisit
	for _, v := range s.pageVisits {
		if v.owner == owner && v.visit.Digest == digest {
			stored = append(stored, v.visit)
		}
	}
	s.replaceStatisticsPositionsLocked(owner, stored)
	s.applyStoredBookStatusesLocked(owner, digest)
}

// documentLinksLocked is the Book's Document links, oldest first, each with the
// Device that last pushed its digest. Callers hold s.mu.
func (s *Store) documentLinksLocked(owner, bookID string) []domain.BookDocumentLink {
	var links []domain.BookDocumentLink
	for _, link := range s.documentLinks {
		if link.owner != owner || link.bookID != bookID {
			continue
		}
		entry := domain.BookDocumentLink{Digest: link.digest, How: link.how, CreatedAt: link.createdAt}
		if doc, pushed := s.kosyncProgress[kosyncKey{owner, link.digest}]; pushed {
			entry.DeviceName, entry.LastPushAt = s.deviceNames[doc.deviceRef], doc.progress.PushedAt
		}
		links = append(links, entry)
	}
	return links
}
