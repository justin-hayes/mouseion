package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// LookupStore is the Lookup log surface under test: Lookups kept under a
// Document digest, idempotent on owner, digest, word and looked-up time, and
// listed for a Book through its linked digests.
type LookupStore interface {
	// RecordLookups stores the batch's Lookups under the owner's Document
	// digests on behalf of the Device and counts the new and duplicate ones.
	RecordLookups(owner, deviceID string, batch domain.LookupBatch, at time.Time) (domain.LookupReceipt, error)
	// BookLookups lists the Lookups of the owner's Book's linked digests, newest
	// first: limit of them after skipping offset, and whether more follow.
	BookLookups(owner, bookID string, offset, limit int) (domain.BookLookupsPage, error)
	// ResolveBookLookups resolves the Book's Lookups that have no resolution
	// against its current analysis, as the resolve job does. Trying them again
	// changes nothing.
	ResolveBookLookups(owner, bookID string) error
}

func lookupAt(word string, at time.Time) domain.Lookup {
	return domain.Lookup{Digest: kosyncDigest, Word: word, Selection: word, ContextBefore: "before", ContextAfter: "after", LookedUpAt: at}
}

// lookupOf is a Lookup of the word with the selection and context given.
func lookupOf(word, selection, before, after string, at time.Time) domain.Lookup {
	return domain.Lookup{Digest: kosyncDigest, Word: word, Selection: selection, ContextBefore: before, ContextAfter: after, LookedUpAt: at}
}

func lookupWords(page domain.BookLookupsPage) []string {
	var words []string
	for _, l := range page.Lookups {
		words = append(words, l.Word)
	}
	return words
}

func recordLookups(t *testing.T, h Harness, owner, device string, lookups ...domain.Lookup) domain.LookupReceipt {
	t.Helper()
	receipt, err := h.Lookups().RecordLookups(owner, device, domain.LookupBatch{Lookups: lookups}, positionEpoch)
	require.NoError(t, err)
	return receipt
}

