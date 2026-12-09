package domain

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLookupResolutionListed(t *testing.T) {
	t.Parallel()
	identity := &LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}
	tests := []struct {
		name       string
		resolution LookupResolution
		want       bool
	}{
		{"not tried yet", LookupResolution{}, true},
		{"tried but unresolved", LookupResolution{Tried: true, Reason: LookupNotFound}, true},
		{"resolved to a word", LookupResolution{Tried: true, Resolved: true, Identity: identity}, true},
		{"resolved to an occurrence with no word", LookupResolution{Tried: true, Resolved: true}, false},
		{"a Multiword with one word kept", LookupResolution{Tried: true, Resolved: true, Words: []LookupWord{{Surface: "zu"}, {Surface: "dem", Identity: identity}}}, true},
		{"a Multiword with no word kept", LookupResolution{Tried: true, Resolved: true, Words: []LookupWord{{Surface: "zu"}, {Surface: "dem"}}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, tt.resolution.Listed())
		})
	}
}

func TestPageBookLookupsMergesFiltersAndPages(t *testing.T) {
	t.Parallel()
	identity := &LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}
	at := func(minute int) time.Time { return time.Date(2026, time.December, 1, 9, minute, 0, 0, time.UTC) }
	card := func(word string, minute int, resolution LookupResolution, key LookupOccurrenceKey) BookLookupEntry {
		return BookLookupEntry{Lookup: BookLookup{Lookup: Lookup{Word: word, LookedUpAt: at(minute)}, Resolution: resolution}, Key: key}
	}
	occurrence := func(token int64) LookupOccurrenceKey {
		return LookupOccurrenceKey{HasToken: true, Token: LookupTokenKey{UnitID: "unit-0", TokenOrdinal: token}}
	}
	listed := LookupResolution{Tried: true, Resolved: true, Identity: identity}
	entries := []BookLookupEntry{
		card("neueste", 3, listed, occurrence(2)),
		card("retry", 2, listed, occurrence(1)),
		card("älter", 1, listed, occurrence(1)),
		card("versteckt", 0, LookupResolution{Tried: true, Resolved: true}, occurrence(3)),
	}

	first := PageBookLookups(slices.Clone(entries), 0, 1)
	require.Equal(t, []string{"neueste"}, lookupCardWords(first.Lookups))
	require.True(t, first.More)
	require.Equal(t, 2, first.Total, "the hidden occurrence is not counted")

	second := PageBookLookups(slices.Clone(entries), 1, 1)
	require.Equal(t, []string{"retry"}, lookupCardWords(second.Lookups), "the newest of one occurrence wins")
	require.False(t, second.More)
	require.Equal(t, 2, second.Total)

	past := PageBookLookups(slices.Clone(entries), 10, 1)
	require.Empty(t, past.Lookups)
	require.False(t, past.More)
	require.Equal(t, 2, past.Total, "a page past the last still knows the Book has cards")

	negative := PageBookLookups(slices.Clone(entries), -1, 10)
	require.Equal(t, []string{"neueste", "retry"}, lookupCardWords(negative.Lookups), "a negative offset starts at the first card")
}

func lookupCardWords(lookups []BookLookup) []string {
	words := make([]string, len(lookups))
	for i, lookup := range lookups {
		words[i] = lookup.Word
	}
	return words
}
