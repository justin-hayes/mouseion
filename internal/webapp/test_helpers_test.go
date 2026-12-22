package webapp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func requireHandler(t *testing.T, h http.Handler) *Handler {
	t.Helper()
	result, ok := h.(*Handler)
	require.True(t, ok, "webapp test handler has unexpected type %T", h)
	return result
}

// allStoreCapabilities is satisfied by fixtures.Store and test doubles that
// embed it, so a single fake can supply every learner surface.
type allStoreCapabilities interface { //nolint:interfacebloat // one fake supplies every learner surface
	ShellStore
	MyBooksStore
	ReadingStore
	VocabularyStore
	VocabularyBooksStore
	CatalogsStore
	CatalogueReadStore
	JobsStore
	StudyStore
	DeviceReadSpanStore
	BookOlderCopyDevicesStore
	UnlinkedDocumentStore
	AmbiguousDocumentStore
	DocumentUnlinkStore
	BookLookupsStore
	BookHighlightsStore
	BookReadingTimeStore
	BookReadSpansStore
	BookReadingShareStore
	BookEncountersStore
	BookSnapshotConventionStore
	BookSnapshotTextStore
}

func storeDependencies(store allStoreCapabilities) StoreDependencies {
	return StoreDependencies{
		Shell:              store,
		MyBooks:            store,
		Reading:            store,
		Vocabulary:         store,
		VocabularyBooks:    store,
		Catalogs:           store,
		CatalogueRead:      store,
		Jobs:               store,
		Study:              store,
		DeviceReadSpans:    store,
		UnlinkedDocuments:  store,
		AmbiguousDocuments: store,
		DocumentUnlinks:    store,
		Lookups:            store,
		Highlights:         store,
		ReadingTime:        store,
		ReadSpans:          store,
		OlderCopyDevices:   store,
		ReadingShare:       store,
		Encounters:         store,
		SnapshotConvention: store,
		SnapshotText:       store,
	}
}
