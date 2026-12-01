package cataloguesync

import (
	"context"
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/opds"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type refreshStore struct {
	book        domain.Book
	alias       domain.BookAlias
	connections []domain.OpdsConnection
	aliasErr    error
	// catalogueEntry is the Catalog index row a Book's acquisition resolves.
	// A zero EntryIdentifier means the index no longer holds the entry.
	catalogueEntry    domain.CatalogueIndexEntry
	catalogueEntryErr error
	catalogueReads    int
	// Error injection pins the failure branches of each step.
	connectionsErr error
	bookErr        error
}

func (s *refreshStore) GetBook(_ context.Context, owner, bookID string) (domain.Book, error) {
	if s.bookErr != nil {
		return domain.Book{}, s.bookErr
	}
	if s.book.OwnerID != owner || s.book.ID != bookID {
		return domain.Book{}, persistence.ErrNotFound
	}
	return s.book, nil
}
func (s *refreshStore) GetBookCatalogEntryAlias(_ context.Context, owner, bookID string) (domain.BookAlias, error) {
	if s.aliasErr != nil {
		return domain.BookAlias{}, s.aliasErr
	}
	if s.alias.OwnerID != "" && (s.alias.OwnerID != owner || s.alias.BookID != bookID) {
		return domain.BookAlias{}, persistence.ErrNotFound
	}
	return s.alias, nil
}
func (s *refreshStore) GetOpdsConnection(_ context.Context, owner, id string) (domain.OpdsConnection, error) {
	if s.connectionsErr != nil {
		return domain.OpdsConnection{}, s.connectionsErr
	}
	for _, connection := range s.connections {
		if connection.OwnerID == "" || connection.OwnerID == owner {
			if connection.ID == id {
				return connection, nil
			}
		}
	}
	return domain.OpdsConnection{}, persistence.ErrNotFound
}
func (s *refreshStore) GetCatalogueEntry(_ context.Context, _, connectionID, entryIdentifier string) (domain.CatalogueIndexEntry, error) {
	s.catalogueReads++
	if s.catalogueEntryErr != nil {
		return domain.CatalogueIndexEntry{}, s.catalogueEntryErr
	}
	entry := s.catalogueEntry
	if entry.EntryIdentifier == "" || entry.ConnectionID != connectionID || entry.EntryIdentifier != entryIdentifier {
		return domain.CatalogueIndexEntry{}, persistence.ErrNotFound
	}
	return entry, nil
}

func newRefreshService(store *refreshStore) *Service {
	return NewService(StoreDependencies{Connections: store, Catalogue: store})
}

func TestFindAcquisitionTargetReadsTheCatalogIndex(t *testing.T) {
	store := &refreshStore{
		book:        domain.Book{ID: "book-1", OwnerID: "alice", Title: "Old title", LanguageState: domain.LanguageChosen, LanguageTag: "de"},
		alias:       domain.BookAlias{BookID: "book-1", ConnectionID: "connection-1", AliasType: domain.AliasCatalogEntry, Namespace: domain.NamespaceSourceIdentifier, Value: "entry-1"},
		connections: []domain.OpdsConnection{{ID: "connection-1", Name: "Home"}},
		catalogueEntry: domain.CatalogueIndexEntry{
			ConnectionID: "connection-1", EntryIdentifier: "entry-1", Title: "Indexed title",
			LanguageTag: "de", EPUBHref: "https://catalog.example/book.epub",
		},
	}

	target, err := newRefreshService(store).FindAcquisitionTarget(context.Background(), "alice", "book-1")

	require.NoError(t, err)
	t.Run("resolves the stored EPUB link", func(t *testing.T) {
		require.Equal(t, "https://catalog.example/book.epub", target.Href)
		require.Equal(t, []opds.Link{{Rel: opds.AcquisitionRel, Type: opds.EPUBMediaType, Href: "https://catalog.example/book.epub"}}, target.Entry.Links)
	})
	t.Run("reports the Book's connection and language", func(t *testing.T) {
		require.Equal(t, "connection-1", target.ConnectionID)
		require.Equal(t, "de", target.Language)
	})
	t.Run("projects the indexed entry identity", func(t *testing.T) {
		require.Equal(t, "entry-1", target.Entry.ID)
		require.Equal(t, "Indexed title", target.Entry.Title)
	})
	t.Run("reads only the Catalog index", func(t *testing.T) {
		require.Equal(t, 1, store.catalogueReads)
	})
}

