package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookLookupsHideResolvedOccurrencesWithNoWord(t *testing.T) {
	t.Parallel()
	s := NewStore()
	now := time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC)
	const owner, book, digest = "owner", "book", "digest"
	s.SeedBookLookups(owner, book, digest, "Device", []domain.Lookup{
		{Word: "listed", Selection: "listed", ContextBefore: "before", ContextAfter: "after", LookedUpAt: now},
		{Word: "hidden", Selection: "hidden", ContextBefore: "before", ContextAfter: "after", LookedUpAt: now.Add(time.Minute)},
	})

	// A resolved occurrence with no word leaves no card.
	s.SeedLookupResolution(owner, digest, "hidden", now.Add(time.Minute), domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "In ", Surface: "hidden", After: "."},
	})
	page, err := s.BookLookups(context.Background(), owner, book, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{"listed"}, words(page))

	// A Multiword Lookup with none of its words kept is left out too.
	s.SeedLookupResolution(owner, digest, "listed", now, domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "With ", Surface: "listed", After: "."},
		Words: []domain.LookupWord{{Surface: "zu"}, {Surface: "dem"}},
	})
	page, err = s.BookLookups(context.Background(), owner, book, 0, 10)
	require.NoError(t, err)
	assert.Empty(t, page.Lookups)

	// One kept word lists it again.
	s.SeedLookupResolution(owner, digest, "listed", now, domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "With ", Surface: "listed", After: "."},
		Words: []domain.LookupWord{{Surface: "zu"}, {Surface: "dem", Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "der", UPOS: "DET"}}},
	})
	page, err = s.BookLookups(context.Background(), owner, book, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{"listed"}, words(page))
}

// words lists the words of a page's cards.
func words(page domain.BookLookupsPage) []string {
	result := make([]string, 0, len(page.Lookups))
	for _, lookup := range page.Lookups {
		result = append(result, lookup.Word)
	}
	return result
}
