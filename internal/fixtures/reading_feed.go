package fixtures

// Contract status: illustrative. Canned Reading feed membership for Book
// detail's KOReader hint; the feed itself is not served by the fixture.

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureLibraryFileSHA256 is the digest of the one fixture Library file.
const fixtureLibraryFileSHA256 = "8b1a9953c4611296a827abf8c47804d7a4b1a7c7f2e0a8d9c3b4e5f60718293a"

// GetCurrentLibraryFile serves the fixture's Reading feed lookup: the
// learner's main fixture Book has a current Library file, so Book detail
// offers its KOReader hint; every other Book has none.
func (s *Store) GetCurrentLibraryFile(_ context.Context, owner, bookID string) (domain.ReadingFeedFile, error) {
	if owner != OwnerID || bookID != BookID {
		return domain.ReadingFeedFile{}, domain.ErrNotFound
	}
	return domain.ReadingFeedFile{SHA256: fixtureLibraryFileSHA256, Title: "Der lange Weg nach Hause"}, nil
}
