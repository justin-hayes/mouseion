// Package cataloguesync resolves the Catalog index entry a metadata-only Book
// is acquired from. Catalog sync is retired (ADR 0147): nothing indexes,
// refreshes or enqueues catalog work any more.
package cataloguesync

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/opds"
	"github.com/justin-hayes/mouseion/internal/persistence"
)

var (
	ErrNotFound           = errors.New("catalogue sync job: not found")
	ErrConnectionNotFound = errors.New("catalogue sync: alias connection not found")
	// ErrCatalogEntryAliasMissing reports that a Book has no usable
	// catalog-entry alias: the alias row is absent or its value is blank.
	// Acquisition cannot resolve an entry at all.
	ErrCatalogEntryAliasMissing = errors.New("catalogue sync: catalog entry alias is missing")
	// ErrCatalogEntryMissing reports that a Book's catalog entry is no longer
	// in the Catalog index. It is a durable, retryable acquisition failure.
	ErrCatalogEntryMissing = errors.New("catalogue sync: Catalog entry is no longer indexed")
)

// AcquisitionTarget is the owner-scoped catalogue entry used to acquire a
// metadata-only Book, resolved from the Catalog index. Callers never receive
// credentials from this lookup.
type AcquisitionTarget struct {
	ConnectionID string
	Language     string
	Entry        opds.Entry
	Href         string
}

// ConnectionStore contains the owner-scoped connection lookup acquisition uses.
type ConnectionStore interface {
	GetOpdsConnection(context.Context, string, string) (domain.OpdsConnection, error)
}

// CatalogueStore contains the book and Catalog index reads acquisition uses.
type CatalogueStore interface {
	GetBook(context.Context, string, string) (domain.Book, error)
	GetBookCatalogEntryAlias(context.Context, string, string) (domain.BookAlias, error)
	GetCatalogueEntry(context.Context, string, string, string) (domain.CatalogueIndexEntry, error)
}

type StoreDependencies struct {
	Connections ConnectionStore
	Catalogue   CatalogueStore
}

type Service struct {
	connections ConnectionStore
	catalogue   CatalogueStore
}

func NewService(deps StoreDependencies) *Service {
	return &Service{connections: deps.Connections, catalogue: deps.Catalogue}
}

// FindAcquisitionTarget resolves a metadata-only Book's EPUB link from the
// Catalog index. Acquisition never re-walks a language feed: the index stores
// the acquisition link last observed for the entry.
func (s *Service) FindAcquisitionTarget(ctx context.Context, owner, bookID string) (AcquisitionTarget, error) {
	if s == nil || s.catalogue == nil || s.connections == nil || strings.TrimSpace(owner) == "" || strings.TrimSpace(bookID) == "" {
		return AcquisitionTarget{}, ErrNotFound
	}
	book, alias, err := s.loadAcquisitionIdentity(ctx, owner, bookID)
	if err != nil {
		return AcquisitionTarget{}, err
	}
	return s.resolveAcquisitionEntry(ctx, owner, book, alias)
}

// loadAcquisitionIdentity loads the owner-scoped Book and its catalog-entry
// alias, rejecting a missing or blank source identity.
func (s *Service) loadAcquisitionIdentity(ctx context.Context, owner, bookID string) (domain.Book, domain.BookAlias, error) {
	book, err := s.catalogue.GetBook(ctx, owner, bookID)
	if errors.Is(err, persistence.ErrNotFound) {
		return domain.Book{}, domain.BookAlias{}, ErrNotFound
	}
	if err != nil {
		return domain.Book{}, domain.BookAlias{}, err
	}
	alias, err := s.catalogue.GetBookCatalogEntryAlias(ctx, owner, bookID)
	if errors.Is(err, persistence.ErrNotFound) {
		return domain.Book{}, domain.BookAlias{}, ErrCatalogEntryAliasMissing
	}
	if err != nil {
		return domain.Book{}, domain.BookAlias{}, err
	}
	if strings.TrimSpace(alias.Value) == "" {
		return domain.Book{}, domain.BookAlias{}, ErrCatalogEntryAliasMissing
	}
	return book, alias, nil
}

// resolveAcquisitionEntry loads the alias connection and reads the Book's
// stored Catalog index entry. A missing entry returns ErrCatalogEntryMissing
// with the identity the durable failure record needs.
func (s *Service) resolveAcquisitionEntry(ctx context.Context, owner string, book domain.Book, alias domain.BookAlias) (AcquisitionTarget, error) {
	connection, err := s.connections.GetOpdsConnection(ctx, owner, alias.ConnectionID)
	if errors.Is(err, persistence.ErrNotFound) {
		return AcquisitionTarget{}, fmt.Errorf("%w: %s", ErrConnectionNotFound, alias.ConnectionID)
	}
	if err != nil {
		return AcquisitionTarget{}, err
	}
	target := AcquisitionTarget{
		ConnectionID: connection.ID,
		Language:     book.LanguageTag,
		Entry:        opds.Entry{ID: alias.Value},
	}
	indexed, err := s.catalogue.GetCatalogueEntry(ctx, owner, connection.ID, alias.Value)
	if errors.Is(err, persistence.ErrNotFound) {
		return target, ErrCatalogEntryMissing
	}
	if err != nil {
		return target, err
	}
	target.Entry = indexedAcquisitionEntry(indexed)
	target.Href = indexed.EPUBHref
	return target, nil
}

// indexedAcquisitionEntry projects an index row into the entry acquisition
// reads. The index is the authority for the EPUB link; title and author only
// name the entry in a learner-facing failure sentence.
func indexedAcquisitionEntry(indexed domain.CatalogueIndexEntry) opds.Entry {
	return opds.Entry{
		ID:     indexed.EntryIdentifier,
		Title:  indexed.Title,
		Author: indexed.Author,
		Links:  []opds.Link{{Rel: opds.AcquisitionRel, Type: opds.EPUBMediaType, Href: indexed.EPUBHref}},
	}
}
