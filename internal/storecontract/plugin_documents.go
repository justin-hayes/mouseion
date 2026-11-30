package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// registerDocuments sends a batch of documents without Lookups, as the plugin
// registers a document it has not sent a Lookup for yet.
func registerDocuments(t *testing.T, h Harness, owner, device string, at time.Time, documents ...domain.PluginDocument) {
	t.Helper()
	_, err := h.Lookups().RecordLookups(owner, device, domain.LookupBatch{Documents: documents}, at)
	require.NoError(t, err)
}

// pluginDocumentScenarios pin a document the KOReader plugin registered
// without a push: it is Unlinked with no position, kosync has no progress for
// it, and linking it reports no position.
func pluginDocumentScenarios() []Scenario {
	document := domain.PluginDocument{Digest: kosyncDigest, Title: "Der Titel", Authors: "A. Writer"}
	return []Scenario{{
		Name: "a document only the plugin registered is Unlinked with its title, no position and no kosync progress",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDigest(t, h, owner, device, otherKosyncDigest, 0.5, domain.KosyncMetadata{Title: "Gepusht"}, positionEpoch)

			registerDocuments(t, h, owner, device, positionEpoch.Add(time.Hour), document)

			documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 2)
			assert.Equal(t, otherKosyncDigest, documents[0].Digest, "pushed documents come first")
			assert.True(t, documents[0].HasPosition)
			got := documents[1]
			assert.Equal(t, kosyncDigest, got.Digest)
			assert.Equal(t, "Der Titel", got.Title)
			assert.Equal(t, "A. Writer", got.Authors)
			assert.Equal(t, kosyncDeviceName, got.DeviceName)
			assert.False(t, got.HasPosition)
			assert.True(t, got.LastPushedAt.IsZero())
			_, err = h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.ErrorIs(t, err, domain.ErrNotFound)
			assert.Empty(t, unlinkedDigests(t, h, other), "another owner sees nothing")
		},
	}, {
		Name: "registering fills the title and authors kosync sent none of and keeps what it sent",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{Title: "Kosync Titel"}, positionEpoch)

			registerDocuments(t, h, owner, device, positionEpoch.Add(time.Hour), document)

			documents, err := h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			require.Len(t, documents, 1)
			assert.Equal(t, "Kosync Titel", documents[0].Title)
			assert.Equal(t, "A. Writer", documents[0].Authors)
			assert.True(t, documents[0].HasPosition)
			progress, err := h.Kosync().KosyncProgress(owner, kosyncDigest)
			require.NoError(t, err)
			assert.InDelta(t, 0.5, progress.Percentage, 1e-9)

			later := domain.PluginDocument{Digest: kosyncDigest, Title: "Anderer Titel"}
			registerDocuments(t, h, owner, device, positionEpoch.Add(2*time.Hour), later)
			documents, err = h.Unlinked().ListUnlinkedDocuments(owner)
			require.NoError(t, err)
			assert.Equal(t, "Kosync Titel", documents[0].Title)
		},
	}, {
		Name: "linking a plugin-only document links it without a Position report, and a push then reports",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			registerDocuments(t, h, owner, device, positionEpoch, document)

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))

			links := documentLinks(t, h, owner, bookID)
			require.Len(t, links, 1)
			assert.Equal(t, domain.LinkConfirmed, links[0].How)
			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, bookID))
			assert.Empty(t, unlinkedDigests(t, h, owner))
			at := positionEpoch.Add(time.Hour)
			pushDigest(t, h, owner, device, kosyncDigest, 0.6, domain.KosyncMetadata{}, at)
			requireDevicePosition(t, h, bookID, 0.6, at)
		},
	}, {
		Name: "registering links a document one Book carries automatically, leaves a dismissed one and reports no position",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			carrier, dismissedBook := seedBook(t, h, BookSeed{}), seedBook(t, h, BookSeed{})
			const dismissed = "11111111111111111111111111111111"
			registerDocuments(t, h, owner, device, positionEpoch, domain.PluginDocument{Digest: dismissed, Title: "Weg"})
			h.Seeds().SeedDismissedDocument(t, owner, dismissed)
			h.Seeds().SeedBookDocumentDigest(t, owner, carrier, kosyncDigest)
			h.Seeds().SeedBookDocumentDigest(t, owner, dismissedBook, dismissed)

			registerDocuments(t, h, owner, device, positionEpoch, document, domain.PluginDocument{Digest: dismissed, Title: "Weg"})

			links := documentLinks(t, h, owner, carrier)
			require.Len(t, links, 1)
			assert.Equal(t, domain.LinkAutomatic, links[0].How)
			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, carrier))
			assert.Empty(t, documentLinks(t, h, owner, dismissedBook))
			assert.Empty(t, unlinkedDigests(t, h, owner))
		},
	}, {
		Name: "a plugin-only document that several Books carry is ambiguous until resolved",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, second := seedBook(t, h, BookSeed{}), seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, owner, first, kosyncDigest)
			h.Seeds().SeedBookDocumentDigest(t, owner, second, kosyncDigest)

			registerDocuments(t, h, owner, device, positionEpoch, document)

			assert.Empty(t, unlinkedDigests(t, h, owner))
			ambiguous, err := h.Unlinked().ListAmbiguousDocuments(owner)
			require.NoError(t, err)
			require.Len(t, ambiguous, 1)
			assert.Equal(t, "Der Titel", ambiguous[0].Title)
			assert.False(t, ambiguous[0].HasPosition)
			require.NoError(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, second))
			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, second))
		},
	}, {
		Name: "dismissing a plugin-only document hides it and a later registration keeps it hidden",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			registerDocuments(t, h, owner, device, positionEpoch, document)

			require.NoError(t, h.Unlinked().DismissUnlinkedDocument(owner, kosyncDigest, positionEpoch))
			registerDocuments(t, h, owner, device, positionEpoch.Add(time.Hour), document)

			assert.Empty(t, unlinkedDigests(t, h, owner))
		},
	}}
}
