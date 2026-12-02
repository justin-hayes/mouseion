package fixtures

// Contract status: contractual. Recording a Catalog entry or Classical Reading
// unit as Previously read must match internal/storecontract scenarios shared
// with PostgreSQL (ADR 0088). The fixtures harness in storecontract_test.go
// runs them.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// MarkBookPreviouslyRead records a To Read Book as read outside Mouseion and
// clears its To Read disposition in one transition. A Book that already has a
// Previously read record is unchanged, so a replay is idempotent. Any other
// bucket is refused, because marking it would rewrite a reading the learner
// already recorded.
func (s *Store) MarkBookPreviouslyRead(_ context.Context, owner, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.fixtureBookExists(owner, bookID) {
		return errNotFound
	}
	bookID = s.fixtureBookID(owner, bookID)
	if s.fixtureBookIsCurrentReading(owner, bookID) {
		return domain.ErrBookIsCurrentReading
	}
	if readingBucketForBook(s.fixtureReadingProjectionLocked(owner), bookID) != domain.ReadingBucketToRead {
		return domain.ErrPreviouslyReadIneligible
	}
	if !s.markFixturePreviouslyReadLocked(owner, bookID) {
		return errNotFound
	}
	s.setFixtureDispositionLocked(owner, bookID, domain.BookDispositionInbox)
	return nil
}

// readingBucketForBook is the projection's bucket for one Book, empty when the
// Book is not in the projection.
func readingBucketForBook(projection domain.ReadingProjection, bookID string) domain.ReadingBucket {
	for _, book := range projection.Books {
		if book.BookID == bookID {
			return book.Bucket
		}
	}
	return ""
}

// fixtureBookHoldsRoleLocked reports whether the retired Current reading role
// names the Book. The role still drives the actions that outlive this ticket;
// the projection decides the bucket and hero. Callers hold s.mu.
func (s *Store) fixtureBookHoldsRoleLocked(owner, bookID string) bool {
	for _, reading := range s.currentReadings {
		if reading.OwnerID == owner && reading.BookID == bookID {
			return true
		}
	}
	return false
}

// fixtureBookHasHistoryLocked reports whether the Book already has any reading
// completion, from either a finished reading or a Previously read assertion.
// Callers hold s.mu.
func (s *Store) fixtureBookHasHistoryLocked(owner, bookID string) bool {
	if _, ok := s.importedHistory[fixtureDispositionKey(owner, bookID)]; ok {
		return true
	}
	for _, completion := range s.readingHistory {
		if completion.OwnerID == owner && completion.BookID == bookID {
			return true
		}
	}
	return false
}

// fixtureRestoreReadBookLocked refuses the Current reading, reactivates the
// Book as visible and not-To-Read, and records its Previously read assertion.
// Callers hold s.mu.
func (s *Store) fixtureRestoreReadBookLocked(owner, bookID string) (bool, error) {
	if s.fixtureBookHoldsRoleLocked(owner, bookID) {
		return false, domain.ErrBookIsCurrentReading
	}
	changed := s.restoreFixtureBookMembershipLocked(owner, bookID, domain.BookDispositionInbox)
	return s.markFixturePreviouslyReadLocked(owner, bookID) || changed, nil
}

// MarkClassicalReadingUnitPreviouslyRead creates or restores the learner's Book
// for one current Reading unit as Read. It records one Previously read
// assertion and starts no preparation.
func (s *Store) MarkClassicalReadingUnitPreviouslyRead(_ context.Context, owner, readingUnitKey string) (domain.CatalogueReadResult, error) {
	owner, readingUnitKey = strings.TrimSpace(owner), strings.TrimSpace(readingUnitKey)
	if owner == "" || readingUnitKey == "" {
		return domain.CatalogueReadResult{}, errors.New("fixtures: classical previously read identity is incomplete")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	definition, ok := s.classicalDefinitions[readingUnitKey]
	if !ok || definition.Withdrawn {
		return domain.CatalogueReadResult{}, fmt.Errorf("fixtures: classical Reading unit %q is not current", readingUnitKey)
	}
	s.ensureFixtureSupportedLanguageLocked(classical.Language, classical.LanguageDisplayName)
	if index := s.fixtureClassicalBookIndexLocked(owner, readingUnitKey); index >= 0 {
		bookID := s.myBooks[index].Book.ID
		changed, err := s.fixtureRestoreReadBookLocked(owner, bookID)
		if err != nil {
			return domain.CatalogueReadResult{}, err
		}
		return domain.CatalogueReadResult{Book: s.myBooks[index].Book, Changed: changed}, nil
	}
	book := s.newFixtureClassicalBookLocked(owner, definition)
	s.setFixtureDispositionLocked(owner, book.ID, domain.BookDispositionInbox)
	s.markFixturePreviouslyReadLocked(owner, book.ID)
	return domain.CatalogueReadResult{Book: book, Created: true, Changed: true}, nil
}

// markFixturePreviouslyReadLocked records one Previously read assertion for an
// active, chosen-language Book without any reading history. A Book already read
// or currently being read keeps its existing state. Callers hold s.mu.
func (s *Store) markFixturePreviouslyReadLocked(owner, bookID string) bool {
	key := fixtureDispositionKey(owner, bookID)
	if _, ok := s.importedHistory[key]; ok {
		return false
	}
	if !s.fixtureBookActiveLocked(owner, bookID) || s.fixtureBookIsCurrentReading(owner, bookID) {
		return false
	}
	var book domain.MyBook
	found := false
	for _, candidate := range s.myBooksForOwner(owner) {
		if candidate.Book.ID == bookID {
			book, found = candidate, true
			break
		}
	}
	if !found || book.Book.LanguageState != domain.LanguageChosen {
		return false
	}
	for _, completion := range s.readingHistory {
		if completion.OwnerID == owner && completion.BookID == bookID {
			return false
		}
	}
	s.importedHistory[key] = domain.ReadingCompletion{
		OwnerID: owner, BookID: bookID, Language: book.Book.LanguageTag,
		CompletedAt: time.Now().UTC(), Source: domain.ReadingCompletionPreviouslyRead,
	}
	return true
}

// setFixtureDispositionLocked writes one disposition and advances its revision
// only when the value really changes. Callers hold s.mu.
func (s *Store) setFixtureDispositionLocked(owner, bookID string, disposition domain.BookDisposition) bool {
	key := fixtureDispositionKey(owner, bookID)
	if s.bookDispositionLocked(owner, bookID) == disposition {
		return false
	}
	s.dispositionRevisions[key] = s.bookDispositionRevisionLocked(owner, bookID) + 1
	s.dispositions[key] = disposition
	return true
}

// restoreFixtureBookMembershipLocked makes an existing Book active, visible and
// carry the requested disposition again. It reports whether any of those facts
// changed, so a replayed Add starts no preparation. Reading history and
// analysis stay untouched.
func (s *Store) restoreFixtureBookMembershipLocked(owner, bookID string, disposition domain.BookDisposition) bool {
	changed := false
	key := fixtureDispositionKey(owner, bookID)
	if _, removed := s.removedBooks[key]; removed {
		delete(s.removedBooks, key)
		changed = true
	}
	changed = s.setFixtureDispositionLocked(owner, bookID, disposition) || changed
	return changed
}
