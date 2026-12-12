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

// MarkBookPreviouslyRead records a To Read Book as read outside Mouseion at
// the caller's completion time. Any other bucket is refused, because marking
// it would rewrite a reading the learner already recorded.
func (s *Store) MarkBookPreviouslyRead(_ context.Context, owner, bookID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.fixtureBookExists(owner, bookID) {
		return errNotFound
	}
	bookID = s.fixtureBookID(owner, bookID)
	books, err := s.fixtureAssembledBooksLocked(owner)
	if err != nil {
		return err
	}
	if readingBucketForBook(s.readingProjectionLocked(books), bookID) != domain.ReadingBucketToRead {
		return domain.ErrPreviouslyReadIneligible
	}
	if !s.markPreviouslyReadBooksLocked(owner, bookID, books, at) {
		return errNotFound
	}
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

// MarkClassicalReadingUnitPreviouslyRead creates the learner's Book for one
// current Reading unit as Read at the caller's completion time, or records the
// completion on the existing one. It records one Previously read assertion and
// starts no preparation.
func (s *Store) MarkClassicalReadingUnitPreviouslyRead(_ context.Context, owner, readingUnitKey string, at time.Time) (domain.CatalogueReadResult, error) {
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
		changed, err := s.markFixturePreviouslyReadLocked(owner, bookID, at)
		if err != nil {
			return domain.CatalogueReadResult{}, err
		}
		return domain.CatalogueReadResult{Book: s.myBooks[index].Book, Changed: changed}, nil
	}
	book := s.newFixtureClassicalBookLocked(owner, definition)
	if _, err := s.markFixturePreviouslyReadLocked(owner, book.ID, at); err != nil {
		return domain.CatalogueReadResult{}, err
	}
	return domain.CatalogueReadResult{Book: book, Created: true, Changed: true}, nil
}

// markFixturePreviouslyReadLocked records one Previously read assertion at at
// for a chosen-language Book, assembling the owner's Books first. Callers hold
// s.mu.
func (s *Store) markFixturePreviouslyReadLocked(owner, bookID string, at time.Time) (bool, error) {
	books, err := s.fixtureAssembledBooksLocked(owner)
	if err != nil {
		return false, err
	}
	return s.markPreviouslyReadBooksLocked(owner, bookID, books, at), nil
}

// markPreviouslyReadBooksLocked records one Previously read assertion at at
// for a chosen-language Book without any reading history, among already
// assembled Books. A Book already read keeps its existing state. Callers hold
// s.mu.
func (s *Store) markPreviouslyReadBooksLocked(owner, bookID string, books []domain.MyBook, at time.Time) bool {
	key := fixtureBookKey(owner, bookID)
	if _, ok := s.importedHistory[key]; ok {
		return false
	}
	var book domain.MyBook
	found := false
	for _, candidate := range books {
		if candidate.Book.ID == bookID {
			book, found = candidate, true
			break
		}
	}
	if !found || strings.TrimSpace(book.Book.LanguageTag) == "" {
		return false
	}
	for _, completion := range s.readingHistory {
		if completion.OwnerID == owner && completion.BookID == bookID {
			return false
		}
	}
	s.importedHistory[key] = domain.ReadingCompletion{
		OwnerID: owner, BookID: bookID, Language: book.Book.LanguageTag,
		CompletedAt: at.UTC(), Source: domain.ReadingCompletionPreviouslyRead,
	}
	return true
}
