package storecontract

import (
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// HighlightStore is the Highlight surface under test: Highlights kept under a
// Document digest, replaced by owner, digest and key, and listed for a Book
// through its linked digests in reading order.
type HighlightStore interface {
	// RecordHighlights stores the batch's Highlights under the owner's Document
	// digests on behalf of the Device.
	RecordHighlights(owner, deviceID string, batch domain.HighlightBatch, at time.Time) (domain.HighlightReceipt, error)
	// BookHighlights lists the Highlights of the owner's Book's linked digests
	// in reading order: limit of them after skipping offset, and whether more
	// follow.
	BookHighlights(owner, bookID string, offset, limit int) (domain.BookHighlightsPage, error)
	// StoredHighlights counts the Highlights stored under the owner's Document
	// digest, linked to a Book or not.
	StoredHighlights(owner, digest string) (int, error)
	// ResolveBookHighlights resolves the Book's Highlights that have no
	// resolution against its current analysis, as the resolve job does. Trying
	// them again changes nothing.
	ResolveBookHighlights(owner, bookID string) error
	// IsSentenceHighlighted reports whether any of the owner's Highlights
	// covers the sentence of the unit in the Book's current analysis.
	IsSentenceHighlighted(owner, bookID, unit string, sentenceOrdinal int64) (bool, error)
}

func highlightAt(key string, fragment int, at time.Time) domain.Highlight {
	return domain.Highlight{
		Digest: kosyncDigest, Key: key, CreatedAt: at, UpdatedAt: at,
		Pos0:       "/body/DocFragment[" + strconv.Itoa(fragment) + "]/body/p[1]/text().0",
		Pos1:       "/body/DocFragment[" + strconv.Itoa(fragment) + "]/body/p[1]/text().5",
		Text:       "text " + key,
		TextEdited: false, Note: "note " + key, Chapter: "Kapitel", Drawer: "lighten", Color: "yellow",
	}
}

func highlightKeys(page domain.BookHighlightsPage) []string {
	var keys []string
	for _, h := range page.Highlights {
		keys = append(keys, h.Key)
	}
	return keys
}

func recordHighlights(t *testing.T, h Harness, owner, device string, highlights ...domain.Highlight) domain.HighlightReceipt {
	t.Helper()
	receipt, err := h.Highlights().RecordHighlights(owner, device, domain.HighlightBatch{Upserts: highlights}, positionEpoch)
	require.NoError(t, err)
	return receipt
}

// highlightScenarios pin the Highlight log: upsert by key, a Book's Highlights
// those of its linked digests, resolved ones in reading order and then the
// unresolved ones by time, and the resolution of each to the sentences it covers.
func highlightScenarios() []Scenario {
	return append(highlightResolutionScenarios(), []Scenario{{
		Name: "a Book's unresolved Highlights are listed by time with the Device and the passage",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			later := highlightAt("later", 2, positionEpoch.Add(time.Hour))
			later.TextEdited = true
			receipt := recordHighlights(t, h, owner, device, later, highlightAt("early", 1, positionEpoch.Add(2*time.Hour)), highlightAt("same-fragment", 2, positionEpoch))
			assert.Equal(t, domain.HighlightReceipt{Upserted: 3}, receipt)

			page, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)

			require.NoError(t, err)
			assert.Equal(t, []string{"same-fragment", "later", "early"}, highlightKeys(page), "none is resolved, so by time")
			assert.False(t, page.More)
			got := page.Highlights[1]
			assert.Equal(t, kosyncDeviceName, got.DeviceName)
			assert.Equal(t, kosyncDigest, got.Digest)
			assert.Equal(t, "text later", got.Text)
			assert.True(t, got.TextEdited)
			assert.Equal(t, "note later", got.Note)
			assert.Equal(t, "Kapitel", got.Chapter)
			assert.Equal(t, "lighten", got.Drawer)
			assert.Equal(t, "yellow", got.Color)
			assert.Equal(t, "/body/DocFragment[2]/body/p[1]/text().0", got.Pos0)
			assert.True(t, got.CreatedAt.Equal(positionEpoch.Add(time.Hour)))
		},
	}, {
		Name: "a Highlight sent again with the same key replaces the stored one",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			first := highlightAt("k", 1, positionEpoch)
			recordHighlights(t, h, owner, device, first)
			assert.Equal(t, domain.HighlightReceipt{Upserted: 1}, recordHighlights(t, h, owner, device, first), "the same Highlight again")
			edited := first
			edited.Note, edited.Text, edited.TextEdited = "geändert", "neuer Text", true
			recordHighlights(t, h, owner, device, edited)

			page, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)

			require.NoError(t, err)
			require.Len(t, page.Highlights, 1)
			assert.Equal(t, "geändert", page.Highlights[0].Note)
			assert.Equal(t, "neuer Text", page.Highlights[0].Text)
			assert.True(t, page.Highlights[0].TextEdited)
		},
	}, {
		Name: "an edited Highlight (extended, note edited, text edited) replaces the one stored, including its created time and sending Device",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			other := h.Kosync().SeedDevice(t, owner, "Another device")
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			original := highlightAt("k", 1, positionEpoch)
			recordHighlights(t, h, owner, device, original)
			edit := original
			edit.UpdatedAt = positionEpoch.Add(time.Hour)
			edit.CreatedAt = positionEpoch.Add(time.Minute)
			edit.Pos1 = "/body/DocFragment[1]/body/p[1]/text().40"
			edit.Note = "Notiz"
			edit.Text, edit.TextEdited = "korrigiert", true
			recordHighlights(t, h, owner, other, edit)

			page, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)

			require.NoError(t, err)
			require.Len(t, page.Highlights, 1, "no second Highlight")
			got := page.Highlights[0]
			assert.Equal(t, edit.Pos1, got.Pos1)
			assert.Equal(t, "Notiz", got.Note)
			assert.Equal(t, "korrigiert", got.Text)
			assert.True(t, got.TextEdited)
			assert.True(t, got.UpdatedAt.Equal(edit.UpdatedAt))
			assert.True(t, got.CreatedAt.Equal(edit.CreatedAt))
			assert.Equal(t, "Another device", got.DeviceName, "the last applied Device wins")
		},
	}, {
		Name: "Highlights follow the Document link: kept before it, gone when it is removed",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			recordHighlights(t, h, owner, device, highlightAt("k", 1, positionEpoch))
			before, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, before.Highlights, "an unlinked digest's Highlights belong to no Book")

			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			linked, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Equal(t, []string{"k"}, highlightKeys(linked))

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest))
			unlinked, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, unlinked.Highlights)

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))
			relinked, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Equal(t, []string{"k"}, highlightKeys(relinked), "unlinking moved no data")
		},
	}, {
		Name: "Highlights of a dismissed digest are dropped and counted as accepted",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDocument(t, h, owner, device, "pushed", 0.5, positionEpoch)
			h.Seeds().SeedDismissedDocument(t, owner, kosyncDigest)

			receipt := recordHighlights(t, h, owner, device, highlightAt("a", 1, positionEpoch), highlightAt("b", 1, positionEpoch.Add(time.Minute)))
			assert.Equal(t, domain.HighlightReceipt{Upserted: 2}, receipt)

			stored, err := h.Highlights().StoredHighlights(owner, kosyncDigest)
			require.NoError(t, err)
			assert.Zero(t, stored, "a dismissed digest's Highlights are not stored")
		},
	}, {
		Name: "Highlights are the owner's own",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			otherBook := h.Seeds().SeedBook(t, other, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, other, otherDevice, otherBook, kosyncDigest, 0.5, positionEpoch)
			recordHighlights(t, h, owner, device, highlightAt("mine", 1, positionEpoch))
			mine := highlightAt("mine", 1, positionEpoch)
			mine.Text = "other owner's text"
			recordHighlights(t, h, other, otherDevice, mine)

			own, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)
			require.NoError(t, err)
			require.Len(t, own.Highlights, 1)
			assert.Equal(t, "text mine", own.Highlights[0].Text, "another owner's Highlight with the same key replaced nothing")
			cross, err := h.Highlights().BookHighlights(other, bookID, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, cross.Highlights, "another owner cannot list the Book's Highlights")
		},
	}, {
		Name: "a Book's Highlights are paged",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordHighlights(t, h, owner, device,
				highlightAt("a", 1, positionEpoch), highlightAt("b", 2, positionEpoch), highlightAt("c", 3, positionEpoch))

			first, err := h.Highlights().BookHighlights(owner, bookID, 0, 2)
			require.NoError(t, err)
			assert.Equal(t, []string{"a", "b"}, highlightKeys(first))
			assert.True(t, first.More)
			second, err := h.Highlights().BookHighlights(owner, bookID, 2, 2)
			require.NoError(t, err)
			assert.Equal(t, []string{"c"}, highlightKeys(second))
			assert.False(t, second.More)
		},
	}, {
		Name: "a Highlight's document is registered as Unlinked when only the plugin saw it",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			_, err := h.Highlights().RecordHighlights(owner, device, domain.HighlightBatch{
				Documents: []domain.PluginDocument{{Digest: kosyncDigest, Title: "Der Titel", Authors: "A. Writer"}},
				Upserts:   []domain.Highlight{highlightAt("k", 1, positionEpoch)},
			}, positionEpoch)
			require.NoError(t, err)

			documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 1)
			assert.Equal(t, kosyncDigest, documents[0].Digest)
			assert.Equal(t, "Der Titel", documents[0].Title)
		},
	}}...)
}
