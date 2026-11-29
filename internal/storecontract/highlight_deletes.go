package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func recordHighlightBatch(t *testing.T, h Harness, owner, device string, batch domain.HighlightBatch) domain.HighlightReceipt {
	t.Helper()
	receipt, err := h.Highlights().RecordHighlights(owner, device, batch, positionEpoch)
	require.NoError(t, err)
	return receipt
}

func highlightDelete(key string) domain.HighlightDelete {
	return domain.HighlightDelete{Digest: kosyncDigest, Key: key}
}

// highlightDeleteScenarios pin deletion: a delete removes the owner's Highlight
// of that digest and key, one of an absent Highlight is a no-op, a batch's
// deletes follow its upserts, and another owner's Highlight is never touched.
func highlightDeleteScenarios() []Scenario {
	return []Scenario{{
		Name: "a delete removes the Highlight and a repeated delete is a no-op",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordHighlights(t, h, owner, device, highlightAt("keep", 1, positionEpoch), highlightAt("drop", 2, positionEpoch))
			batch := domain.HighlightBatch{Deletes: []domain.HighlightDelete{highlightDelete("drop")}}

			first := recordHighlightBatch(t, h, owner, device, batch)
			again := recordHighlightBatch(t, h, owner, device, batch)

			assert.Equal(t, domain.HighlightReceipt{Deleted: 1}, first)
			assert.Equal(t, domain.HighlightReceipt{}, again)
			page, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Equal(t, []string{"keep"}, highlightKeys(page))
		},
	}, {
		Name: "a delete of a Highlight never stored is a no-op",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)

			receipt := recordHighlightBatch(t, h, owner, device, domain.HighlightBatch{Deletes: []domain.HighlightDelete{highlightDelete("never")}})

			assert.Equal(t, domain.HighlightReceipt{}, receipt)
		},
	}, {
		Name: "a batch's deletes follow its upserts: an upsert and a delete of one key leave nothing",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)

			receipt := recordHighlightBatch(t, h, owner, device, domain.HighlightBatch{
				Upserts: []domain.Highlight{highlightAt("k", 1, positionEpoch)},
				Deletes: []domain.HighlightDelete{highlightDelete("k")},
			})

			assert.Equal(t, domain.HighlightReceipt{Upserted: 1, Deleted: 1}, receipt)
			page, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, page.Highlights)
		},
	}, {
		Name: "a delete leaves another owner's Highlight with the same key",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			otherBook := h.Seeds().SeedBook(t, other, BookSeed{})
			confirmDocumentLink(t, h, other, otherDevice, otherBook, kosyncDigest, 0.5, positionEpoch)
			recordHighlights(t, h, other, otherDevice, highlightAt("k", 1, positionEpoch.Add(time.Hour)))

			receipt := recordHighlightBatch(t, h, owner, device, domain.HighlightBatch{Deletes: []domain.HighlightDelete{highlightDelete("k")}})

			assert.Equal(t, domain.HighlightReceipt{}, receipt)
			page, err := h.Highlights().BookHighlights(other, otherBook, 0, 10)
			require.NoError(t, err)
			assert.Equal(t, []string{"k"}, highlightKeys(page))
		},
	}}
}