func TestAcquisitionReportsMissingAliasConnection(t *testing.T) {
	store := &refreshStore{
		book:        domain.Book{ID: "book-1", OwnerID: "alice", LanguageState: domain.LanguageChosen, LanguageTag: "de"},
		alias:       domain.BookAlias{BookID: "book-1", ConnectionID: "deleted", AliasType: domain.AliasCatalogEntry, Namespace: domain.NamespaceSourceIdentifier, Value: "entry-1"},
		connections: []domain.OpdsConnection{{ID: "other", Name: "Other"}},
	}
	_, err := newRefreshService(store).FindAcquisitionTarget(context.Background(), "alice", "book-1")
	require.ErrorIs(t, err, ErrConnectionNotFound)
}

// TestFindAcquisitionTargetRejectsIncompleteOrUnreadableSources pins each
// rejection branch of the acquisition lookup through its public seam, so
// splitting the lookup into private steps cannot silently change an error.
func TestFindAcquisitionTargetRejectsIncompleteOrUnreadableSources(t *testing.T) {
	book := domain.Book{ID: "book-1", OwnerID: "alice", LanguageState: domain.LanguageChosen, LanguageTag: "de"}
	connection := []domain.OpdsConnection{{ID: "connection-1", Name: "Home"}}
	validAlias := domain.BookAlias{BookID: "book-1", ConnectionID: "connection-1", AliasType: domain.AliasCatalogEntry, Namespace: domain.NamespaceSourceIdentifier, Value: "entry-1"}
	unavailable := errors.New("store unavailable")
	tests := []struct {
		name    string
		store   *refreshStore
		wantErr error
	}{
		{name: "book not found", store: &refreshStore{}, wantErr: ErrNotFound},
		{name: "book load fails", store: &refreshStore{bookErr: unavailable}, wantErr: unavailable},
		{name: "alias not found", store: &refreshStore{book: book, aliasErr: persistence.ErrNotFound}, wantErr: ErrCatalogEntryAliasMissing},
		{name: "alias load fails", store: &refreshStore{book: book, aliasErr: unavailable}, wantErr: unavailable},
		{name: "blank alias value", store: &refreshStore{book: book, alias: domain.BookAlias{BookID: "book-1", ConnectionID: "connection-1", AliasType: domain.AliasCatalogEntry, Namespace: domain.NamespaceSourceIdentifier}}, wantErr: ErrCatalogEntryAliasMissing},
		{name: "connection load fails", store: &refreshStore{book: book, alias: validAlias, connectionsErr: unavailable}, wantErr: unavailable},
		{name: "entry absent from the index", store: &refreshStore{book: book, alias: validAlias, connections: connection}, wantErr: ErrCatalogEntryMissing},
		{name: "entry load fails", store: &refreshStore{book: book, alias: validAlias, connections: connection, catalogueEntryErr: unavailable}, wantErr: unavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newRefreshService(tc.store).FindAcquisitionTarget(context.Background(), "alice", "book-1")
			require.ErrorIs(t, err, tc.wantErr)
		})
	}

	t.Run("unavailable service", func(t *testing.T) {
		var service *Service
		_, err := service.FindAcquisitionTarget(context.Background(), "alice", "book-1")
		require.ErrorIs(t, err, ErrNotFound)
	})
}

// TestFindAcquisitionTargetNamesTheMissingEntry pins the identity carried by a
// missing-index failure, which becomes the durable `entry` failure record.
func TestFindAcquisitionTargetNamesTheMissingEntry(t *testing.T) {
	store := &refreshStore{
		book:        domain.Book{ID: "book-1", OwnerID: "alice", LanguageState: domain.LanguageChosen, LanguageTag: "de"},
		alias:       domain.BookAlias{BookID: "book-1", ConnectionID: "connection-1", AliasType: domain.AliasCatalogEntry, Namespace: domain.NamespaceSourceIdentifier, Value: "entry-1"},
		connections: []domain.OpdsConnection{{ID: "connection-1", Name: "Home"}},
	}

	target, err := newRefreshService(store).FindAcquisitionTarget(context.Background(), "alice", "book-1")

	require.ErrorIs(t, err, ErrCatalogEntryMissing)
	assert.Equal(t, "connection-1", target.ConnectionID)
	assert.Equal(t, "de", target.Language)
	assert.Equal(t, "entry-1", target.Entry.ID)
}

// TestSyncWorkReconcilesEntriesAndReportsFirstConflict pins the sync worker's
// index and per-entry metadata phases through its public Work seam: unusable
// entries are skipped, the index is written after a complete traversal, the
