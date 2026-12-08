package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListUnlinkedDocuments lists the owner's undismissed pushed Documents that no
// Document link joins to a Book and that at most one of the owner's Books
// carries and that statistics do not report under several titles, newest push
// first, as the Postgres store does.
func (s *Store) ListUnlinkedDocuments(_ context.Context, owner string) ([]domain.UnlinkedDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var documents []domain.UnlinkedDocument
	for key, doc := range s.kosyncProgress {
		if key.owner != owner || doc.dismissed {
			continue
		}
		if _, linked := s.linkedBookLocked(owner, key.document); linked {
			continue
		}
		carrying := len(s.booksCarryingDigestLocked(owner, key.document))
		if carrying > 1 || s.titleAmbiguous(owner, key.document) {
			continue
		}
		title, authors := s.documentTitleLocked(owner, key.document, doc.metadata)
		documents = append(documents, domain.UnlinkedDocument{
			Digest: key.document, Title: title, Authors: authors, Filename: doc.metadata.Filename,
			Percentage: doc.progress.Percentage, Device: doc.progress.Device, DeviceName: s.deviceNames[doc.deviceRef],
			LastPushedAt: doc.progress.PushedAt, HasPosition: doc.pushed(), CarryingBooks: carrying,
		})
	}
	slices.SortFunc(documents, func(a, b domain.UnlinkedDocument) int {
		if c := b.LastPushedAt.Compare(a.LastPushedAt); c != 0 {
			return c
		}
		return strings.Compare(a.Digest, b.Digest)
	})
	return documents, nil
}

// LinkUnlinkedDocument links the owner's pushed Document to a Book in their
// Reading as a confirmed link. A digest nothing was pushed for, a dismissed
// one and a Book that is not the owner's are domain.ErrNotFound; a linked
// digest is domain.ErrDocumentAlreadyLinked.
func (s *Store) LinkUnlinkedDocument(_ context.Context, owner, digest, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, pushed := s.kosyncProgress[kosyncKey{owner, digest}]
	inReading, err := s.inReadingLocked(owner, bookID)
	if err != nil {
		return err
	}
	if !pushed || doc.dismissed || !inReading {
		return domain.ErrNotFound
	}
	if _, linked := s.linkedBookLocked(owner, digest); linked {
		return domain.ErrDocumentAlreadyLinked
	}
	if len(s.booksCarryingDigestLocked(owner, digest)) >= 2 || s.titleAmbiguous(owner, digest) {
		return domain.ErrNotFound
	}
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkConfirmed, time.Now().UTC())
	return nil
}

// SeedUnlinkedDocument stores a push from a Device named deviceName as the
// owner's progress for its digest, for browser scenarios. It links nothing
// itself; the digest is Unlinked unless a Book carries it.
func (s *Store) SeedUnlinkedDocument(owner, deviceName string, push domain.KosyncPush, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deviceNames == nil {
		s.deviceNames = map[string]string{}
	}
	deviceID := "seeded-device-" + deviceName
	s.deviceNames[deviceID] = deviceName
	s.recordKosyncPushLocked(owner, deviceID, push, at)
}

// DismissUnlinkedDocument hides the owner's Unlinked document for good. A
// digest nothing was pushed for, a linked one and one already dismissed are
// domain.ErrNotFound. The stored progress stays and later pushes still update it.
func (s *Store) DismissUnlinkedDocument(_ context.Context, owner, digest string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := kosyncKey{owner, digest}
	doc, pushed := s.kosyncProgress[key]
	if !pushed || doc.dismissed {
		return domain.ErrNotFound
	}
	if _, linked := s.linkedBookLocked(owner, digest); linked {
		return domain.ErrNotFound
	}
	doc.dismissed = true
	s.kosyncProgress[key] = doc
	return nil
}
