package webapp

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookEncountersStore reads how many times the learner met each effective
// vocabulary identity while reading a Book, and what the reading gave an
// identity across all Books. A nil store leaves the surfaces that use it
// without Encounters, which are signal only.
type BookEncountersStore interface {
	// BookEncounters is the Book's Encounter counts by effective vocabulary
	// identity in the study language. It is Book-scoped and display only.
	BookEncounters(ctx context.Context, owner, language, bookID string) (map[domain.LookupIdentity]int64, error)
	// IdentityEncounters is what the reading gave each asked-for identity across
	// all Books: count, Book count, first and last time, and per-occurrence last
	// time. It is display only.
	IdentityEncounters(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error)
}
