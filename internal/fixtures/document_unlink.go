package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"slices"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListConfirmedDocumentLinks lists the owner's confirmed Document links,
// oldest link first, as the Postgres store does.
func (s *Store) ListConfirmedDocumentLinks(_ context.Context, owner string) ([]domain.ConfirmedDocumentLink, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	books, err := s.myBooksForOwner(owner)
	if err != nil {
		return nil, err
	}
	titles := map[string]string{}
	for _, book := range books {
		titles[book.Book.ID] = book.Book.Title
	}
	var links []domain.ConfirmedDocumentLink
	for _, link := range s.documentLinks {
		if link.owner != owner || link.how != domain.LinkConfirmed {
			continue
		}
		entry := domain.ConfirmedDocumentLink{Digest: link.digest, BookID: link.bookID, BookTitle: titles[link.bookID]}
		if doc, pushed := s.kosyncProgress[kosyncKey{owner, link.digest}]; pushed {
			entry.DeviceName, entry.LastPushAt = s.deviceNames[doc.deviceRef], doc.progress.PushedAt
		}
		links = append(links, entry)
	}
	return links, nil
}

// UnlinkDocument deletes the owner's confirmed link of the digest to the Book
// and the Book's progress_sync and statistics reports of that digest, and returns the digest's
// Lookups and Highlights to unresolved. Any other link is
// domain.ErrNotFound.
func (s *Store) UnlinkDocument(_ context.Context, owner, bookID, digest string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := slices.IndexFunc(s.documentLinks, func(l fixtureDocumentLink) bool {
		return l.owner == owner && l.bookID == bookID && l.digest == digest && l.how == domain.LinkConfirmed
	})
	if at < 0 {
		return domain.ErrNotFound
	}
	s.documentLinks = slices.Delete(s.documentLinks, at, at+1)
	s.positionReports = slices.DeleteFunc(s.positionReports, func(r fixturePositionReport) bool {
		return r.owner == owner && r.bookID == bookID && (r.source == domain.PositionSourceProgressSync || r.source == domain.PositionSourceStatistics) && r.digest == digest
	})
	for i := range s.lookups {
		if s.lookups[i].owner == owner && s.lookups[i].lookup.Digest == digest {
			s.lookups[i].resolution = domain.LookupResolution{}
		}
	}
	for i := range s.highlights {
		if s.highlights[i].owner == owner && s.highlights[i].highlight.Digest == digest {
			s.highlights[i].resolution = domain.HighlightResolution{}
		}
	}
	return nil
}