// lookupScenarios pin the Lookup log: every event kept, a resend idempotent,
// and a Book's Lookups those of its linked digests.
func lookupScenarios() []Scenario {
	return []Scenario{{
		Name: "a Book's Lookups are listed newest first with the Device and the text",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			first := lookupAt("alt", positionEpoch.Add(time.Minute))
			first.Selection = "alten"
			receipt := recordLookups(t, h, owner, device, first, lookupAt("neu", positionEpoch.Add(time.Hour)))
			assert.Equal(t, domain.LookupReceipt{Accepted: 2}, receipt)

			page, err := h.Lookups().BookLookups(owner, bookID, 0, 10)

			require.NoError(t, err)
			assert.Equal(t, []string{"neu", "alt"}, lookupWords(page))
			assert.False(t, page.More)
			got := page.Lookups[1]
			assert.Equal(t, kosyncDeviceName, got.DeviceName)
			assert.Equal(t, "alten", got.Selection)
			assert.Equal(t, "before", got.ContextBefore)
			assert.Equal(t, "after", got.ContextAfter)
			assert.Equal(t, kosyncDigest, got.Digest)
			assert.True(t, got.LookedUpAt.Equal(positionEpoch.Add(time.Minute)))
		},
	}, {
		Name: "resending a Lookup is a duplicate and a repeat lookup of the same occurrence is one card",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			lookup := lookupAt("alt", positionEpoch)
			require.Equal(t, domain.LookupReceipt{Accepted: 1}, recordLookups(t, h, owner, device, lookup))

			assert.Equal(t, domain.LookupReceipt{Duplicates: 1}, recordLookups(t, h, owner, device, lookup), "the same event again")
			assert.Equal(t, domain.LookupReceipt{Accepted: 1}, recordLookups(t, h, owner, device, lookupAt("alt", positionEpoch.Add(time.Minute))), "the same word later")
			assert.Equal(t, domain.LookupReceipt{Accepted: 1, Duplicates: 1}, recordLookups(t, h, owner, device, lookup, lookupAt("neu", positionEpoch)), "a mixed batch")

			page, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Equal(t, []string{"alt", "neu"}, lookupWords(page), "the two alt events are one occurrence, and it is newest")
			assert.True(t, page.Lookups[0].LookedUpAt.Equal(positionEpoch.Add(time.Minute)), "the merged card takes its newest member's time")
		},
	}, {
		Name: "Lookups follow the Document link: kept before it, gone when it is removed",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			recordLookups(t, h, owner, device, lookupAt("alt", positionEpoch))
			before, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, before.Lookups, "an unlinked digest's Lookups belong to no Book")

			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			linked, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Equal(t, []string{"alt"}, lookupWords(linked))

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest))
			unlinked, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, unlinked.Lookups)

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))
			relinked, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Equal(t, []string{"alt"}, lookupWords(relinked), "unlinking moved no data")
		},
	}, {
		Name: "Lookups of a dismissed digest are dropped and counted as accepted",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDocument(t, h, owner, device, "pushed", 0.5, positionEpoch)
			h.Seeds().SeedDismissedDocument(t, owner, kosyncDigest)

			receipt := recordLookups(t, h, owner, device, lookupAt("alt", positionEpoch), lookupAt("neu", positionEpoch.Add(time.Minute)))
			// The contract cannot list a dismissed digest's Lookups (no Book can link
			// it); the Postgres integration test counts the stored rows.
			assert.Equal(t, domain.LookupReceipt{Accepted: 2}, receipt)
		},
	}, {
		Name: "Lookups are the owner's own",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			otherBook := h.Seeds().SeedBook(t, other, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, other, otherDevice, otherBook, kosyncDigest, 0.5, positionEpoch)
			recordLookups(t, h, owner, device, lookupAt("mine", positionEpoch))
			receipt := recordLookups(t, h, other, otherDevice, lookupAt("mine", positionEpoch))
			assert.Equal(t, domain.LookupReceipt{Accepted: 1}, receipt, "another owner's identical Lookup is not a duplicate")

			mine, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Equal(t, []string{"mine"}, lookupWords(mine))
			cross, err := h.Lookups().BookLookups(other, bookID, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, cross.Lookups, "another owner cannot list the Book's Lookups")
		},
	}, {
		Name: "a Book's Lookups are paged",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordLookups(t, h, owner, device,
				lookupAt("a", positionEpoch.Add(time.Minute)),
				lookupAt("b", positionEpoch.Add(2*time.Minute)),
				lookupAt("c", positionEpoch.Add(3*time.Minute)))

			first, err := h.Lookups().BookLookups(owner, bookID, 0, 2)
			require.NoError(t, err)
			assert.Equal(t, []string{"c", "b"}, lookupWords(first))
			assert.True(t, first.More)
			second, err := h.Lookups().BookLookups(owner, bookID, 2, 2)
			require.NoError(t, err)
			assert.Equal(t, []string{"a"}, lookupWords(second))
			assert.False(t, second.More)
		},
	}, {
		Name: "repeat Lookups of one occurrence are one card, its newest Lookup's",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			firstDevice := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			secondDevice := h.Kosync().SeedDevice(t, owner, "PocketBook")
			// The units read "Text of item-0" and "Text of item-1".
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}, {SpineIndex: 1}}}})
			pushDigest(t, h, owner, firstDevice, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			// A dictionary retry: the inflected form finds nothing, the learner looks
			// the lemma up again while the same text is still selected.
			recordLookups(t, h, owner, firstDevice, lookupOf("entbehrungsreiche", "item-1", "Text of", "", positionEpoch.Add(time.Minute)))
			recordLookups(t, h, owner, secondDevice, lookupOf("entbehrungsreich", "item-1", "Text of", "", positionEpoch.Add(2*time.Minute)))

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			page, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			require.Len(t, page.Lookups, 1, "one occurrence, whatever word each Lookup sent")
			card := page.Lookups[0]
			assert.Equal(t, "entbehrungsreich", card.Word, "the newest member's word")
			assert.Equal(t, "item-1", card.Selection)
			assert.Equal(t, "PocketBook", card.DeviceName, "the newest member's Device")
			assert.True(t, card.LookedUpAt.Equal(positionEpoch.Add(2*time.Minute)), "the newest member's time")
			require.True(t, card.Resolution.Resolved)
			require.NotNil(t, card.Resolution.Identity)
			assert.Equal(t, "item-1", card.Resolution.Identity.CanonicalLemma)
		},
	}, {
		Name: "repeat Lookups of one unresolved occurrence are one card, their newest Lookup's",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{MetadataOnly: true})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			receipt := recordLookups(t, h, owner, device,
				lookupOf("alt", "alten", "before", "after", positionEpoch.Add(time.Minute)),
				lookupOf("neu", "alten", "before", "after", positionEpoch.Add(2*time.Minute)),
				lookupOf("anders", "anders", "before", "after", positionEpoch.Add(3*time.Minute)))
			assert.Equal(t, domain.LookupReceipt{Accepted: 3}, receipt, "every event is stored")

			page, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			require.Len(t, page.Lookups, 2, "same digest, selection and context are one occurrence")
			assert.Equal(t, []string{"anders", "neu"}, lookupWords(page))
			assert.True(t, page.Lookups[1].LookedUpAt.Equal(positionEpoch.Add(2*time.Minute)), "the newest member's time")
		},
	}, {
		Name: "two selections of one occurrence are one card",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}}}})
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			// "Text of" and its first word both cover the token "Text" of the
			// Book's analysis.
			recordLookups(t, h, owner, device,
				lookupOf("Text", "Text", "", "of item-0", positionEpoch.Add(time.Minute)),
				lookupOf("Texte", "Text of", "", "item-0", positionEpoch.Add(2*time.Minute)))

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			page, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			require.Len(t, page.Lookups, 1, "both selections name the token Text")
			assert.Equal(t, "Texte", page.Lookups[0].Word, "the newest member's word")
			assert.Equal(t, "Text of", page.Lookups[0].Selection)
			require.True(t, page.Lookups[0].Resolution.Resolved)
			require.NotNil(t, page.Lookups[0].Resolution.Identity)
			assert.Equal(t, "text", page.Lookups[0].Resolution.Identity.CanonicalLemma)
		},
	}, {
		Name: "the same word at two occurrences is two cards",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}, {SpineIndex: 1}}}})
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			recordLookups(t, h, owner, device,
				lookupOf("Text", "Text", "", "of item-0", positionEpoch.Add(time.Minute)),
				lookupOf("Text", "Text", "", "of item-1", positionEpoch.Add(2*time.Minute)))

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			page, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			require.Len(t, page.Lookups, 2, "two occurrences are two Lookups, however alike")
			assert.Equal(t, []string{"Text", "Text"}, lookupWords(page))
			resolved := make([]bool, len(page.Lookups))
			for i, card := range page.Lookups {
				resolved[i] = card.Resolution.Resolved
			}
			assert.Equal(t, []bool{true, true}, resolved)
		},
	}, {
		Name: "a Book's Lookups are paged after repeats merge",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{MetadataOnly: true})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordLookups(t, h, owner, device,
				lookupOf("a-old", "a", "before", "after", positionEpoch.Add(time.Minute)),
				lookupOf("b-old", "b", "before", "after", positionEpoch.Add(2*time.Minute)),
				lookupOf("c-old", "c", "before", "after", positionEpoch.Add(3*time.Minute)),
				lookupOf("a", "a", "before", "after", positionEpoch.Add(4*time.Minute)),
				lookupOf("b", "b", "before", "after", positionEpoch.Add(5*time.Minute)),
				lookupOf("c", "c", "before", "after", positionEpoch.Add(6*time.Minute)))

			first, err := h.Lookups().BookLookups(owner, bookID, 0, 2)
			require.NoError(t, err)
			assert.Equal(t, []string{"c", "b"}, lookupWords(first), "a full page of merged cards")
			assert.True(t, first.More, "another card follows")
			second, err := h.Lookups().BookLookups(owner, bookID, 2, 2)
			require.NoError(t, err)
			assert.Equal(t, []string{"a"}, lookupWords(second))
			assert.False(t, second.More)
			past, err := h.Lookups().BookLookups(owner, bookID, 10, 2)
			require.NoError(t, err)
			assert.Empty(t, past.Lookups, "a page past the last is empty")
			assert.False(t, past.More)
		},
	}, {
		Name: "a resolved Lookup with no word is not listed, and a correction brings it back",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}, {SpineIndex: 1}}}})
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			recordLookups(t, h, owner, device, lookupOf("item-1", "item-1", "Text of", "", positionEpoch))

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			listed, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			require.Len(t, listed.Lookups, 1, "a resolved word is listed")
			require.NotNil(t, listed.Lookups[0].Resolution.Identity)

			h.Seeds().SeedLookupDecision(t, owner, bookID, kosyncDigest, "item-1", positionEpoch, domain.LookupResolution{Tried: true, Resolved: true})
			hidden, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, hidden.Lookups, "a resolved occurrence with no word leaves no card")
			assert.Zero(t, hidden.Total, "an all-hidden Book has no listed card")

			h.Seeds().SeedLookupDecision(t, owner, bookID, kosyncDigest, "item-1", positionEpoch, domain.LookupResolution{
				Tried: true, Resolved: true, Identity: &domain.LookupIdentity{Language: Language, CanonicalLemma: "heim", UPOS: "NOUN"},
			})
			restored, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			require.Len(t, restored.Lookups, 1, "a Lemma correction brings the occurrence back")
			require.NotNil(t, restored.Lookups[0].Resolution.Identity)
			assert.Equal(t, "heim", restored.Lookups[0].Resolution.Identity.CanonicalLemma)
		},
	}, {
		Name: "hidden Lookups are dropped before a page is cut and More is decided",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			// The units read "Text of item-0" and "Text of item-1".
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}, {SpineIndex: 1}}}})
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			recordLookups(t, h, owner, device,
				lookupOf("Text", "Text", "", "of item-0", positionEpoch.Add(time.Minute)),
				lookupOf("of", "of", "Text", "item-0", positionEpoch.Add(2*time.Minute)),
				lookupOf("item-0", "item-0", "Text of", "", positionEpoch.Add(3*time.Minute)))

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			h.Seeds().SeedLookupDecision(t, owner, bookID, kosyncDigest, "of", positionEpoch.Add(2*time.Minute), domain.LookupResolution{Tried: true, Resolved: true})

			first, err := h.Lookups().BookLookups(owner, bookID, 0, 1)
			require.NoError(t, err)
			assert.Equal(t, []string{"item-0"}, lookupWords(first), "the hidden Lookup leaves a full page")
			assert.True(t, first.More, "another visible card follows")
			second, err := h.Lookups().BookLookups(owner, bookID, 1, 1)
			require.NoError(t, err)
			assert.Equal(t, []string{"Text"}, lookupWords(second))
			assert.False(t, second.More)
			past, err := h.Lookups().BookLookups(owner, bookID, 10, 1)
			require.NoError(t, err)
			assert.Empty(t, past.Lookups, "a page past the visible cards is empty")
			assert.False(t, past.More)
		},
	}, {
		Name: "a Multiword Lookup is listed while one of its words is a word, and hidden when none is",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			// The unit reads "Text of item-0".
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}}}})
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			recordLookups(t, h, owner, device, lookupOf("Text", "Text of", "", "item-0", positionEpoch))
			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			// "Text of" is one Multiword token: Text is kept and of names no word.
			kept := &domain.LookupIdentity{Language: Language, CanonicalLemma: "text", UPOS: "NOUN"}
			h.Seeds().SeedLookupDecision(t, owner, bookID, kosyncDigest, "Text", positionEpoch, domain.LookupResolution{
				Tried: true, Resolved: true, Identity: kept,
				Words: []domain.LookupWord{{Surface: "Text", Identity: kept}, {Surface: "of"}},
			})

			page, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			require.Len(t, page.Lookups, 1, "one kept word is enough to list the card")
			require.Len(t, page.Lookups[0].Resolution.Words, 2)
			require.True(t, page.Lookups[0].Resolution.Listed())
			require.NotNil(t, page.Lookups[0].Resolution.Words[0].Identity)
			require.Nil(t, page.Lookups[0].Resolution.Words[1].Identity)

			h.Seeds().SeedLookupDecision(t, owner, bookID, kosyncDigest, "Text", positionEpoch, domain.LookupResolution{
				Tried: true, Resolved: true,
				Words: []domain.LookupWord{{Surface: "Text"}, {Surface: "of"}},
			})
			hidden, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, hidden.Lookups, "a Multiword that keeps no word is not listed")
		},
	}, {
		Name: "a Lookup is not tried until it is resolved, and then says why it could not be resolved",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{MetadataOnly: true})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordLookups(t, h, owner, device, lookupAt("alt", positionEpoch))
			before := bookLookup(t, h, owner, bookID)
			assert.Equal(t, domain.LookupResolution{}, before.Resolution, "not tried yet")

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))
			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID), "trying again changes nothing")

			assert.Equal(t, domain.LookupResolution{Tried: true, Reason: domain.LookupNoText}, bookLookup(t, h, owner, bookID).Resolution)
		},
	}, {
		Name: "a Lookup of a Book with text and no analysis is unresolved for want of analysis",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{Unanalysed: true})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordLookups(t, h, owner, device, lookupAt("alt", positionEpoch))

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			assert.Equal(t, domain.LookupResolution{Tried: true, Reason: domain.LookupNoAnalysis}, bookLookup(t, h, owner, bookID).Resolution)
		},
	}, {
		Name: "a context found in no unit is not found and one found in two units is ambiguous",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			// The units read "Text of item-0" and "Text of item-1".
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}, {SpineIndex: 1}}}})
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch) // the Book carries the digest, so the push links it
			missing := lookupAt("fehlt", positionEpoch.Add(time.Minute))
			missing.ContextBefore, missing.ContextAfter = "Text of", "item-9"
			twice := lookupAt("Text", positionEpoch.Add(2*time.Minute))
			twice.Selection, twice.ContextBefore, twice.ContextAfter = "Text", "", "of"
			recordLookups(t, h, owner, device, missing, twice)

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			page, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
			require.NoError(t, err)
			resolutions := map[string]domain.LookupResolution{}
			for _, l := range page.Lookups {
				resolutions[l.Word] = l.Resolution
			}
			assert.Equal(t, map[string]domain.LookupResolution{
				"fehlt": {Tried: true, Reason: domain.LookupNotFound},
				"Text":  {Tried: true, Reason: domain.LookupAmbiguous},
			}, resolutions)
		},
	}, {
		Name: "a Lookup resolved before the Book was analysed is stale once it is, and resolves again against the analysis",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{Unanalysed: true})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordLookups(t, h, owner, device, lookupAt("alt", positionEpoch))
			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))
			require.Equal(t, domain.LookupResolution{Tried: true, Reason: domain.LookupNoAnalysis}, bookLookup(t, h, owner, bookID).Resolution)

			h.Seeds().SeedBookAnalysis(t, owner, bookID)

			assert.Equal(t, domain.LookupResolution{}, bookLookup(t, h, owner, bookID).Resolution, "a resolution made without the analysis is not shown")
			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))
			// The context is not in the Book's text, so the Lookup is now not found
			// rather than kept as it was.
			assert.Equal(t, domain.LookupResolution{Tried: true, Reason: domain.LookupNotFound}, bookLookup(t, h, owner, bookID).Resolution)
		},
	}, {
		Name: "a context found once resolves to its sentence and the word's identity",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}, {SpineIndex: 1}}}})
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			found := domain.Lookup{Digest: kosyncDigest, Word: "item-1", Selection: "item-1", ContextBefore: "Text of", LookedUpAt: positionEpoch}
			recordLookups(t, h, owner, device, found)

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			assert.Equal(t, domain.LookupResolution{
				Tried: true, Resolved: true,
				Sentence: domain.LookupSentence{Before: "Text of ", Surface: "item-1"},
				Identity: &domain.LookupIdentity{Language: Language, CanonicalLemma: "item-1", UPOS: "NOUN"},
			}, bookLookup(t, h, owner, bookID).Resolution)
		},
	}, {
		Name: "a resolution made against one analysis is stale after the Book is analysed again, and resolves against the new one",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}}}})
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			recordLookups(t, h, owner, device, domain.Lookup{Digest: kosyncDigest, Word: "item-0", ContextBefore: "Text of", LookedUpAt: positionEpoch})
			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))
			require.True(t, bookLookup(t, h, owner, bookID).Resolution.Resolved)

			h.Seeds().SeedBookAnalysis(t, owner, bookID) // analysis B replaces analysis A

			assert.Equal(t, domain.LookupResolution{}, bookLookup(t, h, owner, bookID).Resolution, "a resolution against analysis A is not shown")
			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))
			assert.True(t, bookLookup(t, h, owner, bookID).Resolution.Resolved, "it resolves again against analysis B")
		},
	}, {
		Name: "unlinking clears the Lookups' resolutions and relinking to another Book resolves them against it",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first := seedBook(t, h, BookSeed{MetadataOnly: true})
			second := seedBook(t, h, BookSeed{Unanalysed: true})
			confirmDocumentLink(t, h, owner, device, first, kosyncDigest, 0.5, positionEpoch)
			recordLookups(t, h, owner, device, lookupAt("alt", positionEpoch))
			require.NoError(t, h.Lookups().ResolveBookLookups(owner, first))
			assert.True(t, bookLookup(t, h, owner, first).Resolution.Tried)

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, first, kosyncDigest))
			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, first))
			assert.Equal(t, domain.LookupResolution{}, bookLookup(t, h, owner, first).Resolution, "the resolution did not survive the unlink")

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, first, kosyncDigest))
			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, second))
			require.NoError(t, h.Lookups().ResolveBookLookups(owner, second))
			assert.Equal(t, domain.LookupResolution{Tried: true, Reason: domain.LookupNoAnalysis}, bookLookup(t, h, owner, second).Resolution)
		},
	}, {
		Name: "a Book's Lookups are resolved on their own and another learner's are untouched",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{MetadataOnly: true})
			otherBook := h.Seeds().SeedBook(t, other, BookSeed{MetadataOnly: true})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, other, otherDevice, otherBook, kosyncDigest, 0.5, positionEpoch)
			recordLookups(t, h, owner, device, lookupAt("mine", positionEpoch))
			recordLookups(t, h, other, otherDevice, lookupAt("mine", positionEpoch))

			require.NoError(t, h.Lookups().ResolveBookLookups(owner, bookID))

			assert.True(t, bookLookup(t, h, owner, bookID).Resolution.Tried)
			assert.False(t, bookLookup(t, h, other, otherBook).Resolution.Tried, "another learner's Lookup is not resolved by this learner's job")
		},
	}}
}

// bookLookup is the Book's only Lookup.
func bookLookup(t *testing.T, h Harness, owner, bookID string) domain.BookLookup {
	t.Helper()
	page, err := h.Lookups().BookLookups(owner, bookID, 0, 10)
	require.NoError(t, err)
	require.Len(t, page.Lookups, 1)
	return page.Lookups[0]
}
