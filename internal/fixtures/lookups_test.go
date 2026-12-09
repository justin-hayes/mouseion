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
	assert.Equal(t, 1, page.Total)

	// A Multiword Lookup with none of its words kept is left out too.
	s.SeedLookupResolution(owner, digest, "listed", now, domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "With ", Surface: "listed", After: "."},
		Words: []domain.LookupWord{{Surface: "zu"}, {Surface: "dem"}},
	})
	page, err = s.BookLookups(context.Background(), owner, book, 0, 10)
	require.NoError(t, err)
	assert.Empty(t, page.Lookups)
	assert.Zero(t, page.Total, "an all-hidden Book has no listed card")

	// One kept word lists it again.
	s.SeedLookupResolution(owner, digest, "listed", now, domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "With ", Surface: "listed", After: "."},
		Words: []domain.LookupWord{{Surface: "zu"}, {Surface: "dem", Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "der", UPOS: "DET"}}},
	})
	page, err = s.BookLookups(context.Background(), owner, book, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{"listed"}, words(page))
}

func TestSeededLookupResolutionKeepsTheResolvedOccurrence(t *testing.T) {
	t.Parallel()
	s := NewStore()
	now := time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC)
	const owner, book, digest = "owner", "book", "digest"
	s.SeedBookLookups(owner, book, digest, "Device", []domain.Lookup{
		{Word: "eins", Selection: "eins", ContextBefore: "before", ContextAfter: "after", LookedUpAt: now},
		{Word: "zwei", Selection: "zwei", ContextBefore: "before", ContextAfter: "after", LookedUpAt: now.Add(time.Minute)},
	})
	// The two Lookups resolved to different tokens, though a test then seeds
	// resolutions naming the same sentence for both.
	s.mu.Lock()
	s.lookups[0].occurrence = domain.LookupTokenKey{UnitID: "unit-0", TokenOrdinal: 0}
	s.lookups[1].occurrence = domain.LookupTokenKey{UnitID: "unit-1", TokenOrdinal: 0}
	s.mu.Unlock()
	sentence := domain.LookupSentence{Before: "In ", Surface: "gleicher", After: " Satz."}
	for i, word := range []string{"eins", "zwei"} {
		s.SeedLookupResolution(owner, digest, word, now.Add(time.Duration(i)*time.Minute), domain.LookupResolution{
			Tried: true, Resolved: true, Sentence: sentence,
			Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "gleich", UPOS: "ADJ"},
		})
	}

	page, err := s.BookLookups(context.Background(), owner, book, 0, 10)
	require.NoError(t, err)
	assert.Len(t, page.Lookups, 2, "the seeded resolution keeps the occurrence each Lookup resolved to")
}

func TestSeededLookupResolutionLocatesItsSentenceInTheBookText(t *testing.T) {
	t.Parallel()
	s := NewStore()
	now := time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC)
	const owner, book, digest = "owner", "book", "digest"
	// A text of another Book is skipped; the Book's own text names the unit.
	s.SeedBookText("other", "other", "otherdigest", []domain.ExtractedUnit{{Text: "Anderer Satz."}})
	s.SeedBookText(owner, book, digest, []domain.ExtractedUnit{{Text: "In gleicher Satz."}})
	s.SeedBookLookups(owner, book, digest, "Device", []domain.Lookup{
		{Word: "eins", Selection: "eins", ContextBefore: "before", ContextAfter: "after", LookedUpAt: now},
		{Word: "zwei", Selection: "zwei", ContextBefore: "before", ContextAfter: "after", LookedUpAt: now.Add(time.Minute)},
	})
	sentence := domain.LookupSentence{Before: "In ", Surface: "gleicher", After: " Satz."}
	identity := &domain.LookupIdentity{Language: "de", CanonicalLemma: "gleich", UPOS: "ADJ"}
	s.SeedLookupResolution(owner, digest, "eins", now, domain.LookupResolution{Tried: true, Resolved: true, Sentence: sentence, Identity: identity})
	s.SeedLookupResolution(owner, digest, "zwei", now.Add(time.Minute), domain.LookupResolution{Tried: true, Resolved: true, Sentence: sentence, Identity: identity})
	s.SeedLookupResolution(owner, digest, "eins", now, domain.LookupResolution{Tried: true, Reason: domain.LookupNotFound})

	page, err := s.BookLookups(context.Background(), owner, book, 0, 10)
	require.NoError(t, err)
	// The two resolutions that name the same sentence in the Book's unit are one
	// card; the unresolved seed stays listed with its raw strings.
	assert.Equal(t, []string{"zwei", "eins"}, words(page))
}

// words lists the words of a page's cards.
func words(page domain.BookLookupsPage) []string {
	result := make([]string, 0, len(page.Lookups))
	for _, lookup := range page.Lookups {
		result = append(result, lookup.Word)
	}
	return result
}
