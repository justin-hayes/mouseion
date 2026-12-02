package webapp

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookEncountersStore reads how many times the learner met each effective
// vocabulary identity while reading a Book. A nil store leaves the surfaces
// that use it without Encounters, which are signal only.
type BookEncountersStore interface {
	// BookEncounters is the Book's Encounter counts by effective vocabulary
	// identity in the study language. It is Book-scoped and display only.
	BookEncounters(ctx context.Context, owner, language, bookID string) (map[domain.LookupIdentity]int64, error)
}
