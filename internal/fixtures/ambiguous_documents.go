package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListAmbiguousDocuments lists the owner's undismissed pushed Documents with no
// link that several of the owner's Books carry or that statistics report under
// several titles, newest push first, as the Postgres store does.
func (s *Store) ListAmbiguousDocuments(_ context.Context, owner string) ([]domain.AmbiguousDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var documents []domain.AmbiguousDocument
	for key, doc := range s.kosyncProgress {
		if key.owner != owner || doc.dismissed {
			continue
		}
		if _, linked := s.linkedBookLocked(owner, key.document); linked {
			continue
		}
		carrying := s.booksCarryingDigestLocked(owner, key.document)
		titles, titleAmbiguous := s.titleAmbiguousLocked(owner, key.document)
		if len(carrying) < 2 && !titleAmbiguous {
			continue
		}
		var ambiguous domain.AmbiguousDocument
		title, authors := s.documentTitleLocked(owner, key.document, doc.metadata)
		ambiguous.UnlinkedDocument = domain.UnlinkedDocument{
			Digest: key.document, Title: title, Authors: authors, Filename: doc.metadata.Filename,
			Percentage: doc.progress.Percentage, Device: doc.progress.Device, DeviceName: s.deviceNames[doc.deviceRef],
			LastPushedAt: doc.progress.PushedAt, HasPosition: doc.pushed(), CarryingBooks: len(carrying),
		}
		if len(carrying) < 2 {
			ambiguous.TitleAmbiguous, ambiguous.Titles = true, titles
			carrying = nil
		}
		candidates, err := s.fixtureAmbiguousCandidatesLocked(owner, carrying)
		if err != nil {
			return nil, err
		}
		ambiguous.Candidates = candidates
		documents = append(documents, ambiguous)
	}
	slices.SortFunc(documents, func(a, b domain.AmbiguousDocument) int {
		if c := b.LastPushedAt.Compare(a.LastPushedAt); c != 0 {
			return c
		}
		return strings.Compare(a.Digest, b.Digest)
	})
	return documents, nil
}

// fixtureAmbiguousCandidatesLocked names the Books carrying a digest, in title
// then Book order. Callers hold s.mu.
func (s *Store) fixtureAmbiguousCandidatesLocked(owner string, bookIDs []string) ([]domain.AmbiguousCandidate, error) {
	candidates := make([]domain.AmbiguousCandidate, 0, len(bookIDs))
	for _, id := range bookIDs {
		title, err := s.bookTitleLocked(owner, id)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, domain.AmbiguousCandidate{BookID: id, Title: title})
	}
	slices.SortFunc(candidates, func(a, b domain.AmbiguousCandidate) int {
		return strings.Compare(a.Title+"\x00"+a.BookID, b.Title+"\x00"+b.BookID)
	})
	return candidates, nil
}

// ResolveAmbiguousDocument links the owner's ambiguous digest to the Book they
// chose as a confirmed link. For a digest several Books carry the Book must be
// one of them; for a digest statistics report under several titles it is any
// Book that is the owner's. A digest nothing was pushed for or that was
// dismissed, one that is ambiguous neither way and a Book that is not a valid
// choice are domain.ErrNotFound; a linked digest is
// domain.ErrDocumentAlreadyLinked.
func (s *Store) ResolveAmbiguousDocument(_ context.Context, owner, digest, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, pushed := s.kosyncProgress[kosyncKey{owner, digest}]
	if !pushed || doc.dismissed {
		return domain.ErrNotFound
	}
	if _, linked := s.linkedBookLocked(owner, digest); linked {
		return domain.ErrDocumentAlreadyLinked
	}
	carrying := s.booksCarryingDigestLocked(owner, digest)
	if len(carrying) >= 2 && !slices.Contains(carrying, bookID) {
		return domain.ErrNotFound
	}
	if len(carrying) < 2 {
		titleAmbiguous := s.titleAmbiguous(owner, digest)
		inReading, err := s.inReadingLocked(owner, bookID)
		if err != nil {
			return err
		}
		if !titleAmbiguous || !inReading {
			return domain.ErrNotFound
		}
	}
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkConfirmed, time.Now().UTC())
	return nil
}

// bookTitleLocked is the title of the owner's Book as My Books shows it, or the
// id when the fixtures hold no such Book. Callers hold s.mu.
func (s *Store) bookTitleLocked(owner, bookID string) (string, error) {
	books, err := s.myBooksForOwner(owner)
	if err != nil {
		return "", err
	}
	for _, book := range books {
		if book.Book.ID == bookID {
			return book.Book.Title, nil
		}
	}
	return bookID, nil
}
